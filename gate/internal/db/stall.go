package db

import (
	"context"
	"net"
	"sync"
	"time"
)

// stallConn ends a read that receives nothing for `limit`: the read then fails with a network timeout, the connection
// is dropped and the read-only work is run again on a fresh connection (connLost). Measured 14 Dec 2026 on the server
// of DOD Minimal: about 1 in 5 Go connections to the DOPIMS Tim Dev server stops receiving data in the middle of a
// result and waits ~150 s for Windows to give up, while psql and node-postgres on the same server never do.
//
// The deadline the driver sets itself (pgx sets one in the past to interrupt a read when a request is cancelled) is
// kept: a read waits until the earlier of the two.
type stallConn struct {
	net.Conn
	limit time.Duration

	mu       sync.Mutex
	explicit time.Time // the last read deadline set by the driver; zero = none
}

func (c *stallConn) Read(b []byte) (int, error) {
	d := time.Now().Add(c.limit)
	c.mu.Lock()
	if !c.explicit.IsZero() && c.explicit.Before(d) {
		d = c.explicit
	}
	c.mu.Unlock()
	if err := c.Conn.SetReadDeadline(d); err != nil {
		return 0, err
	}
	return c.Conn.Read(b)
}

func (c *stallConn) SetDeadline(t time.Time) error {
	c.mu.Lock()
	c.explicit = t
	c.mu.Unlock()
	return c.Conn.SetDeadline(t)
}

func (c *stallConn) SetReadDeadline(t time.Time) error {
	c.mu.Lock()
	c.explicit = t
	c.mu.Unlock()
	return c.Conn.SetReadDeadline(t)
}

// stallDialer dials with TCP keepalive and, when limit > 0, wraps the connection in stallConn.
func stallDialer(connectTimeout, limit time.Duration) func(ctx context.Context, network, addr string) (net.Conn, error) {
	d := &net.Dialer{Timeout: connectTimeout, KeepAlive: 15 * time.Second}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		c, err := d.DialContext(ctx, network, addr)
		if err != nil || limit <= 0 {
			return c, err
		}
		return &stallConn{Conn: c, limit: limit}, nil
	}
}
