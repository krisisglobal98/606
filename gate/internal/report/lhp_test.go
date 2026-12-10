package report

import (
	"testing"

	"dod/gate/internal/route"
)

func TestLHPRatiosFromSumsAndDistinctHK(t *testing.T) {
	u := unit()
	u.Blocks[101] = route.Block{ID: 101, Code: "A01", DivisionID: 11, PlantedHa: 10, ProductiveStand: 1300}
	u.Blocks[102] = route.Block{ID: 102, Code: "A02", DivisionID: 11, PlantedHa: 20, ProductiveStand: 2600}
	u.Fruit[900] = route.FruitQuality{ID: 900, Code: "BM", Name: "Buah Mentah"}
	ha5, ha10 := 5.0, 10.0
	res := lhpResult(u, []lhpRow{
		// A01: 5 of 10 ha harvested → 650 productive palms in the harvested part; 130 janjang → AKP 20%.
		{tgl: "2026-11-02", budiv: 11, block: 101, tiket: 4, pemanen: 2, tph: 3, jjg: 130, brd: 26, kotor: 1, tidakRapi: 2, tiketGrad: 2, jjgGrad: 50, ha: &ha5, mutu: map[int64]float64{900: 5}, bjr: f(20), period: p(202611)},
		// A02: same harvester (emp 1) also works here on the same day.
		{tgl: "2026-11-02", budiv: 11, block: 102, tiket: 2, pemanen: 1, tph: 2, jjg: 70, brd: 14, tiketGrad: 0, jjgGrad: 0, ha: &ha10, mutu: map[int64]float64{}, bjr: f(10), period: p(202610)},
	}, []lhpHK{{"2026-11-02", 11, 1}, {"2026-11-02", 11, 2}})

	r0 := res.Rows[0]
	if r0["blok_id"] != "101" {
		t.Fatalf("blok_id: %v", r0["blok_id"])
	}
	if r0["akp_pct"] != 20.0 || r0["kg_estimasi"] != 2600.0 || r0["kg_per_hk"] != 1300.0 || r0["kg_per_ha"] != 520.0 || r0["brondolan_pct"] != 1.0 {
		t.Fatalf("row ratios: %v", r0)
	}
	if r0["mutu_900_pct"] != 10.0 || r0["tph_kotor_pct"] != 25.0 || r0["tph_tidak_rapi_pct"] != 50.0 {
		t.Fatalf("row quality: %v", r0)
	}
	if res.Rows[1]["bjr_note"] != "BJR bulan 2026-10" || res.Rows[1]["mutu_900_pct"] != nil {
		t.Fatalf("second row: %v", res.Rows[1])
	}
	tot := res.Total
	// HK: 2 distinct harvesters that day, not 3 (one worked in both blocks).
	if tot["hk"] != int64(2) || tot["kg_estimasi"] != 3300.0 || tot["kg_per_hk"] != 1650.0 || tot["janjang"] != int64(200) {
		t.Fatalf("total: %v", tot)
	}
	// AKP total: 200 janjang ÷ (650 + 1300) palms.
	if v, _ := tot["akp_pct"].(float64); v < 10.25 || v > 10.26 {
		t.Fatalf("total AKP: %v", tot["akp_pct"])
	}
	if tot["bjr"] != 16.5 || tot["luas_panen_ha"] != 15.0 || tot["ha_per_hk"] != 7.5 || tot["mutu_900_pct"] != 10.0 {
		t.Fatalf("total ratios: %v", tot)
	}
	if len(res.Groups) != 1 || res.Groups[0].Total["hk"] != int64(2) || len(res.Drill) != 3 {
		t.Fatalf("groups/drill: %+v %v", res.Groups, res.Drill)
	}
	// The ratio formulas the drilldown uses point at fields that exist on every row.
	for _, c := range res.Columns {
		if c.Num == "" {
			continue
		}
		for _, r := range res.Rows {
			if _, ok := r[c.Num]; !ok {
				t.Fatalf("%s: row has no %s", c.ID, c.Num)
			}
			if _, ok := r[c.Den]; !ok {
				t.Fatalf("%s: row has no %s", c.ID, c.Den)
			}
		}
	}
}
