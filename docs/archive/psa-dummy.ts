/**
 * Dummy data for the Data Profil of kebun PSA, close to a real oil palm estate, October 2026. Only the unit database
 * named by PSA_DUMMY_DB (e.g. dor_apims_psa) is written; the master is only read. Run from server/
 * (docs/VEHICLE_PROFILE_ETL.md):
 *
 *   $env:PSA_DUMMY_DB='dor_apims_psa'; node --env-file=../.env scripts/profile/psa-dummy.ts status
 *   … psa-dummy.ts seed      replaces what this script wrote earlier
 *   … psa-dummy.ts remove
 *
 * PSA_DUMMY_DB has no default on purpose: a unit database may be shared with another DOD installation on the same
 * server, so writing dummy rows into it must be an explicit choice.
 *
 * Sources that APIMS does not have yet live in the schema dod_dummy (material_record, vehicle_asset, vehicle_other_cost).
 * Activity, premium and work order rows go to the real TractionWorkshop tables with the remark below,
 * for the vehicles that have none, and fertilising rows to FieldOperation for the planted blocks without any, so the
 * tabs read them as they will read live data. Rows it did not write are
 * never changed. The same run always gives the same figures.
 */
import pg from 'pg'
import { loadConfig, requireAppDb } from '../../src/config/config.ts'

const TARGET = (process.env.PSA_DUMMY_DB ?? '').trim()
if (!/^[A-Za-z][A-Za-z0-9_]{0,62}$/.test(TARGET)) {
  console.error('Set PSA_DUMMY_DB to the unit database to write the dummy rows into (e.g. dor_apims_psa). No default: see docs/VEHICLE_PROFILE_ETL.md.')
  process.exit(1)
}
const REMARK = 'DUMMY DATA - DOD KENDARAAN'
const TW = '"TractionWorkshop"'
const FO = '"FieldOperation"'
const REMARK_PUPUK = 'DUMMY DATA - DOD PUPUK'
const YEAR = 2026
const MONTH = 10
const DAYS = 31
const PERIODE = `${YEAR}-${String(MONTH).padStart(2, '0')}-01`
const NOW = new Date(Date.UTC(YEAR, MONTH, 0))

// Prices of October 2026, in rupiah.
const SOLAR = 14_500
const OLI = 42_000
const MEKANIK_PER_JAM = 85_000

interface Profile {
  satuan: 'KM' | 'HM'
  /** Usage per working day, working days a month. */
  use: [number, number]
  days: [number, number]
  fuel: [number, number]
  /** Spare parts in rupiah per KM/HM. */
  parts: [number, number]
  /** Chance of a tyre change this month, tyres, price per tyre. */
  ban: [number, number, number]
  price: [number, number]
  lifeMonths: number
  tarif: [number, number]
  service: number
  oilLiter: number
  /** Chance of a breakdown work order this month. */
  wo: number
  pajak: number
  premi: [number, number]
  job: string
  dari: string
  ke: string
}
const KM = { satuan: 'KM' as const, service: 5000, lifeMonths: 96 }
const HM = { satuan: 'HM' as const, service: 250, lifeMonths: 96, pajak: 0, dari: '', ke: '' }
const PROFILE: Record<string, Profile> = {
  'Dump Truck': { ...KM, use: [80, 170], days: [20, 26], fuel: [0.28, 0.38], parts: [250, 600], ban: [0.25, 2, 3_200_000], price: [480e6, 620e6], tarif: [6800, 8200], oilLiter: 18, wo: 0.55, pajak: 450_000, premi: [18_000, 40_000], job: '1205001', dari: 'GUDANG', ke: 'AFDELING' },
  Mobil: { ...KM, use: [60, 140], days: [22, 27], fuel: [0.09, 0.13], parts: [120, 280], ban: [0.08, 2, 1_150_000], price: [290e6, 420e6], tarif: [2800, 3600], oilLiter: 7, wo: 0.2, pajak: 350_000, premi: [10_000, 20_000], job: '1209001', dari: 'KANTOR', ke: 'AFDELING' },
  'Bus Sekolah': { ...KM, use: [55, 90], days: [20, 23], fuel: [0.2, 0.26], parts: [180, 360], ban: [0.1, 2, 2_100_000], price: [380e6, 520e6], tarif: [4200, 5200], oilLiter: 12, wo: 0.3, pajak: 500_000, premi: [12_000, 22_000], job: '1222003', dari: 'PERUMAHAN', ke: 'SEKOLAH' },
  Tractor: { ...HM, use: [5, 8], days: [20, 25], fuel: [6, 8.5], parts: [18_000, 42_000], ban: [0.06, 2, 6_500_000], price: [620e6, 860e6], tarif: [165_000, 205_000], oilLiter: 14, wo: 0.45, premi: [15_000, 30_000], job: '1205001' },
  Excavator: { ...HM, use: [5, 8], days: [18, 24], fuel: [12, 16], parts: [38_000, 78_000], ban: [0, 0, 0], price: [1_350e6, 1_750e6], tarif: [360_000, 440_000], oilLiter: 24, wo: 0.5, premi: [20_000, 35_000], job: '1102001' },
  'Road Grader': { ...HM, use: [4, 7], days: [14, 20], fuel: [12, 15], parts: [42_000, 82_000], ban: [0.05, 2, 12_000_000], price: [2_100e6, 2_600e6], tarif: [420_000, 520_000], oilLiter: 26, wo: 0.35, premi: [20_000, 35_000], job: '1015003' },
  Compactor: { ...HM, use: [4, 7], days: [12, 18], fuel: [8, 10.5], parts: [28_000, 55_000], ban: [0, 0, 0], price: [1_250e6, 1_550e6], tarif: [280_000, 340_000], oilLiter: 18, wo: 0.3, premi: [15_000, 28_000], job: '1015001' },
  'Backhoe Loader': { ...HM, use: [4, 7], days: [16, 22], fuel: [7, 9.5], parts: [26_000, 52_000], ban: [0.05, 2, 7_500_000], price: [980e6, 1_250e6], tarif: [250_000, 310_000], oilLiter: 16, wo: 0.4, premi: [15_000, 30_000], job: '1006001' },
  Genset: { ...HM, use: [8, 14], days: [28, 31], fuel: [5, 12], parts: [3_000, 9_000], ban: [0, 0, 0], price: [180e6, 420e6], tarif: [75_000, 145_000], oilLiter: 14, wo: 0.15, premi: [0, 0], job: '1210001' },
  Waterpump: { ...HM, use: [4, 8], days: [20, 28], fuel: [2.5, 4], parts: [2_500, 6_000], ban: [0, 0, 0], price: [45e6, 95e6], tarif: [32_000, 52_000], oilLiter: 4, wo: 0.12, premi: [0, 0], job: '1102001' },
}
const KELUHAN: Record<'KM' | 'HM', [string, string][]> = {
  KM: [
    ['Rem blong saat bermuatan', 'Kampas rem habis'],
    ['Per daun depan patah', 'Beban berlebih di jalan rusak'],
    ['Mesin overheat', 'Radiator bocor'],
    ['Kopling selip', 'Plat kopling aus'],
    ['Hidrolik bak tidak naik', 'Seal silinder bocor'],
    ['Starter tidak berfungsi', 'Dinamo starter rusak'],
  ],
  HM: [
    ['Selang hidrolik pecah', 'Selang getas karena umur'],
    ['Mesin sulit hidup', 'Filter solar tersumbat'],
    ['Tenaga berkurang', 'Injektor kotor'],
    ['Oli merembes', 'Seal poros aus'],
    ['Aki lemah', 'Aki habis masa pakai'],
  ],
}

/** The same vehicle always draws the same numbers. */
function rng(seed: string) {
  let h = 2166136261
  for (const ch of seed) h = Math.imul(h ^ ch.charCodeAt(0), 16777619)
  return () => {
    h |= 0
    h = (h + 0x6d2b79f5) | 0
    let t = Math.imul(h ^ (h >>> 15), 1 | h)
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296
  }
}
const between = (r: () => number, [a, b]: [number, number]) => a + (b - a) * r()
const round = (v: number, d = 2) => Math.round(v * 10 ** d) / 10 ** d
const hhmm = (h: number) => `${String(Math.floor(h)).padStart(2, '0')}:${String(Math.round((h % 1) * 60) % 60).padStart(2, '0')}`
const day = (d: number) => `${YEAR}-${String(MONTH).padStart(2, '0')}-${String(d).padStart(2, '0')}`

const SCHEMA = `
CREATE SCHEMA IF NOT EXISTS dod_dummy;
COMMENT ON SCHEMA dod_dummy IS 'Data dummy Data Profil DOD. Boleh dihapus; bukan data operasional.';
CREATE TABLE IF NOT EXISTS dod_dummy.material_record (
  id bigserial PRIMARY KEY, doc_no text NOT NULL, trans_date date NOT NULL, businessunit_id bigint, vehicle_id bigint NOT NULL, vehicle_code text NOT NULL,
  material_code text NOT NULL, material_name text NOT NULL, category text NOT NULL CHECK (category IN ('BBM', 'OLI', 'SPAREPART', 'BAN')),
  qty numeric(14,3) NOT NULL, uom text NOT NULL, unit_price numeric(14,2) NOT NULL, total_value numeric(16,2) NOT NULL, gudang text NOT NULL, workorder_no text, meter numeric(14,1));
CREATE INDEX IF NOT EXISTS material_record_vehicle_idx ON dod_dummy.material_record (vehicle_id, trans_date);
CREATE TABLE IF NOT EXISTS dod_dummy.vehicle_other_cost (
  id bigserial PRIMARY KEY, vehicle_id bigint NOT NULL, periode date NOT NULL, kategori text NOT NULL CHECK (kategori IN ('SERVICE_LUAR', 'BENGKEL', 'PAJAK', 'PENYUSUTAN', 'SEWA')),
  nilai numeric(16,2) NOT NULL, keterangan text, UNIQUE (vehicle_id, periode, kategori));
CREATE TABLE IF NOT EXISTS dod_dummy.vehicle_asset (
  vehicle_id bigint PRIMARY KEY, vehicle_code text NOT NULL, satuan text NOT NULL, tanggal_perolehan date NOT NULL, nilai_perolehan numeric(16,2) NOT NULL, nilai_buku numeric(16,2) NOT NULL,
  nilai_buku_per date NOT NULL, umur_ekonomis_bulan integer NOT NULL, tarif_budget numeric(14,2) NOT NULL, bbm_standar numeric(10,4) NOT NULL, interval_service numeric(12,1) NOT NULL, biaya_perbaikan_awal numeric(16,2) NOT NULL);
`

async function removeRows(c: pg.Client) {
  await c.query('DROP SCHEMA IF EXISTS dod_dummy CASCADE')
  const out: Record<string, number> = {}
  for (const t of ['tr_workorderdetailvehicle', 'tr_workorder', 'tr_tractionpremi', 'tr_tractionvehicleactivitydetail', 'tr_tractionvehicleactivity']) out[t] = (await c.query(`DELETE FROM ${TW}.${t} WHERE remark = $1`, [REMARK])).rowCount ?? 0
  for (const t of ['trx_progress_material', 'trx_blockactivity', 'trx_progress_header']) out[t] = (await c.query(`DELETE FROM ${FO}.${t} WHERE remark = $1`, [REMARK_PUPUK])).rowCount ?? 0
  return out
}

/** Copies a template row of a table with some fields replaced, so its required columns stay valid. */
async function cloneInsert(c: pg.Client, table: string, templateId: string, rows: object[], schema = TW) {
  for (let i = 0; i < rows.length; i += 400) {
    await c.query(
      `INSERT INTO ${schema}.${table} SELECT (jsonb_populate_record(NULL::${schema}.${table}, to_jsonb(s) || o)).* FROM (SELECT * FROM ${schema}.${table} WHERE id = $1) s, jsonb_array_elements($2::jsonb) o`,
      [templateId, JSON.stringify(rows.slice(i, i + 400))],
    )
  }
}

async function seed(u: pg.Client, m: pg.Client) {
  const companies = (await m.query<{ id: string }>(`SELECT id::text AS id FROM ms_company WHERE lower("companyAlias") = 'psa' AND NOT is_deleted`)).rows.map((r) => r.id)
  const vehicles = (await m.query<{ id: string; code: string; name: string; bu: string; bu_code: string; company: string; group_id: string; group_name: string; purchased: string | null }>(
    `SELECT v.id::text AS id, v.code, v.name, b.id::text AS bu, b.code AS bu_code, b.company_id::text AS company, g.id::text AS group_id, g.name AS group_name, left(v.date_of_purchase::text, 10) AS purchased
       FROM ms_vehicle v JOIN ms_businessunit b ON b.id = v.businessunit_id JOIN ms_vehiclegroup g ON g.id = v.vehiclegroup_id
      WHERE b.company_id = ANY($1::bigint[]) AND v.is_active AND NOT v.is_deleted ORDER BY v.code`,
    [companies],
  )).rows
  const jobs = new Map((await m.query<{ code: string; id: string; name: string }>(`SELECT code, id::text AS id, name FROM ms_jobcode WHERE code = ANY($1) AND is_active AND NOT is_deleted`, [[...new Set(Object.values(PROFILE).map((p) => p.job))]])).rows.map((j) => [j.code, j]))
  const unknown = [...new Set(vehicles.map((v) => v.group_name).filter((g) => !PROFILE[g]))]
  if (unknown.length) throw new Error(`Kelompok kendaraan tanpa profil: ${unknown.join(', ')}`)

  await u.query('BEGIN')
  try {
    const removed = await removeRows(u)
    await u.query(SCHEMA)
    const existing = new Map((await u.query<{ v: string; used: string; a: string; z: string }>(`SELECT d.vehicle_id::text AS v, sum(d.akhir - d.awal) AS used, min(d.awal) AS a, max(d.akhir) AS z FROM ${TW}.tr_tractionvehicleactivitydetail d WHERE d.is_active AND NOT d.is_deleted GROUP BY 1`)).rows.map((r) => [r.v, r]))
    const tplHeader = (await u.query<{ id: string }>(`SELECT id::text AS id FROM ${TW}.tr_tractionvehicleactivity WHERE remark <> $1 LIMIT 1`, [REMARK])).rows[0]!.id
    const tplDetail = (await u.query<{ id: string; kodetarget: string }>(`SELECT id::text AS id, kodetarget::text AS kodetarget FROM ${TW}.tr_tractionvehicleactivitydetail WHERE remark <> $1 LIMIT 1`, [REMARK])).rows[0]!
    const tplPremi = (await u.query<{ id: string }>(`SELECT id::text AS id FROM ${TW}.tr_tractionpremi WHERE remark <> $1 LIMIT 1`, [REMARK])).rows[0]!.id
    const operators = (await u.query<{ id: string; name: string; nik: string }>(`SELECT DISTINCT operator_id::text AS id, operator_name AS name, operator_nik AS nik FROM ${TW}.tr_tractionpremi WHERE remark <> $1 ORDER BY 1`, [REMARK])).rows

    let nextId = 8_900_000_000_000_000_000n
    const newId = () => String(nextId++)
    const headers: object[] = []
    const details: object[] = []
    const premis: object[] = []
    const material: unknown[][] = []
    const other: unknown[][] = []
    const assets: unknown[][] = []
    const workorders: object[] = []
    const woDetails: object[] = []
    let woNo = 0
    const created = `${day(DAYS)}T17:00:00`
    const base = { remark: REMARK, created_at: created, is_active: true, is_deleted: false, state: null, status: null, updated_at: null, updated_by: null }

    for (const v of vehicles) {
      const p = PROFILE[v.group_name]!
      const r = rng(v.id)
      const company = v.company
      const job = jobs.get(p.job)
      if (!job) throw new Error(`Kode kegiatan ${p.job} tidak ada di ms_jobcode.`)

      // Purchase date: from the master when it is a real date, otherwise drawn. Older units cost less at the time.
      const known = v.purchased && /^\d{4}-\d{2}-\d{2}$/.test(v.purchased) && v.purchased.slice(5, 10) !== '00-00' && Number(v.purchased.slice(0, 4)) > 1990 && !Number.isNaN(Date.parse(v.purchased)) ? v.purchased : null
      const year = known ? Number(known.slice(0, 4)) : 2012 + Math.floor(r() * 12)
      const purchased = known ?? `${year}-${String(1 + Math.floor(r() * 12)).padStart(2, '0')}-15`
      const ageMonths = Math.max(1, (YEAR - Number(purchased.slice(0, 4))) * 12 + MONTH - Number(purchased.slice(5, 7)))
      const perolehan = round(between(r, p.price) * Math.max(0.45, 1 - 0.03 * (YEAR - year)), -5)
      const residu = perolehan * 0.1
      const penyusutan = (perolehan - residu) / p.lifeMonths
      const nilaiBuku = round(Math.max(residu, perolehan - penyusutan * ageMonths), -3)

      // Usage: the recorded activity, or new daily activity for a vehicle without any.
      let used: number
      let meterEnd: number
      const had = existing.get(v.id)
      if (had) {
        used = Number(had.used)
        meterEnd = Number(had.z)
      } else {
        const start = Math.round(ageMonths * between(r, p.use) * between(r, p.days) * 0.6)
        const workDays = Math.round(between(r, p.days))
        const dates = Array.from({ length: DAYS }, (_, i) => i + 1).sort(() => r() - 0.5).slice(0, workDays).sort((a, b) => a - b)
        const op = operators[Math.floor(r() * operators.length)]!
        let meter = start
        used = 0
        const brokenDay = r() < p.wo ? dates[Math.floor(r() * dates.length)] : null
        for (const d of dates) {
          const u1 = round(between(r, p.use), p.satuan === 'KM' ? 0 : 1)
          const opHours = p.satuan === 'KM' ? Math.min(7.5, u1 / 22 + 1.5) : Math.min(u1, 12)
          const broken = d === brokenDay ? round(between(r, [1.5, 4]), 1) : 0
          const hid = newId()
          headers.push({ ...base, id: hid, rkh_type: 'UMUM', activity_header_no: `UM/${YEAR % 100}${MONTH}/${v.code}/${d}`, company_id: company, businessunit_id: v.bu, activity_date: day(d), vehicle_id: v.id, operator_id: op.id, helper_id: '' })
          details.push({
            ...base, id: newId(), activity_header_id: hid, jobcode_id: job.id, vehicle_id: v.id, awal: meter, akhir: round(meter + u1, 1), qty_janjang: 0, qty_kilogram: 0, prestasi: u1, kodetarget: tplDetail.kodetarget,
            trip: p.satuan === 'KM' ? Math.max(1, Math.round(u1 / 35)) : 0, keterangan: job.name, operator_id: op.id, helper_id: '', rkh_reference_no: '', wb_no: '', angkutan_dari: p.dari, angkutan_ke: p.ke,
            jam_mulai: '07:00', jam_selesai: hhmm(7 + opHours + broken), jam_operasi: hhmm(opHours), jam_rusak: hhmm(broken), jam_tersedia: `${Math.ceil(opHours + broken)} Jam 0 Menit`, jam_perjalanan: '00:00', jam_istirahat: '00:00', jam_ganti_oli: '00:00', jam_hujan: '00:00', jam_isi_minyak: '00:00', jam_service: '00:00', jam_terbenam: '00:00', waktu_masuk: '', waktu_keluar: '',
          })
          if (p.premi[1] > 0) {
            const nilai = Math.round(between(r, p.premi) / 1000) * 1000
            premis.push({
              ...base, id: newId(), calculate_date: created, activity_date_from: day(d), activity_date_to: day(d), traksi_date: day(d), vehicleactivity_id: hid, businessunit_id: v.bu, jobcode_id: job.id, jobcode_name: `${job.code} - ${job.name}`,
              vehicle_id: v.id, vehicle_code: v.code, vehicle_name: v.name, vehiclegroup_id: v.group_id, vehiclegroup_name: v.group_name, operator_id: op.id, operator_name: op.name, operator_nik: op.nik, qty_output: u1,
              begin_kmhm: Math.round(meter), end_kmhm: Math.round(meter + u1), total_kmhm: Math.round(u1), basis: 0, lebihbasis: 0, lbrate: 0, totalpremi: nilai, totalpremi_helper: 0, inductionpremi: nilai, deductionpremi: 0, netpremi: nilai, grandtotalpremi: nilai, rumus_text: 'Premi harian dummy', is_posted_costallocation: false, is_posted_payroll: false, is_closed: false,
            })
          }
          meter = round(meter + u1, 1)
          used += u1
        }
        meterEnd = meter
      }
      const meterStart = meterEnd - used

      // Fuel: refills every few working days, adding up to usage x consumption.
      const rate = between(r, p.fuel)
      const liters = used * rate
      const refills = Math.max(2, Math.round(p.satuan === 'KM' ? liters / 120 : liters / 90))
      const addMaterial = (d: number, code: string, name: string, category: string, qty: number, uom: string, price: number, wo: string | null, meter: number) =>
        material.push([`MR/${v.bu_code}/${YEAR}${String(MONTH).padStart(2, '0')}/${String(material.length + 1).padStart(5, '0')}`, day(d), v.bu, v.id, v.code, code, name, category, round(qty, 3), uom, price, Math.round(qty * price), v.bu_code.endsWith('PKS') ? 'GUDANG PKS' : 'GUDANG KEBUN', wo, round(meter, 1)])
      for (let i = 0; i < refills; i++) {
        const d = Math.min(DAYS, 1 + Math.floor(((i + r()) * DAYS) / refills))
        addMaterial(d, 'DMY-BBM-001', 'SOLAR INDUSTRI B40', 'BBM', liters / refills, 'LITER', SOLAR, null, meterStart + (used * d) / DAYS)
      }

      // Work orders: a service when the meter passes the interval, and breakdowns more often on old units.
      const oldFactor = Math.min(1.6, 0.6 + ageMonths / 150)
      const dueService = Math.floor(meterEnd / p.service) > Math.floor(meterStart / p.service)
      const breakdown = r() < p.wo * oldFactor
      const parts = used * between(r, p.parts) * oldFactor
      let bengkel = 0
      let luar = 0
      const openWO = (d: number, task: 'Preventive' | 'Perbaikan', eksternal: boolean, keluhan: string, sebab: string | null) => {
        const nomor = `WO/${v.bu_code}/${YEAR}/${MONTH}/${String(++woNo).padStart(4, '0')}`
        const id = newId()
        workorders.push({ ...base, id, company_id: company, businessunit_id: v.bu, nomor, tanggal: day(d), tanggalmasuk: day(d), kmhmmasuk: round(meterStart + (used * d) / DAYS, 1), jenisworkshop: eksternal ? 'Eksternal' : 'Internal', jenistask: task, deskripsikerusakan: keluhan, keterangan: keluhan, penyebabkerusakan: sebab, tipeunit: v.group_name, created_by: 0 })
        woDetails.push({ ...base, id: newId(), workorder_id: id, vehicle_id: v.id, vehiclegroup_id: v.group_id, vehicle_name: v.name, created_by: 0 })
        return nomor
      }
      if (dueService) {
        const d = 1 + Math.floor(r() * DAYS)
        const wo = openWO(d, 'Preventive', false, `Servis berkala ${p.service.toLocaleString('id-ID')} ${p.satuan}`, null)
        addMaterial(d, 'DMY-OLI-001', 'OLI MESIN SAE 15W-40', 'OLI', p.oilLiter, 'LITER', OLI, wo, meterStart + (used * d) / DAYS)
        addMaterial(d, 'DMY-SPT-001', 'FILTER OLI DAN FILTER SOLAR', 'SPAREPART', 1, 'SET', Math.round(p.oilLiter * 26_000), wo, meterStart + (used * d) / DAYS)
        bengkel += between(r, [2, 4]) * MEKANIK_PER_JAM
      } else {
        addMaterial(1 + Math.floor(r() * DAYS), 'DMY-OLI-001', 'OLI MESIN SAE 15W-40', 'OLI', Math.max(1, Math.round(p.oilLiter * 0.1)), 'LITER', OLI, null, meterEnd)
      }
      if (breakdown) {
        const d = 1 + Math.floor(r() * DAYS)
        const list = KELUHAN[p.satuan]
        const [keluhan, sebab] = list[Math.floor(r() * list.length)]!
        const eksternal = r() < 0.2
        const wo = openWO(d, 'Perbaikan', eksternal, keluhan, sebab)
        addMaterial(d, 'DMY-SPT-002', `SPAREPART PERBAIKAN ${v.group_name.toUpperCase()}`, 'SPAREPART', 1, 'SET', Math.round(parts), wo, meterStart + (used * d) / DAYS)
        if (eksternal) luar += Math.round(between(r, [1_500_000, 6_000_000]) / 50_000) * 50_000
        else bengkel += between(r, [3, 10]) * MEKANIK_PER_JAM
      } else if (parts > 0) {
        addMaterial(1 + Math.floor(r() * DAYS), 'DMY-SPT-003', 'SPAREPART KONSUMSI', 'SPAREPART', 1, 'SET', Math.round(parts * 0.25), null, meterEnd)
      }
      if (p.ban[0] > 0 && r() < p.ban[0]) {
        const d = 1 + Math.floor(r() * DAYS)
        addMaterial(d, 'DMY-BAN-001', `BAN ${v.group_name.toUpperCase()}`, 'BAN', p.ban[1], 'PCS', p.ban[2], null, meterStart + (used * d) / DAYS)
      }

      if (bengkel > 0) other.push([v.id, PERIODE, 'BENGKEL', Math.round(bengkel), 'Upah mekanik bengkel internal'])
      if (luar > 0) other.push([v.id, PERIODE, 'SERVICE_LUAR', luar, 'Perbaikan di bengkel rekanan'])
      if (p.pajak > 0) other.push([v.id, PERIODE, 'PAJAK', p.pajak, 'Beban bulanan STNK, KIR, dan asuransi'])
      if (ageMonths <= p.lifeMonths) other.push([v.id, PERIODE, 'PENYUSUTAN', Math.round(penyusutan), `Garis lurus ${p.lifeMonths} bulan`])

      // Repairs before this month: up to five years at about this unit's level.
      const biayaAwal = Math.round(Math.min(ageMonths, 60) * used * ((p.parts[0] + p.parts[1]) / 2) * 0.55 * oldFactor)
      assets.push([v.id, v.code, p.satuan, purchased, perolehan, nilaiBuku, day(DAYS), p.lifeMonths, Math.round(between(r, p.tarif)), round((p.fuel[0] + p.fuel[1]) / 2, 4), p.service, biayaAwal])
    }

    await cloneInsert(u, 'tr_tractionvehicleactivity', tplHeader, headers)
    await cloneInsert(u, 'tr_tractionvehicleactivitydetail', tplDetail.id, details)
    await cloneInsert(u, 'tr_tractionpremi', tplPremi, premis)
    await u.query(
      `INSERT INTO ${TW}.tr_workorder (id, company_id, businessunit_id, nomor, tanggal, tanggalmasuk, kmhmmasuk, is_active, is_deleted, remark, created_at, created_by, jenisworkshop, jenistask, keterangan, deskripsikerusakan, penyebabkerusakan, tipeunit)
       SELECT id, company_id, businessunit_id, nomor, tanggal, tanggalmasuk, kmhmmasuk, is_active, is_deleted, remark, created_at, created_by, jenisworkshop, jenistask, keterangan, deskripsikerusakan, penyebabkerusakan, tipeunit
         FROM jsonb_to_recordset($1::jsonb) AS x(id bigint, company_id bigint, businessunit_id bigint, nomor text, tanggal date, tanggalmasuk date, kmhmmasuk numeric, is_active boolean, is_deleted boolean, remark varchar, created_at timestamp, created_by bigint, jenisworkshop text, jenistask text, keterangan text, deskripsikerusakan text, penyebabkerusakan text, tipeunit text)`,
      [JSON.stringify(workorders)],
    )
    await u.query(
      `INSERT INTO ${TW}.tr_workorderdetailvehicle (id, workorder_id, vehicle_id, vehiclegroup_id, vehicle_name, is_active, is_deleted, remark, created_at, created_by)
       SELECT id, workorder_id, vehicle_id, vehiclegroup_id, vehicle_name, is_active, is_deleted, remark, created_at, created_by
         FROM jsonb_to_recordset($1::jsonb) AS x(id bigint, workorder_id bigint, vehicle_id bigint, vehiclegroup_id bigint, vehicle_name text, is_active boolean, is_deleted boolean, remark varchar, created_at timestamp, created_by bigint)`,
      [JSON.stringify(woDetails)],
    )
    for (let i = 0; i < material.length; i += 400) {
      const chunk = material.slice(i, i + 400)
      await u.query(`INSERT INTO dod_dummy.material_record (doc_no, trans_date, businessunit_id, vehicle_id, vehicle_code, material_code, material_name, category, qty, uom, unit_price, total_value, gudang, workorder_no, meter) VALUES ${chunk.map((_, n) => `(${Array.from({ length: 15 }, (_, k) => `$${n * 15 + k + 1}`).join(',')})`).join(',')}`, chunk.flat())
    }
    for (const o of other) await u.query('INSERT INTO dod_dummy.vehicle_other_cost (vehicle_id, periode, kategori, nilai, keterangan) VALUES ($1,$2,$3,$4,$5)', o)
    for (const a of assets) await u.query('INSERT INTO dod_dummy.vehicle_asset (vehicle_id, vehicle_code, satuan, tanggal_perolehan, nilai_perolehan, nilai_buku, nilai_buku_per, umur_ekonomis_bulan, tarif_budget, bbm_standar, interval_service, biaya_perbaikan_awal) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)', a)

    // Fertilising of the planted blocks without any this month: real fertilizers of the catalog, doses per palm.
    const planted = (await m.query<{ id: string; code: string; name: string; stand: number; ha: string; status: string; division: string | null; division_name: string | null; bud: string | null }>(
      `SELECT DISTINCT ON (k.id) k.id::text AS id, k.code, k.name, k.total_stand AS stand, k.planted_hectarage AS ha, st.code AS status, k.division_id::text AS division, d.name AS division_name, k.businessunitdivision_id::text AS bud
         FROM ms_block k JOIN ms_businessunit b ON b.id = k.businessunit_id LEFT JOIN ms_status_tanaman st ON st.id = k.statustanaman_id LEFT JOIN ms_division d ON d.id = k.division_id
        WHERE b.company_id = ANY($1::bigint[]) AND k.is_active AND NOT k.is_deleted AND st.code ~ '^(TM|TBM)' AND k.total_stand > 0 ORDER BY k.id`,
      [companies],
    )).rows
    const job = (await m.query<{ id: string; code: string; name: string }>(`SELECT id::text AS id, code, name FROM ms_jobcode WHERE code = '1013002'`)).rows[0]!
    const fertilizers = new Map((await m.query<{ code: string; name: string }>(`SELECT DISTINCT ON (item_category) item_code AS code, item_category AS name FROM mst_material_oracle WHERE item_category IN ('UREA', 'MOP', 'NPK') ORDER BY item_category, item_code`)).rows.map((f) => [f.name, f.code]))
    const hasPupuk = new Set((await u.query<{ b: string }>(`SELECT DISTINCT block_id::text AS b FROM ${FO}.trx_blockactivity a WHERE a.activitycode_name ILIKE '%pupuk%' AND a.remark <> $1`, [REMARK_PUPUK])).rows.map((r) => r.b))
    const tplAct = (await u.query<{ id: string; employee_id: string; name: string; nik: string }>(`SELECT id::text AS id, employee_id::text AS employee_id, name, nik FROM ${FO}.trx_blockactivity WHERE modul_name = 'PERAWATAN' AND remark <> $1 LIMIT 1`, [REMARK_PUPUK])).rows[0]!
    const tplHead = (await u.query<{ id: string }>(`SELECT id::text AS id FROM ${FO}.trx_progress_header WHERE remark <> $1 LIMIT 1`, [REMARK_PUPUK])).rows[0]!.id
    const tplMat = (await u.query<{ id: string }>(`SELECT id::text AS id FROM ${FO}.trx_progress_material WHERE remark <> $1 LIMIT 1`, [REMARK_PUPUK])).rows[0]!.id
    const workers = (await u.query<{ employee_id: string; name: string; nik: string }>(`SELECT DISTINCT ON (employee_id) employee_id::text AS employee_id, name, nik FROM ${FO}.trx_blockactivity WHERE modul_name = 'PERAWATAN' AND remark <> $1 ORDER BY employee_id LIMIT 60`, [REMARK_PUPUK])).rows
    const pupukBase = { remark: REMARK_PUPUK, created_at: created, is_active: true, is_deleted: false, state: null, status: null, updated_at: null, updated_by: null }
    const heads: object[] = []
    const acts: object[] = []
    const mats: object[] = []
    let pupukBlocks = 0
    for (const b of planted) {
      if (hasPupuk.has(b.id)) continue
      const r = rng(`pupuk${b.id}`)
      const tbm = b.status.startsWith('TBM')
      const [kind, dose] = tbm ? ['NPK', between(r, [0.5, 1])] : r() < 0.55 ? ['UREA', between(r, [1, 1.5])] : ['MOP', between(r, [1.25, 2])]
      const item = fertilizers.get(kind!)
      if (!item) continue
      pupukBlocks++
      const d = 1 + Math.floor(r() * DAYS)
      const hid = newId()
      const ha = Number(b.ha)
      heads.push({ ...pupukBase, id: hid, block_id: b.id, transdate: day(d), dosis: round(dose as number), activitycode_id: job.id, transcode: `PRGDMY${b.code}${d}`, transcode_assignment: '', period: YEAR * 100 + MONTH, ...(b.bud ? { businessunitdivision_id: b.bud } : {}) })
      mats.push({ ...pupukBase, id: newId(), progress_header_id: hid, item_code: item, amount: round(b.stand * (dose as number), 1) })
      const hk = Math.max(2, Math.round(ha / 2.5))
      for (let i = 0; i < hk; i++) {
        const w = workers[Math.floor(r() * workers.length)]!
        acts.push({ ...pupukBase, id: newId(), progressheader_id: hid, block_id: b.id, block_name: b.name, activitycode_id: job.id, activitycode_code: job.code, activitycode_name: job.name, modul_name: 'PERAWATAN', transdate: day(d), document_date: day(d), hectare: round(ha / hk), qty: round(ha / hk), dosis: round(dose as number), employee_id: w.employee_id, name: w.name, nik: w.nik, division_id: b.division, division_name: b.division_name, ...(b.bud ? { businessunitdivision_id: b.bud } : {}) })
      }
    }
    await cloneInsert(u, 'trx_progress_header', tplHead, heads, FO)
    await cloneInsert(u, 'trx_blockactivity', tplAct.id, acts, FO)
    await cloneInsert(u, 'trx_progress_material', tplMat, mats, FO)
    await u.query('COMMIT')
    console.log({ pupukBlocks, pupukActivities: acts.length, removedEarlier: removed, vehicles: vehicles.length, headers: headers.length, details: details.length, premi: premis.length, workOrders: workorders.length, material: material.length, otherCosts: other.length, assets: assets.length, date: NOW.toISOString().slice(0, 10) })
  } catch (e) {
    await u.query('ROLLBACK').catch(() => undefined)
    throw e
  }
}

const command = process.argv[2]
const config = loadConfig()
requireAppDb(config)
const c = config.metadataDb
const client = (database: string) => new pg.Client({ host: c.host, port: c.port, database, user: c.user, password: c.password, ssl: c.ssl ? { rejectUnauthorized: false } : false, statement_timeout: 120_000 })
const u = client(TARGET)
const m = client(config.orgMaster?.database ?? 'dor_apims_master')
let code = 0
try {
  await u.connect()
  await m.connect()
  await m.query('SET default_transaction_read_only = on')
  if ((await u.query<{ d: string }>('SELECT current_database() AS d')).rows[0]!.d !== TARGET) throw new Error(`Hanya boleh menulis ke ${TARGET}.`)
  if (command === 'seed') await seed(u, m)
  else if (command === 'remove') {
    await u.query('BEGIN')
    const removed = await removeRows(u)
    await u.query('COMMIT')
    console.log({ removed })
  } else if (command === 'status') {
    const has = (await u.query(`SELECT 1 FROM information_schema.schemata WHERE schema_name = 'dod_dummy'`)).rowCount
    const rows: Record<string, unknown> = {}
    for (const t of ['tr_tractionvehicleactivity', 'tr_tractionvehicleactivitydetail', 'tr_tractionpremi', 'tr_workorder', 'tr_workorderdetailvehicle']) rows[t] = (await u.query(`SELECT count(*) AS n FROM ${TW}.${t} WHERE remark = $1`, [REMARK])).rows[0].n
    for (const t of ['trx_progress_material', 'trx_blockactivity', 'trx_progress_header']) rows[t] = (await u.query(`SELECT count(*) AS n FROM ${FO}.${t} WHERE remark = $1`, [REMARK_PUPUK])).rows[0].n
    if (has) for (const t of ['material_record', 'vehicle_other_cost', 'vehicle_asset']) rows[t] = (await u.query(`SELECT count(*) AS n FROM dod_dummy.${t}`)).rows[0].n
    console.log({ database: TARGET, schemaDummy: !!has, rows })
  } else {
    console.error('Perintah: status | seed | remove')
    code = 1
  }
} catch (e) {
  console.error((e as Error).message)
  code = 1
}
await u.end().catch(() => undefined)
await m.end().catch(() => undefined)
process.exit(code)
