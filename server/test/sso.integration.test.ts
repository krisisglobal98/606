/**
 * Sign-in from DOPIMS end to end on a real, throw-away PostgreSQL database (DOPIMS ValidateSession is a stand-in:
 * no network). Opt-in like api.integration.test.ts: set DOD_TEST_PG_HOST to a server where the account may CREATE
 * DATABASE; `dor_test_sso_<random>` is created and dropped afterwards.
 */
import assert from 'node:assert/strict'
import { randomBytes } from 'node:crypto'
import { after, before, describe, test } from 'node:test'
import type { FastifyInstance } from 'fastify'
import pg from 'pg'
import { hashPassword } from '../src/auth/authService.ts'
import { PimsSso, type Fetch } from '../src/auth/pimsSso.ts'
import { loadConfig } from '../src/config/config.ts'
import { createContainer, type Container } from '../src/container.ts'
import { registerRoutes } from '../src/http/routes.ts'
import { createServer } from '../src/http/server.ts'
import { createLogger } from '../src/log/logger.ts'
import { DataAccessService } from '../src/dataAccess/dataAccessService.ts'
import { ID, snapshot } from './support/dataAccessFixture.ts'

const host = process.env.DOD_TEST_PG_HOST
const skip = host ? false : 'set DOD_TEST_PG_HOST to run the SSO integration tests on a temporary database'
const admin = { host, port: Number(process.env.DOD_TEST_PG_PORT || 5432), user: process.env.DOD_TEST_PG_USER || undefined, password: process.env.DOD_TEST_PG_PASSWORD || undefined }
const DB = `dor_test_sso_${randomBytes(6).toString('hex')}`
const SECRET = randomBytes(24).toString('base64url')
const PW = randomBytes(12).toString('base64url')
const SELECTOR = 'http://pims.test:8140/Home/Selector'

async function onServer(sql: string) {
  const c = new pg.Client({ ...admin, database: 'postgres' })
  await c.connect()
  try {
    await c.query(sql)
  } finally {
    await c.end()
  }
}

/** DOPIMS sessions: token → DOPIMS user and scope rows (ms_user_detail). Anything else is answered 401. */
type PimsUser = { userid: string; username: string; fullname: string; is_active: boolean; access: Record<string, unknown>[]; expires_at?: string }
/** The DOPIMS session of tok-dina ends in two hours (ValidateSession expires_at, ISO 8601 UTC without fractions). */
const DINA_ENDS = new Date(Date.now() + 2 * 3600e3).toISOString().replace(/\.\d+Z$/, 'Z')
const pimsSessions = new Map<string, PimsUser>([
  ['tok-budi', { userid: '9000000000000000001', username: 'budi', fullname: 'Budi Santoso', is_active: true, access: [{ groupcode: ID.FRG, company: ID.SAM, businessunit: ID.SAM1, division_code: ID.DIV01 }, { company: ID.CLP }] }],
  ['tok-sari', { userid: '9000000000000000002', username: 'sari', fullname: 'Sari', is_active: true, access: [{ groupcode: ID.FAP, regioncode: 'ALL' }] }],
  ['tok-rina', { userid: '9000000000000000004', username: 'Rina', fullname: 'Rina', is_active: true, access: [{ company: ID.SAM }] }],
  ['tok-bad', { userid: '9000000000000000005', username: 'nama dengan spasi', fullname: 'Bad', is_active: true, access: [] }],
  ['tok-dina', { userid: '9000000000000000006', username: 'dina', fullname: 'Dina', is_active: true, access: [{ company: ID.SAM }], expires_at: DINA_ENDS }],
  ['tok-off', { userid: '9000000000000000003', username: 'off', fullname: 'Off', is_active: true, access: [] }],
])
const fakePims: Fetch = async (_url, init) => {
  const s = pimsSessions.get((init.headers.Authorization ?? '').replace(/^Bearer /, ''))
  return s ? { status: 200, json: async () => ({ data: s }) } : { status: 401, json: async () => ({}) }
}

describe('sign-in from DOPIMS on a temporary database', { skip }, () => {
  let k: Container
  let app: FastifyInstance
  let created = false
  const json = async (method: 'GET' | 'POST' | 'PUT', url: string, opts: { token?: string; body?: unknown; ip?: string; headers?: Record<string, string> } = {}) => {
    const r = await app.inject({ method, url, payload: opts.body as object | undefined, remoteAddress: opts.ip ?? '10.0.0.1', headers: { ...(opts.token ? { authorization: `Bearer ${opts.token}` } : {}), ...opts.headers } })
    return { status: r.statusCode, body: r.body ? JSON.parse(r.body) : null }
  }
  const ticket = (pimsToken: string) =>
    json('POST', '/api/sso/pims/ticket', { token: pimsToken, headers: { 'x-dod-client-id': 'dopims-web', 'x-dod-client-secret': SECRET }, body: { return_url: SELECTOR } })
  const ticketOf = (redirectUrl: string) => new URL(redirectUrl).searchParams.get('ticket')!
  const redeem = (t: string, ip: string, takeOver?: boolean) => json('POST', '/api/auth/sso/pims/redeem', { ip, body: { ticket: t, ...(takeOver ? { takeOver } : {}) } })

  before(async () => {
    await onServer(`CREATE DATABASE ${DB}`)
    created = true
    const config = loadConfig({
      NODE_ENV: 'test',
      DOD_DB_HOST: admin.host,
      DOD_DB_PORT: String(admin.port),
      DOD_DB_NAME: DB,
      DOD_DB_USER: admin.user ?? process.env.USER ?? 'postgres',
      DOD_DB_PASSWORD: admin.password ?? '',
      DOD_ADMIN_PASSWORD: PW,
      DOD_SSO_PIMS_ENABLED: 'true',
      DOD_SSO_PIMS_CLIENT_ID: 'dopims-web',
      DOD_SSO_PIMS_CLIENT_SECRET: SECRET,
      DOD_SSO_PIMS_VALIDATE_URL: 'http://pims.test/pengaturan/authenticate/ValidateSession',
      DOD_SSO_PIMS_PUBLIC_URL: 'http://dod.test:8100',
      DOD_SSO_PIMS_RETURN_ORIGINS: 'http://pims.test:8140',
      DOD_SSO_PIMS_TICKET_SECONDS: '15',
      DOD_DATA_ACCESS_MANAGERS: 'admin',
      DOD_ORG_REGION_SOURCE: 'ms_region',
    })
    const log = createLogger('silent', false)
    k = createContainer(config, log)
    // The organization master is the shared fixture (no PIMS database here); everything else is the real service.
    k.dataAccess = new DataAccessService(k.db, config, log, async () => snapshot(Date.now()))
    k.pimsSso = new PimsSso(config, k.auth, k.dataAccess, log, fakePims)
    await k.db.migrate()
    await k.auth.ensureAdmin()
    const h = await hashPassword(PW)
    // A DOD-native account named like a DOPIMS user (never taken over), and a DOPIMS account an admin deactivated.
    await k.db.query(
      `INSERT INTO dor_user (id, username, name, role, password_hash, identity_issuer, external_subject, active) VALUES
        ('u-rina-dod', 'rina', 'Rina (DOD)', 'analyst', $1, NULL, NULL, true),
        ('u-off',  'off',  'Off',  'viewer', $1, 'dopims', '9000000000000000003', false)`,
      [h],
    )
    app = createServer(config, log, k.auth)
    registerRoutes(app, k)
    await app.ready()
  })

  after(async () => {
    await app?.close()
    await k?.queryLog.flush().catch(() => undefined)
    await k?.db.close()
    if (created) await onServer(`DROP DATABASE IF EXISTS ${DB} WITH (FORCE)`)
  })

  const accessOf = async (userId: string) =>
    (await k.db.query<{ level: string; org_id: string; sub_id: string | null }>('SELECT level, org_id, sub_id FROM dor_user_access WHERE user_id = $1 ORDER BY level, org_id', [userId])).rows.map((r) => [r.level, r.org_id, r.sub_id].filter(Boolean).join(':'))
  const userOf = async (subject: string) =>
    (await k.db.query<{ id: string; username: string; name: string; role: string }>("SELECT id, username, name, role FROM dor_user WHERE identity_issuer = 'dopims' AND external_subject = $1", [subject])).rows[0]

  test('first sign-in from DOPIMS creates the DOD account with the DOPIMS scope; the ticket is traded once', async () => {
    assert.equal(await userOf('9000000000000000001'), undefined)
    const t = await ticket('tok-budi')
    assert.equal(t.status, 200, JSON.stringify(t.body))
    assert.match(t.body.redirect_url, /^http:\/\/dod\.test:8100\/sso\/pims\?ticket=[A-Za-z0-9_-]{43}$/)
    assert.equal(t.body.expires_in, 15)
    const stored = await k.db.query<{ ticket_hash: string }>('SELECT ticket_hash FROM dor_sso_ticket')
    assert.ok(!stored.rows.some((r) => r.ticket_hash === ticketOf(t.body.redirect_url)), 'only the hash is stored')

    const u = (await userOf('9000000000000000001'))!
    assert.deepEqual([u.username, u.name, u.role], ['budi', 'Budi Santoso', 'viewer'])
    assert.deepEqual(await accessOf(u.id), [`COMPANY:${ID.CLP}`, `DIVISION:${ID.SAM1}:${ID.DIV01}`])
    // No password sign-in: the account has a random password nobody knows.
    assert.equal((await json('POST', '/api/auth/login', { ip: '198.51.100.30', body: { username: 'budi', password: PW } })).status, 401)

    const s = await redeem(ticketOf(t.body.redirect_url), '198.51.100.31')
    assert.equal(s.status, 200, JSON.stringify(s.body))
    assert.equal(s.body.user.username, 'budi')
    assert.equal(s.body.returnUrl, SELECTOR)
    assert.equal((await json('GET', '/api/auth/me', { token: s.body.token, ip: '198.51.100.31' })).body.username, 'budi')
    const again = await redeem(ticketOf(t.body.redirect_url), '198.51.100.31')
    assert.equal(again.status, 400)
    assert.equal(again.body.error.code, 'SSO_TICKET_INVALID')
    const audit = await k.db.query<{ action: string; detail: { via?: string; changed?: boolean } | null }>('SELECT action, detail FROM dor_audit WHERE user_id = $1 ORDER BY id', [u.id])
    assert.deepEqual(audit.rows.map((a) => a.action), ['user.provision', 'access.assignments.sync', 'auth.sso_ticket', 'auth.login'])
    assert.equal(audit.rows[3]!.detail?.via, 'dopims')
    await json('POST', '/api/auth/logout', { token: s.body.token })
  })

  test('every sign-in replaces the access with the current DOPIMS scope (and the name); the role an admin set stays', async () => {
    const u = (await userOf('9000000000000000001'))!
    await k.db.query("UPDATE dor_user SET role = 'analyst' WHERE id = $1", [u.id])
    const p = pimsSessions.get('tok-budi')!
    pimsSessions.set('tok-budi', { ...p, fullname: 'Budi S.', access: [{ groupcode: ID.FRG, regioncode: 'ALL' }, { company: '999999' }] })
    try {
      assert.equal((await ticket('tok-budi')).status, 200)
      assert.deepEqual(await accessOf(u.id), [`GROUP:${ID.FRG}`], 'an unknown company grants nothing')
      const after = (await userOf('9000000000000000001'))!
      assert.deepEqual([after.name, after.role], ['Budi S.', 'analyst'])
      const sync = await k.db.query<{ detail: { changed: boolean; skipped: { code: string }[] } }>("SELECT detail FROM dor_audit WHERE user_id = $1 AND action = 'access.assignments.sync' ORDER BY id DESC LIMIT 1", [u.id])
      assert.equal(sync.rows[0]!.detail.changed, true)
      assert.deepEqual(sync.rows[0]!.detail.skipped.map((x) => x.code), ['ORG_NOT_FOUND'])
      // Scope removed in DOPIMS → no assignment → no data in DOD (fail-closed), sign-in still possible.
      pimsSessions.set('tok-budi', { ...p, access: [] })
      assert.equal((await ticket('tok-budi')).status, 200)
      assert.deepEqual(await accessOf(u.id), [])
    } finally {
      pimsSessions.set('tok-budi', p)
      await ticket('tok-budi')
    }
  })

  test('the DOD username is the DOPIMS username, never altered: taken (any case) or unusable is refused', async () => {
    assert.equal((await ticket('tok-sari')).status, 200)
    const u = (await userOf('9000000000000000002'))!
    assert.equal(u.username, 'sari')
    assert.deepEqual(await accessOf(u.id), [`GROUP:${ID.FAP}`])

    const taken = await ticket('tok-rina')
    assert.deepEqual([taken.status, taken.body.code], [409, 'PIMS_USERNAME_TAKEN'])
    assert.equal(await userOf('9000000000000000004'), undefined)
    const native = (await k.db.query<{ username: string; identity_issuer: string | null; role: string }>("SELECT username, identity_issuer, role FROM dor_user WHERE id = 'u-rina-dod'")).rows[0]!
    assert.deepEqual(native, { username: 'rina', identity_issuer: null, role: 'analyst' })
    assert.deepEqual(await accessOf('u-rina-dod'), [])

    const bad = await ticket('tok-bad')
    assert.deepEqual([bad.status, bad.body.code], [409, 'PIMS_USERNAME_INVALID'])
    assert.equal(await userOf('9000000000000000005'), undefined)
  })

  test('the access of a DOPIMS account cannot be edited in DOD (it follows DOPIMS)', async () => {
    const adm = await json('POST', '/api/auth/login', { ip: '198.51.100.40', body: { username: 'admin', password: PW } })
    const u = (await userOf('9000000000000000002'))!
    const r = await json('PUT', `/api/users/${u.id}/access`, { token: adm.body.token, ip: '198.51.100.40', body: { assignments: [{ level: 'COMPANY', orgKind: 'ms_company', orgId: ID.SAM }] } })
    assert.deepEqual([r.status, r.body.error.code], [409, 'ACCESS_FROM_DOPIMS'])
    assert.deepEqual(await accessOf(u.id), [`GROUP:${ID.FAP}`])
    await json('POST', '/api/auth/logout', { token: adm.body.token })
  })

  test('two first sign-ins at the same moment create one account', async () => {
    pimsSessions.set('tok-new', { userid: '9000000000000000010', username: 'baru', fullname: 'Baru', is_active: true, access: [{ company: ID.BHP }] })
    const [a, b] = await Promise.all([ticket('tok-new'), ticket('tok-new')])
    assert.deepEqual([a.status, b.status], [200, 200])
    const n = await k.db.query<{ n: number }>("SELECT count(*)::int AS n FROM dor_user WHERE external_subject = '9000000000000000010'")
    assert.equal(n.rows[0]!.n, 1)
  })

  test('refusals at ticket time: ended DOPIMS session, DOD account deactivated by an admin (its access untouched)', async () => {
    assert.equal((await ticket('tok-unknown')).body.code, 'PIMS_TOKEN_INVALID')
    const off = await ticket('tok-off')
    assert.deepEqual([off.status, off.body.code], [403, 'DOD_ACCOUNT_INACTIVE'])
  })

  test('one device, one user: the ticket survives a DEVICE_IN_USE refusal, takeOver then signs the other user out', async () => {
    const ip = '198.51.100.32'
    const other = await json('POST', '/api/auth/login', { ip, body: { username: 'admin', password: PW } })
    assert.equal(other.status, 200)
    const t = ticketOf((await ticket('tok-sari')).body.redirect_url)
    const busy = await redeem(t, ip)
    assert.equal(busy.status, 409)
    assert.equal(busy.body.error.code, 'DEVICE_IN_USE')
    assert.equal(busy.body.error.details.returnUrl, SELECTOR)
    const taken = await redeem(t, ip, true)
    assert.equal(taken.status, 200, JSON.stringify(taken.body))
    assert.equal(taken.body.user.username, 'sari')
    const old = await json('GET', '/api/auth/me', { token: other.body.token, ip })
    assert.deepEqual([old.status, old.body.error.code], [401, 'SESSION_TAKEN_OVER'])
    await json('POST', '/api/auth/logout', { token: taken.body.token })
  })

  test('a ticket expires, and an account deactivated after the ticket was issued cannot use it', async () => {
    const t1 = ticketOf((await ticket('tok-budi')).body.redirect_url)
    await k.db.query("UPDATE dor_sso_ticket SET expires_at = now() - interval '1 second' WHERE used_at IS NULL")
    assert.equal((await redeem(t1, '198.51.100.33')).body.error.code, 'SSO_TICKET_INVALID')

    const t2 = ticketOf((await ticket('tok-budi')).body.redirect_url)
    const budi = (await userOf('9000000000000000001'))!.id
    await k.db.query('UPDATE dor_user SET active = false WHERE id = $1', [budi])
    const r = await redeem(t2, '198.51.100.33')
    assert.deepEqual([r.status, r.body.error.code], [403, 'DOD_ACCOUNT_INACTIVE'])
    await k.db.query('UPDATE dor_user SET active = true WHERE id = $1', [budi])
  })

  test('a session opened from DOPIMS ends no later than the DOPIMS session; one that would end within a minute is refused', async () => {
    const t = await ticket('tok-dina')
    assert.equal(t.status, 200, JSON.stringify(t.body))
    const s = await redeem(ticketOf(t.body.redirect_url), '198.51.100.34')
    assert.equal(s.status, 200, JSON.stringify(s.body))
    assert.equal(s.body.expiresAt, new Date(DINA_ENDS).toISOString())
    const stored = await k.db.query<{ expires_at: Date }>('SELECT s.expires_at FROM dor_session s JOIN dor_user u ON u.id = s.user_id WHERE u.username = $1', ['dina'])
    assert.deepEqual(stored.rows.map((r) => r.expires_at.toISOString()), [new Date(DINA_ENDS).toISOString()])
    await json('POST', '/api/auth/logout', { token: s.body.token })

    // Without expires_at (budi) the DOD default applies.
    const b = await redeem(ticketOf((await ticket('tok-budi')).body.redirect_url), '198.51.100.35')
    assert.equal(b.status, 200, JSON.stringify(b.body))
    assert.ok(Date.parse(b.body.expiresAt) - Date.now() > 3 * 3600e3, b.body.expiresAt)
    await json('POST', '/api/auth/logout', { token: b.body.token })

    // The DOPIMS session runs out between ticket and redeem: no session, the ticket stays unspent.
    const late = ticketOf((await ticket('tok-dina')).body.redirect_url)
    await k.db.query("UPDATE dor_sso_ticket SET session_expires_at = now() + interval '30 seconds' WHERE used_at IS NULL")
    const r = await redeem(late, '198.51.100.34')
    assert.deepEqual([r.status, r.body.error.code, r.body.error.details?.returnUrl], [401, 'PIMS_TOKEN_INVALID', SELECTOR])
    assert.match(r.body.error.message, /Sesi DOPIMS Anda sudah berakhir/)
  })

  test('spent and expired tickets are cleared when new ones are issued', async () => {
    await ticket('tok-sari')
    const left = await k.db.query<{ n: number }>('SELECT count(*)::int AS n FROM dor_sso_ticket WHERE used_at IS NOT NULL OR expires_at < now()')
    assert.equal(left.rows[0]!.n, 0)
  })
})
