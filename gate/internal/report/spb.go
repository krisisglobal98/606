package report

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"dod/gate/internal/route"
)

// SPB: Pengangkutan SPB, one row per SPB header (definition agreed with DOPIMS, 10 Dec 2026):
//   - trx_spb_header is_deleted = false, spb_date in the period, afdeling of the BU;
//   - details (is_deleted = false) joined by spbheader_id, harvest tickets by harvest_id (never block_id, a text);
//   - tiket = distinct harvest_id, detail_tanpa_tiket = details without one, janjang_spb = sum(janjang_qty),
//     janjang_panen = sum(tbs_total) of the distinct tickets, selisih = janjang_spb − janjang_panen,
//     brondolan = sum(berondolan_kg), bruto / tarra / netto of the header, BJR aktual = netto ÷ janjang_spb.
//
// Added for the field: vehicle (ms_vehicle), weighing in/out time and minutes, kg estimasi of the tickets
// (tbs_total × BJR of the block and month, as Produksi Panen Harian) and the gap between netto and it.
// Flags: TANPA TIKET (no ticket: dummy SPB are kept and shown, owner 10 Dec), SELISIH JANJANG, NETTO ≤ 0.
type SPB struct{}

func (SPB) ID() string     { return "pengangkutan-spb" }
func (SPB) Name() string   { return "Pengangkutan SPB" }
func (SPB) Module() string { return "Angkut" }
func (SPB) Description() string {
	return "Per SPB: kendaraan, tiket, janjang SPB vs panen, brondolan, bruto/tarra/netto, BJR aktual, waktu timbang, netto vs kg estimasi."
}
func (SPB) MaxDays() int { return 92 }

func (SPB) Needs() []Need {
	return []Need{
		{"FieldOperation", "trx_spb_header", []string{"id", "businessunitdivision_id", "spb_no", "wb_no", "spb_date", "vehicle_id", "bruto", "tarra", "netto", "weighin_at", "weighout_at", "is_deleted"}},
		{"FieldOperation", "trx_spb_detail", []string{"spbheader_id", "harvest_id", "janjang_qty", "berondolan_kg", "is_deleted"}},
		{"FieldOperation", "trx_harvest", []string{"id", "block_id", "transdate", "tbs_total", "is_deleted"}},
		{"FieldOperation", "trx_bjr_monthly", []string{"businessunit_id", "block_id", "period", "kg_bjr", "is_deleted"}},
	}
}

const spbSQL = `WITH s AS (
  SELECT s.id, s.businessunitdivision_id AS budiv, s.spb_no, s.wb_no, s.spb_date, s.vehicle_id, s.bruto, s.tarra, s.netto, s.weighin_at, s.weighout_at
  FROM "FieldOperation".trx_spb_header s
  WHERE s.is_deleted = false AND s.businessunitdivision_id = ANY($1::bigint[]) AND s.spb_date >= $2::date AND s.spb_date < $3::date
), d AS (
  SELECT d.spbheader_id, d.harvest_id, COALESCE(d.janjang_qty, 0) AS jjg, COALESCE(d.berondolan_kg, 0) AS brd
  FROM "FieldOperation".trx_spb_detail d JOIN s ON s.id = d.spbheader_id WHERE d.is_deleted = false
), agg AS (
  SELECT spbheader_id, count(DISTINCT harvest_id) AS tiket, count(*) FILTER (WHERE harvest_id IS NULL) AS tanpa,
         sum(jjg) AS jjg, sum(brd) AS brd
  FROM d GROUP BY 1
), hp AS (
  SELECT x.spbheader_id, sum(h.tbs_total) AS jjg_panen, sum(h.tbs_total * b.kg_bjr) AS kg_est,
         count(*) FILTER (WHERE b.kg_bjr IS NULL) AS tanpa_bjr
  FROM (SELECT DISTINCT spbheader_id, harvest_id FROM d WHERE harvest_id IS NOT NULL) x
  JOIN "FieldOperation".trx_harvest h ON h.id = x.harvest_id AND h.is_deleted = false
  LEFT JOIN LATERAL (
    SELECT m.kg_bjr FROM "FieldOperation".trx_bjr_monthly m
    WHERE m.is_deleted = false AND m.businessunit_id = $4::bigint AND m.block_id = h.block_id
      AND m.period <= (extract(year FROM h.transdate)::int * 100 + extract(month FROM h.transdate)::int)
    ORDER BY m.period DESC LIMIT 1
  ) b ON true
  GROUP BY 1
)
SELECT s.id, s.budiv, COALESCE(s.spb_no, ''), COALESCE(s.wb_no, ''), to_char(s.spb_date, 'YYYY-MM-DD'), s.vehicle_id,
       s.bruto::float8, s.tarra::float8, s.netto::float8, s.weighin_at, s.weighout_at,
       COALESCE(agg.tiket, 0), COALESCE(agg.tanpa, 0), COALESCE(agg.jjg, 0)::bigint, COALESCE(agg.brd, 0)::float8,
       COALESCE(hp.jjg_panen, 0)::bigint, hp.kg_est::float8, COALESCE(hp.tanpa_bjr, 0)
FROM s LEFT JOIN agg ON agg.spbheader_id = s.id LEFT JOIN hp ON hp.spbheader_id = s.id`

type spbRow struct {
	id, budiv           int64
	no, wb, tgl         string
	vehicle             *int64
	bruto, tarra, netto *float64
	in, out             *time.Time
	tiket, tanpa, jjg   int64
	brd                 float64
	jjgPanen            int64
	kgEst               *float64
	tanpaBJR            int64
}

func (r SPB) Run(ctx context.Context, tx pgx.Tx, u *route.Unit, p Params) (*Result, error) {
	rows, err := tx.Query(ctx, spbSQL, p.DivisionIDs(u), p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02"), u.ID)
	if err != nil {
		return nil, err
	}
	var raw []spbRow
	for rows.Next() {
		var x spbRow
		if err := rows.Scan(&x.id, &x.budiv, &x.no, &x.wb, &x.tgl, &x.vehicle, &x.bruto, &x.tarra, &x.netto, &x.in, &x.out,
			&x.tiket, &x.tanpa, &x.jjg, &x.brd, &x.jjgPanen, &x.kgEst, &x.tanpaBJR); err != nil {
			return nil, err
		}
		raw = append(raw, x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return spbResult(u, raw), nil
}

var spbCols = []Column{
	{ID: "afdeling", Label: "Afdeling", Type: "text"},
	{ID: "tgl", Label: "Tanggal", Type: "date"},
	{ID: "spb_no", Label: "No SPB", Type: "text"},
	{ID: "kendaraan", Label: "Kendaraan", Type: "text"},
	{ID: "wb_no", Label: "No Timbang", Type: "text"},
	{ID: "spb", Label: "SPB", Type: "int", Sum: true},
	{ID: "tiket", Label: "Tiket", Type: "int", Sum: true},
	{ID: "detail_tanpa_tiket", Label: "Detail Tanpa Tiket", Type: "int", Sum: true},
	{ID: "janjang_spb", Label: "Janjang SPB", Type: "int", Unit: "jjg", Sum: true},
	{ID: "janjang_panen", Label: "Janjang Panen", Type: "int", Unit: "jjg", Sum: true},
	{ID: "selisih_janjang", Label: "Selisih Janjang", Type: "int", Unit: "jjg", Sum: true},
	{ID: "brondolan_kg", Label: "Brondolan", Type: "num", Unit: "kg", Decimals: 2, Sum: true},
	{ID: "bruto", Label: "Bruto", Type: "num", Unit: "kg", Decimals: 0, Sum: true},
	{ID: "tarra", Label: "Tarra", Type: "num", Unit: "kg", Decimals: 0, Sum: true},
	{ID: "netto", Label: "Netto", Type: "num", Unit: "kg", Decimals: 0, Sum: true},
	{ID: "bjr_aktual", Label: "BJR Aktual", Type: "num", Unit: "kg/jjg", Decimals: 2, Num: "_netto_jjg", Den: "_jjg_netto", Scale: 1},
	{ID: "kg_estimasi", Label: "Kg Estimasi", Type: "num", Unit: "kg", Decimals: 0, Sum: true},
	{ID: "selisih_estimasi_pct", Label: "Netto vs Estimasi", Type: "num", Unit: "%", Decimals: 1, Num: "_selisih_est", Den: "_kg_est_netto", Scale: 100},
	{ID: "jam_timbang_masuk", Label: "Masuk Timbang", Type: "text"},
	{ID: "durasi_timbang_menit", Label: "Durasi Timbang", Type: "num", Unit: "menit", Decimals: 0, Num: "_menit", Den: "_ditimbang", Scale: 1},
	{ID: "tanda", Label: "Tanda", Type: "text"},
}

var spbSummary = []string{"spb", "netto", "janjang_spb", "bjr_aktual", "tiket", "selisih_estimasi_pct", "brondolan_kg", "janjang_panen", "selisih_janjang", "detail_tanpa_tiket", "kg_estimasi", "durasi_timbang_menit"}

// spbResult labels, flags and sums the SPB rows (separate from SQL for tests).
func spbResult(u *route.Unit, raw []spbRow) *Result {
	out := make([]Row, 0, len(raw))
	flags := map[string]int{}
	for _, x := range raw {
		d, ok := u.Division(x.budiv)
		key := strconv.FormatInt(x.budiv, 10)
		afd := d.Code
		if !ok || afd == "" {
			afd = "#" + key
		}
		veh := "–"
		if x.vehicle != nil {
			if pl, ok := u.Vehicles[*x.vehicle]; ok && pl != "" {
				veh = pl
			} else {
				veh = "#" + strconv.FormatInt(*x.vehicle, 10)
			}
		}
		netto := 0.0
		if x.netto != nil {
			netto = *x.netto
		}
		row := Row{"afdeling": afd, "afdeling_id": key, "tgl": x.tgl, "spb_no": x.no, "spb_no_id": strconv.FormatInt(x.id, 10), "kendaraan": veh, "wb_no": x.wb,
			"spb": int64(1), "tiket": x.tiket, "detail_tanpa_tiket": x.tanpa, "janjang_spb": x.jjg, "janjang_panen": x.jjgPanen,
			"selisih_janjang": x.jjg - x.jjgPanen, "brondolan_kg": Round(x.brd, 6),
			"bruto": nilOr(x.bruto), "tarra": nilOr(x.tarra), "netto": nilOr(x.netto),
			"bjr_aktual": nil, "kg_estimasi": nilOr(x.kgEst), "selisih_estimasi_pct": nil,
			"jam_timbang_masuk": nil, "durasi_timbang_menit": nil,
			"_netto_jjg": 0.0, "_jjg_netto": int64(0), "_selisih_est": 0.0, "_kg_est_netto": 0.0, "_menit": 0.0, "_ditimbang": int64(0)}
		if x.jjg > 0 && x.netto != nil {
			row["bjr_aktual"] = Round(netto/float64(x.jjg), 6)
			row["_netto_jjg"], row["_jjg_netto"] = netto, x.jjg
		}
		if x.kgEst != nil && *x.kgEst > 0 && x.netto != nil && x.tanpaBJR == 0 {
			row["selisih_estimasi_pct"] = Round((netto-*x.kgEst)*100 / *x.kgEst, 6)
			row["_selisih_est"], row["_kg_est_netto"] = netto-*x.kgEst, *x.kgEst
		}
		if x.in != nil {
			// timestamp without time zone: the wall-clock time DOPIMS wrote, shown as is.
			row["jam_timbang_masuk"] = x.in.Format("15:04")
			if x.out != nil && x.out.After(*x.in) {
				m := x.out.Sub(*x.in).Minutes()
				row["durasi_timbang_menit"] = Round(m, 6)
				row["_menit"], row["_ditimbang"] = m, int64(1)
			}
		}
		var tanda []string
		if x.tiket == 0 {
			tanda = append(tanda, "TANPA TIKET")
		}
		if x.jjg != x.jjgPanen {
			tanda = append(tanda, "SELISIH JANJANG")
		}
		if x.netto == nil || netto <= 0 {
			tanda = append(tanda, "NETTO ≤ 0")
		}
		for _, t := range tanda {
			flags[t]++
		}
		row["tanda"] = strings.Join(tanda, ", ")
		if len(tanda) > 0 {
			row["tanda_note"] = "Periksa SPB ini: " + strings.Join(tanda, ", ")
		}
		out = append(out, row)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a["afdeling"] != b["afdeling"] {
			return a["afdeling"].(string) < b["afdeling"].(string)
		}
		if a["tgl"] != b["tgl"] {
			return a["tgl"].(string) < b["tgl"].(string)
		}
		return a["spb_no"].(string) < b["spb_no"].(string)
	})
	total, groups := Totals(spbCols, out, "afdeling_id", "afdeling")
	ratios := func(t Row, key string) {
		var nj, est, sel, menit float64
		var jj, dit int64
		for _, r := range out {
			if key != "" && r["afdeling_id"] != key {
				continue
			}
			nj += r["_netto_jjg"].(float64)
			jj += r["_jjg_netto"].(int64)
			sel += r["_selisih_est"].(float64)
			est += r["_kg_est_netto"].(float64)
			menit += r["_menit"].(float64)
			dit += r["_ditimbang"].(int64)
		}
		t["bjr_aktual"] = ratio(nj, float64(jj))
		t["selisih_estimasi_pct"] = pct(sel, est)
		t["durasi_timbang_menit"] = ratio(menit, float64(dit))
	}
	ratios(total, "")
	for i := range groups {
		ratios(groups[i].Total, groups[i].Key)
	}
	byID := map[string]Column{}
	for _, c := range spbCols {
		byID[c.ID] = c
	}
	var summary []Column
	for _, id := range spbSummary {
		summary = append(summary, byID[id])
	}
	notes := []string{"Netto vs Estimasi = (netto − janjang tiket × BJR blok) ÷ kg estimasi; hanya SPB yang semua tiketnya punya BJR."}
	var fl []string
	for _, k := range []string{"TANPA TIKET", "SELISIH JANJANG", "NETTO ≤ 0"} {
		if flags[k] > 0 {
			fl = append(fl, fmt.Sprintf("%s %s", thousands(int64(flags[k])), k))
		}
	}
	if len(fl) > 0 {
		notes = append(notes, "SPB bertanda: "+strings.Join(fl, ", ")+".")
	}
	return &Result{Columns: spbCols, Summary: summary, Rows: out, Groups: groups, Total: total, Notes: notes, Drill: []string{"afdeling", "tgl", "spb_no"}}
}

func nilOr(v *float64) any {
	if v == nil {
		return nil
	}
	return Round(*v, 6)
}
