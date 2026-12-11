// Package report holds the reports of dod-gate. One report is one piece of code for every business unit: the BU,
// the period and an optional afdeling are its parameters. Filtering, SUM/COUNT/GROUP BY run in SQL; labels, ratios
// and flags are added in Go. Reports read DOPIMS results as they are (premi, payroll, HK are never recomputed).
package report

import (
	"context"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"dod/gate/internal/route"
)

// Need is a table a report reads and the columns it uses; a missing one disables the report with this message.
type Need struct {
	Schema  string
	Table   string
	Columns []string
}

type Params struct {
	From     time.Time // first day, inclusive
	To       time.Time // last day, inclusive
	Division int64     // ms_businessunitdivision.id; 0 = every afdeling of the BU
	// Only: when the user's scope is afdeling-level, the ms_businessunitdivision ids they may see (set by the server).
	Only []int64
	// Detail: the rows under one row of the report (a Detailer), e.g. the attendances of one date × afdeling.
	Detail bool
	// DetailKey: which rows under it, when a row stands for a group (e.g. the complete workers of a day).
	DetailKey string
}

// ToExclusive is the day after To, for transdate < $to.
func (p Params) ToExclusive() time.Time { return p.To.AddDate(0, 0, 1) }

// DivisionIDs is the afdeling filter: the chosen one, else every afdeling of the BU.
func (p Params) DivisionIDs(u *route.Unit) []int64 {
	if p.Division != 0 {
		return []int64{p.Division}
	}
	if len(p.Only) > 0 {
		return p.Only
	}
	return u.DivisionIDs()
}

// DisabledError: the report cannot run for this BU (e.g. a master table it needs cannot be read yet); the server
// answers 409 REPORT_DISABLED with Msg.
type DisabledError struct{ Msg string }

func (e *DisabledError) Error() string { return e.Msg }

type Column struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Type     string `json:"type"` // date | text | int | num
	Unit     string `json:"unit,omitempty"`
	Decimals int    `json:"decimals"` // always sent: 0 means a whole number
	// Sum: the column is added up in subtotals and the total.
	Sum bool `json:"sum,omitempty"`
	// Num / Den: a ratio column is Num ÷ Den × Scale over the rows of a subtotal (row fields, also hidden "_" ones),
	// so drilldown subtotals recompute it instead of averaging it.
	Num   string  `json:"num,omitempty"`
	Den   string  `json:"den,omitempty"`
	Scale float64 `json:"scale,omitempty"`
}

type Row map[string]any

type Group struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Total Row    `json:"total"`
	Rows  int    `json:"rows"`
}

type Result struct {
	Columns []Column `json:"columns"`
	Rows    []Row    `json:"rows"`
	// Groups: subtotals per afdeling (when the report groups by it), in row order.
	Groups []Group `json:"groups,omitempty"`
	// Summary: the columns of the total and group rows when they differ from the Sum columns of Columns.
	Summary []Column `json:"summary,omitempty"`
	// Drill: the hierarchy of the drilldown table (column ids, top first), e.g. afdeling → blok → tgl.
	Drill []string `json:"drill,omitempty"`
	// GroupLabel: what Groups are per (e.g. "Bahan"); empty means afdeling.
	GroupLabel string `json:"groupLabel,omitempty"`
	// Export: the columns of the download, in this order and named by their id (e.g. a Coretax import), when set.
	Export []string `json:"export,omitempty"`
	Total  Row      `json:"total"`
	Notes  []string `json:"notes,omitempty"`
	// Detail: the rows of the last drilldown level can be opened; their rows are read on demand (too many to send
	// at once) by running the report again with detail = true and the request fields named in Params.
	Detail *Detail `json:"detail,omitempty"`
}

// Detail tells the page how to ask for the rows under a row: Label names them (e.g. "Karyawan"); Params maps request
// fields (dateFrom, dateTo, afdeling) to the row fields that hold their value. A detail row's label is its Label
// field "detail".
type Detail struct {
	Label  string            `json:"label"`
	Params map[string]string `json:"params"`
	// When: only rows with this field set can be opened (empty: every row of the last level).
	When string `json:"when,omitempty"`
}

// Detailer: a report whose Run answers Params.Detail.
type Detailer interface {
	DetailLabel() string
}

type Report interface {
	ID() string
	Name() string
	Module() string
	Description() string
	// MaxDays: the longest period one request may ask for.
	MaxDays() int
	Needs() []Need
	Run(ctx context.Context, tx pgx.Tx, u *route.Unit, p Params) (*Result, error)
}

// Registry: every report, by id.
type Registry struct {
	list []Report
	byID map[string]Report
}

func NewRegistry(rs ...Report) *Registry {
	g := &Registry{byID: map[string]Report{}}
	for _, r := range rs {
		g.list = append(g.list, r)
		g.byID[r.ID()] = r
	}
	return g
}

func (g *Registry) All() []Report { return g.list }

func (g *Registry) Get(id string) (Report, bool) { r, ok := g.byID[id]; return r, ok }

// Needs of every report, for the check command.
func (g *Registry) Needs() []Need {
	var out []Need
	for _, r := range g.list {
		out = append(out, r.Needs()...)
	}
	return out
}

// Round keeps n decimals (float sums of numeric values otherwise show 0.30000000000000004).
func Round(v float64, n int) float64 {
	p := math.Pow(10, float64(n))
	return math.Round(v*p) / p
}

// Totals adds up the Sum columns of rows, optionally grouped by a key column (in first-seen order).
func Totals(cols []Column, rows []Row, groupKey, groupLabel string) (Row, []Group) {
	add := func(t Row, r Row) {
		for _, c := range cols {
			if !c.Sum {
				continue
			}
			switch v := r[c.ID].(type) {
			case int64:
				x, _ := t[c.ID].(int64)
				t[c.ID] = x + v
			case float64:
				x, _ := t[c.ID].(float64)
				t[c.ID] = x + v
			}
		}
	}
	total := Row{}
	var groups []Group
	idx := map[string]int{}
	for _, r := range rows {
		add(total, r)
		if groupKey == "" {
			continue
		}
		k, _ := r[groupKey].(string)
		i, ok := idx[k]
		if !ok {
			i = len(groups)
			idx[k] = i
			lbl, _ := r[groupLabel].(string)
			groups = append(groups, Group{Key: k, Label: lbl, Total: Row{}})
		}
		add(groups[i].Total, r)
		groups[i].Rows++
	}
	roundRow := func(t Row) {
		for _, c := range cols {
			if v, ok := t[c.ID].(float64); ok {
				t[c.ID] = Round(v, 6)
			}
		}
	}
	roundRow(total)
	for i := range groups {
		roundRow(groups[i].Total)
	}
	sort.SliceStable(groups, func(a, b int) bool { return groups[a].Label < groups[b].Label })
	return total, groups
}

// thousands writes an integer with dots between thousands, as the pages show numbers (12.345).
func thousands(n int64) string {
	s := strconv.FormatInt(n, 10)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}
