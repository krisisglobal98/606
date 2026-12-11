package report

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"dod/gate/internal/route"
)

// Terima: Penerimaan Buah di Pabrik, one row per SPB × block of its tickets. Definition from DOPIMS (11 Dec 2026; down
// to the block the same day: netto and sortasi quantities shared over the blocks by janjang_qty, the sortasi
// percentages stay those of the SPB, details without a ticket and SPB without details under TANPA BLOK):
//   - SPB: trx_spb_header is_deleted = false, spb_date in the period, afdeling of the BU (as Pengangkutan SPB);
//   - weighing is on the SPB header (wb_no, wb_date, netto); wb_businessunit_id is shown as "BU Timbang", never used
//     to choose rows (in DOPIMS it is the estate itself);
//   - kg kebun = kg estimasi of the tickets (tbs_total × BJR, latest month ≤ harvest month), as Pengangkutan SPB;
//     selisih kg = netto − kg estimasi, % of kg estimasi, only when both exist;
//   - mill grading (sortasi): trx_sortasi_header by spb_header_id, trx_sortasi_detail qty per ms_param_detail of the
//     GRADING header; janjang sortasi = Σ qty of the JJG parameters, each JJG parameter as % of it; KG parameters
//     (brondolan) in kg. Parameters are found by unit, never by a fixed id.
//
// Flags: BELUM SORTASI, SORTASI GANDA (more than one), SELISIH JANJANG (sortasi ≠ SPB, sorted SPB only),
// SELISIH KG > n% (n = SelisihPct, DOD_GATE_TERIMA_SELISIH_PCT, default 10).
type Terima struct {
	SelisihPct int
}

func (Terima) ID() string     { return "penerimaan-buah" }
func (Terima) Name() string   { return "Penerimaan Buah di Pabrik" }
func (Terima) Module() string { return "Angkut" }
func (Terima) Description() string {
	return "Per SPB dan blok: timbang pabrik (netto) vs kg estimasi kebun, janjang SPB vs sortasi, brondolan dan mutu sortasi pabrik (matang, mentah, busuk, tangkai panjang)."
}
func (Terima) MaxDays() int { return 92 }

func (Terima) Needs() []Need {
	return []Need{
		{"FieldOperation", "trx_spb_header", []string{"id", "businessunitdivision_id", "spb_no", "wb_no", "wb_date", "wb_businessunit_id", "spb_date", "netto", "is_deleted"}},
		{"FieldOperation", "trx_spb_detail", []string{"spbheader_id", "harvest_id", "janjang_qty", "berondolan_kg", "is_deleted"}},
		{"FieldOperation", "trx_harvest", []string{"id", "block_id", "transdate", "tbs_total", "is_deleted"}},
		{"FieldOperation", "trx_bjr_monthly", []string{"businessunit_id", "block_id", "period", "kg_bjr", "is_deleted"}},
		{"FieldOperation", "trx_sortasi_header", []string{"id", "spb_header_id", "is_deleted"}},
		{"FieldOperation", "trx_sortasi_detail", []string{"sortasiheader_id", "paramdetail_id", "qty", "is_deleted"}},
	}
}

const terimaSQL = `WITH s AS (
  SELECT s.id, s.businessunitdivision_id AS budiv, s.spb_no, s.wb_no, s.wb_date, s.wb_businessunit_id, s.spb_date, s.netto
  FROM "FieldOperation".trx_spb_header s
  WHERE s.is_deleted = false AND s.businessunitdivision_id = ANY($1::bigint[]) AND s.spb_date >= $2::date AND s.spb_date < $3::date
), d AS (
  SELECT d.spbheader_id, d.harvest_id, COALESCE(h.block_id, 0) AS block, COALESCE(d.janjang_qty, 0) AS jjg, COALESCE(d.berondolan_kg, 0) AS brd
  FROM "FieldOperation".trx_spb_detail d JOIN s ON s.id = d.spbheader_id
  LEFT JOIN "FieldOperation".trx_harvest h ON h.id = d.harvest_id AND h.is_deleted = false
  WHERE d.is_deleted = false
), agg AS (
  SELECT spbheader_id, block, sum(jjg) AS jjg, sum(brd) AS brd FROM d GROUP BY 1, 2
), hp AS (
  SELECT x.spbheader_id, h.block_id AS block, sum(h.tbs_total * b.kg_bjr) AS kg_est
  FROM (SELECT DISTINCT spbheader_id, harvest_id FROM d WHERE harvest_id IS NOT NULL) x
  JOIN "FieldOperation".trx_harvest h ON h.id = x.harvest_id AND h.is_deleted = false
  LEFT JOIN LATERAL (
    SELECT m.kg_bjr FROM "FieldOperation".trx_bjr_monthly m
    WHERE m.is_deleted = false AND m.businessunit_id = $4::bigint AND m.block_id = h.block_id
      AND m.period <= (extract(year FROM h.transdate)::int * 100 + extract(month FROM h.transdate)::int)
    ORDER BY m.period DESC LIMIT 1
  ) b ON true
  GROUP BY 1, 2
), so AS (
  SELECT o.id, o.spb_header_id FROM "FieldOperation".trx_sortasi_header o JOIN s ON s.id = o.spb_header_id WHERE o.is_deleted = false
), sq AS (
  SELECT x.spb_header_id, jsonb_object_agg(x.pid, x.qty) AS qty
  FROM (SELECT so.spb_header_id, t.paramdetail_id::text AS pid, sum(t.qty) AS qty
        FROM so JOIN "FieldOperation".trx_sortasi_detail t ON t.sortasiheader_id = so.id AND t.is_deleted = false
        WHERE t.paramdetail_id IS NOT NULL GROUP BY 1, 2) x
  GROUP BY 1
)
SELECT s.id, s.budiv, COALESCE(s.spb_no, ''), COALESCE(s.wb_no, ''), to_char(s.wb_date, 'YYYY-MM-DD'), s.wb_businessunit_id,
       to_char(s.spb_date, 'YYYY-MM-DD'), s.netto::float8, hp.kg_est::float8, COALESCE(agg.block, 0),
       COALESCE(agg.jjg, 0)::bigint, COALESCE(agg.brd, 0)::float8, COALESCE(sum(agg.jjg) OVER (PARTITION BY s.id), 0)::bigint,
       (SELECT count(*) FROM so WHERE so.spb_header_id = s.id), COALESCE(sq.qty, '{}'::jsonb)::text
FROM s LEFT JOIN agg ON agg.spbheader_id = s.id LEFT JOIN hp ON hp.spbheader_id = s.id AND hp.block = agg.block
LEFT JOIN sq ON sq.spb_header_id = s.id`

type terimaRow struct {
	id, budiv    int64
	no, wb       string
	wbTgl        *string
	wbBU         *int64
	tgl          string
	netto, kgEst *float64
	block        int64
	jjg, jjgSPB  int64 // of the block / of the whole SPB
	brd          float64
	nSortasi     int64
	qty          map[int64]float64
}

func (r Terima) Run(ctx context.Context, tx pgx.Tx, u *route.Unit, p Params) (*Result, error) {
	if u.GradingErr != "" {
		return nil, &DisabledError{Msg: "Laporan ini belum bisa dijalankan: " + u.GradingErr}
	}
	rows, err := tx.Query(ctx, terimaSQL, p.DivisionIDs(u), p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02"), u.ID)
	if err != nil {
		return nil, err
	}
	var raw []terimaRow
	for rows.Next() {
		var x terimaRow
		var q string
		if err := rows.Scan(&x.id, &x.budiv, &x.no, &x.wb, &x.wbTgl, &x.wbBU, &x.tgl, &x.netto, &x.kgEst, &x.block, &x.jjg, &x.brd, &x.jjgSPB, &x.nSortasi, &q); err != nil {
			return nil, err
		}
		m := map[string]float64{}
		if err := json.Unmarshal([]byte(q), &m); err != nil {
			return nil, fmt.Errorf("sortasi: %w", err)
		}
		x.qty = map[int64]float64{}
		for k, v := range m {
			id, _ := strconv.ParseInt(k, 10, 64)
			x.qty[id] = v
		}
		raw = append(raw, x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return terimaResult(u, raw, r.threshold()), nil
}

func (r Terima) threshold() float64 {
	if r.SelisihPct <= 0 {
		return 10
	}
	return float64(r.SelisihPct)
}

// terimaCore: grading parameters (ms_param_detail.code, case and spaces ignored) always shown, even when 0 in the
// period, so the columns of the table and its export stay the same between periods (DOPIMS, 11 Dec 2026).
var terimaCore = map[string]bool{"BRONDOLAN": true, "MATANG": true, "MENTAH": true, "JANJANGBUSUK": true, "TANGKAIPANJANG": true}

func isTerimaCore(code string) bool {
	return terimaCore[strings.ToUpper(strings.Join(strings.Fields(code), ""))]
}

// terimaResult builds the columns (core grading parameters and any other with data in the period), labels, flags
// and sums the rows.
func terimaResult(u *route.Unit, raw []terimaRow, limit float64) *Result {
	// Core parameters, then any other with a quantity in the period; by order then name. JJG ones make janjang sortasi.
	used := map[int64]bool{}
	for id, g := range u.Grading {
		if isTerimaCore(g.Code) {
			used[id] = true
		}
	}
	for _, x := range raw {
		for id, v := range x.qty {
			if v != 0 {
				used[id] = true
			}
		}
	}
	params := make([]route.GradingParam, 0, len(used))
	for id := range used {
		g, ok := u.Grading[id]
		if !ok {
			g = route.GradingParam{ID: id, Name: "#" + strconv.FormatInt(id, 10)}
		}
		params = append(params, g)
	}
	sort.Slice(params, func(i, j int) bool {
		if params[i].Order != params[j].Order {
			return params[i].Order < params[j].Order
		}
		return params[i].Name < params[j].Name
	})
	isJJG := func(g route.GradingParam) bool { return g.UOM == "JJG" }
	pid := func(g route.GradingParam) string { return strconv.FormatInt(g.ID, 10) }

	cols := []Column{
		{ID: "afdeling", Label: "Afdeling", Type: "text"},
		{ID: "tgl", Label: "Tanggal SPB", Type: "date"},
		{ID: "spb_no", Label: "No SPB", Type: "text"},
		{ID: "blok", Label: "Blok", Type: "text"},
		{ID: "wb_no", Label: "No Timbang", Type: "text"},
		{ID: "wb_tgl", Label: "Tanggal Timbang", Type: "date"},
		{ID: "bu_timbang", Label: "BU Timbang", Type: "text"},
		{ID: "spb", Label: "SPB", Type: "int", Sum: true},
		{ID: "netto", Label: "Netto Pabrik", Type: "num", Unit: "kg", Decimals: 0, Sum: true},
		{ID: "kg_estimasi", Label: "Kg Estimasi Kebun", Type: "num", Unit: "kg", Decimals: 0, Sum: true},
		{ID: "selisih_kg", Label: "Selisih Kg", Type: "num", Unit: "kg", Decimals: 0, Sum: true},
		{ID: "selisih_pct", Label: "Selisih Kg", Type: "num", Unit: "%", Decimals: 2, Num: "selisih_kg", Den: "_kg_est_selisih", Scale: 100},
		{ID: "janjang_spb", Label: "Janjang SPB", Type: "int", Unit: "jjg", Sum: true},
		{ID: "sortasi", Label: "Sortasi", Type: "int", Sum: true},
		{ID: "janjang_sortasi", Label: "Janjang Sortasi", Type: "num", Unit: "jjg", Decimals: 0, Sum: true},
		{ID: "selisih_janjang", Label: "Selisih Janjang", Type: "num", Unit: "jjg", Decimals: 0, Sum: true},
		{ID: "brondolan_spb", Label: "Brondolan SPB", Type: "num", Unit: "kg", Decimals: 2, Sum: true},
	}
	for _, g := range params {
		if isJJG(g) {
			cols = append(cols, Column{ID: "sortasi_" + pid(g) + "_pct", Label: g.Name, Type: "num", Unit: "%", Decimals: 2, Num: "_sortasi_" + pid(g), Den: "janjang_sortasi", Scale: 100})
		} else {
			unit := strings.ToLower(g.UOM)
			if unit == "" {
				unit = "qty"
			}
			cols = append(cols, Column{ID: "sortasi_" + pid(g) + "_qty", Label: g.Name + " Sortasi", Type: "num", Unit: unit, Decimals: 2, Sum: true})
		}
	}
	cols = append(cols, Column{ID: "tanda", Label: "Tanda", Type: "text"})

	out := make([]Row, 0, len(raw))
	flags := map[string]int{}
	selisihLabel := fmt.Sprintf("SELISIH KG > %s%%", strconv.FormatFloat(limit, 'f', -1, 64))
	spbEst := map[int64]float64{}
	for _, x := range raw {
		if x.kgEst != nil {
			spbEst[x.id] += *x.kgEst
		}
	}
	seen := map[int64]bool{}
	for _, x := range raw {
		d, ok := u.Division(x.budiv)
		afdKey := strconv.FormatInt(x.budiv, 10)
		afd := d.Code
		if !ok || afd == "" {
			afd = "#" + afdKey
		}
		blokKey, blok := strconv.FormatInt(x.block, 10), "TANPA BLOK"
		if x.block != 0 {
			blok = "#" + blokKey
			if b, ok := u.Blocks[x.block]; ok && b.Code != "" {
				blok = b.Code
			}
		}
		first := !seen[x.id]
		seen[x.id] = true
		// Share of the SPB on this block: by janjang_qty; all of it on the only row of an SPB without janjang.
		share := 1.0
		if x.jjgSPB > 0 {
			share = float64(x.jjg) / float64(x.jjgSPB)
		}
		row := Row{"afdeling": afd, "afdeling_id": afdKey, "tgl": x.tgl, "spb_no": x.no, "spb_no_id": strconv.FormatInt(x.id, 10),
			"blok": blok, "blok_id": blokKey, "wb_no": x.wb, "wb_tgl": nil, "bu_timbang": nil, "spb": int64(0), "netto": nil, "kg_estimasi": nil,
			"selisih_kg": nil, "selisih_pct": nil, "_kg_est_selisih": 0.0, "janjang_spb": x.jjg, "sortasi": int64(0), "janjang_sortasi": nil,
			"selisih_janjang": nil, "brondolan_spb": Round(x.brd, 6), "tanda": ""}
		if first {
			row["spb"], row["sortasi"] = int64(1), x.nSortasi
		}
		if x.wbTgl != nil {
			row["wb_tgl"] = *x.wbTgl
		}
		if x.wbBU != nil {
			code := u.BUCodes[*x.wbBU]
			if code == "" {
				code = "#" + strconv.FormatInt(*x.wbBU, 10)
			}
			row["bu_timbang"] = code
		}
		var tanda []string
		if x.netto != nil {
			row["netto"] = Round(*x.netto*share, 6)
		}
		est := 0.0
		if x.kgEst != nil {
			est = *x.kgEst
			row["kg_estimasi"] = Round(est, 6)
		}
		// Selisih kg for SPB with a netto and an estimate; every block takes part (0 estimate when it has none) so the
		// sums equal the SPB figures. The flag is decided per SPB.
		if x.netto != nil && spbEst[x.id] > 0 {
			sel := *x.netto*share - est
			row["selisih_kg"] = Round(sel, 6)
			row["_kg_est_selisih"] = Round(est, 6)
			if est > 0 {
				row["selisih_pct"] = Round(sel/est*100, 6)
			}
			if first {
				if p := (*x.netto - spbEst[x.id]) / spbEst[x.id] * 100; math.Abs(p) > limit {
					tanda = append(tanda, selisihLabel)
				}
			}
		}
		var jjgSortasi float64 // of the whole SPB
		for _, g := range params {
			if isJJG(g) {
				jjgSortasi += x.qty[g.ID]
			}
		}
		for _, g := range params {
			v := x.qty[g.ID] * share
			if isJJG(g) {
				row["_sortasi_"+pid(g)] = Round(v, 6)
				row["sortasi_"+pid(g)+"_pct"] = nil
				if x.nSortasi > 0 && jjgSortasi > 0 {
					row["sortasi_"+pid(g)+"_pct"] = Round(x.qty[g.ID]/jjgSortasi*100, 6)
				}
			} else if x.nSortasi > 0 {
				row["sortasi_"+pid(g)+"_qty"] = Round(v, 6)
			} else {
				row["sortasi_"+pid(g)+"_qty"] = nil
			}
		}
		if x.nSortasi > 0 {
			b := jjgSortasi * share
			row["janjang_sortasi"] = Round(b, 6)
			row["selisih_janjang"] = Round(b-float64(x.jjg), 6)
		}
		if first {
			switch {
			case x.nSortasi == 0:
				tanda = append([]string{"BELUM SORTASI"}, tanda...)
			default:
				if x.nSortasi > 1 {
					tanda = append(tanda, "SORTASI GANDA")
				}
				if int64(math.Round(jjgSortasi)) != x.jjgSPB {
					tanda = append(tanda, "SELISIH JANJANG")
				}
			}
		}
		for _, t := range tanda {
			flags[t]++
		}
		row["tanda"] = strings.Join(tanda, ", ")
		out = append(out, row)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		for _, k := range []string{"afdeling", "tgl", "spb_no", "spb_no_id"} {
			if a[k] != b[k] {
				return a[k].(string) < b[k].(string)
			}
		}
		if a["spb"] != b["spb"] {
			return a["spb"].(int64) > b["spb"].(int64)
		}
		return a["blok"].(string) < b["blok"].(string)
	})

	total, groups := Totals(cols, out, "afdeling_id", "afdeling")
	finish := func(t Row, key string) {
		var sel, est float64
		jjg := map[int64]float64{}
		var jjgSortasi float64
		for _, r := range out {
			if key != "" && r["afdeling_id"] != key {
				continue
			}
			est += r["_kg_est_selisih"].(float64)
			if v, ok := r["selisih_kg"].(float64); ok {
				sel += v
			}
			if v, ok := r["janjang_sortasi"].(float64); ok {
				jjgSortasi += v
				for _, g := range params {
					if isJJG(g) {
						jjg[g.ID] += r["_sortasi_"+pid(g)].(float64)
					}
				}
			}
		}
		t["selisih_pct"] = nil
		if est > 0 {
			t["selisih_pct"] = Round(sel/est*100, 6)
		}
		for _, g := range params {
			if isJJG(g) {
				t["sortasi_"+pid(g)+"_pct"] = nil
				if jjgSortasi > 0 {
					t["sortasi_"+pid(g)+"_pct"] = Round(jjg[g.ID]/jjgSortasi*100, 6)
				}
			}
		}
	}
	finish(total, "")
	for i := range groups {
		finish(groups[i].Total, groups[i].Key)
	}

	notes := []string{fmt.Sprintf("Kg kebun = kg estimasi tiket (janjang × BJR blok). Selisih kg = netto pabrik − kg estimasi, hanya untuk SPB yang punya keduanya; tanda bila lebih dari %s%%.", strconv.FormatFloat(limit, 'f', -1, 64)),
		"Mutu sortasi dalam % dari janjang sortasi (jumlah semua parameter grading bersatuan janjang)."}
	var fl []string
	for _, k := range []string{"BELUM SORTASI", "SORTASI GANDA", "SELISIH JANJANG", selisihLabel} {
		if flags[k] > 0 {
			fl = append(fl, fmt.Sprintf("%s %s", thousands(int64(flags[k])), k))
		}
	}
	if len(fl) > 0 {
		notes = append(notes, "Bertanda: "+strings.Join(fl, ", ")+".")
	}
	return &Result{Columns: cols, Rows: out, Groups: groups, Total: total, Notes: notes, Drill: []string{"afdeling", "tgl", "spb_no", "blok"}}
}
