ALTER TABLE api_accounts ADD COLUMN local_agents TEXT NOT NULL DEFAULT '';
ALTER TABLE api_accounts ADD COLUMN endpoint TEXT NOT NULL DEFAULT '';
ALTER TABLE api_samples ADD COLUMN env_tag TEXT NOT NULL DEFAULT '';
ALTER TABLE api_samples ADD COLUMN plan TEXT NOT NULL DEFAULT '';
ALTER TABLE api_samples ADD COLUMN windows TEXT NOT NULL DEFAULT 'null' CHECK(json_valid(windows));
ALTER TABLE api_samples ADD COLUMN has_days INTEGER NOT NULL DEFAULT 0 CHECK(has_days IN (0,1));
UPDATE api_samples SET has_days=1 WHERE account_id IN (SELECT account_id FROM api_days);

PRAGMA user_version=10;
