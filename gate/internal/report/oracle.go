package report

import (
	"context"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"dod/gate/internal/route"
)

// Oracle: Status Posting Oracle, one row per Oracle BKM response (FieldOperation.trx_oracle_bkm_response id).
// Definition from DOPIMS (11 Dec 2026):
//   - businessunit_id = BU, is_deleted = false, created_at (time of the response) in the period;
//   - tgl_bkm and afdeling from trx_progress_header (id = asoka_header_id: transdate, businessunitdivision_id); a
//     response without one is TANPA BKM;
//   - status BERHASIL when process_status = 'SUCCESS', else PERLU CEK (also '1', 'TEST SUCCESS', empty);
//   - an empty error_message is written '-'.
//
// The afdeling filter keeps the responses of a BKM of the chosen afdeling (TANPA BKM only without a filter).
type Oracle struct{}

func (Oracle) ID() string     { return "oracle" }
func (Oracle) Name() string   { return "Status Posting Oracle" }
func (Oracle) Module() string { return "Upah & Biaya" }
func (Oracle) Description() string {
	return "Respons posting BKM ke Oracle per baris: RKH, item, kuantitas RKH dan BKM, biaya, blok, kegiatan, status proses dan pesan error; respons tanpa BKM dan yang perlu dicek ditandai."
}
func (Oracle) MaxDays() int { return 184 }

func (Oracle) Needs() []Need {
	return []Need{
		{"FieldOperation", "trx_oracle_bkm_response", []string{"id", "businessunit_id", "asoka_header_id", "rkh_transaction_number", "request_number",
			"item_code", "quantity_rkh", "quantity_bkm", "extended_cost", "blok", "activity_code", "process_status", "error_message", "created_at", "is_deleted"}},
		{"FieldOperation", "trx_progress_header", []string{"id", "businessunitdivision_id", "transdate"}},
	}
}

// oracleSQL: $1 BU, $2 first day, $3 day after the last.
const oracleSQL = `SELECT r.id, to_char(r.created_at, 'YYYY-MM-DD'), COALESCE(to_char(h.transdate, 'YYYY-MM-DD'), ''), COALESCE(h.businessunitdivision_id, 0),
       h.id IS NOT NULL, COALESCE(r.asoka_header_id, 0), COALESCE(r.rkh_transaction_number, ''), COALESCE(r.request_number, ''),
       COALESCE(r.item_code, ''), r.quantity_rkh::float8, r.quantity_bkm::float8, r.extended_cost::float8, COALESCE(r.blok, ''),
       COALESCE(r.activity_code, ''), COALESCE(r.process_status, ''), COALESCE(r.error_message, '')
FROM "FieldOperation".trx_oracle_bkm_response r
LEFT JOIN "FieldOperation".trx_progress_header h ON h.id = r.asoka_header_id
WHERE r.is_deleted = false AND r.businessunit_id = $1::bigint AND r.created_at >= $2::date AND r.created_at < $3::date`

type oracleRow struct {
	id                                          int64
	tglRespons, tglBKM                          string
	budiv                                       int64
	linked                                      bool
	header                                      int64
	rkh, request, item                          string
	qtyRKH, qtyBKM, cost                        *float64
	blok, activity, processStatus, errorMessage string
}

func (Oracle) Run(ctx context.Context, tx pgx.Tx, u *route.Unit, p Params) (*Result, error) {
	rows, err := tx.Query(ctx, oracleSQL, u.ID, p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var only map[int64]bool
	if p.Division != 0 || len(p.Only) > 0 {
		only = map[int64]bool{}
		for _, id := range p.DivisionIDs(u) {
			only[id] = true
		}
	}
	var raw []oracleRow
	for rows.Next() {
		var x oracleRow
		if err := rows.Scan(&x.id, &x.tglRespons, &x.tglBKM, &x.budiv, &x.linked, &x.header, &x.rkh, &x.request, &x.item, &x.qtyRKH, &x.qtyBKM,
			&x.cost, &x.blok, &x.activity, &x.processStatus, &x.errorMessage); err != nil {
			return nil, err
		}
		if only != nil && !only[x.budiv] {
			continue
		}
		raw = append(raw, x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return oracleResult(u, raw), nil
}

var oracleCols = []Column{
	{ID: "status", Label: "Status", Type: "text"},
	{ID: "afdeling", Label: "Afdeling", Type: "text"},
	{ID: "tgl_respons", Label: "Tanggal Respons", Type: "date"},
	{ID: "rkh_transaction_number", Label: "No. RKH", Type: "text"},
	{ID: "baris_respons", Label: "Baris", Type: "text"},
	{ID: "tgl_bkm", Label: "Tanggal BKM", Type: "date"},
	{ID: "response_id", Label: "Id Respons", Type: "text"},
	{ID: "asoka_header_id", Label: "Id BKM", Type: "text"},
	{ID: "request_number", Label: "No. Request", Type: "text"},
	{ID: "item_code", Label: "Item", Type: "text"},
	{ID: "blok", Label: "Blok", Type: "text"},
	{ID: "activity_code", Label: "Kegiatan", Type: "text"},
	{ID: "respons", Label: "Respons", Type: "int", Sum: true},
	{ID: "quantity_rkh", Label: "Kuantitas RKH", Type: "num", Decimals: 2, Sum: true},
	{ID: "quantity_bkm", Label: "Kuantitas BKM", Type: "num", Decimals: 2, Sum: true},
	{ID: "extended_cost", Label: "Biaya", Type: "num", Unit: "Rp", Decimals: 2, Sum: true},
	{ID: "berhasil", Label: "Berhasil", Type: "int", Sum: true},
	{ID: "perlu_cek", Label: "Perlu Cek", Type: "int", Sum: true},
	{ID: "tanpa_bkm", Label: "Tanpa BKM", Type: "int", Sum: true},
	{ID: "process_status", Label: "Process Status", Type: "text"},
	{ID: "error_message", Label: "Pesan Error", Type: "text"},
	{ID: "tanda_bkm", Label: "Tanda BKM", Type: "text"},
}

func numOrNil(v *float64) any {
	if v == nil {
		return nil
	}
	return Round(*v, 6)
}

// oracleResult labels, flags and orders the responses (separate from SQL for tests).
func oracleResult(u *route.Unit, raw []oracleRow) *Result {
	out := make([]Row, 0, len(raw))
	var cek, tanpa int64
	for _, x := range raw {
		afd, afdKey := "-", "0"
		if x.linked && x.budiv != 0 {
			afdKey = strconv.FormatInt(x.budiv, 10)
			afd = "#" + afdKey
			if d, ok := u.Division(x.budiv); ok && d.Code != "" {
				afd = d.Code
			}
		}
		status, berhasil, perlu := "BERHASIL", int64(1), int64(0)
		if strings.TrimSpace(x.processStatus) != "SUCCESS" {
			status, berhasil, perlu = "PERLU CEK", 0, 1
			cek++
		}
		tanda, tb := "", int64(0)
		if !x.linked {
			tanda, tb = "TANPA BKM", 1
			tanpa++
		}
		msg := strings.TrimSpace(x.errorMessage)
		if msg == "" {
			msg = "-"
		}
		dash := func(s string) string {
			if s = strings.TrimSpace(s); s == "" {
				return "-"
			}
			return s
		}
		rkh := dash(x.rkh)
		out = append(out, Row{"status": status, "afdeling": afd, "afdeling_id": afdKey, "tgl_respons": x.tglRespons, "rkh_transaction_number": rkh,
			"baris_respons": dash(x.item) + " · " + dash(x.blok) + " · " + dash(x.activity) + " · #" + strconv.FormatInt(x.id, 10),
			"tgl_bkm":       x.tglBKM, "response_id": strconv.FormatInt(x.id, 10), "asoka_header_id": strconv.FormatInt(x.header, 10),
			"request_number": dash(x.request), "item_code": dash(x.item), "blok": dash(x.blok), "activity_code": dash(x.activity), "respons": int64(1),
			"quantity_rkh": numOrNil(x.qtyRKH), "quantity_bkm": numOrNil(x.qtyBKM), "extended_cost": numOrNil(x.cost), "berhasil": berhasil,
			"perlu_cek": perlu, "tanpa_bkm": tb, "process_status": dash(x.processStatus), "error_message": msg, "tanda_bkm": tanda})
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		for _, k := range []string{"status", "afdeling", "tgl_respons", "rkh_transaction_number", "response_id"} {
			if a[k] != b[k] {
				if k == "status" { // PERLU CEK before BERHASIL
					return a[k].(string) > b[k].(string)
				}
				return a[k].(string) < b[k].(string)
			}
		}
		return false
	})
	total, groups := Totals(oracleCols, out, "afdeling_id", "afdeling")
	notes := []string{"Satu baris per respons Oracle (tanggal = waktu respons). Berhasil = process status SUCCESS; selain itu PERLU CEK. Tanggal BKM dan afdeling dari progress (BKM) yang dikirim; respons yang tidak tertaut ke BKM bertanda TANPA BKM dan hanya tampil tanpa filter afdeling."}
	if cek > 0 {
		notes = append(notes, "Bertanda: "+strconv.FormatInt(cek, 10)+" respons PERLU CEK.")
	}
	if tanpa > 0 {
		notes = append(notes, strconv.FormatInt(tanpa, 10)+" respons TANPA BKM.")
	}
	if len(out) == 0 {
		notes = append(notes, "Belum ada respons Oracle pada periode ini.")
	}
	return &Result{Columns: oracleCols, Rows: out, Groups: groups, Total: total, Notes: notes, Drill: []string{"status", "afdeling", "tgl_respons", "rkh_transaction_number", "baris_respons"}}
}
