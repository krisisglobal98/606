package report

import (
	"fmt"
	"strconv"
	"strings"

	"dod/gate/internal/route"
)

// Batch 4b (definitions from DOPIMS, 11 Dec 2026; wages per employee approved by the owner the same day). Every
// report filters businessunit_id = BU and is_deleted = false; monthly sources take the months from the month of the
// first day to the month of the last day. Bank account numbers / names, NPWP, email and personal data of new hires
// are never read (not granted either).

func ct(id, label string) Column { return Column{ID: id, Label: label, Type: "text"} }
func cd(id, label string) Column { return Column{ID: id, Label: label, Type: "date"} }
func ci(id, label string) Column { return Column{ID: id, Label: label, Type: "int", Sum: true} }
func cn(id, label, unit string) Column {
	return Column{ID: id, Label: label, Type: "num", Unit: unit, Decimals: 2, Sum: true}
}

// cv: a number shown per row but not added up (rates, counts of a person).
func cv(id, label, unit string) Column {
	return Column{ID: id, Label: label, Type: "num", Unit: unit, Decimals: 2}
}

func buArgs(u *route.Unit, p Params) []any {
	return []any{u.ID, p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02")}
}

func buMonthArgs(u *route.Unit, p Params) []any {
	a, b := ym(p)
	return []any{u.ID, a, b}
}

func buMonthDayArgs(u *route.Unit, p Params) []any {
	return []any{u.ID, monthStart(p), monthAfter(p)}
}

func setPerson(nikField, nameField, into string) func(*route.Unit, Row) {
	return func(_ *route.Unit, r Row) { r[into] = person(r[nikField], r[nameField]) }
}

// NonOp: Biaya Non Operasional, one row per invoice (tr_nonops_invoice_header) with expense_period in the months,
// with its schedule totals (tr_nonops_schedule per invoice_header_id).
func NonOp() List {
	return List{
		id: "nonop", name: "Biaya Non Operasional", module: "Upah & Biaya", maxDays: 366, scope: "bu",
		desc: "Tagihan biaya non operasional per dokumen: vendor, invoice, nilai dokumen dan OU, jumlah bulan, status, reject CT, serta jadwal pembebanan (total, terposting, sisa).",
		needs: []Need{
			{"Keuangan", "tr_nonops_invoice_header", []string{"id", "businessunit_id", "document_no", "input_date", "expense_period", "charging_type", "vendor_code",
				"vendor_name", "invoice_no", "invoice_date", "total_document_amount", "total_ou_amount", "total_months", "doc_status", "reject_ct_at", "reject_ct_reason",
				"return_reason", "is_deleted"}},
			{"Keuangan", "tr_nonops_schedule", []string{"invoice_header_id", "total_amount", "posted_amount", "remaining_amount", "is_deleted"}},
		},
		sql: `SELECT to_char(h.expense_period, 'YYYY-MM') AS periode_biaya, to_char(h.input_date, 'YYYY-MM-DD') AS tgl_input, h.document_no,
       COALESCE(NULLIF(btrim(h.vendor_name), ''), h.vendor_code) AS vendor, h.invoice_no, to_char(h.invoice_date, 'YYYY-MM-DD') AS tgl_invoice,
       h.charging_type, h.total_document_amount::float8 AS nilai_dokumen, h.total_ou_amount::float8 AS nilai_ou, h.total_months::bigint AS jumlah_bulan,
       h.doc_status, CASE WHEN h.reject_ct_at IS NOT NULL THEN 'REJECT CT' ELSE '' END AS reject_ct,
       COALESCE(NULLIF(btrim(h.reject_ct_reason), ''), h.return_reason) AS alasan_reject,
       s.total::float8 AS jadwal_total, s.posted::float8 AS jadwal_posted, s.sisa::float8 AS jadwal_sisa, int8(1) AS dokumen
FROM "Keuangan".tr_nonops_invoice_header h
LEFT JOIN (SELECT invoice_header_id, sum(total_amount) AS total, sum(posted_amount) AS posted, sum(remaining_amount) AS sisa
           FROM "Keuangan".tr_nonops_schedule WHERE is_deleted = false GROUP BY 1) s ON s.invoice_header_id = h.id
WHERE h.is_deleted = false AND h.businessunit_id = $1::bigint AND h.expense_period >= $2::date AND h.expense_period < $3::date`,
		args: buMonthDayArgs,
		cols: []Column{ct("periode_biaya", "Periode Biaya"), ct("vendor", "Vendor"), ct("document_no", "No. Dokumen"), cd("tgl_input", "Tanggal Input"),
			ct("invoice_no", "No. Invoice"), cd("tgl_invoice", "Tanggal Invoice"), ct("charging_type", "Jenis Pembebanan"), ci("dokumen", "Dokumen"),
			cn("nilai_dokumen", "Nilai Dokumen", "Rp"), cn("nilai_ou", "Nilai OU", "Rp"), {ID: "jumlah_bulan", Label: "Jumlah Bulan", Type: "int"},
			ct("doc_status", "Status"), ct("reject_ct", "Reject CT"), ct("alasan_reject", "Alasan Reject"), cn("jadwal_total", "Jadwal Total", "Rp"),
			cn("jadwal_posted", "Jadwal Terposting", "Rp"), cn("jadwal_sisa", "Jadwal Sisa", "Rp")},
		drill: []string{"periode_biaya", "vendor", "document_no"}, group: "periode_biaya", label: "periode_biaya",
		order: []string{"periode_biaya", "vendor", "document_no"},
		notes: []string{"Satu baris per tagihan non operasional menurut periode biaya. Jadwal = jumlah jadwal pembebanan tagihan itu (total, sudah diposting, sisa). Laporan tingkat BU."},
		empty: "Belum ada data biaya non operasional pada periode ini.",
	}
}

// PettyCash: one row per petty cash detail (a header without detail is one row), tanggal_transaksi in the period.
func PettyCash() List {
	return List{
		id: "pettycash", name: "Petty Cash", module: "Upah & Biaya", maxDays: 366, scope: "bu",
		desc: "Transaksi kas kecil per baris: dokumen, status, batal, pemasukan dan pengeluaran dokumen, jenis transaksi, keterangan, kode aktivitas, target dan jumlah.",
		needs: []Need{
			{"Keuangan", "tr_pettycash_header", []string{"id", "document_number", "tanggal_transaksi", "businessunit_id", "total_pemasukan", "total_pengeluaran",
				"status", "is_cancelled", "is_deleted"}},
			{"Keuangan", "tr_pettycash_detail", []string{"pettycash_header_id", "no_urut", "jenis_transaksi", "keterangan", "kode_aktivitas", "target", "jumlah", "is_deleted"}},
		},
		sql: `SELECT to_char(h.tanggal_transaksi, 'YYYY-MM-DD') AS tgl, h.document_number, h.status, CASE WHEN h.is_cancelled THEN 'BATAL' ELSE '' END AS batal,
       h.total_pemasukan::float8 AS total_pemasukan, h.total_pengeluaran::float8 AS total_pengeluaran, d.no_urut::bigint AS no_urut, d.jenis_transaksi,
       d.keterangan, d.kode_aktivitas, d.target, d.jumlah::float8 AS jumlah,
       CASE WHEN d.jenis_transaksi ILIKE 'pemasukan%' THEN d.jumlah END::float8 AS pemasukan,
       CASE WHEN d.jenis_transaksi ILIKE 'pengeluaran%' THEN d.jumlah END::float8 AS pengeluaran,
       (row_number() OVER (PARTITION BY h.id ORDER BY d.no_urut, d.id) = 1)::int::bigint AS dokumen
FROM "Keuangan".tr_pettycash_header h
LEFT JOIN "Keuangan".tr_pettycash_detail d ON d.pettycash_header_id = h.id AND d.is_deleted = false
WHERE h.is_deleted = false AND h.businessunit_id = $1::bigint AND h.tanggal_transaksi >= $2::date AND h.tanggal_transaksi < $3::date`,
		args: buArgs,
		cols: []Column{cd("tgl", "Tanggal"), ct("document_number", "No. Dokumen"), ct("baris", "Baris"), ct("status", "Status"), ct("batal", "Batal"),
			cv("total_pemasukan", "Total Pemasukan Dokumen", "Rp"), cv("total_pengeluaran", "Total Pengeluaran Dokumen", "Rp"), ci("dokumen", "Dokumen"),
			{ID: "no_urut", Label: "No. Urut", Type: "int"}, ct("jenis_transaksi", "Jenis Transaksi"), ct("keterangan", "Keterangan"),
			ct("kode_aktivitas", "Kode Aktivitas"), ct("target", "Target"), cn("jumlah", "Jumlah", "Rp"), cn("pemasukan", "Pemasukan", "Rp"),
			cn("pengeluaran", "Pengeluaran", "Rp")},
		prep: func(_ *route.Unit, r Row) {
			r["baris"] = itoa(r["no_urut"]) + " · " + itoa(r["keterangan"])
			if r["no_urut"] == nil {
				r["baris"] = "TANPA RINCIAN"
			}
		},
		drill: []string{"tgl", "document_number", "baris"}, order: []string{"tgl", "document_number", "baris"},
		notes: []string{"Satu baris per rincian kas kecil (dokumen tanpa rincian tetap satu baris). Total pemasukan/pengeluaran dokumen tidak dijumlah; pemasukan dan pengeluaran per rincian dijumlah. Laporan tingkat BU."},
		empty: "Belum ada data petty cash pada periode ini.",
		extra: func(_ *route.Unit, rows []Row) []string {
			n := 0
			for _, r := range rows {
				if r["batal"] == "BATAL" && r["dokumen"] == int64(1) {
					n++
				}
			}
			if n > 0 {
				return []string{fmt.Sprintf("%d dokumen BATAL ikut ditampilkan.", n)}
			}
			return nil
		},
	}
}

// PPh: Monitoring PPh 21, the last revision per worker and month (revision desc, id desc).
func PPh() List {
	return List{
		id: "pph", name: "Monitoring PPh 21", module: "Upah & Biaya", maxDays: 366, scope: "emp",
		desc: "PPh 21 per karyawan per bulan (revisi terakhir): PTKP, metode, kategori dan tarif TER, bruto, penghasilan, netto, PKP, pajak, dipotong dan ditanggung perusahaan.",
		needs: []Need{{"HR", "trx_pph_refactoring", []string{"id", "businessunit_id", "employee_workinfo_id", "employee_nik", "employee_name", "year", "month", "ptkp_name",
			"tax_method_code", "ter_category", "ter_rate", "bruto_pajak", "total_income_all", "netto", "pkp", "nilai_pajak", "pph_dipotong", "pph_ditanggung_perusahaan",
			"revision", "status", "is_active", "is_deleted"}}},
		sql: `SELECT DISTINCT ON (x.employee_workinfo_id, x.year, x.month)
       x.employee_workinfo_id AS _emp, x.year::bigint AS tahun, x.month::bigint AS bulan, x.employee_nik AS nik, x.employee_name AS nama, x.ptkp_name AS ptkp,
       x.tax_method_code AS metode, x.ter_category AS ter_kategori, x.ter_rate::float8 AS ter_rate, x.bruto_pajak::float8 AS bruto_pajak,
       x.total_income_all::float8 AS total_penghasilan, x.netto::float8 AS netto, x.pkp::float8 AS pkp, x.nilai_pajak::float8 AS nilai_pajak,
       x.pph_dipotong::float8 AS pph_dipotong, x.pph_ditanggung_perusahaan::float8 AS pph_ditanggung, COALESCE(x.revision, 0)::bigint AS revisi, x.status,
       to_char(make_date(x.year, x.month, 1), 'YYYY-MM') AS periode, int8(1) AS baris_n
FROM "HR".trx_pph_refactoring x
WHERE x.is_active AND x.is_deleted = false AND x.businessunit_id = $1::bigint AND x.year * 100 + x.month BETWEEN $2::int AND $3::int
ORDER BY x.employee_workinfo_id, x.year, x.month, x.revision DESC NULLS LAST, x.id DESC`,
		args: buMonthArgs,
		cols: []Column{ct("periode", "Bulan"), ct("karyawan", "Karyawan"), ct("nik", "NIK"), ct("nama", "Nama"), ci("baris_n", "Karyawan-Bulan"),
			ct("ptkp", "PTKP"), ct("metode", "Metode"), ct("ter_kategori", "Kategori TER"), cv("ter_rate", "Tarif TER", "%"),
			cn("bruto_pajak", "Bruto Pajak", "Rp"), cn("total_penghasilan", "Total Penghasilan", "Rp"), cn("netto", "Netto", "Rp"), cn("pkp", "PKP", "Rp"),
			cn("nilai_pajak", "Nilai Pajak", "Rp"), cn("pph_dipotong", "PPh Dipotong", "Rp"), cn("pph_ditanggung", "PPh Ditanggung Perusahaan", "Rp"),
			{ID: "revisi", Label: "Revisi", Type: "int"}, ct("status", "Status")},
		prep:  setPerson("nik", "nama", "karyawan"),
		drill: []string{"periode", "karyawan"}, group: "periode", label: "periode", order: []string{"periode", "karyawan"},
		notes: []string{"Hasil hitung PPh 21 DOPIMS dibaca apa adanya: baris aktif DOPIMS, satu baris per karyawan per bulan proses. NPWP tidak dibaca."},
		empty: "Belum ada data PPh 21 pada periode ini.",
	}
}

// THR: the last revision per worker and holiday (holiday_date in the period), with the closing summaries as notes.
func THR() List {
	return List{
		id: "thr", name: "THR", module: "Upah & Biaya", maxDays: 366, scope: "emp",
		desc: "Tunjangan hari raya per karyawan (revisi terakhir): hari raya, status, agama, masa kerja, metode, dasar upah, THR, PPh THR, THP dan alasan dikecualikan.",
		needs: []Need{
			{"HR", "trx_thr_calculation", []string{"id", "businessunit_id", "employee_workinfo_id", "employee_nik", "employee_name", "holiday_id", "holiday_year",
				"holiday_date", "religion_name", "employee_status_code", "service_days", "full_months", "method", "base_amount", "thr_amount", "pph_thr_amount",
				"thp_amount", "exclusion_reason", "revision", "status", "is_deleted"}},
			{"HR", "trx_payroll_thr_closing", []string{"businessunit_id", "holiday_name", "holiday_date", "total_employee", "eligible_employee", "excluded_employee",
				"total_thr", "total_pph_thr", "total_thp", "status", "is_deleted"}},
		},
		sql: `SELECT DISTINCT ON (x.employee_workinfo_id, x.holiday_id)
       x.employee_workinfo_id AS _emp, to_char(x.holiday_date, 'YYYY-MM-DD') AS tgl_hari_raya, x.holiday_year::bigint AS tahun, x.employee_nik AS nik,
       x.employee_name AS nama, x.employee_status_code AS status_karyawan, x.religion_name AS agama, x.service_days::bigint AS masa_kerja_hari,
       x.full_months::bigint AS bulan_penuh, x.method AS metode, x.base_amount::float8 AS dasar_upah, x.thr_amount::float8 AS thr,
       x.pph_thr_amount::float8 AS pph_thr, x.thp_amount::float8 AS thp, x.exclusion_reason AS alasan_dikecualikan, COALESCE(x.revision, 0)::bigint AS revisi,
       x.status, int8(1) AS karyawan_n
FROM "HR".trx_thr_calculation x
WHERE x.is_deleted = false AND x.businessunit_id = $1::bigint AND x.holiday_date >= $2::date AND x.holiday_date < $3::date
ORDER BY x.employee_workinfo_id, x.holiday_id, x.revision DESC NULLS LAST, x.id DESC`,
		args: buArgs,
		cols: []Column{cd("tgl_hari_raya", "Hari Raya"), ct("karyawan", "Karyawan"), {ID: "tahun", Label: "Tahun", Type: "int"}, ct("nik", "NIK"), ct("nama", "Nama"),
			ci("karyawan_n", "Karyawan"), ct("status_karyawan", "Status Karyawan"), ct("agama", "Agama"), {ID: "masa_kerja_hari", Label: "Masa Kerja", Type: "int", Unit: "hari"},
			{ID: "bulan_penuh", Label: "Bulan Penuh", Type: "int"}, ct("metode", "Metode"), cn("dasar_upah", "Dasar Upah", "Rp"), cn("thr", "THR", "Rp"),
			cn("pph_thr", "PPh THR", "Rp"), cn("thp", "THP", "Rp"), ct("alasan_dikecualikan", "Alasan Dikecualikan"), {ID: "revisi", Label: "Revisi", Type: "int"},
			ct("status", "Status")},
		prep:  setPerson("nik", "nama", "karyawan"),
		drill: []string{"tgl_hari_raya", "karyawan"}, group: "tgl_hari_raya", label: "tgl_hari_raya", order: []string{"tgl_hari_raya", "karyawan"},
		notes: []string{"Hasil hitung THR DOPIMS dibaca apa adanya: satu baris per karyawan per hari raya, revisi terakhir."},
		empty: "Belum ada data THR pada periode ini.",
	}
}

// Kompensasi: Kompensasi PHK per compensation (termination_date in the period) with its last payment detail.
func Kompensasi() List {
	return List{
		id: "kompensasi", name: "Kompensasi PHK", module: "Upah & Biaya", maxDays: 366, scope: "divname",
		desc: "Kompensasi PHK per karyawan: alasan, masa kerja, pesangon, UPMK, uang pisah, uang cuti, bruto, PPh 21, netto, serta tanggal dan status pembayaran.",
		needs: []Need{
			{"HR", "trx_kompensasi_phk", []string{"id", "businessunit_id", "code", "nik", "employee_name", "division_name", "position_name", "termination_date", "phk_reason",
				"working_period_years", "working_period_months", "pesangon_rp", "upmk_rp", "uang_pisah_rp", "cuti_rp", "bruto_kompensasi", "pph21", "netto_kompensasi",
				"status", "is_deleted"}},
			{"HR", "trx_pembayaran_kompensasi_detail", []string{"id", "pembayaran_kompensasi_id", "kompensasi_phk_id", "transfer_amount", "transaction_status", "is_deleted"}},
			{"HR", "trx_pembayaran_kompensasi", []string{"id", "payment_date", "is_deleted"}},
		},
		sql: `SELECT to_char(k.termination_date, 'YYYY-MM-DD') AS tgl_phk, k.code AS kode, k.nik, k.employee_name AS nama, k.division_name AS divisi,
       k.position_name AS jabatan, k.phk_reason AS alasan_phk, k.working_period_years::bigint AS masa_kerja_tahun, k.working_period_months::bigint AS masa_kerja_bulan,
       k.pesangon_rp::float8 AS pesangon, k.upmk_rp::float8 AS upmk, k.uang_pisah_rp::float8 AS uang_pisah, k.cuti_rp::float8 AS uang_cuti,
       k.bruto_kompensasi::float8 AS bruto, k.pph21::float8 AS pph21, k.netto_kompensasi::float8 AS netto, k.status,
       to_char(b.payment_date, 'YYYY-MM-DD') AS tgl_bayar, b.transaction_status AS status_transfer, b.transfer_amount::float8 AS jumlah_transfer, int8(1) AS karyawan_n
FROM "HR".trx_kompensasi_phk k
LEFT JOIN LATERAL (
  SELECT d.transaction_status, d.transfer_amount, h.payment_date
  FROM "HR".trx_pembayaran_kompensasi_detail d LEFT JOIN "HR".trx_pembayaran_kompensasi h ON h.id = d.pembayaran_kompensasi_id AND h.is_deleted = false
  WHERE d.is_deleted = false AND d.kompensasi_phk_id = k.id ORDER BY d.id DESC LIMIT 1
) b ON true
WHERE k.is_deleted = false AND k.businessunit_id = $1::bigint AND k.termination_date >= $2::date AND k.termination_date < $3::date`,
		args: buArgs,
		cols: []Column{ct("divisi", "Divisi"), ct("karyawan", "Karyawan"), cd("tgl_phk", "Tanggal PHK"), ct("kode", "Kode"), ct("nik", "NIK"), ct("nama", "Nama"),
			ci("karyawan_n", "Karyawan"), ct("jabatan", "Jabatan"), ct("alasan_phk", "Alasan PHK"), {ID: "masa_kerja_tahun", Label: "Masa Kerja", Type: "int", Unit: "tahun"},
			{ID: "masa_kerja_bulan", Label: "Masa Kerja", Type: "int", Unit: "bulan"}, cn("pesangon", "Pesangon", "Rp"), cn("upmk", "UPMK", "Rp"),
			cn("uang_pisah", "Uang Pisah", "Rp"), cn("uang_cuti", "Uang Cuti", "Rp"), cn("bruto", "Bruto", "Rp"), cn("pph21", "PPh 21", "Rp"), cn("netto", "Netto", "Rp"),
			ct("status", "Status"), cd("tgl_bayar", "Tanggal Bayar"), ct("status_transfer", "Status Transfer"), cn("jumlah_transfer", "Jumlah Transfer", "Rp")},
		prep:  setPerson("nik", "nama", "karyawan"),
		drill: []string{"divisi", "karyawan"}, group: "divisi", label: "divisi", order: []string{"divisi", "karyawan", "tgl_phk"},
		notes: []string{"Satu baris per kompensasi PHK menurut tanggal PHK. Pembayaran = rincian pembayaran terakhir. Nomor dan nama rekening tidak dibaca."},
		empty: "Belum ada data kompensasi PHK pada periode ini.",
	}
}

// kelebihanStatus: EntityStatusConst of the numeric statuses.
var kelebihanStatus = map[string]string{"1": "SUBMITTED", "2": "APPROVED", "3": "REJECTED", "4": "CANCELLED", "5": "COMPLETED"}

// Kelebihan: Kelebihan Bayar Upah, every row of the BU (its periods are text 'Mmm YYYY', so no date filter).
func Kelebihan() List {
	return List{
		id: "kelebihan", name: "Kelebihan Bayar Upah", module: "Upah & Biaya", maxDays: 3660, scope: "nik",
		desc: "Koreksi kelebihan bayar upah per karyawan dan komponen: periode koreksi, periode potong, jumlah potong dan status. Semua periode.",
		needs: []Need{{"HR", "trx_kelebihan_bayar_upah", []string{"id", "businessunit_id", "nik", "employee_name", "component_code", "component_name", "correction_period",
			"deduction_period", "deduction_amount", "status", "is_deleted"}}},
		sql: `SELECT x.correction_period AS periode_koreksi, x.deduction_period AS periode_potong, x.nik, x.employee_name AS nama, x.component_code AS komponen_kode,
       x.component_name AS komponen, x.deduction_amount::float8 AS jumlah_potong, x.status, x.id::text AS id, int8(1) AS baris_n
FROM "HR".trx_kelebihan_bayar_upah x
WHERE x.is_deleted = false AND x.businessunit_id = $1::bigint`,
		args: func(u *route.Unit, _ Params) []any { return []any{u.ID} },
		cols: []Column{ct("status_nama", "Status"), ct("karyawan", "Karyawan"), ct("periode_koreksi", "Periode Koreksi"), ct("periode_potong", "Periode Potong"),
			ct("nik", "NIK"), ct("nama", "Nama"), ct("komponen_kode", "Kode Komponen"), ct("komponen", "Komponen"), ci("baris_n", "Baris"),
			cn("jumlah_potong", "Jumlah Potong", "Rp"), ct("status", "Status Asli"), ct("id", "Id")},
		prep: func(_ *route.Unit, r Row) {
			r["karyawan"] = person(r["nik"], r["nama"])
			s, _ := r["status"].(string)
			if n, ok := kelebihanStatus[strings.TrimSpace(s)]; ok {
				r["status_nama"] = n
			} else {
				r["status_nama"] = strings.ToUpper(s)
			}
		},
		drill: []string{"status_nama", "karyawan"}, group: "status_nama", label: "status_nama", order: []string{"status_nama", "karyawan", "id"},
		notes: []string{"Semua periode (periode koreksi dan potong tersimpan sebagai teks, ditampilkan apa adanya); pilihan tanggal tidak membatasi laporan ini. Status angka: 1 SUBMITTED, 2 APPROVED, 3 REJECTED, 4 CANCELLED, 5 COMPLETED."},
		empty: "Belum ada data kelebihan bayar upah.",
	}
}

// Natura: Natura Beras per worker and month (trx_natura_beras_result), name from the master by NIK.
func Natura() List {
	return List{
		id: "natura", name: "Natura Beras", module: "Upah & Biaya", maxDays: 366, scope: "nik",
		desc: "Natura beras per karyawan per bulan: jenis, tanggungan, HKE, hari bayar dan potong, total tunjangan dan potongan, nilai natura pajak, potongan dipotong dan hangus.",
		needs: []Need{{"HR", "trx_natura_beras_result", []string{"businessunit_id", "year", "month", "employee_nik", "employee_status", "is_worker", "jumlah_istri",
			"jumlah_anak", "hke", "hari_bayar", "hari_potong", "total_tunjangan", "total_potongan", "nilai_natura_pajak", "pot_dipotong", "pot_hangus", "status", "is_deleted"}}},
		sql: `SELECT x.year::bigint AS tahun, x.month::bigint AS bulan, to_char(make_date(x.year, x.month, 1), 'YYYY-MM') AS periode, x.employee_nik AS nik,
       x.employee_status AS status_karyawan, CASE WHEN x.is_worker THEN 'PEKERJA' WHEN x.is_worker = false THEN 'STAF' END AS jenis,
       x.jumlah_istri::bigint AS jumlah_istri, x.jumlah_anak::bigint AS jumlah_anak, x.hke::float8 AS hke, x.hari_bayar::float8 AS hari_bayar,
       x.hari_potong::float8 AS hari_potong, x.total_tunjangan::float8 AS total_tunjangan, x.total_potongan::float8 AS total_potongan,
       x.nilai_natura_pajak::float8 AS nilai_natura_pajak, x.pot_dipotong::float8 AS potongan_dipotong, x.pot_hangus::float8 AS potongan_hangus, x.status,
       int8(1) AS karyawan_n
FROM "HR".trx_natura_beras_result x
WHERE x.is_deleted = false AND x.businessunit_id = $1::bigint AND x.year * 100 + x.month BETWEEN $2::int AND $3::int`,
		args: buMonthArgs,
		cols: []Column{ct("periode", "Bulan"), ct("jenis", "Jenis"), ct("karyawan", "Karyawan"), ct("nik", "NIK"), ct("nama", "Nama"), ci("karyawan_n", "Karyawan"),
			ct("status_karyawan", "Status Karyawan"), {ID: "jumlah_istri", Label: "Istri", Type: "int"}, {ID: "jumlah_anak", Label: "Anak", Type: "int"},
			cn("hke", "HKE", "hari"), cn("hari_bayar", "Hari Bayar", "hari"), cn("hari_potong", "Hari Potong", "hari"), cn("total_tunjangan", "Total Tunjangan", "Rp"),
			cn("total_potongan", "Total Potongan", "Rp"), cn("nilai_natura_pajak", "Nilai Natura Pajak", "Rp"), cn("potongan_dipotong", "Potongan Dipotong", "Rp"),
			cn("potongan_hangus", "Potongan Hangus", "Rp"), ct("status", "Status")},
		prep: func(u *route.Unit, r Row) {
			nik, _ := r["nik"].(string)
			r["nama"] = dashed(nikName(u, nik))
			r["karyawan"] = person(r["nik"], r["nama"])
		},
		drill: []string{"periode", "jenis", "karyawan"}, group: "periode", label: "periode", order: []string{"periode", "jenis", "karyawan"},
		notes: []string{"Hasil hitung natura beras DOPIMS dibaca apa adanya, satu baris per karyawan per bulan. Nama dari master karyawan menurut NIK."},
		empty: "Belum ada data natura beras pada periode ini.",
	}
}

// nikName: the master name of a NIK, "" when unknown (an index per call keeps it simple; rows are few).
func nikName(u *route.Unit, nik string) string {
	nik = strings.TrimSpace(nik)
	if nik == "" {
		return ""
	}
	for _, e := range u.Employees {
		if strings.TrimSpace(e.NIK) == nik {
			return strings.TrimSpace(e.Name)
		}
	}
	return ""
}

// HKProporsi: Pengecualian HK Proporsi, one row per exemption detail (attendance_date in the period).
func HKProporsi() List {
	return List{
		id: "hkproporsi", name: "Pengecualian HK Proporsi", module: "Upah & Biaya", maxDays: 366, scope: "emp",
		desc: "Pengajuan pengecualian HK proporsi per absensi: kemandoran, karyawan, kegiatan, HK asli, tanpa proporsi, kondisi khusus, masa berlaku dan status.",
		needs: []Need{
			{"HR", "tr_hk_proporsi_exemption", []string{"id", "businessunit_id", "gang_code", "date_from", "date_to", "status", "is_deleted"}},
			{"HR", "tr_hk_proporsi_exemption_detail", []string{"hk_proporsi_exemption_id", "employee_workinfo_id", "nik", "employee_name", "attendance_date",
				"activity_description", "original_hk", "without_proportion", "special_condition", "status", "is_deleted"}},
		},
		sql: `SELECT d.employee_workinfo_id AS _emp, to_char(d.attendance_date, 'YYYY-MM-DD') AS tgl_absen, h.gang_code AS kemandoran, d.nik, d.employee_name AS nama,
       d.activity_description AS kegiatan, d.original_hk::float8 AS hk_asli, CASE WHEN d.without_proportion THEN 'YA' ELSE 'TIDAK' END AS tanpa_proporsi,
       d.special_condition AS kondisi_khusus, to_char(h.date_from, 'YYYY-MM-DD') AS berlaku_dari, to_char(h.date_to, 'YYYY-MM-DD') AS berlaku_sampai,
       h.status AS status_pengajuan, d.status AS status_detail, int8(1) AS absensi
FROM "HR".tr_hk_proporsi_exemption_detail d
JOIN "HR".tr_hk_proporsi_exemption h ON h.id = d.hk_proporsi_exemption_id AND h.is_deleted = false
WHERE d.is_deleted = false AND h.businessunit_id = $1::bigint AND d.attendance_date >= $2::date AND d.attendance_date < $3::date`,
		args: buArgs,
		cols: []Column{ct("kemandoran", "Kemandoran"), ct("karyawan", "Karyawan"), cd("tgl_absen", "Tanggal Absen"), ct("nik", "NIK"), ct("nama", "Nama"),
			ci("absensi", "Absensi"), ct("kegiatan", "Kegiatan"), cn("hk_asli", "HK Asli", "HK"), ct("tanpa_proporsi", "Tanpa Proporsi"),
			ct("kondisi_khusus", "Kondisi Khusus"), cd("berlaku_dari", "Berlaku Dari"), cd("berlaku_sampai", "Berlaku Sampai"),
			ct("status_pengajuan", "Status Pengajuan"), ct("status_detail", "Status Detail")},
		prep:  setPerson("nik", "nama", "karyawan"),
		drill: []string{"kemandoran", "karyawan", "tgl_absen"}, group: "kemandoran", label: "kemandoran", order: []string{"kemandoran", "karyawan", "tgl_absen"},
		notes: []string{"Satu baris per absensi yang diajukan pengecualian HK proporsi, menurut tanggal absen."},
		empty: "Belum ada pengajuan pengecualian HK proporsi pada periode ini.",
	}
}

// Rekening: bank account completeness of new hires (join_date in the period) and change-of-account requests
// (created_at in the period). No account number or name is read.
func Rekening() List {
	return List{
		id: "rekening", name: "Kelengkapan Rekening", module: "Upah & Biaya", maxDays: 366, scope: "divname",
		desc: "Status rekening bank karyawan baru (belum ada, belum lengkap, lengkap) dan pengajuan ubah rekening (status, diterapkan). Nomor dan nama rekening tidak ditampilkan.",
		needs: []Need{
			{"HR", "trx_new_hiring", []string{"id", "nik", "full_name", "join_date", "businessunit_id", "division_name", "bank_id", "tab_bank_complete", "posting_state",
				"status", "is_deleted"}},
			{"HR", "trx_change_employee_bank_header", []string{"id", "transaction_no", "employee_id", "businessunit_id", "status", "created_at", "is_deleted"}},
			{"HR", "trx_change_employee_bank_detail", []string{"header_id", "change_status", "applied_at", "is_deleted"}},
		},
		sql: `SELECT 'KARYAWAN BARU' AS jenis, to_char(n.join_date, 'YYYY-MM-DD') AS tgl, n.nik AS nik_atau_no_transaksi, n.full_name AS nama_atau_employee_id,
       n.division_name AS divisi, CASE WHEN n.bank_id IS NULL THEN 'BELUM ADA' WHEN n.tab_bank_complete THEN 'LENGKAP' ELSE 'BELUM LENGKAP' END AS status_bank,
       n.posting_state AS posting, n.status, n.id::text AS _id
FROM "HR".trx_new_hiring n
WHERE n.is_deleted = false AND n.businessunit_id = $1::bigint AND n.join_date >= $2::date AND n.join_date < $3::date
UNION ALL
SELECT 'UBAH REKENING', to_char(h.created_at, 'YYYY-MM-DD'), h.transaction_no, h.employee_id::text, '',
       CASE WHEN d.applied_at IS NOT NULL THEN 'DITERAPKAN' ELSE COALESCE(NULLIF(btrim(d.change_status), ''), '-') END, '', h.status, h.id::text
FROM "HR".trx_change_employee_bank_header h
LEFT JOIN "HR".trx_change_employee_bank_detail d ON d.header_id = h.id AND d.is_deleted = false
WHERE h.is_deleted = false AND h.businessunit_id = $1::bigint AND h.created_at >= $2::date AND h.created_at < $3::date`,
		args: buArgs,
		cols: []Column{ct("jenis", "Jenis"), ct("status_bank", "Status Rekening"), ct("baris", "Karyawan / Transaksi"), cd("tgl", "Tanggal"),
			ct("nik_atau_no_transaksi", "NIK / No. Transaksi"), ct("nama_atau_employee_id", "Nama / Id Karyawan"), ct("divisi", "Divisi"), ci("jumlah", "Jumlah"),
			ct("posting", "Posting"), ct("status", "Status")},
		prep: func(_ *route.Unit, r Row) {
			r["jumlah"] = int64(1)
			r["baris"] = person(r["nik_atau_no_transaksi"], r["nama_atau_employee_id"]) + " · #" + itoa(r["_id"])
		},
		drill: []string{"jenis", "status_bank", "baris"}, group: "jenis", label: "jenis", order: []string{"jenis", "status_bank", "tgl", "baris"},
		notes: []string{"Karyawan baru menurut tanggal masuk: BELUM ADA bila bank belum diisi, LENGKAP bila data bank lengkap, selain itu BELUM LENGKAP. Ubah rekening menurut tanggal pengajuan: DITERAPKAN bila sudah diterapkan. Nomor dan nama rekening tidak dibaca. Ubah rekening tidak punya divisi, jadi hanya tampil tanpa filter afdeling."},
		empty: "Belum ada karyawan baru atau pengajuan ubah rekening pada periode ini.",
		extra: func(_ *route.Unit, rows []Row) []string {
			n := 0
			for _, r := range rows {
				if r["jenis"] == "KARYAWAN BARU" && r["status_bank"] != "LENGKAP" {
					n++
				}
			}
			if n > 0 {
				return []string{"Bertanda: " + strconv.Itoa(n) + " karyawan baru rekeningnya belum lengkap."}
			}
			return nil
		},
	}
}
