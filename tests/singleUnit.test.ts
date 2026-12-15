/**
 * "Satu satuan" measures (Qty of Rekap LMTO): rows hold HK, Ltr, Kg, Pcs… Each unit is its own SUM; the Qty column
 * shows the value only where a row has one unit, so quantities of different units are never added up, at any level
 * the user opens or closes. Rupiah and ratios keep their own formulas (ratio = Σ numerator ÷ Σ denominator per row).
 */
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { createEngine, singleUnit } from '@/semantic/measureEngine'
import type { Dataset } from '@/types/contracts'
import { agg, SALES } from './fixtures'

test('one unit: its value; zero kept when it is the only unit', () => {
  assert.equal(singleUnit([12.5, null, null]), 12.5)
  assert.equal(singleUnit([null, 0, null]), 0)
  assert.equal(singleUnit([null, 7, 0]), 7) // another unit present but zero: still one unit with a quantity
})

test('mixed units or nothing: empty, never a sum', () => {
  assert.equal(singleUnit([3, 4, null]), null) // e.g. Ltr + Kg in Bahan
  assert.equal(singleUnit([null, null, null]), null) // e.g. Premi, no quantity
  assert.equal(singleUnit([]), null)
  assert.equal(singleUnit([0, 0]), null)
})

const LMTO: Dataset = {
  ...SALES,
  fields: [
    { id: 'qty_hk', label: 'Qty HK', kind: 'measure', dataType: 'number', decimals: 2, calc: { kind: 'base' } },
    { id: 'qty_ltr', label: 'Qty LTR', kind: 'measure', dataType: 'number', decimals: 2, calc: { kind: 'base' } },
    { id: 'qty_kg', label: 'Qty KG', kind: 'measure', dataType: 'number', decimals: 2, calc: { kind: 'base' } },
    { id: 'qty', label: 'Qty', kind: 'measure', dataType: 'number', decimals: 2, calc: { kind: 'single', parts: ['qty_hk', 'qty_ltr', 'qty_kg'] } },
    { id: 'rupiah', label: 'Rupiah', kind: 'measure', dataType: 'number', decimals: 2, calc: { kind: 'base' } },
    { id: 'luas', label: 'Luas', kind: 'measure', dataType: 'number', decimals: 2, calc: { kind: 'base' } },
    { id: 'rp_ha', label: 'Rp/Ha', kind: 'measure', dataType: 'number', decimals: 2, calc: { kind: 'ratio', num: 'rupiah', den: 'luas', scale: 1 } },
  ],
  kpi: { actual: 'rupiah', target: null, achievement: null },
}

test('every hierarchy level: Qty only where the row has one unit; Rp/Ha from the sums of the row', () => {
  const e = createEngine(LMTO, [])
  // Detil Glifosat (Ltr), Detil Metil Metsulfuron (Kg), their parent Uraian Bahan, and the grand total with Supervisi (HK).
  const glifosat = agg({ qty_ltr: 120, rupiah: 6_000_000, luas: 30 })
  const metil = agg({ qty_kg: 2.5, rupiah: 1_000_000, luas: 20 })
  const bahan = agg({ qty_ltr: 120, qty_kg: 2.5, rupiah: 7_000_000, luas: 40 }) // blocks counted once: 40, not 50
  const total = agg({ qty_hk: 10, qty_ltr: 120, qty_kg: 2.5, rupiah: 9_000_000, luas: 40 })
  assert.equal(e.cell('qty', 'value', glifosat, total), 120)
  assert.equal(e.cell('qty', 'value', metil, total), 2.5)
  assert.equal(e.cell('qty', 'value', bahan, total), null) // not 122.5
  assert.equal(e.cell('qty', 'value', total, total), null)
  assert.equal(e.cell('rupiah', 'value', bahan, total), 7_000_000) // rupiah adds up
  assert.equal(e.cell('rp_ha', 'value', bahan, total), 175_000) // 7.000.000 ÷ 40, not 200.000 + 50.000
  assert.equal(e.cell('rp_ha', 'value', total, total), 225_000)
})

test('Qty is not additive (no Contribution %, Count, Average offered)', () => {
  const e = createEngine(LMTO, [])
  assert.equal(e.defs.get('qty')!.additive, false)
  assert.ok(!e.calcsFor('qty').some((c) => c.id === 'contribution'))
})
