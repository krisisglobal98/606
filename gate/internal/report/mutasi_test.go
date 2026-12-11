package report

import (
	"testing"

	"dod/gate/internal/route"
)

func TestMutasiArahJenisAndAfdeling(t *testing.T) {
	u := route.NewUnitForTest(1, "SAM-1", "db", []route.Division{{ID: 11, DivisionID: 501, Code: "01"}}, nil)
	u.MoveTypes["EPT-0001"] = "Mutasi"
	raw := []mutasiRow{
		{id: 3, typ: "EPT-0001", nik: "B", tgl: "2026-10-01", curBU: 1, newBU: 2, curDiv: 501, applied: true},
		{id: 1, typ: "EPT-0001", nik: "A", tgl: "2026-09-01", curBU: 1, newBU: 1, curDiv: 501, newDiv: 502, applied: true},
		{id: 2, typ: "EPT-0099", nik: "C", tgl: "2026-09-01", curBU: 2, newBU: 1, newDiv: 503},
	}
	res := mutasiResult(u, raw, nil)
	if len(res.Rows) != 3 || res.Rows[0]["nik"] != "A" || res.Rows[1]["nik"] != "C" || res.Rows[2]["nik"] != "B" {
		t.Fatalf("order: %v", res.Rows)
	}
	if res.Rows[0]["arah"] != "INTERNAL" || res.Rows[1]["arah"] != "MASUK" || res.Rows[2]["arah"] != "KELUAR" {
		t.Fatalf("arah: %v", res.Rows)
	}
	if res.Rows[0]["jenis"] != "Mutasi" || res.Rows[1]["jenis"] != "EPT-0099" || res.Rows[1]["status_berlaku"] != "BELUM BERLAKU" {
		t.Fatalf("jenis/status: %v", res.Rows[1])
	}
	if res.Total["mutasi_n"] != int64(3) || res.Total["belum_berlaku"] != int64(1) {
		t.Fatalf("total: %v", res.Total)
	}
	// Afdeling view: only movements from or to that afdeling.
	if r := mutasiResult(u, raw, map[int64]bool{502: true}); len(r.Rows) != 1 || r.Rows[0]["nik"] != "A" {
		t.Fatalf("afdeling: %v", r.Rows)
	}
}
