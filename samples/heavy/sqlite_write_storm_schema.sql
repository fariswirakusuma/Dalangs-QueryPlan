-- SQLite write-heavy telemetry log.
-- DDL cannot carry a row count or write rate: set Write rate >= 500 rows/s in
-- the catalog editor (or use the built-in sqlite_sensor_log preset) to see
-- WRITE_AMPLIFICATION_REJECT. The write statements in sqlite_write_storm.sql
-- classify as destructive either way and never execute.
PRAGMA journal_mode = WAL;

CREATE TABLE telemetry_events (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  device_id INTEGER NOT NULL,
  status TEXT NOT NULL,
  payload BLOB,
  recorded_at TEXT NOT NULL
);

CREATE INDEX idx_telemetry_device ON telemetry_events (device_id);
CREATE INDEX idx_telemetry_recorded ON telemetry_events (recorded_at);
