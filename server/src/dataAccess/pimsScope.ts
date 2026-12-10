/**
 * DOPIMS scope → DOD data access assignments (docs/SSO_DOPIMS.md, "Akses data ikut DOPIMS").
 * Pure: no database, no clock (tested in test/pimsScope.test.ts).
 *
 * A DOPIMS user's scope is the rows of ms_user_detail, sent by DOPIMS ValidateSession as `access`. Each row is
 * one grant, rows are a union, exactly like DOD assignments. Both systems use the same PIMS organization ids, so a
 * row becomes one DOD assignment at the DEEPEST level the row names (a deeper level always lies inside the levels
 * above it):
 *
 *   division_code + businessunit → Divisi (BU, division)     companies → Perusahaan
 *   rayon + businessunit         → Rayon (BU, rayon)         is_gmk + gmkcode → GMK
 *   businessunit                 → Unit Operasional          regioncode → Region      groupcode → Group
 *   groupcode "ALL" with nothing deeper → every active group (all data under a group)
 *
 * Fail-closed: a row whose ids are unknown or inactive in the PIMS master, or whose levels contradict each other
 * (BU outside the company, company outside the group or region, GMK of another group), grants nothing and is
 * reported. DOD never widens a row: a contradicting row is empty in DOPIMS too (DOPIMS intersects the levels).
 */
import { z } from 'zod'
import type { Level, OrgKind, OrgLevel, OrgSnapshot, ScopeRules } from './scope.ts'

const Field = z
  .union([z.string(), z.number()])
  .nullish()
  .transform((v) => (v === null || v === undefined ? null : String(v).trim() || null))

/** One ms_user_detail row as DOPIMS sends it (ids as stored; "ALL" allowed for group and region). */
export const PimsScopeRow = z
  .object({
    groupcode: Field,
    regioncode: Field,
    company: Field,
    businessunit: Field,
    rayon: Field,
    division_code: Field,
    is_gmk: z.boolean().nullish(),
    gmkcode: Field,
  })
  .passthrough()
export type PimsScopeRow = z.infer<typeof PimsScopeRow>

export interface PimsAssignment {
  level: Level
  orgLevel: OrgLevel
  orgKind: OrgKind
  orgId: string
  subKind: 'ms_rayon' | 'ms_division' | null
  subId: string | null
}

export interface PimsSkip {
  /** Index of the row in `access` (0-based). */
  row: number
  code: 'ROW_EMPTY' | 'INVALID_ID' | 'ORG_NOT_FOUND' | 'ORG_MISMATCH'
  message: string
}

const ALL = 'ALL'
const isId = (v: string | null): v is string => !!v && /^\d{1,20}$/.test(v)

/**
 * `rules`: DOD reads Region from ms_region (then a Region assignment) or from the SO tree; in the latter case a
 * DOPIMS region (an ms_region id) becomes its companies, the same set DOPIMS derives (ms_company.region_id). A GMK
 * outside DOD_ORG_GMK_HEADER_IDS becomes the Business Units of that GMK (the DOD GMK level accepts only listed ones).
 */
export function mapPimsScope(rows: PimsScopeRow[], s: OrgSnapshot, rules: Pick<ScopeRules, 'regionSource' | 'gmkHeaderIds'>): { assignments: PimsAssignment[]; skipped: PimsSkip[] } {
  const out = new Map<string, PimsAssignment>()
  const skipped: PimsSkip[] = []
  const add = (a: PimsAssignment) => out.set(JSON.stringify([a.level, a.orgKind, a.orgId, a.subKind, a.subId]), a)

  rows.forEach((r, row) => {
    const skip = (code: PimsSkip['code'], message: string) => skipped.push({ row, code, message })
    const group = r.groupcode?.toUpperCase() === ALL ? ALL : r.groupcode
    const region = r.regioncode?.toUpperCase() === ALL ? ALL : r.regioncode
    const gmk = r.is_gmk ? r.gmkcode : null
    const named = { group, region, company: r.company, businessunit: r.businessunit, rayon: r.rayon, division: r.division_code, gmk }
    // Every id the row names must be a PIMS id (group/region may also be ALL).
    for (const [k, v] of Object.entries(named)) {
      if (v === null || ((k === 'group' || k === 'region') && v === ALL)) continue
      if (!isId(v)) return skip('INVALID_ID', `Isian ${k} "${String(v).slice(0, 40)}" bukan id PIMS.`)
    }
    const bu = r.businessunit ? s.units.get(r.businessunit) : undefined
    if (r.businessunit && !bu) return skip('ORG_NOT_FOUND', `Unit Operasional ${r.businessunit} tidak ada atau tidak aktif di master PIMS.`)
    const companyId = r.company ?? bu?.companyId ?? null
    const company = companyId ? s.companies.get(companyId) : undefined
    if (r.company && !company) return skip('ORG_NOT_FOUND', `Perusahaan ${r.company} tidak ada atau tidak aktif di master PIMS.`)
    if (bu && r.company && bu.companyId !== r.company) return skip('ORG_MISMATCH', `Unit Operasional ${r.businessunit} bukan bagian dari perusahaan ${r.company}.`)
    if (group && group !== ALL) {
      if (!s.groups.has(group)) return skip('ORG_NOT_FOUND', `Group ${group} tidak ada atau tidak aktif di master PIMS.`)
      if (company && company.groupId !== group) return skip('ORG_MISMATCH', `Perusahaan ${company.id} bukan bagian dari group ${group}.`)
    }
    if (region && region !== ALL) {
      const reg = s.regions.get(region)
      if (!reg) return skip('ORG_NOT_FOUND', `Region ${region} tidak ada atau tidak aktif di master PIMS.`)
      if (company && company.regionId !== region) return skip('ORG_MISMATCH', `Perusahaan ${company.id} bukan bagian dari region ${region}.`)
      if (group && group !== ALL && reg.groupId && reg.groupId !== group) return skip('ORG_MISMATCH', `Region ${region} bukan bagian dari group ${group}.`)
    }
    if (gmk) {
      const g = s.gmks.get(gmk)
      if (!g) return skip('ORG_NOT_FOUND', `GMK ${gmk} tidak ada atau tidak aktif di master PIMS.`)
      if (group && group !== ALL && g.groupId && g.groupId !== group) return skip('ORG_MISMATCH', `GMK ${gmk} bukan bagian dari group ${group}.`)
    }

    const unit = (level: Level, subKind: PimsAssignment['subKind'], subId: string | null): PimsAssignment => ({ level, orgLevel: 'BUSINESS_UNIT', orgKind: 'ms_businessunit', orgId: r.businessunit!, subKind, subId })
    if (r.division_code && r.businessunit) return add(unit('DIVISION', 'ms_division', r.division_code))
    if (r.rayon && r.businessunit) return add(unit('RAYON', 'ms_rayon', r.rayon))
    if (r.businessunit) return add(unit('BUSINESS_UNIT', null, null))
    if (r.division_code || r.rayon) return skip('ORG_MISMATCH', 'Rayon/Divisi tanpa Unit Operasional induk tidak dapat dipetakan.')
    if (r.company) return add({ level: 'COMPANY', orgLevel: 'COMPANY', orgKind: 'ms_company', orgId: r.company, subKind: null, subId: null })
    if (gmk) {
      if (rules.gmkHeaderIds.has(gmk)) return add({ level: 'GMK', orgLevel: 'GMK', orgKind: 'ms_gmk_header', orgId: gmk, subKind: null, subId: null })
      const units = [...s.gmks.get(gmk)!.unitIds].filter((u) => s.units.has(u)).sort()
      if (!units.length) return skip('ORG_NOT_FOUND', `GMK ${gmk} tidak memiliki Unit Operasional aktif di master PIMS.`)
      for (const id of units) add({ level: 'BUSINESS_UNIT', orgLevel: 'BUSINESS_UNIT', orgKind: 'ms_businessunit', orgId: id, subKind: null, subId: null })
      return
    }
    if (region && region !== ALL) {
      if (rules.regionSource === 'ms_region') return add({ level: 'REGION', orgLevel: 'REGION', orgKind: 'ms_region', orgId: region, subKind: null, subId: null })
      const cs = [...s.companies.values()].filter((c) => c.regionId === region).map((c) => c.id).sort()
      if (!cs.length) return skip('ORG_NOT_FOUND', `Region ${region} tidak memiliki perusahaan aktif di master PIMS.`)
      for (const id of cs) add({ level: 'COMPANY', orgLevel: 'COMPANY', orgKind: 'ms_company', orgId: id, subKind: null, subId: null })
      return
    }
    if (group && group !== ALL) return add({ level: 'GROUP', orgLevel: 'GROUP', orgKind: 'ms_group', orgId: group, subKind: null, subId: null })
    if (group === ALL) {
      for (const id of [...s.groups.keys()].sort()) add({ level: 'GROUP', orgLevel: 'GROUP', orgKind: 'ms_group', orgId: id, subKind: null, subId: null })
      return
    }
    skip('ROW_EMPTY', 'Baris cakupan tanpa group, region, perusahaan atau unit.')
  })
  return { assignments: [...out.values()], skipped }
}
