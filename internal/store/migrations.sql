CREATE TABLE IF NOT EXISTS cases (
  id TEXT PRIMARY KEY,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  revision INTEGER NOT NULL,
  phase TEXT NOT NULL,
  site TEXT NOT NULL,
  provider TEXT NOT NULL,
  owner TEXT NOT NULL,
  blocked_on TEXT NOT NULL,
  next_action_due_at TEXT,
  payload TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS cases_creation_order ON cases(created_at, id);
CREATE INDEX IF NOT EXISTS cases_phase ON cases(phase);
CREATE INDEX IF NOT EXISTS cases_owner ON cases(owner);
CREATE INDEX IF NOT EXISTS cases_site_provider ON cases(site, provider);

CREATE TABLE IF NOT EXISTS idempotency (
  key TEXT PRIMARY KEY,
  request_hash TEXT NOT NULL,
  case_id TEXT NOT NULL REFERENCES cases(id)
);

CREATE TABLE IF NOT EXISTS case_links (
  case_id TEXT NOT NULL REFERENCES cases(id),
  related_case_id TEXT NOT NULL REFERENCES cases(id),
  PRIMARY KEY (case_id, related_case_id),
  CHECK (case_id < related_case_id)
);

CREATE INDEX IF NOT EXISTS case_links_related ON case_links(related_case_id, case_id);

CREATE TABLE IF NOT EXISTS events (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  case_id TEXT NOT NULL REFERENCES cases(id),
  at TEXT NOT NULL,
  actor TEXT NOT NULL,
  type TEXT NOT NULL,
  summary TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS events_case_recent ON events(case_id, id DESC);
