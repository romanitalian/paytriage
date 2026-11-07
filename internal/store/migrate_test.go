package store

import (
	"context"
	"os"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/romanitalian/paytriage/migrations"
)

func TestLoadMigrationsSorted(t *testing.T) {
	fsys := fstest.MapFS{
		"0002_b.sql": {Data: []byte("SELECT 2")},
		"0001_a.sql": {Data: []byte("SELECT 1")},
		"notes.txt":  {Data: []byte("ignored")},
	}
	got, err := LoadMigrations(fsys)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Version != "0001_a" || got[1].Version != "0002_b" {
		t.Fatalf("unexpected order: %+v", got)
	}
}

// TestMigrateIdempotent runs against a real database when PAYTRIAGE_TEST_DATABASE_URL is set
// (CI provides one; locally: make up, then export the URL). It must be a throwaway database.
func TestMigrateIdempotent(t *testing.T) {
	url := os.Getenv("PAYTRIAGE_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("PAYTRIAGE_TEST_DATABASE_URL not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	migs, err := LoadMigrations(migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Migrate(ctx, pool, migs); err != nil {
		t.Fatalf("first run: %v", err)
	}
	again, err := Migrate(ctx, pool, migs)
	if err != nil {
		t.Fatalf("second run: %v", err)
	}
	if len(again) != 0 {
		t.Fatalf("second run applied %v, want nothing", again)
	}

	// The schema accepts a document, a chunk with a generated tsvector, and a 1024-dim embedding.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `INSERT INTO documents (id, doc_type, title, updated_at, sha256)
		VALUES ('test/doc', 'runbook', 'Test', now(), 'x')`); err != nil {
		t.Fatal(err)
	}
	var chunkID int64
	if err := tx.QueryRow(ctx, `INSERT INTO chunks (document_id, chunker, ord, heading, body, tokens)
		VALUES ('test/doc', 'test', 0, 'Codes', 'response code 51 insufficient funds', 6) RETURNING id`).Scan(&chunkID); err != nil {
		t.Fatal(err)
	}
	var hit bool
	if err := tx.QueryRow(ctx, `SELECT tsv @@ plainto_tsquery('english', '51') FROM chunks WHERE id = $1`, chunkID).Scan(&hit); err != nil {
		t.Fatal(err)
	}
	if !hit {
		t.Fatal("full-text search does not match response code 51")
	}
	if _, err := tx.Exec(ctx, `INSERT INTO embeddings (chunk_id, model, embedding)
		VALUES ($1, 'ollama/bge-m3', array_fill(0.1::real, ARRAY[1024])::vector)`, chunkID); err != nil {
		t.Fatal(err)
	}
}
