CREATE TABLE app_usage (
  session_id TEXT PRIMARY KEY NOT NULL,
  start_ms INTEGER NOT NULL, end_ms INTEGER NOT NULL CHECK(end_ms > start_ms),
  kind TEXT NOT NULL CHECK(kind IN ('active','idle','unfiltered')),
  app_id TEXT, app_name TEXT,
  switched INTEGER NOT NULL CHECK(switched IN (0,1)),
  CHECK((kind='idle' AND app_id IS NULL AND app_name IS NULL AND switched=0)
     OR (kind<>'idle' AND app_id IS NOT NULL AND app_name IS NOT NULL))
) STRICT;
CREATE INDEX app_usage_end ON app_usage(end_ms);

CREATE TABLE key_stats (
  minute_ms INTEGER PRIMARY KEY CHECK(minute_ms % 60000 = 0),
  observed_ms INTEGER NOT NULL CHECK(observed_ms > 0),
  alpha INTEGER NOT NULL, digit INTEGER NOT NULL, enter_key INTEGER NOT NULL,
  backspace INTEGER NOT NULL, modifier INTEGER NOT NULL, shortcut INTEGER NOT NULL,
  arrow INTEGER NOT NULL, space INTEGER NOT NULL, other INTEGER NOT NULL,
  CHECK(min(alpha,digit,enter_key,backspace,modifier,shortcut,arrow,space,other) >= 0)
) STRICT;
CREATE TABLE key_shortcut (
  minute_ms INTEGER NOT NULL REFERENCES key_stats(minute_ms) ON DELETE CASCADE,
  chord INTEGER NOT NULL CHECK(chord BETWEEN 1 AND 6),
  hits INTEGER NOT NULL CHECK(hits > 0),
  PRIMARY KEY(minute_ms,chord)
) STRICT;

CREATE TABLE sys_metrics (
  minute_ms INTEGER PRIMARY KEY CHECK(minute_ms % 60000 = 0),
  at_ms INTEGER NOT NULL CHECK(at_ms >= minute_ms AND at_ms < minute_ms+60000),
  cpu_pct REAL, load1 REAL, mem_used INTEGER, mem_total INTEGER,
  swap_used INTEGER, swap_total INTEGER, disk_used INTEGER, disk_total INTEGER,
  read_bps REAL, write_bps REAL, rx_bps REAL, tx_bps REAL,
  battery_pct REAL, charging INTEGER CHECK(charging IN (0,1)),
  on_ac INTEGER CHECK(on_ac IN (0,1)), thermal TEXT
) STRICT;

CREATE TABLE ai_usage (
  source TEXT NOT NULL, event_id TEXT NOT NULL, at_ms INTEGER NOT NULL,
  provider TEXT NOT NULL, account TEXT NOT NULL, agent TEXT NOT NULL, model TEXT NOT NULL,
  session_hash TEXT, input_tokens INTEGER, output_tokens INTEGER, cached_tokens INTEGER,
  requests INTEGER, cost_usd_micros INTEGER,
  cost_kind TEXT CHECK(cost_kind IN ('reported','estimated')),
  CHECK((cost_usd_micros IS NULL) = (cost_kind IS NULL)),
  PRIMARY KEY(source,event_id)
) STRICT;
CREATE INDEX ai_usage_time ON ai_usage(at_ms);
CREATE TABLE ai_quota (
  source TEXT NOT NULL, provider TEXT NOT NULL, account TEXT NOT NULL, scope TEXT NOT NULL,
  at_ms INTEGER NOT NULL, balance_micros INTEGER, currency TEXT,
  remaining REAL, capacity REAL, unit TEXT, used_pct REAL, reset_ms INTEGER,
  CHECK((balance_micros IS NULL) = (currency IS NULL)),
  PRIMARY KEY(source,provider,account,scope)
) STRICT;
CREATE TABLE ai_cursor (
  source TEXT NOT NULL, stream_hash TEXT NOT NULL, generation TEXT NOT NULL,
  position INTEGER NOT NULL CHECK(position >= 0), updated_ms INTEGER NOT NULL,
  PRIMARY KEY(source,stream_hash)
) STRICT;
PRAGMA user_version=1;
