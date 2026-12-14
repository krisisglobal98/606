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

// HKFisik: HK & Fisik per Blok (owner request 14 Dec 2026, from the users' MonitoringTenagaKerja / FisikPerAfd;
// sources from DOPIMS the same day). One row per block × jobcode, for the period and "s.d." (1 January of the
// period's year to the period's last day):
//   - fisik: Σ FieldOperation.trx_progress_detail hectare and qty of the progress headers (the stored BKM physical
//     result per block; trx_blockactivity repeats it per worker, so it is not summed);
//   - HK: Σ qty of the upah lines of Keuangan.tr_costallocation (sourcetype EM, reference_no 'UPFF …'), block =
//     the part of targetcode after ' - ', jobcode = jobcode_id (the rule of Alokasi TK);
//   - luas blok: ms_block planted hectares (master).
//
// The variant Janjang Kosong keeps only jobcodes 1013005 / 1013006 (penaburan / pengangkutan pupuk organik janjang
// kosong), without qty (its unit is not confirmed; owner decision).
type hkFisik struct {
	id, name, desc string
	// codes: only these jobcodes (nil = all); noQty: qty not shown.
	codes []string
	noQty bool
}

func HKFisik() Report {
	return hkFisik{id: "hkfisik", name: "HK & Fisik per Blok",
		desc: "Per blok dan pekerjaan: luas dan volume hasil kerja BKM serta HK dari alokasi upah, periode ini dan s.d. periode ini sejak awal tahun."}
}

func HKFisikJanjangKosong() Report {
	return hkFisik{id: "hkfisikjjk", name: "HK & Fisik per Blok: Janjang Kosong", codes: []string{"1013005", "1013006"}, noQty: true,
		desc: "Aplikasi janjang kosong (penaburan dan pengangkutan pupuk organik janjang kosong) per blok: luas dan HK, periode ini dan s.d. periode ini sejak awal tahun."}
}

func (h hkFisik) ID() string          { return h.id }
func (h hkFisik) Name() string        { return h.name }
func (hkFisik) Module() string        { return "BKM" }
func (h hkFisik) Description() string { return h.desc }
func (hkFisik) MaxDays() int          { return 366 }

func (hkFisik) Needs() []Need {
	return []Need{
		{"FieldOperation", "trx_progress_header", []string{"id", "businessunitdivision_id", "block_id", "activitycode_id", "transdate", "is_deleted"}},
		{"FieldOperation", "trx_progress_detail", []string{"progressheader_id", "hectare", "qty", "is_deleted"}},
		{"Keuangan", "tr_costallocation", []string{"businessunit_id", "tanggal", "sourcetype", "targetcode", "jobcode_id", "reference_no", "qty", "is_deleted"}},
	}
}

// One block × jobcode.
type hfKey struct {
	block int64
	job   int64
}
type hfVal struct {
	ha, qty, hk, haSD, qtySD, hkSD float64
}

func (h hkFisik) Run(ctx context.Context, tx pgx.Tx, u *route.Unit, p Params) (*Result, error) {
	if p.From.Year() != p.To.Year() {
		return nil, &DisabledError{Msg: "Pilih periode di dalam satu tahun (kolom s.d. dihitung sejak 1 Januari)."}
	}
	if u.JobCodesErr != "" && h.codes != nil {
		return nil, &DisabledError{Msg: "Laporan ini belum bisa dijalankan: " + u.JobCodesErr}
	}
	yearStart := time.Date(p.From.Year(), 1, 1, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
	from, to := p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02")
	var jobs []int64 // nil = every jobcode
	if h.codes != nil {
		jobs = []int64{}
		for id, c := range u.JobCodes {
			for _, want := range h.codes {
				if strings.TrimSpace(c) == want {
					jobs = append(jobs, id)
				}
			}
		}
	}
	allowed := map[int64]bool{}
	for _, d := range p.DivisionIDs(u) {
		allowed[d] = true
	}
	blockByCode := map[string]route.Block{}
	for _, b := range u.Blocks {
		if !b.Deleted || blockByCode[strings.ToUpper(strings.TrimSpace(b.Code))].ID == 0 {
			blockByCode[strings.ToUpper(strings.TrimSpace(b.Code))] = b
		}
	}
	acc := map[hfKey]*hfVal{}
	get := func(k hfKey) *hfVal {
		if acc[k] == nil {
			acc[k] = &hfVal{}
		}
		return acc[k]
	}

	// Fisik: progress results of the BU's afdeling. activitycode_id of the header is the ms_jobcode id as text
	// (DOPIMS): compared as text, never cast.
	var jobText []string
	if jobs != nil {
		jobText = []string{}
		for _, j := range jobs {
			jobText = append(jobText, strconv.FormatInt(j, 10))
		}
	}
	rows, err := tx.Query(ctx, `SELECT h.block_id, btrim(h.activitycode_id), h.transdate >= $2::date, COALESCE(sum(d.hectare), 0)::float8, COALESCE(sum(d.qty), 0)::float8
FROM "FieldOperation".trx_progress_header h
JOIN "FieldOperation".trx_progress_detail d ON d.progressheader_id = h.id AND d.is_deleted = false
WHERE h.is_deleted = false AND h.businessunitdivision_id = ANY($1::bigint[]) AND h.transdate >= $4::date AND h.transdate < $3::date
  AND ($5::text[] IS NULL OR h.activitycode_id = ANY($5::text[]))
GROUP BY 1, 2, 3`, p.DivisionIDs(u), from, to, yearStart, jobText)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var block *int64
		var job *string
		var inPeriod bool
		var ha, qty float64
		if err := rows.Scan(&block, &job, &inPeriod, &ha, &qty); err != nil {
			rows.Close()
			return nil, err
		}
		var jobID int64
		if job != nil {
			jobID, _ = strconv.ParseInt(*job, 10, 64) // a non-numeric id is shown as #0
		}
		k := hfKey{deref(block), jobID}
		v := get(k)
		v.haSD += ha
		v.qtySD += qty
		if inPeriod {
			v.ha += ha
			v.qty += qty
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// HK: upah lines per block code × jobcode; the block's afdeling from the master decides whether it belongs.
	rows, err = tx.Query(ctx, `SELECT upper(btrim(split_part(c.targetcode, ' - ', 2))), c.jobcode_id, c.tanggal >= $2::date, COALESCE(sum(c.qty), 0)::float8
FROM "Keuangan".tr_costallocation c
WHERE c.businessunit_id = $1::bigint AND c.sourcetype = 'EM' AND c.is_deleted = false AND c.tanggal >= $4::date AND c.tanggal < $3::date
  AND c.reference_no LIKE 'UPFF %' AND ($5::bigint[] IS NULL OR c.jobcode_id = ANY($5::bigint[]))
GROUP BY 1, 2, 3`, u.ID, from, to, yearStart, jobs)
	if err != nil {
		return nil, err
	}
	unknown := 0.0
	for rows.Next() {
		var code string
		var job *int64
		var inPeriod bool
		var hk float64
		if err := rows.Scan(&code, &job, &inPeriod, &hk); err != nil {
			rows.Close()
			return nil, err
		}
		b, ok := blockByCode[code]
		if !ok {
			if inPeriod && len(p.Only) == 0 && p.Division == 0 {
				unknown += hk
			}
			continue
		}
		if !allowed[b.DivisionID] {
			continue
		}
		v := get(hfKey{b.ID, deref(job)})
		v.hkSD += hk
		if inPeriod {
			v.hk += hk
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return h.result(u, acc, unknown), nil
}

func deref(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

// result builds the rows (separate from SQL for tests).
func (h hkFisik) result(u *route.Unit, acc map[hfKey]*hfVal, unknownHK float64) *Result {
	cols := []Column{ct("afdeling", "Afdeling"), ct("blok", "Blok"), cv("luas_blok", "Luas Blok", "ha"), ct("pekerjaan", "Pekerjaan"),
		cn("ha", "Luas Dikerjakan", "ha")}
	if !h.noQty {
		cols = append(cols, cn("qty", "Qty", ""))
	}
	cols = append(cols, cn("hk", "HK", "HK"), cn("ha_sd", "Luas s.d.", "ha"))
	if !h.noQty {
		cols = append(cols, cn("qty_sd", "Qty s.d.", ""))
	}
	cols = append(cols, cn("hk_sd", "HK s.d.", "HK"))

	out := []Row{}
	for k, v := range acc {
		r := Row{"blok": blockCode(u, k.block), "pekerjaan": jobLabel(u, k.job), "ha": Round(v.ha, 6), "hk": Round(v.hk, 6),
			"ha_sd": Round(v.haSD, 6), "hk_sd": Round(v.hkSD, 6)}
		if !h.noQty {
			r["qty"], r["qty_sd"] = Round(v.qty, 6), Round(v.qtySD, 6)
		}
		var budiv int64
		if b, ok := u.Blocks[k.block]; ok {
			budiv = b.DivisionID
			r["luas_blok"] = b.PlantedHa
		}
		r["afdeling"], r["afdeling_id"] = budivCode(u, budiv), itoa(budiv)
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		for _, f := range []string{"afdeling", "blok", "pekerjaan"} {
			if a, b := out[i][f].(string), out[j][f].(string); a != b {
				return a < b
			}
		}
		return false
	})
	total, groups := Totals(cols, out, "afdeling_id", "afdeling")
	notes := []string{
		"Luas dan qty: hasil kerja BKM DOPIMS (progress) per blok dan pekerjaan. HK: baris upah alokasi BKM DOPIMS untuk blok dan pekerjaan itu. s.d. = sejak 1 Januari sampai akhir periode.",
	}
	if !h.noQty {
		notes = append(notes, "Qty dalam satuan masing-masing pekerjaan: jumlah qty antar pekerjaan tidak bermakna.")
	}
	if unknownHK > 0 {
		notes = append(notes, fmt.Sprintf("%.2f HK alokasi upah pada periode ini menunjuk kode blok yang tidak ada di master BU ini dan tidak ditampilkan.", unknownHK))
	}
	return &Result{Columns: cols, Rows: out, Groups: groups, Total: total, Notes: notes, Drill: []string{"afdeling", "blok", "pekerjaan"}}
}
