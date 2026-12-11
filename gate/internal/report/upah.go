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

// Upah: Rekap Biaya Upah, one row per payroll line (HR.r_report_daftar_upah id) of a month in the period. Definition
// from DOPIMS (11 Dec 2026), owner approval in this session (wages per employee, NIK and name):
//   - businessunit_id = BU, is_deleted = false, year*100+month from the month of the first day to the month of the
//     last day; the payroll result is read as it is, never recomputed;
//   - name = full_name, divisi = divisi_name (text, e.g. AFDELING-01 / TEKNIK-01), status = employee_status_code;
//   - a NIK may appear twice in a month: shown as it is (one row per id).
//
// The afdeling filter matches divisi_name to the ms_division name of the chosen afdeling.
type Upah struct{}

func (Upah) ID() string     { return "upah" }
func (Upah) Name() string   { return "Rekap Biaya Upah" }
func (Upah) Module() string { return "Upah & Biaya" }
func (Upah) Description() string {
	return "Daftar upah per karyawan per bulan dari payroll DOPIMS: HK, gaji pokok, tunjangan, premi, lembur, BPJS, PPh 21, potongan dan take home pay; direkap per divisi dan status."
}
func (Upah) MaxDays() int { return 366 }

// upahNums: the payroll columns shown, in order (row field = table column).
var upahNums = []struct{ id, label string }{
	{"hk", "HK"}, {"hk_potongan", "HK Potongan"}, {"gaji_pokok", "Gaji Pokok"}, {"rapel_gaji", "Rapel Gaji"},
	{"tunj_beras", "Tunjangan Beras"}, {"beras_pekerja", "Beras Pekerja"}, {"total_premi", "Total Premi"},
	{"premi_panen", "Premi Panen"}, {"premi_tunas_progresif", "Premi Tunas Progresif"}, {"premi_kehadiran", "Premi Kehadiran"},
	{"premi_keamanan", "Premi Keamanan"}, {"premi_lainnya", "Premi Lainnya"}, {"tunj_fungsional", "Tunjangan Fungsional"},
	{"jam_lembur", "Jam Lembur"}, {"lembur", "Lembur"}, {"gaji_bruto", "Gaji Bruto"}, {"bpjs_tk_karyawan", "BPJS TK Karyawan"},
	{"bpjs_tk_perusahaan", "BPJS TK Perusahaan"}, {"bpjs_kes_karyawan", "BPJS Kes Karyawan"}, {"bpjs_kes_perusahaan", "BPJS Kes Perusahaan"},
	{"bpjs_jp_karyawan", "BPJS JP Karyawan"}, {"pph21", "PPh 21"}, {"total_potongan", "Total Potongan"}, {"take_home_pay", "Take Home Pay"},
}

func (Upah) Needs() []Need {
	cols := []string{"id", "businessunit_id", "year", "month", "divisi_name", "employee_status_code", "full_name", "nik", "is_deleted"}
	for _, c := range upahNums {
		cols = append(cols, c.id)
	}
	return []Need{{"HR", "r_report_daftar_upah", cols}}
}

// upahSQL: $1 BU, $2 first yyyymm, $3 last yyyymm, $4 divisi names (upper) or NULL for every one.
func upahSQL() string {
	nums := make([]string, len(upahNums))
	for i, c := range upahNums {
		nums[i] = "COALESCE(u." + c.id + ", 0)::float8"
	}
	return `SELECT u.id, u.year, u.month, COALESCE(u.divisi_name, ''), COALESCE(u.employee_status_code, ''), COALESCE(u.nik, ''),
       COALESCE(u.full_name, ''), ` + strings.Join(nums, ", ") + `
FROM "HR".r_report_daftar_upah u
WHERE u.is_deleted = false AND u.businessunit_id = $1::bigint AND u.year * 100 + u.month BETWEEN $2::int AND $3::int
  AND ($4::text[] IS NULL OR upper(btrim(u.divisi_name)) = ANY($4::text[]))`
}

type upahRow struct {
	id                       int64
	year, month              int64
	divisi, status, nik, nam string
	v                        []float64
}

// divisionNames: the upper-case ms_division names of the afdeling filter, nil when every afdeling is asked for.
func divisionNames(u *route.Unit, p Params) []string {
	if p.Division == 0 && len(p.Only) == 0 {
		return nil
	}
	out := []string{}
	for _, id := range p.DivisionIDs(u) {
		if d, ok := u.Division(id); ok && strings.TrimSpace(d.Name) != "" {
			out = append(out, strings.ToUpper(strings.TrimSpace(d.Name)))
		}
	}
	return out
}

func (Upah) Run(ctx context.Context, tx pgx.Tx, u *route.Unit, p Params) (*Result, error) {
	rows, err := tx.Query(ctx, upahSQL(), u.ID, p.From.Year()*100+int(p.From.Month()), p.To.Year()*100+int(p.To.Month()), divisionNames(u, p))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var raw []upahRow
	for rows.Next() {
		x := upahRow{v: make([]float64, len(upahNums))}
		dst := []any{&x.id, &x.year, &x.month, &x.divisi, &x.status, &x.nik, &x.nam}
		for i := range x.v {
			dst = append(dst, &x.v[i])
		}
		if err := rows.Scan(dst...); err != nil {
			return nil, err
		}
		raw = append(raw, x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return upahResult(raw), nil
}

func upahColumns() []Column {
	cols := []Column{
		{ID: "divisi", Label: "Divisi", Type: "text"},
		{ID: "status", Label: "Status", Type: "text"},
		{ID: "karyawan", Label: "Karyawan", Type: "text"},
		{ID: "periode", Label: "Bulan", Type: "text"},
		{ID: "nik", Label: "NIK", Type: "text"},
		{ID: "nama", Label: "Nama", Type: "text"},
		{ID: "karyawan_n", Label: "Baris Upah", Type: "int", Sum: true},
	}
	for _, c := range upahNums {
		col := Column{ID: c.id, Label: c.label, Type: "num", Decimals: 2, Sum: true}
		switch c.id {
		case "hk", "hk_potongan":
			col.Type, col.Decimals, col.Unit = "int", 0, "hari"
		case "jam_lembur":
			col.Unit = "jam"
		default:
			col.Unit = "Rp"
		}
		cols = append(cols, col)
	}
	return cols
}

var upahCols = upahColumns()

// upahResult labels and orders the payroll lines (separate from SQL for tests).
func upahResult(raw []upahRow) *Result {
	out := make([]Row, 0, len(raw))
	for _, x := range raw {
		divisi, status := strings.TrimSpace(x.divisi), strings.TrimSpace(x.status)
		if divisi == "" {
			divisi = "TANPA DIVISI"
		}
		if status == "" {
			status = "-"
		}
		nik, nam := strings.TrimSpace(x.nik), strings.TrimSpace(x.nam)
		label := nik + " · " + nam
		if nik == "" || nam == "" {
			label = nik + nam
		}
		if label == "" {
			label = "#" + strconv.FormatInt(x.id, 10)
		}
		row := Row{"id": strconv.FormatInt(x.id, 10), "tahun": x.year, "bulan": x.month, "periode": fmt.Sprintf("%04d-%02d", x.year, x.month),
			"divisi": divisi, "status": status, "karyawan": label, "nik": nik, "nama": nam, "karyawan_n": int64(1)}
		for i, c := range upahNums {
			if upahCols[7+i].Type == "int" {
				row[c.id] = int64(x.v[i])
			} else {
				row[c.id] = x.v[i]
			}
		}
		out = append(out, row)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		for _, k := range []string{"divisi", "status", "karyawan", "periode", "id"} {
			if a[k] != b[k] {
				return a[k].(string) < b[k].(string)
			}
		}
		return false
	})
	total, groups := Totals(upahCols, out, "divisi", "divisi")
	notes := []string{"Hasil payroll DOPIMS (daftar upah) dibaca apa adanya, tidak dihitung ulang. Satu baris per baris daftar upah; NIK yang muncul dua kali dalam sebulan ditampilkan apa adanya. Bulan dihitung dari bulan tanggal awal sampai bulan tanggal akhir."}
	if len(out) == 0 {
		notes = append(notes, "Belum ada data daftar upah pada periode ini.")
	}
	return &Result{Columns: upahCols, Rows: out, Groups: groups, Total: total, Notes: notes, Drill: []string{"divisi", "status", "karyawan", "periode"}, GroupLabel: "Divisi"}
}
