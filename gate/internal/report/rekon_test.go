package report

import "testing"

func TestRekonStagesFlagsAndTotals(t *testing.T) {
	res := rekonResult(unit(), []rekonRow{
		// All carried, weighed and sorted; netto 5% above estimasi.
		{tgl: "2026-11-02", budiv: 11, tiket: 10, jjg: 100, kgEst: 1000, jjgBJR: 100, tiketSPB: 10, jjgPanenSPB: 100, jjgSPB: 100,
			tiketTimbang: 10, kgEstTimbang: 1000, nettoSelisih: 1050, nettoAll: 1050, jjgSortasi: 100},
		// 2 tickets left, SPB has 3 janjang more, netto 20% below, 1 ticket not sorted.
		{tgl: "2026-11-01", budiv: 11, tiket: 5, jjg: 50, kgEst: 500, jjgBJR: 50, tiketSPB: 3, jjgPanenSPB: 30, jjgSPB: 33,
			tiketTimbang: 3, kgEstTimbang: 300, nettoSelisih: 240, nettoAll: 240, jjgSortasi: 33, tiketBelumSortasi: 1},
		// Nothing carried yet.
		{tgl: "2026-11-03", budiv: 12, tiket: 2, jjg: 20, kgEst: 200, jjgBJR: 20},
	}, 24, 10)
	if len(res.Rows) != 3 || res.Rows[0]["tgl"] != "2026-11-01" || res.Rows[2]["afdeling"] != "02" {
		t.Fatalf("order: %v", res.Rows)
	}
	r0, r1, r2 := res.Rows[0], res.Rows[1], res.Rows[2]
	if r0["tiket_belum_spb"] != int64(2) || r0["selisih_jjg_panen_spb"] != int64(3) || r0["selisih_pct"] != -20.0 ||
		r0["tanda"] != "BELUM SPB, SELISIH JJG SPB, SELISIH KG > 10%, BELUM SORTASI" {
		t.Fatalf("row 0: %v", r0)
	}
	if r1["tanda"] != "" || r1["selisih_kg"] != 50.0 || r1["selisih_pct"] != 5.0 {
		t.Fatalf("row 1: %v", r1)
	}
	if r2["tanda"] != "BELUM SPB" || r2["selisih_kg"] != nil || r2["selisih_pct"] != nil {
		t.Fatalf("row 2: %v", r2)
	}
	tot := res.Total
	// Selisih over the weighed tickets: (50 − 60) ÷ 1300.
	if tot["tiket"] != int64(17) || tot["tiket_belum_spb"] != int64(4) || tot["netto_alokasi"] != 1290.0 || tot["selisih_kg"] != -10.0 {
		t.Fatalf("total: %v", tot)
	}
	if v := tot["selisih_pct"].(float64); v > -0.769 || v < -0.770 {
		t.Fatalf("total pct: %v", v)
	}
	if res.Notes[2] != "SPB tanpa tiket: 24 (tidak ikut rekonsiliasi)." {
		t.Fatalf("notes: %v", res.Notes)
	}
}
