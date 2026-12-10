import { create } from 'zustand'
import { persist } from 'zustand/middleware'
import { ApiError, configureApiClient } from '@/services/api/apiClient'
import { authService } from '@/services/auth/authService'
import { resetSessionCaches } from '@/services/session/sessionCaches'
import type { LoginRequest, User } from '@/types/contracts'
import { AUTH_KEY, deviceHolder, deviceInUseMessage, readStoredSession } from './deviceSession'

interface AuthState {
  token: string | null
  expiresAt: string | null
  user: User | null
  /** The DOPIMS page to go back to, when this session was opened from DOPIMS (null otherwise). */
  pimsReturnUrl: string | null
  login: (req: LoginRequest) => Promise<User>
  /** Sign-in from DOPIMS with the one-time ticket of /sso/pims (same one-device rules and takeOver as login). */
  ssoRedeem: (ticket: string, takeOver?: boolean) => Promise<User>
  logout: () => Promise<void>
  /** Reloads the signed-in user (role, menu permissions) from the server. */
  refresh: () => Promise<void>
  clear: () => void
}

export const useAuthStore = create<AuthState>()(
  persist(
    (set, get) => ({
      token: null,
      expiresAt: null,
      user: null,
      pimsReturnUrl: null,
      login: async (req) => {
        // One device, one user: another user signed in on this browser (e.g. in another tab) must sign out first;
        // with takeOver they are signed out here. The server checks the other browsers of the device.
        const holder = deviceHolder(readStoredSession(localStorage.getItem(AUTH_KEY)), req.username)
        if (holder && !req.takeOver) throw new ApiError(409, 'DEVICE_IN_USE', deviceInUseMessage(holder))
        if (holder) {
          await useAuthStore.persist.rehydrate()
          await get().logout()
        }
        const s = await authService.login(req)
        set({ token: s.token, expiresAt: s.expiresAt, user: s.user, pimsReturnUrl: null })
        return s.user
      },
      ssoRedeem: async (ticket, takeOver) => {
        // The account is known only once the ticket is redeemed: the server refuses (DEVICE_IN_USE) while another
        // user holds this device. With takeOver, a session still held in this browser is signed out first.
        if (takeOver && get().token) {
          await useAuthStore.persist.rehydrate()
          await get().logout()
        }
        const s = await authService.ssoRedeem({ ticket, ...(takeOver ? { takeOver } : {}) })
        set({ token: s.token, expiresAt: s.expiresAt, user: s.user, pimsReturnUrl: s.returnUrl })
        return s.user
      },
      logout: async () => {
        try {
          if (get().token) await authService.logout()
        } finally {
          get().clear()
        }
      },
      refresh: async () => {
        if (!get().token) return
        const user = await authService.me()
        if (get().token) set({ user })
      },
      clear: () => set({ token: null, expiresAt: null, user: null, pimsReturnUrl: null }),
    }),
    { name: AUTH_KEY, partialize: (s) => ({ token: s.token, expiresAt: s.expiresAt, user: s.user, pimsReturnUrl: s.pimsReturnUrl }) },
  ),
)

// Caches of what the signed-in user may see are dropped on every change of session or user.
useAuthStore.subscribe((s, prev) => {
  if (s.token !== prev.token || s.user?.id !== prev.user?.id) resetSessionCaches()
})

export const isSessionValid = (s: Pick<AuthState, 'token' | 'expiresAt'>) =>
  !!s.token && !!s.expiresAt && new Date(s.expiresAt).getTime() > Date.now()

/** Why this tab was signed out by the server (a sign-in on another device), shown once on the sign-in page. */
export const SIGNED_OUT_REASON_KEY = 'dod.signedOutReason'

configureApiClient({
  getToken: () => useAuthStore.getState().token,
  onUnauthorized: (e) => {
    if (e.code === 'SESSION_TAKEN_OVER') sessionStorage.setItem(SIGNED_OUT_REASON_KEY, e.message)
    useAuthStore.getState().clear()
  },
})
