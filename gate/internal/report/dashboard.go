package report

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"dod/gate/internal/route"
)

// Dashboard: Dashboard Manajemen Bulanan (batch 6, KPIs agreed with DOPIMS 11 Dec 2026). One row per calendar month,
// each KPI read from the total of a live report run for that month (no SQL of its own). Every source runs in a
// savepoint: one that cannot be read leaves its KPI empty with a note, the rest still shows.
type Dashboard struct {
	// Reports finds the source reports by id.
	Reports interface {
		Get(id string) (Report, bool)
	}
}

func (Dashboard) ID() string     { return "dashboard-bulanan" }
func (Dashboard) Name() string   { return "Dashboard Manajemen Bulanan" }
func (Dashboard) Module() string { return "Dashboard" }
func (Dashboard) Description() string {
	return "KPI per bulan dari laporan yang sudah live: produksi (janjang, kg estimasi, netto pabrik), headcount, biaya upah dan premi panen, biaya per kg, mutu (mentah sortasi, matang TPH), approval tertunda serta status payroll dan posting biaya."
}
func (Dashboard) MaxDays() int  { return 366 }
func (Dashboard) Needs() []Need { return nil }

// dashSource: the KPIs one source report gives (total field → dashboard column), or a custom reader.
type dashSource struct {
	report string
	label  string
	fields map[string]string
	read   func(res *Result, row Row)
}

func dashSources() []dashSource {
	return []dashSource{
		{report: "panen-harian", label: "Produksi panen", fields: map[string]string{"janjang": "janjang", "kg_estimasi": "kg_estimasi"}},
		{report: "penerimaan-buah", label: "Penerimaan buah", fields: map[string]string{"netto": "netto"}},
		{report: "headcount-turnover", label: "Headcount", fields: map[string]string{"hc_akhir": "hc_akhir"}},
		{report: "upah", label: "Rekap biaya upah", fields: map[string]string{"gaji_bruto": "biaya_upah"}},
		{report: "premipanen", label: "Rincian premi panen", fields: map[string]string{"premi_total": "premi_panen"}},
		{report: "biayakg", label: "Biaya per kg", fields: map[string]string{"_amount_kg": "_biaya_kg_amount", "kg_produksi": "_biaya_kg_produksi", "biaya_per_kg": "biaya_per_kg"}},
		{report: "sortasi", label: "Sortasi", fields: map[string]string{"mentah": "_sortasi_mentah", "total_janjang": "_sortasi_janjang", "pct_mentah": "pct_mentah"}},
		{report: "mutubuah", label: "Mutu buah TPH", fields: map[string]string{"matang": "_tph_matang", "total_janjang": "_tph_janjang", "pct_matang": "pct_matang"}},
		{report: "approval", label: "Outstanding approval", read: func(res *Result, row Row) {
			var n, old int64
			for _, r := range res.Rows {
				n++
				if d, _ := r["umur_hari"].(int64); d > 30 {
					old++
				}
			}
			row["approval_outstanding"], row["approval_30"] = n, old
		}},
		{report: "closing", label: "Status closing", read: func(res *Result, row Row) {
			want := strings.ReplaceAll(itoa(row["bulan"]), "-", "")
			for _, r := range res.Rows {
				if itoa(r["periode"]) != want {
					continue
				}
				switch r["proses"] {
				case "PAYROLL":
					row["status_payroll"] = itoa(r["status"])
				case "POSTING_BIAYA":
					row["status_posting"] = itoa(r["status"])
				}
			}
		}},
	}
}

var dashCols = []Column{
	ct("bulan", "Bulan"), cj("janjang", "Janjang", "jjg"), cn("kg_estimasi", "Kg Estimasi", "kg"), cn("netto", "Netto Pabrik", "kg"),
	{ID: "hc_akhir", Label: "Headcount Akhir", Type: "int"}, cn("biaya_upah", "Biaya Upah (Bruto)", "Rp"), cn("premi_panen", "Premi Panen", "Rp"),
	cr("biaya_per_kg", "Biaya per Kg", "Rp/kg", "_biaya_kg_amount", "_biaya_kg_produksi", 1),
	cr("pct_mentah", "Mentah Sortasi", "%", "_sortasi_mentah", "_sortasi_janjang", 100), cr("pct_matang", "Matang TPH", "%", "_tph_matang", "_tph_janjang", 100),
	{ID: "approval_outstanding", Label: "Approval Tertunda", Type: "int"}, {ID: "approval_30", Label: "Approval > 30 Hari", Type: "int"}, ct("status_payroll", "Status Payroll"),
	ct("status_posting", "Status Posting Biaya"), ct("oer", "OER / Produksi Pabrik"),
}

// dashHidden: the numerators / denominators of the ratios (row fields, not shown), added up for the total.
var dashHidden = []Column{
	{ID: "_biaya_kg_amount", Type: "num", Sum: true}, {ID: "_biaya_kg_produksi", Type: "num", Sum: true},
	{ID: "_sortasi_mentah", Type: "num", Sum: true}, {ID: "_sortasi_janjang", Type: "num", Sum: true},
	{ID: "_tph_matang", Type: "num", Sum: true}, {ID: "_tph_janjang", Type: "num", Sum: true},
}

// dashMonths: the calendar months touched by the period (first day, last day).
func dashMonths(p Params) [][2]time.Time {
	var out [][2]time.Time
	for m := time.Date(p.From.Year(), p.From.Month(), 1, 0, 0, 0, 0, p.From.Location()); !m.After(p.To); m = m.AddDate(0, 1, 0) {
		out = append(out, [2]time.Time{m, m.AddDate(0, 1, -1)})
	}
	return out
}

func (d Dashboard) Run(ctx context.Context, tx pgx.Tx, u *route.Unit, p Params) (*Result, error) {
	var rows []Row
	missing := map[string]string{}
	for _, m := range dashMonths(p) {
		row := Row{"bulan": m[0].Format("2006-01"), "status_payroll": "-", "status_posting": "-", "oer": "tidak tersedia"}
		mp := p
		mp.From, mp.To, mp.Detail, mp.DetailKey = m[0], m[1], false, ""
		for _, s := range dashSources() {
			rep, ok := d.Reports.Get(s.report)
			if !ok {
				missing[s.label] = "laporan tidak terdaftar"
				continue
			}
			res, err := runSaved(ctx, tx, func(stx pgx.Tx) (*Result, error) { return rep.Run(ctx, stx, u, mp) })
			if err != nil {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				var de *DisabledError
				if errors.As(err, &de) {
					missing[s.label] = de.Msg
				} else {
					missing[s.label] = "data belum bisa dibaca"
				}
				continue
			}
			if s.read != nil {
				s.read(res, row)
				continue
			}
			for from, to := range s.fields {
				if v, ok := res.Total[from]; ok {
					row[to] = v
				}
			}
		}
		rows = append(rows, row)
	}
	total, _ := Totals(append(append([]Column{}, dashCols...), dashHidden...), rows, "", "")
	for _, c := range dashCols {
		if c.Num != "" {
			total[c.ID] = ratio(asFloat(total[c.Num])*c.Scale, asFloat(total[c.Den]))
		}
	}
	for _, c := range dashHidden {
		delete(total, c.ID)
	}
	notes := []string{"Satu baris per bulan kalender; tiap KPI = total laporan sumbernya untuk bulan itu (Laporan Panen Harian, Penerimaan Buah, Headcount, Rekap Biaya Upah, Rincian Premi Panen, Biaya per Kg, Sortasi, Mutu Buah TPH, Outstanding Approval, Status Closing). Total: jumlah, rasio dihitung ulang; headcount dan approval tidak dijumlah.",
		"Approval tertunda = dokumen yang saat ini belum final dan diajukan sebelum akhir bulan itu.",
		"OER / produksi pabrik tidak tersedia: tidak ada sumbernya di DOPIMS."}
	var labels []string
	for l := range missing {
		labels = append(labels, l)
	}
	sort.Strings(labels)
	for _, l := range labels {
		notes = append(notes, "KPI "+l+" kosong: "+missing[l])
	}
	return &Result{Columns: dashCols, Rows: rows, Total: total, Notes: notes, Drill: []string{"bulan"}}, nil
}

// runSaved runs fn in a savepoint, so a failing source does not abort the transaction of the others.
func runSaved(ctx context.Context, tx pgx.Tx, fn func(pgx.Tx) (*Result, error)) (*Result, error) {
	if tx == nil { // tests
		return fn(nil)
	}
	sp, err := tx.Begin(ctx)
	if err != nil {
		return nil, err
	}
	res, err := fn(sp)
	if err != nil {
		_ = sp.Rollback(ctx)
		return nil, err
	}
	if err := sp.Commit(ctx); err != nil {
		return nil, err
	}
	return res, nil
}
