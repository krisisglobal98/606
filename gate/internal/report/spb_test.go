package report

import (
	"testing"

	"dod/gate/internal/route"
)

func TestSPBSharesWeightsOverBlocks(t *testing.T) {
	u := route.NewUnitForTest(1, "SAM-1", "db", []route.Division{{ID: 11, DivisionID: 501, Code: "01"}}, nil)
	u.Blocks[101] = route.Block{ID: 101, Code: "E20", DivisionID: 11}
	f := func(v float64) *float64 { return &v }
	raw := []spbRow{
		{id: 1, budiv: 11, no: "S1", tgl: "2026-11-02", netto: f(3000), bruto: f(5000), tarra: f(2000), block: 101, tiket: 2, jjg: 100, jjgPanen: 100, kgEst: f(1500), jjgSPB: 150},
		{id: 1, budiv: 11, no: "S1", tgl: "2026-11-02", netto: f(3000), bruto: f(5000), tarra: f(2000), block: 0, tanpa: 1, jjg: 50, jjgSPB: 150},
		{id: 2, budiv: 11, no: "S2", tgl: "2026-11-02", netto: f(0), block: 0, jjgSPB: 0},
	}
	res := spbResult(u, raw)
	if len(res.Rows) != 3 || res.Total["spb"] != int64(2) || res.Total["netto"] != 3000.0 || res.Total["bruto"] != 5000.0 {
		t.Fatalf("total: %v", res.Total)
	}
	e20 := res.Rows[0]
	if e20["blok"] != "E20" || e20["netto"] != 2000.0 || e20["spb"] != int64(1) || e20["tanda"] != "" {
		t.Fatalf("E20: %v", e20)
	}
	if r := res.Rows[1]; r["blok"] != "TANPA BLOK" || r["netto"] != 1000.0 || r["spb"] != int64(0) || r["tanda"] != "SELISIH JANJANG" {
		t.Fatalf("tanpa blok: %v", r)
	}
	if r := res.Rows[2]; r["spb"] != int64(1) || r["tanda"] != "TANPA TIKET, NETTO ≤ 0" {
		t.Fatalf("dummy SPB: %v", r)
	}
}
