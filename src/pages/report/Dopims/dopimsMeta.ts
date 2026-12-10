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

/** CSV of the rows (plain numbers with a dot, text quoted and never a spreadsheet formula). */
export function toCsv(columns: DopimsColumn[], rows: DopimsRow[]): string {
  const head = columns.map((c) => csvCell(columnHeader(c))).join(',')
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
