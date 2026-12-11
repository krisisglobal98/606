package report

import (
	"testing"

	"dod/gate/internal/route"
)

func TestAlatClassifyBundleAndNoProgramme(t *testing.T) {
	u := unit()
	u.Tools[1] = route.Tool{Item: "Helm", Category: "APD"}
	u.Tools[2] = route.Tool{Item: "Egrek", Category: "Alat Kerja"}
	u.Tools[3] = route.Tool{Item: "Sepatu", Category: "APD"}
	raw := []alatRow{
		// 2026-11-02 afd 01: complete, partial (Sepatu missing), unchecked, without tools, extra check capped.
		{id: 1, budiv: 11, tgl: "2026-11-02", emp: 7, wajib: []int64{1, 2}, cek: []int64{1, 2}, anyCheck: true},
		{id: 2, budiv: 11, tgl: "2026-11-02", emp: 8, wajib: []int64{1, 2, 3}, cek: []int64{1, 2}, anyCheck: true, nik: "N8", name: "Budi"},
		{id: 3, budiv: 11, tgl: "2026-11-02", emp: 9, wajib: []int64{1}, anyCheck: false},
		{id: 4, budiv: 11, tgl: "2026-11-02", emp: 10},
		{id: 5, budiv: 11, tgl: "2026-11-02", emp: 11, wajib: []int64{2}, cek: []int64{2, 3}, anyCheck: true},
		// 2026-11-01 afd 02: tools but no check at all in the afdeling (no check programme).
		{id: 6, budiv: 12, tgl: "2026-11-01", emp: 12, wajib: []int64{1, 2}},
		{id: 7, budiv: 12, tgl: "2026-11-01", emp: 13, wajib: []int64{3}},
	}
	res := alatResult(u, raw, 90)
	tot := res.Total
	want := map[string]int64{"hadir": 7, "hadir_beralat": 6, "tanpa_alat": 1, "alat_wajib": 10, "alat_tercek": 5, "apd_wajib": 6, "apd_tercek": 2,
		"lengkap": 2, "sebagian": 1, "tidak_dicek": 3}
	for k, v := range want {
		if tot[k] != v {
			t.Fatalf("total %s = %v, want %d (%v)", k, tot[k], v, tot)
		}
	}
	if tot["kepatuhan_pct"] != 50.0 {
		t.Fatalf("kepatuhan: %v", tot["kepatuhan_pct"])
	}
	// Rows: afd 01 → unchecked + partial workers, lengkap bundle (2), tanpa alat bundle; afd 02 → one no-programme row.
	if len(res.Rows) != 5 {
		for _, r := range res.Rows {
			t.Log(r["afdeling"], r["tgl"], r["pekerja"], r["tanda"])
		}
		t.Fatalf("rows: %d", len(res.Rows))
	}
	var partial Row
	for _, r := range res.Rows {
		if r["tanda"] == "SEBAGIAN" {
			partial = r
		}
	}
	if partial == nil || partial["pekerja"] != "N8 · Budi" || partial["alat_tidak_tercek"] != "Sepatu" || partial["apd_tercek"] != int64(1) {
		t.Fatalf("partial: %v", partial)
	}
	last := res.Rows[len(res.Rows)-1]
	if last["afdeling"] != "02" || last["pekerja"] != "Tidak dicek (hari tanpa program cek) (2 pekerja)" || last["tidak_dicek"] != int64(2) {
		t.Fatalf("no-programme row: %v", last)
	}
	if len(res.Notes) != 3 {
		t.Fatalf("notes: %v", res.Notes)
	}
}
