/**
 * DOPIMS scope rows → DOD assignments (src/dataAccess/pimsScope.ts) on the shared organization fixture.
 * Every resulting assignment must also resolve with the normal DOD rules (the guard reads them later).
 */
import assert from 'node:assert/strict'
import { describe, test } from 'node:test'
import { mapPimsScope, PimsScopeRow } from '../src/dataAccess/pimsScope.ts'
import { resolveAssignment } from '../src/dataAccess/scope.ts'
import { asg, ID, rules, snapshot } from './support/dataAccessFixture.ts'

const s = snapshot()
const rows = (...r: Record<string, unknown>[]) => r.map((x) => PimsScopeRow.parse(x))
const map = (r: Record<string, unknown>[], rl = rules) => mapPimsScope(rows(...r), s, rl)
const short = (a: ReturnType<typeof map>['assignments']) => a.map((x) => [x.level, x.orgId, x.subId].filter(Boolean).join(':'))

describe('DOPIMS scope → DOD assignments', () => {
  test('each row becomes its deepest level: division, rayon, unit, company, region, group', () => {
    const r = map([
      { groupcode: ID.FRG, regioncode: ID.PKU, company: ID.SAM, businessunit: ID.SAM1, division_code: ID.DIV01 },
      { groupcode: ID.FRG, company: ID.SAM, businessunit: ID.SAM2, rayon: ID.RAYON_A },
      { company: ID.CLP, businessunit: ID.CLP1 },
      { groupcode: ID.FAP, regioncode: 'ALL', company: ID.BHP },
      { groupcode: 'ALL', regioncode: ID.PKU },
      { groupcode: ID.FAP, regioncode: 'ALL' },
    ])
    assert.deepEqual(r.skipped, [])
    assert.deepEqual(short(r.assignments), [`DIVISION:${ID.SAM1}:${ID.DIV01}`, `RAYON:${ID.SAM2}:${ID.RAYON_A}`, `BUSINESS_UNIT:${ID.CLP1}`, `COMPANY:${ID.BHP}`, `REGION:${ID.PKU}`, `GROUP:${ID.FAP}`])
    for (const a of r.assignments) assert.ok('grant' in resolveAssignment(asg(a), s, rules), `${a.level} resolves`)
  })

  test('numbers are accepted as ids; duplicate rows give one assignment', () => {
    const r = map([{ company: Number(ID.SAM) }, { company: ID.SAM, groupcode: ID.FRG }])
    assert.deepEqual(short(r.assignments), [`COMPANY:${ID.SAM}`])
  })

  test('group ALL with nothing deeper = every active group', () => {
    const r = map([{ groupcode: 'ALL', regioncode: 'ALL' }])
    assert.deepEqual(short(r.assignments), [`GROUP:${ID.FRG}`, `GROUP:${ID.FAP}`])
  })

  test('GMK: listed → GMK level; not listed in DOD_ORG_GMK_HEADER_IDS → its Business Units', () => {
    assert.deepEqual(short(map([{ is_gmk: true, gmkcode: ID.GMK1 }]).assignments), [`GMK:${ID.GMK1}`])
    assert.deepEqual(short(map([{ is_gmk: true, gmkcode: ID.FR_RIAU_1 }]).assignments), [`BUSINESS_UNIT:${ID.SAM1}`, `BUSINESS_UNIT:${ID.CLP1}`])
    assert.deepEqual(map([{ is_gmk: false, gmkcode: ID.GMK1 }]).skipped.map((x) => x.code), ['ROW_EMPTY'], 'gmkcode without is_gmk is not a GMK grant')
  })

  test('Region from the SO tree in DOD: a DOPIMS region becomes its companies', () => {
    const r = map([{ regioncode: ID.PKU }], { ...rules, regionSource: 'so_region' })
    assert.deepEqual(short(r.assignments), [`COMPANY:${ID.SAM}`, `COMPANY:${ID.CLP}`])
  })

  test('fail-closed: unknown ids, contradicting levels, rayon/divisi without unit, empty rows grant nothing', () => {
    const r = map([
      { company: '999999' },
      { businessunit: ID.BHP1, company: ID.SAM },
      { groupcode: ID.FAP, company: ID.SAM },
      { regioncode: ID.BPN, company: ID.SAM },
      { groupcode: ID.FRG, regioncode: ID.BPN },
      { groupcode: ID.FRG, is_gmk: true, gmkcode: ID.GMK1 },
      { company: ID.SAM, division_code: ID.DIV01 },
      { company: 'A06' },
      {},
      { company: ID.CLP },
    ])
    assert.deepEqual(r.skipped.map((x) => [x.row, x.code]), [
      [0, 'ORG_NOT_FOUND'], [1, 'ORG_MISMATCH'], [2, 'ORG_MISMATCH'], [3, 'ORG_MISMATCH'], [4, 'ORG_MISMATCH'], [5, 'ORG_MISMATCH'], [6, 'ORG_MISMATCH'], [7, 'INVALID_ID'], [8, 'ROW_EMPTY'],
    ])
    assert.deepEqual(short(r.assignments), [`COMPANY:${ID.CLP}`], 'the valid row still counts')
  })

  test('no rows = no assignment (the user sees no data until DOPIMS gives a scope)', () => {
    assert.deepEqual(map([]), { assignments: [], skipped: [] })
  })
})
