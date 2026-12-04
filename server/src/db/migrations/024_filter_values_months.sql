-- Filter values master: the months of a value are one list per row (instead of one row per month), ~12× fewer rows.
-- The master is rebuilt from the sources (it is a copy of source values), so the rows written in the old shape are
-- dropped and every dataset is built again on the next catch-up / night.
TRUNCATE dor_filter_value;
DELETE FROM dor_filter_value_build;
ALTER TABLE dor_filter_value DROP COLUMN IF EXISTS month;
ALTER TABLE dor_filter_value ADD COLUMN IF NOT EXISTS months text[] NOT NULL DEFAULT '{}';
