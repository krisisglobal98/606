package report

import "testing"

func TestTransferChecks(t *testing.T) {
	n := func(v float64) *float64 { return &v }
	raw := []transferRow{
		{id: 1, budiv: 11, tgl: "2026-08-03", spb: "SPB/7", ref: "FINSM1", jjg: 10, brd: 8, jjgOri: 10, brdOri: 8, nTujuan: 6, tglTujuan: "2026-08-07", nettoTujuan: n(0)},
		{id: 3, budiv: 11, tgl: "2026-08-04", spb: "SPB/8", ref: "SPB/2", jjg: 1, jjgOri: 1, nTujuan: 2, tglTujuan: "2026-08-04", nettoTujuan: n(500), detailTujuan: true,
			nAsal: 1, tglAsal: "2026-08-01", nettoAsal: n(10)},
		{id: 2, budiv: 11, tgl: "2026-09-11", spb: "SPB/4", ref: "SPB/2", jjg: 25, brd: 3, jjgOri: 30, brdOri: 3, jjgSisa: 4,
			nTujuan: 1, tglTujuan: "2026-09-11", nettoTujuan: n(1200), nAsal: 1, tglAsal: "2026-09-11", nettoAsal: n(900)},
	}
	res := transferResult(unit(), raw)
	a, c, b := res.Rows[0], res.Rows[1], res.Rows[2]
	if c["tanda"] != "SPB TUJUAN GANDA" || c["netto_tujuan"] != 500.0 {
		t.Fatalf("duplicate with details: %v", c)
	}
	if a["tanda"] != "SPB ASAL TIDAK DITEMUKAN, SPB TUJUAN GANDA" || a["netto_tujuan"] != nil || a["tgl_spb_tujuan"] != "2026-08-07" {
		t.Fatalf("row 0: %v", a)
	}
	if b["tanda"] != "TIDAK KONSISTEN" || b["netto_asal"] != 900.0 || b["transfer"] != "SPB/2 → SPB/4" {
		t.Fatalf("row 1: %v", b)
	}
	if res.Total["janjang"] != int64(36) || res.Total["transfer_n"] != int64(3) || len(res.Notes) != 2 {
		t.Fatalf("total %v notes %v", res.Total, res.Notes)
	}
}
