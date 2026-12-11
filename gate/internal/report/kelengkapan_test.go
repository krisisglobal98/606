package report

import (
	"strings"
	"testing"
	"time"

	"dod/gate/internal/route"
)

func TestKelengkapanGridFlagsAndHolidays(t *testing.T) {
	u := unit()
	u.Holidays["2026-11-03"] = "Libur Uji"
	from := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC) // Sunday
	to := time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC)   // Wednesday
	// 13: no active block and no input, so not counted; 14: an active block but no input, so counted.
	u.Blocks[140] = route.Block{ID: 140, Code: "D01", DivisionID: 14}
	u.Blocks[130] = route.Block{ID: 130, Code: "C01", DivisionID: 13, Deleted: true}
	res := kelengkapanResult(u, []int64{11, 12, 13, 14}, from, to, []kelengkapanCount{
		{source: "panen", budiv: 11, tgl: "2026-11-02", n: 5, main: 5}, {source: "spb", budiv: 11, tgl: "2026-11-02", n: 2, main: 2}, {source: "taksasi", budiv: 11, tgl: "2026-11-02", n: 1, main: 1},
		{source: "panen", budiv: 11, tgl: "2026-11-04", n: 3, main: 3},
		{source: "panen", budiv: 12, tgl: "2026-11-01", n: 9, main: 9}, // Sunday: not a working day
		{source: "spb", budiv: 12, tgl: "2026-11-03", n: 1, main: 1},   // holiday
	})
	// Working days: Mon 2 and Wed 4 (Sun 1 and holiday Tue 3 left out) × 3 afdeling; "#14" sorts first.
	if len(res.Rows) != 6 {
		t.Fatalf("rows: %v", res.Rows)
	}
	r0 := res.Rows[2]
	if r0["afdeling"] != "01" || r0["tgl"] != "2026-11-02" || r0["hari"] != "Senin" || r0["tanda"] != "" || r0["panen"] != int64(5) {
		t.Fatalf("complete day: %v", r0)
	}
	if res.Rows[3]["tanda"] != "KOSONG: SPB, Taksasi" || res.Rows[4]["tanda"] != "KOSONG: Panen, SPB, Taksasi" {
		t.Fatalf("flags: %v", res.Rows)
	}
	tot := res.Total
	if tot["hari_kerja"] != int64(6) || tot["afdeling_jumlah"] != int64(3) || tot["lengkap"] != int64(1) || tot["panen_kosong"] != int64(4) || tot["spb_kosong"] != int64(5) || tot["panen"] != int64(8) {
		t.Fatalf("total: %v", tot)
	}
	if len(res.Groups) != 3 || res.Groups[1].Total["lengkap_pct"] != 50.0 || res.Groups[2].Total["lengkap"] != int64(0) {
		t.Fatalf("groups: %+v", res.Groups)
	}
	if r0["blok"] != "TANPA BLOK" || res.Rows[4]["blok"] != "–" || r0["spb"] != int64(2) || r0["spb_blok"] != int64(2) {
		t.Fatalf("blocks: %v", res.Rows)
	}
	joined := strings.Join(res.Notes, " | ")
	if !strings.Contains(joined, "2 hari kerja") || !strings.Contains(joined, "Libur Uji") || !strings.Contains(joined, "2 kelompok input") || !strings.Contains(joined, "tidak dihitung: #13") {
		t.Fatalf("notes: %v", res.Notes)
	}
}
