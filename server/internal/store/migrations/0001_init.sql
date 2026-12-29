CREATE TABLE repos (
  id         INTEGER PRIMARY KEY,
  name       TEXT NOT NULL UNIQUE,
  token_id   TEXT NOT NULL UNIQUE,
  token_hash BLOB NOT NULL,
  created_at TEXT NOT NULL
);

CREATE TABLE runs (
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  repo_id      INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
  digest       TEXT NOT NULL,
  verdict      TEXT NOT NULL,
  base_sha     TEXT NOT NULL,
  head_sha     TEXT NOT NULL,
  go_version   TEXT NOT NULL,
  generated_at TEXT NOT NULL,
  received_at  TEXT NOT NULL,
  benchmarks   INTEGER NOT NULL,
  regressed    INTEGER NOT NULL,
  leaked       INTEGER NOT NULL,
  report       TEXT NOT NULL,
  UNIQUE (repo_id, digest)
);

CREATE INDEX runs_by_repo ON runs (repo_id, id);

CREATE TABLE bench_points (
  repo_id     INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
  package     TEXT NOT NULL,
  name        TEXT NOT NULL,
  run_id      INTEGER NOT NULL REFERENCES runs (id) ON DELETE CASCADE,
  verdict     TEXT NOT NULL,
  base_allocs REAL,
  head_allocs REAL,
  base_bytes  REAL,
  head_bytes  REAL,
  PRIMARY KEY (repo_id, package, name, run_id)
);
