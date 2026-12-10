/**
 * Sign-in from DOPIMS, server side of step 1 (docs/SSO_DOPIMS.md).
 *
 *   DOPIMS server ──POST /api/sso/pims/ticket (client id + secret, Bearer = the person's DOPIMS token)──▶ DOD
 *   DOD ──GET ValidateSession (same Bearer)──▶ DOPIMS: is that session still active, and whose is it?
 *   DOD: the DOD account of that DOPIMS user id (dor_user.identity_issuer = 'dopims'), created on first use, its
 *        data access replaced by the DOPIMS scope (ValidateSession `access`, dataAccess/pimsScope.ts) → one-time ticket
 *   DOD ──{ redirect_url, expires_in }──▶ DOPIMS, which sends the browser to redirect_url (/sso/pims?ticket=…)
 *
 * DOD never holds DOPIMS's signing key and never keeps the DOPIMS token: it is passed once to ValidateSession and
 * dropped. Tokens, tickets and the client secret are never logged. Refusals answer `{ code, message }` (the shape the
 * DOPIMS team was given), and the message is written for the person, who sees it on the DOPIMS module page.
 */
import { createHash, timingSafeEqual } from 'node:crypto'
import type pg from 'pg'
import { z } from 'zod'
import type { Config } from '../config/config.ts'
import { AppError } from '../http/errors.ts'
import type { Logger } from '../log/logger.ts'
import type { PimsAssignment, PimsSkip } from '../dataAccess/pimsScope.ts'
import { PimsScopeRow } from '../dataAccess/pimsScope.ts'
import type { Role, SsoIdentity } from './authService.ts'

/** identity_issuer of DOD accounts linked to a DOPIMS user (external_subject = the DOPIMS user id). */
export const PIMS_ISSUER = 'dopims'

/** A DOPIMS user id: numeric (snowflake) in practice; letters, digits, - and _ accepted. */
export const PIMS_SUBJECT = /^[A-Za-z0-9_-]{1,64}$/

/** A DOPIMS session with less than this left is treated as over: the DOD session would end at once. */
export const SESSION_END_MARGIN_MS = 60_000
export const PIMS_SESSION_OVER = 'Sesi DOPIMS Anda sudah berakhir, masuk lagi di DOPIMS.'

export const TicketBody = z
  .object({
    company_id: z.union([z.string(), z.number()]).nullish(),
    businessunit_id: z.union([z.string(), z.number()]).nullish(),
    return_url: z.string().max(2000).nullish(),
  })
  .passthrough()

/** What DOPIMS ValidateSession answers (flat, or wrapped in `data` like other Pengaturan endpoints). */
const PimsSession = z.object({
  userid: z.union([z.string(), z.number()]).optional(),
  id: z.union([z.string(), z.number()]).optional(),
  username: z.string().nullish(),
  fullname: z.string().nullish(),
  is_active: z.boolean().nullish(),
  /** When the DOPIMS session ends (JWT exp, ISO 8601 UTC): the DOD session opened from it ends no later. */
  expires_at: z.string().max(64).nullish(),
  /** The person's ms_user_detail rows (the DOPIMS scope); required: without it DOD cannot know what to show. */
  access: z.array(z.unknown()).max(500).nullish(),
})

export type Fetch = (url: string, init: { method: string; headers: Record<string, string>; signal: AbortSignal; redirect: 'error' }) => Promise<{ status: number; json(): Promise<unknown> }>

interface TicketIssuer {
  issueSsoTicket(
    identity: SsoIdentity,
    opts: { returnUrl: string | null; ttlMs: number; defaultRole: Role; sessionExpiresAt: Date | null },
    sync: (client: pg.PoolClient, userId: string) => Promise<Record<string, unknown>>,
  ): Promise<{ ticket: string; username: string; created: boolean }>
}

/** Data access from the DOPIMS scope (DataAccessService). */
export interface ScopeSync {
  fromPims(rows: PimsScopeRow[]): Promise<{ assignments: (PimsAssignment & { label: string })[]; skipped: PimsSkip[] }>
  replaceFromPims(c: pg.PoolClient, userId: string, list: (PimsAssignment & { label: string })[], meta: Record<string, unknown>): Promise<{ changed: boolean }>
}

const sameSecret = (a: string, b: string) => timingSafeEqual(createHash('sha256').update(a).digest(), createHash('sha256').update(b).digest())

export class PimsSso {
  private readonly cfg: Config['ssoPims']
  private readonly tickets: TicketIssuer
  private readonly scope: ScopeSync
  private readonly log: Logger
  private readonly fetch: Fetch

  constructor(config: Pick<Config, 'ssoPims'>, tickets: TicketIssuer, scope: ScopeSync, log: Logger, fetchImpl: Fetch = fetch as unknown as Fetch) {
    this.cfg = config.ssoPims
    this.tickets = tickets
    this.scope = scope
    this.log = log
    this.fetch = fetchImpl
  }

  get enabled() {
    return !!this.cfg
  }

  /** The return address DOD keeps for the "back to DOPIMS" link: only on an allowed origin, else none. */
  returnUrl(raw: string | null | undefined): string | null {
    if (!this.cfg || !raw || !URL.canParse(raw)) return null
    const u = new URL(raw)
    if ((u.protocol !== 'http:' && u.protocol !== 'https:') || u.username || u.password) return null
    return this.cfg.returnOrigins.includes(u.origin) ? u.href : null
  }

  async issue(req: { clientId: string | undefined; clientSecret: string | undefined; pimsToken: string | null; body: unknown }) {
    const started = Date.now()
    const cfg = this.cfg
    if (!cfg) throw new AppError(503, 'SSO_DISABLED', 'Masuk ke DOD dari DOPIMS belum diaktifkan. Hubungi admin DOD.')
    if (req.clientId !== cfg.clientId || !sameSecret(req.clientSecret ?? '', cfg.clientSecret)) {
      this.log.warn({ clientId: (req.clientId ?? '').slice(0, 64) }, 'sso ticket refused: unknown client')
      throw new AppError(401, 'CLIENT_UNAUTHORIZED', 'DOPIMS tidak dikenali oleh DOD (konfigurasi SSO tidak cocok). Hubungi admin DOPIMS atau DOD.')
    }
    const body = TicketBody.safeParse(req.body ?? {})
    if (!body.success) throw new AppError(400, 'VALIDATION_ERROR', 'Permintaan tiket dari DOPIMS tidak valid.')
    const token = req.pimsToken
    if (!token || token.length > 8192) throw new AppError(401, 'PIMS_TOKEN_INVALID', 'Sesi DOPIMS Anda sudah berakhir. Silakan login ulang di DOPIMS.')

    const person = await this.validate(cfg, token)
    const subject = person.subject
    // The organization master is read before the transaction: no lock is held while it loads.
    const mapped = await this.scope.fromPims(person.access)
    const given = this.returnUrl(body.data.return_url)
    if (body.data.return_url && !given) this.log.warn('sso ticket: return_url not on DOD_SSO_PIMS_RETURN_ORIGINS, ignored')
    // A session opened from DOPIMS always has a way back (it replaces Keluar): DOPIMS's own page, else its first origin.
    const first = cfg.returnOrigins[0]
    const returnUrl = given ?? (first ? `${first}/` : null)
    try {
      const identity: SsoIdentity = { issuer: PIMS_ISSUER, subject, username: person.username, name: person.name }
      const meta = { rows: person.access.length, skipped: mapped.skipped }
      const { ticket, username, created } = await this.tickets.issueSsoTicket(identity, { returnUrl, ttlMs: cfg.ticketMs, defaultRole: cfg.defaultRole, sessionExpiresAt: person.sessionExpiresAt }, (c, userId) =>
        this.scope.replaceFromPims(c, userId, mapped.assignments, meta))
      if (mapped.skipped.length) this.log.warn({ pimsUser: subject, skipped: mapped.skipped.map((s) => ({ row: s.row, code: s.code })) }, 'sso: DOPIMS scope rows that grant nothing in DOD')
      this.log.info({ pimsUser: subject, username, created, assignments: mapped.assignments.length, ms: Date.now() - started }, 'sso ticket issued')
      return { redirect_url: `${cfg.publicUrl}/sso/pims?ticket=${encodeURIComponent(ticket)}`, expires_in: Math.round(cfg.ticketMs / 1000) }
    } catch (e) {
      if (e instanceof AppError) this.log.info({ pimsUser: subject, code: e.code }, 'sso ticket refused')
      throw e
    }
  }

  /** Asks DOPIMS whether the token's session is active; returns the DOPIMS user and their scope rows. */
  private async validate(cfg: NonNullable<Config['ssoPims']>, token: string): Promise<{ subject: string; username: string | null; name: string | null; access: PimsScopeRow[]; sessionExpiresAt: Date | null }> {
    const unavailable = (diagnostic: string) =>
      new AppError(502, 'PIMS_UNAVAILABLE', 'DOD tidak dapat memeriksa sesi DOPIMS Anda saat ini. Coba beberapa saat lagi.', diagnostic)
    let res: Awaited<ReturnType<Fetch>>
    try {
      res = await this.fetch(cfg.validateUrl, {
        method: 'GET',
        headers: { Authorization: `Bearer ${token}`, Accept: 'application/json' },
        signal: AbortSignal.timeout(cfg.timeoutMs),
        redirect: 'error',
      })
    } catch (e) {
      const name = (e as { name?: string }).name
      throw unavailable(name === 'TimeoutError' ? 'ValidateSession timeout' : `ValidateSession unreachable (${name ?? 'error'})`)
    }
    if (res.status === 401 || res.status === 403) throw new AppError(401, 'PIMS_TOKEN_INVALID', 'Sesi DOPIMS Anda sudah berakhir. Silakan login ulang di DOPIMS.')
    if (res.status < 200 || res.status >= 300) throw unavailable(`ValidateSession HTTP ${res.status}`)
    let raw: unknown
    try {
      raw = await res.json()
    } catch {
      throw unavailable('ValidateSession: not JSON')
    }
    const inner = raw && typeof raw === 'object' && 'data' in raw && (raw as { data: unknown }).data && typeof (raw as { data: unknown }).data === 'object' ? (raw as { data: unknown }).data : raw
    const s = PimsSession.safeParse(inner)
    const subject = s.success ? String(s.data.userid ?? s.data.id ?? '') : ''
    if (!s.success || !PIMS_SUBJECT.test(subject)) throw unavailable('ValidateSession: no user id in the answer')
    if (s.data.is_active !== true) throw new AppError(403, 'PIMS_ACCOUNT_INACTIVE', 'Akun DOPIMS Anda tidak aktif. Hubungi admin DOPIMS.')
    if (!s.data.access) throw unavailable('ValidateSession: no access rows (DOPIMS must send the ms_user_detail scope)')
    const access: PimsScopeRow[] = []
    for (const row of s.data.access) {
      const r = PimsScopeRow.safeParse(row)
      if (!r.success) throw unavailable('ValidateSession: an access row has an unexpected shape')
      access.push(r.data)
    }
    return { subject, username: s.data.username ?? null, name: s.data.fullname ?? null, access, sessionExpiresAt: this.sessionEnd(s.data.expires_at, subject) }
  }

  /**
   * The end of the DOPIMS session. Missing or unreadable: null (the DOD default session length applies, with a
   * warning). Already over or within SESSION_END_MARGIN_MS: refused, the person must sign in at DOPIMS again.
   */
  private sessionEnd(value: string | null | undefined, subject: string): Date | null {
    if (!value) {
      this.log.warn({ pimsUser: subject }, 'sso: ValidateSession sent no expires_at, DOD default session length used')
      return null
    }
    const at = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}(:\d{2}(\.\d+)?)?(Z|[+-]\d{2}:?\d{2})$/.test(value) ? new Date(value) : null
    if (!at || Number.isNaN(at.getTime())) {
      this.log.warn({ pimsUser: subject }, 'sso: ValidateSession expires_at unreadable, DOD default session length used')
      return null
    }
    if (at.getTime() - Date.now() < SESSION_END_MARGIN_MS) throw new AppError(401, 'PIMS_TOKEN_INVALID', PIMS_SESSION_OVER)
    return at
  }
}
