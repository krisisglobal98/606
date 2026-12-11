package report

import (
	"testing"

	"dod/gate/internal/route"
)

func TestTaksasiAccuracyFlagsAndTotals(t *testing.T) {
	u := unit()
	u.Blocks[101] = route.Block{ID: 101, Code: "A01", DivisionID: 11, ProductiveStand: 1000}
	u.Blocks[102] = route.Block{ID: 102, Code: "B02", DivisionID: 12, ProductiveStand: 2000}
	s := func(v string) *string { return &v }
	i := func(v int64) *int64 { return &v }
	res := taksasiResult(u, []taksasiRow{
		// AKP 10% of 1000 palms = 100 janjang; 95 harvested next day → 95%.
		{id: 1, tgl: "2026-11-02", budiv: 11, block: 101, akp: f(10), tglPanen: s("2026-11-03"), jjgPanen: i(95), kgBJR: f(20), period: p(202611)},
		// 5% of 2000 = 100; 130 harvested → 130%, BJR of October.
		{id: 2, tgl: "2026-11-02", budiv: 12, block: 102, akp: f(5), tglPanen: s("2026-11-04"), jjgPanen: i(130), kgBJR: f(10), period: p(202610)},
		// Not harvested within the window.
		{id: 3, tgl: "2026-11-03", budiv: 11, block: 101, akp: f(4), kgBJR: f(20), period: p(202611)},
		// AKP 0 but harvested.
		{id: 4, tgl: "2026-11-04", budiv: 11, block: 101, akp: f(0), tglPanen: s("2026-11-05"), jjgPanen: i(10)},
	}, [2]float64{80, 120})
	r := map[string]Row{}
	for _, x := range res.Rows {
		r[x["taksasi_id"].(string)] = x
	}
	if r["1"]["jjg_taksasi"] != 100.0 || r["1"]["kg_taksasi"] != 2000.0 || r["1"]["kg_realisasi"] != 1900.0 || r["1"]["akurasi_pct"] != 95.0 || r["1"]["tanda"] != "" {
		t.Fatalf("row 1: %v", r["1"])
	}
	if r["2"]["akurasi_pct"] != 130.0 || r["2"]["tanda"] != "AKURASI > 120%" || r["2"]["bjr_note"] != "BJR bulan 2026-10" {
		t.Fatalf("row 2: %v", r["2"])
	}
	if r["3"]["tanda"] != "TIDAK DIPANEN" || r["3"]["akurasi_pct"] != nil || r["3"]["jjg_realisasi"] != int64(0) || r["3"]["kg_realisasi"] != nil {
		t.Fatalf("row 3: %v", r["3"])
	}
	if r["4"]["tanda"] != "TAKSASI NOL" || r["4"]["kg_taksasi"] != nil {
		t.Fatalf("row 4: %v", r["4"])
	}
	tot := res.Total
	// Taksasi 100 + 100 + 40 + 0 = 240; realisasi 235 → 97.9%; AKP 240 ÷ 5000 palms.
	if tot["jjg_taksasi"] != 240.0 || tot["jjg_realisasi"] != int64(235) || tot["akp_pct"] != 4.8 {
		t.Fatalf("total: %v", tot)
	}
	if v := tot["akurasi_pct"].(float64); v < 97.91 || v > 97.92 {
		t.Fatalf("total akurasi: %v", v)
	}
	if len(res.Groups) != 2 || len(res.Notes) != 2 {
		t.Fatalf("groups/notes: %v %v", res.Groups, res.Notes)
	}
}
