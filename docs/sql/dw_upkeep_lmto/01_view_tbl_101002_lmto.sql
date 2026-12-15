-- DW DO_PIMS_REPORT · schema upkeep · view tbl_101002_lmto: source of Laporan Rekap LMTO and Rekap Per Blok LMTO
-- (BRD Laporan Pemeliharaan & Pemupukan v0.2, lampiran hlm. 8-9 dan 20-21).
--
-- Run by the data team (DW owner). DOD only reads it. Nothing is copied: one row per block x day x jobcode x cost
-- component, unpivoted from the 13 detail tables that the other 15 Pemeliharaan reports already read, so LMTO
-- always agrees with them to the rupiah (checked 16 Dec 2026, see 02_verify.sql).
--
-- Same shape as data_fact.fact_biaya_panen (Panen): jobcode_detail = jobcode || '.' || suffix of the BRD sheet
-- (.1 Supervisi, .2 Tenaga Kerja, .304 .307 .309 .311 .314 Premi, .4 Kontrak, .5 Bahan, .6 Alat, .7 Transport,
-- .8 Rental, .9 Lain-lain); uraian = cost group; detil = item; satuan; qty; rupiah.
--   - .3 (Total Premi) is NOT a branch: it is exactly .304 + .307 + .309 + .311 + .314 (2026 total 2,315,028,586.72
--     both ways), so taking it as well would count premi twice.
--   - Rows whose qty and rupiah are both 0/NULL are left out.
--   - luas_blok and total_tbs_kg are repeated on every row (as in the source tables): DOD takes them once per block
--     (snapshot) for Rp/Ha = rupiah / luas_blok and Rp/Kg = rupiah / total_tbs_kg, like the other reports.
--   - Access columns required by DOD (docs/DATA_ACCESS.md): business_unit, afd, ray, ownership, grup, region, gmk,
--     perusahaan, all carried over unchanged.
--   - Open business questions (see PERINTAH_TIM_DATA_LMTO.md): satuan/qty of Premi (now none), Rental (now UNIT),
--     Lain-lain (no unit in the source), Kontrak (HA; hasil_hk and hasil_lainnya not shown).

CREATE OR REPLACE VIEW upkeep.tbl_101002_lmto AS
SELECT t.tanggal, t.grup, t.region, t.gmk, t.perusahaan, t.business_unit, t.ray, t.afd, t.blok, t.ownership, t.tt, t.rut, t.kat,
       t.topografi, t.luas_blok, t.total_tbs_kg, t.jobcode, t.jobcode_name,
       t.jobcode || '.' || v.suf AS jobcode_detail, v.uraian, v.detil, v.satuan, v.qty, v.rupiah
FROM upkeep.tbl_101002_1 t
CROSS JOIN LATERAL (VALUES
  ('1', 'Supervisi', 'Supervisi'::text, 'HK', t.total_hk::numeric, t.total_rp::numeric)
) AS v (suf, uraian, detil, satuan, qty, rupiah)
WHERE COALESCE(v.qty, 0) <> 0 OR COALESCE(v.rupiah, 0) <> 0
UNION ALL
SELECT t.tanggal, t.grup, t.region, t.gmk, t.perusahaan, t.business_unit, t.ray, t.afd, t.blok, t.ownership, t.tt, t.rut, t.kat,
       t.topografi, t.luas_blok, t.total_tbs_kg, t.jobcode, t.jobcode_name,
       t.jobcode || '.' || v.suf AS jobcode_detail, v.uraian, v.detil, v.satuan, v.qty, v.rupiah
FROM upkeep.tbl_101002_2 t
CROSS JOIN LATERAL (VALUES
  ('2', 'Tenaga Kerja', 'TK Single', 'HK', t.tk_single_hk::numeric, t.tk_single_rp::numeric),
  ('2', 'Tenaga Kerja', 'TK FC Suami', 'HK', t.tk_fc_suami_hk, t.tk_fc_suami_rp),
  ('2', 'Tenaga Kerja', 'TK FC Gerdang', 'HK', t.tk_fc_gerdang_hk, t.tk_fc_gerdang_rp)
) AS v (suf, uraian, detil, satuan, qty, rupiah)
WHERE COALESCE(v.qty, 0) <> 0 OR COALESCE(v.rupiah, 0) <> 0
UNION ALL
SELECT t.tanggal, t.grup, t.region, t.gmk, t.perusahaan, t.business_unit, t.ray, t.afd, t.blok, t.ownership, t.tt, t.rut, t.kat,
       t.topografi, t.luas_blok, t.total_tbs_kg, t.jobcode, t.jobcode_name,
       t.jobcode || '.' || v.suf AS jobcode_detail, v.uraian, v.detil, v.satuan, v.qty, v.rupiah
FROM upkeep.tbl_101002_304 t
CROSS JOIN LATERAL (VALUES
  ('304', 'Premi', 'Premi Mandor Pemeliharaan', NULL::text, NULL::numeric, t.total_premi_mandor_pemel_rp::numeric)
) AS v (suf, uraian, detil, satuan, qty, rupiah)
WHERE COALESCE(v.qty, 0) <> 0 OR COALESCE(v.rupiah, 0) <> 0
UNION ALL
SELECT t.tanggal, t.grup, t.region, t.gmk, t.perusahaan, t.business_unit, t.ray, t.afd, t.blok, t.ownership, t.tt, t.rut, t.kat,
       t.topografi, t.luas_blok, t.total_tbs_kg, t.jobcode, t.jobcode_name,
       t.jobcode || '.' || v.suf AS jobcode_detail, v.uraian, v.detil, v.satuan, v.qty, v.rupiah
FROM upkeep.tbl_101002_307 t
CROSS JOIN LATERAL (VALUES
  ('307', 'Premi', 'Premi Kehadiran TK Pemeliharaan', NULL::text, NULL::numeric, t.premi_kehadiran_tk_pemel_rp::numeric),
  ('307', 'Premi', 'Premi Progresif TK Pemeliharaan', NULL::text, NULL::numeric, t.premi_progresif_tk_pemel_rp),
  ('307', 'Premi', 'Premi Lainnya TK Pemeliharaan', NULL::text, NULL::numeric, t.premi_lainnya_tk_pemel_rp),
  ('307', 'Premi', 'Premi Kehadiran Mandor Pemeliharaan', NULL::text, NULL::numeric, t.premi_kehadiran_mdr_pemel_rp),
  ('307', 'Premi', 'Premi Bantuan BBM Mandor Pemeliharaan', NULL::text, NULL::numeric, t.premi_bantuan_bbm_mdr_pemel_rp),
  ('307', 'Premi', 'Premi Lainnya Mandor Pemeliharaan', NULL::text, NULL::numeric, t.premi_lainnya_mdr_pemel_rp),
  ('307', 'Premi', 'Premi Lainnya', NULL::text, NULL::numeric, t.premi_lainnya_rp)
) AS v (suf, uraian, detil, satuan, qty, rupiah)
WHERE COALESCE(v.qty, 0) <> 0 OR COALESCE(v.rupiah, 0) <> 0
UNION ALL
SELECT t.tanggal, t.grup, t.region, t.gmk, t.perusahaan, t.business_unit, t.ray, t.afd, t.blok, t.ownership, t.tt, t.rut, t.kat,
       t.topografi, t.luas_blok, t.total_tbs_kg, t.jobcode, t.jobcode_name,
       t.jobcode || '.' || v.suf AS jobcode_detail, v.uraian, v.detil, v.satuan, v.qty, v.rupiah
FROM upkeep.tbl_101002_309 t
CROSS JOIN LATERAL (VALUES
  ('309', 'Premi', 'Premi Supir/Operator DT', NULL::text, NULL::numeric, t.premi_supir_operator_dt_rp::numeric),
  ('309', 'Premi', 'Premi Supir/Operator MB', NULL::text, NULL::numeric, t.premi_supir_operator_mb_rp),
  ('309', 'Premi', 'Premi Supir/Operator BS', NULL::text, NULL::numeric, t.premi_supir_operator_bs_rp),
  ('309', 'Premi', 'Premi Supir/Operator TR', NULL::text, NULL::numeric, t.premi_supir_operator_tr_rp),
  ('309', 'Premi', 'Premi Supir/Operator TRB', NULL::text, NULL::numeric, t.premi_supir_operator_trb_rp),
  ('309', 'Premi', 'Premi Supir/Operator CANYCOM', NULL::text, NULL::numeric, t.premi_supir_operator_canycom_rp),
  ('309', 'Premi', 'Premi Lainnya', NULL::text, NULL::numeric, t.premi_lainnya_rp)
) AS v (suf, uraian, detil, satuan, qty, rupiah)
WHERE COALESCE(v.qty, 0) <> 0 OR COALESCE(v.rupiah, 0) <> 0
UNION ALL
SELECT t.tanggal, t.grup, t.region, t.gmk, t.perusahaan, t.business_unit, t.ray, t.afd, t.blok, t.ownership, t.tt, t.rut, t.kat,
       t.topografi, t.luas_blok, t.total_tbs_kg, t.jobcode, t.jobcode_name,
       t.jobcode || '.' || v.suf AS jobcode_detail, v.uraian, v.detil, v.satuan, v.qty, v.rupiah
FROM upkeep.tbl_101002_311 t
CROSS JOIN LATERAL (VALUES
  ('311', 'Premi', 'LB-1', 'HA', (COALESCE(t.tus_lb_1_ha, 0) + COALESCE(t.geng_lb_1_ha, 0))::numeric, t.lb_1_rp::numeric),
  ('311', 'Premi', 'LB-2', 'HA', COALESCE(t.tus_lb_2_ha, 0) + COALESCE(t.geng_lb_2_ha, 0), t.lb_2_rp),
  ('311', 'Premi', 'Hari Minggu/Libur', 'HA', t.hari_minggu_libur_ha, t.minggu_libur_rp),
  ('311', 'Premi', 'Hari Raya', 'HA', t.hari_raya_ha, t.hari_raya_rp)
) AS v (suf, uraian, detil, satuan, qty, rupiah)
WHERE COALESCE(v.qty, 0) <> 0 OR COALESCE(v.rupiah, 0) <> 0
UNION ALL
SELECT t.tanggal, t.grup, t.region, t.gmk, t.perusahaan, t.business_unit, t.ray, t.afd, t.blok, t.ownership, t.tt, t.rut, t.kat,
       t.topografi, t.luas_blok, t.total_tbs_kg, t.jobcode, t.jobcode_name,
       t.jobcode || '.' || v.suf AS jobcode_detail, v.uraian, v.detil, v.satuan, v.qty, v.rupiah
FROM upkeep.tbl_101002_314 t
CROSS JOIN LATERAL (VALUES
  ('314', 'Premi', 'Premi Progresif', NULL::text, NULL::numeric, t.total_rp::numeric)
) AS v (suf, uraian, detil, satuan, qty, rupiah)
WHERE COALESCE(v.qty, 0) <> 0 OR COALESCE(v.rupiah, 0) <> 0
UNION ALL
SELECT t.tanggal, t.grup, t.region, t.gmk, t.perusahaan, t.business_unit, t.ray, t.afd, t.blok, t.ownership, t.tt, t.rut, t.kat,
       t.topografi, t.luas_blok, t.total_tbs_kg, t.jobcode, t.jobcode_name,
       t.jobcode || '.' || v.suf AS jobcode_detail, v.uraian, v.detil, v.satuan, v.qty, v.rupiah
FROM upkeep.tbl_101002_4 t
CROSS JOIN LATERAL (VALUES
  ('4', 'Kontrak', 'Kontrak'::text, 'HA', t.hasil_ha::numeric, t.kontrak_rp::numeric)
) AS v (suf, uraian, detil, satuan, qty, rupiah)
WHERE COALESCE(v.qty, 0) <> 0 OR COALESCE(v.rupiah, 0) <> 0
UNION ALL
SELECT t.tanggal, t.grup, t.region, t.gmk, t.perusahaan, t.business_unit, t.ray, t.afd, t.blok, t.ownership, t.tt, t.rut, t.kat,
       t.topografi, t.luas_blok, t.total_tbs_kg, t.jobcode, t.jobcode_name,
       t.jobcode || '.' || v.suf AS jobcode_detail, v.uraian, v.detil, v.satuan, v.qty, v.rupiah
FROM upkeep.tbl_101002_5 t
CROSS JOIN LATERAL (VALUES
  ('5', 'Bahan', 'Adhesive', 'LTR', t.adhesive_ltr::numeric, t.adhesive_rp::numeric),
  ('5', 'Bahan', 'Adjuvant', 'LTR', t.adjuvant_ltr, t.adjuvant_rp),
  ('5', 'Bahan', 'Glifosat', 'LTR', t.glifosat_ltr, t.glifosat_rp),
  ('5', 'Bahan', 'Amonium Glufosinat', 'LTR', t.amonium_glufosinat_ltr, t.amonium_glufosinat_rp),
  ('5', 'Bahan', 'Metil Metsulfuron', 'KG', t.metil_metsulfuron_kg, t.metil_metsulfuron_rp),
  ('5', 'Bahan', 'Triklopir Butoksi Etil Ester', 'LTR', t.triklopir_butoksi_etil_ester_ltr, t.triklopir_butoksi_etil_ester_rp),
  ('5', 'Bahan', COALESCE(NULLIF(t.lainnya_1_nama, ''), 'Lainnya 1'), 'LTR', t.lainnya_1_ltr, t.lainnya_1_rp),
  ('5', 'Bahan', COALESCE(NULLIF(t.lainnya_2_nama, ''), 'Lainnya 2'), 'LTR', t.lainnya_2_ltr, t.lainnya_2_rp),
  ('5', 'Bahan', COALESCE(NULLIF(t.lainnya_3_nama, ''), 'Lainnya 3'), 'KG', t.lainnya_3_kg, t.lainnya_3_rp),
  ('5', 'Bahan', COALESCE(NULLIF(t.lainnya_4_nama, ''), 'Lainnya 4'), 'KG', t.lainnya_4_kg, t.lainnya_4_rp),
  ('5', 'Bahan', COALESCE(NULLIF(t.lainnya_5_nama, ''), 'Lainnya 5'), 'KG', t.lainnya_5_kg, t.lainnya_5_rp),
  ('5', 'Bahan', COALESCE(NULLIF(t.lainnya_6_nama, ''), 'Lainnya 6'), 'KG', t.lainnya_6_kg, t.lainnya_6_rp)
) AS v (suf, uraian, detil, satuan, qty, rupiah)
WHERE COALESCE(v.qty, 0) <> 0 OR COALESCE(v.rupiah, 0) <> 0
UNION ALL
SELECT t.tanggal, t.grup, t.region, t.gmk, t.perusahaan, t.business_unit, t.ray, t.afd, t.blok, t.ownership, t.tt, t.rut, t.kat,
       t.topografi, t.luas_blok, t.total_tbs_kg, t.jobcode, t.jobcode_name,
       t.jobcode || '.' || v.suf AS jobcode_detail, v.uraian, v.detil, v.satuan, v.qty, v.rupiah
FROM upkeep.tbl_101002_6 t
CROSS JOIN LATERAL (VALUES
  ('6', 'Alat', 'Masker Anti Polusi (Filter Karbon Aktif)', 'PCS', t.masker_anti_polusi_filter_karbon_aktif_pcs::numeric, t.masker_anti_polusi_filter_karbon_aktif_rp::numeric),
  ('6', 'Alat', 'Helm Proyek "MSA Original"', 'PCS', t.helm_proyek_msa_original_pcs, t.helm_proyek_msa_original_rp),
  ('6', 'Alat', 'Pelindung Wajah/Faceshield Safe T-Clear', 'PCS', t.pelindung_wajah_faceshield_safe_t_clear_pcs, t.pelindung_wajah_faceshield_safe_t_clear_rp),
  ('6', 'Alat', 'Rubber Gloves', 'PCS', t.rubber_gloves_pcs, t.rubber_gloves_rp),
  ('6', 'Alat', 'Safety Glasses', 'PCS', t.safety_glasses_pcs, t.safety_glasses_rp),
  ('6', 'Alat', 'Apron Chemical Safety Cloth', 'PCS', t.apron_chemical_safety_cloth_pcs, t.apron_chemical_safety_cloth_rp),
  ('6', 'Alat', 'SA 15 Sprayer', 'PCS', t.sa_15_sprayer_pcs, t.sa_15_sprayer_rp),
  ('6', 'Alat', 'Sepatu AP', 'PCS', t.sepatu_ap_pcs, t.sepatu_ap_rp),
  ('6', 'Alat', 'Dust Mask', 'PCS', t.dust_mask_pcs, t.dust_mask_rp),
  ('6', 'Alat', 'MHS', 'PCS', t.mhs_pcs, t.mhs_rp),
  ('6', 'Alat', COALESCE(NULLIF(t.lainnya_1_nama, ''), 'Lainnya 1'), 'PCS', t.lainnya_1_pcs, t.lainnya_1_rp),
  ('6', 'Alat', COALESCE(NULLIF(t.lainnya_2_nama, ''), 'Lainnya 2'), 'PCS', t.lainnya_2_pcs, t.lainnya_2_rp),
  ('6', 'Alat', COALESCE(NULLIF(t.lainnya_3_nama, ''), 'Lainnya 3'), 'PCS', t.lainnya_3_pcs, t.lainnya_3_rp),
  ('6', 'Alat', COALESCE(NULLIF(t.lainnya_4_nama, ''), 'Lainnya 4'), 'PCS', t.lainnya_4_pcs, t.lainnya_4_rp),
  ('6', 'Alat', COALESCE(NULLIF(t.lainnya_5_nama, ''), 'Lainnya 5'), 'PCS', t.lainnya_5_pcs, t.lainnya_5_rp),
  ('6', 'Alat', COALESCE(NULLIF(t.lainnya_6_nama, ''), 'Lainnya 6'), 'PCS', t.lainnya_6_pcs, t.lainnya_6_rp)
) AS v (suf, uraian, detil, satuan, qty, rupiah)
WHERE COALESCE(v.qty, 0) <> 0 OR COALESCE(v.rupiah, 0) <> 0
UNION ALL
SELECT t.tanggal, t.grup, t.region, t.gmk, t.perusahaan, t.business_unit, t.ray, t.afd, t.blok, t.ownership, t.tt, t.rut, t.kat,
       t.topografi, t.luas_blok, t.total_tbs_kg, t.jobcode, t.jobcode_name,
       t.jobcode || '.' || v.suf AS jobcode_detail, v.uraian, v.detil, v.satuan, v.qty, v.rupiah
FROM upkeep.tbl_101002_7 t
CROSS JOIN LATERAL (VALUES
  ('7', 'Transport', 'DT', 'KM', t.dt_km::numeric, t.dt_rp::numeric),
  ('7', 'Transport', 'MB', 'KM', t.mb_km, t.mb_rp),
  ('7', 'Transport', 'BS', 'KM', t.bs_km, t.bs_rp),
  ('7', 'Transport', 'TR', 'HM', t.tr_hm, t.tr_rp),
  ('7', 'Transport', 'TRB', 'HM', t.trb_hm, t.trb_rp),
  ('7', 'Transport', 'CANYCOM', 'HM', t.canycom_hm, t.canycom_rp)
) AS v (suf, uraian, detil, satuan, qty, rupiah)
WHERE COALESCE(v.qty, 0) <> 0 OR COALESCE(v.rupiah, 0) <> 0
UNION ALL
SELECT t.tanggal, t.grup, t.region, t.gmk, t.perusahaan, t.business_unit, t.ray, t.afd, t.blok, t.ownership, t.tt, t.rut, t.kat,
       t.topografi, t.luas_blok, t.total_tbs_kg, t.jobcode, t.jobcode_name,
       t.jobcode || '.' || v.suf AS jobcode_detail, v.uraian, v.detil, v.satuan, v.qty, v.rupiah
FROM upkeep.tbl_101002_8 t
CROSS JOIN LATERAL (VALUES
  ('8', 'Rental', 'Rental'::text, 'UNIT', t.rental_unit::numeric, t.total_rental_rp::numeric)
) AS v (suf, uraian, detil, satuan, qty, rupiah)
WHERE COALESCE(v.qty, 0) <> 0 OR COALESCE(v.rupiah, 0) <> 0
UNION ALL
SELECT t.tanggal, t.grup, t.region, t.gmk, t.perusahaan, t.business_unit, t.ray, t.afd, t.blok, t.ownership, t.tt, t.rut, t.kat,
       t.topografi, t.luas_blok, t.total_tbs_kg, t.jobcode, t.jobcode_name,
       t.jobcode || '.' || v.suf AS jobcode_detail, v.uraian, v.detil, v.satuan, v.qty, v.rupiah
FROM upkeep.tbl_101002_9 t
CROSS JOIN LATERAL (VALUES
  ('9', 'Lain-lain', 'Lainnya 1', NULL::text, t.lainnya_qty_1::numeric, t.lainnya_1_rp::numeric),
  ('9', 'Lain-lain', 'Lainnya 2', NULL::text, t.lainnya_qty_2, t.lainnya_2_rp),
  ('9', 'Lain-lain', 'Lainnya 3', NULL::text, t.lainnya_qty_3, t.lainnya_3_rp)
) AS v (suf, uraian, detil, satuan, qty, rupiah)
WHERE COALESCE(v.qty, 0) <> 0 OR COALESCE(v.rupiah, 0) <> 0;

-- DOD reads with its existing read-only account (same grant as the other upkeep tables):
-- GRANT SELECT ON upkeep.tbl_101002_lmto TO <akun DOD DW>;
