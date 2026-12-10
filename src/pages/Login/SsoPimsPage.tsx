/**
 * Sign-in from DOPIMS, browser side (docs/SSO_DOPIMS.md). DOPIMS sends the person here with a one-time ticket
 * (/sso/pims?ticket=…); the ticket is taken out of the address bar at once, then traded for a DOD session.
 * Every refusal says why and offers the way out: sign the other session out (one device, one user), go back to
 * DOPIMS, or sign in with a DOD account.
 */
import { useEffect, useRef, useState } from 'react'
import { useNavigate } from 'react-router'
import { AlertCircle, ArrowLeft, LogIn } from 'lucide-react'
import { allowedLanding } from '@/app/auth/menuAccess'
import { Logo } from '@/app/layout/Logo'
import { Button } from '@/components/common/Button'
import { tr } from '@/i18n'
import { ApiError } from '@/services/api/apiClient'
import { useAuthStore } from '@/stores/authStore'
import { useUiStore } from '@/stores/uiStore'
import s from './LoginPage.module.css'

/** The ticket of the current address (pure: React may call a state initializer twice). */
const readTicket = (): string | null => new URL(window.location.href).searchParams.get('ticket')

/** Takes the ticket out of the address bar and the history entry; the address keeps only /sso/pims. */
function dropTicketFromAddress() {
  const url = new URL(window.location.href)
  if (url.searchParams.has('ticket')) window.history.replaceState(window.history.state, '', url.pathname)
}

/** Only an http(s) address is offered as the way back to DOPIMS. */
const safeReturn = (u: unknown): string | null => (typeof u === 'string' && /^https?:\/\//i.test(u) ? u : null)

export default function SsoPimsPage() {
  const redeem = useAuthStore((st) => st.ssoRedeem)
  const landing = useUiStore((st) => st.settings.landingPage)
  const navigate = useNavigate()
  const [ticket] = useState(readTicket)
  const [error, setError] = useState<string | null>(ticket ? null : tr('Tautan masuk dari DOPIMS tidak lengkap. Buka lagi DOD dari menu DOPIMS.'))
  const [inUse, setInUse] = useState<'DEVICE_IN_USE' | 'ACCOUNT_IN_USE' | null>(null)
  const [returnUrl, setReturnUrl] = useState<string | null>(null)
  const [loading, setLoading] = useState(!!ticket)
  const started = useRef(false)

  const run = async (takeOver: boolean) => {
    if (!ticket) return
    setLoading(true)
    setError(null)
    try {
      const user = await redeem(ticket, takeOver)
      navigate(allowedLanding(user, landing), { replace: true })
    } catch (err) {
      const e = err instanceof ApiError ? err : null
      setError(e ? e.message : tr('Tidak dapat masuk. Coba lagi.'))
      setInUse(e && (e.code === 'DEVICE_IN_USE' || e.code === 'ACCOUNT_IN_USE') ? e.code : null)
      setReturnUrl(safeReturn((e?.details as { returnUrl?: unknown } | undefined)?.returnUrl))
      setLoading(false)
    }
  }

  useEffect(() => {
    dropTicketFromAddress()
    // Once, also under React's double effect in development: a ticket is spent by its first successful use.
    if (started.current || !ticket) return
    started.current = true
    void run(false)
    // eslint-disable-next-line react-hooks/exhaustive-deps -- runs once for the ticket of this page load
  }, [])

  return (
    <div className={s.page}>
      <div className={s.wrap}>
        <div className={s.brand}>
          <Logo variant="full" size={64} alt="DOD" />
          <div>
            <b>Daily Operation Discovery</b>
            <span>{tr('Analisis data operasional harian')}</span>
          </div>
        </div>

        <div className={`card ${s.card}`} aria-labelledby="sso-title" aria-busy={loading}>
          <div className={s.head}>
            <h1 id="sso-title" className="t-page">
              {tr('Masuk dari DOPIMS')}
            </h1>
            <p className="t-meta">{loading ? tr('Memeriksa akun DOPIMS Anda…') : tr('DOD membuka sesi untuk akun DOPIMS Anda; akunnya dibuat otomatis saat pertama kali masuk.')}</p>
          </div>

          {error && (
            <div className={s.alert} role="alert">
              <AlertCircle size={16} aria-hidden />
              <span>{error}</span>
            </div>
          )}
          {inUse && (
            <Button type="button" variant="outline" block onClick={() => void run(true)} disabled={loading}>
              {inUse === 'DEVICE_IN_USE' ? tr('Keluarkan akun tersebut dan masuk') : tr('Keluarkan dari perangkat lain dan masuk')}
            </Button>
          )}
          {!loading && error && (
            <>
              {returnUrl && (
                <Button type="button" variant="primary" block icon={<ArrowLeft size={16} aria-hidden />} onClick={() => window.location.assign(returnUrl)}>
                  {tr('Kembali ke DOPIMS')}
                </Button>
              )}
              <Button type="button" variant="ghost" block icon={<LogIn size={16} aria-hidden />} onClick={() => navigate('/login', { replace: true })}>
                {tr('Masuk dengan akun DOD')}
              </Button>
            </>
          )}
        </div>
      </div>
    </div>
  )
}
