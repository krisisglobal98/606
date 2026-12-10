package report

import "testing"

func s(v string) *string { return &v }

func TestPusinganFlagsSummaryAndOrder(t *testing.T) {
	res := pusinganResult(unit(), []pusinganRow{
		{tgl: "2026-11-20", budiv: 11, block: 101, prev: s("2026-11-05"), interval: p(15)},
		{tgl: "2026-11-05", budiv: 11, block: 101, prev: s("2026-10-28"), interval: p(8)},
		{tgl: "2026-11-03", budiv: 12, block: 102, prev: s("2026-10-23"), interval: p(11)},
		{tgl: "2026-11-10", budiv: 12, block: 102, prev: s("2026-11-03"), interval: p(7)},
		{tgl: "2026-11-02", budiv: 12, block: 103},
	}, 10)
	order := []string{"01/A01/2026-11-05", "01/A01/2026-11-20", "02/#103/2026-11-02", "02/B02/2026-11-03", "02/B02/2026-11-10"}
	for i, r := range res.Rows {
		if got := r["afdeling"].(string) + "/" + r["blok"].(string) + "/" + r["tgl"].(string); got != order[i] {
			t.Fatalf("row %d: %s, want %s", i, got, order[i])
		}
	}
	// 10 is not over the threshold; 11 and 15 are.
	if res.Rows[0]["tanda"] != "" || res.Rows[1]["tanda"] != "MERAH" || res.Rows[3]["tanda"] != "MERAH" || res.Rows[4]["tanda"] != "" {
		t.Fatalf("flags: %v", res.Rows)
	}
	if res.Rows[2]["interval_hari"] != nil || res.Rows[2]["tanda_note"] == nil {
		t.Fatalf("no previous harvest: %v", res.Rows[2])
	}
	tot := res.Total
	if tot["baris"] != int64(5) || tot["blok_jumlah"] != int64(3) || tot["merah"] != int64(2) || tot["interval_maks"] != int64(15) || tot["interval_rata"] != 10.25 || tot["ambang_hari"] != int64(10) {
		t.Fatalf("total: %v", tot)
	}
	if len(res.Groups) != 2 || res.Groups[1].Label != "02" || res.Groups[1].Rows != 3 || res.Groups[1].Total["interval_rata"] != 9.0 || res.Groups[1].Total["merah"] != int64(1) {
		t.Fatalf("groups: %+v", res.Groups)
	}
	if len(res.Summary) == 0 || len(res.Notes) != 2 {
		t.Fatalf("summary/notes: %v %v", res.Summary, res.Notes)
	}
}

func TestPusinganThresholdPerBU(t *testing.T) {
	u := unit()
	if n := (Pusingan{}).Threshold(u); n != 10 {
		t.Fatalf("unset: %d", n)
	}
	if n := (Pusingan{Days: 12}).Threshold(u); n != 12 {
		t.Fatalf("default: %d", n)
	}
	if n := (Pusingan{Days: 12, DaysBU: map[string]int{"SAM-1": 14}}).Threshold(u); n != 14 {
		t.Fatalf("per BU: %d", n)
	}
}
