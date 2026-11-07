package store

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// FullTextSearch ranks chunks by PostgreSQL full-text match on heading + body.
//
// Questions are natural language, so the query terms are OR-ed: plainto_tsquery would AND every
// word and match almost nothing. Ranking (ts_rank_cd) still prefers chunks that hit more terms,
// closer together. Exact tokens such as response codes ("51") and ids survive the English
// parser, which is why full text complements embeddings.
func (s *Store) FullTextSearch(ctx context.Context, chunker, query string, k int) ([]Hit, error) {
	rows, err := s.Pool.Query(ctx, `
		WITH q AS (
			SELECT to_tsquery('english', replace(plainto_tsquery('english', $1)::text, ' & ', ' | ')) AS tsq
		)
		SELECT c.id, d.id, d.doc_type, d.title, c.heading, c.body, ts_rank_cd(c.tsv, q.tsq) AS score
		FROM chunks c
		JOIN documents d ON d.id = c.document_id, q
		WHERE c.chunker = $2 AND q.tsq::text <> '' AND c.tsv @@ q.tsq
		ORDER BY score DESC, c.id
		LIMIT $3`, query, chunker, k)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Hit, error) {
		var h Hit
		err := r.Scan(&h.ChunkID, &h.DocumentID, &h.DocType, &h.Title, &h.Heading, &h.Body, &h.Score)
		return h, err
	})
}
