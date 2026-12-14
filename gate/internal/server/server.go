// Package server is the HTTP API of dod-gate, called only by the DOD API on loopback with X-DOD-Gate-Key.
// The DOD API checks the session, the menu and the user's BU scope; dod-gate checks the key, the report, the BU
// (known, routed to an existing database), the period and the afdeling, then runs the report read-only.
package server

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"dod/gate/internal/config"
	"dod/gate/internal/db"
	"dod/gate/internal/report"
	"dod/gate/internal/route"
	"dod/gate/internal/schema"
)

const Version = "0.1.0"

// Units resolves a BU (route.Router in production, a stand-in in tests).
type Units interface {
	Unit(ctx context.Context, id int64) (*route.Unit, error)
	// List: active BUs that have a PT database.
	List(ctx context.Context) ([]route.UnitInfo, error)
}

// Runner runs fn read-only on a database (db.Pools.ReadOnly).
type Runner func(ctx context.Context, db string, fn func(pgx.Tx) error) error

type Server struct {
	cfg     *config.Config
	log     *slog.Logger
	reports *report.Registry
	units   Units
	run     Runner
	pools   *db.Pools // nil in tests
	now     func() time.Time

	mu      sync.Mutex
	cache   map[string]cached
	checked map[string][]string // db|report → missing columns (nil: ok)
}

type cached struct {
	at  time.Time
	res *report.Result
	db  string
}

func New(cfg *config.Config, log *slog.Logger, reports *report.Registry, units Units, run Runner, pools *db.Pools) *Server {
	return &Server{cfg: cfg, log: log, reports: reports, units: units, run: run, pools: pools, now: time.Now, cache: map[string]cached{}, checked: map[string][]string{}}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", s.health)
	mux.HandleFunc("GET /reports", s.auth(s.list))
	mux.HandleFunc("POST /reports/{id}/run", s.auth(s.runReport))
	mux.HandleFunc("GET /units", s.auth(s.listUnits))
	mux.HandleFunc("GET /units/{id}/afdeling", s.auth(s.afdeling))
	return mux
}

type apiError struct {
	status  int
	code    string
	message string
}

func (e *apiError) Error() string { return e.code + ": " + e.message }

func fail(status int, code, msg string) *apiError { return &apiError{status, code, msg} }

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, e *apiError) {
	writeJSON(w, e.status, map[string]any{"error": map[string]string{"code": e.code, "message": e.message}})
}

func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	want := sha256.Sum256([]byte(s.cfg.Key))
	return func(w http.ResponseWriter, r *http.Request) {
		got := sha256.Sum256([]byte(r.Header.Get("X-DOD-Gate-Key")))
		if subtle.ConstantTimeCompare(want[:], got[:]) != 1 {
			writeErr(w, fail(401, "GATE_UNAUTHORIZED", "Permintaan ke dod-gate tidak dikenali."))
			return
		}
		next(w, r)
	}
}

// health: status and where the gate points (host:port/db), never the account.
func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"status": "ok", "version": Version, "master": s.cfg.Master.Addr() + "/" + s.cfg.MasterDB, "pt": s.cfg.PT.Addr(), "hostMap": s.cfg.HostMap}
	if s.pools != nil {
		n, inUse, max := s.pools.Stats()
		out["pools"], out["connectionsInUse"], out["maxConnections"] = n, inUse, max
		out["connectionRetries"] = s.pools.Retries()
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	if err := s.run(ctx, s.cfg.MasterDB, func(tx pgx.Tx) error { _, err := tx.Exec(ctx, "SELECT 1"); return err }); err != nil {
		out["status"], out["masterError"] = "degraded", "master DOPIMS tidak terjangkau"
		s.log.Warn("health: master unreachable", "err", err)
		writeJSON(w, http.StatusServiceUnavailable, out)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type reportInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Module      string `json:"module"`
	Description string `json:"description"`
	MaxDays     int    `json:"maxDays"`
}

func (s *Server) maxDays(r report.Report) int {
	if r.MaxDays() < s.cfg.MaxDays {
		return r.MaxDays()
	}
	return s.cfg.MaxDays
}

func (s *Server) list(w http.ResponseWriter, _ *http.Request) {
	out := []reportInfo{}
	for _, r := range s.reports.All() {
		out = append(out, reportInfo{r.ID(), r.Name(), r.Module(), r.Description(), s.maxDays(r)})
	}
	writeJSON(w, http.StatusOK, map[string]any{"reports": out})
}

type runBody struct {
	BU       string `json:"bu"`
	DateFrom string `json:"dateFrom"`
	DateTo   string `json:"dateTo"`
	Afdeling string `json:"afdeling"`
	Page     int    `json:"page"`
	PageSize int    `json:"pageSize"`
	User     string `json:"user"` // DOD username, for the log only
	// Divisions: ms_division ids the user may see in this BU (an afdeling-level DOD scope); empty = the whole BU.
	Divisions []string `json:"divisions"`
	// Detail: the rows under one row (only for a report.Detailer).
	Detail bool `json:"detail"`
	// DetailKey: which rows under a group row (letters, digits and dashes).
	DetailKey string `json:"detailKey"`
}

const maxPageSize = 10000

var detailKeyRe = regexp.MustCompile(`^[a-z0-9-]{0,40}$`)

func (s *Server) runReport(w http.ResponseWriter, r *http.Request) {
	started := s.now()
	rep, ok := s.reports.Get(r.PathValue("id"))
	if !ok {
		writeErr(w, fail(404, "REPORT_NOT_FOUND", "Laporan tidak dikenal."))
		return
	}
	var b runBody
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&b); err != nil {
		writeErr(w, fail(400, "VALIDATION_ERROR", "Permintaan laporan tidak valid."))
		return
	}
	p, page, size, e := s.params(rep, b)
	if e != nil {
		writeErr(w, e)
		return
	}
	buID, _ := strconv.ParseInt(b.BU, 10, 64)
	var allowed map[int64]bool
	if len(b.Divisions) > 0 {
		allowed = map[int64]bool{}
		for _, d := range b.Divisions {
			id, err := strconv.ParseInt(d, 10, 64)
			if err != nil {
				writeErr(w, fail(400, "VALIDATION_ERROR", "Permintaan laporan tidak valid."))
				return
			}
			allowed[id] = true
		}
	}
	res, dbName, hit, e := s.execute(r.Context(), rep, buID, p, allowed)
	ms := s.now().Sub(started).Milliseconds()
	if e != nil {
		s.log.Info("report", "report", rep.ID(), "bu", b.BU, "user", b.User, "from", b.DateFrom, "to", b.DateTo, "status", e.code, "ms", ms)
		writeErr(w, e)
		return
	}
	s.log.Info("report", "report", rep.ID(), "bu", b.BU, "db", dbName, "user", b.User, "from", b.DateFrom, "to", b.DateTo, "rows", len(res.Rows), "cached", hit, "status", "ok", "ms", ms)

	total := len(res.Rows)
	lo := min((page-1)*size, total)
	hi := min(lo+size, total)
	writeJSON(w, http.StatusOK, map[string]any{
		"report":     reportInfo{rep.ID(), rep.Name(), rep.Module(), rep.Description(), s.maxDays(rep)},
		"columns":    res.Columns,
		"rows":       res.Rows[lo:hi],
		"groups":     res.Groups,
		"total":      res.Total,
		"notes":      res.Notes,
		"summary":    res.Summary,
		"drill":      res.Drill,
		"groupLabel": res.GroupLabel,
		"detail":     res.Detail,
		"export":     res.Export,
		"page":       map[string]int{"page": page, "pageSize": size, "totalRows": total},
		"period":     map[string]string{"from": p.From.Format(time.DateOnly), "to": p.To.Format(time.DateOnly)},
		"meta":       map[string]any{"database": dbName, "target": s.target(dbName), "durationMs": ms, "cached": hit},
	})
}

func (s *Server) listUnits(w http.ResponseWriter, r *http.Request) {
	list, err := s.units.List(r.Context())
	if err != nil {
		writeErr(w, s.sourceError(err, "master"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"units": list})
}

func (s *Server) afdeling(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, fail(400, "BU_REQUIRED", "Pilih satu BU."))
		return
	}
	u, err := s.units.Unit(r.Context(), id)
	switch {
	case errors.Is(err, route.ErrUnknownBU):
		writeErr(w, fail(404, "BU_UNKNOWN", "BU tidak dikenal di master DOPIMS."))
		return
	case errors.Is(err, route.ErrNoDatabase):
		writeErr(w, fail(409, "BU_UNAVAILABLE", "BU ini tidak tersedia: perusahaannya tidak punya database transaksi DOPIMS."))
		return
	case err != nil:
		writeErr(w, s.sourceError(err, "master"))
		return
	}
	out := []map[string]string{}
	for _, d := range u.Divisions {
		out = append(out, map[string]string{"id": strconv.FormatInt(d.ID, 10), "divisionId": strconv.FormatInt(d.DivisionID, 10), "code": d.Code, "name": d.Name})
	}
	writeJSON(w, http.StatusOK, map[string]any{"bu": map[string]string{"id": strconv.FormatInt(u.ID, 10), "code": u.Code, "name": u.Name}, "afdeling": out})
}

func (s *Server) target(dbName string) string {
	if s.pools != nil {
		return s.pools.Target(dbName)
	}
	return dbName
}

func (s *Server) params(rep report.Report, b runBody) (report.Params, int, int, *apiError) {
	var p report.Params
	if _, err := strconv.ParseInt(b.BU, 10, 64); err != nil || strings.TrimSpace(b.BU) == "" {
		return p, 0, 0, fail(400, "BU_REQUIRED", "Pilih satu BU.")
	}
	from, err1 := time.Parse(time.DateOnly, b.DateFrom)
	to, err2 := time.Parse(time.DateOnly, b.DateTo)
	if err1 != nil || err2 != nil {
		return p, 0, 0, fail(400, "PERIOD_INVALID", "Periode harus berupa tanggal (YYYY-MM-DD).")
	}
	if to.Before(from) {
		return p, 0, 0, fail(400, "PERIOD_INVALID", "Tanggal akhir sebelum tanggal awal.")
	}
	if days := int(to.Sub(from).Hours()/24) + 1; days > s.maxDays(rep) {
		return p, 0, 0, fail(400, "PERIOD_TOO_LONG", fmt.Sprintf("Periode laporan ini paling panjang %d hari.", s.maxDays(rep)))
	}
	p.From, p.To = from, to
	if b.Detail {
		if _, ok := rep.(report.Detailer); !ok {
			return p, 0, 0, fail(400, "DETAIL_UNSUPPORTED", "Laporan ini tidak punya rincian per baris.")
		}
		p.Detail = true
		if !detailKeyRe.MatchString(b.DetailKey) {
			return p, 0, 0, fail(400, "VALIDATION_ERROR", "Permintaan laporan tidak valid.")
		}
		p.DetailKey = b.DetailKey
	}
	if a := strings.TrimSpace(b.Afdeling); a != "" {
		id, err := strconv.ParseInt(a, 10, 64)
		if err != nil {
			return p, 0, 0, fail(400, "AFDELING_INVALID", "Afdeling tidak dikenal.")
		}
		p.Division = id
	}
	page, size := b.Page, b.PageSize
	if page < 1 {
		page = 1
	}
	if size < 1 || size > maxPageSize {
		size = 1000
	}
	return p, page, size, nil
}

func (s *Server) execute(ctx context.Context, rep report.Report, buID int64, p report.Params, allowed map[int64]bool) (*report.Result, string, bool, *apiError) {
	u, err := s.units.Unit(ctx, buID)
	switch {
	case errors.Is(err, route.ErrUnknownBU):
		return nil, "", false, fail(404, "BU_UNKNOWN", "BU tidak dikenal di master DOPIMS.")
	case errors.Is(err, route.ErrNoDatabase):
		return nil, "", false, fail(409, "BU_UNAVAILABLE", "BU ini tidak tersedia: perusahaannya tidak punya database transaksi DOPIMS.")
	case err != nil:
		return nil, "", false, s.sourceError(err, "master")
	}
	if p.Division != 0 {
		d, ok := u.Division(p.Division)
		if !ok {
			return nil, u.Database, false, fail(400, "AFDELING_INVALID", "Afdeling ini bukan milik BU yang dipilih.")
		}
		if allowed != nil && !allowed[d.DivisionID] {
			return nil, u.Database, false, fail(403, "AFDELING_OUT_OF_SCOPE", "Afdeling ini di luar cakupan akses data Anda.")
		}
	} else if allowed != nil {
		// Afdeling-level scope: only the afdeling of the BU the user may see.
		for _, d := range u.Divisions {
			if allowed[d.DivisionID] {
				p.Only = append(p.Only, d.ID)
			}
		}
		if len(p.Only) == 0 {
			return nil, u.Database, false, fail(403, "AFDELING_OUT_OF_SCOPE", "Tidak ada afdeling BU ini dalam cakupan akses data Anda.")
		}
	}
	key := fmt.Sprintf("%s|%d|%s|%s|%d|%v|%v", rep.ID(), buID, p.From.Format(time.DateOnly), p.To.Format(time.DateOnly), p.Division, p.Only, p.Detail) + "|" + p.DetailKey
	if s.cfg.Cache > 0 {
		s.mu.Lock()
		c, ok := s.cache[key]
		s.mu.Unlock()
		if ok && s.now().Sub(c.at) < s.cfg.Cache {
			return c.res, c.db, true, nil
		}
	}
	var res *report.Result
	err = s.run(ctx, u.Database, func(tx pgx.Tx) error {
		if missing, err := s.missing(ctx, tx, u.Database, rep); err != nil {
			return err
		} else if len(missing) > 0 {
			return fail(409, "REPORT_DISABLED", schema.Message(missing))
		}
		var err error
		res, err = rep.Run(ctx, tx, u, p)
		return err
	})
	var ae *apiError
	if errors.As(err, &ae) {
		return nil, u.Database, false, ae
	}
	var de *report.DisabledError
	if errors.As(err, &de) {
		return nil, u.Database, false, fail(409, "REPORT_DISABLED", de.Msg)
	}
	if err != nil {
		return nil, u.Database, false, s.sourceError(err, u.Database)
	}
	if s.cfg.Cache > 0 {
		s.mu.Lock()
		for k, c := range s.cache {
			if s.now().Sub(c.at) >= s.cfg.Cache {
				delete(s.cache, k)
			}
		}
		s.cache[key] = cached{at: s.now(), res: res, db: u.Database}
		s.mu.Unlock()
	}
	return res, u.Database, false, nil
}

// missing: the report's tables/columns absent in db; a complete result is kept per database and report.
func (s *Server) missing(ctx context.Context, tx pgx.Tx, dbName string, rep report.Report) ([]string, error) {
	key := dbName + "|" + rep.ID()
	s.mu.Lock()
	m, ok := s.checked[key]
	s.mu.Unlock()
	if ok {
		return m, nil
	}
	m, err := schema.Missing(ctx, tx, rep.Needs())
	if err != nil {
		return nil, err
	}
	if len(m) > 0 {
		// Not cached: once DOPIMS grants the table the report works without a restart.
		s.log.Warn("report disabled in database", "report", rep.ID(), "db", dbName, "missing", strings.Join(m, ", "))
		return m, nil
	}
	s.mu.Lock()
	s.checked[key] = m
	s.mu.Unlock()
	return m, nil
}

func (s *Server) sourceError(err error, where string) *apiError {
	var pe *pgconn.PgError
	switch {
	case errors.Is(err, db.ErrBusy):
		return fail(503, "GATE_BUSY", "Server laporan sedang sibuk. Coba beberapa saat lagi.")
	case errors.Is(err, context.DeadlineExceeded) || errors.As(err, &pe) && pe.Code == "57014":
		s.log.Warn("report timeout", "where", where)
		return fail(504, "REPORT_TIMEOUT", "Laporan terlalu lama diproses. Persingkat periode atau pilih satu afdeling.")
	case errors.As(err, &pe) && pe.Code == "42501":
		s.log.Error("permission denied", "where", where, "detail", pe.Message)
		return fail(503, "SOURCE_UNAVAILABLE", "Akun laporan belum diberi akses ke data DOPIMS ini. Hubungi admin DOD.")
	default:
		s.log.Error("source error", "where", where, "err", err)
		return fail(503, "SOURCE_UNAVAILABLE", "Data DOPIMS tidak dapat dibaca saat ini. Coba beberapa saat lagi.")
	}
}
