/**
 * Laporan DOPIMS (docs/DOD_GATE.md): reports read live from the DOPIMS transaction databases by dod-gate.
 *
 *   Browser ─▶ DOD API (session, menu dopims, BU scope, audit, query log) ─▶ dod-gate (127.0.0.1, key) ─▶ DOPIMS
 *
 * DOD API is the only door: the user's data access scope decides which BUs and afdeling they may ask for, and only
 * one BU per request. A BU-wide grant gives the whole BU; an afdeling-level grant gives those afdeling only (sent to
 * dod-gate as `divisions`). Rayon- and ownership-level grants cannot be applied to these transactions yet, so they
 * give nothing here (fail-closed) and the message says so.
 *
 * Two sources (owner decision 14 Dec 2026): "Server DOD" (the gate of the DOPIMS copy on this server, every BU) and
 * "DOPIMS Tim Dev" (a second gate reading the DOPIMS dev team's server: SAM BUs only, test data, never official
 * figures). Login and BU scope are DOD's for both; only the data source changes. Results, query log and downloads
 * are kept apart per source, and every Tim Dev result carries its label.
 */
import { z } from 'zod'
import type { Config } from '../config/config.ts'
import type { User } from '../auth/authService.ts'
import { profileFilter, type AccessScope, type ProfileFilter } from '../dataAccess/guard.ts'
import { AppError } from '../http/errors.ts'
import type { Logger } from '../log/logger.ts'
import type { QueryMetric } from '../log/queryLog.ts'

export const SOURCES = {
  dod: { id: 'dod', label: 'Server DOD', official: true, note: null },
  timdev: { id: 'timdev', label: 'DOPIMS Tim Dev', official: false, note: 'Data uji – bukan angka resmi' },
} as const
export type SourceId = keyof typeof SOURCES
export const SourceSchema = z.enum(['dod', 'timdev']).default('dod')

export type GateFetch = (url: string, init: { method: string; headers: Record<string, string>; body?: string; signal: AbortSignal }) => Promise<{ status: number; json(): Promise<unknown> }>

export const RunSchema = z
  .object({
    bu: z.string().regex(/^\d{1,20}$/, 'Pilih satu BU.'),
    dateFrom: z.string().regex(/^\d{4}-\d{2}-\d{2}$/),
    dateTo: z.string().regex(/^\d{4}-\d{2}-\d{2}$/),
    afdeling: z.string().regex(/^\d{1,20}$/).optional(),
    page: z.number().int().min(1).max(100_000).optional(),
    pageSize: z.number().int().min(1).max(10000).optional(),
    /** The rows under one row of the report (reports that announce `detail`), e.g. the attendances of a date × afdeling. */
    detail: z.boolean().optional(),
    /** Which rows under a group row (e.g. lengkap: the complete workers of a day). */
    detailKey: z.string().regex(/^[a-z0-9-]{0,40}$/).optional(),
    source: SourceSchema.optional(),
  })
  .strict()

export interface UnitOption {
  id: string
  code: string
  name: string
  /** true: the user's scope covers only some afdeling of this BU. */
  partial: boolean
}

interface Deps {
  scopeFor(u: User): Promise<AccessScope>
  denied(u: User, code: string, target: string): void
  record(m: QueryMetric): void
}

/** What the user may read of one BU: the whole BU (divisions null) or these ms_division ids. */
type BuAccess = { divisions: string[] | null }

export function buAccess(f: ProfileFilter | null, bu: string): BuAccess | null {
  if (!f) return { divisions: null }
  if (f.fullUnitIds.includes(bu)) return { divisions: null }
  const divisions = [...new Set(f.divisionPairs.filter((p) => p.unitId === bu).map((p) => p.divisionId))]
  return divisions.length ? { divisions } : null
}

export class DopimsReportService {
  private readonly gates: Record<SourceId, Config['gate']>
  private readonly deps: Deps
  private readonly log: Logger
  private readonly fetch: GateFetch

  constructor(config: Pick<Config, 'gate'> & Partial<Pick<Config, 'gateTimdev'>>, deps: Deps, log: Logger, fetchImpl: GateFetch = fetch as unknown as GateFetch) {
    this.gates = { dod: config.gate, timdev: config.gateTimdev ?? null }
    this.deps = deps
    this.log = log
    this.fetch = fetchImpl
  }

  get enabled() {
    return !!this.gates.dod
  }

  /** The sources this server offers (Server DOD first). */
  sources() {
    return { sources: (Object.keys(SOURCES) as SourceId[]).filter((k) => this.gates[k]).map((k) => SOURCES[k]) }
  }

  private async call<T>(source: SourceId, method: 'GET' | 'POST', path: string, body?: unknown): Promise<T> {
    const cfg = this.gates[source]
    if (!cfg) {
      if (source === 'dod') throw new AppError(503, 'GATE_DISABLED', 'Laporan DOPIMS belum diaktifkan di server DOD. Hubungi admin DOD.')
      throw new AppError(503, 'SOURCE_DISABLED', `Sumber ${SOURCES[source].label} belum diaktifkan di server DOD. Pilih Server DOD atau hubungi admin DOD.`)
    }
    const label = SOURCES[source].label
    let res: Awaited<ReturnType<GateFetch>>
    try {
      res = await this.fetch(cfg.url + path, {
        method,
        headers: { 'X-DOD-Gate-Key': cfg.key, Accept: 'application/json', ...(body ? { 'Content-Type': 'application/json' } : {}) },
        body: body ? JSON.stringify(body) : undefined,
        signal: AbortSignal.timeout(cfg.timeoutMs),
      })
    } catch (e) {
      const name = (e as { name?: string }).name
      this.log.warn({ path, source, err: name }, 'dod-gate unreachable')
      if (name === 'TimeoutError') throw new AppError(504, 'REPORT_TIMEOUT', 'Laporan terlalu lama diproses. Persingkat periode atau pilih satu afdeling.')
      throw new AppError(503, 'GATE_UNAVAILABLE', source === 'dod' ? 'Layanan Laporan DOPIMS sedang tidak berjalan. Coba beberapa saat lagi atau hubungi admin DOD.' : `Sumber ${label} sedang tidak bisa dihubungi. Coba beberapa saat lagi atau pilih Server DOD.`)
    }
    const json = (await res.json().catch(() => null)) as { error?: { code?: string; message?: string } } | null
    if (res.status >= 200 && res.status < 300 && json) return json as T
    if (res.status === 401) {
      this.log.error({ source }, 'dod-gate refused the key: the key differs between DOD API and dod-gate')
      throw new AppError(503, 'GATE_UNAVAILABLE', 'Layanan Laporan DOPIMS belum terhubung dengan benar. Hubungi admin DOD.')
    }
    const code = json?.error?.code ?? 'GATE_ERROR'
    let message = json?.error?.message ?? 'Laporan DOPIMS tidak dapat dibuat saat ini.'
    if (source !== 'dod' && code === 'BU_UNAVAILABLE') message = `BU ini tidak tersedia di sumber ${label}.`
    // Which tables are missing is for the admin (gate log), not for the user (owner, 14 Dec 2026: no technical text).
    if (code === 'REPORT_DISABLED') message = `Laporan ini belum tersedia di sumber ${label}.`
    throw new AppError(res.status >= 400 && res.status < 600 ? res.status : 502, code, message)
  }

  /** The user's filter; no scope = 403 SCOPE_UNRESOLVED (audited). */
  private async filterOf(u: User, target: string) {
    try {
      return profileFilter(await this.deps.scopeFor(u))
    } catch (e) {
      if (e instanceof AppError) this.deps.denied(u, e.code, target)
      throw e
    }
  }

  private async access(u: User, bu: string, target: string): Promise<BuAccess> {
    const f = await this.filterOf(u, target)
    const a = buAccess(f, bu)
    if (a) return a
    this.deps.denied(u, 'OUT_OF_SCOPE', target)
    const onlyRayonOrOwnership = !!f && [...f.rayonPairs, ...f.ownershipPairs].some((p) => p.unitId === bu)
    throw new AppError(
      403,
      'OUT_OF_SCOPE',
      onlyRayonOrOwnership
        ? 'Cakupan akses data Anda di BU ini per rayon atau kepemilikan, sedangkan Laporan DOPIMS baru mendukung cakupan BU atau afdeling. Hubungi pengelola akses data.'
        : 'BU ini di luar cakupan akses data Anda.',
    )
  }

  async reports(source: SourceId = 'dod') {
    return this.call<{ reports: unknown[] }>(source, 'GET', '/reports')
  }

  /** BUs the user may choose: those with a DOPIMS database, inside their scope. */
  async units(u: User, source: SourceId = 'dod'): Promise<{ units: UnitOption[] }> {
    const f = await this.filterOf(u, 'dopims:units')
    const all = (await this.call<{ units: { id: string; code: string; name: string }[] }>(source, 'GET', '/units')).units
    const units: UnitOption[] = []
    for (const x of all) {
      const a = buAccess(f, x.id)
      if (a) units.push({ id: x.id, code: x.code, name: x.name, partial: a.divisions !== null })
    }
    return { units }
  }

  /** Afdeling of a BU the user may choose (all of them, or those of an afdeling-level scope). */
  async afdeling(u: User, bu: string, source: SourceId = 'dod') {
    if (!/^\d{1,20}$/.test(bu)) throw new AppError(400, 'BU_REQUIRED', 'Pilih satu BU.')
    const a = await this.access(u, bu, `dopims:bu:${bu}`)
    const r = await this.call<{ bu: unknown; afdeling: { id: string; divisionId: string; code: string; name: string }[] }>(source, 'GET', `/units/${bu}/afdeling`)
    return { bu: r.bu, afdeling: a.divisions ? r.afdeling.filter((d) => a.divisions!.includes(d.divisionId)) : r.afdeling }
  }

  async run(u: User, reportId: string, { source = 'dod', ...input }: z.infer<typeof RunSchema>) {
    if (!/^[a-z0-9-]{1,64}$/.test(reportId)) throw new AppError(404, 'REPORT_NOT_FOUND', 'Laporan tidak dikenal.')
    const a = await this.access(u, input.bu, `dopims:${reportId}:${input.bu}`)
    const started = new Date()
    const metric = (status: QueryMetric['status'], rows: number | null, errorCode: string | null) =>
      this.deps.record({ started, durationMs: Date.now() - started.getTime(), connectionId: source === 'dod' ? 'dod-gate' : `dod-gate-${source}`, datasetId: source === 'dod' ? `dopims:${reportId}` : `dopims-${source}:${reportId}`, userId: u.id, kind: 'dopims.report', status, rows, errorCode })
    try {
      const r = await this.call<{ page?: { totalRows?: number } }>(source, 'POST', `/reports/${reportId}/run`, { ...input, user: u.username, ...(a.divisions ? { divisions: a.divisions } : {}) })
      metric('ok', r.page?.totalRows ?? null, null)
      return { ...r, source: SOURCES[source] }
    } catch (e) {
      metric('error', null, e instanceof AppError ? e.code : 'ERROR')
      throw e
    }
  }
}
