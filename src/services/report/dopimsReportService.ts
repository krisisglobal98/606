import { requestJson } from '@/services/api/apiClient'
import { tr } from '@/i18n'
import type { DopimsSource } from '@/pages/report/Dopims/dopimsSource'

/** Laporan DOPIMS: reports read live from DOPIMS by dod-gate, through the DOD API (/api/dopims-reports). */
export interface DopimsReportInfo {
  id: string
  name: string
  module: string
  description: string
  maxDays: number
}

export interface DopimsUnit {
  id: string
  code: string
  name: string
  /** Only some afdeling of this BU are in the user's scope. */
  partial: boolean
}

export interface DopimsAfdeling {
  id: string
  divisionId: string
  code: string
  name: string
}

export interface DopimsColumn {
  id: string
  label: string
  type: 'date' | 'text' | 'int' | 'num'
  unit?: string
  decimals?: number
  sum?: boolean
  /** A ratio: num ÷ den × scale over the rows of a subtotal (row fields, also hidden "_" ones). */
  num?: string
  den?: string
  scale?: number
}

export type DopimsRow = Record<string, string | number | null>

export interface DopimsResult {
  report: DopimsReportInfo
  columns: DopimsColumn[]
  rows: DopimsRow[]
  groups: { key: string; label: string; total: DopimsRow; rows: number }[] | null
  total: DopimsRow
  /** Columns of the total and group rows when the report sets them (else the sum columns). */
  summary?: DopimsColumn[] | null
  /** Drilldown hierarchy (column ids, top first), e.g. afdeling → blok → tgl. */
  drill?: string[] | null
  /** Columns of the download (ids, in order, header = id), e.g. the Coretax layout of eBupot; absent: every column. */
  export?: string[] | null
  /** What the groups are per (e.g. "Bahan"); absent: afdeling. */
  groupLabel?: string | null
  notes: string[] | null
  /** The last level's rows can be opened: their rows are read on demand with detail = true and these request fields
   * (dateFrom, dateTo, afdeling) taken from the row; a detail row's label is its `detail` field. */
  detail?: { label: string; params: Record<string, string>; when?: string } | null
  page: { page: number; pageSize: number; totalRows: number }
  period: { from: string; to: string }
  meta: { database: string; durationMs: number; cached: boolean }
  /** Where the data was read (Server DOD or DOPIMS Tim Dev). */
  source?: DopimsSource
}

export interface DopimsRunInput {
  bu: string
  dateFrom: string
  dateTo: string
  afdeling?: string
  page?: number
  pageSize?: number
  /** The rows under one row (reports with `detail`). */
  detail?: boolean
  /** Which rows under a group row. */
  detailKey?: string
  /** Data source; absent = Server DOD. */
  source?: string
}

const q = (source: string) => (source && source !== 'dod' ? `?source=${encodeURIComponent(source)}` : '')

export const dopimsReportService = {
  sources: (signal?: AbortSignal) => requestJson<{ sources: DopimsSource[] }>('/dopims-reports/sources', { signal }),
  list: (source: string, signal?: AbortSignal) => requestJson<{ reports: DopimsReportInfo[] }>(`/dopims-reports${q(source)}`, { signal }),
  units: (source: string, signal?: AbortSignal) => requestJson<{ units: DopimsUnit[] }>(`/dopims-reports/units${q(source)}`, { signal }),
  afdeling: (bu: string, source: string, signal?: AbortSignal) => requestJson<{ afdeling: DopimsAfdeling[] }>(`/dopims-reports/units/${encodeURIComponent(bu)}/afdeling${q(source)}`, { signal }),
  run: (id: string, body: DopimsRunInput, signal?: AbortSignal) =>
    requestJson<DopimsResult>(`/dopims-reports/${encodeURIComponent(id)}/run`, { method: 'POST', body, signal, loadingLabel: tr('Membaca data DOPIMS…') }),
}
