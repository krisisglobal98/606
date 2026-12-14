import { useEffect, useMemo, useRef, useState, type FormEvent, type ReactNode } from 'react'
import { ChevronDown, ChevronRight, Download, FileBarChart, FileText, Folder, Info, Maximize2, Minimize2, PanelLeftClose, PanelLeftOpen, Play, Printer, SlidersHorizontal } from 'lucide-react'
import { Button } from '@/components/common/Button'
import { Card } from '@/components/common/Card'
import { EdgeTab } from '@/components/common/EdgeTab'
import { Metric } from '@/components/common/Metric'
import { Segmented } from '@/components/common/Segmented'
import { EmptyState, ErrorState, LoadingState } from '@/components/common/StateView'
import { SearchInput } from '@/components/forms/SearchInput'
import { SearchableSelect } from '@/components/forms/SearchableSelect'
import { SelectField } from '@/components/forms/SelectField'
import { TextField } from '@/components/forms/TextField'
import { DataTable, type Column } from '@/components/tables/DataTable'
import { useResource } from '@/hooks/useResource'
import { ApiError } from '@/services/api/apiClient'
import { dopimsReportService, type DopimsColumn, type DopimsReportInfo, type DopimsResult, type DopimsRow, type DopimsRunInput } from '@/services/report/dopimsReportService'
import { formatDate, formatNumber } from '@/utils/format'
import { cellText, columnHeader, defaultPeriod, flagTone, isFlagged, matchingPreset, presetPeriod, requestProblem, toCsv, type PeriodPreset } from './dopimsMeta'
import { DrillTable } from './DrillTable'
import { DateMatrix } from './DateMatrix'
import { matrixOptions, periodDates } from './dateMatrixModel'
import { buildDaftarUpah, daftarUpahHtml, daftarUpahSheet, duPrintZoom, periodLabel, DU_PRINT_WIDTH, DU_TITLE, type DuHead } from './daftarUpahLayout'
import { alokasiTkHtml, alokasiTkSheet, atPeriod, buildAlokasiTk, AT_PRINT_WIDTH, AT_TITLE } from './alokasiTkLayout'
import { sheetXml, workbook } from '@/utils/xlsx'
import { sourceCsv, sourceFile, sourceHtml, sourceNote, sourceSheet } from './dopimsSource'
import s from './DopimsReportsPage.module.css'
// The frame (report list, head, edge tabs, focus) is the one of Laporan Operasional: same classes, not a variant.
import o from '../Operational/Operational.module.css'
import { tr } from '@/i18n'

const PAGE = 10000
const isNum = (c: DopimsColumn) => c.type === 'int' || c.type === 'num'

/** A value remembered in this browser (a convenience only: without storage it lasts for this page). */
function useStored(key: string, initial: string): [string, (v: string) => void] {
  const [v, setV] = useState(() => {
    try {
      return localStorage.getItem(key) ?? initial
    } catch {
      return initial
    }
  })
  return [
    v,
    (next) => {
      setV(next)
      try {
        localStorage.setItem(key, next)
      } catch {
        /* storage unavailable */
      }
    },
  ]
}

const sameInput = (a: DopimsRunInput | undefined, b: DopimsRunInput) =>
  !!a && a.bu === b.bu && a.dateFrom === b.dateFrom && a.dateTo === b.dateTo && (a.afdeling ?? '') === (b.afdeling ?? '') && (a.source ?? 'dod') === (b.source ?? 'dod')

const clock = (t: number) => new Date(t).toLocaleTimeString('id-ID', { hour: '2-digit', minute: '2-digit', second: '2-digit' })

/**
 * Laporan DOPIMS: one report, one BU, one period at a time, read live from DOPIMS (dod-gate). Same frame as Laporan
 * Operasional: the report list on the left (grouped by DOPIMS module, collapsible to a tab), the chosen report's head
 * with its BU and period, then the result. The chosen report, BU and collapsed panels are remembered in this browser.
 */
export default function DopimsReportsPage() {
  // Data source (owner decision 14 Dec 2026): Server DOD, or DOPIMS Tim Dev (the dev team's server, test data) when
  // this server offers it. Everything below (reports, BUs, results) is read from the chosen source only.
  const sources = useResource((signal) => dopimsReportService.sources(signal), 'dopims-sources')
  const [savedSource, setSavedSource] = useStored('dod.dopims.source', 'dod')
  const sourceList = useMemo(() => sources.data?.sources ?? [], [sources.data])
  const source = sourceList.some((x) => x.id === savedSource) ? savedSource : 'dod'
  const sourceInfo = sourceList.find((x) => x.id === source)
  const reports = useResource((signal) => dopimsReportService.list(source, signal), `dopims-reports-${source}`)
  const units = useResource((signal) => dopimsReportService.units(source, signal), `dopims-units-${source}`)
  const [reportId, setReportId] = useStored('dod.dopims.report', '')
  const [savedBu, setSavedBu] = useStored('dod.dopims.bu', '')
  const [sideHidden, setSideHidden] = useStored('dod.dopims.side', '0')
  const [headHidden, setHeadHidden] = useStored('dod.dopims.head', '0')
  const [afdeling, setAfdeling] = useState('')
  const [period, setPeriod] = useState(defaultPeriod)
  const [run, setRun] = useState<RunState>({ status: 'idle' })
  const [q, setQ] = useState('')
  // Module folders start closed so the list stays short; a search opens every folder with a match.
  const [opened, setOpened] = useState<Record<string, boolean>>({})
  const [focus, setFocus] = useState(false)
  // Esc leaves Fokus Tabel (as in Analisis and Laporan Operasional).
  useEffect(() => {
    if (!focus) return
    const onKey = (e: KeyboardEvent) => e.key === 'Escape' && setFocus(false)
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [focus])

  const unitList = useMemo(() => units.data?.units ?? [], [units.data])
  // A remembered BU counts only while it is still in the user's scope.
  const bu = unitList.some((u) => u.id === savedBu) ? savedBu : ''
  const afdelingList = useResource((signal) => (bu ? dopimsReportService.afdeling(bu, source, signal) : Promise.resolve({ afdeling: [] })), `dopims-afd-${source}-${bu}`)

  const list = useMemo(() => reports.data?.reports ?? [], [reports.data])
  const report = list.find((r) => r.id === reportId) ?? list[0]
  const modules = useMemo(() => {
    const needle = q.trim().toLowerCase()
    const m = new Map<string, DopimsReportInfo[]>()
    for (const r of list) {
      if (needle && !`${r.name} ${r.description} ${r.module}`.toLowerCase().includes(needle)) continue
      m.set(r.module, [...(m.get(r.module) ?? []), r])
    }
    return [...m.entries()]
  }, [list, q])
  const unitOptions = useMemo(() => unitList.map((u) => ({ value: u.id, label: `${u.code} · ${u.name}${u.partial ? ` (${tr('sebagian afdeling')})` : ''}` })), [unitList])
  const problem = report ? requestProblem(bu, period.dateFrom, period.dateTo, report.maxDays) : null
  const preset = matchingPreset(period.dateFrom, period.dateTo)
  const input: DopimsRunInput = { bu, dateFrom: period.dateFrom, dateTo: period.dateTo, pageSize: PAGE, ...(afdeling ? { afdeling } : {}), ...(source !== 'dod' ? { source } : {}) }
  // The result on screen no longer matches the filter: said next to the button, not hidden.
  const stale = run.status === 'done' && !sameInput(run.input, input)

  const show = async (e?: FormEvent) => {
    e?.preventDefault()
    if (!report || problem) return
    setRun({ status: 'loading', input })
    try {
      setRun({ status: 'done', result: await dopimsReportService.run(report.id, input), input, at: Date.now() })
    } catch (err) {
      setRun({ status: 'error', error: err instanceof ApiError || err instanceof Error ? err.message : tr('Terjadi kesalahan.'), input })
    }
  }
  const choose = (id: string) => {
    setReportId(id)
    setRun({ status: 'idle' })
  }

  const unitOf = (id: string | undefined) => unitList.find((u) => u.id === id)
  const download = () => {
    const r = run.result
    if (!r) return
    const blob = new Blob(['﻿' + sourceCsv(toCsv(r.columns, r.rows, r.export), r.source)], { type: 'text/csv;charset=utf-8' })
    const a = document.createElement('a')
    a.href = URL.createObjectURL(blob)
    a.download = sourceFile(`${r.report.id}_${unitOf(run.input?.bu)?.code ?? run.input?.bu}_${r.period.from}_${r.period.to}.csv`, r.source)
    a.click()
    URL.revokeObjectURL(a.href)
  }

  const shell = (body: ReactNode) => (
    <div className={s.page}>
      <div className={s.title}>
        <h1 className="t-page">{tr('Laporan DOPIMS')}</h1>
      </div>
      {body}
    </div>
  )
  if (reports.status === 'loading' || units.status === 'loading') return shell(<LoadingState label={tr('Memuat Laporan DOPIMS…')} height={240} />)
  if (reports.status === 'error') return shell(<Card><ErrorState message={reports.error ?? ''} onRetry={reports.reload} /></Card>)
  if (units.status === 'error') return shell(<Card><ErrorState title={tr('BU tidak dapat dimuat')} message={units.error ?? ''} onRetry={units.reload} /></Card>)
  if (!report) return shell(<Card><EmptyState title={tr('Belum ada laporan DOPIMS')} /></Card>)
  if (!unitOptions.length) return shell(<Card><EmptyState title={tr('Tidak ada BU dalam cakupan Anda')} message={tr('Cakupan akses data Anda tidak mencakup BU yang datanya ada di DOPIMS. Hubungi pengelola akses data.')} /></Card>)

  const side = sideHidden === '1'
  const head = headHidden === '1'
  const unit = unitOf(run.input?.bu)
  const runAfd = (afdelingList.data?.afdeling ?? []).find((a) => a.id === run.input?.afdeling)
  const isOpen = (m: string) => !!q.trim() || !!opened[m]
  // Filter tab: opens the report head (BU and period) and puts the cursor in the BU field.
  const openFilter = () => {
    setFocus(false)
    setHeadHidden('0')
    requestAnimationFrame(() => {
      const el = document.getElementById('dopims-head')
      el?.scrollIntoView({ block: 'nearest', behavior: 'smooth' })
      el?.querySelector<HTMLElement>('button, input, select')?.focus()
    })
  }
  const filterText = bu ? `${unitOf(bu)?.code ?? ''} · ${formatDate(period.dateFrom)} – ${formatDate(period.dateTo)}` : tr('BU belum dipilih')

  return shell(
    <div className={[o.wrap, side && o.wrapNoSide, focus && o.wrapFocus].filter(Boolean).join(' ')}>
      <div className={o.rails} hidden={focus}>
        {side && <EdgeTab icon={<PanelLeftOpen size={16} aria-hidden />} label={tr('Daftar Laporan')} controls="dopims-list" onClick={() => setSideHidden('0')} />}
        {head && <EdgeTab icon={<PanelLeftOpen size={16} aria-hidden />} label={tr('Info Laporan')} controls="dopims-head" onClick={() => setHeadHidden('0')} />}
        <EdgeTab icon={<SlidersHorizontal size={16} aria-hidden />} label={tr('Filter')} title={filterText} on={stale} onClick={openFilter} />
      </div>

      {!side && (
        <Card className={o.tree} id="dopims-list" aria-label={tr('Daftar laporan')} hidden={focus}>
          <div className={o.treeHead}>
            <h2 className={o.treeTitle}>{tr('Daftar Laporan')} <small>{list.length}</small></h2>
            <button type="button" className="icon-btn" onClick={() => setSideHidden('1')} aria-label={tr('Ciutkan {0}', tr('Daftar Laporan'))} title={tr('Ciutkan {0}', tr('Daftar Laporan'))}>
              <PanelLeftClose size={16} />
            </button>
          </div>
          <SearchInput value={q} onChange={setQ} placeholder={tr('Cari laporan…')} label={tr('Cari laporan')} />
          <nav className={o.treeBody} aria-label={tr('Laporan')}>
            {!modules.length && <p className="t-meta">{tr('Tidak ada laporan yang cocok.')}</p>}
            <ul>
              {modules.map(([module, items]) => (
                <li key={module}>
                  <button type="button" className={o.node} onClick={() => setOpened((c) => ({ ...c, [module]: !isOpen(module) }))} aria-expanded={isOpen(module)}>
                    {isOpen(module) ? <ChevronDown size={14} aria-hidden /> : <ChevronRight size={14} aria-hidden />}
                    <Folder size={14} aria-hidden />
                    <span>{module}</span>
                    <small>{items.length}</small>
                  </button>
                  {isOpen(module) && (
                    <ul className={o.subs}>
                      {items.map((r) => (
                        <li key={r.id} className={o.reportRow}>
                          <button type="button" className={`${o.report}${r.id === report.id ? ` ${o.reportOn}` : ''}`} aria-current={r.id === report.id ? 'page' : undefined} onClick={() => choose(r.id)} title={r.description}>
                            <FileText size={14} aria-hidden />
                            <span>{r.name}</span>
                          </button>
                        </li>
                      ))}
                    </ul>
                  )}
                </li>
              ))}
            </ul>
          </nav>
        </Card>
      )}

      <div className={o.main}>
        {!head && (
          <Card id="dopims-head" hidden={focus}>
            <div className={o.head}>
              <div className={o.headMain}>
                <h2 className={o.headTitle}>{report.name}</h2>
                <p className="t-meta">{report.module} · {tr('Periode paling panjang {0} hari', report.maxDays)}</p>
                <p className="t-meta">{report.description}</p>
              </div>
              <div className={o.headActions}>
                <button type="button" className="icon-btn" onClick={() => setHeadHidden('1')} aria-label={tr('Ciutkan {0}', tr('Info Laporan'))} title={tr('Ciutkan {0}', tr('Info Laporan'))}>
                  <PanelLeftClose size={16} />
                </button>
              </div>
            </div>
            <form className={s.filters} onSubmit={show}>
              {sourceList.length > 1 && (
                <SelectField
                  label={tr('Sumber data')}
                  value={source}
                  options={sourceList.map((x) => ({ value: x.id, label: x.official ? x.label : `${x.label} (${tr('data uji')})` }))}
                  onChange={(v) => { setSavedSource(v); setAfdeling(''); setRun({ status: 'idle' }) }}
                />
              )}
              <SearchableSelect label={tr('BU')} value={bu} options={unitOptions} onChange={(v) => { setSavedBu(v); setAfdeling('') }} placeholder={tr('Pilih BU')} searchPlaceholder={tr('Cari kode atau nama BU')} />
              <SelectField
                label={tr('Afdeling')}
                value={afdeling}
                disabled={!bu || afdelingList.status !== 'success'}
                options={[{ value: '', label: tr('Semua afdeling') }, ...(afdelingList.data?.afdeling ?? []).map((a) => ({ value: a.id, label: a.name ? `${a.code} · ${a.name}` : a.code }))]}
                onChange={setAfdeling}
              />
              <TextField label={tr('Dari tanggal')} type="date" value={period.dateFrom} onChange={(e) => setPeriod((p) => ({ ...p, dateFrom: e.target.value }))} />
              <TextField label={tr('Sampai tanggal')} type="date" value={period.dateTo} onChange={(e) => setPeriod((p) => ({ ...p, dateTo: e.target.value }))} />
              <Button type="submit" variant="primary" icon={<Play size={14} />} disabled={!!problem || run.status === 'loading'} loading={run.status === 'loading'}>
                {tr('Tampilkan')}
              </Button>
            </form>
            {sourceNote(sourceInfo) && (
              <div className="callout callout--warning" role="note">
                <Info size={16} aria-hidden />
                <p>{tr('Sumber {0}: data uji milik tim dev DOPIMS, hanya BU SAM, bisa berubah atau di-reset sewaktu-waktu. Bukan angka resmi.', sourceInfo!.label)}</p>
              </div>
            )}
            <div className={s.filterFoot}>
              <Segmented<PeriodPreset | ''>
                size="sm"
                label={tr('Periode cepat')}
                value={preset ?? ''}
                options={[
                  { value: 'month', label: tr('Bulan ini') },
                  { value: 'lastMonth', label: tr('Bulan lalu') },
                  { value: 'last7', label: tr('7 hari terakhir') },
                ]}
                onChange={(v) => v && setPeriod(presetPeriod(v))}
              />
              {((problem && bu) || stale) && <span className={`${s.hint} ${s.hintBad}`}>{problem && bu ? problem : tr('BU atau periode berubah: tekan Tampilkan untuk membaca ulang')}</span>}
            </div>
          </Card>
        )}

        <ResultCard run={run} onDownload={download} named={head || focus} focus={focus} onToggleFocus={() => setFocus((f) => !f)} unitLabel={unit ? `${unit.code} · ${unit.name}` : ''} afdelingLabel={run.input?.afdeling ? (runAfd?.name || runAfd?.code || run.input.afdeling) : ''} />
      </div>
    </div>
  )
}

interface RunState {
  status: 'idle' | 'loading' | 'done' | 'error'
  result?: DopimsResult
  error?: string
  input?: DopimsRunInput
  /** When the result arrived (browser clock). */
  at?: number
}

/** A cell of the detail table: flags as coloured badges, noted values with their note as a tooltip. */
function cell(c: DopimsColumn, row: DopimsRow) {
  const v = row[c.id]
  const note = row[`${c.id}_note`]
  if (c.id === 'tanda') {
    if (typeof v !== 'string' || v === '') return <span className="t-meta">–</span>
    return <span className={`badge badge--${flagTone(v)} ${s.flagCell}`} title={note ? String(note) : undefined}>{v}</span>
  }
  if (note) return <span className={`badge badge--${flagTone(String(note))}`} title={String(note)}>{cellText(c, v)}</span>
  return cellText(c, v)
}

/** named: the report head is collapsed, so the result carries the report's name. */
function ResultCard({ run, onDownload, unitLabel, afdelingLabel, named, focus, onToggleFocus }: { run: RunState; onDownload: () => void; unitLabel: string; afdelingLabel: string; named: boolean; focus: boolean; onToggleFocus: () => void }) {
  const r = run.result
  const [view, setView] = useState<'drill' | 'ringkasan' | 'detail' | 'cetak' | 'matriks'>('drill')
  const frame = useRef<HTMLIFrameElement>(null)
  // Reports that also come in the layout of the printed report users know: the document, its print width and its
  // .xlsx (Daftar Upah: grouped heads, totals per afdeling and status; Alokasi TK: items × dates 1–31).
  const printable = useMemo(() => {
    if (!r?.rows.length) return null
    const xlsx = (name: string, raw: ReturnType<typeof daftarUpahSheet>, freezeCols: number) => () => {
      const sh = sourceSheet(raw, r.source)
      return workbook(name, sheetXml(sh.rows, { widths: sh.widths, freezeRows: sh.headRows, freezeCols, page: sh.page }))
    }
    const code = unitLabel.split(' ')[0] || 'bu'
    if (r.report.id === 'daftarupah') {
      const head: DuHead = { unit: unitLabel, period: periodLabel(r.period.from, r.period.to), filters: [['Afdeling', afdelingLabel || 'All'], ['Status', 'All']], printedAt: new Date(run.at ?? 0) }
      const lines = buildDaftarUpah(r.rows)
      return { title: `${DU_TITLE} ${head.period}`, html: sourceHtml(daftarUpahHtml(lines, head), r.source), width: DU_PRINT_WIDTH, xlsx: xlsx('Daftar Upah', daftarUpahSheet(lines, head), 4), file: sourceFile(`daftar_upah_${code}_${r.period.from}_${r.period.to}.xlsx`, r.source) }
    }
    if (r.report.id === 'alokasitk') {
      const first = r.rows[0]!
      const head = { company: String(first._company || ''), location: String(first._location || code), month: r.period.from.slice(0, 7) }
      const lines = buildAlokasiTk(r.rows)
      return { title: `${AT_TITLE} ${atPeriod(head.month)}`, html: sourceHtml(alokasiTkHtml(lines, head), r.source), width: AT_PRINT_WIDTH, xlsx: xlsx('Alokasi TK', alokasiTkSheet(lines, head), 2), file: sourceFile(`alokasi_tk_${code}_${head.month}.xlsx`, r.source) }
    }
    return null
  }, [r, unitLabel, afdelingLabel, run.at])
  // Prints the frame scaled to one page wide (measured now: the width depends on the data).
  const print = () => {
    const doc = frame.current?.contentDocument
    const table = doc?.querySelector('table')
    if (!doc || !table) return
    const style = doc.getElementById('fit') ?? doc.head.appendChild(Object.assign(doc.createElement('style'), { id: 'fit' }))
    style.textContent = `@media print { body { zoom: ${duPrintZoom(table.scrollWidth, printable?.width)}; } }`
    frame.current?.contentWindow?.print()
  }
  const downloadXlsx = () => {
    if (!printable) return
    const a = document.createElement('a')
    a.href = URL.createObjectURL(new Blob([printable.xlsx() as BlobPart], { type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet' }))
    a.download = printable.file
    a.click()
    URL.revokeObjectURL(a.href)
  }
  const [onlyFlagged, setOnlyFlagged] = useState(false)
  const columns = useMemo<Column<DopimsRow & { _i: number }>[]>(
    () =>
      (r?.columns ?? []).map((c) => ({
        key: c.id,
        header: columnHeader(c),
        align: isNum(c) ? 'right' : undefined,
        sort: (row) => (row[c.id] as string | number | null) ?? null,
        render: (row) => cell(c, row),
      })),
    [r],
  )
  const summary = useMemo(() => {
    if (!r) return null
    const cols = r.summary?.length ? r.summary : r.columns.filter((c) => c.sum || c.id === 'kg_bjr')
    const groups = (r.groups ?? []).map((g) => ({ key: g.key, label: g.label, t: g.total, n: g.rows }))
    return { cols, groups }
  }, [r])
  const allRows = useMemo(() => (r?.rows ?? []).map((x, i) => ({ ...x, _i: i })), [r])
  // Matriks tanggal: reports with a date column, a period of at most 31 days and every row read (a cut list would
  // give wrong totals).
  const matrix = useMemo(() => {
    if (!r || !r.rows.length || r.page.totalRows > r.rows.length) return null
    const options = matrixOptions(r.columns)
    const dates = periodDates(r.period.from, r.period.to)
    return options && dates ? { options, dates } : null
  }, [r])
  const flagged = useMemo(() => allRows.filter(isFlagged).length, [allRows])

  if (run.status === 'idle')
    return (
      <Card className={s.idle}>
        <FileBarChart size={22} aria-hidden />
        <div>
          <b>{tr('Pilih BU dan periode, lalu Tampilkan')}</b>
          <p className="t-meta">{tr('Data dibaca langsung dari database DOPIMS setiap kali Tampilkan ditekan. Hasil yang sama disimpan sebentar (sekitar satu menit) agar pembukaan ulang cepat.')}</p>
        </div>
      </Card>
    )
  if (run.status === 'loading') return <Card><LoadingState label={tr('Membaca data DOPIMS…')} height={240} /></Card>
  if (run.status === 'error' || !r || !summary) return <Card><ErrorState title={tr('Laporan tidak dapat dibuat')} message={run.error ?? ''} /></Card>

  const rows = onlyFlagged ? allRows.filter(isFlagged) : allRows
  // Rows under a row of the last level (e.g. the attendances of one date × afdeling), read when that row is opened.
  const detail = r.detail
  const loadDetail =
    detail && run.input
      ? (row: DopimsRow) => {
          const input: DopimsRunInput = { ...run.input!, page: 1, pageSize: 10000, detail: true }
          for (const [field, col] of Object.entries(detail.params)) (input as unknown as Record<string, string>)[field] = String(row[col] ?? '')
          return dopimsReportService.run(r.report.id, input).then((x) => x.rows)
        }
      : undefined
  // Summary reports count rows themselves; for the others the number of rows comes first.
  // Totals that do not exist (e.g. amounts in different units) are left out rather than shown as dashes.
  const kpis = summary.cols.filter((c) => r.total[c.id] != null).slice(0, 6)
  const hasGroups = summary.groups.length > 0
  const summaryTitle = r.groupLabel ? tr('Ringkasan per {0}', r.groupLabel.toLowerCase()) : tr('Ringkasan per afdeling')
  const hasDrill = (r.drill?.length ?? 0) > 1
  // The first available view when the chosen one does not apply to this report.
  const shown = (view === 'cetak' && !printable) || (view === 'matriks' && !matrix) ? 'detail' : view === 'drill' && !hasDrill ? (hasGroups ? 'ringkasan' : 'detail') : view === 'ringkasan' && !hasGroups ? 'detail' : view
  return (
    <Card
      title={named ? r.report.name : tr('Hasil')}
      subtitle={`${r.source && !r.source.official ? `${r.source.label} · ` : ''}${unitLabel} · ${formatDate(r.period.from)} – ${formatDate(r.period.to)} · ${r.meta.cached ? tr('dari cache, dibaca kurang dari satu menit sebelumnya') : tr('dibaca langsung pukul {0} ({1} ms)', run.at ? clock(run.at) : '–', formatNumber(r.meta.durationMs))}`}
      actions={
        <>
          {printable && <Button size="sm" icon={<Download size={14} />} onClick={downloadXlsx}>{tr('Unduh Excel')}</Button>}
          {printable && shown === 'cetak' && <Button size="sm" icon={<Printer size={14} />} onClick={print}>{tr('Cetak')}</Button>}
          <Button size="sm" icon={<Download size={14} />} onClick={onDownload} disabled={!allRows.length}>{tr('Unduh CSV')}</Button>
          <Button size="sm" icon={focus ? <Minimize2 size={13} aria-hidden /> : <Maximize2 size={13} aria-hidden />} onClick={onToggleFocus} aria-pressed={focus} title={focus ? tr('Keluar dari Fokus Tabel (Esc)') : tr('Tabel memenuhi workspace')}>
            {focus ? tr('Keluar Fokus') : tr('Fokus Tabel')}
          </Button>
        </>
      }
    >
      {allRows.length === 0 ? (
        <EmptyState title={tr('Tidak ada data pada periode ini')} message={tr('Coba periode lain atau pilih semua afdeling.')} />
      ) : (
        <>
          {sourceNote(r.source) && (
            <div className="callout callout--warning" role="note">
              <Info size={16} aria-hidden />
              <p><strong>{sourceNote(r.source)}</strong></p>
            </div>
          )}
          <section className={s.metrics} aria-label={tr('Angka total')}>
            {!r.summary?.length && <Metric label={tr('Baris')} value={formatNumber(r.page.totalRows)} />}
            {kpis.map((c) => <Metric key={c.id} label={c.label} value={cellText(c, r.total[c.id])} unit={c.unit} />)}
            {flagged > 0 && <Metric label={tr('Baris bertanda')} value={formatNumber(flagged)} sub={tr('{0}% dari semua baris', formatNumber((flagged / allRows.length) * 100, 1))} />}
          </section>

          {(r.notes?.length || r.page.totalRows > allRows.length) && (
            <div className={`callout callout--info ${s.notes}`} role="note">
              <Info size={16} aria-hidden />
              <div>
                {r.notes?.map((n) => <p key={n}>{n}</p>)}
                {r.page.totalRows > allRows.length && <p>{tr('Ditampilkan {0} dari {1} baris. Persingkat periode atau pilih satu afdeling.', formatNumber(allRows.length), formatNumber(r.page.totalRows))}</p>}
              </div>
            </div>
          )}

          <div className={s.bar}>
            <Segmented
              label={tr('Tampilan')}
              value={shown}
              options={[
                ...(hasDrill ? [{ value: 'drill' as const, label: tr('Drilldown') }] : []),
                ...(hasGroups ? [{ value: 'ringkasan' as const, label: summaryTitle }] : []),
                { value: 'detail' as const, label: tr('Detail ({0} baris)', formatNumber(allRows.length)) },
                ...(matrix ? [{ value: 'matriks' as const, label: tr('Matriks Tanggal') }] : []),
                ...(printable ? [{ value: 'cetak' as const, label: tr('Format Cetak') }] : []),
              ]}
              onChange={setView}
            />
            {shown === 'detail' && flagged > 0 && (
              <label className={s.check}>
                <input type="checkbox" checked={onlyFlagged} onChange={(e) => setOnlyFlagged(e.target.checked)} />
                {tr('Hanya baris bertanda ({0})', formatNumber(flagged))}
              </label>
            )}
          </div>

          {shown === 'matriks' && matrix ? (
            <DateMatrix key={run.at} result={r} options={matrix.options} dates={matrix.dates} unitCode={unitLabel.split(' ')[0] ?? ''} maxHeight={focus ? 'calc(100vh - 300px)' : '62vh'} />
          ) : shown === 'cetak' && printable ? (
            <iframe ref={frame} className={s.printFrame} srcDoc={printable.html} title={printable.title} style={{ height: focus ? 'calc(100vh - 260px)' : '64vh' }} />
          ) : shown === 'drill' ? (
            <DrillTable key={run.at} result={r} renderCell={cell} loadDetail={loadDetail} maxHeight={focus ? 'calc(100vh - 260px)' : '64vh'} />
          ) : shown === 'ringkasan' ? (
            <div className="dtable-wrap">
              <table className={`dtable ${s.sum}`}>
                <caption className="sr-only">{summaryTitle}</caption>
                <thead>
                  <tr>
                    <th>{r.groupLabel ?? tr('Afdeling')}</th>
                    {!r.summary?.length && <th className={s.num}>{tr('Baris')}</th>}
                    {summary.cols.map((c) => <th key={c.id} className={s.num}>{columnHeader(c)}</th>)}
                  </tr>
                </thead>
                <tbody>
                  {summary.groups.map((g) => (
                    <tr key={g.key}>
                      <td>{g.label}</td>
                      {!r.summary?.length && <td className={s.num}>{formatNumber(g.n)}</td>}
                      {summary.cols.map((c) => <td key={c.id} className={s.num}>{cellText(c, g.t[c.id])}</td>)}
                    </tr>
                  ))}
                </tbody>
                <tfoot>
                  <tr className={s.totalRow}>
                    <td>{tr('Total')}</td>
                    {!r.summary?.length && <td className={s.num}>{formatNumber(r.page.totalRows)}</td>}
                    {summary.cols.map((c) => <td key={c.id} className={s.num}>{cellText(c, r.total[c.id])}</td>)}
                  </tr>
                </tfoot>
              </table>
            </div>
          ) : (
            <DataTable
              rows={rows}
              columns={columns}
              rowKey={(x) => String(x._i)}
              caption={r.report.name}
              pageSize={100}
              pageSizes={[100, 250, 500]}
              pageSizeKey="dod.dopims.pageSize"
              maxHeight={focus ? 'calc(100vh - 300px)' : '62vh'}
              resetKey={onlyFlagged ? 'flagged' : 'all'}
            />
          )}
        </>
      )}
    </Card>
  )
}
