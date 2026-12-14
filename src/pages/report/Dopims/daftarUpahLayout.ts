/**
 * "Report Daftar Upah Karyawan" in the layout of the printed report the users sent as the sample (the legacy Crystal
 * report, not produced by today's DOPIMS): grouped column heads,
 * rows per Status then Afdeling, a "Total Afdeling" row after each afdeling and a "Grand Total" row per status, one
 * running number. Pure (no React): the page shows and prints the HTML, and downloads the sheet as .xlsx.
 *
 * The numbers are the rows of the report `daftarupah` (HR.r_report_daftar_upah) as DOPIMS stored them; the subtotals
 * only add those rows up. The column order was checked against the sample's own sums (Total Premi, Gaji Bruto,
 * Total Potongan, Take Home Pay).
 */
import type { DopimsRow } from '@/services/report/dopimsReportService'
import type { XCell, XPage } from '@/utils/xlsx'

export interface DuColumn {
  id: string
  label: string
  kind: 'text' | 'int' | 'rp' | 'dec2'
}
export interface DuGroup {
  /** Head over the columns; '' = a single column whose label spans both head rows. */
  label: string
  cols: DuColumn[]
}

const t = (id: string, label: string): DuColumn => ({ id, label, kind: 'text' })
const i = (id: string, label: string): DuColumn => ({ id, label, kind: 'int' })
const rp = (id: string, label: string): DuColumn => ({ id, label, kind: 'rp' })

export const DU_GROUPS: DuGroup[] = [
  { label: '', cols: [t('no', 'No.')] },
  { label: '', cols: [t('status', 'Status')] },
  { label: '', cols: [t('nama', 'Nama Karyawan')] },
  { label: '', cols: [t('nik', 'Emp. Code')] },
  { label: '', cols: [t('tgl_masuk', 'Tgl. Masuk')] },
  { label: '', cols: [t('tgl_keluar', 'Tgl. Keluar')] },
  { label: 'Hari Kerja', cols: [i('hk', 'HK'), i('lbr', 'Lbr'), i('s', 'S'), i('h1', 'H1'), i('h2', 'H2'), i('p2', 'P2'), i('c', 'C'), i('p1', 'P1'), i('m', 'M'), i('td', 'TD'), i('hk_potongan', 'HK Potongan')] },
  {
    label: 'Perhitungan Upah',
    cols: [
      rp('gaji_pokok', 'Gaji Pokok'), rp('rapel_gaji', 'Rapel Gaji'), rp('beras_pekerja', 'Beras Pekerja'), rp('tunj_beras', 'Tunj. Beras'), rp('jamsostek', 'Jamsostek'),
      rp('total_premi', 'Total Premi'), rp('premi_panen', 'Premi Panen'), rp('premi_tunas_progresif', 'Premi Tunas Progresif'), rp('premi_kehadiran', 'Premi Kehadiran'),
      rp('premi_lainnya', 'Premi Lainnya'), rp('premi_keamanan', 'Premi Keamanan'), rp('tunj_fungsional', 'Tunj. Fungsional'), rp('pergantian_sisa_cuti', 'Pergantian Sisa Cuti'),
    ],
  },
  { label: 'Lembur', cols: [{ id: 'jam_lembur', label: 'Jam Lembur', kind: 'dec2' }, rp('lembur', 'Lembur')] },
  { label: '', cols: [rp('bpjs', 'BPJS')] },
  { label: '', cols: [rp('gaji_bruto', 'Gaji Bruto')] },
  {
    label: 'Potongan',
    cols: [
      rp('pph21', 'PPh 21'), rp('pot_jamsostek', 'Pot.Jamsostek'), rp('absen', 'Absen'), rp('beras_pekerja_pot', 'Beras Pekerja'), rp('b_tanggungan', 'B.Tanggungan'),
      rp('alat_kerja', 'Alat Kerja'), rp('p_perusahaan', 'P.Perusahaan'), rp('p_material', 'P.Material'), rp('serikat_pekerja', 'Serikat Pekerja'),
      rp('gaji_proporsional', 'Gaji Proporsional'), rp('iuran_wajib_kop', 'Iuran Wajib Kop'), rp('iuran_sukarela_kop', 'Iuran Sukarela Kop.'), rp('koperasi_kandir', 'Koperasi Kandir'),
      rp('koperasi_kebun', 'Koperasi Kebun'), rp('kontanan', 'Kontanan'), rp('gaji_harian', 'Gaji Harian'), rp('potongan_bpjs', 'Potongan BPJS'), rp('bpjs_pensiun', 'BPJS Pensiun'),
      rp('lain_lain', 'Lain-lain'), rp('total_potongan', 'Total Potongan'),
    ],
  },
  { label: '', cols: [rp('take_home_pay', 'Take Home Pay')] },
  { label: 'Absensi Terakhir', cols: [t('tgl_absensi_terakhir', 'Tanggal'), t('status_absensi_terakhir', 'Status')] },
  { label: '', cols: [{ id: 'thp_minus', label: 'THP Minus (Informasi)', kind: 'dec2' }] },
]
export const DU_COLUMNS: DuColumn[] = DU_GROUPS.flatMap((g) => g.cols)
const NUMERIC = DU_COLUMNS.filter((c) => c.kind !== 'text')

export type DuLine =
  | { kind: 'periode'; label: string }
  | { kind: 'row'; values: DopimsRow }
  | { kind: 'total'; label: string; values: DopimsRow }
  | { kind: 'grand'; label: string; values: DopimsRow }

const MONTHS = ['JANUARI', 'FEBRUARI', 'MARET', 'APRIL', 'MEI', 'JUNI', 'JULI', 'AGUSTUS', 'SEPTEMBER', 'OKTOBER', 'NOVEMBER', 'DESEMBER']
/** "2026-11" → "NOVEMBER 2026". */
export const monthLabel = (ym: string) => {
  const [y, m] = ym.split('-')
  return `${MONTHS[Number(m) - 1] ?? m} ${y}`
}
/** The period line of the head: one month, or "first – last". */
export function periodLabel(from: string, to: string): string {
  const a = monthLabel(from.slice(0, 7))
  const b = monthLabel(to.slice(0, 7))
  return a === b ? a : `${a} – ${b}`
}

/** Source order inside an afdeling: the DOPIMS row id (bigint as text). */
const byId = (a: DopimsRow, b: DopimsRow) => {
  const x = String(a.id ?? '')
  const y = String(b.id ?? '')
  return x.length - y.length || (x < y ? -1 : x > y ? 1 : 0)
}
const cmp = (a: string, b: string) => a.localeCompare(b, undefined, { numeric: true })
const sumRows = (rows: DopimsRow[]): DopimsRow => {
  const out: DopimsRow = {}
  for (const c of NUMERIC) out[c.id] = rows.reduce((s, r) => s + (typeof r[c.id] === 'number' ? (r[c.id] as number) : 0), 0)
  return out
}
const groupBy = (rows: DopimsRow[], key: (r: DopimsRow) => string) => {
  const m = new Map<string, DopimsRow[]>()
  for (const r of rows) m.set(key(r), [...(m.get(key(r)) ?? []), r])
  return [...m.entries()].sort((a, b) => cmp(a[0], b[0]))
}

/**
 * The lines of the report: per month (a "Periode" line only when there is more than one), per status, per afdeling
 * (divisi_name: the only afdeling key DOPIMS stores, no short code is made up) the rows, then "Total Afdeling ->
 * <divisi>"; after each status "Grand Total :". Inside an afdeling the rows keep the DOPIMS insertion order (row id).
 */
export function buildDaftarUpah(rows: DopimsRow[]): DuLine[] {
  const out: DuLine[] = []
  const months = groupBy(rows, (r) => String(r.periode ?? ''))
  let no = 0
  for (const [ym, monthRows] of months) {
    if (months.length > 1) out.push({ kind: 'periode', label: `Periode : ${monthLabel(ym)}` })
    for (const [, statusRows] of groupBy(monthRows, (r) => String(r.status ?? ''))) {
      for (const [divisi, afdRows] of groupBy(statusRows, (r) => String(r.divisi ?? ''))) {
        for (const r of [...afdRows].sort(byId)) {
          no += 1
          out.push({ kind: 'row', values: { ...r, no: String(no), tgl_absensi_terakhir: dmy(r.tgl_absensi_terakhir) } })
        }
        out.push({ kind: 'total', label: `Total Afdeling -> ${divisi}`, values: sumRows(afdRows) })
      }
      out.push({ kind: 'grand', label: 'Grand Total :', values: sumRows(statusRows) })
    }
  }
  return out
}

/** "2026-12-01" → "01-12-2026" (as the DOPIMS report prints the last attendance); other text as it is. */
function dmy(v: DopimsRow[string] | undefined): string | null {
  if (typeof v !== 'string' || !v) return null
  const m = /^(\d{4})-(\d{2})-(\d{2})/.exec(v)
  return m ? `${m[3]}-${m[2]}-${m[1]}` : v
}

const nf0 = new Intl.NumberFormat('en-US', { maximumFractionDigits: 0 })
const nf2 = new Intl.NumberFormat('en-US', { minimumFractionDigits: 2, maximumFractionDigits: 2 })
/** A cell as the DOPIMS report prints it: 4,149,256 · 0.00 · dates and codes as they are. */
export function duText(c: DuColumn, v: DopimsRow[string] | undefined): string {
  if (v === null || v === undefined || v === '') return ''
  if (typeof v !== 'number') return String(v)
  return c.kind === 'dec2' ? nf2.format(v) : nf0.format(Math.round(v))
}

export interface DuHead {
  /** BU line, e.g. "SAM-1 · SAM - Kebun ...". */
  unit: string
  /** "NOVEMBER 2026". */
  period: string
  /** Header filters in print order, e.g. [["Afdeling", ""], ["Status", "All"]]. */
  filters: [string, string][]
  printedAt: Date
}

const MON = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec']
const p2 = (n: number) => String(n).padStart(2, '0')
/** "14-Dec-2026" and "8:57.23", as the DOPIMS report prints them. */
export const printDate = (d: Date) => `${p2(d.getDate())}-${MON[d.getMonth()]}-${d.getFullYear()}`
export const printTime = (d: Date) => `${d.getHours()}:${p2(d.getMinutes())}.${p2(d.getSeconds())}`

const esc = (s: string) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;')
export const DU_TITLE = 'REPORT DAFTAR UPAH KARYAWAN'

/** Printable width of A3 landscape in CSS px (420 mm less the 6 mm side margins, a little to spare). */
export const DU_PRINT_WIDTH = 1530
/** Print scale that fits a table of this screen width on one A3 page wide (never enlarged). */
export const duPrintZoom = (tableWidth: number, pageWidth = DU_PRINT_WIDTH) => (tableWidth > pageWidth ? Math.floor((pageWidth / tableWidth) * 1000) / 1000 : 1)

/** The whole report as one HTML document (screen preview and print: A3 landscape, heads repeated on every page). The
 * page that prints it sets the scale (duPrintZoom of the table's width): the sheet is much wider than the paper. */
export function daftarUpahHtml(lines: DuLine[], head: DuHead): string {
  const n = DU_COLUMNS.length
  const left = [`<div>${esc(head.unit)}</div>`, ...head.filters.map(([k, v]) => `<div>${esc(k)} : ${esc(v)}</div>`)].join('')
  const right = `<div>Print Date : ${printDate(head.printedAt)}</div><div>Print Time : ${printTime(head.printedAt)}</div>`
  const groupRow = DU_GROUPS.map((g) => (g.label ? `<th colspan="${g.cols.length}">${esc(g.label)}</th>` : `<th rowspan="2">${esc(g.cols[0]!.label)}</th>`)).join('')
  const labelRow = DU_GROUPS.filter((g) => g.label).flatMap((g) => g.cols.map((c) => `<th>${esc(c.label)}</th>`)).join('')
  const td = (c: DuColumn, v: DopimsRow[string] | undefined) => `<td${c.kind === 'text' ? '' : ' class="n"'}>${esc(duText(c, v))}</td>`
  const body = lines
    .map((l) => {
      if (l.kind === 'periode') return `<tr class="band"><td colspan="${n}">${esc(l.label)}</td></tr>`
      if (l.kind === 'row') return `<tr>${DU_COLUMNS.map((c) => td(c, l.values[c.id])).join('')}</tr>`
      // Total rows: the label over the text columns before Hari Kerja, then the sums.
      const lead = DU_GROUPS.findIndex((g) => g.label === 'Hari Kerja')
      const cells = DU_COLUMNS.slice(lead).map((c) => (c.kind === 'text' ? '<td></td>' : td(c, l.values[c.id]))).join('')
      return `<tr class="${l.kind}"><td colspan="${lead}" class="lbl">${esc(l.label)}</td>${cells}</tr>`
    })
    .join('')
  return `<!DOCTYPE html><html lang="id"><head><meta charset="utf-8"><title>${DU_TITLE} ${esc(head.period)}</title><style>
@page { size: A3 landscape; margin: 8mm 6mm 10mm; @bottom-right { content: "Page " counter(page) " of " counter(pages); font: 7pt Arial, sans-serif; } }
body { margin: 8px; font: 11px Arial, Helvetica, sans-serif; color: #000; }
table { border-collapse: collapse; }
th, td { border: 1px solid #999; padding: 1px 3px; white-space: nowrap; }
th { background: #eee; font-weight: bold; text-align: center; vertical-align: middle; white-space: normal; }
td.n { text-align: right; }
thead { display: table-header-group; }
tr { break-inside: avoid; }
tr.total td, tr.grand td { font-weight: bold; background: #f6f6f6; }
tr.grand td { background: #e9e9e9; border-top: 2px solid #000; }
tr.band td { font-weight: bold; background: #fff; border-left: 0; border-right: 0; padding-top: 6px; }
td.lbl { text-align: right; }
.top th { background: #fff; border: 0; font-weight: normal; text-align: left; padding: 0 0 6px; }
.hd { display: grid; grid-template-columns: 1fr auto 1fr; align-items: start; position: sticky; left: 8px; width: calc(100vw - 32px); }
.hd .c { text-align: center; } .hd .c b { font-size: 13px; } .hd .r { justify-self: end; }
@media print { body { margin: 0; } .hd { position: static; width: auto; } }
</style></head><body><table><thead>
<tr class="top"><th colspan="${n}"><div class="hd"><div>${left}</div><div class="c"><b>${DU_TITLE}</b><div>Periode : ${esc(head.period)}</div></div><div class="r">${right}</div></div></th></tr>
<tr>${groupRow}</tr><tr>${labelRow}</tr></thead><tbody>${body}</tbody></table></body></html>`
}

/** The same report as sheet rows for the .xlsx: title block, the two head rows (merged as printed), lines. */
export function daftarUpahSheet(lines: DuLine[], head: DuHead): { rows: XCell[][]; widths: number[]; headRows: number; page: XPage } {
  const n = DU_COLUMNS.length
  const full = (v: string, bold = false): XCell[] => [{ v, bold, colSpan: n }, ...Array<XCell>(n - 1).fill(null)]
  const rows: XCell[][] = [
    full(DU_TITLE, true),
    full(`Periode : ${head.period}`),
    full(head.unit),
    ...head.filters.map(([k, v]) => full(`${k} : ${v}`)),
    full(`Print Date : ${printDate(head.printedAt)}   Print Time : ${printTime(head.printedAt)}`),
    [],
  ]
  const g1: XCell[] = []
  const g2: XCell[] = []
  for (const g of DU_GROUPS) {
    if (!g.label) {
      g1.push({ v: g.cols[0]!.label, header: true, rowSpan: 2 })
      g2.push(null)
      continue
    }
    g.cols.forEach((c, k) => {
      g1.push(k === 0 ? { v: g.label, header: true, colSpan: g.cols.length } : null)
      g2.push({ v: c.label, header: true })
    })
  }
  rows.push(g1, g2)
  const headRows = rows.length
  const lead = DU_GROUPS.findIndex((g) => g.label === 'Hari Kerja')
  const cellOf = (c: DuColumn, v: DopimsRow[string] | undefined, bold = false): XCell => {
    if (c.kind === 'text') return { v: v == null ? null : String(v), bold }
    return { v: typeof v === 'number' ? v : null, bold, decimals: c.kind === 'dec2' ? 2 : 0 }
  }
  for (const l of lines) {
    if (l.kind === 'periode') rows.push(full(l.label, true))
    else if (l.kind === 'row') rows.push(DU_COLUMNS.map((c) => cellOf(c, l.values[c.id])))
    else rows.push([{ v: l.label, bold: true, colSpan: lead }, ...Array<XCell>(lead - 1).fill(null), ...DU_COLUMNS.slice(lead).map((c) => (c.kind === 'text' ? null : cellOf(c, l.values[c.id], true)))])
  }
  const widths = DU_COLUMNS.map((c) => (c.id === 'nama' ? 30 : c.id === 'no' || c.kind === 'int' ? 6 : c.id === 'nik' ? 16 : c.kind === 'text' ? 11 : 13))
  return { rows, widths, headRows, page: { landscape: true, paperSize: 8, fitWidth: true, footer: '&RPage &P of &N' } }
}
