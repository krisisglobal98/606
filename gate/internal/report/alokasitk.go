package report

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5"

	"dod/gate/internal/route"
)

// AlokasiTK: Laporan Alokasi Tenaga Kerja, one BU and one calendar month, a row per item and a value per date 1–31
// (the layout of the printed report users know). Sources and definitions from DOPIMS (14 Dec 2026); owner decisions
// the same day:
//  1. Absensi: HR.trx_attendance (is_deleted = false, afdeling of the BU), COUNT of rows per attendance code (as the
//     DOPIMS Daftar Upah processor counts them), one row per code of ms_attendancecode; SK = SKM + SKK + SKB (DOPIMS
//     AL2002 definition). Total = every attendance row of the date.
//  2. Supervisi panen: attendance rows coded HD by attendance_category_name: Mandor I, Mandor (one row per jobgroup of
//     the gang: trx_attendance.gangheader_id → ms_gang_header.jobgroup_id → ms_jobgroup), Kerani.
//  3. Alokasi tenaga kerja: Keuangan.tr_costallocation, sourcetype 'EM' (the stored BKM labour allocation), Σ qty
//     (HK) per date over the upah lines only (reference_no UPFF = Aktivitas Blok, UPVH = Aktivitas Non Blok; the PREMI
//     lines repeat the same HK). The wage rate is never read.
//  4. Jumlah TK aktif (DOD definition, no stored DOPIMS figure): the latest ms_employee_workinfo per employee valid in
//     the month (in the order of the DOPIMS payroll employee list: valid_from, updated/created, id),
//     of this BU, join_date ≤ date and (no termination_date or termination_date ≥ date), per ms_employee_status code.
//  5. Varian (DOD definitions, approved by the owner): Absensi vs Jumlah TK = total attendance rows − active TK; HD vs
//     Alokasi = HD − (Total Supervisi + Total Alokasi); % Teralokasi = (Total Supervisi + Total Alokasi) ÷ HD.
//
// tr_costallocation has no afdeling, so the report is per BU only. A part whose source cannot be read yet (no
// privilege) is left empty and named in the notes; the other parts still show.
type alokasiTK struct{}

func AlokasiTK() Report { return alokasiTK{} }

func (alokasiTK) ID() string     { return "alokasitk" }
func (alokasiTK) Name() string   { return "Alokasi Tenaga Kerja" }
func (alokasiTK) Module() string { return "HR" }
func (alokasiTK) Description() string {
	return "Per tanggal 1–31 dalam satu bulan: absensi per kode, kehadiran supervisi panen, HK teralokasi (BKM) blok dan non blok, jumlah TK aktif per status, dan selisihnya."
}
func (alokasiTK) MaxDays() int { return 31 }

func (alokasiTK) Needs() []Need {
	return []Need{
		{"HR", "trx_attendance", []string{"businessunitdivision_id", "date", "attendance_code_id", "attendance_category_name", "gangheader_id", "is_deleted"}},
	}
}

// One value per day of the month: index 1…31 (0 unused).
type atDays [32]float64

type atData struct {
	// att: attendance rows per code (upper case; "" = no code); attTotal: every row.
	att      map[string]*atDays
	attTotal atDays
	// Supervisi: HD rows by category; mandor per jobgroup label.
	mandorI, kerani atDays
	mandor          map[string]*atDays
	// Alokasi: Σ qty of EM allocations; allocErr: why it could not be read ("" = read).
	blok, nonBlok atDays
	allocErr      string
	// allocOther: EM lines that are neither upah (UPFF/UPVH) nor premi, left out.
	allocOther int64
	// TK aktif per status code; tkErr: why it could not be read.
	tk    map[string]*atDays
	tkErr string
	// gangErr: why the jobgroup of the gangs could not be read (mandor then in one row).
	gangErr string
}

func newATData() *atData {
	return &atData{att: map[string]*atDays{}, mandor: map[string]*atDays{}, tk: map[string]*atDays{}}
}

func addDay(m map[string]*atDays, k string, d int, v float64) {
	if m[k] == nil {
		m[k] = &atDays{}
	}
	m[k][d] += v
}

func (alokasiTK) Run(ctx context.Context, tx pgx.Tx, u *route.Unit, p Params) (*Result, error) {
	if u.AttCodesErr != "" {
		return nil, &DisabledError{Msg: "Laporan ini belum bisa dijalankan: " + u.AttCodesErr}
	}
	if p.Division != 0 || len(p.Only) > 0 {
		return nil, &DisabledError{Msg: "Laporan Alokasi Tenaga Kerja hanya per BU: alokasi HK DOPIMS tidak menyimpan afdeling. Pilih semua afdeling; pengguna dengan cakupan sebagian afdeling tidak dapat membukanya."}
	}
	if p.From.Year() != p.To.Year() || p.From.Month() != p.To.Month() {
		return nil, &DisabledError{Msg: "Pilih periode di dalam satu bulan (kolom laporan ini tanggal 1–31)."}
	}
	from, to := p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02")
	d := newATData()

	// 1–2. Attendance per day × code × category × gang.
	hdIDs := []int64{}
	for id, c := range u.AttCodes {
		if strings.EqualFold(strings.TrimSpace(c.Code), "HD") {
			hdIDs = append(hdIDs, id)
		}
	}
	gangRows := map[int64]*atDays{}
	rows, err := tx.Query(ctx, `SELECT extract(day FROM t.date)::int, t.attendance_code_id, COALESCE(t.attendance_category_name, ''), t.gangheader_id,
       t.attendance_code_id = ANY($4::bigint[]), count(*)
FROM "HR".trx_attendance t
WHERE t.is_deleted = false AND t.businessunitdivision_id = ANY($1::bigint[]) AND t.date >= $2::date AND t.date < $3::date
GROUP BY 1, 2, 3, 4, 5`, u.DivisionIDs(), from, to, hdIDs)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var day int
		var code, gang *int64
		var cat string
		var hd *bool
		var n int64
		if err := rows.Scan(&day, &code, &cat, &gang, &hd, &n); err != nil {
			rows.Close()
			return nil, err
		}
		if day < 1 || day > 31 {
			continue
		}
		k := ""
		if code != nil {
			if c, ok := u.AttCodes[*code]; ok && strings.TrimSpace(c.Code) != "" {
				k = strings.ToUpper(strings.TrimSpace(c.Code))
			} else {
				k = "#" + strconv.FormatInt(*code, 10)
			}
		}
		addDay(d.att, k, day, float64(n))
		d.attTotal[day] += float64(n)
		if hd == nil || !*hd {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(cat)) {
		case "mandor i":
			d.mandorI[day] += float64(n)
		case "kerani":
			d.kerani[day] += float64(n)
		case "mandor":
			g := int64(0)
			if gang != nil {
				g = *gang
			}
			if gangRows[g] == nil {
				gangRows[g] = &atDays{}
			}
			gangRows[g][day] += float64(n)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// 2. Jobgroup of the gangs (master); without it every mandor is one row.
	groupOf := map[int64]string{}
	if len(gangRows) > 0 {
		ids := make([]int64, 0, len(gangRows))
		for g := range gangRows {
			if g != 0 {
				ids = append(ids, g)
			}
		}
		err := u.Master(ctx, func(m pgx.Tx) error {
			q, err := m.Query(ctx, `SELECT g.id, COALESCE(j.code, ''), COALESCE(j.description, '') FROM ms_gang_header g
LEFT JOIN ms_jobgroup j ON j.id = g.jobgroup_id WHERE g.id = ANY($1::bigint[])`, ids)
			if err != nil {
				return err
			}
			defer q.Close()
			for q.Next() {
				var id int64
				var code, desc string
				if err := q.Scan(&id, &code, &desc); err != nil {
					return err
				}
				groupOf[id] = jobgroupLabel(code, desc)
			}
			return q.Err()
		})
		if err != nil {
			d.gangErr = sourceNote("kelompok kerja gang (ms_gang_header, ms_jobgroup)", err)
			groupOf = map[int64]string{}
		}
		for g, v := range gangRows {
			label := "Mandor"
			if d.gangErr == "" {
				if l := groupOf[g]; l != "" {
					label = "Mandor " + l
				} else {
					label = "Mandor (tanpa kelompok kerja)"
				}
			}
			for day := 1; day <= 31; day++ {
				addDay(d.mandor, label, day, v[day])
			}
		}
	}

	// 3. EM allocations, in a savepoint: without the privilege only this part is empty. DOPIMS writes one line per
	// cost attribute with the same HK: only the upah lines count (UPFF = blok, UPVH = unit); PREMI lines repeat the
	// HK and are left out; any other prefix is left out and counted in a note.
	if err := savepoint(ctx, tx, func(s pgx.Tx) error {
		q, err := s.Query(ctx, `SELECT extract(day FROM c.tanggal)::int,
       CASE WHEN c.reference_no LIKE 'UPFF %' THEN 1 WHEN c.reference_no LIKE 'UPVH %' THEN 2 WHEN c.reference_no ILIKE 'PREMI%' THEN 3 ELSE 4 END,
       COALESCE(sum(c.qty), 0)::float8, count(*)
FROM "Keuangan".tr_costallocation c
WHERE c.businessunit_id = $1::bigint AND c.sourcetype = 'EM' AND c.is_deleted = false AND c.tanggal >= $2::date AND c.tanggal < $3::date
GROUP BY 1, 2`, u.ID, from, to)
		if err != nil {
			return err
		}
		defer q.Close()
		for q.Next() {
			var day, kind int
			var qty float64
			var n int64
			if err := q.Scan(&day, &kind, &qty, &n); err != nil {
				return err
			}
			if day < 1 || day > 31 {
				continue
			}
			switch kind {
			case 1:
				d.blok[day] += qty
			case 2:
				d.nonBlok[day] += qty
			case 4:
				d.allocOther += n
			}
		}
		return q.Err()
	}); err != nil {
		if !isSourceGap(err) {
			return nil, err
		}
		d.allocErr = sourceNote("alokasi HK BKM (Keuangan.tr_costallocation)", err)
	}

	// 4. Active workers per date (master): the latest workinfo valid in the month, in the order of the DOPIMS payroll
	// employee list (EmployeeWorkInfoRepository.QueryActive), then join/termination per date.
	monthStart := time.Date(p.From.Year(), p.From.Month(), 1, 0, 0, 0, 0, time.UTC)
	monthEnd := monthStart.AddDate(0, 1, -1)
	err = u.Master(ctx, func(m pgx.Tx) error {
		q, err := m.Query(ctx, `WITH w AS (
  SELECT DISTINCT ON (x.employee_id) x.businessunit_id, x.join_date, x.termination_date, x.employee_status_id
  FROM ms_employee_workinfo x
  WHERE x.is_deleted = false AND x.employee_id IN (SELECT employee_id FROM ms_employee_workinfo WHERE businessunit_id = $1::bigint)
    AND (x.valid_from IS NULL OR x.valid_from <= $5::date) AND (x.valid_to IS NULL OR x.valid_to >= $4::date)
  ORDER BY x.employee_id, x.valid_from DESC NULLS LAST, COALESCE(x.updated_at, x.created_at) DESC, x.id DESC
)
SELECT extract(day FROM g.d)::int, COALESCE(s.code, ''), count(*)
FROM w CROSS JOIN generate_series($2::date, $3::date - 1, interval '1 day') AS g(d)
LEFT JOIN ms_employee_status s ON s.id = w.employee_status_id
WHERE w.businessunit_id = $1::bigint AND w.join_date <= g.d AND (w.termination_date IS NULL OR w.termination_date >= g.d)
GROUP BY 1, 2`, u.ID, from, to, monthStart.Format("2006-01-02"), monthEnd.Format("2006-01-02"))
		if err != nil {
			return err
		}
		defer q.Close()
		for q.Next() {
			var day int
			var status string
			var n int64
			if err := q.Scan(&day, &status, &n); err != nil {
				return err
			}
			if status = strings.ToUpper(strings.TrimSpace(status)); status == "" {
				status = "(tanpa status)"
			}
			addDay(d.tk, status, day, float64(n))
		}
		return q.Err()
	})
	if err != nil {
		if !isSourceGap(err) {
			return nil, err
		}
		d.tkErr = sourceNote("data karyawan (ms_employee_workinfo)", err)
	}

	company := ""
	_ = u.Master(ctx, func(m pgx.Tx) error {
		return m.QueryRow(ctx, `SELECT COALESCE(name, '') FROM ms_company WHERE id = $1::bigint`, u.CompanyID).Scan(&company)
	})

	codes := make([]string, 0, len(u.AttCodes))
	for _, c := range u.AttCodes {
		if k := strings.ToUpper(strings.TrimSpace(c.Code)); k != "" {
			codes = append(codes, k)
		}
	}
	res := alokasiResult(d, codes, p.From.Day(), p.To.Day())
	for i := range res.Rows {
		res.Rows[i]["_company"] = company
		res.Rows[i]["_location"] = u.Code
	}
	return res, nil
}

func jobgroupLabel(code, desc string) string {
	code, desc = strings.TrimSpace(code), strings.TrimSpace(desc)
	switch {
	case desc != "":
		return desc
	default:
		return code
	}
}

// savepoint runs fn in a nested transaction, so a failure (e.g. no privilege) leaves tx usable.
func savepoint(ctx context.Context, tx pgx.Tx, fn func(pgx.Tx) error) error {
	s, err := tx.Begin(ctx)
	if err != nil {
		return err
	}
	if err := fn(s); err != nil {
		_ = s.Rollback(ctx)
		return err
	}
	return s.Commit(ctx)
}

// isSourceGap: the source is not readable yet (no privilege, table or column absent), not a failure of the report.
func isSourceGap(err error) bool {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code == "42501" || pe.Code == "42P01" || pe.Code == "42703"
	}
	return errors.Is(err, route.ErrNoMaster)
}

func sourceNote(what string, err error) string {
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "42501" {
		return what + " belum bisa dibaca: akun laporan belum diberi akses oleh DOPIMS."
	}
	return what + " belum bisa dibaca."
}

// Order of the attendance rows: as the printed report, then the other DOPIMS codes by name.
var atCodeOrder = []string{"CT", "HB", "HD", "MG", "MK", "P1", "P2", "SK", "H1", "H2"}

// alokasiResult builds the rows (separate from SQL for tests). first/last: the days of the month in the period.
func alokasiResult(d *atData, codes []string, first, last int) *Result {
	cols := []Column{{ID: "bagian", Label: "Bagian", Type: "text"}, {ID: "uraian", Label: "Uraian", Type: "text"}, {ID: "sat", Label: "Sat", Type: "text"}}
	for day := 1; day <= 31; day++ {
		cols = append(cols, Column{ID: fmt.Sprintf("d%d", day), Label: strconv.Itoa(day), Type: "num", Decimals: 2})
	}
	var out []Row
	line := func(bagian, uraian, sat string, v *atDays, total bool, dec int) {
		r := Row{"bagian": bagian, "uraian": uraian, "sat": sat, "total": total, "dec": dec}
		for day := 1; day <= 31; day++ {
			if day < first || day > last {
				r[fmt.Sprintf("d%d", day)] = nil
				continue
			}
			r[fmt.Sprintf("d%d", day)] = Round(v[day], 2)
		}
		out = append(out, r)
	}
	sum := func(xs ...*atDays) *atDays {
		var t atDays
		for _, x := range xs {
			for i := range t {
				t[i] += x[i]
			}
		}
		return &t
	}
	get := func(m map[string]*atDays, k string) *atDays {
		if v := m[k]; v != nil {
			return v
		}
		return &atDays{}
	}

	// 1. Absensi.
	const b1 = "1. Attendance/Absensi Karyawan"
	seen := map[string]bool{"SKM": true, "SKK": true, "SKB": true}
	all := map[string]bool{}
	for _, c := range codes {
		all[c] = true
	}
	for k := range d.att {
		if k != "" {
			all[k] = true
		}
	}
	for _, c := range atCodeOrder {
		seen[c] = true
		if c == "SK" {
			line(b1, "SK (SKM + SKK + SKB)", "HK", sum(get(d.att, "SKM"), get(d.att, "SKK"), get(d.att, "SKB")), false, 0)
			continue
		}
		line(b1, c, "HK", get(d.att, c), false, 0)
	}
	var rest []string
	for c := range all {
		if !seen[c] {
			rest = append(rest, c)
		}
	}
	sort.Strings(rest)
	for _, c := range rest {
		line(b1, c, "HK", get(d.att, c), false, 0)
	}
	if v := d.att[""]; v != nil {
		line(b1, "Tanpa Kode", "HK", v, false, 0)
	}
	line(b1, "Total Attendance/Absensi", "HK", &d.attTotal, true, 0)

	// 2. Supervisi panen.
	const b2 = "2. Alokasi Kehadiran Supervisi Panen"
	line(b2, "Mandor I", "HK", &d.mandorI, false, 0)
	groups := make([]string, 0, len(d.mandor))
	for g := range d.mandor {
		groups = append(groups, g)
	}
	sort.Strings(groups)
	if len(groups) == 0 {
		groups = []string{"Mandor"}
	}
	sup := sum(&d.mandorI, &d.kerani)
	for _, g := range groups {
		line(b2, g, "HK", get(d.mandor, g), false, 0)
		sup = sum(sup, get(d.mandor, g))
	}
	line(b2, "Kerani", "HK", &d.kerani, false, 0)
	line(b2, "Total Supervisi Panen", "HK", sup, true, 0)

	// 3. Alokasi.
	const b3 = "3. Alokasi Tenaga Kerja"
	alloc := sum(&d.blok, &d.nonBlok)
	if d.allocErr == "" {
		line(b3, "Aktivitas Blok", "HK", &d.blok, false, 2)
		line(b3, "Aktivitas Non Blok", "HK", &d.nonBlok, false, 2)
		line(b3, "Total Alokasi Tenaga Kerja", "HK", alloc, true, 2)
	}

	// 4. TK aktif.
	const b4 = "4. Jumlah All TK Aktif"
	tk := &atDays{}
	if d.tkErr == "" {
		st := make([]string, 0, len(d.tk))
		for s := range d.tk {
			st = append(st, s)
		}
		sort.Strings(st)
		for _, s := range st {
			line(b4, "Tenaga "+s, "Orang", d.tk[s], false, 0)
			tk = sum(tk, d.tk[s])
		}
		line(b4, "Jumlah All TK Aktif", "Orang", tk, true, 0)
	}

	// 5. Varian.
	const b5 = "5. Varian"
	if d.tkErr == "" {
		var v atDays
		for i := range v {
			v[i] = d.attTotal[i] - tk[i]
		}
		line(b5, "Attendance/Absensi All vs Jumlah TK", "HK", &v, false, 0)
	}
	if d.allocErr == "" {
		hd := get(d.att, "HD")
		var v, pctv atDays
		for i := range v {
			v[i] = hd[i] - sup[i] - alloc[i]
			if hd[i] > 0 {
				pctv[i] = (sup[i] + alloc[i]) * 100 / hd[i]
			}
		}
		line(b5, "Attendance/Absensi HD vs Alokasi Kerja", "HK", &v, false, 2)
		line(b5, "% Teralokasi", "%", &pctv, false, 2)
	}

	notes := []string{
		"Absensi dan supervisi: jumlah baris absensi DOPIMS per kode per tanggal (supervisi: baris berkode HD menurut kategori absensi). Alokasi: jumlah HK alokasi BKM DOPIMS (tenaga kerja) dari baris upah saja: UPFF = blok, UPVH = unit/non blok (baris premi mengulang HK yang sama, tidak dihitung).",
		"Jumlah TK aktif dan Varian adalah definisi DOD (disetujui pemilik): TK aktif = data kerja terakhir karyawan di BU ini, sudah masuk dan belum keluar pada tanggal itu; HD vs Alokasi = HD − (supervisi + alokasi); % Teralokasi = (supervisi + alokasi) ÷ HD.",
	}
	if d.allocOther > 0 {
		notes = append(notes, fmt.Sprintf("%d baris alokasi BKM berawalan selain UPFF, UPVH atau PREMI tidak dihitung: laporkan ke DOPIMS.", d.allocOther))
	}
	for _, e := range []string{d.allocErr, d.tkErr, d.gangErr} {
		if e != "" {
			notes = append(notes, e)
		}
	}
	return &Result{Columns: cols, Rows: out, Total: Row{}, Notes: notes}
}
