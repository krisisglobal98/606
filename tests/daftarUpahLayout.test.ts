import assert from 'node:assert/strict'
import { test } from 'node:test'
import { buildDaftarUpah, daftarUpahHtml, daftarUpahSheet, duPrintZoom, duText, DU_COLUMNS, periodLabel, printDate, printTime, type DuHead } from '@/pages/report/Dopims/daftarUpahLayout'
import { sheetXml } from '@/utils/xlsx'

// Made-up rows (no real names or numbers): two statuses, two afdeling, ids out of order.
const row = (id: string, status: string, divisi: string, gaji: number, periode = '2026-11') => ({ id, status, divisi, periode, nama: `K${id}`, nik: `E${id}`, hk: 20, gaji_pokok: gaji, take_home_pay: gaji - 10, jam_lembur: 1.5, tgl_absensi_terakhir: '2026-11-30' })
const rows = [row('12', 'KHT', 'AFDELING-02', 300), row('3', 'PBT', 'AFDELING-01', 50), row('10', 'KHT', 'AFDELING-01', 200), row('9', 'KHT', 'AFDELING-01', 100)]
const head: DuHead = { unit: 'BU-X · Kebun X', period: 'NOVEMBER 2026', filters: [['Afdeling', 'All'], ['Status', 'All']], printedAt: new Date(2026, 11, 14, 8, 5, 3) }

test('daftar upah: status → afdeling, row id order, running number, totals per afdeling and status', () => {
  const lines = buildDaftarUpah(rows)
  const shape = lines.map((l) => (l.kind === 'row' ? `${l.values.no}:${l.values.id}` : `${l.kind}:${'label' in l ? l.label : ''}`))
  assert.deepEqual(shape, ['1:9', '2:10', 'total:Total Afdeling -> AFDELING-01', '3:12', 'total:Total Afdeling -> AFDELING-02', 'grand:Grand Total :', '4:3', 'total:Total Afdeling -> AFDELING-01', 'grand:Grand Total :'])
  const t = lines[2]!
  assert.equal(t.kind === 'total' && t.values.gaji_pokok, 300)
  const g = lines[5]!
  assert.equal(g.kind === 'grand' && g.values.take_home_pay, 570)
  assert.equal(g.kind === 'grand' && g.values.hk, 60)
  const r0 = lines[0]!
  assert.equal(r0.kind === 'row' && r0.values.tgl_absensi_terakhir, '30-11-2026')
})

test('daftar upah: a band per month only when the period spans months', () => {
  assert.equal(buildDaftarUpah(rows).some((l) => l.kind === 'periode'), false)
  const two = buildDaftarUpah([...rows, row('1', 'KHT', 'AFDELING-01', 1, '2026-12')])
  assert.deepEqual(two.filter((l) => l.kind === 'periode').map((l) => 'label' in l && l.label), ['Periode : NOVEMBER 2026', 'Periode : DESEMBER 2026'])
  assert.equal(periodLabel('2026-11-01', '2026-11-30'), 'NOVEMBER 2026')
  assert.equal(periodLabel('2026-11-01', '2026-12-31'), 'NOVEMBER 2026 – DESEMBER 2026')
})

test('daftar upah: numbers as printed, html and sheet heads', () => {
  const col = (id: string) => DU_COLUMNS.find((c) => c.id === id)!
  assert.equal(duText(col('gaji_pokok'), 4149256.4), '4,149,256')
  assert.equal(duText(col('jam_lembur'), 0), '0.00')
  assert.equal(duText(col('gaji_pokok'), null), '')
  assert.equal(printDate(head.printedAt), '14-Dec-2026')
  assert.equal(printTime(head.printedAt), '8:05.03')
  assert.equal(duPrintZoom(1000), 1)
  assert.equal(duPrintZoom(3060), 0.5)

  const lines = buildDaftarUpah(rows)
  const html = daftarUpahHtml(lines, head)
  assert.match(html, /<th colspan="11">Hari Kerja<\/th>/)
  assert.match(html, /<th colspan="20">Potongan<\/th>/)
  assert.match(html, /size: A3 landscape/)
  assert.match(html, /Total Afdeling -&gt; AFDELING-01/)

  const sh = daftarUpahSheet(lines, head)
  assert.equal(sh.rows[sh.headRows - 1]!.length, DU_COLUMNS.length)
  const x = sheetXml(sh.rows, { widths: sh.widths, freezeRows: sh.headRows, page: sh.page })
  assert.match(x, /orientation="landscape"/)
  assert.match(x, /fitToWidth="1"/)
  assert.match(x, /<pageSetUpPr fitToPage="1"\/>/)
  // Schema order: mergeCells before pageMargins.
  assert.ok(x.indexOf('<mergeCells') < x.indexOf('<pageMargins'))
})
