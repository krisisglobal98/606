-- dod-gate · batch 1 · read access for the EXISTING DOD account dodmin (DOD_DB_USER), owner's decision 10 Dec 2026:
-- no dedicated role yet, server and data are development. Only GRANT SELECT / USAGE: no view, function or other object
-- is created in any DOPIMS database. Run by the DOPIMS team / DBA as the database owner. DOD does not run this file.
--
-- Never granted: ms_tenant (database credentials), ms_user_*, any write privilege, CREATE, EXECUTE.
-- dod-gate reads only inside BEGIN READ ONLY with statement_timeout and lock_timeout.

-- =====================================================================================================================
-- Part A · every PT database dor_apims_<alias> (79 locally). Run in each one, e.g.
--   for each db: psql -U postgres -d <db> -v ON_ERROR_STOP=1 -f batch1_grant.sql   (Part A only)
-- =====================================================================================================================
BEGIN;
DO $$ BEGIN EXECUTE format('GRANT CONNECT ON DATABASE %I TO dodmin', current_database()); END $$;
GRANT USAGE ON SCHEMA "FieldOperation" TO dodmin;
GRANT SELECT ON
  "FieldOperation".trx_harvest,
  "FieldOperation".trx_harvest_quality,
  "FieldOperation".trx_bjr_monthly,
  "FieldOperation".trx_taksasi_header,
  "FieldOperation".trx_taksasi_detail,
  "FieldOperation".trx_taksasi_pokok,
  "FieldOperation".trx_spb_header,
  "FieldOperation".trx_spb_detail,
  "FieldOperation".trx_spb_pemuat
TO dodmin;
COMMIT;

-- =====================================================================================================================
-- Part B · dor_apims_master only (in addition to docs/sql/dor_apims_master/02_grant.sql, which is already applied).
-- Column grants: only what the batch 1 reports show or filter on.
-- =====================================================================================================================
-- BEGIN;
-- GRANT SELECT (id, businessunit_id, division_id, businessunitdivision_id, estate_id, rayon_id, code, name,
--               block_hectarage, planted_hectarage, total_stand, productive_stand, tahun_lc, tanggal_tanam,
--               statustanaman_id, is_active, is_deleted, valid_from, valid_to)            ON public.ms_block        TO dodmin;
-- GRANT SELECT (id, businessunit_id, division_id, holiday_type_id, code, name, date, is_active, is_deleted)
--                                                                                         ON public.ms_holiday      TO dodmin;
-- GRANT SELECT (id, code, name, is_active, is_deleted)                                    ON public.ms_holiday_type TO dodmin;
-- GRANT SELECT (id, code, name, is_active, is_deleted)                                    ON public.ms_fruitquality TO dodmin;
-- GRANT SELECT (id, code, name, registration_no, businessunit_id, is_active, is_deleted)  ON public.ms_vehicle      TO dodmin;
-- COMMIT;

-- Verify (as dodmin): SELECT has_schema_privilege('FieldOperation','USAGE'),
--   has_table_privilege('"FieldOperation".trx_harvest','SELECT');   -- both true
