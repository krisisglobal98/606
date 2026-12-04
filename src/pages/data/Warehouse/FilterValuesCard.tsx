/**
 * Filter values master of a dataset (Data › Set Data › dataset, admin/analyst): the dropdown values of its filter
 * fields, built from the source once (after a save, every night at 02:00, or here) and read from DOD's database when
 * a dropdown opens. Until it is built for the current version of the dataset, dropdowns read the source.
 */
import { useEffect, useState } from 'react'
import { ListFilter, RotateCw } from 'lucide-react'
import { Button } from '@/components/common/Button'
import { Card } from '@/components/common/Card'
import { ErrorState, Skeleton } from '@/components/common/StateView'
import { useResource } from '@/hooks/useResource'
import { ApiError } from '@/services/api/apiClient'
import { dataWarehouseService } from '@/services/warehouse/dataWarehouseService'
import { toast } from '@/stores/uiStore'
import type { WhDataset } from '@/types/warehouse'
import { formatDateTime, formatNumber } from '@/utils/format'
import { tr } from '@/i18n'

export function FilterValuesCard({ d }: { d: WhDataset }) {
  const [nonce, setNonce] = useState(0)
  const [busy, setBusy] = useState(false)
  const res = useResource((signal) => dataWarehouseService.getFilterValues(d.id, signal), `${d.id}|${d.updatedAt}|fv#${nonce}`)
  const info = res.data
  const building = info?.status?.status === 'building'
  // While a build runs, the state is read again every few seconds.
  useEffect(() => {
    if (!building) return
    const t = setTimeout(() => setNonce((n) => n + 1), 4000)
    return () => clearTimeout(t)
  }, [building, nonce])
  const rebuild = async () => {
    setBusy(true)
    try {
      await dataWarehouseService.rebuildFilterValues(d.id)
      toast(tr('Nilai filter sedang dibangun ulang dari sumber.'), 'success')
      setTimeout(() => setNonce((n) => n + 1), 1500)
    } catch (e) {
      toast(e instanceof ApiError ? e.message : tr('Nilai filter gagal dibangun ulang.'), 'error')
    } finally {
      setBusy(false)
    }
  }
  const st = info?.status
  const state = !st
    ? tr('Belum dibangun: dropdown filter membaca sumber langsung (lebih lambat).')
    : st.status === 'building'
      ? tr('Sedang dibangun dari sumber…')
      : st.status === 'failed'
        ? tr('Gagal dibangun ({0}); dropdown membaca sumber langsung. Coba bangun ulang.', st.errorCode ?? '-')
        : info?.current
          ? tr('Siap: dropdown filter membaca daftar ini.')
          : tr('Dataset sudah diubah sesudahnya: dropdown membaca sumber langsung sampai dibangun ulang.')
  return (
    <Card
      title={<span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}><ListFilter size={15} aria-hidden />{tr('Nilai filter')}</span>}
      subtitle={tr('Daftar nilai dropdown filter, dibangun dari sumber setelah dataset disimpan, setiap malam pukul 02.00, atau dari tombol ini.')}
      actions={
        <Button size="sm" icon={<RotateCw size={14} className={building ? 'spin' : undefined} aria-hidden />} onClick={() => void rebuild()} loading={busy} disabled={building}>
          {tr('Bangun ulang nilai filter')}
        </Button>
      }
    >
      {res.status === 'error' && !info ? (
        <ErrorState message={res.error ?? ''} onRetry={() => setNonce((n) => n + 1)} />
      ) : !info ? (
        <Skeleton h={48} />
      ) : (
        <div role="status" aria-live="polite">
          <p style={{ margin: 0 }}>{state}</p>
          {st && st.status !== 'building' && (
            <p className="t-meta" style={{ margin: '4px 0 0' }}>
              {tr('Terakhir {0} · {1} baris · {2} detik · field: {3}', formatDateTime(st.builtAt), formatNumber(st.rowCount ?? 0), formatNumber((st.durationMs ?? 0) / 1000, 1), (info.fields.length ? info.fields : st.fields).join(', ') || '-')}
            </p>
          )}
        </div>
      )}
    </Card>
  )
}
