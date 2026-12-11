package report

import (
	"testing"

	"dod/gate/internal/route"
)

func TestHeadcountOnePerPersonAndMoves(t *testing.T) {
	u := route.NewUnitForTest(1, "SAM-1", "db", []route.Division{{ID: 11, DivisionID: 501, Code: "01"}}, nil)
	u.EmpTypes[1] = "Karyawan Tetap"
	u.Employees[1] = route.Employee{NIK: "A", EmployeeID: 100, Join: "2020-01-01", DivisionID: 501, TypeID: 1}
	// Same person, newer workinfo: counts once (the newer one).
	u.Employees[2] = route.Employee{NIK: "A2", EmployeeID: 100, Join: "2024-01-01", DivisionID: 501, TypeID: 1}
	u.Employees[3] = route.Employee{NIK: "B", EmployeeID: 101, Join: "2021-01-01", Term: "2026-11-13", DivisionID: 501, TypeID: 1}
	u.Employees[4] = route.Employee{NIK: "C", EmployeeID: 102, Join: "2026-11-21", DivisionID: 501, TypeID: 1}
	u.Employees[5] = route.Employee{NIK: "D", EmployeeID: 103, Join: "2022-01-01", Term: "2026-11-05", DivisionID: 501, TypeID: 1}
	res := headcountResult(u, map[int64]string{3: "Pengembangan Karir"}, "2026-11-01", "2026-12-01", "2026-10-31", "2026-11-30", nil)
	tot := res.Total
	if tot["hc_awal"] != int64(3) || tot["hc_akhir"] != int64(2) || tot["masuk"] != int64(1) || tot["keluar"] != int64(2) || tot["keluar_phk"] != int64(1) || tot["keluar_lain"] != int64(1) {
		t.Fatalf("total: %v", tot)
	}
	if tot["turnover_pct"] != 80.0 {
		t.Fatalf("turnover: %v", tot["turnover_pct"])
	}
	if res.Rows[0]["karyawan_id"] != "hc" || res.Rows[0]["afdeling"] != "01" || res.Rows[0]["jenis"] != "Karyawan Tetap" {
		t.Fatalf("first row: %v", res.Rows[0])
	}
}
