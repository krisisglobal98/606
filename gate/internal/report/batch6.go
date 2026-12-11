package report

import (
	"context"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"dod/gate/internal/route"
)

// Batch 6a (definitions from DOPIMS, 11 Dec 2026; owner approved in this session): quality and inspections. One row
// per inspection (header); people are ms_employee_workinfo ids shown as NIK and name. GPS, photos and evidence photos
// are not read (not granted). The inspection headers carry no approval status.

const fo = `"FieldOperation".`

// dateSQL: a timestamp as YYYY-MM-DD, NULL for ±infinity.
func dateSQL(x string) string {
	return `CASE WHEN isfinite(` + x + `) THEN to_char(` + x + `, 'YYYY-MM-DD') END`
}

func divArgs(u *route.Unit, p Params) []any {
	return []any{p.DivisionIDs(u), p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02")}
}

// cj: a count of bunches / palms read from a numeric qty (whole numbers, added up).
func cj(id, label, unit string) Column {
	return Column{ID: id, Label: label, Type: "num", Unit: unit, Sum: true}
}

// inspPrep: afdeling and block labels of an inspection row.
func inspPrep(u *route.Unit, r Row) {
	r["afdeling"], r["afdeling_id"] = budivCode(u, r["_budiv"]), itoa(r["_budiv"])
	if _, ok := r["_block"]; ok {
		r["blok"] = blockCode(u, r["_block"])
	}
}

// pcol: a report column that adds up the qty of some parameter ids.
type pcol struct {
	id  string
	ids []string
}

func inList(ids []string) string { return strings.Join(ids, ", ") }

// inspSQL: one row per inspection header of the BU's afdeling in the period, with the palms inspected (details),
// palms with a finding (a detail with qty > 0 on a parameter not in noFinding), the qty per parameter column, the
// qty of the other parameters (lain, "" = none) and the action plans.
func inspSQL(header, hdrSel, detail, detFK, input, inpFK, plan, planFK string, pcols []pcol, noFinding []string, diperiksa, temuan, lain string) string {
	var all []string
	sel, sum := "", ""
	for _, c := range pcols {
		all = append(all, c.ids...)
		sel += `, COALESCE(sum(i.qty) FILTER (WHERE i.param_id IN (` + inList(c.ids) + `)), 0) AS ` + c.id
		sum += `, COALESCE(sum(d.` + c.id + `), 0)::float8 AS ` + c.id
	}
	fin := `i.qty > 0`
	if len(noFinding) > 0 {
		fin += ` AND i.param_id NOT IN (` + inList(noFinding) + `)`
	}
	lainSel, lainSum := "", ""
	if lain != "" {
		lainSel = `, COALESCE(sum(i.qty) FILTER (WHERE i.param_id NOT IN (` + inList(append(all, noFinding...)) + `)), 0) AS lain`
		lainSum = `, COALESCE(sum(d.lain), 0)::float8 AS ` + lain
	}
	temuanSel := ""
	if temuan != "" {
		temuanSel = `, count(d.id) FILTER (WHERE d.temuan) AS ` + temuan
	}
	return `WITH h AS (
  SELECT h.id AS _id, ` + hdrSel + ` FROM ` + fo + header + ` h
  WHERE h.is_deleted = false AND h.businessunitdivision_id = ANY($1::bigint[]) AND h.transdate >= $2::date AND h.transdate < $3::date
), d AS (
  SELECT d.` + detFK + ` AS hid, d.id, COALESCE(bool_or(` + fin + `), false) AS temuan` + sel + lainSel + `
  FROM ` + fo + detail + ` d LEFT JOIN ` + fo + input + ` i ON i.` + inpFK + ` = d.id AND i.is_deleted = false
  WHERE d.is_deleted = false AND d.` + detFK + ` IN (SELECT _id FROM h) GROUP BY d.` + detFK + `, d.id
), dd AS (
  SELECT d.hid AS _hid, count(d.id) AS ` + diperiksa + temuanSel + sum + lainSum + ` FROM d GROUP BY d.hid
), ap AS (
  SELECT ` + planFK + ` AS hid, count(*) AS n FROM ` + fo + plan + ` WHERE is_deleted = false AND ` + planFK + ` IN (SELECT _id FROM h) GROUP BY 1
)
SELECT h.*, dd.*, COALESCE(ap.n, 0) AS action_plan, int8(1) AS inspeksi FROM h LEFT JOIN dd ON dd._hid = h._id LEFT JOIN ap ON ap.hid = h._id`
}

// zeroNil: missing aggregates (an inspection without details) as 0.
func zeroNil(r Row, ids ...string) {
	for _, id := range ids {
		if r[id] == nil {
			r[id] = int64(0)
		}
	}
}

func jobCodeMasters(u *route.Unit) string { return u.JobCodesErr }

func jobCode(u *route.Unit, id any) string {
	j, _ := id.(int64)
	if c := u.JobCodes[j]; c != "" {
		return c
	}
	if j == 0 {
		return "-"
	}
	return "#" + strconv.FormatInt(j, 10)
}

// Sortasi: fruit grading at loading (sortasi) per ticket: brondolan kg and bunches per grade.
func Sortasi() List {
	ids := []string{"1539928331829383168", "1539928331829383169", "1539928331829383170", "1539928331829383171", "1539928331829383172"}
	f := func(id string) string {
		return `COALESCE(sum(d.qty) FILTER (WHERE d.paramdetail_id = ` + id + `), 0)::float8`
	}
	return List{
		id: "sortasi", name: "Sortasi Buah", module: "Mutu & Inspeksi", maxDays: 366, scope: "sql", masters: fleetMasters, people: []string{"_supir"},
		desc: "Hasil sortasi per tiket: SPB, kendaraan, supir, brondolan (kg), janjang matang, mentah, busuk, tangkai panjang dan persentasenya.",
		needs: []Need{
			{"FieldOperation", "trx_sortasi_header", []string{"id", "businessunitdivision_id", "transcode", "transdate", "spb_no", "vehicle_id", "driver_id", "is_deleted"}},
			{"FieldOperation", "trx_sortasi_detail", []string{"sortasiheader_id", "paramdetail_id", "qty", "is_deleted"}},
		},
		sql: `SELECT to_char(h.transdate, 'YYYY-MM-DD') AS tgl, h.businessunitdivision_id AS _budiv, h.transcode, h.spb_no, COALESCE(h.vehicle_id, 0) AS _veh,
       COALESCE(h.driver_id, 0) AS _supir, ` + f(ids[0]) + ` AS brondolan_kg, ` + f(ids[1]) + ` AS matang, ` + f(ids[2]) + ` AS mentah, ` + f(ids[3]) + ` AS busuk,
       ` + f(ids[4]) + ` AS tangkai_panjang, COALESCE(sum(d.qty) FILTER (WHERE d.paramdetail_id NOT IN (` + inList(ids) + `)), 0)::float8 AS lainnya, int8(1) AS tiket
FROM ` + fo + `trx_sortasi_header h
LEFT JOIN ` + fo + `trx_sortasi_detail d ON d.sortasiheader_id = h.id AND d.is_deleted = false
WHERE h.is_deleted = false AND h.businessunitdivision_id = ANY($1::bigint[]) AND h.transdate >= $2::date AND h.transdate < $3::date
GROUP BY h.id, h.transdate, h.businessunitdivision_id, h.transcode, h.spb_no, h.vehicle_id, h.driver_id`,
		args: divArgs,
		cols: []Column{ct("afdeling", "Afdeling"), cd("tgl", "Tanggal"), ct("transcode", "No. Sortasi"), ct("spb_no", "No. SPB"), ct("kendaraan", "Kendaraan"),
			ct("nik_supir", "NIK Supir"), ct("nama_supir", "Nama Supir"), ci("tiket", "Tiket"), cn("brondolan_kg", "Brondolan", "kg"), cj("matang", "Matang", "jjg"),
			cj("mentah", "Mentah", "jjg"), cj("busuk", "Busuk", "jjg"), cj("tangkai_panjang", "Tangkai Panjang", "jjg"), cn("lainnya", "Lainnya", ""),
			cj("total_janjang", "Total Janjang", "jjg"), cr("pct_mentah", "Mentah", "%", "mentah", "total_janjang", 100), cr("pct_busuk", "Busuk", "%", "busuk", "total_janjang", 100),
			cr("pct_tangkai_panjang", "Tangkai Panjang", "%", "tangkai_panjang", "total_janjang", 100)},
		prep: func(u *route.Unit, r Row) {
			inspPrep(u, r)
			r["kendaraan"], _ = vehicleLabel(u, r["_veh"], "")
			if r["kendaraan"] == "TANPA KENDARAAN" {
				r["kendaraan"] = "-"
			}
			t := asFloat(r["matang"]) + asFloat(r["mentah"]) + asFloat(r["busuk"])
			r["total_janjang"] = Round(t, 6)
			for _, k := range []string{"mentah", "busuk", "tangkai_panjang"} {
				r["pct_"+k] = ratio(asFloat(r[k])*100, t)
			}
		},
		drill: []string{"afdeling", "tgl", "transcode"}, group: "afdeling_id", label: "afdeling", order: []string{"afdeling", "tgl", "transcode"},
		notes: []string{"Satu baris per tiket sortasi. Total janjang = matang + mentah + busuk; persen = janjang ÷ total janjang (subtotal: jumlah ÷ jumlah). Tangkai panjang tidak masuk total janjang."},
		empty: "Belum ada sortasi pada periode ini.",
	}
}

// InspeksiPanen: harvest inspections (per palm details with parameter inputs).
func InspeksiPanen() List {
	pkk, jjg := "1491615237298720768", "1491615237525213184"
	pcols := []pcol{{"pokok_dipanen", []string{pkk}}, {"janjang_dipanen", []string{jjg}}, {"brondolan_tinggal", []string{"1491616519153520640"}},
		{"buah_tinggal_pokok", []string{"1526516741604118528"}}, {"buah_tinggal_ancak", []string{"1526516741616701440"}}, {"piringan_kotor", []string{"1526517102746275840"}}}
	return List{
		id: "inspeksipanen", name: "Inspeksi Panen", module: "Mutu & Inspeksi", maxDays: 366, scope: "sql", people: []string{"_mandor", "_pemanen"},
		desc: "Inspeksi ancak panen per pemanen: pokok diperiksa, pokok dengan temuan, brondolan tinggal, buah tinggal di pokok dan ancak, piringan kotor dan action plan.",
		needs: []Need{
			{"FieldOperation", "trx_inspeksipanen_header", []string{"id", "businessunitdivision_id", "transcode", "transdate", "harvestdate", "empid_mandor", "empid_worker",
				"block_id", "baris_kiri", "baris_kanan", "is_deleted"}},
			{"FieldOperation", "trx_inspeksipanen_detail", []string{"id", "inspeksipanenheader_id", "is_deleted"}},
			{"FieldOperation", "trx_inspeksipanen_detail_input", []string{"inspeksipanendetail_id", "param_id", "qty", "is_deleted"}},
			{"FieldOperation", "trx_inspeksipanen_action_plan", []string{"inspeksipanenheader_id", "is_deleted"}},
		},
		sql: inspSQL("trx_inspeksipanen_header", `to_char(h.transdate, 'YYYY-MM-DD') AS tgl, `+dateSQL("h.harvestdate")+` AS tgl_panen, h.businessunitdivision_id AS _budiv,
    COALESCE(h.block_id, 0) AS _block, h.transcode, COALESCE(h.empid_mandor, 0) AS _mandor, COALESCE(h.empid_worker, 0) AS _pemanen, h.baris_kiri, h.baris_kanan`,
			"trx_inspeksipanen_detail", "inspeksipanenheader_id", "trx_inspeksipanen_detail_input", "inspeksipanendetail_id", "trx_inspeksipanen_action_plan",
			"inspeksipanenheader_id", pcols, []string{pkk, jjg}, "pokok_diperiksa", "pokok_temuan", "temuan_lain"),
		args: divArgs,
		cols: []Column{ct("afdeling", "Afdeling"), ct("blok", "Blok"), cd("tgl", "Tanggal"), cd("tgl_panen", "Tanggal Panen"), ct("transcode", "No. Inspeksi"),
			ct("nik_mandor", "NIK Mandor"), ct("nama_mandor", "Nama Mandor"), ct("nik_pemanen", "NIK Pemanen"), ct("nama_pemanen", "Nama Pemanen"),
			{ID: "baris_kiri", Label: "Baris Kiri", Type: "int"}, {ID: "baris_kanan", Label: "Baris Kanan", Type: "int"}, ci("inspeksi", "Inspeksi"),
			ci("pokok_diperiksa", "Pokok Diperiksa"), ci("pokok_temuan", "Pokok Temuan"), cr("pct_temuan", "Temuan", "%", "pokok_temuan", "pokok_diperiksa", 100),
			cj("pokok_dipanen", "Pokok Dipanen", "pokok"), cj("janjang_dipanen", "Janjang Dipanen", "jjg"), cn("brondolan_tinggal", "Brondolan Tinggal", ""),
			cn("buah_tinggal_pokok", "Buah Tinggal di Pokok", "jjg"), cn("buah_tinggal_ancak", "Buah Tinggal di Ancak", "jjg"), cn("piringan_kotor", "Piringan Kotor", ""),
			cn("temuan_lain", "Temuan Lain", ""), ci("action_plan", "Action Plan")},
		prep: func(u *route.Unit, r Row) {
			inspPrep(u, r)
			zeroNil(r, "pokok_diperiksa", "pokok_temuan", "pokok_dipanen", "janjang_dipanen", "brondolan_tinggal", "buah_tinggal_pokok", "buah_tinggal_ancak", "piringan_kotor", "temuan_lain")
			r["pct_temuan"] = ratio(asFloat(r["pokok_temuan"])*100, asFloat(r["pokok_diperiksa"]))
		},
		drill: []string{"afdeling", "blok", "transcode"}, group: "afdeling_id", label: "afdeling", order: []string{"afdeling", "blok", "tgl", "transcode"},
		notes: []string{"Satu baris per inspeksi. Pokok diperiksa = jumlah rincian pokok; pokok temuan = pokok dengan qty > 0 pada parameter selain pokok dan janjang dipanen. Nilai parameter = jumlah qty. Tidak ada denda tersimpan di data inspeksi."},
		empty: "Belum ada inspeksi panen pada periode ini.",
	}
}

// MutuBuah: fruit quality inspections at the collection point (TPH).
func MutuBuah() List {
	f := func(id string) string {
		return `COALESCE(sum(d.qty) FILTER (WHERE d.param_id = ` + id + `), 0)::float8`
	}
	yn := func(x string) string { return `CASE ` + x + ` WHEN true THEN 'Y' WHEN false THEN 'N' END` }
	return List{
		id: "mutubuah", name: "Mutu Buah di TPH", module: "Mutu & Inspeksi", maxDays: 366, scope: "sql", people: []string{"_inspektor", "_pemanen"},
		desc: "Inspeksi mutu buah di TPH: janjang matang, mentah, busuk, tangkai panjang, persen matang, brondolan dikarung, kotor dan tersusun rapi.",
		needs: []Need{
			{"FieldOperation", "trx_inspeksimutubuahtph_header", []string{"id", "businessunitdivision_id", "transcode", "transdate", "harvestdate", "tph_no", "inspector_id",
				"worker_id", "block_id", "is_bagged", "is_dirty", "is_neatly_stacked", "is_deleted"}},
			{"FieldOperation", "trx_inspeksimutubuahtph_detail", []string{"inspeksimutuheader_id", "param_id", "qty", "is_deleted"}},
		},
		sql: `SELECT to_char(h.transdate, 'YYYY-MM-DD') AS tgl, ` + dateSQL("h.harvestdate") + ` AS tgl_panen, h.businessunitdivision_id AS _budiv,
       COALESCE(h.block_id, 0) AS _block, h.tph_no AS tph, h.transcode, COALESCE(h.inspector_id, 0) AS _inspektor, COALESCE(h.worker_id, 0) AS _pemanen,
       ` + f("1491606325572931584") + ` AS matang, ` + f("1491613707917070336") + ` AS mentah, ` + f("1491614683088556032") + ` AS busuk,
       ` + f("1478592885795328204") + ` AS tangkai_panjang, ` + yn("h.is_bagged") + ` AS brondolan_dikarung, ` + yn("h.is_dirty") + ` AS kotor,
       ` + yn("h.is_neatly_stacked") + ` AS tersusun_rapi, (h.is_bagged IS TRUE)::int::bigint AS n_dikarung, (h.is_dirty IS TRUE)::int::bigint AS n_kotor,
       (h.is_neatly_stacked IS TRUE)::int::bigint AS n_rapi, int8(1) AS inspeksi
FROM ` + fo + `trx_inspeksimutubuahtph_header h
LEFT JOIN ` + fo + `trx_inspeksimutubuahtph_detail d ON d.inspeksimutuheader_id = h.id AND d.is_deleted = false
WHERE h.is_deleted = false AND h.businessunitdivision_id = ANY($1::bigint[]) AND h.transdate >= $2::date AND h.transdate < $3::date
GROUP BY h.id, h.transdate, h.harvestdate, h.businessunitdivision_id, h.block_id, h.tph_no, h.transcode, h.inspector_id, h.worker_id, h.is_bagged, h.is_dirty, h.is_neatly_stacked`,
		args: divArgs,
		cols: []Column{ct("afdeling", "Afdeling"), ct("blok", "Blok"), cd("tgl", "Tanggal"), cd("tgl_panen", "Tanggal Panen"), ct("tph", "TPH"), ct("transcode", "No. Inspeksi"),
			ct("nik_inspektor", "NIK Inspektor"), ct("nama_inspektor", "Nama Inspektor"), ct("nik_pemanen", "NIK Pemanen"), ct("nama_pemanen", "Nama Pemanen"),
			ci("inspeksi", "Inspeksi"), cj("matang", "Matang", "jjg"), cj("mentah", "Mentah", "jjg"), cj("busuk", "Busuk", "jjg"), cj("tangkai_panjang", "Tangkai Panjang", "jjg"),
			cj("total_janjang", "Total Janjang", "jjg"), cr("pct_matang", "Matang", "%", "matang", "total_janjang", 100), ct("brondolan_dikarung", "Brondolan Dikarung"),
			ct("kotor", "Kotor"), ct("tersusun_rapi", "Tersusun Rapi"), ci("n_dikarung", "Dikarung"), ci("n_kotor", "Kotor"), ci("n_rapi", "Tersusun Rapi")},
		prep: func(u *route.Unit, r Row) {
			inspPrep(u, r)
			t := asFloat(r["matang"]) + asFloat(r["mentah"]) + asFloat(r["busuk"])
			r["total_janjang"] = Round(t, 6)
			r["pct_matang"] = ratio(asFloat(r["matang"])*100, t)
		},
		drill: []string{"afdeling", "blok", "transcode"}, group: "afdeling_id", label: "afdeling", order: []string{"afdeling", "blok", "tgl", "transcode"},
		notes: []string{"Satu baris per inspeksi TPH. Total janjang = matang + mentah + busuk; persen matang = matang ÷ total janjang. Kolom Dikarung / Kotor / Tersusun Rapi (angka) = jumlah inspeksi bernilai Y."},
		empty: "Belum ada inspeksi mutu buah pada periode ini.",
	}
}

// InspeksiRawat: upkeep inspections (spraying SPR / weeding SGW).
func InspeksiRawat() List {
	pcols := []pcol{{"tidak_tersemprot", []string{"1526521172965986304", "1526522121218428928"}}, {"belang", []string{"1526521172965986305", "1526522121218428929"}},
		{"belakang_pokok", []string{"1526521172965986307", "1526522121218428930"}}, {"kurang_2m", []string{"1526521172965986306"}}, {"anak_kayu", []string{"1526522121218428931"}}}
	return List{
		id: "inspeksirawat", name: "Inspeksi Perawatan", module: "Mutu & Inspeksi", maxDays: 366, scope: "sql", people: []string{"_mandor", "_pekerja"},
		desc: "Inspeksi hasil perawatan (semprot SPR, gawangan SGW) per pekerja: pokok diperiksa, temuan, tidak tersemprot, belang, belakang pokok, kurang 2 m, anak kayu dan action plan.",
		needs: []Need{
			{"FieldOperation", "trx_inspeksiperawatan_header", []string{"id", "businessunitdivision_id", "transcode", "transdate", "upkeepdate", "param_detail_activity_id",
				"empid_mandor", "empid_worker", "block_id", "is_deleted"}},
			{"FieldOperation", "trx_inspeksiperawatan_detail", []string{"id", "inspeksiperawatanheader_id", "is_deleted"}},
			{"FieldOperation", "trx_inspeksiperawatan_detail_input", []string{"inspeksiperawatandetail_id", "param_id", "qty", "is_deleted"}},
			{"FieldOperation", "trx_inspeksiperawatan_action_plan", []string{"inspeksiperawatanheader_id", "is_deleted"}},
		},
		sql: inspSQL("trx_inspeksiperawatan_header", `to_char(h.transdate, 'YYYY-MM-DD') AS tgl, `+dateSQL("h.upkeepdate")+` AS tgl_rawat, h.businessunitdivision_id AS _budiv,
    COALESCE(h.block_id, 0) AS _block, h.transcode, CASE h.param_detail_activity_id WHEN 1526520535591161857 THEN 'SPR' WHEN 1526520535591161858 THEN 'SGW'
      ELSE COALESCE('#' || h.param_detail_activity_id::text, '-') END AS jenis, COALESCE(h.empid_mandor, 0) AS _mandor, COALESCE(h.empid_worker, 0) AS _pekerja`,
			"trx_inspeksiperawatan_detail", "inspeksiperawatanheader_id", "trx_inspeksiperawatan_detail_input", "inspeksiperawatandetail_id",
			"trx_inspeksiperawatan_action_plan", "inspeksiperawatanheader_id", pcols, nil, "pokok_diperiksa", "pokok_temuan", "lainnya"),
		args: divArgs,
		cols: []Column{ct("jenis", "Jenis"), ct("afdeling", "Afdeling"), ct("blok", "Blok"), cd("tgl", "Tanggal"), cd("tgl_rawat", "Tanggal Rawat"), ct("transcode", "No. Inspeksi"),
			ct("nik_mandor", "NIK Mandor"), ct("nama_mandor", "Nama Mandor"), ct("nik_pekerja", "NIK Pekerja"), ct("nama_pekerja", "Nama Pekerja"), ci("inspeksi", "Inspeksi"),
			ci("pokok_diperiksa", "Pokok Diperiksa"), ci("pokok_temuan", "Pokok Temuan"), cr("pct_temuan", "Temuan", "%", "pokok_temuan", "pokok_diperiksa", 100),
			cn("tidak_tersemprot", "Tidak Tersemprot", ""), cn("belang", "Belang", ""), cn("belakang_pokok", "Belakang Pokok", ""), cn("kurang_2m", "Kurang 2 m", ""),
			cn("anak_kayu", "Anak Kayu", ""), cn("lainnya", "Lainnya", ""), ci("action_plan", "Action Plan")},
		prep: func(u *route.Unit, r Row) {
			inspPrep(u, r)
			zeroNil(r, "pokok_diperiksa", "pokok_temuan", "tidak_tersemprot", "belang", "belakang_pokok", "kurang_2m", "anak_kayu", "lainnya")
			r["pct_temuan"] = ratio(asFloat(r["pokok_temuan"])*100, asFloat(r["pokok_diperiksa"]))
		},
		drill: []string{"jenis", "afdeling", "blok", "transcode"}, group: "jenis", label: "jenis", order: []string{"jenis", "afdeling", "blok", "tgl", "transcode"},
		notes: []string{"Satu baris per inspeksi. SPR = semprot, SGW = gawangan. Pokok temuan = pokok dengan qty > 0 pada parameter mana pun; persen temuan = pokok temuan ÷ pokok diperiksa. Nilai parameter = jumlah qty (SPR dan SGW digabung per kolom)."},
		empty: "Belum ada inspeksi perawatan pada periode ini.",
	}
}

// Tunas: progressive pruning inspections.
func Tunas() List {
	pcols := []pcol{{"over_pruning", []string{"1531859071588634624"}}, {"under_pruning", []string{"1531859640239788032"}}}
	return List{
		id: "tunas", name: "Inspeksi Tunas Progresif", module: "Mutu & Inspeksi", maxDays: 366, scope: "sql", people: []string{"_inspektor"},
		desc: "Inspeksi tunas progresif per seksi panen: pokok diperiksa, temuan, over pruning, under pruning dan action plan.",
		needs: []Need{
			{"FieldOperation", "trx_inspeksitunasprogresif_header", []string{"id", "businessunitdivision_id", "transcode", "transdate", "inspector_id", "block_id",
				"seksi_panen", "is_deleted"}},
			{"FieldOperation", "trx_inspeksitunasprogresif_detail", []string{"id", "inspeksitunasheader_id", "is_deleted"}},
			{"FieldOperation", "trx_inspeksitunasprogresif_detailinput", []string{"inspeksitunasdetail_id", "param_id", "qty", "is_deleted"}},
			{"FieldOperation", "trx_inspeksitunasprogresif_actionplan", []string{"inspeksitunasheader_id", "is_deleted"}},
		},
		sql: inspSQL("trx_inspeksitunasprogresif_header", `to_char(h.transdate, 'YYYY-MM-DD') AS tgl, h.businessunitdivision_id AS _budiv, COALESCE(h.block_id, 0) AS _block,
    h.transcode, COALESCE(h.inspector_id, 0) AS _inspektor, h.seksi_panen`,
			"trx_inspeksitunasprogresif_detail", "inspeksitunasheader_id", "trx_inspeksitunasprogresif_detailinput", "inspeksitunasdetail_id",
			"trx_inspeksitunasprogresif_actionplan", "inspeksitunasheader_id", pcols, nil, "pokok_diperiksa", "pokok_temuan", "lainnya"),
		args: divArgs,
		cols: []Column{ct("afdeling", "Afdeling"), ct("blok", "Blok"), cd("tgl", "Tanggal"), ct("transcode", "No. Inspeksi"), ct("nik_inspektor", "NIK Inspektor"),
			ct("nama_inspektor", "Nama Inspektor"), {ID: "seksi_panen", Label: "Seksi Panen", Type: "int"}, ci("inspeksi", "Inspeksi"), ci("pokok_diperiksa", "Pokok Diperiksa"),
			ci("pokok_temuan", "Pokok Temuan"), cr("pct_temuan", "Temuan", "%", "pokok_temuan", "pokok_diperiksa", 100), cn("over_pruning", "Over Pruning", ""),
			cn("under_pruning", "Under Pruning", ""), cn("lainnya", "Lainnya", ""), ci("action_plan", "Action Plan")},
		prep: func(u *route.Unit, r Row) {
			inspPrep(u, r)
			zeroNil(r, "pokok_diperiksa", "pokok_temuan", "over_pruning", "under_pruning", "lainnya")
			r["pct_temuan"] = ratio(asFloat(r["pokok_temuan"])*100, asFloat(r["pokok_diperiksa"]))
		},
		drill: []string{"afdeling", "blok", "transcode"}, group: "afdeling_id", label: "afdeling", order: []string{"afdeling", "blok", "tgl", "transcode"},
		notes: []string{"Satu baris per inspeksi. Pokok temuan = pokok dengan qty > 0; persen temuan = pokok temuan ÷ pokok diperiksa."},
		empty: "Belum ada inspeksi tunas progresif pada periode ini.",
	}
}

// APD: personal protective equipment inspections.
func APD() List {
	return List{
		id: "apd", name: "Inspeksi APD", module: "Mutu & Inspeksi", maxDays: 366, scope: "sql", masters: jobCodeMasters, people: []string{"_inspektor", "_pekerja"},
		desc: "Inspeksi alat pelindung diri per pekerja dan kegiatan: alat diterima, alat dipakai, kelengkapan, item diperiksa, item sesuai dan action plan.",
		needs: []Need{
			{"FieldOperation", "trx_inspeksiapd_header", []string{"id", "businessunitdivision_id", "transcode", "transdate", "inspector_id", "worker_id", "activitycode_id",
				"block_id", "tools_received", "tools_used", "completeness_percentage", "is_deleted"}},
			{"FieldOperation", "trx_inspeksiapd_detail", []string{"inspeksiapd_header_id", "status", "is_deleted"}},
			{"FieldOperation", "trx_inspeksiapd_actionplan", []string{"inspeksiheader_id", "is_deleted"}},
		},
		sql: `WITH h AS (
  SELECT h.id AS _id, to_char(h.transdate, 'YYYY-MM-DD') AS tgl, h.businessunitdivision_id AS _budiv, COALESCE(h.block_id, 0) AS _block, h.transcode,
         COALESCE(h.activitycode_id, 0) AS _job, COALESCE(h.inspector_id, 0) AS _inspektor, COALESCE(h.worker_id, 0) AS _pekerja,
         COALESCE(h.tools_received, 0)::bigint AS alat_diterima, COALESCE(h.tools_used, 0)::bigint AS alat_dipakai, h.completeness_percentage::float8 AS kelengkapan_pct
  FROM ` + fo + `trx_inspeksiapd_header h
  WHERE h.is_deleted = false AND h.businessunitdivision_id = ANY($1::bigint[]) AND h.transdate >= $2::date AND h.transdate < $3::date
)
SELECT h.*, (SELECT count(*) FROM ` + fo + `trx_inspeksiapd_detail d WHERE d.inspeksiapd_header_id = h._id AND d.is_deleted = false) AS item_diperiksa,
       (SELECT count(*) FROM ` + fo + `trx_inspeksiapd_detail d WHERE d.inspeksiapd_header_id = h._id AND d.is_deleted = false AND d.status) AS item_sesuai,
       (SELECT count(*) FROM ` + fo + `trx_inspeksiapd_actionplan a WHERE a.inspeksiheader_id = h._id AND a.is_deleted = false) AS action_plan, int8(1) AS inspeksi
FROM h`,
		args: divArgs,
		cols: []Column{ct("afdeling", "Afdeling"), ct("kegiatan", "Kegiatan"), ct("blok", "Blok"), cd("tgl", "Tanggal"), ct("transcode", "No. Inspeksi"),
			ct("nik_inspektor", "NIK Inspektor"), ct("nama_inspektor", "Nama Inspektor"), ct("nik_pekerja", "NIK Pekerja"), ct("nama_pekerja", "Nama Pekerja"),
			ci("inspeksi", "Inspeksi"), ci("alat_diterima", "Alat Diterima"), ci("alat_dipakai", "Alat Dipakai"),
			cr("kelengkapan_pct", "Kelengkapan", "%", "alat_dipakai", "alat_diterima", 100), ci("item_diperiksa", "Item Diperiksa"), ci("item_sesuai", "Item Sesuai"),
			ci("action_plan", "Action Plan")},
		prep: func(u *route.Unit, r Row) {
			inspPrep(u, r)
			r["kegiatan"] = jobCode(u, r["_job"])
		},
		drill: []string{"afdeling", "kegiatan", "transcode"}, group: "afdeling_id", label: "afdeling", order: []string{"afdeling", "kegiatan", "tgl", "transcode"},
		notes: []string{"Satu baris per inspeksi APD. Kelengkapan per baris = nilai tersimpan DOPIMS; subtotal = alat dipakai ÷ alat diterima. Item sesuai = rincian berstatus sesuai."},
		empty: "Belum ada inspeksi APD pada periode ini.",
	}
}

// InspeksiBibit: nursery inspections. The header's nik_mandor / nik_worker hold an ms_employee_personal id as text.
func InspeksiBibit() List {
	pcols := []pcol{{"bibit_rusak", []string{"1542123829579485184"}}, {"bentuk_bulat", []string{"1542377681075572736"}}}
	return List{
		id: "inspeksibibit", name: "Inspeksi Bibitan", module: "Mutu & Inspeksi", maxDays: 366, scope: "sql", masters: func(u *route.Unit) string {
			if u.JobCodesErr != "" {
				return u.JobCodesErr
			}
			return u.NurseryErr
		},
		desc: "Inspeksi perawatan bibitan per batch dan pekerja: titik diperiksa, bibit rusak, bentuk bulat dan action plan.",
		needs: []Need{
			{"FieldOperation", "trx_inspeksibibitan_header", []string{"id", "businessunitdivision_id", "transcode", "transdate", "upkeepdate", "activitycode_id", "nik_mandor",
				"nik_worker", "batchheader_id", "is_deleted"}},
			{"FieldOperation", "trx_inspeksibibitan_detail", []string{"id", "inspeksibibitanheader_id", "is_deleted"}},
			{"FieldOperation", "trx_inspeksibibitan_detailinput", []string{"inspeksibibitandetail_id", "param_id", "qty", "is_deleted"}},
			{"FieldOperation", "trx_inspeksibibitan_actionplan", []string{"inspeksibibitanheader_id", "is_deleted"}},
		},
		sql: inspSQL("trx_inspeksibibitan_header", `to_char(h.transdate, 'YYYY-MM-DD') AS tgl, `+dateSQL("h.upkeepdate")+` AS tgl_rawat, h.businessunitdivision_id AS _budiv,
    h.transcode, COALESCE(h.batchheader_id, 0) AS _batch, COALESCE(h.activitycode_id, 0) AS _job, btrim(h.nik_mandor) AS _pmandor, btrim(h.nik_worker) AS _ppekerja`,
			"trx_inspeksibibitan_detail", "inspeksibibitanheader_id", "trx_inspeksibibitan_detailinput", "inspeksibibitandetail_id",
			"trx_inspeksibibitan_actionplan", "inspeksibibitanheader_id", pcols, nil, "titik_diperiksa", "", "lainnya"),
		args: divArgs,
		cols: []Column{ct("afdeling", "Afdeling"), ct("batch_key", "Batch"), cd("tgl", "Tanggal"), cd("tgl_rawat", "Tanggal Rawat"), ct("transcode", "No. Inspeksi"),
			ct("batch_id", "ID Batch"), ct("batch", "Kode Batch"), ct("kegiatan", "Kegiatan"), ct("nik_mandor", "NIK Mandor"), ct("nama_mandor", "Nama Mandor"),
			ct("nik_pekerja", "NIK Pekerja"), ct("nama_pekerja", "Nama Pekerja"), ci("inspeksi", "Inspeksi"), ci("titik_diperiksa", "Titik Diperiksa"),
			cn("bibit_rusak", "Bibit Rusak", ""), cn("bentuk_bulat", "Bentuk Bulat", ""), cn("lainnya", "Lainnya", ""), ci("action_plan", "Action Plan")},
		prep: func(u *route.Unit, r Row) {
			inspPrep(u, r)
			zeroNil(r, "titik_diperiksa", "bibit_rusak", "bentuk_bulat", "lainnya")
			r["batch"], _ = batchLabel(u, r["_batch"])
			r["batch_id"] = itoa(r["_batch"])
			r["kegiatan"] = jobCode(u, r["_job"])
		},
		enrich: personalPeople,
		post:   func(_ *route.Unit, rows []Row) []Row { batchKeys(rows); return rows },
		drill:  []string{"afdeling", "batch_key", "transcode"}, group: "afdeling_id", label: "afdeling", order: []string{"afdeling", "batch_key", "tgl", "transcode"},
		notes: []string{"Satu baris per inspeksi bibitan. Titik diperiksa = jumlah rincian. Mandor dan pekerja tersimpan sebagai id karyawan; NIK diambil dari data kerja karyawan itu (yang terbaru)."},
		empty: "Belum ada inspeksi bibitan pada periode ini.",
	}
}

// personalPeople sets nik_/nama_ of the bibitan mandor and worker (ms_employee_personal ids as text): the latest
// workinfo of the BU, else (a worker moved between BUs) the latest workinfo of any BU from the master, NIK only;
// a text that is no known id is shown as it is.
var personalPeople = personalFill([][2]string{{"_pmandor", "mandor"}, {"_ppekerja", "pekerja"}})

// personalFill: the same for any fields {row field holding the personal id, stem of nik_/nama_}.
func personalFill(fields [][2]string) func(ctx context.Context, _ pgx.Tx, u *route.Unit, _ Params, rows []Row) ([]string, error) {
	return func(ctx context.Context, _ pgx.Tx, u *route.Unit, _ Params, rows []Row) ([]string, error) {
		type ref struct {
			r    Row
			stem string
			pid  int64
		}
		var todo []ref
		seen := map[int64]bool{}
		var ids []int64
		for _, r := range rows {
			for _, f := range fields {
				nik, name, pid := personalNIK(u, r[f[0]])
				r["nik_"+f[1]], r["nama_"+f[1]] = nik, name
				if pid != 0 {
					todo = append(todo, ref{r, f[1], pid})
					if !seen[pid] {
						seen[pid] = true
						ids = append(ids, pid)
					}
				}
			}
		}
		if len(ids) == 0 {
			return nil, nil
		}
		found := map[int64]string{}
		err := u.Master(ctx, func(tx pgx.Tx) error {
			q, err := tx.Query(ctx, `SELECT DISTINCT ON (employee_id) employee_id, COALESCE(nik, '') FROM ms_employee_workinfo
WHERE employee_id = ANY($1::bigint[]) ORDER BY employee_id, id DESC`, ids)
			if err != nil {
				return err
			}
			defer q.Close()
			for q.Next() {
				var id int64
				var nik string
				if err := q.Scan(&id, &nik); err != nil {
					return err
				}
				found[id] = strings.TrimSpace(nik)
			}
			return q.Err()
		})
		if err != nil { // the report still works: the stored text is shown
			return []string{"NIK pekerja BU lain belum bisa dibaca dari master; ditampilkan id karyawannya."}, nil
		}
		for _, t := range todo {
			if n := found[t.pid]; n != "" {
				t.r["nik_"+t.stem] = n
			}
		}
		return nil, nil
	}
}

// personalNIK: the NIK and name of an ms_employee_personal id given as text (its latest workinfo of the BU); not
// found: the text as it is, and the id to look up in other BUs (0 when the text is no id).
func personalNIK(u *route.Unit, v any) (string, string, int64) {
	s, _ := v.(string)
	s = strings.TrimSpace(s)
	if s == "" || s == "-" {
		return "-", "-", 0
	}
	pid, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return s, "-", 0
	}
	var best int64
	var e route.Employee
	for id, x := range u.Employees {
		if x.EmployeeID == pid && id > best {
			best, e = id, x
		}
	}
	if best != 0 {
		return dashed(e.NIK), dashed(e.Name), 0
	}
	return s, "-", pid
}

// EDSampling: harvest ticket sampling (ED) per harvest date × afdeling.
func EDSampling() List {
	return List{
		id: "edsampling", name: "ED Sampling Panen", module: "Mutu & Inspeksi", maxDays: 366, scope: "sql",
		desc: "Sampling tiket panen (ED) per tanggal panen dan afdeling: tiket sampel, baris verifikasi dan qty verifikasi.",
		needs: []Need{
			{"FieldOperation", "trx_ed_sampling_header", []string{"id", "harvest_date", "is_deleted"}},
			{"FieldOperation", "trx_ed_sampling_detail", []string{"id", "samplingheader_id", "businessunitdivision_id", "is_deleted"}},
			{"FieldOperation", "trx_ed_verification", []string{"id", "samplingdetail_id", "qty", "is_deleted"}},
		},
		sql: `SELECT to_char(h.harvest_date, 'YYYY-MM-DD') AS tgl_panen, d.businessunitdivision_id AS _budiv, count(DISTINCT d.id) AS tiket_sampel,
       count(v.id) AS baris_verifikasi, COALESCE(sum(v.qty), 0)::float8 AS qty_verifikasi
FROM ` + fo + `trx_ed_sampling_header h
JOIN ` + fo + `trx_ed_sampling_detail d ON d.samplingheader_id = h.id AND d.is_deleted = false AND d.businessunitdivision_id = ANY($1::bigint[])
LEFT JOIN ` + fo + `trx_ed_verification v ON v.samplingdetail_id = d.id AND v.is_deleted = false
WHERE h.is_deleted = false AND h.harvest_date >= $2::date AND h.harvest_date < $3::date
GROUP BY h.harvest_date, d.businessunitdivision_id`,
		args: divArgs,
		cols: []Column{ct("afdeling", "Afdeling"), cd("tgl_panen", "Tanggal Panen"), ci("tiket_sampel", "Tiket Sampel"), ci("baris_verifikasi", "Baris Verifikasi"),
			cn("qty_verifikasi", "Qty Verifikasi", "")},
		prep:  inspPrep,
		drill: []string{"afdeling", "tgl_panen"}, group: "afdeling_id", label: "afdeling", order: []string{"afdeling", "tgl_panen"},
		notes: []string{"Per tanggal panen dan afdeling tiket sampel. Afdeling dari rincian sampel (header sampling tidak punya afdeling)."},
		empty: "Belum ada data ED sampling.",
	}
}
