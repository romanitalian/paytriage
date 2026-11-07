// Package retrieve finds the chunks that answer a question. M1: vector search only.
// M2 adds full-text search, Reciprocal Rank Fusion and an optional rerank behind the same interface.
package retrieve

import (
	"context"
	"errors"

	"github.com/romanitalian/paytriage/internal/embed"
	"github.com/romanitalian/paytriage/internal/store"
)

// Retriever runs vector search over one chunker's chunks with one embedding model.
type Retriever struct {
	Store    *store.Store
	Embedder embed.Embedder
	Chunker  string
	K        int // chunks returned; default 8
}

// Retrieve returns the top K chunks for the query, best first.
func (r *Retriever) Retrieve(ctx context.Context, query string) ([]store.Hit, error) {
	k := r.K
	if k <= 0 {
		k = 8
	}
	vecs, err := r.Embedder.Embed(ctx, []string{query})
	if err != nil {
		return nil, err
	}
	if len(vecs) != 1 {
		return nil, errors.New("retrieve: embedder returned no vector")
	}
	return r.Store.VectorSearch(ctx, r.Embedder.Model(), r.Chunker, vecs[0], k)
}
