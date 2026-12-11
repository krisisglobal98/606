package report

import (
	"testing"

	"dod/gate/internal/route"
)

func TestBahanMergeFlagsAndGroups(t *testing.T) {
	u := unit()
	u.Materials["GLY"] = route.Material{Name: "GLIFOSAT", UOM: "LTR"}
	fv := func(v float64) *float64 { return &v }
	acc := map[bahanKey]*bahanAcc{
		{budiv: 11, act: 7, item: "GLY"}: {real: fv(414.73), ren: fv(121.5), nProgress: 59, nBlk: 55, ha: 414.73},
		{budiv: 11, act: 8, item: "GLY"}: {ren: fv(100)},
		{budiv: 12, act: 7, item: "GLY"}: {real: fv(10), nProgress: 2, nBlk: 2, ha: 5, belum: 1},
		{act: 9, item: "UREA"}:           {ren: fv(50)},
	}
	names := map[int64]rkhName{7: {"1010002", "SEMPROT PIRINGAN"}}
	res := bahanResult(u, acc, names)
	if len(res.Rows) != 4 || res.Rows[0]["bahan"] != "GLIFOSAT (ltr)" || res.Rows[3]["bahan"] != "UREA" {
		t.Fatalf("rows: %v", res.Rows)
	}
	by := map[string]Row{}
	for _, r := range res.Rows {
		by[r["bahan_id"].(string)+"|"+r["kegiatan_id"].(string)+"|"+r["afdeling_id"].(string)] = r
	}
	r := by["GLY|7|11"]
	if r["kegiatan"] != "1010002 SEMPROT PIRINGAN" || r["qty_per_ha"] != 1.0 || r["tanda"] != "" {
		t.Fatalf("semprot 01: %v", r)
	}
	if v := r["realisasi_pct"].(float64); v < 341.33 || v > 341.35 {
		t.Fatalf("pct: %v", v)
	}
	if r := by["GLY|8|11"]; r["tanda"] != "TIDAK TEREALISASI" || r["kegiatan"] != "#8" {
		t.Fatalf("plan only: %v", r)
	}
	if r := by["GLY|7|12"]; r["tanda"] != "TANPA RENCANA, BELUM VERIFIKASI" || r["realisasi_pct"] != nil {
		t.Fatalf("no plan: %v", r)
	}
	if r := by["UREA|9|"]; r["afdeling"] != "–" {
		t.Fatalf("no afdeling: %v", r)
	}
	var gly Group
	for _, g := range res.Groups {
		if g.Key == "GLY" {
			gly = g
		}
	}
	if gly.Total["qty_realisasi"] != 424.73 || gly.Total["qty_rencana"] != 221.5 || gly.Total["belum_verifikasi"] != int64(1) {
		t.Fatalf("group: %v", gly.Total)
	}
	if len(res.Total) != 0 || res.GroupLabel != "Bahan" || len(res.Notes) != 4 {
		t.Fatalf("total/notes: %v %v", res.Total, res.Notes)
	}
}
