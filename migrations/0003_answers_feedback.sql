-- Support workspace (DESIGN §4.9): every answer and its rating, stored redacted.
CREATE TABLE answers (
  id          TEXT PRIMARY KEY,                   -- "ans_" + random
  kind        TEXT NOT NULL CHECK (kind IN ('ask', 'diagnose', 'incident_update')),
  question    TEXT NOT NULL,                      -- redacted
  answer      TEXT NOT NULL,                      -- redacted
  topic       TEXT NOT NULL DEFAULT '',           -- heading of the best source, for gap grouping
  not_found   BOOLEAN NOT NULL DEFAULT false,
  latency_ms  INT NOT NULL DEFAULT 0,
  model       TEXT NOT NULL DEFAULT '',
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX answers_created_idx ON answers (created_at);

CREATE TABLE feedback (
  answer_id   TEXT NOT NULL REFERENCES answers(id) ON DELETE CASCADE,
  helpful     BOOLEAN NOT NULL,
  reason      TEXT NOT NULL DEFAULT '',           -- redacted
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX feedback_answer_idx ON feedback (answer_id);
