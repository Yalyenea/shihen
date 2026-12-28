CREATE TABLE ai_active_alert (
  agent TEXT NOT NULL,
  kind TEXT NOT NULL CHECK(kind IN ('disk', 'growth')),
  start_ms INTEGER NOT NULL,
  PRIMARY KEY(agent, kind),
  FOREIGN KEY(start_ms, agent, kind) REFERENCES ai_alert(start_ms, agent, kind) ON DELETE CASCADE
) STRICT, WITHOUT ROWID;

INSERT INTO ai_active_alert(agent, kind, start_ms)
SELECT agent, kind, max(start_ms) FROM ai_alert
WHERE kind IN ('disk', 'growth') AND (agent, end_ms) IN
  (SELECT agent, max(at_ms) FROM ai_space GROUP BY agent)
GROUP BY agent, kind;

PRAGMA user_version=16;
