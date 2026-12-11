package report

import (
	"testing"

	"dod/gate/internal/route"
)

func TestPupukPlanRealisationPerItem(t *testing.T) {
	u := unit()
	u.Blocks[101] = route.Block{ID: 101, Code: "A01", DivisionID: 11, PlantedHa: 20, TotalStand: 2600}
	u.Blocks[102] = route.Block{ID: 102, Code: "B02", DivisionID: 12, PlantedHa: 10, TotalStand: 1300}
	u.Materials["UREA"] = route.Material{Name: "UREA", UOM: "KG"}
	i := func(v int64) *int64 { return &v }
	s := func(v string) *string { return &v }
	raw := []pupukRow{
		// Planned 2000, done 1800 kg.
		{block: i(101), act: i(5), item: s("UREA"), budiv: i(11), hari: i(2), ha: f(20), hk: i(4), ren: f(2000), real: f(1800), code: "1013002", name: "PENABURAN PUPUK"},
		// Done without plan.
		{block: i(102), act: i(5), item: s("UREA"), budiv: i(12), hari: i(1), ha: f(10), hk: i(2), real: f(1300), code: "1013002", name: "PENABURAN PUPUK"},
		// Planned, never done (no block activity).
		{block: i(102), act: i(5), item: s("GLY"), ren: f(50), code: "1013002", name: "PENABURAN PUPUK"},
		// Worked without any material line.
		{block: i(101), act: i(6), budiv: i(11), hari: i(1), ha: f(5), hk: i(1)},
	}
	res := pupukResult(u, raw, 3, nil)
	if len(res.Rows) != 3 || res.Rows[0]["bahan"] != "GLY" || res.Rows[1]["bahan"] != "UREA (kg)" {
		t.Fatalf("rows: %v", res.Rows)
	}
	if r := res.Rows[0]; r["tanda"] != "TIDAK TEREALISASI" || r["realisasi_pct"] != 0.0 || r["per_pokok"] != nil || r["afdeling"] != "02" {
		t.Fatalf("plan only: %v", r)
	}
	if r := res.Rows[1]; r["realisasi_pct"] != 90.0 || r["per_pokok"] != 0.692308 || r["per_ha"] != 90.0 || r["tanda"] != "" {
		t.Fatalf("urea A01: %v", r)
	}
	if r := res.Rows[2]; r["tanda"] != "TANPA RENCANA" || r["realisasi_pct"] != nil || r["per_ha"] != 130.0 {
		t.Fatalf("urea B02: %v", r)
	}
	var urea Group
	for _, g := range res.Groups {
		if g.Key == "UREA" {
			urea = g
		}
	}
	// Realisation % only over planned rows: 1800 ÷ 2000; per ha over every realised block: 3100 ÷ 30.
	if urea.Total["jml_realisasi"] != 3100.0 || urea.Total["realisasi_pct"] != 90.0 || urea.Total["hk"] != int64(6) {
		t.Fatalf("urea group: %v", urea.Total)
	}
	if v := urea.Total["per_ha"].(float64); v < 103.33 || v > 103.34 {
		t.Fatalf("urea per ha: %v", v)
	}
	if len(res.Total) != 0 || res.GroupLabel != "Bahan" || len(res.Notes) != 4 {
		t.Fatalf("total/notes: %v %v", res.Total, res.Notes)
	}
	// Afdeling filter 01: the plan-only row in afdeling 02 drops out, realised rows were filtered in SQL.
	if res := pupukResult(u, raw, 0, map[int64]bool{11: true}); len(res.Rows) != 2 {
		t.Fatalf("filtered: %d", len(res.Rows))
	}
}
