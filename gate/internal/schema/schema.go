// Package schema checks that the tables and columns a report needs exist and can be read in a database. A missing
// one disables the report there with a message that names it. Also lists the ix_dod_* indexes (warning only).
package schema

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"

	"dod/gate/internal/report"
)

// Missing lists what is absent or unreadable, as "schema.table.column" / "schema.table (tidak bisa dibaca)".
func Missing(ctx context.Context, tx pgx.Tx, needs []report.Need) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, n := range needs {
		key := n.Schema + "." + n.Table
		var readable *bool
		var cols, granted []string
		// A table may be granted per column (DOPIMS grants only the columns a report needs): readable then means
		// every needed column can be read.
		err := tx.QueryRow(ctx, `SELECT has_table_privilege(c.oid, 'SELECT'),
				COALESCE(array_agg(a.attname::text) FILTER (WHERE a.attnum > 0 AND NOT a.attisdropped), '{}'),
				COALESCE(array_agg(a.attname::text) FILTER (WHERE a.attnum > 0 AND NOT a.attisdropped AND has_column_privilege(c.oid, a.attnum, 'SELECT')), '{}')
			FROM pg_class c JOIN pg_namespace s ON s.oid = c.relnamespace
			LEFT JOIN pg_attribute a ON a.attrelid = c.oid
			WHERE s.nspname = $1 AND c.relname = $2 AND c.relkind IN ('r', 'v', 'm', 'p', 'f')
			GROUP BY c.oid`, n.Schema, n.Table).Scan(&readable, &cols, &granted)
		if err == pgx.ErrNoRows {
			if !seen[key] {
				out = append(out, key+" (tabel tidak ada)")
				seen[key] = true
			}
			continue
		}
		if err != nil {
			return nil, err
		}
		have, can := map[string]bool{}, map[string]bool{}
		for _, c := range cols {
			have[c] = true
		}
		for _, c := range granted {
			can[c] = true
		}
		tableOK := readable != nil && *readable
		var unreadable []string
		for _, c := range n.Columns {
			k := key + "." + c
			switch {
			case !have[c]:
				if !seen[k] {
					out = append(out, k)
					seen[k] = true
				}
			case !tableOK && !can[c]:
				unreadable = append(unreadable, c)
			}
		}
		if len(unreadable) > 0 && !seen[key] {
			if len(granted) == 0 {
				out = append(out, key+" (tidak bisa dibaca akun dod-gate)")
			} else {
				out = append(out, key+" (kolom "+strings.Join(unreadable, ", ")+" tidak bisa dibaca akun dod-gate)")
			}
			seen[key] = true
		}
	}
	sort.Strings(out)
	return out, nil
}

// Message for a disabled report.
func Message(missing []string) string {
	return fmt.Sprintf("Laporan ini dinonaktifkan di database ini karena struktur tabel DOPIMS tidak sesuai: %s.", strings.Join(missing, ", "))
}

// Indexes: the ix_dod_* indexes of the database (DOPIMS creates them; without them long periods are slow).
func Indexes(ctx context.Context, tx pgx.Tx) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT schemaname || '.' || indexname FROM pg_indexes WHERE indexname LIKE 'ix\_dod\_%' ORDER BY 1`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// ExpectedIndexes of batch 1 (D:\DOPIMS\_scripts\dod-gate-batch1-indexes.sql).
var ExpectedIndexes = []string{
	"FieldOperation.ix_dod_trx_harvest_block_transdate",
	"FieldOperation.ix_dod_trx_harvest_budiv_transdate",
	"FieldOperation.ix_dod_trx_harvest_quality_harvest",
	"FieldOperation.ix_dod_trx_spb_detail_harvest",
	"FieldOperation.ix_dod_trx_spb_header_budiv_spbdate",
	"FieldOperation.ix_dod_trx_taksasi_header_budiv_transdate",
}
