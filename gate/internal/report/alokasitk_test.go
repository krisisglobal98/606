package report

import "testing"

func TestAlokasiResultSectionsAndVarian(t *testing.T) {
	d := newATData()
	addDay(d.att, "HD", 2, 50)
	addDay(d.att, "MG", 1, 40)
	addDay(d.att, "SKM", 2, 2)
	addDay(d.att, "SKB", 2, 1)
	addDay(d.att, "TH", 2, 1)
	d.attTotal[1], d.attTotal[2] = 40, 54
	d.mandorI[2] = 1
	addDay(d.mandor, "Mandor PANEN", 2, 3)
	d.kerani[2] = 1
	d.blok[2], d.nonBlok[2] = 40, 5
	addDay(d.tk, "KHT", 1, 50)
	addDay(d.tk, "KHT", 2, 50)
	addDay(d.tk, "PBT", 2, 4)

	res := alokasiResult(d, []string{"HD", "MG", "SKM", "SKK", "SKB", "TH", "DN"}, 1, 30)
	by := map[string]Row{}
	for _, r := range res.Rows {
		by[r["uraian"].(string)] = r
	}
	if v := by["SK (SKM + SKK + SKB)"]["d2"]; v != 3.0 {
		t.Fatalf("SK = %v, want 3", v)
	}
	if _, ok := by["SKM"]; ok {
		t.Fatal("SKM must be inside SK, not its own row")
	}
	for _, k := range []string{"TH", "DN", "Total Supervisi Panen", "Total Alokasi Tenaga Kerja", "Tenaga KHT", "Tenaga PBT", "% Teralokasi"} {
		if _, ok := by[k]; !ok {
			t.Fatalf("row %q missing", k)
		}
	}
	if v := by["Total Supervisi Panen"]["d2"]; v != 5.0 {
		t.Fatalf("supervisi = %v, want 5", v)
	}
	if v := by["Attendance/Absensi All vs Jumlah TK"]["d2"]; v != 0.0 {
		t.Fatalf("absensi vs TK = %v, want 0 (54 − 54)", v)
	}
	if v := by["Attendance/Absensi HD vs Alokasi Kerja"]["d2"]; v != 0.0 {
		t.Fatalf("HD vs alokasi = %v, want 0 (50 − 5 − 45)", v)
	}
	if v := by["% Teralokasi"]["d2"]; v != 100.0 {
		t.Fatalf("pct = %v, want 100", v)
	}
	if v := by["HD"]["d31"]; v != nil {
		t.Fatalf("day 31 outside the period = %v, want nil", v)
	}
}

func TestAlokasiResultUnreadableParts(t *testing.T) {
	d := newATData()
	d.allocErr = "alokasi belum bisa dibaca"
	d.tkErr = "karyawan belum bisa dibaca"
	res := alokasiResult(d, []string{"HD"}, 1, 30)
	for _, r := range res.Rows {
		switch r["bagian"] {
		case "3. Alokasi Tenaga Kerja", "4. Jumlah All TK Aktif", "5. Varian":
			t.Fatalf("row %v shown without its source", r["uraian"])
		}
	}
	if len(res.Notes) != 4 {
		t.Fatalf("notes = %d, want the two definitions + two sources", len(res.Notes))
	}
}
