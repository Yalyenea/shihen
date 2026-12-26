CREATE TABLE ai_daily (
  start_ms INTEGER NOT NULL,
  end_ms INTEGER NOT NULL CHECK(end_ms>start_ms),
  model TEXT NOT NULL,
  tokens INTEGER NOT NULL CHECK(tokens>0),
  PRIMARY KEY(start_ms,model)
) STRICT, WITHOUT ROWID;

PRAGMA user_version=14;
