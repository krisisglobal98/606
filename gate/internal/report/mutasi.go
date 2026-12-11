package report

import (
	"context"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"dod/gate/internal/route"
)

// Mutasi: one row per employee movement (HR.trx_employee_movement, is_deleted = false, effective_date in the
// period). Definition from DOPIMS (11 Dec 2026):
//   - the BU's movements: current_businessunit_id = BU or proposed_businessunit_id = BU (businessunit_id is the
//     destination for a move between BUs, so it is not used);
//   - arah: INTERNAL (both the BU), MASUK (proposed is the BU), else KELUAR;
//   - jenis: the movement type code (ms_employee_movement_type, e.g. EPT-0001 Mutasi);
//   - from / to: BU, afdeling, position, employee status, kemandoran; status_berlaku: BERLAKU when applied_at is
//     set, else BELUM BERLAKU (the status column is not granted: refused and waiting cannot be told apart).
type Mutasi struct{}

func (Mutasi) ID() string     { return "mutasi-karyawan" }
func (Mutasi) Name() string   { return "Mutasi Karyawan" }
func (Mutasi) Module() string { return "HR" }
func (Mutasi) Description() string {
	return "Mutasi, promosi dan demosi karyawan yang masuk, keluar atau di dalam BU: dari dan ke BU, afdeling, jabatan, status dan kemandoran, serta apakah sudah berlaku."
}
func (Mutasi) MaxDays() int { return 366 }

func (Mutasi) Needs() []Need {
	return []Need{
		{"HR", "trx_employee_movement", []string{"id", "type", "employee_nik", "employee_name", "effective_date", "current_businessunit_id", "current_businessunit_name",
			"proposed_businessunit_id", "proposed_businessunit_name", "current_divisi_id", "current_divisi_code", "proposed_divisi_id", "proposed_divisi_code",
			"current_position_name", "proposed_position_name", "current_employee_status_name", "proposed_employee_status_name",
			"current_gang_name", "proposed_gang_name", "applied_at", "is_deleted"}},
	}
}

// mutasiSQL: $1 BU id, $2 first day, $3 day after the last.
const mutasiSQL = `SELECT m.id, COALESCE(m.type, ''), COALESCE(m.employee_nik, ''), COALESCE(m.employee_name, ''), to_char(m.effective_date, 'YYYY-MM-DD'),
       COALESCE(m.current_businessunit_id, 0), COALESCE(m.proposed_businessunit_id, 0),
       COALESCE(m.current_businessunit_name, ''), COALESCE(m.proposed_businessunit_name, ''),
       COALESCE(m.current_divisi_id, 0), COALESCE(m.proposed_divisi_id, 0), COALESCE(m.current_divisi_code, ''), COALESCE(m.proposed_divisi_code, ''),
       COALESCE(m.current_position_name, ''), COALESCE(m.proposed_position_name, ''),
       COALESCE(m.current_employee_status_name, ''), COALESCE(m.proposed_employee_status_name, ''),
       COALESCE(m.current_gang_name, ''), COALESCE(m.proposed_gang_name, ''), m.applied_at IS NOT NULL
FROM "HR".trx_employee_movement m
WHERE m.is_deleted = false AND m.effective_date >= $2::date AND m.effective_date < $3::date
  AND (m.current_businessunit_id = $1::bigint OR m.proposed_businessunit_id = $1::bigint)`

type mutasiRow struct {
	id                   int64
	typ, nik, name, tgl  string
	curBU, newBU         int64
	curBUName, newBUName string
	curDiv, newDiv       int64
	curAfd, newAfd       string
	curPos, newPos       string
	curSt, newSt         string
	curGang, newGang     string
	applied              bool
}

func (Mutasi) Run(ctx context.Context, tx pgx.Tx, u *route.Unit, p Params) (*Result, error) {
	rows, err := tx.Query(ctx, mutasiSQL, u.ID, p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var raw []mutasiRow
	for rows.Next() {
		var x mutasiRow
		if err := rows.Scan(&x.id, &x.typ, &x.nik, &x.name, &x.tgl, &x.curBU, &x.newBU, &x.curBUName, &x.newBUName, &x.curDiv, &x.newDiv, &x.curAfd, &x.newAfd,
			&x.curPos, &x.newPos, &x.curSt, &x.newSt, &x.curGang, &x.newGang, &x.applied); err != nil {
			return nil, err
		}
		raw = append(raw, x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Afdeling-level view: movements from or to the afdeling shown (ms_division ids); nil = the whole BU.
	var only map[int64]bool
	if p.Division != 0 || len(p.Only) > 0 {
		only = map[int64]bool{}
		for _, b := range p.DivisionIDs(u) {
			if d, ok := u.Division(b); ok {
				only[d.DivisionID] = true
			}
		}
	}
	return mutasiResult(u, raw, only), nil
}

var mutasiCols = []Column{
	{ID: "arah", Label: "Arah", Type: "text"},
	{ID: "jenis", Label: "Jenis", Type: "text"},
	{ID: "karyawan", Label: "Karyawan", Type: "text"},
	{ID: "effective_date", Label: "Tanggal Berlaku", Type: "date"},
	{ID: "nik", Label: "NIK", Type: "text"},
	{ID: "nama", Label: "Nama", Type: "text"},
	{ID: "dari_bu", Label: "Dari BU", Type: "text"},
	{ID: "ke_bu", Label: "Ke BU", Type: "text"},
	{ID: "dari_afd", Label: "Dari Afdeling", Type: "text"},
	{ID: "ke_afd", Label: "Ke Afdeling", Type: "text"},
	{ID: "dari_jabatan", Label: "Dari Jabatan", Type: "text"},
	{ID: "ke_jabatan", Label: "Ke Jabatan", Type: "text"},
	{ID: "dari_status", Label: "Dari Status", Type: "text"},
	{ID: "ke_status", Label: "Ke Status", Type: "text"},
	{ID: "dari_mandoran", Label: "Dari Kemandoran", Type: "text"},
	{ID: "ke_mandoran", Label: "Ke Kemandoran", Type: "text"},
	{ID: "status_berlaku", Label: "Status", Type: "text"},
	{ID: "mutasi_n", Label: "Mutasi", Type: "int", Sum: true},
	{ID: "belum_berlaku", Label: "Belum Berlaku", Type: "int", Sum: true},
}

// mutasiResult (separate from SQL for tests).
func mutasiResult(u *route.Unit, raw []mutasiRow, only map[int64]bool) *Result {
	out := make([]Row, 0, len(raw))
	for _, x := range raw {
		if only != nil && !only[x.curDiv] && !only[x.newDiv] {
			continue
		}
		arah := "KELUAR"
		switch {
		case x.curBU == u.ID && x.newBU == u.ID:
			arah = "INTERNAL"
		case x.newBU == u.ID:
			arah = "MASUK"
		}
		jenis := x.typ
		if n := strings.TrimSpace(u.MoveTypes[x.typ]); n != "" {
			jenis = n
		}
		if jenis == "" {
			jenis = "–"
		}
		label := strings.TrimSpace(x.tgl + " · " + x.nik + " · " + x.name)
		row := Row{"arah": arah, "arah_id": arah, "jenis": jenis, "jenis_id": arah + "|" + x.typ, "karyawan": label, "karyawan_id": strconv.FormatInt(x.id, 10),
			"effective_date": x.tgl, "nik": x.nik, "nama": x.name, "dari_bu": x.curBUName, "ke_bu": x.newBUName, "dari_afd": x.curAfd, "ke_afd": x.newAfd,
			"dari_jabatan": x.curPos, "ke_jabatan": x.newPos, "dari_status": x.curSt, "ke_status": x.newSt, "dari_mandoran": x.curGang, "ke_mandoran": x.newGang,
			"status_berlaku": "BERLAKU", "mutasi_n": int64(1), "belum_berlaku": int64(0)}
		if !x.applied {
			row["status_berlaku"], row["belum_berlaku"] = "BELUM BERLAKU", int64(1)
		}
		out = append(out, row)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		for _, k := range []string{"effective_date", "nik", "karyawan_id"} {
			if a[k] != b[k] {
				return a[k].(string) < b[k].(string)
			}
		}
		return false
	})
	total, groups := Totals(mutasiCols, out, "arah_id", "arah")
	notes := []string{
		"Mutasi BU ini: dari atau ke BU ini. INTERNAL = di dalam BU, MASUK = dari BU lain, KELUAR = ke BU lain. BERLAKU = sudah diterapkan; BELUM BERLAKU mencakup yang ditolak dan yang masih menunggu (statusnya belum bisa dibaca).",
		"Mutasi PT keluar ke PT lain hampir selalu hanya tercatat di database PT tujuan, jadi tidak terlihat di sini; KELUAR yang tampil umumnya mutasi antar-BU dalam PT yang sama.",
	}
	if len(out) == 0 {
		notes = append(notes, "Tidak ada mutasi pada periode ini.")
	}
	return &Result{Columns: mutasiCols, Rows: out, Groups: groups, Total: total, Notes: notes, Drill: []string{"arah", "jenis", "karyawan"}, GroupLabel: "Arah"}
}
