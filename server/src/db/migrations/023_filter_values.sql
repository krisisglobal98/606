-- Filter values master (Analisis / Laporan dropdowns): the distinct values of each filter field of a dataset, built
-- from the source once (when the dataset is created or changed, every night, or on request), so opening a dropdown
-- reads this table instead of scanning the warehouse. Each row keeps the organization values of its source rows
-- (BU, group, region, company, ownership, rayon, division) and the month, so a user's list is filtered by the same
-- data access rules as the reports (guard.ts tupleAllowed = rowPredicate) and by the filter period.
-- Additive only: new tables, nothing else changes.

CREATE TABLE IF NOT EXISTS dor_filter_value (
  dataset_id text NOT NULL REFERENCES dor_dataset(id) ON DELETE CASCADE,
  field      text NOT NULL,
  src        text NOT NULL,
  month      date,
  bu         text,
  grp        text,
  reg        text,
  comp       text,
  own        text,
  ray        text,
  div        text,
  value      text NOT NULL
);
CREATE INDEX IF NOT EXISTS dor_filter_value_ds_field_idx ON dor_filter_value (dataset_id, field);

CREATE TABLE IF NOT EXISTS dor_filter_value_build (
  dataset_id         text PRIMARY KEY REFERENCES dor_dataset(id) ON DELETE CASCADE,
  -- The dataset version the values were built from: a changed dataset makes them stale (live query until rebuilt).
  dataset_updated_at timestamptz,
  fields             text[] NOT NULL DEFAULT '{}',
  status             text NOT NULL CHECK (status IN ('building', 'ok', 'failed')),
  error_code         text,
  row_count          integer,
  duration_ms        integer,
  built_at           timestamptz NOT NULL DEFAULT now()
);
