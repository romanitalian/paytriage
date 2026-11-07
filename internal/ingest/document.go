// Package ingest loads the Markdown corpus and splits documents into retrievable chunks.
package ingest

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// DocTypes are the allowed values of doc_type; the folder name must match.
var DocTypes = map[string]string{
	"runbooks":    "runbook",
	"postmortems": "postmortem",
	"reference":   "reference",
	"api":         "api",
}

// Document is one corpus file.
type Document struct {
	ID      string // path without extension, relative to the corpus root: "runbooks/acquirer-timeouts"
	DocType string
	Title   string
	Updated time.Time
	Owner   string
	Tags    []string
	Body    string // Markdown without front matter
	SHA256  string // of the whole file, front matter included
}

type frontMatter struct {
	Title   string   `yaml:"title"`
	DocType string   `yaml:"doc_type"`
	Updated string   `yaml:"updated"`
	Owner   string   `yaml:"owner"`
	Tags    []string `yaml:"tags"`
}

// LoadCorpus reads every *.md file under fsys (recursively), sorted by path.
func LoadCorpus(fsys fs.FS) ([]Document, error) {
	var docs []Document
	var errs []error
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || path.Ext(p) != ".md" {
			return nil
		}
		raw, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		doc, err := ParseDocument(p, raw)
		if err != nil {
			errs = append(errs, err)
			return nil
		}
		docs = append(docs, doc)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	sort.Slice(docs, func(i, j int) bool { return docs[i].ID < docs[j].ID })
	return docs, nil
}

// ParseDocument parses one file; p is its path relative to the corpus root.
func ParseDocument(p string, raw []byte) (Document, error) {
	sum := sha256.Sum256(raw)
	doc := Document{ID: strings.TrimSuffix(p, ".md"), SHA256: hex.EncodeToString(sum[:])}

	fmRaw, body, ok := splitFrontMatter(raw)
	if !ok {
		return doc, fmt.Errorf("%s: missing front matter", p)
	}
	var fm frontMatter
	if err := yaml.Unmarshal(fmRaw, &fm); err != nil {
		return doc, fmt.Errorf("%s: front matter: %w", p, err)
	}
	if fm.Title == "" {
		return doc, fmt.Errorf("%s: front matter: title is required", p)
	}
	folder := strings.SplitN(p, "/", 2)[0]
	want, known := DocTypes[folder]
	if !known {
		return doc, fmt.Errorf("%s: unknown corpus folder %q", p, folder)
	}
	if fm.DocType != want {
		return doc, fmt.Errorf("%s: doc_type %q does not match folder %q (want %q)", p, fm.DocType, folder, want)
	}
	updated, err := time.Parse("2006-01-02", fm.Updated)
	if err != nil {
		return doc, fmt.Errorf("%s: front matter: updated must be YYYY-MM-DD: %w", p, err)
	}

	doc.DocType, doc.Title, doc.Updated, doc.Owner, doc.Tags = fm.DocType, fm.Title, updated, fm.Owner, fm.Tags
	doc.Body = string(body)
	return doc, nil
}

func splitFrontMatter(raw []byte) (fm, body []byte, ok bool) {
	raw = bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
	if !bytes.HasPrefix(raw, []byte("---\n")) {
		return nil, raw, false
	}
	rest := raw[4:]
	end := bytes.Index(rest, []byte("\n---\n"))
	if end < 0 {
		return nil, raw, false
	}
	return rest[:end], rest[end+5:], true
}
