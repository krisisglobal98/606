-- Verification of upkeep.tbl_101002_lmto after 01_view_tbl_101002_lmto.sql. Read only.
-- Every cost group of LMTO must equal the total column of its source table, to the rupiah, for any period.
-- Expected: every row sama = true. The '3' line (Total Premi) has no LMTO side on purpose; it must equal the sum of
-- 304 + 307 + 309 + 311 + 314 (last query).
-- Checked by DOD on 16 Dec 2026 against the SELECT of the view (Nov 2026 and full year 2026): all equal.

\set dari '2026-11-01'
\set sampai '2026-12-01'

WITH l AS (
  SELECT split_part(jobcode_detail, '.', 2) AS suf, sum(rupiah) AS rp, count(*) AS baris
  FROM upkeep.tbl_101002_lmto WHERE tanggal >= :'dari' AND tanggal < :'sampai' GROUP BY 1
), s AS (
            SELECT '1' AS suf, sum(total_rp) AS rp FROM upkeep.tbl_101002_1   WHERE tanggal >= :'dari' AND tanggal < :'sampai'
  UNION ALL SELECT '2',   sum(total_upah_tk_rp)            FROM upkeep.tbl_101002_2   WHERE tanggal >= :'dari' AND tanggal < :'sampai'
  UNION ALL SELECT '304', sum(total_premi_mandor_pemel_rp) FROM upkeep.tbl_101002_304 WHERE tanggal >= :'dari' AND tanggal < :'sampai'
  UNION ALL SELECT '307', sum(total_rp)                    FROM upkeep.tbl_101002_307 WHERE tanggal >= :'dari' AND tanggal < :'sampai'
  UNION ALL SELECT '309', sum(total_rp)                    FROM upkeep.tbl_101002_309 WHERE tanggal >= :'dari' AND tanggal < :'sampai'
  UNION ALL SELECT '311', sum(total_lb_rp)                 FROM upkeep.tbl_101002_311 WHERE tanggal >= :'dari' AND tanggal < :'sampai'
  UNION ALL SELECT '314', sum(total_rp)                    FROM upkeep.tbl_101002_314 WHERE tanggal >= :'dari' AND tanggal < :'sampai'
  UNION ALL SELECT '4',   sum(kontrak_rp)                  FROM upkeep.tbl_101002_4   WHERE tanggal >= :'dari' AND tanggal < :'sampai'
  UNION ALL SELECT '5',   sum(total_bahan_rp)              FROM upkeep.tbl_101002_5   WHERE tanggal >= :'dari' AND tanggal < :'sampai'
  UNION ALL SELECT '6',   sum(total_alat_rp)               FROM upkeep.tbl_101002_6   WHERE tanggal >= :'dari' AND tanggal < :'sampai'
  UNION ALL SELECT '7',   sum(total_transport_rp)          FROM upkeep.tbl_101002_7   WHERE tanggal >= :'dari' AND tanggal < :'sampai'
  UNION ALL SELECT '8',   sum(total_rental_rp)             FROM upkeep.tbl_101002_8   WHERE tanggal >= :'dari' AND tanggal < :'sampai'
  UNION ALL SELECT '9',   sum(total_lainnya_rp)            FROM upkeep.tbl_101002_9   WHERE tanggal >= :'dari' AND tanggal < :'sampai'
)
SELECT s.suf, s.rp AS sumber, l.rp AS lmto, l.baris, COALESCE(s.rp, 0) = COALESCE(l.rp, 0) AS sama
FROM s LEFT JOIN l USING (suf) ORDER BY 1;

-- Total Premi (.3) = sum of the premi groups of LMTO.
SELECT (SELECT sum(total_premi_rp) FROM upkeep.tbl_101002_3 WHERE tanggal >= :'dari' AND tanggal < :'sampai') AS total_premi,
       (SELECT sum(rupiah) FROM upkeep.tbl_101002_lmto WHERE uraian = 'Premi' AND tanggal >= :'dari' AND tanggal < :'sampai') AS premi_lmto;

-- Access columns DOD needs must be filled (expected 0).
SELECT count(*) FILTER (WHERE business_unit IS NULL OR business_unit = '') AS tanpa_bu,
       count(*) FILTER (WHERE afd IS NULL OR afd = '') AS tanpa_afd
FROM upkeep.tbl_101002_lmto WHERE tanggal >= :'dari' AND tanggal < :'sampai';
