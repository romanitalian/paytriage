package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.opentelemetry.io/otel/trace"

	"github.com/romanitalian/paytriage/internal/agent"
	"github.com/romanitalian/paytriage/internal/assist"
	"github.com/romanitalian/paytriage/internal/chat"
	"github.com/romanitalian/paytriage/internal/llm"
	"github.com/romanitalian/paytriage/internal/store"
	"github.com/romanitalian/paytriage/internal/telemetry"
)

// Sessions stores chat sessions; the messages themselves go through chat.Service.
type Sessions interface {
	CreateSession(ctx context.Context) (string, error)
	ListSessions(ctx context.Context, limit int) ([]store.Session, error)
	DeleteSession(ctx context.Context, id string) error
}

const (
	maxSessions = 200
	maxTitle    = 120
	maxMessage  = 8000
)

func (s *Server) sessionRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/sessions", s.createSession)
	mux.HandleFunc("GET /v1/sessions", s.listSessions)
	mux.HandleFunc("GET /v1/sessions/{id}", s.getSession)
	mux.HandleFunc("PATCH /v1/sessions/{id}", s.renameSession)
	mux.HandleFunc("DELETE /v1/sessions/{id}", s.deleteSession)
	mux.HandleFunc("POST /v1/sessions/{id}/messages", s.sendMessage)
	mux.HandleFunc("PUT /v1/sessions/{id}/messages/{seq}/correction", s.setCorrection)
	mux.HandleFunc("DELETE /v1/sessions/{id}/messages/{seq}/correction", s.removeCorrection)
	mux.HandleFunc("GET /v1/sessions/{id}/messages/{seq}/export", s.exportCorrection)
}

func sessionBody(x store.Session) map[string]any {
	return map[string]any{"id": x.ID, "title": x.Title, "messages": x.Messages, "created_at": x.CreatedAt, "updated_at": x.UpdatedAt}
}

// chatFail answers an error of a session endpoint.
func (s *Server) chatFail(w http.ResponseWriter, r *http.Request, op string, err error) {
	switch {
	case errors.Is(err, store.ErrUnknownSession):
		writeErr(w, http.StatusNotFound, "unknown session id")
	case errors.Is(err, store.ErrNotCorrectable), errors.Is(err, chat.ErrNotCorrected):
		writeErr(w, http.StatusNotFound, "unknown reply, or it has no correction or cannot have one")
	case errors.Is(err, store.ErrTooManyCorrections):
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("a conversation holds at most %d corrections; change or remove one", store.MaxCorrections))
	case errors.Is(err, chat.ErrBusy):
		writeErr(w, http.StatusConflict, "the session is answering another message")
	case errors.Is(err, store.ErrUnredacted), errors.Is(err, assist.ErrPANLeak):
		writeErr(w, http.StatusBadRequest, "the text still holds a card number and was not stored")
	default:
		s.fail(w, r, op, err)
	}
}

func (s *Server) createSession(w http.ResponseWriter, r *http.Request) {
	id, err := s.Sessions.CreateSession(r.Context())
	if err != nil {
		s.fail(w, r, "create session", err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"id": id})
}

func (s *Server) listSessions(w http.ResponseWriter, r *http.Request) {
	list, err := s.Sessions.ListSessions(r.Context(), maxSessions)
	if err != nil {
		s.fail(w, r, "list sessions", err)
		return
	}
	out := make([]map[string]any, len(list))
	for i, x := range list {
		out[i] = sessionBody(x)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) getSession(w http.ResponseWriter, r *http.Request) {
	ses, msgs, err := s.Chat.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		s.chatFail(w, r, "session", err)
		return
	}
	body := sessionBody(ses)
	if msgs == nil {
		msgs = []chat.Message{}
	}
	body["messages"] = msgs
	writeJSON(w, http.StatusOK, body)
}

func (s *Server) renameSession(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Title string `json:"title"`
	}
	if !decode(w, r, &req) {
		return
	}
	title := strings.TrimSpace(req.Title)
	if n := len([]rune(title)); n < 1 || n > maxTitle {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("title must be 1–%d characters", maxTitle))
		return
	}
	if err := s.Chat.Rename(r.Context(), r.PathValue("id"), title); err != nil {
		s.chatFail(w, r, "rename session", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) deleteSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	err := s.Chat.WithIdle(id, func() error { return s.Sessions.DeleteSession(r.Context(), id) })
	if err == nil || errors.Is(err, store.ErrUnknownSession) {
		s.Chat.Forget(id)
	}
	if err != nil {
		s.chatFail(w, r, "delete session", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// sendMessage answers as server-sent events: "accepted", then "step" and "partial" events, then one "final" or
// "error". Problems found before the message is accepted are plain JSON errors. Closing the connection stops
// the reply.
func (s *Server) sendMessage(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Text string `json:"text"`
	}
	if !decode(w, r, &req) {
		return
	}
	if n := len([]rune(strings.TrimSpace(req.Text))); n < 1 || n > maxMessage {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("text must be 1–%d characters", maxMessage))
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusNotImplemented, "streaming not available")
		return
	}
	accepted := false
	event := func(name string, v any) {
		if !accepted {
			accepted = true
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Cache-Control", "no-cache")
			w.WriteHeader(http.StatusOK)
		}
		b, _ := json.Marshal(v)
		_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, b)
		flusher.Flush()
	}
	start := time.Now()
	msg, err := s.Chat.Send(r.Context(), r.PathValue("id"), req.Text, chat.Sink{
		Accepted: func(seq int, title string) { event("accepted", map[string]any{"seq": seq, "title": title}) },
		Step: func(st agent.Step) {
			event("step", map[string]any{"tool": st.Tool, "args": st.Args, "auto": st.Auto, "error": st.Error})
		},
		Partial: func(text string) { event("partial", map[string]string{"text": text}) },
	})
	switch {
	case err == nil:
		s.countChat(msg)
		event("final", msg)
	case !accepted:
		s.chatFail(w, r, "chat", err)
	case r.Context().Err() != nil:
		if s.Metrics != nil {
			s.Metrics.ChatTurn("answer", "stopped", time.Since(start), 0, false)
		}
		slog.InfoContext(r.Context(), "server: chat reply stopped", "ms", time.Since(start).Milliseconds())
	default:
		if s.Metrics != nil {
			s.Metrics.ChatTurn("answer", "failed", time.Since(start), 0, false)
		}
		text := "the answer failed; send the message again"
		if errors.Is(err, llm.ErrUnavailable) {
			text = "local model unavailable: start Ollama and pull the models"
		}
		_ = telemetry.Fail(trace.SpanFromContext(r.Context()), err)
		slog.ErrorContext(r.Context(), "server", "op", "chat", "err", err)
		event("error", map[string]string{"error": text})
	}
}

// correct sets the correction of one reply while no turn is running. Empty text removes it.
func (s *Server) correct(w http.ResponseWriter, r *http.Request, text string) {
	id := r.PathValue("id")
	seq, err := strconv.Atoi(r.PathValue("seq"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "unknown reply")
		return
	}
	if err := s.Chat.WithIdle(id, func() error { return s.Chat.Correct(r.Context(), id, seq, text) }); err != nil {
		s.chatFail(w, r, "correction", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) setCorrection(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Text string `json:"text"`
	}
	if !decode(w, r, &req) {
		return
	}
	text := strings.TrimSpace(req.Text)
	if n := len([]rune(text)); n < 1 || n > chat.CorrectionLimit {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("text must be 1–%d characters", chat.CorrectionLimit))
		return
	}
	s.correct(w, r, text)
}

func (s *Server) removeCorrection(w http.ResponseWriter, r *http.Request) { s.correct(w, r, "") }

// exportCorrection returns a corrected reply as an eval case or a document draft, redacted as stored.
func (s *Server) exportCorrection(w http.ResponseWriter, r *http.Request) {
	seq, err := strconv.Atoi(r.PathValue("seq"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "unknown reply")
		return
	}
	var body, kind, ext string
	switch r.URL.Query().Get("as") {
	case "", "eval":
		kind, ext = "text/yaml", "yaml"
		body, err = s.Chat.ExportEval(r.Context(), r.PathValue("id"), seq)
	case "document":
		kind, ext = "text/markdown", "md"
		body, err = s.Chat.ExportDocument(r.Context(), r.PathValue("id"), seq)
	default:
		writeErr(w, http.StatusBadRequest, "as must be eval or document")
		return
	}
	if err != nil {
		s.chatFail(w, r, "export", err)
		return
	}
	w.Header().Set("Content-Type", kind+"; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="correction-%d.%s"`, seq, ext))
	_, _ = w.Write([]byte(body)) //nolint:gosec // G705: YAML or Markdown, sent as an attachment with nosniff, never as HTML
}

func (s *Server) countChat(m chat.Message) {
	if s.Metrics == nil {
		return
	}
	s.Metrics.ChatTurn(m.Kind, m.Status, time.Duration(m.Payload.LatencyMS)*time.Millisecond, m.Payload.ContextTokens, m.Payload.Shortened > 0)
	for _, st := range m.Payload.Steps {
		s.Metrics.ToolCall(st.Tool, st.Auto)
	}
	s.Metrics.Playbooks(m.Payload.Playbooks)
	if m.Payload.NotFound {
		s.Metrics.NotFound()
	}
}

// localOnly refuses requests whose Host is not this machine, so a web page cannot reach stored conversations by
// pointing its own domain at 127.0.0.1 (DNS rebinding). Probes and metrics hold no content and stay open to the
// local Prometheus container.
func localOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/metrics", "/healthz", "/readyz":
			next.ServeHTTP(w, r)
			return
		}
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		host = strings.Trim(host, "[]")
		if ip := net.ParseIP(host); !strings.EqualFold(host, "localhost") && (ip == nil || !ip.IsLoopback()) {
			writeErr(w, http.StatusForbidden, "this server answers on localhost only")
			return
		}
		next.ServeHTTP(w, r)
	})
}
