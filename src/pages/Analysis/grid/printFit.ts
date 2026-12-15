/** Paper, scale and file names of a result table (PivotGrid Cetak / PDF and exports). */

/** Printable width of A4 / A3 landscape with 10 mm margins, in CSS px (96 per inch). */
const PRINT_WIDTH_PX = { A4: (277 / 25.4) * 96, A3: (400 / 25.4) * 96 }
/** Below this scale on A4 the table goes on A3 (still every column, never cut off). */
const A4_MIN_ZOOM = 0.6

/**
 * Paper and scale that fit every column of a table `width` px wide on one page width: A4 landscape when the table
 * fits at a readable scale, else A3 landscape; zoom 1 when it already fits.
 */
export function printFit(width: number): { page: 'A4' | 'A3'; zoom: number } {
  const a4 = Math.min(1, PRINT_WIDTH_PX.A4 / Math.max(1, width))
  if (a4 >= A4_MIN_ZOOM) return { page: 'A4', zoom: a4 }
  return { page: 'A3', zoom: Math.min(1, PRINT_WIDTH_PX.A3 / Math.max(1, width)) }
}

/** A file name from a report name: characters Windows refuses become "-", at most 120 characters. */
export function safeFileName(name: string | undefined, fallback = 'dod-analisis-tabel'): string {
  const s = (name ?? '').replace(/[\\/:*?"<>|\p{Cc}]+/gu, '-').replace(/\s+/g, ' ').trim().replace(/[. ]+$/, '').slice(0, 120)
  return /[\p{L}\p{N}]/u.test(s) ? s : fallback
}
