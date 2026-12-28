ALTER TABLE ai_history ADD COLUMN quota_before_ms INTEGER NOT NULL DEFAULT 0;

-- A completed, immutable archive is identified by its file stamp. Its last
-- token counters, parsing context and model will never be resumed.
ALTER TABLE ai_cursor RENAME TO old_cursor;
CREATE TABLE ai_cursor (
  source TEXT NOT NULL, stream_hash ANY NOT NULL, generation TEXT NOT NULL,
  position INTEGER NOT NULL CHECK(position >= 0), updated_ms INTEGER NOT NULL,
  PRIMARY KEY(source,stream_hash)
) STRICT, WITHOUT ROWID;
INSERT INTO ai_cursor
SELECT source,
  CASE WHEN length(stream_hash)=64 AND lower(hex(unhex(stream_hash)))=stream_hash
       THEN unhex(stream_hash) ELSE stream_hash END,
  CASE WHEN source IN ('ai:codex','ai:claude') AND json_valid(generation)
       THEN CASE WHEN json_type(generation,'$.ZstdComplete')='true'
            THEN json_object('Salt',json_extract(generation,'$.Salt'),'File',json_extract(generation,'$.File'),
                             'UsageVersion',json_extract(generation,'$.UsageVersion'),'ZstdComplete',json('true'))
            ELSE generation END
       ELSE generation END,
  position,updated_ms
FROM old_cursor ORDER BY 1,2;
DROP TABLE old_cursor;

-- A rolled-up hour or day can encompass two consecutive process identities.
-- Keep the observed minute offsets so the wider slot does not imply overlap.
ALTER TABLE app_sys_metrics ADD COLUMN first_minute INTEGER;
ALTER TABLE app_sys_metrics ADD COLUMN last_minute INTEGER;
DROP VIEW resource_identities;
CREATE VIEW resource_identities AS
WITH aliases AS MATERIALIZED (
  SELECT p.id, min(e.app_id) AS exe
  FROM resource_apps p JOIN resource_apps e ON p.app_name=e.app_name COLLATE NOCASE
  WHERE p.app_id GLOB 'proc:*' AND e.app_id GLOB 'exe:*' AND (
    (p.app_id='proc:'||p.app_name AND p.app_name=e.app_name)
    OR p.app_id='proc:'||lower(p.app_name)||'.exe'
  )
  GROUP BY p.id HAVING min(e.app_id)=max(e.app_id)
    AND (SELECT coalesce(minute_ms+(last_minute+1)*60000,rollup_end_ms,minute_ms+60000)
         FROM app_sys_metrics WHERE app_key=p.id ORDER BY minute_ms DESC,last_minute DESC LIMIT 1)
      <= min((SELECT minute_ms+coalesce(first_minute,0)*60000
              FROM app_sys_metrics WHERE app_key=e.id ORDER BY minute_ms,first_minute LIMIT 1))
)
SELECT a.id, a.app_name, coalesce(aliases.exe,a.app_id) AS app_id
FROM resource_apps a LEFT JOIN aliases ON aliases.id=a.id;

PRAGMA user_version=17;
