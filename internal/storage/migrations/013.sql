ALTER TABLE app_usage ADD COLUMN resource_id TEXT;
CREATE INDEX app_usage_resource ON app_usage(app_id,resource_id) WHERE resource_id IS NOT NULL;

-- Legacy proc: IDs contain no path. Only link a unique successor. A
-- concurrent process with an unreadable executable can still use proc:.
CREATE VIEW resource_identities AS
WITH aliases AS MATERIALIZED (
  SELECT p.id, min(e.app_id) AS exe
  FROM resource_apps p JOIN resource_apps e ON p.app_name=e.app_name COLLATE NOCASE
  WHERE p.app_id GLOB 'proc:*' AND e.app_id GLOB 'exe:*' AND (
    (p.app_id='proc:'||p.app_name AND p.app_name=e.app_name)
    OR p.app_id='proc:'||lower(p.app_name)||'.exe'
  )
  GROUP BY p.id HAVING min(e.app_id)=max(e.app_id)
    AND (SELECT coalesce(rollup_end_ms,minute_ms+60000) FROM app_sys_metrics
         WHERE app_key=p.id ORDER BY minute_ms DESC LIMIT 1)
      <= min((SELECT min(minute_ms) FROM app_sys_metrics WHERE app_key=e.id))
)
SELECT a.id, a.app_name, coalesce(aliases.exe,a.app_id) AS app_id
FROM resource_apps a LEFT JOIN aliases ON aliases.id=a.id;

PRAGMA user_version=13;
