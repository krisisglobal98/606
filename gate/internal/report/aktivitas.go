package report

import (
	"strings"

	"dod/gate/internal/route"
)

// Aktivitas Harian (owner request 14 Dec 2026, from the users' MonitoringBlockDailyAct / MonitoringActNonBlok; sources
// from DOPIMS the same day). Two entries, because the BKM allocation of unit work has no afdeling:
//   - Blok: FieldOperation.trx_blockactivity, one row per employee × BKM × block × activity; HK of the row = Σ qty of
//     its upah line in Keuangan.tr_costallocation (sourcetype EM, reference_no 'UPFF …', same BKM, NIK, block and
//     jobcode), given to the first matching row only; rows without an upah line have no HK (blockactivity has no HK).
//     Attendance code: the worker's trx_attendance of that date.
//   - Non-blok: the upah lines of unit / overhead work (reference_no 'UPVH …'): date, worker, jobcode, target, HK.
// Not shown (no DOPIMS definition, owner decision): grade, fix allowance, target company/location, overtime.

// upahLines: EM allocation lines of the BU (parameter bu) in [$2, $3).
func upahLines(bu string) string {
	return `"Keuangan".tr_costallocation c
WHERE c.businessunit_id = ` + bu + `::bigint AND c.sourcetype = 'EM' AND c.is_deleted = false AND c.tanggal >= $2::date AND c.tanggal < $3::date`
}

func blokArgs(u *route.Unit, p Params) []any {
	return []any{p.DivisionIDs(u), p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02"), u.ID}
}

// AktivitasBlok: Aktivitas Harian Blok.
func AktivitasBlok() List {
	return List{
		id: "aktivitasblok", name: "Aktivitas Harian Blok", module: "BKM", maxDays: 31, scope: "sql",
		desc: "Kegiatan BKM per karyawan, tanggal, blok dan pekerjaan: gang, qty, ha, brondolan, gerdang, kode absen dan HK dari alokasi upah BKM.",
		needs: []Need{
			{"FieldOperation", "trx_blockactivity", []string{"id", "transdate", "businessunitdivision_id", "transcode_bkm", "employee_workinfo_id", "nik", "name", "block_id", "block_code",
				"activitycode_id", "activitycode_code", "activitycode_name", "modul_name", "gangheader_name", "qty", "hectare", "brondolan_kg", "is_gerdang", "nik_gerdang", "nama_gerdang", "is_deleted"}},
			{"Keuangan", "tr_costallocation", []string{"businessunit_id", "tanggal", "sourcetype", "sourcecode", "targetcode", "jobcode_id", "reference_no", "no_bkm", "qty", "is_deleted"}},
			{"HR", "trx_attendance", []string{"id", "employee_workinfo_id", "date", "attendance_code_id", "is_deleted"}},
		},
		sql: `WITH b AS (
  SELECT b.*, row_number() OVER (PARTITION BY b.transcode_bkm, b.nik, b.block_code, b.activitycode_id ORDER BY b.id) AS k
  FROM "FieldOperation".trx_blockactivity b
  WHERE b.is_deleted = false AND b.businessunitdivision_id = ANY($1::bigint[]) AND b.transdate >= $2::date AND b.transdate < $3::date
), c AS (
  SELECT c.no_bkm, split_part(c.sourcecode, ' - ', 1) AS nik, split_part(c.targetcode, ' - ', 2) AS blok, c.jobcode_id, sum(c.qty) AS hk
  FROM ` + upahLines("$4") + ` AND c.reference_no LIKE 'UPFF %'
  GROUP BY 1, 2, 3, 4
)
SELECT to_char(b.transdate, 'YYYY-MM-DD') AS tgl, b.businessunitdivision_id AS _budiv, b.transcode_bkm AS bkm, b.nik, b.name AS nama, b.block_code AS blok,
       concat_ws(' · ', NULLIF(btrim(b.activitycode_code), ''), NULLIF(btrim(b.activitycode_name), '')) AS pekerjaan, b.modul_name AS modul, b.gangheader_name AS gang,
       COALESCE(b.qty, 0)::float8 AS qty, COALESCE(b.hectare, 0)::float8 AS ha, COALESCE(b.brondolan_kg, 0)::float8 AS brondolan_kg,
       CASE WHEN b.is_gerdang THEN concat_ws(' · ', NULLIF(btrim(b.nik_gerdang), ''), NULLIF(btrim(b.nama_gerdang), '')) END AS gerdang,
       a.attendance_code_id AS _att, CASE WHEN b.k = 1 THEN c.hk::float8 END AS hk, int8(1) AS baris_n
FROM b
LEFT JOIN c ON b.k = 1 AND c.no_bkm = b.transcode_bkm AND c.nik = b.nik AND c.blok = b.block_code AND c.jobcode_id = b.activitycode_id
LEFT JOIN LATERAL (SELECT t.attendance_code_id FROM "HR".trx_attendance t
  WHERE t.employee_workinfo_id = b.employee_workinfo_id AND t.date = b.transdate::date AND t.is_deleted = false ORDER BY t.id LIMIT 1) a ON true`,
		args: blokArgs,
		cols: []Column{ct("afdeling", "Afdeling"), cd("tgl", "Tanggal"), ct("karyawan", "Karyawan"), ct("nik", "NIK"), ct("nama", "Nama"), ct("blok", "Blok"),
			ct("pekerjaan", "Pekerjaan"), ct("modul", "Modul"), ct("gang", "Gang"), ct("bkm", "No. BKM"), ct("absen", "Kode Absen"), ci("baris_n", "Baris"),
			cn("hk", "HK", "HK"), cn("qty", "Qty", ""), cn("ha", "Luas", "ha"), cn("brondolan_kg", "Brondolan", "kg"), ct("gerdang", "Gerdang")},
		prep: func(u *route.Unit, r Row) {
			inspPrep(u, r)
			r["karyawan"] = person(r["nik"], r["nama"])
			r["absen"] = attCode(u, r["_att"])
		},
		drill: []string{"afdeling", "tgl", "karyawan"}, group: "afdeling_id", label: "afdeling", order: []string{"afdeling", "tgl", "karyawan", "blok"},
		notes: []string{
			"Satu baris per karyawan, BKM, blok dan pekerjaan. HK = HK baris upah alokasi BKM DOPIMS untuk karyawan, BKM, blok dan pekerjaan itu; HK kosong = BKM belum diposting ke alokasi biaya.",
			"Qty dalam satuan masing-masing pekerjaan: jumlah qty antar pekerjaan tidak bermakna.",
		},
		empty: "Belum ada kegiatan BKM pada periode ini.",
	}
}

// AktivitasNonBlok: Aktivitas Harian Non-blok (unit / overhead work), BU-wide.
func AktivitasNonBlok() List {
	return List{
		id: "aktivitasnonblok", name: "Aktivitas Harian Non-blok", module: "BKM", maxDays: 31, scope: "bu",
		desc: "HK tenaga kerja pada unit dan overhead per karyawan dan tanggal dari alokasi upah BKM: pekerjaan, sasaran dan HK. Per BU (tanpa afdeling).",
		needs: []Need{
			{"Keuangan", "tr_costallocation", []string{"businessunit_id", "tanggal", "sourcetype", "sourcecode", "targettype", "targetcode", "jobcode_id", "reference_no", "no_bkm", "qty", "is_deleted"}},
		},
		sql: `SELECT to_char(c.tanggal, 'YYYY-MM-DD') AS tgl, split_part(c.sourcecode, ' - ', 1) AS nik,
       CASE WHEN strpos(c.sourcecode, ' - ') > 0 THEN substr(c.sourcecode, strpos(c.sourcecode, ' - ') + 3) END AS nama,
       c.no_bkm AS bkm, c.jobcode_id AS _job, c.targettype AS jenis_sasaran, c.targetcode AS sasaran, c.qty::float8 AS hk, int8(1) AS baris_n
FROM ` + upahLines("$1") + ` AND c.reference_no LIKE 'UPVH %'`,
		args: func(u *route.Unit, p Params) []any {
			return []any{u.ID, p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02")}
		},
		cols: []Column{cd("tgl", "Tanggal"), ct("karyawan", "Karyawan"), ct("nik", "NIK"), ct("nama", "Nama"), ct("pekerjaan", "Pekerjaan"),
			ct("sasaran", "Sasaran"), ct("jenis_sasaran", "Jenis Sasaran"), ct("bkm", "No. BKM"), ci("baris_n", "Baris"), cn("hk", "HK", "HK")},
		prep: func(u *route.Unit, r Row) {
			r["karyawan"] = person(r["nik"], r["nama"])
			r["pekerjaan"] = jobLabel(u, r["_job"])
		},
		drill: []string{"tgl", "karyawan"}, order: []string{"tgl", "karyawan", "sasaran"},
		notes: []string{"Baris upah alokasi BKM DOPIMS untuk unit dan overhead (UPVH); HK sudah dibagi per unit oleh DOPIMS. Per BU: alokasi BKM tidak menyimpan afdeling."},
		empty: "Belum ada alokasi upah unit atau overhead pada periode ini.",
	}
}

// attCode: the code of an attendance code id ("" when none).
func attCode(u *route.Unit, v any) string {
	id, ok := v.(int64)
	if !ok {
		return ""
	}
	if c, ok := u.AttCodes[id]; ok && strings.TrimSpace(c.Code) != "" {
		return strings.ToUpper(strings.TrimSpace(c.Code))
	}
	return "#" + itoa(id)
}

// jobLabel: the code of an ms_jobcode id.
func jobLabel(u *route.Unit, v any) string {
	id, ok := v.(int64)
	if !ok {
		return ""
	}
	if c := strings.TrimSpace(u.JobCodes[id]); c != "" {
		return c
	}
	return "#" + itoa(id)
}
