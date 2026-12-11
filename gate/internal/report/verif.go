package report

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"dod/gate/internal/route"
)

// Verif: Outstanding Verifikasi Pekerjaan, one row per work progress (trx_progress_header) with at least one detail
// not verified. Definition from DOPIMS (11 Dec 2026), following DOPIMS' own rule (GetHarvestActivityQueryHandler):
//   - a detail is verified when trx_progress_detail.is_verified is true, or when it is NULL and the header already
//     has a block activity (the BKM is made at verification); is_verified = false alone is never set in practice;
//   - progress header and detail is_deleted = false, afdeling of the BU, transdate in the period;
//   - umur = last day of the period − progress date (a stable reference, also for the DOPIMS diff);
//   - delegasi aktif: trx_verification_delegate of the afdeling (is_deleted = false, is_active) whose start–end
//     covers the progress date.
//
// Flag: UMUR > n HARI (n = UmurDays, DOD_GATE_VERIF_UMUR_DAYS, default 3).
type Verif struct {
	UmurDays int
}

func (Verif) ID() string     { return "outstanding-verifikasi" }
func (Verif) Name() string   { return "Outstanding Verifikasi Pekerjaan" }
func (Verif) Module() string { return "Perawatan" }
func (Verif) Description() string {
	return "Progres kerja yang belum diverifikasi (belum menjadi BKM): tanggal, blok, kegiatan, luas, volume, umur dan delegasi verifikator yang aktif."
}
func (Verif) MaxDays() int { return 92 }

func (Verif) Needs() []Need {
	return []Need{
		{"FieldOperation", "trx_progress_header", []string{"id", "businessunitdivision_id", "transdate", "block_id", "activitycode_id", "is_deleted"}},
		{"FieldOperation", "trx_progress_detail", []string{"progressheader_id", "hectare", "qty", "is_verified", "is_deleted"}},
		{"FieldOperation", "trx_blockactivity", []string{"progressheader_id", "businessunitdivision_id", "activitycode_id", "activitycode_code", "activitycode_name", "modul_id", "modul_name", "transdate", "is_deleted"}},
		{"FieldOperation", "trx_verification_delegate", []string{"businessunitdivision_id", "start_date", "end_date", "is_active", "is_deleted"}},
	}
}

// verifSQL: $1 afdeling ids, $2 first day, $3 day after the last.
const verifSQL = `WITH ph AS (
  SELECT p.id, p.businessunitdivision_id AS budiv, p.transdate::date AS tgl, p.block_id,
         CASE WHEN p.activitycode_id ~ '^[0-9]+$' THEN p.activitycode_id::bigint END AS act, COALESCE(p.activitycode_id, '') AS act_text
  FROM "FieldOperation".trx_progress_header p
  WHERE p.is_deleted = false AND p.businessunitdivision_id = ANY($1::bigint[]) AND p.transdate >= $2::date AND p.transdate < $3::date
), bkm AS (
  SELECT DISTINCT b.progressheader_id AS id FROM "FieldOperation".trx_blockactivity b
  WHERE b.is_deleted = false AND b.progressheader_id IN (SELECT id FROM ph)
), d AS (
  SELECT ph.id, count(*) AS n, count(*) FILTER (WHERE NOT COALESCE(pd.is_verified, bkm.id IS NOT NULL)) AS belum,
         COALESCE(sum(pd.hectare), 0) AS ha, COALESCE(sum(pd.qty), 0) AS qty
  FROM ph JOIN "FieldOperation".trx_progress_detail pd ON pd.progressheader_id = ph.id AND pd.is_deleted = false
  LEFT JOIN bkm ON bkm.id = ph.id
  GROUP BY 1
)
SELECT ph.id, ph.budiv, to_char(ph.tgl, 'YYYY-MM-DD'), ph.block_id, ph.act, ph.act_text, d.n, d.belum, d.ha::float8, d.qty::float8,
       (SELECT count(*) FROM "FieldOperation".trx_verification_delegate v
        WHERE v.is_deleted = false AND COALESCE(v.is_active, false) AND v.businessunitdivision_id = ph.budiv
          AND ph.tgl BETWEEN v.start_date AND v.end_date)
FROM ph JOIN d ON d.id = ph.id
WHERE d.belum > 0`

type verifRow struct {
	id, budiv  int64
	tgl        string
	block, act *int64
	actText    string
	n, belum   int64
	ha, qty    float64
	delegasi   int64
}

func (r Verif) Run(ctx context.Context, tx pgx.Tx, u *route.Unit, p Params) (*Result, error) {
	divs := p.DivisionIDs(u)
	rows, err := tx.Query(ctx, verifSQL, divs, p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	var raw []verifRow
	acts := map[int64]bool{}
	for rows.Next() {
		var x verifRow
		if err := rows.Scan(&x.id, &x.budiv, &x.tgl, &x.block, &x.act, &x.actText, &x.n, &x.belum, &x.ha, &x.qty, &x.delegasi); err != nil {
			return nil, err
		}
		raw = append(raw, x)
		if x.act != nil {
			acts[*x.act] = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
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
	limit := r.UmurDays
	if limit <= 0 {
		limit = 3
	}
	return verifResult(u, raw, names, p.To, limit), nil
}

var verifCols = []Column{
	{ID: "afdeling", Label: "Afdeling", Type: "text"},
	{ID: "tgl", Label: "Tanggal", Type: "date"},
	{ID: "progress_id", Label: "Progress (id)", Type: "text"},
	{ID: "blok", Label: "Blok", Type: "text"},
	{ID: "kegiatan", Label: "Kegiatan", Type: "text"},
	{ID: "progress", Label: "Progress", Type: "int", Sum: true},
	{ID: "n_detail", Label: "Detail", Type: "int", Sum: true},
	{ID: "detail_belum", Label: "Detail Belum Verifikasi", Type: "int", Sum: true},
	{ID: "ha", Label: "Luas", Type: "num", Unit: "ha", Decimals: 2, Sum: true},
	{ID: "qty", Label: "Volume", Type: "num", Decimals: 2},
	{ID: "umur_hari", Label: "Umur", Type: "int", Unit: "hari"},
	{ID: "delegasi_aktif", Label: "Delegasi Aktif", Type: "int"},
	{ID: "tanda", Label: "Tanda", Type: "text"},
}

// verifResult labels, ages and flags the outstanding progress (separate from SQL for tests). ref: the day ages are
// counted to (last day of the period).
func verifResult(u *route.Unit, raw []verifRow, names map[int64]rkhName, ref time.Time, limit int) *Result {
	out := make([]Row, 0, len(raw))
	label := fmt.Sprintf("UMUR > %d HARI", limit)
	old := 0
	refDay := time.Date(ref.Year(), ref.Month(), ref.Day(), 0, 0, 0, 0, time.UTC)
	for _, x := range raw {
		afdKey := strconv.FormatInt(x.budiv, 10)
		afd := "#" + afdKey
		if d, ok := u.Division(x.budiv); ok && d.Code != "" {
			afd = d.Code
		}
		blokKey, blok := "", "–"
		if x.block != nil {
			blokKey = strconv.FormatInt(*x.block, 10)
			blok = "#" + blokKey
			if b, ok := u.Blocks[*x.block]; ok && b.Code != "" {
				blok = b.Code
			}
		}
		keg := "–"
		if x.actText != "" {
			keg = "#" + x.actText
		}
		if x.act != nil {
			if nm, ok := names[*x.act]; ok && strings.TrimSpace(nm.code+nm.name) != "" {
				keg = strings.TrimSpace(nm.code + " " + nm.name)
			}
		}
		umur := int64(0)
		if t, err := time.Parse("2006-01-02", x.tgl); err == nil {
			umur = int64(refDay.Sub(t).Hours() / 24)
		}
		row := Row{"afdeling": afd, "afdeling_id": afdKey, "tgl": x.tgl, "progress_id": strconv.FormatInt(x.id, 10), "blok": blok, "blok_id": blokKey,
			"kegiatan": keg, "activitycode_id": x.actText, "progress": int64(1), "n_detail": x.n, "detail_belum": x.belum,
			"ha": Round(x.ha, 6), "qty": Round(x.qty, 6), "umur_hari": umur, "delegasi_aktif": x.delegasi, "tanda": ""}
		if umur > int64(limit) {
			row["tanda"] = label
			old++
		}
		out = append(out, row)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		for _, k := range []string{"afdeling", "tgl", "blok", "progress_id"} {
			if a[k] != b[k] {
				return a[k].(string) < b[k].(string)
			}
		}
		return false
	})
	total, groups := Totals(verifCols, out, "afdeling_id", "afdeling")
	notes := []string{fmt.Sprintf("Progres dianggap terverifikasi bila is_verified bernilai benar, atau kosong tetapi BKM-nya sudah terbentuk (aturan DOPIMS). Umur dihitung sampai %s (akhir periode).", refDay.Format("2006-01-02"))}
	if len(out) == 0 {
		notes = append(notes, "Tidak ada pekerjaan yang menunggu verifikasi pada periode ini.")
	} else if old > 0 {
		notes = append(notes, fmt.Sprintf("%s progres menunggu verifikasi lebih dari %d hari.", thousands(int64(old)), limit))
	}
	return &Result{Columns: verifCols, Rows: out, Groups: groups, Total: total, Notes: notes, Drill: []string{"afdeling", "tgl", "progress_id"}}
}
