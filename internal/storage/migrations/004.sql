CREATE TABLE resource_apps (
  id INTEGER PRIMARY KEY,
  app_id TEXT NOT NULL,
  app_name TEXT NOT NULL,
  UNIQUE(app_id, app_name)
) STRICT;

INSERT INTO resource_apps(app_id, app_name)
SELECT DISTINCT app_id, app_name FROM app_sys_metrics;

ALTER TABLE app_sys_metrics RENAME TO app_sys_old;
CREATE TABLE app_sys_metrics (
  minute_ms INTEGER NOT NULL CHECK(minute_ms % 60000 = 0),
  app_key INTEGER NOT NULL REFERENCES resource_apps(id),
  omitted INTEGER NOT NULL DEFAULT 0,
  samples INTEGER NOT NULL CHECK(samples > 0),
  observed_ms INTEGER NOT NULL CHECK(observed_ms >= 0),
  cpu_ms INTEGER CHECK(cpu_ms >= 0),
  gpu_ms INTEGER CHECK(gpu_ms >= 0),
  mem_bytes_sum INTEGER CHECK(mem_bytes_sum >= 0),
  mem_bytes_max INTEGER CHECK(mem_bytes_max >= 0),
  disk_read_bytes INTEGER CHECK(disk_read_bytes >= 0),
  disk_write_bytes INTEGER CHECK(disk_write_bytes >= 0),
  net_rx_bytes INTEGER CHECK(net_rx_bytes >= 0),
  net_tx_bytes INTEGER CHECK(net_tx_bytes >= 0),
  PRIMARY KEY(minute_ms, app_key, omitted)
) STRICT, WITHOUT ROWID;

INSERT INTO app_sys_metrics
SELECT minute_ms, a.id, 0, samples, observed_ms, cpu_ms, gpu_ms, mem_bytes_sum, mem_bytes_max,
       disk_read_bytes, disk_write_bytes, net_rx_bytes, net_tx_bytes
FROM app_sys_old JOIN resource_apps a USING(app_id, app_name)
ORDER BY minute_ms, a.id;
DROP TABLE app_sys_old;

CREATE TABLE ai_series (
  id INTEGER PRIMARY KEY,
  provider TEXT NOT NULL, account TEXT NOT NULL, agent TEXT NOT NULL, model TEXT NOT NULL,
  session_hash TEXT NOT NULL,
  UNIQUE(provider, account, agent, model, session_hash)
) STRICT;
INSERT INTO ai_series(provider,account,agent,model,session_hash)
SELECT DISTINCT provider,account,agent,model,coalesce(session_hash,'') FROM ai_usage;

ALTER TABLE ai_usage RENAME TO ai_usage_old;
CREATE TABLE ai_usage (
  source TEXT NOT NULL, event_id ANY NOT NULL, at_ms INTEGER NOT NULL,
  series INTEGER NOT NULL REFERENCES ai_series(id),
  input_tokens INTEGER, output_tokens INTEGER, cached_tokens INTEGER,
  requests INTEGER, cost_usd_micros INTEGER,
  cost_kind TEXT CHECK(cost_kind IN ('reported','estimated')),
  CHECK((cost_usd_micros IS NULL) = (cost_kind IS NULL)),
  PRIMARY KEY(source,event_id)
) STRICT, WITHOUT ROWID;

INSERT INTO ai_usage
SELECT u.source,
       CASE WHEN length(event_id)=64 AND lower(hex(unhex(event_id)))=event_id
            THEN unhex(event_id) ELSE event_id END,
       u.at_ms, s.id, input_tokens, output_tokens, cached_tokens, requests, cost_usd_micros, cost_kind
FROM ai_usage_old u JOIN ai_series s USING(provider,account,agent,model)
WHERE s.session_hash=coalesce(u.session_hash,'')
ORDER BY 1,2;
DROP TABLE ai_usage_old;
CREATE INDEX ai_usage_time ON ai_usage(at_ms);
PRAGMA user_version=4;
