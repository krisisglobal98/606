package report

import "dod/gate/internal/route"

// Master Blok (owner request 14 Dec 2026, from the users' Blok sample; sources from DOPIMS the same day):
//   - Master Blok: the current organization master ms_block of the BU (not deleted) with its rayon, status tanaman,
//     ownership, terrain, soil, land use and variety names;
//   - Master Blok per Bulan: the monthly snapshot DOPIMS stores at posting (Keuangan.posting_report_master_block, the
//     last batch of each month), for the fields it holds.
// Not shown (no DOPIMS column): kode premi angkut buah, owl nest, main road, section code, KKPA code.

// MasterBlok: the current block master.
func MasterBlok() List {
	return List{
		id: "masterblok", name: "Master Blok", module: "Master", maxDays: 3660, scope: "budiv", db: "master",
		desc: "Daftar blok BU dari master DOPIMS saat ini: afdeling, rayon, tahun dan tanggal tanam, luas, pokok (awal, total, produktif, sisip, mati), status, kepemilikan, topografi, tanah, penggunaan lahan, varietas.",
		masterNeeds: []Need{
			{"public", "ms_block", []string{"id", "businessunit_id", "businessunitdivision_id", "code", "name", "rayon_id", "tahun_lc", "tanggal_tanam", "block_hectarage", "planted_hectarage",
				"total_stand", "productive_stand", "initial_stand", "insertion_stand", "dead_stand", "statustanaman_id", "ownership_id", "terrain_id", "soil_id", "landuse_id", "variety_id",
				"is_active", "is_deleted"}},
			{"public", "ms_rayon", []string{"id", "code", "name"}},
			{"public", "ms_status_tanaman", []string{"id", "code", "name"}},
			{"public", "ms_blockownership", []string{"id", "name"}},
			{"public", "ms_terrain", []string{"id", "name"}},
			{"public", "ms_soil", []string{"id", "name"}},
			{"public", "ms_landuse", []string{"id", "code", "name"}},
			{"public", "ms_variety", []string{"id", "code", "name"}},
		},
		sql: `SELECT b.businessunitdivision_id AS _budiv, b.code AS blok, b.name AS nama, concat_ws(' · ', NULLIF(btrim(r.code), ''), NULLIF(btrim(r.name), '')) AS rayon,
       b.tahun_lc::text AS tahun_tanam, to_char(b.tanggal_tanam, 'YYYY-MM-DD') AS tgl_tanam, b.planted_hectarage::float8 AS luas_tanam, b.block_hectarage::float8 AS luas_blok,
       b.initial_stand::float8 AS pokok_awal, b.total_stand::float8 AS pokok_total, b.productive_stand::float8 AS pokok_produktif, b.insertion_stand::float8 AS pokok_sisip,
       b.dead_stand::float8 AS pokok_mati, concat_ws(' · ', NULLIF(btrim(st.code), ''), NULLIF(btrim(st.name), '')) AS status, o.name AS kepemilikan, t.name AS topografi,
       s.name AS tanah, concat_ws(' · ', NULLIF(btrim(l.code), ''), NULLIF(btrim(l.name), '')) AS penggunaan_lahan, concat_ws(' · ', NULLIF(btrim(v.code), ''), NULLIF(btrim(v.name), '')) AS varietas,
       CASE WHEN b.is_active THEN 'Aktif' ELSE 'Tidak aktif' END AS aktif, int8(1) AS blok_n
FROM ms_block b
LEFT JOIN ms_rayon r ON r.id = b.rayon_id
LEFT JOIN ms_status_tanaman st ON st.id = b.statustanaman_id
LEFT JOIN ms_blockownership o ON o.id = b.ownership_id
LEFT JOIN ms_terrain t ON t.id = b.terrain_id
LEFT JOIN ms_soil s ON s.id = b.soil_id
LEFT JOIN ms_landuse l ON l.id = b.landuse_id
LEFT JOIN ms_variety v ON v.id = b.variety_id
WHERE b.businessunit_id = $1::bigint AND b.is_deleted = false`,
		args: func(u *route.Unit, _ Params) []any { return []any{u.ID} },
		cols: []Column{ct("afdeling", "Afdeling"), ct("blok", "Blok"), ct("nama", "Nama"), ct("rayon", "Rayon"), ct("tahun_tanam", "Tahun Tanam"), cd("tgl_tanam", "Tanggal Tanam"),
			ci("blok_n", "Blok"), cn("luas_tanam", "Luas Tanam", "ha"), cn("luas_blok", "Luas Blok", "ha"), cj("pokok_awal", "Pokok Awal", "pokok"), cj("pokok_total", "Pokok Total", "pokok"),
			cj("pokok_produktif", "Pokok Produktif", "pokok"), cj("pokok_sisip", "Pokok Sisip", "pokok"), cj("pokok_mati", "Pokok Mati", "pokok"), ct("status", "Status Tanaman"),
			ct("kepemilikan", "Kepemilikan"), ct("topografi", "Topografi"), ct("tanah", "Jenis Tanah"), ct("penggunaan_lahan", "Penggunaan Lahan"), ct("varietas", "Varietas"), ct("aktif", "Aktif")},
		prep:  func(u *route.Unit, r Row) { inspPrep(u, r) },
		drill: []string{"afdeling", "blok"}, group: "afdeling_id", label: "afdeling", order: []string{"afdeling", "blok"},
		notes: []string{"Master blok DOPIMS saat ini (tidak bergantung pada periode). Untuk luas, pokok dan status per bulan gunakan Master Blok per Bulan."},
		empty: "Belum ada blok di master untuk BU ini.",
	}
}

// MasterBlokBulanan: the monthly block snapshot of the posting.
func MasterBlokBulanan() List {
	return List{
		id: "masterblokbulan", name: "Master Blok per Bulan", module: "Master", maxDays: 366, scope: "divname",
		desc: "Snapshot blok yang disimpan DOPIMS setiap posting bulanan: luas tanam, luas blok, pokok total, status tanaman dan kepemilikan per bulan.",
		needs: []Need{
			{"Keuangan", "posting_report_master_block", []string{"block_id", "block_code", "estate_name", "division_name", "planted_hectarage", "block_hectarage", "total_stand",
				"status_tanaman_code", "status_group_code", "blockownership_name", "businessunit_id", "batch_id"}},
			{"Keuangan", "posting_load_batch", []string{"id", "period_ym"}},
		},
		sql: `SELECT DISTINCT ON (pl.period_ym, m.block_id) pl.period_ym::text AS periode, m.division_name AS divisi, m.block_code AS blok, m.estate_name AS estate,
       m.planted_hectarage::float8 AS luas_tanam, m.block_hectarage::float8 AS luas_blok, m.total_stand::float8 AS pokok_total,
       m.status_tanaman_code AS status, m.status_group_code AS kelompok_status, m.blockownership_name AS kepemilikan, int8(1) AS blok_n
FROM "Keuangan".posting_report_master_block m
JOIN "Keuangan".posting_load_batch pl ON pl.id = m.batch_id
WHERE m.businessunit_id = $1::bigint AND pl.period_ym::text >= $2::text AND pl.period_ym::text <= $3::text
ORDER BY pl.period_ym, m.block_id, m.batch_id DESC`,
		args: func(u *route.Unit, p Params) []any {
			a, b := ym(p)
			return []any{u.ID, itoa(int64(a)), itoa(int64(b))}
		},
		cols: []Column{ct("periode", "Periode"), ct("divisi", "Afdeling"), ct("blok", "Blok"), ct("estate", "Estate"), ci("blok_n", "Blok"), cn("luas_tanam", "Luas Tanam", "ha"),
			cn("luas_blok", "Luas Blok", "ha"), cj("pokok_total", "Pokok Total", "pokok"), ct("status", "Status Tanaman"), ct("kelompok_status", "Kelompok Status"), ct("kepemilikan", "Kepemilikan")},
		drill: []string{"periode", "divisi", "blok"}, group: "periode", label: "periode", order: []string{"periode", "divisi", "blok"},
		notes: []string{"Snapshot blok dari posting bulanan DOPIMS (batch terakhir setiap bulan). Bulan yang belum diposting tidak muncul."},
		empty: "Belum ada snapshot blok pada periode ini.",
	}
}
