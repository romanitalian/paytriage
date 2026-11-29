package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/romanitalian/paytriage/internal/redact"
)

// Session is one conversation about one case. State belongs to package chat (JSON).
type Session struct {
	ID        string
	Title     string
	State     []byte
	Messages  int // filled by ListSessions
	CreatedAt time.Time
	UpdatedAt time.Time
}

// ChatMessage is one stored message. Everything in it must already be redacted.
type ChatMessage struct {
	SessionID  string
	Seq        int
	Role       string // user | assistant
	Kind       string // message | diagnosis | answer | merchant_reply | out_of_case
	Content    string
	Payload    []byte // JSON; empty means {}
	Status     string // complete | stopped | failed; empty means complete
	AnswerID   string
	CreatedAt  time.Time
	Correction string // the specialist's, redacted; empty = none
}

// MaxCorrections bounds how many corrections a session holds, because each is kept whole in the prompt.
const MaxCorrections = 5

var (
	// ErrUnknownSession is returned for a session id that does not exist.
	ErrUnknownSession = errors.New("store: unknown session id")
	// ErrNotCorrectable is returned for a message that is not a finished or stopped reply about the case.
	ErrNotCorrectable = errors.New("store: this message cannot be corrected")
	// ErrTooManyCorrections is returned when the session already holds MaxCorrections.
	ErrTooManyCorrections = errors.New("store: too many corrections in this session")
	// ErrUnredacted means a card number was about to be stored: the last line of defence, not the redactor.
	ErrUnredacted = errors.New("store: card number in chat data, not stored")
)

func refusePAN(texts ...string) error {
	for _, t := range texts {
		if redact.ContainsPAN(t) {
			return ErrUnredacted
		}
	}
	return nil
}

func newSessionID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "ses_" + hex.EncodeToString(b)
}

// CreateSession starts an empty session.
func (s *Store) CreateSession(ctx context.Context) (string, error) {
	id := newSessionID()
	_, err := s.Pool.Exec(ctx, `INSERT INTO sessions (id) VALUES ($1)`, id)
	return id, err
}

// ListSessions returns sessions that have messages, most recently used first.
func (s *Store) ListSessions(ctx context.Context, limit int) ([]Session, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT s.id, s.title, count(*)::int, s.created_at, s.updated_at
		FROM sessions s JOIN messages m ON m.session_id = s.id
		GROUP BY s.id ORDER BY s.updated_at DESC, s.id LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Session, error) {
		var x Session
		err := r.Scan(&x.ID, &x.Title, &x.Messages, &x.CreatedAt, &x.UpdatedAt)
		return x, err
	})
}

// GetSession loads a session with its messages in order.
func (s *Store) GetSession(ctx context.Context, id string) (Session, []ChatMessage, error) {
	var x Session
	err := s.Pool.QueryRow(ctx, `SELECT id, title, state, created_at, updated_at FROM sessions WHERE id = $1`, id).
		Scan(&x.ID, &x.Title, &x.State, &x.CreatedAt, &x.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return x, nil, ErrUnknownSession
	}
	if err != nil {
		return x, nil, err
	}
	rows, err := s.Pool.Query(ctx, `
		SELECT m.session_id, m.seq, m.role, m.kind, m.content, m.payload, m.status, coalesce(m.answer_id, ''), m.created_at, coalesce(c.text, '')
		FROM messages m LEFT JOIN corrections c ON c.session_id = m.session_id AND c.seq = m.seq
		WHERE m.session_id = $1 ORDER BY m.seq`, id)
	if err != nil {
		return x, nil, err
	}
	msgs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ChatMessage, error) {
		var m ChatMessage
		err := r.Scan(&m.SessionID, &m.Seq, &m.Role, &m.Kind, &m.Content, &m.Payload, &m.Status, &m.AnswerID, &m.CreatedAt, &m.Correction)
		return m, err
	})
	x.Messages = len(msgs)
	return x, msgs, err
}

// AppendMessage adds a message at the end of its session. With answer set, the answer row that carries
// ratings is written in the same transaction, so a deleted session never leaves one behind.
func (s *Store) AppendMessage(ctx context.Context, m ChatMessage, answer *AnswerRow) (ChatMessage, error) {
	texts := []string{m.Content, string(m.Payload)}
	if answer != nil {
		texts = append(texts, answer.Question, answer.Answer, answer.Topic)
	}
	if err := refusePAN(texts...); err != nil {
		return m, err
	}
	if len(m.Payload) == 0 {
		m.Payload = []byte(`{}`)
	}
	if m.Status == "" {
		m.Status = "complete"
	}
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		// The update locks the session row, so appends to one session are serialized.
		tag, err := tx.Exec(ctx, `UPDATE sessions SET updated_at = now() WHERE id = $1`, m.SessionID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrUnknownSession
		}
		if answer != nil {
			a := *answer
			if a.ID == "" {
				a.ID = NewAnswerID()
			}
			if _, err := tx.Exec(ctx, insertAnswer, a.ID, a.Kind, a.Question, a.Answer, a.Topic, a.NotFound, a.LatencyMS, a.Model); err != nil {
				return err
			}
			m.AnswerID = a.ID
		}
		return tx.QueryRow(ctx, `
			INSERT INTO messages (session_id, seq, role, kind, content, payload, status, answer_id)
			SELECT $1, coalesce(max(seq), 0) + 1, $2, $3, $4, $5, $6, nullif($7, '') FROM messages WHERE session_id = $1
			RETURNING seq, created_at`,
			m.SessionID, m.Role, m.Kind, m.Content, m.Payload, m.Status, m.AnswerID).Scan(&m.Seq, &m.CreatedAt)
	})
	return m, err
}

// Correctable reports whether a reply can carry a correction.
func (m ChatMessage) Correctable() bool {
	return m.Role == "assistant" && m.Status != "failed" && m.Kind != "out_of_case"
}

// SetCorrection attaches, changes or (with empty text) removes the correction of one reply.
func (s *Store) SetCorrection(ctx context.Context, id string, seq int, text string) error {
	if err := refusePAN(text); err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE sessions SET updated_at = now() WHERE id = $1`, id) // also locks the session
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrUnknownSession
		}
		var m ChatMessage
		var others int
		err = tx.QueryRow(ctx, `
			SELECT role, kind, status, (SELECT count(*) FROM corrections WHERE session_id = $1 AND seq <> $2)::int
			FROM messages WHERE session_id = $1 AND seq = $2`, id, seq).Scan(&m.Role, &m.Kind, &m.Status, &others)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return ErrNotCorrectable
		case err != nil:
			return err
		case !m.Correctable():
			return ErrNotCorrectable
		case text == "":
			_, err = tx.Exec(ctx, `DELETE FROM corrections WHERE session_id = $1 AND seq = $2`, id, seq)
			return err
		case others >= MaxCorrections:
			return ErrTooManyCorrections
		}
		_, err = tx.Exec(ctx, `INSERT INTO corrections (session_id, seq, text) VALUES ($1, $2, $3)
			ON CONFLICT (session_id, seq) DO UPDATE SET text = EXCLUDED.text, updated_at = now()`, id, seq, text)
		return err
	})
}

// SetSessionState replaces the session's state JSON.
func (s *Store) SetSessionState(ctx context.Context, id string, state []byte) error {
	if err := refusePAN(string(state)); err != nil {
		return err
	}
	return s.touch(ctx, `UPDATE sessions SET state = $2 WHERE id = $1`, id, state)
}

// RenameSession sets the title.
func (s *Store) RenameSession(ctx context.Context, id, title string) error {
	if err := refusePAN(title); err != nil {
		return err
	}
	return s.touch(ctx, `UPDATE sessions SET title = $2 WHERE id = $1`, id, title)
}

func (s *Store) touch(ctx context.Context, sql string, args ...any) error {
	tag, err := s.Pool.Exec(ctx, sql, args...)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrUnknownSession
	}
	return err
}

// DeleteSession removes a session, its messages and the answers (with ratings) it produced.
func (s *Store) DeleteSession(ctx context.Context, id string) error {
	n, err := s.deleteSessions(ctx, `id = $1`, id)
	if err == nil && n == 0 {
		return ErrUnknownSession
	}
	return err
}

// PurgeSessions deletes sessions not used for longer than keep and reports how many. keep <= 0 keeps all.
func (s *Store) PurgeSessions(ctx context.Context, keep time.Duration) (int, error) {
	if keep <= 0 {
		return 0, nil
	}
	return s.deleteSessions(ctx, `updated_at < now() - make_interval(secs => $1)`, keep.Seconds())
}

// deleteSessions takes a fixed condition from the callers above, never user input.
func (s *Store) deleteSessions(ctx context.Context, where string, arg any) (n int, err error) {
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id FROM sessions WHERE `+where+` FOR UPDATE`, arg)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil || len(ids) == 0 {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM answers WHERE id IN (SELECT answer_id FROM messages WHERE session_id = ANY($1))`, ids); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `DELETE FROM sessions WHERE id = ANY($1)`, ids)
		n = int(tag.RowsAffected())
		return err
	})
	return n, err
}
