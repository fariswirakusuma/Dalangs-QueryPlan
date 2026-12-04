CREATE TABLE devices (
  device_id INTEGER PRIMARY KEY AUTOINCREMENT,
  device_name TEXT NOT NULL,
  location TEXT NOT NULL
);

CREATE TABLE device_status (
  status TEXT PRIMARY KEY,
  description TEXT NOT NULL
) WITHOUT ROWID;

CREATE TABLE sensor_readings (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  device_id INTEGER NOT NULL,
  status TEXT NOT NULL,
  value REAL NOT NULL,
  payload BLOB,
  recorded_at TEXT NOT NULL,
  CONSTRAINT fk_sensor_device FOREIGN KEY (device_id) REFERENCES devices (device_id)
);
