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

// Mangkir: one row per worker with at least one MK/DMK in the period. Definition from DOPIMS (11 Dec 2026):
//   - HR.trx_attendance, is_deleted = false, afdeling of the BU, date in the period; rows with code MG (Minggu) or HB
//     (hari besar) are dropped first, so they neither break nor extend a run; rows without a code count as "other";
//   - mk / dmk: rows with that code; hari_kerja_tercatat: rows left (without MG/HB); terakhir: last MK/DMK date;
//   - berturut: gaps and islands over the worker's rows in date order: a run is consecutive MK/DMK rows not
//     interrupted by another code (dates without a row are ignored); berturut_max / berturut_mulai: the longest run
//     and its first date (the earliest among equally long ones);
//   - afdeling: the largest afdeling id of the worker's rows (a worker who moved shows once).
//
// Flag: MANGKIR ≥ n HARI BERTURUT (n = Berturut, DOD_GATE_MANGKIR_BERTURUT, default 5): candidate for termination
// as resigning (PP 35/2021).
type Mangkir struct {
	Berturut int
}

func (Mangkir) ID() string     { return "mangkir" }
func (Mangkir) Name() string   { return "Mangkir" }
func (Mangkir) Module() string { return "HR" }
func (Mangkir) Description() string {
	return "Pekerja yang mangkir (MK/DMK): jumlah mangkir, mangkir berturut-turut terpanjang dan tanggal mulainya, kandidat PHK mengundurkan diri."
}
func (Mangkir) MaxDays() int { return 184 }

func (Mangkir) Needs() []Need {
	return []Need{
		{"HR", "trx_attendance", []string{"id", "businessunitdivision_id", "employee_workinfo_id", "date", "attendance_code_id", "is_deleted"}},
	}
}

// mangkirSQL: $1 afdeling ids, $2 first day, $3 day after the last, $4 MK ids, $5 DMK ids, $6 MG and HB ids.
const mangkirSQL = `WITH a AS (
  SELECT t.id, t.employee_workinfo_id AS emp, t.businessunitdivision_id AS budiv, t.date AS tgl,
         COALESCE(t.attendance_code_id = ANY($4::bigint[]), false) AS is_mk, COALESCE(t.attendance_code_id = ANY($5::bigint[]), false) AS is_dmk
  FROM "HR".trx_attendance t
  WHERE t.is_deleted = false AND t.businessunitdivision_id = ANY($1::bigint[]) AND t.date >= $2::date AND t.date < $3::date
    AND t.employee_workinfo_id IS NOT NULL AND (t.attendance_code_id IS NULL OR NOT t.attendance_code_id = ANY($6::bigint[]))
), s AS (
  SELECT a.*, row_number() OVER (PARTITION BY a.emp ORDER BY a.tgl, a.id) AS rn
  FROM a WHERE a.emp IN (SELECT emp FROM a WHERE is_mk OR is_dmk)
), g AS (
  SELECT emp, tgl, rn - row_number() OVER (PARTITION BY emp ORDER BY tgl, id) AS grp FROM s WHERE is_mk OR is_dmk
), isl AS (
  SELECT emp, grp, min(tgl) AS mulai, count(*) AS len FROM g GROUP BY 1, 2
), best AS (
  SELECT DISTINCT ON (emp) emp, len, mulai FROM isl ORDER BY emp, len DESC, mulai
)
SELECT s.emp, max(s.budiv), count(*) FILTER (WHERE s.is_mk), count(*) FILTER (WHERE s.is_dmk), count(*),
       to_char(max(s.tgl) FILTER (WHERE s.is_mk OR s.is_dmk), 'YYYY-MM-DD'), b.len, to_char(b.mulai, 'YYYY-MM-DD')
FROM s JOIN best b ON b.emp = s.emp
GROUP BY s.emp, b.len, b.mulai`

type mangkirRow struct {
	emp, budiv    int64
	mk, dmk, hari int64
	terakhir      string
	berturut      int64
	mulai         string
}

// codeIDs: the ids of attendance codes by code (never hard-coded ids).
func codeIDs(u *route.Unit, codes ...string) []int64 {
	want := map[string]bool{}
	for _, c := range codes {
		want[c] = true
	}
	out := []int64{}
	for id, c := range u.AttCodes {
		if want[strings.ToUpper(strings.TrimSpace(c.Code))] {
			out = append(out, id)
		}
	}
	return out
}

func (r Mangkir) Run(ctx context.Context, tx pgx.Tx, u *route.Unit, p Params) (*Result, error) {
	if u.AttCodesErr != "" {
		return nil, &DisabledError{Msg: "Laporan ini belum bisa dijalankan: " + u.AttCodesErr}
	}
	rows, err := tx.Query(ctx, mangkirSQL, p.DivisionIDs(u), p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02"),
		codeIDs(u, "MK"), codeIDs(u, "DMK"), codeIDs(u, "MG", "HB"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var raw []mangkirRow
	for rows.Next() {
		var x mangkirRow
		if err := rows.Scan(&x.emp, &x.budiv, &x.mk, &x.dmk, &x.hari, &x.terakhir, &x.berturut, &x.mulai); err != nil {
			return nil, err
		}
		raw = append(raw, x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	n := r.Berturut
	if n <= 0 {
		n = 5
	}
	return mangkirResult(u, raw, n), nil
}

var mangkirCols = []Column{
	{ID: "afdeling", Label: "Afdeling", Type: "text"},
	{ID: "pekerja", Label: "Pekerja", Type: "text"},
	{ID: "nik", Label: "NIK", Type: "text"},
	{ID: "nama", Label: "Nama", Type: "text"},
	{ID: "pekerja_n", Label: "Pekerja Mangkir", Type: "int", Sum: true},
	{ID: "mk", Label: "MK", Type: "int", Sum: true},
	{ID: "dmk", Label: "DMK", Type: "int", Sum: true},
	{ID: "hari_kerja_tercatat", Label: "Hari Kerja Tercatat", Type: "int", Sum: true},
	{ID: "terakhir", Label: "Mangkir Terakhir", Type: "date"},
	{ID: "berturut_max", Label: "Berturut-turut Terpanjang", Type: "int", Unit: "hari"},
	{ID: "berturut_mulai", Label: "Mulai", Type: "date"},
	{ID: "kandidat_phk", Label: "Kandidat PHK", Type: "int", Sum: true},
	{ID: "tanda", Label: "Tanda", Type: "text"},
}

// employeeLabel: NIK and name of a worker, or its id when the master does not hold it.
func employeeLabel(u *route.Unit, emp int64) (string, string, string) {
	e, ok := u.Employees[emp]
	nik, name := strings.TrimSpace(e.NIK), strings.TrimSpace(e.Name)
	switch {
	case ok && nik != "" && name != "":
		return nik + " · " + name, nik, name
	case ok && nik != "":
		return nik, nik, name
	case ok && name != "":
		return name, nik, name
	}
	return "#" + strconv.FormatInt(emp, 10), nik, name
}

// mangkirResult labels, flags and orders the workers (separate from SQL for tests).
func mangkirResult(u *route.Unit, raw []mangkirRow, n int) *Result {
	flag := fmt.Sprintf("MANGKIR ≥ %d HARI BERTURUT", n)
	out := make([]Row, 0, len(raw))
	kandidat := int64(0)
	for _, x := range raw {
		afdKey := strconv.FormatInt(x.budiv, 10)
		afd := "#" + afdKey
		if d, ok := u.Division(x.budiv); ok && d.Code != "" {
			afd = d.Code
		}
		label, nik, name := employeeLabel(u, x.emp)
		row := Row{"afdeling": afd, "afdeling_id": afdKey, "pekerja": label, "pekerja_id": strconv.FormatInt(x.emp, 10),
			"employee_workinfo_id": strconv.FormatInt(x.emp, 10), "nik": nik, "nama": name, "pekerja_n": int64(1),
			"mk": x.mk, "dmk": x.dmk, "hari_kerja_tercatat": x.hari, "terakhir": x.terakhir, "berturut_max": x.berturut,
			"berturut_mulai": x.mulai, "kandidat_phk": int64(0), "tanda": ""}
		if x.berturut >= int64(n) {
			row["kandidat_phk"], row["tanda"] = int64(1), flag
			kandidat++
		}
		out = append(out, row)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a["berturut_max"] != b["berturut_max"] {
			return a["berturut_max"].(int64) > b["berturut_max"].(int64)
		}
		if a["mk"] != b["mk"] {
			return a["mk"].(int64) > b["mk"].(int64)
		}
		if a["afdeling"] != b["afdeling"] {
			return a["afdeling"].(string) < b["afdeling"].(string)
		}
		return a["pekerja"].(string) < b["pekerja"].(string)
	})
	total, groups := Totals(mangkirCols, out, "afdeling_id", "afdeling")
	notes := []string{fmt.Sprintf("Hanya pekerja yang punya MK atau DMK. Absensi MG (Minggu) dan HB (hari besar) tidak dihitung dan tidak memutus rangkaian; tanggal tanpa absensi diabaikan. Berturut-turut = MK/DMK berurutan tanpa diselingi kode lain; %d hari atau lebih adalah kandidat PHK mengundurkan diri (PP 35/2021).", n)}
	if u.EmployeesErr != "" {
		notes = append(notes, "NIK dan nama belum bisa dibaca (ditampilkan id pekerja): "+u.EmployeesErr)
	}
	if kandidat > 0 {
		notes = append(notes, fmt.Sprintf("Bertanda: %d pekerja %s.", kandidat, flag))
	}
	if len(out) == 0 {
		notes = append(notes, "Tidak ada mangkir pada periode ini.")
	}
	return &Result{Columns: mangkirCols, Rows: out, Groups: groups, Total: total, Notes: notes, Drill: []string{"afdeling", "pekerja"}}
}
