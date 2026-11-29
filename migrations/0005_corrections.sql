-- A specialist's correction of one reply (OpenSpec change add-answer-corrections). Used in its session only.
CREATE TABLE corrections (
  session_id  TEXT NOT NULL,
  seq         INT  NOT NULL,                       -- the corrected reply
  text        TEXT NOT NULL,                       -- redacted
  updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (session_id, seq),
  FOREIGN KEY (session_id, seq) REFERENCES messages(session_id, seq) ON DELETE CASCADE
);
