package report

import (
	"testing"

	"dod/gate/internal/route"
)

func TestPemanenRowsGroupsAndRatios(t *testing.T) {
	u := unit()
	u.Fruit[900] = route.FruitQuality{ID: 900, Code: "BM", Name: "Buah Mentah"}
	ha2, ha3 := 2.0, 3.0
	kgA, kgB := 1000.0, 2000.0
	res := pemanenResult(u, []pemanenRow{
		{tgl: "2026-11-02", emp: 1, budiv: 11, block: 101, tiket: 3, jjg: 60, brd: 20, jjgGrad: 20, kg: &kgA, jjgBJR: 60, mutu: map[int64]float64{900: 2}, ha: &ha2, name: "Budi", nik: "N1", gangID: 7, gang: "PANEN1"},
		{tgl: "2026-11-03", emp: 1, budiv: 11, block: 101, tiket: 2, jjg: 100, brd: 40, jjgGrad: 0, kg: &kgB, jjgBJR: 100, mutu: map[int64]float64{}, ha: &ha3, name: "Budi", nik: "N1", gangID: 7, gang: "PANEN1"},
		{tgl: "2026-11-02", emp: 2, budiv: 12, block: 102, tiket: 1, jjg: 10, brd: 1, name: "", gangID: 0, gang: ""},
	})
	if len(res.Rows) != 3 || res.Rows[0]["kemandoran"] != "PANEN1" || res.Rows[0]["blok"] != "A01" || res.Rows[2]["kemandoran"] != "Tanpa kemandoran" || res.Rows[2]["pemanen"] != "#2" {
		t.Fatalf("rows: %v", res.Rows)
	}
	tot := res.Total
	// 3 HK, 2 people; kg/HK over the HK that have kg: 3000 ÷ 3; ha/HK 5 ÷ 3.
	if tot["hk"] != int64(3) || tot["pemanen_jumlah"] != int64(2) || tot["kg_estimasi"] != 3000.0 || tot["kg_per_hk"] != 1000.0 {
		t.Fatalf("total: %v", tot)
	}
	if v := tot["ha_per_hk"].(float64); v < 1.666 || v > 1.667 {
		t.Fatalf("ha/HK: %v", v)
	}
	// Quality over the graded janjang only: 2 of 20.
	if tot["mutu_900_pct"] != 10.0 || tot["brondolan_pct"] != 2.033333 {
		t.Fatalf("quality/brondolan: %v %v", tot["mutu_900_pct"], tot["brondolan_pct"])
	}
	if len(res.Groups) != 2 || res.Groups[0].Label != "PANEN1" || res.Groups[0].Total["hk"] != int64(2) || res.Groups[0].Total["pemanen_jumlah"] != int64(1) {
		t.Fatalf("groups: %+v", res.Groups)
	}
	if len(res.Drill) != 4 || res.Drill[0] != "kemandoran" || res.Drill[3] != "blok" {
		t.Fatalf("drill: %v", res.Drill)
	}
	// Two blocks on one day: one HK, on the smaller block id.
	two := pemanenResult(u, []pemanenRow{{tgl: "2026-11-02", emp: 1, budiv: 11, block: 102, jjg: 5}, {tgl: "2026-11-02", emp: 1, budiv: 11, block: 101, jjg: 7}})
	if two.Total["hk"] != int64(1) || two.Total["janjang"] != int64(12) || two.Rows[0]["blok"] != "A01" || two.Rows[0]["hk"] != int64(1) || two.Rows[1]["hk"] != int64(0) {
		t.Fatalf("two blocks: %v", two.Rows)
	}
}
