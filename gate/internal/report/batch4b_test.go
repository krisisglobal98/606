package report

import (
	"testing"
	"time"

	"dod/gate/internal/route"
)

func TestBiayaBlokDummyFinalEstimate(t *testing.T) {
	u := unit()
	f := 10.5
	res := biayaBlokResult(u, []biayaBlokRow{
		{period: "202610", block: 101, job: "J1", jobName: "Semprot", element: "M2", baris: 2, amount: 10.5, final: &f, origin: "DUMMY"},
		{period: "202610", block: 0, blockCode: "", job: "J2", element: "T1", baris: 1, amount: 0},
	})
	b, a := res.Rows[0], res.Rows[1]
	if a["blok"] != "TANPA BLOK" || a["afdeling"] != "-" || a["amount_final"] != nil || a["tanda"] != "" {
		t.Fatalf("tanpa blok: %v", a)
	}
	if b["kegiatan"] != "J1 · Semprot" || b["amount_final"] != 10.5 || b["amount_estimate"] != nil || b["tanda"] != dataUji {
		t.Fatalf("dummy: %v", b)
	}
	if res.Notes[0] != dummyNote(1) {
		t.Fatalf("dummy note first: %v", res.Notes)
	}
}

func TestBiayaKgOnlyWithProduction(t *testing.T) {
	u := unit()
	u.Blocks[101] = route.Block{ID: 101, Code: "A01", DivisionID: 11, PlantedHa: 10}
	res := biayaKgResult(u, []biayaKgRow{
		{period: "202610", block: 101, amount: 1000, kg: 50},
		{period: "202610", block: 102, amount: 500, kg: 0},
	})
	if res.Rows[1]["biaya_per_kg"] != 20.0 || res.Rows[1]["biaya_per_ha"] != 100.0 || res.Rows[0]["biaya_per_kg"] != nil {
		t.Fatalf("rows: %v", res.Rows)
	}
	// Per kg over the rows with production only; per ha over every row with an area.
	if res.Total["biaya_per_kg"] != 20.0 || res.Total["biaya_per_ha"] != 150.0 || res.Total["biaya_tanpa_produksi"] != 500.0 {
		t.Fatalf("total: %v", res.Total)
	}
}

func TestListScopes(t *testing.T) {
	u := route.NewUnitForTest(1, "SAM-1", "db", []route.Division{{ID: 11, DivisionID: 501, Code: "01", Name: "AFDELING-01"}, {ID: 12, DivisionID: 502, Code: "02", Name: "AFDELING-02"}}, nil)
	u.Employees[7] = route.Employee{NIK: "N7", Name: "Ani", DivisionID: 501}
	u.Employees[8] = route.Employee{NIK: "N8", Name: "Budi", DivisionID: 502}
	day := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	p := Params{From: day, To: day, Division: 11}
	emp := List{scope: "emp"}.keeper(u, p)
	if !emp(Row{"_emp": int64(7)}) || emp(Row{"_emp": int64(8)}) || !emp(Row{"_emp": int64(99), "nik": "N7"}) || emp(Row{"_emp": int64(99), "nik": "X"}) {
		t.Fatal("emp scope (with NIK fallback, unknown left out)")
	}
	if nik := (List{scope: "nik"}).keeper(u, p); !nik(Row{"nik": "N7"}) || nik(Row{"nik": "N8"}) {
		t.Fatal("nik scope")
	}
	if dn := (List{scope: "divname"}).keeper(u, p); !dn(Row{"divisi": " afdeling-01"}) || dn(Row{"divisi": "AFDELING-02"}) {
		t.Fatal("divname scope")
	}
	if _, err := PettyCash().Run(nil, nil, u, p); err == nil {
		t.Fatal("a BU-wide report must refuse an afdeling filter")
	} else if _, ok := err.(*DisabledError); !ok {
		t.Fatalf("refusal: %v", err)
	}
}

func TestListResultLabelsAndEmpty(t *testing.T) {
	l := Kelebihan()
	res := l.result(unit(), []Row{
		{"nik": "N1", "nama": "Ani", "status": "4", "jumlah_potong": 10.0, "baris_n": int64(1)},
		{"nik": "N2", "nama": nil, "status": "Submitted", "jumlah_potong": 5.0, "baris_n": int64(1)},
	})
	if res.Rows[0]["status_nama"] != "CANCELLED" || res.Rows[0]["karyawan"] != "N1 · Ani" || res.Rows[1]["karyawan"] != "N2" || res.Rows[1]["nama"] != "-" {
		t.Fatalf("rows: %v", res.Rows)
	}
	if res.Total["jumlah_potong"] != 15.0 {
		t.Fatalf("total: %v", res.Total)
	}
	empty := NonOp().result(unit(), nil)
	if len(empty.Rows) != 0 || empty.Notes[len(empty.Notes)-1] != "Belum ada data biaya non operasional pada periode ini." {
		t.Fatalf("empty: %v", empty.Notes)
	}
}
