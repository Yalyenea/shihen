ALTER TABLE ai_usage RENAME TO ai_usage_old;
CREATE TABLE ai_usage (
  source TEXT NOT NULL, event_id ANY NOT NULL, at_ms INTEGER NOT NULL,
  series INTEGER NOT NULL REFERENCES ai_series(id),
  input_tokens INTEGER, output_tokens INTEGER, cached_tokens INTEGER,
  requests INTEGER, reasoning_tokens INTEGER, cache_write_tokens INTEGER,
  CHECK(input_tokens IS NOT NULL OR output_tokens IS NOT NULL),
  PRIMARY KEY(source,event_id)
) STRICT, WITHOUT ROWID;
INSERT INTO ai_usage
SELECT source,event_id,at_ms,series,input_tokens,output_tokens,cached_tokens,
       requests,reasoning_tokens,cache_write_tokens
FROM ai_usage_old WHERE input_tokens IS NOT NULL OR output_tokens IS NOT NULL;
DROP TABLE ai_usage_old;
CREATE INDEX ai_usage_time ON ai_usage(at_ms);
DELETE FROM ai_series WHERE id NOT IN (SELECT series FROM ai_usage);

UPDATE ai_cursor SET position=0,
  generation=json_object('salt',json_extract(generation,'$.salt'),'pending',json('{}'))
WHERE source='ai:opencode' AND json_valid(generation);

CREATE TABLE ai_history (
  id INTEGER PRIMARY KEY CHECK(id=1),
  cleared_ms INTEGER NOT NULL
) STRICT;
INSERT INTO ai_history VALUES(1,0);
PRAGMA user_version=7;
