package eval

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/romanitalian/paytriage/internal/chat"
	"github.com/romanitalian/paytriage/internal/ingest"
	"github.com/romanitalian/paytriage/internal/store"
)

// nasty would break YAML, Markdown or front matter if it were not quoted.
const nasty = "It's \"wrong\": - x\n---\n# Heading\ntags: [a]\n<EMAIL_1> #no comment"

func exported(t *testing.T) (*chat.Service, string) {
	t.Helper()
	mem, ctx := chat.NewMemory(), context.Background()
	id, _ := mem.CreateSession(ctx)
	for _, m := range []store.ChatMessage{
		{Role: "user", Kind: "message", Content: "first: " + nasty},
		{Role: "assistant", Kind: "diagnosis", Content: "Cause: x [1]."},
		{Role: "user", Kind: "message", Content: "lost"},
		{Role: "assistant", Kind: "answer", Status: "failed"},
		{Role: "user", Kind: "message", Content: "second"},
		{Role: "assistant", Kind: "answer", Content: "wrong " + nasty, Payload: []byte(`{"sources":[{"n":1,"document_id":"runbooks/a","heading":"A"}],"cited":[1]}`)},
		{Role: "user", Kind: "message", Content: "after"},
		{Role: "assistant", Kind: "answer", Content: "later"},
	} {
		m.SessionID = id
		if _, err := mem.AppendMessage(ctx, m, nil); err != nil {
			t.Fatal(err)
		}
	}
	_ = mem.RenameSession(ctx, id, nasty)
	for seq, text := range map[int]string{2: "earlier " + nasty, 6: "right " + nasty} {
		if err := mem.SetCorrection(ctx, id, seq, text); err != nil {
			t.Fatal(err)
		}
	}
	return &chat.Service{Store: mem}, id
}

func TestExportedCaseLoads(t *testing.T) {
	s, id := exported(t)
	out, err := s.ExportEval(context.Background(), id, 6)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "c.yaml")
	if err := os.WriteFile(p, []byte(out), 0o600); err != nil {
		t.Fatal(err)
	}
	list, ok, err := LoadConversations(p)
	if err != nil || !ok || len(list) != 1 {
		t.Fatalf("%v %v\n%s", ok, err, out)
	}
	turns := list[0].Turns
	if len(turns) != 2 || turns[0].Say != "first: "+nasty || turns[0].Correct != "earlier "+nasty || turns[1].Expect != "right "+nasty || turns[1].Correct != "" {
		t.Fatalf("%+v", turns)
	}
	if strings.Contains(out, "lost") || strings.Contains(out, "after") {
		t.Fatal("failed and later turns do not belong to the case")
	}
}

func TestExportedDocumentIsValid(t *testing.T) {
	s, id := exported(t)
	out, err := s.ExportDocument(context.Background(), id, 6)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := ingest.ParseDocument("runbooks/draft.md", []byte(out))
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if strings.Contains(doc.Body, "\n# Heading") || !strings.Contains(out, "> right It's") || !strings.Contains(out, "runbooks/a") {
		t.Fatal(out)
	}
	if _, err := s.ExportDocument(context.Background(), id, 8); err == nil {
		t.Fatal("a reply without a correction has nothing to export")
	}
}
