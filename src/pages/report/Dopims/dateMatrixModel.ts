/**
 * Matriks tanggal: the rows of a DOPIMS report laid out as one line per chosen field (e.g. Karyawan, Blok, Kendaraan)
 * and one column per date of the period, like the users' monthly 1–31 sheets. Nothing is computed beyond what the
 * report already shows: a number cell adds up the report's rows of that line and date (only columns the report itself
 * adds up), a text cell lists the distinct values (e.g. attendance codes). Pure: the page renders it and the .xlsx.
 */
import type { DopimsColumn, DopimsRow } from '@/services/report/dopimsReportService'
import type { XCell } from '@/utils/xlsx'

/** The longest period shown as a matrix (one column per day). */
export const MATRIX_MAX_DAYS = 31

export interface MatrixOptions {
  /** The date column (YYYY-MM-DD values). */
  date: DopimsColumn
  /** Fields a line can be: text columns other than the date. */
  lines: DopimsColumn[]
  /** What a cell shows: number columns the report adds up, and text columns. */
  measures: DopimsColumn[]
}

/** Which columns can make a matrix; null when the report has no date column or nothing to show per date. */
export function matrixOptions(columns: DopimsColumn[]): MatrixOptions | null {
  const date = columns.find((c) => c.type === 'date')
  if (!date) return null
  const lines = columns.filter((c) => c.type === 'text')
  // Ratios (num/den) and per-row figures that are not added up (rates, areas of a block) have no meaning summed.
  const measures = [...columns.filter((c) => (c.type === 'int' || c.type === 'num') && c.sum && !c.num), ...lines]
  return lines.length && measures.length ? { date, lines, measures } : null
}

/** The dates of the period, first to last (inclusive), or null when longer than MATRIX_MAX_DAYS. */
export function periodDates(from: string, to: string): string[] | null {
  const out: string[] = []
  const d = new Date(`${from}T00:00:00Z`)
  const end = new Date(`${to}T00:00:00Z`)
  while (d <= end) {
    out.push(d.toISOString().slice(0, 10))
    if (out.length > MATRIX_MAX_DAYS) return null
    d.setUTCDate(d.getUTCDate() + 1)
  }
  return out
}

export interface MatrixLine {
  label: string
  cells: (number | string | null)[]
  /** Number measure: the line's total; text: null. */
  total: number | null
}
export interface Matrix {
  dates: string[]
  lines: MatrixLine[]
  /** Number measure: total per date and overall; text: null. */
  totals: (number | null)[] | null
  total: number | null
}

const add = (a: number | null, b: number) => (a ?? 0) + b

/** The matrix of rows by line field × date for one measure. Lines in label order; rows outside the dates ignored. */
export function buildMatrix(rows: DopimsRow[], dateId: string, line: DopimsColumn, measure: DopimsColumn, dates: string[]): Matrix {
  const at = new Map(dates.map((d, i) => [d, i]))
  const numeric = measure.type !== 'text'
  const byLine = new Map<string, { cells: (number | null)[]; texts: Set<string>[] }>()
  for (const r of rows) {
    const i = at.get(String(r[dateId] ?? '').slice(0, 10))
    if (i === undefined) continue
    const key = r[line.id] == null || r[line.id] === '' ? '–' : String(r[line.id])
    let l = byLine.get(key)
    if (!l) {
      l = { cells: dates.map(() => null), texts: dates.map(() => new Set<string>()) }
      byLine.set(key, l)
    }
    const v = r[measure.id]
    if (numeric) {
      if (typeof v === 'number') l.cells[i] = add(l.cells[i] ?? null, v)
    } else if (v != null && v !== '') l.texts[i]!.add(String(v))
  }
  const labels = [...byLine.keys()].sort((a, b) => a.localeCompare(b, undefined, { numeric: true }))
  const out: MatrixLine[] = labels.map((label) => {
    const l = byLine.get(label)!
    if (!numeric) return { label, cells: l.texts.map((s) => (s.size ? [...s].sort().join(', ') : null)), total: null }
    return { label, cells: l.cells, total: l.cells.reduce<number | null>((t, c) => (c == null ? t : add(t, c)), null) }
  })
  if (!numeric) return { dates, lines: out, totals: null, total: null }
  const totals = dates.map((_, i) => out.reduce<number | null>((t, l) => (typeof l.cells[i] === 'number' ? add(t, l.cells[i] as number) : t), null))
  return { dates, lines: out, totals, total: totals.reduce<number | null>((t, c) => (c == null ? t : add(t, c)), null) }
}

/** Column head of a date: the day of the month (with the month when the period spans two). */
export function dayHead(date: string, dates: string[]): string {
  const twoMonths = dates.length > 0 && dates[0]!.slice(0, 7) !== dates[dates.length - 1]!.slice(0, 7)
  const day = String(Number(date.slice(8, 10)))
  return twoMonths ? `${day}/${Number(date.slice(5, 7))}` : day
}

/** The matrix as sheet rows for the .xlsx: title, head (line field, dates, total), lines, total line. */
export function matrixSheet(m: Matrix, title: string, line: DopimsColumn, measure: DopimsColumn): { rows: XCell[][]; widths: number[]; headRows: number } {
  const numeric = measure.type !== 'text'
  const dec = measure.type === 'int' ? 0 : (measure.decimals ?? 2)
  const n = 1 + m.dates.length + (numeric ? 1 : 0)
  const rows: XCell[][] = [
    [{ v: title, bold: true, colSpan: n }, ...Array<XCell>(n - 1).fill(null)],
    [{ v: `${measure.label}${measure.unit ? ` (${measure.unit})` : ''} per ${line.label.toLowerCase()} per tanggal`, colSpan: n }, ...Array<XCell>(n - 1).fill(null)],
    [],
    [{ v: line.label, header: true }, ...m.dates.map((d): XCell => ({ v: dayHead(d, m.dates), header: true })), ...(numeric ? [{ v: 'Total', header: true }] : [])],
  ]
  const headRows = rows.length
  const cell = (v: number | string | null, bold = false): XCell => (typeof v === 'number' ? { v, decimals: dec, bold } : { v, bold })
  for (const l of m.lines) rows.push([{ v: l.label }, ...l.cells.map((c) => cell(c)), ...(numeric ? [cell(l.total, true)] : [])])
  if (numeric && m.totals) rows.push([{ v: 'Total', bold: true }, ...m.totals.map((c) => cell(c, true)), cell(m.total, true)])
  return { rows, widths: [32, ...m.dates.map(() => (numeric ? 9 : 7)), ...(numeric ? [11] : [])], headRows }
}
