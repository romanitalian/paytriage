// Package embed turns text into vectors. Implementations are swappable so the eval can compare them;
// every vector must have Dim() dimensions (1024 for the current schema).
package embed

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// Embedder embeds a batch of texts. Model returns the name stored with the vectors, e.g. "ollama/bge-m3".
type Embedder interface {
	Model() string
	Dim() int
	Embed(ctx context.Context, texts []string) ([][]float32, error)
}

// Ollama talks to a local Ollama server's /api/embed endpoint.
type Ollama struct {
	BaseURL   string // default $OLLAMA_HOST or http://localhost:11434
	Name      string // Ollama model name, e.g. "bge-m3"
	Dims      int
	BatchSize int
	HTTP      *http.Client
	// Query is prepended to search queries (not documents) for models trained that way.
	Query string
}

// QueryPrefixes lists the query instruction each supported model expects.
var QueryPrefixes = map[string]string{
	"bge-m3":            "",
	"mxbai-embed-large": "Represent this sentence for searching relevant passages: ",
}

// NewOllamaModel returns a local embedder for a named model with its query prefix.
func NewOllamaModel(name string) *Ollama {
	o := NewOllama()
	o.Name, o.Query = name, QueryPrefixes[name]
	return o
}

// QueryPrefix implements QueryPrefixer.
func (o *Ollama) QueryPrefix() string { return o.Query }

// QueryPrefixer is implemented by embedders whose model wants an instruction before search queries.
type QueryPrefixer interface {
	QueryPrefix() string
}

// NewOllama returns the default local embedder: bge-m3, 1024 dimensions.
func NewOllama() *Ollama {
	base := strings.TrimRight(os.Getenv("OLLAMA_HOST"), "/")
	if base == "" {
		base = "http://localhost:11434"
	}
	if !strings.Contains(base, "://") {
		base = "http://" + base
	}
	return &Ollama{BaseURL: base, Name: "bge-m3", Dims: 1024, BatchSize: 32, HTTP: &http.Client{Timeout: 2 * time.Minute}}
}

// Model implements Embedder.
func (o *Ollama) Model() string { return "ollama/" + o.Name }

// Dim implements Embedder.
func (o *Ollama) Dim() int { return o.Dims }

// Embed implements Embedder, sending texts in batches.
func (o *Ollama) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, 0, len(texts))
	bs := o.BatchSize
	if bs <= 0 {
		bs = 32
	}
	for start := 0; start < len(texts); start += bs {
		end := min(start+bs, len(texts))
		vecs, err := o.embedBatch(ctx, texts[start:end])
		if err != nil {
			return nil, err
		}
		out = append(out, vecs...)
	}
	return out, nil
}

func (o *Ollama) embedBatch(ctx context.Context, texts []string) ([][]float32, error) {
	body, err := json.Marshal(map[string]any{"model": o.Name, "input": texts})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.BaseURL+"/api/embed", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := o.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ollama: %w (is it running? `ollama serve`)", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ollama: %s: %s", resp.Status, strings.TrimSpace(string(raw)))
	}
	var parsed struct {
		Embeddings [][]float32 `json:"embeddings"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("ollama: decode: %w", err)
	}
	if len(parsed.Embeddings) != len(texts) {
		return nil, fmt.Errorf("ollama: got %d vectors for %d texts", len(parsed.Embeddings), len(texts))
	}
	for _, v := range parsed.Embeddings {
		if len(v) != o.Dims {
			return nil, fmt.Errorf("ollama: model %s returned %d dimensions, want %d", o.Name, len(v), o.Dims)
		}
	}
	return parsed.Embeddings, nil
}
