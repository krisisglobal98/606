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

// Pemanen: Produktivitas Pemanen & Kemandoran. One row per (date, harvester, block) (owner 11 Dec 2026: down to the
// block; janjang, tickets and brondolan from trx_harvest, area from trx_blockactivity PANEN of that block, as agreed
// with DOPIMS): the blocks and area harvested
// (trx_blockactivity modul PANEN: name, NIK and kemandoran from there, as ms_employee_personal is not granted), tickets,
// janjang, kg estimasi (janjang × BJR of each block), brondolan, and the grading of the harvester's sampled tickets.
// One HK per (date, harvester), on its first block. Drilldown Kemandoran → Pemanen → Tanggal → Blok; ratios (kg/HK, jjg/HK, ha/HK, brondolan %, quality %)
// are recomputed at every level.
type Pemanen struct{}

func (Pemanen) ID() string     { return "produktivitas-pemanen" }
func (Pemanen) Name() string   { return "Produktivitas Pemanen & Kemandoran" }
func (Pemanen) Module() string { return "Panen" }
func (Pemanen) Description() string {
	return "Per pemanen per hari dan blok: luas, tiket, janjang, kg, brondolan dan mutu buah; rekap per kemandoran (output per HK, ha per HK)."
}
func (Pemanen) MaxDays() int { return 31 }

func (Pemanen) Needs() []Need {
	return []Need{
		{"FieldOperation", "trx_harvest", []string{"id", "transdate", "businessunitdivision_id", "block_id", "employee_workinfo_id", "tbs_total", "brondolan_kg", "is_deleted"}},
		{"FieldOperation", "trx_harvest_quality", []string{"harvest_id", "fruitquality_id", "qty", "is_deleted"}},
		{"FieldOperation", "trx_bjr_monthly", []string{"businessunit_id", "block_id", "period", "kg_bjr", "is_deleted"}},
		{"FieldOperation", "trx_blockactivity", []string{"transdate", "businessunitdivision_id", "employee_workinfo_id", "modul_name", "hectare", "name", "nik", "gangheader_id", "gangheader_name", "is_deleted"}},
	}
}

const pemanenSQL = `WITH h AS (
  SELECT h.id, h.transdate::date AS tgl, h.businessunitdivision_id AS budiv, COALESCE(h.block_id, 0) AS block_id, h.employee_workinfo_id AS emp,
         COALESCE(h.tbs_total, 0) AS jjg, COALESCE(h.brondolan_kg, 0) AS brd
  FROM "FieldOperation".trx_harvest h
  WHERE h.is_deleted = false AND h.businessunitdivision_id = ANY($1::bigint[]) AND h.transdate >= $2::date AND h.transdate < $3::date
    AND h.employee_workinfo_id IS NOT NULL
), q AS (
  SELECT q.harvest_id, q.fruitquality_id, sum(q.qty) AS qty
  FROM "FieldOperation".trx_harvest_quality q JOIN h ON h.id = q.harvest_id
  WHERE q.is_deleted = false GROUP BY 1, 2
), g AS (SELECT DISTINCT harvest_id FROM q),
hb AS (
  SELECT h.tgl, h.emp, h.block_id, min(h.budiv) AS budiv, count(*) AS tiket, sum(h.jjg) AS jjg, sum(h.brd) AS brd,
         COALESCE(sum(h.jjg) FILTER (WHERE g.harvest_id IS NOT NULL), 0) AS jjg_grading
  FROM h LEFT JOIN g ON g.harvest_id = h.id GROUP BY 1, 2, 3
), day AS (
  SELECT tgl, emp, min(budiv) AS budiv FROM hb GROUP BY 1, 2
), ba AS (
  SELECT b.transdate AS tgl, b.employee_workinfo_id AS emp, COALESCE(b.block_id, 0) AS block_id, sum(b.hectare) AS ha,
         max(b.name) AS name, max(b.nik) AS nik, max(b.gangheader_id) AS gang_id, max(b.gangheader_name) AS gang
  FROM "FieldOperation".trx_blockactivity b
  WHERE b.is_deleted = false AND b.businessunitdivision_id = ANY($1::bigint[]) AND b.modul_name = 'PANEN'
    AND b.transdate >= $2::date AND b.transdate < $3::date
  GROUP BY 1, 2, 3
), bad AS (
  SELECT tgl, emp, max(name) AS name, max(nik) AS nik, max(gang_id) AS gang_id, max(gang) AS gang FROM ba GROUP BY 1, 2
), k AS (
  -- blocks harvested that day, and blocks of the PANEN activity of a harvester who has tickets that day
  SELECT tgl, emp, block_id FROM hb
  UNION
  SELECT ba.tgl, ba.emp, ba.block_id FROM ba JOIN day ON day.tgl = ba.tgl AND day.emp = ba.emp
), mutu AS (
  SELECT x.tgl, x.emp, x.block_id, jsonb_object_agg(x.fid, x.qty) AS mutu
  FROM (SELECT h.tgl, h.emp, h.block_id, q.fruitquality_id::text AS fid, sum(q.qty) AS qty
        FROM q JOIN h ON h.id = q.harvest_id GROUP BY 1, 2, 3, 4) x
  GROUP BY 1, 2, 3
)
SELECT to_char(k.tgl, 'YYYY-MM-DD'), k.emp, COALESCE(hb.budiv, day.budiv), k.block_id, COALESCE(hb.tiket, 0), COALESCE(hb.jjg, 0)::bigint,
       COALESCE(hb.brd, 0)::float8, COALESCE(hb.jjg_grading, 0)::bigint, (hb.jjg * bj.kg_bjr)::float8,
       CASE WHEN bj.kg_bjr IS NOT NULL THEN COALESCE(hb.jjg, 0) ELSE 0 END::bigint, COALESCE(m.mutu, '{}'::jsonb)::text,
       ba.ha::float8, COALESCE(bad.name, ''), COALESCE(bad.nik, ''), COALESCE(bad.gang_id, 0), COALESCE(bad.gang, '')
FROM k
JOIN day ON day.tgl = k.tgl AND day.emp = k.emp
LEFT JOIN hb ON hb.tgl = k.tgl AND hb.emp = k.emp AND hb.block_id = k.block_id
LEFT JOIN LATERAL (
  SELECT m.kg_bjr FROM "FieldOperation".trx_bjr_monthly m
  WHERE hb.jjg IS NOT NULL AND m.is_deleted = false AND m.businessunit_id = $4::bigint AND m.block_id = k.block_id
    AND m.period <= (extract(year FROM k.tgl)::int * 100 + extract(month FROM k.tgl)::int)
  ORDER BY m.period DESC LIMIT 1
) bj ON true
LEFT JOIN mutu m ON m.tgl = k.tgl AND m.emp = k.emp AND m.block_id = k.block_id
LEFT JOIN ba ON ba.tgl = k.tgl AND ba.emp = k.emp AND ba.block_id = k.block_id
LEFT JOIN bad ON bad.tgl = k.tgl AND bad.emp = k.emp`

type pemanenRow struct {
	tgl               string
	emp, budiv, block int64
	tiket, jjg        int64
	brd               float64
	jjgGrad           int64
	kg                *float64
	jjgBJR            int64
	mutu              map[int64]float64
	ha                *float64
	name, nik         string
	gangID            int64
	gang              string
}

func (r Pemanen) Run(ctx context.Context, tx pgx.Tx, u *route.Unit, p Params) (*Result, error) {
	rows, err := tx.Query(ctx, pemanenSQL, p.DivisionIDs(u), p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02"), u.ID)
	if err != nil {
		return nil, err
	}
	var raw []pemanenRow
	for rows.Next() {
		var x pemanenRow
		var mutu string
		if err := rows.Scan(&x.tgl, &x.emp, &x.budiv, &x.block, &x.tiket, &x.jjg, &x.brd, &x.jjgGrad, &x.kg, &x.jjgBJR, &mutu,
			&x.ha, &x.name, &x.nik, &x.gangID, &x.gang); err != nil {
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
	return pemanenResult(u, raw), nil
}

// pemanenResult labels the rows and builds the columns, per-kemandoran groups and the total (separate for tests).
func pemanenResult(u *route.Unit, raw []pemanenRow) *Result {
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
	mid := func(f route.FruitQuality) string { return strconv.FormatInt(f.ID, 10) }

	cols := []Column{
		{ID: "kemandoran", Label: "Kemandoran", Type: "text"},
		{ID: "pemanen", Label: "Pemanen", Type: "text"},
		{ID: "tgl", Label: "Tanggal", Type: "date"},
		{ID: "nik", Label: "NIK", Type: "text"},
		{ID: "afdeling", Label: "Afdeling", Type: "text"},
		{ID: "blok", Label: "Blok", Type: "text"},
		{ID: "hk", Label: "HK", Type: "int", Sum: true},
		{ID: "luas_ha", Label: "Luas Panen", Type: "num", Unit: "ha", Decimals: 2, Sum: true},
		{ID: "tiket", Label: "Tiket", Type: "int", Sum: true},
		{ID: "janjang", Label: "Janjang", Type: "int", Unit: "jjg", Sum: true},
		{ID: "kg_estimasi", Label: "Kg Estimasi", Type: "num", Unit: "kg", Decimals: 0, Sum: true},
		{ID: "bjr", Label: "BJR", Type: "num", Unit: "kg/jjg", Decimals: 2, Num: "kg_estimasi", Den: "_jjg_bjr", Scale: 1},
		{ID: "kg_per_hk", Label: "Output", Type: "num", Unit: "kg/HK", Decimals: 0, Num: "kg_estimasi", Den: "hk", Scale: 1},
		{ID: "jjg_per_hk", Label: "Output", Type: "num", Unit: "jjg/HK", Decimals: 1, Num: "janjang", Den: "hk", Scale: 1},
		{ID: "ha_per_hk", Label: "Kapasitas", Type: "num", Unit: "ha/HK", Decimals: 2, Num: "luas_ha", Den: "hk", Scale: 1},
		{ID: "brondolan_kg", Label: "Brondolan", Type: "num", Unit: "kg", Decimals: 1, Sum: true},
		{ID: "brondolan_pct", Label: "Brondolan", Type: "num", Unit: "% kg", Decimals: 1, Num: "brondolan_kg", Den: "kg_estimasi", Scale: 100},
		{ID: "jjg_grading", Label: "Janjang Digrading", Type: "int", Sum: true},
	}
	for _, f := range fruit {
		cols = append(cols, Column{ID: "mutu_" + mid(f) + "_pct", Label: f.Name, Type: "num", Unit: "%", Decimals: 1, Num: "_mutu_" + mid(f), Den: "jjg_grading", Scale: 100})
	}
	byID := map[string]Column{}
	for _, c := range cols {
		byID[c.ID] = c
	}

	// The HK of a day goes on its smallest block id.
	firstBlock := map[string]int64{}
	for _, x := range raw {
		k := x.tgl + "|" + strconv.FormatInt(x.emp, 10)
		if b, ok := firstBlock[k]; !ok || x.block < b {
			firstBlock[k] = x.block
		}
	}
	out := make([]Row, 0, len(raw))
	people := map[int64]bool{}
	for _, x := range raw {
		people[x.emp] = true
		d, ok := u.Division(x.budiv)
		afd := d.Code
		if !ok || afd == "" {
			afd = "#" + strconv.FormatInt(x.budiv, 10)
		}
		gang, gangKey := x.gang, strconv.FormatInt(x.gangID, 10)
		if gang == "" {
			gang, gangKey = "Tanpa kemandoran", "0"
		}
		name := x.name
		if name == "" {
			name = "#" + strconv.FormatInt(x.emp, 10)
		}
		blokKey, blok := strconv.FormatInt(x.block, 10), "TANPA BLOK"
		if x.block != 0 {
			blok = "#" + blokKey
			if bl, ok := u.Blocks[x.block]; ok && bl.Code != "" {
				blok = bl.Code
			}
		}
		dayKey := x.tgl + "|" + strconv.FormatInt(x.emp, 10)
		hk := int64(0)
		if firstBlock[dayKey] == x.block {
			hk = 1
		}
		row := Row{"kemandoran": gang, "kemandoran_id": gangKey, "pemanen": name, "pemanen_id": gangKey + "|" + strconv.FormatInt(x.emp, 10), "tgl": x.tgl,
			"nik": x.nik, "afdeling": afd, "afdeling_id": strconv.FormatInt(x.budiv, 10), "blok": blok, "blok_id": blokKey, "hk": hk, "luas_ha": nilOr(x.ha),
			"tiket": x.tiket, "janjang": x.jjg, "kg_estimasi": nilOr(x.kg), "bjr": nil, "kg_per_hk": nil, "jjg_per_hk": nil,
			"ha_per_hk": nil, "brondolan_kg": Round(x.brd, 6), "brondolan_pct": nil, "jjg_grading": x.jjgGrad, "_jjg_bjr": x.jjgBJR}
		if x.kg != nil && x.jjgBJR > 0 {
			row["bjr"] = Round(*x.kg/float64(x.jjgBJR), 6)
			row["brondolan_pct"] = pct(x.brd, *x.kg)
		}
		for _, f := range fruit {
			row["_mutu_"+mid(f)] = x.mutu[f.ID]
			if x.jjgGrad > 0 {
				row["mutu_"+mid(f)+"_pct"] = pct(x.mutu[f.ID], float64(x.jjgGrad))
			} else {
				row["mutu_"+mid(f)+"_pct"] = nil
			}
		}
		out = append(out, row)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		for _, k := range []string{"kemandoran", "pemanen", "tgl", "blok"} {
			if a[k] != b[k] {
				return a[k].(string) < b[k].(string)
			}
		}
		return false
	})

	sumOf := func(rows []Row) Row {
		t := Row{}
		for _, c := range cols {
			if c.Sum {
				var fi float64
				var ii int64
				isInt := c.Type == "int"
				for _, r := range rows {
					switch v := r[c.ID].(type) {
					case int64:
						ii += v
					case float64:
						fi += v
					}
				}
				if isInt {
					t[c.ID] = ii
				} else {
					t[c.ID] = Round(fi, 6)
				}
			}
		}
		for _, c := range cols {
			if c.Num == "" {
				continue
			}
			var n, d float64
			for _, r := range rows {
				n += asFloat(r[c.Num])
				d += asFloat(r[c.Den])
			}
			t[c.ID] = ratio(n*c.Scale, d)
		}
		ppl := map[string]bool{}
		for _, r := range rows {
			ppl[r["pemanen_id"].(string)] = true
		}
		t["pemanen_jumlah"] = int64(len(ppl))
		return t
	}
	byGang := map[string][]Row{}
	labels := map[string]string{}
	for _, r := range out {
		k := r["kemandoran_id"].(string)
		byGang[k] = append(byGang[k], r)
		labels[k] = r["kemandoran"].(string)
	}
	var groups []Group
	for k, rs := range byGang {
		groups = append(groups, Group{Key: k, Label: labels[k], Total: sumOf(rs), Rows: len(rs)})
	}
	sort.SliceStable(groups, func(a, b int) bool { return groups[a].Label < groups[b].Label })

	summary := []Column{byID["hk"], {ID: "pemanen_jumlah", Label: "Pemanen", Type: "int"}, byID["janjang"], byID["kg_estimasi"], byID["kg_per_hk"], byID["ha_per_hk"],
		byID["jjg_per_hk"], byID["luas_ha"], byID["bjr"], byID["brondolan_pct"], byID["tiket"], byID["jjg_grading"]}
	for _, f := range fruit {
		summary = append(summary, byID["mutu_"+mid(f)+"_pct"])
	}
	notes := []string{
		fmt.Sprintf("%s pemanen dalam %d kemandoran; satu baris = pemanen per hari per blok; HK dihitung sekali per pemanen per hari.", thousands(int64(len(people))), len(groups)),
		"Nama, NIK, kemandoran dan luas dari kegiatan PANEN (trx_blockactivity); mutu buah dari tiket yang digrading.",
	}
	return &Result{Columns: cols, Summary: summary, Rows: out, Groups: groups, Total: sumOf(out), Notes: notes, Drill: []string{"kemandoran", "pemanen", "tgl", "blok"}}
}

func asFloat(v any) float64 {
	switch x := v.(type) {
	case int64:
		return float64(x)
	case float64:
		return x
	}
	return 0
}
