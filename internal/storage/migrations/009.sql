ALTER TABLE ai_usage ADD COLUMN estimated_usd_micros INTEGER CHECK(estimated_usd_micros >= 0);
ALTER TABLE ai_history ADD COLUMN api_pruned_ms INTEGER NOT NULL DEFAULT 0;

CREATE TABLE api_accounts (
  id TEXT PRIMARY KEY NOT NULL,
  provider TEXT NOT NULL,
  name TEXT NOT NULL,
  project_id TEXT NOT NULL,
  env_var TEXT NOT NULL,
  enabled INTEGER NOT NULL CHECK(enabled IN (0,1))
) STRICT;

CREATE TABLE api_samples (
  account_id TEXT NOT NULL REFERENCES api_accounts(id) ON DELETE CASCADE,
  at_ms INTEGER NOT NULL,
  balances TEXT NOT NULL CHECK(json_valid(balances)),
  key_limit_micros INTEGER, key_remaining_micros INTEGER,
  daily_micros INTEGER, weekly_micros INTEGER, monthly_micros INTEGER,
  PRIMARY KEY(account_id,at_ms)
) STRICT, WITHOUT ROWID;
CREATE INDEX api_samples_time ON api_samples(at_ms);

CREATE TABLE api_days (
  account_id TEXT NOT NULL REFERENCES api_accounts(id) ON DELETE CASCADE,
  start_ms INTEGER NOT NULL,
  currency TEXT NOT NULL,
  cost_micros INTEGER,
  models TEXT NOT NULL CHECK(json_valid(models)),
  PRIMARY KEY(account_id,start_ms)
) STRICT, WITHOUT ROWID;
CREATE INDEX api_days_time ON api_days(start_ms);

PRAGMA user_version=9;
