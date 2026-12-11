package report

import (
	"context"
	"strconv"

	"github.com/jackc/pgx/v5"

	"dod/gate/internal/route"
)

// Batch 3b (definitions from DOPIMS, 11 Dec 2026; owner: the reports first, the data follows): HR leave, travel,
// manpower plan, recruitment, contract and status changes, discipline, behaviour, sick leave and loans. Not read (not
// granted by DOPIMS): identity numbers, medical data, warning chronology, candidate data, attachments, asset numbers.

const hr = `"HR".`

// Cuti: leave requests starting in the period.
func Cuti() List {
	return List{
		id: "cuti", name: "Cuti & Izin", module: "HR", maxDays: 366, scope: "emp", people: nil,
		desc: "Pengajuan cuti dan izin per karyawan: jenis, tanggal mulai dan selesai, jumlah hari, status, waktu diajukan dan dibatalkan.",
		needs: []Need{{"HR", "trx_leave_request", []string{"businessunit_id", "employee_workinfo_id", "employee_nik", "employee_name", "employee_position_name", "request_no",
			"request_type", "leave_type_code", "leave_type_name", "start_date", "end_date", "total_days", "status", "submitted_at", "cancelled_at", "is_deleted"}}},
		sql: `SELECT employee_workinfo_id AS _emp, request_no, employee_nik AS nik, employee_name AS nama, employee_position_name AS jabatan, request_type AS tipe,
       leave_type_code AS kode_cuti, leave_type_name AS jenis_cuti, to_char(start_date, 'YYYY-MM-DD') AS tgl_mulai, to_char(end_date, 'YYYY-MM-DD') AS tgl_selesai,
       COALESCE(total_days, 0)::float8 AS hari, status, ` + tsSQL("submitted_at") + ` AS diajukan, ` + tsSQL("cancelled_at") + ` AS dibatalkan, int8(1) AS pengajuan
FROM ` + hr + `trx_leave_request
WHERE is_deleted = false AND businessunit_id = $1::bigint AND isfinite(start_date) AND start_date >= $2::date AND start_date < $3::date`,
		args: buArgs,
		cols: []Column{ct("jenis_cuti", "Jenis Cuti"), ct("karyawan", "Karyawan"), ct("request_no", "No. Pengajuan"), ct("nik", "NIK"), ct("nama", "Nama"), ct("jabatan", "Jabatan"),
			ct("tipe", "Tipe"), ct("kode_cuti", "Kode Cuti"), cd("tgl_mulai", "Mulai"), cd("tgl_selesai", "Selesai"), ci("pengajuan", "Pengajuan"), cn("hari", "Hari", "hari"),
			ct("status", "Status"), ct("diajukan", "Diajukan"), ct("dibatalkan", "Dibatalkan")},
		prep:  setPerson("nik", "nama", "karyawan"),
		drill: []string{"jenis_cuti", "karyawan", "request_no"}, group: "jenis_cuti", label: "jenis_cuti", order: []string{"jenis_cuti", "karyawan", "tgl_mulai", "request_no"},
		notes: []string{"Pengajuan cuti / izin yang mulai pada periode. Status = kode status DOPIMS apa adanya."},
		empty: "Belum ada pengajuan cuti pada periode ini.",
	}
}

// SaldoCuti: leave balances of the year of the first day.
func SaldoCuti() List {
	return List{
		id: "saldocuti", name: "Saldo Cuti", module: "HR", maxDays: 366, scope: "emp",
		desc: "Saldo cuti per karyawan dan jenis cuti untuk tahun tanggal awal: saldo awal, hak, carry forward, terpakai, dipesan dan sisa.",
		needs: []Need{{"HR", "trx_leave_balance", []string{"businessunit_id", "employee_workinfo_id", "employee_nik", "employee_name", "leave_type_code", "leave_type_name",
			"period_year", "opening_balance", "entitlement_days", "carry_forward_days", "used_days", "reserved_days", "remaining_days", "is_deleted"}}},
		sql: `SELECT employee_workinfo_id AS _emp, employee_nik AS nik, employee_name AS nama, leave_type_code AS kode_cuti, leave_type_name AS jenis_cuti,
       period_year::text AS tahun, COALESCE(opening_balance, 0)::float8 AS saldo_awal, COALESCE(entitlement_days, 0)::float8 AS hak,
       COALESCE(carry_forward_days, 0)::float8 AS carry_forward, COALESCE(used_days, 0)::float8 AS terpakai, COALESCE(reserved_days, 0)::float8 AS dipesan,
       COALESCE(remaining_days, 0)::float8 AS sisa, int8(1) AS karyawan_n
FROM ` + hr + `trx_leave_balance
WHERE is_deleted = false AND businessunit_id = $1::bigint AND period_year = $2::int`,
		args: yearArgs,
		cols: []Column{ct("jenis_cuti", "Jenis Cuti"), ct("karyawan", "Karyawan"), ct("nik", "NIK"), ct("nama", "Nama"), ct("kode_cuti", "Kode Cuti"), ct("tahun", "Tahun"),
			ci("karyawan_n", "Karyawan"), cn("saldo_awal", "Saldo Awal", "hari"), cn("hak", "Hak", "hari"), cn("carry_forward", "Carry Forward", "hari"),
			cn("terpakai", "Terpakai", "hari"), cn("dipesan", "Dipesan", "hari"), cn("sisa", "Sisa", "hari")},
		prep:  setPerson("nik", "nama", "karyawan"),
		drill: []string{"jenis_cuti", "karyawan"}, group: "jenis_cuti", label: "jenis_cuti", order: []string{"jenis_cuti", "karyawan"},
		notes: []string{"Saldo cuti tahun tanggal awal periode, apa adanya dari DOPIMS."},
		empty: "Belum ada saldo cuti untuk tahun ini.",
	}
}

// Dinas: business trips starting in the period.
func Dinas() List {
	return List{
		id: "dinas", name: "Perjalanan Dinas", module: "HR", maxDays: 366, scope: "emp",
		desc: "Perjalanan dinas per karyawan: lingkup, tujuan, tanggal, keperluan, hari dinas, hari batal, hari checklist, revisi dan status. Biaya dinas tidak tersedia di DOPIMS.",
		needs: []Need{
			{"HR", "trx_business_trip", []string{"id", "businessunit_id", "employee_workinfo_id", "employee_nik", "employee_name", "request_no", "trip_scope", "destination_type",
				"destination_name", "start_date", "end_date", "purpose", "revision_no", "status", "completed_at", "is_deleted"}},
			{"HR", "trx_business_trip_day", []string{"business_trip_id", "is_cancelled", "checklisted_at", "is_deleted"}},
		},
		sql: `SELECT t.employee_workinfo_id AS _emp, t.request_no, t.employee_nik AS nik, t.employee_name AS nama, t.trip_scope AS lingkup, t.destination_type AS jenis_tujuan,
       t.destination_name AS tujuan, to_char(t.start_date, 'YYYY-MM-DD') AS tgl_mulai, to_char(t.end_date, 'YYYY-MM-DD') AS tgl_selesai, t.purpose AS keperluan,
       (SELECT count(*) FROM ` + hr + `trx_business_trip_day d WHERE d.business_trip_id = t.id AND d.is_deleted = false AND d.is_cancelled IS NOT TRUE) AS hari,
       (SELECT count(*) FROM ` + hr + `trx_business_trip_day d WHERE d.business_trip_id = t.id AND d.is_deleted = false AND d.is_cancelled IS TRUE) AS hari_batal,
       (SELECT count(*) FROM ` + hr + `trx_business_trip_day d WHERE d.business_trip_id = t.id AND d.is_deleted = false AND d.checklisted_at IS NOT NULL) AS hari_checklist,
       COALESCE(t.revision_no, 0)::bigint AS revisi, t.status, ` + tsSQL("t.completed_at") + ` AS selesai, 'tidak tersedia' AS biaya, int8(1) AS perjalanan
FROM ` + hr + `trx_business_trip t
WHERE t.is_deleted = false AND t.businessunit_id = $1::bigint AND t.start_date >= $2::date AND t.start_date < $3::date`,
		args: buArgs,
		cols: []Column{ct("lingkup", "Lingkup"), ct("karyawan", "Karyawan"), ct("request_no", "No. Pengajuan"), ct("nik", "NIK"), ct("nama", "Nama"), ct("jenis_tujuan", "Jenis Tujuan"),
			ct("tujuan", "Tujuan"), cd("tgl_mulai", "Mulai"), cd("tgl_selesai", "Selesai"), ct("keperluan", "Keperluan"), ci("perjalanan", "Perjalanan"), ci("hari", "Hari"),
			ci("hari_batal", "Hari Batal"), ci("hari_checklist", "Hari Checklist"), {ID: "revisi", Label: "Revisi", Type: "int"}, ct("status", "Status"), ct("selesai", "Selesai"),
			ct("biaya", "Biaya")},
		prep:  setPerson("nik", "nama", "karyawan"),
		drill: []string{"lingkup", "karyawan", "request_no"}, group: "lingkup", label: "lingkup", order: []string{"lingkup", "karyawan", "tgl_mulai", "request_no"},
		notes: []string{"Perjalanan dinas yang mulai pada periode. Hari = hari dinas yang tidak dibatalkan; checklist = hari yang sudah dichecklist. Biaya perjalanan dinas tidak tersedia di DOPIMS."},
		empty: "Belum ada perjalanan dinas pada periode ini.",
	}
}

// MPP: manpower plan budget vs actual per position for the year of the first day (master tables).
func MPP() List {
	return List{
		id: "mpp", name: "MPP Budget vs Aktual", module: "HR", maxDays: 366, scope: "bu", db: "master",
		desc: "Rencana tenaga kerja (MPP) per jabatan untuk tahun tanggal awal: budget KHL, KHT, PBT, SPKL, staff, aktual karyawan aktif dan selisih; total COO dan BIMS sebagai info.",
		masterNeeds: []Need{
			{"public", "ms_mpp_budget", []string{"businessunit_id", "period", "position_id", "position_name", "khl", "kht", "pbt", "spkl", "staff", "is_deleted"}},
			{"public", "ms_employee_workinfo", []string{"businessunit_id", "position_id", "is_active", "is_deleted"}},
			{"public", "ms_position", []string{"id", "name"}},
		},
		needs: []Need{
			{"HR", "trx_mpp_coo_standard", []string{"businessunit_id", "year_period", "total_mpp", "created_at", "is_deleted"}},
			{"HR", "trx_mpp_budget_bims", []string{"id", "created_at", "businessunit_id", "year_period", "total_budget", "budget_khl", "budget_kht", "budget_pbt", "version", "is_deleted"}},
		},
		sql: `WITH b AS (
  SELECT position_id, max(position_name) AS pn, sum(COALESCE(khl, 0)) AS khl, sum(COALESCE(kht, 0)) AS kht, sum(COALESCE(pbt, 0)) AS pbt,
         sum(COALESCE(spkl, 0)) AS spkl, sum(COALESCE(staff, 0)) AS staff
  FROM ms_mpp_budget WHERE businessunit_id = $1::bigint AND period = $2::int AND is_deleted = false GROUP BY position_id
), a AS (
  SELECT position_id, count(*) AS n FROM ms_employee_workinfo WHERE businessunit_id = $1::bigint AND is_active = true AND is_deleted = false GROUP BY position_id
)
SELECT COALESCE(b.position_id, a.position_id)::text AS position_id, COALESCE(b.pn, p.name) AS jabatan, COALESCE(b.khl, 0)::bigint AS khl, COALESCE(b.kht, 0)::bigint AS kht,
       COALESCE(b.pbt, 0)::bigint AS pbt, COALESCE(b.spkl, 0)::bigint AS spkl, COALESCE(b.staff, 0)::bigint AS staff,
       (COALESCE(b.khl, 0) + COALESCE(b.kht, 0) + COALESCE(b.pbt, 0) + COALESCE(b.spkl, 0) + COALESCE(b.staff, 0))::bigint AS budget, COALESCE(a.n, 0)::bigint AS aktual
FROM b FULL JOIN a ON a.position_id = b.position_id
LEFT JOIN ms_position p ON p.id = COALESCE(b.position_id, a.position_id)`,
		args: yearArgs,
		cols: []Column{ct("kondisi", "Kondisi"), ct("jabatan", "Jabatan"), ct("position_id", "ID Jabatan"), ci("khl", "KHL"), ci("kht", "KHT"), ci("pbt", "PBT"), ci("spkl", "SPKL"),
			ci("staff", "Staff"), ci("budget", "Budget"), ci("aktual", "Aktual"), ci("selisih", "Selisih")},
		prep: func(_ *route.Unit, r Row) {
			b, a := r["budget"].(int64), r["aktual"].(int64)
			r["selisih"] = a - b
			switch {
			case a > b:
				r["kondisi"] = "LEBIH DARI BUDGET"
			case a < b:
				r["kondisi"] = "KURANG DARI BUDGET"
			default:
				r["kondisi"] = "SESUAI BUDGET"
			}
		},
		enrich: func(ctx context.Context, tx pgx.Tx, u *route.Unit, p Params, _ []Row) ([]string, error) {
			var notes []string
			var coo *int64
			if err := tx.QueryRow(ctx, `SELECT total_mpp::bigint FROM `+hr+`trx_mpp_coo_standard WHERE is_deleted = false AND businessunit_id = $1::bigint AND year_period = $2::int
ORDER BY created_at DESC NULLS LAST LIMIT 1`, u.ID, p.From.Year()).Scan(&coo); err == nil && coo != nil {
				notes = append(notes, "Total MPP standar COO: "+strconv.FormatInt(*coo, 10)+".")
			} else if err != nil && err != pgx.ErrNoRows {
				return nil, err
			}
			var tot, khl, kht, pbt *int64
			var ver *int64
			if err := tx.QueryRow(ctx, `SELECT total_budget::bigint, budget_khl::bigint, budget_kht::bigint, budget_pbt::bigint, version::bigint FROM `+hr+`trx_mpp_budget_bims
WHERE is_deleted = false AND businessunit_id = $1::bigint AND year_period = $2::int ORDER BY version DESC NULLS LAST, created_at DESC NULLS LAST, id DESC LIMIT 1`, u.ID, p.From.Year()).Scan(&tot, &khl, &kht, &pbt, &ver); err == nil {
				f := func(x *int64) string {
					if x == nil {
						return "-"
					}
					return strconv.FormatInt(*x, 10)
				}
				notes = append(notes, "Total budget BIMS (versi "+f(ver)+"): "+f(tot)+" (KHL "+f(khl)+", KHT "+f(kht)+", PBT "+f(pbt)+").")
			} else if err != pgx.ErrNoRows {
				return nil, err
			}
			return notes, nil
		},
		drill: []string{"kondisi", "jabatan"}, group: "kondisi", label: "kondisi", order: []string{"kondisi", "jabatan", "position_id"},
		notes: []string{"Budget = jumlah baris MPP jabatan itu untuk tahun tanggal awal; aktual = karyawan aktif BU per jabatan saat ini. Jabatan tanpa budget tetap tampil. Selisih = aktual − budget."},
		empty: "Belum ada MPP atau karyawan aktif untuk BU ini.",
	}
}

// Rekrutmen: manpower requests (PTK) made in the period with their fulfilment (posted realisations).
func Rekrutmen() List {
	return List{
		id: "rekrutmen", name: "Rekrutmen (PTK)", module: "HR", maxDays: 366, scope: "divname",
		desc: "Permintaan tenaga kerja (PTK) per jabatan: jenis, tanggal dibutuhkan, status, divisi, status karyawan, alasan, jumlah diminta, disetujui, terpenuhi dan lama pemenuhan.",
		needs: []Need{
			{"HR", "trx_ptk_hdr", []string{"id", "code", "businessunit_id", "date_required", "ptk_type", "submitted_at", "status", "created_at", "is_deleted"}},
			{"HR", "trx_ptk_dtl", []string{"id", "ptk_hdr_id", "position_name", "division_name", "qty_requested", "qty_approved", "hire_reason", "employee_status_name", "is_deleted"}},
			{"HR", "trx_ptk_realisasi_hdr", []string{"id", "posted_at", "status", "is_deleted"}},
			{"HR", "trx_ptk_realisasi_dtl", []string{"realisasi_id", "ptk_detail_id", "is_deleted"}},
		},
		sql: `SELECT h.code AS kode_ptk, h.ptk_type AS jenis_ptk, to_char(h.created_at, 'YYYY-MM-DD') AS tgl_buat, to_char(h.date_required, 'YYYY-MM-DD') AS tgl_dibutuhkan,
       h.status, d.position_name AS jabatan, d.division_name AS divisi, d.employee_status_name AS status_karyawan, d.hire_reason AS alasan,
       COALESCE(d.qty_requested, 0)::bigint AS qty_diminta, COALESCE(d.qty_approved, 0)::bigint AS qty_disetujui, r.n AS terpenuhi,
       to_char(r.p, 'YYYY-MM-DD') AS posted_pertama, (r.p::date - h.submitted_at::date)::bigint AS lama_hari, d.id::text AS ptk_dtl_id
FROM ` + hr + `trx_ptk_hdr h
JOIN ` + hr + `trx_ptk_dtl d ON d.ptk_hdr_id = h.id AND d.is_deleted = false
LEFT JOIN LATERAL (SELECT count(*) AS n, min(rh.posted_at) AS p FROM ` + hr + `trx_ptk_realisasi_dtl rd
  JOIN ` + hr + `trx_ptk_realisasi_hdr rh ON rh.id = rd.realisasi_id AND rh.is_deleted = false AND rh.status = 'POSTED'
  WHERE rd.ptk_detail_id = d.id AND rd.is_deleted = false) r ON true
WHERE h.is_deleted = false AND h.businessunit_id = $1::bigint AND h.created_at >= $2::date AND h.created_at < $3::date`,
		args: buArgs,
		cols: []Column{ct("kode_ptk", "Kode PTK"), ct("jabatan", "Jabatan"), ct("jenis_ptk", "Jenis"), cd("tgl_buat", "Dibuat"), cd("tgl_dibutuhkan", "Dibutuhkan"), ct("status", "Status"),
			ct("divisi", "Divisi"), ct("status_karyawan", "Status Karyawan"), ct("alasan", "Alasan"), ci("qty_diminta", "Diminta"), ci("qty_disetujui", "Disetujui"),
			ci("terpenuhi", "Terpenuhi"), cr("pct_terpenuhi", "Terpenuhi", "% disetujui", "terpenuhi", "qty_disetujui", 100), cd("posted_pertama", "Realisasi Pertama"),
			{ID: "lama_hari", Label: "Lama (hari)", Type: "int"}, ct("ptk_dtl_id", "ID Rincian")},
		prep: func(_ *route.Unit, r Row) {
			r["pct_terpenuhi"] = ratio(asFloat(r["terpenuhi"])*100, asFloat(r["qty_disetujui"]))
		},
		drill: []string{"kode_ptk", "jabatan"}, order: []string{"tgl_buat", "kode_ptk", "jabatan", "ptk_dtl_id"},
		notes: []string{"PTK yang dibuat pada periode, satu baris per rincian jabatan. Terpenuhi = kandidat pada realisasi berstatus POSTED; lama = realisasi pertama − tanggal diajukan. Data kandidat tidak dibaca."},
		empty: "Belum ada PTK pada periode ini.",
	}
}

// StatusKontrak: contract, salary status, probation and trainee changes effective in the period.
func StatusKontrak() List {
	return List{
		id: "statuskontrak", name: "Perubahan Kontrak & Status", module: "HR", maxDays: 366, scope: "nik",
		desc: "Perubahan kontrak, status / golongan gaji, hasil probation dan hasil trainee per karyawan: tanggal efektif, tipe, rincian, status, sudah berlaku dan nomor surat.",
		needs: []Need{
			{"HR", "trx_employee_contract_change", []string{"businessunit_id", "employee_nik", "employee_name", "type", "extension_months", "new_contract_start_date",
				"new_contract_end_date", "effective_date", "status", "applied_at", "letter_number", "is_deleted"}},
			{"HR", "trx_employee_salary_status_change", []string{"businessunit_id", "employee_nik", "employee_name", "effective_date", "old_employee_class_name",
				"new_employee_class_name", "old_employee_status_name", "new_employee_status_name", "movement_type", "status", "applied_at", "letter_number", "is_deleted"}},
			{"HR", "trx_employee_probation_result", []string{"businessunit_id", "employee_nik", "employee_name", "attendance_recorded_days", "attendance_present_days", "total_sp",
				"type", "effective_date", "status", "applied_at", "letter_number", "is_deleted"}},
			{"HR", "trx_employee_trainee_result", []string{"businessunit_id", "employee_nik", "employee_name", "type", "effective_date", "attendance_percentage", "final_score",
				"status", "applied_at", "letter_number", "is_deleted"}},
		},
		sql: `SELECT 'KONTRAK' AS jenis, employee_nik AS nik, employee_name AS nama, to_char(effective_date, 'YYYY-MM-DD') AS tgl_efektif, type AS tipe,
       CASE WHEN extension_months IS NOT NULL OR new_contract_start_date IS NOT NULL OR new_contract_end_date IS NOT NULL THEN
         concat(COALESCE(extension_months, 0), ' bln ', COALESCE(to_char(new_contract_start_date, 'YYYY-MM-DD'), '-'), ' s/d ', COALESCE(to_char(new_contract_end_date, 'YYYY-MM-DD'), '-')) END AS rincian,
       status, ` + ynSQL("applied_at IS NOT NULL") + ` AS berlaku, letter_number AS no_surat
FROM ` + hr + `trx_employee_contract_change WHERE is_deleted = false AND businessunit_id = $1::bigint AND effective_date >= $2::date AND effective_date < $3::date
UNION ALL
SELECT 'STATUS_GAJI', employee_nik, employee_name, to_char(effective_date, 'YYYY-MM-DD'), movement_type,
       concat(COALESCE(old_employee_status_name, '-'), ' > ', COALESCE(new_employee_status_name, '-'), ' / ', COALESCE(old_employee_class_name, '-'), ' > ', COALESCE(new_employee_class_name, '-')),
       status, ` + ynSQL("applied_at IS NOT NULL") + `, letter_number
FROM ` + hr + `trx_employee_salary_status_change WHERE is_deleted = false AND businessunit_id = $1::bigint AND effective_date >= $2::date AND effective_date < $3::date
UNION ALL
SELECT 'PROBATION', employee_nik, employee_name, to_char(effective_date, 'YYYY-MM-DD'), type,
       concat('hadir ', COALESCE(attendance_present_days, 0), '/', COALESCE(attendance_recorded_days, 0), ' SP ', COALESCE(total_sp, 0)),
       status, ` + ynSQL("applied_at IS NOT NULL") + `, letter_number
FROM ` + hr + `trx_employee_probation_result WHERE is_deleted = false AND businessunit_id = $1::bigint AND effective_date >= $2::date AND effective_date < $3::date
UNION ALL
SELECT 'TRAINEE', employee_nik, employee_name, to_char(effective_date, 'YYYY-MM-DD'), type,
       concat('skor ', COALESCE(to_char(final_score, 'FM999999990.00'), '-'), ' hadir ', COALESCE(to_char(attendance_percentage, 'FM999999990.00'), '-'), '%'),
       status, ` + ynSQL("applied_at IS NOT NULL") + `, letter_number
FROM ` + hr + `trx_employee_trainee_result WHERE is_deleted = false AND businessunit_id = $1::bigint AND effective_date >= $2::date AND effective_date < $3::date`,
		args: buArgs,
		cols: []Column{ct("jenis", "Jenis"), ct("karyawan", "Karyawan"), cd("tgl_efektif", "Efektif"), ct("nik", "NIK"), ct("nama", "Nama"), ct("tipe", "Tipe"), ct("rincian", "Rincian"),
			ct("status", "Status"), ct("berlaku", "Berlaku"), ct("no_surat", "No. Surat"), ci("perubahan", "Perubahan"), ci("sudah_berlaku", "Sudah Berlaku")},
		prep: func(_ *route.Unit, r Row) {
			r["karyawan"] = person(r["nik"], r["nama"])
			r["perubahan"] = int64(1)
			r["sudah_berlaku"] = int64(0)
			if r["berlaku"] == "Y" {
				r["sudah_berlaku"] = int64(1)
			}
		},
		drill: []string{"jenis", "karyawan", "tgl_efektif"}, group: "jenis", label: "jenis", order: []string{"jenis", "karyawan", "tgl_efektif"},
		notes: []string{"Perubahan yang efektif pada periode. Berlaku = sudah diterapkan ke data karyawan. Gaji pokok tidak ditampilkan."},
		empty: "Belum ada perubahan kontrak atau status pada periode ini.",
	}
}

// Disiplin: warning letters effective in the period and blacklist entries created in it.
func Disiplin() List {
	return List{
		id: "disiplin", name: "Disiplin (SP & Blacklist)", module: "HR", maxDays: 366, scope: "nik",
		desc: "Surat peringatan dan blacklist per karyawan: tipe, pelanggaran, tanggal, berlaku sampai, masih aktif, potongan dan status. Kronologi tidak dibaca.",
		needs: []Need{
			{"HR", "trx_employee_warning", []string{"businessunit_id", "document_no", "employee_nik", "employee_name", "warning_type_code", "violation_type_name", "effective_date",
				"valid_until", "deduction_amount", "status", "is_deleted"}},
			{"HR", "trx_employee_blacklist", []string{"businessunit_id", "employee_nik", "employee_name", "blacklist_source", "blacklist_reason", "termination_reason_name",
				"whitelisted_at", "status", "created_at", "is_deleted"}},
		},
		sql: `SELECT 'SP' AS jenis, document_no AS dokumen, employee_nik AS nik, employee_name AS nama, warning_type_code AS tipe, violation_type_name AS pelanggaran,
       to_char(effective_date, 'YYYY-MM-DD') AS tgl, to_char(valid_until, 'YYYY-MM-DD') AS berlaku_sampai,
       CASE WHEN valid_until >= $3::date - 1 THEN 'Y' ELSE 'N' END AS aktif, COALESCE(deduction_amount, 0)::float8 AS potongan, status
FROM ` + hr + `trx_employee_warning WHERE is_deleted = false AND businessunit_id = $1::bigint AND effective_date >= $2::date AND effective_date < $3::date
UNION ALL
SELECT 'BLACKLIST', NULL, employee_nik, employee_name, blacklist_source, COALESCE(NULLIF(blacklist_reason, ''), termination_reason_name),
       to_char(created_at, 'YYYY-MM-DD'), to_char(whitelisted_at, 'YYYY-MM-DD'), CASE WHEN whitelisted_at IS NULL THEN 'Y' ELSE 'N' END, 0, status
FROM ` + hr + `trx_employee_blacklist WHERE is_deleted = false AND businessunit_id = $1::bigint AND created_at >= $2::date AND created_at < $3::date`,
		args: buArgs,
		cols: []Column{ct("jenis", "Jenis"), ct("karyawan", "Karyawan"), cd("tgl", "Tanggal"), ct("dokumen", "Dokumen"), ct("nik", "NIK"), ct("nama", "Nama"), ct("tipe", "Tipe"),
			ct("pelanggaran", "Pelanggaran"), cd("berlaku_sampai", "Berlaku Sampai"), ct("aktif", "Aktif"), ci("kasus", "Kasus"), ci("kasus_aktif", "Aktif"),
			cn("potongan", "Potongan", "Rp"), ct("status", "Status")},
		prep: func(_ *route.Unit, r Row) {
			r["karyawan"] = person(r["nik"], r["nama"])
			r["kasus"], r["kasus_aktif"] = int64(1), int64(0)
			if r["aktif"] == "Y" {
				r["kasus_aktif"] = int64(1)
			}
		},
		drill: []string{"jenis", "karyawan", "tgl"}, group: "jenis", label: "jenis", order: []string{"jenis", "karyawan", "tgl"},
		notes: []string{"SP yang efektif pada periode (aktif = berlaku sampai ≥ akhir periode) dan blacklist yang dibuat pada periode (aktif = belum di-whitelist; berlaku sampai = tanggal whitelist)."},
		empty: "Belum ada SP atau blacklist pada periode ini.",
	}
}

// Perilaku: behaviour assessments whose period (MM-YYYY) starts in the report period.
func Perilaku() List {
	return List{
		id: "perilaku", name: "Penilaian Perilaku", module: "HR", maxDays: 366, scope: "nik",
		desc: "Penilaian perilaku karyawan per periode: skor, rekomendasi, SP tertinggi, status, waktu diajukan dan jumlah indikator.",
		needs: []Need{
			{"HR", "tr_behavior_assessment_header", []string{"id", "businessunit_id", "nik", "employee_name", "assessment_period", "total_score", "recommendation_name",
				"highest_warning", "status", "submitted_at", "is_deleted"}},
			{"HR", "tr_behavior_assessment_detail", []string{"header_id", "is_deleted"}},
		},
		sql: `SELECT h.nik, h.employee_name AS nama, h.assessment_period AS periode, split_part(h.assessment_period, '-', 2) AS tahun, COALESCE(h.total_score, 0)::float8 AS skor,
       h.recommendation_name AS rekomendasi, h.highest_warning AS sp_tertinggi, h.status, ` + tsSQL("h.submitted_at") + ` AS diajukan,
       (SELECT count(*) FROM ` + hr + `tr_behavior_assessment_detail d WHERE d.header_id = h.id AND d.is_deleted = false) AS indikator, int8(1) AS penilaian
FROM ` + hr + `tr_behavior_assessment_header h
WHERE h.is_deleted = false AND h.businessunit_id = $1::bigint AND h.assessment_period ~ '^[0-9]{2}-[0-9]{4}$'
  AND to_date('01-' || h.assessment_period, 'DD-MM-YYYY') >= $2::date AND to_date('01-' || h.assessment_period, 'DD-MM-YYYY') < $3::date`,
		args: buArgs,
		cols: []Column{ct("rekomendasi", "Rekomendasi"), ct("karyawan", "Karyawan"), ct("periode", "Periode"), ct("nik", "NIK"), ct("nama", "Nama"), ct("tahun", "Tahun"),
			ci("penilaian", "Penilaian"), cv("skor", "Skor", ""), ct("sp_tertinggi", "SP Tertinggi"), ct("status", "Status"), ct("diajukan", "Diajukan"), ci("indikator", "Indikator")},
		prep: setPerson("nik", "nama", "karyawan"),
		extra: func(_ *route.Unit, rows []Row) []string {
			if len(rows) == 0 {
				return nil
			}
			s := 0.0
			for _, r := range rows {
				s += asFloat(r["skor"])
			}
			return []string{"Rata-rata skor " + strconv.FormatFloat(Round(s/float64(len(rows)), 2), 'f', 2, 64) + " dari " + strconv.Itoa(len(rows)) + " penilaian."}
		},
		drill: []string{"rekomendasi", "karyawan"}, group: "rekomendasi", label: "rekomendasi", order: []string{"rekomendasi", "karyawan", "periode"},
		notes: []string{"Periode penilaian (MM-YYYY) yang bulannya ada di periode laporan."},
		empty: "Belum ada penilaian perilaku pada periode ini.",
	}
}

// Sakit: sick notes created in the period, with recovery. No medical data is read.
func Sakit() List {
	return List{
		id: "sakit", name: "Sakit & Pemulihan", module: "HR", maxDays: 366, scope: "emp",
		desc: "Surat sakit per karyawan: kode absen, nomor surat, hari istirahat, perlu istirahat, tanggal kontrol, status, sembuh dan tanggal kembali kerja. Data medis tidak dibaca.",
		needs: []Need{
			{"HR", "trx_employee_sick", []string{"id", "businessunit_id", "employee_workinfo_id", "employee_nik", "employee_name", "employee_position_name", "attendance_code",
				"sick_note_number", "total_rest_day", "is_need_rest", "follow_up_date", "status", "created_at", "is_deleted"}},
			{"HR", "trx_employee_sick_recovery", []string{"employee_sick_id", "return_to_work_date", "created_at", "is_deleted"}},
		},
		sql: `SELECT s.employee_workinfo_id AS _emp, to_char(s.created_at, 'YYYY-MM-DD') AS tgl, s.employee_nik AS nik, s.employee_name AS nama, s.employee_position_name AS jabatan,
       s.attendance_code AS kode_absen, s.sick_note_number AS no_surat, COALESCE(s.total_rest_day, 0)::float8 AS hari_istirahat, ` + ynSQL("s.is_need_rest") + ` AS perlu_istirahat,
       to_char(s.follow_up_date, 'YYYY-MM-DD') AS tgl_kontrol, s.status, CASE WHEN r.sick IS NULL THEN 'N' ELSE 'Y' END AS sembuh,
       to_char(r.back, 'YYYY-MM-DD') AS tgl_kembali_kerja, int8(1) AS kasus, (r.sick IS NOT NULL)::int::bigint AS kasus_sembuh
FROM ` + hr + `trx_employee_sick s
LEFT JOIN LATERAL (SELECT x.employee_sick_id AS sick, x.return_to_work_date AS back FROM ` + hr + `trx_employee_sick_recovery x
  WHERE x.employee_sick_id = s.id AND x.is_deleted = false ORDER BY x.created_at DESC NULLS LAST LIMIT 1) r ON true
WHERE s.is_deleted = false AND s.businessunit_id = $1::bigint AND s.created_at >= $2::date AND s.created_at < $3::date`,
		args: buArgs,
		cols: []Column{ct("karyawan", "Karyawan"), cd("tgl", "Tanggal"), ct("nik", "NIK"), ct("nama", "Nama"), ct("jabatan", "Jabatan"), ct("kode_absen", "Kode Absen"),
			ct("no_surat", "No. Surat"), ci("kasus", "Kasus"), cn("hari_istirahat", "Hari Istirahat", "hari"), ct("perlu_istirahat", "Perlu Istirahat"), cd("tgl_kontrol", "Kontrol"),
			ct("status", "Status"), ct("sembuh", "Sembuh"), ci("kasus_sembuh", "Sembuh"), cd("tgl_kembali_kerja", "Kembali Kerja")},
		prep:  setPerson("nik", "nama", "karyawan"),
		drill: []string{"karyawan", "tgl"}, order: []string{"karyawan", "tgl", "no_surat"},
		notes: []string{"Surat sakit yang dibuat pada periode. Sembuh = ada surat pemulihan. Gejala, diagnosa, suhu, tensi dan hasil medis tidak dibaca."},
		empty: "Belum ada surat sakit pada periode ini.",
	}
}

// Pinjaman: employee and cooperative loans as of the end of the period.
func Pinjaman() List {
	return List{
		id: "pinjaman", name: "Pinjaman Karyawan & Koperasi", module: "HR", maxDays: 366, scope: "emp",
		desc: "Posisi pinjaman per akhir periode: pinjaman karyawan (jumlah, tenor, cicilan, dibayar, sisa) dan pinjaman koperasi (jumlah, sisa).",
		needs: []Need{
			{"HR", "trx_employee_loan", []string{"id", "businessunit_id", "employee_workinfo_id", "employee_nik", "employee_name", "loan_no", "loan_type_name", "loan_date",
				"loan_amount", "tenor", "monthly_installment", "total_outstanding", "status", "is_deleted"}},
			{"HR", "trx_employee_loan_detail", []string{"employee_loan_id", "payment_date", "paid_amount", "is_deleted"}},
			{"HR", "tr_loan_header", []string{"id", "employee_id", "loan_no", "businessunit_id", "status", "is_deleted"}},
			{"HR", "tr_loan_detail", []string{"loan_header_id", "type", "total_pinjaman", "tenor", "effective_date", "monthly_installment", "outstanding_amount", "status", "is_deleted"}},
		},
		sql: `SELECT 'KARYAWAN' AS sumber, l.employee_workinfo_id AS _emp, NULL::text AS _pk, l.loan_no AS no_pinjaman, l.employee_nik AS nik, l.employee_name AS nama,
       l.loan_type_name AS jenis, to_char(l.loan_date, 'YYYY-MM-DD') AS tgl, COALESCE(l.loan_amount, 0)::float8 AS jumlah, COALESCE(l.tenor, 0)::bigint AS tenor,
       COALESCE(l.monthly_installment, 0)::float8 AS cicilan, COALESCE(p.paid, 0)::float8 AS dibayar, (COALESCE(l.loan_amount, 0) - COALESCE(p.paid, 0))::float8 AS sisa,
       l.total_outstanding::float8 AS outstanding_tersimpan, l.status
FROM ` + hr + `trx_employee_loan l
LEFT JOIN LATERAL (SELECT sum(d.paid_amount) AS paid FROM ` + hr + `trx_employee_loan_detail d
  WHERE d.employee_loan_id = l.id AND d.is_deleted = false AND d.payment_date < $3::date) p ON true
WHERE l.is_deleted = false AND l.businessunit_id = $1::bigint AND l.loan_date < $3::date AND $2::date IS NOT NULL
UNION ALL
SELECT 'KOPERASI', NULL, h.employee_id::text, h.loan_no, NULL, NULL, d.type, to_char(d.effective_date, 'YYYY-MM-DD'), COALESCE(d.total_pinjaman, 0)::float8,
       COALESCE(d.tenor, 0)::bigint, COALESCE(d.monthly_installment, 0)::float8, (COALESCE(d.total_pinjaman, 0) - COALESCE(d.outstanding_amount, 0))::float8,
       COALESCE(d.outstanding_amount, 0)::float8, d.outstanding_amount::float8, COALESCE(h.status, d.status)
FROM ` + hr + `tr_loan_header h
JOIN ` + hr + `tr_loan_detail d ON d.loan_header_id = h.id AND d.is_deleted = false AND d.effective_date < $3::date
WHERE h.is_deleted = false AND h.businessunit_id = $1::bigint`,
		args: buArgs,
		cols: []Column{ct("sumber", "Sumber"), ct("karyawan", "Karyawan"), ct("no_pinjaman", "No. Pinjaman"), ct("nik", "NIK"), ct("nama", "Nama"), ct("jenis", "Jenis"),
			cd("tgl", "Tanggal"), ci("pinjaman", "Pinjaman"), cn("jumlah", "Jumlah", "Rp"), {ID: "tenor", Label: "Tenor", Type: "int"}, cn("cicilan", "Cicilan", "Rp"),
			cn("dibayar", "Dibayar", "Rp"), cn("sisa", "Sisa", "Rp"), cn("outstanding_tersimpan", "Outstanding Tersimpan", "Rp"), ct("status", "Status")},
		enrich: func(ctx context.Context, tx pgx.Tx, u *route.Unit, p Params, rows []Row) ([]string, error) {
			// Cooperative loans name the worker by ms_employee_personal id.
			var koperasi []Row
			for _, r := range rows {
				if r["sumber"] == "KOPERASI" {
					koperasi = append(koperasi, r)
				}
			}
			notes, err := personalFill([][2]string{{"_pk", "k"}})(ctx, tx, u, p, koperasi)
			for _, r := range koperasi {
				r["nik"], r["nama"] = r["nik_k"], r["nama_k"]
			}
			return notes, err
		},
		prep: func(_ *route.Unit, r Row) {
			r["karyawan"] = person(r["nik"], r["nama"])
			r["pinjaman"] = int64(1)
		},
		drill: []string{"sumber", "karyawan", "no_pinjaman"}, group: "sumber", label: "sumber", order: []string{"sumber", "karyawan", "tgl", "no_pinjaman"},
		notes: []string{"Posisi per akhir periode. Karyawan: dibayar = cicilan yang dibayar sebelum akhir periode, sisa = jumlah − dibayar. Koperasi: sisa = outstanding tersimpan. Pinjaman koperasi tidak ikut bila laporan dibatasi per afdeling."},
		empty: "Belum ada pinjaman pada periode ini.",
	}
}
