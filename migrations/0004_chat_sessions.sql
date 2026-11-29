-- Chat sessions (OpenSpec change add-chat-sessions): one conversation per case, stored redacted.
CREATE TABLE sessions (
  id          TEXT PRIMARY KEY,                    -- "ses_" + random
  title       TEXT NOT NULL DEFAULT '',            -- redacted
  state       JSONB NOT NULL DEFAULT '{}',         -- subject of the case and its fact sheet, redacted
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX sessions_updated_idx ON sessions (updated_at);

CREATE TABLE messages (
  session_id  TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
  seq         INT  NOT NULL,
  role        TEXT NOT NULL CHECK (role IN ('user', 'assistant')),
  kind        TEXT NOT NULL CHECK (kind IN ('message', 'diagnosis', 'answer', 'merchant_reply', 'out_of_case')),
  content     TEXT NOT NULL,                       -- redacted
  payload     JSONB NOT NULL DEFAULT '{}',         -- sources, steps, structured diagnosis; redacted
  status      TEXT NOT NULL DEFAULT 'complete' CHECK (status IN ('complete', 'stopped', 'failed')),
  answer_id   TEXT REFERENCES answers(id) ON DELETE SET NULL,  -- for ratings, gaps and export
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (session_id, seq)
);
CREATE INDEX messages_answer_idx ON messages (answer_id);

ALTER TABLE answers DROP CONSTRAINT answers_kind_check;
ALTER TABLE answers ADD CONSTRAINT answers_kind_check CHECK (kind IN ('ask', 'diagnose', 'incident_update', 'chat'));
