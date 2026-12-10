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
		{"FieldOperation", "trx_harvest", []string{"transdate", "businessunitdivision_id", "is_deleted"}},
		{"FieldOperation", "trx_spb_header", []string{"spb_date", "businessunitdivision_id", "is_deleted"}},
		{"FieldOperation", "trx_taksasi_header", []string{"transdate", "businessunitdivision_id", "is_deleted"}},
	}
}

// Each source counted per (afdeling, date); the partial indexes ix_dod_* need `is_deleted = false` exactly.
const kelengkapanSQL = `SELECT 'panen', h.businessunitdivision_id, to_char(h.transdate::date, 'YYYY-MM-DD'), count(*)
  FROM "FieldOperation".trx_harvest h
  WHERE h.is_deleted = false AND h.businessunitdivision_id = ANY($1::bigint[]) AND h.transdate >= $2::date AND h.transdate < $3::date
  GROUP BY 2, 3
UNION ALL
SELECT 'spb', s.businessunitdivision_id, to_char(s.spb_date::date, 'YYYY-MM-DD'), count(*)
  FROM "FieldOperation".trx_spb_header s
  WHERE s.is_deleted = false AND s.businessunitdivision_id = ANY($1::bigint[]) AND s.spb_date >= $2::date AND s.spb_date < $3::date
  GROUP BY 2, 3
UNION ALL
SELECT 'taksasi', t.businessunitdivision_id, to_char(t.transdate::date, 'YYYY-MM-DD'), count(*)
  FROM "FieldOperation".trx_taksasi_header t
  WHERE t.is_deleted = false AND t.businessunitdivision_id = ANY($1::bigint[]) AND t.transdate >= $2::date AND t.transdate < $3::date
  GROUP BY 2, 3`

var kelengkapanSources = []struct{ id, label string }{{"panen", "Panen"}, {"spb", "SPB"}, {"taksasi", "Taksasi"}}

var kelengkapanCols = []Column{
	{ID: "afdeling", Label: "Afdeling", Type: "text"},
	{ID: "tgl", Label: "Tanggal", Type: "date"},
	{ID: "hari", Label: "Hari", Type: "text"},
	{ID: "panen", Label: "Panen", Type: "int", Unit: "baris", Sum: true},
	{ID: "spb", Label: "SPB", Type: "int", Unit: "baris", Sum: true},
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
	source string
	budiv  int64
	tgl    string
	n      int64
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
		if err := rows.Scan(&x.source, &x.budiv, &x.tgl, &x.n); err != nil {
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
	counts := map[string]int64{} // source|budiv|date
	hasInput := map[int64]bool{}
	for _, x := range raw {
		hasInput[x.budiv] = true
		if !work[x.tgl] {
			offDayInput++
			continue
		}
		counts[x.source+"|"+strconv.FormatInt(x.budiv, 10)+"|"+x.tgl] += x.n
	}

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
	out := make([]Row, 0, len(counted)*len(days))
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
			out = append(out, row)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a["afdeling"] != b["afdeling"] {
			return a["afdeling"].(string) < b["afdeling"].(string)
		}
		return a["tgl"].(string) < b["tgl"].(string)
	})

	summarize := func(key string) (Row, int) {
		t := Row{"hari_kerja": int64(0), "panen": int64(0), "spb": int64(0), "taksasi": int64(0),
			"panen_kosong": int64(0), "spb_kosong": int64(0), "taksasi_kosong": int64(0), "lengkap": int64(0), "lengkap_pct": nil}
		n := 0
		for _, r := range out {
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
	for _, r := range out {
		k := r["afdeling_id"].(string)
		if seen[k] {
			continue
		}
		seen[k] = true
		t, n := summarize(k)
		groups = append(groups, Group{Key: k, Label: r["afdeling"].(string), Total: t, Rows: n})
	}
	sort.SliceStable(groups, func(a, b int) bool { return groups[a].Label < groups[b].Label })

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
	return &Result{Columns: kelengkapanCols, Summary: kelengkapanSummary, Rows: out, Groups: groups, Total: total, Notes: notes}
}
