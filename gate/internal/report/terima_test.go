package report

import (
	"testing"

	"dod/gate/internal/route"
)

func TestTerimaSelisihSortasiAndFlags(t *testing.T) {
	u := unit()
	u.BUCodes[1] = "SAM-1"
	u.Grading[50] = route.GradingParam{ID: 50, Code: "Matang", Name: "Matang", UOM: "JJG", Order: 1}
	u.Grading[51] = route.GradingParam{ID: 51, Name: "Mentah", UOM: "JJG", Order: 2}
	u.Grading[52] = route.GradingParam{ID: 52, Name: "Brondolan", UOM: "KG", Order: 0}
	u.Grading[53] = route.GradingParam{ID: 53, Code: "Kotor", Name: "Kotor", UOM: "JJG", Order: 3}                    // never filled: no column
	u.Grading[54] = route.GradingParam{ID: 54, Code: "TangkaiPanjang", Name: "Tangkai Panjang", UOM: "JJG", Order: 4} // core: always a column
	bu, wbDate := int64(1), "2026-11-02"
	res := terimaResult(u, []terimaRow{
		// Sorted, janjang equal, netto 3% above estimasi.
		{id: 1, budiv: 11, no: "SPB-1", wb: "WB-1", wbTgl: &wbDate, wbBU: &bu, tgl: "2026-11-02", netto: f(1030), kgEst: f(1000), jjg: 100, jjgSPB: 100, brd: 20, nSortasi: 1,
			qty: map[int64]float64{50: 95, 51: 5, 52: 19}},
		// Sorted twice, 2 janjang more than SPB, netto 20% below estimasi.
		{id: 2, budiv: 11, no: "SPB-2", tgl: "2026-11-02", netto: f(800), kgEst: f(1000), jjg: 48, jjgSPB: 48, nSortasi: 2,
			qty: map[int64]float64{50: 50, 53: 0}},
		// Dummy SPB: no ticket (no estimasi), not sorted.
		{id: 3, budiv: 12, no: "SPB-3", tgl: "2026-11-03", netto: f(500), jjg: 0, qty: map[int64]float64{}},
	}, 10)

	ids := map[string]bool{}
	for _, c := range res.Columns {
		ids[c.ID] = true
	}
	if !ids["sortasi_50_pct"] || !ids["sortasi_51_pct"] || !ids["sortasi_52_qty"] || ids["sortasi_53_pct"] || !ids["sortasi_54_pct"] {
		t.Fatalf("columns: %v", ids)
	}
	r1, r2, r3 := res.Rows[0], res.Rows[1], res.Rows[2]
	if r1["bu_timbang"] != "SAM-1" || r1["selisih_kg"] != 30.0 || r1["selisih_pct"] != 3.0 || r1["janjang_sortasi"] != 100.0 || r1["sortasi_50_pct"] != 95.0 || r1["sortasi_52_qty"] != 19.0 || r1["sortasi_54_pct"] != 0.0 || r1["tanda"] != "" {
		t.Fatalf("row 1: %v", r1)
	}
	if r2["selisih_janjang"] != 2.0 || r2["tanda"] != "SELISIH KG > 10%, SORTASI GANDA, SELISIH JANJANG" {
		t.Fatalf("row 2: %v", r2)
	}
	if r3["tanda"] != "BELUM SORTASI" || r3["selisih_kg"] != nil || r3["janjang_sortasi"] != nil || r3["sortasi_50_pct"] != nil {
		t.Fatalf("row 3: %v", r3)
	}
	tot := res.Total
	// Selisih % only over SPB with estimasi: (30 − 200) ÷ 2000; mutu over janjang sortasi 150.
	if tot["netto"] != 2330.0 || tot["selisih_kg"] != -170.0 || tot["selisih_pct"] != -8.5 || tot["janjang_sortasi"] != 150.0 || tot["sortasi"] != int64(3) {
		t.Fatalf("total: %v", tot)
	}
	if v := tot["sortasi_50_pct"].(float64); v < 96.66 || v > 96.67 {
		t.Fatalf("total matang: %v", v)
	}
	if len(res.Groups) != 2 || res.Groups[1].Total["selisih_pct"] != nil {
		t.Fatalf("groups: %+v", res.Groups)
	}
	if len(res.Notes) != 3 {
		t.Fatalf("notes: %v", res.Notes)
	}
}
