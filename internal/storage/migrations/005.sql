ALTER TABLE ai_usage ADD COLUMN cache_write_tokens INTEGER;
ALTER TABLE ai_usage ADD COLUMN credits REAL;
ALTER TABLE ai_usage ADD COLUMN reasoning_tokens INTEGER;

ALTER TABLE ai_quota RENAME TO ai_quota_old;
CREATE TABLE ai_quota (
  source TEXT NOT NULL, provider TEXT NOT NULL, account TEXT NOT NULL, scope TEXT NOT NULL,
  at_ms INTEGER NOT NULL, balance_micros INTEGER, currency TEXT,
  remaining REAL, capacity REAL, unit TEXT, used_pct REAL, reset_ms INTEGER,
  CHECK((balance_micros IS NULL) = (currency IS NULL)),
  PRIMARY KEY(source,provider,account,scope,at_ms)
) STRICT, WITHOUT ROWID;
INSERT INTO ai_quota SELECT * FROM ai_quota_old;
ALTER TABLE ai_quota ADD COLUMN credit_limit REAL;
ALTER TABLE ai_quota ADD COLUMN credits_left REAL;
DROP TABLE ai_quota_old;
PRAGMA user_version=5;
