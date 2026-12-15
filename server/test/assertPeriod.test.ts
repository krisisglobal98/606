/** Period check of /api/dw/analytics/query, /grid and /values: same rule as the filter modal, plain messages. */
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { assertPeriod } from '../src/analytics/analyticsService.ts'

const code = (f: { dateFrom: string; dateTo: string; reportDate?: string | null }) => {
  try {
    assertPeriod(f)
    return null
  } catch (e) {
    return { status: (e as { statusCode?: number; status?: number }).statusCode ?? (e as { status?: number }).status, code: (e as { code?: string }).code, message: (e as Error).message }
  }
}

test('valid periods pass', () => {
  assert.equal(code({ dateFrom: '2026-12-01', dateTo: '2026-12-16' }), null)
  assert.equal(code({ dateFrom: '1900-01-01', dateTo: '2100-12-31', reportDate: '2026-12-16' }), null)
  // The API keeps accepting a report date outside the period (saved layouts, API clients); the screen refuses it.
  assert.equal(code({ dateFrom: '2026-11-01', dateTo: '2026-11-30', reportDate: '2026-12-16' }), null)
})

test('inverted period: 400 INVALID_PERIOD', () => {
  const r = code({ dateFrom: '2026-12-16', dateTo: '2026-12-01' })
  assert.equal(r?.code, 'INVALID_PERIOD')
  assert.match(r!.message, /Tanggal mulai harus sebelum tanggal akhir/)
})

test('years outside 1900–2100: 400 INVALID_PERIOD with a plain message, not a database error', () => {
  for (const f of [
    { dateFrom: '0001-01-01', dateTo: '9999-12-31' },
    { dateFrom: '2026-01-01', dateTo: '2101-01-01' },
    { dateFrom: '1899-12-31', dateTo: '2026-01-01' },
    { dateFrom: '2026-01-01', dateTo: '2026-01-31', reportDate: '9999-01-01' },
  ]) {
    const r = code(f)
    assert.equal(r?.code, 'INVALID_PERIOD', JSON.stringify(f))
    assert.match(r!.message, /1900 dan 2100/)
  }
})
