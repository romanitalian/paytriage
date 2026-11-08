// Package retrieve finds the chunks that answer a question: vector search, full-text search,
// or both fused with Reciprocal Rank Fusion (DESIGN §4.3). A rerank step comes later behind the
// same interface.
package retrieve

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"go.opentelemetry.io/otel/attribute"

	"github.com/romanitalian/paytriage/internal/telemetry"

	"github.com/romanitalian/paytriage/internal/embed"
	"github.com/romanitalian/paytriage/internal/store"
)

// Mode selects the retrieval strategy.
type Mode string

// Retrieval modes.
const (
	ModeVector   Mode = "vector"
	ModeFullText Mode = "fulltext"
	ModeHybrid   Mode = "hybrid"
)

// ParseMode validates a mode name.
func ParseMode(s string) (Mode, error) {
	switch m := Mode(s); m {
	case ModeVector, ModeFullText, ModeHybrid:
		return m, nil
	}
	return "", fmt.Errorf("retrieve: unknown mode %q (vector | fulltext | hybrid)", s)
}

// Retriever searches one chunker's chunks with one embedding model.
type Retriever struct {
	Store    *store.Store
	Embedder embed.Embedder
	Chunker  string
	K        int  // chunks returned; default 8
	Mode     Mode // default hybrid
	// Candidates is how many results each side contributes to fusion; default 20.
	Candidates int
	// RRFK is the rank constant in 1/(k+rank); default 60, the value from the original RRF paper.
	RRFK int
}

// Retrieve returns the top K chunks for the query, best first.
func (r *Retriever) Retrieve(ctx context.Context, query string) (hits []store.Hit, err error) {
	k := r.K
	if k <= 0 {
		k = 8
	}
	ctx, span := telemetry.Start(ctx, "retrieve",
		attribute.String("retrieve.mode", string(r.mode())),
		attribute.Int("retrieve.k", k),
		attribute.String("retrieve.chunker", r.Chunker),
		attribute.Int("retrieve.query_chars", len(query)))
	defer func() {
		_ = telemetry.Fail(span, err)
		span.SetAttributes(attribute.Int("retrieve.hits", len(hits)))
		if len(hits) > 0 {
			span.SetAttributes(attribute.String("retrieve.top_document", hits[0].DocumentID))
		}
		span.End()
	}()
	switch r.mode() {
	case ModeVector:
		return r.vector(ctx, query, k)
	case ModeFullText:
		return r.Store.FullTextSearch(ctx, r.Chunker, query, k)
	default:
		n := r.Candidates
		if n <= 0 {
			n = 20
		}
		vec, err := r.vector(ctx, query, n)
		if err != nil {
			return nil, err
		}
		fctx, fspan := telemetry.Start(ctx, "retrieve.fulltext")
		fts, err := r.Store.FullTextSearch(fctx, r.Chunker, query, n)
		_ = telemetry.Fail(fspan, err)
		fspan.End()
		if err != nil {
			return nil, err
		}
		rrfK := r.RRFK
		if rrfK <= 0 {
			rrfK = 60
		}
		_, fuse := telemetry.Start(ctx, "retrieve.fuse", attribute.Int("retrieve.vector_hits", len(vec)), attribute.Int("retrieve.fulltext_hits", len(fts)))
		hits = Fuse(rrfK, k, vec, fts)
		fuse.End()
		return hits, nil
	}
}

func (r *Retriever) mode() Mode {
	if r.Mode == "" {
		return ModeHybrid
	}
	return r.Mode
}

func (r *Retriever) vector(ctx context.Context, query string, k int) (_ []store.Hit, err error) {
	ctx, span := telemetry.Start(ctx, "retrieve.vector", attribute.String("embed.model", r.Embedder.Model()))
	defer func() { _ = telemetry.Fail(span, err); span.End() }()
	if q, ok := r.Embedder.(embed.QueryPrefixer); ok {
		query = q.QueryPrefix() + query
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

// Fuse merges ranked lists with Reciprocal Rank Fusion: each chunk scores the sum of 1/(rrfK + rank)
// over the lists it appears in. Rank-based, so the lists' raw scores (cosine vs ts_rank) never need
// to be comparable. The returned Score is the fused score.
func Fuse(rrfK, k int, lists ...[]store.Hit) []store.Hit {
	type acc struct {
		hit   store.Hit
		score float64
		first int // best rank seen, for stable tie-breaking
	}
	byID := map[int64]*acc{}
	for _, list := range lists {
		for i, h := range list {
			a, ok := byID[h.ChunkID]
			if !ok {
				a = &acc{hit: h, first: i}
				byID[h.ChunkID] = a
			}
			a.score += 1 / float64(rrfK+i+1)
			if i < a.first {
				a.first = i
			}
		}
	}
	out := make([]*acc, 0, len(byID))
	for _, a := range byID {
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].score != out[j].score {
			return out[i].score > out[j].score
		}
		if out[i].first != out[j].first {
			return out[i].first < out[j].first
		}
		return out[i].hit.ChunkID < out[j].hit.ChunkID
	})
	if len(out) > k {
		out = out[:k]
	}
	hits := make([]store.Hit, len(out))
	for i, a := range out {
		hits[i] = a.hit
		hits[i].Score = a.score
	}
	return hits
}
