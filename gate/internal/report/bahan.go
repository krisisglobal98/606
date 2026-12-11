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

// Bahan: Pemakaian Bahan per Kegiatan, one row per afdeling × block × activity × item, every activity and item (owner
// 11 Dec 2026: the smallest level is the block; realisasi by the block of the progress, rencana by the block of the
// RKH detail, "TANPA BLOK" when there is none). Definition
// from DOPIMS (11 Dec 2026):
//   - realisasi from the progress (trx_progress_header is_deleted = false, afdeling of the BU, transdate in the
//     period; activitycode_id is text, cast when numeric) and trx_progress_material (is_deleted = false), so material
//     used but not yet verified shows too: Σamount, distinct headers, distinct blocks, Σ trx_progress_detail.hectare of
//     those headers, and headers without a block activity (belum verifikasi);
//   - rencana: Σ trx_rkh_detail_material.qty under the RKH of the BU in the period, every activity; afdeling of the
//     detail's block from the master;
//   - joined per (afdeling, activity, item); units differ per item, so totals are per item only.
//
// Flags: TIDAK TEREALISASI, TANPA RENCANA, BELUM VERIFIKASI.
type Bahan struct{}

func (Bahan) ID() string     { return "pemakaian-bahan" }
func (Bahan) Name() string   { return "Pemakaian Bahan per Kegiatan" }
func (Bahan) Module() string { return "Perawatan" }
func (Bahan) Description() string {
	return "Rencana (RKH) dan pemakaian bahan per kegiatan dan afdeling, termasuk pekerjaan yang belum diverifikasi: jumlah, persen realisasi, pemakaian per ha."
}
func (Bahan) MaxDays() int { return 92 }

func (Bahan) Needs() []Need {
	return []Need{
		{"FieldOperation", "trx_progress_header", []string{"id", "businessunitdivision_id", "transdate", "block_id", "activitycode_id", "is_deleted"}},
		{"FieldOperation", "trx_progress_material", []string{"progress_header_id", "item_code", "amount", "is_deleted"}},
		{"FieldOperation", "trx_progress_detail", []string{"progressheader_id", "hectare", "is_deleted"}},
		{"FieldOperation", "trx_blockactivity", []string{"progressheader_id", "businessunitdivision_id", "activitycode_id", "activitycode_code", "activitycode_name", "modul_id", "modul_name", "transdate", "is_deleted"}},
		{"FieldOperation", "trx_rkh_header", []string{"id", "businessunit_id", "date", "is_deleted"}},
		{"FieldOperation", "trx_rkh_detail", []string{"id", "rkh_header_id", "block_id", "activitycode_id", "is_deleted"}},
		{"FieldOperation", "trx_rkh_detail_material", []string{"rkhdetail_id", "item_code", "qty", "is_deleted"}},
	}
}

// bahanRealSQL: $1 afdeling ids, $2 first day, $3 day after the last.
const bahanRealSQL = `WITH ph AS (
  SELECT p.id, p.businessunitdivision_id AS budiv, p.block_id,
         CASE WHEN p.activitycode_id ~ '^[0-9]+$' THEN p.activitycode_id::bigint END AS act
  FROM "FieldOperation".trx_progress_header p
  WHERE p.is_deleted = false AND p.businessunitdivision_id = ANY($1::bigint[]) AND p.transdate >= $2::date AND p.transdate < $3::date
), pm AS (
  SELECT ph.id, ph.budiv, ph.act, ph.block_id, m.item_code AS item, sum(m.amount) AS amt
  FROM ph JOIN "FieldOperation".trx_progress_material m ON m.progress_header_id = ph.id AND m.is_deleted = false
  WHERE m.item_code IS NOT NULL
  GROUP BY 1, 2, 3, 4, 5
), hd AS (
  SELECT d.progressheader_id AS id, sum(COALESCE(d.hectare, 0)) AS ha
  FROM "FieldOperation".trx_progress_detail d
  WHERE d.is_deleted = false AND d.progressheader_id IN (SELECT id FROM pm)
  GROUP BY 1
), ver AS (
  SELECT DISTINCT b.progressheader_id AS id FROM "FieldOperation".trx_blockactivity b
  WHERE b.is_deleted = false AND b.progressheader_id IN (SELECT id FROM pm)
)
SELECT pm.budiv, pm.act, pm.item, COALESCE(pm.block_id, 0), sum(pm.amt)::float8, count(DISTINCT pm.id), count(DISTINCT pm.block_id),
       COALESCE(sum(hd.ha), 0)::float8, count(DISTINCT pm.id) FILTER (WHERE ver.id IS NULL)
FROM pm LEFT JOIN hd ON hd.id = pm.id LEFT JOIN ver ON ver.id = pm.id
GROUP BY 1, 2, 3, 4`

// bahanPlanSQL: $2 first day, $3 day after the last, $4 BU id (per block; the afdeling comes from the master).
const bahanPlanSQL = `SELECT d.block_id, d.activitycode_id, m.item_code, sum(COALESCE(m.qty, 0))::float8
FROM "FieldOperation".trx_rkh_header h
JOIN "FieldOperation".trx_rkh_detail d ON d.rkh_header_id = h.id AND d.is_deleted = false
JOIN "FieldOperation".trx_rkh_detail_material m ON m.rkhdetail_id = d.id AND m.is_deleted = false
WHERE h.is_deleted = false AND h.businessunit_id = $1::bigint AND h.date >= $2::date AND h.date < $3::date AND m.item_code IS NOT NULL
GROUP BY 1, 2, 3`

type bahanKey struct {
	budiv, act, block int64
	item              string
}

type bahanAcc struct {
	real, ren       *float64
	nProgress, nBlk int64
	ha              float64
	belum           int64
}

func (r Bahan) Run(ctx context.Context, tx pgx.Tx, u *route.Unit, p Params) (*Result, error) {
	divs, from, to := p.DivisionIDs(u), p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02")
	acc := map[bahanKey]*bahanAcc{}
	get := func(k bahanKey) *bahanAcc {
		a, ok := acc[k]
		if !ok {
			a = &bahanAcc{}
			acc[k] = a
		}
		return a
	}
	rows, err := tx.Query(ctx, bahanRealSQL, divs, from, to)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var budiv, block int64
		var act *int64
		var item string
		var qty, ha float64
		var n, blk, belum int64
		if err := rows.Scan(&budiv, &act, &item, &block, &qty, &n, &blk, &ha, &belum); err != nil {
			return nil, err
		}
		k := bahanKey{budiv: budiv, block: block, item: item}
		if act != nil {
			k.act = *act
		}
		a := get(k)
		v := qty
		a.real, a.nProgress, a.nBlk, a.ha, a.belum = &v, n, blk, ha, belum
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	only := map[int64]bool{}
	for _, d := range divs {
		only[d] = true
	}
	rows, err = tx.Query(ctx, bahanPlanSQL, u.ID, from, to)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var block, act *int64
		var item string
		var qty float64
		if err := rows.Scan(&block, &act, &item, &qty); err != nil {
			return nil, err
		}
		var budiv int64
		if block != nil {
			budiv = u.Blocks[*block].DivisionID
		}
		if budiv != 0 && !only[budiv] || budiv == 0 && (p.Division != 0 || len(p.Only) > 0) {
			continue // another afdeling (the plan is read per BU), or no afdeling under an afdeling filter
		}
		k := bahanKey{budiv: budiv, item: item}
		if block != nil {
			k.block = *block
		}
		if act != nil {
			k.act = *act
		}
		a := get(k)
		v := qty
		if a.ren != nil {
			v += *a.ren
		}
		a.ren = &v
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	acts := map[int64]bool{}
	for k := range acc {
		if k.act != 0 {
			acts[k.act] = true
		}
	}
	names := map[int64]rkhName{}
	if len(acts) > 0 {
		ids := make([]int64, 0, len(acts))
		for id := range acts {
			ids = append(ids, id)
		}
		rows, err = tx.Query(ctx, rkhNamesSQL, divs, ids, []int64{})
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var kind, code, name string
			var id int64
			if err := rows.Scan(&kind, &id, &code, &name); err != nil {
				return nil, err
			}
			if kind == "a" {
				names[id] = rkhName{code, name}
			}
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return bahanResult(u, acc, names), nil
}

var bahanCols = []Column{
	{ID: "bahan", Label: "Bahan", Type: "text"},
	{ID: "kegiatan", Label: "Kegiatan", Type: "text"},
	{ID: "afdeling", Label: "Afdeling", Type: "text"},
	{ID: "blok", Label: "Blok", Type: "text"},
	{ID: "n_progress", Label: "Progress", Type: "int", Sum: true},
	{ID: "n_blok", Label: "Blok", Type: "int", Sum: true},
	{ID: "ha", Label: "Luas", Type: "num", Unit: "ha", Decimals: 2, Sum: true},
	{ID: "qty_rencana", Label: "Rencana", Type: "num", Decimals: 2, Sum: true},
	{ID: "qty_realisasi", Label: "Pemakaian", Type: "num", Decimals: 2, Sum: true},
	{ID: "realisasi_pct", Label: "Realisasi", Type: "num", Unit: "%", Decimals: 1, Num: "qty_realisasi", Den: "qty_rencana", Scale: 100},
	{ID: "qty_per_ha", Label: "Per Ha", Type: "num", Decimals: 3, Num: "qty_realisasi", Den: "ha", Scale: 1},
	{ID: "belum_verifikasi", Label: "Progress Belum Verifikasi", Type: "int", Sum: true},
	{ID: "tanda", Label: "Tanda", Type: "text"},
}

// bahanResult labels and flags the merged rows; groups per item (separate from SQL for tests).
func bahanResult(u *route.Unit, acc map[bahanKey]*bahanAcc, names map[int64]rkhName) *Result {
	out := make([]Row, 0, len(acc))
	flags := map[string]int{}
	noAfd := 0
	for k, a := range acc {
		afdKey, afd := "", "–"
		if k.budiv != 0 {
			afdKey = strconv.FormatInt(k.budiv, 10)
			afd = "#" + afdKey
			if d, ok := u.Division(k.budiv); ok && d.Code != "" {
				afd = d.Code
			}
		} else {
			noAfd++
		}
		actKey, keg := "", "–"
		if k.act != 0 {
			actKey = strconv.FormatInt(k.act, 10)
			keg = "#" + actKey
			if nm, ok := names[k.act]; ok && strings.TrimSpace(nm.code+nm.name) != "" {
				keg = strings.TrimSpace(nm.code + " " + nm.name)
			}
		}
		blokKey, blok := strconv.FormatInt(k.block, 10), "TANPA BLOK"
		if k.block != 0 {
			blok = "#" + blokKey
			if b, ok := u.Blocks[k.block]; ok && b.Code != "" {
				blok = b.Code
			}
		}
		label := k.item
		if m, ok := u.Materials[k.item]; ok && m.Name != "" {
			label = m.Name
			if m.UOM != "" {
				label += " (" + strings.ToLower(m.UOM) + ")"
			}
		}
		var real, ren float64
		if a.real != nil {
			real = *a.real
		}
		if a.ren != nil {
			ren = *a.ren
		}
		row := Row{"bahan": label, "bahan_id": k.item, "kegiatan": keg, "kegiatan_id": actKey, "afdeling": afd, "afdeling_id": afdKey, "blok": blok, "blok_id": blokKey,
			"n_progress": a.nProgress, "n_blok": a.nBlk, "ha": Round(a.ha, 6), "qty_rencana": Round(ren, 6), "qty_realisasi": Round(real, 6),
			"realisasi_pct": pct(real, ren), "qty_per_ha": ratio(real, a.ha), "belum_verifikasi": a.belum}
		var tanda []string
		switch {
		case a.ren != nil && a.real == nil:
			tanda = append(tanda, "TIDAK TEREALISASI")
		case a.real != nil && a.ren == nil:
			tanda = append(tanda, "TANPA RENCANA")
		}
		if a.belum > 0 {
			tanda = append(tanda, "BELUM VERIFIKASI")
		}
		for _, t := range tanda {
			flags[t]++
		}
		row["tanda"] = strings.Join(tanda, ", ")
		out = append(out, row)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		for _, k := range []string{"bahan", "kegiatan", "afdeling", "blok"} {
			if a[k] != b[k] {
				return a[k].(string) < b[k].(string)
			}
		}
		return false
	})
	_, groups := Totals(bahanCols, out, "bahan_id", "bahan")
	for i := range groups {
		t := groups[i].Total
		t["realisasi_pct"] = pct(asFloat(t["qty_realisasi"]), asFloat(t["qty_rencana"]))
		t["qty_per_ha"] = ratio(asFloat(t["qty_realisasi"]), asFloat(t["ha"]))
	}
	notes := []string{"Pemakaian dari progress kerja (juga yang belum diverifikasi), rencana dari bahan RKH semua kegiatan. Jumlah dalam satuan bahannya; total hanya per bahan (Ringkasan per bahan).",
		"Rencana bahan sering dicatat di kegiatan lain dari tempat bahan dipakai, sehingga per kegiatan bisa tampak tidak terealisasi; bandingkan juga total per bahan."}
	var fl []string
	for _, k := range []string{"TIDAK TEREALISASI", "TANPA RENCANA", "BELUM VERIFIKASI"} {
		if flags[k] > 0 {
			fl = append(fl, fmt.Sprintf("%s %s", thousands(int64(flags[k])), k))
		}
	}
	if len(fl) > 0 {
		notes = append(notes, "Bertanda: "+strings.Join(fl, ", ")+".")
	}
	if noAfd > 0 {
		notes = append(notes, fmt.Sprintf("%d baris rencana dengan blok tanpa afdeling di master.", noAfd))
	}
	if u.MaterialsErr != "" {
		notes = append(notes, "Nama bahan belum bisa dibaca (ditampilkan kodenya): "+u.MaterialsErr)
	}
	return &Result{Columns: bahanCols, Rows: out, Groups: groups, Total: Row{}, Notes: notes,
		Drill: []string{"bahan", "kegiatan", "afdeling", "blok"}, GroupLabel: "Bahan"}
}
