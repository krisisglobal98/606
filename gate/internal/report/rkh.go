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

// RKH: RKH vs Realisasi, one row per day × block × activity. Definition from DOPIMS (11 Dec 2026):
//   - rencana: trx_rkh_detail of trx_rkh_header (both is_deleted = false, header businessunit_id = BU, header date
//     in the period) per (date, block, activity): RKH count, Σcoverage_ha, Σplan_qty, Σ(khl_l + khl_p + kht_l + kht_p);
//   - realisasi: trx_blockactivity of the same day (is_deleted = false, afdeling of the BU): Σhectare, Σqty, distinct
//     employees; plan and work of the same day are joined by (day, block, activity), not by gang;
//   - afdeling and block from the master block for both sides; activity and module names from trx_blockactivity
//     (there is no activity master), also other days for planned-only activities;
//   - qty units differ per activity: qty is never added across activities (totals: ha and HK only).
//
// Flags: TIDAK TEREALISASI, TANPA RKH, REALISASI < n% HA (n = MinPct), KEGIATAN TANPA NAMA.
type RKH struct {
	MinPct int
}

func (RKH) ID() string     { return "rkh-realisasi" }
func (RKH) Name() string   { return "RKH vs Realisasi" }
func (RKH) Module() string { return "Perawatan" }
func (RKH) Description() string {
	return "Rencana Kerja Harian dibanding realisasi pekerjaan (BKM) per tanggal, blok dan kegiatan: luas, volume dan HK; kegiatan tanpa RKH dan RKH yang tidak dikerjakan ditandai."
}
func (RKH) MaxDays() int { return 31 }

func (RKH) Needs() []Need {
	return []Need{
		{"FieldOperation", "trx_rkh_header", []string{"id", "businessunit_id", "date", "is_deleted"}},
		{"FieldOperation", "trx_rkh_detail", []string{"rkh_header_id", "block_id", "activitycode_id", "module_id", "coverage_ha", "plan_qty", "khl_l", "khl_p", "kht_l", "kht_p", "is_deleted"}},
		{"FieldOperation", "trx_blockactivity", []string{"transdate", "businessunitdivision_id", "block_id", "activitycode_id", "activitycode_code", "activitycode_name", "modul_id", "modul_name", "hectare", "qty", "employee_workinfo_id", "is_deleted"}},
	}
}

// rkhSQL: $1 afdeling ids, $2 first day, $3 day after the last, $4 BU id.
const rkhSQL = `WITH r AS (
  SELECT h.date AS tgl, d.block_id, d.activitycode_id AS act, max(d.module_id) AS modul, count(DISTINCT h.id) AS n_rkh,
         sum(COALESCE(d.coverage_ha, 0)) AS ha, sum(COALESCE(d.plan_qty, 0)) AS qty,
         sum(COALESCE(d.khl_l, 0) + COALESCE(d.khl_p, 0) + COALESCE(d.kht_l, 0) + COALESCE(d.kht_p, 0)) AS hk
  FROM "FieldOperation".trx_rkh_header h
  JOIN "FieldOperation".trx_rkh_detail d ON d.rkh_header_id = h.id AND d.is_deleted = false
  WHERE h.is_deleted = false AND h.businessunit_id = $4::bigint AND h.date >= $2::date AND h.date < $3::date
  GROUP BY 1, 2, 3
), b AS (
  SELECT b.transdate AS tgl, b.block_id, b.activitycode_id AS act, max(b.modul_id) AS modul,
         sum(COALESCE(b.hectare, 0)) AS ha, sum(COALESCE(b.qty, 0)) AS qty, count(DISTINCT b.employee_workinfo_id) AS hk
  FROM "FieldOperation".trx_blockactivity b
  WHERE b.is_deleted = false AND b.businessunitdivision_id = ANY($1::bigint[]) AND b.transdate >= $2::date AND b.transdate < $3::date
  GROUP BY 1, 2, 3
)
SELECT to_char(COALESCE(r.tgl, b.tgl), 'YYYY-MM-DD'), COALESCE(r.block_id, b.block_id), COALESCE(r.act, b.act), COALESCE(b.modul, r.modul),
       r.n_rkh, r.ha::float8, r.qty::float8, r.hk::bigint, b.ha::float8, b.qty::float8, b.hk
FROM r FULL JOIN b ON b.tgl = r.tgl AND b.block_id = r.block_id AND b.act = r.act`

// rkhNamesSQL: code and name of activities and modules, from any day of the afdeling's block activities.
const rkhNamesSQL = `SELECT 'a', x.activitycode_id, COALESCE(x.activitycode_code, ''), COALESCE(x.activitycode_name, '') FROM (
  SELECT DISTINCT ON (b.activitycode_id) b.activitycode_id, b.activitycode_code, b.activitycode_name
  FROM "FieldOperation".trx_blockactivity b
  WHERE b.is_deleted = false AND b.businessunitdivision_id = ANY($1::bigint[]) AND b.activitycode_id = ANY($2::bigint[])
  ORDER BY b.activitycode_id, b.transdate DESC) x
UNION ALL
SELECT 'm', y.modul_id, '', COALESCE(y.modul_name, '') FROM (
  SELECT DISTINCT ON (b.modul_id) b.modul_id, b.modul_name
  FROM "FieldOperation".trx_blockactivity b
  WHERE b.is_deleted = false AND b.businessunitdivision_id = ANY($1::bigint[]) AND b.modul_id = ANY($3::bigint[])
  ORDER BY b.modul_id, b.transdate DESC) y`

type rkhRow struct {
	tgl               string
	block, act, modul *int64
	nRKH              *int64
	haR, qtyR         *float64
	hkR               *int64
	haB, qtyB         *float64
	hkB               *int64
}

type rkhName struct{ code, name string }

func (r RKH) Run(ctx context.Context, tx pgx.Tx, u *route.Unit, p Params) (*Result, error) {
	divs := p.DivisionIDs(u)
	rows, err := tx.Query(ctx, rkhSQL, divs, p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02"), u.ID)
	if err != nil {
		return nil, err
	}
	var raw []rkhRow
	acts, mods := map[int64]bool{}, map[int64]bool{}
	for rows.Next() {
		var x rkhRow
		if err := rows.Scan(&x.tgl, &x.block, &x.act, &x.modul, &x.nRKH, &x.haR, &x.qtyR, &x.hkR, &x.haB, &x.qtyB, &x.hkB); err != nil {
			return nil, err
		}
		raw = append(raw, x)
		if x.act != nil {
			acts[*x.act] = true
		}
		if x.modul != nil {
			mods[*x.modul] = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	keys := func(m map[int64]bool) []int64 {
		out := make([]int64, 0, len(m))
		for k := range m {
			out = append(out, k)
		}
		return out
	}
	actNames, modNames := map[int64]rkhName{}, map[int64]string{}
	if len(raw) > 0 {
		rows, err = tx.Query(ctx, rkhNamesSQL, divs, keys(acts), keys(mods))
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
				actNames[id] = rkhName{code, name}
			} else {
				modNames[id] = name
			}
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	// The plan side is read per BU: with an afdeling filter keep the rows whose block lies in it.
	var only map[int64]bool
	if p.Division != 0 || len(p.Only) > 0 {
		only = map[int64]bool{}
		for _, d := range divs {
			only[d] = true
		}
	}
	lim := float64(r.MinPct)
	if lim <= 0 {
		lim = 80
	}
	return rkhResult(u, raw, actNames, modNames, only, lim), nil
}

var rkhCols = []Column{
	{ID: "modul", Label: "Modul", Type: "text"},
	{ID: "afdeling", Label: "Afdeling", Type: "text"},
	{ID: "tgl", Label: "Tanggal", Type: "date"},
	{ID: "blok", Label: "Blok", Type: "text"},
	{ID: "kegiatan", Label: "Kegiatan", Type: "text"},
	{ID: "n_rkh", Label: "RKH", Type: "int", Sum: true},
	{ID: "ha_rencana", Label: "Ha Rencana", Type: "num", Unit: "ha", Decimals: 2, Sum: true},
	{ID: "ha_realisasi", Label: "Ha Realisasi", Type: "num", Unit: "ha", Decimals: 2, Sum: true},
	{ID: "ha_pct", Label: "Realisasi Ha", Type: "num", Unit: "%", Decimals: 1, Num: "ha_realisasi", Den: "ha_rencana", Scale: 100},
	{ID: "qty_rencana", Label: "Volume Rencana", Type: "num", Decimals: 2},
	{ID: "qty_realisasi", Label: "Volume Realisasi", Type: "num", Decimals: 2},
	{ID: "qty_pct", Label: "Realisasi Volume", Type: "num", Unit: "%", Decimals: 1},
	{ID: "hk_rencana", Label: "HK Rencana", Type: "int", Sum: true},
	{ID: "hk_realisasi", Label: "HK Realisasi", Type: "int", Sum: true},
	{ID: "hk_pct", Label: "Realisasi HK", Type: "num", Unit: "%", Decimals: 1, Num: "hk_realisasi", Den: "hk_rencana", Scale: 100},
	{ID: "tanda", Label: "Tanda", Type: "text"},
}

// rkhResult labels, compares and flags the rows (separate from SQL for tests). only: afdeling filter of the plan side.
func rkhResult(u *route.Unit, raw []rkhRow, acts map[int64]rkhName, mods map[int64]string, only map[int64]bool, lim float64) *Result {
	out := make([]Row, 0, len(raw))
	flags := map[string]int{}
	lowLabel := fmt.Sprintf("REALISASI < %s%% HA", strconv.FormatFloat(lim, 'f', -1, 64))
	idStr := func(v *int64) string {
		if v == nil {
			return ""
		}
		return strconv.FormatInt(*v, 10)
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
	share := func(a, b float64) any {
		if b <= 0 {
			return nil
		}
		return Round(a/b*100, 6)
	}
	for _, x := range raw {
		blok, afd, afdKey := "–", "–", ""
		if x.block != nil {
			blok = "#" + idStr(x.block)
			if b, ok := u.Blocks[*x.block]; ok {
				if b.Code != "" {
					blok = b.Code
				}
				if b.DivisionID != 0 {
					afdKey = strconv.FormatInt(b.DivisionID, 10)
					afd = "#" + afdKey
					if d, ok := u.Division(b.DivisionID); ok && d.Code != "" {
						afd = d.Code
					}
				}
			}
		}
		planned, worked := x.nRKH != nil, x.haB != nil
		if only != nil && !worked {
			if d, _ := strconv.ParseInt(afdKey, 10, 64); !only[d] {
				continue
			}
		}
		var tanda []string
		keg := "#" + idStr(x.act)
		if x.act != nil {
			if a, ok := acts[*x.act]; ok && (a.code != "" || a.name != "") {
				keg = strings.TrimSpace(a.code + " " + a.name)
			} else {
				tanda = append(tanda, "KEGIATAN TANPA NAMA")
			}
		}
		modul := "–"
		if x.modul != nil {
			modul = "#" + idStr(x.modul)
			if m := mods[*x.modul]; m != "" {
				modul = m
			}
		}
		haR, haB := f(x.haR), f(x.haB)
		row := Row{"modul": modul, "modul_id": idStr(x.modul), "afdeling": afd, "afdeling_id": afdKey, "tgl": x.tgl, "blok": blok, "blok_id": idStr(x.block),
			"kegiatan": keg, "activitycode_id": idStr(x.act), "n_rkh": n(x.nRKH),
			"ha_rencana": Round(haR, 6), "ha_realisasi": Round(haB, 6), "ha_pct": share(haB, haR),
			"qty_rencana": Round(f(x.qtyR), 6), "qty_realisasi": Round(f(x.qtyB), 6), "qty_pct": share(f(x.qtyB), f(x.qtyR)),
			"hk_rencana": n(x.hkR), "hk_realisasi": n(x.hkB), "hk_pct": share(float64(n(x.hkB)), float64(n(x.hkR)))}
		switch {
		case planned && !worked:
			tanda = append([]string{"TIDAK TEREALISASI"}, tanda...)
		case worked && !planned:
			tanda = append([]string{"TANPA RKH"}, tanda...)
		case haR > 0 && haB/haR*100 < lim:
			tanda = append([]string{lowLabel}, tanda...)
		}
		for _, t := range tanda {
			flags[t]++
		}
		row["tanda"] = strings.Join(tanda, ", ")
		out = append(out, row)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		for _, k := range []string{"modul", "afdeling", "tgl", "blok", "kegiatan"} {
			if a[k] != b[k] {
				return a[k].(string) < b[k].(string)
			}
		}
		return false
	})
	total, groups := Totals(rkhCols, out, "afdeling_id", "afdeling")
	ratios := func(t Row) {
		t["ha_pct"] = share(asFloat(t["ha_realisasi"]), asFloat(t["ha_rencana"]))
		t["hk_pct"] = share(asFloat(t["hk_realisasi"]), asFloat(t["hk_rencana"]))
	}
	ratios(total)
	for i := range groups {
		ratios(groups[i].Total)
	}
	notes := []string{"Rencana dan realisasi dipasangkan per tanggal, blok dan kegiatan. Volume punya satuan berbeda per kegiatan, jadi tidak dijumlahkan di subtotal; HK realisasi = pekerja berbeda per baris (pekerja di dua blok terhitung dua kali)."}
	var fl []string
	for _, k := range []string{"TIDAK TEREALISASI", "TANPA RKH", lowLabel, "KEGIATAN TANPA NAMA"} {
		if flags[k] > 0 {
			fl = append(fl, fmt.Sprintf("%s %s", thousands(int64(flags[k])), k))
		}
	}
	if len(fl) > 0 {
		notes = append(notes, "Bertanda: "+strings.Join(fl, ", ")+".")
	}
	return &Result{Columns: rkhCols, Rows: out, Groups: groups, Total: total, Notes: notes, Drill: []string{"modul", "afdeling", "tgl", "blok"}}
}
