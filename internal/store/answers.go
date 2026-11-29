package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// AnswerRow is one stored answer. Question and Answer must already be redacted.
type AnswerRow struct {
	ID, Kind, Question, Answer, Topic, Model string
	NotFound                                 bool
	LatencyMS                                int
	CreatedAt                                time.Time
}

// ErrUnknownAnswer is returned for feedback on an id that does not exist.
var ErrUnknownAnswer = errors.New("store: unknown answer id")

// NewAnswerID returns "ans_" + 16 random hex characters.
func NewAnswerID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "ans_" + hex.EncodeToString(b)
}

const insertAnswer = `INSERT INTO answers (id, kind, question, answer, topic, not_found, latency_ms, model)
	VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`

// SaveAnswer stores an answer; ID is generated when empty and returned.
func (s *Store) SaveAnswer(ctx context.Context, a AnswerRow) (string, error) {
	if a.ID == "" {
		a.ID = NewAnswerID()
	}
	_, err := s.Pool.Exec(ctx, insertAnswer, a.ID, a.Kind, a.Question, a.Answer, a.Topic, a.NotFound, a.LatencyMS, a.Model)
	return a.ID, err
}

// GetAnswer loads one answer.
func (s *Store) GetAnswer(ctx context.Context, id string) (AnswerRow, error) {
	var a AnswerRow
	err := s.Pool.QueryRow(ctx, `SELECT id, kind, question, answer, topic, not_found, latency_ms, model, created_at
		FROM answers WHERE id = $1`, id).Scan(&a.ID, &a.Kind, &a.Question, &a.Answer, &a.Topic, &a.NotFound, &a.LatencyMS, &a.Model, &a.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, ErrUnknownAnswer
	}
	return a, err
}

// SaveFeedback stores a rating (reason must already be redacted).
func (s *Store) SaveFeedback(ctx context.Context, answerID string, helpful bool, reason string) error {
	tag, err := s.Pool.Exec(ctx, `INSERT INTO feedback (answer_id, helpful, reason)
		SELECT id, $2, $3 FROM answers WHERE id = $1`, answerID, helpful, reason)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrUnknownAnswer
	}
	return nil
}

// GapGroup is a topic with questions the assistant could not answer or that were rated unhelpful.
type GapGroup struct {
	Topic     string   `json:"topic"`
	Count     int      `json:"count"`
	Questions []string `json:"questions"`
}

// Gaps groups "not in the KB" answers and thumbs-down answers of the last `days` days by topic.
func (s *Store) Gaps(ctx context.Context, days int) ([]GapGroup, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT CASE WHEN a.not_found OR a.topic = '' THEN 'no matching document' ELSE a.topic END AS topic,
		       count(*)::int, (array_agg(a.question ORDER BY a.created_at DESC))[1:5]
		FROM answers a
		WHERE a.created_at > now() - make_interval(days => $1)
		  AND (a.not_found OR EXISTS (SELECT 1 FROM feedback f WHERE f.answer_id = a.id AND NOT f.helpful))
		GROUP BY 1 ORDER BY 2 DESC, 1`, days)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (GapGroup, error) {
		var g GapGroup
		err := r.Scan(&g.Topic, &g.Count, &g.Questions)
		return g, err
	})
}

// QualityDay is one day of quality numbers.
type QualityDay struct {
	Day          string  `json:"day"`
	Answers      int     `json:"answers"`
	Rated        int     `json:"rated"`
	HelpfulRate  float64 `json:"helpful_rate"`
	DontKnowRate float64 `json:"dont_know_rate"`
	P95LatencyMS int     `json:"p95_latency_ms"`
}

// Quality returns daily numbers for the last `days` days, newest first.
func (s *Store) Quality(ctx context.Context, days int) ([]QualityDay, error) {
	rows, err := s.Pool.Query(ctx, `
		WITH last AS (
			SELECT DISTINCT ON (answer_id) answer_id, helpful FROM feedback ORDER BY answer_id, created_at DESC
		)
		SELECT to_char(date_trunc('day', a.created_at), 'YYYY-MM-DD'),
		       count(*)::int,
		       count(l.answer_id)::int,
		       coalesce(avg(CASE WHEN l.helpful THEN 1.0 WHEN l.helpful = false THEN 0.0 END), 0)::float8,
		       avg(CASE WHEN a.not_found THEN 1.0 ELSE 0.0 END)::float8,
		       coalesce(percentile_disc(0.95) WITHIN GROUP (ORDER BY a.latency_ms), 0)::int
		FROM answers a LEFT JOIN last l ON l.answer_id = a.id
		WHERE a.created_at > now() - make_interval(days => $1)
		GROUP BY 1 ORDER BY 1 DESC`, days)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (QualityDay, error) {
		var q QualityDay
		err := r.Scan(&q.Day, &q.Answers, &q.Rated, &q.HelpfulRate, &q.DontKnowRate, &q.P95LatencyMS)
		return q, err
	})
}
