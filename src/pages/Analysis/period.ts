import type { Filter } from '@/types/contracts'
import { tr } from '@/i18n'

/** Years a period may use (the API refuses the rest with the same rule). */
export const PERIOD_MIN_YEAR = 1900
export const PERIOD_MAX_YEAR = 2100
export const PERIOD_MIN_DATE = `${PERIOD_MIN_YEAR}-01-01`
export const PERIOD_MAX_DATE = `${PERIOD_MAX_YEAR}-12-31`

const yearOk = (iso: string) => {
  const y = Number(iso.slice(0, 4))
  return /^\d{4}-\d{2}-\d{2}$/.test(iso) && y >= PERIOD_MIN_YEAR && y <= PERIOD_MAX_YEAR
}

export type PeriodProblem = 'period' | 'reportDate'

/**
 * What is wrong with the period of a filter, or null. While there is a problem the filter cannot be applied: the
 * screen never runs a period other than the one the user sees.
 */
export function periodError(filter: Pick<Filter, 'dateFrom' | 'dateTo' | 'reportDate'>): { field: PeriodProblem; message: string } | null {
  const { dateFrom: from, dateTo: to, reportDate } = filter
  if (!from || !to) return { field: 'period', message: tr('Isi tanggal mulai dan tanggal akhir.') }
  if (!yearOk(from) || !yearOk(to)) return { field: 'period', message: tr('Tahun periode harus antara {0} dan {1}.', PERIOD_MIN_YEAR, PERIOD_MAX_YEAR) }
  if (from > to) return { field: 'period', message: tr('Tanggal mulai harus sebelum tanggal akhir.') }
  if (reportDate && (reportDate < from || reportDate > to)) return { field: 'reportDate', message: tr('Tanggal laporan harus di dalam periode.') }
  return null
}
