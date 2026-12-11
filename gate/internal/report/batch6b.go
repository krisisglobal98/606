package report

import (
	"context"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"dod/gate/internal/route"
)

// Batch 6b (definitions from DOPIMS, 11 Dec 2026; owner approved batch 6 in this session): control reports. Approval,
// user access and the activity log read the organization master; device sync reads the master and the PT database.
// No IP address, token, session, device serial number or password is read.

const module6b = "Kontrol"

// tsSQL: a timestamp as 'YYYY-MM-DD HH24:MI:SS' (session time zone for timestamptz).
func tsSQL(x string) string { return `to_char(` + x + `, 'YYYY-MM-DD HH24:MI:SS')` }

func ynSQL(x string) string { return `CASE WHEN ` + x + ` IS TRUE THEN 'Y' ELSE 'N' END` }

func buEndArgs(u *route.Unit, p Params) []any {
	return []any{u.ID, p.ToExclusive().Format("2006-01-02")}
}

func buTextArgs(u *route.Unit, p Params) []any {
	return []any{strconv.FormatInt(u.ID, 10), p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02")}
}

// umurKelompok: age bucket of an outstanding document.
func umurKelompok(d int64) string {
	switch {
	case d <= 7:
		return "≤ 7 hari"
	case d <= 30:
		return "8–30 hari"
	}
	return "> 30 hari"
}

// Approval: outstanding (not final) workflow approvals of the BU created before the end of the period.
func Approval() List {
	return List{
		id: "approval", name: "Outstanding Approval", module: module6b, maxDays: 366, scope: "bu", db: "master",
		desc: "Dokumen yang masih menunggu persetujuan: menu, workflow, jenis, status, step, tanggal diajukan, umur, approver saat ini dan aksi terakhir.",
		masterNeeds: []Need{
			{"public", "ms_workflowapproval_header", []string{"id", "workflow_id", "workflowmanagement_id", "transaction_id", "current_step_order", "status", "is_final",
				"is_deleted", "created_at", "menu_id", "submission_type"}},
			{"public", "ms_workflowmanagement_header", []string{"id", "businessunit_id"}},
			{"public", "ms_workflow_header", []string{"id", "name"}},
			{"public", "ms_menu", []string{"id", "name"}},
			{"public", "ms_workflowapproval_current_approver", []string{"workflow_approval_header_id", "user_id", "is_deleted"}},
			{"public", "ms_workflowapproval_detail", []string{"id", "workflowapprovalheader_id", "action", "action_at"}},
			{"public", "ms_user_header", []string{"id", "username"}},
		},
		sql: `SELECT h.id::text AS approval_id, h.transaction_id::text AS transaction_id, m.name AS menu, w.name AS workflow, h.submission_type AS jenis, h.status,
       h.current_step_order::bigint AS step, to_char(h.created_at::date, 'YYYY-MM-DD') AS tgl_diajukan, ($2::date - h.created_at::date)::bigint AS umur_hari,
       (SELECT string_agg(uh.username, ' ' ORDER BY uh.username) FROM ms_workflowapproval_current_approver ca JOIN ms_user_header uh ON uh.id = ca.user_id
         WHERE ca.workflow_approval_header_id = h.id AND ca.is_deleted = false) AS approver_saat_ini,
       la.action AS aksi_terakhir, ` + tsSQL("la.action_at") + ` AS waktu_aksi_terakhir, int8(1) AS dokumen
FROM ms_workflowapproval_header h
JOIN ms_workflowmanagement_header wm ON wm.id = h.workflowmanagement_id AND wm.businessunit_id = $1::bigint
LEFT JOIN ms_menu m ON m.id = h.menu_id
LEFT JOIN ms_workflow_header w ON w.id = h.workflow_id
LEFT JOIN LATERAL (SELECT d.action, d.action_at FROM ms_workflowapproval_detail d WHERE d.workflowapprovalheader_id = h.id
  ORDER BY d.action_at DESC NULLS LAST, d.id DESC LIMIT 1) la ON true
WHERE h.is_final = false AND h.is_deleted = false AND h.created_at < $2::date`,
		args: buEndArgs,
		cols: []Column{ct("kelompok_umur", "Umur"), ct("menu", "Menu"), ct("approval_id", "ID Approval"), ct("transaction_id", "ID Transaksi"), ct("workflow", "Workflow"),
			ct("jenis", "Jenis"), ct("status", "Status"), {ID: "step", Label: "Step", Type: "int"}, cd("tgl_diajukan", "Diajukan"), ci("dokumen", "Dokumen"),
			{ID: "umur_hari", Label: "Umur (hari)", Type: "int"}, ct("approver_saat_ini", "Approver Saat Ini"), ct("aksi_terakhir", "Aksi Terakhir"), ct("waktu_aksi_terakhir", "Waktu Aksi Terakhir")},
		prep: func(_ *route.Unit, r Row) {
			d, _ := r["umur_hari"].(int64)
			r["kelompok_umur"] = umurKelompok(d)
		},
		drill: []string{"kelompok_umur", "menu", "approval_id"}, group: "kelompok_umur", label: "kelompok_umur", order: []string{"kelompok_umur", "menu", "tgl_diajukan", "approval_id"},
		extra: func(_ *route.Unit, rows []Row) []string {
			if len(rows) == 0 {
				return nil
			}
			var sum float64
			for _, r := range rows {
				sum += asFloat(r["umur_hari"])
			}
			return []string{"Rata-rata umur " + strconv.FormatFloat(Round(sum/float64(len(rows)), 2), 'f', 2, 64) + " hari dari " + strconv.Itoa(len(rows)) + " dokumen."}
		},
		notes: []string{"Dokumen approval yang belum final dan diajukan sebelum akhir periode (posisi per akhir periode). Umur = hari dari tanggal diajukan sampai akhir periode. Approver saat ini = username dari daftar approver aktif."},
		empty: "Tidak ada approval yang tertunda.",
	}
}

// Backdate: input lateness and corrections per module × creating user × transaction month.
func Backdate() List {
	return List{
		id: "backdate", name: "Backdate & Koreksi Input", module: module6b, maxDays: 366, scope: "sql",
		desc: "Keterlambatan input per modul, pembuat dan bulan transaksi: jumlah transaksi, backdate (1–3, 4–7, > 7 hari), maksimum hari dan koreksi.",
		needs: []Need{
			{"FieldOperation", "trx_harvest", []string{"businessunitdivision_id", "transdate", "created_at", "created_by", "updated_at", "is_deleted"}},
			{"HR", "trx_attendance", []string{"businessunitdivision_id", "date", "created_at", "created_by", "updated_at", "is_deleted"}},
			{"FieldOperation", "trx_blockactivity", []string{"businessunitdivision_id", "transdate", "created_at", "created_by", "updated_at", "is_deleted"}},
			{"TractionWorkshop", "tr_tractionvehicleactivity", []string{"businessunit_id", "activity_date", "created_at", "created_by", "updated_at", "is_deleted"}},
		},
		sql: `WITH ev AS (
  SELECT 'PANEN' AS modul, created_by, transdate::date AS tgl, created_at, updated_at FROM "FieldOperation".trx_harvest
  WHERE is_deleted = false AND businessunitdivision_id = ANY($1::bigint[]) AND transdate >= $2::date AND transdate < $3::date
  UNION ALL
  SELECT 'ABSENSI', created_by, date, created_at, updated_at FROM "HR".trx_attendance
  WHERE is_deleted = false AND businessunitdivision_id = ANY($1::bigint[]) AND date >= $2::date AND date < $3::date
  UNION ALL
  SELECT 'AKTIVITAS_BLOK', created_by, transdate, created_at, updated_at FROM "FieldOperation".trx_blockactivity
  WHERE is_deleted = false AND businessunitdivision_id = ANY($1::bigint[]) AND transdate >= $2::date AND transdate < $3::date
  UNION ALL
  SELECT 'TRAKSI', created_by, activity_date, created_at, updated_at FROM "TractionWorkshop".tr_tractionvehicleactivity
  WHERE $5::boolean AND is_deleted = false AND businessunit_id = $4::bigint AND activity_date >= $2::date AND activity_date < $3::date
)
SELECT modul, COALESCE(created_by, 0) AS _user, to_char(tgl, 'YYYY-MM') AS bulan, count(*) AS transaksi,
       count(*) FILTER (WHERE created_at::date - tgl >= 1) AS backdate,
       count(*) FILTER (WHERE created_at::date - tgl BETWEEN 1 AND 3) AS backdate_1_3_hari,
       count(*) FILTER (WHERE created_at::date - tgl BETWEEN 4 AND 7) AS backdate_4_7_hari,
       count(*) FILTER (WHERE created_at::date - tgl > 7) AS backdate_lebih_7_hari,
       GREATEST(COALESCE(max(created_at::date - tgl), 0), 0)::bigint AS maks_hari,
       count(*) FILTER (WHERE updated_at::date > created_at::date) AS koreksi
FROM ev GROUP BY 1, 2, 3`,
		args: func(u *route.Unit, p Params) []any {
			whole := p.Division == 0 && len(p.Only) == 0
			return []any{p.DivisionIDs(u), p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02"), u.ID, whole}
		},
		cols: []Column{ct("modul", "Modul"), ct("user", "Pembuat"), ct("bulan", "Bulan"), ci("transaksi", "Transaksi"), ci("backdate", "Backdate"),
			cr("pct_backdate", "Backdate", "%", "backdate", "transaksi", 100), ci("backdate_1_3_hari", "1–3 Hari"), ci("backdate_4_7_hari", "4–7 Hari"),
			ci("backdate_lebih_7_hari", "> 7 Hari"), {ID: "maks_hari", Label: "Maks Hari", Type: "int"}, ci("koreksi", "Koreksi"),
			cr("pct_koreksi", "Koreksi", "%", "koreksi", "transaksi", 100)},
		prep: func(_ *route.Unit, r Row) {
			r["pct_backdate"] = ratio(asFloat(r["backdate"])*100, asFloat(r["transaksi"]))
			r["pct_koreksi"] = ratio(asFloat(r["koreksi"])*100, asFloat(r["transaksi"]))
		},
		enrich: func(ctx context.Context, _ pgx.Tx, u *route.Unit, _ Params, rows []Row) ([]string, error) {
			seen := map[int64]bool{}
			var ids []int64
			for _, r := range rows {
				if id, _ := r["_user"].(int64); id != 0 && !seen[id] {
					seen[id] = true
					ids = append(ids, id)
				}
			}
			names, err := usernames(ctx, u, ids)
			var notes []string
			if err != nil { // the report still works: users shown by id
				notes = append(notes, "Nama pengguna belum bisa dibaca dari master DOPIMS; pembuat ditampilkan sebagai id.")
			}
			for _, r := range rows {
				id, _ := r["_user"].(int64)
				switch n := strings.TrimSpace(names[id]); {
				case id == 0:
					r["user"] = "-"
				case n != "":
					r["user"] = n
				default:
					r["user"] = strconv.FormatInt(id, 10)
				}
			}
			return notes, nil
		},
		drill: []string{"modul", "user", "bulan"}, group: "modul", label: "modul", order: []string{"modul", "user", "bulan"},
		notes: []string{"Backdate = transaksi yang dibuat ≥ 1 hari setelah tanggal transaksinya; koreksi = diubah pada hari lain setelah dibuat. Pembuat = username DOPIMS (id bila tidak ditemukan). Traksi tingkat BU: tidak ikut bila laporan dibatasi per afdeling."},
		empty: "Belum ada transaksi pada periode ini.",
	}
}

// MobileSync: the BU's mobile devices with their last download / upload and the SQLite uploads of the period.
func MobileSync() List {
	return List{
		id: "mobilesync", name: "Sinkronisasi Perangkat Mobile", module: module6b, maxDays: 366, scope: "bu", db: "master",
		desc: "Perangkat mobile BU: versi APK, unduh dan unggah terakhir, hari sejak unggah, status sinkron dan jumlah unggahan SQLite pada periode.",
		masterNeeds: []Need{
			{"public", "ms_device", []string{"id", "businessunit_id", "asset_number", "device_brand", "device_model", "device_code", "apk_version", "last_download",
				"last_upload", "is_deleted"}},
		},
		needs: []Need{{"FieldOperation", "trx_sqlite_upload", []string{"businessunit_id", "device_id", "created_at"}}},
		sql: `SELECT d.id AS _dev, d.id::text AS device_id, d.device_code, d.asset_number, btrim(concat_ws(' ', btrim(d.device_brand), btrim(d.device_model))) AS merek_model,
       COALESCE(NULLIF(btrim(d.apk_version), ''), '-') AS apk_version, ` + tsSQL("d.last_download") + ` AS last_download, ` + tsSQL("d.last_upload") + ` AS last_upload,
       ($2::date - d.last_upload::date)::bigint AS hari_sejak_upload,
       CASE WHEN d.last_upload IS NULL THEN 'BELUM_PERNAH' WHEN $2::date - d.last_upload::date > 7 THEN 'LEBIH_7_HARI' ELSE 'OK' END AS status_sinkron, int8(1) AS perangkat
FROM ms_device d WHERE d.businessunit_id = $1::bigint AND d.is_deleted = false`,
		args: buEndArgs,
		cols: []Column{ct("status_sinkron", "Status Sinkron"), ct("device_code", "Kode"), ct("device_id", "ID Perangkat"), ct("asset_number", "No. Aset"),
			ct("merek_model", "Merek / Model"), ct("apk_version", "Versi APK"), ct("last_download", "Unduh Terakhir"), ct("last_upload", "Unggah Terakhir"),
			ci("perangkat", "Perangkat"), {ID: "hari_sejak_upload", Label: "Sejak Unggah (hari)", Type: "int"}, ci("upload_sqlite", "Unggah SQLite")},
		enrich: func(ctx context.Context, tx pgx.Tx, u *route.Unit, p Params, rows []Row) ([]string, error) {
			counts := map[int64]int64{}
			q, err := tx.Query(ctx, `SELECT COALESCE(device_id, 0), count(*) FROM "FieldOperation".trx_sqlite_upload
WHERE businessunit_id = $1::bigint AND created_at >= $2::date AND created_at < $3::date GROUP BY 1`, buArgs(u, p)...)
			if err != nil {
				return nil, err
			}
			for q.Next() {
				var id, n int64
				if err := q.Scan(&id, &n); err != nil {
					q.Close()
					return nil, err
				}
				counts[id] = n
			}
			q.Close()
			if err := q.Err(); err != nil {
				return nil, err
			}
			for _, r := range rows {
				id, _ := r["_dev"].(int64)
				r["upload_sqlite"] = counts[id]
			}
			// The published APK versions, for information (their format differs from the devices': not compared).
			var vers []string
			var list string
			if err := u.Master(ctx, func(mtx pgx.Tx) error {
				return mtx.QueryRow(ctx, `SELECT COALESCE(string_agg(btrim(version), ', ' ORDER BY publish_at DESC NULLS LAST, id DESC), '') FROM ms_apk_version
WHERE is_deleted = false`).Scan(&list)
			}); err == nil && list != "" {
				vers = append(vers, "Versi APK terbit di DOPIMS (terbaru dulu): "+list+". Format versi di perangkat berbeda, jadi tidak dibandingkan otomatis.")
			}
			return vers, nil
		},
		drill: []string{"status_sinkron", "device_code"}, group: "status_sinkron", label: "status_sinkron", order: []string{"status_sinkron", "device_code", "device_id"},
		notes: []string{"Status per akhir periode: BELUM_PERNAH = belum pernah unggah, LEBIH_7_HARI = unggah terakhir > 7 hari sebelum akhir periode, selain itu OK. Unggah SQLite = jumlah unggahan pada periode."},
		empty: "BU ini belum punya perangkat mobile terdaftar.",
	}
}

// Closing: period closing status of payroll, cost posting, non-operational OU, THR and yearly bonus.
func Closing() List {
	return List{
		id: "closing", name: "Status Closing Periode", module: module6b, maxDays: 366, scope: "bu",
		desc: "Status proses akhir periode per bulan: payroll, posting biaya, non operasional, THR dan bonus tahunan: status, waktu proses, submit, posting, batal dan error.",
		needs: []Need{
			{"HR", "trx_payroll_process_period", []string{"businessunit_id", "year", "month", "status", "posted_at", "cancelled_at", "last_processed_at", "is_config_outdated",
				"cancel_pending", "submitted_at", "is_deleted"}},
			{"HR", "trx_payroll_process_history", []string{"businessunit_id", "year", "month", "error_detail"}},
			{"Keuangan", "posting_load_batch", []string{"id", "businessunit_id", "period_ym", "process_type", "status", "started_at", "finished_at", "error_message"}},
			{"Keuangan", "tr_nonops_ou_period", []string{"businessunit_id", "period_date", "period_status", "posted_at", "is_deleted"}},
			{"HR", "trx_payroll_thr_closing", []string{"businessunit_id", "holiday_name", "period", "status", "calculated_at", "submitted_at", "completed_at",
				"cancel_requested_at", "cancel_pending", "error_employee", "is_deleted"}},
			{"HR", "trx_payroll_yearly_closing", []string{"businessunit_id", "payroll_component_code", "year", "month", "closing_status", "calculated_at", "submitted_at",
				"completed_at", "needs_recalc", "error_employee", "is_deleted"}},
		},
		sql: `SELECT 'PAYROLL' AS proses, (p.year * 100 + p.month)::text AS periode,
       CASE WHEN p.cancelled_at IS NOT NULL THEN 'DIBATALKAN' WHEN p.posted_at IS NOT NULL THEN 'POSTED' ELSE p.status END AS status,
       ` + tsSQL("p.last_processed_at") + ` AS terakhir_proses, ` + tsSQL("p.submitted_at") + ` AS disubmit, ` + tsSQL("p.posted_at") + ` AS diposting_selesai,
       ` + tsSQL("p.cancelled_at") + ` AS dibatalkan, ` + ynSQL("p.cancel_pending") + ` AS batal_pending, ` + ynSQL("p.is_config_outdated") + ` AS perlu_hitung_ulang,
       (SELECT count(*) FROM "HR".trx_payroll_process_history x WHERE x.businessunit_id = p.businessunit_id AND x.year = p.year AND x.month = p.month
          AND COALESCE(btrim(x.error_detail), '') <> '') AS error
FROM "HR".trx_payroll_process_period p
WHERE p.businessunit_id = $1::bigint AND p.is_deleted = false AND p.year * 100 + p.month BETWEEN $2 AND $3
UNION ALL
SELECT * FROM (
  SELECT DISTINCT ON (b.period_ym) 'POSTING_BIAYA', btrim(b.period_ym), concat_ws(':', b.process_type, b.status), ` + tsSQL("b.finished_at") + `, NULL::text,
         CASE WHEN b.status = 'SUCCESS' THEN ` + tsSQL("b.finished_at") + ` END, NULL::text, 'N', 'N', CASE WHEN COALESCE(btrim(b.error_message), '') <> '' THEN 1 ELSE 0 END::bigint
  FROM "Keuangan".posting_load_batch b
  WHERE b.businessunit_id = $1::bigint AND b.period_ym ~ '^[0-9]{6}$' AND b.period_ym::int BETWEEN $2 AND $3
  ORDER BY b.period_ym, b.started_at DESC NULLS LAST, b.id DESC
) pb
UNION ALL
SELECT 'NONOPS', to_char(n.period_date, 'YYYYMM'), n.period_status, NULL, NULL, ` + tsSQL("n.posted_at") + `, NULL, 'N', 'N', 0
FROM "Keuangan".tr_nonops_ou_period n
WHERE n.businessunit_id = $1::bigint AND n.is_deleted = false AND to_char(n.period_date, 'YYYYMM')::int BETWEEN $2 AND $3
UNION ALL
SELECT concat_ws(' ', 'THR', btrim(t.holiday_name)), to_char(t.period, 'YYYYMM'), t.status, ` + tsSQL("t.calculated_at") + `, ` + tsSQL("t.submitted_at") + `,
       ` + tsSQL("t.completed_at") + `, ` + tsSQL("t.cancel_requested_at") + `, ` + ynSQL("t.cancel_pending") + `, 'N', COALESCE(t.error_employee, 0)
FROM "HR".trx_payroll_thr_closing t
WHERE t.businessunit_id = $1::bigint AND t.is_deleted = false AND to_char(t.period, 'YYYYMM')::int BETWEEN $2 AND $3
UNION ALL
SELECT concat_ws(' ', 'BONUS_TAHUNAN', btrim(y.payroll_component_code)), (y.year * 100 + y.month)::text, y.closing_status, ` + tsSQL("y.calculated_at") + `,
       ` + tsSQL("y.submitted_at") + `, ` + tsSQL("y.completed_at") + `, NULL, 'N', ` + ynSQL("y.needs_recalc") + `, COALESCE(y.error_employee, 0)
FROM "HR".trx_payroll_yearly_closing y
WHERE y.businessunit_id = $1::bigint AND y.is_deleted = false AND y.year * 100 + y.month BETWEEN $2 AND $3`,
		args: buMonthArgs,
		cols: []Column{ct("proses", "Proses"), ct("periode", "Periode"), ct("status", "Status"), ct("terakhir_proses", "Terakhir Diproses"), ct("disubmit", "Disubmit"),
			ct("diposting_selesai", "Diposting / Selesai"), ct("dibatalkan", "Dibatalkan"), ct("batal_pending", "Batal Pending"), ct("perlu_hitung_ulang", "Perlu Hitung Ulang"),
			ci("error", "Error")},
		drill: []string{"proses", "periode"}, group: "proses", label: "proses", order: []string{"proses", "periode"},
		notes: []string{"Payroll: DIBATALKAN bila ada waktu batal, POSTED bila sudah diposting, selain itu status DOPIMS apa adanya; error = baris riwayat proses yang punya detail error. Posting biaya: batch terakhir per periode. THR dan bonus tahunan: error = jumlah karyawan error. Laporan tingkat BU."},
		empty: "Belum ada proses closing pada periode ini.",
	}
}

// buUsersSQL: the users of the BU (ms_user_detail.businessunit holds the BU id as text).
const buUsersSQL = `SELECT DISTINCT d.user_id FROM ms_user_detail d WHERE d.is_deleted = false AND btrim(d.businessunit) = $1`

// HakAkses: the menu rights of every user of the BU (one row per user × menu).
func HakAkses() List {
	yn := func(x string) string {
		return `CASE WHEN ` + x + ` IS TRUE THEN 'Y' ELSE 'N' END`
	}
	return List{
		id: "hakakses", name: "Hak Akses Pengguna", module: module6b, maxDays: 366, scope: "bu", db: "master",
		desc: "Hak akses menu per pengguna BU: level, menu, aplikasi (web / mobile), baca, tambah, ubah, hapus, ekspor, dan pengguna nonaktif yang masih punya akses.",
		masterNeeds: []Need{
			{"public", "ms_user_detail", []string{"user_id", "iduserlevel", "businessunit", "is_deleted"}},
			{"public", "ms_user_header", []string{"id", "username", "fullname", "is_active", "is_deleted"}},
			{"public", "ms_user_level", []string{"id", "kodelevel", "namalevel"}},
			{"public", "ms_menuaccess", []string{"id", "idmenu", "iduserlevel", "is_read", "is_add", "is_update", "is_delete", "is_export_excel", "is_deleted"}},
			{"public", "ms_menu", []string{"id", "code", "name", "apptype"}},
		},
		sql: `WITH us AS (
  SELECT DISTINCT h.id, h.username, h.fullname, (COALESCE(h.is_active, false) AND NOT COALESCE(h.is_deleted, false)) AS aktif, d.iduserlevel
  FROM ms_user_detail d JOIN ms_user_header h ON h.id = d.user_id
  WHERE d.is_deleted = false AND btrim(d.businessunit) = $1
)
SELECT us.id AS _uid, us.id::text AS user_id, us.username, us.fullname AS nama, CASE WHEN us.aktif THEN 'Y' ELSE 'N' END AS aktif, l.kodelevel AS kode_level,
       l.namalevel AS nama_level, m.code AS kode_menu, m.name AS menu, CASE m.apptype WHEN 1 THEN 'WEB' WHEN 2 THEN 'MOBILE' END AS aplikasi,
       ` + yn("a.is_read") + ` AS baca, ` + yn("a.is_add") + ` AS tambah, ` + yn("a.is_update") + ` AS ubah, ` + yn("a.is_delete") + ` AS hapus,
       ` + yn("a.is_export_excel") + ` AS ekspor, CASE WHEN NOT us.aktif AND a.id IS NOT NULL THEN 'NONAKTIF_PUNYA_AKSES' ELSE '-' END AS flag,
       (a.id IS NOT NULL)::int::bigint AS akses, (NOT us.aktif AND a.id IS NOT NULL)::int::bigint AS akses_nonaktif
FROM us
LEFT JOIN ms_user_level l ON l.id = us.iduserlevel
LEFT JOIN ms_menuaccess a ON a.iduserlevel = us.iduserlevel AND a.is_deleted = false
LEFT JOIN ms_menu m ON m.id = a.idmenu`,
		args: func(u *route.Unit, _ Params) []any { return []any{strconv.FormatInt(u.ID, 10)} },
		cols: []Column{ct("aktif", "Aktif"), ct("pengguna", "Pengguna"), ct("aplikasi", "Aplikasi"), ct("menu", "Menu"), ct("user_id", "ID Pengguna"), ct("username", "Username"),
			ct("nama", "Nama"), ct("kode_level", "Kode Level"), ct("nama_level", "Level"), ct("kode_menu", "Kode Menu"), ci("akses", "Akses"),
			ct("baca", "Baca"), ct("tambah", "Tambah"), ct("ubah", "Ubah"), ct("hapus", "Hapus"), ct("ekspor", "Ekspor"), ct("flag", "Tanda"), ci("akses_nonaktif", "Akses Nonaktif")},
		post: func(_ *route.Unit, rows []Row) []Row {
			// Usernames are not unique in the master: the key is the user id.
			ids := map[string]map[string]bool{}
			for _, r := range rows {
				n := itoa(r["username"])
				if ids[n] == nil {
					ids[n] = map[string]bool{}
				}
				ids[n][itoa(r["user_id"])] = true
			}
			for _, r := range rows {
				n := itoa(r["username"])
				k := person(n, r["nama"])
				if len(ids[n]) > 1 {
					k += " · #" + itoa(r["user_id"])
				}
				r["pengguna"] = k
			}
			return rows
		},
		extra: func(_ *route.Unit, rows []Row) []string {
			users, off := map[string]bool{}, map[string]bool{}
			for _, r := range rows {
				users[itoa(r["user_id"])] = true
				if r["flag"] == "NONAKTIF_PUNYA_AKSES" {
					off[itoa(r["user_id"])] = true
				}
			}
			if len(users) == 0 {
				return nil
			}
			return []string{strconv.Itoa(len(users)) + " pengguna; " + strconv.Itoa(len(off)) + " pengguna nonaktif masih punya akses menu."}
		},
		drill: []string{"aktif", "pengguna", "aplikasi", "menu"}, group: "aktif", label: "aktif", order: []string{"aktif", "pengguna", "aplikasi", "menu"},
		notes: []string{"Posisi saat ini (tidak bergantung periode). Satu baris per pengguna × menu menurut level pengguna; pengguna tanpa level atau akses tetap satu baris dengan menu '-'. Username di master tidak unik: pengguna dibedakan dengan id."},
		empty: "Belum ada pengguna DOPIMS untuk BU ini.",
	}
}

// LogAktivitas: menu use and logins of the BU's users per day × user × menu.
func LogAktivitas() List {
	return List{
		id: "logaktivitas", name: "Log Aktivitas Pengguna", module: module6b, maxDays: 366, scope: "bu", db: "master",
		desc: "Aktivitas pengguna BU per hari dan menu (termasuk login): jumlah akses, jam pertama dan jam terakhir.",
		masterNeeds: []Need{
			{"public", "ms_user_detail", []string{"user_id", "businessunit", "is_deleted"}},
			{"public", "ms_user_header", []string{"id", "username"}},
			{"public", "ms_history", []string{"user_id", "menu_id", "added_date"}},
			{"public", "ms_user_login_history", []string{"user_id", "login_time"}},
			{"public", "ms_menu", []string{"id", "name"}},
		},
		sql: `WITH us AS (` + buUsersSQL + `), ev AS (
  SELECT x.user_id, COALESCE(m.name, '-') AS menu, x.added_date AS t FROM ms_history x LEFT JOIN ms_menu m ON m.id = x.menu_id
  WHERE x.user_id IN (SELECT user_id FROM us) AND x.added_date >= $2::date AND x.added_date < $3::date
  UNION ALL
  SELECT l.user_id, '(LOGIN)', l.login_time FROM ms_user_login_history l
  WHERE l.user_id IN (SELECT user_id FROM us) AND l.login_time >= $2::date AND l.login_time < $3::date
)
SELECT to_char(ev.t, 'YYYY-MM-DD') AS tgl, ev.user_id::text AS user_id, h.username, ev.menu, count(*) AS jumlah,
       to_char(min(ev.t), 'HH24:MI:SS') AS jam_pertama, to_char(max(ev.t), 'HH24:MI:SS') AS jam_terakhir
FROM ev LEFT JOIN ms_user_header h ON h.id = ev.user_id
GROUP BY 1, 2, 3, 4`,
		args: buTextArgs,
		cols: []Column{ct("pengguna", "Pengguna"), cd("tgl", "Tanggal"), ct("menu", "Menu"), ct("user_id", "ID Pengguna"), ct("username", "Username"), ci("jumlah", "Jumlah"),
			ct("jam_pertama", "Jam Pertama"), ct("jam_terakhir", "Jam Terakhir"), ci("login", "Login")},
		prep: func(_ *route.Unit, r Row) {
			r["pengguna"] = itoa(r["username"]) + " · #" + itoa(r["user_id"])
			r["login"] = int64(0)
			if r["menu"] == "(LOGIN)" {
				r["login"] = r["jumlah"]
			}
		},
		drill: []string{"pengguna", "tgl", "menu"}, order: []string{"pengguna", "tgl", "menu"},
		notes: []string{"Per hari, pengguna dan menu dari riwayat menu DOPIMS; login dicatat sebagai menu (LOGIN). Jam menurut zona waktu server. Alamat IP, token, sesi dan perangkat tidak dibaca."},
		empty: "Belum ada aktivitas pengguna pada periode ini.",
	}
}
