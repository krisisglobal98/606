import { useMemo, useState } from 'react'
import { Download, Info, Play } from 'lucide-react'
import { Button } from '@/components/common/Button'
import { Card } from '@/components/common/Card'
import { Metric } from '@/components/common/Metric'
import { Segmented } from '@/components/common/Segmented'
import { EmptyState, ErrorState, LoadingState } from '@/components/common/StateView'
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
import s from './DopimsReportsPage.module.css'
import { tr } from '@/i18n'

const PAGE = 10000
const isNum = (c: DopimsColumn) => c.type === 'int' || c.type === 'num'

/**
 * Laporan DOPIMS: one report, one BU, one period at a time, read live from DOPIMS (dod-gate). The BU list holds only
 * the user's scope; an afdeling-level scope shows only its afdeling. Layout: pick a report (cards by module), set BU and
 * period, then read the totals, the summary per afdeling and the detail rows (flags coloured, filterable).
 */
export default function DopimsReportsPage() {
  const reports = useResource((signal) => dopimsReportService.list(signal), 'dopims-reports')
  const units = useResource((signal) => dopimsReportService.units(signal), 'dopims-units')
  const [reportId, setReportId] = useState('')
  const [bu, setBu] = useState('')
  const [afdeling, setAfdeling] = useState('')
  const [period, setPeriod] = useState(defaultPeriod)
  const [run, setRun] = useState<RunState>({ status: 'idle' })
  const afdelingList = useResource((signal) => (bu ? dopimsReportService.afdeling(bu, signal) : Promise.resolve({ afdeling: [] })), `dopims-afd-${bu}`)

  const list = useMemo(() => reports.data?.reports ?? [], [reports.data])
  const report = list.find((r) => r.id === reportId) ?? list[0]
  const modules = useMemo(() => {
    const m = new Map<string, DopimsReportInfo[]>()
    for (const r of list) m.set(r.module, [...(m.get(r.module) ?? []), r])
    return [...m.entries()]
  }, [list])
  const unitOptions = useMemo(() => (units.data?.units ?? []).map((u) => ({ value: u.id, label: `${u.code} · ${u.name}${u.partial ? ` (${tr('sebagian afdeling')})` : ''}` })), [units.data])
  const problem = report ? requestProblem(bu, period.dateFrom, period.dateTo, report.maxDays) : null
  const preset = matchingPreset(period.dateFrom, period.dateTo)

  const show = async () => {
    if (!report || problem) return
    const input: DopimsRunInput = { bu, dateFrom: period.dateFrom, dateTo: period.dateTo, pageSize: PAGE, ...(afdeling ? { afdeling } : {}) }
    setRun({ status: 'loading', input })
    try {
      setRun({ status: 'done', result: await dopimsReportService.run(report.id, input), input })
    } catch (e) {
      setRun({ status: 'error', error: e instanceof ApiError || e instanceof Error ? e.message : tr('Terjadi kesalahan.'), input })
    }
  }

  const unitOf = (id: string | undefined) => units.data?.units.find((u) => u.id === id)
  const download = () => {
    const r = run.result
    if (!r) return
    const blob = new Blob(['﻿' + toCsv(r.columns, r.rows)], { type: 'text/csv;charset=utf-8' })
    const a = document.createElement('a')
    a.href = URL.createObjectURL(blob)
    a.download = `${r.report.id}_${unitOf(run.input?.bu)?.code ?? run.input?.bu}_${r.period.from}_${r.period.to}.csv`
    a.click()
    URL.revokeObjectURL(a.href)
  }

  const header = (
    <div className={s.head}>
      <h1 className="t-page">{tr('Laporan DOPIMS')}</h1>
      <p className="t-meta">{tr('Dibaca langsung dari data transaksi DOPIMS, satu BU per laporan.')}</p>
    </div>
  )
  if (reports.status === 'loading' || units.status === 'loading') return <div className={s.page}>{header}<LoadingState label={tr('Memuat Laporan DOPIMS…')} height={240} /></div>
  if (reports.status === 'error') return <div className={s.page}>{header}<Card><ErrorState message={reports.error ?? ''} onRetry={reports.reload} /></Card></div>
  if (units.status === 'error') return <div className={s.page}>{header}<Card><ErrorState title={tr('BU tidak dapat dimuat')} message={units.error ?? ''} onRetry={units.reload} /></Card></div>
  if (!report) return <div className={s.page}>{header}<Card><EmptyState title={tr('Belum ada laporan DOPIMS')} /></Card></div>
  if (!unitOptions.length) return <div className={s.page}>{header}<Card><EmptyState title={tr('Tidak ada BU dalam cakupan Anda')} message={tr('Cakupan akses data Anda tidak mencakup BU yang datanya ada di DOPIMS. Hubungi pengelola akses data.')} /></Card></div>

  const unit = unitOf(run.input?.bu)
  return (
    <div className={s.page}>
      {header}
      <Card title={tr('1. Pilih laporan')}>
        {modules.map(([module, items]) => (
          <div key={module} className={s.module}>
            <div className={s.moduleName}>{module}</div>
            <div className={s.picker} role="radiogroup" aria-label={tr('Laporan {0}', module)}>
              {items.map((r) => (
                <button
                  key={r.id}
                  type="button"
                  role="radio"
                  aria-checked={r.id === report.id}
                  className={`${s.pick}${r.id === report.id ? ` ${s.pickOn}` : ''}`}
                  onClick={() => { setReportId(r.id); setRun({ status: 'idle' }) }}
                >
                  <b>{r.name}</b>
                  <span>{r.description}</span>
                </button>
              ))}
            </div>
          </div>
        ))}
      </Card>

      <Card title={tr('2. BU dan periode')}>
        <div className={s.filters}>
          <SearchableSelect label={tr('BU')} value={bu} options={unitOptions} onChange={(v) => { setBu(v); setAfdeling('') }} placeholder={tr('Pilih BU')} searchPlaceholder={tr('Cari kode atau nama BU')} />
          <SelectField
            label={tr('Afdeling')}
            value={afdeling}
            disabled={!bu || afdelingList.status !== 'success'}
            options={[{ value: '', label: tr('Semua afdeling') }, ...(afdelingList.data?.afdeling ?? []).map((a) => ({ value: a.id, label: a.name ? `${a.code} · ${a.name}` : a.code }))]}
            onChange={setAfdeling}
          />
          <TextField label={tr('Dari tanggal')} type="date" value={period.dateFrom} onChange={(e) => setPeriod((p) => ({ ...p, dateFrom: e.target.value }))} />
          <TextField label={tr('Sampai tanggal')} type="date" value={period.dateTo} onChange={(e) => setPeriod((p) => ({ ...p, dateTo: e.target.value }))} />
          <Button variant="primary" icon={<Play size={14} />} onClick={show} disabled={!!problem || run.status === 'loading'} loading={run.status === 'loading'}>
            {tr('Tampilkan')}
          </Button>
        </div>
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
          <span className={`${s.hint}${problem && bu ? ` ${s.hintBad}` : ''}`}>
            {problem && bu ? problem : tr('{0} · paling panjang {1} hari', report.name, report.maxDays)}
          </span>
        </div>
      </Card>

      <ResultCard run={run} onDownload={download} unitLabel={unit ? `${unit.code} · ${unit.name}` : ''} />
    </div>
  )
}

interface RunState {
  status: 'idle' | 'loading' | 'done' | 'error'
  result?: DopimsResult
  error?: string
  input?: DopimsRunInput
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

function ResultCard({ run, onDownload, unitLabel }: { run: RunState; onDownload: () => void; unitLabel: string }) {
  const r = run.result
  const [view, setView] = useState<'drill' | 'ringkasan' | 'detail'>('drill')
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
  const flagged = useMemo(() => allRows.filter(isFlagged).length, [allRows])

  if (run.status === 'idle') return <Card><EmptyState title={tr('Pilih BU dan periode, lalu Tampilkan')} message={tr('Laporan dibaca langsung dari DOPIMS saat Anda menekan Tampilkan.')} /></Card>
  if (run.status === 'loading') return <Card><LoadingState label={tr('Membaca data DOPIMS…')} height={240} /></Card>
  if (run.status === 'error' || !r || !summary) return <Card><ErrorState title={tr('Laporan tidak dapat dibuat')} message={run.error ?? ''} /></Card>

  const rows = onlyFlagged ? allRows.filter(isFlagged) : allRows
  // Summary reports count rows themselves; for the others the number of rows comes first.
  const kpis = summary.cols.slice(0, 6)
  const hasGroups = summary.groups.length > 0
  const summaryTitle = r.groupLabel ? tr('Ringkasan per {0}', r.groupLabel.toLowerCase()) : tr('Ringkasan per afdeling')
  const hasDrill = (r.drill?.length ?? 0) > 1
  // The first available view when the chosen one does not apply to this report.
  const shown = view === 'drill' && !hasDrill ? (hasGroups ? 'ringkasan' : 'detail') : view === 'ringkasan' && !hasGroups ? 'detail' : view
  return (
    <Card
      title={r.report.name}
      subtitle={`${unitLabel} · ${formatDate(r.period.from)} – ${formatDate(r.period.to)} · ${r.meta.cached ? tr('dari cache') : tr('dibaca dalam {0} ms', r.meta.durationMs)}`}
      actions={<Button size="sm" icon={<Download size={14} />} onClick={onDownload} disabled={!allRows.length}>{tr('Unduh CSV')}</Button>}
    >
      {allRows.length === 0 ? (
        <EmptyState title={tr('Tidak ada data pada periode ini')} message={tr('Coba periode lain atau pilih semua afdeling.')} />
      ) : (
        <>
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

          {shown === 'drill' ? (
            <DrillTable result={r} renderCell={cell} />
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
              maxHeight="62vh"
              resetKey={onlyFlagged ? 'flagged' : 'all'}
            />
          )}
        </>
      )}
    </Card>
  )
}
