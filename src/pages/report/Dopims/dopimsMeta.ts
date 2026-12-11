/** Pure helpers of Laporan DOPIMS (no React): period, cell text, CSV. Shared by the page and the tests. */
import type { DopimsColumn, DopimsRow } from '@/services/report/dopimsReportService'
import { csvCell } from '@/utils/csv'
import { formatNumber } from '@/utils/format'
import { tr } from '@/i18n'

const pad = (n: number) => String(n).padStart(2, '0')
const ymd = (d: Date) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`

/** Days in a period, both ends included; NaN when a date is not YYYY-MM-DD. */
export function periodDays(from: string, to: string): number {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(from) || !/^\d{4}-\d{2}-\d{2}$/.test(to)) return NaN
  return Math.round((Date.parse(`${to}T00:00:00Z`) - Date.parse(`${from}T00:00:00Z`)) / 86_400_000) + 1
}

/** The default period: month to date (the 1st of this month up to today). */
export function defaultPeriod(now: Date = new Date()): { dateFrom: string; dateTo: string } {
  return { dateFrom: `${now.getFullYear()}-${pad(now.getMonth() + 1)}-01`, dateTo: ymd(now) }
}

/** What is wrong with a request before it is sent, or null. */
export function requestProblem(bu: string, from: string, to: string, maxDays: number): string | null {
  if (!bu) return tr('Pilih satu BU.')
  const days = periodDays(from, to)
  if (Number.isNaN(days)) return tr('Isi tanggal awal dan akhir.')
  if (days < 1) return tr('Tanggal akhir sebelum tanggal awal.')
  if (days > maxDays) return tr('Periode laporan ini paling panjang {0} hari.', maxDays)
  return null
}

export function columnHeader(c: DopimsColumn): string {
  return c.unit ? `${c.label} (${c.unit})` : c.label
}

/** A cell as shown: numbers in the page language, dates as written by DOPIMS, empty as "–". */
export function cellText(c: DopimsColumn, v: DopimsRow[string] | undefined): string {
  if (v === null || v === undefined || v === '') return '–'
  if (typeof v === 'number') return formatNumber(v, c.type === 'int' ? 0 : (c.decimals ?? 2))
  return String(v)
}

/** CSV of the rows (plain numbers with a dot, text quoted and never a spreadsheet formula). With exportIds (a fixed
 * layout such as the Coretax import of eBupot), only those columns, in that order, headed by their id. */
export function toCsv(allColumns: DopimsColumn[], rows: DopimsRow[], exportIds?: string[] | null): string {
  const columns = exportIds?.length
    ? exportIds.map((id) => allColumns.find((c) => c.id === id) ?? { id, label: id, type: 'text' as const })
    : allColumns
  const head = columns.map((c) => csvCell(exportIds?.length ? c.id : columnHeader(c))).join(',')
  const body = rows.map((r) =>
    columns
      .map((c) => {
        const v = r[c.id]
        if (v === null || v === undefined) return ''
        return typeof v === 'number' ? String(v) : csvCell(String(v))
      })
      .join(','),
  )
  return [head, ...body].join('\r\n') + '\r\n'
}

export type PeriodPreset = 'month' | 'lastMonth' | 'last7'

/** Quick periods: this month to date, the whole last month, the last 7 days (today included). */
export function presetPeriod(preset: PeriodPreset, now: Date = new Date()): { dateFrom: string; dateTo: string } {
  if (preset === 'month') return defaultPeriod(now)
  if (preset === 'lastMonth') {
    const first = new Date(now.getFullYear(), now.getMonth() - 1, 1)
    const last = new Date(now.getFullYear(), now.getMonth(), 0)
    return { dateFrom: ymd(first), dateTo: ymd(last) }
  }
  const from = new Date(now.getFullYear(), now.getMonth(), now.getDate() - 6)
  return { dateFrom: ymd(from), dateTo: ymd(now) }
}

/** The preset a period matches, if any (to light up its button). */
export function matchingPreset(from: string, to: string, now: Date = new Date()): PeriodPreset | null {
  for (const p of ['month', 'lastMonth', 'last7'] as const) {
    const x = presetPeriod(p, now)
    if (x.dateFrom === from && x.dateTo === to) return p
  }
  return null
}

/** Colour of a flag text: MERAH (and other alarms) red, empty input / missing data amber. */
export function flagTone(text: string): 'danger' | 'warning' | 'info' {
  const t = text.toUpperCase()
  if (t.startsWith('MERAH') || t.includes('NETTO')) return 'danger'
  if (t.startsWith('BJR BULAN')) return 'info'
  return 'warning'
}

/** Whether a row carries a flag: a non-empty "tanda" or any note on a cell. */
export function isFlagged(row: DopimsRow): boolean {
  if (typeof row.tanda === 'string' && row.tanda !== '') return true
  return Object.keys(row).some((k) => k.endsWith('_note') && row[k] != null && row[k] !== '')
}

/** One row of the drilldown table: a group at some level (with children) or one report row at the last level. */
export interface DrillNode {
  key: string
  label: string
  level: number
  values: DopimsRow
  children: DrillNode[]
  /** The report row itself (last level only): its flags and notes are shown. */
  row: DopimsRow | null
}

const num = (v: DopimsRow[string] | undefined) => (typeof v === 'number' ? v : 0)

/**
 * Totals of a set of rows: sum columns add up; ratio columns (num/den/scale) are recomputed from the sums of their
 * parts, never averaged; other columns stay empty.
 */
export function aggregate(columns: DopimsColumn[], rows: DopimsRow[]): DopimsRow {
  const out: DopimsRow = {}
  const sumOf = (id: string) => rows.reduce((a, r) => a + num(r[id]), 0)
  for (const c of columns) {
    if (c.sum) out[c.id] = sumOf(c.id)
    else if (c.num && c.den) {
      const d = sumOf(c.den)
      out[c.id] = d > 0 ? (sumOf(c.num) / d) * (c.scale ?? 1) : null
    } else out[c.id] = null
  }
  return out
}

/**
 * The drilldown tree: rows grouped level by level along `drill` (a level groups by `<id>_id` when the rows carry
 * it, so two afdeling with one code stay apart). Groups are ordered by label; `exact` replaces the computed totals of
 * the first level when the server sends its own (e.g. HK counted once per person and day).
 */
export function buildDrill(columns: DopimsColumn[], rows: DopimsRow[], drill: string[], exact?: Record<string, DopimsRow>): DrillNode[] {
  const build = (subset: DopimsRow[], level: number, prefix: string): DrillNode[] => {
    const id = drill[level]!
    if (level === drill.length - 1) {
      return subset
        .map((r, i) => ({ key: `${prefix}|${String(r[`${id}_id`] ?? r[id] ?? '')}#${i}`, label: String(r[id] ?? '–'), level, values: r, children: [], row: r }))
        .sort((a, b) => a.label.localeCompare(b.label, undefined, { numeric: true }))
    }
    const groups = new Map<string, DopimsRow[]>()
    for (const r of subset) {
      const k = String(r[`${id}_id`] ?? r[id] ?? '')
      groups.set(k, [...(groups.get(k) ?? []), r])
    }
    return [...groups.entries()]
      .map(([k, rs]) => {
        const key = `${prefix}|${k}`
        const own = level === 0 && exact?.[k]
        return { key, label: String(rs[0]![id] ?? '–'), level, values: own ? { ...aggregate(columns, rs), ...own } : aggregate(columns, rs), children: build(rs, level + 1, key), row: null }
      })
      .sort((a, b) => a.label.localeCompare(b.label, undefined, { numeric: true }))
  }
  return drill.length ? build(rows, 0, '') : []
}

/** The visible rows of a tree with these nodes open, in display order. */
export function visibleNodes(nodes: DrillNode[], open: Set<string>): { node: DrillNode; open: boolean }[] {
  const out: { node: DrillNode; open: boolean }[] = []
  const walk = (list: DrillNode[]) => {
    for (const n of list) {
      const isOpen = open.has(n.key) && n.children.length > 0
      out.push({ node: n, open: isOpen })
      if (isOpen) walk(n.children)
    }
  }
  walk(nodes)
  return out
}
