// Package db holds the connection pools of dod-gate: one small pool per database (opened on first use, its
// connections closed when idle, the pool itself dropped after a longer idle time) and one gate-wide limit on
// connections in use. Every query runs in a READ ONLY transaction with statement_timeout and lock_timeout.
package db

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"dod/gate/internal/config"
)

// ErrBusy: every gate connection is in use and none came free in time.
var ErrBusy = errors.New("dod-gate sedang sibuk (semua koneksi terpakai)")

type pool struct {
	p    *pgxpool.Pool
	last time.Time
}

type Pools struct {
	cfg   *config.Config
	slots chan struct{}
	wait  time.Duration

	// retries: database uses run again because their connection broke or stalled (shown by /health).
	retries atomic.Int64

	mu    sync.Mutex
	pools map[string]*pool
	stop  chan struct{}
	once  sync.Once
}

func New(cfg *config.Config) *Pools {
	p := &Pools{cfg: cfg, slots: make(chan struct{}, cfg.MaxConns), wait: cfg.QueueWait, pools: map[string]*pool{}, stop: make(chan struct{})}
	go p.janitor()
	return p
}

// Target is where a database is read, without the account: host:port/db.
func (p *Pools) Target(db string) string {
	if db == p.cfg.MasterDB {
		return p.cfg.Master.Addr() + "/" + db
	}
	return p.cfg.HostFor(db) + "/" + db
}

func (p *Pools) server(db string) config.Server {
	if db == p.cfg.MasterDB {
		return p.cfg.Master
	}
	s := p.cfg.PT
	if a, ok := p.cfg.HostMap[db]; ok {
		h, port, _ := net.SplitHostPort(a)
		s.Host = h
		s.Port, _ = strconv.Atoi(port)
	}
	return s
}

func (p *Pools) get(ctx context.Context, db string) (*pgxpool.Pool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if x, ok := p.pools[db]; ok {
		x.last = time.Now()
		return x.p, nil
	}
	s := p.server(db)
	pc, err := pgxpool.ParseConfig("")
	if err != nil {
		return nil, err
	}
	cc := pc.ConnConfig
	cc.Host, cc.Port, cc.User, cc.Password, cc.Database = s.Host, uint16(s.Port), s.User, s.Password, db
	cc.ConnectTimeout = p.cfg.ConnectTimeout
	// TCP keepalive every 15 s (a remote server behind NAT drops idle connections silently), and for a remote source
	// a read that receives nothing for ReadStall ends (stall.go).
	cc.DialFunc = stallDialer(p.cfg.ConnectTimeout, p.cfg.ReadStall)
	cc.RuntimeParams = map[string]string{"application_name": "dod-gate", "default_transaction_read_only": "on"}
	if err := tlsFor(&cc.Config, s.SSLMode); err != nil {
		return nil, err
	}
	pc.MaxConns = p.cfg.PoolPerDB
	pc.MinConns = 0
	pc.MaxConnIdleTime = p.cfg.PoolIdle
	pc.MaxConnLifetime = 30 * time.Minute
	pc.HealthCheckPeriod = 30 * time.Second
	pp, err := pgxpool.NewWithConfig(ctx, pc)
	if err != nil {
		return nil, err
	}
	p.pools[db] = &pool{p: pp, last: time.Now()}
	return pp, nil
}

// janitor drops pools unused for 5× the idle time, so 80 databases do not keep 80 pools.
func (p *Pools) janitor() {
	t := time.NewTicker(p.cfg.PoolIdle)
	defer t.Stop()
	for {
		select {
		case <-p.stop:
			return
		case <-t.C:
			p.mu.Lock()
			for db, x := range p.pools {
				if time.Since(x.last) > 5*p.cfg.PoolIdle && x.p.Stat().AcquiredConns() == 0 {
					x.p.Close()
					delete(p.pools, db)
				}
			}
			p.mu.Unlock()
		}
	}
}

func (p *Pools) Close() {
	p.once.Do(func() { close(p.stop) })
	p.mu.Lock()
	defer p.mu.Unlock()
	for db, x := range p.pools {
		x.p.Close()
		delete(p.pools, db)
	}
}

// Retries: database uses run again on a fresh connection since start (broken or stalled connections).
func (p *Pools) Retries() int64 { return p.retries.Load() }

// Stats: open pools and gate connections in use.
func (p *Pools) Stats() (pools int, inUse int, max int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.pools), len(p.slots), cap(p.slots)
}

// ReadOnly runs fn in a READ ONLY transaction on db, with the statement and lock timeouts, under the gate-wide limit.
// The transaction is always rolled back: nothing is ever written.
func (p *Pools) ReadOnly(ctx context.Context, db string, fn func(pgx.Tx) error) error {
	wait, cancel := context.WithTimeout(ctx, p.wait)
	defer cancel()
	select {
	case p.slots <- struct{}{}:
	case <-wait.Done():
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return ErrBusy
	}
	defer func() { <-p.slots }()
	// A hard limit for this use: whatever the network does, the connection is closed and released by then.
	ctx, stop := context.WithTimeout(ctx, p.cfg.RunTimeout)
	defer stop()

	pp, err := p.get(ctx, db)
	if err != nil {
		return err
	}
	err = p.readOnce(ctx, pp, fn)
	for try := 0; try < 3 && err != nil && ctx.Err() == nil && connLost(err); try++ {
		p.retries.Add(1)
		// The connection broke or stalled: the work is read-only, so it is run again on fresh connections (at most
		// three times). The other idle connections of the pool are likely just as dead: closed first.
		pp.Reset()
		err = p.readOnce(ctx, pp, fn)
	}
	return err
}

// connLost: the database connection itself failed (network, closed socket), not the query.
func connLost(err error) bool {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return false
	}
	var ne net.Error
	return errors.As(err, &ne) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, net.ErrClosed)
}

func (p *Pools) readOnce(ctx context.Context, pp *pgxpool.Pool, fn func(pgx.Tx) error) error {
	c, err := pp.Acquire(ctx)
	if err != nil {
		return err
	}
	defer func() {
		if p.cfg.PoolReuse {
			c.Release()
			return
		}
		// Not reused: taken out of the pool and closed now (Terminate to the server, socket closed).
		closeCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = c.Hijack().Close(closeCtx)
	}()
	tx, err := c.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	if _, err := tx.Exec(ctx, "SELECT set_config('statement_timeout', $1, true), set_config('lock_timeout', $2, true)",
		fmt.Sprintf("%dms", p.cfg.StatementTimeout.Milliseconds()), fmt.Sprintf("%dms", p.cfg.LockTimeout.Milliseconds())); err != nil {
		return err
	}
	return fn(tx)
}
