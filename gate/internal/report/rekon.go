package report

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"dod/gate/internal/route"
)

// Rekon: Rekonsiliasi Panen → SPB → Timbang → Sortasi, one row per harvest date × afdeling × block (owner 11 Dec 2026: the smallest level is the block). Every figure follows
// the harvest tickets of that day down their chain, so one ticket counts in one row only. Definition agreed with
// DOPIMS (11 Dec 2026):
//   - panen: tickets (trx_harvest), janjang, kg estimasi (janjang × BJR, latest month ≤ harvest month);
//   - SPB: a ticket is carried when an SPB detail holds it (detail and header is_deleted = false, any SPB date or
//     afdeling); janjang SPB = Σ detail janjang_qty of those tickets;
//   - timbang: the netto of an SPB is shared over its details by janjang_qty (denominator: every detail of the SPB),
//     only when it has a netto and a denominator > 0 (tiket timbang); selisih kg = netto alokasi − kg estimasi of the
//     weighed tickets;
//   - sortasi: janjang sortasi of the SPB (Σ qty of the JJG grading parameters) shared the same way.
//
// Flags: BELUM SPB, SELISIH JJG SPB, SELISIH KG > n% (n = SelisihPct), BELUM SORTASI.
type Rekon struct {
	SelisihPct int
}

func (Rekon) ID() string     { return "rekonsiliasi-panen" }
func (Rekon) Name() string   { return "Rekonsiliasi Panen → SPB → Timbang" }
func (Rekon) Module() string { return "Angkut" }
func (Rekon) Description() string {
	return "Per tanggal panen dan afdeling: tiket dan janjang panen, yang sudah masuk SPB, netto pabrik yang dialokasikan ke tiket, dan janjang sortasi; selisih di setiap tahap."
}
func (Rekon) MaxDays() int { return 92 }

func (Rekon) Needs() []Need {
	return []Need{
		{"FieldOperation", "trx_harvest", []string{"id", "transdate", "businessunitdivision_id", "block_id", "tbs_total", "is_deleted"}},
		{"FieldOperation", "trx_bjr_monthly", []string{"businessunit_id", "block_id", "period", "kg_bjr", "is_deleted"}},
		{"FieldOperation", "trx_spb_header", []string{"id", "businessunitdivision_id", "spb_date", "netto", "is_deleted"}},
		{"FieldOperation", "trx_spb_detail", []string{"spbheader_id", "harvest_id", "janjang_qty", "is_deleted"}},
		{"FieldOperation", "trx_sortasi_header", []string{"id", "spb_header_id", "is_deleted"}},
		{"FieldOperation", "trx_sortasi_detail", []string{"sortasiheader_id", "paramdetail_id", "qty", "is_deleted"}},
	}
}

// rekonSQL: $1 afdeling ids, $2 first day, $3 day after the last, $4 BU id, $5 JJG grading parameter ids.
const rekonSQL = `WITH h AS (
  SELECT h.id, h.transdate::date AS tgl, h.businessunitdivision_id AS budiv, COALESCE(h.block_id, 0) AS block, COALESCE(h.tbs_total, 0) AS jjg, bj.kg_bjr
  FROM "FieldOperation".trx_harvest h
  LEFT JOIN LATERAL (
    SELECT m.kg_bjr FROM "FieldOperation".trx_bjr_monthly m
    WHERE m.is_deleted = false AND m.businessunit_id = $4::bigint AND m.block_id = h.block_id
      AND m.period <= (extract(year FROM h.transdate)::int * 100 + extract(month FROM h.transdate)::int)
    ORDER BY m.period DESC LIMIT 1
  ) bj ON true
  WHERE h.is_deleted = false AND h.businessunitdivision_id = ANY($1::bigint[]) AND h.transdate >= $2::date AND h.transdate < $3::date
), d AS (
  SELECT d.spbheader_id, d.harvest_id, COALESCE(d.janjang_qty, 0)::numeric AS jjg
  FROM "FieldOperation".trx_spb_detail d
  JOIN "FieldOperation".trx_spb_header s ON s.id = d.spbheader_id AND s.is_deleted = false
  WHERE d.is_deleted = false AND d.harvest_id IN (SELECT id FROM h)
), sp AS (
  SELECT s.id, s.netto, (SELECT COALESCE(sum(x.janjang_qty), 0) FROM "FieldOperation".trx_spb_detail x
                         WHERE x.spbheader_id = s.id AND x.is_deleted = false)::numeric AS jjg_tot
  FROM "FieldOperation".trx_spb_header s WHERE s.id IN (SELECT spbheader_id FROM d)
), srt AS (
  SELECT o.spb_header_id, COALESCE(sum(t.qty) FILTER (WHERE t.paramdetail_id = ANY($5::bigint[])), 0) AS jjg
  FROM "FieldOperation".trx_sortasi_header o
  LEFT JOIN "FieldOperation".trx_sortasi_detail t ON t.sortasiheader_id = o.id AND t.is_deleted = false
  WHERE o.is_deleted = false AND o.spb_header_id IN (SELECT id FROM sp)
  GROUP BY 1
), a AS (
  SELECT d.harvest_id, sum(d.jjg) AS jjg_spb,
         bool_or(sp.netto IS NOT NULL AND sp.jjg_tot > 0) AS timbang,
         sum(CASE WHEN sp.netto IS NOT NULL AND sp.jjg_tot > 0 THEN d.jjg / sp.jjg_tot * sp.netto END) AS netto_al,
         bool_or(srt.spb_header_id IS NOT NULL) AS sortasi,
         sum(CASE WHEN sp.jjg_tot > 0 THEN d.jjg / sp.jjg_tot * srt.jjg END) AS jjg_srt_al
  FROM d JOIN sp ON sp.id = d.spbheader_id LEFT JOIN srt ON srt.spb_header_id = sp.id
  GROUP BY 1
)
SELECT to_char(h.tgl, 'YYYY-MM-DD'), h.budiv, h.block, count(*), sum(h.jjg)::bigint,
       COALESCE(sum(h.jjg * h.kg_bjr), 0)::float8, COALESCE(sum(h.jjg) FILTER (WHERE h.kg_bjr IS NOT NULL), 0)::bigint,
       count(a.harvest_id), COALESCE(sum(h.jjg) FILTER (WHERE a.harvest_id IS NOT NULL), 0)::bigint, COALESCE(sum(a.jjg_spb), 0)::float8,
       count(*) FILTER (WHERE a.timbang), COALESCE(sum(h.jjg * h.kg_bjr) FILTER (WHERE a.timbang), 0)::float8,
       COALESCE(sum(a.netto_al) FILTER (WHERE a.timbang AND h.kg_bjr IS NOT NULL), 0)::float8, COALESCE(sum(a.netto_al), 0)::float8,
       COALESCE(sum(a.jjg_srt_al), 0)::float8, count(*) FILTER (WHERE a.harvest_id IS NOT NULL AND NOT a.sortasi)
FROM h LEFT JOIN a ON a.harvest_id = h.id
GROUP BY 1, 2, 3`

// rekonSPBSQL: SPB of the BU in the period without any ticket (dummy SPB), for the note.
const rekonSPBSQL = `SELECT count(*) FROM "FieldOperation".trx_spb_header s
WHERE s.is_deleted = false AND s.businessunitdivision_id = ANY($1::bigint[]) AND s.spb_date >= $2::date AND s.spb_date < $3::date
  AND NOT EXISTS (SELECT 1 FROM "FieldOperation".trx_spb_detail d WHERE d.spbheader_id = s.id AND d.is_deleted = false AND d.harvest_id IS NOT NULL)`

type rekonRow struct {
	tgl                    string
	budiv, block           int64
	tiket, jjg             int64
	kgEst                  float64
	jjgBJR                 int64
	tiketSPB, jjgPanenSPB  int64
	jjgSPB                 float64
	tiketTimbang           int64
	kgEstTimbang           float64
	nettoSelisih, nettoAll float64 // netto alokasi of weighed tickets with a BJR (for selisih) / of every weighed ticket
	jjgSortasi             float64
	tiketBelumSortasi      int64
}

func (r Rekon) Run(ctx context.Context, tx pgx.Tx, u *route.Unit, p Params) (*Result, error) {
	if u.GradingErr != "" {
		return nil, &DisabledError{Msg: "Laporan ini belum bisa dijalankan: " + u.GradingErr}
	}
	jjgParams := []int64{}
	for id, g := range u.Grading {
		if g.UOM == "JJG" {
			jjgParams = append(jjgParams, id)
		}
	}
	from, to := p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02")
	rows, err := tx.Query(ctx, rekonSQL, p.DivisionIDs(u), from, to, u.ID, jjgParams)
	if err != nil {
		return nil, err
	}
	var raw []rekonRow
	for rows.Next() {
		var x rekonRow
		if err := rows.Scan(&x.tgl, &x.budiv, &x.block, &x.tiket, &x.jjg, &x.kgEst, &x.jjgBJR, &x.tiketSPB, &x.jjgPanenSPB, &x.jjgSPB,
			&x.tiketTimbang, &x.kgEstTimbang, &x.nettoSelisih, &x.nettoAll, &x.jjgSortasi, &x.tiketBelumSortasi); err != nil {
			return nil, err
		}
		raw = append(raw, x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var tanpaTiket int64
	if err := tx.QueryRow(ctx, rekonSPBSQL, p.DivisionIDs(u), from, to).Scan(&tanpaTiket); err != nil {
		return nil, err
	}
	return rekonResult(u, raw, tanpaTiket, Terima{SelisihPct: r.SelisihPct}.threshold()), nil
}

var rekonCols = []Column{
	{ID: "afdeling", Label: "Afdeling", Type: "text"},
	{ID: "tgl", Label: "Tanggal Panen", Type: "date"},
	{ID: "blok", Label: "Blok", Type: "text"},
	{ID: "tiket", Label: "Tiket Panen", Type: "int", Sum: true},
	{ID: "janjang", Label: "Janjang Panen", Type: "int", Unit: "jjg", Sum: true},
	{ID: "kg_estimasi", Label: "Kg Estimasi", Type: "num", Unit: "kg", Decimals: 0, Sum: true},
	{ID: "tiket_spb", Label: "Tiket Masuk SPB", Type: "int", Sum: true},
	{ID: "tiket_belum_spb", Label: "Tiket Belum SPB", Type: "int", Sum: true},
	{ID: "janjang_panen_spb", Label: "Janjang Panen (Tiket SPB)", Type: "int", Unit: "jjg", Sum: true},
	{ID: "janjang_spb", Label: "Janjang SPB", Type: "int", Unit: "jjg", Sum: true},
	{ID: "selisih_jjg_panen_spb", Label: "Selisih Janjang SPB − Panen", Type: "int", Unit: "jjg", Sum: true},
	{ID: "tiket_timbang", Label: "Tiket Ditimbang", Type: "int", Sum: true},
	{ID: "kg_estimasi_timbang", Label: "Kg Estimasi (Tiket Ditimbang)", Type: "num", Unit: "kg", Decimals: 0, Sum: true},
	{ID: "netto_alokasi", Label: "Netto Alokasi", Type: "num", Unit: "kg", Decimals: 0, Sum: true},
	{ID: "selisih_kg", Label: "Selisih Netto − Estimasi", Type: "num", Unit: "kg", Decimals: 0, Sum: true},
	{ID: "selisih_pct", Label: "Selisih Netto − Estimasi", Type: "num", Unit: "%", Decimals: 2, Num: "selisih_kg", Den: "kg_estimasi_timbang", Scale: 100},
	{ID: "janjang_sortasi_alokasi", Label: "Janjang Sortasi Alokasi", Type: "num", Unit: "jjg", Decimals: 0, Sum: true},
	{ID: "tiket_spb_belum_sortasi", Label: "Tiket SPB Belum Sortasi", Type: "int", Sum: true},
	{ID: "tanda", Label: "Tanda", Type: "text"},
}

// rekonResult labels, flags and sums the rows (separate from SQL for tests).
func rekonResult(u *route.Unit, raw []rekonRow, tanpaTiket int64, limit float64) *Result {
	out := make([]Row, 0, len(raw))
	flags := map[string]int{}
	selisihLabel := fmt.Sprintf("SELISIH KG > %s%%", strconv.FormatFloat(limit, 'f', -1, 64))
	for _, x := range raw {
		d, ok := u.Division(x.budiv)
		afdKey := strconv.FormatInt(x.budiv, 10)
		afd := d.Code
		if !ok || afd == "" {
			afd = "#" + afdKey
		}
		blokKey := strconv.FormatInt(x.block, 10)
		blok := "#" + blokKey
		if b, ok := u.Blocks[x.block]; ok && b.Code != "" {
			blok = b.Code
		} else if x.block == 0 {
			blok = "TANPA BLOK"
		}
		jjgSPB := int64(math.Round(x.jjgSPB))
		sel := x.nettoSelisih - x.kgEstTimbang
		row := Row{"afdeling": afd, "afdeling_id": afdKey, "tgl": x.tgl, "blok": blok, "blok_id": blokKey, "tiket": x.tiket, "janjang": x.jjg, "kg_estimasi": Round(x.kgEst, 6),
			"tiket_spb": x.tiketSPB, "tiket_belum_spb": x.tiket - x.tiketSPB, "janjang_panen_spb": x.jjgPanenSPB, "janjang_spb": jjgSPB,
			"selisih_jjg_panen_spb": jjgSPB - x.jjgPanenSPB, "tiket_timbang": x.tiketTimbang, "kg_estimasi_timbang": Round(x.kgEstTimbang, 6),
			"netto_alokasi": Round(x.nettoAll, 6), "selisih_kg": nil, "selisih_pct": nil,
			"janjang_sortasi_alokasi": Round(x.jjgSortasi, 6), "tiket_spb_belum_sortasi": x.tiketBelumSortasi}
		var tanda []string
		if x.tiket > x.tiketSPB {
			tanda = append(tanda, "BELUM SPB")
		}
		if jjgSPB != x.jjgPanenSPB {
			tanda = append(tanda, "SELISIH JJG SPB")
		}
		if x.kgEstTimbang > 0 {
			row["selisih_kg"] = Round(sel, 6)
			pct := sel / x.kgEstTimbang * 100
			row["selisih_pct"] = Round(pct, 6)
			if math.Abs(pct) > limit {
				tanda = append(tanda, selisihLabel)
			}
		}
		if x.tiketBelumSortasi > 0 {
			tanda = append(tanda, "BELUM SORTASI")
		}
		for _, t := range tanda {
			flags[t]++
		}
		row["tanda"] = strings.Join(tanda, ", ")
		out = append(out, row)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a["afdeling"] != b["afdeling"] {
			return a["afdeling"].(string) < b["afdeling"].(string)
		}
		if a["tgl"] != b["tgl"] {
			return a["tgl"].(string) < b["tgl"].(string)
		}
		return a["blok"].(string) < b["blok"].(string)
	})
	total, groups := Totals(rekonCols, out, "afdeling_id", "afdeling")
	pct := func(t Row) {
		t["selisih_pct"] = nil
		if est, _ := t["kg_estimasi_timbang"].(float64); est > 0 {
			sel, _ := t["selisih_kg"].(float64)
			t["selisih_pct"] = Round(sel/est*100, 6)
		}
	}
	pct(total)
	for i := range groups {
		pct(groups[i].Total)
	}
	notes := []string{
		"Satu baris = tiket panen satu blok pada tanggal itu dan rantai turunannya (SPB, timbang, sortasi), berapa pun tanggal SPB-nya.",
		"Netto dan janjang sortasi SPB dialokasikan ke tiket secara proporsional janjang SPB. Selisih kg hanya untuk tiket yang SPB-nya sudah ditimbang dan punya BJR.",
		fmt.Sprintf("SPB tanpa tiket: %s (tidak ikut rekonsiliasi).", thousands(tanpaTiket)),
	}
	var fl []string
	for _, k := range []string{"BELUM SPB", "SELISIH JJG SPB", selisihLabel, "BELUM SORTASI"} {
		if flags[k] > 0 {
			fl = append(fl, fmt.Sprintf("%s %s", thousands(int64(flags[k])), k))
		}
	}
	if len(fl) > 0 {
		notes = append(notes, "Baris bertanda: "+strings.Join(fl, ", ")+".")
	}
	return &Result{Columns: rekonCols, Rows: out, Groups: groups, Total: total, Notes: notes, Drill: []string{"afdeling", "tgl", "blok"}}
}
