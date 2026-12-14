import assert from 'node:assert/strict'
import { test } from 'node:test'
import { buildMatrix, dayHead, matrixOptions, matrixSheet, periodDates } from '@/pages/report/Dopims/dateMatrixModel'
import { sheetXml } from '@/utils/xlsx'
import type { DopimsColumn, DopimsRow } from '@/services/report/dopimsReportService'

const cols: DopimsColumn[] = [
  { id: 'afdeling', label: 'Afdeling', type: 'text' },
  { id: 'tgl', label: 'Tanggal', type: 'date' },
  { id: 'karyawan', label: 'Karyawan', type: 'text' },
  { id: 'absen', label: 'Kode Absen', type: 'text' },
  { id: 'hk', label: 'HK', type: 'num', decimals: 2, sum: true },
  { id: 'luas_blok', label: 'Luas Blok', type: 'num', decimals: 2 },
  { id: 'pct', label: 'Hadir', type: 'num', num: 'a', den: 'b', sum: false },
]
// Made-up rows (no real names).
const rows: DopimsRow[] = [
  { afdeling: '01', tgl: '2026-11-01', karyawan: 'E2 · B', absen: 'MG', hk: null },
  { afdeling: '01', tgl: '2026-11-02', karyawan: 'E2 · B', absen: 'HD', hk: 1 },
  { afdeling: '01', tgl: '2026-11-02', karyawan: 'E10 · A', absen: 'HD', hk: 0.5 },
  { afdeling: '01', tgl: '2026-11-02', karyawan: 'E10 · A', absen: 'HD', hk: 0.5 },
  { afdeling: '01', tgl: '2026-12-01', karyawan: 'E10 · A', absen: 'HD', hk: 9 },
]

test('matriks tanggal: which columns qualify', () => {
  const o = matrixOptions(cols)!
  assert.equal(o.date.id, 'tgl')
  assert.deepEqual(o.lines.map((c) => c.id), ['afdeling', 'karyawan', 'absen'])
  // Only columns the report adds up, then text; never a ratio or a per-row figure.
  assert.deepEqual(o.measures.map((c) => c.id), ['hk', 'afdeling', 'karyawan', 'absen'])
  assert.equal(matrixOptions(cols.filter((c) => c.type !== 'date')), null)
})

test('matriks tanggal: period dates, at most 31', () => {
  assert.equal(periodDates('2026-11-01', '2026-11-30')!.length, 30)
  assert.equal(periodDates('2026-12-01', '2026-12-31')!.length, 31)
  assert.equal(periodDates('2026-11-01', '2026-12-02'), null)
  assert.equal(dayHead('2026-11-02', ['2026-11-01', '2026-11-02']), '2')
  assert.equal(dayHead('2026-12-01', ['2026-11-30', '2026-12-01']), '1/12')
})

test('matriks tanggal: numbers add up per line and date, text lists the values', () => {
  const dates = periodDates('2026-11-01', '2026-11-30')!
  const o = matrixOptions(cols)!
  const m = buildMatrix(rows, 'tgl', o.lines[1]!, o.measures[0]!, dates)
  assert.deepEqual(m.lines.map((l) => l.label), ['E2 · B', 'E10 · A'])
  assert.equal(m.lines[1]!.cells[1], 1)
  assert.equal(m.lines[0]!.cells[0], null)
  assert.equal(m.lines[1]!.total, 1)
  assert.equal(m.totals![1], 2)
  assert.equal(m.total, 2) // the December row is outside the period
  const t = buildMatrix(rows, 'tgl', o.lines[1]!, o.lines[2]!, dates)
  assert.deepEqual([t.lines[0]!.cells[0], t.lines[0]!.cells[1], t.totals], ['MG', 'HD', null])

  const sh = matrixSheet(m, 'Laporan', o.lines[1]!, o.measures[0]!)
  const x = sheetXml(sh.rows, { widths: sh.widths, freezeRows: sh.headRows, freezeCols: 1 })
  assert.equal(sh.rows[sh.headRows - 1]!.length, 1 + 30 + 1)
  assert.match(x, /<mergeCell ref="A1:AF1"\/>/)
})
