import { Suspense } from 'react'
import { NavLink, Outlet } from 'react-router'
import { LoadingState } from '@/components/common/StateView'
import { REPORT_TABS, canOpen } from '@/app/auth/menus'
import { useAuthStore } from '@/stores/authStore'
import { tr } from '@/i18n'

/** Report: Laporan Operasional (layouts saved from Analisis). Laporan DOPIMS has its own menu (/dopims). */
export default function ReportLayout() {
  const user = useAuthStore((st) => st.user)
  const tabs = REPORT_TABS.filter((t) => canOpen(user, t.id))
  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 'var(--gap)' }}>
      <div style={{ display: 'flex', alignItems: 'baseline', gap: 10, flexWrap: 'wrap', padding: '2px 2px 0' }}>
        <h1 className="t-page">{tr('Report')}</h1>
        {tabs.length > 1 && (
          <nav aria-label={tr('Jenis laporan')} style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
            {tabs.map((t) => (
              <NavLink key={t.id} to={t.path} className={({ isActive }) => `btn btn--sm${isActive ? ' btn--primary' : ' btn--ghost'}`}>
                {tr(t.label)}
              </NavLink>
            ))}
          </nav>
        )}
      </div>
      <Suspense fallback={<LoadingState label={tr('Memuat halaman…')} height={300} />}>
        <Outlet />
      </Suspense>
    </div>
  )
}
