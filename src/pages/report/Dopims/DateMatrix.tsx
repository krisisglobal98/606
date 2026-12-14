import { useMemo, useState } from 'react'
import { Download } from 'lucide-react'
import { Button } from '@/components/common/Button'
import { SelectField } from '@/components/forms/SelectField'
import type { DopimsResult } from '@/services/report/dopimsReportService'
import { formatNumber } from '@/utils/format'
import { sheetXml, workbook } from '@/utils/xlsx'
import { buildMatrix, dayHead, matrixSheet, type MatrixOptions } from './dateMatrixModel'
import { columnHeader } from './dopimsMeta'
import { sourceFile, sourceSheet } from './dopimsSource'
import s from './DopimsReportsPage.module.css'
import { tr } from '@/i18n'

/** Matriks tanggal of a report result: the user picks the line field and what a cell shows (see dateMatrixModel.ts). */
export function DateMatrix({ result, options, dates, unitCode, maxHeight }: { result: DopimsResult; options: MatrixOptions; dates: string[]; unitCode: string; maxHeight: string }) {
  // Default line: the deepest text level of the report's drilldown (e.g. Karyawan), else the first text column.
  const defaultLine = [...(result.drill ?? [])].reverse().find((id) => options.lines.some((c) => c.id === id)) ?? options.lines[0]!.id
  const [lineId, setLineId] = useState(defaultLine)
  const [measureId, setMeasureId] = useState(options.measures[0]!.id)
  const line = options.lines.find((c) => c.id === lineId) ?? options.lines[0]!
  const measure = options.measures.find((c) => c.id === measureId) ?? options.measures[0]!
  const m = useMemo(() => buildMatrix(result.rows, options.date.id, line, measure, dates), [result, options, line, measure, dates])
  const numeric = measure.type !== 'text'
  const dec = measure.type === 'int' ? 0 : (measure.decimals ?? 2)
  const show = (v: number | string | null) => (v == null ? '' : typeof v === 'number' ? formatNumber(v, dec) : v)

  const download = () => {
    const sh = sourceSheet({ ...matrixSheet(m, `${result.report.name} · ${unitCode} · ${result.period.from} – ${result.period.to}`, line, measure), page: { landscape: true, paperSize: 9, fitWidth: true } }, result.source)
    const bytes = workbook('Matriks', sheetXml(sh.rows, { widths: sh.widths, freezeRows: sh.headRows, freezeCols: 1, page: sh.page }))
    const a = document.createElement('a')
    a.href = URL.createObjectURL(new Blob([bytes as BlobPart], { type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet' }))
    a.download = sourceFile(`${result.report.id}_matriks_${unitCode || 'bu'}_${result.period.from}_${result.period.to}.xlsx`, result.source)
    a.click()
    URL.revokeObjectURL(a.href)
  }

  return (
    <>
      <div className={s.matrixBar}>
        <SelectField label={tr('Baris')} value={line.id} options={options.lines.map((c) => ({ value: c.id, label: c.label }))} onChange={setLineId} />
        <SelectField label={tr('Isi sel')} value={measure.id} options={options.measures.map((c) => ({ value: c.id, label: columnHeader(c) }))} onChange={setMeasureId} />
        <Button size="sm" icon={<Download size={14} />} onClick={download} disabled={!m.lines.length}>{tr('Unduh Excel')}</Button>
      </div>
      <div className="dtable-wrap" style={{ maxHeight }}>
        <table className={`dtable ${s.matrix}`}>
          <caption className="sr-only">{tr('Matriks tanggal')}</caption>
          <thead>
            <tr>
              <th>{line.label}</th>
              {m.dates.map((d) => <th key={d} className={s.num} title={d}>{dayHead(d, m.dates)}</th>)}
              {numeric && <th className={s.num}>{tr('Total')}</th>}
            </tr>
          </thead>
          <tbody>
            {m.lines.map((l) => (
              <tr key={l.label}>
                <td>{l.label}</td>
                {l.cells.map((c, i) => <td key={m.dates[i]} className={numeric ? s.num : s.code}>{show(c)}</td>)}
                {numeric && <td className={s.num}><b>{show(l.total)}</b></td>}
              </tr>
            ))}
          </tbody>
          {numeric && m.totals && (
            <tfoot>
              <tr className={s.totalRow}>
                <td>{tr('Total')}</td>
                {m.totals.map((c, i) => <td key={m.dates[i]} className={s.num}>{show(c)}</td>)}
                <td className={s.num}>{show(m.total)}</td>
              </tr>
            </tfoot>
          )}
        </table>
      </div>
    </>
  )
}
