package report

import (
	"context"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"dod/gate/internal/route"
)

// Anomali: Anomali Kehadiran, one row per attendance × anomaly kind (one attendance can show up more than once).
// Definition from DOPIMS (11 Dec 2026), HR.trx_attendance, is_deleted = false, afdeling of the BU, date in the period:
//   - PEKERJA_KOSONG: employee_workinfo_id null or 0;
//   - DUPLIKAT: workinfo ≠ 0 with more than one attendance on the same date in the BU (every one is flagged);
//   - HD_TANPA_JAM: code HD without checkin_time;
//   - JAM_MASUK_JANGGAL: checkin_time::time < 04:00 or ≥ 11:00;
//   - TANGGAL_JAM_BEDA: checkin_time::date ≠ date, or checkout_time::date outside [date, date + 1];
//   - PULANG_SEBELUM_MASUK: checkout_time < checkin_time.
//
// Not flagged on purpose: one device used by many workers (a mandor's phone), location / photo (not granted), HD
// without BKM / harvest (later). The source (MOBILE, WEB, DUMMY, …) is shown so test data can be filtered out.
type Anomali struct{}

func (Anomali) ID() string     { return "anomali-kehadiran" }
func (Anomali) Name() string   { return "Anomali Kehadiran" }
func (Anomali) Module() string { return "HR" }
func (Anomali) Description() string {
	return "Absensi yang perlu dicek: tanpa pekerja, ganda di tanggal yang sama, HD tanpa jam masuk, jam masuk janggal, tanggal jam berbeda dari tanggal absensi, dan jam pulang sebelum jam masuk."
}
func (Anomali) MaxDays() int { return 366 }

func (Anomali) Needs() []Need {
	return []Need{
		{"HR", "trx_attendance", []string{"id", "businessunitdivision_id", "employee_workinfo_id", "date", "attendance_code_id", "attendance_source",
			"checkin_time", "checkout_time", "is_deleted"}},
	}
}

// anomaliSQL: $1 all afdeling ids of the BU (duplicates are counted over the whole BU), $2 first day, $3 day after
// the last, $4 afdeling ids shown, $5 HD code ids. Only attendances with at least one anomaly.
const anomaliSQL = `WITH t AS (
  SELECT t.id, t.date, t.businessunitdivision_id AS budiv, COALESCE(t.employee_workinfo_id, 0) AS emp, COALESCE(t.attendance_code_id, 0) AS code,
         COALESCE(t.attendance_source, '') AS src, t.checkin_time AS ci, t.checkout_time AS co,
         count(*) OVER (PARTITION BY COALESCE(t.employee_workinfo_id, 0), t.date) AS n_same
  FROM "HR".trx_attendance t
  WHERE t.is_deleted = false AND t.businessunitdivision_id = ANY($1::bigint[]) AND t.date >= $2::date AND t.date < $3::date
), f AS (
  SELECT t.*,
         emp = 0 AS kosong,
         emp <> 0 AND n_same > 1 AS duplikat,
         code = ANY($5::bigint[]) AND ci IS NULL AS hd_tanpa_jam,
         COALESCE(isfinite(ci) AND (ci::time < '04:00' OR ci::time >= '11:00'), false) AS jam_janggal,
         COALESCE(ci::date <> date, false) OR COALESCE(co::date < date OR co::date > date + 1, false) AS tgl_beda,
         COALESCE(co < ci, false) AS pulang_dulu
  FROM t WHERE budiv = ANY($4::bigint[])
)
SELECT id, to_char(date, 'YYYY-MM-DD'), budiv, emp, code, src, COALESCE(ci::text, ''), COALESCE(co::text, ''),
       kosong, duplikat, hd_tanpa_jam, jam_janggal, tgl_beda, pulang_dulu
FROM f WHERE kosong OR duplikat OR hd_tanpa_jam OR jam_janggal OR tgl_beda OR pulang_dulu`

type anomaliRow struct {
	id, budiv, emp, code int64
	tgl, src, ci, co     string
	flags                [6]bool // in anomaliKinds order
}

// anomaliKinds: codes as DOPIMS names them, in flag order, with a short explanation for the notes.
var anomaliKinds = [6][2]string{
	{"PEKERJA_KOSONG", "tanpa pekerja"},
	{"DUPLIKAT", "lebih dari satu absensi untuk pekerja yang sama di tanggal yang sama"},
	{"HD_TANPA_JAM", "kode HD tanpa jam masuk"},
	{"JAM_MASUK_JANGGAL", "jam masuk sebelum 04:00 atau mulai 11:00"},
	{"TANGGAL_JAM_BEDA", "tanggal jam masuk berbeda dari tanggal absensi, atau jam pulang di luar tanggal itu dan sehari sesudahnya"},
	{"PULANG_SEBELUM_MASUK", "jam pulang sebelum jam masuk"},
}

func (Anomali) Run(ctx context.Context, tx pgx.Tx, u *route.Unit, p Params) (*Result, error) {
	if u.AttCodesErr != "" {
		return nil, &DisabledError{Msg: "Laporan ini belum bisa dijalankan: " + u.AttCodesErr}
	}
	rows, err := tx.Query(ctx, anomaliSQL, u.DivisionIDs(), p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02"), p.DivisionIDs(u), codeIDs(u, "HD"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var raw []anomaliRow
	for rows.Next() {
		var x anomaliRow
		f := &x.flags
		if err := rows.Scan(&x.id, &x.tgl, &x.budiv, &x.emp, &x.code, &x.src, &x.ci, &x.co, &f[0], &f[1], &f[2], &f[3], &f[4], &f[5]); err != nil {
			return nil, err
		}
		raw = append(raw, x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Workers of another BU attending here: their NIK from the master (DOD shows NIK only for them).
	var missing []int64
	seen := map[int64]bool{}
	for _, x := range raw {
		if _, ok := u.Employees[x.emp]; !ok && x.emp != 0 && !seen[x.emp] {
			seen[x.emp] = true
			missing = append(missing, x.emp)
		}
	}
	return anomaliResult(u, raw, u.OtherNIKs(ctx, missing)), nil
}

var anomaliCols = []Column{
	{ID: "anomali", Label: "Anomali", Type: "text"},
	{ID: "afdeling", Label: "Afdeling", Type: "text"},
	{ID: "baris", Label: "Absensi", Type: "text"},
	{ID: "tgl", Label: "Tanggal", Type: "date"},
	{ID: "absensi_id", Label: "ID Absensi", Type: "text"},
	{ID: "nik", Label: "NIK", Type: "text"},
	{ID: "nama", Label: "Nama", Type: "text"},
	{ID: "kode", Label: "Kode", Type: "text"},
	{ID: "sumber", Label: "Sumber", Type: "text"},
	{ID: "jam_masuk", Label: "Jam Masuk", Type: "text"},
	{ID: "jam_pulang", Label: "Jam Pulang", Type: "text"},
	{ID: "n", Label: "Jumlah", Type: "int", Sum: true},
}

// anomaliResult expands each attendance into one row per anomaly (separate from SQL for tests).
func anomaliResult(u *route.Unit, raw []anomaliRow, other map[int64]string) *Result {
	out := make([]Row, 0, len(raw))
	for _, x := range raw {
		afdKey := strconv.FormatInt(x.budiv, 10)
		afd := "#" + afdKey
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
		if c, ok := u.AttCodes[x.code]; ok {
			kode = strings.ToUpper(strings.TrimSpace(c.Code))
		} else if x.code != 0 {
			kode = "#" + strconv.FormatInt(x.code, 10)
		}
		id := strconv.FormatInt(x.id, 10)
		who := nik
		if who == "" {
			who = "tanpa pekerja"
		}
		if name != "" {
			who += " · " + name
		}
		for i, on := range x.flags {
			if !on {
				continue
			}
			k := anomaliKinds[i][0]
			out = append(out, Row{"anomali": k, "anomali_id": k, "afdeling": afd, "afdeling_id": k + "|" + afdKey,
				"baris": x.tgl + " · " + who, "baris_id": k + "|" + id, "tgl": x.tgl, "absensi_id": id, "employee_workinfo_id": strconv.FormatInt(x.emp, 10),
				"nik": nik, "nama": name, "kode": kode, "sumber": x.src, "jam_masuk": x.ci, "jam_pulang": x.co, "n": int64(1), "_id": x.id})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		for _, k := range []string{"tgl", "afdeling", "anomali"} {
			if a[k] != b[k] {
				return a[k].(string) < b[k].(string)
			}
		}
		return a["_id"].(int64) < b["_id"].(int64)
	})
	for _, r := range out {
		delete(r, "_id")
	}
	total, groups := Totals(anomaliCols, out, "anomali_id", "anomali")
	notes := []string{"Satu absensi bisa muncul lebih dari sekali bila punya lebih dari satu anomali; Jumlah menghitung baris anomali, bukan absensi."}
	for _, k := range anomaliKinds {
		notes = append(notes, k[0]+": "+k[1]+".")
	}
	notes = append(notes, "Tidak ditandai: satu perangkat dipakai banyak pekerja (HP mandor, normal), lokasi dan foto (belum bisa dibaca), HD tanpa BKM atau panen (tahap berikutnya). Kolom Sumber (MOBILE, WEB, DUMMY, …) membantu menyaring data uji.")
	if len(out) == 0 {
		notes = append(notes, "Tidak ada anomali pada periode ini.")
	}
	return &Result{Columns: anomaliCols, Rows: out, Groups: groups, Total: total, Notes: notes, Drill: []string{"anomali", "afdeling", "baris"}, GroupLabel: "Anomali"}
}
