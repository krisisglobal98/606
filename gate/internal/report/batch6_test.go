package report

import (
	"context"
	"strings"
	"testing"

	"dod/gate/internal/route"
)

func TestResolvePeople(t *testing.T) {
	u := unit()
	u.Employees[7] = route.Employee{NIK: "990621", Name: "Budi"}
	l := List{people: []string{"_mandor", "_pekerja"}}
	rows := []Row{{"_mandor": int64(7), "_pekerja": int64(0)}, {"_mandor": int64(8), "_pekerja": int64(7)}}
	l.resolvePeople(context.Background(), u, rows) // no master lookup in tests: id 8 stays unknown
	if rows[0]["nik_mandor"] != "990621" || rows[0]["nama_mandor"] != "Budi" || rows[0]["nik_pekerja"] != "-" {
		t.Fatalf("row 0: %v", rows[0])
	}
	if rows[1]["nik_mandor"] != "#8" || rows[1]["nama_mandor"] != "-" || rows[1]["nik_pekerja"] != "990621" {
		t.Fatalf("row 1: %v", rows[1])
	}
}

func TestPersonalNIKLatestWorkinfo(t *testing.T) {
	u := unit()
	u.Employees[10] = route.Employee{NIK: "OLD", Name: "Sari", EmployeeID: 500}
	u.Employees[12] = route.Employee{NIK: "NEW", Name: "Sari", EmployeeID: 500}
	if nik, name, other := personalNIK(u, "500"); nik != "NEW" || name != "Sari" || other != 0 {
		t.Fatalf("got %s %s %d", nik, name, other)
	}
	if nik, _, other := personalNIK(u, "999"); nik != "999" || other != 999 {
		t.Fatalf("unknown id: %s %d", nik, other)
	}
	if nik, _, other := personalNIK(u, "abc"); nik != "abc" || other != 0 {
		t.Fatalf("text: %s %d", nik, other)
	}
	if nik, _, _ := personalNIK(u, " "); nik != "-" {
		t.Fatalf("empty: %s", nik)
	}
	// Another BU's worker without a master connection (tests): the id stays, with a note.
	rows := []Row{{"_pmandor": "500", "_ppekerja": "999"}}
	notes, err := personalPeople(context.Background(), nil, u, Params{}, rows)
	if err != nil || len(notes) != 1 || rows[0]["nik_mandor"] != "NEW" || rows[0]["nik_pekerja"] != "999" {
		t.Fatalf("people: %v %v %v", notes, err, rows[0])
	}
}

func TestSortasiPercentages(t *testing.T) {
	u := unit()
	res := Sortasi().result(u, []Row{
		{"tgl": "2026-11-02", "transcode": "S1", "_budiv": int64(0), "_veh": int64(0), "matang": 90.0, "mentah": 8.0, "busuk": 2.0, "tangkai_panjang": 5.0, "tiket": int64(1)},
		{"tgl": "2026-11-02", "transcode": "S2", "_budiv": int64(0), "_veh": int64(0), "matang": 0.0, "mentah": 0.0, "busuk": 0.0, "tangkai_panjang": 0.0, "tiket": int64(1)},
	})
	r := res.Rows[0]
	if r["total_janjang"] != 100.0 || r["pct_mentah"] != 8.0 || r["pct_tangkai_panjang"] != 5.0 || r["kendaraan"] != "-" {
		t.Fatalf("S1: %v", r)
	}
	if res.Rows[1]["pct_mentah"] != nil {
		t.Fatalf("S2 pct must be empty: %v", res.Rows[1])
	}
	if res.Total["pct_busuk"] != 2.0 {
		t.Fatalf("total: %v", res.Total)
	}
}

func TestInspSQLShape(t *testing.T) {
	q := InspeksiPanen().sql
	for _, want := range []string{"param_id NOT IN (1491615237298720768, 1491615237525213184)", "AS pokok_temuan", "AS temuan_lain", "isfinite(h.harvestdate)"} {
		if !strings.Contains(q, want) {
			t.Fatalf("missing %q", want)
		}
	}
	if strings.Contains(InspeksiBibit().sql, "AS pokok_temuan") {
		t.Fatal("bibitan has no finding count")
	}
}
