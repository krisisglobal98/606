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

// Kelengkapan: Kelengkapan Input Harian (lingkup panen). One row per (afdeling, working day): the number of
// non-deleted rows in trx_harvest (transdate), trx_spb_header (spb_date) and trx_taksasi_header (transdate).
// Working days are Monday–Saturday minus ms_holiday of the BU or national (owner, 10 Dec 2026). An afdeling counts
// when it has at least one active block in ms_block or any input in the period (owner, 10 Dec 2026: office, workshop
// and other non-harvest afdeling drop out, input is never hidden); a zero is flagged KOSONG.
type Kelengkapan struct{}

func (Kelengkapan) ID() string     { return "kelengkapan-input" }
func (Kelengkapan) Name() string   { return "Kelengkapan Input Harian" }
func (Kelengkapan) Module() string { return "Panen" }
func (Kelengkapan) Description() string {
	return "Jumlah input panen, SPB dan taksasi per afdeling per hari kerja (Senin–Sabtu, tanpa hari libur); input kosong ditandai."
}
func (Kelengkapan) MaxDays() int { return 92 }

func (Kelengkapan) Needs() []Need {
	return []Need{
		{"FieldOperation", "trx_harvest", []string{"id", "transdate", "businessunitdivision_id", "block_id", "is_deleted"}},
		{"FieldOperation", "trx_spb_header", []string{"id", "spb_date", "businessunitdivision_id", "is_deleted"}},
		{"FieldOperation", "trx_spb_detail", []string{"spbheader_id", "harvest_id", "janjang_qty", "is_deleted"}},
		{"FieldOperation", "trx_taksasi_header", []string{"transdate", "businessunitdivision_id", "block_id", "is_deleted"}},
	}
}

// Each source counted per (afdeling, date, block); the partial indexes ix_dod_* need `is_deleted = false` exactly.
// An SPB (afdeling and date of its header) is on every block of its tickets (n, block 0 for details without a ticket
// or an SPB without details) and counted once (main) on the block with the most janjang, so the day sums stay the
// number of SPB headers.
const kelengkapanSQL = `WITH sp AS (
  SELECT s.id, s.businessunitdivision_id AS budiv, s.spb_date::date AS tgl
  FROM "FieldOperation".trx_spb_header s
  WHERE s.is_deleted = false AND s.businessunitdivision_id = ANY($1::bigint[]) AND s.spb_date >= $2::date AND s.spb_date < $3::date
), sb AS (
  SELECT sp.id, sp.budiv, sp.tgl, COALESCE(h.block_id, 0) AS block, sum(COALESCE(d.janjang_qty, 0)) AS jjg
  FROM sp
  LEFT JOIN "FieldOperation".trx_spb_detail d ON d.spbheader_id = sp.id AND d.is_deleted = false
  LEFT JOIN "FieldOperation".trx_harvest h ON h.id = d.harvest_id AND h.is_deleted = false
  GROUP BY 1, 2, 3, 4
), main AS (
  SELECT DISTINCT ON (id) id, block FROM sb ORDER BY id, jjg DESC, block
)
SELECT 'panen', h.businessunitdivision_id, to_char(h.transdate::date, 'YYYY-MM-DD'), COALESCE(h.block_id, 0), count(*), count(*)
  FROM "FieldOperation".trx_harvest h
  WHERE h.is_deleted = false AND h.businessunitdivision_id = ANY($1::bigint[]) AND h.transdate >= $2::date AND h.transdate < $3::date
  GROUP BY 2, 3, 4
UNION ALL
SELECT 'spb', sb.budiv, to_char(sb.tgl, 'YYYY-MM-DD'), sb.block, count(*), count(*) FILTER (WHERE main.block = sb.block)
  FROM sb JOIN main ON main.id = sb.id
  GROUP BY 2, 3, 4
UNION ALL
SELECT 'taksasi', t.businessunitdivision_id, to_char(t.transdate::date, 'YYYY-MM-DD'), COALESCE(t.block_id, 0), count(*), count(*)
  FROM "FieldOperation".trx_taksasi_header t
  WHERE t.is_deleted = false AND t.businessunitdivision_id = ANY($1::bigint[]) AND t.transdate >= $2::date AND t.transdate < $3::date
  GROUP BY 2, 3, 4`

var kelengkapanSources = []struct{ id, label string }{{"panen", "Panen"}, {"spb", "SPB"}, {"taksasi", "Taksasi"}}

var kelengkapanCols = []Column{
	{ID: "afdeling", Label: "Afdeling", Type: "text"},
	{ID: "tgl", Label: "Tanggal", Type: "date"},
	{ID: "blok", Label: "Blok", Type: "text"},
	{ID: "hari", Label: "Hari", Type: "text"},
	{ID: "panen", Label: "Panen", Type: "int", Unit: "baris", Sum: true},
	{ID: "spb", Label: "SPB", Type: "int", Unit: "baris", Sum: true},
	{ID: "spb_blok", Label: "SPB di Blok", Type: "int", Unit: "SPB"},
	{ID: "taksasi", Label: "Taksasi", Type: "int", Unit: "baris", Sum: true},
	{ID: "tanda", Label: "Tanda", Type: "text"},
}

var kelengkapanSummary = []Column{
	{ID: "hari_kerja", Label: "Hari Kerja", Type: "int"},
	{ID: "panen", Label: "Panen", Type: "int", Unit: "baris"},
	{ID: "spb", Label: "SPB", Type: "int", Unit: "baris"},
	{ID: "taksasi", Label: "Taksasi", Type: "int", Unit: "baris"},
	{ID: "panen_kosong", Label: "Hari Panen Kosong", Type: "int"},
	{ID: "spb_kosong", Label: "Hari SPB Kosong", Type: "int"},
	{ID: "taksasi_kosong", Label: "Hari Taksasi Kosong", Type: "int"},
	{ID: "lengkap", Label: "Hari Lengkap", Type: "int"},
	{ID: "lengkap_pct", Label: "Lengkap", Type: "num", Unit: "%", Decimals: 1},
}

var hariID = [...]string{"Minggu", "Senin", "Selasa", "Rabu", "Kamis", "Jumat", "Sabtu"}

type kelengkapanCount struct {
	source       string
	budiv, block int64
	tgl          string
	n, main      int64 // rows on the block / counted once (SPB: on its main block)
}

func (r Kelengkapan) Run(ctx context.Context, tx pgx.Tx, u *route.Unit, p Params) (*Result, error) {
	ids := p.DivisionIDs(u)
	rows, err := tx.Query(ctx, kelengkapanSQL, ids, p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	var raw []kelengkapanCount
	for rows.Next() {
		var x kelengkapanCount
		if err := rows.Scan(&x.source, &x.budiv, &x.tgl, &x.block, &x.n, &x.main); err != nil {
			return nil, err
		}
		raw = append(raw, x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return kelengkapanResult(u, ids, p.From, p.To, raw), nil
}

// kelengkapanResult builds the (afdeling × working day) grid, flags zeros and summarizes (separate from SQL for tests).
func kelengkapanResult(u *route.Unit, ids []int64, from, to time.Time, raw []kelengkapanCount) *Result {
	var days []time.Time
	var holidays []string
	offDayInput := 0
	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		ds := d.Format("2006-01-02")
		if name, ok := u.Holidays[ds]; ok && d.Weekday() != time.Sunday {
			holidays = append(holidays, fmt.Sprintf("%s (%s)", ds, name))
			continue
		}
		if d.Weekday() == time.Sunday {
			continue
		}
		days = append(days, d)
	}
	work := map[string]bool{}
	for _, d := range days {
		work[d.Format("2006-01-02")] = true
	}
	counts := map[string]int64{}         // source|budiv|date
	blocks := map[string]map[int64]Row{} // budiv|date → block → counts
	offDay := map[string]bool{}
	hasInput := map[int64]bool{}
	for _, x := range raw {
		hasInput[x.budiv] = true
		day := strconv.FormatInt(x.budiv, 10) + "|" + x.tgl
		if !work[x.tgl] {
			offDay[x.source+"|"+day] = true
			continue
		}
		counts[x.source+"|"+day] += x.main
		if blocks[day] == nil {
			blocks[day] = map[int64]Row{}
		}
		b := blocks[day][x.block]
		if b == nil {
			b = Row{"panen": int64(0), "spb": int64(0), "spb_blok": int64(0), "taksasi": int64(0)}
			blocks[day][x.block] = b
		}
		if x.source == "spb" {
			b["spb"], b["spb_blok"] = b["spb"].(int64)+x.main, b["spb_blok"].(int64)+x.n
		} else {
			b[x.source] = b[x.source].(int64) + x.n
		}
	}
	offDayInput = len(offDay)

	var counted []int64
	var skipped []string
	for _, id := range ids {
		if u.ActiveBlocks(id) > 0 || hasInput[id] {
			counted = append(counted, id)
			continue
		}
		d, _ := u.Division(id)
		label := d.Code
		if label == "" {
			label = "#" + strconv.FormatInt(id, 10)
		}
		skipped = append(skipped, label)
	}
	sort.Strings(skipped)
	dayRows := make([]Row, 0, len(counted)*len(days))
	for _, id := range counted {
		d, ok := u.Division(id)
		key := strconv.FormatInt(id, 10)
		afd := d.Code
		if !ok || afd == "" {
			afd = "#" + key
		}
		for _, day := range days {
			ds := day.Format("2006-01-02")
			row := Row{"afdeling": afd, "afdeling_id": key, "tgl": ds, "hari": hariID[day.Weekday()]}
			var empty []string
			for _, s := range kelengkapanSources {
				n := counts[s.id+"|"+key+"|"+ds]
				row[s.id] = n
				if n == 0 {
					empty = append(empty, s.label)
				}
			}
			row["tanda"] = ""
			if len(empty) > 0 {
				row["tanda"] = "KOSONG: " + strings.Join(empty, ", ")
				row["tanda_note"] = "Tidak ada input " + strings.Join(empty, ", ") + " pada hari kerja ini"
			}
			dayRows = append(dayRows, row)
		}
	}
	sort.SliceStable(dayRows, func(i, j int) bool {
		a, b := dayRows[i], dayRows[j]
		if a["afdeling"] != b["afdeling"] {
			return a["afdeling"].(string) < b["afdeling"].(string)
		}
		return a["tgl"].(string) < b["tgl"].(string)
	})

	summarize := func(key string) (Row, int) {
		t := Row{"hari_kerja": int64(0), "panen": int64(0), "spb": int64(0), "taksasi": int64(0),
			"panen_kosong": int64(0), "spb_kosong": int64(0), "taksasi_kosong": int64(0), "lengkap": int64(0), "lengkap_pct": nil}
		n := 0
		for _, r := range dayRows {
			if key != "" && r["afdeling_id"] != key {
				continue
			}
			n++
			t["hari_kerja"] = t["hari_kerja"].(int64) + 1
			for _, s := range kelengkapanSources {
				v := r[s.id].(int64)
				t[s.id] = t[s.id].(int64) + v
				if v == 0 {
					t[s.id+"_kosong"] = t[s.id+"_kosong"].(int64) + 1
				}
			}
			if r["tanda"] == "" {
				t["lengkap"] = t["lengkap"].(int64) + 1
			}
		}
		if n > 0 {
			t["lengkap_pct"] = Round(float64(t["lengkap"].(int64))*100/float64(n), 6)
		}
		return t, n
	}
	total, _ := summarize("")
	total["afdeling_jumlah"] = int64(len(counted))
	var groups []Group
	seen := map[string]bool{}
	for _, r := range dayRows {
		k := r["afdeling_id"].(string)
		if seen[k] {
			continue
		}
		seen[k] = true
		t, n := summarize(k)
		groups = append(groups, Group{Key: k, Label: r["afdeling"].(string), Total: t, Rows: n})
	}
	sort.SliceStable(groups, func(a, b int) bool { return groups[a].Label < groups[b].Label })

	// Block level: each afdeling × day splits into the blocks with input that day (the day's flag on each of them); a
	// day without any input is one row without a block.
	out := make([]Row, 0, len(dayRows))
	for _, d := range dayRows {
		bs := blocks[d["afdeling_id"].(string)+"|"+d["tgl"].(string)]
		if len(bs) == 0 {
			r := Row{"blok": "–", "blok_id": "", "spb_blok": int64(0)}
			for k, v := range d {
				r[k] = v
			}
			out = append(out, r)
			continue
		}
		ids := make([]int64, 0, len(bs))
		for id := range bs {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		for _, id := range ids {
			r := Row{}
			for k, v := range d {
				r[k] = v
			}
			for k, v := range bs[id] {
				r[k] = v
			}
			blokKey, blok := strconv.FormatInt(id, 10), "TANPA BLOK"
			if id != 0 {
				blok = "#" + blokKey
				if b, ok := u.Blocks[id]; ok && b.Code != "" {
					blok = b.Code
				}
			}
			r["blok"], r["blok_id"] = blok, blokKey
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		for _, k := range []string{"afdeling", "tgl", "blok"} {
			if a[k] != b[k] {
				return a[k].(string) < b[k].(string)
			}
		}
		return false
	})

	notes := []string{fmt.Sprintf("%d hari kerja (Senin–Sabtu, tanpa hari libur) × %d afdeling.", len(days), len(counted))}
	if len(skipped) > 0 {
		notes = append(notes, fmt.Sprintf("%d afdeling tanpa blok aktif dan tanpa input tidak dihitung: %s.", len(skipped), strings.Join(skipped, ", ")))
	}
	if len(holidays) > 0 {
		notes = append(notes, "Hari libur tidak dihitung: "+strings.Join(holidays, "; ")+".")
	}
	if offDayInput > 0 {
		notes = append(notes, fmt.Sprintf("%d kelompok input (afdeling × hari × jenis) jatuh pada hari Minggu atau hari libur dan tidak ditampilkan.", offDayInput))
	}
	notes = append(notes, "Per blok: Panen dan Taksasi = baris input blok itu; SPB di Blok = SPB yang memuat tiket blok itu (satu SPB bisa di beberapa blok); kolom SPB menghitung setiap SPB sekali, di blok dengan janjang terbanyak. Tanda KOSONG berlaku untuk afdeling pada hari itu.")
	return &Result{Columns: kelengkapanCols, Summary: kelengkapanSummary, Rows: out, Groups: groups, Total: total, Notes: notes, Drill: []string{"afdeling", "tgl", "blok"}}
}
