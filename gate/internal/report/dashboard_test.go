package report

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"dod/gate/internal/route"
)

// fakeReport answers with a fixed total per month (keyed by YYYY-MM), or an error.
type fakeReport struct {
	id    string
	total map[string]Row
	rows  []Row
	err   error
}

func (f fakeReport) ID() string          { return f.id }
func (f fakeReport) Name() string        { return f.id }
func (f fakeReport) Module() string      { return "x" }
func (f fakeReport) Description() string { return "" }
func (f fakeReport) MaxDays() int        { return 366 }
func (f fakeReport) Needs() []Need       { return nil }
func (f fakeReport) Run(_ context.Context, _ pgx.Tx, _ *route.Unit, p Params) (*Result, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &Result{Total: f.total[p.From.Format("2006-01")], Rows: f.rows}, nil
}

func TestDashMonths(t *testing.T) {
	d := func(s string) time.Time { x, _ := time.Parse("2006-01-02", s); return x }
	m := dashMonths(Params{From: d("2026-09-15"), To: d("2026-11-02")})
	if len(m) != 3 || m[0][0].Format("2006-01-02") != "2026-09-01" || m[2][1].Format("2006-01-02") != "2026-11-30" {
		t.Fatalf("months: %v", m)
	}
}

func TestDashboardTotalsAndMissing(t *testing.T) {
	reg := NewRegistry(
		fakeReport{id: "panen-harian", total: map[string]Row{"2026-10": {"janjang": int64(100), "kg_estimasi": 1500.0}, "2026-11": {"janjang": int64(50), "kg_estimasi": 700.0}}},
		fakeReport{id: "sortasi", total: map[string]Row{"2026-10": {"mentah": 2.0, "total_janjang": 100.0, "pct_mentah": 2.0}, "2026-11": {"mentah": 6.0, "total_janjang": 100.0, "pct_mentah": 6.0}}},
		fakeReport{id: "approval", rows: []Row{{"umur_hari": int64(40)}, {"umur_hari": int64(3)}}},
		fakeReport{id: "closing", err: &DisabledError{Msg: "tingkat BU"}},
	)
	d := func(s string) time.Time { x, _ := time.Parse("2006-01-02", s); return x }
	res, err := Dashboard{Reports: reg}.Run(context.Background(), nil, unit(), Params{From: d("2026-10-01"), To: d("2026-11-30")})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Rows) != 2 || res.Rows[1]["janjang"] != int64(50) || res.Rows[0]["approval_30"] != int64(1) || res.Rows[0]["status_payroll"] != "-" {
		t.Fatalf("rows: %v", res.Rows)
	}
	if res.Total["janjang"] != int64(150) || res.Total["pct_mentah"] != 4.0 || res.Total["_sortasi_mentah"] != nil {
		t.Fatalf("total: %v", res.Total)
	}
	found := false
	for _, n := range res.Notes {
		if n == "KPI Status closing kosong: tingkat BU" {
			found = true
		}
	}
	if !found {
		t.Fatalf("notes: %v", res.Notes)
	}
}
