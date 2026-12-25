ALTER TABLE ai_quota RENAME TO old_quota;
CREATE TABLE ai_quota_state (
  id INTEGER PRIMARY KEY,
  balance_micros INTEGER, currency TEXT,
  remaining REAL, capacity REAL, unit TEXT, used_pct REAL, reset_ms INTEGER,
  credit_limit REAL, credits_left REAL,
  CHECK((balance_micros IS NULL) = (currency IS NULL))
) STRICT;
INSERT INTO ai_quota_state(balance_micros,currency,remaining,capacity,unit,used_pct,reset_ms,credit_limit,credits_left)
SELECT DISTINCT balance_micros,currency,remaining,capacity,unit,used_pct,reset_ms,credit_limit,credits_left FROM old_quota;
CREATE INDEX ai_quota_lookup ON ai_quota_state(reset_ms,remaining,balance_micros,credits_left);

CREATE TABLE ai_quota (
  series INTEGER NOT NULL REFERENCES ai_quota_series(id),
  at_ms INTEGER NOT NULL,
  state INTEGER NOT NULL REFERENCES ai_quota_state(id),
  PRIMARY KEY(series,at_ms)
) STRICT, WITHOUT ROWID;
INSERT INTO ai_quota
SELECT q.series,q.at_ms,s.id FROM old_quota q JOIN ai_quota_state s
 ON (s.reset_ms,s.remaining,s.balance_micros,s.credits_left,s.currency,s.capacity,s.unit,s.used_pct,s.credit_limit)
 IS (q.reset_ms,q.remaining,q.balance_micros,q.credits_left,q.currency,q.capacity,q.unit,q.used_pct,q.credit_limit)
ORDER BY 1,2;
DROP TABLE old_quota;

ALTER TABLE ai_usage RENAME TO old_usage;
CREATE TABLE ai_usage (
  source TEXT NOT NULL, event_id ANY, at_ms INTEGER NOT NULL,
  series INTEGER NOT NULL REFERENCES ai_series(id),
  input_tokens INTEGER, output_tokens INTEGER, cached_tokens INTEGER,
  requests INTEGER, reasoning_tokens INTEGER, cache_write_tokens INTEGER,
  estimated_usd_micros INTEGER CHECK(estimated_usd_micros >= 0),
  events INTEGER NOT NULL DEFAULT 1, counted INTEGER, last_ms INTEGER,
  CHECK(input_tokens IS NOT NULL OR output_tokens IS NOT NULL),
  CHECK((event_id IS NOT NULL AND events=1 AND last_ms IS NULL AND counted IS NULL)
     OR (event_id IS NULL AND events>0 AND last_ms IS NOT NULL AND last_ms>=at_ms
         AND last_ms/1800000=at_ms/1800000 AND counted IS NOT NULL AND counted BETWEEN 0 AND events))
) STRICT;
INSERT INTO ai_usage SELECT *,1,NULL,NULL FROM old_usage ORDER BY at_ms;
DROP TABLE old_usage;
CREATE INDEX ai_usage_event ON ai_usage(substr(event_id,1,8)) WHERE event_id IS NOT NULL;
CREATE UNIQUE INDEX ai_usage_sealed ON ai_usage(series,at_ms/1800000,source) WHERE event_id IS NULL;
CREATE INDEX ai_usage_time ON ai_usage(at_ms);
CREATE INDEX ai_usage_series ON ai_usage(series);

CREATE TABLE system_anomaly (
  start_ms INTEGER NOT NULL,
  kind TEXT NOT NULL CHECK(kind IN ('cpu','gpu','pressure','stall')),
  end_ms INTEGER NOT NULL,
  peak_ms INTEGER NOT NULL CHECK(start_ms<=peak_ms AND peak_ms<=end_ms),
  peak REAL NOT NULL CHECK(peak>=0),
  app_name TEXT NOT NULL,
  app_value REAL NOT NULL CHECK(app_value>=0),
  PRIMARY KEY(start_ms,kind)
) STRICT, WITHOUT ROWID;
CREATE INDEX system_anomaly_time ON system_anomaly(peak_ms DESC,kind);

CREATE TABLE storage_days (
  day TEXT PRIMARY KEY, measured_ms INTEGER NOT NULL,
  apps INTEGER NOT NULL, keys INTEGER NOT NULL, system INTEGER NOT NULL,
  app_system INTEGER NOT NULL, ai_usage INTEGER NOT NULL, quotas INTEGER NOT NULL,
  accounts INTEGER NOT NULL, other INTEGER NOT NULL, free INTEGER NOT NULL,
  hourly_before INTEGER NOT NULL, daily_before INTEGER NOT NULL
) STRICT, WITHOUT ROWID;

PRAGMA user_version=12;
