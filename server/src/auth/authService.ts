/**
 * Users and sessions in DOD's metadata DB. Passwords are scrypt hashes; session tokens are random
 * and only their SHA-256 hash is stored, so a database leak does not expose live sessions.
 */
import { createHash, randomBytes, randomUUID, scrypt as scryptCb, timingSafeEqual } from 'node:crypto'
import { promisify } from 'node:util'
import type pg from 'pg'
import type { Config } from '../config/config.ts'
import type { MetadataDb } from '../db/metadataDb.ts'
import { AppError, unauthenticated } from '../http/errors.ts'
import { rollback } from '../db/connection.ts'
import type { Logger } from '../log/logger.ts'
import { PIMS_SESSION_OVER, SESSION_END_MARGIN_MS } from './pimsSso.ts'

const scrypt = promisify(scryptCb) as (pw: string, salt: Buffer, len: number) => Promise<Buffer>

export type Role = 'admin' | 'analyst' | 'publisher' | 'viewer'
export interface User {
  id: string
  username: string
  name: string
  role: Role
}

export async function hashPassword(pw: string): Promise<string> {
  const salt = randomBytes(16)
  const key = await scrypt(pw, salt, 64)
  return `scrypt$${salt.toString('base64')}$${key.toString('base64')}`
}

async function verifyPassword(pw: string, stored: string): Promise<boolean> {
  const [alg, salt, key] = stored.split('$')
  if (alg !== 'scrypt' || !salt || !key) return false
  const expected = Buffer.from(key, 'base64')
  const actual = await scrypt(pw, Buffer.from(salt, 'base64'), expected.length)
  return timingSafeEqual(expected, actual)
}

const hashToken = (t: string) => createHash('sha256').update(t).digest('hex')

/** The client address of a sign-in (clientIp(), trusted-proxy aware) and whether the person chose takeOver. */
/** An identity confirmed by a trusted sign-in source (DOPIMS ValidateSession). */
export interface SsoIdentity {
  issuer: string
  subject: string
  username: string | null
  name: string | null
}

export interface Device {
  ip?: string | null
  takeOver?: boolean
}

/** Same wording as the browser's own check (src/stores/deviceSession.ts). */
export const deviceInUseMessage = (holder: { name: string; username: string }) =>
  `Perangkat ini sedang dipakai oleh ${holder.name || holder.username} (${holder.username}). Keluarkan akun tersebut dari perangkat ini sebelum masuk dengan akun lain.`

export const ACCOUNT_IN_USE_MESSAGE =
  'Akun ini sedang dipakai di perangkat lain. Satu akun hanya dapat dipakai di satu perangkat. Keluarkan akun dari perangkat tersebut untuk masuk di sini.'
const ACCOUNT_ALSO_ELSEWHERE = 'Akun Anda juga sedang dipakai di perangkat lain dan akan dikeluarkan dari sana.'
const SESSION_ENDED_MESSAGE = {
  account: 'Sesi Anda berakhir karena akun ini masuk di perangkat lain. Jika itu bukan Anda, masuk kembali lalu ganti password.',
  device: 'Sesi Anda berakhir karena akun lain masuk di perangkat ini.',
} as const
/** How long a browser whose session was ended by a sign-in elsewhere is told why (hours). */
const SESSION_END_KEEP_HOURS = 48

/** Deletes sessions with `sql` (… RETURNING added here) and remembers why they ended; returns how many ended. */
async function endSessions(client: pg.PoolClient, sql: string, values: unknown[], reason: 'account' | 'device') {
  const r = await client.query<{ token_hash: string }>(`${sql} RETURNING token_hash`, values)
  if (r.rows.length)
    await client.query(
      'INSERT INTO dor_session_end (token_hash, reason) SELECT unnest($1::text[]), $2 ON CONFLICT (token_hash) DO NOTHING',
      [r.rows.map((x) => x.token_hash), reason],
    )
  return r.rows.length
}

export class AuthService {
  private readonly db: MetadataDb
  private readonly config: Config
  private readonly log: Logger

  constructor(db: MetadataDb, config: Config, log: Logger) {
    this.db = db
    this.config = config
    this.log = log
  }

  /** Creates the first administrator from DOD_ADMIN_* when no user exists yet. */
  async ensureAdmin() {
    const { rows } = await this.db.query<{ n: string }>('SELECT count(*) AS n FROM dor_user')
    if (Number(rows[0]?.n) > 0) return
    const pw = this.config.auth.adminPassword
    if (!pw) {
      this.log.warn('no users exist and DOD_ADMIN_PASSWORD is not set: nobody can sign in until it is configured')
      return
    }
    if (pw.length < 8 && this.config.env === 'production') throw new Error('DOD_ADMIN_PASSWORD must be at least 8 characters in production')
    await this.db.query('INSERT INTO dor_user (id, username, name, role, password_hash) VALUES ($1,$2,$3,$4,$5)', [
      randomUUID(),
      this.config.auth.adminUsername,
      this.config.auth.adminName,
      'admin',
      await hashPassword(pw),
    ])
    this.log.info({ username: this.config.auth.adminUsername }, 'initial administrator created')
  }

  /**
   * Signs in. One device, one user, and one user, one device: `device.ip` is the client address (clientIp(),
   * trusted-proxy aware).
   * - While another user holds a valid session opened from that address, the sign-in is refused with DEVICE_IN_USE.
   * - While this user holds a valid session opened from another address (another laptop), it is refused with
   *   ACCOUNT_IN_USE.
   * Both are checked only after the password is proven, so nothing is shown to someone without valid credentials.
   * With `takeOver` those sessions end (audited; their browsers are told why on their next request, see
   * userForToken) and the sign-in goes ahead. The same user may sign in again from the same address (another
   * browser of the device). An unknown address is not bound to a device.
   */
  async login(username: string, password: string, device: Device = {}) {
    const { rows } = await this.db.query<User & { password_hash: string; active: boolean }>('SELECT id, username, name, role, password_hash, active FROM dor_user WHERE lower(username) = lower($1)', [username.trim()])
    const u = rows[0]
    // Always run a hash comparison so response time does not reveal whether the user exists.
    const ok = await verifyPassword(password, u?.password_hash ?? 'scrypt$AAAAAAAAAAAAAAAAAAAAAA==$AAAA')
    if (!u || !ok || !u.active) {
      this.log.info({ username: username.trim().slice(0, 64), reason: !u ? 'unknown_user' : !u.active ? 'inactive' : 'bad_password' }, 'login rejected')
      throw new AppError(401, 'INVALID_CREDENTIALS', 'Username atau password salah.')
    }
    const user: User = { id: u.id, username: u.username, name: u.name, role: u.role }
    return (await this.openSession(device, async () => ({ user }))).session
  }

  /**
   * DOPIMS sign-in, step 1 (called by the DOPIMS server after DOPIMS confirmed the person's session; see
   * auth/pimsSso.ts): a one-time ticket for the DOD account of that DOPIMS identity, created on first use
   * (provision). One transaction: account, data access (`sync`, from the DOPIMS scope) and ticket commit together
   * or not at all. Refused only when an admin deactivated the account. Only the ticket's hash is stored.
   */
  async issueSsoTicket(
    identity: SsoIdentity,
    opts: { returnUrl: string | null; ttlMs: number; defaultRole: Role; sessionExpiresAt?: Date | null },
    sync: (client: pg.PoolClient, userId: string) => Promise<Record<string, unknown>>,
  ) {
    const ticket = randomBytes(32).toString('base64url')
    const client = await this.db.pool.connect()
    let broken: Error | undefined
    try {
      await client.query('BEGIN')
      // Two tabs opening DOD at once must not create the account twice.
      await client.query('SELECT pg_advisory_xact_lock(hashtext($1))', [`dod.sso|${identity.issuer}|${identity.subject}`])
      const found = await client.query<{ id: string; username: string; name: string; active: boolean }>(
        'SELECT id, username, name, active FROM dor_user WHERE identity_issuer = $1 AND external_subject = $2 FOR UPDATE',
        [identity.issuer, identity.subject],
      )
      let u = found.rows[0]
      let created = false
      if (!u) {
        u = await this.provision(client, identity, opts.defaultRole)
        created = true
      } else if (!u.active) {
        throw new AppError(403, 'DOD_ACCOUNT_INACTIVE', 'Akun DOD Anda dinonaktifkan oleh admin DOD. Hubungi admin DOD.')
      } else if (identity.name && identity.name !== u.name) {
        await client.query('UPDATE dor_user SET name = $2, updated_at = now() WHERE id = $1', [u.id, identity.name])
      }
      const synced = await sync(client, u.id)
      await client.query('DELETE FROM dor_sso_ticket WHERE expires_at < now() OR used_at IS NOT NULL')
      await client.query(
        `INSERT INTO dor_sso_ticket (ticket_hash, user_id, issuer, subject, return_url, expires_at, session_expires_at) VALUES ($1,$2,$3,$4,$5, now() + $6 * interval '1 millisecond', $7)`,
        [hashToken(ticket), u.id, identity.issuer, identity.subject, opts.returnUrl, opts.ttlMs, opts.sessionExpiresAt ?? null],
      )
      await client.query('INSERT INTO dor_audit (user_id, action, target, detail) VALUES ($1, $2, $1, $3)', [u.id, 'auth.sso_ticket', JSON.stringify({ issuer: identity.issuer, subject: identity.subject, created })])
      await client.query('COMMIT')
      return { ticket, username: u.username, created, ...synced }
    } catch (e) {
      broken = await rollback(client, e)
      throw e
    } finally {
      client.release(broken)
    }
  }

  /**
   * First DOPIMS sign-in: the DOD account is created from the DOPIMS identity (no manual mapping). Username = the
   * DOPIMS username exactly, never altered (owner's decision 10 Dec): a username DOD cannot hold, or one a DOD account
   * already has, is refused (an existing account is never taken over by name, nor is a suffix added). The password is
   * random and never shown: the account signs in only through DOPIMS.
   */
  private async provision(client: pg.PoolClient, identity: SsoIdentity, role: Role) {
    const username = (identity.username ?? '').trim()
    if (!/^[A-Za-z0-9._@-]{3,64}$/.test(username)) {
      throw new AppError(409, 'PIMS_USERNAME_INVALID', 'Akun DOD untuk Anda tidak dapat dibuat karena username DOPIMS Anda tidak dapat dipakai di DOD (3–64 karakter: huruf, angka, titik, garis bawah, @ atau -). Hubungi admin DOD.')
    }
    const taken = await client.query('SELECT 1 FROM dor_user WHERE lower(username) = lower($1)', [username])
    if (taken.rowCount) throw new AppError(409, 'PIMS_USERNAME_TAKEN', 'Akun DOD untuk Anda tidak dapat dibuat karena username Anda sudah dipakai akun lain di DOD. Hubungi admin DOD.')
    const name = (identity.name ?? '').trim().slice(0, 120) || username
    const r = await client.query<{ id: string }>(
      'INSERT INTO dor_user (username, name, role, identity_issuer, external_subject, active, password_hash) VALUES ($1,$2,$3,$4,$5,true,$6) RETURNING id',
      [username, name, role, identity.issuer, identity.subject, await hashPassword(randomBytes(32).toString('base64url'))],
    )
    const id = r.rows[0]!.id
    await client.query('INSERT INTO dor_audit (user_id, action, target, detail) VALUES ($1, $2, $1, $3)', [id, 'user.provision', JSON.stringify({ issuer: identity.issuer, subject: identity.subject, username, role })])
    this.log.info({ username, role }, 'sso: DOD account created from DOPIMS')
    return { id, username, name, active: true }
  }

  /**
   * DOPIMS sign-in, step 2 (the browser, on /sso/pims): trades a ticket for an ordinary session under the same
   * one-device rules as login(). The ticket is spent only when the session opens: a DEVICE_IN_USE / ACCOUNT_IN_USE
   * refusal leaves it usable, so the person can choose takeOver within its lifetime. Every refusal carries the
   * DOPIMS return address (details.returnUrl) so the page can offer the way back.
   */
  async redeemSsoTicket(ticket: string, device: Device = {}) {
    const invalid = () => new AppError(400, 'SSO_TICKET_INVALID', 'Tautan masuk dari DOPIMS sudah tidak berlaku atau sudah dipakai. Buka lagi DOD dari menu DOPIMS.')
    let returnUrl: string | null = null
    try {
      const r = await this.openSession(device, async (client) => {
        const t = await client.query<{ user_id: string; issuer: string; subject: string; return_url: string | null; session_expires_at: Date | null }>(
          'SELECT user_id, issuer, subject, return_url, session_expires_at FROM dor_sso_ticket WHERE ticket_hash = $1 AND used_at IS NULL AND expires_at > now() FOR UPDATE',
          [hashToken(ticket)],
        )
        const row = t.rows[0]
        if (!row) throw invalid()
        returnUrl = row.return_url
        // The DOPIMS session must still have time left: a DOD session that would end at once is not opened.
        if (row.session_expires_at && row.session_expires_at.getTime() - Date.now() < SESSION_END_MARGIN_MS) {
          throw new AppError(401, 'PIMS_TOKEN_INVALID', PIMS_SESSION_OVER)
        }
        // The account must still be active and still linked to the identity the ticket was issued for.
        const u = await client.query<User>(
          'SELECT id, username, name, role FROM dor_user WHERE id = $1 AND active AND identity_issuer = $2 AND external_subject = $3',
          [row.user_id, row.issuer, row.subject],
        )
        if (!u.rows[0]) throw new AppError(403, 'DOD_ACCOUNT_INACTIVE', 'Akun DOD Anda sedang tidak aktif atau tidak lagi terhubung dengan akun DOPIMS. Hubungi admin DOD.')
        return { user: u.rows[0], detail: { via: 'dopims', subject: row.subject }, endsBy: row.session_expires_at }
      }, async (client) => {
        await client.query('UPDATE dor_sso_ticket SET used_at = now() WHERE ticket_hash = $1', [hashToken(ticket)])
      })
      return { ...r.session, returnUrl }
    } catch (e) {
      if (e instanceof AppError && returnUrl) e.details = { ...(e.details as object | undefined), returnUrl }
      throw e
    }
  }

  /**
   * Opens a session for the user `resolve` returns, inside one transaction (resolve runs first, so it may lock rows
   * such as an SSO ticket). One device, one user, and one user, one device: `device.ip` is the client address
   * (clientIp(), trusted-proxy aware). See login() for the rules. `beforeCommit` runs after the session row is
   * written (e.g. spends the ticket).
   */
  private async openSession(
    device: Device,
    resolve: (client: pg.PoolClient) => Promise<{ user: User; detail?: Record<string, unknown>; endsBy?: Date | null }>,
    beforeCommit?: (client: pg.PoolClient) => Promise<void>,
  ) {
    const ip = device.ip && device.ip !== 'unknown' ? device.ip : null
    const token = randomBytes(32).toString('base64url')
    let expiresAt = new Date(Date.now() + this.config.auth.sessionHours * 3600e3)
    // Checks and session insert are one transaction under a per-user and a per-address lock (always taken in that
    // order): two users signing in from one device, or one user from two devices, at the same moment cannot both pass.
    const client = await this.db.pool.connect()
    let broken: Error | undefined
    let u!: User
    try {
      await client.query('BEGIN')
      const resolved = await resolve(client)
      u = resolved.user
      // A session opened from DOPIMS ends no later than the DOPIMS session it came from.
      if (resolved.endsBy && resolved.endsBy < expiresAt) expiresAt = resolved.endsBy
      if (ip) {
        await client.query('SELECT pg_advisory_xact_lock(hashtext($1))', [`dod.user|${u.id}`])
        await client.query('SELECT pg_advisory_xact_lock(hashtext($1))', [`dod.device|${ip}`])
        const held = await client.query<{ id: string; username: string; name: string }>(
          `SELECT DISTINCT u.id, u.username, u.name FROM dor_session s JOIN dor_user u ON u.id = s.user_id
            WHERE s.client_ip = $1 AND s.user_id <> $2 AND s.expires_at > now() AND u.active ORDER BY u.username`,
          [ip, u.id],
        )
        // Sessions of this user on other devices (an address-less session counts as another device too).
        const elsewhere = await client.query<{ n: number }>(
          'SELECT count(*)::int AS n FROM dor_session WHERE user_id = $1 AND client_ip IS DISTINCT FROM $2 AND expires_at > now()',
          [u.id, ip],
        )
        const holder = held.rows[0]
        const otherDevices = elsewhere.rows[0]?.n ?? 0
        if ((holder || otherDevices) && !device.takeOver) {
          this.log.info({ username: u.username, holder: holder?.username, otherDevices }, holder ? 'login refused: device in use' : 'login refused: account in use')
          if (holder) throw new AppError(409, 'DEVICE_IN_USE', deviceInUseMessage(holder) + (otherDevices ? ` ${ACCOUNT_ALSO_ELSEWHERE}` : ''))
          throw new AppError(409, 'ACCOUNT_IN_USE', ACCOUNT_IN_USE_MESSAGE)
        }
        if (holder) {
          const ended = await endSessions(client, 'DELETE FROM dor_session WHERE client_ip = $1 AND user_id <> $2', [ip, u.id], 'device')
          await client.query('INSERT INTO dor_audit (user_id, action, detail) VALUES ($1, $2, $3)', [
            u.id,
            'auth.device_takeover',
            JSON.stringify({ signedOut: held.rows.map((h) => h.id), sessionsEnded: ended }),
          ])
          this.log.info({ username: u.username, signedOut: held.rows.map((h) => h.username) }, 'device taken over')
        }
        if (otherDevices) {
          const ended = await endSessions(client, 'DELETE FROM dor_session WHERE user_id = $1 AND client_ip IS DISTINCT FROM $2', [u.id, ip], 'account')
          await client.query('INSERT INTO dor_audit (user_id, action, target, detail) VALUES ($1, $2, $1, $3)', [u.id, 'auth.account_takeover', JSON.stringify({ sessionsEnded: ended })])
          this.log.info({ username: u.username, sessionsEnded: ended }, 'account moved to this device')
        }
      }
      await client.query('INSERT INTO dor_session (token_hash, user_id, expires_at, client_ip) VALUES ($1,$2,$3,$4)', [hashToken(token), u.id, expiresAt, ip])
      if (resolved.detail) await client.query('INSERT INTO dor_audit (user_id, action, detail) VALUES ($1, $2, $3)', [u.id, 'auth.login', JSON.stringify(resolved.detail)])
      else await client.query('INSERT INTO dor_audit (user_id, action) VALUES ($1, $2)', [u.id, 'auth.login'])
      if (beforeCommit) await beforeCommit(client)
      await client.query('COMMIT')
    } catch (e) {
      broken = await rollback(client, e)
      throw e
    } finally {
      client.release(broken)
    }
    await this.db.query('DELETE FROM dor_session WHERE expires_at < now()')
    await this.db.query(`DELETE FROM dor_session_end WHERE ended_at < now() - interval '${SESSION_END_KEEP_HOURS} hours'`)
    const user: User = { id: u.id, username: u.username, name: u.name, role: u.role }
    return { session: { token, expiresAt: expiresAt.toISOString(), user } }
  }

  async userForToken(token: string | null): Promise<User> {
    if (!token) throw unauthenticated()
    const { rows } = await this.db.query<User>(
      `SELECT u.id, u.username, u.name, u.role FROM dor_session s JOIN dor_user u ON u.id = s.user_id WHERE s.token_hash = $1 AND s.expires_at > now() AND u.active`,
      [hashToken(token)],
    )
    if (!rows[0]) {
      // A session ended by a sign-in elsewhere says so, so the person knows why they are on the sign-in page.
      const end = await this.db.query<{ reason: string }>(
        `SELECT reason FROM dor_session_end WHERE token_hash = $1 AND ended_at > now() - interval '${SESSION_END_KEEP_HOURS} hours'`,
        [hashToken(token)],
      )
      const reason = end.rows[0]?.reason
      if (reason === 'account' || reason === 'device') throw new AppError(401, 'SESSION_TAKEN_OVER', SESSION_ENDED_MESSAGE[reason])
      throw unauthenticated()
    }
    return rows[0]
  }

  /**
   * The signed-in user changes their own password. The current password must be correct; the other sessions of
   * the user end (the one making the change stays signed in).
   */
  async changePassword(userId: string, token: string | null, current: string, next: string) {
    const { rows } = await this.db.query<{ password_hash: string }>('SELECT password_hash FROM dor_user WHERE id = $1 AND active', [userId])
    const u = rows[0]
    if (!u || !(await verifyPassword(current, u.password_hash))) throw new AppError(400, 'INVALID_CURRENT_PASSWORD', 'Password saat ini salah.')
    if (current === next) throw new AppError(400, 'SAME_PASSWORD', 'Password baru harus berbeda dari password saat ini.')
    await this.db.query('UPDATE dor_user SET password_hash = $2, updated_at = now(), updated_by = $1 WHERE id = $1', [userId, await hashPassword(next)])
    const ended = await this.db.query('DELETE FROM dor_session WHERE user_id = $1 AND token_hash IS DISTINCT FROM $2', [userId, token ? hashToken(token) : null])
    await this.db.query('INSERT INTO dor_audit (user_id, action, target, detail) VALUES ($1, $2, $3, $4)', [userId, 'auth.password', userId, JSON.stringify({ otherSessionsEnded: ended.rowCount ?? 0 })])
    return { otherSessionsEnded: ended.rowCount ?? 0 }
  }

  async logout(token: string | null) {
    if (token) await this.db.query('DELETE FROM dor_session WHERE token_hash = $1', [hashToken(token)])
  }
}
