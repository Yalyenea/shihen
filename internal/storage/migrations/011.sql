ALTER TABLE sys_metrics ADD COLUMN rollup_start_ms INTEGER;
ALTER TABLE app_sys_metrics ADD COLUMN rollup_end_ms INTEGER;

CREATE TABLE system_rollup (
  id INTEGER PRIMARY KEY CHECK(id=1),
  hourly_before INTEGER NOT NULL,
  daily_before INTEGER NOT NULL
) STRICT;
INSERT INTO system_rollup VALUES(1,0,0);

ALTER TABLE key_code_stats RENAME TO old_codes;
CREATE TABLE key_code_stats (
  minute_ms INTEGER NOT NULL REFERENCES key_stats(minute_ms) ON DELETE CASCADE,
  key_code INTEGER NOT NULL CHECK(key_code >= 0 AND key_code <= 255),
  hits INTEGER NOT NULL CHECK(hits > 0),
  PRIMARY KEY(minute_ms, key_code)
) STRICT, WITHOUT ROWID;
INSERT INTO key_code_stats SELECT * FROM old_codes ORDER BY minute_ms,key_code;
DROP TABLE old_codes;

ALTER TABLE key_combo_stats RENAME TO old_combos;
CREATE TABLE key_combo_stats (
  minute_ms INTEGER NOT NULL REFERENCES key_stats(minute_ms) ON DELETE CASCADE,
  combo TEXT NOT NULL,
  hits INTEGER NOT NULL CHECK(hits > 0),
  PRIMARY KEY(minute_ms, combo)
) STRICT, WITHOUT ROWID;
INSERT INTO key_combo_stats SELECT * FROM old_combos ORDER BY minute_ms,combo;
DROP TABLE old_combos;

ALTER TABLE key_shortcut RENAME TO old_shortcuts;
CREATE TABLE key_shortcut (
  minute_ms INTEGER NOT NULL REFERENCES key_stats(minute_ms) ON DELETE CASCADE,
  chord INTEGER NOT NULL CHECK(chord BETWEEN 1 AND 6),
  hits INTEGER NOT NULL CHECK(hits > 0),
  PRIMARY KEY(minute_ms,chord)
) STRICT, WITHOUT ROWID;
INSERT INTO key_shortcut SELECT * FROM old_shortcuts ORDER BY minute_ms,chord;
DROP TABLE old_shortcuts;

ALTER TABLE ai_quota RENAME TO old_quotas;
CREATE TABLE ai_quota_series (
  id INTEGER PRIMARY KEY,
  source TEXT NOT NULL, provider TEXT NOT NULL, account TEXT NOT NULL, scope TEXT NOT NULL,
  UNIQUE(source,provider,account,scope)
) STRICT;
INSERT INTO ai_quota_series(source,provider,account,scope)
SELECT DISTINCT source,provider,account,scope FROM old_quotas;

CREATE TABLE ai_quota (
  series INTEGER NOT NULL REFERENCES ai_quota_series(id),
  at_ms INTEGER NOT NULL, balance_micros INTEGER, currency TEXT,
  remaining REAL, capacity REAL, unit TEXT, used_pct REAL, reset_ms INTEGER,
  credit_limit REAL, credits_left REAL,
  CHECK((balance_micros IS NULL) = (currency IS NULL)),
  PRIMARY KEY(series,at_ms)
) STRICT, WITHOUT ROWID;
INSERT INTO ai_quota
SELECT s.id,at_ms,balance_micros,currency,remaining,capacity,unit,used_pct,reset_ms,credit_limit,credits_left
FROM old_quotas JOIN ai_quota_series s USING(source,provider,account,scope) ORDER BY 1,2;
DROP TABLE old_quotas;
CREATE INDEX ai_quota_time ON ai_quota(at_ms);

-- Use short rowids in both secondary indexes instead of copying the event ID into each one.
ALTER TABLE ai_usage RENAME TO old_usage;
CREATE TABLE ai_usage (
  source TEXT NOT NULL, event_id ANY NOT NULL, at_ms INTEGER NOT NULL,
  series INTEGER NOT NULL REFERENCES ai_series(id),
  input_tokens INTEGER, output_tokens INTEGER, cached_tokens INTEGER,
  requests INTEGER, reasoning_tokens INTEGER, cache_write_tokens INTEGER,
  estimated_usd_micros INTEGER CHECK(estimated_usd_micros >= 0),
  CHECK(input_tokens IS NOT NULL OR output_tokens IS NOT NULL),
  PRIMARY KEY(source,event_id)
) STRICT;
INSERT INTO ai_usage SELECT * FROM old_usage ORDER BY at_ms;
DROP TABLE old_usage;
CREATE INDEX ai_usage_time ON ai_usage(at_ms);
CREATE INDEX ai_usage_series ON ai_usage(series);

PRAGMA user_version=11;
