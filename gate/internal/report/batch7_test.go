package report

import "testing"

// pphRow: one masa of trx_pph_refactoring as the monitoringpph SQL returns it.
func pphRow(masa int64, f map[string]float64) Row {
	r := Row{"nik": "X1", "nama": "Uji", "masa": masa}
	for _, k := range []string{"total_income_regular_a", "thr", "bonus", "biaya_jabatan_regular", "biaya_jabatan_irregular", "jht_jp", "netto",
		"total_income_all", "netto_prev_period", "ptkp", "pkp", "nilai_pajak", "nilai_pajak_regular", "nilai_pajak_prev_period", "total_biaya_jabatan", "pph_earlier"} {
		r[k] = f[k]
	}
	r["is_a1"] = f["a1"] == 1
	return r
}

func setahun(rows []Row, urutan int64) any {
	for _, r := range rows {
		if r["urutan"] == urutan {
			return r["m13"]
		}
	}
	return "missing"
}

// The Setahun column reads the engine's yearly figures of the A1 row; it never rebuilds PKP from the months. PPh setahun
// uses the engine's earlier tax of the company (pph_earlier), not the months shown in this BU.
func TestPphPivotSetahunFromLastMasa(t *testing.T) {
	out := pphPivot(nil, []Row{
		pphRow(1, map[string]float64{"total_income_regular_a": 5e6, "biaya_jabatan_regular": 250000, "jht_jp": 100000, "nilai_pajak": 40000, "nilai_pajak_regular": 40000}),
		pphRow(12, map[string]float64{"total_income_regular_a": 5e6, "total_income_all": 70e6, "biaya_jabatan_regular": 3e6, "total_biaya_jabatan": 3e6, "jht_jp": 1.2e6, "a1": 1, "pph_earlier": 55000,
			"netto": 65.8e6, "netto_prev_period": 10e6, "ptkp": 54e6, "pkp": 11_800_000, "nilai_pajak": 99999, "nilai_pajak_regular": 300000,
			"nilai_pajak_prev_period": 200000}),
	})
	want := map[int64]float64{13: 70e6, 14: 4.2e6, 15: 3e6, 18: 1.2e6, 19: 65.8e6, 20: 10e6, 21: 54e6, 22: 11_800_000, 23: 300000 + 55000 + 200000, 9: 10e6}
	for k, v := range want {
		if got := setahun(out, k); got != v {
			t.Errorf("row %d Setahun = %v, want %v", k, got, v)
		}
	}
}

// Before the A1 row is processed the yearly rows stay empty, even with a ptkp in a monthly row.
func TestPphPivotSetahunEmptyBeforeLastMasa(t *testing.T) {
	out := pphPivot(nil, []Row{pphRow(1, map[string]float64{"total_income_regular_a": 5e6, "pkp": 4e6, "ptkp": 54e6, "nilai_pajak": 40000})})
	for k := int64(13); k <= 23; k++ {
		if got := setahun(out, k); got != nil {
			t.Errorf("row %d Setahun = %v, want empty", k, got)
		}
	}
	if got := setahun(out, 9); got != 5e6 {
		t.Errorf("row 9 Setahun = %v, want 5e6", got)
	}
}
