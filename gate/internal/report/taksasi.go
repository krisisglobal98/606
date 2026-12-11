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

// Taksasi: Taksasi vs Realisasi, one row per taksasi (trx_taksasi_header). Definition from DOPIMS (11 Dec 2026):
//   - a taksasi is made in the afternoon for the next working day: realisasi = harvest of the same block on the
//     first harvest day after the taksasi day, at most 3 days later (so harvest is read up to the last day + 3);
//   - janjang taksasi = header akp_percentage ÷ 100 × productive palms of the block (ms_block.productive_stand);
//     kg = janjang × BJR, latest month ≤ the harvest month (taksasi day + 1 when not harvested), owner's rule;
//   - akurasi = janjang realisasi ÷ janjang taksasi × 100; totals from the sums.
//
// DOPIMS' own GetTaksasiKgBusinessunitDivisionHandler is not followed (BJR joined per BU, no date filter).
// Flags: TIDAK DIPANEN, TAKSASI NOL (harvested without an estimate), AKURASI < Min% and > Max%.
type Taksasi struct {
	MinPct, MaxPct int
}

func (Taksasi) ID() string     { return "taksasi-realisasi" }
func (Taksasi) Name() string   { return "Taksasi vs Realisasi" }
func (Taksasi) Module() string { return "Panen" }
func (Taksasi) Description() string {
	return "Per taksasi blok: AKP, janjang dan kg taksasi untuk hari panen berikutnya dibanding realisasi panen blok itu; akurasi taksasi."
}
func (Taksasi) MaxDays() int { return 92 }

// taksasiWindow: days after the taksasi in which the harvest still counts as its realisasi.
const taksasiWindow = 3

func (Taksasi) Needs() []Need {
	return []Need{
		{"FieldOperation", "trx_taksasi_header", []string{"id", "transdate", "businessunitdivision_id", "block_id", "akp_percentage", "is_deleted"}},
		{"FieldOperation", "trx_harvest", []string{"transdate", "businessunitdivision_id", "block_id", "tbs_total", "is_deleted"}},
		{"FieldOperation", "trx_bjr_monthly", []string{"businessunit_id", "block_id", "period", "kg_bjr", "is_deleted"}},
	}
}

// taksasiSQL: $1 afdeling ids, $2 first day, $3 day after the last, $4 BU id, $5 window days.
const taksasiSQL = `WITH t AS (
  SELECT t.id, t.transdate::date AS tgl, t.businessunitdivision_id AS budiv, t.block_id, t.akp_percentage AS akp
  FROM "FieldOperation".trx_taksasi_header t
  WHERE t.is_deleted = false AND t.businessunitdivision_id = ANY($1::bigint[]) AND t.transdate >= $2::date AND t.transdate < $3::date
), h AS (
  SELECT h.transdate::date AS tgl, h.block_id, sum(COALESCE(h.tbs_total, 0)) AS jjg
  FROM "FieldOperation".trx_harvest h
  WHERE h.is_deleted = false AND h.businessunitdivision_id = ANY($1::bigint[])
    AND h.transdate >= $2::date AND h.transdate < $3::date + $5::int
  GROUP BY 1, 2
)
SELECT t.id, to_char(t.tgl, 'YYYY-MM-DD'), t.budiv, t.block_id, t.akp::float8,
       to_char(r.tgl, 'YYYY-MM-DD'), r.jjg::bigint, bj.kg_bjr::float8, bj.period
FROM t
LEFT JOIN LATERAL (
  SELECT h.tgl, h.jjg FROM h WHERE h.block_id = t.block_id AND h.tgl > t.tgl AND h.tgl <= t.tgl + $5::int ORDER BY h.tgl LIMIT 1
) r ON true
LEFT JOIN LATERAL (
  SELECT m.kg_bjr, m.period FROM "FieldOperation".trx_bjr_monthly m
  WHERE m.is_deleted = false AND m.businessunit_id = $4::bigint AND m.block_id = t.block_id
    AND m.period <= (extract(year FROM COALESCE(r.tgl, t.tgl + 1))::int * 100 + extract(month FROM COALESCE(r.tgl, t.tgl + 1))::int)
  ORDER BY m.period DESC LIMIT 1
) bj ON true`

type taksasiRow struct {
	id       int64
	tgl      string
	budiv    int64
	block    int64
	akp      *float64
	tglPanen *string
	jjgPanen *int64
	kgBJR    *float64
	period   *int32
}

func (r Taksasi) Run(ctx context.Context, tx pgx.Tx, u *route.Unit, p Params) (*Result, error) {
	rows, err := tx.Query(ctx, taksasiSQL, p.DivisionIDs(u), p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02"), u.ID, taksasiWindow)
	if err != nil {
		return nil, err
	}
	var raw []taksasiRow
	for rows.Next() {
		var x taksasiRow
		if err := rows.Scan(&x.id, &x.tgl, &x.budiv, &x.block, &x.akp, &x.tglPanen, &x.jjgPanen, &x.kgBJR, &x.period); err != nil {
			return nil, err
		}
		raw = append(raw, x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return taksasiResult(u, raw, r.limits()), nil
}

func (r Taksasi) limits() [2]float64 {
	lo, hi := float64(r.MinPct), float64(r.MaxPct)
	if lo <= 0 {
		lo = 80
	}
	if hi <= 0 {
		hi = 120
	}
	return [2]float64{lo, hi}
}

var taksasiCols = []Column{
	{ID: "tgl_taksasi", Label: "Tanggal Taksasi", Type: "date"},
	{ID: "afdeling", Label: "Afdeling", Type: "text"},
	{ID: "blok", Label: "Blok", Type: "text"},
	{ID: "taksasi_id", Label: "Taksasi (id)", Type: "text"},
	{ID: "akp_pct", Label: "AKP Taksasi", Type: "num", Unit: "%", Decimals: 2, Num: "jjg_taksasi", Den: "_pokok", Scale: 100},
	{ID: "pokok_produktif", Label: "Pokok Produktif", Type: "int"},
	{ID: "jjg_taksasi", Label: "Janjang Taksasi", Type: "num", Unit: "jjg", Decimals: 0, Sum: true},
	{ID: "bjr", Label: "BJR", Type: "num", Unit: "kg/jjg", Decimals: 2, Num: "kg_taksasi", Den: "_jjg_bjr", Scale: 1},
	{ID: "kg_taksasi", Label: "Kg Taksasi", Type: "num", Unit: "kg", Decimals: 0, Sum: true},
	{ID: "tgl_panen", Label: "Tanggal Panen", Type: "date"},
	{ID: "jjg_realisasi", Label: "Janjang Realisasi", Type: "int", Unit: "jjg", Sum: true},
	{ID: "kg_realisasi", Label: "Kg Realisasi", Type: "num", Unit: "kg", Decimals: 0, Sum: true},
	{ID: "akurasi_pct", Label: "Akurasi", Type: "num", Unit: "%", Decimals: 1, Num: "jjg_realisasi", Den: "jjg_taksasi", Scale: 100},
	{ID: "tanda", Label: "Tanda", Type: "text"},
}

// taksasiResult computes janjang/kg taksasi, accuracy and flags, and sums (separate from SQL for tests).
func taksasiResult(u *route.Unit, raw []taksasiRow, lim [2]float64) *Result {
	out := make([]Row, 0, len(raw))
	flags := map[string]int{}
	loLabel := fmt.Sprintf("AKURASI < %s%%", strconv.FormatFloat(lim[0], 'f', -1, 64))
	hiLabel := fmt.Sprintf("AKURASI > %s%%", strconv.FormatFloat(lim[1], 'f', -1, 64))
	noBlock := 0
	for _, x := range raw {
		d, ok := u.Division(x.budiv)
		afdKey := strconv.FormatInt(x.budiv, 10)
		afd := d.Code
		if !ok || afd == "" {
			afd = "#" + afdKey
		}
		blok := "#" + strconv.FormatInt(x.block, 10)
		b, known := u.Blocks[x.block]
		if known && b.Code != "" {
			blok = b.Code
		}
		if !known {
			noBlock++
		}
		pokok := float64(b.ProductiveStand)
		akp := 0.0
		if x.akp != nil {
			akp = *x.akp
		}
		jt := akp / 100 * pokok
		row := Row{"tgl_taksasi": x.tgl, "afdeling": afd, "afdeling_id": afdKey, "blok": blok, "blok_id": strconv.FormatInt(x.block, 10),
			"taksasi_id": strconv.FormatInt(x.id, 10), "akp_pct": nilOr(x.akp), "pokok_produktif": b.ProductiveStand, "_pokok": pokok,
			"jjg_taksasi": Round(jt, 6), "bjr": nil, "kg_taksasi": nil, "_jjg_bjr": 0.0, "tgl_panen": nil, "jjg_realisasi": int64(0),
			"kg_realisasi": nil, "akurasi_pct": nil}
		var tanda []string
		var real int64
		if x.tglPanen != nil && x.jjgPanen != nil {
			real = *x.jjgPanen
			row["tgl_panen"] = *x.tglPanen
			row["jjg_realisasi"] = real
		} else {
			tanda = append(tanda, "TIDAK DIPANEN")
		}
		if x.kgBJR != nil {
			row["bjr"] = Round(*x.kgBJR, 6)
			row["kg_taksasi"] = Round(jt**x.kgBJR, 6)
			row["_jjg_bjr"] = Round(jt, 6)
			if x.tglPanen != nil {
				row["kg_realisasi"] = Round(float64(real)**x.kgBJR, 6)
			}
			ref := x.tgl
			if x.tglPanen != nil {
				ref = *x.tglPanen
			}
			if per := int(*x.period); strconv.Itoa(per) != ref[0:4]+ref[5:7] {
				row["bjr_note"] = fmt.Sprintf("BJR bulan %04d-%02d", per/100, per%100)
			}
		}
		if x.tglPanen != nil {
			if jt > 0 {
				acc := float64(real) / jt * 100
				row["akurasi_pct"] = Round(acc, 6)
				if acc < lim[0] {
					tanda = append(tanda, loLabel)
				} else if acc > lim[1] {
					tanda = append(tanda, hiLabel)
				}
			} else if real > 0 {
				tanda = append(tanda, "TAKSASI NOL")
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
		for _, k := range []string{"tgl_taksasi", "afdeling", "blok", "taksasi_id"} {
			if a[k] != b[k] {
				return a[k].(string) < b[k].(string)
			}
		}
		return false
	})
	total, groups := Totals(taksasiCols, out, "afdeling_id", "afdeling")
	ratios := func(t Row, key string) {
		var pokok, jt, kg, jb float64
		var real int64
		for _, r := range out {
			if key != "" && r["afdeling_id"] != key {
				continue
			}
			pokok += r["_pokok"].(float64)
			jt += r["jjg_taksasi"].(float64)
			jb += r["_jjg_bjr"].(float64)
			if v, ok := r["kg_taksasi"].(float64); ok {
				kg += v
			}
			real += r["jjg_realisasi"].(int64)
		}
		t["akp_pct"] = pct(jt, pokok)
		t["bjr"] = ratio(kg, jb)
		t["akurasi_pct"] = pct(float64(real), jt)
	}
	ratios(total, "")
	for i := range groups {
		ratios(groups[i].Total, groups[i].Key)
	}

	notes := []string{fmt.Sprintf("Taksasi untuk hari panen berikutnya: realisasi = panen blok yang sama pada hari panen pertama setelah tanggal taksasi (paling lambat %d hari). Janjang taksasi = AKP × pokok produktif; akurasi = janjang realisasi ÷ janjang taksasi.", taksasiWindow)}
	var fl []string
	for _, k := range []string{"TIDAK DIPANEN", "TAKSASI NOL", loLabel, hiLabel} {
		if flags[k] > 0 {
			fl = append(fl, fmt.Sprintf("%s %s", thousands(int64(flags[k])), k))
		}
	}
	if len(fl) > 0 {
		notes = append(notes, "Bertanda: "+strings.Join(fl, ", ")+".")
	}
	if noBlock > 0 {
		notes = append(notes, fmt.Sprintf("%d taksasi dengan blok yang tidak ada di master: pokok produktif 0.", noBlock))
	}
	return &Result{Columns: taksasiCols, Rows: out, Groups: groups, Total: total, Notes: notes, Drill: []string{"afdeling", "blok", "tgl_taksasi"}}
}
