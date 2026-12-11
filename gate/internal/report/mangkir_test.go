package report

import (
	"testing"

	"dod/gate/internal/route"
)

func TestMangkirOrderFlagAndNames(t *testing.T) {
	u := unit()
	u.Employees[7] = route.Employee{NIK: "N7", Name: "Ani"}
	raw := []mangkirRow{
		{emp: 8, budiv: 12, mk: 4, hari: 30, terakhir: "2026-09-25", berturut: 3, mulai: "2026-09-14"},
		{emp: 7, budiv: 11, mk: 5, hari: 35, terakhir: "2026-09-12", berturut: 5, mulai: "2026-09-08"},
		{emp: 9, budiv: 11, mk: 1, dmk: 2, hari: 20, terakhir: "2026-10-01", berturut: 3, mulai: "2026-09-29"},
	}
	res := mangkirResult(u, raw, 5)
	a, b, c := res.Rows[0], res.Rows[1], res.Rows[2]
	if a["pekerja"] != "N7 · Ani" || a["tanda"] != "MANGKIR ≥ 5 HARI BERTURUT" || a["kandidat_phk"] != int64(1) {
		t.Fatalf("row 0: %v", a)
	}
	// Equal runs: more MK first.
	if b["employee_workinfo_id"] != "8" || c["employee_workinfo_id"] != "9" || c["pekerja"] != "#9" {
		t.Fatalf("order: %v / %v", b, c)
	}
	if res.Total["mk"] != int64(10) || res.Total["kandidat_phk"] != int64(1) || res.Total["pekerja_n"] != int64(3) {
		t.Fatalf("total: %v", res.Total)
	}
}

func TestHKPekerjaMovedAndDerived(t *testing.T) {
	u := unit()
	u.AttCodes[1] = route.AttendanceCode{Code: "HD"}
	u.AttCodes[2] = route.AttendanceCode{Code: "MG"}
	u.AttCodes[3] = route.AttendanceCode{Code: "MK"}
	raw := []hkPekerjaRow{
		{budiv: 11, emp: 7, code: -1, n: 30, kat: "Tenaga Kerja", hk: 23},
		{budiv: 11, emp: 7, code: 1, n: 23},
		{budiv: 11, emp: 7, code: 2, n: 5},
		{budiv: 11, emp: 7, code: 3, n: 2},
		{budiv: 11, emp: 8, code: -1, n: 10, hk: 10},
		{budiv: 11, emp: 8, code: 1, n: 10},
		{budiv: 12, emp: 8, code: -1, n: 3, hk: 3},
		{budiv: 12, emp: 8, code: 1, n: 3},
	}
	res := hkPekerjaResult(u, raw)
	if len(res.Rows) != 3 {
		t.Fatalf("rows: %d", len(res.Rows))
	}
	var w7 Row
	moved := 0
	for _, r := range res.Rows {
		if r["employee_workinfo_id"] == "7" {
			w7 = r
		}
		if r["tanda"] == "PINDAH AFDELING" {
			moved++
		}
	}
	if w7["hari_kerja"] != int64(25) || w7["mangkir"] != int64(2) || w7["pct_hadir"] != 92.0 || w7["libur"] != int64(5) {
		t.Fatalf("worker 7: %v", w7)
	}
	if moved != 2 || res.Total["absensi"] != int64(43) {
		t.Fatalf("moved %d total %v", moved, res.Total)
	}
}
