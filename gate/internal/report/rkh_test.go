package report

import (
	"testing"

	"dod/gate/internal/route"
)

func TestRKHJoinFlagsAndTotals(t *testing.T) {
	u := unit()
	u.Blocks[101] = route.Block{ID: 101, Code: "A01", DivisionID: 11}
	u.Blocks[102] = route.Block{ID: 102, Code: "B02", DivisionID: 12}
	i := func(v int64) *int64 { return &v }
	acts := map[int64]rkhName{7: {"P01", "Semprot"}, 8: {"H01", "Panen"}}
	mods := map[int64]string{1: "PERAWATAN", 2: "PANEN"}
	raw := []rkhRow{
		// Planned and done, 50% of the hectares.
		{tgl: "2026-11-02", block: i(101), act: i(7), modul: i(1), nRKH: i(1), haR: f(10), qtyR: f(100), hkR: i(4), haB: f(5), qtyB: f(60), hkB: i(3)},
		// Planned only, afdeling 02.
		{tgl: "2026-11-02", block: i(102), act: i(7), modul: i(1), nRKH: i(2), haR: f(8), qtyR: f(80), hkR: i(2)},
		// Done without RKH, unknown activity name.
		{tgl: "2026-11-01", block: i(101), act: i(9), modul: i(1), haB: f(1), qtyB: f(3), hkB: i(1)},
		// Harvest exactly as planned.
		{tgl: "2026-11-02", block: i(101), act: i(8), modul: i(2), nRKH: i(1), haR: f(4), qtyR: f(1000), hkR: i(2), haB: f(4), qtyB: f(1000), hkB: i(2)},
	}
	res := rkhResult(u, raw, acts, mods, nil, 80)
	if len(res.Rows) != 4 || res.Rows[0]["modul"] != "PANEN" || res.Rows[0]["tanda"] != "" || res.Rows[0]["ha_pct"] != 100.0 {
		t.Fatalf("rows: %v", res.Rows)
	}
	by := map[string]Row{}
	for _, r := range res.Rows {
		by[r["tgl"].(string)+r["blok"].(string)+r["kegiatan"].(string)] = r
	}
	r1 := by["2026-11-02A01P01 Semprot"]
	if r1["tanda"] != "REALISASI < 80% HA" || r1["ha_pct"] != 50.0 || r1["qty_pct"] != 60.0 || r1["hk_pct"] != 75.0 {
		t.Fatalf("row 1: %v", r1)
	}
	if r := by["2026-11-02B02P01 Semprot"]; r["tanda"] != "TIDAK TEREALISASI" || r["afdeling"] != "02" || r["ha_pct"] != 0.0 {
		t.Fatalf("planned only: %v", r)
	}
	if r := by["2026-11-01A01#9"]; r["tanda"] != "TANPA RKH, KEGIATAN TANPA NAMA" || r["ha_pct"] != nil {
		t.Fatalf("no RKH: %v", r)
	}
	tot := res.Total
	if tot["ha_rencana"] != 22.0 || tot["ha_realisasi"] != 10.0 || tot["hk_rencana"] != int64(8) || tot["hk_realisasi"] != int64(6) || tot["qty_rencana"] != nil {
		t.Fatalf("total: %v", tot)
	}
	if v := tot["ha_pct"].(float64); v < 45.45 || v > 45.46 {
		t.Fatalf("total ha%%: %v", v)
	}
	// Afdeling filter 01: the plan-only row of afdeling 02 drops out.
	if res := rkhResult(u, raw, acts, mods, map[int64]bool{11: true}, 80); len(res.Rows) != 3 {
		t.Fatalf("filtered: %d", len(res.Rows))
	}
}
