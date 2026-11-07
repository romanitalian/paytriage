package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Store is the knowledge-base access layer.
type Store struct {
	Pool *pgxpool.Pool
}

// Open connects and pings.
func Open(ctx context.Context, url string) (*Store, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("database: %w (is it up? `make up`)", err)
	}
	return &Store{Pool: pool}, nil
}

// Close closes the pool.
func (s *Store) Close() { s.Pool.Close() }

// DocumentRow is a row of documents.
type DocumentRow struct {
	ID, DocType, Title, SHA256 string
	UpdatedAt                  time.Time
}

// ChunkRow is a chunk to insert.
type ChunkRow struct {
	Ord     int
	Heading string
	Body    string
	Tokens  int
}

// PendingChunk is a stored chunk that still needs an embedding.
type PendingChunk struct {
	ID   int64
	Text string // heading + body, the text that gets embedded
}

// EmbedText is what gets embedded for a chunk: the breadcrumb gives short chunks their context.
func EmbedText(heading, body string) string { return heading + "\n\n" + body }

// DocumentSHA returns the stored hash of a document, or "" if it is not stored.
func (s *Store) DocumentSHA(ctx context.Context, id string) (string, error) {
	var sha string
	err := s.Pool.QueryRow(ctx, `SELECT sha256 FROM documents WHERE id = $1`, id).Scan(&sha)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return sha, err
}

// ReplaceDocument upserts the document, drops all its chunks (every chunker: they are stale once the
// text changed) and inserts the new chunks for one chunker.
func (s *Store) ReplaceDocument(ctx context.Context, doc DocumentRow, chunker string, chunks []ChunkRow) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			INSERT INTO documents (id, doc_type, title, updated_at, sha256) VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (id) DO UPDATE SET doc_type = EXCLUDED.doc_type, title = EXCLUDED.title,
				updated_at = EXCLUDED.updated_at, sha256 = EXCLUDED.sha256`,
			doc.ID, doc.DocType, doc.Title, doc.UpdatedAt, doc.SHA256); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM chunks WHERE document_id = $1`, doc.ID); err != nil {
			return err
		}
		return insertChunks(ctx, tx, doc.ID, chunker, chunks)
	})
}

// EnsureChunks inserts chunks for a chunker if the document has none for it yet (document unchanged,
// new chunker config). It reports whether it inserted anything.
func (s *Store) EnsureChunks(ctx context.Context, docID, chunker string, chunks []ChunkRow) (bool, error) {
	var n int
	if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM chunks WHERE document_id = $1 AND chunker = $2`,
		docID, chunker).Scan(&n); err != nil {
		return false, err
	}
	if n > 0 {
		return false, nil
	}
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error { return insertChunks(ctx, tx, docID, chunker, chunks) })
	return err == nil, err
}

func insertChunks(ctx context.Context, tx pgx.Tx, docID, chunker string, chunks []ChunkRow) error {
	rows := make([][]any, len(chunks))
	for i, c := range chunks {
		rows[i] = []any{docID, chunker, c.Ord, c.Heading, c.Body, c.Tokens}
	}
	_, err := tx.CopyFrom(ctx, pgx.Identifier{"chunks"},
		[]string{"document_id", "chunker", "ord", "heading", "body", "tokens"}, pgx.CopyFromRows(rows))
	return err
}

// PendingEmbeddings lists chunks of a chunker that have no embedding for model yet.
func (s *Store) PendingEmbeddings(ctx context.Context, docID, chunker, model string) ([]PendingChunk, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT c.id, c.heading, c.body FROM chunks c
		WHERE c.document_id = $1 AND c.chunker = $2
		  AND NOT EXISTS (SELECT 1 FROM embeddings e WHERE e.chunk_id = c.id AND e.model = $3)
		ORDER BY c.ord`, docID, chunker, model)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (PendingChunk, error) {
		var p PendingChunk
		var heading, body string
		err := r.Scan(&p.ID, &heading, &body)
		p.Text = EmbedText(heading, body)
		return p, err
	})
}

// InsertEmbeddings stores vectors for chunk ids.
func (s *Store) InsertEmbeddings(ctx context.Context, model string, ids []int64, vecs [][]float32) error {
	if len(ids) != len(vecs) {
		return fmt.Errorf("insert embeddings: %d ids, %d vectors", len(ids), len(vecs))
	}
	batch := &pgx.Batch{}
	for i := range ids {
		batch.Queue(`INSERT INTO embeddings (chunk_id, model, embedding) VALUES ($1, $2, $3::vector)
			ON CONFLICT (chunk_id, model) DO UPDATE SET embedding = EXCLUDED.embedding`,
			ids[i], model, VectorLiteral(vecs[i]))
	}
	return s.Pool.SendBatch(ctx, batch).Close()
}

// DeleteDocumentsExcept removes documents not in keep (files deleted from the corpus).
func (s *Store) DeleteDocumentsExcept(ctx context.Context, keep []string) (int64, error) {
	tag, err := s.Pool.Exec(ctx, `DELETE FROM documents WHERE NOT (id = ANY($1))`, keep)
	return tag.RowsAffected(), err
}

// Hit is one retrieved chunk.
type Hit struct {
	ChunkID    int64
	DocumentID string
	DocType    string
	Title      string
	Heading    string
	Body       string
	Score      float64 // cosine similarity for vector search
}

// VectorSearch returns the k chunks closest to vec for one embedding model and chunker.
func (s *Store) VectorSearch(ctx context.Context, model, chunker string, vec []float32, k int) ([]Hit, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT c.id, d.id, d.doc_type, d.title, c.heading, c.body, 1 - (e.embedding <=> $1::vector) AS score
		FROM embeddings e
		JOIN chunks c ON c.id = e.chunk_id
		JOIN documents d ON d.id = c.document_id
		WHERE e.model = $2 AND c.chunker = $3
		ORDER BY e.embedding <=> $1::vector
		LIMIT $4`, VectorLiteral(vec), model, chunker, k)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Hit, error) {
		var h Hit
		err := r.Scan(&h.ChunkID, &h.DocumentID, &h.DocType, &h.Title, &h.Heading, &h.Body, &h.Score)
		return h, err
	})
}

// Stats counts documents, chunks and embeddings.
func (s *Store) Stats(ctx context.Context, chunker, model string) (docs, chunks, embedded int, err error) {
	err = s.Pool.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM documents),
		       (SELECT count(*) FROM chunks WHERE chunker = $1),
		       (SELECT count(*) FROM embeddings e JOIN chunks c ON c.id = e.chunk_id WHERE c.chunker = $1 AND e.model = $2)`,
		chunker, model).Scan(&docs, &chunks, &embedded)
	return
}

// VectorLiteral formats a vector in pgvector's text form: [0.1,0.2,…].
func VectorLiteral(v []float32) string {
	var b strings.Builder
	b.Grow(len(v) * 10)
	b.WriteByte('[')
	for i, f := range v {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatFloat(float64(f), 'g', -1, 32))
	}
	b.WriteByte(']')
	return b.String()
}
