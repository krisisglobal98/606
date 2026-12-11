package report

import (
	"testing"

	"dod/gate/internal/route"
)

func TestPinjamKendaraanPemenuhan(t *testing.T) {
	u := unit()
	u.BUCodes[1], u.BUCodes[2] = "SAM-1", "SAM-2"
	l := PinjamKendaraan()
	rows := []Row{
		{"tgl": "2026-09-07", "no_permintaan": "REQ1", "arah": "PINJAM", "_bu_peminjam": int64(1), "_bu_pemberi": int64(2), "status": "APPROVED",
			"unit_minta": int64(2), "unit_kirim": int64(2), "unit_kembali": int64(1), "permintaan": int64(1)},
		{"tgl": "2026-09-08", "no_permintaan": "REQ2", "arah": "PINJAM", "_bu_peminjam": int64(1), "_bu_pemberi": int64(2), "status": "CANCELED",
			"unit_minta": int64(1), "unit_kirim": int64(0), "unit_kembali": int64(0), "permintaan": int64(1)},
		{"tgl": "2026-09-09", "no_permintaan": "REQ3", "arah": "DIPINJAMI", "_bu_peminjam": int64(2), "_bu_pemberi": int64(1), "status": "APPROVED",
			"unit_minta": int64(3), "unit_kirim": int64(1), "unit_kembali": int64(1), "permintaan": int64(1)},
	}
	res := l.result(u, rows)
	got := map[string]Row{}
	for _, r := range res.Rows {
		got[r["no_permintaan"].(string)] = r
	}
	if r := got["REQ1"]; r["pemenuhan"] != "TERPENUHI" || r["pengembalian"] != "BELUM KEMBALI" || r["bu_pemberi"] != "SAM-2" {
		t.Fatalf("REQ1: %v", r)
	}
	if r := got["REQ2"]; r["pemenuhan"] != "TIDAK TERPENUHI" || r["pengembalian"] != "-" {
		t.Fatalf("REQ2: %v", r)
	}
	if r := got["REQ3"]; r["pemenuhan"] != "SEBAGIAN" || r["pengembalian"] != "KEMBALI" {
		t.Fatalf("REQ3: %v", r)
	}
}

func TestPMTanda(t *testing.T) {
	u := unit()
	km := 1200.0
	u.Fleet[5] = route.FleetVehicle{Code: "DT001", KmHmAkhir: &km}
	res := PM().result(u, []Row{
		{"_veh": int64(5), "tgl_masuk": "2026-10-01", "task": "Ganti oli", "target_kmhm": 1000.0, "toleransi_kmhm": 100.0, "jadwal": int64(1)},
		{"_veh": int64(5), "tgl_masuk": "2026-10-02", "task": "Servis", "target_kmhm": 1000.0, "toleransi_kmhm": 100.0, "tgl_selesai": "2026-10-05", "kmhm_selesai": 1150.0, "jadwal": int64(1)},
		{"_veh": int64(5), "tgl_masuk": "2026-10-03", "task": "Filter", "target_kmhm": 2000.0, "toleransi_kmhm": 0.0, "jadwal": int64(1)},
	})
	tanda := map[string]string{}
	for _, r := range res.Rows {
		tanda[r["task"].(string)] = r["tanda"].(string)
	}
	if tanda["Ganti oli"] != "TERLAMBAT" || tanda["Servis"] != "SELESAI TERLAMBAT" || tanda["Filter"] != "BELUM" {
		t.Fatalf("tanda: %v", tanda)
	}
}

func TestSeleksiBibitMergesNamesPerBatch(t *testing.T) {
	u := unit()
	u.NurseryBatches[1] = route.NurseryBatch{Code: "B1"}
	u.NurseryBatches[2] = route.NurseryBatch{Code: "B1"}
	u.NurseryCriteria[10], u.NurseryCriteria[11] = "Daun Sempit", "Daun Sempit"
	row := func(batch, crit int64, qty float64) Row {
		return Row{"_batch": batch, "_crit": crit, "qty_kriteria": qty, "n_seleksi": int64(1), "qty_awal": 1000.0, "qty_normal": 900.0, "qty_afkir": 100.0}
	}
	res := SeleksiBibit().result(u, []Row{row(1, 10, 10), row(1, 11, 5), row(2, 10, 7)})
	if len(res.Rows) != 2 {
		t.Fatalf("rows: %v", res.Rows)
	}
	a := res.Rows[0]
	if a["batch_key"] != "B1 · #1" || a["qty_kriteria"] != 15.0 || a["pct_kriteria"] != 1.5 {
		t.Fatalf("merged: %v", a)
	}
}

func TestListRatioTotals(t *testing.T) {
	res := Utilisasi().result(unit(), []Row{
		{"_veh": int64(0), "tgl": "2026-10-01", "jenis_rkh": "TBS", "jam_operasi": 3.0, "jam_tersedia": 7.0, "baris": int64(1)},
		{"_veh": int64(0), "tgl": "2026-10-02", "jenis_rkh": "TBS", "jam_operasi": 4.0, "jam_tersedia": 7.0, "baris": int64(1)},
	})
	if res.Total["utilisasi_pct"] != 50.0 || res.Groups[0].Total["utilisasi_pct"] != 50.0 || res.Rows[0]["kendaraan"] != "TANPA KENDARAAN" {
		t.Fatalf("total %v groups %v", res.Total, res.Groups)
	}
}
