import { useMemo, useState } from 'react'
import { Download, Play } from 'lucide-react'
import { Button } from '@/components/common/Button'
import { Card } from '@/components/common/Card'
import { EmptyState, ErrorState, LoadingState } from '@/components/common/StateView'
import { SearchableSelect } from '@/components/forms/SearchableSelect'
import { SelectField } from '@/components/forms/SelectField'
import { TextField } from '@/components/forms/TextField'
import { DataTable, type Column } from '@/components/tables/DataTable'
import { useResource } from '@/hooks/useResource'
import { ApiError } from '@/services/api/apiClient'
import { dopimsReportService, type DopimsResult, type DopimsRow, type DopimsRunInput } from '@/services/report/dopimsReportService'
import { formatDate, formatNumber } from '@/utils/format'
import { cellText, columnHeader, defaultPeriod, requestProblem, toCsv } from './dopimsMeta'
import { tr } from '@/i18n'

const PAGE = 5000

/**
 * Report → Laporan DOPIMS: one report, one BU, one period at a time, read live from DOPIMS (dod-gate). The BU list
 * holds only the user's scope; an afdeling-level scope shows only its afdeling.
 */
export default function DopimsReportsPage() {
  const reports = useResource((signal) => dopimsReportService.list(signal), 'dopims-reports')
  const units = useResource((signal) => dopimsReportService.units(signal), 'dopims-units')
  const [reportId, setReportId] = useState('')
  const [bu, setBu] = useState('')
  const [afdeling, setAfdeling] = useState('')
  const [period, setPeriod] = useState(defaultPeriod)
  const [run, setRun] = useState<{ status: 'idle' | 'loading' | 'done' | 'error'; result?: DopimsResult; error?: string; input?: DopimsRunInput }>({ status: 'idle' })
  const afdelingList = useResource((signal) => (bu ? dopimsReportService.afdeling(bu, signal) : Promise.resolve({ afdeling: [] })), `dopims-afd-${bu}`)

  const list = reports.data?.reports ?? []
  const report = list.find((r) => r.id === reportId) ?? list[0]
  const unitOptions = useMemo(() => (units.data?.units ?? []).map((u) => ({ value: u.id, label: `${u.code} · ${u.name}${u.partial ? ` (${tr('sebagian afdeling')})` : ''}` })), [units.data])
  const problem = report ? requestProblem(bu, period.dateFrom, period.dateTo, report.maxDays) : null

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

  const download = () => {
    const r = run.result
    if (!r) return
    const unit = units.data?.units.find((u) => u.id === run.input?.bu)
    const blob = new Blob(['﻿' + toCsv(r.columns, r.rows)], { type: 'text/csv;charset=utf-8' })
    const a = document.createElement('a')
    a.href = URL.createObjectURL(blob)
    a.download = `${r.report.id}_${unit?.code ?? run.input?.bu}_${r.period.from}_${r.period.to}.csv`
    a.click()
    URL.revokeObjectURL(a.href)
  }

  if (reports.status === 'loading' || units.status === 'loading') return <LoadingState label={tr('Memuat Laporan DOPIMS…')} height={240} />
  if (reports.status === 'error') return <Card><ErrorState message={reports.error ?? ''} onRetry={reports.reload} /></Card>
  if (units.status === 'error') return <Card><ErrorState title={tr('BU tidak dapat dimuat')} message={units.error ?? ''} onRetry={units.reload} /></Card>
  if (!report) return <Card><EmptyState title={tr('Belum ada laporan DOPIMS')} /></Card>
  if (!unitOptions.length) return <Card><EmptyState title={tr('Tidak ada BU dalam cakupan Anda')} message={tr('Cakupan akses data Anda tidak mencakup BU yang datanya ada di DOPIMS. Hubungi pengelola akses data.')} /></Card>

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 'var(--gap)' }}>
      <Card title={tr('Laporan DOPIMS')} subtitle={tr('Dibaca langsung dari data transaksi DOPIMS, satu BU per laporan.')}>
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(190px, 1fr))', gap: 12, alignItems: 'end' }}>
          <SelectField label={tr('Laporan')} value={report.id} options={list.map((r) => ({ value: r.id, label: `${r.module} · ${r.name}` }))} onChange={(v) => { setReportId(v); setRun({ status: 'idle' }) }} />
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
        <p style={{ color: 'var(--muted)', marginTop: 8 }}>{problem && bu ? problem : report.description}</p>
      </Card>
      <ResultCard run={run} onDownload={download} unitLabel={units.data?.units.find((u) => u.id === run.input?.bu)?.code ?? ''} />
    </div>
  )
}

function ResultCard({ run, onDownload, unitLabel }: { run: { status: string; result?: DopimsResult; error?: string }; onDownload: () => void; unitLabel: string }) {
  const r = run.result
  const columns = useMemo<Column<DopimsRow & { _i: number }>[]>(
    () =>
      (r?.columns ?? []).map((c) => ({
        key: c.id,
        header: columnHeader(c),
        align: c.type === 'int' || c.type === 'num' ? 'right' : undefined,
        sort: (row) => (row[c.id] as string | number | null) ?? null,
        render: (row) => {
          const note = row[`${c.id}_note`]
          return note ? <span title={String(note)} style={{ color: 'var(--warning, #b45309)', fontWeight: 600 }}>{cellText(c, row[c.id])} *</span> : cellText(c, row[c.id])
        },
      })),
    [r],
  )
  const summary = useMemo(() => {
    if (!r) return null
    const sumCols = r.summary?.length ? r.summary : r.columns.filter((c) => c.sum || c.id === 'kg_bjr')
    const rows = [...(r.groups ?? []).map((g) => ({ label: `${tr('Afdeling')} ${g.label}`, t: g.total, n: g.rows })), { label: tr('Total'), t: r.total, n: r.page.totalRows }]
    return { sumCols, rows }
  }, [r])

  if (run.status === 'idle') return <Card><EmptyState title={tr('Pilih BU dan periode, lalu Tampilkan')} message={tr('Laporan dibaca langsung dari DOPIMS saat Anda menekan Tampilkan.')} /></Card>
  if (run.status === 'loading') return <Card><LoadingState label={tr('Membaca data DOPIMS…')} height={240} /></Card>
  if (run.status === 'error' || !r || !summary) return <Card><ErrorState title={tr('Laporan tidak dapat dibuat')} message={run.error ?? ''} /></Card>

  const rows = r.rows.map((x, i) => ({ ...x, _i: i }))
  return (
    <Card
      title={r.report.name}
      subtitle={`${unitLabel} · ${formatDate(r.period.from)} – ${formatDate(r.period.to)} · ${tr('{0} baris', formatNumber(r.page.totalRows))} · ${r.meta.cached ? tr('dari cache') : tr('{0} ms', r.meta.durationMs)}`}
      actions={<Button size="sm" icon={<Download size={14} />} onClick={onDownload} disabled={!rows.length}>{tr('Unduh CSV')}</Button>}
    >
      {r.notes?.map((n) => <p key={n} style={{ color: 'var(--warning, #b45309)' }}>{n}</p>)}
      {r.page.totalRows > rows.length && <p style={{ color: 'var(--warning, #b45309)' }}>{tr('Ditampilkan {0} dari {1} baris. Persingkat periode atau pilih satu afdeling.', formatNumber(rows.length), formatNumber(r.page.totalRows))}</p>}
      {rows.length === 0 ? (
        <EmptyState title={tr('Tidak ada data pada periode ini')} />
      ) : (
        <>
          <div className="dtable-wrap" style={{ marginBottom: 12 }}>
          <table className="dtable">
            <caption className="sr-only">{tr('Ringkasan')}</caption>
            <thead>
              <tr>
                <th>{tr('Ringkasan')}</th>
                <th style={{ textAlign: 'right' }}>{tr('Baris')}</th>
                {summary.sumCols.map((c) => <th key={c.id} style={{ textAlign: 'right' }}>{columnHeader(c)}</th>)}
              </tr>
            </thead>
            <tbody>
              {summary.rows.map((x) => (
                <tr key={x.label} style={x.label === tr('Total') ? { fontWeight: 700 } : undefined}>
                  <td>{x.label}</td>
                  <td style={{ textAlign: 'right' }}>{formatNumber(x.n)}</td>
                  {summary.sumCols.map((c) => <td key={c.id} style={{ textAlign: 'right' }}>{cellText(c, x.t[c.id])}</td>)}
                </tr>
              ))}
            </tbody>
          </table>
          </div>
          <DataTable rows={rows} columns={columns} rowKey={(x) => String(x._i)} caption={r.report.name} pageSize={100} pageSizes={[100, 250, 500]} pageSizeKey="dod.dopims.pageSize" maxHeight="60vh" />
        </>
      )}
    </Card>
  )
}
