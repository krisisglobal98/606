package report

import (
	"strconv"
	"strings"

	"dod/gate/internal/route"
)

// Kepatuhan Alat down to the worker (owner 11 Dec 2026): the bundled rows of a date × afdeling (complete workers,
// workers without tools, workers of a day without a check programme) open into their workers, read on demand.

func (Alat) DetailLabel() string { return "Pekerja" }

var alatDetail = &Detail{Label: "Pekerja", When: "detail_key",
	Params: map[string]string{"dateFrom": "tgl", "dateTo": "tgl", "afdeling": "afdeling_id", "detailKey": "detail_key"}}

// alatGroup: the bundled row an attendance belongs to ("" when it is a row of its own).
func alatGroup(c alatCounts, status string, noProgram bool) string {
	switch {
	case c["alat_wajib"] == 0:
		return "tanpa-alat"
	case status == "":
		return "lengkap"
	case noProgram:
		return "tanpa-program"
	}
	return ""
}

// alatDetailResult: the workers of the bundled rows (key: lengkap, tanpa-alat, tanpa-program; empty: all of them),
// one row per attendance with its counts, so they line up under the bundled row.
func alatDetailResult(u *route.Unit, raw []alatRow, key string) *Result {
	type cell struct {
		budiv int64
		tgl   string
	}
	beralat, tercek := map[cell]int64{}, map[cell]int64{}
	cs := make([]alatCounts, len(raw))
	st := make([]string, len(raw))
	miss := make([][]string, len(raw))
	for i, x := range raw {
		cs[i], st[i], miss[i] = alatClassify(u, x)
		k := cell{x.budiv, x.tgl}
		beralat[k] += cs[i]["hadir_beralat"]
		tercek[k] += cs[i]["alat_tercek"]
	}
	out := make([]Row, 0, len(raw))
	for i, x := range raw {
		k := cell{x.budiv, x.tgl}
		g := alatGroup(cs[i], st[i], beralat[k] > 0 && tercek[k] == 0)
		if g == "" || key != "" && g != key {
			continue
		}
		who := ""
		if e, ok := u.Employees[x.emp]; ok && (e.NIK != "" || e.Name != "") {
			who, _, _ = employeeLabel(u, x.emp)
		} else {
			who = strings.TrimSpace(strings.Trim(x.nik+" · "+x.name, " ·"))
			if who == "" {
				who = "#" + strconv.FormatInt(x.emp, 10)
			}
		}
		if len(miss[i]) > 0 && g == "tanpa-program" {
			who += " · tidak tercek: " + strings.Join(miss[i], ", ")
		}
		afdKey := strconv.FormatInt(x.budiv, 10)
		r := Row{"detail": who, "detail_group": g, "tgl": x.tgl, "afdeling_id": afdKey, "pekerja_id": "e" + strconv.FormatInt(x.emp, 10) + "-" + strconv.FormatInt(x.id, 10),
			"alat_tidak_tercek": strings.Join(miss[i], ", "), "tanda": st[i]}
		for _, n := range alatCountCols {
			r[n] = cs[i][n]
		}
		r["kepatuhan_pct"] = pct(asFloat(r["alat_tercek"]), asFloat(r["alat_wajib"]))
		r["apd_pct"] = pct(asFloat(r["apd_tercek"]), asFloat(r["apd_wajib"]))
		out = append(out, r)
	}
	total, _ := Totals(alatCols, out, "", "")
	return &Result{Columns: alatCols, Rows: out, Total: total, Notes: []string{"Satu baris per pekerja hadir."}}
}
