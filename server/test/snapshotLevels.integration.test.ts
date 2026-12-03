/**
 * Snapshot measures at every grouping level (PostgreSQL TEMP table, rolled back).
 *
 * Upkeep per block like DO_PIMS_REPORT.upkeep.tbl_101002: one row per block × jobcode × day, block area repeated on
 * every row. Entity = block. Layout jobcode → block with subtotals:
 *   G1 (10 ha): jobcode A on 01-01 (5 ha worked) and 01-02 (3 ha), jobcode B on 01-01 (10 ha)
 *   G2 (20 ha): jobcode A on 01-01 (4 ha)
 * Area must be taken once per block at each level: jobcode A = 30 ha, jobcode B = 10 ha, grand total = 30 ha
 * (not 40 = per-leaf sum). Rotation as ratio worked / area follows the same rule: A = 12/30, B = 10/10, total = 22/30.
 */
import assert from 'node:assert/strict'
import { after, before, describe, test } from 'node:test'
import pg from 'pg'
import { SqlBuilder, levelOf } from '../src/analytics/sqlBuilder.ts'
import type { SemanticModel } from '../src/datasets/semantic.ts'
import type { TableMetadata } from '../src/dw/metadata.ts'
import { dialectOf } from '../src/dw/sql.ts'

const host = process.env.DOD_DB_HOST
const skip = host ? false : 'set DOD_DB_* (.env) to run the snapshot SQL test on a TEMP table'

const col = (name: string, dataType: string, typeCategory: 'string' | 'number' | 'date', ordinal: number) => ({ name, ordinal, dataType, typeCategory, nullable: true, defaultValue: null, comment: null, stats: null })
const table = { schema: 'pg_temp', name: 't_upk', kind: 'table', estimatedRows: null, totalBytes: null, columnCount: 5, comment: null, lastAnalyzedAt: null, canSelect: true, indexes: [],
  columns: [col('tanggal', 'date', 'date', 1), col('blok', 'text', 'string', 2), col('jobcode', 'text', 'string', 3), col('luas', 'numeric', 'number', 4), col('fisik', 'numeric', 'number', 5)] } as unknown as TableMetadata

const model: SemanticModel = {
  version: 1,
  sources: [{ alias: 'actual', table: 't_upk', label: 'Upkeep', role: 'actual', dateColumn: 'tanggal' }],
  dimensions: [{ id: 'blok', label: 'Blok', columns: { actual: 'blok' } }, { id: 'jobcode', label: 'Jobcode', columns: { actual: 'jobcode' } }],
  measures: [
    { id: 'luas', label: 'Luas', unit: 'ha', decimals: 2, type: 'snapshot', source: 'actual', column: 'luas' },
    { id: 'fisik', label: 'Fisik', unit: 'ha', decimals: 2, type: 'sum', source: 'actual', column: 'fisik' },
  ],
  entity: ['blok'],
  kpi: { actual: 'fisik', target: null },
  scopeFields: [],
  filterFields: [],
  defaultLayout: { dimensions: [], measures: ['fisik'] },
} as SemanticModel

describe('snapshot once per entity at every grouping level (TEMP table, rolled back)', { skip }, () => {
  let client: pg.Client
  before(async () => {
    client = new pg.Client({ host, port: Number(process.env.DOD_DB_PORT || 5432), database: process.env.DOD_DB_NAME, user: process.env.DOD_DB_USER, password: process.env.DOD_DB_PASSWORD, application_name: 'dod-test-snapshot-levels' })
    await client.connect()
    await client.query('BEGIN')
    await client.query('CREATE TEMP TABLE t_upk (tanggal date, blok text, jobcode text, luas numeric, fisik numeric) ON COMMIT DROP')
    const rows = [
      ['2026-01-01', 'G1', 'A', 10, 5], ['2026-01-02', 'G1', 'A', 10, 3], ['2026-01-01', 'G1', 'B', 10, 10],
      ['2026-01-01', 'G2', 'A', 20, 4],
    ]
    for (const r of rows) await client.query('INSERT INTO t_upk VALUES ($1, $2, $3, $4, $5)', r)
  })
  after(async () => {
    await client?.query('ROLLBACK').catch(() => undefined)
    await client?.end()
  })

  test('jobcode → blok: leaf, jobcode subtotal and grand total take each block area once', async () => {
    const b = new SqlBuilder(model, 'pg_temp', [table], dialectOf('postgresql'))
    const q = b.build({ dims: ['jobcode', 'blok'], groupingSets: [[0, 1], [0], []], measures: ['luas', 'fisik'], windows: [{ id: 'cur', from: '2026-01-01', to: '2026-01-31' }], filters: [], scope: { kind: 'all' } as never, limit: 100 })
    const rows = (await client.query(q.sql, q.params)).rows as Record<string, unknown>[]
    const got = Object.fromEntries(rows.map((r) => [`${levelOf(Number(r.g), 2)}|${r.d0 ?? ''}|${r.d1 ?? ''}`, [Number(r[q.col('luas', 'cur')]), Number(r[q.col('fisik', 'cur')])]]))
    assert.deepEqual(got, {
      '2|A|G1': [10, 8], '2|A|G2': [20, 4], '2|B|G1': [10, 10],
      '1|A|': [30, 12], '1|B|': [10, 10],
      '0||': [30, 22],
    })
  })
})
