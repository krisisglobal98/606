import { Fragment, useMemo, useState, type ReactNode } from 'react'
import { ChevronsDownUp, ChevronsUpDown } from 'lucide-react'
import { Button } from '@/components/common/Button'
import type { DopimsColumn, DopimsResult, DopimsRow } from '@/services/report/dopimsReportService'
import { formatNumber } from '@/utils/format'
import { buildDrill, cellText, visibleNodes } from './dopimsMeta'
import t from '@/pages/Analysis/ResultTable.module.css'
import { tr } from '@/i18n'

type DetailState = { status: 'loading' } | { status: 'done'; rows: DopimsRow[] } | { status: 'error'; message: string }

/**
 * Drilldown table of a DOPIMS report, in the manner of the DOD Analisis table: one label column per level
 * (e.g. Afdeling → Blok → Tanggal), +/− on each group, "buka satu level" per click, and the grand total at the bottom.
 * Group numbers are recomputed from their rows (ratios from their parts); the first level and the grand total use the
 * server's own totals, which count a harvester once per day. When the report announces `detail` and loadDetail is
 * given, the rows of the last level open too: their rows (e.g. the workers of one date × afdeling) are read when opened.
 */
export function DrillTable({
  result,
  renderCell,
  loadDetail,
  maxHeight = '64vh',
}: {
  result: DopimsResult
  renderCell: (c: DopimsColumn, row: DopimsRow) => ReactNode
  loadDetail?: (row: DopimsRow) => Promise<DopimsRow[]>
  maxHeight?: string
}) {
  const drill = useMemo(() => result.drill ?? [], [result.drill])
  const levelCols = drill.map((id) => result.columns.find((c) => c.id === id)).filter((c): c is DopimsColumn => !!c)
  const valueCols = useMemo(() => result.columns.filter((c) => !drill.includes(c.id)), [result.columns, drill])
  const exact = useMemo(() => Object.fromEntries((result.groups ?? []).map((g) => [g.key, g.total])), [result.groups])
  const tree = useMemo(() => buildDrill(result.columns, result.rows, drill, exact), [result.columns, result.rows, drill, exact])
  const [open, setOpen] = useState<Set<string>>(new Set())
  const [details, setDetails] = useState<Record<string, DetailState>>({})
  const canDetail = !!result.detail && !!loadDetail
  const rows = visibleNodes(tree, open)
  const deepestOpen = rows.reduce((d, r) => (r.open ? Math.max(d, r.node.level + 1) : d), 0)
  // Hierarchy columns appear as their level is opened (as in Analisis): no empty Blok/Tanggal columns at the start.
  const shownLevels = levelCols.slice(0, deepestOpen + 1)
  const detailOpen = canDetail && rows.some((r) => r.node.row && open.has(r.node.key))

  const toggle = (key: string) =>
    setOpen((o) => {
      const n = new Set(o)
      if (n.has(key)) n.delete(key)
      else n.add(key)
      return n
    })
  const openDetail = (key: string, row: DopimsRow) => {
    const s = details[key]?.status
    if (!loadDetail || s === 'done' || s === 'loading') return
    setDetails((d) => ({ ...d, [key]: { status: 'loading' } }))
    loadDetail(row).then(
      (got) => setDetails((d) => ({ ...d, [key]: { status: 'done', rows: got } })),
      (e: unknown) => setDetails((d) => ({ ...d, [key]: { status: 'error', message: e instanceof Error ? e.message : tr('Terjadi kesalahan.') } })),
    )
  }
  // One level per click (as Expand All in Analisis): the shallowest level that still has closed groups opens.
  const closedLevel = rows.reduce((d, r) => (r.node.children.length && !r.open ? Math.min(d, r.node.level) : d), Infinity)
  const expandLevel = () =>
    setOpen((o) => {
      const n = new Set(o)
      for (const r of rows) if (r.node.children.length && r.node.level === closedLevel) n.add(r.node.key)
      return n
    })
  const align = (c: DopimsColumn) => (c.type === 'text' || c.type === 'date' ? { textAlign: 'left' as const } : undefined)
  const blanks = () => shownLevels.map((c) => <td key={c.id} className={`${t.lbl} ${t.e}`} />)
  const levels = levelCols.slice(1).map((c) => c.label)
  if (canDetail) levels.push(result.detail!.label)

  return (
    <div>
      <div style={{ display: 'flex', gap: 6, alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', marginBottom: 8 }}>
        <span className="t-meta">{tr('{0} {1} · klik + untuk membuka {2}', formatNumber(tree.length), levelCols[0]?.label ?? '', levels.join(' → '))}</span>
        <span style={{ display: 'flex', gap: 6 }}>
          <Button size="sm" icon={<ChevronsUpDown size={14} />} onClick={expandLevel} disabled={closedLevel === Infinity}>
            {tr('Buka satu level')}
          </Button>
          <Button size="sm" icon={<ChevronsDownUp size={14} />} onClick={() => setOpen(new Set())} disabled={!open.size}>
            {tr('Tutup semua')}
          </Button>
        </span>
      </div>
      <div className={t.wrap} style={{ maxHeight }}>
        <table className={t.pv}>
          <caption className="sr-only">{result.report.name}</caption>
          <thead>
            <tr>
              {shownLevels.map((c) => <th key={c.id} className={t.dimTh}>{c.label}</th>)}
              {detailOpen && <th className={t.dimTh}>{result.detail!.label}</th>}
              {valueCols.map((c) => (
                <th key={c.id} style={align(c)}>
                  {c.label}
                  {c.unit && <small>{c.unit}</small>}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {rows.map(({ node, open: groupOpen }) => {
              const when = result.detail?.when
              const leafDetail = canDetail && !!node.row && (!when || !!node.row[when])
              const isOpen = leafDetail ? open.has(node.key) : groupOpen
              const d = details[node.key]
              return (
                <Fragment key={node.key}>
                  <tr className={node.row ? t.leaf : undefined}>
                    {shownLevels.map((c, i) => (
                      <td key={c.id} className={`${t.lbl}${i !== node.level ? ` ${t.e}` : ''}`}>
                        {i === node.level && (
                          <>
                            {(node.children.length > 0 || leafDetail) && (
                              <button
                                type="button"
                                className={t.tg}
                                onClick={() => {
                                  if (leafDetail && !isOpen) openDetail(node.key, node.row!)
                                  toggle(node.key)
                                }}
                                aria-expanded={isOpen}
                                aria-label={`${isOpen ? tr('Ciutkan') : tr('Buka')} ${node.label}`}
                              >
                                {isOpen ? tr('−') : tr('+')}
                              </button>
                            )}
                            {node.label}
                          </>
                        )}
                      </td>
                    ))}
                    {detailOpen && <td className={`${t.lbl} ${t.e}`} />}
                    {valueCols.map((c) => (
                      <td key={c.id} style={align(c)}>
                        {node.row ? renderCell(c, node.row) : node.values[c.id] == null ? '' : cellText(c, node.values[c.id])}
                      </td>
                    ))}
                  </tr>
                  {leafDetail && isOpen && d?.status !== 'done' && (
                    <tr>
                      {blanks()}
                      <td className={t.lbl} colSpan={valueCols.length + 1}>
                        {d?.status === 'error' ? tr('Rincian tidak dapat dibaca: {0}', d.message) : tr('Membaca rincian…')}
                      </td>
                    </tr>
                  )}
                  {leafDetail && isOpen && d?.status === 'done' && d.rows.length === 0 && (
                    <tr>
                      {blanks()}
                      <td className={t.lbl} colSpan={valueCols.length + 1}>
                        {tr('Tidak ada rincian.')}
                      </td>
                    </tr>
                  )}
                  {leafDetail &&
                    isOpen &&
                    d?.status === 'done' &&
                    d.rows.map((x, i) => (
                      <tr key={i} className={t.leaf}>
                        {blanks()}
                        <td className={t.lbl}>{String(x.detail ?? '–')}</td>
                        {valueCols.map((c) => (
                          <td key={c.id} style={align(c)}>
                            {x[c.id] == null ? '' : cellText(c, x[c.id])}
                          </td>
                        ))}
                      </tr>
                    ))}
                </Fragment>
              )
            })}
            <tr className={t.grand}>
              {shownLevels.map((c, i) => <td key={c.id} className={t.lbl}>{i === 0 ? tr('Grand Total') : ''}</td>)}
              {detailOpen && <td className={t.lbl} />}
              {valueCols.map((c) => <td key={c.id}>{result.total[c.id] == null ? '' : cellText(c, result.total[c.id])}</td>)}
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  )
}
