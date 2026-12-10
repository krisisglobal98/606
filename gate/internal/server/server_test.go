package server

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"dod/gate/internal/config"
	"dod/gate/internal/report"
	"dod/gate/internal/route"
)

const key = "kkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkk"

type fakeReport struct {
	runs int
	err  error
}

func (*fakeReport) ID() string           { return "fake" }
func (*fakeReport) Name() string         { return "Fake" }
func (*fakeReport) Module() string       { return "Test" }
func (*fakeReport) Description() string  { return "" }
func (*fakeReport) MaxDays() int         { return 31 }
func (*fakeReport) Needs() []report.Need { return nil }
func (r *fakeReport) Run(_ context.Context, _ pgx.Tx, u *route.Unit, p report.Params) (*report.Result, error) {
	r.runs++
	if r.err != nil {
		return nil, r.err
	}
	cols := []report.Column{{ID: "afdeling", Type: "text"}, {ID: "n", Type: "int", Sum: true}}
	var rows []report.Row
	for _, id := range p.DivisionIDs(u) {
		d, _ := u.Division(id)
		rows = append(rows, report.Row{"afdeling": d.Code, "n": int64(1)})
	}
	t, _ := report.Totals(cols, rows, "", "")
	return &report.Result{Columns: cols, Rows: rows, Total: t}, nil
}

type units map[int64]*route.Unit

func (u units) List(context.Context) ([]route.UnitInfo, error) {
	return []route.UnitInfo{{ID: "1", Code: "SAM-1", Name: "SAM-1", Database: "dor_apims_sam"}}, nil
}

func (u units) Unit(_ context.Context, id int64) (*route.Unit, error) {
	switch id {
	case 404:
		return nil, route.ErrUnknownBU
	case 409:
		return nil, route.ErrNoDatabase
	}
	return u[id], nil
}

func setup(t *testing.T) (*httptest.Server, *fakeReport, *Server) {
	cfg, err := config.Parse(func(k string) string {
		return map[string]string{"DOD_GATE_KEY": key, "DOD_GATE_PG_USER": "dodmin", "DOD_GATE_PG_PASSWORD": "pw"}[k]
	}, "test")
	if err != nil {
		t.Fatal(err)
	}
	fr := &fakeReport{}
	u := route.NewUnitForTest(1, "SAM-1", "dor_apims_sam", []route.Division{{ID: 11, DivisionID: 901, Code: "01"}, {ID: 12, DivisionID: 902, Code: "02"}}, nil)
	run := func(ctx context.Context, db string, fn func(pgx.Tx) error) error {
		if db == "dor_apims_master" {
			return nil // health: the master answers
		}
		return fn(nil)
	}
	s := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), report.NewRegistry(fr), units{1: u}, run, nil)
	s.checked["dor_apims_sam|fake"] = []string{} // schema already checked
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return ts, fr, s
}

func call(t *testing.T, ts *httptest.Server, k, body string) (int, map[string]any) {
	req, _ := http.NewRequest("POST", ts.URL+"/reports/fake/run", strings.NewReader(body))
	req.Header.Set("X-DOD-Gate-Key", k)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func code(out map[string]any) string {
	e, _ := out["error"].(map[string]any)
	s, _ := e["code"].(string)
	return s
}

func TestKeyRequired(t *testing.T) {
	ts, fr, _ := setup(t)
	if st, out := call(t, ts, "wrong", `{"bu":"1","dateFrom":"2026-11-01","dateTo":"2026-11-30"}`); st != 401 || code(out) != "GATE_UNAUTHORIZED" {
		t.Fatalf("%d %v", st, out)
	}
	if fr.runs != 0 {
		t.Fatal("report ran without the key")
	}
}

func TestValidation(t *testing.T) {
	ts, fr, _ := setup(t)
	for body, want := range map[string]string{
		`{"dateFrom":"2026-11-01","dateTo":"2026-11-30"}`:                          "BU_REQUIRED",
		`{"bu":"SAM-1","dateFrom":"2026-11-01","dateTo":"2026-11-30"}`:             "BU_REQUIRED",
		`{"bu":"1","dateFrom":"01-11-2026","dateTo":"2026-11-30"}`:                 "PERIOD_INVALID",
		`{"bu":"1","dateFrom":"2026-11-30","dateTo":"2026-11-01"}`:                 "PERIOD_INVALID",
		`{"bu":"1","dateFrom":"2026-10-01","dateTo":"2026-11-30"}`:                 "PERIOD_TOO_LONG",
		`{"bu":"1","dateFrom":"2026-11-01","dateTo":"2026-11-30","x":1}`:           "VALIDATION_ERROR",
		`{"bu":"404","dateFrom":"2026-11-01","dateTo":"2026-11-30"}`:               "BU_UNKNOWN",
		`{"bu":"409","dateFrom":"2026-11-01","dateTo":"2026-11-30"}`:               "BU_UNAVAILABLE",
		`{"bu":"1","dateFrom":"2026-11-01","dateTo":"2026-11-30","afdeling":"99"}`: "AFDELING_INVALID",
	} {
		if st, out := call(t, ts, key, body); st < 400 || code(out) != want {
			t.Errorf("%s → %d %v, want %s", body, st, out, want)
		}
	}
	if fr.runs != 0 {
		t.Fatal("report ran on an invalid request")
	}
}

func TestRunPageAndCache(t *testing.T) {
	ts, fr, s := setup(t)
	st, out := call(t, ts, key, `{"bu":"1","dateFrom":"2026-11-01","dateTo":"2026-11-30","pageSize":1}`)
	if st != 200 || len(out["rows"].([]any)) != 1 || out["page"].(map[string]any)["totalRows"].(float64) != 2 {
		t.Fatalf("%d %v", st, out)
	}
	if out["total"].(map[string]any)["n"].(float64) != 2 {
		t.Fatalf("total over every page: %v", out["total"])
	}
	// Same report, BU and period within the cache time: not queried again; another afdeling is.
	call(t, ts, key, `{"bu":"1","dateFrom":"2026-11-01","dateTo":"2026-11-30","page":2,"pageSize":1}`)
	if fr.runs != 1 {
		t.Fatalf("runs %d", fr.runs)
	}
	_, out = call(t, ts, key, `{"bu":"1","dateFrom":"2026-11-01","dateTo":"2026-11-30","afdeling":"12"}`)
	if fr.runs != 2 || len(out["rows"].([]any)) != 1 {
		t.Fatalf("afdeling filter: runs %d %v", fr.runs, out["rows"])
	}
	s.now = func() time.Time { return time.Now().Add(2 * time.Minute) }
	call(t, ts, key, `{"bu":"1","dateFrom":"2026-11-01","dateTo":"2026-11-30"}`)
	if fr.runs != 3 {
		t.Fatalf("expired cache: runs %d", fr.runs)
	}
}

func TestHealthShowsTargetsNotCredentials(t *testing.T) {
	ts, _, _ := setup(t)
	res, err := http.Get(ts.URL + "/health")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(b), `"master":"127.0.0.1:5432/dor_apims_master"`) || strings.Contains(string(b), "dodmin") || strings.Contains(string(b), "pw") {
		t.Fatalf("%d %s", res.StatusCode, b)
	}
}

func TestAfdelingScope(t *testing.T) {
	ts, fr, _ := setup(t)
	// Scope limited to division 902 (afdeling 02): only its rows, and afdeling 01 is refused.
	_, out := call(t, ts, key, `{"bu":"1","dateFrom":"2026-11-01","dateTo":"2026-11-30","divisions":["902"]}`)
	if rows := out["rows"].([]any); len(rows) != 1 || rows[0].(map[string]any)["afdeling"] != "02" {
		t.Fatalf("scoped rows: %v", out)
	}
	if st, out := call(t, ts, key, `{"bu":"1","dateFrom":"2026-11-01","dateTo":"2026-11-30","afdeling":"11","divisions":["902"]}`); st != 403 || code(out) != "AFDELING_OUT_OF_SCOPE" {
		t.Fatalf("%d %v", st, out)
	}
	if st, out := call(t, ts, key, `{"bu":"1","dateFrom":"2026-11-01","dateTo":"2026-11-30","divisions":["999"]}`); st != 403 || code(out) != "AFDELING_OUT_OF_SCOPE" {
		t.Fatalf("%d %v", st, out)
	}
	if fr.runs != 1 {
		t.Fatalf("runs %d", fr.runs)
	}
}

func TestReportDisabledByRun(t *testing.T) {
	ts, fr, _ := setup(t)
	fr.err = &report.DisabledError{Msg: "Laporan ini belum bisa dijalankan: x"}
	st, out := call(t, ts, key, `{"bu":"1","dateFrom":"2026-11-01","dateTo":"2026-11-30"}`)
	if st != 409 || code(out) != "REPORT_DISABLED" {
		t.Fatalf("%d %v", st, out)
	}
	if e := out["error"].(map[string]any); e["message"] != "Laporan ini belum bisa dijalankan: x" {
		t.Fatalf("message: %v", e)
	}
}
