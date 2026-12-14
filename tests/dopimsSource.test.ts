import assert from 'node:assert/strict'
import { test } from 'node:test'
import { sourceCsv, sourceFile, sourceHtml, sourceNote, sourceSheet } from '@/pages/report/Dopims/dopimsSource'

const dod = { id: 'dod', label: 'Server DOD', official: true, note: null }
const dev = { id: 'timdev', label: 'DOPIMS Tim Dev', official: false, note: 'Data uji – bukan angka resmi' }

test('sumber data: Server DOD unchanged; Tim Dev labelled everywhere', () => {
  assert.equal(sourceNote(dod), null)
  assert.equal(sourceNote(undefined), null)
  assert.equal(sourceNote(dev), 'Sumber: DOPIMS Tim Dev – Data uji – bukan angka resmi')
  assert.equal(sourceFile('panen_SAM-1_2026-11-01.csv', dod), 'panen_SAM-1_2026-11-01.csv')
  assert.equal(sourceFile('panen_SAM-1_2026-11-01.csv', dev), 'panen_SAM-1_2026-11-01_DOPIMS-Tim-Dev_DATA-UJI.csv')
  assert.equal(sourceCsv('a\r\n', dod), 'a\r\n')
  assert.ok(sourceCsv('a\r\n', dev).startsWith('"Sumber: DOPIMS Tim Dev'))
  const html = sourceHtml('<html><body class="x"><table></table></body></html>', dev)
  assert.match(html, /<body class="x"><div [^>]*>Sumber: DOPIMS Tim Dev/)
  const sh = { rows: [[{ v: 'A', header: true }]], headRows: 1, widths: [10], page: { footer: '&RPage &P of &N' } }
  assert.equal(sourceSheet(sh, dod), sh)
  const t = sourceSheet(sh, dev)
  assert.deepEqual([t.rows.length, t.headRows, t.rows[0]![0]!.v, t.widths], [2, 2, sourceNote(dev), [10]])
  assert.ok(t.page!.footer!.startsWith('Sumber: DOPIMS Tim Dev') && t.page!.footer!.endsWith('&RPage &P of &N'))
})
