package report

import (
	"testing"
	"time"

	"dod/gate/internal/route"
)

func TestVerifAgeFlagAndTotals(t *testing.T) {
	u := unit()
	u.Blocks[101] = route.Block{ID: 101, Code: "H29", DivisionID: 11}
	i := func(v int64) *int64 { return &v }
	raw := []verifRow{
		{id: 2, budiv: 11, tgl: "2026-10-13", block: i(101), act: i(7), actText: "7", n: 1, belum: 1, ha: 24.29, qty: 56, delegasi: 1},
		{id: 1, budiv: 11, tgl: "2026-08-10", block: i(101), act: i(8), actText: "8", n: 2, belum: 1, ha: 10.58, qty: 12.58},
		{id: 3, budiv: 12, tgl: "2026-10-30", actText: "X1", n: 1, belum: 1, ha: 1},
	}
	res := verifResult(u, raw, map[int64]rkhName{7: {"1010002", "SEMPROT PIRINGAN"}}, time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC), 3)
	r0, r1, r2 := res.Rows[0], res.Rows[1], res.Rows[2]
	if r0["progress_id"] != "1" || r0["umur_hari"] != int64(82) || r0["tanda"] != "UMUR > 3 HARI" || r0["kegiatan"] != "#8" {
		t.Fatalf("row 0: %v", r0)
	}
	if r1["umur_hari"] != int64(18) || r1["kegiatan"] != "1010002 SEMPROT PIRINGAN" || r1["delegasi_aktif"] != int64(1) || r1["blok"] != "H29" {
		t.Fatalf("row 1: %v", r1)
	}
	if r2["umur_hari"] != int64(1) || r2["tanda"] != "" || r2["blok"] != "–" || r2["kegiatan"] != "#X1" {
		t.Fatalf("row 2: %v", r2)
	}
	if res.Total["progress"] != int64(3) || res.Total["detail_belum"] != int64(3) || res.Total["n_detail"] != int64(4) || len(res.Groups) != 2 {
		t.Fatalf("total: %v", res.Total)
	}
	if len(res.Notes) != 2 {
		t.Fatalf("notes: %v", res.Notes)
	}
}
