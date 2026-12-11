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

// Transfer: Transfer Rekap Output Panen, one row per transfer split (trx_spb_transfer_split, is_deleted = false,
// afdeling of the BU, transdate in the period). Definition from DOPIMS (11 Dec 2026):
//   - janjang / brondolan: original, transferred, remaining; consistent when ori = ditransfer + sisa;
//   - the destination SPB (spb_no) and the source (reference_spb) are looked up in trx_spb_header of the BU by
//     number, for their date and netto; a number may not be an SPB (e.g. FINSM…).
//
// Flags: TIDAK KONSISTEN; SPB TUJUAN / SPB ASAL TIDAK DITEMUKAN; SPB TUJUAN / SPB ASAL GANDA (the number is on more
// than one SPB header: the one with details is shown, else the earliest date without netto).
type Transfer struct{}

func (Transfer) ID() string     { return "transfer-output-panen" }
func (Transfer) Name() string   { return "Transfer Rekap Output Panen" }
func (Transfer) Module() string { return "Angkut" }
func (Transfer) Description() string {
	return "Pemindahan janjang dan brondolan dari satu SPB ke SPB lain: asal, tujuan, jumlah awal, yang dipindah dan sisa; cek konsistensi dan apakah SPB-nya ada."
}
func (Transfer) MaxDays() int { return 92 }

func (Transfer) Needs() []Need {
	return []Need{
		{"FieldOperation", "trx_spb_transfer_split", []string{"id", "businessunitdivision_id", "transdate", "spb_no", "reference_spb", "janjang", "berondolan",
			"janjang_ori", "berondolan_ori", "janjang_sisa", "berondolan_sisa", "is_deleted"}},
		{"FieldOperation", "trx_spb_header", []string{"id", "businessunitdivision_id", "spb_no", "spb_date", "netto", "is_deleted"}},
		{"FieldOperation", "trx_spb_detail", []string{"spbheader_id", "is_deleted"}},
	}
}

// transferSQL: $1 afdeling ids, $2 first day, $3 day after the last, $4 every afdeling of the BU (SPB lookup).
const transferSQL = `WITH t AS (
  SELECT t.id, t.businessunitdivision_id AS budiv, t.transdate::date AS tgl, COALESCE(t.spb_no, '') AS spb_no, COALESCE(t.reference_spb, '') AS ref,
         COALESCE(t.janjang, 0) AS jjg, COALESCE(t.berondolan, 0)::float8 AS brd, COALESCE(t.janjang_ori, 0) AS jjg_ori,
         COALESCE(t.berondolan_ori, 0)::float8 AS brd_ori, COALESCE(t.janjang_sisa, 0) AS jjg_sisa, COALESCE(t.berondolan_sisa, 0)::float8 AS brd_sisa
  FROM "FieldOperation".trx_spb_transfer_split t
  WHERE t.is_deleted = false AND t.businessunitdivision_id = ANY($1::bigint[]) AND t.transdate >= $2::date AND t.transdate < $3::date
), h AS (
  SELECT s.id, s.spb_no, s.spb_date, s.netto,
         EXISTS (SELECT 1 FROM "FieldOperation".trx_spb_detail d WHERE d.spbheader_id = s.id AND d.is_deleted = false) AS has_detail
  FROM "FieldOperation".trx_spb_header s
  WHERE s.is_deleted = false AND s.businessunitdivision_id = ANY($4::bigint[])
    AND s.spb_no IN (SELECT spb_no FROM t UNION SELECT ref FROM t)
), s AS (
  SELECT DISTINCT ON (h.spb_no) h.spb_no, count(*) OVER (PARTITION BY h.spb_no) AS n, to_char(h.spb_date, 'YYYY-MM-DD') AS tgl,
         h.netto::float8 AS netto, h.has_detail
  FROM h ORDER BY h.spb_no, h.has_detail DESC, h.spb_date, h.id
)
SELECT t.id, t.budiv, to_char(t.tgl, 'YYYY-MM-DD'), t.spb_no, t.ref, t.jjg, t.brd, t.jjg_ori, t.brd_ori, t.jjg_sisa, t.brd_sisa,
       COALESCE(d.n, 0), COALESCE(d.tgl, ''), d.netto, COALESCE(d.has_detail, false),
       COALESCE(o.n, 0), COALESCE(o.tgl, ''), o.netto, COALESCE(o.has_detail, false)
FROM t LEFT JOIN s d ON d.spb_no = t.spb_no LEFT JOIN s o ON o.spb_no = t.ref`

type transferRow struct {
	id, budiv     int64
	tgl, spb, ref string
	jjg           int64
	brd           float64
	jjgOri        int64
	brdOri        float64
	jjgSisa       int64
	brdSisa       float64
	nTujuan       int64
	tglTujuan     string
	nettoTujuan   *float64
	detailTujuan  bool
	nAsal         int64
	tglAsal       string
	nettoAsal     *float64
	detailAsal    bool
}

func (Transfer) Run(ctx context.Context, tx pgx.Tx, u *route.Unit, p Params) (*Result, error) {
	rows, err := tx.Query(ctx, transferSQL, p.DivisionIDs(u), p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02"), u.DivisionIDs())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var raw []transferRow
	for rows.Next() {
		var x transferRow
		if err := rows.Scan(&x.id, &x.budiv, &x.tgl, &x.spb, &x.ref, &x.jjg, &x.brd, &x.jjgOri, &x.brdOri, &x.jjgSisa, &x.brdSisa,
			&x.nTujuan, &x.tglTujuan, &x.nettoTujuan, &x.detailTujuan, &x.nAsal, &x.tglAsal, &x.nettoAsal, &x.detailAsal); err != nil {
			return nil, err
		}
		raw = append(raw, x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return transferResult(u, raw), nil
}

var transferCols = []Column{
	{ID: "afdeling", Label: "Afdeling", Type: "text"},
	{ID: "tgl", Label: "Tanggal", Type: "date"},
	{ID: "transfer", Label: "Transfer", Type: "text"},
	{ID: "reference_spb", Label: "Asal (Referensi)", Type: "text"},
	{ID: "tgl_spb_asal", Label: "Tgl SPB Asal", Type: "date"},
	{ID: "netto_asal", Label: "Netto Asal", Type: "num", Unit: "kg", Decimals: 2},
	{ID: "spb_no", Label: "SPB Tujuan", Type: "text"},
	{ID: "tgl_spb_tujuan", Label: "Tgl SPB Tujuan", Type: "date"},
	{ID: "netto_tujuan", Label: "Netto Tujuan", Type: "num", Unit: "kg", Decimals: 2},
	{ID: "transfer_n", Label: "Transfer", Type: "int", Sum: true},
	{ID: "janjang_ori", Label: "Janjang Awal", Type: "int", Sum: true},
	{ID: "janjang", Label: "Janjang Dipindah", Type: "int", Sum: true},
	{ID: "janjang_sisa", Label: "Janjang Sisa", Type: "int", Sum: true},
	{ID: "brondolan_ori", Label: "Brondolan Awal", Type: "num", Unit: "kg", Decimals: 2, Sum: true},
	{ID: "brondolan", Label: "Brondolan Dipindah", Type: "num", Unit: "kg", Decimals: 2, Sum: true},
	{ID: "brondolan_sisa", Label: "Brondolan Sisa", Type: "num", Unit: "kg", Decimals: 2, Sum: true},
	{ID: "tanda", Label: "Tanda", Type: "text"},
}

// transferResult labels and checks the transfers (separate from SQL for tests).
func transferResult(u *route.Unit, raw []transferRow) *Result {
	count := map[string]int{}
	out := make([]Row, 0, len(raw))
	// A number on several headers: the header with details is the real one (DOPIMS: the others are copies without
	// details); its date and netto are shown. Without details on any, the earliest date and no netto.
	spb := func(n int64, tgl string, netto *float64, detail bool, side string, flags *[]string) (any, any) {
		switch {
		case n == 0:
			*flags = append(*flags, "SPB "+side+" TIDAK DITEMUKAN")
			return nil, nil
		case n > 1:
			*flags = append(*flags, "SPB "+side+" GANDA")
			if !detail {
				return tgl, nil
			}
		}
		if netto == nil {
			return tgl, nil
		}
		return tgl, Round(*netto, 6)
	}
	for _, x := range raw {
		afdKey := strconv.FormatInt(x.budiv, 10)
		afd := "#" + afdKey
		if d, ok := u.Division(x.budiv); ok && d.Code != "" {
			afd = d.Code
		}
		var flags []string
		if x.jjgOri != x.jjg+x.jjgSisa || abs(x.brdOri-(x.brd+x.brdSisa)) > 0.0005 {
			flags = append(flags, "TIDAK KONSISTEN")
		}
		tglAsal, nettoAsal := spb(x.nAsal, x.tglAsal, x.nettoAsal, x.detailAsal, "ASAL", &flags)
		tglTujuan, nettoTujuan := spb(x.nTujuan, x.tglTujuan, x.nettoTujuan, x.detailTujuan, "TUJUAN", &flags)
		for _, f := range flags {
			count[f]++
		}
		ref := x.ref
		if ref == "" {
			ref = "–"
		}
		out = append(out, Row{"afdeling": afd, "afdeling_id": afdKey, "tgl": x.tgl, "tgl_id": afdKey + "|" + x.tgl,
			"transfer": ref + " → " + x.spb, "transfer_id": strconv.FormatInt(x.id, 10),
			"reference_spb": x.ref, "tgl_spb_asal": tglAsal, "netto_asal": nettoAsal, "spb_no": x.spb, "tgl_spb_tujuan": tglTujuan, "netto_tujuan": nettoTujuan,
			"transfer_n": int64(1), "janjang_ori": x.jjgOri, "janjang": x.jjg, "janjang_sisa": x.jjgSisa,
			"brondolan_ori": Round(x.brdOri, 6), "brondolan": Round(x.brd, 6), "brondolan_sisa": Round(x.brdSisa, 6), "tanda": strings.Join(flags, ", ")})
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		for _, k := range []string{"afdeling", "tgl", "spb_no", "reference_spb", "transfer_id"} {
			if a[k] != b[k] {
				return a[k].(string) < b[k].(string)
			}
		}
		return false
	})
	total, groups := Totals(transferCols, out, "afdeling_id", "afdeling")
	notes := []string{"Satu baris per transfer. Konsisten bila jumlah awal = dipindah + sisa. SPB asal dan tujuan dicari di header SPB BU ini menurut nomornya; nomor yang dipakai lebih dari satu header SPB ditandai GANDA; yang ditampilkan header yang punya detail, atau bila tidak ada, tanggal paling awal tanpa netto."}
	var fl []string
	for _, k := range []string{"TIDAK KONSISTEN", "SPB ASAL TIDAK DITEMUKAN", "SPB ASAL GANDA", "SPB TUJUAN TIDAK DITEMUKAN", "SPB TUJUAN GANDA"} {
		if count[k] > 0 {
			fl = append(fl, fmt.Sprintf("%d %s", count[k], k))
		}
	}
	if len(fl) > 0 {
		notes = append(notes, "Bertanda: "+strings.Join(fl, ", ")+".")
	}
	if len(out) == 0 {
		notes = append(notes, "Tidak ada transfer pada periode ini.")
	}
	return &Result{Columns: transferCols, Rows: out, Groups: groups, Total: total, Notes: notes, Drill: []string{"afdeling", "tgl", "transfer"}}
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}
