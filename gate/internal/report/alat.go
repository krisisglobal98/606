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

// Alat: Kepatuhan Alat Kerja & APD, the daily check of the tools each present worker has received. Definition from
// DOPIMS (11 Dec 2026):
//   - hadir: HR.trx_attendance, is_deleted = false, afdeling of the BU, date in the period (one row = one attendance);
//   - alat_wajib of an attendance: distinct tools_id received by the worker (trx_employee_tools_receive,
//     is_deleted = false) with receive_date ≤ the attendance date;
//   - alat_tercek: distinct tools_id of the daily checks of that attendance (trx_emptoolsdailycheck, is_deleted =
//     false; a row means checked and carried), at most alat_wajib;
//   - APD: the same counts for tools of category APD (ms_tools_category, master);
//   - lengkap: tercek ≥ wajib; sebagian: 0 < tercek < wajib; tidak dicek: wajib > 0 without any check row;
//   - kepatuhan = Σtercek ÷ Σwajib × 100.
//
// Rows: one per worker who is not complete (sebagian, tidak dicek: with the tools not checked), and per date ×
// afdeling one row for the complete workers and one for workers without tools, so a month stays well under the
// page limit while every total is exact. On a date × afdeling with no check at all (no check programme, e.g.
// Sunday) the unchecked workers are one row too. Flags: SEBAGIAN, TIDAK DICEK per worker; the date × afdeling below
// MinPct (DOD_GATE_ALAT_MIN_PCT, default 90) are counted in the notes.
type Alat struct {
	MinPct int
}

func (Alat) ID() string     { return "kepatuhan-alat" }
func (Alat) Name() string   { return "Kepatuhan Alat Kerja & APD" }
func (Alat) Module() string { return "Panen" }
func (Alat) Description() string {
	return "Pemeriksaan harian alat kerja dan APD pekerja yang hadir: alat wajib, alat tercek, kepatuhan, pekerja yang belum lengkap dan alat yang tidak tercek."
}
func (Alat) MaxDays() int { return 31 }

func (Alat) Needs() []Need {
	return []Need{
		{"HR", "trx_attendance", []string{"id", "businessunitdivision_id", "employee_workinfo_id", "date", "is_deleted"}},
		{"FieldOperation", "trx_employee_tools_receive", []string{"id", "employee_workinfo_id", "tools_id", "receive_date", "is_deleted"}},
		{"FieldOperation", "trx_emptoolsdailycheck", []string{"attendance_id", "employee_tools_receive_id", "transdate", "is_deleted"}},
		{"FieldOperation", "trx_blockactivity", []string{"transdate", "businessunitdivision_id", "employee_workinfo_id", "name", "nik", "is_deleted"}},
	}
}

// alatSQL: $1 afdeling ids, $2 first day, $3 day after the last. Joins only (no correlated subquery): the daily
// check table is large, so it is read through its transdate index and the attendance ids of the BU.
const alatSQL = `WITH a AS (
  SELECT t.id, t.businessunitdivision_id AS budiv, t.employee_workinfo_id AS emp, t.date AS tgl
  FROM "HR".trx_attendance t
  WHERE t.is_deleted = false AND t.businessunitdivision_id = ANY($1::bigint[]) AND t.date >= $2::date AND t.date < $3::date
), w AS (
  SELECT a.id, array_agg(DISTINCT r.tools_id) AS t
  FROM a JOIN "FieldOperation".trx_employee_tools_receive r ON r.employee_workinfo_id = a.emp AND r.is_deleted = false AND r.receive_date <= a.tgl
  WHERE r.tools_id IS NOT NULL
  GROUP BY a.id
), c AS (
  SELECT d.attendance_id AS id, array_agg(DISTINCT r.tools_id) FILTER (WHERE r.tools_id IS NOT NULL) AS t
  FROM "FieldOperation".trx_emptoolsdailycheck d
  JOIN a ON a.id = d.attendance_id
  LEFT JOIN "FieldOperation".trx_employee_tools_receive r ON r.id = d.employee_tools_receive_id
  WHERE d.is_deleted = false AND d.transdate >= $2::date AND d.transdate < $3::date
  GROUP BY d.attendance_id
), n AS (
  SELECT b.employee_workinfo_id AS emp, max(b.nik) AS nik, max(b.name) AS name
  FROM "FieldOperation".trx_blockactivity b
  WHERE b.is_deleted = false AND b.businessunitdivision_id = ANY($1::bigint[]) AND b.transdate >= $2::date AND b.transdate < $3::date
    AND b.employee_workinfo_id IN (SELECT emp FROM a)
  GROUP BY 1
)
SELECT a.id, a.budiv, to_char(a.tgl, 'YYYY-MM-DD'), COALESCE(a.emp, 0), COALESCE(w.t, '{}'::bigint[]), COALESCE(c.t, '{}'::bigint[]),
       c.id IS NOT NULL, COALESCE(n.nik, ''), COALESCE(n.name, '')
FROM a LEFT JOIN w ON w.id = a.id LEFT JOIN c ON c.id = a.id LEFT JOIN n ON n.emp = a.emp`

type alatRow struct {
	id, budiv, emp int64
	tgl            string
	wajib, cek     []int64
	anyCheck       bool
	nik, name      string
}

func (r Alat) Run(ctx context.Context, tx pgx.Tx, u *route.Unit, p Params) (*Result, error) {
	if u.ToolsErr != "" {
		return nil, &DisabledError{Msg: "Laporan ini belum bisa dijalankan: " + u.ToolsErr}
	}
	rows, err := tx.Query(ctx, alatSQL, p.DivisionIDs(u), p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var raw []alatRow
	for rows.Next() {
		var x alatRow
		if err := rows.Scan(&x.id, &x.budiv, &x.tgl, &x.emp, &x.wajib, &x.cek, &x.anyCheck, &x.nik, &x.name); err != nil {
			return nil, err
		}
		raw = append(raw, x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	limit := r.MinPct
	if limit <= 0 {
		limit = 90
	}
	if p.Detail {
		return alatDetailResult(u, raw, p.DetailKey), nil
	}
	return alatResult(u, raw, limit), nil
}

var alatCols = []Column{
	{ID: "afdeling", Label: "Afdeling", Type: "text"},
	{ID: "tgl", Label: "Tanggal", Type: "date"},
	{ID: "pekerja", Label: "Pekerja", Type: "text"},
	{ID: "hadir", Label: "Hadir", Type: "int", Sum: true},
	{ID: "hadir_beralat", Label: "Hadir Beralat", Type: "int", Sum: true},
	{ID: "tanpa_alat", Label: "Tanpa Alat", Type: "int", Sum: true},
	{ID: "alat_wajib", Label: "Alat Wajib", Type: "int", Sum: true},
	{ID: "alat_tercek", Label: "Alat Tercek", Type: "int", Sum: true},
	{ID: "kepatuhan_pct", Label: "Kepatuhan Alat", Type: "num", Unit: "%", Decimals: 2, Num: "alat_tercek", Den: "alat_wajib", Scale: 100},
	{ID: "apd_wajib", Label: "APD Wajib", Type: "int", Sum: true},
	{ID: "apd_tercek", Label: "APD Tercek", Type: "int", Sum: true},
	{ID: "apd_pct", Label: "Kepatuhan APD", Type: "num", Unit: "%", Decimals: 2, Num: "apd_tercek", Den: "apd_wajib", Scale: 100},
	{ID: "lengkap", Label: "Lengkap", Type: "int", Sum: true},
	{ID: "sebagian", Label: "Sebagian", Type: "int", Sum: true},
	{ID: "tidak_dicek", Label: "Tidak Dicek", Type: "int", Sum: true},
	{ID: "alat_tidak_tercek", Label: "Alat Tidak Tercek", Type: "text"},
	{ID: "tanda", Label: "Tanda", Type: "text"},
}

var alatCountCols = []string{"hadir", "hadir_beralat", "tanpa_alat", "alat_wajib", "alat_tercek", "apd_wajib", "apd_tercek", "lengkap", "sebagian", "tidak_dicek"}

// alatCounts: the counts of one attendance or of a set of them.
type alatCounts map[string]int64

// alatClassify: the counts of one attendance, its status ("" complete or without tools, SEBAGIAN, TIDAK DICEK) and
// the tools not checked.
func alatClassify(u *route.Unit, x alatRow) (alatCounts, string, []string) {
	isAPD := func(id int64) bool { return strings.EqualFold(strings.TrimSpace(u.Tools[id].Category), "APD") }
	toolName := func(id int64) string {
		if t, ok := u.Tools[id]; ok && strings.TrimSpace(t.Item) != "" {
			return strings.TrimSpace(t.Item)
		}
		return "#" + strconv.FormatInt(id, 10)
	}
	checked := map[int64]bool{}
	apdCek := int64(0)
	for _, id := range x.cek {
		if !checked[id] {
			checked[id] = true
			if isAPD(id) {
				apdCek++
			}
		}
	}
	wajib, apdWajib := int64(len(x.wajib)), int64(0)
	var missing []string
	for _, id := range x.wajib {
		if isAPD(id) {
			apdWajib++
		}
		if !checked[id] {
			missing = append(missing, toolName(id))
		}
	}
	tercek := min(int64(len(checked)), wajib)
	apdTercek := min(apdCek, apdWajib)
	c := alatCounts{"hadir": 1, "alat_wajib": wajib, "alat_tercek": tercek, "apd_wajib": apdWajib, "apd_tercek": apdTercek}
	status := ""
	switch {
	case wajib == 0:
		c["tanpa_alat"] = 1
	case tercek >= wajib:
		c["hadir_beralat"], c["lengkap"] = 1, 1
	case !x.anyCheck || tercek == 0:
		c["hadir_beralat"], c["tidak_dicek"] = 1, 1
		status = "TIDAK DICEK"
	default:
		c["hadir_beralat"], c["sebagian"] = 1, 1
		status = "SEBAGIAN"
	}
	return c, status, missing
}

// alatResult classifies each attendance, keeps the incomplete workers as rows and bundles the rest per date ×
// afdeling (separate from SQL for tests).
func alatResult(u *route.Unit, raw []alatRow, minPct int) *Result {
	type cell struct {
		budiv int64
		tgl   string
	}
	day := map[cell]alatCounts{} // per date × afdeling: every count, for flags and the no-programme rule
	bundle := map[string]Row{}   // bundled rows by key
	var workers []Row            // incomplete workers (before the no-programme rule)
	var workerCell []cell
	add := func(row Row, c alatCounts) {
		for k, v := range c {
			x, _ := row[k].(int64)
			row[k] = x + v
		}
	}
	afdOf := func(budiv int64) (string, string) {
		key := strconv.FormatInt(budiv, 10)
		if d, ok := u.Division(budiv); ok && d.Code != "" {
			return key, d.Code
		}
		return key, "#" + key
	}
	newRow := func(budiv int64, tgl, pekerjaID, pekerja, tanda string) Row {
		afdKey, afd := afdOf(budiv)
		row := Row{"afdeling": afd, "afdeling_id": afdKey, "tgl": tgl, "tgl_id": afdKey + "|" + tgl, "pekerja": pekerja, "pekerja_id": pekerjaID,
			"alat_tidak_tercek": "", "tanda": tanda}
		for _, k := range alatCountCols {
			row[k] = int64(0)
		}
		return row
	}
	for _, x := range raw {
		c, status, missing := alatClassify(u, x)
		wajib := c["alat_wajib"]
		k := cell{x.budiv, x.tgl}
		if day[k] == nil {
			day[k] = alatCounts{}
		}
		for n, v := range c {
			day[k][n] += v
		}
		if status == "" {
			id, label := "lengkap", "Lengkap"
			if wajib == 0 {
				id, label = "tanpa-alat", "Tanpa alat"
			}
			key := fmt.Sprintf("%d|%s|%s", x.budiv, x.tgl, id)
			if bundle[key] == nil {
				bundle[key] = newRow(x.budiv, x.tgl, id, label, "")
				bundle[key]["detail_key"] = id
			}
			add(bundle[key], c)
			continue
		}
		who := "#" + strconv.FormatInt(x.emp, 10)
		switch {
		case u.Employees[x.emp].NIK != "" || u.Employees[x.emp].Name != "":
			who, _, _ = employeeLabel(u, x.emp)
		case x.nik != "" && x.name != "":
			who = x.nik + " · " + x.name
		case x.name != "":
			who = x.name
		case x.nik != "":
			who = x.nik
		}
		row := newRow(x.budiv, x.tgl, "e"+strconv.FormatInt(x.emp, 10)+"-"+strconv.FormatInt(x.id, 10), who, status)
		add(row, c)
		sort.Strings(missing)
		row["alat_tidak_tercek"] = strings.Join(missing, ", ")
		workers = append(workers, row)
		workerCell = append(workerCell, k)
	}
	// A date × afdeling without any check: no check programme that day; its workers are one row.
	noProgram := map[cell]bool{}
	for k, c := range day {
		if c["hadir_beralat"] > 0 && c["alat_tercek"] == 0 {
			noProgram[k] = true
		}
	}
	out := make([]Row, 0, len(bundle)+len(workers))
	for i, row := range workers {
		k := workerCell[i]
		if !noProgram[k] {
			out = append(out, row)
			continue
		}
		key := fmt.Sprintf("%d|%s|tanpa-program", k.budiv, k.tgl)
		if bundle[key] == nil {
			bundle[key] = newRow(k.budiv, k.tgl, "tanpa-program", "Tidak dicek (hari tanpa program cek)", "TANPA PROGRAM CEK")
			bundle[key]["detail_key"] = "tanpa-program"
		}
		c := alatCounts{}
		for _, n := range alatCountCols {
			c[n] = row[n].(int64)
		}
		add(bundle[key], c)
	}
	for _, row := range bundle {
		n := row["hadir"].(int64)
		row["pekerja"] = fmt.Sprintf("%s (%s pekerja)", row["pekerja"], thousands(n))
		out = append(out, row)
	}
	order := func(r Row) int {
		switch r["pekerja_id"] {
		case "tanpa-program":
			return 0
		case "lengkap":
			return 2
		case "tanpa-alat":
			return 3
		}
		return 1
	}
	for _, r := range out {
		r["kepatuhan_pct"] = pct(asFloat(r["alat_tercek"]), asFloat(r["alat_wajib"]))
		r["apd_pct"] = pct(asFloat(r["apd_tercek"]), asFloat(r["apd_wajib"]))
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		for _, k := range []string{"afdeling", "tgl"} {
			if a[k] != b[k] {
				return a[k].(string) < b[k].(string)
			}
		}
		if oa, ob := order(a), order(b); oa != ob {
			return oa < ob
		}
		return a["pekerja"].(string) < b["pekerja"].(string)
	})
	total, groups := Totals(alatCols, out, "afdeling_id", "afdeling")
	ratios := func(t Row) {
		t["kepatuhan_pct"] = pct(asFloat(t["alat_tercek"]), asFloat(t["alat_wajib"]))
		t["apd_pct"] = pct(asFloat(t["apd_tercek"]), asFloat(t["apd_wajib"]))
	}
	ratios(total)
	for i := range groups {
		ratios(groups[i].Total)
	}

	notes := []string{"Alat wajib = alat yang sudah diterima pekerja sampai tanggal itu; tercek = alat yang tercatat di cek harian absensi itu (paling banyak sebanyak alat wajib). Pekerja yang lengkap dan yang tanpa alat digabung per tanggal dan afdeling; pekerja yang belum lengkap ditampilkan satu per satu."}
	low, unchecked := 0, 0
	var days []string
	seen := map[string]bool{}
	for k, c := range day {
		if c["alat_wajib"] > 0 && float64(c["alat_tercek"])*100 < float64(minPct)*float64(c["alat_wajib"]) {
			low++
		}
		if c["tidak_dicek"] > 0 {
			unchecked++
		}
		if noProgram[k] && !seen[k.tgl] {
			seen[k.tgl] = true
			days = append(days, k.tgl)
		}
	}
	if low > 0 || unchecked > 0 {
		notes = append(notes, fmt.Sprintf("Bertanda: %s tanggal × afdeling dengan KEPATUHAN < %d%%, %s dengan pekerja TIDAK DICEK.", thousands(int64(low)), minPct, thousands(int64(unchecked))))
	}
	if len(days) > 0 {
		sort.Strings(days)
		notes = append(notes, fmt.Sprintf("Hari tanpa program cek (ada absensi beralat, tidak ada satu pun cek di afdeling itu): %s. Kepatuhannya 0%% dan tetap dihitung di total.", strings.Join(days, ", ")))
	}
	if len(raw) == 0 {
		notes = append(notes, "Tidak ada absensi pada periode ini.")
	}
	if missing := missingTools(u, raw); missing > 0 {
		notes = append(notes, fmt.Sprintf("%d alat tidak ada di master alat; dihitung bukan APD dan ditampilkan dengan id-nya.", missing))
	}
	return &Result{Columns: alatCols, Rows: out, Groups: groups, Total: total, Notes: notes, Drill: []string{"afdeling", "tgl", "pekerja"}, Detail: alatDetail}
}

// missingTools counts the tool ids of the data that the tool master does not hold.
func missingTools(u *route.Unit, raw []alatRow) int {
	miss := map[int64]bool{}
	for _, x := range raw {
		for _, ids := range [][]int64{x.wajib, x.cek} {
			for _, id := range ids {
				if _, ok := u.Tools[id]; !ok {
					miss[id] = true
				}
			}
		}
	}
	return len(miss)
}
