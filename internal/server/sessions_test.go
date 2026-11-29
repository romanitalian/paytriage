package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/romanitalian/paytriage/internal/agent"
	"github.com/romanitalian/paytriage/internal/assist"
	"github.com/romanitalian/paytriage/internal/chat"
	"github.com/romanitalian/paytriage/internal/fakepsp"
	"github.com/romanitalian/paytriage/internal/llm"
	"github.com/romanitalian/paytriage/internal/store"
)

type noDocs struct{}

func (noDocs) Retrieve(context.Context, string) ([]store.Hit, error) {
	return []store.Hit{{DocumentID: "runbooks/x", Heading: "X", Body: "Do this."}}, nil
}

// chatServer serves a chat whose model answers with the given text, one word at a time.
func chatServer(t *testing.T, answer string, delay time.Duration) (*httptest.Server, *Server) {
	t.Helper()
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Stream bool `json:"stream"`
			Format any  `json:"format"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		content := answer
		if req.Format != nil {
			content = `{"root_cause":"x","evidence":[],"actions":[],"merchant_reply":"hi"}`
		}
		for _, word := range strings.SplitAfter(content, " ") {
			if r.Context().Err() != nil {
				return
			}
			if req.Stream {
				_ = json.NewEncoder(w).Encode(map[string]any{"message": map[string]any{"role": "assistant", "content": word}})
				w.(http.Flusher).Flush()
				time.Sleep(delay)
			}
		}
		if req.Stream {
			content = ""
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"message": map[string]any{"role": "assistant", "content": content}, "done": true})
	}))
	t.Cleanup(model.Close)
	c := llm.NewClient()
	c.BaseURL = model.URL
	psp, mem := fakepsp.Generate(42), chat.NewMemory()
	ag, as := &agent.Agent{LLM: c, PSP: psp, Retriever: noDocs{}}, &assist.Assistant{LLM: c, Retriever: noDocs{}}
	s, _ := newTestServer(fakeAsker{})
	s.Sessions, s.Chat, s.LocalOnly = mem, &chat.Service{Store: mem, Agent: ag, Assistant: as, Retriever: noDocs{}, LLM: c, PSP: psp}, true
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	return srv, s
}

func do(t *testing.T, ctx context.Context, method, url, body string, header ...string) *http.Response { //nolint:revive // t first reads better in tests
	t.Helper()
	req, _ := http.NewRequestWithContext(ctx, method, url, strings.NewReader(body))
	for i := 0; i+1 < len(header); i += 2 {
		if header[i] == "Host" {
			req.Host = header[i+1]
		} else {
			req.Header.Set(header[i], header[i+1])
		}
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = res.Body.Close() })
	return res
}

func read(t *testing.T, res *http.Response) string {
	t.Helper()
	var b strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := res.Body.Read(buf)
		b.Write(buf[:n])
		if err != nil {
			return b.String()
		}
	}
}

func newSession(t *testing.T, srv *httptest.Server) string {
	t.Helper()
	var out struct{ ID string }
	if err := json.NewDecoder(do(t, t.Context(), "POST", srv.URL+"/v1/sessions", "").Body).Decode(&out); err != nil || out.ID == "" {
		t.Fatal(err)
	}
	return out.ID
}

func TestChatOverHTTP(t *testing.T) {
	srv, _ := chatServer(t, "Cause: "+strings.Repeat("the app retried the request ", 8)+"[1].", 0)
	id := newSession(t, srv)
	res := do(t, t.Context(), "POST", srv.URL+"/v1/sessions/"+id+"/messages", `{"text":"charged twice pay_D0ub1e"}`)
	body := read(t, res)
	if res.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatal(res.Header)
	}
	for _, want := range []string{"event: accepted", "event: step", "event: partial", "event: final", `"kind":"diagnosis"`, `"title":"charged twice pay_D0ub1e"`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q in\n%s", want, body)
		}
	}
	if list := read(t, do(t, t.Context(), "GET", srv.URL+"/v1/sessions", "")); !strings.Contains(list, id) {
		t.Fatal(list)
	}
	if r := do(t, t.Context(), "PATCH", srv.URL+"/v1/sessions/"+id, `{"title":"Double charge for jane@example.com"}`); r.StatusCode != 204 {
		t.Fatal(r.Status)
	}
	if one := read(t, do(t, t.Context(), "GET", srv.URL+"/v1/sessions/"+id, "")); !strings.Contains(one, "Double charge for jane@example.com") || strings.Count(one, `"role"`) != 2 {
		t.Fatal(one)
	}
	if r := do(t, t.Context(), "DELETE", srv.URL+"/v1/sessions/"+id, ""); r.StatusCode != 204 {
		t.Fatal(r.Status)
	}
	if r := do(t, t.Context(), "GET", srv.URL+"/v1/sessions/"+id, ""); r.StatusCode != 404 {
		t.Fatal(r.Status)
	}
}

func TestChatErrors(t *testing.T) {
	srv, _ := chatServer(t, "x", 0)
	id := newSession(t, srv)
	for path, want := range map[string]int{"/v1/sessions/ses_none/messages|{\"text\":\"hi\"}": 404, "/v1/sessions/" + id + "/messages|{\"text\":\" \"}": 400,
		"/v1/sessions/" + id + "/messages|{\"nope\":1}": 400} {
		p, b, _ := strings.Cut(path, "|")
		if r := do(t, t.Context(), "POST", srv.URL+p, b); r.StatusCode != want || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("%s: %d, want %d", path, r.StatusCode, want)
		}
	}
	if r := do(t, t.Context(), "PATCH", srv.URL+"/v1/sessions/"+id, `{"title":""}`); r.StatusCode != 400 {
		t.Error(r.Status)
	}
}

func TestClosingTheConnectionStopsTheReply(t *testing.T) {
	srv, s := chatServer(t, strings.Repeat("word ", 400), 4*time.Millisecond)
	id := newSession(t, srv)
	ctx, cancel := context.WithCancel(t.Context())
	res := do(t, ctx, "POST", srv.URL+"/v1/sessions/"+id+"/messages", `{"text":"what does code 91 mean for us?"}`)
	buf := make([]byte, 64)
	for got := ""; !strings.Contains(got, "event: partial"); {
		n, err := res.Body.Read(buf)
		if err != nil {
			t.Fatal(err)
		}
		got += string(buf[:n])
	}
	if r := do(t, t.Context(), "POST", srv.URL+"/v1/sessions/"+id+"/messages", `{"text":"hello"}`); r.StatusCode != 409 {
		t.Fatalf("second message: %d", r.StatusCode)
	}
	if r := do(t, t.Context(), "DELETE", srv.URL+"/v1/sessions/"+id, ""); r.StatusCode != 409 {
		t.Fatalf("delete: %d", r.StatusCode)
	}
	cancel()
	for range 100 {
		if _, msgs, _ := s.Chat.Get(t.Context(), id); len(msgs) == 2 {
			if msgs[1].Status != "stopped" || msgs[1].Text == "" {
				t.Fatalf("%+v", msgs[1])
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the stopped reply was not stored")
}

func TestOtherSitesAreRefused(t *testing.T) {
	srv, _ := chatServer(t, "x", 0)
	id := newSession(t, srv)
	if r := do(t, t.Context(), "POST", srv.URL+"/v1/sessions/"+id+"/messages", `{"text":"hi"}`, "Origin", "https://evil.example", "Content-Type", "text/plain"); r.StatusCode != 403 {
		t.Errorf("cross-site post: %d", r.StatusCode)
	}
	if r := do(t, t.Context(), "DELETE", srv.URL+"/v1/sessions/"+id, "", "Sec-Fetch-Site", "cross-site"); r.StatusCode != 403 {
		t.Errorf("cross-site delete: %d", r.StatusCode)
	}
	if r := do(t, t.Context(), "GET", srv.URL+"/v1/sessions", "", "Host", "evil.example"); r.StatusCode != 403 {
		t.Errorf("rebound host: %d", r.StatusCode)
	}
	for _, host := range []string{"localhost:8080", "127.0.0.1:8080", "[::1]:8080"} {
		if r := do(t, t.Context(), "GET", srv.URL+"/v1/sessions", "", "Host", host); r.StatusCode != 200 {
			t.Errorf("%s: %d", host, r.StatusCode)
		}
	}
	if r := do(t, t.Context(), "GET", srv.URL+"/healthz", "", "Host", "host.docker.internal:8080"); r.StatusCode != 200 {
		t.Errorf("probe: %d", r.StatusCode)
	}
}

func TestCorrectionOverHTTP(t *testing.T) {
	srv, _ := chatServer(t, "Cause: the app retried the request.", 0)
	id := newSession(t, srv)
	read(t, do(t, t.Context(), "POST", srv.URL+"/v1/sessions/"+id+"/messages", `{"text":"charged twice pay_D0ub1e"}`))
	msg := srv.URL + "/v1/sessions/" + id + "/messages/"
	for _, c := range []struct {
		method, path, body string
		want               int
	}{
		{"GET", "2/export", "", 404}, // nothing to export yet
		{"PUT", "2/correction", `{"text":""}`, 400},
		{"PUT", "2/correction", `{"text":"` + strings.Repeat("x", 801) + `"}`, 400},
		{"PUT", "1/correction", `{"text":"not a reply"}`, 404},
		{"PUT", "x/correction", `{"text":"no"}`, 404},
		{"PUT", "2/correction", `{"text":"It was the web shop, card 4111 1111 1111 1111."}`, 204},
		{"GET", "2/export?as=nonsense", "", 400},
	} {
		if r := do(t, t.Context(), c.method, msg+c.path, c.body); r.StatusCode != c.want {
			t.Errorf("%s %s: %d, want %d", c.method, c.path, r.StatusCode, c.want)
		}
	}
	if one := read(t, do(t, t.Context(), "GET", srv.URL+"/v1/sessions/"+id, "")); !strings.Contains(one, "It was the web shop") || strings.Contains(one, "4111 1111") {
		t.Fatal(one)
	}
	for as, want := range map[string]string{"eval": "expect:", "document": "## What is right"} {
		r := do(t, t.Context(), "GET", msg+"2/export?as="+as, "")
		body := read(t, r)
		if r.StatusCode != 200 || !strings.Contains(body, want) || !strings.Contains(body, "It was the web shop") || strings.Contains(body, "4111 1111") || !strings.HasPrefix(r.Header.Get("Content-Disposition"), "attachment") {
			t.Errorf("%s: %d %s", as, r.StatusCode, body)
		}
	}
	if r := do(t, t.Context(), "PUT", msg+"2/correction", `{"text":"x"}`, "Origin", "https://evil.example"); r.StatusCode != 403 {
		t.Errorf("cross-site: %d", r.StatusCode)
	}
	if r := do(t, t.Context(), "DELETE", msg+"2/correction", ""); r.StatusCode != 204 {
		t.Error(r.Status)
	}
	if r := do(t, t.Context(), "GET", msg+"2/export", ""); r.StatusCode != 404 {
		t.Error(r.Status)
	}
}
