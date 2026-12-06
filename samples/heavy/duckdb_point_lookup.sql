-- Primary-key point lookup on the dw000 catalog.
-- The id column is the declared BIGINT PRIMARY KEY, so a row-store profile
-- plans an IndexScan here. The declared DuckDB profile is columnar and prefers
-- a row-group SeqScan (FULL_SCAN_OPTIMAL); see samples/heavy/README.md.
SELECT id, tenant_id, amount
FROM dw000_t00
WHERE id = 424242;
