package report

import (
	"testing"

	"dod/gate/internal/route"
)

func TestHadirCodesAndDerived(t *testing.T) {
	u := unit()
	u.AttCodes[1] = route.AttendanceCode{Code: "HD", Name: "HADIR"}
	u.AttCodes[2] = route.AttendanceCode{Code: "MG", Name: "MINGGU"}
	u.AttCodes[3] = route.AttendanceCode{Code: "SKM", Name: "SAKIT"}
	raw := []hadirRow{
		{tgl: "2026-11-02", budiv: 11, code: -1, n: 10, pekerja: 10, hk: 8, hka: 8, hkp: 8, mandor: 1},
		{tgl: "2026-11-02", budiv: 11, code: 1, n: 8},
		{tgl: "2026-11-02", budiv: 11, code: 3, n: 1},
		{tgl: "2026-11-02", budiv: 11, code: 99, n: 1},
		{tgl: "2026-11-01", budiv: 11, code: -1, n: 5, pekerja: 5},
		{tgl: "2026-11-01", budiv: 11, code: 2, n: 5},
	}
	res := hadirResult(u, raw)
	if len(res.Rows) != 2 || res.Rows[0]["tgl"] != "2026-11-01" {
		t.Fatalf("rows: %v", res.Rows)
	}
	sun, mon := res.Rows[0], res.Rows[1]
	if sun["k_MG"] != int64(5) || sun["hari_kerja"] != int64(0) || sun["pct_hadir"] != nil || sun["k_HD"] != int64(0) {
		t.Fatalf("sunday: %v", sun)
	}
	if mon["k_HD"] != int64(8) || mon["sakit"] != int64(1) || mon["k_#99"] != int64(1) || mon["pct_hadir"] != 80.0 {
		t.Fatalf("monday: %v", mon)
	}
	if res.Total["absensi"] != int64(15) || res.Total["pct_hadir"] != 80.0 || res.Total["hk"] != 8.0 {
		t.Fatalf("total: %v", res.Total)
	}
	ids := map[string]bool{}
	for _, c := range res.Columns {
		ids[c.ID] = true
	}
	if !ids["k_HD"] || !ids["k_MG"] || !ids["k_SKM"] || ids["k_CT"] || len(res.Notes) != 2 {
		t.Fatalf("columns %v notes %v", ids, res.Notes)
	}
}
