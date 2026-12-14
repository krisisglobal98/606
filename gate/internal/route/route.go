// Package route maps a business unit to the PT database that holds its transactions, and keeps the master data the
// reports label rows with (afdeling, blocks, holidays). Everything comes from the organization master
// (dor_apims_master), read-only, and is cached for a fixed time. ms_tenant is never read: the database of a company
// is DBPrefix + lower(companyAlias), and it must exist (fail-closed).
package route

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

// ErrUnknownBU: the id is not an active business unit of the master.
var ErrUnknownBU = errors.New("BU tidak dikenal di master DOPIMS")

// ErrNoDatabase: the company of the BU has no PT database (fail-closed).
var ErrNoDatabase = errors.New("BU tidak tersedia: perusahaannya tidak punya database transaksi")

// Runner runs fn in a read-only transaction on a database (db.Pools.ReadOnly).
type Runner func(ctx context.Context, db string, fn func(pgx.Tx) error) error

type Division struct {
	ID         int64  `json:"id"`         // ms_businessunitdivision.id (the afdeling key of transactions)
	DivisionID int64  `json:"divisionId"` // ms_division.id (what a DOD afdeling-level scope names)
	Code       string `json:"code"`
	Name       string `json:"name"`
}

// FruitQuality is one grading kind (ms_fruitquality), e.g. BM Buah Mentah.
type FruitQuality struct {
	ID   int64
	Code string
	Name string
}

// GradingParam is one mill grading parameter (ms_param_detail under ms_param_header code GRADING), e.g. Mentah (JJG).
type GradingParam struct {
	ID    int64
	Code  string
	Name  string
	UOM   string // ms_uom.code, e.g. JJG or KG; "" when it cannot be read
	Order int
}

// Tool is one work tool or protective item (ms_tools), with its category (ms_tools_category.category, e.g. APD).
type Tool struct {
	Item     string
	Category string
}

// AttendanceCode is one attendance code (ms_attendancecode), e.g. HD HADIR, MG MINGGU.
type AttendanceCode struct {
	Code string
	Name string
}

// Employee is one ms_employee_workinfo row: what DOD may show of a worker (owner decision 11 Dec 2026: NIK and name
// only) and the work facts headcount needs (no salary or personal data).
type Employee struct {
	NIK        string
	Name       string
	EmployeeID int64  // ms_employee_personal id (a person may hold several workinfo rows)
	Join, Term string // join_date / termination_date, YYYY-MM-DD; "" when empty
	DivisionID int64  // ms_division.id
	TypeID     int64  // ms_employee_type.id
}

// FleetVehicle is one ms_vehicle row: what the traction reports show (no engine or chassis number).
type FleetVehicle struct {
	Code, Name string
	BU         int64
	KmHmAkhir  *float64
}

// NurseryBatch is one ms_nurserybatchheader row.
type NurseryBatch struct {
	Code, Stage string
}

// Material is one item of the material master (mst_material_oracle), by item_code.
type Material struct {
	Name string
	UOM  string
}

type Block struct {
	ID              int64   `json:"id"`
	Code            string  `json:"code"`
	Name            string  `json:"name"`
	DivisionID      int64   `json:"-"` // ms_businessunitdivision.id when known
	PlantedHa       float64 `json:"-"`
	ProductiveStand int64   `json:"-"`
	TotalStand      int64   `json:"-"` // ms_block.total_stand: every palm of the block
	Deleted         bool    `json:"-"` // ms_block.is_deleted
}

// Unit is one business unit with its database and master data.
type Unit struct {
	ID        int64  `json:"id"`
	Code      string `json:"code"`
	Name      string `json:"name"`
	CompanyID int64  `json:"companyId"`
	Database  string `json:"database"`

	Divisions []Division `json:"-"`
	divByID   map[int64]Division
	Blocks    map[int64]Block   `json:"-"`
	Holidays  map[string]string `json:"-"` // YYYY-MM-DD → name (BU-wide or national)
	// Fruit: ms_fruitquality (grading kinds of trx_harvest_quality), id → code and name; the same for every BU.
	Fruit map[int64]FruitQuality `json:"-"`
	// Vehicles: ms_vehicle of the BU, id → plate (registration_no, else code).
	Vehicles map[int64]string `json:"-"`
	// Grading: the mill grading parameters (the same for every BU). GradingErr: why they could not be read (no
	// privilege yet); reports that need them refuse with it, every other report works as before.
	Grading    map[int64]GradingParam `json:"-"`
	GradingErr string                 `json:"-"`
	// Materials: the material master, item_code → name and unit (all BUs). MaterialsErr: why it could not be read.
	Materials    map[string]Material `json:"-"`
	MaterialsErr string              `json:"-"`
	// Tools: the tool master (all BUs), id → item and category. ToolsErr: why it could not be read.
	Tools    map[int64]Tool `json:"-"`
	ToolsErr string         `json:"-"`
	// AttCodes: attendance codes (all BUs), id → code and name. AttCodesErr: why they could not be read.
	AttCodes    map[int64]AttendanceCode `json:"-"`
	AttCodesErr string                   `json:"-"`
	// Employees: workers of the BU by ms_employee_workinfo.id → NIK and full name (nothing else is read).
	// EmployeesErr: why they could not be read.
	Employees    map[int64]Employee `json:"-"`
	EmployeesErr string             `json:"-"`
	// DivCodes: code of every ms_division (also afdeling of other BUs a worker's data may name).
	DivCodes map[int64]string `json:"-"`
	// MoveTypes: ms_employee_movement_type code → name (e.g. EPT-0001 Mutasi); empty when it cannot be read.
	MoveTypes map[string]string `json:"-"`
	// EmpTypes: ms_employee_type id → name (all BUs).
	EmpTypes map[int64]string `json:"-"`
	// Fleet: every ms_vehicle of the master (all BUs: lent vehicles), id → code, name and last km/hm. FleetErr: why it
	// could not be read (no privilege yet).
	Fleet    map[int64]FleetVehicle `json:"-"`
	FleetErr string                 `json:"-"`
	// PlantStatus: ms_status_tanaman id → "code · name". Nursery: ms_nurserybatchheader (every batch) and selection criteria
	// (ms_selectioncriteriamappingdetail id → ms_nurserycriteria name). Their Err: why they could not be read.
	PlantStatus     map[int64]string       `json:"-"`
	PlantStatusErr  string                 `json:"-"`
	NurseryBatches  map[int64]NurseryBatch `json:"-"` // every batch of the master
	NurseryCriteria map[int64]string       `json:"-"`
	NurseryErr      string                 `json:"-"`
	// JobCodes: ms_jobcode id → code (all BUs). JobCodesErr: why it could not be read.
	JobCodes    map[int64]string `json:"-"`
	JobCodesErr string           `json:"-"`
	// BUCodes: code of every business unit of the master, id → code (e.g. the BU of a weighing).
	BUCodes map[int64]string `json:"-"`
	// nikOf reads the NIK of workinfo ids from the master (workers of other BUs); nil in tests.
	nikOf func(ctx context.Context, ids []int64) (map[int64]string, error)
	// master runs fn in a read-only transaction on the organization master (nil in tests).
	master func(ctx context.Context, fn func(pgx.Tx) error) error
	loaded time.Time
}

func (u *Unit) Division(id int64) (Division, bool) { d, ok := u.divByID[id]; return d, ok }

// DivisionIDs: every ms_businessunitdivision id of the BU (the transaction filter).
func (u *Unit) DivisionIDs() []int64 {
	out := make([]int64, len(u.Divisions))
	for i, d := range u.Divisions {
		out[i] = d.ID
	}
	return out
}

// OtherNIKs: NIK of workinfo ids that are not workers of this BU (only id and nik are read), from the master;
// empty when it cannot be read.
func (u *Unit) OtherNIKs(ctx context.Context, ids []int64) map[int64]string {
	if u.nikOf == nil || len(ids) == 0 {
		return map[int64]string{}
	}
	out, err := u.nikOf(ctx, ids)
	if err != nil {
		return map[int64]string{}
	}
	return out
}

var aliasRe = regexp.MustCompile(`^[A-Za-z0-9_]{1,40}$`)

// DatabaseName is the PT database of a company alias, or "" when the alias cannot name one.
func DatabaseName(prefix, alias string) string {
	a := strings.TrimSpace(alias)
	if !aliasRe.MatchString(a) {
		return ""
	}
	return prefix + strings.ToLower(a)
}

type Router struct {
	run      Runner
	masterDB string
	prefix   string
	// pin: company id → PT database. When set it replaces prefix + alias, and other companies have no database.
	pin map[int64]string
	ttl time.Duration
	// exists reports whether a PT database exists (pg_database on its server); nil: assume it does.
	exists func(ctx context.Context, db string) (bool, error)

	mu     sync.Mutex
	units  map[int64]*Unit
	list   []UnitInfo
	listAt time.Time
}

// UnitInfo: an active BU whose company has a PT database.
type UnitInfo struct {
	ID       string `json:"id"`
	Code     string `json:"code"`
	Name     string `json:"name"`
	Database string `json:"database"`
}

// Units lists the active BUs that have a PT database (cached for ttl). hasDB tells which databases exist.
func (r *Router) Units(ctx context.Context, hasDB func(ctx context.Context, names []string) (map[string]bool, error)) ([]UnitInfo, error) {
	r.mu.Lock()
	if r.list != nil && time.Since(r.listAt) < r.ttl {
		defer r.mu.Unlock()
		return r.list, nil
	}
	r.mu.Unlock()
	var all []UnitInfo
	err := r.run(ctx, r.masterDB, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT b.id::text, b.code, b.name, COALESCE(c."companyAlias", ''), b.company_id
			FROM ms_businessunit b JOIN ms_company c ON c.id = b.company_id
			WHERE b.is_deleted = false AND b.is_active AND c.is_deleted = false ORDER BY b.code`)
		if err != nil {
			return err
		}
		for rows.Next() {
			var u UnitInfo
			var alias string
			var company int64
			if err := rows.Scan(&u.ID, &u.Code, &u.Name, &alias, &company); err != nil {
				return err
			}
			if len(r.pin) > 0 {
				u.Database = r.pin[company]
			} else {
				u.Database = DatabaseName(r.prefix, alias)
			}
			if u.Database != "" {
				all = append(all, u)
			}
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	names := map[string]bool{}
	for _, u := range all {
		names[u.Database] = true
	}
	list := make([]string, 0, len(names))
	for n := range names {
		list = append(list, n)
	}
	ok, err := hasDB(ctx, list)
	if err != nil {
		return nil, err
	}
	out := []UnitInfo{}
	for _, u := range all {
		if ok[u.Database] {
			out = append(out, u)
		}
	}
	r.mu.Lock()
	r.list, r.listAt = out, time.Now()
	r.mu.Unlock()
	return out, nil
}

func New(run Runner, masterDB, prefix string, ttl time.Duration, exists func(context.Context, string) (bool, error)) *Router {
	return &Router{run: run, masterDB: masterDB, prefix: prefix, ttl: ttl, exists: exists, units: map[int64]*Unit{}}
}

// Pin routes the BUs of the given companies to fixed databases, and no other BU (a source with its own names).
func (r *Router) Pin(companyDB map[int64]string) *Router {
	r.pin = companyDB
	return r
}

// Unit returns the BU with its database and master data (cached for ttl).
func (r *Router) Unit(ctx context.Context, id int64) (*Unit, error) {
	r.mu.Lock()
	// A BU whose grading master could not be read is reloaded after a minute, so a later GRANT takes effect soon.
	if u, ok := r.units[id]; ok && time.Since(u.loaded) < r.ttl && (u.GradingErr == "" && u.ToolsErr == "" && u.AttCodesErr == "" && u.EmployeesErr == "" || time.Since(u.loaded) < time.Minute) {
		r.mu.Unlock()
		return u, nil
	}
	r.mu.Unlock()

	u, err := r.load(ctx, id)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	r.units[id] = u
	r.mu.Unlock()
	return u, nil
}

// UnitByCode finds an active BU by its code (for the check command).
func (r *Router) UnitByCode(ctx context.Context, code string) (*Unit, error) {
	var id int64
	err := r.run(ctx, r.masterDB, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT id FROM ms_businessunit WHERE lower(code) = lower($1) AND is_deleted = false ORDER BY is_active DESC LIMIT 1`, code).Scan(&id)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrUnknownBU
	}
	if err != nil {
		return nil, err
	}
	return r.Unit(ctx, id)
}

func (r *Router) load(ctx context.Context, id int64) (*Unit, error) {
	u := &Unit{ID: id, divByID: map[int64]Division{}, Blocks: map[int64]Block{}, Holidays: map[string]string{}, Fruit: map[int64]FruitQuality{}, Vehicles: map[int64]string{},
		Grading: map[int64]GradingParam{}, BUCodes: map[int64]string{}, Materials: map[string]Material{}, Tools: map[int64]Tool{}, AttCodes: map[int64]AttendanceCode{}, Employees: map[int64]Employee{}, EmpTypes: map[int64]string{}, DivCodes: map[int64]string{}, MoveTypes: map[string]string{}, Fleet: map[int64]FleetVehicle{}, PlantStatus: map[int64]string{}, NurseryBatches: map[int64]NurseryBatch{}, NurseryCriteria: map[int64]string{}, JobCodes: map[int64]string{}, loaded: time.Now()}
	u.master = func(ctx context.Context, fn func(pgx.Tx) error) error { return r.run(ctx, r.masterDB, fn) }
	u.nikOf = func(ctx context.Context, ids []int64) (map[int64]string, error) {
		out := map[int64]string{}
		err := r.run(ctx, r.masterDB, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `SELECT id, COALESCE(nik, '') FROM ms_employee_workinfo WHERE id = ANY($1::bigint[])`, ids)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var id int64
				var nik string
				if err := rows.Scan(&id, &nik); err != nil {
					return err
				}
				out[id] = nik
			}
			return rows.Err()
		})
		return out, err
	}
	var alias *string
	err := r.run(ctx, r.masterDB, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT b.code, b.name, b.company_id, c."companyAlias"
			FROM ms_businessunit b JOIN ms_company c ON c.id = b.company_id
			WHERE b.id = $1 AND b.is_deleted = false`, id).Scan(&u.Code, &u.Name, &u.CompanyID, &alias)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrUnknownBU
		}
		if err != nil {
			return err
		}
		if len(r.pin) > 0 {
			if _, ok := r.pin[u.CompanyID]; !ok {
				return ErrNoDatabase // not in this source: stop before reading its master data
			}
		}
		// Afdeling of the BU: every ms_businessunitdivision row (also inactive ones: old transactions keep their id).
		rows, err := tx.Query(ctx, `SELECT bd.id, COALESCE(bd.division_id, 0), COALESCE(d.code, ''), COALESCE(d.name, '')
			FROM ms_businessunitdivision bd LEFT JOIN ms_division d ON d.id = bd.division_id
			WHERE bd.businessunit_id = $1 ORDER BY d.code NULLS LAST, bd.id`, id)
		if err != nil {
			return err
		}
		for rows.Next() {
			var d Division
			if err := rows.Scan(&d.ID, &d.DivisionID, &d.Code, &d.Name); err != nil {
				return err
			}
			u.Divisions = append(u.Divisions, d)
			u.divByID[d.ID] = d
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows, err = tx.Query(ctx, `SELECT id, COALESCE(code, ''), COALESCE(name, ''), COALESCE(businessunitdivision_id, 0),
				COALESCE(planted_hectarage, 0)::float8, COALESCE(productive_stand, 0), COALESCE(total_stand, 0), COALESCE(is_deleted, false)
			FROM ms_block WHERE businessunit_id = $1`, id)
		if err != nil {
			return err
		}
		for rows.Next() {
			var b Block
			if err := rows.Scan(&b.ID, &b.Code, &b.Name, &b.DivisionID, &b.PlantedHa, &b.ProductiveStand, &b.TotalStand, &b.Deleted); err != nil {
				return err
			}
			// The master holds some blocks twice under one id; the first row wins, an active one over a deleted one.
			if old, dup := u.Blocks[b.ID]; !dup || (old.Deleted && !b.Deleted) {
				u.Blocks[b.ID] = b
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows, err = tx.Query(ctx, `SELECT to_char(date, 'YYYY-MM-DD'), COALESCE(name, '')
			FROM ms_holiday WHERE is_deleted = false AND COALESCE(is_active, true)
			  AND (businessunit_id = $1 OR businessunit_id IS NULL) AND date IS NOT NULL`, id)
		if err != nil {
			return err
		}
		for rows.Next() {
			var d, n string
			if err := rows.Scan(&d, &n); err != nil {
				return err
			}
			u.Holidays[d] = n
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows, err = tx.Query(ctx, `SELECT id, COALESCE(code, ''), COALESCE(name, '') FROM ms_fruitquality WHERE is_deleted = false`)
		if err != nil {
			return err
		}
		for rows.Next() {
			var f FruitQuality
			if err := rows.Scan(&f.ID, &f.Code, &f.Name); err != nil {
				return err
			}
			u.Fruit[f.ID] = f
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows, err = tx.Query(ctx, `SELECT id, COALESCE(NULLIF(registration_no, ''), NULLIF(code, ''), name, '') FROM ms_vehicle WHERE businessunit_id = $1`, id)
		if err != nil {
			return err
		}
		for rows.Next() {
			var vid int64
			var plate string
			if err := rows.Scan(&vid, &plate); err != nil {
				return err
			}
			u.Vehicles[vid] = plate
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows, err = tx.Query(ctx, `SELECT id, COALESCE(code, '') FROM ms_division`)
		if err != nil {
			return err
		}
		for rows.Next() {
			var did int64
			var code string
			if err := rows.Scan(&did, &code); err != nil {
				return err
			}
			u.DivCodes[did] = code
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows, err = tx.Query(ctx, `SELECT id, COALESCE(code, '') FROM ms_businessunit`)
		if err != nil {
			return err
		}
		for rows.Next() {
			var bid int64
			var code string
			if err := rows.Scan(&bid, &code); err != nil {
				return err
			}
			u.BUCodes[bid] = code
		}
		if err := rows.Err(); err != nil {
			return err
		}
		u.Grading, u.GradingErr = loadGrading(ctx, tx)
		u.Materials, u.MaterialsErr = loadMaterials(ctx, tx)
		u.Tools, u.ToolsErr = loadTools(ctx, tx)
		u.AttCodes, u.AttCodesErr = loadAttCodes(ctx, tx)
		u.Employees, u.EmpTypes, u.EmployeesErr = loadEmployees(ctx, tx, id)
		loadBatch5(ctx, tx, u)
		loadBatch6(ctx, tx, u)
		// Movement type names: a convenience (the report shows the code without them).
		_ = savepointQuery(ctx, tx, `SELECT COALESCE(code, ''), COALESCE(name, '') FROM ms_employee_movement_type`, func(rows pgx.Rows) error {
			var code, name string
			if err := rows.Scan(&code, &name); err != nil {
				return err
			}
			u.MoveTypes[code] = name
			return nil
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(r.pin) > 0 {
		u.Database = r.pin[u.CompanyID]
	} else if alias != nil {
		u.Database = DatabaseName(r.prefix, *alias)
	}
	if u.Database == "" {
		return nil, ErrNoDatabase
	}
	if r.exists != nil {
		ok, err := r.exists(ctx, u.Database)
		if err != nil {
			return nil, fmt.Errorf("cek database %s: %w", u.Database, err)
		}
		if !ok {
			return nil, ErrNoDatabase
		}
	}
	return u, nil
}

// savepointQuery runs q in a savepoint and scans every row: an error (e.g. no privilege) leaves tx usable.
func savepointQuery(ctx context.Context, tx pgx.Tx, q string, scan func(pgx.Rows) error) error {
	sp, err := tx.Begin(ctx)
	if err != nil {
		return err
	}
	rows, err := sp.Query(ctx, q)
	if err == nil {
		for rows.Next() {
			if err = scan(rows); err != nil {
				break
			}
		}
		rows.Close()
		if err == nil {
			err = rows.Err()
		}
	}
	if err != nil {
		_ = sp.Rollback(ctx)
		return err
	}
	return sp.Commit(ctx)
}

// loadMaterials reads the material master (mst_material_oracle) in a savepoint; without the privilege it returns why.
func loadMaterials(ctx context.Context, tx pgx.Tx) (map[string]Material, string) {
	out := map[string]Material{}
	err := savepointQuery(ctx, tx, `SELECT COALESCE(item_code, ''), COALESCE(item_description, ''), COALESCE(uom_code, '')
		FROM mst_material_oracle WHERE is_deleted = false`, func(rows pgx.Rows) error {
		var code string
		var m Material
		if err := rows.Scan(&code, &m.Name, &m.UOM); err != nil {
			return err
		}
		if code != "" {
			out[code] = m
		}
		return nil
	})
	if err != nil {
		return map[string]Material{}, "master bahan (mst_material_oracle) belum bisa dibaca: " + err.Error()
	}
	return out, ""
}

// loadTools reads the tool master with its category in a savepoint; without the privilege it returns why.
func loadTools(ctx context.Context, tx pgx.Tx) (map[int64]Tool, string) {
	out := map[int64]Tool{}
	err := savepointQuery(ctx, tx, `SELECT t.id, COALESCE(t.item, ''), COALESCE(c.category, '')
		FROM ms_tools t LEFT JOIN ms_tools_category c ON c.id = t.tools_category_id`, func(rows pgx.Rows) error {
		var id int64
		var x Tool
		if err := rows.Scan(&id, &x.Item, &x.Category); err != nil {
			return err
		}
		out[id] = x
		return nil
	})
	if err != nil {
		return map[int64]Tool{}, "master alat (ms_tools, ms_tools_category) belum bisa dibaca: " + err.Error()
	}
	return out, ""
}

// loadEmployees reads NIK and name of the BU's workers in a savepoint; without the privilege it returns why.
func loadEmployees(ctx context.Context, tx pgx.Tx, bu int64) (map[int64]Employee, map[int64]string, string) {
	out := map[int64]Employee{}
	q := fmt.Sprintf(`SELECT w.id, COALESCE(w.nik, ''), COALESCE(p.full_name, ''), COALESCE(w.employee_id, 0),
			COALESCE(to_char(w.join_date, 'YYYY-MM-DD'), ''), COALESCE(to_char(w.termination_date, 'YYYY-MM-DD'), ''),
			COALESCE(w.division_id, 0), COALESCE(w.employee_type_id, 0)
		FROM ms_employee_workinfo w LEFT JOIN ms_employee_personal p ON p.id = w.employee_id
		WHERE w.businessunit_id = %d`, bu)
	err := savepointQuery(ctx, tx, q, func(rows pgx.Rows) error {
		var id int64
		var e Employee
		if err := rows.Scan(&id, &e.NIK, &e.Name, &e.EmployeeID, &e.Join, &e.Term, &e.DivisionID, &e.TypeID); err != nil {
			return err
		}
		out[id] = e
		return nil
	})
	if err != nil {
		return map[int64]Employee{}, map[int64]string{}, "data karyawan (ms_employee_workinfo, ms_employee_personal) belum bisa dibaca: " + err.Error()
	}
	types := map[int64]string{}
	err = savepointQuery(ctx, tx, `SELECT id, COALESCE(name, '') FROM ms_employee_type`, func(rows pgx.Rows) error {
		var id int64
		var n string
		if err := rows.Scan(&id, &n); err != nil {
			return err
		}
		types[id] = n
		return nil
	})
	if err != nil {
		return out, map[int64]string{}, "jenis karyawan (ms_employee_type) belum bisa dibaca: " + err.Error()
	}
	return out, types, ""
}

// loadAttCodes reads the attendance codes in a savepoint; without the privilege it returns why.
func loadAttCodes(ctx context.Context, tx pgx.Tx) (map[int64]AttendanceCode, string) {
	out := map[int64]AttendanceCode{}
	err := savepointQuery(ctx, tx, `SELECT id, COALESCE(code, ''), COALESCE(name, '') FROM ms_attendancecode WHERE is_deleted = false`, func(rows pgx.Rows) error {
		var id int64
		var c AttendanceCode
		if err := rows.Scan(&id, &c.Code, &c.Name); err != nil {
			return err
		}
		out[id] = c
		return nil
	})
	if err != nil {
		return map[int64]AttendanceCode{}, "kode absensi (ms_attendancecode) belum bisa dibaca: " + err.Error()
	}
	return out, ""
}

// loadGrading reads the mill grading parameters and their units, each in a savepoint: without the privilege (the
// grant comes later than the other tables) it returns why instead of failing the whole BU.
func loadGrading(ctx context.Context, tx pgx.Tx) (map[int64]GradingParam, string) {
	out := map[int64]GradingParam{}
	savepoint := func(q string, scan func(pgx.Rows) error) error { return savepointQuery(ctx, tx, q, scan) }
	uomOf := map[int64]int64{}
	err := savepoint(`SELECT d.id, COALESCE(d.code, ''), COALESCE(d.name, ''), COALESCE(d.order_no, 0), COALESCE(d.uom_id, 0)
		FROM ms_param_detail d JOIN ms_param_header h ON h.id = d.paramheader_id
		WHERE upper(h.code) = 'GRADING' AND h.is_deleted = false AND d.is_deleted = false`, func(rows pgx.Rows) error {
		var g GradingParam
		var uom int64
		if err := rows.Scan(&g.ID, &g.Code, &g.Name, &g.Order, &uom); err != nil {
			return err
		}
		out[g.ID] = g
		uomOf[g.ID] = uom
		return nil
	})
	if err != nil {
		return map[int64]GradingParam{}, "parameter grading (ms_param_detail, ms_param_header) belum bisa dibaca: " + err.Error()
	}
	uoms := map[int64]string{}
	err = savepoint(`SELECT id, COALESCE(code, '') FROM ms_uom`, func(rows pgx.Rows) error {
		var id int64
		var code string
		if err := rows.Scan(&id, &code); err != nil {
			return err
		}
		uoms[id] = strings.ToUpper(strings.TrimSpace(code))
		return nil
	})
	if err != nil {
		return map[int64]GradingParam{}, "satuan parameter grading (ms_uom) belum bisa dibaca: " + err.Error()
	}
	for id, g := range out {
		g.UOM = uoms[uomOf[id]]
		out[id] = g
	}
	return out, ""
}

// NewUnitForTest builds a Unit without the master (tests of reports and the server).
// ActiveBlocks counts the non-deleted blocks of one afdeling (ms_businessunitdivision.id).
func (u *Unit) ActiveBlocks(budiv int64) int {
	n := 0
	for _, b := range u.Blocks {
		if b.DivisionID == budiv && !b.Deleted {
			n++
		}
	}
	return n
}

func NewUnitForTest(id int64, code, database string, divisions []Division, blocks map[int64]Block) *Unit {
	u := &Unit{ID: id, Code: code, Name: code, Database: database, Divisions: divisions, divByID: map[int64]Division{}, Blocks: blocks, Holidays: map[string]string{}, Fruit: map[int64]FruitQuality{}, Vehicles: map[int64]string{},
		Grading: map[int64]GradingParam{}, BUCodes: map[int64]string{}, Materials: map[string]Material{}, Tools: map[int64]Tool{}, AttCodes: map[int64]AttendanceCode{}, Employees: map[int64]Employee{}, EmpTypes: map[int64]string{}, DivCodes: map[int64]string{}, MoveTypes: map[string]string{}, Fleet: map[int64]FleetVehicle{}, PlantStatus: map[int64]string{}, NurseryBatches: map[int64]NurseryBatch{}, NurseryCriteria: map[int64]string{}, JobCodes: map[int64]string{}, loaded: time.Now()}
	for _, d := range divisions {
		u.divByID[d.ID] = d
	}
	if u.Blocks == nil {
		u.Blocks = map[int64]Block{}
	}
	return u
}

// loadBatch5 reads the masters of the traction, block and nursery reports, each in a savepoint: without the
// privilege the report that needs it refuses with the reason, every other report works as before.
func loadBatch5(ctx context.Context, tx pgx.Tx, u *Unit) {
	if err := savepointQuery(ctx, tx, `SELECT id, COALESCE(code, ''), COALESCE(name, ''), COALESCE(businessunit_id, 0), km_hm_akhir::float8 FROM ms_vehicle`, func(rows pgx.Rows) error {
		var id int64
		var v FleetVehicle
		if err := rows.Scan(&id, &v.Code, &v.Name, &v.BU, &v.KmHmAkhir); err != nil {
			return err
		}
		u.Fleet[id] = v
		return nil
	}); err != nil {
		u.FleetErr = "master kendaraan (ms_vehicle) belum bisa dibaca: " + err.Error()
	}
	if err := savepointQuery(ctx, tx, `SELECT id, COALESCE(code, ''), COALESCE(name, '') FROM ms_status_tanaman`, func(rows pgx.Rows) error {
		var id int64
		var code, name string
		if err := rows.Scan(&id, &code, &name); err != nil {
			return err
		}
		u.PlantStatus[id] = strings.TrimSpace(strings.TrimSpace(code) + " · " + strings.TrimSpace(name))
		return nil
	}); err != nil {
		u.PlantStatusErr = "master status tanaman (ms_status_tanaman) belum bisa dibaca: " + err.Error()
	}
	// Every batch (not only the BU's: some batches carry another or no businessunit_id).
	err := savepointQuery(ctx, tx, `SELECT id, COALESCE(code, ''), COALESCE(nursery_stage, '') FROM ms_nurserybatchheader`, func(rows pgx.Rows) error {
		var id int64
		var b NurseryBatch
		if err := rows.Scan(&id, &b.Code, &b.Stage); err != nil {
			return err
		}
		u.NurseryBatches[id] = b
		return nil
	})
	if err == nil {
		err = savepointQuery(ctx, tx, `SELECT m.id, COALESCE(c.name, '') FROM ms_selectioncriteriamappingdetail m LEFT JOIN ms_nurserycriteria c ON c.id = m.nurserycriteria_id`, func(rows pgx.Rows) error {
			var id int64
			var name string
			if err := rows.Scan(&id, &name); err != nil {
				return err
			}
			u.NurseryCriteria[id] = name
			return nil
		})
	}
	if err != nil {
		u.NurseryErr = "master bibitan (ms_nurserybatchheader, ms_nurserycriteria) belum bisa dibaca: " + err.Error()
	}
}

// loadBatch6 reads the job code master of the inspection reports (in a savepoint, like loadBatch5).
func loadBatch6(ctx context.Context, tx pgx.Tx, u *Unit) {
	if err := savepointQuery(ctx, tx, `SELECT id, COALESCE(code, '') FROM ms_jobcode`, func(rows pgx.Rows) error {
		var id int64
		var code string
		if err := rows.Scan(&id, &code); err != nil {
			return err
		}
		u.JobCodes[id] = strings.TrimSpace(code)
		return nil
	}); err != nil {
		u.JobCodesErr = "master kegiatan (ms_jobcode) belum bisa dibaca: " + err.Error()
	}
}

// ErrNoMaster: the unit has no master connection (tests).
var ErrNoMaster = errors.New("master DOPIMS tidak tersedia")

// Master runs fn in a read-only transaction on the organization master (reports over master tables: approval,
// user access, activity log, devices).
func (u *Unit) Master(ctx context.Context, fn func(pgx.Tx) error) error {
	if u.master == nil {
		return ErrNoMaster
	}
	return u.master(ctx, fn)
}
