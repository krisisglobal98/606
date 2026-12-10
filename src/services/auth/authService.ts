import { request, requestJson } from '@/services/api/apiClient'
import { AuthSessionSchema, SsoSessionSchema, UserSchema, type AuthSession, type LoginRequest, type SsoSession, type User } from '@/types/contracts'

export const authService = {
  login: (body: LoginRequest): Promise<AuthSession> =>
    request('/auth/login', { method: 'POST', body, schema: AuthSessionSchema, public: true }),
  /** Sign-in from DOPIMS: trades the one-time ticket of /sso/pims for a session. */
  ssoRedeem: (body: { ticket: string; takeOver?: boolean }): Promise<SsoSession> =>
    request('/auth/sso/pims/redeem', { method: 'POST', body, schema: SsoSessionSchema, public: true, silent: true }),
  me: (): Promise<User> => request('/auth/me', { schema: UserSchema, silent: true }),
  changePassword: (body: { currentPassword: string; newPassword: string }): Promise<{ otherSessionsEnded: number }> =>
    requestJson('/auth/password', { method: 'POST', body, silent: true }),
  logout: (): Promise<void> => request('/auth/logout', { method: 'POST', public: true }).then(() => undefined),
}
