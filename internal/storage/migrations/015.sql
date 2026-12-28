CREATE TABLE ai_space (
  at_ms INTEGER NOT NULL,
  agent TEXT NOT NULL,
  bytes INTEGER NOT NULL CHECK(bytes >= 0),
  PRIMARY KEY(at_ms, agent)
) STRICT, WITHOUT ROWID;

CREATE TABLE ai_alert (
  start_ms INTEGER NOT NULL,
  agent TEXT NOT NULL,
  kind TEXT NOT NULL,
  end_ms INTEGER NOT NULL,
  peak REAL NOT NULL,
  process TEXT NOT NULL,
  process_value REAL NOT NULL,
  PRIMARY KEY(start_ms, agent, kind)
) STRICT, WITHOUT ROWID;
CREATE INDEX ai_alert_end ON ai_alert(end_ms);

PRAGMA user_version=15;
