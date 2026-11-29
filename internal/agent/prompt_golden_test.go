package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/romanitalian/paytriage/internal/llm"
)

// The one-shot diagnosis prompt was measured (11 of 11 root causes by hand), so a refactoring must not change a
// byte of it. After a deliberate change: re-run the agent eval, then `UPDATE_GOLDEN=1 go test ./internal/agent`.
func TestDiagnosisPromptUnchanged(t *testing.T) {
	raw, err := os.ReadFile("../../eval/agentic.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Cases []struct {
			ID       string `yaml:"id"`
			Question string `yaml:"question"`
		} `yaml:"cases"`
	}
	if err := yaml.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	var prompt string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []llm.Message `json:"messages"`
			Format   any           `json:"format"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		content := `{"root_cause":"x","evidence":[],"actions":[],"merchant_reply":"y"}`
		if req.Format == nil {
			b, _ := json.Marshal(req.Messages)
			prompt, content = string(b), "Cause: x."
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"model": "fake", "message": map[string]any{"role": "assistant", "content": content}})
	}))
	defer srv.Close()
	c := llm.NewClient()
	c.BaseURL = srv.URL

	got := map[string]string{}
	for _, cs := range f.Cases {
		if _, err := (&Agent{LLM: c, PSP: world}).Diagnose(context.Background(), cs.Question); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256([]byte(prompt))
		got[cs.ID] = hex.EncodeToString(sum[:8])
	}
	const path = "testdata/diagnosis_prompts.json"
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		b, _ := json.MarshalIndent(got, "", "  ")
		_ = os.MkdirAll("testdata", 0o750)
		if err := os.WriteFile(path, append(b, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var want map[string]string
	if err := json.Unmarshal(b, &want); err != nil {
		t.Fatal(err)
	}
	for id, sum := range want {
		if got[id] != sum {
			t.Errorf("%s: the diagnosis prompt changed", id)
		}
	}
	if len(got) != len(want) {
		t.Errorf("%d cases, golden has %d", len(got), len(want))
	}
}
