CREATE INDEX app_sys_metrics_app ON app_sys_metrics(app_key);
CREATE INDEX ai_usage_series ON ai_usage(series);
CREATE INDEX ai_quota_time ON ai_quota(at_ms);
PRAGMA user_version=8;
