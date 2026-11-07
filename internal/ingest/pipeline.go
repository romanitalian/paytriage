package ingest

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"

	"github.com/romanitalian/paytriage/internal/embed"
	"github.com/romanitalian/paytriage/internal/store"
)

// Report summarizes one ingest run.
type Report struct {
	Documents, Changed, Unchanged, Deleted int
	ChunksWritten, Embedded                int
}

// Run loads the corpus, writes changed documents and their chunks, and embeds every chunk that lacks
// a vector for the embedder's model. It is safe to re-run: unchanged documents are skipped, and an
// interrupted run resumes by embedding whatever is still pending.
func Run(ctx context.Context, corpus fs.FS, st *store.Store, emb embed.Embedder, cfg ChunkConfig) (Report, error) {
	var rep Report
	docs, err := LoadCorpus(corpus)
	if err != nil {
		return rep, err
	}
	rep.Documents = len(docs)
	chunker := cfg.ID()
	ids := make([]string, 0, len(docs))

	for _, d := range docs {
		ids = append(ids, d.ID)
		rows := toRows(ChunkDocument(d, cfg))

		stored, err := st.DocumentSHA(ctx, d.ID)
		if err != nil {
			return rep, err
		}
		if stored != d.SHA256 {
			if err := st.ReplaceDocument(ctx, store.DocumentRow{
				ID: d.ID, DocType: d.DocType, Title: d.Title, SHA256: d.SHA256, UpdatedAt: d.Updated,
			}, chunker, rows); err != nil {
				return rep, fmt.Errorf("%s: %w", d.ID, err)
			}
			rep.Changed++
			rep.ChunksWritten += len(rows)
		} else {
			rep.Unchanged++
			inserted, err := st.EnsureChunks(ctx, d.ID, chunker, rows)
			if err != nil {
				return rep, fmt.Errorf("%s: %w", d.ID, err)
			}
			if inserted {
				rep.ChunksWritten += len(rows)
			}
		}

		pending, err := st.PendingEmbeddings(ctx, d.ID, chunker, emb.Model())
		if err != nil {
			return rep, err
		}
		if len(pending) == 0 {
			continue
		}
		texts := make([]string, len(pending))
		chunkIDs := make([]int64, len(pending))
		for i, p := range pending {
			texts[i], chunkIDs[i] = p.Text, p.ID
		}
		vecs, err := emb.Embed(ctx, texts)
		if err != nil {
			return rep, fmt.Errorf("%s: embed: %w", d.ID, err)
		}
		if err := st.InsertEmbeddings(ctx, emb.Model(), chunkIDs, vecs); err != nil {
			return rep, fmt.Errorf("%s: store embeddings: %w", d.ID, err)
		}
		rep.Embedded += len(vecs)
		slog.Debug("ingest: embedded", "doc", d.ID, "chunks", len(vecs))
	}

	deleted, err := st.DeleteDocumentsExcept(ctx, ids)
	if err != nil {
		return rep, err
	}
	rep.Deleted = int(deleted)
	return rep, nil
}

func toRows(chunks []Chunk) []store.ChunkRow {
	rows := make([]store.ChunkRow, len(chunks))
	for i, c := range chunks {
		rows[i] = store.ChunkRow{Ord: c.Ord, Heading: c.Heading, Body: c.Body, Tokens: c.Tokens}
	}
	return rows
}
