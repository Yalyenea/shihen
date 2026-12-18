ALTER TABLE sys_metrics ADD COLUMN gpu_pct REAL;
ALTER TABLE sys_metrics ADD COLUMN gpu_mem_used INTEGER;

CREATE TABLE app_sys_metrics (
  minute_ms INTEGER NOT NULL CHECK(minute_ms % 60000 = 0),
  app_id TEXT NOT NULL,
  app_name TEXT NOT NULL,
  samples INTEGER NOT NULL CHECK(samples > 0),
  observed_ms INTEGER NOT NULL CHECK(observed_ms >= 0),
  cpu_ms INTEGER NOT NULL CHECK(cpu_ms >= 0),
  gpu_ms INTEGER NOT NULL CHECK(gpu_ms >= 0),
  mem_bytes_sum INTEGER NOT NULL CHECK(mem_bytes_sum >= 0),
  mem_bytes_max INTEGER NOT NULL CHECK(mem_bytes_max >= 0),
  disk_read_bytes INTEGER NOT NULL CHECK(disk_read_bytes >= 0),
  disk_write_bytes INTEGER NOT NULL CHECK(disk_write_bytes >= 0),
  net_rx_bytes INTEGER NOT NULL CHECK(net_rx_bytes >= 0),
  net_tx_bytes INTEGER NOT NULL CHECK(net_tx_bytes >= 0),
  PRIMARY KEY(minute_ms, app_id)
) STRICT;

PRAGMA user_version=2;
