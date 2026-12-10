/**
 * Sign-in from DOPIMS, step 1 and the routes, without a database: configuration, the DOPIMS client check, the
 * ValidateSession answer (stand-in fetch, no network), the answer shapes agreed with the DOPIMS team, and that no
 * token, ticket or secret reaches the log.
 */
import assert from 'node:assert/strict'
import { Writable } from 'node:stream'
import { describe, test } from 'node:test'
import pino from 'pino'
import type { AuthService, SsoIdentity } from '../src/auth/authService.ts'
import { LoginLimiter } from '../src/auth/loginLimiter.ts'
import { PIMS_ISSUER, PimsSso, type Fetch, type ScopeSync } from '../src/auth/pimsSso.ts'
import { ConfigError, loadConfig } from '../src/config/config.ts'
import { AppError, unauthenticated } from '../src/http/errors.ts'
import { registerAuthRoutes } from '../src/http/routes.ts'
import { createServer } from '../src/http/server.ts'
import type { Logger } from '../src/log/logger.ts'
import { ssoProblems } from '../src/users/model.ts'

const SECRET = 'S3cret-for-tests-0123456789-abcdefghij'
const PIMS_TOKEN = 'eyJhbGciOiJIUzI1NiJ9.pims-token-for-tests.sig'
const ENV = {
  NODE_ENV: 'test',
  DOD_SSO_PIMS_ENABLED: 'true',
  DOD_SSO_PIMS_CLIENT_ID: 'dopims-web',
  DOD_SSO_PIMS_CLIENT_SECRET: SECRET,
  DOD_SSO_PIMS_VALIDATE_URL: 'http://pims.test/pengaturan/authenticate/ValidateSession',
  DOD_SSO_PIMS_PUBLIC_URL: 'http://dod.test:8100/',
  DOD_SSO_PIMS_RETURN_ORIGINS: 'http://pims.test:8140, https://pims.example',
}

/** A logger that keeps every line, to prove secrets never reach it. */
function memLog() {
  const lines: string[] = []
  const log = pino({ level: 'trace' }, new Writable({ write: (c, _e, cb) => (lines.push(String(c)), cb()) })) as unknown as Logger
  return { log, text: () => lines.join('\n') }
}

/** DOPIMS ValidateSession stand-in. */
function pims(answer: { status: number; body?: unknown } | Error) {
  const calls: { url: string; auth: string | undefined }[] = []
  const f: Fetch = async (url, init) => {
    calls.push({ url, auth: init.headers.Authorization })
    if (answer instanceof Error) throw answer
    return { status: answer.status, json: async () => answer.body }
  }
  return { f, calls }
}

function tickets(fail?: AppError) {
  type Opts = { returnUrl: string | null; ttlMs: number; defaultRole: string; sessionExpiresAt: Date | null }
  const issued: { identity: SsoIdentity; opts: Opts }[] = []
  return {
    issued,
    async issueSsoTicket(identity: SsoIdentity, opts: Opts, sync: (c: never, userId: string) => Promise<unknown>) {
      if (fail) throw fail
      issued.push({ identity, opts })
      await sync(undefined as never, 'u1')
      return { ticket: 'T'.repeat(43), username: 'budi', created: false }
    },
  }
}

/** Data access stand-in: records the rows DOPIMS sent and what was stored. */
function scopeSync() {
  const seen: { rows: unknown[]; stored: unknown[]; meta: unknown }[] = []
  const sync: ScopeSync = {
    async fromPims(rows) {
      return { assignments: rows.filter((r) => r.company).map((r) => ({ level: 'COMPANY' as const, orgLevel: 'COMPANY' as const, orgKind: 'ms_company' as const, orgId: r.company!, subKind: null, subId: null, label: r.company! })), skipped: [] }
    },
    async replaceFromPims(_c, _u, list, meta) {
      seen.push({ rows: [], stored: list, meta })
      return { changed: true }
    },
  }
  return { sync, seen }
}

const ok = { status: 200, body: { data: { userid: '1234567890123456789', username: 'budi.pims', fullname: 'Budi P', is_active: true, access: [{ groupcode: '1', company: '99' }] } } }
const client = { clientId: 'dopims-web', clientSecret: SECRET, pimsToken: PIMS_TOKEN, body: {} }

async function code(p: Promise<unknown>) {
  try {
    await p
  } catch (e) {
    return e instanceof AppError ? `${e.status} ${e.code}` : String(e)
  }
  return 'ok'
}

describe('DOPIMS sign-in configuration', () => {
  test('off by default; when on, every part must be complete', () => {
    assert.equal(loadConfig({ NODE_ENV: 'test' }).ssoPims, null)
    const c = loadConfig(ENV).ssoPims!
    assert.equal(c.publicUrl, 'http://dod.test:8100')
    assert.deepEqual(c.returnOrigins, ['http://pims.test:8140', 'https://pims.example'])
    assert.equal(c.ticketMs, 120_000)
    for (const bad of [
      { DOD_SSO_PIMS_CLIENT_SECRET: 'short' },
      { DOD_SSO_PIMS_CLIENT_ID: '' },
      { DOD_SSO_PIMS_VALIDATE_URL: 'ftp://pims.test/x' },
      { DOD_SSO_PIMS_VALIDATE_URL: 'http://u:p@pims.test/x' },
      { DOD_SSO_PIMS_PUBLIC_URL: 'http://dod.test:8100/app' },
      { DOD_SSO_PIMS_RETURN_ORIGINS: 'http://pims.test/Home/Selector' },
    ]) assert.throws(() => loadConfig({ ...ENV, ...bad }), ConfigError, JSON.stringify(bad))
  })

  test('default role of accounts created from DOPIMS: viewer, never admin', () => {
    assert.equal(loadConfig(ENV).ssoPims!.defaultRole, 'viewer')
    assert.equal(loadConfig({ ...ENV, DOD_SSO_PIMS_DEFAULT_ROLE: 'analyst' }).ssoPims!.defaultRole, 'analyst')
    assert.throws(() => loadConfig({ ...ENV, DOD_SSO_PIMS_DEFAULT_ROLE: 'admin' }), ConfigError)
  })

  test('a DOD account is linked with issuer dopims and the DOPIMS user id', () => {
    assert.deepEqual(ssoProblems(PIMS_ISSUER, '1234567890123456789'), [])
    assert.deepEqual(ssoProblems(PIMS_ISSUER, 'budi pims').map((p) => p.field), ['externalSubject'])
    assert.deepEqual(ssoProblems('dopims2', '123').map((p) => p.field), ['identityIssuer'])
  })
})

describe('DOPIMS sign-in, step 1 (ticket)', () => {
  const sso = (answer: Parameters<typeof pims>[0], t = tickets(), env: Record<string, string> = ENV) => {
    const p = pims(answer)
    const m = memLog()
    const sc = scopeSync()
    return { s: new PimsSso(loadConfig(env), t, sc.sync, m.log, p.f), p, t, m, sc }
  }

  test('a valid DOPIMS session gets a one-time ticket link; its scope rows become the data access', async () => {
    const { s, p, t, sc } = sso(ok)
    const r = await s.issue({ ...client, body: { company_id: '99', return_url: 'http://pims.test:8140/Home/Selector' } })
    assert.deepEqual(r, { redirect_url: `http://dod.test:8100/sso/pims?ticket=${'T'.repeat(43)}`, expires_in: 120 })
    assert.deepEqual(p.calls, [{ url: ENV.DOD_SSO_PIMS_VALIDATE_URL, auth: `Bearer ${PIMS_TOKEN}` }])
    assert.deepEqual(t.issued, [{ identity: { issuer: 'dopims', subject: '1234567890123456789', username: 'budi.pims', name: 'Budi P' }, opts: { returnUrl: 'http://pims.test:8140/Home/Selector', ttlMs: 120_000, defaultRole: 'viewer', sessionExpiresAt: null } }])
    assert.deepEqual(sc.seen.map((x) => (x.stored as { orgId: string }[]).map((a) => a.orgId)), [['99']])
    assert.deepEqual(sc.seen[0]!.meta, { rows: 1, skipped: [] })
  })

  test('a flat ValidateSession answer is read too; a return_url on another origin falls back to DOPIMS\'s first origin', async () => {
    const { s, t } = sso({ status: 200, body: { userid: 42, is_active: true, access: [] } })
    await s.issue({ ...client, body: { return_url: 'http://evil.test/phish' } })
    assert.deepEqual(t.issued[0]!.identity, { issuer: 'dopims', subject: '42', username: null, name: null })
    assert.equal(t.issued[0]!.opts.returnUrl, 'http://pims.test:8140/')
  })

  test('refusals: disabled, unknown client, missing or ended DOPIMS session, inactive DOPIMS account', async () => {
    assert.equal(await code(sso(ok, tickets(), { NODE_ENV: 'test' }).s.issue(client)), '503 SSO_DISABLED')
    const wrong = sso(ok)
    assert.equal(await code(wrong.s.issue({ ...client, clientSecret: `${SECRET}x` })), '401 CLIENT_UNAUTHORIZED')
    assert.equal(await code(wrong.s.issue({ ...client, clientId: 'other' })), '401 CLIENT_UNAUTHORIZED')
    assert.equal(await code(wrong.s.issue({ ...client, pimsToken: null })), '401 PIMS_TOKEN_INVALID')
    assert.equal(wrong.p.calls.length, 0, 'DOPIMS is not asked before the client is known and a token is given')
    assert.equal(await code(sso({ status: 401 }).s.issue(client)), '401 PIMS_TOKEN_INVALID')
    assert.equal(await code(sso({ status: 403 }).s.issue(client)), '401 PIMS_TOKEN_INVALID')
    assert.equal(await code(sso({ status: 200, body: { data: { userid: '7', is_active: false } } }).s.issue(client)), '403 PIMS_ACCOUNT_INACTIVE')
  })

  test('DOPIMS down, slow or answering something unexpected: 502 PIMS_UNAVAILABLE, no ticket', async () => {
    const timeout = Object.assign(new Error('t'), { name: 'TimeoutError' })
    for (const a of [new Error('ECONNREFUSED'), timeout, { status: 500 }, { status: 302 }, { status: 200, body: { data: { username: 'x', is_active: true } } }, { status: 200, body: 'not json' },
      // DOPIMS that does not send the scope yet, or a row of the wrong shape: no account, no ticket.
      { status: 200, body: { userid: '7', is_active: true } }, { status: 200, body: { userid: '7', is_active: true, access: ['x'] } }, { status: 200, body: { userid: '7', is_active: true, access: [{ company: { id: 1 } }] } }]) {
      const { s, t } = sso(a as Parameters<typeof pims>[0])
      assert.equal(await code(s.issue(client)), '502 PIMS_UNAVAILABLE', JSON.stringify(a))
      assert.equal(t.issued.length, 0)
    }
  })

  test('the DOPIMS session end (ValidateSession expires_at) goes with the ticket; missing or unreadable: none, with a warning', async () => {
    const at = new Date(Date.now() + 3600e3).toISOString().replace(/\.\d+Z$/, 'Z')
    const flat = (expires_at?: unknown) => ({ status: 200, body: { ...ok.body.data, ...(expires_at === undefined ? {} : { expires_at }) } })
    const a = sso(flat(at))
    await a.s.issue(client)
    assert.equal(a.t.issued[0]!.opts.sessionExpiresAt?.toISOString(), new Date(at).toISOString())
    for (const v of [undefined, null, 'besok', '2026-12-10 10:00:00', '1765360800']) {
      const b = sso(flat(v))
      await b.s.issue(client)
      assert.equal(b.t.issued[0]!.opts.sessionExpiresAt, null, String(v))
      assert.match(b.m.text(), /expires_at/, String(v))
    }
  })

  test('a DOPIMS session that is over or ends within a minute gets no ticket', async () => {
    for (const ms of [-3600e3, 0, 30_000]) {
      const at = new Date(Date.now() + ms).toISOString()
      const r = sso({ status: 200, body: { ...ok.body.data, expires_at: at } })
      assert.equal(await code(r.s.issue(client)), '401 PIMS_TOKEN_INVALID', String(ms))
      assert.equal(r.t.issued.length, 0)
    }
  })

  test('an account deactivated in DOD is refused with the reason', async () => {
    const t = tickets(new AppError(403, 'DOD_ACCOUNT_INACTIVE', 'dinonaktifkan'))
    assert.equal(await code(sso(ok, t).s.issue(client)), '403 DOD_ACCOUNT_INACTIVE')
  })

  test('the log never holds the DOPIMS token, the ticket or the client secret', async () => {
    const { s, m } = sso(ok)
    await s.issue(client)
    await code(s.issue({ ...client, clientSecret: 'wrong-secret-value-xyz' }))
    const text = m.text()
    for (const secret of [PIMS_TOKEN, 'T'.repeat(43), SECRET, 'wrong-secret-value-xyz']) assert.ok(!text.includes(secret), secret.slice(0, 8))
    assert.match(text, /sso ticket issued/)
  })
})

describe('DOPIMS sign-in routes', () => {
  function app(answer: Parameters<typeof pims>[0] = ok) {
    const seen: { ticket: string; device: unknown }[] = []
    const auth = {
      async redeemSsoTicket(ticket: string, device: { ip?: string | null; takeOver?: boolean }) {
        seen.push({ ticket, device })
        if (ticket.startsWith('busy') && !device.takeOver) {
          const e = new AppError(409, 'DEVICE_IN_USE', 'Perangkat ini sedang dipakai oleh X (x).')
          e.details = { returnUrl: 'http://pims.test:8140/Home/Selector' }
          throw e
        }
        if (ticket.startsWith('spent')) throw new AppError(400, 'SSO_TICKET_INVALID', 'Tautan masuk dari DOPIMS sudah tidak berlaku atau sudah dipakai. Buka lagi DOD dari menu DOPIMS.')
        return { token: 'dod-token', expiresAt: new Date(Date.now() + 3600e3).toISOString(), user: { id: 'u1', username: 'budi', name: 'Budi', role: 'viewer' }, returnUrl: 'http://pims.test:8140/Home/Selector' }
      },
      async userForToken(): Promise<never> {
        throw unauthenticated()
      },
    }
    const config = loadConfig({ ...ENV, DOD_TRUSTED_PROXIES: '127.0.0.1' })
    const m = memLog()
    const pimsSso = new PimsSso(config, tickets(), scopeSync().sync, m.log, pims(answer).f)
    const a = createServer(config, m.log, auth as unknown as AuthService)
    registerAuthRoutes(a, { auth: auth as unknown as AuthService, loginLimiter: new LoginLimiter(config.auth.loginLimit), log: m.log, pimsSso })
    return { a, seen }
  }
  const ticketReq = (a: ReturnType<typeof app>['a'], headers: Record<string, string>) =>
    a.inject({ method: 'POST', url: '/api/sso/pims/ticket', remoteAddress: '127.0.0.1', headers: { 'content-type': 'application/json', ...headers }, payload: { return_url: 'http://pims.test:8140/Home/Selector' } })

  test('ticket: no DOD session needed; answers { redirect_url, expires_in } or { code, message }', async () => {
    const { a } = app()
    const good = await ticketReq(a, { authorization: `Bearer ${PIMS_TOKEN}`, 'x-dod-client-id': 'dopims-web', 'x-dod-client-secret': SECRET })
    assert.equal(good.statusCode, 200)
    assert.deepEqual(Object.keys(JSON.parse(good.body)).sort(), ['expires_in', 'redirect_url'])
    const bad = await ticketReq(a, { authorization: `Bearer ${PIMS_TOKEN}`, 'x-dod-client-id': 'dopims-web', 'x-dod-client-secret': 'nope' })
    assert.equal(bad.statusCode, 401)
    const body = JSON.parse(bad.body)
    assert.deepEqual(Object.keys(body).sort(), ['code', 'message'])
    assert.equal(body.code, 'CLIENT_UNAUTHORIZED')
    assert.equal(good.headers['cache-control'], 'no-store')
  })

  test('ticket: DOPIMS unreachable answers 502 in the same flat shape', async () => {
    const r = await ticketReq(app(new Error('down')).a, { authorization: `Bearer ${PIMS_TOKEN}`, 'x-dod-client-id': 'dopims-web', 'x-dod-client-secret': SECRET })
    assert.equal(r.statusCode, 502)
    assert.equal(JSON.parse(r.body).code, 'PIMS_UNAVAILABLE')
  })

  test('redeem: client address and takeOver reach the auth service; refusals carry the way back to DOPIMS', async () => {
    const { a, seen } = app()
    const redeem = (ticket: string, takeOver?: boolean) =>
      a.inject({ method: 'POST', url: '/api/auth/sso/pims/redeem', remoteAddress: '127.0.0.1', headers: { 'x-forwarded-for': '198.51.100.20' }, payload: { ticket, ...(takeOver ? { takeOver } : {}) } })
    const busy = await redeem('busy-0123456789abcdefghij')
    assert.equal(busy.statusCode, 409)
    assert.equal(JSON.parse(busy.body).error.details.returnUrl, 'http://pims.test:8140/Home/Selector')
    const taken = await redeem('busy-0123456789abcdefghij', true)
    assert.equal(taken.statusCode, 200)
    assert.equal(JSON.parse(taken.body).returnUrl, 'http://pims.test:8140/Home/Selector')
    assert.deepEqual(seen.map((x) => x.device), [{ ip: '198.51.100.20', takeOver: false }, { ip: '198.51.100.20', takeOver: true }])
    assert.equal((await redeem('spent-0123456789abcdefghij')).statusCode, 400)
    assert.equal((await redeem('short')).statusCode, 400)
  })
})
