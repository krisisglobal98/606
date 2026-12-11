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

// HKPekerja: Rekap HK per Pekerja, one row per afdeling (of the attendance) × worker over the whole period.
// Definition from DOPIMS (11 Dec 2026): HR.trx_attendance, is_deleted = false, afdeling of the BU, date in the
// period; kategori = max(attendance_category_name); absensi = rows; hd = HD; libur = MG + HB; hari_kerja = absensi −
// libur; mangkir = MK + DMK; hk = Σ hk; % hadir = hd ÷ hari_kerja × 100; one count per attendance code as in
// Kehadiran Harian. Flag PINDAH AFDELING: the worker has rows in more than one afdeling in the period.
type HKPekerja struct{}

func (HKPekerja) ID() string     { return "rekap-hk-pekerja" }
func (HKPekerja) Name() string   { return "Rekap HK per Pekerja" }
func (HKPekerja) Module() string { return "HR" }
func (HKPekerja) Description() string {
	return "Per pekerja untuk seluruh periode: absensi, hadir, libur, hari kerja, mangkir, HK, persen hadir dan jumlah per kode absensi."
}
func (HKPekerja) MaxDays() int { return 31 }

func (HKPekerja) Needs() []Need {
	return []Need{
		{"HR", "trx_attendance", []string{"businessunitdivision_id", "employee_workinfo_id", "date", "attendance_code_id", "attendance_category_name", "hk", "is_deleted"}},
	}
}

// hkPekerjaSQL: $1 afdeling ids, $2 first day, $3 day after the last. Code -1: the worker's totals.
const hkPekerjaSQL = `WITH t AS (
  SELECT t.businessunitdivision_id AS budiv, COALESCE(t.employee_workinfo_id, 0) AS emp, t.attendance_code_id AS code,
         COALESCE(t.hk, 0) AS hk, t.attendance_category_name AS kat
  FROM "HR".trx_attendance t
  WHERE t.is_deleted = false AND t.businessunitdivision_id = ANY($1::bigint[]) AND t.date >= $2::date AND t.date < $3::date
)
SELECT budiv, emp, -1::bigint, count(*), COALESCE(max(kat), ''), sum(hk)::float8 FROM t GROUP BY 1, 2
UNION ALL
SELECT budiv, emp, code, count(*), '', 0 FROM t WHERE code IS NOT NULL GROUP BY 1, 2, 3`

type hkPekerjaRow struct {
	budiv, emp, code int64
	n                int64
	kat              string
	hk               float64
}

func (HKPekerja) Run(ctx context.Context, tx pgx.Tx, u *route.Unit, p Params) (*Result, error) {
	if u.AttCodesErr != "" {
		return nil, &DisabledError{Msg: "Laporan ini belum bisa dijalankan: " + u.AttCodesErr}
	}
	rows, err := tx.Query(ctx, hkPekerjaSQL, p.DivisionIDs(u), p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var raw []hkPekerjaRow
	for rows.Next() {
		var x hkPekerjaRow
		if err := rows.Scan(&x.budiv, &x.emp, &x.code, &x.n, &x.kat, &x.hk); err != nil {
			return nil, err
		}
		raw = append(raw, x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return hkPekerjaResult(u, raw), nil
}

// hkPekerjaResult builds one row per afdeling × worker with a column per code seen (separate from SQL for tests).
func hkPekerjaResult(u *route.Unit, raw []hkPekerjaRow) *Result {
	codeOf := func(id int64) (string, string) {
		if c, ok := u.AttCodes[id]; ok && strings.TrimSpace(c.Code) != "" {
			return strings.ToUpper(strings.TrimSpace(c.Code)), strings.TrimSpace(c.Name)
		}
		return "#" + strconv.FormatInt(id, 10), ""
	}
	byKey := map[string]Row{}
	afds := map[int64]map[int64]bool{}
	names := map[string]string{}
	get := func(budiv, emp int64) Row {
		k := strconv.FormatInt(budiv, 10) + "|" + strconv.FormatInt(emp, 10)
		if r, ok := byKey[k]; ok {
			return r
		}
		afdKey := strconv.FormatInt(budiv, 10)
		afd := "#" + afdKey
		if d, ok := u.Division(budiv); ok && d.Code != "" {
			afd = d.Code
		}
		label, nik, name := employeeLabel(u, emp)
		r := Row{"afdeling": afd, "afdeling_id": afdKey, "pekerja": label, "pekerja_id": k, "employee_workinfo_id": strconv.FormatInt(emp, 10),
			"nik": nik, "nama": name, "pekerja_n": int64(1), "kategori": "", "absensi": int64(0), "hk": 0.0, "tanda": ""}
		byKey[k] = r
		if afds[emp] == nil {
			afds[emp] = map[int64]bool{}
		}
		afds[emp][budiv] = true
		return r
	}
	for _, x := range raw {
		r := get(x.budiv, x.emp)
		if x.code == -1 {
			r["absensi"], r["kategori"], r["hk"] = x.n, x.kat, Round(x.hk, 6)
			continue
		}
		code, name := codeOf(x.code)
		if names[code] == "" {
			names[code] = name
		}
		v, _ := r[codeCol(code)].(int64)
		r[codeCol(code)] = v + x.n
	}
	codes := make([]string, 0, len(names))
	for c := range names {
		codes = append(codes, c)
	}
	sort.Strings(codes)
	cols := []Column{
		{ID: "afdeling", Label: "Afdeling", Type: "text"},
		{ID: "pekerja", Label: "Pekerja", Type: "text"},
		{ID: "nik", Label: "NIK", Type: "text"},
		{ID: "nama", Label: "Nama", Type: "text"},
		{ID: "kategori", Label: "Kategori", Type: "text"},
		{ID: "pekerja_n", Label: "Pekerja", Type: "int", Sum: true},
		{ID: "absensi", Label: "Absensi", Type: "int", Sum: true},
		{ID: "hd", Label: "Hadir (HD)", Type: "int", Sum: true},
		{ID: "libur", Label: "Libur (MG+HB)", Type: "int", Sum: true},
		{ID: "hari_kerja", Label: "Hari Kerja", Type: "int", Sum: true},
		{ID: "mangkir", Label: "Mangkir (MK+DMK)", Type: "int", Sum: true},
		{ID: "hk", Label: "HK", Type: "num", Decimals: 2, Sum: true},
		{ID: "pct_hadir", Label: "Hadir", Type: "num", Unit: "%", Decimals: 2, Num: "hd", Den: "hari_kerja", Scale: 100},
	}
	for _, c := range codes {
		label := c
		if names[c] != "" {
			label = c + " · " + names[c]
		}
		cols = append(cols, Column{ID: codeCol(c), Label: label, Type: "int", Sum: true})
	}
	cols = append(cols, Column{ID: "tanda", Label: "Tanda", Type: "text"})

	n := func(r Row, code string) int64 { v, _ := r[codeCol(code)].(int64); return v }
	out := make([]Row, 0, len(byKey))
	moved := map[int64]bool{}
	for _, r := range byKey {
		for _, c := range codes {
			if _, ok := r[codeCol(c)]; !ok {
				r[codeCol(c)] = int64(0)
			}
		}
		r["hd"] = n(r, "HD")
		r["libur"] = n(r, "MG") + n(r, "HB")
		r["hari_kerja"] = r["absensi"].(int64) - r["libur"].(int64)
		r["mangkir"] = n(r, "MK") + n(r, "DMK")
		r["pct_hadir"] = pct(float64(r["hd"].(int64)), float64(r["hari_kerja"].(int64)))
		emp, _ := strconv.ParseInt(r["employee_workinfo_id"].(string), 10, 64)
		if len(afds[emp]) > 1 {
			r["tanda"] = "PINDAH AFDELING"
			moved[emp] = true
		}
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		for _, k := range []string{"afdeling", "nik", "employee_workinfo_id"} {
			if a[k] != b[k] {
				return a[k].(string) < b[k].(string)
			}
		}
		return false
	})
	total, groups := Totals(cols, out, "afdeling_id", "afdeling")
	fill := func(t Row) { t["pct_hadir"] = pct(asFloat(t["hd"]), asFloat(t["hari_kerja"])) }
	fill(total)
	for i := range groups {
		fill(groups[i].Total)
	}
	notes := []string{"Satu baris per pekerja per afdeling absensinya untuk seluruh periode. Hari kerja = absensi − MG − HB; % hadir = HD ÷ hari kerja; mangkir = MK + DMK. Kode absensi yang tidak muncul pada periode ini tidak ditampilkan."}
	if u.EmployeesErr != "" {
		notes = append(notes, "NIK dan nama belum bisa dibaca (ditampilkan id pekerja): "+u.EmployeesErr)
	}
	if len(moved) > 0 {
		notes = append(notes, fmt.Sprintf("Bertanda: %d pekerja PINDAH AFDELING (muncul di lebih dari satu afdeling, satu baris per afdeling).", len(moved)))
	}
	if len(out) == 0 {
		notes = append(notes, "Tidak ada absensi pada periode ini.")
	}
	return &Result{Columns: cols, Rows: out, Groups: groups, Total: total, Notes: notes, Drill: []string{"afdeling", "pekerja"}}
}
