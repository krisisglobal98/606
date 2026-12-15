/** Cetak / PDF of the result table: every column fits the page; export file names from the report name. */
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { printFit, safeFileName } from '../src/pages/Analysis/grid/printFit.ts'

test('a table narrower than A4 landscape prints at full size on A4', () => {
  assert.deepEqual(printFit(800), { page: 'A4', zoom: 1 })
  assert.deepEqual(printFit(0), { page: 'A4', zoom: 1 })
})

test('a wider table is scaled down on A4 while it stays readable', () => {
  const f = printFit(1400)
  assert.equal(f.page, 'A4')
  assert.ok(f.zoom < 1 && f.zoom >= 0.6, String(f.zoom))
  assert.ok(Math.abs(1400 * f.zoom - (277 / 25.4) * 96) < 0.5)
})

test('a very wide table goes on A3 and still fits its width (never cut off)', () => {
  for (const w of [2500, 4300, 9000]) {
    const f = printFit(w)
    assert.equal(f.page, 'A3', String(w))
    assert.ok(w * f.zoom <= (400 / 25.4) * 96 + 0.5, String(w))
  }
})

test('file names come from the report name; characters Windows refuses become "-"', () => {
  assert.equal(safeFileName('Pemeliharaan - Per Blok'), 'Pemeliharaan - Per Blok')
  assert.equal(safeFileName('Pemeliharaan - Premi Supir/Operator'), 'Pemeliharaan - Premi Supir-Operator')
  assert.equal(safeFileName('a:b*c?"d<e>f|g\\h'), 'a-b-c-d-e-f-g-h')
  assert.equal(safeFileName('  Laporan   ...  '), 'Laporan')
  assert.equal(safeFileName('x'.repeat(300)).length, 120)
})

test('without a usable name the old default name is kept (Analisis page)', () => {
  assert.equal(safeFileName(undefined), 'dod-analisis-tabel')
  assert.equal(safeFileName(''), 'dod-analisis-tabel')
  assert.equal(safeFileName('///'), 'dod-analisis-tabel')
})
