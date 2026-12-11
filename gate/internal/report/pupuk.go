package report

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"dod/gate/internal/route"
)

// Pupuk: Pemupukan, one row per block × fertilising activity × item, plan against realisation. Definition from
// DOPIMS (11 Dec 2026):
//   - fertilising activities: trx_blockactivity activitycode_name ILIKE 'PENABURAN PUPUK%' (not the transport);
//   - realisasi: those block activities in the period (afdeling of the BU); per (block, activity) the distinct
//     progress headers, Σ trx_progress_material.amount per item; days, Σhectare, HK = distinct (day, employee);
//   - rencana: Σ trx_rkh_detail_material.qty per (block, activity, item) under trx_rkh_detail of those activities,
//     RKH header of the BU with date in the period (the dosis columns are not consistent and are not used);
//   - per palm: ms_block.total_stand; per ha: planted hectares; afdeling of the block from the master;
//   - item units differ: summed per item only (groups per item; no grand total of quantities).
//
// Flags: TIDAK TEREALISASI, TANPA RENCANA.
type Pupuk struct{}

func (Pupuk) ID() string     { return "pemupukan" }
func (Pupuk) Name() string   { return "Pemupukan" }
func (Pupuk) Module() string { return "Perawatan" }
func (Pupuk) Description() string {
	return "Rencana (RKH) dan realisasi pemupukan per blok dan jenis pupuk: jumlah, persen realisasi, dosis per pokok dan per ha, hari, luas dan HK."
}
func (Pupuk) MaxDays() int { return 92 }

func (Pupuk) Needs() []Need {
	return []Need{
		{"FieldOperation", "trx_blockactivity", []string{"transdate", "businessunitdivision_id", "block_id", "activitycode_id", "activitycode_code", "activitycode_name", "hectare", "employee_workinfo_id", "progressheader_id", "is_deleted"}},
		{"FieldOperation", "trx_progress_material", []string{"progress_header_id", "item_code", "amount", "is_deleted"}},
		{"FieldOperation", "trx_rkh_header", []string{"id", "businessunit_id", "date", "is_deleted"}},
		{"FieldOperation", "trx_rkh_detail", []string{"id", "rkh_header_id", "block_id", "activitycode_id", "is_deleted"}},
		{"FieldOperation", "trx_rkh_detail_material", []string{"rkhdetail_id", "item_code", "qty", "is_deleted"}},
	}
}

// pupukSQL: $1 afdeling ids, $2 first day, $3 day after the last, $4 BU id. Rows with item NULL are block activities
// without any material (counted for the note).
const pupukSQL = `WITH act AS (
  SELECT b.activitycode_id AS id, max(b.activitycode_code) AS code, max(b.activitycode_name) AS name
  FROM "FieldOperation".trx_blockactivity b
  WHERE b.is_deleted = false AND b.businessunitdivision_id = ANY($1::bigint[]) AND b.activitycode_name ILIKE 'PENABURAN PUPUK%'
  GROUP BY 1
), b AS (
  SELECT b.transdate::date AS tgl, b.block_id, b.activitycode_id AS act, b.businessunitdivision_id AS budiv, b.hectare,
         b.employee_workinfo_id AS emp, b.progressheader_id AS ph
  FROM "FieldOperation".trx_blockactivity b
  WHERE b.is_deleted = false AND b.businessunitdivision_id = ANY($1::bigint[]) AND b.transdate >= $2::date AND b.transdate < $3::date
    AND b.activitycode_id IN (SELECT id FROM act)
), g AS (
  SELECT block_id, act, max(budiv) AS budiv, count(DISTINCT tgl) AS hari, COALESCE(sum(hectare), 0) AS ha,
         count(DISTINCT (tgl, emp)) FILTER (WHERE emp IS NOT NULL) AS hk
  FROM b GROUP BY 1, 2
), re AS (
  SELECT p.block_id, p.act, pm.item_code AS item, sum(pm.amount) AS qty
  FROM (SELECT DISTINCT block_id, act, ph FROM b WHERE ph IS NOT NULL) p
  JOIN "FieldOperation".trx_progress_material pm ON pm.progress_header_id = p.ph AND pm.is_deleted = false
  WHERE pm.item_code IS NOT NULL GROUP BY 1, 2, 3
), rn AS (
  SELECT d.block_id, d.activitycode_id AS act, m.item_code AS item, sum(COALESCE(m.qty, 0)) AS qty
  FROM "FieldOperation".trx_rkh_header h
  JOIN "FieldOperation".trx_rkh_detail d ON d.rkh_header_id = h.id AND d.is_deleted = false
  JOIN "FieldOperation".trx_rkh_detail_material m ON m.rkhdetail_id = d.id AND m.is_deleted = false
  WHERE h.is_deleted = false AND h.businessunit_id = $4::bigint AND h.date >= $2::date AND h.date < $3::date
    AND d.activitycode_id IN (SELECT id FROM act) AND m.item_code IS NOT NULL
  GROUP BY 1, 2, 3
), k AS (
  SELECT COALESCE(re.block_id, rn.block_id) AS block_id, COALESCE(re.act, rn.act) AS act, COALESCE(re.item, rn.item) AS item,
         rn.qty AS ren, re.qty AS real
  FROM re FULL JOIN rn ON rn.block_id = re.block_id AND rn.act = re.act AND rn.item = re.item
)
SELECT k.block_id, k.act, k.item, g.budiv, g.hari, g.ha::float8, g.hk, k.ren::float8, k.real::float8, COALESCE(a.code, ''), COALESCE(a.name, '')
FROM k LEFT JOIN g ON g.block_id = k.block_id AND g.act = k.act LEFT JOIN act a ON a.id = k.act
UNION ALL
SELECT g.block_id, g.act, NULL, g.budiv, g.hari, g.ha::float8, g.hk, NULL, NULL, '', ''
FROM g WHERE NOT EXISTS (SELECT 1 FROM re WHERE re.block_id = g.block_id AND re.act = g.act)`

// pupukNoMaterialSQL: planned fertilising details without any material line (for the note).
const pupukNoMaterialSQL = `SELECT count(*) FROM "FieldOperation".trx_rkh_header h
JOIN "FieldOperation".trx_rkh_detail d ON d.rkh_header_id = h.id AND d.is_deleted = false
WHERE h.is_deleted = false AND h.businessunit_id = $4::bigint AND h.date >= $2::date AND h.date < $3::date
  AND d.activitycode_id IN (SELECT DISTINCT b.activitycode_id FROM "FieldOperation".trx_blockactivity b
    WHERE b.is_deleted = false AND b.businessunitdivision_id = ANY($1::bigint[]) AND b.activitycode_name ILIKE 'PENABURAN PUPUK%')
  AND NOT EXISTS (SELECT 1 FROM "FieldOperation".trx_rkh_detail_material m WHERE m.rkhdetail_id = d.id AND m.is_deleted = false)`

type pupukRow struct {
	block, act *int64
	item       *string
	budiv      *int64
	hari, hk   *int64
	ha         *float64
	ren, real  *float64
	code, name string
}

func (r Pupuk) Run(ctx context.Context, tx pgx.Tx, u *route.Unit, p Params) (*Result, error) {
	divs, from, to := p.DivisionIDs(u), p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02")
	rows, err := tx.Query(ctx, pupukSQL, divs, from, to, u.ID)
	if err != nil {
		return nil, err
	}
	var raw []pupukRow
	for rows.Next() {
		var x pupukRow
		if err := rows.Scan(&x.block, &x.act, &x.item, &x.budiv, &x.hari, &x.ha, &x.hk, &x.ren, &x.real, &x.code, &x.name); err != nil {
			return nil, err
		}
		raw = append(raw, x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var noMaterial int64
	if err := tx.QueryRow(ctx, pupukNoMaterialSQL, divs, from, to, u.ID).Scan(&noMaterial); err != nil {
		return nil, err
	}
	var only map[int64]bool
	if p.Division != 0 || len(p.Only) > 0 {
		only = map[int64]bool{}
		for _, d := range divs {
			only[d] = true
		}
	}
	return pupukResult(u, raw, noMaterial, only), nil
}

var pupukCols = []Column{
	{ID: "bahan", Label: "Pupuk / Bahan", Type: "text"},
	{ID: "afdeling", Label: "Afdeling", Type: "text"},
	{ID: "blok", Label: "Blok", Type: "text"},
	{ID: "kegiatan", Label: "Kegiatan", Type: "text"},
	{ID: "pokok", Label: "Pokok", Type: "int", Sum: true},
	{ID: "luas_blok_ha", Label: "Luas Blok", Type: "num", Unit: "ha", Decimals: 2, Sum: true},
	{ID: "hari", Label: "Hari Kerja", Type: "int", Sum: true},
	{ID: "ha", Label: "Luas Dikerjakan", Type: "num", Unit: "ha", Decimals: 2, Sum: true},
	{ID: "hk", Label: "HK", Type: "int", Sum: true},
	{ID: "jml_rencana", Label: "Rencana", Type: "num", Decimals: 2, Sum: true},
	{ID: "jml_realisasi", Label: "Realisasi", Type: "num", Decimals: 2, Sum: true},
	{ID: "realisasi_pct", Label: "Realisasi", Type: "num", Unit: "%", Decimals: 1, Num: "jml_realisasi", Den: "_rencana_ada", Scale: 100},
	{ID: "per_pokok", Label: "Per Pokok", Type: "num", Decimals: 3, Num: "jml_realisasi", Den: "_pokok_real", Scale: 1},
	{ID: "per_ha", Label: "Per Ha", Type: "num", Decimals: 1, Num: "jml_realisasi", Den: "_luas_real", Scale: 1},
	{ID: "tanda", Label: "Tanda", Type: "text"},
}

// pupukResult labels, compares and flags the rows; groups per item (separate from SQL for tests).
func pupukResult(u *route.Unit, raw []pupukRow, noMaterial int64, only map[int64]bool) *Result {
	out := make([]Row, 0, len(raw))
	flags := map[string]int{}
	noBahan := 0
	itemLabel := func(code string) string {
		if m, ok := u.Materials[code]; ok && m.Name != "" {
			if m.UOM != "" {
				return m.Name + " (" + strings.ToLower(m.UOM) + ")"
			}
			return m.Name
		}
		return code
	}
	f := func(v *float64) float64 {
		if v == nil {
			return 0
		}
		return *v
	}
	n := func(v *int64) int64 {
		if v == nil {
			return 0
		}
		return *v
	}
	for _, x := range raw {
		if x.item == nil {
			noBahan++
			continue
		}
		blokKey, blok := "", "–"
		var b route.Block
		var budiv int64
		if x.budiv != nil {
			budiv = *x.budiv
		}
		if x.block != nil {
			blokKey = strconv.FormatInt(*x.block, 10)
			blok = "#" + blokKey
			if bb, ok := u.Blocks[*x.block]; ok {
				b = bb
				if b.Code != "" {
					blok = b.Code
				}
				if b.DivisionID != 0 {
					budiv = b.DivisionID
				}
			}
		}
		if only != nil && x.real == nil && !only[budiv] {
			continue // plan-only row of another afdeling (the plan side is read per BU)
		}
		afdKey := strconv.FormatInt(budiv, 10)
		afd := "#" + afdKey
		if budiv == 0 {
			afd, afdKey = "–", ""
		} else if d, ok := u.Division(budiv); ok && d.Code != "" {
			afd = d.Code
		}
		actKey := ""
		if x.act != nil {
			actKey = strconv.FormatInt(*x.act, 10)
		}
		keg := strings.TrimSpace(x.code + " " + x.name)
		if keg == "" {
			keg = "#" + actKey
		}
		ren, real := f(x.ren), f(x.real)
		pokok, luas := float64(b.TotalStand), b.PlantedHa
		row := Row{"bahan": itemLabel(*x.item), "bahan_id": *x.item, "afdeling": afd, "afdeling_id": afdKey, "blok": blok, "blok_id": blokKey,
			"kegiatan": keg, "activitycode_id": actKey, "pokok": b.TotalStand, "luas_blok_ha": Round(luas, 6),
			"hari": n(x.hari), "ha": Round(f(x.ha), 6), "hk": n(x.hk), "jml_rencana": Round(ren, 6), "jml_realisasi": Round(real, 6),
			"realisasi_pct": nil, "per_pokok": nil, "per_ha": nil, "_rencana_ada": 0.0, "_pokok_real": 0.0, "_luas_real": 0.0}
		var tanda string
		switch {
		case x.ren != nil && x.real == nil:
			tanda = "TIDAK TEREALISASI"
		case x.real != nil && x.ren == nil:
			tanda = "TANPA RENCANA"
		}
		if x.ren != nil && ren > 0 {
			row["_rencana_ada"] = Round(ren, 6)
			row["realisasi_pct"] = Round(real/ren*100, 6)
		}
		if x.real != nil {
			if pokok > 0 {
				row["per_pokok"] = Round(real/pokok, 6)
				row["_pokok_real"] = pokok
			}
			if luas > 0 {
				row["per_ha"] = Round(real/luas, 6)
				row["_luas_real"] = Round(luas, 6)
			}
		}
		if tanda != "" {
			flags[tanda]++
		}
		row["tanda"] = tanda
		out = append(out, row)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		for _, k := range []string{"bahan", "afdeling", "blok", "kegiatan"} {
			if a[k] != b[k] {
				return a[k].(string) < b[k].(string)
			}
		}
		return false
	})
	_, groups := Totals(pupukCols, out, "bahan_id", "bahan")
	ratios := func(t Row, key string) {
		var real, ren, renReal, pokok, luas float64
		for _, r := range out {
			if r["bahan_id"] != key {
				continue
			}
			real += r["jml_realisasi"].(float64)
			ren += r["jml_rencana"].(float64)
			if r["_rencana_ada"].(float64) > 0 {
				renReal += r["jml_realisasi"].(float64)
			}
			pokok += r["_pokok_real"].(float64)
			luas += r["_luas_real"].(float64)
		}
		t["realisasi_pct"] = pct(renReal, ren)
		t["per_pokok"] = ratio(real, pokok)
		t["per_ha"] = ratio(real, luas)
	}
	for i := range groups {
		ratios(groups[i].Total, groups[i].Key)
	}
	// No grand total: the items have different units (totals are per item, in Groups).
	total := Row{}
	notes := []string{"Jumlah dalam satuan bahannya (lihat nama bahan); karena satuannya berbeda, total hanya per bahan (Ringkasan per bahan). Per pokok = realisasi ÷ total pokok blok; per ha = realisasi ÷ luas blok."}
	var fl []string
	for _, k := range []string{"TIDAK TEREALISASI", "TANPA RENCANA"} {
		if flags[k] > 0 {
			fl = append(fl, fmt.Sprintf("%s %s", thousands(int64(flags[k])), k))
		}
	}
	if len(fl) > 0 {
		notes = append(notes, "Bertanda: "+strings.Join(fl, ", ")+".")
	}
	if noBahan > 0 {
		notes = append(notes, fmt.Sprintf("%s blok-kegiatan pemupukan dikerjakan tanpa catatan bahan (tidak tampil).", thousands(int64(noBahan))))
	}
	if noMaterial > 0 {
		notes = append(notes, fmt.Sprintf("%s rencana pemupukan (detail RKH) tanpa bahan (tidak tampil).", thousands(noMaterial)))
	}
	if u.MaterialsErr != "" {
		notes = append(notes, "Nama bahan belum bisa dibaca (ditampilkan kodenya): "+u.MaterialsErr)
	}
	return &Result{Columns: pupukCols, Rows: out, Groups: groups, Total: total, Notes: notes,
		Drill: []string{"bahan", "afdeling", "blok"}, GroupLabel: "Bahan"}
}
