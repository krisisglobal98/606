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

// Hadir: Kehadiran Harian & Rekap HK, one row per date × afdeling. Definition from DOPIMS (11 Dec 2026):
//   - HR.trx_attendance, is_deleted = false, afdeling of the BU, date in the period;
//   - absensi = rows, pekerja = distinct employee_workinfo_id, tanpa_kode = attendance_code_id NULL,
//     hk / hk_absensi / hk_premi = sums as DOPIMS stored them, mandor = attendance_category_name 'Mandor';
//   - one count per attendance code (ms_attendancecode.code by id, never a hard-coded id); codes without any row in
//     the period are left out;
//   - derived (not part of the DOPIMS diff): hari_kerja = absensi − MG − HB, % hadir = HD ÷ hari_kerja,
//     sakit = SKM + SKK + SKB, izin = P1 + P2 + P3.
type Hadir struct{}

func (Hadir) ID() string     { return "kehadiran-harian" }
func (Hadir) Name() string   { return "Kehadiran Harian & Rekap HK" }
func (Hadir) Module() string { return "HR" }
func (Hadir) Description() string {
	return "Absensi per tanggal dan afdeling: jumlah absensi dan pekerja, HK, mandor, jumlah per kode absensi (hadir, Minggu, sakit, cuti, izin, mangkir, …) dan persen hadir."
}
func (Hadir) MaxDays() int { return 31 }

func (Hadir) Needs() []Need {
	return []Need{
		{"HR", "trx_attendance", []string{"id", "businessunitdivision_id", "employee_workinfo_id", "date", "attendance_code_id", "attendance_category_name", "hk", "hk_absensi", "hk_premi",
			"checkin_time", "checkout_time", "attendance_source", "is_deleted"}},
	}
}

// hadirSQL: $1 afdeling ids, $2 first day, $3 day after the last. One row per date × afdeling × code (code -1:
// the date × afdeling totals).
const hadirSQL = `WITH t AS (
  SELECT t.date AS tgl, t.businessunitdivision_id AS budiv, t.employee_workinfo_id AS emp, t.attendance_code_id AS code,
         COALESCE(t.hk, 0) AS hk, COALESCE(t.hk_absensi, 0) AS hka, COALESCE(t.hk_premi, 0) AS hkp,
         COALESCE(t.attendance_category_name, '') = 'Mandor' AS mandor
  FROM "HR".trx_attendance t
  WHERE t.is_deleted = false AND t.businessunitdivision_id = ANY($1::bigint[]) AND t.date >= $2::date AND t.date < $3::date
)
SELECT to_char(tgl, 'YYYY-MM-DD'), budiv, -1::bigint, count(*), count(DISTINCT emp), count(*) FILTER (WHERE code IS NULL),
       sum(hk)::float8, sum(hka)::float8, sum(hkp)::float8, count(*) FILTER (WHERE mandor)
FROM t GROUP BY 1, 2
UNION ALL
SELECT to_char(tgl, 'YYYY-MM-DD'), budiv, code, count(*), 0, 0, 0, 0, 0, 0
FROM t WHERE code IS NOT NULL GROUP BY 1, 2, 3`

type hadirRow struct {
	tgl                string
	budiv, code        int64
	n, pekerja, noCode int64
	hk, hka, hkp       float64
	mandor             int64
}

func (Hadir) Run(ctx context.Context, tx pgx.Tx, u *route.Unit, p Params) (*Result, error) {
	if u.AttCodesErr != "" {
		return nil, &DisabledError{Msg: "Laporan ini belum bisa dijalankan: " + u.AttCodesErr}
	}
	if p.Detail {
		return hadirDetail(ctx, tx, u, p)
	}
	rows, err := tx.Query(ctx, hadirSQL, p.DivisionIDs(u), p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var raw []hadirRow
	for rows.Next() {
		var x hadirRow
		if err := rows.Scan(&x.tgl, &x.budiv, &x.code, &x.n, &x.pekerja, &x.noCode, &x.hk, &x.hka, &x.hkp, &x.mandor); err != nil {
			return nil, err
		}
		raw = append(raw, x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return hadirResult(u, raw), nil
}

// codeCol is the column id of an attendance code.
func codeCol(code string) string { return "k_" + code }

// hadirResult builds one row per date × afdeling with a column per code seen (separate from SQL for tests).
func hadirResult(u *route.Unit, raw []hadirRow) *Result {
	codeOf := func(id int64) (string, string) {
		if c, ok := u.AttCodes[id]; ok && strings.TrimSpace(c.Code) != "" {
			return strings.ToUpper(strings.TrimSpace(c.Code)), strings.TrimSpace(c.Name)
		}
		return "#" + strconv.FormatInt(id, 10), ""
	}
	byKey := map[string]Row{}
	names := map[string]string{}
	unknown := 0
	get := func(tgl string, budiv int64) Row {
		k := strconv.FormatInt(budiv, 10) + "|" + tgl
		if r, ok := byKey[k]; ok {
			return r
		}
		afdKey := strconv.FormatInt(budiv, 10)
		afd := "#" + afdKey
		if d, ok := u.Division(budiv); ok && d.Code != "" {
			afd = d.Code
		}
		r := Row{"afdeling": afd, "afdeling_id": afdKey, "tgl": tgl, "tgl_id": k}
		byKey[k] = r
		return r
	}
	for _, x := range raw {
		r := get(x.tgl, x.budiv)
		if x.code == -1 {
			r["absensi"], r["pekerja"], r["tanpa_kode"], r["mandor"] = x.n, x.pekerja, x.noCode, x.mandor
			r["hk"], r["hk_absensi"], r["hk_premi"] = Round(x.hk, 6), Round(x.hka, 6), Round(x.hkp, 6)
			continue
		}
		code, name := codeOf(x.code)
		if strings.HasPrefix(code, "#") {
			unknown++
		}
		if _, ok := names[code]; !ok || names[code] == "" {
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
		{ID: "tgl", Label: "Tanggal", Type: "date"},
		{ID: "absensi", Label: "Absensi", Type: "int", Sum: true},
		{ID: "pekerja", Label: "Pekerja", Type: "int", Sum: true},
		{ID: "mandor", Label: "Mandor", Type: "int", Sum: true},
		{ID: "hk", Label: "HK", Type: "num", Decimals: 2, Sum: true},
		{ID: "hk_absensi", Label: "HK Absensi", Type: "num", Decimals: 2, Sum: true},
		{ID: "hk_premi", Label: "HK Premi", Type: "num", Decimals: 2, Sum: true},
		{ID: "hari_kerja", Label: "Absensi Hari Kerja", Type: "int", Sum: true},
		{ID: "pct_hadir", Label: "Hadir", Type: "num", Unit: "%", Decimals: 1, Num: codeCol("HD"), Den: "hari_kerja", Scale: 100},
		{ID: "sakit", Label: "Sakit", Type: "int", Sum: true},
		{ID: "izin", Label: "Izin", Type: "int", Sum: true},
	}
	for _, c := range codes {
		label := c
		if names[c] != "" {
			label = c + " · " + names[c]
		}
		cols = append(cols, Column{ID: codeCol(c), Label: label, Type: "int", Sum: true})
	}
	cols = append(cols, Column{ID: "tanpa_kode", Label: "Tanpa Kode", Type: "int", Sum: true})

	n := func(r Row, code string) int64 { v, _ := r[codeCol(code)].(int64); return v }
	out := make([]Row, 0, len(byKey))
	for _, r := range byKey {
		for _, c := range codes {
			if _, ok := r[codeCol(c)]; !ok {
				r[codeCol(c)] = int64(0)
			}
		}
		for _, k := range []string{"absensi", "pekerja", "tanpa_kode", "mandor"} {
			if _, ok := r[k]; !ok {
				r[k] = int64(0)
			}
		}
		for _, k := range []string{"hk", "hk_absensi", "hk_premi"} {
			if _, ok := r[k]; !ok {
				r[k] = 0.0
			}
		}
		r["hari_kerja"] = r["absensi"].(int64) - n(r, "MG") - n(r, "HB")
		r["sakit"] = n(r, "SKM") + n(r, "SKK") + n(r, "SKB")
		r["izin"] = n(r, "P1") + n(r, "P2") + n(r, "P3")
		r["pct_hadir"] = pct(float64(n(r, "HD")), float64(r["hari_kerja"].(int64)))
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a["afdeling"] != b["afdeling"] {
			return a["afdeling"].(string) < b["afdeling"].(string)
		}
		return a["tgl"].(string) < b["tgl"].(string)
	})
	total, groups := Totals(cols, out, "afdeling_id", "afdeling")
	fill := func(t Row) { t["pct_hadir"] = pct(asFloat(t[codeCol("HD")]), asFloat(t["hari_kerja"])) }
	fill(total)
	for i := range groups {
		fill(groups[i].Total)
	}
	notes := []string{"Satu baris per tanggal dan afdeling. Pekerja dijumlahkan per hari (pekerja yang sama di dua hari terhitung dua kali di subtotal). HK seperti yang disimpan DOPIMS. % hadir = HD ÷ (absensi − MG − HB); sakit = SKM + SKK + SKB; izin = P1 + P2 + P3. Kode absensi yang tidak muncul pada periode ini tidak ditampilkan."}
	if t, _ := total["tanpa_kode"].(int64); t > 0 {
		notes = append(notes, fmt.Sprintf("%s absensi tanpa kode absensi.", thousands(t)))
	}
	if unknown > 0 {
		notes = append(notes, "Ada kode absensi yang tidak ada di master; ditampilkan dengan id-nya.")
	}
	if len(out) == 0 {
		notes = append(notes, "Tidak ada absensi pada periode ini.")
	}
	return &Result{Columns: cols, Rows: out, Groups: groups, Total: total, Notes: notes, Drill: []string{"afdeling", "tgl"},
		Detail: &Detail{Label: "Karyawan", Params: hadirDetailParams}}
}
