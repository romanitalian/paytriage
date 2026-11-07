package embed

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strings"
)

// Cached wraps an Embedder with an on-disk cache keyed by model and text.
// Re-ingesting an unchanged corpus, or running the eval in CI with a committed cache,
// then needs no embedding server at all.
type Cached struct {
	Inner Embedder
	Dir   string // e.g. ".cache/embeddings"
	// Offline makes a cache miss an error instead of calling Inner (useful in CI).
	Offline bool

	Hits, Misses int
}

// Model implements Embedder.
func (c *Cached) Model() string { return c.Inner.Model() }

// Dim implements Embedder.
func (c *Cached) Dim() int { return c.Inner.Dim() }

// QueryPrefix passes the inner embedder's query prefix through.
func (c *Cached) QueryPrefix() string {
	if q, ok := c.Inner.(QueryPrefixer); ok {
		return q.QueryPrefix()
	}
	return ""
}

// Embed implements Embedder: cached vectors are read from disk, the rest are embedded in one batch call.
func (c *Cached) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	var missIdx []int
	var missTexts []string
	for i, t := range texts {
		v, err := c.read(t)
		switch {
		case err == nil:
			out[i] = v
			c.Hits++
		case errors.Is(err, fs.ErrNotExist):
			missIdx = append(missIdx, i)
			missTexts = append(missTexts, t)
		default:
			return nil, err
		}
	}
	if len(missTexts) == 0 {
		return out, nil
	}
	if c.Offline {
		return nil, fmt.Errorf("embed cache: %d of %d texts not cached for %s and offline mode is on", len(missTexts), len(texts), c.Model())
	}
	vecs, err := c.Inner.Embed(ctx, missTexts)
	if err != nil {
		return nil, err
	}
	for k, i := range missIdx {
		out[i] = vecs[k]
		c.Misses++
		if err := c.write(missTexts[k], vecs[k]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (c *Cached) path(text string) string {
	h := sha256.Sum256([]byte(c.Model() + "\x00" + text))
	key := hex.EncodeToString(h[:])
	model := strings.NewReplacer("/", "_", ":", "_").Replace(c.Model())
	return filepath.Join(c.Dir, model, key[:2], key+".f32")
}

func (c *Cached) read(text string) ([]float32, error) {
	raw, err := os.ReadFile(c.path(text))
	if err != nil {
		return nil, err
	}
	if len(raw) != 4*c.Dim() {
		return nil, fmt.Errorf("embed cache: %s has %d bytes, want %d", c.path(text), len(raw), 4*c.Dim())
	}
	v := make([]float32, c.Dim())
	for i := range v {
		v[i] = math.Float32frombits(binary.LittleEndian.Uint32(raw[4*i:]))
	}
	return v, nil
}

func (c *Cached) write(text string, v []float32) error {
	p := c.path(text)
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return err
	}
	raw := make([]byte, 4*len(v))
	for i, f := range v {
		binary.LittleEndian.PutUint32(raw[4*i:], math.Float32bits(f))
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}
