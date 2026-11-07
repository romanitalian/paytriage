package embed

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
)

func fakeOllama(t *testing.T, dims int, calls *atomic.Int32) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/embed" {
			http.NotFound(w, r)
			return
		}
		calls.Add(1)
		var req struct {
			Model string   `json:"model"`
			Input []string `json:"input"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Model != "bge-m3" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		out := make([][]float32, len(req.Input))
		for i, s := range req.Input {
			v := make([]float32, dims)
			v[0] = float32(len(s))
			out[i] = v
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"embeddings": out})
	}))
}

func TestOllamaBatches(t *testing.T) {
	var calls atomic.Int32
	srv := fakeOllama(t, 1024, &calls)
	defer srv.Close()
	o := NewOllama()
	o.BaseURL, o.BatchSize = srv.URL, 2

	vecs, err := o.Embed(context.Background(), []string{"a", "bb", "ccc"})
	if err != nil {
		t.Fatal(err)
	}
	if len(vecs) != 3 || vecs[2][0] != 3 || calls.Load() != 2 {
		t.Fatalf("vecs=%d first=%v calls=%d", len(vecs), vecs[2][0], calls.Load())
	}
}

func TestOllamaDimensionMismatch(t *testing.T) {
	var calls atomic.Int32
	srv := fakeOllama(t, 768, &calls)
	defer srv.Close()
	o := NewOllama()
	o.BaseURL = srv.URL
	if _, err := o.Embed(context.Background(), []string{"x"}); err == nil || !strings.Contains(err.Error(), "768") {
		t.Fatalf("err = %v", err)
	}
}

func TestCache(t *testing.T) {
	var calls atomic.Int32
	srv := fakeOllama(t, 1024, &calls)
	defer srv.Close()
	o := NewOllama()
	o.BaseURL = srv.URL
	dir := t.TempDir()

	c := &Cached{Inner: o, Dir: dir}
	if _, err := c.Embed(context.Background(), []string{"alpha", "beta"}); err != nil {
		t.Fatal(err)
	}
	vecs, err := c.Embed(context.Background(), []string{"beta", "gamma", "alpha"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Hits != 2 || c.Misses != 3 || calls.Load() != 2 {
		t.Fatalf("hits=%d misses=%d calls=%d", c.Hits, c.Misses, calls.Load())
	}
	if vecs[0][0] != 4 || vecs[1][0] != 5 || vecs[2][0] != 5 {
		t.Fatalf("wrong vectors: %v %v %v", vecs[0][0], vecs[1][0], vecs[2][0])
	}

	off := &Cached{Inner: o, Dir: dir, Offline: true}
	if _, err := off.Embed(context.Background(), []string{"alpha"}); err != nil {
		t.Fatalf("offline hit failed: %v", err)
	}
	if _, err := off.Embed(context.Background(), []string{"never seen"}); err == nil {
		t.Fatal("offline miss should fail")
	}
}

// TestOllamaLive runs against a real local Ollama when PAYTRIAGE_TEST_OLLAMA=1.
func TestOllamaLive(t *testing.T) {
	if os.Getenv("PAYTRIAGE_TEST_OLLAMA") != "1" {
		t.Skip("PAYTRIAGE_TEST_OLLAMA not set")
	}
	vecs, err := NewOllama().Embed(context.Background(), []string{"response code 91", "issuer inoperative"})
	if err != nil {
		t.Fatal(err)
	}
	if len(vecs) != 2 || len(vecs[0]) != 1024 {
		t.Fatalf("got %d vectors of %d dims", len(vecs), len(vecs[0]))
	}
}
