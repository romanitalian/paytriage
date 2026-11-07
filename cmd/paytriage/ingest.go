package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"time"

	"github.com/romanitalian/paytriage/internal/embed"
	"github.com/romanitalian/paytriage/internal/ingest"
	"github.com/romanitalian/paytriage/internal/retrieve"
	"github.com/romanitalian/paytriage/internal/store"
)

// commonFlags are shared by ingest and ask so both agree on chunker and embedder.
type commonFlags struct {
	chunk      int
	cache      string
	retrieval  string
	embedModel string
}

func (c *commonFlags) register(fs *flag.FlagSet) {
	fs.IntVar(&c.chunk, "chunk", ingest.DefaultChunkConfig.MaxTokens, "chunk size in tokens")
	fs.StringVar(&c.cache, "cache", ".cache/embeddings", "embedding cache directory")
	fs.StringVar(&c.retrieval, "retrieval", string(retrieve.ModeHybrid), "vector | fulltext | hybrid")
	fs.StringVar(&c.embedModel, "embed-model", "bge-m3", "Ollama embedding model (bge-m3 | mxbai-embed-large)")
}

// retriever builds the configured retriever (ask and eval).
func (c *commonFlags) retriever(st *store.Store, k int) (*retrieve.Retriever, error) {
	mode, err := retrieve.ParseMode(c.retrieval)
	if err != nil {
		return nil, err
	}
	return &retrieve.Retriever{Store: st, Embedder: c.embedder(false), Chunker: c.chunkConfig().ID(), K: k, Mode: mode}, nil
}

func (c *commonFlags) chunkConfig() ingest.ChunkConfig {
	cfg := ingest.DefaultChunkConfig
	cfg.MaxTokens = c.chunk
	return cfg
}

func (c *commonFlags) embedder(offline bool) *embed.Cached {
	return &embed.Cached{Inner: embed.NewOllamaModel(c.embedModel), Dir: c.cache, Offline: offline}
}

func runIngest(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("ingest", flag.ContinueOnError)
	var common commonFlags
	common.register(fs)
	corpus := fs.String("corpus", "corpus", "corpus root")
	offline := fs.Bool("offline", false, "fail on embedding-cache misses")
	if err := fs.Parse(args); err != nil {
		return err
	}

	st, err := store.Open(ctx, databaseURL())
	if err != nil {
		return err
	}
	defer st.Close()

	cfg := common.chunkConfig()
	emb := common.embedder(*offline)
	start := time.Now()
	rep, err := ingest.Run(ctx, os.DirFS(*corpus), st, emb, cfg)
	if err != nil {
		return err
	}
	docs, chunks, embedded, err := st.Stats(ctx, cfg.ID(), emb.Model())
	if err != nil {
		return err
	}
	slog.Info("ingest: done",
		"chunker", cfg.ID(), "model", emb.Model(),
		"documents", rep.Documents, "changed", rep.Changed, "unchanged", rep.Unchanged, "deleted", rep.Deleted,
		"chunks_written", rep.ChunksWritten, "embedded", rep.Embedded,
		"cache_hits", emb.Hits, "cache_misses", emb.Misses,
		"db_documents", docs, "db_chunks", chunks, "db_embedded", embedded,
		"took", time.Since(start).Round(time.Millisecond))
	return nil
}
