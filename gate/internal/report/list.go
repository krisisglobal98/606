package report

import (
	"context"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"dod/gate/internal/route"
)

// List is a report that shows source rows as they are: one SQL whose output names are the row fields (numbers cast
// to float8 or bigint, dates to text), then labels, an afdeling filter and totals in Go. Used by the batch 4b
// payroll and finance reports.
type List struct {
	id, name, module, desc string
	maxDays                int
	needs                  []Need
	cols                   []Column
	// sql gets args(u, p).
	sql  string
	args func(u *route.Unit, p Params) []any
	// scope: how an afdeling filter or afdeling-level scope applies:
	//   "bu"      the report is BU-wide (finance): refused when filtered (fail-closed);
	//   "emp"     row field _emp (employee_workinfo_id), else nik: the worker's afdeling in the master;
	//   "nik"     row field nik: the worker of that NIK in the master;
	//   "divname" row field divisi: the ms_division name of the afdeling;
	//   "div"     row field _div: an ms_division id;
	//   "budiv"   row field _budiv: an ms_businessunitdivision id (rows without one are left out);
	//   "sql"     the SQL already filters with p.DivisionIDs(u).
	scope string
	// prep adds labels to a row (may be nil).
	prep         func(u *route.Unit, r Row)
	drill        []string
	group, label string // Totals group key / label fields ("" = none)
	order        []string
	notes        []string
	empty        string
	// post: regroups the labelled rows (may be nil), e.g. when master labels merge rows.
	post func(u *route.Unit, rows []Row) []Row
	// masters: why a master the report needs cannot be read ("" = fine); may be nil.
	masters func(u *route.Unit) string
	// extra: notes computed from the rows (may be nil).
	extra func(u *route.Unit, rows []Row) []string
	// people: row fields "_<x>" holding ms_employee_workinfo ids; Run sets nik_<x> and nama_<x> (workers of other BUs
	// get their NIK from the master, without a name; 0 → "-", unknown → "#id").
	people []string
	// export: the download columns (ids, in order), e.g. the Coretax layout of eBupot; nil = every column.
	export []string
	// db "master": sql runs on the organization master (after checking masterNeeds there); "" = the PT database.
	db          string
	masterNeeds []Need
	// enrich: adds fields from another source after the rows are read (tx = the PT database); returns extra notes.
	enrich func(ctx context.Context, tx pgx.Tx, u *route.Unit, p Params, rows []Row) ([]string, error)
}

// masterMissing: the needed master columns that are absent or not readable ("" = all fine).
func masterMissing(ctx context.Context, tx pgx.Tx, needs []Need) (string, error) {
	var out []string
	for _, n := range needs {
		rows, err := tx.Query(ctx, `SELECT c FROM unnest($3::text[]) c WHERE NOT EXISTS (
  SELECT 1 FROM pg_attribute a JOIN pg_class t ON t.oid = a.attrelid JOIN pg_namespace s ON s.oid = t.relnamespace
  WHERE s.nspname = $1 AND t.relname = $2 AND a.attname = c AND a.attnum > 0 AND NOT a.attisdropped AND has_column_privilege(t.oid, a.attnum, 'SELECT'))`,
			n.Schema, n.Table, n.Columns)
		if err != nil {
			return "", err
		}
		var cols []string
		for rows.Next() {
			var c string
			if err := rows.Scan(&c); err != nil {
				rows.Close()
				return "", err
			}
			cols = append(cols, c)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return "", err
		}
		if len(cols) > 0 {
			out = append(out, n.Table+" ("+strings.Join(cols, ", ")+")")
		}
	}
	return strings.Join(out, "; "), nil
}

// usernames: ms_user_header id → username from the master (only id and username are read).
func usernames(ctx context.Context, u *route.Unit, ids []int64) (map[int64]string, error) {
	out := map[int64]string{}
	if len(ids) == 0 {
		return out, nil
	}
	err := u.Master(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, COALESCE(username, '') FROM ms_user_header WHERE id = ANY($1::bigint[])`, ids)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			var n string
			if err := rows.Scan(&id, &n); err != nil {
				return err
			}
			out[id] = n
		}
		return rows.Err()
	})
	return out, err
}

// resolvePeople fills nik_<x> / nama_<x> of the people fields.
func (l List) resolvePeople(ctx context.Context, u *route.Unit, rows []Row) {
	if len(l.people) == 0 {
		return
	}
	seen := map[int64]bool{}
	var missing []int64
	for _, r := range rows {
		for _, f := range l.people {
			id, _ := r[f].(int64)
			if _, ok := u.Employees[id]; !ok && id != 0 && !seen[id] {
				seen[id] = true
				missing = append(missing, id)
			}
		}
	}
	other := u.OtherNIKs(ctx, missing)
	for _, r := range rows {
		for _, f := range l.people {
			stem := strings.TrimPrefix(f, "_")
			id, _ := r[f].(int64)
			nik, name := "-", "-"
			if e, ok := u.Employees[id]; ok {
				nik, name = dashed(e.NIK), dashed(e.Name)
			} else if n := strings.TrimSpace(other[id]); n != "" {
				nik = n
			} else if id != 0 {
				nik = "#" + strconv.FormatInt(id, 10)
			}
			r["nik_"+stem], r["nama_"+stem] = nik, name
		}
	}
}

func (l List) ID() string          { return l.id }
func (l List) Name() string        { return l.name }
func (l List) Module() string      { return l.module }
func (l List) Description() string { return l.desc }
func (l List) MaxDays() int        { return l.maxDays }
func (l List) Needs() []Need       { return l.needs }

func (l List) Run(ctx context.Context, tx pgx.Tx, u *route.Unit, p Params) (*Result, error) {
	filtered := p.Division != 0 || len(p.Only) > 0
	if filtered && l.scope == "bu" {
		return nil, &DisabledError{Msg: "Laporan ini tingkat BU dan tidak bisa dibatasi per afdeling; minta akses seluruh BU atau jalankan tanpa filter afdeling."}
	}
	if l.masters != nil {
		if why := l.masters(u); why != "" {
			return nil, &DisabledError{Msg: "Laporan ini belum bisa dijalankan: " + why}
		}
	}
	keep := func(Row) bool { return true }
	if filtered {
		keep = l.keeper(u, p)
	}
	var out []Row
	read := func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, l.sql, l.args(u, p)...)
		if err != nil {
			return err
		}
		defer rows.Close()
		names := []string{}
		for _, f := range rows.FieldDescriptions() {
			names = append(names, f.Name)
		}
		for rows.Next() {
			vals, err := rows.Values()
			if err != nil {
				return err
			}
			r := Row{}
			for i, v := range vals {
				switch x := v.(type) {
				case int32:
					v = int64(x)
				case int16:
					v = int64(x)
				case float64:
					v = Round(x, 6)
				}
				r[names[i]] = v
			}
			if keep(r) {
				out = append(out, r)
			}
		}
		return rows.Err()
	}
	var err error
	if l.db == "master" {
		err = u.Master(ctx, func(mtx pgx.Tx) error {
			miss, err := masterMissing(ctx, mtx, l.masterNeeds)
			if err != nil {
				return err
			}
			if miss != "" {
				return &DisabledError{Msg: "Laporan ini belum bisa dijalankan: master DOPIMS belum memberi akses ke " + miss + "."}
			}
			return read(mtx)
		})
	} else {
		err = read(tx)
	}
	if err != nil {
		return nil, err
	}
	l.resolvePeople(ctx, u, out)
	var more []string
	if l.enrich != nil {
		if more, err = l.enrich(ctx, tx, u, p, out); err != nil {
			return nil, err
		}
	}
	res := l.result(u, out)
	if len(more) > 0 {
		res.Notes = append(res.Notes, more...)
	}
	return res, nil
}

// keeper: whether a row belongs to the afdeling of the filter or scope (unknown workers are left out).
func (l List) keeper(u *route.Unit, p Params) func(Row) bool {
	divs := map[int64]bool{}
	for _, id := range p.DivisionIDs(u) {
		if d, ok := u.Division(id); ok && d.DivisionID != 0 {
			divs[d.DivisionID] = true
		}
	}
	switch l.scope {
	case "emp":
		byNIK := nikIndex(u)
		return func(r Row) bool {
			emp, _ := r["_emp"].(int64)
			e, ok := u.Employees[emp]
			if !ok { // a workinfo id the master does not hold: the worker of its NIK
				nik, _ := r["nik"].(string)
				e, ok = byNIK[strings.TrimSpace(nik)]
			}
			return ok && divs[e.DivisionID]
		}
	case "nik":
		byNIK := nikIndex(u)
		return func(r Row) bool {
			nik, _ := r["nik"].(string)
			e, ok := byNIK[strings.TrimSpace(nik)]
			return ok && divs[e.DivisionID]
		}
	case "sql":
		return func(Row) bool { return true }
	case "div":
		return func(r Row) bool {
			d, _ := r["_div"].(int64)
			return divs[d]
		}
	case "budiv":
		only := map[int64]bool{}
		for _, id := range p.DivisionIDs(u) {
			only[id] = true
		}
		return func(r Row) bool {
			d, _ := r["_budiv"].(int64)
			return only[d]
		}
	case "divname":
		names := map[string]bool{}
		for _, n := range divisionNames(u, p) {
			names[n] = true
		}
		return func(r Row) bool {
			s, _ := r["divisi"].(string)
			return names[strings.ToUpper(strings.TrimSpace(s))]
		}
	}
	return func(Row) bool { return false }
}

// nikIndex: master workers by NIK (the last workinfo row wins; used for names and afdeling only).
func nikIndex(u *route.Unit) map[string]route.Employee {
	out := make(map[string]route.Employee, len(u.Employees))
	for _, e := range u.Employees {
		if n := strings.TrimSpace(e.NIK); n != "" {
			out[n] = e
		}
	}
	return out
}

func (l List) result(u *route.Unit, out []Row) *Result {
	if out == nil {
		out = []Row{}
	}
	for _, r := range out {
		for _, c := range l.cols {
			if c.Type == "text" {
				if s, ok := r[c.ID].(string); ok {
					r[c.ID] = dashed(s)
				} else if r[c.ID] == nil {
					r[c.ID] = "-"
				}
			}
		}
		if l.prep != nil {
			l.prep(u, r)
		}
	}
	if l.post != nil {
		out = l.post(u, out)
	}
	sortRows(out, l.order...)
	total, groups := Totals(l.cols, out, l.group, l.label)
	ratios := func(t Row) {
		for _, c := range l.cols {
			if c.Num != "" && c.Den != "" {
				t[c.ID] = ratio(asFloat(t[c.Num])*c.Scale, asFloat(t[c.Den]))
			}
		}
	}
	ratios(total)
	for i := range groups {
		ratios(groups[i].Total)
	}
	notes := append([]string{}, l.notes...)
	if l.extra != nil {
		notes = append(notes, l.extra(u, out)...)
	}
	if len(out) == 0 {
		notes = append(notes, l.empty)
	}
	return &Result{Columns: l.cols, Rows: out, Groups: groups, Total: total, Notes: notes, Drill: l.drill, Export: l.export}
}

// person: "NIK · name" (either alone when the other is empty).
func person(nik, name any) string {
	a, _ := nik.(string)
	b, _ := name.(string)
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	if a == "-" {
		a = ""
	}
	if b == "-" {
		b = ""
	}
	switch {
	case a != "" && b != "":
		return a + " · " + b
	case a+b != "":
		return a + b
	}
	return "-"
}

// monthStart / monthAfter: the first day of the month of the first day, and of the month after the last day.
func monthStart(p Params) string { return p.From.AddDate(0, 0, 1-p.From.Day()).Format("2006-01-02") }
func monthAfter(p Params) string {
	return p.To.AddDate(0, 0, 1-p.To.Day()).AddDate(0, 1, 0).Format("2006-01-02")
}

func ym(p Params) (int, int) {
	return p.From.Year()*100 + int(p.From.Month()), p.To.Year()*100 + int(p.To.Month())
}

func itoa(v any) string {
	switch x := v.(type) {
	case int64:
		return strconv.FormatInt(x, 10)
	case string:
		return x
	}
	return ""
}
