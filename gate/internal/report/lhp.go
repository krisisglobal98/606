package report

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"

	"github.com/jackc/pgx/v5"

	"dod/gate/internal/route"
)

// LHP: Laporan Harian Panen per blok, the field view of a harvest day. Per (date, afdeling, block):
//   - area: block area and productive palms (ms_block), harvested area = sum of the harvesters' hectare in
//     trx_blockactivity (modul PANEN; each harvester's row holds the area that person harvested);
//   - work: harvesters (distinct employees), tickets, TPH;
//   - output: janjang, kg estimasi (janjang × BJR, as Produksi Panen Harian), brondolan;
//   - ratios: AKP realisasi = janjang ÷ (productive palms × harvested ÷ block area), kg/ha, kg/HK, janjang/HK, ha/HK,
//     brondolan % of kg;
//   - quality: grading of the sampled tickets (trx_harvest_quality per ms_fruitquality) as % of their janjang, and
//     TPH kept dirty / not neatly stacked as % of tickets.
//
// Totals recompute every ratio from sums; HK in a total counts a harvester once per day even across blocks.
type LHP struct{}

func (LHP) ID() string     { return "lhp-blok" }
func (LHP) Name() string   { return "Laporan Harian Panen (LHP) per Blok" }
func (LHP) Module() string { return "Panen" }
func (LHP) Description() string {
	return "Luas panen, HK pemanen, janjang, kg, BJR, AKP, output per HK dan per ha, brondolan, mutu buah (grading) dan kondisi TPH per blok."
}
func (LHP) MaxDays() int { return 92 }

func (LHP) Needs() []Need {
	return []Need{
		{"FieldOperation", "trx_harvest", []string{"id", "transdate", "businessunitdivision_id", "block_id", "employee_workinfo_id", "tph_no", "tbs_total", "brondolan_kg", "is_dirty", "is_neatly_stacked", "is_deleted"}},
		{"FieldOperation", "trx_harvest_quality", []string{"harvest_id", "fruitquality_id", "qty", "is_deleted"}},
		{"FieldOperation", "trx_bjr_monthly", []string{"businessunit_id", "block_id", "period", "kg_bjr", "is_deleted"}},
		{"FieldOperation", "trx_blockactivity", []string{"transdate", "businessunitdivision_id", "block_id", "modul_name", "hectare", "qty", "is_deleted"}},
	}
}

const lhpSQL = `WITH h AS (
  SELECT h.id, h.transdate::date AS tgl, h.businessunitdivision_id AS budiv, h.block_id, h.employee_workinfo_id AS emp, h.tph_no,
         COALESCE(h.tbs_total, 0) AS jjg, COALESCE(h.brondolan_kg, 0) AS brd, h.is_dirty, h.is_neatly_stacked
  FROM "FieldOperation".trx_harvest h
  WHERE h.is_deleted = false AND h.businessunitdivision_id = ANY($1::bigint[]) AND h.transdate >= $2::date AND h.transdate < $3::date
), q AS (
  SELECT q.harvest_id, q.fruitquality_id, sum(q.qty) AS qty
  FROM "FieldOperation".trx_harvest_quality q JOIN h ON h.id = q.harvest_id
  WHERE q.is_deleted = false GROUP BY 1, 2
), g AS (SELECT DISTINCT harvest_id FROM q),
blk AS (
  SELECT h.tgl, h.budiv, h.block_id, count(*) AS tiket, count(DISTINCT h.emp) AS pemanen, count(DISTINCT h.tph_no) AS tph,
         sum(h.jjg) AS jjg, sum(h.brd) AS brd,
         count(*) FILTER (WHERE h.is_dirty) AS tph_kotor, count(*) FILTER (WHERE NOT COALESCE(h.is_neatly_stacked, false)) AS tph_tidak_rapi,
         count(g.harvest_id) AS tiket_grading, COALESCE(sum(h.jjg) FILTER (WHERE g.harvest_id IS NOT NULL), 0) AS jjg_grading
  FROM h LEFT JOIN g ON g.harvest_id = h.id GROUP BY 1, 2, 3
), mutu AS (
  SELECT x.tgl, x.budiv, x.block_id, jsonb_object_agg(x.fid, x.qty) AS mutu
  FROM (SELECT h.tgl, h.budiv, h.block_id, q.fruitquality_id::text AS fid, sum(q.qty) AS qty
        FROM q JOIN h ON h.id = q.harvest_id GROUP BY 1, 2, 3, 4) x
  GROUP BY 1, 2, 3
), ba AS (
  SELECT b.transdate AS tgl, b.block_id, sum(b.hectare) AS ha, sum(b.qty) AS kg_bkm
  FROM "FieldOperation".trx_blockactivity b
  WHERE b.is_deleted = false AND b.businessunitdivision_id = ANY($1::bigint[]) AND b.modul_name = 'PANEN'
    AND b.transdate >= $2::date AND b.transdate < $3::date
  GROUP BY 1, 2
)
SELECT to_char(blk.tgl, 'YYYY-MM-DD'), blk.budiv, blk.block_id, blk.tiket, blk.pemanen, blk.tph, blk.jjg::bigint, blk.brd::float8,
       blk.tph_kotor, blk.tph_tidak_rapi, blk.tiket_grading, blk.jjg_grading::bigint, ba.ha::float8, ba.kg_bkm::float8, COALESCE(m.mutu, '{}'::jsonb)::text,
       bj.kg_bjr::float8, bj.period
FROM blk
LEFT JOIN ba ON ba.tgl = blk.tgl AND ba.block_id = blk.block_id
LEFT JOIN mutu m ON m.tgl = blk.tgl AND m.budiv = blk.budiv AND m.block_id = blk.block_id
LEFT JOIN LATERAL (
  SELECT x.kg_bjr, x.period FROM "FieldOperation".trx_bjr_monthly x
  WHERE x.is_deleted = false AND x.businessunit_id = $4::bigint AND x.block_id = blk.block_id
    AND x.period <= (extract(year FROM blk.tgl)::int * 100 + extract(month FROM blk.tgl)::int)
  ORDER BY x.period DESC LIMIT 1
) bj ON true`

// Harvesters per day and afdeling, to count HK once per person and day in totals.
const lhpHKSQL = `SELECT DISTINCT to_char(h.transdate::date, 'YYYY-MM-DD'), h.businessunitdivision_id, h.employee_workinfo_id
FROM "FieldOperation".trx_harvest h
WHERE h.is_deleted = false AND h.businessunitdivision_id = ANY($1::bigint[]) AND h.transdate >= $2::date AND h.transdate < $3::date
  AND h.employee_workinfo_id IS NOT NULL`

type lhpRow struct {
	tgl                         string
	budiv, block                int64
	tiket, pemanen, tph         int64
	jjg                         int64
	brd                         float64
	kotor, tidakRapi, tiketGrad int64
	jjgGrad                     int64
	ha                          *float64
	kgBKM                       *float64
	mutu                        map[int64]float64
	bjr                         *float64
	period                      *int32
}

type lhpHK struct {
	tgl   string
	budiv int64
	emp   int64
}

func (r LHP) Run(ctx context.Context, tx pgx.Tx, u *route.Unit, p Params) (*Result, error) {
	ids, from, to := p.DivisionIDs(u), p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02")
	rows, err := tx.Query(ctx, lhpSQL, ids, from, to, u.ID)
	if err != nil {
		return nil, err
	}
	var raw []lhpRow
	for rows.Next() {
		var x lhpRow
		var mutu string
		if err := rows.Scan(&x.tgl, &x.budiv, &x.block, &x.tiket, &x.pemanen, &x.tph, &x.jjg, &x.brd, &x.kotor, &x.tidakRapi, &x.tiketGrad, &x.jjgGrad, &x.ha, &x.kgBKM, &mutu, &x.bjr, &x.period); err != nil {
			return nil, err
		}
		var m map[string]float64
		if err := json.Unmarshal([]byte(mutu), &m); err != nil {
			return nil, fmt.Errorf("mutu: %w", err)
		}
		x.mutu = map[int64]float64{}
		for k, v := range m {
			id, _ := strconv.ParseInt(k, 10, 64)
			x.mutu[id] = v
		}
		raw = append(raw, x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	hrows, err := tx.Query(ctx, lhpHKSQL, ids, from, to)
	if err != nil {
		return nil, err
	}
	var hk []lhpHK
	for hrows.Next() {
		var x lhpHK
		if err := hrows.Scan(&x.tgl, &x.budiv, &x.emp); err != nil {
			return nil, err
		}
		hk = append(hk, x)
	}
	if err := hrows.Err(); err != nil {
		return nil, err
	}
	return lhpResult(u, raw, hk), nil
}

// lhpAcc adds up one group (afdeling or total) so every ratio is computed from sums.
type lhpAcc struct {
	tiket, tph, jjg, kotor, tidakRapi, jjgGrad, jjgBJR  int64
	brd, kg, ha, pokokPanen, haForAKP, jjgForAKP, kgBKM float64
	mutu                                                map[int64]float64
	hk                                                  map[string]bool
}

func newLHPAcc() *lhpAcc { return &lhpAcc{mutu: map[int64]float64{}, hk: map[string]bool{}} }

func pct(a, b float64) any {
	if b <= 0 {
		return nil
	}
	return Round(a*100/b, 6)
}

func ratio(a, b float64) any {
	if b <= 0 {
		return nil
	}
	return Round(a/b, 6)
}

// lhpResult builds rows, per-afdeling summaries and the total (separate from SQL for tests).
func lhpResult(u *route.Unit, raw []lhpRow, hk []lhpHK) *Result {
	// Grading kinds present in the data, in code order.
	kinds := map[int64]bool{}
	for _, x := range raw {
		for id := range x.mutu {
			kinds[id] = true
		}
	}
	var fruit []route.FruitQuality
	for id := range kinds {
		f, ok := u.Fruit[id]
		if !ok {
			f = route.FruitQuality{ID: id, Code: "#" + strconv.FormatInt(id, 10), Name: "Mutu #" + strconv.FormatInt(id, 10)}
		}
		fruit = append(fruit, f)
	}
	sort.Slice(fruit, func(i, j int) bool { return fruit[i].Code < fruit[j].Code })
	mutuID := func(f route.FruitQuality) string { return "mutu_" + strconv.FormatInt(f.ID, 10) + "_pct" }

	cols := []Column{
		{ID: "tgl", Label: "Tanggal", Type: "date"},
		{ID: "afdeling", Label: "Afdeling", Type: "text"},
		{ID: "blok", Label: "Blok", Type: "text"},
		{ID: "luas_blok_ha", Label: "Luas Blok", Type: "num", Unit: "ha", Decimals: 2},
		{ID: "pokok_produktif", Label: "Pokok Produktif", Type: "int"},
		{ID: "luas_panen_ha", Label: "Luas Panen", Type: "num", Unit: "ha", Decimals: 2, Sum: true},
		{ID: "hk", Label: "HK Pemanen", Type: "int", Sum: true},
		{ID: "tiket", Label: "Tiket", Type: "int", Sum: true},
		{ID: "tph", Label: "TPH", Type: "int", Sum: true},
		{ID: "janjang", Label: "Janjang", Type: "int", Unit: "jjg", Sum: true},
		{ID: "bjr", Label: "BJR", Type: "num", Unit: "kg/jjg", Decimals: 2, Num: "kg_estimasi", Den: "_jjg_bjr", Scale: 1},
		{ID: "kg_estimasi", Label: "Kg Estimasi", Type: "num", Unit: "kg", Decimals: 0, Sum: true},
		{ID: "kg_bkm", Label: "Kg BKM", Type: "num", Unit: "kg", Decimals: 0, Sum: true},
		{ID: "akp_pct", Label: "AKP Realisasi", Type: "num", Unit: "%", Decimals: 1, Num: "_jjg_akp", Den: "_pokok_panen", Scale: 100},
		{ID: "kg_per_ha", Label: "Yield", Type: "num", Unit: "kg/ha", Decimals: 0, Num: "kg_estimasi", Den: "luas_panen_ha", Scale: 1},
		{ID: "kg_per_hk", Label: "Output", Type: "num", Unit: "kg/HK", Decimals: 0, Num: "kg_estimasi", Den: "hk", Scale: 1},
		{ID: "jjg_per_hk", Label: "Output", Type: "num", Unit: "jjg/HK", Decimals: 1, Num: "janjang", Den: "hk", Scale: 1},
		{ID: "ha_per_hk", Label: "Kapasitas", Type: "num", Unit: "ha/HK", Decimals: 2, Num: "luas_panen_ha", Den: "hk", Scale: 1},
		{ID: "brondolan_kg", Label: "Brondolan", Type: "num", Unit: "kg", Decimals: 1, Sum: true},
		{ID: "brondolan_pct", Label: "Brondolan", Type: "num", Unit: "% kg", Decimals: 1, Num: "brondolan_kg", Den: "kg_estimasi", Scale: 100},
		{ID: "jjg_grading", Label: "Janjang Digrading", Type: "int", Sum: true},
		{ID: "cakupan_grading_pct", Label: "Cakupan Grading", Type: "num", Unit: "% jjg", Decimals: 1, Num: "jjg_grading", Den: "janjang", Scale: 100},
	}
	for _, f := range fruit {
		cols = append(cols, Column{ID: mutuID(f), Label: f.Name, Type: "num", Unit: "%", Decimals: 1, Num: "_mutu_" + strconv.FormatInt(f.ID, 10), Den: "jjg_grading", Scale: 100})
	}
	cols = append(cols,
		Column{ID: "tph_kotor_pct", Label: "TPH Kotor", Type: "num", Unit: "% tiket", Decimals: 1, Num: "_tph_kotor", Den: "tiket", Scale: 100},
		Column{ID: "tph_tidak_rapi_pct", Label: "TPH Tidak Rapi", Type: "num", Unit: "% tiket", Decimals: 1, Num: "_tph_tidak_rapi", Den: "tiket", Scale: 100},
	)
	byID := map[string]Column{}
	for _, c := range cols {
		byID[c.ID] = c
	}
	summary := []Column{byID["luas_panen_ha"], byID["hk"], byID["janjang"], byID["kg_estimasi"], byID["kg_per_hk"], byID["akp_pct"],
		byID["bjr"], byID["kg_per_ha"], byID["jjg_per_hk"], byID["ha_per_hk"], byID["brondolan_pct"], byID["tiket"], byID["jjg_grading"], byID["cakupan_grading_pct"], byID["kg_bkm"]}
	for _, f := range fruit {
		summary = append(summary, byID[mutuID(f)])
	}
	summary = append(summary, byID["tph_kotor_pct"], byID["tph_tidak_rapi_pct"])

	accs := map[string]*lhpAcc{}
	total := newLHPAcc()
	labels := map[string]string{}
	noHa, noBJR, fallback, noArea := 0, 0, 0, 0
	out := make([]Row, 0, len(raw))
	for _, x := range raw {
		d, ok := u.Division(x.budiv)
		key := strconv.FormatInt(x.budiv, 10)
		afd := d.Code
		if !ok || afd == "" {
			afd = "#" + key
		}
		labels[key] = afd
		b, known := u.Blocks[x.block]
		blok := "#" + strconv.FormatInt(x.block, 10)
		if known && b.Code != "" {
			blok = b.Code
		}
		row := Row{"tgl": x.tgl, "afdeling": afd, "afdeling_id": key, "blok": blok, "blok_id": strconv.FormatInt(x.block, 10), "luas_blok_ha": nil, "pokok_produktif": nil,
			"luas_panen_ha": nil, "hk": x.pemanen, "tiket": x.tiket, "tph": x.tph, "janjang": x.jjg, "bjr": nil, "kg_estimasi": nil,
			"akp_pct": nil, "kg_per_ha": nil, "kg_per_hk": nil, "jjg_per_hk": ratio(float64(x.jjg), float64(x.pemanen)), "ha_per_hk": nil,
			"brondolan_kg": Round(x.brd, 6), "brondolan_pct": nil, "jjg_grading": x.jjgGrad, "kg_bkm": nilOr(x.kgBKM), "cakupan_grading_pct": pct(float64(x.jjgGrad), float64(x.jjg)),
			"tph_kotor_pct": pct(float64(x.kotor), float64(x.tiket)), "tph_tidak_rapi_pct": pct(float64(x.tidakRapi), float64(x.tiket)),
			"_tph_kotor": x.kotor, "_tph_tidak_rapi": x.tidakRapi, "_jjg_bjr": int64(0), "_jjg_akp": int64(0), "_pokok_panen": 0.0}
		if known && b.PlantedHa > 0 {
			row["luas_blok_ha"] = Round(b.PlantedHa, 6)
		}
		if known && b.ProductiveStand > 0 {
			row["pokok_produktif"] = b.ProductiveStand
		}
		var kg float64
		if x.bjr != nil {
			kg = float64(x.jjg) * *x.bjr
			row["bjr"] = Round(*x.bjr, 6)
			row["_jjg_bjr"] = x.jjg
			row["kg_estimasi"] = Round(kg, 6)
			row["kg_per_hk"] = ratio(kg, float64(x.pemanen))
			row["brondolan_pct"] = pct(x.brd, kg)
			per := int(*x.period)
			if strconv.Itoa(per) != x.tgl[0:4]+x.tgl[5:7] {
				fallback++
				row["bjr_note"] = fmt.Sprintf("BJR bulan %04d-%02d", per/100, per%100)
			}
		} else {
			noBJR++
		}
		var pokokPanen float64
		if x.ha != nil && *x.ha > 0 {
			ha := *x.ha
			row["luas_panen_ha"] = Round(ha, 6)
			row["ha_per_hk"] = ratio(ha, float64(x.pemanen))
			if kg > 0 {
				row["kg_per_ha"] = ratio(kg, ha)
			}
			if known && b.PlantedHa > 0 && b.ProductiveStand > 0 {
				share := ha / b.PlantedHa
				if share > 1 {
					share = 1
					row["luas_panen_ha_note"] = "Luas panen melebihi luas blok"
				}
				pokokPanen = float64(b.ProductiveStand) * share
				row["akp_pct"] = pct(float64(x.jjg), pokokPanen)
				row["_jjg_akp"] = x.jjg
				row["_pokok_panen"] = Round(pokokPanen, 6)
			} else {
				noArea++
			}
		} else {
			noHa++
		}
		for _, f := range fruit {
			row["_mutu_"+strconv.FormatInt(f.ID, 10)] = x.mutu[f.ID]
			if v, ok := x.mutu[f.ID]; ok {
				row[mutuID(f)] = pct(v, float64(x.jjgGrad))
			} else if x.jjgGrad > 0 {
				row[mutuID(f)] = 0.0
			} else {
				row[mutuID(f)] = nil
			}
		}
		out = append(out, row)

		for _, a := range []*lhpAcc{total, accOf(accs, key)} {
			a.tiket += x.tiket
			a.tph += x.tph
			a.jjg += x.jjg
			a.kotor += x.kotor
			a.tidakRapi += x.tidakRapi
			a.jjgGrad += x.jjgGrad
			a.brd += x.brd
			if x.bjr != nil {
				a.kg += kg
				a.jjgBJR += x.jjg
			}
			if x.ha != nil {
				a.ha += *x.ha
			}
			if x.kgBKM != nil {
				a.kgBKM += *x.kgBKM
			}
			if pokokPanen > 0 {
				a.pokokPanen += pokokPanen
				a.jjgForAKP += float64(x.jjg)
			}
			for id, v := range x.mutu {
				a.mutu[id] += v
			}
		}
	}
	for _, h := range hk {
		k := h.tgl + "|" + strconv.FormatInt(h.emp, 10)
		total.hk[k] = true
		accOf(accs, strconv.FormatInt(h.budiv, 10)).hk[k] = true
	}

	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a["tgl"] != b["tgl"] {
			return a["tgl"].(string) < b["tgl"].(string)
		}
		if a["afdeling"] != b["afdeling"] {
			return a["afdeling"].(string) < b["afdeling"].(string)
		}
		return a["blok"].(string) < b["blok"].(string)
	})

	sum := func(a *lhpAcc) Row {
		hkN := float64(len(a.hk))
		t := Row{"luas_panen_ha": Round(a.ha, 6), "hk": int64(len(a.hk)), "tiket": a.tiket, "tph": a.tph, "janjang": a.jjg, "kg_estimasi": Round(a.kg, 6),
			"bjr": ratio(a.kg, float64(a.jjgBJR)), "akp_pct": pct(a.jjgForAKP, a.pokokPanen), "kg_per_ha": ratio(a.kg, a.ha),
			"kg_per_hk": ratio(a.kg, hkN), "jjg_per_hk": ratio(float64(a.jjg), hkN), "ha_per_hk": ratio(a.ha, hkN),
			"brondolan_kg": Round(a.brd, 6), "brondolan_pct": pct(a.brd, a.kg), "jjg_grading": a.jjgGrad, "kg_bkm": Round(a.kgBKM, 6), "cakupan_grading_pct": pct(float64(a.jjgGrad), float64(a.jjg)),
			"tph_kotor_pct": pct(float64(a.kotor), float64(a.tiket)), "tph_tidak_rapi_pct": pct(float64(a.tidakRapi), float64(a.tiket))}
		for _, f := range fruit {
			t[mutuID(f)] = pct(a.mutu[f.ID], float64(a.jjgGrad))
		}
		return t
	}
	var groups []Group
	for key, a := range accs {
		n := 0
		for _, r := range out {
			if r["afdeling_id"] == key {
				n++
			}
		}
		groups = append(groups, Group{Key: key, Label: labels[key], Total: sum(a), Rows: n})
	}
	sort.SliceStable(groups, func(a, b int) bool { return groups[a].Label < groups[b].Label })

	notes := []string{"HK = pemanen berbeda per hari; satu pemanen di dua blok pada hari yang sama dihitung satu HK di total.",
		"Mutu buah dari tiket yang digrading (sampel), dalam % janjang yang digrading."}
	if total.jjg > 0 {
		notes = append(notes, fmt.Sprintf("Janjang digrading %s dari %s janjang (%s%%).", thousands(total.jjgGrad), thousands(total.jjg), strconv.FormatFloat(Round(float64(total.jjgGrad)*100/float64(total.jjg), 1), 'f', 1, 64)))
	}
	if noBJR > 0 {
		notes = append(notes, fmt.Sprintf("%d baris tanpa BJR: kg, output kg dan brondolan %% kosong.", noBJR))
	}
	if fallback > 0 {
		notes = append(notes, fmt.Sprintf("%d baris memakai BJR bulan terakhir yang tersedia.", fallback))
	}
	if noHa > 0 {
		notes = append(notes, fmt.Sprintf("%d baris tanpa luas panen di kegiatan PANEN (trx_blockactivity): luas, yield, ha/HK dan AKP kosong.", noHa))
	}
	if noArea > 0 {
		notes = append(notes, fmt.Sprintf("%d baris tanpa luas blok atau pokok produktif di master blok: AKP kosong.", noArea))
	}
	return &Result{Columns: cols, Summary: summary, Rows: out, Groups: groups, Total: sum(total), Notes: notes, Drill: []string{"afdeling", "blok", "tgl"}}
}

func accOf(m map[string]*lhpAcc, key string) *lhpAcc {
	a, ok := m[key]
	if !ok {
		a = newLHPAcc()
		m[key] = a
	}
	return a
}
