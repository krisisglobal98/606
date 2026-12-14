package report

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"dod/gate/internal/route"
)

// Rawat: Pemeliharaan per Blok, one row per block × activity of the PERAWATAN module in the period. Definition
// from DOPIMS (11 Dec 2026):
//   - trx_blockactivity, modul_name PERAWATAN, is_deleted = false, afdeling of the BU, transdate in the period;
//   - days worked, first and last day, Σhectare, Σqty (unit differs per activity);
//   - HK (owner 14 Dec 2026, one HK definition for every report): Σ qty of the upah lines of Keuangan.tr_costallocation
//     (sourcetype EM, reference_no 'UPFF …') of the block (code after ' - ' in targetcode) and jobcode in the period;
//   - rotasi = ha ÷ planted hectares of the block (how many times the block was covered in the period);
//   - material: trx_progress_material (is_deleted = false) of the distinct progress headers of those rows (one header
//     never spans two block × activity pairs), per item_code, named from mst_material_oracle;
//   - afdeling of the block from the master (ms_block.businessunitdivision_id), as decided for block H29.
type Rawat struct{}

func (Rawat) ID() string     { return "pemeliharaan-blok" }
func (Rawat) Name() string   { return "Pemeliharaan per Blok" }
func (Rawat) Module() string { return "Perawatan" }
func (Rawat) Description() string {
	return "Pekerjaan perawatan per blok dan kegiatan: hari kerja, luas, volume, HK, rotasi (berapa kali blok tercakup) dan bahan yang dipakai."
}
func (Rawat) MaxDays() int { return 92 }

func (Rawat) Needs() []Need {
	return []Need{
		{"FieldOperation", "trx_blockactivity", []string{"transdate", "businessunitdivision_id", "block_id", "activitycode_id", "activitycode_code", "activitycode_name", "modul_name", "hectare", "qty", "employee_workinfo_id", "progressheader_id", "is_deleted"}},
		{"FieldOperation", "trx_progress_material", []string{"progress_header_id", "item_code", "amount", "is_deleted"}},
		{"Keuangan", "tr_costallocation", []string{"businessunit_id", "tanggal", "sourcetype", "targetcode", "jobcode_id", "reference_no", "qty", "is_deleted"}},
	}
}

// rawatSQL: $1 afdeling ids, $2 first day, $3 day after the last.
const rawatSQL = `WITH b AS (
  SELECT b.transdate::date AS tgl, b.businessunitdivision_id AS budiv, b.block_id, b.activitycode_id AS act,
         b.activitycode_code AS code, b.activitycode_name AS name, b.hectare, b.qty, b.employee_workinfo_id AS emp, b.progressheader_id AS ph
  FROM "FieldOperation".trx_blockactivity b
  WHERE b.is_deleted = false AND b.businessunitdivision_id = ANY($1::bigint[]) AND b.transdate >= $2::date AND b.transdate < $3::date
    AND upper(b.modul_name) = 'PERAWATAN'
), g AS (
  SELECT block_id, act, max(budiv) AS budiv, max(code) AS code, max(name) AS name, count(DISTINCT tgl) AS hari,
         min(tgl) AS awal, max(tgl) AS akhir, COALESCE(sum(hectare), 0) AS ha, COALESCE(sum(qty), 0) AS qty
  FROM b GROUP BY 1, 2
), m AS (
  SELECT x.block_id, x.act, jsonb_object_agg(x.item, x.amt) AS bahan
  FROM (SELECT p.block_id, p.act, pm.item_code AS item, sum(pm.amount) AS amt
        FROM (SELECT DISTINCT block_id, act, ph FROM b WHERE ph IS NOT NULL) p
        JOIN "FieldOperation".trx_progress_material pm ON pm.progress_header_id = p.ph AND pm.is_deleted = false
        WHERE pm.item_code IS NOT NULL GROUP BY 1, 2, 3) x
  GROUP BY 1, 2
)
SELECT g.block_id, g.act, g.budiv, COALESCE(g.code, ''), COALESCE(g.name, ''), g.hari, to_char(g.awal, 'YYYY-MM-DD'), to_char(g.akhir, 'YYYY-MM-DD'),
       g.ha::float8, g.qty::float8, COALESCE(m.bahan, '{}'::jsonb)::text
FROM g LEFT JOIN m ON m.block_id IS NOT DISTINCT FROM g.block_id AND m.act IS NOT DISTINCT FROM g.act`

type rawatRow struct {
	block, act  *int64
	budiv       int64
	code, name  string
	hari        int64
	awal, akhir string
	ha, qty     float64
	hk          float64
	bahan       map[string]float64
}

func (r Rawat) Run(ctx context.Context, tx pgx.Tx, u *route.Unit, p Params) (*Result, error) {
	rows, err := tx.Query(ctx, rawatSQL, p.DivisionIDs(u), p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	var raw []rawatRow
	for rows.Next() {
		var x rawatRow
		var bahan string
		if err := rows.Scan(&x.block, &x.act, &x.budiv, &x.code, &x.name, &x.hari, &x.awal, &x.akhir, &x.ha, &x.qty, &bahan); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(bahan), &x.bahan); err != nil {
			return nil, fmt.Errorf("bahan: %w", err)
		}
		raw = append(raw, x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// HK: upah lines per block code × jobcode, given to the row of that block and activity.
	q, err := tx.Query(ctx, `SELECT upper(btrim(split_part(c.targetcode, ' - ', 2))), c.jobcode_id, COALESCE(sum(c.qty), 0)::float8
FROM "Keuangan".tr_costallocation c
WHERE c.businessunit_id = $1::bigint AND c.sourcetype = 'EM' AND c.is_deleted = false AND c.tanggal >= $2::date AND c.tanggal < $3::date
  AND c.reference_no LIKE 'UPFF %'
GROUP BY 1, 2`, u.ID, p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	hk := map[string]float64{}
	for q.Next() {
		var code string
		var job *int64
		var v float64
		if err := q.Scan(&code, &job, &v); err != nil {
			q.Close()
			return nil, err
		}
		hk[code+"|"+strconv.FormatInt(deref(job), 10)] += v
	}
	q.Close()
	if err := q.Err(); err != nil {
		return nil, err
	}
	for i := range raw {
		if raw[i].block == nil {
			continue
		}
		if b, ok := u.Blocks[*raw[i].block]; ok {
			raw[i].hk = hk[strings.ToUpper(strings.TrimSpace(b.Code))+"|"+strconv.FormatInt(deref(raw[i].act), 10)]
		}
	}
	return rawatResult(u, raw), nil
}

// rawatResult labels the rows, adds a column per material used and sums (separate from SQL for tests).
func rawatResult(u *route.Unit, raw []rawatRow) *Result {
	items := map[string]bool{}
	for _, x := range raw {
		for k := range x.bahan {
			items[k] = true
		}
	}
	codes := make([]string, 0, len(items))
	for k := range items {
		codes = append(codes, k)
	}
	label := func(code string) (string, string) {
		if m, ok := u.Materials[code]; ok && m.Name != "" {
			return m.Name, strings.ToLower(m.UOM)
		}
		return code, ""
	}
	sort.Slice(codes, func(i, j int) bool {
		a, _ := label(codes[i])
		b, _ := label(codes[j])
		return a < b
	})
	bahanID := func(code string) string { return "bahan_" + code }

	cols := []Column{
		{ID: "afdeling", Label: "Afdeling", Type: "text"},
		{ID: "blok", Label: "Blok", Type: "text"},
		{ID: "kegiatan", Label: "Kegiatan", Type: "text"},
		{ID: "luas_blok_ha", Label: "Luas Blok", Type: "num", Unit: "ha", Decimals: 2},
		{ID: "hari", Label: "Hari Kerja", Type: "int", Sum: true},
		{ID: "tgl_awal", Label: "Pertama", Type: "date"},
		{ID: "tgl_akhir", Label: "Terakhir", Type: "date"},
		{ID: "ha", Label: "Luas Dikerjakan", Type: "num", Unit: "ha", Decimals: 2, Sum: true},
		{ID: "rotasi", Label: "Rotasi", Type: "num", Unit: "×", Decimals: 2},
		{ID: "qty", Label: "Volume", Type: "num", Decimals: 2},
		{ID: "hk", Label: "HK", Type: "num", Decimals: 2, Sum: true},
		{ID: "ha_per_hk", Label: "Ha per HK", Type: "num", Unit: "ha", Decimals: 2, Num: "ha", Den: "hk", Scale: 1},
	}
	for _, c := range codes {
		name, unit := label(c)
		cols = append(cols, Column{ID: bahanID(c), Label: name, Type: "num", Unit: unit, Decimals: 2, Sum: true})
	}

	out := make([]Row, 0, len(raw))
	noBlock, withBahan := 0, 0
	for _, x := range raw {
		blokKey, blok := "", "–"
		var luas float64
		budiv := x.budiv
		if x.block != nil {
			blokKey = strconv.FormatInt(*x.block, 10)
			blok = "#" + blokKey
			if b, ok := u.Blocks[*x.block]; ok {
				if b.Code != "" {
					blok = b.Code
				}
				luas = b.PlantedHa
				if b.DivisionID != 0 {
					budiv = b.DivisionID
				}
			} else {
				noBlock++
			}
		}
		afdKey := strconv.FormatInt(budiv, 10)
		afd := "#" + afdKey
		if d, ok := u.Division(budiv); ok && d.Code != "" {
			afd = d.Code
		}
		actKey := ""
		if x.act != nil {
			actKey = strconv.FormatInt(*x.act, 10)
		}
		keg := strings.TrimSpace(x.code + " " + x.name)
		if keg == "" {
			keg = "#" + actKey
		}
		row := Row{"afdeling": afd, "afdeling_id": afdKey, "blok": blok, "blok_id": blokKey, "kegiatan": keg, "kegiatan_id": actKey,
			"kode": x.code, "luas_blok_ha": nil, "hari": x.hari, "tgl_awal": x.awal, "tgl_akhir": x.akhir,
			"ha": Round(x.ha, 6), "rotasi": nil, "qty": Round(x.qty, 6), "hk": Round(x.hk, 6), "ha_per_hk": ratio(x.ha, x.hk)}
		if luas > 0 {
			row["luas_blok_ha"] = Round(luas, 6)
			row["rotasi"] = Round(x.ha/luas, 6)
		}
		var total float64
		for _, c := range codes {
			v, ok := x.bahan[c]
			if ok {
				row[bahanID(c)] = Round(v, 6)
				total += v
			} else {
				row[bahanID(c)] = nil
			}
		}
		row["n_bahan"] = int64(len(x.bahan))
		row["_bahan_total"] = Round(total, 6)
		if len(x.bahan) > 0 {
			withBahan++
		}
		out = append(out, row)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		for _, k := range []string{"afdeling", "blok", "kegiatan"} {
			if a[k] != b[k] {
				return a[k].(string) < b[k].(string)
			}
		}
		return false
	})
	total, groups := Totals(cols, out, "afdeling_id", "afdeling")
	per := func(t Row) { t["ha_per_hk"] = ratio(asFloat(t["ha"]), asFloat(t["hk"])) }
	per(total)
	for i := range groups {
		per(groups[i].Total)
	}
	notes := []string{"Rotasi = luas dikerjakan ÷ luas blok dalam periode. Volume memakai satuan kegiatannya, jadi tidak dijumlahkan di subtotal. HK = HK baris upah alokasi BKM DOPIMS untuk blok dan kegiatan itu (sama dengan Aktivitas Harian dan HK & Fisik per Blok); HK 0 = BKM belum diposting ke alokasi biaya."}
	if withBahan > 0 {
		notes = append(notes, fmt.Sprintf("%s baris memakai bahan; jumlah bahan per item dalam satuannya.", thousands(int64(withBahan))))
	}
	if u.MaterialsErr != "" && len(codes) > 0 {
		notes = append(notes, "Nama bahan belum bisa dibaca (ditampilkan kodenya): "+u.MaterialsErr)
	}
	if noBlock > 0 {
		notes = append(notes, fmt.Sprintf("%d baris dengan blok yang tidak ada di master: luas blok dan rotasi kosong.", noBlock))
	}
	return &Result{Columns: cols, Rows: out, Groups: groups, Total: total, Notes: notes, Drill: []string{"afdeling", "blok", "kegiatan"}}
}
