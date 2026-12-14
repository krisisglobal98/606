/**
 * Source of a Laporan DOPIMS result (owner decision 14 Dec 2026): "Server DOD" or "DOPIMS Tim Dev" (the DOPIMS dev
 * team's server, test data). A result from a non-official source carries its label on screen, in every print and
 * Excel, and in the file name, so it is never taken for official figures. Pure helpers.
 */
import type { XCell, XPage } from '@/utils/xlsx'

export interface DopimsSource {
  id: string
  label: string
  official: boolean
  note: string | null
}

/** The warning line of a result, e.g. "Sumber: DOPIMS Tim Dev – Data uji – bukan angka resmi"; null for Server DOD. */
export function sourceNote(src: DopimsSource | null | undefined): string | null {
  if (!src || src.official) return null
  return `Sumber: ${src.label}${src.note ? ` – ${src.note}` : ''}`
}

/** File name with the source, e.g. panen_SAM-1_….csv → panen_SAM-1_…_DOPIMS-Tim-Dev_DATA-UJI.csv. */
export function sourceFile(name: string, src: DopimsSource | null | undefined): string {
  if (!sourceNote(src)) return name
  const dot = name.lastIndexOf('.')
  const tag = `_${src!.label.replace(/[^A-Za-z0-9]+/g, '-')}_DATA-UJI`
  return dot > 0 ? name.slice(0, dot) + tag + name.slice(dot) : name + tag
}

/** A sheet with the warning as its first row (bold) and in the page footer; unchanged for Server DOD. */
export function sourceSheet<T extends { rows: XCell[][]; headRows: number; page?: XPage }>(sh: T, src: DopimsSource | null | undefined): T {
  const note = sourceNote(src)
  if (!note) return sh
  return { ...sh, rows: [[{ v: note, bold: true }], ...sh.rows], headRows: sh.headRows + 1, page: sh.page ? { ...sh.page, footer: `${note}${sh.page.footer ? `  ${sh.page.footer}` : ''}` } : sh.page }
}

/** A printable HTML document with the warning on top of the page. */
export function sourceHtml(html: string, src: DopimsSource | null | undefined): string {
  const note = sourceNote(src)
  if (!note) return html
  const banner = `<div style="border:2px solid #b42318;color:#b42318;font:bold 13px Arial,sans-serif;padding:4px 8px;margin:0 0 8px">${note.replace(/&/g, '&amp;').replace(/</g, '&lt;')}</div>`
  return /<body[^>]*>/i.test(html) ? html.replace(/<body[^>]*>/i, (m) => m + banner) : banner + html
}

/** A CSV with the warning as its first line. */
export function sourceCsv(csv: string, src: DopimsSource | null | undefined): string {
  const note = sourceNote(src)
  return note ? `"${note.replace(/"/g, '""')}"\r\n${csv}` : csv
}
