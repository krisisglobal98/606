package report

import (
	"testing"
	"time"

	"dod/gate/internal/route"
)

func TestUpahRowsAndTotals(t *testing.T) {
	v := func(hk, thp float64) []float64 {
		x := make([]float64, len(upahNums))
		x[0], x[len(x)-1] = hk, thp
		return x
	}
	res := upahResult([]upahRow{
		{id: 2, year: 2026, month: 10, divisi: "AFDELING-02", status: "KHT", nik: "N2", nam: "Budi", v: v(20, 100.5)},
		{id: 1, year: 2026, month: 10, divisi: "AFDELING-01", status: "PBT", nik: "N1", nam: "Ani", v: v(23, 200.25)},
		{id: 3, year: 2026, month: 10, divisi: " ", status: "", nik: "N1", nam: "", v: v(1, 0)},
	})
	r := res.Rows
	if len(r) != 3 || r[0]["karyawan"] != "N1 · Ani" || r[0]["periode"] != "2026-10" || r[0]["hk"] != int64(23) {
		t.Fatalf("rows: %v", r)
	}
	if r[2]["divisi"] != "TANPA DIVISI" || r[2]["status"] != "-" || r[2]["karyawan"] != "N1" {
		t.Fatalf("empty fields: %v", r[2])
	}
	if res.Total["hk"] != int64(44) || res.Total["take_home_pay"] != 300.75 || res.Total["karyawan_n"] != int64(3) {
		t.Fatalf("total: %v", res.Total)
	}
}

func TestDivisionNamesOnlyWhenFiltered(t *testing.T) {
	u := route.NewUnitForTest(1, "SAM-1", "db", []route.Division{{ID: 11, Code: "01", Name: "afdeling-01"}, {ID: 12, Code: "02", Name: "AFDELING-02"}}, nil)
	day := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	if divisionNames(u, Params{From: day, To: day}) != nil {
		t.Fatal("no filter: every divisi")
	}
	if got := divisionNames(u, Params{From: day, To: day, Division: 11}); len(got) != 1 || got[0] != "AFDELING-01" {
		t.Fatalf("filter: %v", got)
	}
}

func TestPremiPanenTotalAndLabels(t *testing.T) {
	u := unit()
	u.Employees[7] = route.Employee{NIK: "N7", Name: "Ani"}
	res := premiPanenResult(u, []premiPanenRow{
		{tgl: "2026-10-01", emp: 7, block: 101, baris: 1, jjg: 66, kg: 864, pBrd: 5034, pLebih: 10, pLibur: 6},
		{tgl: "2026-10-01", emp: 8, block: 0, baris: 2, jjg: 10, kg: 0, pBrd: 100},
	})
	a, b := res.Rows[0], res.Rows[1]
	if a["blok"] != "TANPA BLOK" || a["pemanen"] != "#8" || a["premi_per_kg"] != nil {
		t.Fatalf("row 0: %v", a)
	}
	if b["pemanen"] != "N7 · Ani" || b["premi_total"] != 5050.0 {
		t.Fatalf("row 1: %v", b)
	}
	if res.Total["premi_total"] != 5150.0 || res.Total["baris"] != int64(3) {
		t.Fatalf("total: %v", res.Total)
	}
}

func TestOracleStatusAndTanpaBKM(t *testing.T) {
	cost := 499800.0
	res := oracleResult(unit(), []oracleRow{
		{id: 1, tglRespons: "2026-10-01", tglBKM: "2026-10-01", budiv: 11, linked: true, processStatus: "SUCCESS", cost: &cost, item: "I1", blok: "E20"},
		{id: 2, tglRespons: "2026-07-15", processStatus: "TEST SUCCESS"},
	})
	a, b := res.Rows[0], res.Rows[1]
	if a["status"] != "PERLU CEK" || a["tanda_bkm"] != "TANPA BKM" || a["afdeling"] != "-" || a["error_message"] != "-" || a["extended_cost"] != nil {
		t.Fatalf("perlu cek first: %v", a)
	}
	if b["status"] != "BERHASIL" || b["afdeling"] != "01" || b["tanda_bkm"] != "" || b["extended_cost"] != 499800.0 {
		t.Fatalf("berhasil: %v", b)
	}
	if res.Total["perlu_cek"] != int64(1) || res.Total["tanpa_bkm"] != int64(1) || res.Total["respons"] != int64(2) {
		t.Fatalf("total: %v", res.Total)
	}
}
