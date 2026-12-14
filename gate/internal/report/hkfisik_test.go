package report

import (
	"testing"

	"dod/gate/internal/route"
)

func TestHKFisikResult(t *testing.T) {
	u := route.NewUnitForTest(1, "BU", "db", []route.Division{{ID: 10, Code: "01"}, {ID: 20, Code: "02"}},
		map[int64]route.Block{100: {ID: 100, Code: "A01", DivisionID: 10, PlantedHa: 20}, 200: {ID: 200, Code: "B01", DivisionID: 20, PlantedHa: 30}})
	u.JobCodes[7] = "1013005"
	acc := map[hfKey]*hfVal{
		{100, 7}: {ha: 5, qty: 9, hk: 2, haSD: 15, qtySD: 20, hkSD: 6},
		{200, 7}: {ha: 3, hk: 1, haSD: 3, hkSD: 1},
	}

	res := HKFisik().(hkFisik).result(u, acc, 1.5)
	if len(res.Rows) != 2 || res.Rows[0]["blok"] != "A01" || res.Rows[0]["afdeling"] != "01" || res.Rows[0]["luas_blok"] != 20.0 || res.Rows[0]["pekerjaan"] != "1013005" {
		t.Fatalf("rows = %v", res.Rows)
	}
	if res.Total["hk"] != 3.0 || res.Total["ha_sd"] != 18.0 || res.Total["qty"] != 9.0 {
		t.Fatalf("total = %v", res.Total)
	}
	if len(res.Groups) != 2 || len(res.Notes) != 3 {
		t.Fatalf("groups %d notes %d (want 2 groups; definition, qty, unknown blocks)", len(res.Groups), len(res.Notes))
	}

	jjk := HKFisikJanjangKosong().(hkFisik).result(u, map[hfKey]*hfVal{}, 0)
	for _, c := range jjk.Columns {
		if c.ID == "qty" || c.ID == "qty_sd" {
			t.Fatal("janjang kosong must not show qty")
		}
	}
	if jjk.Rows == nil {
		t.Fatal("an empty result has an empty list of rows, not null")
	}
}
