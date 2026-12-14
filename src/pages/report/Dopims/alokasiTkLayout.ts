/**
 * "Laporan Alokasi Tenaga Kerja" in the layout of the printed report the users sent as the sample: one page, a row per
 * item (URAIAN, SAT) in numbered sections, one column per date 1–31. Pure (no React): the page shows and prints the
 * HTML and downloads the sheet as .xlsx.
 *
 * The rows come from the report `alokasitk` as the gate returns them: one row per item with its section (bagian),
 * label (uraian), unit (sat), whether it is a section total (total), its decimals (dec) and a value per date d1…d31
 * (null on dates outside the period). Nothing is added up here.
 */
import type { DopimsRow } from '@/services/report/dopimsReportService'
import type { XCell, XPage } from '@/utils/xlsx'
import { monthLabel } from './daftarUpahLayout'

export const AT_TITLE = 'LAPORAN ALOKASI TENAGA KERJA'
export const DAYS = Array.from({ length: 31 }, (_, i) => i + 1)

export type AtLine = { kind: 'section'; label: string } | { kind: 'row' | 'total'; label: string; unit: string; dec: number; values: (number | null)[] }

/** Sections in the order of the rows; a section head before the first row of each. */
export function buildAlokasiTk(rows: DopimsRow[]): AtLine[] {
  const out: AtLine[] = []
  let section = ''
  for (const r of rows) {
    const b = String(r.bagian ?? '')
    if (b !== section) {
      section = b
      out.push({ kind: 'section', label: b })
    }
    out.push({
      kind: r.total ? 'total' : 'row',
      label: String(r.uraian ?? ''),
      unit: String(r.sat ?? ''),
      dec: typeof r.dec === 'number' ? r.dec : 0,
      values: DAYS.map((d) => (typeof r[`d${d}`] === 'number' ? (r[`d${d}`] as number) : null)),
    })
  }
  return out
}

const fmt = (v: number | null, dec: number) => (v == null ? '' : new Intl.NumberFormat('en-US', { minimumFractionDigits: dec, maximumFractionDigits: dec }).format(v))

export interface AtHead {
  company: string
  location: string
  /** "2026-11". */
  month: string
}
/** "2026 - NOVEMBER", as the sample prints the period. */
export const atPeriod = (ym: string) => {
  const [y, m] = monthLabel(ym).split(' ').reverse()
  return `${y} - ${m}`
}

const esc = (s: string) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;')

/** Printable width of A4 landscape in CSS px (297 mm less the 8 mm margins, a little to spare). */
export const AT_PRINT_WIDTH = 1050

/** One HTML document: screen preview and print on one A4 landscape page. */
export function alokasiTkHtml(lines: AtLine[], head: AtHead): string {
  const n = 2 + DAYS.length
  const body = lines
    .map((l) => {
      if (l.kind === 'section') return `<tr class="sec"><td colspan="${n}">${esc(l.label)}</td></tr>`
      const cells = l.values.map((v) => `<td class="n">${fmt(v, l.dec)}</td>`).join('')
      return `<tr class="${l.kind}"><td class="u">${esc(l.label)}</td><td class="s">${esc(l.unit)}</td>${cells}</tr>`
    })
    .join('')
  return `<!DOCTYPE html><html lang="id"><head><meta charset="utf-8"><title>${AT_TITLE} ${esc(atPeriod(head.month))}</title><style>
@page { size: A4 landscape; margin: 8mm; }
body { margin: 8px; font: 11px Arial, Helvetica, sans-serif; color: #000; }
.top { display: grid; grid-template-columns: auto 1fr; gap: 0 6px; margin-bottom: 4px; }
.top b { font-weight: bold; }
h1 { font-size: 13px; text-align: center; margin: 0 0 8px; }
table { border-collapse: collapse; width: 100%; }
th, td { border: 1px solid #999; padding: 1px 3px; white-space: nowrap; }
th { background: #eee; text-align: center; }
td.n { text-align: right; }
td.s { text-align: center; }
td.u { padding-left: 14px; }
tr.sec td { font-weight: bold; background: #f6f6f6; }
tr.total td { font-weight: bold; }
@media print { body { margin: 0; font-size: 7.5pt; } }
</style></head><body>
<h1>${AT_TITLE}</h1>
<div class="top"><b>Company</b><span>: ${esc(head.company)}</span><b>Location</b><span>: ${esc(head.location)}</span><b>Period</b><span>: ${esc(atPeriod(head.month))}</span></div>
<table><thead><tr><th>ATTENDANCE</th><th rowspan="2">SAT</th><th colspan="${DAYS.length}">TANGGAL</th></tr><tr><th>URAIAN</th>${DAYS.map((d) => `<th>${d}</th>`).join('')}</tr></thead>
<tbody>${body}</tbody></table></body></html>`
}

/** The same report as sheet rows for the .xlsx. */
export function alokasiTkSheet(lines: AtLine[], head: AtHead): { rows: XCell[][]; widths: number[]; headRows: number; page: XPage } {
  const n = 2 + DAYS.length
  const rows: XCell[][] = [
    [{ v: AT_TITLE, bold: true, colSpan: n }, ...Array<XCell>(n - 1).fill(null)],
    [{ v: 'Company', bold: true }, { v: `: ${head.company}` }],
    [{ v: 'Location', bold: true }, { v: `: ${head.location}` }],
    [{ v: 'Period', bold: true }, { v: `: ${atPeriod(head.month)}` }],
    [],
    [{ v: 'ATTENDANCE', header: true }, { v: 'SAT', header: true, rowSpan: 2 }, { v: 'TANGGAL', header: true, colSpan: DAYS.length }, ...Array<XCell>(DAYS.length - 1).fill(null)],
    [{ v: 'URAIAN', header: true }, null, ...DAYS.map((d): XCell => ({ v: String(d), header: true }))],
  ]
  const headRows = rows.length
  for (const l of lines) {
    if (l.kind === 'section') rows.push([{ v: l.label, bold: true }])
    else rows.push([{ v: l.label, bold: l.kind === 'total' }, { v: l.unit }, ...l.values.map((v): XCell => ({ v, decimals: l.dec, bold: l.kind === 'total' }))])
  }
  return { rows, widths: [42, 5, ...DAYS.map(() => 7)], headRows, page: { landscape: true, paperSize: 9, fitWidth: true } }
}
