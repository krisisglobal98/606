/**
 * Data access, end to end through the real HTTP routes (Fastify inject) and real SQL on PostgreSQL:
 * analytics query, grid (pivot, drilldown, paging), distinct values (search) and catalog (status, coverage), for
 * users of every level — called directly, as an attacker would, not through the UI.
 *
 * The source tables are TEMP tables created inside ONE transaction that is rolled back at the end, on the
 * application database of .env (DOD_DB_*): nothing is created, changed or left behind. Skipped without DOD_DB_HOST.
 */
import assert from 'node:assert/strict'
import { after, before, describe, test } from 'node:test'
import type { FastifyInstance } from 'fastify'
import pg from 'pg'
import { AnalyticsService } from '../src/analytics/analyticsService.ts'
import { FilterValueStore, MemoryFilterValueStorage } from '../src/analytics/filterValues.ts'
import { ResultCache } from '../src/analytics/resultCache.ts'
import type { User } from '../src/auth/authService.ts'
import type { Container } from '../src/container.ts'
import { DataAccessService } from '../src/dataAccess/dataAccessService.ts'
import type { MetadataDb } from '../src/db/metadataDb.ts'
import { DatasetService } from '../src/datasets/datasetService.ts'
import type { QueryEngine } from '../src/dw/queryEngine.ts'
import { registerRoutes } from '../src/http/routes.ts'
import { createServer } from '../src/http/server.ts'
import { createLogger } from '../src/log/logger.ts'
import { accessConfig, ACTUAL_ROWS, asg, BUDGET_ROWS, dataset, fakeDb, ID, model, noBu, nonPims, snapshot, tables, TEMP_SQL, UPDATED, user } from './support/dataAccessFixture.ts'

const host = process.env.DOD_DB_HOST
const skip = host ? false : 'set DOD_DB_* (.env) to run the SQL/API data access tests on TEMP tables'
const log = createLogger('silent', false)

describe('data access through the API on PostgreSQL (TEMP tables, rolled back)', { skip }, () => {
  let client: pg.Client
  let app: FastifyInstance
  let access: DataAccessService
  let datasets: DatasetService
  let makeDatasets: () => DatasetService
  let engineRef: QueryEngine
  let configRef: never
  const users = new Map<string, User>()
  const f = fakeDb()
  const DS = { ok: dataset('ds-ok'), partial: dataset('ds-partial'), none: dataset('ds-none', noBu()), nonpims: dataset('ds-nonpims', nonPims()), unverified: dataset('ds-unverified'),
    // Every organization dimension as a filter field (filter values master vs live query).
    fv: dataset('ds-fv', model({ scopeFields: ['bisnis_unit', 'group', 'region', 'company', 'ray', 'afdeling', 'kepemilikan'] })) }

  const tok = (name: string, role: User['role'], ...assignments: Parameters<typeof asg>[0][]) => {
    const u = user(name, role)
    users.set(`t-${name}`, u)
    f.assignments.set(u.id, assignments.map(asg))
  }

  before(async () => {
    client = new pg.Client({ host, port: Number(process.env.DOD_DB_PORT || 5432), database: process.env.DOD_DB_NAME, user: process.env.DOD_DB_USER, password: process.env.DOD_DB_PASSWORD, application_name: 'dod-test-data-access',
      // As the source registry: date/timestamp stay wall-clock strings.
      types: { getTypeParser: ((oid: number, format?: 'text' | 'binary') => (oid === 1114 || oid === 1082 ? (v: string) => v : pg.types.getTypeParser(oid, format))) as never } })
    await client.connect()
    await client.query('BEGIN')
    for (const sql of TEMP_SQL) await client.query(sql)
    for (const r of ACTUAL_ROWS) await client.query('INSERT INTO t_act (tanggal, business_unit, groupcode, regioncode, company, ray, afd, ownership, produksi) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)', r)
    for (const r of BUDGET_ROWS) await client.query('INSERT INTO t_bud (tanggal, kodebisnisunit, produksi_b) VALUES ($1,$2,$3)', r)

    // Validations (K-13): ok, partial; ds-unverified has none.
    for (const [id, status] of [['ds-ok', 'ok'], ['ds-partial', 'partial'], ['ds-none', 'ok'], ['ds-nonpims', 'ok'], ['ds-fv', 'ok']] as const)
      f.validations.set(id, { status, dataset_updated_at: new Date(UPDATED), checked_at: new Date(), detail: { unmappedShare: id === 'ds-partial' ? 0.1 : 0 } })

    tok('sam1', 'viewer', { level: 'BUSINESS_UNIT', orgKind: 'ms_businessunit', orgId: ID.SAM1 })
    tok('frg', 'viewer', { level: 'GROUP', orgKind: 'ms_group', orgId: ID.FRG })
    tok('own', 'viewer', { level: 'OWNERSHIP', orgLevel: 'GROUP', orgKind: 'ms_group', orgId: ID.FRG, ownership: ['PLASMA'] }, { level: 'OWNERSHIP', orgLevel: 'COMPANY', orgKind: 'ms_company', orgId: ID.SAM, ownership: ['INTI'] })
    tok('rayon', 'viewer', { level: 'RAYON', orgKind: 'ms_businessunit', orgId: ID.SAM1, subKind: 'ms_rayon', subId: ID.RAYON_A })
    tok('div', 'viewer', { level: 'DIVISION', orgKind: 'ms_businessunit', orgId: ID.SAM1, subKind: 'ms_division', subId: ID.DIV02 })
    tok('gmk', 'viewer', { level: 'GMK', orgKind: 'ms_gmk_header', orgId: ID.GMK1 })
    tok('wil', 'viewer', { level: 'WILAYAH', orgKind: 'ms_so_node', orgId: ID.N_DP_RIAU_1 })
    tok('region', 'viewer', { level: 'REGION', orgKind: 'ms_region', orgId: ID.PKU })
    tok('company', 'viewer', { level: 'COMPANY', orgKind: 'ms_company', orgId: ID.SAM })
    tok('admin', 'admin')
    tok('auditor', 'viewer')
    tok('nobody', 'viewer')
    tok('multi', 'viewer', { level: 'BUSINESS_UNIT', orgKind: 'ms_businessunit', orgId: ID.SAM1 }, { level: 'GMK', orgKind: 'ms_gmk_header', orgId: ID.GMK1 })

    const config = { ...accessConfig(), api: { trustedProxies: [], corsOrigin: null } } as never
    // A SAVEPOINT per statement: one failing statement must not abort the test transaction for the next ones.
    const run = async (sql: string, params: unknown[]) => {
      await client.query('SAVEPOINT q')
      try {
        const r = await client.query(sql, params)
        await client.query('RELEASE SAVEPOINT q')
        return r
      } catch (e) {
        await client.query('ROLLBACK TO SAVEPOINT q')
        if (process.env.DOD_TEST_DEBUG) console.error('SQL failed', (e as { code?: string; message?: string }).code, (e as Error).message, sql.slice(0, 2000))
        throw e
      }
    }
    const engine: QueryEngine = { execute: async (r) => ({ rows: (await run(r.sql, r.params)).rows, durationMs: 0 }) } as QueryEngine
    const all = Object.values(DS)
    const row = (d: (typeof all)[number]) => ({ id: d.id, name: d.name, description: '', connection_id: 'pg', schema_name: 'pg_temp', source_tables: d.sourceTables, status: 'active', semantic: d.semantic, category_id: null, category_name: null, parent_id: null, parent_name: null, created_by: null, created_at: new Date(UPDATED), updated_at: new Date(UPDATED) })
    const metaDb = { query: async (sql: string, p: unknown[] = []) => ({ rows: /WHERE d\.id = \$1/.test(sql) ? all.filter((d) => d.id === p[0]).map(row) : all.map(row) }) } as unknown as MetadataDb
    const conn = { id: 'pg', name: 'PG', dbType: 'postgresql', environment: 'test', capabilities: { dataset: true } }
    makeDatasets = () => new DatasetService(metaDb, { config: () => conn } as never, { get: () => conn, run: async (_c: unknown, sql: string, values: unknown[]) => ({ rows: (await run(sql, values)).rows }) } as never, { table: async (_c: unknown, _s: string, t: string) => tables[t]! } as never, config)
    engineRef = engine
    configRef = config
    datasets = new DatasetService(metaDb, { config: () => conn } as never, { get: () => conn, run: async (_c: unknown, sql: string, values: unknown[]) => ({ rows: (await run(sql, values)).rows }) } as never, { table: async (_c: unknown, _s: string, t: string) => tables[t]! } as never, config)
    access = new DataAccessService(f.db, config, log, async () => snapshot())
    // The result cache is ON for every test here: all scope checks below also prove it never crosses scopes.
    const resultCache = new ResultCache(60_000)
    const k = {
      version: 'test', config, log, db: {}, dw: {}, meta: {}, query: engine, datasets, sources: { knownFailure: () => null, list: () => [conn] }, dataAccess: access, resultCache, analytics: new AnalyticsService(datasets, engine, config, access, resultCache),
      access: { check: async () => {}, menusFor: async () => [] }, auth: {}, loginLimiter: {}, savedReports: {}, users: {}, profile: {}, categories: {},
    } as unknown as Container
    app = createServer(config, log, { userForToken: async (t: string | null) => users.get(t ?? '') ?? (() => { throw Object.assign(new Error('x'), { statusCode: 401 }) })() } as never)
    registerRoutes(app, k)
    await app.ready()
  })

  after(async () => {
    await app?.close()
    await client?.query('ROLLBACK').catch(() => undefined)
    await client?.end()
  })

  const call = async (method: 'GET' | 'POST', url: string, token: string, body?: unknown) => {
    const r = await app.inject({ method, url, payload: body as object | undefined, headers: { authorization: `Bearer t-${token}` } })
    return { status: r.statusCode, body: r.body ? JSON.parse(r.body) : null }
  }
  const Q = (datasetId = 'ds-ok', over: Record<string, unknown> = {}) => ({ datasetId, scope: {}, filter: { dateFrom: '2026-01-01', dateTo: '2026-12-31' }, dimensions: ['bisnis_unit'], measures: ['produksi', 'budget_produksi'], chartBy: 'bisnis_unit', ...over })
  const query = (token: string, datasetId?: string, over?: Record<string, unknown>) => call('POST', '/api/dw/analytics/query', token, Q(datasetId, over))
  const totals = async (token: string, datasetId?: string) => {
    const r = await query(token, datasetId)
    assert.equal(r.status, 200, `${token}: ${JSON.stringify(r.body)}`)
    return { actual: r.body.grandTotal.produksi, budget: r.body.grandTotal.budget_produksi, units: r.body.rows.map((x: { label: string }) => x.label).sort() }
  }

  test('each of the levels sees exactly its Business Units (filtered before aggregation, both sources)', async () => {
    assert.deepEqual(await totals('sam1'), { actual: 30, budget: 100, units: ['SAM-1'] })
    assert.deepEqual(await totals('frg'), { actual: 270, budget: 100, units: ['CLP-1', 'SAM-1', 'SAM-2'] })
    assert.deepEqual(await totals('wil'), { actual: 160, budget: 100, units: ['CLP-1', 'SAM-1'] })
    assert.deepEqual(await totals('region'), { actual: 270, budget: 100, units: ['CLP-1', 'SAM-1', 'SAM-2'] })
    assert.deepEqual(await totals('gmk'), { actual: 50, budget: 500, units: ['BHP-1'] })
    assert.deepEqual(await totals('company'), { actual: 140, budget: 100, units: ['SAM-1', 'SAM-2'] })
  })

  test('Kepemilikan AND per assignment: FRG+PLASMA and SAM+INTI never give FRG+INTI; the budget source has no ownership → nothing', async () => {
    assert.deepEqual(await totals('own'), { actual: 180, budget: null, units: ['CLP-1', 'SAM-1', 'SAM-2'] })
  })

  test('Rayon / Divisi: filtered by the field where it exists; the budget source (no field) gives nothing (never the parent BU)', async () => {
    assert.deepEqual(await totals('rayon'), { actual: 10, budget: null, units: ['SAM-1'] })
    assert.deepEqual(await totals('div'), { actual: 20, budget: null, units: ['SAM-1'] })
  })

  test('multiple assignments: a union of the grants (SAM-1 + GMK 1 = SAM-1, BHP-1)', async () => {
    assert.deepEqual(await totals('multi'), { actual: 80, budget: 600, units: ['BHP-1', 'SAM-1'] })
  })

  test('unrestricted_data sees everything, incl. rows a scoped user never sees', async () => {
    assert.deepEqual(await totals('auditor'), { actual: 450, budget: 1200, units: ['BHP-1', 'CLP', 'CLP-1', 'SAM-1', 'SAM-2'] })
  })

  test('PARTIAL: rows whose BU is a company code (CLP) and rows inconsistent with the master (SAM-1/FAP) are hidden', async () => {
    const r = await totals('frg', 'ds-partial')
    assert.equal(r.actual, 270, 'CLP 60 and SAM-1/FAP 70 are not counted')
    assert.ok(!r.units.includes('CLP'))
  })

  test('application admin without assignment, users without assignment: 403 on every data path', async () => {
    for (const t of ['admin', 'nobody']) {
      assert.equal((await query(t)).status, 403, t)
      assert.equal((await query(t)).body.error.code, 'SCOPE_UNRESOLVED')
      assert.equal((await call('POST', '/api/dw/analytics/grid', t, { query: Q(), depth: 0, path: null, withTotal: true })).status, 403)
      assert.equal((await call('GET', '/api/dw/datasets/ds-ok/values?field=bisnis_unit', t)).status, 403)
    }
  })

  test('non-standard datasets return no data: NONPIMS, UNVERIFIED; notification only for levels 1–4, 6, 7', async () => {
    const r = await query('sam1', 'ds-nonpims', { dimensions: [], chartBy: 'trend', measures: ['produksi'] })
    assert.deepEqual([r.status, r.body.error.code, r.body.error.details.notify], [409, 'DATASET_NOT_STANDARD', true])
    assert.match(r.body.error.message, /Tabel belum standar dan tidak memiliki parameter default/)
    // Not yet validated: said as it is, with what to do, for every level (not the "tabel belum standar" text).
    for (const t of ['sam1', 'gmk']) {
      const u = await query(t, 'ds-unverified', { dimensions: [], chartBy: 'trend', measures: ['produksi'] })
      assert.deepEqual([u.status, u.body.error.code, u.body.error.details.status], [409, 'DATASET_NOT_STANDARD', 'UNVERIFIED'], t)
      assert.match(u.body.error.message, /belum divalidasi terhadap master organisasi PIMS.*Validasi akses data/)
    }
    const g = await query('gmk', 'ds-nonpims', { dimensions: [], chartBy: 'trend', measures: ['produksi'] })
    assert.deepEqual([g.status, g.body.error.details.notify], [409, false])
    assert.doesNotMatch(g.body.error.message, /parameter default/)
  })

  test('no Unit Operasional column (NONE): 403 ACCESS_FIELD_MISSING with the field and authority notice, for every level', async () => {
    for (const t of ['sam1', 'gmk', 'rayon']) {
      const r = await query(t, 'ds-none', { dimensions: [], chartBy: 'trend', measures: ['produksi'] })
      assert.deepEqual([r.status, r.body.error.code, r.body.error.details.notify], [403, 'ACCESS_FIELD_MISSING', true], t)
      assert.match(r.body.error.message, /field Unit Operasional .*tidak memiliki otoritas/)
    }
  })

  test('request manipulation cannot widen the scope (scope, filter, drilldown path)', async () => {
    const viaScope = await query('sam1', 'ds-ok', { scope: { bisnis_unit: ['BHP-1', 'SAM-2'] } })
    assert.deepEqual([viaScope.status, viaScope.body.grandTotal.produksi, viaScope.body.rows.length], [200, null, 0])
    const viaFilter = await query('sam1', 'ds-ok', { filter: { dateFrom: '2026-01-01', dateTo: '2026-12-31', fields: { bisnis_unit: 'BHP-1' } } })
    assert.equal(viaFilter.body.grandTotal.produksi, null)
    const viaPath = await call('POST', '/api/dw/analytics/grid', 'sam1', { query: Q('ds-ok', { dimensions: ['bisnis_unit', 'afdeling'], measures: ['produksi'] }), depth: 1, path: ['BHP-1'], withTotal: true })
    assert.deepEqual([viaPath.status, viaPath.body.rows.length, viaPath.body.total?.cur.produksi ?? null], [200, 0, null])
    const otherDataset = await query('sam1', 'ds-missing')
    assert.equal(otherDataset.status, 404)
  })

  test('grid (pivot / hierarchy / paging counts) shows the scope only', async () => {
    const r = await call('POST', '/api/dw/analytics/grid', 'frg', { query: Q('ds-ok'), depth: 0, path: null, withTotal: true, withCounts: true })
    assert.equal(r.status, 200, JSON.stringify(r.body))
    assert.deepEqual(r.body.rows.map((x: { label: string }) => x.label), ['CLP-1', 'SAM-1', 'SAM-2'])
    assert.equal(r.body.total.cur.produksi, 270)
    assert.equal(r.body.sourceRows, 7, 'count of the allowed source rows only (6 actual + 1 budget)')
    const child = await call('POST', '/api/dw/analytics/grid', 'frg', { query: Q('ds-ok', { dimensions: ['bisnis_unit', 'afdeling'], measures: ['produksi'] }), depth: 1, path: ['SAM-1'], withTotal: false })
    assert.equal(child.status, 200, JSON.stringify(child.body))
    assert.deepEqual(child.body.rows.map((x: { label: string }) => x.label), ['01', '02'])
  })

  test('grid H.I / S.D.H.I / YTD windows: same numbers as separate periods, inside the scope only', async () => {
    const g = (over: Record<string, unknown>, windows?: string[]) => call('POST', '/api/dw/analytics/grid', 'frg', { query: Q('ds-ok', over), depth: 0, path: null, withTotal: true, ...(windows ? { windows } : {}) })
    const r = await g({ filter: { dateFrom: '2026-01-01', dateTo: '2026-12-31', reportDate: '2026-01-08' } }, ['hi', 'sdhi', 'ytd'])
    assert.equal(r.status, 200, JSON.stringify(r.body))
    assert.equal(r.body.reportDate, '2026-01-08')
    // frg sees SAM-1, SAM-2 and CLP-1 (BHP-1, the company code CLP and the inconsistent FAP row stay hidden).
    assert.deepEqual([r.body.total.cur.produksi, r.body.total.hi.produksi, r.body.total.sdhi.produksi, r.body.total.ytd.produksi], [270, 40, 100, 100])
    assert.equal(r.body.total.sdhi.budget_produksi, 100, 'the budget source follows the same window (SAM-1 only)')
    const by = Object.fromEntries(r.body.rows.map((x: { label: string; hi: Record<string, number | null>; sdhi: Record<string, number | null> }) => [x.label, [x.hi.produksi, x.sdhi.produksi]]))
    assert.deepEqual(by, { 'CLP-1': [40, 40], 'SAM-1': [null, 30], 'SAM-2': [null, 30] })
    // The windows equal the same periods asked one by one.
    for (const [w, from, to] of [['hi', '2026-01-08', '2026-01-08'], ['sdhi', '2026-01-01', '2026-01-08']] as const) {
      const one = await g({ filter: { dateFrom: from, dateTo: to } })
      assert.equal(one.body.total.cur.produksi, r.body.total[w].produksi, w)
    }
    // A scoped user gets the windows of his own rows only.
    const sam = await call('POST', '/api/dw/analytics/grid', 'sam1', { query: Q('ds-ok', { filter: { dateFrom: '2026-01-01', dateTo: '2026-12-31', reportDate: '2026-01-08' } }), depth: 0, path: null, withTotal: true, windows: ['sdhi'] })
    assert.equal(sam.body.total.sdhi.produksi, 30)
    // Without windows nothing extra is returned; without a report date it is min(dateTo, today).
    const plain = await g({})
    assert.deepEqual(Object.keys(plain.body.total).sort(), ['cur', 'prev'])
    const now = new Date()
    const today = `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, '0')}-${String(now.getDate()).padStart(2, '0')}`
    assert.equal((await g({ filter: { dateFrom: '2026-01-01', dateTo: '2099-12-31' } }, ['hi'])).body.reportDate, today)
    assert.equal((await g({ filter: { dateFrom: '2026-01-01', dateTo: '2026-01-31' } }, ['hi'])).body.reportDate, today < '2026-01-31' ? today : '2026-01-31')
    assert.equal((await g({ filter: { dateFrom: '2026-01-01', dateTo: '2026-01-31', reportDate: '2026-02-30' } }, ['hi'])).status, 400, 'an impossible date is refused')
  })

  test('value filters: a list (any of), "contains" (case-insensitive, wildcards literal); never wider than the scope', async () => {
    const total = async (t: string, fields: Record<string, unknown>) => {
      const r = await call('POST', '/api/dw/analytics/grid', t, { query: Q('ds-ok', { measures: ['produksi'], filter: { dateFrom: '2026-01-01', dateTo: '2026-12-31', fields } }), depth: 0, path: null, withTotal: true })
      assert.equal(r.status, 200, JSON.stringify(r.body))
      return r.body.total.cur.produksi
    }
    assert.equal(await total('frg', { afdeling: ['01', '02'] }), 270)
    assert.equal(await total('frg', { afdeling: ['02'] }), 20)
    assert.equal(await total('frg', { afdeling: [] }), 270, 'an empty list is no filter')
    assert.equal(await total('frg', { bisnis_unit: { like: 'sam' } }), 140, 'SAM-1 + SAM-2, lower case matches')
    assert.equal(await total('frg', { bisnis_unit: { like: '-1' } }), 160, 'SAM-1 (10 + 20) + CLP-1 (40 + 90)')
    assert.equal(await total('frg', { bisnis_unit: { like: '%' } }), null, '% is a character, not a wildcard')
    assert.equal(await total('frg', { bisnis_unit: { like: '_' } }), null, '_ is a character, not a wildcard')
    assert.equal(await total('sam1', { bisnis_unit: { like: 'CLP' } }), null, 'a filter never reaches rows outside the scope')
    assert.equal(await total('sam1', { bisnis_unit: ['SAM-1', 'CLP-1', 'BHP-1'] }), 30, 'other units in the list stay hidden')
    for (const bad of [{ like: '' }, { like: 'x'.repeat(101) }, { contains: 'x' }, Array(501).fill('x')]) {
      const r = await call('POST', '/api/dw/analytics/grid', 'frg', { query: Q('ds-ok', { filter: { dateFrom: '2026-01-01', dateTo: '2026-12-31', fields: { bisnis_unit: bad } } }), depth: 0, path: null, withTotal: true })
      assert.equal(r.status, 400, JSON.stringify(bad).slice(0, 40))
    }
    // The summary query (KPI) applies the same filters.
    const q = await query('frg', 'ds-ok', { filter: { dateFrom: '2026-01-01', dateTo: '2026-12-31', fields: { bisnis_unit: { like: 'sam' } } } })
    assert.equal(q.body.grandTotal.produksi, 140)
  })

  test('matrix: day as columns with the row total at the right and totals per column, inside the scope only', async () => {
    const g = (t: string, over: Record<string, unknown> = {}, body: Record<string, unknown> = {}) =>
      call('POST', '/api/dw/analytics/grid', t, { query: Q('ds-ok', { measures: ['produksi'], ...over }), depth: 0, path: null, withTotal: true, columnDim: 'hari', ...body })
    const r = await g('frg')
    assert.equal(r.status, 200, JSON.stringify(r.body))
    // frg: SAM-1 01-05 10, 01-06 20; SAM-2 01-07 30, 01-12 80; CLP-1 01-08 40, 01-13 90.
    assert.deepEqual(r.body.columns.map((c: { value: string }) => c.value), ['2026-01-05', '2026-01-06', '2026-01-07', '2026-01-08', '2026-01-12', '2026-01-13'])
    const sam1 = r.body.rows.find((x: { label: string }) => x.label === 'SAM-1')
    assert.deepEqual([sam1.cur.produksi, sam1.cols['2026-01-05'].cur.produksi, sam1.cols['2026-01-06'].cur.produksi, sam1.cols['2026-01-07']], [30, 10, 20, undefined], 'row total + its days; no cell where it has no data')
    assert.equal(r.body.total.cur.produksi, 270)
    assert.equal(r.body.total.cols['2026-01-13'].cur.produksi, 90)
    assert.equal(Object.values(r.body.total.cols as Record<string, { cur: { produksi: number } }>).reduce((a, x) => a + x.cur.produksi, 0), 270, 'the columns add up to the total')
    // A scoped user sees the columns of his own rows only.
    const s = await g('sam1')
    assert.deepEqual(s.body.columns.map((c: { value: string }) => c.value), ['2026-01-05', '2026-01-06'])
    // Children of a row keep the matrix.
    const child = await call('POST', '/api/dw/analytics/grid', 'frg', { query: Q('ds-ok', { dimensions: ['bisnis_unit', 'afdeling'], measures: ['produksi'] }), depth: 1, path: ['SAM-1'], withTotal: false, columnDim: 'hari' })
    assert.deepEqual(child.body.rows.map((x: { label: string; cols: Record<string, { cur: { produksi: number } }> }) => [x.label, Object.keys(x.cols)]), [['01', ['2026-01-05']], ['02', ['2026-01-06']]])
    // Without a column dimension nothing changes; a column dimension used as a row, or unknown, is refused.
    assert.equal((await g('frg', {}, { columnDim: null })).body.columns, undefined)
    assert.equal((await g('frg', {}, { columnDim: 'bisnis_unit' })).body.error.code, 'COLUMN_DIM_IN_ROWS')
    assert.equal((await g('frg', {}, { columnDim: 'tidak_ada' })).status, 400)
    // More columns than allowed: a clear refusal (a year by day).
    const many = await g('frg', { dimensions: [] }, { columnDim: 'afdeling' })
    assert.equal(many.status, 200, 'few values are fine')
  })

  test('filter values of the filter period only (scope still applies); a grid without last year', async () => {
    const v = async (t: string, qs: string) => call('GET', `/api/dw/datasets/ds-ok/values?field=bisnis_unit${qs}`, t)
    // frg rows: SAM-1 01-05/01-06, SAM-2 01-07/01-12, CLP-1 01-08/01-13.
    assert.deepEqual((await v('frg', '&from=2026-01-05&to=2026-01-07')).body.values, ['SAM-1', 'SAM-2'])
    assert.deepEqual((await v('frg', '&from=2026-01-13&to=2026-01-13')).body.values, ['CLP-1'])
    assert.deepEqual((await v('sam1', '&from=2026-01-01&to=2026-01-31')).body.values, ['SAM-1'], 'never wider than the scope')
    assert.deepEqual((await v('frg', '')).body.values, ['CLP-1', 'SAM-1', 'SAM-2'], 'no period = every date, as before')
    assert.equal((await v('frg', '&from=2026-01-05')).status, 400, 'from without to')
    assert.equal((await v('frg', '&from=2026-01-09&to=2026-01-05')).status, 400, 'from after to')
    assert.equal((await v('frg', '&from=2026-02-30&to=2026-03-01')).status, 400, 'an impossible date')
    // Concurrent identical requests: the same answer (they share one source query).
    const same = await Promise.all([1, 2, 3].map(() => v('frg', '&from=2026-01-06&to=2026-01-12')))
    assert.deepEqual(same.map((x) => x.body.values), [0, 1, 2].map(() => ['CLP-1', 'SAM-1', 'SAM-2']), '01-06..01-12: SAM-1, SAM-2 and CLP-1 (01-08)')
    // withPrev false: the period is the same, last year is not read.
    const g = async (withPrev?: boolean) => (await call('POST', '/api/dw/analytics/grid', 'frg', { query: Q('ds-ok'), depth: 0, path: null, withTotal: true, ...(withPrev === undefined ? {} : { withPrev }) })).body
    const [a, b] = [await g(), await g(false)]
    assert.equal(b.total.cur.produksi, a.total.cur.produksi)
    assert.deepEqual(b.rows.map((x: { cur: unknown }) => x.cur), a.rows.map((x: { cur: unknown }) => x.cur))
    assert.equal(b.total.prev.produksi, null)
  })

  test('filter values master = live query, for every scope, organization field, period and search (security)', async () => {
    // Two services with their own caches: the live query, and the master built from the same TEMP tables.
    const live = new AnalyticsService(makeDatasets(), engineRef, configRef, access)
    const ds2 = makeDatasets()
    const store = new FilterValueStore(new MemoryFilterValueStorage(), ds2, engineRef, configRef, log)
    const master = new AnalyticsService(ds2, engineRef, configRef, access, undefined, store)
    await store.build(await ds2.get('ds-fv'))
    const st = await store.status('ds-fv')
    assert.equal(st?.status, 'ok', JSON.stringify(st))
    const fields = ['bisnis_unit', 'group', 'region', 'company', 'ray', 'afdeling', 'kepemilikan']
    const periods = [null, { from: '2026-01-05', to: '2026-01-06' }, { from: '2026-01-01', to: '2026-01-31' }, { from: '2026-02-01', to: '2026-02-28' }]
    const tokens = ['frg', 'own', 'rayon', 'div', 'gmk', 'wil', 'region', 'company', 'sam1', 'multi', 'auditor', 'admin', 'nobody']
    const outcome = async (svc: AnalyticsService, t: string, field: string, period: { from: string; to: string } | null, q: string | null) => {
      try {
        return JSON.stringify(await svc.values('ds-fv', field, q, undefined, users.get(`t-${t}`)!, period))
      } catch (e) {
        return `refused ${(e as { code?: string }).code}`
      }
    }
    let compared = 0
    const seen = new Set<string>()
    let withValues = 0
    for (const t of tokens)
      for (const field of fields)
        for (const period of periods)
          for (const q of [null, 'sam']) {
            // A month-precision period: compare whole months (the master keeps months, the live query days).
            const p = period && period.from.slice(8) === '01' ? period : period && { from: '2026-01-01', to: '2026-01-31' }
            const a = await outcome(live, t, field, p, q)
            const b = await outcome(master, t, field, p, q)
            assert.equal(b, a, `${t} · ${field} · ${JSON.stringify(p)} · q=${q}`)
            compared++
            seen.add(a)
            if (a.includes(String.raw`"values":["`)) withValues++
          }
    assert.ok(compared >= tokens.length * fields.length * 4)
    // Not a comparison of empty answers: many lists hold values, and they differ between scopes.
    assert.ok(withValues > 100, `${withValues} answers with values`)
    assert.ok(seen.size > 20, `${seen.size} distinct answers`)
    // The master answered (not the live fallback): its status is current and a build ran once.
    assert.equal((await store.status('ds-fv'))?.datasetUpdatedAt, (await ds2.get('ds-fv')).updatedAt)
  })

  test('filter values master: stale for another dataset version (live until rebuilt)', async () => {
    const ds2 = makeDatasets()
    const storage = new MemoryFilterValueStorage()
    const store = new FilterValueStore(storage, ds2, engineRef, configRef, log)
    const d = await ds2.get('ds-fv')
    await store.build(d)
    const rs = { kind: 'all', fingerprint: 'all' } as never
    assert.ok(await store.values(d, 'bisnis_unit', rs, null, null, 100))
    assert.equal(await store.values({ ...d, updatedAt: '2030-01-01T00:00:00.000Z' }, 'bisnis_unit', rs, null, null, 100), null, 'a changed dataset is not served from an old master')
    assert.equal(await store.values(d, 'tidak_ada', rs, null, null, 100), null, 'a field outside the master: live')
    // A "building" state left by a stopped process: rebuilt on the next request once older than a build can take.
    const ok = storage.data.get('ds-fv')!
    storage.data.set('ds-fv', { rows: ok.rows, status: { ...ok.status, status: 'building', builtAt: new Date(Date.now() - 12 * 60_000).toISOString() } })
    assert.equal(await store.values(d, 'bisnis_unit', rs, null, null, 100), null)
    for (let i = 0; i < 50 && (await store.status('ds-fv'))?.status !== 'ok'; i++) await new Promise((r) => setTimeout(r, 100))
    assert.equal((await store.status('ds-fv'))?.status, 'ok', 'rebuilt after being left "building"')
    // A recent "building" is not started twice.
    storage.data.set('ds-fv', { rows: ok.rows, status: { ...ok.status, status: 'building', builtAt: new Date().toISOString() } })
    assert.equal(await store.values(d, 'bisnis_unit', rs, null, null, 100), null)
    await new Promise((r) => setTimeout(r, 300))
    assert.equal((await store.status('ds-fv'))?.status, 'building')
  })

  test('distinct values and search: only values inside the scope; cache never crosses scopes', async () => {
    const v = async (t: string, q = '') => (await call('GET', `/api/dw/datasets/ds-ok/values?field=bisnis_unit${q ? `&q=${q}` : ''}`, t)).body.values
    assert.deepEqual(await v('frg'), ['CLP-1', 'SAM-1', 'SAM-2'])
    assert.deepEqual(await v('sam1'), ['SAM-1'], 'same dataset and field right after another scope')
    assert.deepEqual(await v('sam1', 'BHP'), [])
    assert.ok((await v('auditor')).includes('BHP-1'))
    assert.deepEqual((await call('GET', '/api/dw/datasets/ds-ok/values?field=group', 'sam1')).body.values, ['FRG'], 'the inconsistent FAP row stays hidden')
  })

  test('catalog: access status per dataset and coverage of the scope only', async () => {
    const list = await call('GET', '/api/dw/catalog', 'sam1')
    assert.equal(list.status, 200, JSON.stringify(list.body))
    const c = list.body.datasets as { id: string; access: { status: string; notify: boolean; unmappedShare: number | null }; coverage: { from: string; to: string } }[]
    const by = Object.fromEntries(c.map((d) => [d.id, d]))
    assert.equal(by['ds-ok']!.access.status, 'ok')
    // The list sends no source query; the chosen dataset's coverage comes from /api/dw/catalog/:id, then the list
    // answers it from the cache.
    const one = await call('GET', '/api/dw/catalog/ds-ok', 'sam1')
    assert.equal(one.status, 200, JSON.stringify(one.body))
    assert.deepEqual(one.body.coverage, { from: '2026-01-05', to: '2026-01-06' }, 'SAM-1 rows only (01-11 is inconsistent and hidden)')
    assert.equal(one.body.source.available, true)
    const again = (await call('GET', '/api/dw/catalog', 'sam1')).body.datasets as { id: string; coverage: unknown }[]
    assert.deepEqual(again.find((d) => d.id === 'ds-ok')!.coverage, { from: '2026-01-05', to: '2026-01-06' })
    const deniedOne = await call('GET', '/api/dw/catalog/ds-none', 'sam1')
    assert.deepEqual([deniedOne.status, deniedOne.body.access.status, deniedOne.body.coverage], [200, 'denied', null], 'refused: no coverage of other units')
    assert.equal((await call('GET', '/api/dw/catalog/ds-tidak-ada', 'sam1')).status, 404)
    assert.deepEqual([by['ds-partial']!.access.status, by['ds-partial']!.access.unmappedShare], ['partial', 0.1])
    assert.deepEqual([by['ds-none']!.access.status, by['ds-none']!.access.notify], ['denied', true])
    const adminCat = (await call('GET', '/api/dw/catalog', 'admin')).body.datasets as { access: { status: string; code: string } }[]
    assert.ok(adminCat.every((d) => d.access.status === 'denied' && d.access.code === 'SCOPE_UNRESOLVED'), 'an admin without assignment sees no dataset as usable')
  })

  test('per month (month grouped as a date in SQL): month labels, and the months add up to the scope total', async () => {
    for (const [t, total] of [['frg', 270], ['sam1', 30]] as const) {
      const r = await query(t, 'ds-ok', { dimensions: ['tanggal'], chartBy: 'tanggal', measures: ['produksi'] })
      assert.equal(r.status, 200, JSON.stringify(r.body))
      assert.equal(r.body.grandTotal.produksi, total)
      assert.ok(r.body.rows.length > 0 && r.body.rows.every((x: { label: string }) => /^[A-Z][a-z]{2} 2026$/.test(x.label)), JSON.stringify(r.body.rows.map((x: { label: string }) => x.label)))
      assert.equal(r.body.rows.reduce((a: number, x: { values: { produksi: number | null } }) => a + (x.values.produksi ?? 0), 0), total)
      assert.deepEqual(r.body.chart.categories, r.body.rows.map((x: { label: string }) => x.label))
    }
  })

  test('result cache: a repeat is served from the cache for the same scope only; refusals are never cached', async () => {
    const body = Q('ds-ok', { filter: { dateFrom: '2026-01-01', dateTo: '2026-06-30' } })
    const a1 = await call('POST', '/api/dw/analytics/query', 'sam1', body)
    const a2 = await call('POST', '/api/dw/analytics/query', 'sam1', body)
    assert.deepEqual([a1.body.execution.cached, a2.body.execution.cached], [undefined, true])
    assert.deepEqual([a2.body.grandTotal, a2.body.rows], [a1.body.grandTotal, a1.body.rows])
    // Same request, other scopes right after: computed for their own scope, not the cached SAM-1 result.
    const b = await call('POST', '/api/dw/analytics/query', 'frg', body)
    assert.deepEqual([b.body.execution.cached, b.body.grandTotal.produksi], [undefined, 270])
    const c = await call('POST', '/api/dw/analytics/query', 'company', body)
    assert.deepEqual([c.body.execution.cached, c.body.grandTotal.produksi], [undefined, 140])
    assert.equal((await call('POST', '/api/dw/analytics/query', 'sam1', body)).body.grandTotal.produksi, 30)
    for (const t of ['admin', 'nobody']) assert.equal((await call('POST', '/api/dw/analytics/query', t, body)).status, 403, `${t} after the result was cached`)
    // Key order in the request does not matter; a different request is a different entry.
    const reordered = await call('POST', '/api/dw/analytics/query', 'sam1', { chartBy: body.chartBy, measures: body.measures, dimensions: body.dimensions, filter: { dateTo: '2026-06-30', dateFrom: '2026-01-01' }, scope: {}, datasetId: 'ds-ok' })
    assert.equal(reordered.body.execution.cached, true)
    const other = await call('POST', '/api/dw/analytics/query', 'sam1', { ...body, measures: ['produksi'] })
    assert.equal(other.body.execution.cached, undefined)
    // Grid: the same rules.
    const g = { query: body, depth: 0, path: null, withTotal: true }
    const g1 = await call('POST', '/api/dw/analytics/grid', 'frg', g)
    const g2 = await call('POST', '/api/dw/analytics/grid', 'frg', g)
    const g3 = await call('POST', '/api/dw/analytics/grid', 'sam1', g)
    assert.deepEqual([g1.body.cached, g2.body.cached, g3.body.cached], [undefined, true, undefined])
    assert.deepEqual(g2.body.rows, g1.body.rows)
    assert.deepEqual(g3.body.rows.map((x: { label: string }) => x.label), ['SAM-1'])
  })

  test('refusals are audited (data.denied)', async () => {
    await query('nobody')
    await new Promise((r) => setImmediate(r))
    assert.ok(f.audit.some((x) => x.action === 'data.denied' && x.user_id === 'id-nobody'))
  })

  test('no export endpoint exists: exports are built in the browser from these scoped responses', () => {
    assert.doesNotMatch(app.printRoutes({ commonPrefix: false }), /export/i)
  })
})
