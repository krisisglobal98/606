import { tr } from '@/i18n'
import { useAuthStore } from '@/stores/authStore'
import type { Dataset } from '@/types/contracts'

/**
 * Title and message for a dataset the server refused to this user (Analisis and Laporan say the same). With no data
 * access scope on a session opened from DOPIMS, the scope is DOPIMS's to set, so that is where the user is sent.
 */
export function deniedText(access: Dataset['access']): { title: string; message: string } {
  if (access?.code === 'SCOPE_UNRESOLVED') {
    return {
      title: tr('Cakupan akses data belum ditentukan'),
      message: useAuthStore.getState().pimsReturnUrl
        ? tr('Akses data akun Anda mengikuti DOPIMS, dan DOPIMS belum mengirim cakupan data (grup, region, perusahaan, BU, afdeling) akun ini ke DOD. Hubungi admin DOPIMS, lalu buka DOD lagi dari DOPIMS.')
        : access.message ?? tr('Data tidak tersedia untuk cakupan akses Anda.'),
    }
  }
  return { title: tr('Data tidak ditampilkan'), message: access?.message ?? tr('Data tidak tersedia untuk cakupan akses Anda.') }
}
