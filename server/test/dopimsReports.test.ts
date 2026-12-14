/**
 * Laporan DOPIMS in DOD API (dod-gate stand-in, no network): the user's scope decides the BUs and afdeling, one BU
 * per request, afdeling-level scopes are passed on as `divisions`, rayon/ownership scopes give nothing (fail-closed),
 * and gate answers reach the user as DOD errors. Plus the configuration.
 */
import assert from 'node:assert/strict'
import { describe, test } from 'node:test'
import pino from 'pino'
import type { User } from '../src/auth/authService.ts'
import { ConfigError, loadConfig } from '../src/config/config.ts'
import type { AccessScope } from '../src/dataAccess/guard.ts'
import { DopimsReportService, RunSchema, type GateFetch } from '../src/dopimsReports/dopimsReportService.ts'
import { AppError } from '../src/http/errors.ts'
import type { Logger } from '../src/log/logger.ts'
import type { QueryMetric } from '../src/log/queryLog.ts'
import { requiredMenus } from '../src/access/menus.ts'

const KEY = 'g'.repeat(40)
const cfg = loadConfig({ NODE_ENV: 'test', DOD_GATE_URL: 'http://127.0.0.1:8182', DOD_GATE_KEY: KEY })
const user: User = { id: 'u1', username: 'budi', name: 'Budi', role: 'viewer' }
const log = pino({ level: 'silent' }) as unknown as Logger

const grant = (unitIds: string[], extra: Record<string, unknown> = {}) => ({ assignmentId: 'a', level: 'BUSINESS_UNIT', unitIds, unitCodes: [], ownership: null, rayon: null, division: null, ...extra })
const scoped = (...grants: ReturnType<typeof grant>[]) => ({ kind: 'scoped', grants, problems: [], snapshot: {}, fingerprint: 'x' }) as unknown as AccessScope

function gate(answer?: (path: string, body: unknown) => { status: number; body: unknown }) {
  const calls: { url: string; key: string | undefined; body: unknown }[] = []
  const f: GateFetch = async (url, init) => {
    const body = init.body ? JSON.parse(init.body) : undefined
    calls.push({ url, key: init.headers['X-DOD-Gate-Key'], body })
    const path = new URL(url).pathname
    const a = answer?.(path, body) ?? (
      path === '/units' ? { status: 200, body: { units: [{ id: '1', code: 'SAM-1', name: 'SAM 1' }, { id: '2', code: 'SAM-2', name: 'SAM 2' }, { id: '3', code: 'AMS-1', name: 'AMS 1' }] } }
      : path.endsWith('/afdeling') ? { status: 200, body: { bu: { id: '1' }, afdeling: [{ id: '11', divisionId: '901', code: '01', name: 'Afd 01' }, { id: '12', divisionId: '902', code: '02', name: 'Afd 02' }] } }
      : { status: 200, body: { rows: [], page: { totalRows: 7 } } })
    return { status: a.status, json: async () => a.body }
  }
  return { f, calls }
}

function service(scope: AccessScope | Error, g = gate()) {
  const denied: string[] = []
  const metrics: QueryMetric[] = []
  const s = new DopimsReportService(cfg, {
    scopeFor: async () => { if (scope instanceof Error) throw scope; return scope },
    denied: (_u, code, target) => denied.push(`${code} ${target}`),
    record: (m) => metrics.push(m),
  }, log, g.f)
  return { s, g, denied, metrics }
}

async function code(p: Promise<unknown>) {
  try {
    await p
  } catch (e) {
    return e instanceof AppError ? `${e.status} ${e.code}` : String(e)
  }
  return 'ok'
}

const body = { bu: '1', dateFrom: '2026-11-01', dateTo: '2026-11-30' }

describe('Laporan DOPIMS (DOD API side)', () => {
  test('configuration: off without DOD_GATE_URL; loopback only; key of 32+ characters', () => {
    assert.equal(loadConfig({ NODE_ENV: 'test' }).gate, null)
    assert.deepEqual(cfg.gate, { url: 'http://127.0.0.1:8182', key: KEY, timeoutMs: 45_000 })
    for (const bad of [{ DOD_GATE_URL: 'http://10.0.0.5:8182' }, { DOD_GATE_URL: 'https://127.0.0.1:8182' }, { DOD_GATE_URL: 'http://127.0.0.1:8182/x' }, { DOD_GATE_KEY: 'short' }]) {
      assert.throws(() => loadConfig({ NODE_ENV: 'test', DOD_GATE_URL: 'http://127.0.0.1:8182', DOD_GATE_KEY: KEY, ...bad }), ConfigError, JSON.stringify(bad))
    }
  })

  test('the API needs the menu dopims', () => {
    assert.deepEqual(requiredMenus('GET', '/api/dopims-reports'), [['dopims']])
    assert.deepEqual(requiredMenus('POST', '/api/dopims-reports/panen-harian/run'), [['dopims']])
  })

  test('BU list follows the scope: unrestricted all, BU grants, afdeling grants (partial), rayon/ownership nothing', async () => {
    assert.deepEqual((await service({ kind: 'unrestricted', fingerprint: 'unrestricted' } as AccessScope).s.units(user)).units.map((u) => u.code), ['SAM-1', 'SAM-2', 'AMS-1'])
    const s = service(scoped(grant(['1']), grant(['2'], { level: 'DIVISION', division: { id: '902', code: '02', name: '' } }), grant(['3'], { level: 'RAYON', rayon: { id: '7', code: 'R', name: '' } })))
    assert.deepEqual((await s.s.units(user)).units.map((u) => [u.code, u.partial]), [['SAM-1', false], ['SAM-2', true]])
  })

  test('no scope: 403 SCOPE_UNRESOLVED, audited, gate never called', async () => {
    const s = service({ kind: 'none', reason: 'NO_ASSIGNMENT', problems: [], fingerprint: 'none' } as AccessScope)
    assert.equal(await code(s.s.run(user, 'panen-harian', body)), '403 SCOPE_UNRESOLVED')
    assert.equal(s.g.calls.length, 0)
    assert.deepEqual(s.denied, ['SCOPE_UNRESOLVED dopims:panen-harian:1'])
  })

  test('a BU outside the scope is refused before dod-gate; rayon-only says why', async () => {
    const s = service(scoped(grant(['2']), grant(['1'], { level: 'RAYON', rayon: { id: '7', code: 'R', name: '' } })))
    try {
      await s.s.run(user, 'panen-harian', body)
      assert.fail('accepted')
    } catch (e) {
      assert.equal((e as AppError).code, 'OUT_OF_SCOPE')
      assert.match((e as AppError).message, /rayon atau kepemilikan/)
    }
    assert.equal(await code(s.s.run(user, 'panen-harian', { ...body, bu: '3' })), '403 OUT_OF_SCOPE')
    assert.equal(s.g.calls.length, 0)
    assert.equal(s.denied.length, 2)
  })

  test('run: the key, the user and an afdeling-level scope go to dod-gate; the query is logged', async () => {
    const s = service(scoped(grant(['1'], { level: 'DIVISION', division: { id: '902', code: '02', name: '' } })))
    const r = await s.s.run(user, 'panen-harian', body)
    assert.deepEqual(r, { rows: [], page: { totalRows: 7 }, source: { id: 'dod', label: 'Server DOD', official: true, note: null } })
    assert.equal(s.g.calls[0]!.url, 'http://127.0.0.1:8182/reports/panen-harian/run')
    assert.equal(s.g.calls[0]!.key, KEY)
    assert.deepEqual(s.g.calls[0]!.body, { ...body, user: 'budi', divisions: ['902'] })
    assert.deepEqual(s.metrics.map((m) => [m.connectionId, m.datasetId, m.kind, m.status, m.rows]), [['dod-gate', 'dopims:panen-harian', 'dopims.report', 'ok', 7]])
    // A whole-BU grant sends no restriction.
    const full = service(scoped(grant(['1'])))
    await full.s.run(user, 'panen-harian', body)
    assert.equal((full.g.calls[0]!.body as { divisions?: unknown }).divisions, undefined)
  })

  test('afdeling list is narrowed to an afdeling-level scope', async () => {
    const s = service(scoped(grant(['1'], { level: 'DIVISION', division: { id: '902', code: '02', name: '' } })))
    assert.deepEqual((await s.s.afdeling(user, '1')).afdeling.map((a) => a.code), ['02'])
    assert.deepEqual((await service(scoped(grant(['1']))).s.afdeling(user, '1')).afdeling.map((a) => a.code), ['01', '02'])
  })

  test('gate answers: its error code and message pass through; down, wrong key, disabled', async () => {
    const tooLong = service(scoped(grant(['1'])), gate(() => ({ status: 400, body: { error: { code: 'PERIOD_TOO_LONG', message: 'Periode laporan ini paling panjang 92 hari.' } } })))
    try {
      await tooLong.s.run(user, 'panen-harian', body)
      assert.fail('accepted')
    } catch (e) {
      assert.deepEqual([(e as AppError).status, (e as AppError).code, (e as AppError).message], [400, 'PERIOD_TOO_LONG', 'Periode laporan ini paling panjang 92 hari.'])
    }
    assert.deepEqual(tooLong.metrics.map((m) => [m.status, m.errorCode]), [['error', 'PERIOD_TOO_LONG']])
    const down: GateFetch = async () => { throw Object.assign(new Error('x'), { name: 'TypeError' }) }
    assert.equal(await code(service(scoped(grant(['1'])), { f: down, calls: [] }).s.run(user, 'panen-harian', body)), '503 GATE_UNAVAILABLE')
    assert.equal(await code(service(scoped(grant(['1'])), gate(() => ({ status: 401, body: {} }))).s.reports()), '503 GATE_UNAVAILABLE')
    const off = new DopimsReportService(loadConfig({ NODE_ENV: 'test' }), { scopeFor: async () => scoped(grant(['1'])), denied: () => {}, record: () => {} }, log)
    assert.equal(await code(off.reports()), '503 GATE_DISABLED')
  })

  test('request shape: one numeric BU, ISO dates, nothing else', () => {
    assert.ok(RunSchema.safeParse(body).success)
    for (const bad of [{ ...body, bu: 'SAM-1' }, { ...body, bu: '1,2' }, { ...body, dateFrom: '1/11/2026' }, { ...body, sql: 'x' }, { ...body, pageSize: 99999 }]) {
      assert.equal(RunSchema.safeParse(bad).success, false, JSON.stringify(bad))
    }
  })
})

describe('Laporan DOPIMS: source DOPIMS Tim Dev', () => {
  const tcfg = loadConfig({ NODE_ENV: 'test', DOD_GATE_URL: 'http://127.0.0.1:8182', DOD_GATE_KEY: KEY, DOD_GATE_TIMDEV_URL: 'http://127.0.0.1:8183' })
  const mk = (c = tcfg, g = gate()) => {
    const metrics: QueryMetric[] = []
    const s = new DopimsReportService(c, { scopeFor: async () => scoped(grant(['1'])), denied: () => {}, record: (m) => metrics.push(m) }, log, g.f)
    return { s, g, metrics }
  }

  test('configuration: off by default; loopback only; key defaults to DOD_GATE_KEY', () => {
    assert.equal(cfg.gateTimdev, null)
    assert.deepEqual(tcfg.gateTimdev, { url: 'http://127.0.0.1:8183', key: KEY, timeoutMs: 45_000 })
    assert.throws(() => loadConfig({ NODE_ENV: 'test', DOD_GATE_URL: 'http://127.0.0.1:8182', DOD_GATE_KEY: KEY, DOD_GATE_TIMDEV_URL: 'http://10.0.0.5:8183' }), ConfigError)
    assert.equal(RunSchema.safeParse({ ...body, source: 'lain' }).success, false)
    assert.deepEqual(requiredMenus('GET', '/api/dopims-reports/sources'), [['dopims']])
  })

  test('sources: Tim Dev listed only when configured, labelled as test data', () => {
    assert.deepEqual(mk(cfg).s.sources().sources.map((x) => x.id), ['dod'])
    const list = mk().s.sources().sources
    assert.deepEqual(list.map((x) => [x.id, x.official]), [['dod', true], ['timdev', false]])
    assert.equal(list[1]!.note, 'Data uji – bukan angka resmi')
  })

  test('requests go to the gate of the chosen source; result and query log carry the source; DOD scope still applies', async () => {
    const t = mk()
    await t.s.units(user, 'timdev')
    const r = (await t.s.run(user, 'panen-harian', RunSchema.parse({ ...body, source: 'timdev' }))) as { source: { id: string } }
    assert.equal(r.source.id, 'timdev')
    assert.ok(t.g.calls.every((c) => c.url.startsWith('http://127.0.0.1:8183/')))
    assert.equal((t.g.calls[1]!.body as Record<string, unknown>).source, undefined) // not passed to the gate
    assert.deepEqual([t.metrics[0]!.connectionId, t.metrics[0]!.datasetId], ['dod-gate-timdev', 'dopims-timdev:panen-harian'])
    await t.s.run(user, 'panen-harian', RunSchema.parse(body))
    assert.ok(t.g.calls[2]!.url.startsWith('http://127.0.0.1:8182/'))
    assert.equal(await code(t.s.run(user, 'panen-harian', RunSchema.parse({ ...body, bu: '2', source: 'timdev' }))), '403 OUT_OF_SCOPE')
  })

  test('Tim Dev not configured, BU outside it, report not yet there: clear messages', async () => {
    assert.equal(await code(mk(cfg).s.reports('timdev')), '503 SOURCE_DISABLED')
    const g = gate((path) => (path.endsWith('/run') ? { status: 409, body: { error: { code: 'BU_UNAVAILABLE', message: 'x' } } } : { status: 409, body: { error: { code: 'REPORT_DISABLED', message: 'tabel X tidak ada' } } }))
    const t = mk(tcfg, g)
    await assert.rejects(t.s.run(user, 'panen-harian', RunSchema.parse({ ...body, source: 'timdev' })), /tidak tersedia di sumber DOPIMS Tim Dev/)
    await assert.rejects(t.s.units(user, 'timdev'), /belum tersedia di sumber DOPIMS Tim Dev: tabel X tidak ada/)
  })
})
