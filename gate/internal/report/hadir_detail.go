package report

import (
	"context"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"dod/gate/internal/route"
)

// Kehadiran Harian down to the worker (owner 11 Dec 2026: the smallest HR level is NIK and name). A month of a BU is
// more attendances than one page, so they are read per date × afdeling when that row is opened (Params.Detail).

func (Hadir) DetailLabel() string { return "Karyawan" }

// hadirDetailParams: the request of the rows under a date × afdeling row.
var hadirDetailParams = map[string]string{"dateFrom": "tgl", "dateTo": "tgl", "afdeling": "afdeling_id"}

// hadirDetailSQL: $1 afdeling ids, $2 first day, $3 day after the last. One row per attendance.
const hadirDetailSQL = `SELECT t.id, to_char(t.date, 'YYYY-MM-DD'), t.businessunitdivision_id, COALESCE(t.employee_workinfo_id, 0), COALESCE(t.attendance_code_id, 0),
       COALESCE(t.attendance_category_name, '') = 'Mandor', COALESCE(t.hk, 0)::float8, COALESCE(t.hk_absensi, 0)::float8, COALESCE(t.hk_premi, 0)::float8,
       COALESCE(to_char(t.checkin_time, 'YYYY-MM-DD HH24:MI:SS'), ''), COALESCE(to_char(t.checkout_time, 'YYYY-MM-DD HH24:MI:SS'), ''),
       COALESCE(t.attendance_source, '')
FROM "HR".trx_attendance t
WHERE t.is_deleted = false AND t.businessunitdivision_id = ANY($1::bigint[]) AND t.date >= $2::date AND t.date < $3::date
ORDER BY t.date, t.businessunitdivision_id, t.id`

type hadirDetailRow struct {
	id                 int64
	tgl                string
	budiv, emp, code   int64
	mandor             bool
	hk, hka, hkp       float64
	masuk, pulang, src string
}

func hadirDetail(ctx context.Context, tx pgx.Tx, u *route.Unit, p Params) (*Result, error) {
	rows, err := tx.Query(ctx, hadirDetailSQL, p.DivisionIDs(u), p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var raw []hadirDetailRow
	for rows.Next() {
		var x hadirDetailRow
		if err := rows.Scan(&x.id, &x.tgl, &x.budiv, &x.emp, &x.code, &x.mandor, &x.hk, &x.hka, &x.hkp, &x.masuk, &x.pulang, &x.src); err != nil {
			return nil, err
		}
		raw = append(raw, x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var missing []int64
	seen := map[int64]bool{}
	for _, x := range raw {
		if _, ok := u.Employees[x.emp]; !ok && x.emp != 0 && !seen[x.emp] {
			seen[x.emp] = true
			missing = append(missing, x.emp)
		}
	}
	return hadirDetailResult(u, raw, u.OtherNIKs(ctx, missing)), nil
}

// hadirDetailResult: one row per attendance with the counts of a date × afdeling row (1 for its code), so the rows
// line up under it; who and when go in the label (separate from SQL for tests).
func hadirDetailResult(u *route.Unit, raw []hadirDetailRow, other map[int64]string) *Result {
	cols := []Column{
		{ID: "detail", Label: "Karyawan", Type: "text"},
		{ID: "tgl", Label: "Tanggal", Type: "date"},
		{ID: "afdeling", Label: "Afdeling", Type: "text"},
		{ID: "absensi_id", Label: "ID Absensi", Type: "text"},
		{ID: "nik", Label: "NIK", Type: "text"},
		{ID: "nama", Label: "Nama", Type: "text"},
		{ID: "kode", Label: "Kode", Type: "text"},
		{ID: "jam_masuk", Label: "Jam Masuk", Type: "text"},
		{ID: "jam_pulang", Label: "Jam Pulang", Type: "text"},
		{ID: "sumber", Label: "Sumber", Type: "text"},
		{ID: "absensi", Label: "Absensi", Type: "int", Sum: true},
		{ID: "hk", Label: "HK", Type: "num", Decimals: 2, Sum: true},
		{ID: "hk_absensi", Label: "HK Absensi", Type: "num", Decimals: 2, Sum: true},
		{ID: "hk_premi", Label: "HK Premi", Type: "num", Decimals: 2, Sum: true},
	}
	out := make([]Row, 0, len(raw))
	for _, x := range raw {
		afd := "#" + strconv.FormatInt(x.budiv, 10)
		if d, ok := u.Division(x.budiv); ok && d.Code != "" {
			afd = d.Code
		}
		nik, name := "", ""
		if x.emp != 0 {
			_, nik, name = employeeLabel(u, x.emp)
			if _, ok := u.Employees[x.emp]; !ok {
				nik = strings.TrimSpace(other[x.emp])
			}
		}
		kode := ""
		if c, ok := u.AttCodes[x.code]; ok && strings.TrimSpace(c.Code) != "" {
			kode = strings.ToUpper(strings.TrimSpace(c.Code))
		} else if x.code != 0 {
			kode = "#" + strconv.FormatInt(x.code, 10)
		}
		who := nik
		if who == "" {
			who = "tanpa pekerja"
		}
		if name != "" {
			who += " · " + name
		}
		label := who
		if kode != "" {
			label += " · " + kode
		}
		if t := hhmm(x.masuk) + "–" + hhmm(x.pulang); t != "–" {
			label += " · " + t
		}
		r := Row{"detail": label, "tgl": x.tgl, "afdeling": afd, "afdeling_id": strconv.FormatInt(x.budiv, 10), "absensi_id": strconv.FormatInt(x.id, 10),
			"employee_workinfo_id": strconv.FormatInt(x.emp, 10), "nik": nik, "nama": name, "kode": kode, "jam_masuk": x.masuk, "jam_pulang": x.pulang,
			"sumber": x.src, "absensi": int64(1), "pekerja": int64(1), "mandor": int64(0), "tanpa_kode": int64(0),
			"hk": Round(x.hk, 6), "hk_absensi": Round(x.hka, 6), "hk_premi": Round(x.hkp, 6), "hari_kerja": int64(1), "sakit": int64(0), "izin": int64(0)}
		if x.emp == 0 {
			r["pekerja"] = int64(0)
		}
		if x.mandor {
			r["mandor"] = int64(1)
		}
		switch kode {
		case "":
			r["tanpa_kode"] = int64(1)
		case "MG", "HB":
			r["hari_kerja"] = int64(0)
		case "SKM", "SKK", "SKB":
			r["sakit"] = int64(1)
		case "P1", "P2", "P3":
			r["izin"] = int64(1)
		}
		if kode != "" {
			r[codeCol(kode)] = int64(1)
		}
		r["pct_hadir"] = nil
		if r["hari_kerja"] == int64(1) {
			r["pct_hadir"] = 0.0
			if kode == "HD" {
				r["pct_hadir"] = 100.0
			}
		}
		out = append(out, r)
	}
	total, _ := Totals(cols, out, "", "")
	return &Result{Columns: cols, Rows: out, Total: total, Notes: []string{"Satu baris per absensi."}}
}

// hhmm is the clock of a 'YYYY-MM-DD HH24:MI:SS' time ("" when empty).
func hhmm(ts string) string {
	if len(ts) >= 16 {
		return ts[11:16]
	}
	return ""
}
