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

// pusinganLookback: how far before the period the previous harvest of a block is looked for, so the first harvest
// in the period still has an interval (definition agreed with DOPIMS, 10 Dec 2026).
const pusinganLookback = 90

// Pusingan: Pusingan Panen. One row per (block, harvest date) in the period; interval = days since the block's
// previous harvest date. An interval above the threshold is MERAH (owner: 10 days; DOD_GATE_PUSINGAN_DAYS, per BU
// DOD_GATE_PUSINGAN_DAYS_BU).
type Pusingan struct {
	Days   int
	DaysBU map[string]int // BU code (upper case) → days
}

func (Pusingan) ID() string     { return "pusingan-panen" }
func (Pusingan) Name() string   { return "Pusingan Panen" }
func (Pusingan) Module() string { return "Panen" }
func (Pusingan) Description() string {
	return "Selang hari antar panen per blok; MERAH bila melewati ambang pusingan."
}
func (Pusingan) MaxDays() int { return 92 }

func (Pusingan) Needs() []Need {
	return []Need{
		{"FieldOperation", "trx_harvest", []string{"transdate", "businessunitdivision_id", "block_id", "is_deleted"}},
	}
}

// Threshold for a BU: its own value when set, else the default (10 when unset).
func (r Pusingan) Threshold(u *route.Unit) int {
	if n, ok := r.DaysBU[strings.ToUpper(u.Code)]; ok {
		return n
	}
	if r.Days > 0 {
		return r.Days
	}
	return 10
}

// A block harvested by two afdeling on one day is one row, under the lowest afdeling id.
const pusinganSQL = `WITH d AS (
  SELECT h.block_id, h.transdate::date AS tgl, min(h.businessunitdivision_id) AS budiv
  FROM "FieldOperation".trx_harvest h
  WHERE h.is_deleted = false AND h.businessunitdivision_id = ANY($1::bigint[])
    AND h.transdate >= ($2::date - $4::int) AND h.transdate < $3::date
  GROUP BY 1, 2
), l AS (
  SELECT d.*, lag(d.tgl) OVER (PARTITION BY d.block_id ORDER BY d.tgl) AS prev FROM d
)
SELECT to_char(l.tgl, 'YYYY-MM-DD'), l.budiv, l.block_id, to_char(l.prev, 'YYYY-MM-DD'), (l.tgl - l.prev)::int
FROM l WHERE l.tgl >= $2::date`

var pusinganCols = []Column{
	{ID: "afdeling", Label: "Afdeling", Type: "text"},
	{ID: "blok", Label: "Blok", Type: "text"},
	{ID: "tgl", Label: "Tanggal Panen", Type: "date"},
	{ID: "tgl_sebelumnya", Label: "Panen Sebelumnya", Type: "date"},
	{ID: "interval_hari", Label: "Interval", Type: "int", Unit: "hari"},
	{ID: "tanda", Label: "Tanda", Type: "text"},
}

var pusinganSummary = []Column{
	{ID: "baris", Label: "Baris", Type: "int"},
	{ID: "blok_jumlah", Label: "Blok", Type: "int"},
	{ID: "interval_rata", Label: "Rata-rata Interval", Type: "num", Unit: "hari", Decimals: 1},
	{ID: "interval_maks", Label: "Interval Maks", Type: "int", Unit: "hari"},
	{ID: "merah", Label: "MERAH", Type: "int"},
}

type pusinganRow struct {
	tgl      string
	budiv    int64
	block    int64
	prev     *string
	interval *int32
}

func (r Pusingan) Run(ctx context.Context, tx pgx.Tx, u *route.Unit, p Params) (*Result, error) {
	rows, err := tx.Query(ctx, pusinganSQL, p.DivisionIDs(u), p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02"), pusinganLookback)
	if err != nil {
		return nil, err
	}
	var raw []pusinganRow
	for rows.Next() {
		var x pusinganRow
		if err := rows.Scan(&x.tgl, &x.budiv, &x.block, &x.prev, &x.interval); err != nil {
			return nil, err
		}
		raw = append(raw, x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return pusinganResult(u, raw, r.Threshold(u)), nil
}

// pusinganResult labels, flags, orders and summarizes the rows (separate from SQL for tests).
func pusinganResult(u *route.Unit, raw []pusinganRow, limit int) *Result {
	out := make([]Row, 0, len(raw))
	none := 0
	for _, x := range raw {
		d, ok := u.Division(x.budiv)
		afd, afdKey := d.Code, strconv.FormatInt(x.budiv, 10)
		if !ok || afd == "" {
			afd = "#" + afdKey
		}
		blok := "#" + strconv.FormatInt(x.block, 10)
		if b, ok := u.Blocks[x.block]; ok && b.Code != "" {
			blok = b.Code
		}
		row := Row{"afdeling": afd, "afdeling_id": afdKey, "blok": blok, "blok_id": x.block, "tgl": x.tgl,
			"tgl_sebelumnya": nil, "interval_hari": nil, "tanda": ""}
		if x.interval == nil {
			none++
			row["tanda_note"] = fmt.Sprintf("Tidak ada panen dalam %d hari sebelum periode", pusinganLookback)
		} else {
			row["tgl_sebelumnya"] = *x.prev
			row["interval_hari"] = int64(*x.interval)
			if int(*x.interval) > limit {
				row["tanda"] = "MERAH"
				row["tanda_note"] = fmt.Sprintf("Interval lebih dari %d hari", limit)
			}
		}
		out = append(out, row)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a["afdeling"] != b["afdeling"] {
			return a["afdeling"].(string) < b["afdeling"].(string)
		}
		if a["blok"] != b["blok"] {
			return a["blok"].(string) < b["blok"].(string)
		}
		return a["tgl"].(string) < b["tgl"].(string)
	})

	summarize := func(key string) (Row, int) {
		blocks := map[int64]bool{}
		var n, merah, withInt, max, sum int64
		for _, r := range out {
			if key != "" && r["afdeling_id"] != key {
				continue
			}
			n++
			blocks[r["blok_id"].(int64)] = true
			if r["tanda"] == "MERAH" {
				merah++
			}
			if v, ok := r["interval_hari"].(int64); ok {
				withInt++
				sum += v
				if v > max {
					max = v
				}
			}
		}
		t := Row{"baris": n, "blok_jumlah": int64(len(blocks)), "interval_rata": nil, "interval_maks": nil, "merah": merah}
		if withInt > 0 {
			t["interval_rata"] = Round(float64(sum)/float64(withInt), 6)
			t["interval_maks"] = max
		}
		return t, int(n)
	}
	total, _ := summarize("")
	total["ambang_hari"] = int64(limit)
	var groups []Group
	seen := map[string]bool{}
	for _, r := range out {
		k := r["afdeling_id"].(string)
		if seen[k] {
			continue
		}
		seen[k] = true
		t, n := summarize(k)
		groups = append(groups, Group{Key: k, Label: r["afdeling"].(string), Total: t, Rows: n})
	}
	sort.SliceStable(groups, func(a, b int) bool { return groups[a].Label < groups[b].Label })

	notes := []string{fmt.Sprintf("Ambang pusingan %s: MERAH bila interval lebih dari %d hari.", u.Code, limit)}
	if none > 0 {
		notes = append(notes, fmt.Sprintf("%d baris tanpa panen sebelumnya dalam %d hari sebelum periode: interval kosong, tidak ikut rata-rata.", none, pusinganLookback))
	}
	return &Result{Columns: pusinganCols, Summary: pusinganSummary, Rows: out, Groups: groups, Total: total, Notes: notes}
}
