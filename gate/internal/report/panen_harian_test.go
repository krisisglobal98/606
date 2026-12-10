package report

import (
	"strings"
	"testing"

	"dod/gate/internal/route"
)

func f(v float64) *float64 { return &v }
func p(v int32) *int32     { return &v }

func unit() *route.Unit {
	u := route.NewUnitForTest(1, "SAM-1", "dor_apims_sam",
		[]route.Division{{ID: 11, Code: "01"}, {ID: 12, Code: "02"}},
		map[int64]route.Block{101: {ID: 101, Code: "A01"}, 102: {ID: 102, Code: "B02"}})
	return u
}

func TestPanenHarianRowsTotalsAndBJRFallback(t *testing.T) {
	res := panenHarianResult(unit(), []panenRow{
		{tgl: "2026-11-02", budiv: 12, block: 102, tiket: 3, janjang: 100, brondolan: 10.1, kgBJR: f(15), period: p(202611), kgEstimasi: f(1500)},
		{tgl: "2026-11-01", budiv: 11, block: 101, tiket: 2, janjang: 50, brondolan: 5.2, kgBJR: f(10), period: p(202610), kgEstimasi: f(500)},
		{tgl: "2026-11-01", budiv: 11, block: 999, tiket: 1, janjang: 20, brondolan: 0.1},
	})
	if len(res.Rows) != 3 || res.Rows[0]["blok"] != "#999" || res.Rows[1]["blok"] != "A01" || res.Rows[2]["afdeling"] != "02" {
		t.Fatalf("order/labels: %v", res.Rows)
	}
	if res.Rows[1]["bjr_period_note"] != "BJR bulan 2026-10" || res.Rows[1]["bjr_period"] != "2026-10" || res.Rows[2]["bjr_period_note"] != nil {
		t.Fatalf("fallback flag: %v", res.Rows)
	}
	if res.Rows[0]["kg_estimasi"] != nil {
		t.Fatal("no BJR: kg estimasi must stay empty")
	}
	tot := res.Total
	if tot["tiket"] != int64(6) || tot["janjang"] != int64(170) || tot["brondolan_kg"] != 15.4 || tot["kg_estimasi"] != 2000.0 {
		t.Fatalf("total: %v", tot)
	}
	// BJR of the total: kg ÷ janjang of rows with BJR (2000 / 150), not the average of 10 and 15.
	if tot["kg_bjr"] != Round(2000.0/150, 6) {
		t.Fatalf("total BJR: %v", tot["kg_bjr"])
	}
	if len(res.Groups) != 2 || res.Groups[0].Label != "01" || res.Groups[0].Total["janjang"] != int64(70) || res.Groups[0].Total["kg_bjr"] != 10.0 {
		t.Fatalf("groups: %+v", res.Groups)
	}
	if len(res.Notes) != 2 || !strings.Contains(res.Notes[0], "1 baris tanpa BJR") || !strings.Contains(res.Notes[1], "1 baris memakai BJR bulan terakhir") {
		t.Fatalf("notes: %v", res.Notes)
	}
}

func TestPanenHarianSQLKeepsIndexConditions(t *testing.T) {
	for _, must := range []string{"h.is_deleted = false", "m.is_deleted = false", "businessunitdivision_id = ANY($1::bigint[])", "h.transdate >= $2::date AND h.transdate < $3::date"} {
		if !strings.Contains(panenHarianSQL, must) {
			t.Errorf("SQL lost %q", must)
		}
	}
}
