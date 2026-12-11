package report

import (
	"testing"

	"dod/gate/internal/route"
)

func TestAnomaliOneRowPerKindAndOtherBUNik(t *testing.T) {
	u := route.NewUnitForTest(1, "SAM-1", "db", []route.Division{{ID: 11, DivisionID: 501, Code: "01"}}, nil)
	u.AttCodes[7] = route.AttendanceCode{Code: "hd"}
	u.Employees[100] = route.Employee{NIK: "A", Name: "Ani"}
	raw := []anomaliRow{
		{id: 20, tgl: "2026-09-02", budiv: 11, emp: 100, code: 7, flags: [6]bool{false, true, false, true, false, false}},
		{id: 10, tgl: "2026-09-02", budiv: 11, emp: 0, code: 7, flags: [6]bool{true, false, true, false, false, false}},
		{id: 30, tgl: "2026-09-01", budiv: 11, emp: 200, flags: [6]bool{false, false, false, false, false, true}},
	}
	res := anomaliResult(u, raw, map[int64]string{200: "B"})
	if len(res.Rows) != 5 || res.Total["n"] != int64(5) {
		t.Fatalf("rows: %v", res.Rows)
	}
	want := [][3]string{{"2026-09-01", "PULANG_SEBELUM_MASUK", "30"}, {"2026-09-02", "DUPLIKAT", "20"}, {"2026-09-02", "HD_TANPA_JAM", "10"},
		{"2026-09-02", "JAM_MASUK_JANGGAL", "20"}, {"2026-09-02", "PEKERJA_KOSONG", "10"}}
	for i, w := range want {
		r := res.Rows[i]
		if r["tgl"] != w[0] || r["anomali"] != w[1] || r["absensi_id"] != w[2] {
			t.Fatalf("row %d: %v", i, r)
		}
	}
	if res.Rows[0]["nik"] != "B" || res.Rows[1]["nik"] != "A" || res.Rows[1]["nama"] != "Ani" || res.Rows[1]["kode"] != "HD" || res.Rows[4]["nik"] != "" {
		t.Fatalf("labels: %v", res.Rows)
	}
}
