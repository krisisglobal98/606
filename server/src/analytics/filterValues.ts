/**
 * Filter values master: the dropdown values of every filter field of a dataset, built from the source once and kept
 * in DOD's database, so opening a dropdown reads DOD instead of scanning the warehouse (a 5-million-row fact table
 * took 12–30 s per dropdown for a Group-level user).
 *
 *   build    one statement per source table: GROUPING SETS of (organization columns, month, field) for every filter
 *            field at once, from the whole table — when the dataset is created or changed, every night, or on request.
 *   serve    rows of (organization values, month, value) for the field, kept for the user when guard.tupleAllowed says
 *            the user's scope keeps such rows (the same rules as rowPredicate), and for the filter period by month.
 *
 * A dataset whose master is missing, failed or older than the dataset is served by the live query (as before) while
 * a rebuild is queued: never a list wider than the user's access, never a stale list for a changed dataset.
 * Builds run one at a time, so the warehouse never gets more than one of these scans at once.
 */
import type { Config } from '../config/config.ts'
import { datasetOrgProfile, type OrgDim } from '../dataAccess/datasetOrg.ts'
import { tupleAllowed, type OrgTuple, type RowScope } from '../dataAccess/guard.ts'
import type { MetadataDb } from '../db/metadataDb.ts'
import type { DatasetRecord, DatasetService } from '../datasets/datasetService.ts'
import { isTimeDim } from '../datasets/semantic.ts'
import type { QueryEngine } from '../dw/queryEngine.ts'
import { dialectOf, quoteIdent } from '../dw/sql.ts'
import type { Logger } from '../log/logger.ts'
import { SqlBuilder } from './sqlBuilder.ts'

export interface FilterValueRow extends OrgTuple {
  field: string
  src: string
  /** First days of the months (YYYY-MM-01) with such source rows, sorted; [] when they have no date. */
  months: string[]
  value: string
}
export interface BuildStatus {
  datasetUpdatedAt: string | null
  fields: string[]
  status: 'building' | 'ok' | 'failed'
  errorCode: string | null
  rowCount: number | null
  durationMs: number | null
  builtAt: string
}

/** Where the master is kept: DOD's database in production, memory in tests. */
export interface FilterValueStorage {
  save(datasetId: string, rows: FilterValueRow[], status: Omit<BuildStatus, 'builtAt'>): Promise<void>
  mark(datasetId: string, status: Omit<BuildStatus, 'builtAt'>): Promise<void>
  status(datasetId: string): Promise<BuildStatus | null>
  rows(datasetId: string, field: string): Promise<FilterValueRow[]>
}

/** The filter fields of a dataset: its scope (multi-value) and single-value filter fields, no time dimension. */
export const filterFieldsOf = (d: DatasetRecord) =>
  [...new Set([...(d.semantic.scopeFields ?? []), ...(d.semantic.filterFields ?? [])])].filter((f) => !isTimeDim(f) && d.semantic.dimensions.some((x) => x.id === f))

const ORG_KEYS = ['bu', 'grp', 'reg', 'comp', 'own', 'ray', 'div'] as const
const COLLATE = new Intl.Collator('en')

export class FilterValueStore {
  private readonly storage: FilterValueStorage
  private readonly datasets: DatasetService
  private readonly engine: QueryEngine
  private readonly config: Config
  private readonly log: Logger
  private readonly queue: string[] = []
  private running: Promise<void> | null = null

  constructor(storage: FilterValueStorage, datasets: DatasetService, engine: QueryEngine, config: Config, log: Logger) {
    this.storage = storage
    this.datasets = datasets
    this.engine = engine
    this.config = config
    this.log = log
  }

  /** The values of a field for a scope and period from the master, or null when the master cannot answer it. */
  async values(d: DatasetRecord, field: string, rs: RowScope, period: { from: string; to: string } | null, q: string | null, max: number): Promise<{ values: string[]; truncated: boolean } | null> {
    const st = await this.storage.status(d.id)
    if (!st || st.status !== 'ok' || st.datasetUpdatedAt !== d.updatedAt || !st.fields.includes(field)) {
      if (!st || st.status !== 'building' || stuck(st)) this.enqueue(d.id)
      return null
    }
    const from = period ? `${period.from.slice(0, 7)}-01` : null
    const to = period ? `${period.to.slice(0, 7)}-01` : null
    const needle = q?.toLowerCase() ?? null
    const out = new Set<string>()
    for (const r of await this.storage.rows(d.id, field)) {
      if (out.has(r.value)) continue
      // A month of the rows lies in the period (month precision); rows without a date stay out of a period.
      if (from && !r.months.some((m) => m >= from && m <= to!)) continue
      if (needle && !r.value.toLowerCase().includes(needle)) continue
      if (!tupleAllowed(rs, r.src, r)) continue
      out.add(r.value)
    }
    // The order of the source's ORDER BY (linguistic: "B28a" before "B28C"), so a truncated list holds the same values.
    const values = [...out].sort(COLLATE.compare)
    return { values: values.slice(0, max), truncated: values.length > max }
  }

  status(datasetId: string) {
    return this.storage.status(datasetId)
  }

  /** Queues a rebuild (once per dataset); builds run one at a time. Returns when this dataset's build is done. */
  enqueue(datasetId: string): Promise<void> {
    if (!this.queue.includes(datasetId)) this.queue.push(datasetId)
    if (!this.running) this.running = this.drain().finally(() => (this.running = null))
    return this.running
  }

  /** Every active dataset, one after another (nightly). */
  async rebuildAll() {
    for (const d of await this.datasets.activeRecords()) this.enqueue(d.id)
    await this.running
  }

  /** Datasets without a current master (after a deploy or a restart): queued, one at a time. */
  async catchUp() {
    for (const d of await this.datasets.activeRecords()) {
      const st = await this.storage.status(d.id)
      if (!st || st.status !== 'ok' || st.datasetUpdatedAt !== d.updatedAt) this.enqueue(d.id)
    }
  }

  private async drain() {
    for (let id = this.queue.shift(); id; id = this.queue.shift()) {
      try {
        await this.build(await this.datasets.get(id))
      } catch (e) {
        this.log.warn({ dataset: id, code: (e as { code?: string }).code ?? null }, 'filter values: build failed')
      }
    }
  }

  /** Reads every filter field's values of the dataset from the source and replaces its master. */
  async build(d: DatasetRecord) {
    const fields = filterFieldsOf(d)
    const head = { datasetUpdatedAt: d.updatedAt, fields }
    if (d.status !== 'active' || !fields.length) {
      await this.storage.save(d.id, [], { ...head, status: 'ok', errorCode: null, rowCount: 0, durationMs: 0 })
      return
    }
    await this.storage.mark(d.id, { ...head, status: 'building', errorCode: null, rowCount: null, durationMs: null })
    const t0 = Date.now()
    try {
      const tables = await this.datasets.tables(d.connectionId, d.schema, d.semantic.sources.map((s) => s.table))
      const D = dialectOf(this.datasets.connection(d.connectionId).dbType)
      const b = new SqlBuilder(d.semantic, d.schema, tables, D)
      const profile = datasetOrgProfile(d.semantic)
      const one = (dim: OrgDim | 'ambiguous' | null) => (dim && dim !== 'ambiguous' ? dim.dim : null)
      const orgDims: Record<(typeof ORG_KEYS)[number], string | null> = {
        bu: profile.businessUnit?.dim ?? null, grp: profile.group?.dim ?? null, reg: profile.region?.dim ?? null, comp: profile.company?.dim ?? null,
        own: one(profile.ownership), ray: one(profile.rayon), div: one(profile.division),
      }
      const rows: FilterValueRow[] = []
      for (const s of d.semantic.sources) {
        const fs = fields.map((f) => ({ f, e: b.dimExpr(s, f) })).filter((x): x is { f: string; e: string } => !!x.e)
        if (!fs.length) continue
        const org = ORG_KEYS.map((k) => ({ k, e: orgDims[k] ? b.dimExpr(s, orgDims[k]!) : null }))
        const dc = b.column(s, s.dateColumn).name
        // One scan of the table: the organization values and every field, grouped once per field, with the list of
        // months in which such rows exist.
        const inner = [...org.map((o) => `${o.e ?? 'NULL'} AS o_${o.k}`), `${D.monthStart(quoteIdent(dc))} AS m`, ...fs.map((x, i) => `${x.e} AS v${i}`)]
        const keys = org.map((o) => `o_${o.k}`)
        const sets = fs.map((_, i) => `(${[...keys, `v${i}`].join(', ')})`)
        const sql = `SELECT ${[...keys, ...fs.map((_, i) => `v${i}`), `${D.distinctList('m')} AS ms`, fs.length > 1 ? `GROUPING(${fs.map((_, i) => `v${i}`).join(', ')}) AS gf` : '0 AS gf'].join(', ')} FROM (SELECT ${inner.join(', ')} FROM ${quoteIdent(d.schema)}.${quoteIdent(s.table)}) x GROUP BY GROUPING SETS (${sets.join(', ')})`
        const res = await this.engine.execute({ connectionId: d.connectionId, sql, params: [], kind: 'dataset.filter_values', datasetId: d.id, timeoutMs: BUILD_TIMEOUT_MS })
        for (const r of res.rows) {
          // GROUPING(v0..vn): the bit of the grouped field is 0; the others are 1.
          const g = Number(r.gf)
          const i = fs.length > 1 ? fs.findIndex((_, k) => ((g >> (fs.length - 1 - k)) & 1) === 0) : 0
          const v = r[`v${i}`]
          if (i < 0 || v == null) continue
          const txt = (x: unknown) => (x == null ? null : String(x))
          const months = r.ms == null ? [] : String(r.ms).split(',').filter(Boolean).sort()
          rows.push({ field: fs[i]!.f, src: s.alias, months, value: String(v), bu: txt(r.o_bu), grp: txt(r.o_grp), reg: txt(r.o_reg), comp: txt(r.o_comp), own: txt(r.o_own), ray: txt(r.o_ray), div: txt(r.o_div) })
        }
      }
      await this.storage.save(d.id, rows, { ...head, status: 'ok', errorCode: null, rowCount: rows.length, durationMs: Date.now() - t0 })
      this.log.info({ dataset: d.id, rows: rows.length, durationMs: Date.now() - t0 }, 'filter values: built')
    } catch (e) {
      await this.storage.mark(d.id, { ...head, status: 'failed', errorCode: (e as { code?: string }).code ?? 'FAILED', rowCount: null, durationMs: Date.now() - t0 })
      throw e
    }
  }

  /** Nightly rebuild at NIGHT_HOUR (server time, WIB), and a catch-up shortly after start. */
  schedule(): () => void {
    let lastNight = ''
    const tick = () => {
      const now = new Date()
      const day = now.toISOString().slice(0, 10)
      if (now.getHours() === NIGHT_HOUR && lastNight !== day) {
        lastNight = day
        void this.rebuildAll().catch(() => undefined)
      }
    }
    const start = setTimeout(() => void this.catchUp().catch((e) => this.log.warn({ code: (e as { code?: string }).code ?? null }, 'filter values: catch-up failed')), CATCH_UP_DELAY_MS)
    const every = setInterval(tick, 10 * 60_000)
    start.unref()
    every.unref()
    return () => {
      clearTimeout(start)
      clearInterval(every)
    }
  }

  get limits() {
    return { max: this.config.limits.distinctValuesMax }
  }
}

/** A build reads a whole fact table: up to 10 minutes (one at a time, at night or after a change). */
const BUILD_TIMEOUT_MS = 10 * 60_000
/**
 * A "building" state older than any build can take was left by a process that stopped mid-build (restart, deploy):
 * it is built again instead of waiting for the night.
 */
const stuck = (st: BuildStatus) => st.status === 'building' && Date.now() - Date.parse(st.builtAt) > BUILD_TIMEOUT_MS + 60_000
/** 02:00 server time: after the warehouse's nightly load, before the working day. */
const NIGHT_HOUR = 2
const CATCH_UP_DELAY_MS = 60_000

/* ---------------- storage ---------------- */

export class PgFilterValueStorage implements FilterValueStorage {
  private readonly db: MetadataDb
  constructor(db: MetadataDb) {
    this.db = db
  }

  async save(datasetId: string, rows: FilterValueRow[], st: Omit<BuildStatus, 'builtAt'>) {
    const client = await this.db.pool.connect()
    try {
      await client.query('BEGIN')
      await client.query('DELETE FROM dor_filter_value WHERE dataset_id = $1', [datasetId])
      for (let i = 0; i < rows.length; i += 5000) {
        const part = rows.slice(i, i + 5000)
        const col = <K extends keyof FilterValueRow>(k: K) => part.map((r) => r[k])
        await client.query(
          `INSERT INTO dor_filter_value (dataset_id, field, src, months, bu, grp, reg, comp, own, ray, div, value)
           SELECT $1, field, src, string_to_array(months, ',')::text[], bu, grp, reg, comp, own, ray, div, value
             FROM unnest($2::text[], $3::text[], $4::text[], $5::text[], $6::text[], $7::text[], $8::text[], $9::text[], $10::text[], $11::text[], $12::text[])
                  AS x (field, src, months, bu, grp, reg, comp, own, ray, div, value)`,
          [datasetId, col('field'), col('src'), part.map((r) => r.months.join(',')), col('bu'), col('grp'), col('reg'), col('comp'), col('own'), col('ray'), col('div'), col('value')],
        )
      }
      await upsertStatus(client, datasetId, st)
      await client.query('COMMIT')
    } catch (e) {
      await client.query('ROLLBACK').catch(() => undefined)
      throw e
    } finally {
      client.release()
    }
  }

  async mark(datasetId: string, st: Omit<BuildStatus, 'builtAt'>) {
    await upsertStatus(this.db, datasetId, st)
  }

  async status(datasetId: string): Promise<BuildStatus | null> {
    const r = (await this.db.query<{ dataset_updated_at: Date | null; fields: string[]; status: BuildStatus['status']; error_code: string | null; row_count: number | null; duration_ms: number | null; built_at: Date }>('SELECT * FROM dor_filter_value_build WHERE dataset_id = $1', [datasetId])).rows[0]
    return r ? { datasetUpdatedAt: r.dataset_updated_at?.toISOString() ?? null, fields: r.fields, status: r.status, errorCode: r.error_code, rowCount: r.row_count, durationMs: r.duration_ms, builtAt: r.built_at.toISOString() } : null
  }

  async rows(datasetId: string, field: string): Promise<FilterValueRow[]> {
    const r = await this.db.query<FilterValueRow>(
      `SELECT field, src, months, bu, grp, reg, comp, own, ray, div, value FROM dor_filter_value WHERE dataset_id = $1 AND field = $2`,
      [datasetId, field],
    )
    return r.rows as FilterValueRow[]
  }
}

async function upsertStatus(db: { query: MetadataDb['query'] }, datasetId: string, st: Omit<BuildStatus, 'builtAt'>) {
  await db.query(
    `INSERT INTO dor_filter_value_build (dataset_id, dataset_updated_at, fields, status, error_code, row_count, duration_ms, built_at)
     VALUES ($1, $2, $3, $4, $5, $6, $7, now())
     ON CONFLICT (dataset_id) DO UPDATE SET dataset_updated_at = EXCLUDED.dataset_updated_at, fields = EXCLUDED.fields, status = EXCLUDED.status,
       error_code = EXCLUDED.error_code, row_count = EXCLUDED.row_count, duration_ms = EXCLUDED.duration_ms, built_at = now()`,
    [datasetId, st.datasetUpdatedAt, st.fields, st.status, st.errorCode, st.rowCount, st.durationMs],
  )
}

/** In memory (tests). */
export class MemoryFilterValueStorage implements FilterValueStorage {
  readonly data = new Map<string, { rows: FilterValueRow[]; status: BuildStatus }>()
  async save(id: string, rows: FilterValueRow[], st: Omit<BuildStatus, 'builtAt'>) {
    this.data.set(id, { rows, status: { ...st, builtAt: new Date().toISOString() } })
  }
  async mark(id: string, st: Omit<BuildStatus, 'builtAt'>) {
    this.data.set(id, { rows: this.data.get(id)?.rows ?? [], status: { ...st, builtAt: new Date().toISOString() } })
  }
  async status(id: string) {
    return this.data.get(id)?.status ?? null
  }
  async rows(id: string, field: string) {
    return (this.data.get(id)?.rows ?? []).filter((r) => r.field === field)
  }
}
