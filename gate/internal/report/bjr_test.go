package report

import (
	"testing"
	"time"

	"dod/gate/internal/route"
)

func TestBJRFlagsScopeAndRatios(t *testing.T) {
	u := unit()
	u.Blocks[101] = route.Block{ID: 101, Code: "E22", DivisionID: 11}
	u.Blocks[102] = route.Block{ID: 102, Code: "K20", DivisionID: 12}
	i := func(v int64) *int64 { return &v }
	f := func(v float64) *float64 { return &v }
	raw := []bjrRow{
		{block: 101, period: 202609, hasBJR: true, kgBJR: 29.22, jml: 541, brd: 701, total: 15808.02, periodLalu: i(202608), bjrLalu: f(20.574637),
			jjgPanen: 548, tiket: 50, netto: 14500.08, jjgTimbang: 548},
		{block: 102, period: 202610, jjgPanen: 2049, tiket: 59, netto: 34163, jjgTimbang: 2049},
		{block: 102, period: 202611, hasBJR: true, kgBJR: 15.35, jml: 1971, brd: 1436, total: 30254.85, periodLalu: i(202609), bjrLalu: f(20),
			jjgPanen: 1966, tiket: 57, netto: 34112, jjgTimbang: 1966},
		{block: 102, period: 202609, hasBJR: true, kgBJR: 45, jml: 10, total: 450},
	}
	res := bjrResult(u, raw, []int64{11, 12}, BJR{Min: 3, Max: 40, UbahPct: 20})
	if len(res.Rows) != 4 {
		t.Fatalf("rows: %d", len(res.Rows))
	}
	e22 := res.Rows[0]
	if e22["blok"] != "E22" || e22["tanda"] != "PERUBAHAN > 20%" || e22["perubahan_pct"].(float64) < 42.01 || e22["perubahan_pct"].(float64) > 42.03 {
		t.Fatalf("E22: %v", e22)
	}
	byPer := map[string]Row{}
	for _, r := range res.Rows[1:] {
		byPer[r["period"].(string)] = r
	}
	if byPer["202610"]["tanda"] != "TANPA BJR" || byPer["202610"]["kg_bjr"] != nil || byPer["202610"]["bjr_timbang"] == nil {
		t.Fatalf("K20 202610: %v", byPer["202610"])
	}
	if byPer["202611"]["tanda"] != "PERUBAHAN > 20%" || byPer["202609"]["tanda"] != "BJR TIDAK WAJAR" {
		t.Fatalf("K20 flags: %v / %v", byPer["202611"]["tanda"], byPer["202609"]["tanda"])
	}
	if res.Total["jjg_panen"] != int64(4563) || res.Total["kg_bjr"] == nil {
		t.Fatalf("total: %v", res.Total)
	}
	// Afdeling 01 only: the BJR-only row of K20 (afdeling 02, no harvest) is left out.
	only := bjrResult(u, raw, []int64{11}, BJR{Min: 3, Max: 40, UbahPct: 20})
	if len(only.Rows) != 3 {
		t.Fatalf("scoped rows: %d", len(only.Rows))
	}
}

func TestMonthSpan(t *testing.T) {
	d := func(s string) time.Time { x, _ := time.Parse("2006-01-02", s); return x }
	a, b, p1, p2 := monthSpan(Params{From: d("2026-09-15"), To: d("2026-11-03")})
	if a != d("2026-09-01") || b != d("2026-12-01") || p1 != 202609 || p2 != 202611 {
		t.Fatalf("%v %v %d %d", a, b, p1, p2)
	}
}
