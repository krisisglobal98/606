package report

import (
	"context"
	"sort"
	"strconv"

	"github.com/jackc/pgx/v5"

	"dod/gate/internal/route"
)

// PremiPanen: Rincian Premi Panen, one row per harvest date × harvester × block. Definition from DOPIMS (11 Dec 2026):
//   - HR.trx_premipanen, businessunit_id = BU, is_deleted = false, document_date in the period;
//   - premi_total = premibrondolan + premi_lebihbasis1..3 + premipokoktinggi + premi_hariminggu + premi_harilibur +
//     premi_hariliburspecial + premimekanis (null = 0); per worker and month it equals premi_panen of the daftar upah;
//   - premi_lebih_basis = premi_lebihbasis1..3; premi_hari_libur = premi_hariminggu + premi_harilibur +
//     premi_hariliburspecial; baris = premi rows of the date × harvester × block.
//
// Afdeling: the afdeling of the block (ms_block); the afdeling filter keeps the blocks of the chosen afdeling.
type PremiPanen struct{}

func (PremiPanen) ID() string     { return "premipanen" }
func (PremiPanen) Name() string   { return "Rincian Premi Panen" }
func (PremiPanen) Module() string { return "Upah & Biaya" }
func (PremiPanen) Description() string {
	return "Premi panen per pemanen per tanggal per blok: janjang, kg output, brondolan, premi brondolan, lebih basis, pokok tinggi, hari libur, mekanis dan total premi."
}
func (PremiPanen) MaxDays() int { return 92 }

func (PremiPanen) Needs() []Need {
	return []Need{{"HR", "trx_premipanen", []string{"businessunit_id", "employee_workinfo_id", "document_date", "block_id", "janjangpanen",
		"kgoutputpanen", "brondolan", "premibrondolan", "premi_lebihbasis1", "premi_lebihbasis2", "premi_lebihbasis3", "premipokoktinggi",
		"premi_hariminggu", "premi_harilibur", "premi_hariliburspecial", "premimekanis", "is_deleted"}}}
}

// premiPanenSQL: $1 BU, $2 first day, $3 day after the last.
const premiPanenSQL = `SELECT to_char(p.document_date, 'YYYY-MM-DD'), p.employee_workinfo_id, COALESCE(p.block_id, 0), count(*),
       COALESCE(sum(p.janjangpanen), 0)::float8, COALESCE(sum(p.kgoutputpanen), 0)::float8, COALESCE(sum(p.brondolan), 0)::float8,
       COALESCE(sum(p.premibrondolan), 0)::float8,
       COALESCE(sum(COALESCE(p.premi_lebihbasis1, 0) + COALESCE(p.premi_lebihbasis2, 0) + COALESCE(p.premi_lebihbasis3, 0)), 0)::float8,
       COALESCE(sum(p.premipokoktinggi), 0)::float8,
       COALESCE(sum(COALESCE(p.premi_hariminggu, 0) + COALESCE(p.premi_harilibur, 0) + COALESCE(p.premi_hariliburspecial, 0)), 0)::float8,
       COALESCE(sum(p.premimekanis), 0)::float8
FROM "HR".trx_premipanen p
WHERE p.is_deleted = false AND p.businessunit_id = $1::bigint AND p.document_date >= $2::date AND p.document_date < $3::date
  AND p.employee_workinfo_id IS NOT NULL
GROUP BY 1, 2, 3`

type premiPanenRow struct {
	tgl                                                  string
	emp, block, baris                                    int64
	jjg, kg, brd, pBrd, pLebih, pPokok, pLibur, pMekanis float64
}

func (PremiPanen) Run(ctx context.Context, tx pgx.Tx, u *route.Unit, p Params) (*Result, error) {
	rows, err := tx.Query(ctx, premiPanenSQL, u.ID, p.From.Format("2006-01-02"), p.ToExclusive().Format("2006-01-02"))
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
	var raw []premiPanenRow
	for rows.Next() {
		var x premiPanenRow
		if err := rows.Scan(&x.tgl, &x.emp, &x.block, &x.baris, &x.jjg, &x.kg, &x.brd, &x.pBrd, &x.pLebih, &x.pPokok, &x.pLibur, &x.pMekanis); err != nil {
			return nil, err
		}
		if only != nil && !only[u.Blocks[x.block].DivisionID] {
			continue
		}
		raw = append(raw, x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return premiPanenResult(u, raw), nil
}

var premiPanenCols = []Column{
	{ID: "afdeling", Label: "Afdeling", Type: "text"},
	{ID: "pemanen", Label: "Pemanen", Type: "text"},
	{ID: "tgl", Label: "Tanggal", Type: "date"},
	{ID: "blok", Label: "Blok", Type: "text"},
	{ID: "nik", Label: "NIK", Type: "text"},
	{ID: "nama", Label: "Nama", Type: "text"},
	{ID: "baris", Label: "Baris Premi", Type: "int", Sum: true},
	{ID: "janjang", Label: "Janjang", Type: "num", Unit: "jjg", Decimals: 0, Sum: true},
	{ID: "kg_output", Label: "Kg Output", Type: "num", Unit: "kg", Decimals: 2, Sum: true},
	{ID: "brondolan", Label: "Brondolan", Type: "num", Unit: "kg", Decimals: 2, Sum: true},
	{ID: "premi_brondolan", Label: "Premi Brondolan", Type: "num", Unit: "Rp", Decimals: 2, Sum: true},
	{ID: "premi_lebih_basis", Label: "Premi Lebih Basis", Type: "num", Unit: "Rp", Decimals: 2, Sum: true},
	{ID: "premi_pokok_tinggi", Label: "Premi Pokok Tinggi", Type: "num", Unit: "Rp", Decimals: 2, Sum: true},
	{ID: "premi_hari_libur", Label: "Premi Hari Libur", Type: "num", Unit: "Rp", Decimals: 2, Sum: true},
	{ID: "premi_mekanis", Label: "Premi Mekanis", Type: "num", Unit: "Rp", Decimals: 2, Sum: true},
	{ID: "premi_total", Label: "Premi Total", Type: "num", Unit: "Rp", Decimals: 2, Sum: true},
	{ID: "premi_per_kg", Label: "Premi per Kg", Type: "num", Unit: "Rp/kg", Decimals: 2, Num: "premi_total", Den: "kg_output", Scale: 1},
}

// premiPanenResult labels and orders the rows (separate from SQL for tests).
func premiPanenResult(u *route.Unit, raw []premiPanenRow) *Result {
	out := make([]Row, 0, len(raw))
	people := map[int64]bool{}
	for _, x := range raw {
		people[x.emp] = true
		b, ok := u.Blocks[x.block]
		blok, afd, afdKey := b.Code, "-", "0"
		switch {
		case x.block == 0:
			blok = "TANPA BLOK"
		case !ok || blok == "":
			blok = "#" + strconv.FormatInt(x.block, 10)
		}
		if d, ok := u.Division(b.DivisionID); ok {
			afd, afdKey = d.Code, strconv.FormatInt(d.ID, 10)
			if afd == "" {
				afd = "#" + afdKey
			}
		}
		label, nik, name := employeeLabel(u, x.emp)
		total := x.pBrd + x.pLebih + x.pPokok + x.pLibur + x.pMekanis
		out = append(out, Row{"afdeling": afd, "afdeling_id": afdKey, "pemanen": label, "employee_workinfo_id": strconv.FormatInt(x.emp, 10),
			"tgl": x.tgl, "blok": blok, "nik": nik, "nama": name, "baris": x.baris, "janjang": x.jjg, "kg_output": Round(x.kg, 6),
			"brondolan": Round(x.brd, 6), "premi_brondolan": Round(x.pBrd, 6), "premi_lebih_basis": Round(x.pLebih, 6),
			"premi_pokok_tinggi": Round(x.pPokok, 6), "premi_hari_libur": Round(x.pLibur, 6), "premi_mekanis": Round(x.pMekanis, 6),
			"premi_total": Round(total, 6), "premi_per_kg": ratio(total, x.kg)})
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		for _, k := range []string{"afdeling", "pemanen", "tgl", "blok"} {
			if a[k] != b[k] {
				return a[k].(string) < b[k].(string)
			}
		}
		return false
	})
	total, groups := Totals(premiPanenCols, out, "afdeling_id", "afdeling")
	total["premi_per_kg"] = ratio(asFloat(total["premi_total"]), asFloat(total["kg_output"]))
	for i := range groups {
		g := groups[i].Total
		g["premi_per_kg"] = ratio(asFloat(g["premi_total"]), asFloat(g["kg_output"]))
	}
	notes := []string{"Premi panen hasil hitung DOPIMS dibaca apa adanya. Premi total = premi brondolan + lebih basis (1–3) + pokok tinggi + hari libur (Minggu, libur, libur khusus) + mekanis; per karyawan per bulan sama dengan premi panen di daftar upah. Afdeling mengikuti blok."}
	if u.EmployeesErr != "" {
		notes = append(notes, "NIK dan nama belum bisa dibaca (ditampilkan id pekerja): "+u.EmployeesErr)
	}
	if len(out) == 0 {
		notes = append(notes, "Belum ada data premi panen pada periode ini.")
	} else {
		notes = append(notes, strconv.Itoa(len(people))+" pemanen.")
	}
	return &Result{Columns: premiPanenCols, Rows: out, Groups: groups, Total: total, Notes: notes, Drill: []string{"afdeling", "pemanen", "tgl", "blok"}}
}
