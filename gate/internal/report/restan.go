package report

import (
	"context"
	"fmt"
	"sort"
	"strconv"

	"github.com/jackc/pgx/v5"

	"dod/gate/internal/route"
)

// Restan: Restan TBS, harvested fruit not yet carried away. Definition agreed with DOPIMS (11 Dec 2026):
//   - for every day X of the period (snapshot), a harvest ticket (trx_harvest, is_deleted = false) is restan on X
//     when its date is in [X−14, X] and no SPB (detail and header is_deleted = false) with spb_date ≤ X holds it;
//   - umur = X − harvest date in days; flagged when umur > 1 day (owner's rule 10 Dec: 14 days back, flag > 1 day);
//   - kg estimasi = janjang × BJR of the block, latest month ≤ harvest month (as Panen Harian).
//
// One row per (X, ticket), so a ticket left for days appears on each of those days; totals add up every snapshot.
type Restan struct{}

func (Restan) ID() string     { return "restan-tbs" }
func (Restan) Name() string   { return "Restan TBS" }
func (Restan) Module() string { return "Angkut" }
func (Restan) Description() string {
	return "Tiket panen yang belum masuk SPB pada setiap tanggal acuan (14 hari ke belakang): umur, janjang dan kg estimasi; tanda bila lebih dari 1 hari."
}
func (Restan) MaxDays() int { return 31 }

// restanLookback: how many days before X a ticket still counts as restan.
const restanLookback = 14

func (Restan) Needs() []Need {
	return []Need{
		{"FieldOperation", "trx_harvest", []string{"id", "transdate", "businessunitdivision_id", "block_id", "tph_no", "tbs_total", "brondolan_kg", "is_deleted"}},
		{"FieldOperation", "trx_spb_header", []string{"id", "spb_date", "is_deleted"}},
		{"FieldOperation", "trx_spb_detail", []string{"spbheader_id", "harvest_id", "is_deleted"}},
		{"FieldOperation", "trx_bjr_monthly", []string{"businessunit_id", "block_id", "period", "kg_bjr", "is_deleted"}},
	}
}

// restanSQL: $1 afdeling ids, $2 first X, $3 day after the last X, $4 BU id, $5 lookback days.
const restanSQL = `WITH h AS (
  SELECT h.id, h.transdate::date AS tgl, h.businessunitdivision_id AS budiv, h.block_id, COALESCE(h.tph_no::text, '') AS tph,
         COALESCE(h.tbs_total, 0) AS jjg, COALESCE(h.brondolan_kg, 0) AS brd
  FROM "FieldOperation".trx_harvest h
  WHERE h.is_deleted = false AND h.businessunitdivision_id = ANY($1::bigint[])
    AND h.transdate >= $2::date - $5::int AND h.transdate < $3::date
), sp AS (
  SELECT d.harvest_id, min(s.spb_date)::date AS spb_date
  FROM "FieldOperation".trx_spb_detail d
  JOIN "FieldOperation".trx_spb_header s ON s.id = d.spbheader_id AND s.is_deleted = false
  WHERE d.is_deleted = false AND d.harvest_id IN (SELECT id FROM h)
  GROUP BY 1
), x AS (
  SELECT g::date AS x FROM generate_series($2::date, $3::date - 1, interval '1 day') g
)
SELECT to_char(x.x, 'YYYY-MM-DD'), to_char(h.tgl, 'YYYY-MM-DD'), (x.x - h.tgl)::int, h.id, h.budiv, h.block_id, h.tph,
       h.jjg::bigint, h.brd::float8, to_char(sp.spb_date, 'YYYY-MM-DD'), bj.kg_bjr::float8, bj.period
FROM x
JOIN h ON h.tgl BETWEEN x.x - $5::int AND x.x
LEFT JOIN sp ON sp.harvest_id = h.id
LEFT JOIN LATERAL (
  SELECT m.kg_bjr, m.period FROM "FieldOperation".trx_bjr_monthly m
  WHERE m.is_deleted = false AND m.businessunit_id = $4::bigint AND m.block_id = h.block_id
    AND m.period <= (extract(year FROM h.tgl)::int * 100 + extract(month FROM h.tgl)::int)
  ORDER BY m.period DESC LIMIT 1
) bj ON true
WHERE sp.spb_date IS NULL OR sp.spb_date > x.x`

var restanCols = []Column{
	{ID: "tgl_acuan", Label: "Tanggal Acuan", Type: "date"},
	{ID: "afdeling", Label: "Afdeling", Type: "text"},
	{ID: "blok", Label: "Blok", Type: "text"},
	{ID: "tiket_id", Label: "Tiket (harvest id)", Type: "text"},
	{ID: "tgl_panen", Label: "Tanggal Panen", Type: "date"},
	{ID: "umur_hari", Label: "Umur", Type: "int", Unit: "hari"},
	{ID: "tph", Label: "TPH", Type: "text"},
	{ID: "tiket", Label: "Tiket", Type: "int", Sum: true},
	{ID: "tiket_lewat", Label: "Tiket > 1 Hari", Type: "int", Sum: true},
	{ID: "janjang", Label: "Janjang", Type: "int", Unit: "jjg", Sum: true},
	{ID: "brondolan_kg", Label: "Brondolan", Type: "num", Unit: "kg", Decimals: 2, Sum: true},
	{ID: "bjr", Label: "BJR", Type: "num", Unit: "kg/jjg", Decimals: 2, Num: "kg_estimasi", Den: "_jjg_bjr", Scale: 1},
	{ID: "kg_estimasi", Label: "Kg Estimasi", Type: "num", Unit: "kg", Decimals: 0, Sum: true},
	{ID: "spb_tgl", Label: "Masuk SPB", Type: "date"},
	{ID: "tanda", Label: "Tanda", Type: "text"},
}

type restanRow struct {
	x, tgl  string
	umur    int32
	id      int64
	budiv   int64
	block   int64
	tph     string
	jjg     int64
	brd     float64
	spbDate *string
	kgBJR   *float64
	period  *int32
}

func (r Restan) Run(ctx context.Context, tx pgx.Tx, u *route.Unit, p Params) (*Result, error) {
	rows, err := tx.Query(ctx, restanSQL, p.DivisionIDs(u), p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02"), u.ID, restanLookback)
	if err != nil {
		return nil, err
	}
	var raw []restanRow
	for rows.Next() {
		var x restanRow
		if err := rows.Scan(&x.x, &x.tgl, &x.umur, &x.id, &x.budiv, &x.block, &x.tph, &x.jjg, &x.brd, &x.spbDate, &x.kgBJR, &x.period); err != nil {
			return nil, err
		}
		raw = append(raw, x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return restanResult(u, raw), nil
}

// restanResult labels, flags and sums the restan rows (separate from SQL for tests).
func restanResult(u *route.Unit, raw []restanRow) *Result {
	out := make([]Row, 0, len(raw))
	tickets := map[int64]bool{}
	lewat, noBJR, later := 0, 0, 0
	for _, x := range raw {
		d, ok := u.Division(x.budiv)
		afdKey := strconv.FormatInt(x.budiv, 10)
		afd := d.Code
		if !ok || afd == "" {
			afd = "#" + afdKey
		}
		blok := "#" + strconv.FormatInt(x.block, 10)
		if b, ok := u.Blocks[x.block]; ok && b.Code != "" {
			blok = b.Code
		}
		id := strconv.FormatInt(x.id, 10)
		row := Row{"tgl_acuan": x.x, "afdeling": afd, "afdeling_id": afdKey, "blok": blok, "blok_id": strconv.FormatInt(x.block, 10),
			"tiket_id": id, "tgl_panen": x.tgl, "umur_hari": int64(x.umur), "tph": x.tph, "tiket": int64(1), "tiket_lewat": int64(0),
			"janjang": x.jjg, "brondolan_kg": Round(x.brd, 6), "bjr": nil, "kg_estimasi": nil, "_jjg_bjr": int64(0), "spb_tgl": nil, "tanda": ""}
		tickets[x.id] = true
		if x.umur > 1 {
			lewat++
			row["tiket_lewat"] = int64(1)
			row["tanda"] = fmt.Sprintf("RESTAN %d HARI", x.umur)
		}
		if x.spbDate != nil {
			later++
			row["spb_tgl"] = *x.spbDate
		}
		if x.kgBJR == nil {
			noBJR++
		} else {
			row["bjr"] = Round(*x.kgBJR, 6)
			row["kg_estimasi"] = Round(float64(x.jjg)*(*x.kgBJR), 6)
			row["_jjg_bjr"] = x.jjg
			if per := int(*x.period); strconv.Itoa(per) != x.tgl[0:4]+x.tgl[5:7] {
				row["bjr_note"] = fmt.Sprintf("BJR bulan %04d-%02d", per/100, per%100)
			}
		}
		out = append(out, row)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		for _, k := range []string{"tgl_acuan", "afdeling", "blok", "tgl_panen", "tiket_id"} {
			if a[k] != b[k] {
				return a[k].(string) < b[k].(string)
			}
		}
		return false
	})
	total, groups := Totals(restanCols, out, "afdeling_id", "afdeling")
	bjr := func(t Row, key string) {
		var kg float64
		var jjg int64
		for _, r := range out {
			if key != "" && r["afdeling_id"] != key {
				continue
			}
			if v, ok := r["kg_estimasi"].(float64); ok {
				kg += v
				jjg += r["_jjg_bjr"].(int64)
			}
		}
		if jjg > 0 {
			t["bjr"] = Round(kg/float64(jjg), 6)
		}
	}
	bjr(total, "")
	for i := range groups {
		bjr(groups[i].Total, groups[i].Key)
	}
	notes := []string{fmt.Sprintf("Restan pada tanggal acuan X: tiket panen %d hari terakhir (sampai X) yang belum masuk SPB dengan tanggal ≤ X. Total menjumlahkan semua tanggal acuan; satu tiket bisa terhitung di beberapa tanggal (%s tiket berbeda).", restanLookback, thousands(int64(len(tickets))))}
	if len(out) == 0 {
		notes = append(notes, "Tidak ada restan: semua tiket panen sudah masuk SPB pada tanggal acuannya.")
	}
	if lewat > 0 {
		notes = append(notes, fmt.Sprintf("%s baris berumur lebih dari 1 hari (RESTAN n HARI).", thousands(int64(lewat))))
	}
	if later > 0 {
		notes = append(notes, fmt.Sprintf("%s baris sudah masuk SPB setelah tanggal acuannya (kolom Masuk SPB).", thousands(int64(later))))
	}
	if noBJR > 0 {
		notes = append(notes, fmt.Sprintf("%s baris tanpa BJR: kg estimasi kosong dan tidak ikut dijumlahkan.", thousands(int64(noBJR))))
	}
	return &Result{Columns: restanCols, Rows: out, Groups: groups, Total: total, Notes: notes, Drill: []string{"tgl_acuan", "afdeling", "blok", "tiket_id"}}
}
