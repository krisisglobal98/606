package report

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"dod/gate/internal/route"
)

// HR & tax reports requested by the owner (definitions from DOPIMS, 11 Dec 2026). The owner opened every employee
// field in this session: NPWP and KTP numbers are read only here (Monitoring PPh 21 per NIK, eBupot) and never logged.

const modulePajak = "Pajak PPh 21"

// DaftarUpah: the full wage list of DOPIMS (r_report_daftar_upah, every column of its report).
func DaftarUpah() List {
	ints := []string{"hk", "lbr", "s", "h1", "h2", "p2", "c", "p1", "m", "td", "hk_potongan"}
	nums := []string{"gaji_pokok", "rapel_gaji", "beras_pekerja", "tunj_beras", "jamsostek", "total_premi", "premi_panen", "premi_tunas_progresif", "premi_kehadiran",
		"premi_lainnya", "premi_keamanan", "tunj_fungsional", "pergantian_sisa_cuti", "bpjs", "gaji_bruto", "jam_lembur", "lembur", "pph21", "pot_jamsostek", "absen",
		"beras_pekerja_pot", "b_tanggungan", "alat_kerja", "p_perusahaan", "p_material", "serikat_pekerja", "gaji_proporsional", "iuran_wajib_kop", "iuran_sukarela_kop",
		"koperasi_kandir", "koperasi_kebun", "kontanan", "gaji_harian", "potongan_bpjs", "bpjs_pensiun", "lain_lain", "total_potongan", "take_home_pay"}
	sel := ""
	var cols []Column
	cols = append(cols, ct("divisi", "Divisi"), ct("status", "Status"), ct("karyawan", "Karyawan"), ct("periode", "Periode"), ct("tahun", "Tahun"),
		Column{ID: "bulan", Label: "Bulan", Type: "int"}, ct("nama", "Nama"), ct("nik", "NIK"), cd("tgl_masuk", "Tgl Masuk"), cd("tgl_keluar", "Tgl Keluar"), ci("karyawan_n", "Baris"))
	label := map[string]string{"hk": "HK", "lbr": "LBR", "s": "S", "h1": "H1", "h2": "H2", "p2": "P2", "c": "C", "p1": "P1", "m": "M", "td": "TD", "hk_potongan": "HK Potongan"}
	for _, c := range ints {
		sel += ", COALESCE(" + c + ", 0)::bigint AS " + c
		cols = append(cols, ci(c, label[c]))
	}
	for _, c := range nums {
		sel += ", COALESCE(" + c + ", 0)::float8 AS " + c
		cols = append(cols, cn(c, strings.ToUpper(c[:1])+strings.ReplaceAll(c[1:], "_", " "), "Rp"))
	}
	cols = append(cols, ct("tgl_absensi_terakhir", "Absensi Terakhir"), ct("status_absensi_terakhir", "Status Absensi Terakhir"), cn("thp_minus", "THP Minus", "Rp"), ct("id", "ID"))
	need := append(append([]string{"id", "businessunit_id", "year", "month", "divisi_name", "employee_status_code", "full_name", "nik", "join_date", "termination_date",
		"tanggal_absensi_terakhir", "status_absensi_terakhir", "thp_minus", "is_deleted"}, ints...), nums...)
	return List{
		id: "daftarupah", name: "Daftar Upah Lengkap", module: "Upah & Biaya", maxDays: 366, scope: "divname",
		desc:  "Daftar upah DOPIMS per karyawan per bulan, semua 58 kolom: hari kerja, komponen upah, premi, potongan, PPh 21 dan take home pay.",
		needs: []Need{{"HR", "r_report_daftar_upah", need}},
		sql: `SELECT year::text AS tahun, month::bigint AS bulan, divisi_name AS divisi, employee_status_code AS status, full_name AS nama, nik,
       to_char(join_date, 'YYYY-MM-DD') AS tgl_masuk, to_char(termination_date, 'YYYY-MM-DD') AS tgl_keluar` + sel + `,
       tanggal_absensi_terakhir AS tgl_absensi_terakhir, status_absensi_terakhir, COALESCE(thp_minus, 0)::float8 AS thp_minus, id::text AS id, int8(1) AS karyawan_n
FROM "HR".r_report_daftar_upah
WHERE is_deleted = false AND businessunit_id = $1::bigint AND make_date(year, month, 1) >= $2::date AND make_date(year, month, 1) < $3::date`,
		args: buArgs,
		cols: cols,
		prep: func(_ *route.Unit, r Row) {
			r["karyawan"] = person(r["nik"], r["nama"])
			r["periode"] = itoa(r["tahun"]) + "-" + pad2(r["bulan"])
		},
		drill: []string{"divisi", "status", "karyawan", "periode"}, group: "divisi", label: "divisi", order: []string{"divisi", "status", "karyawan", "periode"},
		notes: []string{"Daftar upah DOPIMS apa adanya (r_report_daftar_upah), satu baris per karyawan per bulan. Ringkasannya ada di Rekap Biaya Upah."},
		empty: "Belum ada daftar upah pada periode ini.",
	}
}

func pad2(v any) string {
	n, _ := v.(int64)
	if n < 10 {
		return "0" + strconv.FormatInt(n, 10)
	}
	return strconv.FormatInt(n, 10)
}

// pphLatest: the last revision of trx_pph_refactoring per NIK × tax month (masa = tax_period_month, else month) of
// the BU and year $2.
var pphLatest = `SELECT DISTINCT ON (x.employee_nik, COALESCE(x.tax_period_month, x.month)) ` + pphCols("x.") + `, COALESCE(x.tax_period_month, x.month) AS masa
  FROM "HR".trx_pph_refactoring x
  WHERE x.is_deleted = false AND x.businessunit_id = $1::bigint AND x.year = $2::int
  ORDER BY x.employee_nik, COALESCE(x.tax_period_month, x.month), x.revision DESC NULLS LAST, x.id DESC`

// pphActive: the rows the DOPIMS PPh engine itself uses (is_active, not deleted; it always writes revision 0) of the BU
// and year $2, keyed by the processing month (masa = month, never tax_period_month: a late-termination A1 row carries the
// termination month there and would collide with that month's TER row).
var pphActive = `SELECT ` + pphCols("x.") + `, x.month AS masa
  FROM "HR".trx_pph_refactoring x
  WHERE x.is_active AND x.is_deleted = false AND x.businessunit_id = $1::bigint AND x.year = $2::int`

// pphA1: the engine's yearly (last-masa) row. pphEarlier: Σ nilai_pajak of the employee's active rows of the same company
// and year before that row's month (the engine's totalPrevTax), for a row aliased r.
const pphA1 = `calc_method IN ('A1', 'A1_DEATH', 'A1_INSUFFICIENT')`
const pphEarlier = `(SELECT COALESCE(sum(y.nilai_pajak), 0) FROM "HR".trx_pph_refactoring y WHERE y.is_active AND y.is_deleted = false
    AND y.company_id = r.company_id AND y.employee_id = r.employee_id AND y.year = r.year AND y.month < r.month)`

var pphNeed = Need{"HR", "trx_pph_refactoring", []string{"id", "company_id", "businessunit_id", "employee_nik", "employee_name", "year", "month", "tax_period_month",
	"join_date", "termination_date", "gaji_pokok", "tunjangan_pajak", "tunjangan", "premi", "honor", "premi_asuransi", "natura", "total_income_regular_a", "thr", "bonus",
	"total_income_all", "biaya_jabatan_regular", "biaya_jabatan_irregular", "jht_employee", "jp_employee", "netto_prev_period", "ptkp", "pkp", "nilai_pajak",
	"nilai_pajak_regular", "nilai_pajak_irregular", "nilai_pajak_prev_period", "pajak_paid", "revision", "npwp_no", "ptkp_name", "bruto_pajak", "pph_dipotong",
	"ter_rate", "netto", "is_active", "employee_id", "calc_method", "total_biaya_jabatan", "pph_ditanggung_perusahaan", "is_deleted"}}

// pphCols: the granted columns of pphNeed (never employee_tax_id or input_hash).
func pphCols(prefix string) string {
	var out []string
	for _, c := range pphNeed.Columns {
		out = append(out, prefix+c)
	}
	return strings.Join(out, ", ")
}

func yearArgs(u *route.Unit, p Params) []any { return []any{u.ID, p.From.Year()} }

// pphLabels: urutan → kategori, detail (as DOPIMS PphRefactoringPivotHelper).
var pphLabels = [28][2]string{{},
	{"Income Regular (p.m)", "Total Income Regular (A)"}, {"", "Gaji Pokok"}, {"", "Tunjangan Pajak"}, {"", "Tunjangan - Tunjangan"}, {"", "Premi"}, {"", "Honor"},
	{"", "Premi Asuransi/ BPJS"}, {"", "Natura"}, {"Income Regular (p.a)", "Total Income x Bulan Bekerja (B)"}, {"Income Irregular (p.a)", "Total Income Irregular (C)"},
	{"", "THR"}, {"", "Bonus"}, {"Total Income All (p.a)", "Total Income Regular + Irregular (D)"}, {"Deduction (p.a)", "Total Deduction (E)"},
	{"", "Total Biaya Jabatan"}, {"", "Biaya Jabatan Regular"}, {"", "Biaya Jabatan Irregular"}, {"", "JHT Employee (2% x Basic Salary) + JP Employee (1% x Basic Salary)"},
	{"Netto (p.a)", "Total Income - Deduction (F)"}, {"Total Netto Periode Sblmnya", "Total Netto Periode Sblmnya"}, {"PTKP", "Nilai PTKP Employee (G)"},
	{"PKP", "PKP = Netto (p.a) - PTKP (H)"}, {"Pajak (p.m)", "Nilai Pajak dari Angka PKP (I)"}, {"", "Regular"}, {"", "Irregular"},
	{"Pajak Periode Sebelumnya", "Pajak Periode Sebelumnya"}, {"Pajak Paid (p.m)", ""}}

// pphDirect: the source field of each directly read row (18 = jht + jp, computed in SQL as jht_jp).
var pphDirect = map[int]string{1: "total_income_regular_a", 2: "gaji_pokok", 3: "tunjangan_pajak", 4: "tunjangan", 5: "premi", 6: "honor", 7: "premi_asuransi",
	8: "natura", 11: "thr", 12: "bonus", 16: "biaya_jabatan_regular", 17: "biaya_jabatan_irregular", 18: "jht_jp", 20: "netto_prev_period", 21: "ptkp", 22: "pkp",
	23: "nilai_pajak", 24: "nilai_pajak_regular", 25: "nilai_pajak_irregular", 26: "nilai_pajak_prev_period", 27: "pajak_paid"}

// MonitoringPPh: PPh 21 per NIK as the DOPIMS pivot: 27 rows per NIK × months 1–12 and the year (m13).
func MonitoringPPh() List {
	sel := ""
	for _, f := range pphDirect {
		if f != "jht_jp" {
			sel += ", COALESCE(" + f + ", 0)::float8 AS " + f
		}
	}
	var mcols []Column
	for m := 1; m <= 13; m++ {
		l := time.Month(m).String()[:3]
		if m == 13 {
			l = "Setahun"
		}
		mcols = append(mcols, cv("m"+strconv.Itoa(m), l, "Rp"))
	}
	return List{
		id: "monitoringpph", name: "Monitoring PPh 21 per NIK", module: modulePajak, maxDays: 366, scope: "nik",
		desc:  "PPh 21 per karyawan untuk tahun tanggal awal, seperti laporan Monitoring PPh DOPIMS: 27 baris (penghasilan, pengurang, netto, PTKP, PKP, pajak) × bulan Januari–Desember dan setahun.",
		needs: []Need{pphNeed},
		sql: `SELECT employee_nik AS nik, employee_name AS nama, to_char(join_date, 'YYYY-MM-DD') AS tgl_masuk, to_char(termination_date, 'YYYY-MM-DD') AS tgl_keluar,
       npwp_no AS npwp, ptkp_name, masa::bigint AS masa, (COALESCE(jht_employee, 0) + COALESCE(jp_employee, 0))::float8 AS jht_jp,
       COALESCE(netto, 0)::float8 AS netto, COALESCE(total_income_all, 0)::float8 AS total_income_all, COALESCE(total_biaya_jabatan, 0)::float8 AS total_biaya_jabatan,
       COALESCE(r.` + pphA1 + `, false) AS is_a1, CASE WHEN r.` + pphA1 + ` THEN ` + pphEarlier + ` END::float8 AS pph_earlier` + sel + `
FROM (` + pphActive + `) r`,
		args: yearArgs,
		cols: append([]Column{ct("karyawan", "Karyawan"), ct("baris", "Baris"), ct("nik", "NIK"), ct("nama", "Nama"), cd("tgl_masuk", "Tgl Masuk"), cd("tgl_keluar", "Tgl Keluar"),
			ct("npwp", "NPWP"), ct("ptkp_name", "PTKP"), {ID: "urutan", Label: "Urutan", Type: "int"}, ct("kategori", "Kategori"), ct("detail", "Detail")}, mcols...),
		post:  pphPivot,
		drill: []string{"karyawan", "baris"}, order: []string{"karyawan", "_urut"},
		notes: []string{"Baris PPh aktif DOPIMS per NIK per bulan proses. Baris 9, 10, 13 dan 19 kumulatif sampai bulan berjalan (kosong setelah bulan terakhir karyawan); kolom Setahun baris 13–23 dibaca dari baris A1 hasil hitung DOPIMS (masa terakhir: Desember, bulan keluar atau mutasi PT; kosong bila belum diproses): bruto, pengurang, netto, PTKP dan PKP setahun apa adanya; PPh setahun = PPh masa terakhir + PPh masa sebelumnya di PT ini + PPh PT sebelumnya. Baris lain: jumlah per bulan; bila ada PT sebelumnya, bruto setahun lebih besar dari jumlah komponen bulanan (penghasilan PT sebelumnya).",
			"Tahun = tahun tanggal awal periode."},
		empty: "Belum ada data PPh 21 pada tahun ini.",
	}
}

// pphPivot turns the monthly rows (one per NIK × masa) into 27 rows per NIK.
func pphPivot(_ *route.Unit, rows []Row) []Row {
	type emp struct {
		head  Row
		month map[int]Row
	}
	byNIK := map[string]*emp{}
	var order []string
	for _, r := range rows {
		nik := itoa(r["nik"])
		e, ok := byNIK[nik]
		if !ok {
			e = &emp{month: map[int]Row{}}
			byNIK[nik] = e
			order = append(order, nik)
		}
		m := int(asFloat(r["masa"]))
		if e.head == nil || m < int(asFloat(e.head["masa"])) {
			e.head = r // the first month gives name, NPWP and PTKP
		}
		e.month[m] = r
	}
	var out []Row
	for _, nik := range order {
		e := byNIK[nik]
		last := 0
		for m := range e.month {
			if m > last {
				last = m
			}
		}
		v := map[int][14]any{}
		val := func(m int, f string) float64 { return asFloat(e.month[m][f]) }
		sumAll := func(f string) float64 {
			s := 0.0
			for m := range e.month {
				s += val(m, f)
			}
			return s
		}
		set := func(k, m int, x any) {
			a := v[k]
			a[m] = x
			v[k] = a
		}
		for k, f := range pphDirect {
			for m := range e.month {
				set(k, m, Round(val(m, f), 2))
			}
			set(k, 13, Round(sumAll(f), 2))
		}
		var c9, c10 float64
		for m := 1; m <= 12; m++ {
			_, has := e.month[m]
			if has {
				c9 += val(m, "total_income_regular_a")
				c10 += val(m, "thr") + val(m, "bonus")
				b15 := val(m, "biaya_jabatan_regular") + val(m, "biaya_jabatan_irregular")
				set(15, m, Round(b15, 2))
				set(14, m, Round(b15+val(m, "jht_jp"), 2))
			}
			if m <= last {
				set(9, m, Round(c9, 2))
				set(10, m, Round(c10, 2))
				set(13, m, Round(c9+c10, 2))
				d14 := 0.0
				if has {
					d14 = asFloat(v[14][m])
				}
				set(19, m, Round(c9+c10-d14, 2))
			}
		}
		set(9, 13, Round(sumAll("total_income_regular_a"), 2))
		set(10, 13, Round(sumAll("thr")+sumAll("bonus"), 2))
		// Setahun of rows 13–23: the engine's yearly figures of the last masa (ptkp > 0 only there), never recomputed.
		for k := 13; k <= 23; k++ {
			set(k, 13, nil)
		}
		fin := 0 // the month of the engine's A1 row
		for m, r := range e.month {
			if b, _ := r["is_a1"].(bool); b && m > fin {
				fin = m
			}
		}
		if fin > 0 {
			last := fin
			earlier := val(last, "pph_earlier")
			bj := val(last, "total_biaya_jabatan")
			set(13, 13, Round(val(last, "total_income_all"), 2))
			set(14, 13, Round(bj+val(last, "jht_jp"), 2))
			set(15, 13, Round(bj, 2))
			set(16, 13, Round(val(last, "biaya_jabatan_regular"), 2))
			set(17, 13, Round(val(last, "biaya_jabatan_irregular"), 2))
			set(18, 13, Round(val(last, "jht_jp"), 2))
			set(19, 13, Round(val(last, "netto"), 2))
			set(20, 13, Round(val(last, "netto_prev_period"), 2))
			set(21, 13, Round(val(last, "ptkp"), 2))
			set(22, 13, Round(val(last, "pkp"), 2))
			set(23, 13, Round(val(last, "nilai_pajak_regular")+earlier+val(last, "nilai_pajak_prev_period"), 2))
		}
		h := e.head
		for k := 1; k <= 27; k++ {
			r := Row{"nik": h["nik"], "nama": h["nama"], "tgl_masuk": h["tgl_masuk"], "tgl_keluar": h["tgl_keluar"], "npwp": h["npwp"], "ptkp_name": h["ptkp_name"],
				"urutan": int64(k), "kategori": dashed(pphLabels[k][0]), "detail": dashed(pphLabels[k][1]), "karyawan": person(h["nik"], h["nama"]),
				"_urut": pad2(int64(k)), "_nik": h["nik"]}
			r["baris"] = pad2(int64(k)) + " · " + strings.TrimSpace(strings.TrimPrefix(pphLabels[k][0]+" "+pphLabels[k][1], " "))
			for m := 1; m <= 13; m++ {
				r["m"+strconv.Itoa(m)] = v[k][m]
			}
			out = append(out, r)
		}
	}
	return out
}

// digits keeps the digits of s.
func digits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// npwp16: an NPWP as 16 digits (15 digits get a leading 0); "" when it is not one.
func npwp16(s string) string {
	d := digits(s)
	if len(d) == 15 {
		d = "0" + d
	}
	if len(d) != 16 || strings.Trim(d, "0") == "" {
		return ""
	}
	return d
}

// taxIDs reads the KTP number of the NIKs without an NPWP (latest workinfo of the NIK → personal) and the NPWP of
// the companies from the master, and sets jenis_id_penerima / id_penerima / id_tku_pemotong.
func taxIDs(ctx context.Context, _ pgx.Tx, u *route.Unit, _ Params, rows []Row) ([]string, error) {
	var niks []string
	var comps []int64
	seenN, seenC := map[string]bool{}, map[int64]bool{}
	for _, r := range rows {
		if npwp16(itoa(r["_npwp"])) == "" {
			if n := strings.TrimSpace(itoa(r["nik_karyawan"])); n != "" && !seenN[n] {
				seenN[n] = true
				niks = append(niks, n)
			}
		}
		if c, _ := r["_company"].(int64); c != 0 && !seenC[c] {
			seenC[c] = true
			comps = append(comps, c)
		}
	}
	ktp, npwpCo := map[string]string{}, map[int64]string{}
	err := u.Master(ctx, func(tx pgx.Tx) error {
		if len(niks) > 0 {
			q, err := tx.Query(ctx, `SELECT DISTINCT ON (w.nik) w.nik, COALESCE(p.ktp_no, '') FROM ms_employee_workinfo w
JOIN ms_employee_personal p ON p.id = w.employee_id WHERE w.nik = ANY($1::text[]) ORDER BY w.nik, w.id DESC`, niks)
			if err != nil {
				return err
			}
			for q.Next() {
				var n, k string
				if err := q.Scan(&n, &k); err != nil {
					q.Close()
					return err
				}
				ktp[strings.TrimSpace(n)] = strings.TrimSpace(k)
			}
			q.Close()
			if err := q.Err(); err != nil {
				return err
			}
		}
		if len(comps) > 0 {
			q, err := tx.Query(ctx, `SELECT id, COALESCE(npwp, '') FROM ms_company WHERE id = ANY($1::bigint[])`, comps)
			if err != nil {
				return err
			}
			for q.Next() {
				var id int64
				var n string
				if err := q.Scan(&id, &n); err != nil {
					q.Close()
					return err
				}
				npwpCo[id] = n
			}
			q.Close()
			return q.Err()
		}
		return nil
	})
	var notes []string
	if err != nil {
		notes = append(notes, "NIK KTP karyawan dan NPWP perusahaan belum bisa dibaca dari master DOPIMS; kolom identitas yang bergantung padanya kosong.")
	}
	for _, r := range rows {
		if n := npwp16(itoa(r["_npwp"])); n != "" {
			r["jenis_id_penerima"], r["id_penerima"] = "NPWP", n
		} else { // NIK KTP (empty when the master has none)
			r["jenis_id_penerima"], r["id_penerima"] = "NIK", ktp[strings.TrimSpace(itoa(r["nik_karyawan"]))]
		}
		r["tanda"] = "-"
		if r["id_penerima"] == "" {
			r["tanda"] = "ID PENERIMA KOSONG – lengkapi data karyawan"
		}
		c, _ := r["_company"].(int64)
		r["id_tku_pemotong"] = ""
		if n := npwp16(npwpCo[c]); n != "" {
			r["id_tku_pemotong"] = n + "000000"
		}
	}
	return notes, nil
}

var taxMasterNote = "Identitas penerima: NPWP (16 digit; 15 digit diawali 0) bila ada, selain itu NIK KTP dari data karyawan dengan NIK yang sama. ID TKU pemotong = NPWP perusahaan 16 digit + 000000. Kode objek pajak 21-100-01 untuk semua (asumsi, perlu konfirmasi HR)."

// EBupot: monthly eBupot PPh 21 (BPMP, permanent employees) for Coretax: one row per NIK × tax month in the period,
// except December and the month of termination (they go into A1).
func EBupot() List {
	return List{
		id: "ebupot", name: "eBupot PPh 21 Bulanan", module: modulePajak, maxDays: 366, scope: "nik",
		desc:  "Bukti potong PPh 21 bulanan (BPMP pegawai tetap) untuk Coretax per karyawan per masa: identitas penerima, PTKP, kode objek, bruto, tarif TER, PPh dipotong dan ID TKU pemotong.",
		needs: []Need{pphNeed},
		sql: `WITH r AS (` + strings.Replace(pphLatest, "x.year = $2::int", "x.year BETWEEN $2::int AND $3::int", 1) + `)
SELECT r.year::text AS tahun_pajak, lpad(r.masa::text, 2, '0') AS masa_pajak, r.employee_nik AS nik_karyawan, r.employee_nik AS nik, r.employee_name AS nama,
       r.npwp_no AS _npwp, COALESCE(r.company_id, 0) AS _company, r.ptkp_name AS status_ptkp, '21-100-01' AS kode_objek_pajak, 'N/A' AS fasilitas,
       COALESCE(r.bruto_pajak, r.total_income_all, 0)::float8 AS penghasilan_bruto, r.ter_rate::float8 AS tarif_ter,
       COALESCE(r.pph_dipotong, r.nilai_pajak, 0)::float8 AS pph_dipotong,
       to_char((make_date(r.year, r.masa, 1) + interval '1 month' - interval '1 day')::date, 'YYYY-MM-DD') AS tgl_pemotongan, int8(1) AS bukti
FROM r
WHERE make_date(r.year, r.masa, 1) >= $4::date AND make_date(r.year, r.masa, 1) < $5::date AND r.masa <> 12
  AND NOT (r.termination_date IS NOT NULL AND extract(year FROM r.termination_date) = r.year AND extract(month FROM r.termination_date) = r.masa)`,
		args: func(u *route.Unit, p Params) []any {
			return []any{u.ID, p.From.Year(), p.To.Year(), p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02")}
		},
		cols: []Column{ct("masa", "Masa"), ct("karyawan", "Karyawan"), ct("tahun_pajak", "Tahun Pajak"), ct("masa_pajak", "Masa Pajak"),
			ct("nik_karyawan", "NIK Karyawan"), ct("nama", "Nama"), ct("jenis_id_penerima", "Jenis ID Penerima"), ct("id_penerima", "ID Penerima"),
			ct("status_ptkp", "Status PTKP"), ct("kode_objek_pajak", "Kode Objek Pajak"), ct("fasilitas", "Fasilitas"), ci("bukti", "Bukti Potong"),
			cn("penghasilan_bruto", "Penghasilan Bruto", "Rp"), cv("tarif_ter", "Tarif TER", "%"), cn("pph_dipotong", "PPh Dipotong", "Rp"),
			ct("id_tku_pemotong", "ID TKU Pemotong"), ct("tanda", "Tanda"), cd("tgl_pemotongan", "Tgl Pemotongan")},
		enrich: taxIDs,
		export: []string{"tahun_pajak", "masa_pajak", "nik_karyawan", "nama", "jenis_id_penerima", "id_penerima", "status_ptkp", "kode_objek_pajak", "fasilitas",
			"penghasilan_bruto", "tarif_ter", "pph_dipotong", "id_tku_pemotong", "tgl_pemotongan"},
		prep: func(_ *route.Unit, r Row) {
			r["masa"] = itoa(r["tahun_pajak"]) + "-" + itoa(r["masa_pajak"])
			r["karyawan"] = person(r["nik_karyawan"], r["nama"])
		},
		drill: []string{"masa", "karyawan"}, group: "masa", label: "masa", order: []string{"masa", "karyawan"},
		notes: []string{"Revisi terakhir per NIK per masa pajak. Masa Desember dan masa bulan keluar tidak dibuat bukti bulanan (masuk eBupot A1). Penghasilan bruto = bruto pajak (bila kosong: total penghasilan); PPh dipotong = PPh dipotong (bila kosong: nilai pajak).",
			taxMasterNote},
		empty: "Belum ada data PPh 21 pada periode ini.",
	}
}

// EBupotA1: the yearly A1 per NIK for the year of the first day.
func EBupotA1() List {
	return List{
		id: "ebupota1", name: "eBupot A1 Tahunan", module: modulePajak, maxDays: 366, scope: "nik",
		desc:  "Bukti potong A1 tahunan per karyawan untuk tahun tanggal awal: masa awal–akhir, komponen penghasilan, bruto, biaya jabatan, iuran, netto, PTKP, PKP dan PPh setahun.",
		needs: []Need{pphNeed},
		sql: `WITH l AS (
  SELECT DISTINCT ON (r.company_id, r.employee_id) r.company_id, r.employee_id, r.employee_nik, r.employee_name, r.npwp_no, r.ptkp_name, r.month,
         COALESCE(r.tax_period_month, r.month) AS masa_akhir, COALESCE(r.ptkp, 0) AS ptkp, COALESCE(r.pkp, 0) AS pkp, COALESCE(r.netto, 0) AS netto,
         COALESCE(r.netto_prev_period, 0) AS netto_prev, COALESCE(r.total_income_all, 0) AS bruto, COALESCE(r.total_biaya_jabatan, 0) AS biaya_jabatan,
         COALESCE(r.jht_employee, 0) + COALESCE(r.jp_employee, 0) AS iuran, COALESCE(r.nilai_pajak_regular, 0) AS pph_last,
         COALESCE(r.nilai_pajak_prev_period, 0) AS pph_prev_pt, COALESCE(r.pph_dipotong, 0) AS pph_dipotong, COALESCE(r.pph_ditanggung_perusahaan, 0) AS pph_ditanggung
  FROM "HR".trx_pph_refactoring r
  WHERE r.is_active AND r.is_deleted = false AND r.businessunit_id = $1::bigint AND r.year = $2::int AND r.` + pphA1 + `
  ORDER BY r.company_id, r.employee_id, r.month DESC, r.id DESC
), a AS (
  SELECT l.company_id, l.employee_id, min(y.month) AS masa_awal, sum(COALESCE(y.gaji_pokok, 0)) AS gaji, sum(COALESCE(y.tunjangan_pajak, 0)) AS tunjangan_pph,
         sum(COALESCE(y.tunjangan, 0) + COALESCE(y.premi, 0)) AS tunjangan_lain, sum(COALESCE(y.honor, 0)) AS honor, sum(COALESCE(y.premi_asuransi, 0)) AS premi_asuransi,
         sum(COALESCE(y.natura, 0)) AS natura, sum(COALESCE(y.thr, 0) + COALESCE(y.bonus, 0)) AS thr_bonus,
         COALESCE(sum(y.nilai_pajak) FILTER (WHERE y.month < l.month), 0) AS pph_earlier
  FROM l JOIN "HR".trx_pph_refactoring y ON y.is_active AND y.is_deleted = false AND y.company_id = l.company_id AND y.employee_id = l.employee_id
       AND y.year = $2::int AND y.month <= l.month
  GROUP BY l.company_id, l.employee_id
)
SELECT $2::int::text AS tahun_pajak, lpad(a.masa_awal::text, 2, '0') AS masa_awal, lpad(l.masa_akhir::text, 2, '0') AS masa_akhir, l.employee_nik AS nik_karyawan,
       l.employee_nik AS nik, l.employee_name AS nama, l.npwp_no AS _npwp, COALESCE(l.company_id, 0) AS _company, l.ptkp_name AS status_ptkp,
       '21-100-01' AS kode_objek_pajak, a.gaji::float8 AS gaji, a.tunjangan_pph::float8 AS tunjangan_pph, a.tunjangan_lain::float8 AS tunjangan_lain,
       a.honor::float8 AS honor, a.premi_asuransi::float8 AS premi_asuransi, a.natura::float8 AS natura, a.thr_bonus::float8 AS thr_bonus, l.bruto::float8 AS bruto,
       l.biaya_jabatan::float8 AS biaya_jabatan, l.iuran::float8 AS iuran_pensiun_jht, l.netto::float8 AS netto,
       l.netto_prev::float8 AS netto_sebelumnya, l.ptkp::float8 AS ptkp, l.pkp::float8 AS pkp,
       (l.pph_last + a.pph_earlier + l.pph_prev_pt)::float8 AS pph_setahun, a.pph_earlier::float8 AS pph_sebelumnya, l.pph_prev_pt::float8 AS pph_pt_sebelumnya,
       l.pph_last::float8 AS pph_masa_akhir, l.pph_dipotong::float8 AS pph_dipotong, l.pph_ditanggung::float8 AS pph_ditanggung, int8(1) AS bukti
FROM a JOIN l ON l.company_id = a.company_id AND l.employee_id = a.employee_id`,
		args: yearArgs,
		cols: []Column{ct("karyawan", "Karyawan"), ct("tahun_pajak", "Tahun Pajak"), ct("masa_awal", "Masa Awal"), ct("masa_akhir", "Masa Akhir"),
			ct("nik_karyawan", "NIK Karyawan"), ct("nama", "Nama"), ct("jenis_id_penerima", "Jenis ID Penerima"), ct("id_penerima", "ID Penerima"), ct("status_ptkp", "Status PTKP"),
			ct("kode_objek_pajak", "Kode Objek Pajak"), ci("bukti", "Bukti Potong"), cn("gaji", "Gaji", "Rp"), cn("tunjangan_pph", "Tunjangan PPh", "Rp"),
			cn("tunjangan_lain", "Tunjangan Lain", "Rp"), cn("honor", "Honor", "Rp"), cn("premi_asuransi", "Premi Asuransi", "Rp"), cn("natura", "Natura", "Rp"),
			cn("thr_bonus", "THR / Bonus", "Rp"), cn("bruto", "Bruto", "Rp"), cn("biaya_jabatan", "Biaya Jabatan", "Rp"), cn("iuran_pensiun_jht", "Iuran Pensiun / JHT", "Rp"),
			cn("netto", "Netto", "Rp"), cn("netto_sebelumnya", "Netto Sebelumnya", "Rp"), cn("ptkp", "PTKP", "Rp"), cn("pkp", "PKP", "Rp"), cn("pph_setahun", "PPh Setahun", "Rp"),
			cn("pph_sebelumnya", "PPh Masa Sebelumnya (PT Ini)", "Rp"), cn("pph_pt_sebelumnya", "PPh PT Sebelumnya", "Rp"),
			cn("pph_masa_akhir", "PPh Masa Akhir (Kurang / Lebih)", "Rp"), cn("pph_dipotong", "PPh Dipotong", "Rp"), cn("pph_ditanggung", "PPh Ditanggung Perusahaan", "Rp"), ct("id_tku_pemotong", "ID TKU Pemotong"), ct("tanda", "Tanda")},
		enrich: taxIDs,
		export: []string{"tahun_pajak", "masa_awal", "masa_akhir", "nik_karyawan", "nama", "jenis_id_penerima", "id_penerima", "status_ptkp", "kode_objek_pajak",
			"gaji", "tunjangan_pph", "tunjangan_lain", "honor", "premi_asuransi", "natura", "thr_bonus", "bruto", "biaya_jabatan", "iuran_pensiun_jht", "netto",
			"netto_sebelumnya", "ptkp", "pkp", "pph_setahun", "pph_sebelumnya", "pph_pt_sebelumnya", "pph_masa_akhir", "id_tku_pemotong"},
		prep:  func(_ *route.Unit, r Row) { r["karyawan"] = person(r["nik_karyawan"], r["nama"]) },
		drill: []string{"karyawan"}, order: []string{"karyawan"},
		notes: []string{"Satu bukti per karyawan × PT yang baris A1-nya (masa terakhir: Desember, bulan keluar atau mutasi PT) sudah diproses DOPIMS pada tahun tanggal awal; baris PPh aktif DOPIMS. Bruto, biaya jabatan, iuran, netto, PTKP dan PKP setahun dibaca apa adanya dari baris A1; netto sebelumnya hanya informasi (sudah termasuk di bruto). PPh setahun = PPh masa akhir + PPh masa sebelumnya di PT ini + PPh PT sebelumnya. Gaji s.d. THR / bonus = jumlah bulanan di PT ini; bila ada PT sebelumnya, bruto lebih besar dari jumlah itu.",
			taxMasterNote},
		empty: "Belum ada karyawan yang masa terakhir PPh 21-nya sudah diproses DOPIMS pada tahun ini.",
	}
}
