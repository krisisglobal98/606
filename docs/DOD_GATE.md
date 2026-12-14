# dod-gate: Laporan DOPIMS

dod-gate is a small Go service (`gate/`). It reads the DOPIMS PT databases for the **Laporan DOPIMS** page in DOD
(its own menu, Laporan DOPIMS, at /dopims). It reads them in real time and only reads. It adds nothing to the DOPIMS databases:
no views, no tables, no functions. The indexes and GRANTs it uses are created by the DOPIMS team (see
`docs/sql/dod_gate/`).

```
Browser ──▶ IIS :8100 ──▶ DOD API 127.0.0.1:8181 ──▶ dod-gate 127.0.0.1:8182 ──▶ PostgreSQL DOPIMS
                          (session, menu, data scope,      (X-DOD-Gate-Key,          dor_apims_master + dor_apims_<pt>
                           query log)                       read-only transactions)
```

- The browser never talks to dod-gate directly. The DOD API checks the sign-in, the `dopims` menu and the
  user's data scope before it calls the gate.
- The gate:
  - listens on loopback only;
  - requires the `X-DOD-Gate-Key` header, which must equal `DOD_GATE_KEY` in both config files;
  - refuses any listen address that is not loopback.

## Data rules (owner decisions, 10 Dec 2026)

| Rule | Detail |
|---|---|
| **Read only** | Every query runs in a `READ ONLY` transaction with a `statement_timeout` (default 30 s) and a `lock_timeout` (2 s). The connection opens with `default_transaction_read_only=on` and `application_name=dod-gate`. |
| **One BU per report** | Routing goes BU → `ms_businessunit.company_id` → `ms_company."companyAlias"` → database `dor_apims_<alias>`. If the database does not exist, the BU is refused (`BU_UNAVAILABLE`). `ms_tenant` is not read. |
| **Afdeling** | Filtered by `businessunitdivision_id` (all `ms_businessunitdivision` rows of the BU). |
| **Data scope** | **Whole BU:** all afdeling.<br>**Division grants:** only those afdeling.<br>**Rayon or ownership only:** refused with an explanation (fail-closed). |
| **Period** | At most 92 days per run. Restan looks back 14 days. |
| **DOPIMS results are not recomputed** | Premi, payroll, PPh and HK are read as DOPIMS stores them. |
| **Personal data** | Workers are shown by NIK and name. Wages per employee may be shown (owner, 11 Dec 2026). Owner, 11 Dec 2026 (later): no employee data is closed; identity numbers (NPWP, KTP) are read only by the reports that need them (Monitoring PPh 21, eBupot) and are never written to the gate log. |
| **BJR** | Uses the block's BJR for the month. If that month has none, the last earlier month is used and the row is marked "BJR bulan YYYY-MM". |
| **Load** | **Per PT database:** a pool of at most 3 connections; an idle pool closes.<br>**Whole gate:** at most 60 connections.<br>**Cache:** results are cached for 60 s per (report, BU, period, afdeling, scope). |

## Reports

| id | Report | Status |
|---|---|---|
| `panen-harian` | Produksi Panen Harian: tiket, janjang, brondolan, BJR, kg estimasi per date / afdeling / block | Validated by DOPIMS (SAM-1, Nov 2026: 575/575 rows identical) |
| `pusingan-panen` | Pusingan Panen: one row per (block, harvest date); interval = days since the block's previous harvest date (looked for up to 90 days before the period); MERAH when the interval is above the threshold. Summary: rows, blocks, average and maximum interval, MERAH count | Validated by DOPIMS (SAM-1, Nov 2026: 575/575 rows identical) |
| `lhp-blok` | Laporan Harian Panen (LHP) per Blok: harvested area (sum of the harvesters' `hectare` in `trx_blockactivity`, modul PANEN), HK pemanen, tickets, TPH, janjang, kg, BJR, AKP realisasi (janjang ÷ productive palms of the harvested part), yield kg/ha, output kg/HK and jjg/HK, ha/HK, brondolan %, fruit grading of the sampled tickets (`ms_fruitquality`), TPH condition, grading coverage, kg BKM (`trx_blockactivity.qty`, for comparison). Drilldown Afdeling → Blok → Tanggal | Validated by DOPIMS (575/575) |
| `outstanding-verifikasi` | Outstanding Verifikasi Pekerjaan (batch 2): work progress with a detail not yet verified (DOPIMS rule: `coalesce(is_verified, BKM exists)`), date, block, activity, ha, volume, age to the last day of the period, active verification delegations. Flag UMUR > n HARI. Drilldown Afdeling → Tanggal → Progress | Validated by DOPIMS (SAM-1 Aug–Oct 2026: 16 of 16 progress rows equal in every column) |
| `kepatuhan-alat` | Kepatuhan Alat Kerja & APD (batch 2): per attendance (HR.trx_attendance), tools received up to that date vs tools in the daily check (trx_emptoolsdailycheck), capped at the required count; APD by tool category (master ms_tools / ms_tools_category). Incomplete workers one row each with the tools not checked; complete and tool-less workers bundled per date × afdeling; a date × afdeling without any check is one "hari tanpa program cek" row. Flags SEBAGIAN, TIDAK DICEK; date × afdeling below n % counted in the notes. Drilldown Afdeling → Tanggal → Pekerja. Max 31 days | Validated by DOPIMS (SAM-1 Nov 2026: 270 of 270 date × afdeling rows equal in every column) |
| `bjr-bulanan` | BJR Bulanan (batch 2): per block × month of the range (rounded to whole months, max 12): blocks with a BJR row (trx_bjr_monthly) together with harvested blocks; BJR master columns, the block's previous BJR row and the change, janjang and tickets harvested, BJR timbang (SPB netto shared to tickets by janjang, as in Rekonsiliasi, ÷ janjang of the weighed tickets) and its difference to the BJR. Afdeling from the block master. Flags TANPA BJR, BJR TIDAK WAJAR, PERUBAHAN > n%. Drilldown Afdeling → Blok → Periode | Validated by DOPIMS (SAM-1 Sep–Nov 2026: 1,104 of 1,104 rows equal in every column and flag) |
| `transfer-output-panen` | Transfer Rekap Output Panen (batch 2): one row per transfer split (trx_spb_transfer_split): source (reference_spb) and destination SPB with their date and netto looked up by number in the BU's SPB headers, janjang and brondolan original / transferred / remaining. Flags TIDAK KONSISTEN (ori ≠ transferred + remaining), SPB ASAL/TUJUAN TIDAK DITEMUKAN, SPB ASAL/TUJUAN GANDA (number on more than one header: the header with details is shown, else the earliest date without netto). Drilldown Afdeling → Tanggal → Transfer | Validated by DOPIMS (SAM-1 Aug–Sep 2026: 6 transfers, 107 janjang, 28 kg brondolan, nothing inconsistent) |
| `kehadiran-harian` | Kehadiran Harian & Rekap HK (batch 3a, HR): per date × afdeling from HR.trx_attendance: absensi, pekerja, HK / HK absensi / HK premi as stored, mandor, one count per attendance code (ms_attendancecode by id, master; codes absent in the period left out), derived % hadir = HD ÷ (absensi − MG − HB), sakit, izin. Drilldown Afdeling → Tanggal. Needs SELECT on ms_attendancecode (GRANT batch 3a); until then only this report answers REPORT_DISABLED | Validated by DOPIMS (SAM-1 Nov 2026: 270 of 270 rows equal in every column, incl. per code) |
| `rekap-hk-pekerja` | Rekap HK per Pekerja (batch 3a, HR): per afdeling of the attendance × worker over the period: NIK and name (master, nothing else), kategori, absensi, HD, libur (MG+HB), hari kerja, mangkir (MK+DMK), HK, % hadir, one count per code. Flag PINDAH AFDELING. Drilldown Afdeling → Pekerja. Max 31 days | Validated by DOPIMS (SAM-1 Nov 2026: 784 of 784 rows equal) |
| `mangkir` | Mangkir (batch 3a, HR): per worker with MK/DMK: counts, recorded workdays (without MG/HB), last date, longest run of consecutive MK/DMK attendances (gaps and islands; MG/HB dropped first, dates without attendance ignored) and its start. Flag MANGKIR ≥ n HARI BERTURUT (termination candidate, PP 35/2021). Sorted by run, then MK. Max 184 days | Validated by DOPIMS (SAM-1 Aug–Nov 2026: 79 of 79 workers equal) |
| `headcount-turnover` | Headcount & Turnover (batch 3a, HR): per afdeling (ms_division of the workinfo) × employee type over [D1, D2), from the workinfo master by dates (is_active is unreliable): headcount on D1−1 and D2−1 counting one workinfo per person (latest join date, then largest id), joined and left (PHK when in trx_employee_termination, else other), turnover = left ÷ average headcount. Drilldown Afdeling → Jenis → Karyawan (NIK, name, date, PHK reason). Max 12 months | Diff against DOPIMS reference: SAM-1 Nov 2026, 27 of 27 groups equal (turnover 0.72%). Validated by DOPIMS |
| `mutasi-karyawan` | Mutasi Karyawan (batch 3a, HR): one row per HR.trx_employee_movement (not deleted, effective_date in [D1, D2)) where the current or proposed BU is the BU. Arah INTERNAL / MASUK / KELUAR, jenis from ms_employee_movement_type, from/to BU, afdeling, position, status, kemandoran; BERLAKU when applied_at is set, else BELUM BERLAKU (status not granted). Drilldown Arah → Jenis → Karyawan. Max 12 months; Mutasi PT out to another PT is mostly recorded only in the target PT | Diff against DOPIMS reference: SAM-1 Jan–Nov 2026, 110 of 110 rows equal (reference writes - for empty). Validated by DOPIMS |
| `anomali-kehadiran` | Anomali Kehadiran (batch 3a, HR): one row per HR.trx_attendance × anomaly (not deleted, afdeling of the BU, date in [D1, D2)): PEKERJA_KOSONG (no workinfo), DUPLIKAT (same workinfo and date more than once in the BU, all flagged), HD_TANPA_JAM (HD without checkin), JAM_MASUK_JANGGAL (checkin before 04:00 or from 11:00), TANGGAL_JAM_BEDA (checkin date ≠ date, or checkout date outside [date, date + 1]), PULANG_SEBELUM_MASUK. Shows source (MOBILE, WEB, DUMMY, …); NIK of workers of another BU from the master (id and nik only). Not flagged: shared devices, location / photo, HD without BKM. Drilldown Anomali → Afdeling → Absensi. Max 12 months | Diff against DOPIMS reference: SAM-1 Sep 2026 241 of 241 rows, Jan–Nov 2026 18797 of 18797 rows equal (reference writes - for empty NIK). Validated by DOPIMS |
| `upah` | Rekap Biaya Upah (batch 4a, Upah & Biaya): one row per HR.r_report_daftar_upah line (BU, not deleted, year*100+month from the month of D1 to the month of the last day), read as payroll wrote it: divisi_name, employee_status_code, NIK, full_name, HK, gaji pokok, rapel, tunjangan beras, beras pekerja, premi (total, panen, tunas progresif, kehadiran, keamanan, lainnya), tunjangan fungsional, lembur, gaji bruto, BPJS TK / Kes / JP, PPh 21, total potongan, take home pay. A NIK twice in a month is shown as it is. The afdeling filter matches divisi_name to the ms_division name. Drilldown Divisi → Status → Karyawan → Bulan. Max 12 months. Wages per employee: owner approval 11 Dec 2026 | Diff against DOPIMS reference: SAM-1 Oct 2026, 754 of 754 rows equal, totals equal (one name differs only because the reference CSV drops a comma) |
| `premipanen` | Rincian Premi Panen (batch 4a, Upah & Biaya): HR.trx_premipanen (BU, not deleted, document_date in [D1, D2)) per date × harvester × block: janjang, kg output, brondolan, premi brondolan, lebih basis (1–3), pokok tinggi, hari libur (Minggu, libur, libur khusus), mekanis, total, premi per kg. Afdeling from the block. Drilldown Afdeling → Pemanen → Tanggal → Blok. Max 92 days | Diff against DOPIMS reference: SAM-1 Oct 2026, 7560 of 7560 rows equal; total equals premi panen of the daftar upah |
| `oracle` | Status Posting Oracle (batch 4a, Upah & Biaya): one row per FieldOperation.trx_oracle_bkm_response (BU, not deleted, created_at in [D1, D2)). BKM date and afdeling from trx_progress_header (id = asoka_header_id), else TANPA BKM; BERHASIL when process_status = SUCCESS, else PERLU CEK. Drilldown Status → Afdeling → Tanggal → RKH → Respons. Max 184 days | Diff against DOPIMS reference: SAM-1 Oct 2026 1371 of 1371 rows, Jul–Aug 2026 3357 of 3357 rows (PERLU CEK 2, TANPA BKM 842) equal |
| `biayablok` | Biaya per Blok (batch 4b, Upah & Biaya): Keuangan.posting_tcost_allocation (BU, not deleted, period_ym in the months) per month × afdeling × block × jobcode × cost element: rows, output, amount (null = 0), final and estimate amount (value_status; empty when none), exception rows (post_status EXCEPTION), data_origin. Afdeling from the block; no block → TANPA BLOK. DUMMY rows are flagged DATA UJI with a note first. Drilldown Afdeling → Blok → Kegiatan → Elemen · bulan. Max 12 months | Diff against DOPIMS reference: SAM-1 Oct 2026, 12097 of 12097 rows equal (all DUMMY) |
| `biayakg` | Biaya per Ha & per Kg (batch 4b): allocated cost with a block per month × block against ms_block planted area and production (janjang × BJR of the month, else the last earlier month). Per kg only when kg > 0; subtotals divide the cost of rows with production by their kg. Drilldown Afdeling → Blok → Bulan. Max 12 months | Diff against DOPIMS reference: SAM-1 Oct 2026, 422 of 422 rows equal. Total per kg 243.54 = cost of rows with production ÷ kg (agreed with DOPIMS); cost of blocks without production is a separate column. Validated by DOPIMS |
| `nonop` | Biaya Non Operasional (batch 4b): one row per Keuangan.tr_nonops_invoice_header (expense_period in the months) with schedule totals (total, posted, remaining). BU-wide: refused (409) with an afdeling filter or afdeling-level scope | No data in DOPIMS yet; shows "belum ada data" |
| `pettycash` | Petty Cash (batch 4b): one row per tr_pettycash_detail (a header without detail is one row), tanggal_transaksi in the period; pemasukan / pengeluaran per detail. BU-wide like nonop | Diff against DOPIMS reference: SAM-1 Sep–Oct 2026, 7 of 7 rows equal |
| `pph` | Monitoring PPh 21 (batch 4b): HR.trx_pph_refactoring, the engine's active rows (is_active, not deleted) per worker × month. NPWP not granted. Afdeling filter by the worker (workinfo, else NIK) in the master; unknown workers are left out | Diff against DOPIMS reference: SAM-1 Jan–Jun 2026, 1528 of 1528 rows equal (reference keeps trailing spaces in names) |
| `thr` | THR (batch 4b): HR.trx_thr_calculation, last revision per worker × holiday (holiday_date in the period) | No data yet |
| `kompensasi` | Kompensasi PHK (batch 4b): HR.trx_kompensasi_phk (termination_date in the period) with the last payment detail (status, amount) and its payment date. No account number / name / email | No data yet |
| `kelebihan` | Kelebihan Bayar Upah (batch 4b): every HR.trx_kelebihan_bayar_upah row of the BU (periods are text 'Mmm YYYY', the date range does not limit it); numeric status named (1 SUBMITTED … 5 COMPLETED) | Diff against DOPIMS reference: SAM-1, 11 of 11 rows equal |
| `natura` | Natura Beras (batch 4b): HR.trx_natura_beras_result per worker × month; name from the master by NIK | No data yet |
| `hkproporsi` | Pengecualian HK Proporsi (batch 4b): tr_hk_proporsi_exemption_detail (attendance_date in the period) with its request (kemandoran, validity, status) | No data yet |
| `rekening` | Kelengkapan Rekening (batch 4b): new hires (trx_new_hiring, join_date in the period: BELUM ADA / BELUM LENGKAP / LENGKAP) and change-of-account requests (created_at in the period: change_status, DITERAPKAN when applied). No account number or name is read | Diff against DOPIMS reference: SAM-1 2026, 15 of 15 rows equal |
| `utilisasi` | Utilisasi Kendaraan (batch 5, Traksi & Workshop): tr_tractionvehicleactivity × detail (BU, activity_date in the period) per date × vehicle (header vehicle, ms_vehicle code/name): trips, km/hm (Σ akhir − awal), jam operasi / rusak / istirahat (HH:MM → hours), jam tersedia (largest X Jam Y Menit of the day), utilisasi = Σ operasi ÷ jam tersedia. BU-wide (409 with an afdeling filter). Drilldown Jenis RKH → Kendaraan → Tanggal | SAM-1 Oct 2026: 1264 of 1264 rows equal |
| `ritase` | Ritase & Ton-Km (batch 5): details with trip > 0 per date × vehicle × route: ritase = rows, janjang, kg, jarak, ton-km = Σ kg ÷ 1000 × jarak. BU-wide | SAM-1 Oct 2026: 1575 of 1575 rows equal |
| `pinjamkendaraan` | Pinjam Pakai Kendaraan (batch 5): lend requests (lend_type PERMINTAAN) where the BU borrows (PINJAM) or lends (DIPINJAMI), lend_date in the period; unit diminta (Σ qty), dikirim (distinct vehicles of the verification / handover), kembali (distinct vehicles of the return); pemenuhan and pengembalian flags. BU-wide | SAM-1 2026: 28 of 28 rows equal |
| `mintakendaraan` | Permintaan Kendaraan TBS (batch 5): FieldOperation.trx_vehiclerequest per request (afdeling of the BU, transdate): kg taksasi, kebutuhan unit, total kg, distinct TBS vehicles of the BU that day (BU level, not added up) | SAM-1 Oct 2026: 218 of 218 rows equal |
| `workorder` | Work Order Workshop (batch 5): tr_workorder (BU, tanggal in the period) with its vehicles, progress (largest totalprogress, 0 without activity), selesai (first date with progress ≥ 100), lama, BACKLOG and its age up to the last day. BU-wide | SAM-1 2026: 789 of 789 rows equal (784 SELESAI, 5 BACKLOG) |
| `pm` | Preventive Maintenance (batch 5): tr_preventivemaintenance (tanggalmasuk in the period or not done) against ms_vehicle km_hm_akhir: TERLAMBAT / SELESAI TERLAMBAT (beyond target + tolerance), BELUM, TEPAT. BU-wide | No data yet |
| `premitraksi` | Premi Traksi (batch 5): tr_tractionpremi per date × vehicle × operator: output, km/hm, premi operator / helper, net, grand total; posting payroll SUDAH / BELUM. Afdeling from division_id | SAM-1 Oct 2026: 18 of 18 rows equal (posting shown as SUDAH/BELUM where the reference writes t/f) |
| `spk` | Realisasi SPK Kontrak (batch 5, Kontrak): tr_contract of the BU whose period overlaps the report period, with WIP (tr_spkwip × detail), RHP and BASTP sums by spk_no. Afdeling = afdeling_id (ms_division) | SAM-1 2026: 185 of 185 rows equal (spk_no is not unique: compared as whole rows) |
| `lp3` | Pemeriksaan Pekerjaan LP3 (batch 5): tr_lp3_header × detail (tanggal_pemeriksaan in the period): volume rencana / dikerjakan, progres, SESUAI / TIDAK SESUAI | SAM-1 2026: 35 of 35 rows equal (afdeling_id = ms_division.id, reference corrected by DOPIMS). Validated by DOPIMS |
| `wip` | WIP Pekerjaan Kontraktor (batch 5): tr_wip_field (LAPANGAN) and tr_wip_harvest (PANEN) per date × afdeling × block × activity × SPK (tr_contract spk_no and status) | SAM-1 2026: 5011 of 5011 rows equal |
| `populasi` | Perubahan Populasi Blok (batch 5, Perawatan): BA tumbang (negative), sisip and status blok (old / new ms_status_tanaman) per document | No data yet |
| `bibit` | Stok Bibit per Batch (batch 5, Bibitan): per batch id: saldo awal (all movements before D1), masuk (trx_seedreceipt), afkir (selection qty_seleksi), tanam (transplanting), saldo akhir. Batch codes from ms_nurserybatchheader (every batch; codes are not unique, so a repeated code shows its id) | SAM-1 2026: 16 of 16 rows equal |
| `seleksibibit` | Seleksi Bibit per Kriteria (batch 5): selection details per batch id × criterion name (mapping detail → ms_nurserycriteria; mapping rows naming the same criterion are added up) with the batch selections (count, awal, normal, afkir) and % of awal | SAM-1 2026: equal to the reference added up per batch × name (215 groups, Σ 210947); the reference keeps one row per mapping detail (307); merging per name agreed by DOPIMS. Validated by DOPIMS |
| `lembur` | Surat Perintah Lembur (batch 5, HR): trx_spl_header (BU, date in the period) × detail: NIK, name, position, shift, start / end, total hours, jobcode, target | No data for SAM-1 yet |
| `sortasi` | Sortasi Buah (batch 6a, Mutu & Inspeksi; all 8 of 6a validated by DOPIMS 11 Dec 2026): trx_sortasi_header (afdeling of the BU, transdate) × detail per ticket: brondolan kg, matang / mentah / busuk / tangkai panjang (ms_param_detail ids), lainnya; total janjang = matang + mentah + busuk; % of total janjang. Vehicle code, driver NIK | SAM-1 Nov 2026: 1157 of 1157 rows equal |
| `inspeksipanen` | Inspeksi Panen (batch 6a): one row per header (afdeling of the BU, transdate): palms inspected (details), palms with a finding (qty > 0 on a parameter other than PKKPNN / JJGPNN), Σ qty per parameter, action plans. Mandor / pemanen = workinfo id → NIK (other BUs via the master). harvestdate ±infinity shown empty | 115 of 115 rows equal |
| `mutubuah` | Mutu Buah di TPH (batch 6a): trx_inspeksimutubuahtph_header × detail per inspection: matang / mentah / busuk / tangkai panjang, % matang, dikarung / kotor / tersusun rapi (Y/N and counts) | 248 of 248 rows equal |
| `inspeksirawat` | Inspeksi Perawatan (batch 6a): per header, jenis SPR / SGW (param_detail_activity_id); finding = any qty > 0; tidak tersemprot, belang, belakang pokok (SPR + SGW ids), kurang 2 m, anak kayu, lainnya | 99 of 99 rows equal |
| `tunas` | Inspeksi Tunas Progresif (batch 6a): per header: inspector, seksi panen, palms, findings, over / under pruning | 40 of 40 rows equal |
| `apd` | Inspeksi APD (batch 6a): per header: kegiatan (ms_jobcode.code), tools received / used, completeness % as stored (subtotal Σ used ÷ Σ received), items checked / in order, action plans | 515 of 515 rows equal |
| `inspeksibibit` | Inspeksi Bibitan (batch 6a): per header: batch, kegiatan, titik diperiksa, bibit rusak, bentuk bulat. nik_mandor / nik_worker hold an ms_employee_personal id as text → NIK of its latest workinfo of the BU, else (moved worker) the latest workinfo of any BU from the master (NIK only) | 10 of 10 rows (Jan–Nov: 112) equal |
| `edsampling` | ED Sampling Panen (batch 6a): per harvest_date × afdeling of the sample detail: tickets, verification rows, Σ qty | No data in any DB yet |
| `approval` | Outstanding Approval (batch 6b, Kontrol; reads the **master**): ms_workflowapproval_header not final, not deleted, created before D2, BU via ms_workflowmanagement_header; menu, workflow, jenis, status, step, age = D2 − submitted date, current approvers (usernames), last action. Grouped ≤ 7 / 8–30 / > 30 days. BU-wide | SAM-1 Nov 2026: 151 of 151 rows equal (mean age 67.56) |
| `backdate` | Backdate & Koreksi Input (batch 6b): per module (PANEN, ABSENSI, AKTIVITAS_BLOK by afdeling; TRAKSI BU-wide, left out under an afdeling filter) × creating user (master username, else id) × month: transactions, backdate 1–3 / 4–7 / > 7 days, max days, corrections (updated on a later day) | 6 of 6 rows equal |
| `mobilesync` | Sinkronisasi Perangkat Mobile (batch 6b; master ms_device of the BU, no serial number): APK version as stored, last download / upload, days since upload at D2, BELUM_PERNAH / LEBIH_7_HARI / OK, SQLite uploads of the period (PT trx_sqlite_upload, count only). Published ms_apk_version listed as a note | Nov 23 of 23, Oct 23 of 23 rows equal |
| `closing` | Status Closing Periode (batch 6b): per process × YYYYMM: PAYROLL (DIBATALKAN / POSTED / stored status; errors = history rows with error_detail), POSTING_BIAYA (last batch per period_ym), NONOPS, THR, BONUS_TAHUNAN. BU-wide | Nov 2 of 2, Jan–Dec 2026 24 of 24 rows equal |
| `hakakses` | Hak Akses Pengguna (batch 6b; master): users whose ms_user_detail.businessunit = BU id × menus of their level (read / add / update / delete / export Y/N); users without access keep one row; NONAKTIF_PUNYA_AKSES flag. Key = user id (usernames are not unique). Not period-bound | 12774 of 12774 rows equal (116 users, 11 inactive with access) |
| `logaktivitas` | Log Aktivitas Pengguna (batch 6b; master): ms_history (menu name) + ms_user_login_history as (LOGIN) per day × user × menu: count, first / last time (server time zone). No IP, token, session or device | Nov 4 of 4, 2026 8898 of 8898 rows equal |
| `daftarupah` | Daftar Upah Lengkap (HR, owner request; Upah & Biaya): HR.r_report_daftar_upah (BU, make_date(year, month, 1) in [D1, D2)) with every column of the DOPIMS wage list (58). Afdeling filter by divisi name | SAM-1 Nov 2026: 763 of 763 rows equal |
| `alokasitk` | Alokasi Tenaga Kerja (HR, owner request 14 Dec, layout of the printed sample; per BU, one month, dates 1–31): (1) HR.trx_attendance count of rows per ms_attendancecode, SK = SKM+SKK+SKB; (2) HD rows by attendance_category_name (Mandor I / Mandor per ms_jobgroup of the gang / Kerani); (3) Keuangan.tr_costallocation sourcetype EM Σ qty of upah lines only (reference_no UPFF = blok, UPVH = non blok; PREMI lines repeat the HK; no rate); (4) active TK per status: latest ms_employee_workinfo valid in the month, ordered as the DOPIMS payroll list (valid_from, updated/created, id), join ≤ d, not terminated (DOD definition; needs GRANT valid_from, valid_to, created_at, updated_at); (5) Absensi vs TK, HD − (supervisi + alokasi), % teralokasi (DOD definitions, owner approved). Parts without privilege are left out with a note | SAM-1 Nov 2026 (GRANTs live 14 Dec): alokasi 628.86 HK on 2 Nov = DOPIMS check, % teralokasi 88–89%; 4: local master has ~700 real-NIK workers without seeded transactions (DOPIMS 14 Dec), not a rule problem |
| `aktivitasblok` | Aktivitas Harian Blok (owner 14 Dec): FieldOperation.trx_blockactivity per employee × BKM × block × activity; HK = Σ qty of the matching tr_costallocation EM UPFF line (BKM, NIK, block, jobcode), first matching row only; attendance code from trx_attendance | SAM-1 2 Nov: 626 rows, 605 with HK, Σ 605 = DOPIMS check |
| `aktivitasnonblok` | Aktivitas Harian Non-blok (owner 14 Dec): tr_costallocation EM UPVH lines (unit/overhead), BU only; no overtime, grade, fix allowance or target company (no DOPIMS definition) | SAM-1 2 Nov: 23.86 HK = Alokasi TK Non Blok |
| `hkfisik` / `hkfisikjjk` | HK & Fisik per Blok (+ Janjang Kosong: jobcodes 1013005/1013006, no qty): Σ trx_progress_detail hectare/qty per block × jobcode, HK = UPFF lines by block code × jobcode; period and s.d. from 1 Jan | SAM-1 Nov: 4600 rows, HK 15,072 = Aktivitas Harian Blok; JJK data only in SAM-2 (2026: 61 rows, 11,167.6 ha, 448 HK). trx_progress_header.activitycode_id is text: compared as text, never cast |
| `masterblok` | Master Blok (owner 14 Dec): current master ms_block of the BU (not deleted) + rayon, status tanaman, ownership, terrain, soil, land use, variety names (GRANT 14 Dec). No premi angkut / owl nest / main road / section / KKPA (no DOPIMS column) | SAM-1: 432 blocks, 9,136.47 ha, 1,167,785 pokok |
| `masterblokbulan` | Master Blok per Bulan: Keuangan.posting_report_master_block, last batch per month (posting_load_batch.period_ym) | SAM-1 Nov 2026: 432 blocks = current master |
| `monitoringpph` | Monitoring PPh 21 per NIK (Pajak PPh 21): trx_pph_refactoring of the year of D1, the engine's active rows (is_active, not deleted) per NIK × processing month; 27 rows per NIK × m1–m12 + m13 (year) as the DOPIMS pivot (cumulative rows 9 / 10 / 13 / 19 up to the NIK's last month). m13 rows 13–23 = the engine's A1 row (calc_method A1 / A1_DEATH / A1_INSUFFICIENT) as stored; PPh setahun = nilai_pajak_regular + Σ nilai_pajak of the earlier months of the company × employee + nilai_pajak_prev_period; empty until the A1 row exists (the DOPIMS pivot's own Setahun recomputes and counts previous netto twice: not copied). NPWP of the NIK's first month | 2026: 13770 of 13770 rows equal (monthly); m13 not testable locally (no A1 rows yet) |
| `ebupot` | eBupot PPh 21 Bulanan (Coretax BPMP): one row per engine active row (is_active, not deleted) × processing month in the period, except the engine's A1 rows (calc_method A1 / A1_DEATH / A1_INSUFFICIENT, which go to `ebupota1`); a TER row later corrected by an A1 (corrected_by_pph_id) stays, marked DIKOREKSI A1 (open with HR: is a late A1 filed as a correction of the termination masa or in the processing masa); id_penerima = NPWP (16 digits) else KTP number (master, by NIK, latest workinfo); id_tku = company NPWP + 000000; kode objek 21-100-01 (assumption to confirm with HR). Download = the Coretax column layout (Result.export) | Jan–Nov 2026: 1528 of 1528 rows equal; after the active-row change (14 Dec 2026) pph = monitoringpph = ebupot on 2100 of 2100 NIK-months |
| `ebupota1` | eBupot A1 Tahunan: one row per company × employee with an engine A1 row in the year of D1 and the BU: bruto, biaya jabatan, iuran, netto, PTKP, PKP as stored in that row; Σ monthly components of the company's active rows up to that month; PPh setahun = masa akhir (nilai_pajak_regular) + masa sebelumnya in this PT (Σ nilai_pajak) + previous PT (nilai_pajak_prev_period), each shown; pph_dipotong / ditanggung shown; masa akhir = tax_period_month of the A1 row; ids as `ebupot`. Download = A1 layout (Coretax field names pending HR) | Mapping reviewed by DOPIMS 14 Dec 2026; not testable locally (0 A1 rows) |
| `cuti` · `saldocuti` · `dinas` | Batch 3b (HR): leave requests starting in the period; leave balances of the year of D1; business trips starting in the period (days not cancelled / cancelled / checklisted; trip cost not available in DOPIMS) | SAM-1 2026 test data: 38 / 3 / 2 rows equal |
| `mpp` | MPP Budget vs Aktual (batch 3b; master): ms_mpp_budget of the year of D1 summed per position FULL JOIN active ms_employee_workinfo of the BU per position; selisih = aktual − budget, grouped LEBIH / KURANG / SESUAI. COO standard (latest) and BIMS budget (highest version, latest created) as notes | 81 of 81 positions equal; COO 300, BIMS 952 equal (DOPIMS lists them as two extra rows) |
| `rekrutmen` | Rekrutmen (PTK) (batch 3b): PTK headers created in the period × detail; terpenuhi = candidates on POSTED realisations, first posting, days from submission. Candidate data not read | 51 of 51 rows equal |
| `statuskontrak` | Perubahan Kontrak & Status (batch 3b): contract change, salary status change, probation and trainee results effective in the period (detail text, applied Y/N, letter number) | 46 of 46 rows equal |
| `disiplin` · `perilaku` · `sakit` | Batch 3b: warnings (effective in the period; active = valid until ≥ last day) and blacklist (created in the period; active = not whitelisted); behaviour assessments by period MM-YYYY; sick notes created in the period with recovery. No chronology or medical data | 4 / 3 / 15 rows equal |
| `pinjaman` | Pinjaman Karyawan & Koperasi (batch 3b): position at D2: employee loans (paid before D2, remaining) and cooperative loans (outstanding); cooperative worker by personal id → NIK | 9 of 9 rows equal (we also show the cooperative worker's name) |
| `dashboard-bulanan` | **Not offered (owner, 14 Dec 2026): removed from Laporan DOPIMS; the code stays.** Dashboard Manajemen Bulanan (batch 6, module Dashboard): one row per calendar month; each KPI is the total of a live report run for that month in a savepoint (panen-harian janjang / kg, penerimaan-buah netto, headcount hc_akhir, upah gaji_bruto, premipanen premi_total, biayakg, sortasi % mentah, mutubuah % matang, approval outstanding / > 30 days, closing PAYROLL / POSTING_BIAYA status). A source that cannot run (e.g. BU-wide under an afdeling filter) leaves its KPI empty with a note. OER: not available in DOPIMS | Nov values equal to the source reports |
| `pemakaian-bahan` | Pemakaian Bahan per Kegiatan (batch 2): per afdeling × activity × item, every activity: use from the work progress (`trx_progress_header/material/detail`, also not yet verified) vs RKH material plan, realisation %, use per ha, progress not yet verified (no block activity). Groups per item (`groupLabel` Bahan), no grand total. Flags TIDAK TEREALISASI, TANPA RENCANA, BELUM VERIFIKASI. Drilldown Bahan → Kegiatan → Afdeling | Validated by DOPIMS (186/186) |
| `pemupukan` | Pemupukan (batch 2): per block × fertilising activity (`PENABURAN PUPUK%`) × item: plan (`trx_rkh_detail_material.qty`) vs realisation (`trx_progress_material.amount` of the distinct progress headers), realisation %, per palm (`total_stand`) and per ha, days, ha, HK. Units differ per item: groups and subtotals per item, no grand total (`groupLabel` Bahan). Flags TIDAK TEREALISASI, TANPA RENCANA. Drilldown Bahan → Afdeling → Blok | Validated by DOPIMS (251/251) |
| `pemeliharaan-blok` | Pemeliharaan per Blok (batch 2): PERAWATAN block activities per block × activity: days, first/last day, ha, volume, HK (since 14 Dec, owner: Σ tr_costallocation EM UPFF lines of the block × jobcode, same as Aktivitas Harian; was distinct day × employee), rotasi (ha ÷ planted ha), ha per HK, and material used per item (`trx_progress_material` of the distinct progress headers, named from `mst_material_oracle`; codes only when the master cannot be read). Afdeling of the block from the master. Drilldown Afdeling → Blok → Kegiatan | Validated by DOPIMS (4,085/4,085); new HK: SAM-1 2 Nov 255 = Aktivitas Harian Blok PERAWATAN |
| `rkh-realisasi` | RKH vs Realisasi (batch 2): plan (`trx_rkh_header/detail`) vs work done (`trx_blockactivity`) of the same day per block and activity: ha, volume and HK, realisation %. Volume is never added across activities. Flags TIDAK TEREALISASI, TANPA RKH, REALISASI < n% HA, KEGIATAN TANPA NAMA. Drilldown Modul → Afdeling → Tanggal → Blok; at most 31 days | Validated by DOPIMS (5,358/5,361; 3 rows of block H29 differ only by afdeling, a master inconsistency: businessunitdivision_id is used) |
| `taksasi-realisasi` | Taksasi vs Realisasi: per taksasi (made for the next working day): AKP × productive palms = janjang taksasi, × BJR = kg; realisasi = harvest of the block on the first harvest day after the taksasi, within 3 days; akurasi = realisasi ÷ taksasi. Flags TIDAK DIPANEN, TAKSASI NOL, AKURASI < min% / > max%. Drilldown Afdeling → Blok → Tanggal | Validated by DOPIMS (575/575) |
| `rekonsiliasi-panen` | Rekonsiliasi Panen → SPB → Timbang → Sortasi: per harvest date × afdeling, the tickets of that day followed down their chain (any SPB date or afdeling): tickets/janjang/kg estimasi, carried in SPB, SPB netto and janjang sortasi shared to tickets by SPB janjang, selisih at each stage. Flags BELUM SPB, SELISIH JJG SPB, SELISIH KG > n%, BELUM SORTASI; note SPB tanpa tiket. Drilldown Afdeling → Tanggal. Same grants as Penerimaan Buah | Validated by DOPIMS (200/200) |
| `penerimaan-buah` | Penerimaan Buah di Pabrik: per SPB, mill weighing (netto, No/Tanggal Timbang, BU Timbang) vs kg estimasi of the tickets, janjang SPB vs mill sortasi (`trx_sortasi_header/detail`), brondolan and sortasi quality per GRADING parameter (`ms_param_detail`, JJG as % of janjang sortasi, KG in kg). Flags BELUM SORTASI, SORTASI GANDA, SELISIH JANJANG, SELISIH KG > n%. Drilldown Afdeling → Tanggal → SPB. Needs SELECT on the sortasi tables (PT) and on `ms_param_detail`, `ms_param_header`, `ms_uom` (master); until then only this report answers REPORT_DISABLED, and it works without a restart once granted | Validated by DOPIMS (1,181/1,181) |
| `restan-tbs` | Restan TBS: for every day X of the period, harvest tickets of the last 14 days not yet in any SPB with spb_date ≤ X; age, janjang, kg estimasi; flag RESTAN n HARI when older than 1 day. One row per (X, ticket). Drilldown Tanggal acuan → Afdeling → Blok → Tiket; at most 31 days | Validated by DOPIMS (138/138) |
| `produktivitas-pemanen` | Produktivitas Pemanen & Kemandoran: one row per harvester per day (one HK): name, NIK, kemandoran and area from `trx_blockactivity` (modul PANEN), blocks, tickets, janjang, kg, brondolan, grading. Drilldown Kemandoran → Pemanen → Tanggal; at most 31 days | Validated by DOPIMS (6,947/6,947) |
| `pengangkutan-spb` | Pengangkutan SPB: per SPB (DOPIMS definition) plus vehicle, weighing time, kg estimasi of the tickets and netto vs estimasi. Flags TANPA TIKET, SELISIH JANJANG, NETTO ≤ 0. Drilldown Afdeling → Tanggal → SPB | Validated by DOPIMS (1,181/1,181) |
| `kelengkapan-input` | Kelengkapan Input Harian: per afdeling (every `ms_businessunitdivision` row of the BU) per working day (Monday–Saturday minus `ms_holiday` of the BU or national), the number of non-deleted rows in `trx_harvest` (transdate), `trx_spb_header` (spb_date) and `trx_taksasi_header` (transdate); an afdeling counts with ≥1 active block or any input; a zero is flagged KOSONG | Validated by DOPIMS (425/425; with the afdeling rule 200 rows) |

Each new report is added only after DOPIMS has validated it on SAM-1, Nov 2026 (total, per afdeling, CSV).

### Smallest level (owner, 11 Dec 2026)

Field reports go down to the block, HR reports down to the worker (NIK and name). Changes, each diffed against a DOPIMS
reference for SAM-1 (totals unchanged); all validated by DOPIMS on 11 Dec 2026:

| Report | Now | Diff |
|---|---|---|
| `rekonsiliasi-panen` | date × afdeling × block of the tickets; Afdeling → Tanggal → Blok | Nov 2026 575 of 575 |
| `pengangkutan-spb` | SPB × block of its tickets (TANPA BLOK: details without a ticket, SPB without details); bruto, tarra, netto shared by janjang_qty; SPB count, weighing time and SPB flags on the first row of an SPB; Afdeling → Tanggal → SPB → Blok | Nov 2026 2343 of 2343 |
| `penerimaan-buah` | SPB × block as above; netto and sortasi quantities shared by janjang_qty, sortasi % those of the SPB; flags per SPB | Nov 2026 2343 of 2343 |
| `pemakaian-bahan` | item × activity × afdeling × block (realisasi: block of the progress, rencana: block of the RKH detail) | Sep 2026 1590 of 1590 rows; realisasi % 0 where the reference leaves it empty and the BELUM VERIFIKASI flag accepted by DOPIMS |
| `kelengkapan-input` | afdeling × working day × block with input; SPB di Blok = SPB with tickets of the block, SPB counted once on its main block (most janjang); KOSONG stays per afdeling × day | Nov 2026 1162 of 1162 |
| `produktivitas-pemanen` | harvester × day × block (area of that block from trx_blockactivity); one HK per harvester-day on its smallest block id | Nov 2026 6947 of 6947 |
| `kehadiran-harian` | date × afdeling rows open into their attendances (NIK, name, code, HK, times, source), read on demand (`detail`) | Nov 2026 23162 of 23162 |
| `kepatuhan-alat` | the bundled rows (Lengkap, Tanpa alat, Tanpa program cek) open into their workers, read on demand (`detailKey`) | counts of 22006 workers add up to the 330 bundled rows exactly |

Detail on demand: a result with `detail` {label, params, when} lets the page open the rows of its last level; it runs
the report again with `detail: true` (and `detailKey`) and the request fields named in params, taken from the row.

## Configuration

### dod-gate: `<Root>\config\gate.env`

On the server: `D:\DODMinimal\config\gate.env`. In development you choose the file with `-env` or
`DOD_GATE_ENV_FILE`.

| Key | Default | Meaning |
|---|---|---|
| `DOD_GATE_LISTEN` | (required) | Loopback address, e.g. `127.0.0.1:8182`. |
| `DOD_GATE_KEY` | (required, ≥ 32 characters) | Must equal `DOD_GATE_KEY` in dod.env. |
| `DOD_GATE_PG_HOST` / `_PORT` / `_USER` / `_PASSWORD` / `_SSLMODE` | — / 5432 / — / — / disable | PostgreSQL server of the PT databases. The user `postgres` is refused. |
| `DOD_GATE_MASTER_PG_*` | same as `DOD_GATE_PG_*` | Use these only when `dor_apims_master` is on another server. |
| `DOD_GATE_MASTER_DB` | `dor_apims_master` | Name of the master database. |
| `DOD_GATE_DB_HOST_MAP` | — | Puts one PT database on another server, e.g. `dor_apims_sam=10.0.0.5:5432`. |
| `DOD_GATE_DB_PREFIX` | `dor_apims_` | Prefix of the PT database names. |
| `DOD_GATE_COMPANY_DB` | — | Pins the PT database per company id, e.g. `1471093252672196608=APIMS_SAM`. When set, it replaces prefix + alias, and BUs of other companies are "tidak tersedia". Used by the DOPIMS Tim Dev gate. |
| `DOD_GATE_CONNECT_TIMEOUT` | 5s | Time limit for opening a database connection (10s for a remote server). |
| `DOD_GATE_POOL_PER_DB` | 3 (1–10) | Connections per PT database. |
| `DOD_GATE_MAX_CONNS` | 60 | Connections for the whole gate. |
| `DOD_GATE_POOL_IDLE` | 2m | How long an unused connection stays open. |
| `DOD_GATE_POOL_REUSE` | on | `off`: each request opens its own connections and closes them when done (DOPIMS Tim Dev). |
| `DOD_GATE_READ_STALL` | off | A read that receives nothing for this long ends; the read-only work is retried on a fresh connection, at most 3 times. Remote sources only: a long query sends nothing until it is done. `/health` shows `connectionRetries`. |
| `DOD_GATE_RUN_TIMEOUT` | 60s | Hard limit of one database use: the connection is closed and released by then, whatever the network does. |
| `DOD_GATE_QUEUE_WAIT` | 20s | How long a request waits for a free gate connection before "sibuk". Many users at once queue; reports usually take well under a second. |
| `DOD_GATE_STATEMENT_TIMEOUT` / `DOD_GATE_LOCK_TIMEOUT` | 30s / 2s | Query time limits. |
| `DOD_GATE_CACHE_SECONDS` | 60 | How long a result is cached. |
| `DOD_GATE_MAX_DAYS` | 366 (1–366) | Upper limit of the period for all reports; each report also has its own (31, 92, Mangkir 184, BJR 366). |
| `DOD_GATE_CHECK_DB` | — | Optional: a PT database whose columns and indexes are checked at startup. |
| `DOD_GATE_PUSINGAN_DAYS` | 10 (1–90) | Pusingan Panen: an interval above this many days is MERAH. |
| `DOD_GATE_TERIMA_SELISIH_PCT` | 10 (1–100) | Penerimaan Buah and Rekonsiliasi: netto differing from kg estimasi by more than this % is flagged SELISIH KG. |
| `DOD_GATE_TAKSASI_MIN_PCT` / `DOD_GATE_TAKSASI_MAX_PCT` | 80 / 120 | Taksasi vs Realisasi: accuracy below / above is flagged. |
| `DOD_GATE_RKH_MIN_PCT` | 80 (1–100) | RKH vs Realisasi: realised hectares below this % of the plan are flagged. |
| `DOD_GATE_VERIF_UMUR_DAYS` | 3 (1–90) | Outstanding Verifikasi: progress waiting longer than this many days is flagged. |
| `DOD_GATE_ALAT_MIN_PCT` | 90 (1–100) | Kepatuhan Alat & APD: a date × afdeling with fewer tools checked than this percent of the required tools is counted as KEPATUHAN < n %. |
| `DOD_GATE_BJR_MIN` / `DOD_GATE_BJR_MAX` | 3 / 40 | BJR Bulanan: a BJR outside this range (kg per janjang) is flagged BJR TIDAK WAJAR. |
| `DOD_GATE_BJR_UBAH_PCT` | 20 (1–1000) | BJR Bulanan: a change from the previous BJR larger than this percent (either way) is flagged. |
| `DOD_GATE_MANGKIR_BERTURUT` | 5 (1–60) | Mangkir: this many consecutive MK/DMK attendances flag a termination candidate. |
| `DOD_GATE_PUSINGAN_DAYS_BU` | — | Per-BU threshold, e.g. `SAM-1=14,PKS-2=12`. Overrides the default for those BUs. Restart DODMIN-GATE after a change. |

For now the gate uses the DOD database account (`DOD_DB_USER`). This is the owner's decision until a dedicated
account (`dodgate_ro`) exists. To move to its own account, change only `DOD_GATE_PG_USER` and
`DOD_GATE_PG_PASSWORD`, then restart `DODMIN-GATE`. The account needs:

- `SELECT` on the tables in `docs/sql/dod_gate/batch1_grant.sql`;
- `USAGE` on their schemas.

### DOD API: `dod.env`

| Key | Meaning |
|---|---|
| `DOD_GATE_URL` | `http://127.0.0.1:8182`. Only a loopback address is accepted. If it is empty, the Laporan DOPIMS page shows "belum diaktifkan". |
| `DOD_GATE_KEY` | The same key as in gate.env. |
| `DOD_GATE_TIMEOUT_MS` | Default 45000. |
| `DOD_GATE_TIMDEV_URL` | `http://127.0.0.1:8183`: the gate of the source DOPIMS Tim Dev. Empty = that source is not offered. Added by Deploy-DOD.ps1 when gate-timdev.env exists. |
| `DOD_GATE_TIMDEV_KEY` | Its key; empty = `DOD_GATE_KEY`. |

## Sumber data DOPIMS Tim Dev (owner decision, 14 Dec 2026)

The Laporan DOPIMS page offers a second data source next to **Server DOD**: **DOPIMS Tim Dev**, the DOPIMS dev
team's server (master `APIMS`, PT database `APIMS_SAM`, SAM BUs only).

- **Separate gate.** A second gate, service **DODMIN-GATE-TIMDEV** on 127.0.0.1:8183, uses `<Root>\config\gate-timdev.env`.
  - `deploy\windows\New-GateTimdevConfig.ps1` makes that file once, elevated. It reads the read-only accounts
    from the DOPIMS team's file and prints no value.
  - Routing is pinned by `DOD_GATE_COMPANY_DB`. Every other BU answers "tidak tersedia di sumber DOPIMS Tim Dev".
- **Small load.** At most 4 connections, 30 s per query and a 10 s connect timeout, because this is the dev team's
  working database. Each request opens its own connections and closes them when done (`DOD_GATE_POOL_REUSE=off`).
- **Stalls.** Go connections from the DOD server to that server stall now and then: data stops arriving mid-result,
  about 1 in 5 connections, measured 14 Dec 2026. psql and node-postgres on the same server never stall. The gate
  ends a read that receives nothing for 3 s and runs the work again on a fresh connection (`DOD_GATE_READ_STALL=3s`,
  at most 3 times; hard limit 45 s). A stalled report therefore takes a few seconds longer instead of failing.
- **No SSL.** The server does not offer SSL, so `sslmode=disable` is used (owner accepted). With `prefer`, each new connection waited about 150 s for the unanswered TLS request (measured 14 Dec). Switch to `require` once the dev team enables SSL.
- **Same access rules.** Login, the menu `dopims` and BU/afdeling scope are DOD's, as for Server DOD. Only the
  data source changes.
- **Kept apart.** Each gate has its own cache. The query log uses `dod-gate-timdev` / `dopims-timdev:<report>`.
- **Labelled.** Every Tim Dev result shows "Sumber: DOPIMS Tim Dev – Data uji – bukan angka resmi" on screen. The
  same label is the first line of the CSV, the first row and footer of every Excel, and the top of every print.
  File names end in `_DOPIMS-Tim-Dev_DATA-UJI`.
- **Missing tables.** A report whose tables or columns the dev team has not migrated yet (or not yet granted)
  answers "belum tersedia di sumber DOPIMS Tim Dev". The check is repeated on every run, so it switches on by
  itself once the tables exist.

## Deploy

`deploy\windows\Deploy-DOD.ps1` handles dod-gate together with the API. Every release zip contains
`gate\dod-gate.exe`, built by `scripts/package-release.mjs` with Go (`GO_EXE`, or `D:\tools\go\bin\go.exe`).
The server does not need Go.

1. **First time only:** creates `config\gate.env` from `DOD_DB_*` in dod.env, with a new random key and listen
   address 127.0.0.1:8182.
2. **If missing:** adds `DOD_GATE_URL` and `DOD_GATE_KEY` to dod.env. No value is ever printed. Both files stay
   readable only by Administrators, SYSTEM and the service account.
3. **Config check:** runs `dod-gate.exe config -env gate.env`, which checks the configuration without connecting
   to a database.
4. **After the API is healthy:** installs or updates the NSSM service **DODMIN-GATE**, which runs
   `<Root>\current\gate\dod-gate.exe serve -env <Root>\config\gate.env` as LocalService, writes
   `logs\dodmin-gate.log`, starts the service and waits for `/health`.

If the gate fails, the script shows a warning and **does not** roll back the API. Only the DOPIMS reports are
affected; they answer "tidak tersedia".

## Operations

```powershell
# Health (no credentials; shows the target host:port and the pools)
Invoke-RestMethod http://127.0.0.1:8182/health

# Routing, column and index check for one BU (read-only; e.g. after DOPIMS changes its schema)
D:\DODMinimal\current\gate\dod-gate.exe check -env D:\DODMinimal\config\gate.env -bu SAM-1

Restart-Service DODMIN-GATE
```

Every report run appears in **Pengaturan → Log Query** with type "Laporan DOPIMS (dod-gate)". The gate also writes
one JSON line per run to `dodmin-gate.log`.

## Error codes

| Code | Meaning for the user |
|---|---|
| `PERIOD_TOO_LONG` / `PERIOD_INVALID` | Shorten or fix the period (at most 92 days). |
| `BU_UNKNOWN` / `BU_UNAVAILABLE` | The BU was not found in DOPIMS, or its PT database does not exist. |
| `AFDELING_OUT_OF_SCOPE` / `OUT_OF_SCOPE` | Outside the user's data scope (Pengaturan → Akses Data). |
| `REPORT_TIMEOUT` | The query took longer than 30 s. Shorten the period or choose one afdeling. |
| `SOURCE_UNAVAILABLE` | A column or table is missing, or `SELECT` permission is missing in the DOPIMS database. Run `dod-gate check`. |
| `GATE_BUSY` | All 60 connections are in use. Try again shortly. |
| `GATE_DISABLED` / `GATE_UNAVAILABLE` | `DOD_GATE_URL` is empty, or DODMIN-GATE is not running or has a different key. |

## Development

```bash
cd gate
D:/tools/go/bin/go.exe test ./...
D:/tools/go/bin/go.exe run ./cmd/dod-gate serve -env %USERPROFILE%\.dod\gate.local.env   # dev: 127.0.0.1:8192
```

The Go code is in these packages:

| Package | Contents |
|---|---|
| `internal/config` | Configuration |
| `internal/db` | Read-only pools |
| `internal/route` | BU → database, afdeling, blocks, holidays |
| `internal/schema` | Column and index check |
| `internal/report` | Reports |
| `internal/server` | HTTP |

A new report implements `report.Report`: its id, columns, `MaxDays`, the tables and columns it needs, and `Run`. It
is registered in `cmd/dod-gate/main.go`.
