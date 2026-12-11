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

// BiayaBlok: Biaya per Blok, Keuangan.posting_tcost_allocation per month × afdeling × block × jobcode × cost element.
// Definition from DOPIMS (11 Dec 2026):
//   - businessunit_id = BU, is_deleted = false, period_ym (YYYYMM) from the month of the first day to the month of the
//     last day;
//   - afdeling = afdeling of the block (ms_block); no block_id → TANPA BLOK;
//   - amount null = 0; amount_final / amount_estimate: amount of the value_status FINAL / ESTIMATE rows (empty when
//     there is none); baris_exception: rows with post_status EXCEPTION;
//   - data_origin is shown; DUMMY rows are test data and are flagged DATA UJI.
type BiayaBlok struct{}

func (BiayaBlok) ID() string     { return "biayablok" }
func (BiayaBlok) Name() string   { return "Biaya per Blok" }
func (BiayaBlok) Module() string { return "Upah & Biaya" }
func (BiayaBlok) Description() string {
	return "Alokasi biaya per bulan, afdeling, blok, kegiatan (jobcode) dan elemen biaya: output, biaya final dan estimasi, baris exception, asal data."
}
func (BiayaBlok) MaxDays() int { return 366 }

func (BiayaBlok) Needs() []Need {
	return []Need{{"Keuangan", "posting_tcost_allocation", []string{"businessunit_id", "period_ym", "block_id", "block_code", "jobcode", "jobcode_name",
		"cost_element_code", "qty_output", "amount", "value_status", "post_status", "data_origin", "is_deleted"}}}
}

// biayaBlokSQL: $1 BU, $2 first YYYYMM, $3 last YYYYMM (text).
const biayaBlokSQL = `SELECT t.period_ym::text, COALESCE(t.block_id, 0), COALESCE(max(t.block_code), ''), COALESCE(t.jobcode, ''), COALESCE(max(t.jobcode_name), ''),
       COALESCE(t.cost_element_code, ''), count(*), COALESCE(sum(t.qty_output), 0)::float8, COALESCE(sum(t.amount), 0)::float8,
       sum(COALESCE(t.amount, 0)) FILTER (WHERE t.value_status = 'FINAL')::float8, sum(COALESCE(t.amount, 0)) FILTER (WHERE t.value_status = 'ESTIMATE')::float8,
       count(*) FILTER (WHERE t.post_status = 'EXCEPTION'), COALESCE(string_agg(DISTINCT t.data_origin, ', '), '')
FROM "Keuangan".posting_tcost_allocation t
WHERE t.is_deleted = false AND t.businessunit_id = $1::bigint AND t.period_ym >= $2 AND t.period_ym <= $3
GROUP BY t.period_ym, t.block_id, t.jobcode, t.cost_element_code`

type biayaBlokRow struct {
	period                  string
	block                   int64
	blockCode, job, jobName string
	element                 string
	baris                   int64
	qty, amount             float64
	final, estimate         *float64
	exception               int64
	origin                  string
}

// monthBounds: the first and last month of the period as YYYYMM text.
func monthBounds(p Params) (string, string) {
	return p.From.Format("200601"), p.To.Format("200601")
}

// filterOnly: the afdeling ids a filtered request keeps, nil without a filter.
func filterOnly(u *route.Unit, p Params) map[int64]bool {
	if p.Division == 0 && len(p.Only) == 0 {
		return nil
	}
	only := map[int64]bool{}
	for _, id := range p.DivisionIDs(u) {
		only[id] = true
	}
	return only
}

// blockLabel: the block code and its afdeling (code and id key) from the master; "-" / "0" when unknown.
func blockLabel(u *route.Unit, block int64, fallback string) (blok, afd, afdKey string) {
	b, ok := u.Blocks[block]
	blok, afd, afdKey = b.Code, "-", "0"
	switch {
	case block == 0:
		blok = "TANPA BLOK"
	case !ok || blok == "":
		blok = strings.TrimSpace(fallback)
		if blok == "" {
			blok = "#" + strconv.FormatInt(block, 10)
		}
	}
	if d, ok := u.Division(b.DivisionID); ok && block != 0 {
		afd, afdKey = d.Code, strconv.FormatInt(d.ID, 10)
		if afd == "" {
			afd = "#" + afdKey
		}
	}
	return
}

func (BiayaBlok) Run(ctx context.Context, tx pgx.Tx, u *route.Unit, p Params) (*Result, error) {
	m1, m2 := monthBounds(p)
	rows, err := tx.Query(ctx, biayaBlokSQL, u.ID, m1, m2)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	only := filterOnly(u, p)
	var raw []biayaBlokRow
	for rows.Next() {
		var x biayaBlokRow
		if err := rows.Scan(&x.period, &x.block, &x.blockCode, &x.job, &x.jobName, &x.element, &x.baris, &x.qty, &x.amount, &x.final, &x.estimate,
			&x.exception, &x.origin); err != nil {
			return nil, err
		}
		if only != nil && !only[u.Blocks[x.block].DivisionID] {
			continue
		}
		raw = append(raw, x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return biayaBlokResult(u, raw), nil
}

var biayaBlokCols = []Column{
	{ID: "afdeling", Label: "Afdeling", Type: "text"},
	{ID: "blok", Label: "Blok", Type: "text"},
	{ID: "kegiatan", Label: "Kegiatan", Type: "text"},
	{ID: "elemen", Label: "Elemen Biaya", Type: "text"},
	{ID: "periode", Label: "Periode", Type: "text"},
	{ID: "jobcode", Label: "Jobcode", Type: "text"},
	{ID: "jobcode_name", Label: "Nama Kegiatan", Type: "text"},
	{ID: "cost_element", Label: "Cost Element", Type: "text"},
	{ID: "baris", Label: "Baris", Type: "int", Sum: true},
	{ID: "qty_output", Label: "Output", Type: "num", Decimals: 2, Sum: true},
	{ID: "amount", Label: "Biaya", Type: "num", Unit: "Rp", Decimals: 2, Sum: true},
	{ID: "amount_final", Label: "Biaya Final", Type: "num", Unit: "Rp", Decimals: 2, Sum: true},
	{ID: "amount_estimate", Label: "Biaya Estimasi", Type: "num", Unit: "Rp", Decimals: 2, Sum: true},
	{ID: "baris_exception", Label: "Baris Exception", Type: "int", Sum: true},
	{ID: "data_origin", Label: "Asal Data", Type: "text"},
	{ID: "tanda", Label: "Tanda", Type: "text"},
}

const dataUji = "DATA UJI"

// isDummy: data_origin holds DUMMY (test data).
func isDummy(origin string) bool { return strings.Contains(strings.ToUpper(origin), "DUMMY") }

func dummyNote(n int) string {
	return fmt.Sprintf("Perhatian: %d baris berasal dari data uji (asal data DUMMY), bukan biaya sebenarnya; bertanda %s.", n, dataUji)
}

// biayaBlokResult labels, flags and orders the rows (separate from SQL for tests).
func biayaBlokResult(u *route.Unit, raw []biayaBlokRow) *Result {
	out := make([]Row, 0, len(raw))
	dummy := 0
	for _, x := range raw {
		blok, afd, afdKey := blockLabel(u, x.block, x.blockCode)
		job, el := dashed(x.job), dashed(x.element)
		kegiatan := job
		if n := strings.TrimSpace(x.jobName); n != "" {
			kegiatan = job + " · " + n
		}
		tanda := ""
		if isDummy(x.origin) {
			tanda = dataUji
			dummy++
		}
		out = append(out, Row{"afdeling": afd, "afdeling_id": afdKey, "blok": blok, "kegiatan": kegiatan, "elemen": el + " · " + x.period,
			"periode": x.period, "jobcode": job, "jobcode_name": strings.TrimSpace(x.jobName), "cost_element": el, "baris": x.baris,
			"qty_output": Round(x.qty, 6), "amount": Round(x.amount, 6), "amount_final": numOrNil(x.final), "amount_estimate": numOrNil(x.estimate),
			"baris_exception": x.exception, "data_origin": dashed(x.origin), "tanda": tanda})
	}
	sortRows(out, "afdeling", "blok", "kegiatan", "periode", "cost_element")
	total, groups := Totals(biayaBlokCols, out, "afdeling_id", "afdeling")
	notes := []string{"Alokasi biaya (posting_tcost_allocation) dibaca apa adanya per bulan. Biaya final dan estimasi dibedakan dari status nilai; baris tanpa blok masuk TANPA BLOK. Afdeling mengikuti blok."}
	if dummy > 0 {
		notes = append([]string{dummyNote(dummy)}, notes...)
	}
	if len(out) == 0 {
		notes = append(notes, "Belum ada data alokasi biaya pada periode ini.")
	}
	return &Result{Columns: biayaBlokCols, Rows: out, Groups: groups, Total: total, Notes: notes, Drill: []string{"afdeling", "blok", "kegiatan", "elemen"}}
}

// BiayaKg: Biaya per ha & per kg, the allocated cost of a block per month against its planted area and production.
// Definition from DOPIMS (11 Dec 2026): rows of posting_tcost_allocation with a block_id, per month × block;
// luas_tanam_ha = ms_block.planted_hectarage; kg_produksi = Σ trx_harvest.tbs_total × BJR of the block (the
// production rule: BJR of the month, else the last earlier month) in that month; biaya_per_ha = amount / luas;
// biaya_per_kg = amount / kg only when kg > 0.
type BiayaKg struct{}

func (BiayaKg) ID() string     { return "biayakg" }
func (BiayaKg) Name() string   { return "Biaya per Ha & per Kg" }
func (BiayaKg) Module() string { return "Upah & Biaya" }
func (BiayaKg) Description() string {
	return "Biaya teralokasi per blok per bulan dibanding luas tanam dan produksi (janjang × BJR): biaya per ha dan biaya per kg."
}
func (BiayaKg) MaxDays() int { return 366 }

func (BiayaKg) Needs() []Need {
	return []Need{
		{"Keuangan", "posting_tcost_allocation", []string{"businessunit_id", "period_ym", "block_id", "amount", "data_origin", "is_deleted"}},
		{"FieldOperation", "trx_harvest", []string{"transdate", "businessunitdivision_id", "block_id", "tbs_total", "is_deleted"}},
		{"FieldOperation", "trx_bjr_monthly", []string{"businessunit_id", "block_id", "period", "kg_bjr", "is_deleted"}},
	}
}

// biayaKgSQL: $1 BU, $2 first YYYYMM, $3 last YYYYMM, $4 afdeling of the BU, $5 first day, $6 day after the last.
const biayaKgSQL = `WITH c AS (
  SELECT t.period_ym::text AS ym, t.block_id, COALESCE(sum(t.amount), 0) AS amount, COALESCE(string_agg(DISTINCT t.data_origin, ', '), '') AS origin
  FROM "Keuangan".posting_tcost_allocation t
  WHERE t.is_deleted = false AND t.businessunit_id = $1::bigint AND t.period_ym >= $2 AND t.period_ym <= $3 AND t.block_id IS NOT NULL
  GROUP BY 1, 2
), h AS (
  SELECT to_char(h.transdate, 'YYYYMM') AS ym, h.block_id, COALESCE(sum(h.tbs_total), 0) AS jjg
  FROM "FieldOperation".trx_harvest h
  WHERE h.is_deleted = false AND h.businessunitdivision_id = ANY($4::bigint[]) AND h.transdate >= $5::date AND h.transdate < $6::date
    AND h.block_id IS NOT NULL
  GROUP BY 1, 2
), k AS (
  SELECT h.ym, h.block_id, sum(h.jjg * b.kg_bjr) AS kg
  FROM h
  JOIN LATERAL (
    SELECT m.kg_bjr FROM "FieldOperation".trx_bjr_monthly m
    WHERE m.is_deleted = false AND m.businessunit_id = $1::bigint AND m.block_id = h.block_id AND m.period <= h.ym::int
    ORDER BY m.period DESC LIMIT 1
  ) b ON true
  GROUP BY 1, 2
)
SELECT c.ym, c.block_id, c.amount::float8, COALESCE(k.kg, 0)::float8, c.origin
FROM c LEFT JOIN k ON k.ym = c.ym AND k.block_id = c.block_id`

type biayaKgRow struct {
	period     string
	block      int64
	amount, kg float64
	origin     string
}

func (BiayaKg) Run(ctx context.Context, tx pgx.Tx, u *route.Unit, p Params) (*Result, error) {
	m1, m2 := monthBounds(p)
	first := p.From.AddDate(0, 0, 1-p.From.Day())
	after := p.To.AddDate(0, 0, 1-p.To.Day()).AddDate(0, 1, 0)
	rows, err := tx.Query(ctx, biayaKgSQL, u.ID, m1, m2, u.DivisionIDs(), first.Format("2006-01-02"), after.Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	only := filterOnly(u, p)
	var raw []biayaKgRow
	for rows.Next() {
		var x biayaKgRow
		if err := rows.Scan(&x.period, &x.block, &x.amount, &x.kg, &x.origin); err != nil {
			return nil, err
		}
		if only != nil && !only[u.Blocks[x.block].DivisionID] {
			continue
		}
		raw = append(raw, x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return biayaKgResult(u, raw), nil
}

var biayaKgCols = []Column{
	{ID: "afdeling", Label: "Afdeling", Type: "text"},
	{ID: "blok", Label: "Blok", Type: "text"},
	{ID: "periode", Label: "Periode", Type: "text"},
	{ID: "amount", Label: "Biaya", Type: "num", Unit: "Rp", Decimals: 2, Sum: true},
	{ID: "luas_tanam_ha", Label: "Luas Tanam", Type: "num", Unit: "ha", Decimals: 2, Sum: true},
	{ID: "biaya_per_ha", Label: "Biaya per Ha", Type: "num", Unit: "Rp/ha", Decimals: 2, Num: "amount", Den: "luas_tanam_ha", Scale: 1},
	{ID: "kg_produksi", Label: "Produksi", Type: "num", Unit: "kg", Decimals: 2, Sum: true},
	{ID: "biaya_per_kg", Label: "Biaya per Kg", Type: "num", Unit: "Rp/kg", Decimals: 2, Num: "_amount_kg", Den: "kg_produksi", Scale: 1},
	{ID: "biaya_tanpa_produksi", Label: "Biaya Blok tanpa Produksi", Type: "num", Unit: "Rp", Decimals: 2, Sum: true},
	{ID: "data_origin", Label: "Asal Data", Type: "text"},
	{ID: "tanda", Label: "Tanda", Type: "text"},
}

// biayaKgResult labels and orders the rows (separate from SQL for tests). The per-kg ratio of a subtotal counts
// only the cost of rows with production (_amount_kg).
func biayaKgResult(u *route.Unit, raw []biayaKgRow) *Result {
	out := make([]Row, 0, len(raw))
	dummy := 0
	for _, x := range raw {
		blok, afd, afdKey := blockLabel(u, x.block, "")
		ha := u.Blocks[x.block].PlantedHa
		tanda := ""
		if isDummy(x.origin) {
			tanda = dataUji
			dummy++
		}
		amountKg := 0.0
		if x.kg > 0 {
			amountKg = x.amount
		}
		out = append(out, Row{"afdeling": afd, "afdeling_id": afdKey, "blok": blok, "periode": x.period, "amount": Round(x.amount, 6),
			"luas_tanam_ha": Round(ha, 6), "biaya_per_ha": ratio(x.amount, ha), "kg_produksi": Round(x.kg, 6), "biaya_per_kg": ratio(x.amount, x.kg),
			"_amount_kg": amountKg, "biaya_tanpa_produksi": Round(x.amount-amountKg, 6), "data_origin": dashed(x.origin), "tanda": tanda})
	}
	sortRows(out, "afdeling", "blok", "periode")
	cols := append([]Column{}, biayaKgCols...)
	cols = append(cols, Column{ID: "_amount_kg", Type: "num", Sum: true})
	total, groups := Totals(cols, out, "afdeling_id", "afdeling")
	fix := func(t Row) {
		t["biaya_per_ha"] = ratio(asFloat(t["amount"]), asFloat(t["luas_tanam_ha"]))
		t["biaya_per_kg"] = ratio(asFloat(t["_amount_kg"]), asFloat(t["kg_produksi"]))
	}
	fix(total)
	for i := range groups {
		fix(groups[i].Total)
	}
	notes := []string{"Hanya biaya yang punya blok. Luas = luas tanam blok (master). Produksi = janjang × BJR blok bulan itu (bulan sebelumnya bila belum ada). Biaya per kg hanya bila ada produksi (biaya blok tanpa produksi, mis. TBM, ditampilkan terpisah dan tidak ikut dibagi); luas pada subtotal dijumlah per baris bulan."}
	if dummy > 0 {
		notes = append([]string{dummyNote(dummy)}, notes...)
	}
	if len(out) == 0 {
		notes = append(notes, "Belum ada data alokasi biaya pada periode ini.")
	}
	return &Result{Columns: biayaKgCols, Rows: out, Groups: groups, Total: total, Notes: notes, Drill: []string{"afdeling", "blok", "periode"}}
}

// dashed: trimmed text, "-" when empty.
func dashed(s string) string {
	if s = strings.TrimSpace(s); s == "" {
		return "-"
	}
	return s
}

// sortRows orders rows by text fields, in order.
func sortRows(out []Row, keys ...string) {
	sort.SliceStable(out, func(i, j int) bool {
		for _, k := range keys {
			a, _ := out[i][k].(string)
			b, _ := out[j][k].(string)
			if a != b {
				return a < b
			}
		}
		return false
	})
}
