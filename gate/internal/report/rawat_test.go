package report

import (
	"testing"

	"dod/gate/internal/route"
)

func TestRawatRotasiBahanAndTotals(t *testing.T) {
	u := unit()
	u.Blocks[101] = route.Block{ID: 101, Code: "A01", DivisionID: 11, PlantedHa: 20}
	u.Materials["GLY"] = route.Material{Name: "GLIFOSAT", UOM: "LTR"}
	i := func(v int64) *int64 { return &v }
	res := rawatResult(u, []rawatRow{
		{block: i(101), act: i(1), budiv: 12, code: "1010002", name: "SEMPROT PIRINGAN", hari: 2, awal: "2026-11-02", akhir: "2026-11-09", ha: 10, qty: 10, hk: 4,
			bahan: map[string]float64{"GLY": 6.5, "X9": 1}},
		{block: i(101), act: i(2), budiv: 11, code: "1001001", name: "TUNAS POKOK", hari: 1, awal: "2026-11-03", akhir: "2026-11-03", ha: 5, qty: 600, hk: 2, bahan: map[string]float64{}},
		{block: i(999), act: i(1), budiv: 12, code: "1010002", name: "SEMPROT PIRINGAN", hari: 1, awal: "2026-11-04", akhir: "2026-11-04", ha: 3, qty: 3, hk: 1, bahan: map[string]float64{"GLY": 2}},
	})
	ids := map[string]Column{}
	for _, c := range res.Columns {
		ids[c.ID] = c
	}
	if ids["bahan_GLY"].Label != "GLIFOSAT" || ids["bahan_GLY"].Unit != "ltr" || ids["bahan_X9"].Label != "X9" {
		t.Fatalf("columns: %v", res.Columns)
	}
	// Block afdeling from the master (11), not the activity's (12).
	r0 := res.Rows[0]
	if r0["afdeling"] != "01" || r0["kegiatan"] != "1001001 TUNAS POKOK" || r0["rotasi"] != 0.25 || r0["bahan_GLY"] != nil {
		t.Fatalf("row 0: %v", r0)
	}
	r1 := res.Rows[1]
	if r1["rotasi"] != 0.5 || r1["bahan_GLY"] != 6.5 || r1["n_bahan"] != int64(2) || r1["_bahan_total"] != 7.5 || r1["ha_per_hk"] != 2.5 {
		t.Fatalf("row 1: %v", r1)
	}
	if r2 := res.Rows[2]; r2["afdeling"] != "02" || r2["blok"] != "#999" || r2["rotasi"] != nil {
		t.Fatalf("unknown block: %v", r2)
	}
	tot := res.Total
	if tot["ha"] != 18.0 || tot["hk"] != int64(7) || tot["hari"] != int64(4) || tot["bahan_GLY"] != 8.5 || tot["qty"] != nil {
		t.Fatalf("total: %v", tot)
	}
	if len(res.Notes) != 3 {
		t.Fatalf("notes: %v", res.Notes)
	}
}
