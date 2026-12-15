/** "single" (one unit only) measures: API evaluation and model validation. */
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { singleUnit } from '../src/analytics/analyticsService.ts'
import { SqlBuilder } from '../src/analytics/sqlBuilder.ts'
import { dialectOf } from '../src/dw/sql.ts'
import { SemanticModelSchema, validateModel } from '../src/datasets/semantic.ts'

test('singleUnit: the only unit, never a sum of units', () => {
  assert.equal(singleUnit([5, null]), 5)
  assert.equal(singleUnit([null, 0]), 0)
  assert.equal(singleUnit([5, 3]), null)
  assert.equal(singleUnit([null, null]), null)
})

const model = (parts: string[]) =>
  SemanticModelSchema.parse({
    version: 1,
    sources: [{ alias: 'actual', table: 't', label: 'Aktual', role: 'actual', dateColumn: 'tanggal' }],
    dimensions: [{ id: 'satuan', label: 'Satuan', columns: { actual: 'satuan' } }],
    measures: [
      { id: 'qty_hk', label: 'Qty HK', unit: '', decimals: 2, type: 'sum', source: 'actual', column: 'qty', where: { dim: 'satuan', values: ['HK'] } },
      { id: 'qty_kg', label: 'Qty KG', unit: '', decimals: 2, type: 'sum', source: 'actual', column: 'qty', where: { dim: 'satuan', values: ['KG'] } },
      { id: 'rp', label: 'Rp', unit: '', decimals: 2, type: 'sum', source: 'actual', column: 'rupiah' },
      { id: 'rp_x', label: 'Rasio', unit: '', decimals: 2, type: 'ratio', numerator: 'rp', denominator: 'qty_hk', scale: 1 },
      { id: 'qty', label: 'Qty', unit: '', decimals: 2, type: 'single', parts },
    ],
    entity: [], kpi: { actual: 'rp', target: null }, scopeFields: [], filterFields: [],
    defaultLayout: { dimensions: ['satuan'], measures: ['qty'] },
  })
const meta = [{ schema: 's', name: 't', kind: 'table', estimatedRows: null, totalBytes: null, columnCount: 4, comment: null, lastAnalyzedAt: null, canSelect: true, indexes: [],
  columns: [['tanggal', 'date'], ['satuan', 'string'], ['qty', 'number'], ['rupiah', 'number']].map(([name, typeCategory], i) => ({ name, ordinal: i + 1, dataType: typeCategory, typeCategory, nullable: true, defaultValue: null, comment: null, stats: null })) }] as never

test('valid single measure; its parts are what the SQL reads', () => {
  const m = model(['qty_hk', 'qty_kg'])
  assert.deepEqual(validateModel(m, meta), [])
  const b = new SqlBuilder(m, 's', meta, dialectOf('postgresql'))
  assert.deepEqual(b.baseMeasures(['qty', 'rp']).sort(), ['qty_hk', 'qty_kg', 'rp'])
})

test('parts must be SUM measures, distinct, and exist', () => {
  assert.ok(validateModel(model(['qty_hk', 'rp_x']), meta).some((p) => /SUM/.test(p)))
  assert.ok(validateModel(model(['qty_hk', 'qty_hk']), meta).some((p) => /lebih dari sekali/.test(p)))
  assert.ok(validateModel(model(['qty_hk', 'nope']), meta).some((p) => /tidak ditemukan/.test(p)))
})
