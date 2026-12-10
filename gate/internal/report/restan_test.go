package report

import "testing"

func TestRestanRowsFlagsAndTotals(t *testing.T) {
	s := func(v string) *string { return &v }
	res := restanResult(unit(), []restanRow{
		// Ticket 7 left two days: on X = 09-26 it is 1 day old (no flag), on 09-27 2 days (flag), carried 09-28.
		{x: "2026-09-27", tgl: "2026-09-25", umur: 2, id: 7, budiv: 11, block: 101, tph: "3", jjg: 20, brd: 1.5, spbDate: s("2026-09-28"), kgBJR: f(12), period: p(202609)},
		{x: "2026-09-26", tgl: "2026-09-25", umur: 1, id: 7, budiv: 11, block: 101, tph: "3", jjg: 20, brd: 1.5, spbDate: s("2026-09-28"), kgBJR: f(12), period: p(202609)},
		{x: "2026-09-26", tgl: "2026-09-20", umur: 6, id: 9, budiv: 12, block: 102, tph: "1", jjg: 10, brd: 0, kgBJR: f(10), period: p(202608)},
		{x: "2026-09-26", tgl: "2026-09-26", umur: 0, id: 8, budiv: 11, block: 999, jjg: 5},
	})
	if len(res.Rows) != 4 || res.Rows[0]["tiket_id"] != "8" || res.Rows[1]["tiket_id"] != "7" || res.Rows[2]["afdeling"] != "02" || res.Rows[3]["tgl_acuan"] != "2026-09-27" {
		t.Fatalf("order: %v", res.Rows)
	}
	r1, r2, r3 := res.Rows[1], res.Rows[2], res.Rows[3]
	if r1["tanda"] != "" || r3["tanda"] != "RESTAN 2 HARI" || r3["tiket_lewat"] != int64(1) || r3["spb_tgl"] != "2026-09-28" {
		t.Fatalf("flags: %v / %v", r1, r3)
	}
	if r2["tanda"] != "RESTAN 6 HARI" || r2["bjr_note"] != "BJR bulan 2026-08" || r2["kg_estimasi"] != 100.0 || r2["spb_tgl"] != nil {
		t.Fatalf("row 9: %v", r2)
	}
	if res.Rows[0]["kg_estimasi"] != nil || res.Rows[0]["blok"] != "#999" {
		t.Fatalf("no BJR: %v", res.Rows[0])
	}
	tot := res.Total
	// Every snapshot counts: ticket 7 twice. kg 240 + 240 + 100; BJR 580 ÷ 50 jjg with a BJR.
	if tot["tiket"] != int64(4) || tot["tiket_lewat"] != int64(2) || tot["janjang"] != int64(55) || tot["kg_estimasi"] != 580.0 || tot["bjr"] != 11.6 {
		t.Fatalf("total: %v", tot)
	}
	if len(res.Groups) != 2 || res.Groups[0].Total["tiket"] != int64(3) || res.Groups[0].Total["bjr"] != 12.0 {
		t.Fatalf("groups: %v", res.Groups)
	}
	if len(res.Drill) != 4 || len(res.Notes) != 4 {
		t.Fatalf("drill/notes: %v %v", res.Drill, res.Notes)
	}
}

func TestRestanEmpty(t *testing.T) {
	res := restanResult(unit(), nil)
	if len(res.Rows) != 0 || len(res.Notes) != 2 {
		t.Fatalf("empty: %v", res.Notes)
	}
}
