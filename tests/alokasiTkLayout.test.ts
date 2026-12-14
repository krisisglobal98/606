import assert from 'node:assert/strict'
import { test } from 'node:test'
import { alokasiTkHtml, alokasiTkSheet, atPeriod, buildAlokasiTk, DAYS } from '@/pages/report/Dopims/alokasiTkLayout'
import { sheetXml } from '@/utils/xlsx'
import type { DopimsRow } from '@/services/report/dopimsReportService'

const days = (f: (d: number) => number | null) => Object.fromEntries(DAYS.map((d) => [`d${d}`, f(d)]))
// The gate sends total as a boolean: wider than DopimsRow says.
const rows = [
  { bagian: '1. Attendance/Absensi Karyawan', uraian: 'HD', sat: 'HK', ...days((d) => (d <= 30 ? 10 : null)) },
  { bagian: '1. Attendance/Absensi Karyawan', uraian: 'Total Attendance/Absensi', sat: '', total: true, ...days((d) => (d <= 30 ? 12 : null)) },
  { bagian: '5. Varian', uraian: '% Teralokasi', sat: '%', dec: 2, ...days(() => 100) },
] as unknown as DopimsRow[]

test('alokasi tk: a section head before its rows, values per date, totals marked', () => {
  const lines = buildAlokasiTk(rows)
  assert.deepEqual(lines.map((l) => `${l.kind}:${l.label}`), ['section:1. Attendance/Absensi Karyawan', 'row:HD', 'total:Total Attendance/Absensi', 'section:5. Varian', 'row:% Teralokasi'])
  const hd = lines[1]!
  assert.ok(hd.kind === 'row' && hd.values.length === 31 && hd.values[0] === 10 && hd.values[30] === null)
  assert.equal(atPeriod('2026-11'), '2026 - NOVEMBER')
})

test('alokasi tk: html and sheet', () => {
  const lines = buildAlokasiTk(rows)
  const head = { company: 'PT X', location: 'BU-X', month: '2026-11' }
  const html = alokasiTkHtml(lines, head)
  assert.match(html, /<th colspan="31">TANGGAL<\/th>/)
  assert.match(html, />100\.00</)
  const sh = alokasiTkSheet(lines, head)
  const x = sheetXml(sh.rows, { widths: sh.widths, freezeRows: sh.headRows, freezeCols: 2, page: sh.page })
  assert.match(x, /<mergeCell ref="C6:AG6"\/>/)
  assert.match(x, /<mergeCell ref="B6:B7"\/>/)
})
