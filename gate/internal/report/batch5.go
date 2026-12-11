package report

import (
	"fmt"
	"strconv"
	"strings"

	"dod/gate/internal/route"
)

// Batch 5 (definitions from DOPIMS, 11 Dec 2026; owner approved in this session): traction & workshop, contracts,
// block population, nursery and overtime. GPS, photos and engine / chassis numbers are not read (not granted).

// hmSQL: 'HH:MM' text as decimal hours (0 when empty or malformed).
func hmSQL(x string) string {
	return `COALESCE(CASE WHEN btrim(` + x + `) ~ '^[0-9]+:[0-9]{1,2}$' THEN split_part(btrim(` + x + `), ':', 1)::numeric + split_part(btrim(` + x +
		`), ':', 2)::numeric / 60 END, 0)`
}

// jamMenitSQL: 'X Jam Y Menit' text as decimal hours (0 when it does not match).
func jamMenitSQL(x string) string {
	return `COALESCE(((regexp_match(` + x + `, '([0-9]+)\s*Jam\s*([0-9]+)\s*Menit'))[1])::numeric + ((regexp_match(` + x +
		`, '([0-9]+)\s*Jam\s*([0-9]+)\s*Menit'))[2])::numeric / 60, 0)`
}

func fleetMasters(u *route.Unit) string { return u.FleetErr }

// vehicleLabel: the code and name of a vehicle id (string field) from the master.
func vehicleLabel(u *route.Unit, id any, fallback string) (string, string) {
	var vid int64
	switch x := id.(type) {
	case int64:
		vid = x
	case string:
		vid, _ = strconv.ParseInt(x, 10, 64)
	}
	if v, ok := u.Fleet[vid]; ok && strings.TrimSpace(v.Code) != "" {
		return strings.TrimSpace(v.Code), dashed(v.Name)
	}
	if f := strings.TrimSpace(fallback); f != "" && f != "-" {
		return f, "-"
	}
	if vid == 0 {
		return "TANPA KENDARAAN", "-"
	}
	return "#" + strconv.FormatInt(vid, 10), "-"
}

// divCode: the code of an ms_division id ("-" when none).
func divCode(u *route.Unit, id any) string {
	d, _ := id.(int64)
	if d == 0 {
		return "-"
	}
	if c := strings.TrimSpace(u.DivCodes[d]); c != "" {
		return c
	}
	return "#" + strconv.FormatInt(d, 10)
}

// budivCode: the code of an ms_businessunitdivision id of the BU ("-" when none).
func budivCode(u *route.Unit, id any) string {
	d, _ := id.(int64)
	if dv, ok := u.Division(d); ok && dv.Code != "" {
		return dv.Code
	}
	if d == 0 {
		return "-"
	}
	return "#" + strconv.FormatInt(d, 10)
}

func blockCode(u *route.Unit, id any) string {
	b, _ := id.(int64)
	blok, _, _ := blockLabel(u, b, "")
	return blok
}

func cr(id, label, unit string, num, den string, scale float64) Column {
	return Column{ID: id, Label: label, Type: "num", Unit: unit, Decimals: 2, Num: num, Den: den, Scale: scale}
}

// Utilisasi: Utilisasi Kendaraan per date × vehicle from the traction activities.
func Utilisasi() List {
	return List{
		id: "utilisasi", name: "Utilisasi Kendaraan", module: "Traksi & Workshop", maxDays: 366, scope: "bu", masters: fleetMasters,
		desc: "Pemakaian kendaraan per tanggal: jenis RKH, trip, KM/HM, jam operasi, rusak, istirahat, jam tersedia dan utilisasi.",
		needs: []Need{
			{"TractionWorkshop", "tr_tractionvehicleactivity", []string{"id", "rkh_type", "businessunit_id", "activity_date", "vehicle_id", "is_deleted"}},
			{"TractionWorkshop", "tr_tractionvehicleactivitydetail", []string{"activity_header_id", "awal", "akhir", "trip", "jam_operasi", "jam_rusak", "jam_istirahat",
				"jam_tersedia", "is_deleted"}},
		},
		sql: `SELECT to_char(h.activity_date, 'YYYY-MM-DD') AS tgl, COALESCE(h.vehicle_id, 0) AS _veh, string_agg(DISTINCT h.rkh_type, ', ') AS jenis_rkh,
       count(*) AS baris, COALESCE(sum(d.trip), 0)::bigint AS trip, COALESCE(sum(d.akhir - d.awal), 0)::float8 AS km_hm,
       sum(` + hmSQL("d.jam_operasi") + `)::float8 AS jam_operasi, sum(` + hmSQL("d.jam_rusak") + `)::float8 AS jam_rusak,
       sum(` + hmSQL("d.jam_istirahat") + `)::float8 AS jam_istirahat, max(` + jamMenitSQL("d.jam_tersedia") + `)::float8 AS jam_tersedia
FROM "TractionWorkshop".tr_tractionvehicleactivity h
JOIN "TractionWorkshop".tr_tractionvehicleactivitydetail d ON d.activity_header_id = h.id AND d.is_deleted = false
WHERE h.is_deleted = false AND h.businessunit_id = $1::bigint AND h.activity_date >= $2::date AND h.activity_date < $3::date
GROUP BY h.activity_date, h.vehicle_id`,
		args: buArgs,
		cols: []Column{ct("jenis_rkh", "Jenis RKH"), ct("kendaraan", "Kendaraan"), cd("tgl", "Tanggal"), ct("nama_kendaraan", "Nama Kendaraan"), ci("baris", "Baris"),
			ci("trip", "Trip"), cn("km_hm", "KM/HM", ""), cn("jam_operasi", "Jam Operasi", "jam"), cn("jam_rusak", "Jam Rusak", "jam"),
			cn("jam_istirahat", "Jam Istirahat", "jam"), cn("jam_tersedia", "Jam Tersedia", "jam"), cr("utilisasi_pct", "Utilisasi", "%", "jam_operasi", "jam_tersedia", 100)},
		prep: func(u *route.Unit, r Row) {
			r["kendaraan"], r["nama_kendaraan"] = vehicleLabel(u, r["_veh"], "")
			r["utilisasi_pct"] = ratio(asFloat(r["jam_operasi"])*100, asFloat(r["jam_tersedia"]))
		},
		drill: []string{"jenis_rkh", "kendaraan", "tgl"}, group: "jenis_rkh", label: "jenis_rkh", order: []string{"jenis_rkh", "kendaraan", "tgl"},
		notes: []string{"Per kendaraan per tanggal dari aktivitas traksi. Jam HH:MM dijadikan jam desimal; jam tersedia = terbesar hari itu. Utilisasi = jam operasi ÷ jam tersedia (subtotal: jumlah ÷ jumlah). Laporan tingkat BU (aktivitas traksi tidak punya afdeling)."},
		empty: "Belum ada aktivitas traksi pada periode ini.",
	}
}

// Ritase: trips per date × vehicle × route (details with trip > 0).
func Ritase() List {
	return List{
		id: "ritase", name: "Ritase & Ton-Km", module: "Traksi & Workshop", maxDays: 366, scope: "bu", masters: fleetMasters,
		desc: "Ritase kendaraan per tanggal dan rute (asal → tujuan): jumlah rit, janjang, kg, jarak dan ton-km.",
		needs: []Need{
			{"TractionWorkshop", "tr_tractionvehicleactivity", []string{"id", "businessunit_id", "activity_date", "vehicle_id", "is_deleted"}},
			{"TractionWorkshop", "tr_tractionvehicleactivitydetail", []string{"activity_header_id", "awal", "akhir", "trip", "qty_janjang", "qty_kilogram",
				"angkutan_dari", "angkutan_ke", "is_deleted"}},
		},
		sql: `SELECT to_char(h.activity_date, 'YYYY-MM-DD') AS tgl, COALESCE(h.vehicle_id, 0) AS _veh, COALESCE(btrim(d.angkutan_dari), '') AS dari,
       COALESCE(btrim(d.angkutan_ke), '') AS ke, count(*) AS ritase, COALESCE(sum(d.qty_janjang), 0)::float8 AS janjang,
       COALESCE(sum(d.qty_kilogram), 0)::float8 AS kg, COALESCE(sum(d.akhir - d.awal), 0)::float8 AS jarak,
       COALESCE(sum(d.qty_kilogram / 1000 * (d.akhir - d.awal)), 0)::float8 AS ton_km
FROM "TractionWorkshop".tr_tractionvehicleactivity h
JOIN "TractionWorkshop".tr_tractionvehicleactivitydetail d ON d.activity_header_id = h.id AND d.is_deleted = false AND d.trip > 0
WHERE h.is_deleted = false AND h.businessunit_id = $1::bigint AND h.activity_date >= $2::date AND h.activity_date < $3::date
GROUP BY h.activity_date, h.vehicle_id, 3, 4`,
		args: buArgs,
		cols: []Column{ct("kendaraan", "Kendaraan"), cd("tgl", "Tanggal"), ct("rute", "Rute"), ct("dari", "Dari"), ct("ke", "Ke"), ci("ritase", "Ritase"),
			{ID: "janjang", Label: "Janjang", Type: "num", Unit: "jjg", Sum: true}, cn("kg", "Kg", "kg"), cn("jarak", "Jarak", "km"),
			{ID: "ton_km", Label: "Ton-Km", Type: "num", Decimals: 3, Sum: true}},
		prep: func(u *route.Unit, r Row) {
			r["kendaraan"], _ = vehicleLabel(u, r["_veh"], "")
			r["rute"] = itoa(r["dari"]) + " → " + itoa(r["ke"])
		},
		drill: []string{"kendaraan", "tgl", "rute"}, order: []string{"kendaraan", "tgl", "rute"},
		notes: []string{"Hanya rincian aktivitas dengan trip > 0. Ritase = jumlah rincian; jarak = KM/HM akhir − awal; ton-km = kg ÷ 1000 × jarak. Laporan tingkat BU."},
		empty: "Belum ada ritase kendaraan pada periode ini.",
	}
}

// PinjamKendaraan: vehicle lending requests (lend_type PERMINTAAN) where the BU borrows or lends.
func PinjamKendaraan() List {
	return List{
		id: "pinjamkendaraan", name: "Pinjam Pakai Kendaraan", module: "Traksi & Workshop", maxDays: 366, scope: "bu",
		desc: "Permintaan pinjam kendaraan antar BU: unit diminta, dikirim, dikembalikan, pemenuhan dan pengembalian.",
		needs: []Need{
			{"TractionWorkshop", "tr_tractionlendvehicle", []string{"id", "lend_type", "lend_header_no", "businessunit_id", "businessunit_id_target", "lend_date",
				"return_date", "status", "is_deleted"}},
			{"TractionWorkshop", "tr_tractionlendvehicledetail", []string{"lend_header_id", "qty", "is_deleted"}},
			{"TractionWorkshop", "tr_tractionverifylendvehicle", []string{"id", "verifylend_header_no", "lend_header_no", "is_deleted"}},
			{"TractionWorkshop", "tr_tractionverifylendvehicledetail", []string{"verifylend_header_id", "vehicle_id", "is_deleted"}},
			{"TractionWorkshop", "tr_tractionreturnlendvehicle", []string{"id", "lend_header_no", "is_deleted"}},
			{"TractionWorkshop", "tr_tractionreturnlendvehicledetail", []string{"returnlend_header_id", "vehicle_id", "is_deleted"}},
		},
		sql: `SELECT to_char(l.lend_date, 'YYYY-MM-DD') AS tgl, l.lend_header_no AS no_permintaan,
       CASE WHEN l.businessunit_id = $1::bigint THEN 'PINJAM' ELSE 'DIPINJAMI' END AS arah, COALESCE(l.businessunit_id, 0) AS _bu_peminjam,
       COALESCE(l.businessunit_id_target, 0) AS _bu_pemberi, l.status, to_char(l.return_date, 'YYYY-MM-DD') AS rencana_kembali,
       (SELECT COALESCE(sum(d.qty), 0) FROM "TractionWorkshop".tr_tractionlendvehicledetail d WHERE d.lend_header_id = l.id AND d.is_deleted = false)::bigint AS unit_minta,
       (SELECT count(DISTINCT vd.vehicle_id) FROM "TractionWorkshop".tr_tractionverifylendvehicle v
          JOIN "TractionWorkshop".tr_tractionverifylendvehicledetail vd ON vd.verifylend_header_id = v.id AND vd.is_deleted = false
          WHERE v.is_deleted = false AND v.lend_header_no = l.lend_header_no) AS unit_kirim,
       (SELECT count(DISTINCT rd.vehicle_id) FROM "TractionWorkshop".tr_tractionverifylendvehicle v
          JOIN "TractionWorkshop".tr_tractionreturnlendvehicle t ON t.lend_header_no = v.verifylend_header_no AND t.is_deleted = false
          JOIN "TractionWorkshop".tr_tractionreturnlendvehicledetail rd ON rd.returnlend_header_id = t.id AND rd.is_deleted = false
          WHERE v.is_deleted = false AND v.lend_header_no = l.lend_header_no) AS unit_kembali,
       int8(1) AS permintaan
FROM "TractionWorkshop".tr_tractionlendvehicle l
WHERE l.is_deleted = false AND l.lend_type = 'PERMINTAAN' AND (l.businessunit_id = $1::bigint OR l.businessunit_id_target = $1::bigint)
  AND l.lend_date >= $2::date AND l.lend_date < $3::date`,
		args: buArgs,
		cols: []Column{ct("arah", "Arah"), ct("pemenuhan", "Pemenuhan"), ct("permintaan_label", "Permintaan"), cd("tgl", "Tanggal"), ct("no_permintaan", "No. Permintaan"),
			ct("bu_peminjam", "BU Peminjam"), ct("bu_pemberi", "BU Pemberi"), ct("status", "Status"), cd("rencana_kembali", "Rencana Kembali"),
			ci("permintaan", "Permintaan"), ci("unit_minta", "Unit Diminta"), ci("unit_kirim", "Unit Dikirim"), ci("unit_kembali", "Unit Kembali"),
			ct("pengembalian", "Pengembalian")},
		prep: func(u *route.Unit, r Row) {
			bu := func(k string) string {
				id, _ := r[k].(int64)
				if c := u.BUCodes[id]; c != "" {
					return c
				}
				return "#" + strconv.FormatInt(id, 10)
			}
			r["bu_peminjam"], r["bu_pemberi"] = bu("_bu_peminjam"), bu("_bu_pemberi")
			r["bu_peminjam_id"], r["bu_pemberi_id"] = itoa(r["_bu_peminjam"]), itoa(r["_bu_pemberi"])
			minta, kirim, kembali := r["unit_minta"].(int64), r["unit_kirim"].(int64), r["unit_kembali"].(int64)
			st := strings.ToUpper(itoa(r["status"]))
			switch {
			case st == "REJECTED" || strings.HasPrefix(st, "CANCEL"):
				r["pemenuhan"] = "TIDAK TERPENUHI"
			case kirim == 0:
				r["pemenuhan"] = "BELUM DIKIRIM"
			case kirim < minta:
				r["pemenuhan"] = "SEBAGIAN"
			default:
				r["pemenuhan"] = "TERPENUHI"
			}
			switch {
			case kirim > kembali:
				r["pengembalian"] = "BELUM KEMBALI"
			case kirim > 0:
				r["pengembalian"] = "KEMBALI"
			default:
				r["pengembalian"] = "-"
			}
			r["permintaan_label"] = itoa(r["no_permintaan"]) + " · " + itoa(r["tgl"])
		},
		drill: []string{"arah", "pemenuhan", "permintaan_label"}, group: "arah", label: "arah", order: []string{"arah", "pemenuhan", "tgl", "no_permintaan"},
		notes: []string{"Satu baris per permintaan pinjam kendaraan (PINJAM: BU ini meminjam; DIPINJAMI: BU lain meminjam dari BU ini). Unit dikirim dari serah terima, unit kembali dari pengembalian. TIDAK TERPENUHI bila ditolak/batal; BELUM KEMBALI bila unit dikirim lebih banyak dari yang kembali."},
		empty: "Belum ada permintaan pinjam kendaraan pada periode ini.",
		extra: func(_ *route.Unit, rows []Row) []string {
			n := 0
			for _, r := range rows {
				if r["pengembalian"] == "BELUM KEMBALI" {
					n++
				}
			}
			if n > 0 {
				return []string{fmt.Sprintf("Bertanda: %d permintaan unitnya BELUM KEMBALI.", n)}
			}
			return nil
		},
	}
}

// MintaKendaraan: requests for FFB transport units per afdeling (trx_vehiclerequest).
func MintaKendaraan() List {
	return List{
		id: "mintakendaraan", name: "Permintaan Kendaraan TBS", module: "Traksi & Workshop", maxDays: 366, scope: "budiv",
		desc: "Permintaan unit angkut TBS per afdeling per hari: kg taksasi, kebutuhan unit, total kg dan unit TBS BU yang beroperasi hari itu.",
		needs: []Need{
			{"FieldOperation", "trx_vehiclerequest", []string{"businessunitdivision_id", "transcode", "transdate", "kg_taksasi", "dt_summary_kebutuhan_unit",
				"dt_summary_total_kg", "is_deleted"}},
			{"TractionWorkshop", "tr_tractionvehicleactivity", []string{"rkh_type", "businessunit_id", "activity_date", "vehicle_id", "is_deleted"}},
		},
		sql: `SELECT v.businessunitdivision_id AS _budiv, to_char(v.transdate, 'YYYY-MM-DD') AS tgl, v.transcode, v.kg_taksasi::float8 AS kg_taksasi,
       v.dt_summary_kebutuhan_unit::float8 AS kebutuhan_unit, v.dt_summary_total_kg::float8 AS total_kg,
       (SELECT count(DISTINCT a.vehicle_id) FROM "TractionWorkshop".tr_tractionvehicleactivity a
          WHERE a.is_deleted = false AND a.businessunit_id = $4::bigint AND a.rkh_type = 'TBS' AND a.activity_date = v.transdate::date) AS unit_tbs_bu_hari_itu,
       int8(1) AS permintaan
FROM "FieldOperation".trx_vehiclerequest v
WHERE v.is_deleted = false AND v.businessunitdivision_id = ANY($1::bigint[]) AND v.transdate >= $2::date AND v.transdate < $3::date`,
		args: func(u *route.Unit, p Params) []any {
			return []any{u.DivisionIDs(), p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02"), u.ID}
		},
		cols: []Column{ct("afdeling", "Afdeling"), cd("tgl", "Tanggal"), ct("transcode", "No. Permintaan"), ci("permintaan", "Permintaan"),
			cn("kg_taksasi", "Kg Taksasi", "kg"), cn("kebutuhan_unit", "Kebutuhan Unit", "unit"), cn("total_kg", "Total Kg", "kg"),
			{ID: "unit_tbs_bu_hari_itu", Label: "Unit TBS BU Hari Itu", Type: "int"}},
		prep: func(u *route.Unit, r Row) {
			r["afdeling"] = budivCode(u, r["_budiv"])
			r["afdeling_id"] = itoa(r["_budiv"])
		},
		drill: []string{"afdeling", "tgl", "transcode"}, group: "afdeling_id", label: "afdeling", order: []string{"afdeling", "tgl", "transcode"},
		notes: []string{"Satu baris per permintaan kendaraan angkut TBS. Unit TBS BU hari itu = kendaraan berbeda dengan aktivitas TBS di BU pada tanggal yang sama (tingkat BU, tidak dijumlah)."},
		empty: "Belum ada permintaan kendaraan TBS pada periode ini.",
	}
}

// WorkOrder: one row per work order (tr_workorder tanggal in the period): progress, completion, backlog age.
func WorkOrder() List {
	return List{
		id: "workorder", name: "Work Order Workshop", module: "Traksi & Workshop", maxDays: 366, scope: "bu", masters: fleetMasters,
		desc: "Work order workshop per dokumen: jenis task, unit, kendaraan, tanggal masuk, progres, tanggal selesai, lama pengerjaan dan umur backlog.",
		needs: []Need{
			{"TractionWorkshop", "tr_workorder", []string{"id", "businessunit_id", "nomor", "nomor_wo_request", "tanggal", "tanggalmasuk", "kmhmmasuk", "jenistask",
				"tipeunit", "jenisworkshop", "penyebabkerusakan", "status", "is_deleted"}},
			{"TractionWorkshop", "tr_workorderdetailvehicle", []string{"workorder_id", "vehicle_id", "vehicle_name", "is_deleted"}},
			{"TractionWorkshop", "tr_workshopactivity", []string{"workorder_id", "tanggal", "totalprogress", "is_deleted"}},
		},
		sql: `SELECT to_char(w.tanggal, 'YYYY-MM-DD') AS tanggal, w.nomor AS nomor_wo, w.nomor_wo_request AS nomor_wr, w.jenistask AS jenis_task,
       w.tipeunit AS tipe_unit, w.jenisworkshop AS jenis_workshop,
       (SELECT string_agg(DISTINCT dv.vehicle_id::text, ',') FROM "TractionWorkshop".tr_workorderdetailvehicle dv WHERE dv.workorder_id = w.id AND dv.is_deleted = false) AS _veh,
       (SELECT string_agg(DISTINCT dv.vehicle_name, ',') FROM "TractionWorkshop".tr_workorderdetailvehicle dv WHERE dv.workorder_id = w.id AND dv.is_deleted = false) AS _vehname,
       to_char(w.tanggalmasuk, 'YYYY-MM-DD') AS tgl_masuk, w.kmhmmasuk::float8 AS kmhm_masuk, w.penyebabkerusakan AS penyebab,
       COALESCE(a.progress, 0)::float8 AS progress, to_char(a.selesai, 'YYYY-MM-DD') AS tgl_selesai, (a.selesai - w.tanggalmasuk)::bigint AS lama_hari,
       CASE WHEN a.selesai IS NULL THEN 'BACKLOG' ELSE 'SELESAI' END AS status_wo,
       CASE WHEN a.selesai IS NULL THEN (($3::date - 1) - w.tanggalmasuk)::bigint END AS umur_backlog, w.status, int8(1) AS wo,
       (a.selesai IS NULL)::int::bigint AS backlog
FROM "TractionWorkshop".tr_workorder w
LEFT JOIN LATERAL (
  SELECT max(x.totalprogress) AS progress, min(x.tanggal) FILTER (WHERE x.totalprogress >= 100) AS selesai
  FROM "TractionWorkshop".tr_workshopactivity x WHERE x.workorder_id = w.id AND x.is_deleted = false
) a ON true
WHERE w.is_deleted = false AND w.businessunit_id = $1::bigint AND w.tanggal >= $2::date AND w.tanggal < $3::date`,
		args: buArgs,
		cols: []Column{ct("status_wo", "Status WO"), ct("kendaraan", "Kendaraan"), ct("nomor_wo", "No. WO"), cd("tanggal", "Tanggal"), ct("nomor_wr", "No. WR"),
			ct("jenis_task", "Jenis Task"), ct("tipe_unit", "Tipe Unit"), ct("jenis_workshop", "Jenis Workshop"), cd("tgl_masuk", "Tanggal Masuk"),
			cv("kmhm_masuk", "KM/HM Masuk", ""), ct("penyebab", "Penyebab"), ci("wo", "WO"), ci("backlog", "Backlog"), cv("progress", "Progres", "%"),
			cd("tgl_selesai", "Tanggal Selesai"), {ID: "lama_hari", Label: "Lama", Type: "int", Unit: "hari"},
			{ID: "umur_backlog", Label: "Umur Backlog", Type: "int", Unit: "hari"}, ct("status", "Status")},
		prep: func(u *route.Unit, r Row) {
			ids, _ := r["_veh"].(string)
			names, _ := r["_vehname"].(string)
			var codes []string
			for _, id := range strings.Split(ids, ",") {
				if id = strings.TrimSpace(id); id != "" {
					c, _ := vehicleLabel(u, id, "")
					codes = append(codes, c)
				}
			}
			if len(codes) == 0 {
				codes = []string{dashed(names)}
			}
			r["kendaraan"] = strings.Join(codes, ", ")
		},
		drill: []string{"status_wo", "kendaraan", "nomor_wo"}, group: "status_wo", label: "status_wo", order: []string{"status_wo", "kendaraan", "tanggal", "nomor_wo"},
		notes: []string{"Satu baris per work order. Progres = progres total terbesar dari aktivitas workshop; selesai = tanggal pertama progres ≥ 100%. Belum selesai = BACKLOG, umurnya dihitung dari tanggal masuk sampai tanggal akhir periode. Laporan tingkat BU."},
		empty: "Belum ada work order pada periode ini.",
		extra: func(_ *route.Unit, rows []Row) []string {
			n := 0
			for _, r := range rows {
				if r["status_wo"] == "BACKLOG" {
					n++
				}
			}
			if n > 0 {
				return []string{fmt.Sprintf("Bertanda: %d work order BACKLOG.", n)}
			}
			return nil
		},
	}
}

// PM: preventive maintenance schedules (tanggalmasuk in the period, or not yet done) against the vehicle's km/hm.
func PM() List {
	return List{
		id: "pm", name: "Preventive Maintenance", module: "Traksi & Workshop", maxDays: 366, scope: "bu", masters: fleetMasters,
		desc: "Jadwal perawatan berkala per kendaraan: target KM/HM, toleransi, KM/HM terakhir, penyelesaian, dan tanda terlambat.",
		needs: []Need{{"TractionWorkshop", "tr_preventivemaintenance", []string{"businessunit_id", "vehicle_id", "tanggalmasuk", "jenistask", "tipeunit",
			"task_name_snapshot", "meter_type", "target_kmhm", "tolerance_kmhm", "completed_at", "completed_kmhm", "execution_status", "documentstatus", "is_deleted"}}},
		sql: `SELECT COALESCE(m.vehicle_id, 0) AS _veh, to_char(m.tanggalmasuk, 'YYYY-MM-DD') AS tgl_masuk, m.task_name_snapshot AS task, m.jenistask AS jenis_task,
       m.tipeunit AS tipe_unit, m.meter_type AS meter, m.target_kmhm::float8 AS target_kmhm, m.tolerance_kmhm::float8 AS toleransi_kmhm,
       to_char(m.completed_at, 'YYYY-MM-DD') AS tgl_selesai, m.completed_kmhm::float8 AS kmhm_selesai, m.execution_status AS status_eksekusi,
       m.documentstatus AS status_dokumen, int8(1) AS jadwal
FROM "TractionWorkshop".tr_preventivemaintenance m
WHERE m.is_deleted = false AND m.businessunit_id = $1::bigint
  AND ((m.tanggalmasuk >= $2::date AND m.tanggalmasuk < $3::date) OR m.completed_at IS NULL)`,
		args: buArgs,
		cols: []Column{ct("tanda", "Tanda"), ct("kendaraan", "Kendaraan"), ct("jadwal_label", "Jadwal"), cd("tgl_masuk", "Tanggal Masuk"), ct("task", "Task"),
			ct("jenis_task", "Jenis Task"), ct("tipe_unit", "Tipe Unit"), ct("meter", "Meter"), cv("target_kmhm", "Target KM/HM", ""),
			cv("toleransi_kmhm", "Toleransi", ""), cv("kmhm_terakhir", "KM/HM Terakhir", ""), cd("tgl_selesai", "Tanggal Selesai"),
			cv("kmhm_selesai", "KM/HM Selesai", ""), ci("jadwal", "Jadwal"), ct("status_eksekusi", "Status Eksekusi"), ct("status_dokumen", "Status Dokumen")},
		prep: func(u *route.Unit, r Row) {
			r["kendaraan"], _ = vehicleLabel(u, r["_veh"], "")
			vid, _ := r["_veh"].(int64)
			var last *float64
			if v, ok := u.Fleet[vid]; ok {
				last = v.KmHmAkhir
			}
			r["kmhm_terakhir"] = numOrNil(last)
			limit := asFloat(r["target_kmhm"]) + asFloat(r["toleransi_kmhm"])
			done := r["tgl_selesai"] != nil
			switch {
			case done && r["kmhm_selesai"] != nil && asFloat(r["kmhm_selesai"]) > limit:
				r["tanda"] = "SELESAI TERLAMBAT"
			case !done && last != nil && *last > limit:
				r["tanda"] = "TERLAMBAT"
			case done:
				r["tanda"] = "TEPAT"
			default:
				r["tanda"] = "BELUM"
			}
			r["jadwal_label"] = itoa(r["task"]) + " · " + itoa(r["tgl_masuk"])
		},
		drill: []string{"tanda", "kendaraan", "jadwal_label"}, group: "tanda", label: "tanda", order: []string{"tanda", "kendaraan", "tgl_masuk"},
		notes: []string{"Jadwal yang masuk pada periode ini atau belum selesai. TERLAMBAT: belum selesai dan KM/HM terakhir kendaraan melewati target + toleransi; SELESAI TERLAMBAT: diselesaikan setelah melewati target + toleransi. Laporan tingkat BU."},
		empty: "Belum ada jadwal preventive maintenance pada periode ini.",
	}
}

// PremiTraksi: traction premi per date × vehicle × operator (tr_tractionpremi).
func PremiTraksi() List {
	return List{
		id: "premitraksi", name: "Premi Traksi", module: "Traksi & Workshop", maxDays: 366, scope: "div",
		desc: "Premi operator dan helper kendaraan per tanggal: output, KM/HM, premi operator, helper, net, grand total dan status posting payroll.",
		needs: []Need{{"TractionWorkshop", "tr_tractionpremi", []string{"businessunit_id", "traksi_date", "vehicle_code", "operator_nik", "operator_name",
			"division_id", "qty_output", "total_kmhm", "totalpremi", "totalpremi_helper", "netpremi", "grandtotalpremi", "is_posted_payroll", "is_deleted"}}},
		sql: `SELECT to_char(t.traksi_date, 'YYYY-MM-DD') AS tgl, COALESCE(btrim(t.vehicle_code), '') AS kendaraan, COALESCE(t.operator_nik, '') AS nik_operator,
       COALESCE(t.operator_name, '') AS nama_operator, COALESCE(max(t.division_id), 0) AS _div, count(*) AS baris, COALESCE(sum(t.qty_output), 0)::float8 AS qty_output,
       COALESCE(sum(t.total_kmhm), 0)::float8 AS total_kmhm, COALESCE(sum(t.totalpremi), 0)::float8 AS premi_operator,
       COALESCE(sum(t.totalpremi_helper), 0)::float8 AS premi_helper, COALESCE(sum(t.netpremi), 0)::float8 AS net_premi,
       COALESCE(sum(t.grandtotalpremi), 0)::float8 AS grand_total_premi, CASE WHEN bool_and(COALESCE(t.is_posted_payroll, false)) THEN 'SUDAH' ELSE 'BELUM' END AS posted_payroll
FROM "TractionWorkshop".tr_tractionpremi t
WHERE t.is_deleted = false AND t.businessunit_id = $1::bigint AND t.traksi_date >= $2::date AND t.traksi_date < $3::date
GROUP BY 1, 2, 3, 4`,
		args: buArgs,
		cols: []Column{ct("afdeling", "Afdeling"), ct("operator", "Operator"), cd("tgl", "Tanggal"), ct("kendaraan", "Kendaraan"), ct("nik_operator", "NIK Operator"),
			ct("nama_operator", "Nama Operator"), ci("baris", "Baris"), cn("qty_output", "Output", ""), cn("total_kmhm", "KM/HM", ""),
			cn("premi_operator", "Premi Operator", "Rp"), cn("premi_helper", "Premi Helper", "Rp"), cn("net_premi", "Net Premi", "Rp"),
			cn("grand_total_premi", "Grand Total Premi", "Rp"), ct("posted_payroll", "Posting Payroll")},
		prep: func(u *route.Unit, r Row) {
			r["operator"] = person(r["nik_operator"], r["nama_operator"])
			r["afdeling"] = divCode(u, r["_div"])
		},
		drill: []string{"afdeling", "operator", "tgl"}, group: "afdeling", label: "afdeling", order: []string{"afdeling", "operator", "tgl", "kendaraan"},
		notes: []string{"Premi traksi hasil hitung DOPIMS dibaca apa adanya, per tanggal, kendaraan dan operator. Afdeling dari data premi."},
		empty: "Belum ada premi traksi pada periode ini.",
	}
}

// SPK: contracts whose period overlaps the report period, with WIP, RHP and BASTP realisation by spk_no.
func SPK() List {
	return List{
		id: "spk", name: "Realisasi SPK Kontrak", module: "Kontrak", maxDays: 366, scope: "div",
		desc: "SPK kontraktor per dokumen: periode, status, realisasi WIP (output, mandays), RHP (rencana, dikerjakan, dibayar) dan BASTP (nilai kontrak, rupiah BASTP, sudah dibayar).",
		needs: []Need{
			{"Keuangan", "tr_contract", []string{"businessunit_id", "spk_no", "kategori_kontrak", "kontraktor", "periode_awal", "periode_akhir", "status", "afdeling_id", "is_deleted"}},
			{"Keuangan", "tr_spkwip", []string{"id", "spk_no", "businessunit_id", "is_deleted"}},
			{"Keuangan", "tr_spkwipdetail", []string{"spk_header_id", "qty_output", "mandays", "is_deleted"}},
			{"Keuangan", "tr_rhp_header", []string{"spk_no", "businessunit_id", "total_rencana", "total_dikerjakan", "total_qty_bayar_actual", "is_deleted"}},
			{"Keuangan", "tr_bastp_header", []string{"spk_no", "businessunit_id", "nilai_kontrak_spk", "rupiah_bastp", "sudah_dibayar", "is_deleted"}},
		},
		sql: `SELECT c.spk_no, c.kategori_kontrak AS kategori, c.kontraktor, to_char(c.periode_awal, 'YYYY-MM-DD') AS periode_awal,
       to_char(c.periode_akhir, 'YYYY-MM-DD') AS periode_akhir, c.status, COALESCE(c.afdeling_id, 0) AS _div, int8(1) AS spk,
       COALESCE(w.n, 0) AS baris_wip, COALESCE(w.qty, 0)::float8 AS qty_output_wip, COALESCE(w.md, 0)::float8 AS mandays_wip,
       COALESCE(r.n, 0) AS n_rhp, COALESCE(r.rencana, 0)::float8 AS rhp_rencana, COALESCE(r.dikerjakan, 0)::float8 AS rhp_dikerjakan,
       COALESCE(r.bayar, 0)::float8 AS rhp_qty_bayar, COALESCE(b.n, 0) AS n_bastp, b.nilai::float8 AS nilai_kontrak,
       COALESCE(b.rupiah, 0)::float8 AS rupiah_bastp, COALESCE(b.dibayar, 0)::float8 AS sudah_dibayar
FROM "Keuangan".tr_contract c
LEFT JOIN LATERAL (SELECT count(d.*) AS n, sum(d.qty_output) AS qty, sum(d.mandays) AS md FROM "Keuangan".tr_spkwip s
    JOIN "Keuangan".tr_spkwipdetail d ON d.spk_header_id = s.id AND d.is_deleted = false
    WHERE s.is_deleted = false AND s.businessunit_id = c.businessunit_id AND s.spk_no = c.spk_no) w ON true
LEFT JOIN LATERAL (SELECT count(*) AS n, sum(h.total_rencana) AS rencana, sum(h.total_dikerjakan) AS dikerjakan, sum(h.total_qty_bayar_actual) AS bayar
    FROM "Keuangan".tr_rhp_header h WHERE h.is_deleted = false AND h.businessunit_id = c.businessunit_id AND h.spk_no = c.spk_no) r ON true
LEFT JOIN LATERAL (SELECT count(*) AS n, max(x.nilai_kontrak_spk) AS nilai, sum(x.rupiah_bastp) AS rupiah, max(x.sudah_dibayar) AS dibayar
    FROM "Keuangan".tr_bastp_header x WHERE x.is_deleted = false AND x.businessunit_id = c.businessunit_id AND x.spk_no = c.spk_no) b ON true
WHERE c.is_deleted = false AND c.businessunit_id = $1::bigint
  AND COALESCE(c.periode_awal, '-infinity'::date) < $3::date AND COALESCE(c.periode_akhir, 'infinity'::date) >= $2::date`,
		args: buArgs,
		cols: []Column{ct("kategori", "Kategori"), ct("kontraktor", "Kontraktor"), ct("spk_no", "No. SPK"), ct("afdeling", "Afdeling"), cd("periode_awal", "Periode Awal"),
			cd("periode_akhir", "Periode Akhir"), ct("status", "Status"), ci("spk", "SPK"), ci("baris_wip", "Baris WIP"), cn("qty_output_wip", "Output WIP", ""),
			cn("mandays_wip", "Mandays WIP", "HK"), ci("n_rhp", "RHP"), cn("rhp_rencana", "RHP Rencana", ""), cn("rhp_dikerjakan", "RHP Dikerjakan", ""),
			cn("rhp_qty_bayar", "RHP Qty Bayar", ""), ci("n_bastp", "BASTP"), cn("nilai_kontrak", "Nilai Kontrak", "Rp"), cn("rupiah_bastp", "Rupiah BASTP", "Rp"),
			cn("sudah_dibayar", "Sudah Dibayar", "Rp")},
		prep:  func(u *route.Unit, r Row) { r["afdeling"] = divCode(u, r["_div"]) },
		drill: []string{"kategori", "kontraktor", "spk_no"}, group: "kategori", label: "kategori", order: []string{"kategori", "kontraktor", "spk_no"},
		notes: []string{"SPK yang periodenya beririsan dengan periode laporan. Realisasi WIP, RHP dan BASTP dijumlah per nomor SPK (semua tanggal). Nilai kontrak dan sudah dibayar = terbesar dari BASTP."},
		empty: "Belum ada SPK pada periode ini.",
	}
}

// LP3: inspection lines (tr_lp3_header × detail, tanggal_pemeriksaan in the period).
func LP3() List {
	return List{
		id: "lp3", name: "Pemeriksaan Pekerjaan (LP3)", module: "Kontrak", maxDays: 366, scope: "div",
		desc: "Hasil pemeriksaan pekerjaan kontraktor per baris: SPK, kontraktor, uraian, target, volume rencana dan dikerjakan, progres dan hasil (sesuai / tidak sesuai).",
		needs: []Need{
			{"Keuangan", "tr_lp3_header", []string{"id", "lp3_number", "tanggal_pemeriksaan", "businessunit_id", "afdeling_id", "tipe_spk", "spk_no", "kontraktor", "status", "is_deleted"}},
			{"Keuangan", "tr_lp3_detail", []string{"lp3_header_id", "no_urut", "uraian_pekerjaan", "target", "satuan", "volume_rencana", "volume_dikerjakan", "is_sesuai",
				"is_tidak_sesuai", "is_deleted"}},
		},
		sql: `SELECT to_char(h.tanggal_pemeriksaan, 'YYYY-MM-DD') AS tgl_periksa, h.lp3_number, h.tipe_spk, h.spk_no, h.kontraktor, COALESCE(h.afdeling_id, 0) AS _div,
       d.no_urut::bigint AS no_urut, d.uraian_pekerjaan AS uraian, d.target, d.satuan, d.volume_rencana::float8 AS volume_rencana,
       d.volume_dikerjakan::float8 AS volume_dikerjakan,
       CASE WHEN d.is_sesuai THEN 'SESUAI' WHEN d.is_tidak_sesuai THEN 'TIDAK SESUAI' ELSE '' END AS hasil, h.status, int8(1) AS baris_n,
       COALESCE(d.is_tidak_sesuai, false)::int::bigint AS tidak_sesuai
FROM "Keuangan".tr_lp3_header h
LEFT JOIN "Keuangan".tr_lp3_detail d ON d.lp3_header_id = h.id AND d.is_deleted = false
WHERE h.is_deleted = false AND h.businessunit_id = $1::bigint AND h.tanggal_pemeriksaan >= $2::date AND h.tanggal_pemeriksaan < $3::date`,
		args: buArgs,
		cols: []Column{ct("hasil", "Hasil"), ct("spk_no", "No. SPK"), ct("baris", "Baris"), cd("tgl_periksa", "Tanggal Periksa"), ct("lp3_number", "No. LP3"),
			ct("tipe_spk", "Tipe SPK"), ct("kontraktor", "Kontraktor"), ct("afdeling", "Afdeling"), {ID: "no_urut", Label: "No.", Type: "int"}, ct("uraian", "Uraian"),
			ct("target", "Target"), ct("satuan", "Satuan"), ci("baris_n", "Baris"), ci("tidak_sesuai", "Tidak Sesuai"), cn("volume_rencana", "Volume Rencana", ""),
			cn("volume_dikerjakan", "Volume Dikerjakan", ""), cr("progres_pct", "Progres", "%", "volume_dikerjakan", "volume_rencana", 100), ct("status", "Status")},
		prep: func(u *route.Unit, r Row) {
			r["afdeling"] = divCode(u, r["_div"])
			r["progres_pct"] = ratio(asFloat(r["volume_dikerjakan"])*100, asFloat(r["volume_rencana"]))
			r["baris"] = itoa(r["lp3_number"]) + " · " + itoa(r["no_urut"]) + " · " + itoa(r["uraian"])
		},
		drill: []string{"hasil", "spk_no", "baris"}, group: "hasil", label: "hasil", order: []string{"hasil", "spk_no", "tgl_periksa", "baris"},
		notes: []string{"Satu baris per rincian pemeriksaan LP3. Progres = volume dikerjakan ÷ volume rencana."},
		empty: "Belum ada pemeriksaan LP3 pada periode ini.",
	}
}

// WIP: contractor work in progress, field (tr_wip_field) and harvest (tr_wip_harvest), per type × date × afdeling ×
// block × activity × SPK.
func WIP() List {
	return List{
		id: "wip", name: "WIP Pekerjaan Kontraktor", module: "Kontrak", maxDays: 366, scope: "budiv",
		desc: "Pekerjaan kontraktor yang masih berjalan per tanggal, afdeling, blok, kegiatan dan SPK: output, qty bayar, brondolan, hektar dan mandays.",
		needs: []Need{
			{"FieldOperation", "tr_wip_field", []string{"businessunitdivision_id", "transdate", "activitycode_id", "block_id", "contract_id", "qty_output", "qty_bayar", "mandays", "is_deleted"}},
			{"FieldOperation", "tr_wip_harvest", []string{"businessunitdivision_id", "transdate", "activitycode_id", "block_id", "contract_id", "qty", "brondolan", "hectare", "mandays", "is_deleted"}},
			{"Keuangan", "tr_contract", []string{"id", "spk_no", "status"}},
		},
		sql: `WITH w AS (
  SELECT 'LAPANGAN' AS jenis, f.transdate::date AS tgl, f.businessunitdivision_id AS budiv, f.block_id, f.activitycode_id, f.contract_id,
         count(*) AS baris, sum(f.qty_output) AS qty_output, sum(f.qty_bayar) AS qty_bayar, 0::numeric AS brondolan, 0::numeric AS ha, sum(f.mandays) AS mandays
  FROM "FieldOperation".tr_wip_field f
  WHERE f.is_deleted = false AND f.businessunitdivision_id = ANY($1::bigint[]) AND f.transdate >= $2::date AND f.transdate < $3::date
  GROUP BY 2, 3, 4, 5, 6
  UNION ALL
  SELECT 'PANEN', h.transdate::date, h.businessunitdivision_id, h.block_id, h.activitycode_id, h.contract_id,
         count(*), sum(h.qty), 0, sum(h.brondolan), sum(h.hectare), sum(h.mandays)
  FROM "FieldOperation".tr_wip_harvest h
  WHERE h.is_deleted = false AND h.businessunitdivision_id = ANY($1::bigint[]) AND h.transdate >= $2::date AND h.transdate < $3::date
  GROUP BY 2, 3, 4, 5, 6
)
SELECT w.jenis, to_char(w.tgl, 'YYYY-MM-DD') AS tgl, w.budiv AS _budiv, COALESCE(w.block_id, 0) AS _block, COALESCE(w.activitycode_id::text, '') AS activitycode_id,
       COALESCE(c.spk_no, '') AS spk_no, COALESCE(c.status, '') AS status_spk, w.baris, COALESCE(w.qty_output, 0)::float8 AS qty_output,
       COALESCE(w.qty_bayar, 0)::float8 AS qty_bayar, COALESCE(w.brondolan, 0)::float8 AS brondolan, COALESCE(w.ha, 0)::float8 AS ha,
       COALESCE(w.mandays, 0)::float8 AS mandays
FROM w LEFT JOIN "Keuangan".tr_contract c ON c.id = w.contract_id`,
		args: func(u *route.Unit, p Params) []any {
			return []any{u.DivisionIDs(), p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02")}
		},
		cols: []Column{ct("jenis", "Jenis"), ct("afdeling", "Afdeling"), ct("blok", "Blok"), cd("tgl", "Tanggal"), ct("activitycode_id", "Kegiatan (id)"),
			ct("spk_no", "No. SPK"), ct("status_spk", "Status SPK"), ci("baris", "Baris"), {ID: "qty_output", Label: "Output", Type: "num", Decimals: 3, Sum: true},
			{ID: "qty_bayar", Label: "Qty Bayar", Type: "num", Decimals: 3, Sum: true}, cn("brondolan", "Brondolan", "kg"),
			{ID: "ha", Label: "Hektar", Type: "num", Unit: "ha", Decimals: 4, Sum: true}, {ID: "mandays", Label: "Mandays", Type: "num", Unit: "HK", Decimals: 3, Sum: true}},
		prep: func(u *route.Unit, r Row) {
			r["afdeling"] = budivCode(u, r["_budiv"])
			r["blok"] = blockCode(u, r["_block"])
		},
		drill: []string{"jenis", "afdeling", "blok", "tgl"}, group: "jenis", label: "jenis", order: []string{"jenis", "afdeling", "blok", "tgl", "activitycode_id", "spk_no"},
		notes: []string{"WIP lapangan dan panen kontraktor per tanggal, afdeling, blok, kegiatan dan SPK. Status SPK OPEN = pekerjaan masih berjalan."},
		empty: "Belum ada WIP kontraktor pada periode ini.",
	}
}

// Populasi: block population changes from the BA documents: tumbang (fallen, negative), sisip (infill) and status
// blok (planting status change).
func Populasi() List {
	return List{
		id: "populasi", name: "Perubahan Populasi Blok", module: "Perawatan", maxDays: 366, scope: "budiv",
		masters: func(u *route.Unit) string { return u.PlantStatusErr },
		desc:    "Berita acara perubahan pokok per blok: tumbang, sisip dan perubahan status tanam; pokok sebelum, perubahan, pokok sesudah, status lama dan baru.",
		needs: []Need{
			{"FieldOperation", "trx_ba_tumbangheader", []string{"businessunitdivision_id", "transcode", "transdate", "block_id", "stand_before", "qty_total", "stand_after", "status", "is_deleted"}},
			{"FieldOperation", "trx_ba_sisipheader", []string{"businessunitdivision_id", "transcode", "transdate", "block_id", "stand_before", "qty_total", "stand_after", "status", "is_deleted"}},
			{"FieldOperation", "trx_ba_statusblok", []string{"businessunitdivision_id", "transcode", "transdate", "block_id", "statustanam_old_id", "statustanam_new_id",
				"qty_total", "stand_after", "status", "is_deleted"}},
		},
		sql: `SELECT 'TUMBANG' AS jenis, to_char(t.transdate, 'YYYY-MM-DD') AS tgl, t.businessunitdivision_id AS _budiv, COALESCE(t.block_id, 0) AS _block, t.transcode,
       t.stand_before::bigint AS pokok_sebelum, (-t.qty_total)::bigint AS perubahan_pokok, t.stand_after::bigint AS pokok_sesudah, int8(0) AS _old, int8(0) AS _new, t.status
FROM "FieldOperation".trx_ba_tumbangheader t
WHERE t.is_deleted = false AND t.businessunitdivision_id = ANY($1::bigint[]) AND t.transdate >= $2::date AND t.transdate < $3::date
UNION ALL
SELECT 'SISIP', to_char(s.transdate, 'YYYY-MM-DD'), s.businessunitdivision_id, COALESCE(s.block_id, 0), s.transcode, s.stand_before::bigint, s.qty_total::bigint,
       s.stand_after::bigint, 0, 0, s.status
FROM "FieldOperation".trx_ba_sisipheader s
WHERE s.is_deleted = false AND s.businessunitdivision_id = ANY($1::bigint[]) AND s.transdate >= $2::date AND s.transdate < $3::date
UNION ALL
SELECT 'STATUS BLOK', to_char(b.transdate, 'YYYY-MM-DD'), b.businessunitdivision_id, COALESCE(b.block_id, 0), b.transcode, NULL, NULL, b.stand_after::bigint,
       COALESCE(b.statustanam_old_id, 0), COALESCE(b.statustanam_new_id, 0), b.status
FROM "FieldOperation".trx_ba_statusblok b
WHERE b.is_deleted = false AND b.businessunitdivision_id = ANY($1::bigint[]) AND b.transdate >= $2::date AND b.transdate < $3::date`,
		args: func(u *route.Unit, p Params) []any {
			return []any{u.DivisionIDs(), p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02")}
		},
		cols: []Column{ct("afdeling", "Afdeling"), ct("blok", "Blok"), ct("ba", "Berita Acara"), ct("jenis", "Jenis"), cd("tgl", "Tanggal"), ct("transcode", "No. BA"),
			{ID: "pokok_sebelum", Label: "Pokok Sebelum", Type: "int"}, ci("perubahan_pokok", "Perubahan Pokok"), {ID: "pokok_sesudah", Label: "Pokok Sesudah", Type: "int"},
			ct("status_tanam_lama", "Status Tanam Lama"), ct("status_tanam_baru", "Status Tanam Baru"), ct("status", "Status")},
		prep: func(u *route.Unit, r Row) {
			r["afdeling"], r["afdeling_id"] = budivCode(u, r["_budiv"]), itoa(r["_budiv"])
			r["blok"] = blockCode(u, r["_block"])
			st := func(k string) string {
				id, _ := r[k].(int64)
				if id == 0 {
					return "-"
				}
				if s := u.PlantStatus[id]; s != "" {
					return s
				}
				return "#" + strconv.FormatInt(id, 10)
			}
			r["status_tanam_lama"], r["status_tanam_baru"] = st("_old"), st("_new")
			r["ba"] = itoa(r["jenis"]) + " · " + itoa(r["transcode"]) + " · " + itoa(r["tgl"])
		},
		drill: []string{"afdeling", "blok", "ba"}, group: "afdeling_id", label: "afdeling", order: []string{"afdeling", "blok", "tgl", "transcode"},
		notes: []string{"Satu baris per berita acara: tumbang (pokok berkurang), sisip (pokok bertambah) dan perubahan status tanam blok."},
		empty: "Belum ada berita acara perubahan populasi pada periode ini.",
	}
}

// batchKeys sets batch_key: the batch code, with its id when another batch of the rows has the same code (codes are
// not unique in the master).
func batchKeys(rows []Row) {
	ids := map[string]map[string]bool{}
	for _, r := range rows {
		c := itoa(r["batch"])
		if ids[c] == nil {
			ids[c] = map[string]bool{}
		}
		ids[c][itoa(r["_batch"])] = true
	}
	for _, r := range rows {
		c := itoa(r["batch"])
		r["batch_key"] = c
		if len(ids[c]) > 1 {
			r["batch_key"] = c + " · #" + itoa(r["_batch"])
		}
	}
}

func nurseryMasters(u *route.Unit) string { return u.NurseryErr }

func batchLabel(u *route.Unit, id any) (string, string) {
	b, _ := id.(int64)
	if nb, ok := u.NurseryBatches[b]; ok && strings.TrimSpace(nb.Code) != "" {
		return strings.TrimSpace(nb.Code), dashed(nb.Stage)
	}
	if b == 0 {
		return "TANPA BATCH", "-"
	}
	return "#" + strconv.FormatInt(b, 10), "-"
}

// Bibit: nursery stock per batch: receipts, culls (selection) and transplanting, opening and closing balance.
func Bibit() List {
	return List{
		id: "bibit", name: "Stok Bibit per Batch", module: "Bibitan", maxDays: 366, scope: "sql", masters: nurseryMasters,
		desc: "Mutasi bibit per batch: saldo awal, masuk (penerimaan), afkir (seleksi), tanam (transplanting) dan saldo akhir.",
		needs: []Need{
			{"FieldOperation", "trx_seedreceipt", []string{"businessunitdivision_id", "transdate", "batch_id", "qty_received", "is_deleted"}},
			{"FieldOperation", "trx_seed_selection_header", []string{"businessunitdivision_id", "transdate", "batch_id", "qty_seleksi", "is_deleted"}},
			{"FieldOperation", "trx_seed_transplanting_header", []string{"businessunitdivision_id", "transdate", "batch_id", "qty", "is_deleted"}},
		},
		sql: `WITH ev AS (
  SELECT batch_id, transdate::date AS d, qty_received::numeric AS masuk, 0::numeric AS afkir, 0::numeric AS tanam FROM "FieldOperation".trx_seedreceipt
  WHERE is_deleted = false AND businessunitdivision_id = ANY($1::bigint[]) AND transdate < $3::date
  UNION ALL
  SELECT batch_id, transdate::date, 0, qty_seleksi, 0 FROM "FieldOperation".trx_seed_selection_header
  WHERE is_deleted = false AND businessunitdivision_id = ANY($1::bigint[]) AND transdate < $3::date
  UNION ALL
  SELECT batch_id, transdate::date, 0, 0, qty FROM "FieldOperation".trx_seed_transplanting_header
  WHERE is_deleted = false AND businessunitdivision_id = ANY($1::bigint[]) AND transdate < $3::date
)
SELECT COALESCE(batch_id, 0) AS _batch,
       COALESCE(sum(COALESCE(masuk, 0) - COALESCE(afkir, 0) - COALESCE(tanam, 0)) FILTER (WHERE d < $2::date), 0)::float8 AS saldo_awal,
       COALESCE(sum(masuk) FILTER (WHERE d >= $2::date), 0)::float8 AS masuk, COALESCE(sum(afkir) FILTER (WHERE d >= $2::date), 0)::float8 AS afkir,
       COALESCE(sum(tanam) FILTER (WHERE d >= $2::date), 0)::float8 AS tanam, int8(1) AS batch_n
FROM ev GROUP BY 1
HAVING count(*) FILTER (WHERE d >= $2::date) > 0 OR sum(COALESCE(masuk, 0) - COALESCE(afkir, 0) - COALESCE(tanam, 0)) FILTER (WHERE d < $2::date) <> 0`,
		args: func(u *route.Unit, p Params) []any {
			return []any{p.DivisionIDs(u), p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02")}
		},
		cols: []Column{ct("tahap", "Tahap"), ct("batch_key", "Batch"), ct("batch", "Kode Batch"), ci("batch_n", "Batch"), cn("saldo_awal", "Saldo Awal", "bibit"), cn("masuk", "Masuk", "bibit"),
			cn("afkir", "Afkir", "bibit"), cn("tanam", "Tanam", "bibit"), cn("saldo_akhir", "Saldo Akhir", "bibit")},
		prep: func(u *route.Unit, r Row) {
			r["batch"], r["tahap"] = batchLabel(u, r["_batch"])
			r["saldo_akhir"] = Round(asFloat(r["saldo_awal"])+asFloat(r["masuk"])-asFloat(r["afkir"])-asFloat(r["tanam"]), 6)
		},
		post:  func(_ *route.Unit, rows []Row) []Row { batchKeys(rows); return rows },
		drill: []string{"tahap", "batch_key"}, group: "tahap", label: "tahap", order: []string{"tahap", "batch_key"},
		notes: []string{"Per batch bibit. Saldo awal = semua mutasi sebelum tanggal awal; masuk = penerimaan bibit, afkir = hasil seleksi, tanam = transplanting pada periode. Saldo akhir = awal + masuk − afkir − tanam."},
		empty: "Belum ada mutasi bibit pada periode ini.",
	}
}

// SeleksiBibit: culled seedlings per batch × criterion (selection details), against the batch's selections.
func SeleksiBibit() List {
	return List{
		id: "seleksibibit", name: "Seleksi Bibit per Kriteria", module: "Bibitan", maxDays: 366, scope: "sql", masters: nurseryMasters,
		desc: "Bibit afkir per batch dan kriteria seleksi: jumlah per kriteria, jumlah seleksi, bibit awal, normal, afkir dan persentase kriteria.",
		needs: []Need{
			{"FieldOperation", "trx_seed_selection_header", []string{"id", "businessunitdivision_id", "transdate", "batch_id", "qty_initial", "qty_normal", "qty_seleksi", "is_deleted"}},
			{"FieldOperation", "trx_seed_selection_detail", []string{"selectionheader_id", "mappingdetail_id", "qty", "is_deleted"}},
		},
		sql: `WITH h AS (
  SELECT id, COALESCE(batch_id, 0) AS batch_id, qty_initial, qty_normal, qty_seleksi FROM "FieldOperation".trx_seed_selection_header
  WHERE is_deleted = false AND businessunitdivision_id = ANY($1::bigint[]) AND transdate >= $2::date AND transdate < $3::date
), hb AS (
  SELECT batch_id, count(*) AS n, sum(qty_initial) AS awal, sum(qty_normal) AS normal, sum(qty_seleksi) AS afkir FROM h GROUP BY 1
)
SELECT h.batch_id AS _batch, COALESCE(d.mappingdetail_id, 0) AS _crit, COALESCE(sum(d.qty), 0)::float8 AS qty_kriteria, hb.n AS n_seleksi,
       COALESCE(hb.awal, 0)::float8 AS qty_awal, COALESCE(hb.normal, 0)::float8 AS qty_normal, COALESCE(hb.afkir, 0)::float8 AS qty_afkir
FROM h JOIN "FieldOperation".trx_seed_selection_detail d ON d.selectionheader_id = h.id AND d.is_deleted = false
JOIN hb ON hb.batch_id = h.batch_id
GROUP BY h.batch_id, d.mappingdetail_id, hb.n, hb.awal, hb.normal, hb.afkir`,
		args: func(u *route.Unit, p Params) []any {
			return []any{p.DivisionIDs(u), p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02")}
		},
		cols: []Column{ct("batch_key", "Batch"), ct("kriteria", "Kriteria"), ct("batch", "Kode Batch"), cn("qty_kriteria", "Qty Kriteria", "bibit"), {ID: "n_seleksi", Label: "Jumlah Seleksi", Type: "int"},
			cv("qty_awal", "Bibit Awal", "bibit"), cv("qty_normal", "Bibit Normal", "bibit"), cv("qty_afkir", "Bibit Afkir", "bibit"), cv("pct_kriteria", "Kriteria", "% awal")},
		prep: func(u *route.Unit, r Row) {
			r["batch"], _ = batchLabel(u, r["_batch"])
			c, _ := r["_crit"].(int64)
			r["kriteria"] = dashed(u.NurseryCriteria[c])
			if r["kriteria"] == "-" && c != 0 {
				r["kriteria"] = "#" + strconv.FormatInt(c, 10)
			}
		},
		// Mapping rows of different selection templates can name the same criterion: one row per batch id × name.
		post: func(_ *route.Unit, rows []Row) []Row {
			idx := map[string]Row{}
			var out []Row
			for _, r := range rows {
				k := itoa(r["_batch"]) + "|" + itoa(r["kriteria"])
				if x, ok := idx[k]; ok {
					x["qty_kriteria"] = asFloat(x["qty_kriteria"]) + asFloat(r["qty_kriteria"])
					continue
				}
				idx[k] = r
				out = append(out, r)
			}
			for _, r := range out {
				r["pct_kriteria"] = ratio(asFloat(r["qty_kriteria"])*100, asFloat(r["qty_awal"]))
			}
			batchKeys(out)
			return out
		},
		drill: []string{"batch_key", "kriteria"}, order: []string{"batch_key", "kriteria"},
		notes: []string{"Bibit afkir per batch dan kriteria seleksi pada periode. Bibit awal, normal dan afkir = jumlah seluruh seleksi batch itu pada periode (tidak dijumlah antar kriteria); persen kriteria = qty kriteria ÷ bibit awal."},
		empty: "Belum ada seleksi bibit pada periode ini.",
	}
}

// Lembur: overtime orders (SPL) per worker line (trx_spl_header date in the period).
func Lembur() List {
	return List{
		id: "lembur", name: "Surat Perintah Lembur", module: "HR", maxDays: 366, scope: "emp",
		desc: "Lembur per karyawan dari SPL: tanggal, jabatan, shift, jam mulai dan selesai, total jam, jobcode dan target.",
		needs: []Need{
			{"HR", "trx_spl_header", []string{"id", "businessunit_id", "code", "date", "status", "is_deleted"}},
			{"HR", "trx_spl_detail", []string{"spl_header_id", "employee_workinfo_id", "employee_nik", "employee_name", "employee_position_name", "work_shift_name",
				"start_time", "end_time", "total_hours", "jobcode_code", "jobcode_name", "target_code", "target_desc", "description", "is_deleted"}},
		},
		sql: `SELECT d.employee_workinfo_id AS _emp, to_char(h.date, 'YYYY-MM-DD') AS tgl, h.code AS no_spl, d.employee_nik AS nik, d.employee_name AS nama,
       d.employee_position_name AS jabatan, d.work_shift_name AS shift, to_char(d.start_time, 'HH24:MI') AS jam_mulai, to_char(d.end_time, 'HH24:MI') AS jam_selesai,
       d.total_hours::float8 AS total_jam, concat_ws(' · ', NULLIF(btrim(d.jobcode_code), ''), NULLIF(btrim(d.jobcode_name), '')) AS jobcode,
       concat_ws(' · ', NULLIF(btrim(d.target_code), ''), NULLIF(btrim(d.target_desc), '')) AS target, d.description AS keterangan, h.status, int8(1) AS baris_n
FROM "HR".trx_spl_header h
JOIN "HR".trx_spl_detail d ON d.spl_header_id = h.id AND d.is_deleted = false
WHERE h.is_deleted = false AND h.businessunit_id = $1::bigint AND h.date >= $2::date AND h.date < $3::date`,
		args: buArgs,
		cols: []Column{ct("karyawan", "Karyawan"), cd("tgl", "Tanggal"), ct("no_spl", "No. SPL"), ct("nik", "NIK"), ct("nama", "Nama"), ct("jabatan", "Jabatan"),
			ct("shift", "Shift"), ct("jam_mulai", "Mulai"), ct("jam_selesai", "Selesai"), ci("baris_n", "Baris"), cn("total_jam", "Total Jam", "jam"),
			ct("jobcode", "Jobcode"), ct("target", "Target"), ct("keterangan", "Keterangan"), ct("status", "Status")},
		prep:  setPerson("nik", "nama", "karyawan"),
		drill: []string{"karyawan", "tgl"}, order: []string{"karyawan", "tgl", "no_spl"},
		notes: []string{"Satu baris per karyawan per SPL menurut tanggal SPL."},
		empty: "Belum ada surat perintah lembur pada periode ini.",
	}
}
