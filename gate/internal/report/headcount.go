package report

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"dod/gate/internal/route"
)

// Headcount: Headcount & Turnover per afdeling × employee type for the period [D1, D2). Definition from DOPIMS
// (11 Dec 2026), from the workinfo master (is_active is not reliable, so dates decide):
//   - a workinfo is in force on X when join_date ≤ X and (termination_date empty or > X); a person may hold several,
//     so on each reference date one per employee_id counts: the latest join_date, then the largest id; afdeling
//     (ms_division of workinfo.division_id) and type (ms_employee_type) come from that one;
//   - hc_awal: on D1 − 1; hc_akhir: on D2 − 1; masuk / keluar: workinfo with join_date / termination_date in the
//     period; keluar_phk: keluar whose id is in HR.trx_employee_termination (is_deleted = false, BU, date in the
//     period), keluar_lain = the rest (e.g. moved out);
//   - turnover = keluar ÷ ((hc_awal + hc_akhir) ÷ 2) × 100; a group shows when a workinfo of it is in force in the
//     period.
//
// Rows: per group one headcount row, then one row per worker who joined or left (NIK, name, date, reason).
type Headcount struct{}

func (Headcount) ID() string     { return "headcount-turnover" }
func (Headcount) Name() string   { return "Headcount & Turnover" }
func (Headcount) Module() string { return "HR" }
func (Headcount) Description() string {
	return "Jumlah karyawan awal dan akhir periode per afdeling dan jenis karyawan, karyawan masuk dan keluar (PHK atau lainnya), dan turnover."
}
func (Headcount) MaxDays() int { return 366 }

func (Headcount) Needs() []Need {
	return []Need{
		{"HR", "trx_employee_termination", []string{"businessunit_id", "employee_workinfo_id", "termination_date", "termination_reason_name", "is_deleted"}},
	}
}

// headcountSQL: $1 BU id, $2 first day, $3 day after the last.
const headcountSQL = `SELECT t.employee_workinfo_id, max(COALESCE(t.termination_reason_name, ''))
FROM "HR".trx_employee_termination t
WHERE t.is_deleted = false AND t.businessunit_id = $1::bigint AND t.termination_date >= $2::date AND t.termination_date < $3::date
  AND t.employee_workinfo_id IS NOT NULL
GROUP BY 1`

func (Headcount) Run(ctx context.Context, tx pgx.Tx, u *route.Unit, p Params) (*Result, error) {
	if u.EmployeesErr != "" {
		return nil, &DisabledError{Msg: "Laporan ini belum bisa dijalankan: " + u.EmployeesErr}
	}
	d1, d2 := p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02")
	rows, err := tx.Query(ctx, headcountSQL, u.ID, d1, d2)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	phk := map[int64]string{}
	for rows.Next() {
		var id int64
		var reason string
		if err := rows.Scan(&id, &reason); err != nil {
			return nil, err
		}
		phk[id] = reason
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// The afdeling shown, as ms_division ids (workinfo names ms_division); nil = the whole BU.
	var only map[int64]bool
	if p.Division != 0 || len(p.Only) > 0 {
		only = map[int64]bool{}
		for _, b := range p.DivisionIDs(u) {
			if d, ok := u.Division(b); ok {
				only[d.DivisionID] = true
			}
		}
	}
	return headcountResult(u, phk, d1, d2, p.From.AddDate(0, 0, -1).Format("2006-01-02"), p.To.Format("2006-01-02"), only), nil
}

var headcountCols = []Column{
	{ID: "afdeling", Label: "Afdeling", Type: "text"},
	{ID: "jenis", Label: "Jenis Karyawan", Type: "text"},
	{ID: "karyawan", Label: "Karyawan", Type: "text"},
	{ID: "gerak", Label: "Gerak", Type: "text"},
	{ID: "tanggal", Label: "Tanggal", Type: "date"},
	{ID: "alasan", Label: "Alasan PHK", Type: "text"},
	{ID: "hc_awal", Label: "HC Awal", Type: "int", Sum: true},
	{ID: "masuk", Label: "Masuk", Type: "int", Sum: true},
	{ID: "keluar", Label: "Keluar", Type: "int", Sum: true},
	{ID: "keluar_phk", Label: "Keluar PHK", Type: "int", Sum: true},
	{ID: "keluar_lain", Label: "Keluar Lain", Type: "int", Sum: true},
	{ID: "hc_akhir", Label: "HC Akhir", Type: "int", Sum: true},
	{ID: "hc_rata", Label: "HC Rata-rata", Type: "num", Decimals: 1, Sum: true},
	{ID: "turnover_pct", Label: "Turnover", Type: "num", Unit: "%", Decimals: 2, Num: "keluar", Den: "hc_rata", Scale: 100},
}

// headcountResult (separate from SQL for tests). d1/d2: the period [d1, d2); awal/akhir: the reference dates
// (D1 − 1, D2 − 1); only: the ms_division ids shown (nil = all).
func headcountResult(u *route.Unit, phk map[int64]string, d1, d2, awal, akhir string, only map[int64]bool) *Result {
	inForce := func(e route.Employee, x string) bool {
		return e.Join != "" && e.Join <= x && (e.Term == "" || e.Term > x)
	}
	// chosen: per person the workinfo that counts on x.
	chosen := func(x string) map[int64]int64 {
		best := map[int64]int64{}
		for id, e := range u.Employees {
			if !inForce(e, x) {
				continue
			}
			person := e.EmployeeID
			if person == 0 {
				person = -id
			}
			cur, ok := best[person]
			if !ok {
				best[person] = id
				continue
			}
			c := u.Employees[cur]
			if e.Join > c.Join || (e.Join == c.Join && id > cur) {
				best[person] = id
			}
		}
		return best
	}
	divCode := map[int64]string{}
	for _, d := range u.Divisions {
		if d.DivisionID != 0 && d.Code != "" {
			divCode[d.DivisionID] = d.Code
		}
	}
	type gkey struct{ div, typ int64 }
	afdOf := func(div int64) string {
		if div == 0 {
			return "–"
		}
		if c, ok := divCode[div]; ok {
			return c
		}
		if c := strings.TrimSpace(u.DivCodes[div]); c != "" {
			return c
		}
		return "#" + strconv.FormatInt(div, 10)
	}
	typeOf := func(t int64) string {
		if n := strings.TrimSpace(u.EmpTypes[t]); n != "" {
			return n
		}
		if t == 0 {
			return "–"
		}
		return "#" + strconv.FormatInt(t, 10)
	}
	shown := func(div int64) bool { return only == nil || only[div] }
	groups := map[gkey]Row{}
	group := func(k gkey) Row {
		if r, ok := groups[k]; ok {
			return r
		}
		afd, jenis := afdOf(k.div), typeOf(k.typ)
		r := Row{"afdeling": afd, "afdeling_id": strconv.FormatInt(k.div, 10), "jenis": jenis, "jenis_id": fmt.Sprintf("%d|%d", k.div, k.typ),
			"karyawan": "Headcount", "karyawan_id": "hc", "gerak": "", "tanggal": nil, "alasan": "",
			"hc_awal": int64(0), "masuk": int64(0), "keluar": int64(0), "keluar_phk": int64(0), "keluar_lain": int64(0), "hc_akhir": int64(0), "hc_rata": 0.0}
		groups[k] = r
		return r
	}
	// Groups present: a workinfo in force at some point of the period.
	for _, e := range u.Employees {
		if e.Join != "" && e.Join < d2 && (e.Term == "" || e.Term >= d1) && shown(e.DivisionID) {
			group(gkey{e.DivisionID, e.TypeID})
		}
	}
	for _, x := range []struct {
		date, col string
	}{{awal, "hc_awal"}, {akhir, "hc_akhir"}} {
		for _, id := range chosen(x.date) {
			e := u.Employees[id]
			if !shown(e.DivisionID) {
				continue
			}
			r := group(gkey{e.DivisionID, e.TypeID})
			r[x.col] = r[x.col].(int64) + 1
		}
	}
	out := []Row{}
	for id, e := range u.Employees {
		if !shown(e.DivisionID) {
			continue
		}
		in := e.Join >= d1 && e.Join < d2
		gone := e.Term != "" && e.Term >= d1 && e.Term < d2
		if !in && !gone {
			continue
		}
		k := gkey{e.DivisionID, e.TypeID}
		g := group(k)
		label, _, _ := employeeLabel(u, id)
		base := func(gerak, tgl string) Row {
			return Row{"afdeling": g["afdeling"], "afdeling_id": g["afdeling_id"], "jenis": g["jenis"], "jenis_id": g["jenis_id"],
				"karyawan": label, "karyawan_id": strconv.FormatInt(id, 10) + "|" + gerak, "gerak": gerak, "tanggal": tgl, "alasan": "",
				"hc_awal": int64(0), "masuk": int64(0), "keluar": int64(0), "keluar_phk": int64(0), "keluar_lain": int64(0), "hc_akhir": int64(0), "hc_rata": 0.0}
		}
		if in {
			r := base("MASUK", e.Join)
			r["masuk"] = int64(1)
			out = append(out, r)
		}
		if gone {
			reason, isPHK := phk[id]
			gerak := "KELUAR LAIN"
			if isPHK {
				gerak = "KELUAR PHK"
			}
			r := base(gerak, e.Term)
			r["keluar"] = int64(1)
			if isPHK {
				r["keluar_phk"], r["alasan"] = int64(1), reason
			} else {
				r["keluar_lain"] = int64(1)
			}
			out = append(out, r)
		}
	}
	for _, g := range groups {
		g["hc_rata"] = float64(g["hc_awal"].(int64)+g["hc_akhir"].(int64)) / 2
		out = append(out, g)
	}
	for _, r := range out {
		r["turnover_pct"] = pct(asFloat(r["keluar"]), asFloat(r["hc_rata"]))
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		for _, k := range []string{"afdeling", "jenis"} {
			if a[k] != b[k] {
				return a[k].(string) < b[k].(string)
			}
		}
		if (a["karyawan_id"] == "hc") != (b["karyawan_id"] == "hc") {
			return a["karyawan_id"] == "hc"
		}
		ta, _ := a["tanggal"].(string)
		tb, _ := b["tanggal"].(string)
		if ta != tb {
			return ta < tb
		}
		return a["karyawan"].(string) < b["karyawan"].(string)
	})
	total, grs := Totals(headcountCols, out, "afdeling_id", "afdeling")
	fill := func(t Row) { t["turnover_pct"] = pct(asFloat(t["keluar"]), asFloat(t["hc_rata"])) }
	fill(total)
	for i := range grs {
		fill(grs[i].Total)
	}
	notes := []string{fmt.Sprintf("Dari master karyawan menurut tanggal masuk dan berhenti (bukan status aktif). Headcount awal per %s, akhir per %s; karyawan dengan lebih dari satu data kerja dihitung sekali (data kerja dengan tanggal masuk terbaru). Turnover = keluar ÷ rata-rata headcount awal dan akhir.", awal, akhir)}
	return &Result{Columns: headcountCols, Rows: out, Groups: grs, Total: total, Notes: notes, Drill: []string{"afdeling", "jenis", "karyawan"}}
}
