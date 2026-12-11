package report

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"dod/gate/internal/route"
)

// BJR: BJR Bulanan, one row per block × period (YYYYMM) of the months the date range touches. Definition from
// DOPIMS (11 Dec 2026):
//   - rows: blocks of the BU with a BJR row in that period (trx_bjr_monthly, is_deleted = false) together with the
//     blocks harvested in that period (trx_harvest of the BU's afdeling); afdeling from the block master;
//   - BJR master columns: kg_bjr, jml_jjg, kg_brondolan, kg_total; period_lalu / bjr_lalu: the block's previous BJR
//     row (any earlier period); perubahan = (kg_bjr − bjr_lalu) ÷ bjr_lalu × 100;
//   - jjg_panen = Σ tbs_total, tiket = harvest tickets of the block in the period;
//   - bjr_timbang = Σ netto allocated ÷ Σ janjang of the weighed tickets, the netto of an SPB shared over its
//     details by janjang_qty (denominator: every detail of the SPB), as in Rekonsiliasi; selisih_timbang =
//     (bjr_timbang − kg_bjr) ÷ kg_bjr × 100.
//
// Flags: TANPA BJR (harvested, no BJR row), BJR TIDAK WAJAR (outside Min–Max kg/jjg), PERUBAHAN > n% (|perubahan|).
type BJR struct {
	Min, Max float64 // plausible kg per janjang
	UbahPct  int
}

func (BJR) ID() string     { return "bjr-bulanan" }
func (BJR) Name() string   { return "BJR Bulanan" }
func (BJR) Module() string { return "Panen" }
func (BJR) Description() string {
	return "BJR per blok per bulan dari master DOPIMS dibanding bulan sebelumnya dan dibanding BJR hasil timbang pabrik (netto SPB ÷ janjang); blok yang dipanen tanpa BJR."
}
func (BJR) MaxDays() int { return 366 }

func (BJR) Needs() []Need {
	return []Need{
		{"FieldOperation", "trx_bjr_monthly", []string{"businessunit_id", "block_id", "period", "kg_bjr", "jml_jjg", "kg_brondolan", "kg_total", "is_deleted"}},
		{"FieldOperation", "trx_harvest", []string{"id", "transdate", "businessunitdivision_id", "block_id", "tbs_total", "is_deleted"}},
		{"FieldOperation", "trx_spb_header", []string{"id", "netto", "is_deleted"}},
		{"FieldOperation", "trx_spb_detail", []string{"spbheader_id", "harvest_id", "janjang_qty", "is_deleted"}},
	}
}

// bjrSQL: $1 afdeling ids, $2 first day of the first month, $3 first day after the last month, $4 BU id,
// $5 first period, $6 last period.
const bjrSQL = `WITH bj AS (
  SELECT m.block_id, m.period, m.kg_bjr, m.jml_jjg, m.kg_brondolan, m.kg_total,
         lag(m.period) OVER w AS period_lalu, lag(m.kg_bjr) OVER w AS bjr_lalu
  FROM "FieldOperation".trx_bjr_monthly m
  WHERE m.is_deleted = false AND m.businessunit_id = $4::bigint AND m.period <= $6::int AND m.block_id IS NOT NULL
  WINDOW w AS (PARTITION BY m.block_id ORDER BY m.period)
), h AS (
  SELECT h.id, h.block_id, (extract(year FROM h.transdate)::int * 100 + extract(month FROM h.transdate)::int) AS period,
         COALESCE(h.tbs_total, 0) AS jjg
  FROM "FieldOperation".trx_harvest h
  WHERE h.is_deleted = false AND h.businessunitdivision_id = ANY($1::bigint[]) AND h.transdate >= $2::date AND h.transdate < $3::date
    AND h.block_id IS NOT NULL
), d AS (
  SELECT d.spbheader_id, d.harvest_id, COALESCE(d.janjang_qty, 0)::numeric AS jjg
  FROM "FieldOperation".trx_spb_detail d
  JOIN "FieldOperation".trx_spb_header s ON s.id = d.spbheader_id AND s.is_deleted = false
  WHERE d.is_deleted = false AND d.harvest_id IN (SELECT id FROM h)
), sp AS (
  SELECT s.id, s.netto, (SELECT COALESCE(sum(x.janjang_qty), 0) FROM "FieldOperation".trx_spb_detail x
                         WHERE x.spbheader_id = s.id AND x.is_deleted = false)::numeric AS jjg_tot
  FROM "FieldOperation".trx_spb_header s WHERE s.id IN (SELECT spbheader_id FROM d)
), a AS (
  SELECT d.harvest_id, sum(d.jjg) AS jjg_spb,
         bool_or(sp.netto IS NOT NULL AND sp.jjg_tot > 0) AS timbang,
         sum(CASE WHEN sp.netto IS NOT NULL AND sp.jjg_tot > 0 THEN d.jjg / sp.jjg_tot * sp.netto END) AS netto_al
  FROM d JOIN sp ON sp.id = d.spbheader_id
  GROUP BY 1
), hp AS (
  SELECT h.block_id, h.period, sum(h.jjg)::bigint AS jjg_panen, count(*) AS tiket,
         COALESCE(sum(a.netto_al) FILTER (WHERE a.timbang), 0)::float8 AS netto,
         COALESCE(sum(h.jjg) FILTER (WHERE a.timbang), 0)::float8 AS jjg_timbang
  FROM h LEFT JOIN a ON a.harvest_id = h.id
  GROUP BY 1, 2
)
SELECT COALESCE(bj.block_id, hp.block_id), COALESCE(bj.period, hp.period), bj.block_id IS NOT NULL,
       COALESCE(bj.kg_bjr, 0)::float8, COALESCE(bj.jml_jjg, 0)::float8, COALESCE(bj.kg_brondolan, 0)::float8, COALESCE(bj.kg_total, 0)::float8,
       bj.period_lalu, bj.bjr_lalu::float8,
       COALESCE(hp.jjg_panen, 0), COALESCE(hp.tiket, 0), COALESCE(hp.netto, 0), COALESCE(hp.jjg_timbang, 0)
FROM (SELECT * FROM bj WHERE period BETWEEN $5::int AND $6::int) bj
FULL JOIN hp ON hp.block_id = bj.block_id AND hp.period = bj.period`

type bjrRow struct {
	block, period          int64
	hasBJR                 bool
	kgBJR, jml, brd, total float64
	periodLalu             *int64
	bjrLalu                *float64
	jjgPanen, tiket        int64
	netto, jjgTimbang      float64
}

// monthSpan: the first day of From's month, the first day after To's month, and the two periods.
func monthSpan(p Params) (time.Time, time.Time, int64, int64) {
	a := time.Date(p.From.Year(), p.From.Month(), 1, 0, 0, 0, 0, time.UTC)
	b := time.Date(p.To.Year(), p.To.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, 1, 0)
	per := func(t time.Time) int64 { return int64(t.Year()*100 + int(t.Month())) }
	return a, b, per(a), per(b.AddDate(0, -1, 0))
}

func (r BJR) Run(ctx context.Context, tx pgx.Tx, u *route.Unit, p Params) (*Result, error) {
	a, b, p1, p2 := monthSpan(p)
	divs := p.DivisionIDs(u)
	rows, err := tx.Query(ctx, bjrSQL, divs, a.Format("2006-01-02"), b.Format("2006-01-02"), u.ID, p1, p2)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var raw []bjrRow
	for rows.Next() {
		var x bjrRow
		if err := rows.Scan(&x.block, &x.period, &x.hasBJR, &x.kgBJR, &x.jml, &x.brd, &x.total, &x.periodLalu, &x.bjrLalu,
			&x.jjgPanen, &x.tiket, &x.netto, &x.jjgTimbang); err != nil {
			return nil, err
		}
		raw = append(raw, x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	cfg := r
	if cfg.Min <= 0 {
		cfg.Min = 3
	}
	if cfg.Max <= 0 {
		cfg.Max = 40
	}
	if cfg.UbahPct <= 0 {
		cfg.UbahPct = 20
	}
	res := bjrResult(u, raw, divs, cfg)
	if !a.Equal(p.From) || !b.Equal(p.ToExclusive()) {
		res.Notes = append(res.Notes, fmt.Sprintf("Periode dibulatkan ke bulan penuh: %s s.d. %s.", a.Format("2006-01-02"), b.AddDate(0, 0, -1).Format("2006-01-02")))
	}
	return res, nil
}

var bjrCols = []Column{
	{ID: "afdeling", Label: "Afdeling", Type: "text"},
	{ID: "blok", Label: "Blok", Type: "text"},
	{ID: "period", Label: "Periode", Type: "text"},
	{ID: "kg_bjr", Label: "BJR", Type: "num", Unit: "kg/jjg", Decimals: 2, Num: "kg_total", Den: "jml_jjg", Scale: 1},
	{ID: "jml_jjg", Label: "Janjang BJR", Type: "num", Decimals: 0, Sum: true},
	{ID: "kg_brondolan", Label: "Brondolan BJR", Type: "num", Unit: "kg", Decimals: 2, Sum: true},
	{ID: "kg_total", Label: "Kg Total BJR", Type: "num", Unit: "kg", Decimals: 2, Sum: true},
	{ID: "period_lalu", Label: "Periode Lalu", Type: "text"},
	{ID: "bjr_lalu", Label: "BJR Lalu", Type: "num", Unit: "kg/jjg", Decimals: 2},
	{ID: "perubahan_pct", Label: "Perubahan", Type: "num", Unit: "%", Decimals: 2},
	{ID: "jjg_panen", Label: "Janjang Panen", Type: "int", Sum: true},
	{ID: "tiket", Label: "Tiket", Type: "int", Sum: true},
	{ID: "bjr_timbang", Label: "BJR Timbang", Type: "num", Unit: "kg/jjg", Decimals: 3, Num: "netto_timbang", Den: "jjg_timbang", Scale: 1},
	{ID: "netto_timbang", Label: "Netto Teralokasi", Type: "num", Unit: "kg", Decimals: 2, Sum: true},
	{ID: "jjg_timbang", Label: "Janjang Tertimbang", Type: "num", Decimals: 0, Sum: true},
	{ID: "selisih_timbang_pct", Label: "Selisih Timbang", Type: "num", Unit: "%", Decimals: 2},
	{ID: "tanda", Label: "Tanda", Type: "text"},
}

// bjrResult labels, computes and flags the block × period rows (separate from SQL for tests). divs: the afdeling
// shown (a BJR row belongs to the afdeling of its block in the master).
func bjrResult(u *route.Unit, raw []bjrRow, divs []int64, cfg BJR) *Result {
	inScope := map[int64]bool{}
	for _, d := range divs {
		inScope[d] = true
	}
	ubah := fmt.Sprintf("PERUBAHAN > %d%%", cfg.UbahPct)
	count := map[string]int{}
	out := make([]Row, 0, len(raw))
	for _, x := range raw {
		b, known := u.Blocks[x.block]
		// A BJR row without harvest belongs to the afdeling of its block: outside the afdeling shown it is left out
		// (harvested blocks are already limited to that afdeling).
		if x.tiket == 0 && known && !inScope[b.DivisionID] {
			continue
		}
		afdKey, afd := "", "–"
		if known && b.DivisionID != 0 {
			afdKey = strconv.FormatInt(b.DivisionID, 10)
			afd = "#" + afdKey
			if d, ok := u.Division(b.DivisionID); ok && d.Code != "" {
				afd = d.Code
			}
		}
		blokKey := strconv.FormatInt(x.block, 10)
		blok := "#" + blokKey
		if known && b.Code != "" {
			blok = b.Code
		}
		per := strconv.FormatInt(x.period, 10)
		row := Row{"afdeling": afd, "afdeling_id": afdKey, "blok": blok, "blok_id": blokKey, "block_id": blokKey, "period": per,
			"kg_bjr": nil, "jml_jjg": nil, "kg_brondolan": nil, "kg_total": nil, "period_lalu": "", "bjr_lalu": nil, "perubahan_pct": nil,
			"jjg_panen": x.jjgPanen, "tiket": x.tiket, "bjr_timbang": nil, "selisih_timbang_pct": nil,
			"netto_timbang": Round(x.netto, 6), "jjg_timbang": Round(x.jjgTimbang, 6), "tanda": ""}
		var flags []string
		if x.jjgTimbang > 0 {
			row["bjr_timbang"] = Round(x.netto/x.jjgTimbang, 6)
		}
		if x.hasBJR {
			row["kg_bjr"], row["jml_jjg"], row["kg_brondolan"], row["kg_total"] = Round(x.kgBJR, 6), Round(x.jml, 6), Round(x.brd, 6), Round(x.total, 6)
			if x.periodLalu != nil {
				row["period_lalu"] = strconv.FormatInt(*x.periodLalu, 10)
			}
			if x.bjrLalu != nil {
				row["bjr_lalu"] = Round(*x.bjrLalu, 6)
				if *x.bjrLalu != 0 {
					ch := (x.kgBJR - *x.bjrLalu) / *x.bjrLalu * 100
					row["perubahan_pct"] = Round(ch, 6)
					if math.Abs(ch) > float64(cfg.UbahPct) {
						flags = append(flags, ubah)
					}
				}
			}
			if x.jjgTimbang > 0 && x.kgBJR != 0 {
				row["selisih_timbang_pct"] = Round((x.netto/x.jjgTimbang-x.kgBJR)/x.kgBJR*100, 6)
			}
			if x.kgBJR < cfg.Min || x.kgBJR > cfg.Max {
				flags = append([]string{"BJR TIDAK WAJAR"}, flags...)
			}
		} else if x.tiket > 0 {
			flags = append(flags, "TANPA BJR")
		}
		for _, f := range flags {
			count[f]++
		}
		row["tanda"] = strings.Join(flags, ", ")
		out = append(out, row)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		for _, k := range []string{"afdeling", "blok", "period"} {
			if a[k] != b[k] {
				return a[k].(string) < b[k].(string)
			}
		}
		return false
	})
	total, groups := Totals(bjrCols, out, "afdeling_id", "afdeling")
	// Subtotals: BJR weighted by the BJR master (Σ kg_total ÷ Σ jml_jjg), BJR timbang from the weighed sums.
	ratios := func(t Row) {
		t["kg_bjr"] = ratio(asFloat(t["kg_total"]), asFloat(t["jml_jjg"]))
		t["bjr_timbang"] = ratio(asFloat(t["netto_timbang"]), asFloat(t["jjg_timbang"]))
	}
	ratios(total)
	for i := range groups {
		ratios(groups[i].Total)
	}
	notes := []string{fmt.Sprintf("BJR dari master DOPIMS (trx_bjr_monthly) per blok dan bulan; BJR lalu = baris BJR sebelumnya untuk blok itu. BJR timbang = netto SPB yang dialokasikan ke tiket menurut janjang ÷ janjang tiket yang tertimbang. Wajar: %s–%s kg/jjg.", trimFloat(cfg.Min), trimFloat(cfg.Max))}
	var fl []string
	for _, k := range []string{"TANPA BJR", "BJR TIDAK WAJAR", ubah} {
		if count[k] > 0 {
			fl = append(fl, fmt.Sprintf("%d %s", count[k], k))
		}
	}
	if len(fl) > 0 {
		notes = append(notes, "Bertanda: "+strings.Join(fl, ", ")+".")
	}
	return &Result{Columns: bjrCols, Rows: out, Groups: groups, Total: total, Notes: notes, Drill: []string{"afdeling", "blok", "period"}}
}

func trimFloat(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
