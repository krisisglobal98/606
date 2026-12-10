import { useMemo, useState, type ReactNode } from 'react'
import { ChevronsDownUp, ChevronsUpDown } from 'lucide-react'
import { Button } from '@/components/common/Button'
import type { DopimsColumn, DopimsResult, DopimsRow } from '@/services/report/dopimsReportService'
import { formatNumber } from '@/utils/format'
import { buildDrill, cellText, visibleNodes } from './dopimsMeta'
import t from '@/pages/Analysis/ResultTable.module.css'
import { tr } from '@/i18n'

/**
 * Drilldown table of a DOPIMS report, in the manner of the DOD Analisis table: one label column per level
 * (e.g. Afdeling → Blok → Tanggal), +/− on each group, "buka satu level" per click, and the grand total at the bottom.
 * Group numbers are recomputed from their rows (ratios from their parts); the first level and the grand total use the
 * server's own totals, which count a harvester once per day.
 */
export function DrillTable({ result, renderCell }: { result: DopimsResult; renderCell: (c: DopimsColumn, row: DopimsRow) => ReactNode }) {
  const drill = useMemo(() => result.drill ?? [], [result.drill])
  const levelCols = drill.map((id) => result.columns.find((c) => c.id === id)).filter((c): c is DopimsColumn => !!c)
  const valueCols = useMemo(() => result.columns.filter((c) => !drill.includes(c.id)), [result.columns, drill])
  const exact = useMemo(() => Object.fromEntries((result.groups ?? []).map((g) => [g.key, g.total])), [result.groups])
  const tree = useMemo(() => buildDrill(result.columns, result.rows, drill, drill[0] === 'afdeling' ? exact : undefined), [result.columns, result.rows, drill, exact])
  const [open, setOpen] = useState<Set<string>>(new Set())
  const rows = visibleNodes(tree, open)
  const deepestOpen = rows.reduce((d, r) => (r.open ? Math.max(d, r.node.level + 1) : d), 0)
  // Hierarchy columns appear as their level is opened (as in Analisis): no empty Blok/Tanggal columns at the start.
  const shownLevels = levelCols.slice(0, deepestOpen + 1)

  const toggle = (key: string) =>
    setOpen((o) => {
      const n = new Set(o)
      if (n.has(key)) n.delete(key)
      else n.add(key)
      return n
    })
  // One level per click (as Expand All in Analisis): the shallowest level that still has closed groups opens.
  const closedLevel = rows.reduce((d, r) => (r.node.children.length && !r.open ? Math.min(d, r.node.level) : d), Infinity)
  const expandLevel = () =>
    setOpen((o) => {
      const n = new Set(o)
      for (const r of rows) if (r.node.children.length && r.node.level === closedLevel) n.add(r.node.key)
      return n
    })

  return (
    <div>
      <div style={{ display: 'flex', gap: 6, alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', marginBottom: 8 }}>
        <span className="t-meta">
          {tr('{0} {1} · klik + untuk membuka {2}', formatNumber(tree.length), levelCols[0]?.label ?? '', levelCols.slice(1).map((c) => c.label).join(' → '))}
        </span>
        <span style={{ display: 'flex', gap: 6 }}>
          <Button size="sm" icon={<ChevronsUpDown size={14} />} onClick={expandLevel} disabled={closedLevel === Infinity}>
            {tr('Buka satu level')}
          </Button>
          <Button size="sm" icon={<ChevronsDownUp size={14} />} onClick={() => setOpen(new Set())} disabled={!open.size}>
            {tr('Tutup semua')}
          </Button>
        </span>
      </div>
      <div className={t.wrap} style={{ maxHeight: '64vh' }}>
        <table className={t.pv}>
          <caption className="sr-only">{result.report.name}</caption>
          <thead>
            <tr>
              {shownLevels.map((c) => <th key={c.id} className={t.dimTh}>{c.label}</th>)}
              {valueCols.map((c) => (
                <th key={c.id} style={c.type === 'text' || c.type === 'date' ? { textAlign: 'left' } : undefined}>
                  {c.label}
                  {c.unit && <small>{c.unit}</small>}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {rows.map(({ node, open: isOpen }) => (
              <tr key={node.key} className={node.row ? t.leaf : undefined}>
                {shownLevels.map((c, i) => (
                  <td key={c.id} className={`${t.lbl}${i !== node.level ? ` ${t.e}` : ''}`}>
                    {i === node.level && (
                      <>
                        {node.children.length > 0 && (
                          <button type="button" className={t.tg} onClick={() => toggle(node.key)} aria-expanded={isOpen} aria-label={`${isOpen ? tr('Ciutkan') : tr('Buka')} ${node.label}`}>
                            {isOpen ? tr('−') : tr('+')}
                          </button>
                        )}
                        {node.label}
                      </>
                    )}
                  </td>
                ))}
                {valueCols.map((c) => (
                  <td key={c.id} style={c.type === 'text' || c.type === 'date' ? { textAlign: 'left' } : undefined}>
                    {node.row ? renderCell(c, node.row) : node.values[c.id] == null ? '' : cellText(c, node.values[c.id])}
                  </td>
                ))}
              </tr>
            ))}
            <tr className={t.grand}>
              {shownLevels.map((c, i) => <td key={c.id} className={t.lbl}>{i === 0 ? tr('Grand Total') : ''}</td>)}
              {valueCols.map((c) => <td key={c.id}>{result.total[c.id] == null ? '' : cellText(c, result.total[c.id])}</td>)}
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  )
}
