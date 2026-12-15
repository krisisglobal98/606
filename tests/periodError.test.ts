/**
 * The period check of the filter modal (Analisis and saved reports): Terapkan stays off while it reports a problem, so
 * a half-changed or out-of-range period is never run (SIT finding T1: an inverted range applied 16–16 Dec).
 */
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { periodError } from '../src/pages/Analysis/period.ts'

const p = (dateFrom: string, dateTo: string, reportDate?: string | null) => periodError({ dateFrom, dateTo, reportDate })

test('a normal period, with or without a report date inside it, is fine', () => {
  assert.equal(p('2026-12-01', '2026-12-16'), null)
  assert.equal(p('2026-12-16', '2026-12-16'), null)
  assert.equal(p('2026-12-01', '2026-12-16', null), null)
  assert.equal(p('2026-12-01', '2026-12-16', '2026-12-01'), null)
  assert.equal(p('2026-12-01', '2026-12-16', '2026-12-16'), null)
})

test('start after end is refused, whichever date was changed first', () => {
  assert.equal(p('2026-12-16', '2026-12-01')?.field, 'period')
  assert.match(p('2026-12-16', '2026-12-01')!.message, /Tanggal mulai harus sebelum tanggal akhir/)
})

test('an empty date (cleared input) is refused', () => {
  assert.equal(p('', '2026-12-16')?.field, 'period')
  assert.equal(p('2026-12-01', '')?.field, 'period')
})

test('years outside 1900–2100 are refused (the source cannot handle 0001 or 9999)', () => {
  assert.match(p('0001-01-01', '9999-12-31')!.message, /1900 dan 2100/)
  assert.equal(p('1899-12-31', '2026-01-01')?.field, 'period')
  assert.equal(p('2026-01-01', '2101-01-01')?.field, 'period')
  assert.equal(p('1900-01-01', '2100-12-31'), null)
})

test('a report date outside the period is refused', () => {
  assert.equal(p('2026-11-01', '2026-11-30', '2020-01-01')?.field, 'reportDate')
  assert.equal(p('2026-11-01', '2026-11-30', '2026-12-01')?.field, 'reportDate')
  assert.match(p('2026-11-01', '2026-11-30', '2026-10-31')!.message, /Tanggal laporan harus di dalam periode/)
})

test('a period problem is reported before a report date problem', () => {
  assert.equal(p('2026-12-16', '2026-12-01', '2020-01-01')?.field, 'period')
})
