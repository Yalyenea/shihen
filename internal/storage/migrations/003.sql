CREATE TABLE key_code_stats (
  minute_ms INTEGER NOT NULL REFERENCES key_stats(minute_ms) ON DELETE CASCADE,
  key_code INTEGER NOT NULL CHECK(key_code >= 0 AND key_code <= 255),
  hits INTEGER NOT NULL CHECK(hits > 0),
  PRIMARY KEY(minute_ms, key_code)
) STRICT;

CREATE TABLE key_combo_stats (
  minute_ms INTEGER NOT NULL REFERENCES key_stats(minute_ms) ON DELETE CASCADE,
  combo TEXT NOT NULL,
  hits INTEGER NOT NULL CHECK(hits > 0),
  PRIMARY KEY(minute_ms, combo)
) STRICT;

PRAGMA user_version=3;
