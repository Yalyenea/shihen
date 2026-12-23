ALTER TABLE sys_metrics RENAME TO sys_metrics_v5;
CREATE TABLE sys_metrics (
  minute_ms INTEGER PRIMARY KEY CHECK(minute_ms % 60000 = 0),
  at_ms INTEGER NOT NULL CHECK(at_ms >= minute_ms AND at_ms < minute_ms+60000),
  cpu_pct_sum REAL NOT NULL, cpu_pct_n INTEGER NOT NULL,
  gpu_pct_sum REAL NOT NULL, gpu_pct_n INTEGER NOT NULL,
  gpu_mem_used_sum REAL NOT NULL, gpu_mem_used_n INTEGER NOT NULL,
  load1_sum REAL NOT NULL, load1_n INTEGER NOT NULL,
  mem_used_sum REAL NOT NULL, mem_used_n INTEGER NOT NULL,
  mem_total_sum REAL NOT NULL, mem_total_n INTEGER NOT NULL,
  swap_used_sum REAL NOT NULL, swap_used_n INTEGER NOT NULL,
  swap_total_sum REAL NOT NULL, swap_total_n INTEGER NOT NULL,
  disk_used_sum REAL NOT NULL, disk_used_n INTEGER NOT NULL,
  disk_total_sum REAL NOT NULL, disk_total_n INTEGER NOT NULL,
  read_bps_sum REAL NOT NULL, read_bps_n INTEGER NOT NULL,
  write_bps_sum REAL NOT NULL, write_bps_n INTEGER NOT NULL,
  rx_bps_sum REAL NOT NULL, rx_bps_n INTEGER NOT NULL,
  tx_bps_sum REAL NOT NULL, tx_bps_n INTEGER NOT NULL,
  battery_pct_sum REAL NOT NULL, battery_pct_n INTEGER NOT NULL,
  cpu_pct_peak REAL, mem_used_peak INTEGER,
  charging INTEGER CHECK(charging IN (0,1)),
  on_ac INTEGER CHECK(on_ac IN (0,1)), thermal TEXT
) STRICT;

INSERT INTO sys_metrics SELECT minute_ms,at_ms,
  coalesce(cpu_pct,0),cpu_pct IS NOT NULL,
  coalesce(gpu_pct,0),gpu_pct IS NOT NULL,
  coalesce(gpu_mem_used,0),gpu_mem_used IS NOT NULL,
  coalesce(load1,0),load1 IS NOT NULL,
  coalesce(mem_used,0),mem_used IS NOT NULL,
  coalesce(mem_total,0),mem_total IS NOT NULL,
  coalesce(swap_used,0),swap_used IS NOT NULL,
  coalesce(swap_total,0),swap_total IS NOT NULL,
  coalesce(disk_used,0),disk_used IS NOT NULL,
  coalesce(disk_total,0),disk_total IS NOT NULL,
  coalesce(read_bps,0),read_bps IS NOT NULL,
  coalesce(write_bps,0),write_bps IS NOT NULL,
  coalesce(rx_bps,0),rx_bps IS NOT NULL,
  coalesce(tx_bps,0),tx_bps IS NOT NULL,
  coalesce(battery_pct,0),battery_pct IS NOT NULL,
  cpu_pct,mem_used,charging,on_ac,thermal
 FROM sys_metrics_v5;
DROP TABLE sys_metrics_v5;
PRAGMA user_version=6;
