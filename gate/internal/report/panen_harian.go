package report

import (
	"context"
	"fmt"
	"sort"
	"strconv"

	"github.com/jackc/pgx/v5"

	"dod/gate/internal/route"
)

// PanenHarian: Produksi Panen Harian, per tanggal × afdeling × blok. Validated against DOPIMS (SAM-1, Nov 2026,
// 575 of 575 rows identical, 10 Dec 2026). Kg estimasi = janjang × BJR of the block; when the month has no BJR yet,
// the latest earlier month is used and flagged "BJR bulan X" (owner's decision 10 Dec).
type PanenHarian struct{}

func (PanenHarian) ID() string     { return "panen-harian" }
func (PanenHarian) Name() string   { return "Produksi Panen Harian" }
func (PanenHarian) Module() string { return "Panen" }
func (PanenHarian) Description() string {
	return "Tiket, janjang, brondolan dan kg estimasi (janjang × BJR blok) per tanggal, afdeling dan blok."
}
func (PanenHarian) MaxDays() int { return 92 }

func (PanenHarian) Needs() []Need {
	return []Need{
		{"FieldOperation", "trx_harvest", []string{"transdate", "businessunitdivision_id", "block_id", "tbs_total", "brondolan_kg", "is_deleted"}},
		{"FieldOperation", "trx_bjr_monthly", []string{"businessunit_id", "block_id", "period", "kg_bjr", "is_deleted"}},
	}
}

// panenHarianSQL is the validated query. The partial indexes ix_dod_* need `is_deleted = false` exactly.
const panenHarianSQL = `WITH h AS (
  SELECT h.transdate::date AS tgl, h.businessunitdivision_id AS budiv, h.block_id,
         count(*) AS tiket, COALESCE(sum(h.tbs_total), 0) AS janjang, COALESCE(sum(h.brondolan_kg), 0) AS brondolan_kg
  FROM "FieldOperation".trx_harvest h
  WHERE h.is_deleted = false AND h.businessunitdivision_id = ANY($1::bigint[])
    AND h.transdate >= $2::date AND h.transdate < $3::date
  GROUP BY 1, 2, 3
)
SELECT to_char(h.tgl, 'YYYY-MM-DD') AS tgl, h.budiv, h.block_id, h.tiket, h.janjang::bigint, h.brondolan_kg::float8,
       b.kg_bjr::float8, b.period, (h.janjang * b.kg_bjr)::float8 AS kg_estimasi
FROM h
LEFT JOIN LATERAL (
  SELECT m.kg_bjr, m.period FROM "FieldOperation".trx_bjr_monthly m
  WHERE m.is_deleted = false AND m.businessunit_id = $4::bigint AND m.block_id = h.block_id
    AND m.period <= (extract(year FROM h.tgl)::int * 100 + extract(month FROM h.tgl)::int)
  ORDER BY m.period DESC LIMIT 1
) b ON true`

var panenHarianCols = []Column{
	{ID: "tgl", Label: "Tanggal", Type: "date"},
	{ID: "afdeling", Label: "Afdeling", Type: "text"},
	{ID: "blok", Label: "Blok", Type: "text"},
	{ID: "tiket", Label: "Tiket", Type: "int", Sum: true},
	{ID: "janjang", Label: "Janjang", Type: "int", Unit: "jjg", Sum: true},
	{ID: "brondolan_kg", Label: "Brondolan", Type: "num", Unit: "kg", Decimals: 2, Sum: true},
	{ID: "kg_bjr", Label: "BJR", Type: "num", Unit: "kg/jjg", Decimals: 2, Num: "kg_estimasi", Den: "_jjg_bjr", Scale: 1},
	{ID: "bjr_period", Label: "Periode BJR", Type: "text"},
	{ID: "kg_estimasi", Label: "Kg Estimasi", Type: "num", Unit: "kg", Decimals: 0, Sum: true},
}

type panenRow struct {
	tgl        string
	budiv      int64
	block      int64
	tiket      int64
	janjang    int64
	brondolan  float64
	kgBJR      *float64
	period     *int32
	kgEstimasi *float64
}

func (r PanenHarian) Run(ctx context.Context, tx pgx.Tx, u *route.Unit, p Params) (*Result, error) {
	rows, err := tx.Query(ctx, panenHarianSQL, p.DivisionIDs(u), p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02"), u.ID)
	if err != nil {
		return nil, err
	}
	var raw []panenRow
	for rows.Next() {
		var x panenRow
		if err := rows.Scan(&x.tgl, &x.budiv, &x.block, &x.tiket, &x.janjang, &x.brondolan, &x.kgBJR, &x.period, &x.kgEstimasi); err != nil {
			return nil, err
		}
		raw = append(raw, x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return panenHarianResult(u, raw), nil
}

// panenHarianResult labels and orders the rows and adds totals and notes (separate from SQL for tests).
func panenHarianResult(u *route.Unit, raw []panenRow) *Result {
	out := make([]Row, 0, len(raw))
	noBJR, fallback := 0, 0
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
		row := Row{"tgl": x.tgl, "afdeling": afd, "afdeling_id": afdKey, "blok": blok, "tiket": x.tiket, "janjang": x.janjang,
			"brondolan_kg": Round(x.brondolan, 6), "kg_bjr": nil, "bjr_period": nil, "kg_estimasi": nil, "_jjg_bjr": int64(0)}
		if x.kgBJR == nil {
			noBJR++
		} else {
			row["kg_bjr"] = Round(*x.kgBJR, 6)
			row["kg_estimasi"] = Round(*x.kgEstimasi, 6)
			row["_jjg_bjr"] = x.janjang
			per := int(*x.period)
			row["bjr_period"] = fmt.Sprintf("%04d-%02d", per/100, per%100)
			if month := x.tgl[0:4] + x.tgl[5:7]; strconv.Itoa(per) != month {
				fallback++
				row["bjr_period_note"] = fmt.Sprintf("BJR bulan %04d-%02d", per/100, per%100)
			}
		}
		out = append(out, row)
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
	total, groups := Totals(panenHarianCols, out, "afdeling_id", "afdeling")
	// BJR of a subtotal: kg estimasi ÷ janjang of the rows that have a BJR (never an average of daily BJR).
	bjr := func(t Row, rows []Row, key string) {
		var kg float64
		var jjg int64
		for _, r := range rows {
			if key != "" && r["afdeling_id"] != key {
				continue
			}
			if v, ok := r["kg_estimasi"].(float64); ok {
				kg += v
				jjg += r["janjang"].(int64)
			}
		}
		if jjg > 0 {
			t["kg_bjr"] = Round(kg/float64(jjg), 6)
		}
	}
	bjr(total, out, "")
	for i := range groups {
		bjr(groups[i].Total, out, groups[i].Key)
	}
	var notes []string
	if noBJR > 0 {
		notes = append(notes, fmt.Sprintf("%d baris tanpa BJR: kg estimasi kosong dan tidak ikut dijumlahkan.", noBJR))
	}
	if fallback > 0 {
		notes = append(notes, fmt.Sprintf("%d baris memakai BJR bulan terakhir yang tersedia (kolom Periode BJR).", fallback))
	}
	return &Result{Columns: panenHarianCols, Rows: out, Groups: groups, Total: total, Notes: notes, Drill: []string{"afdeling", "blok", "tgl"}}
}
