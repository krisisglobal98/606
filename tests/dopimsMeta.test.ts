/** Laporan DOPIMS: drilldown totals, tree, flags and quick periods. */
import assert from 'node:assert/strict'
import { describe, test } from 'node:test'
import { aggregate, buildDrill, flagTone, isFlagged, matchingPreset, presetPeriod, toCsv, visibleNodes } from '../src/pages/report/Dopims/dopimsMeta.ts'
import type { DopimsColumn, DopimsRow } from '../src/services/report/dopimsReportService.ts'

const cols: DopimsColumn[] = [
  { id: 'afdeling', label: 'Afdeling', type: 'text' },
  { id: 'blok', label: 'Blok', type: 'text' },
  { id: 'tgl', label: 'Tanggal', type: 'date' },
  { id: 'janjang', label: 'Janjang', type: 'int', sum: true },
  { id: 'kg', label: 'Kg', type: 'num', sum: true },
  { id: 'bjr', label: 'BJR', type: 'num', num: 'kg', den: '_jjg_bjr', scale: 1 },
  { id: 'akp', label: 'AKP', type: 'num', num: 'janjang', den: '_pokok', scale: 100 },
  { id: 'tanda', label: 'Tanda', type: 'text' },
]
const rows: DopimsRow[] = [
  { afdeling: '01', afdeling_id: '11', blok: 'A01', tgl: '2026-11-02', janjang: 100, kg: 2000, _jjg_bjr: 100, bjr: 20, _pokok: 500, akp: 20, tanda: '' },
  { afdeling: '01', afdeling_id: '11', blok: 'A01', tgl: '2026-11-03', janjang: 50, kg: 0, _jjg_bjr: 0, bjr: null, _pokok: 500, akp: 10, tanda: 'MERAH' },
  { afdeling: '01', afdeling_id: '11', blok: 'A02', tgl: '2026-11-02', janjang: 30, kg: 300, _jjg_bjr: 30, bjr: 10, _pokok: 0, akp: null, tanda: '' },
  // Same code, another afdeling id: stays a group of its own.
  { afdeling: '01', afdeling_id: '99', blok: 'Z01', tgl: '2026-11-02', janjang: 1, kg: 1, _jjg_bjr: 1, bjr: 1, _pokok: 10, akp: 10, tanda: '' },
]

describe('Laporan DOPIMS drilldown', () => {
  test('sums add up; ratios come from the sums of their parts, never an average', () => {
    const a = aggregate(cols, rows.slice(0, 3))
    assert.equal(a.janjang, 180)
    assert.equal(a.kg, 2300)
    // BJR over the rows that have one: 2300 kg ÷ 130 janjang (not the average of 20 and 10).
    assert.equal(Number(a.bjr).toFixed(4), (2300 / 130).toFixed(4))
    // AKP: 180 janjang ÷ 1000 palms.
    assert.equal(a.akp, 18)
    assert.equal(a.tanda, null)
  })

  test('tree by level, groups by id, first level takes the exact server totals', () => {
    const tree = buildDrill(cols, rows, ['afdeling', 'blok', 'tgl'], { '11': { janjang: 180, hk: 7 } })
    assert.equal(tree.length, 2)
    const g = tree.find((n) => n.key === '|11')!
    assert.equal(g.values.hk, 7)
    assert.deepEqual(g.children.map((c) => c.label), ['A01', 'A02'])
    const a01 = g.children[0]!
    assert.equal(a01.values.janjang, 150)
    assert.equal(a01.values.akp, 15)
    assert.equal(a01.children.length, 2)
    assert.equal(a01.children[1]!.row?.tanda, 'MERAH')
  })

  test('visible rows follow the open groups', () => {
    const tree = buildDrill(cols, rows, ['afdeling', 'blok', 'tgl'])
    assert.equal(visibleNodes(tree, new Set()).length, 2)
    const open = new Set(['|11', '|11|A01'])
    const vis = visibleNodes(tree, open)
    assert.deepEqual(vis.map((v) => v.node.label), ['01', 'A01', '2026-11-02', '2026-11-03', 'A02', '01'])
    assert.equal(vis[0]!.open, true)
  })

  test('flags and quick periods', () => {
    assert.equal(flagTone('MERAH'), 'danger')
    assert.equal(flagTone('KOSONG: SPB'), 'warning')
    assert.equal(flagTone('BJR bulan 2026-10'), 'info')
    assert.equal(isFlagged({ tanda: '' }), false)
    assert.equal(isFlagged({ tanda: 'MERAH' }), true)
    assert.equal(isFlagged({ bjr_period_note: 'BJR bulan 2026-10' }), true)
    const now = new Date(2026, 11, 10)
    assert.deepEqual(presetPeriod('lastMonth', now), { dateFrom: '2026-11-01', dateTo: '2026-11-30' })
    assert.deepEqual(presetPeriod('last7', now), { dateFrom: '2026-12-04', dateTo: '2026-12-10' })
    assert.equal(matchingPreset('2026-12-01', '2026-12-10', now), 'month')
    assert.equal(matchingPreset('2026-12-02', '2026-12-10', now), null)
  })
})

describe('toCsv', () => {
  const c: DopimsColumn[] = [
    { id: 'masa', label: 'Masa', type: 'text' },
    { id: 'id_penerima', label: 'ID Penerima', type: 'text' },
    { id: 'bruto', label: 'Bruto', type: 'num', unit: 'Rp' },
  ]
  const rows: DopimsRow[] = [{ masa: '2026-01', id_penerima: '0123456789012345', bruto: 1500.5 }]
  test('every column with labels by default', () => {
    assert.equal(toCsv(c, rows), '"Masa","ID Penerima","Bruto (Rp)"\r\n"2026-01","0123456789012345",1500.5\r\n')
  })
  test('the export layout: given ids, in order, headed by id', () => {
    assert.equal(toCsv(c, rows, ['bruto', 'id_penerima']), '"bruto","id_penerima"\r\n1500.5,"0123456789012345"\r\n')
  })
})
