package chat

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/romanitalian/paytriage/internal/store"
)

// Memory is a Store in memory, for evals and tests.
type Memory struct {
	mu       sync.Mutex
	n        int
	sessions map[string]*store.Session
	messages map[string][]store.ChatMessage
}

// NewMemory returns an empty store.
func NewMemory() *Memory {
	return &Memory{sessions: map[string]*store.Session{}, messages: map[string][]store.ChatMessage{}}
}

// CreateSession starts a session.
func (m *Memory) CreateSession(context.Context) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.n++
	id := fmt.Sprintf("ses_mem%d", m.n)
	m.sessions[id] = &store.Session{ID: id, State: []byte(`{}`), CreatedAt: time.Now()}
	return id, nil
}

// GetSession loads a session and its messages.
func (m *Memory) GetSession(_ context.Context, id string) (store.Session, []store.ChatMessage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok {
		return store.Session{}, nil, store.ErrUnknownSession
	}
	return *s, append([]store.ChatMessage(nil), m.messages[id]...), nil
}

// AppendMessage adds a message.
func (m *Memory) AppendMessage(_ context.Context, msg store.ChatMessage, a *store.AnswerRow) (store.ChatMessage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.sessions[msg.SessionID]; !ok {
		return msg, store.ErrUnknownSession
	}
	msg.Seq = len(m.messages[msg.SessionID]) + 1
	if msg.Status == "" {
		msg.Status = "complete"
	}
	if a != nil {
		msg.AnswerID = store.NewAnswerID()
	}
	msg.CreatedAt = time.Now()
	m.messages[msg.SessionID] = append(m.messages[msg.SessionID], msg)
	return msg, nil
}

// SetSessionState replaces the state.
func (m *Memory) SetSessionState(_ context.Context, id string, state []byte) error {
	return m.edit(id, func(s *store.Session) { s.State = state })
}

// RenameSession sets the title.
func (m *Memory) RenameSession(_ context.Context, id, title string) error {
	return m.edit(id, func(s *store.Session) { s.Title = title })
}

func (m *Memory) edit(id string, f func(*store.Session)) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok {
		return store.ErrUnknownSession
	}
	f(s)
	return nil
}

// SetCorrection attaches, changes or removes the correction of one reply.
func (m *Memory) SetCorrection(_ context.Context, id string, seq int, text string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.sessions[id]; !ok {
		return store.ErrUnknownSession
	}
	msgs := m.messages[id]
	if seq < 1 || seq > len(msgs) || !msgs[seq-1].Correctable() {
		return store.ErrNotCorrectable
	}
	n := 0
	for i, x := range msgs {
		if x.Correction != "" && i != seq-1 {
			n++
		}
	}
	if text != "" && n >= store.MaxCorrections {
		return store.ErrTooManyCorrections
	}
	msgs[seq-1].Correction = text
	return nil
}

// ListSessions returns sessions with messages, newest first.
func (m *Memory) ListSessions(_ context.Context, limit int) ([]store.Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []store.Session
	for id, s := range m.sessions {
		if n := len(m.messages[id]); n > 0 {
			x := *s
			x.Messages = n
			out = append(out, x)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out[:min(limit, len(out))], nil
}

// DeleteSession removes a session.
func (m *Memory) DeleteSession(_ context.Context, id string) error {
	err := m.edit(id, func(*store.Session) {})
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sessions, id)
	delete(m.messages, id)
	return err
}

// Dump returns everything stored, for tests that look for data that must not be there.
func (m *Memory) Dump() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := ""
	for id, s := range m.sessions {
		out += s.Title + string(s.State)
		for _, x := range m.messages[id] {
			out += "\n" + x.Content + string(x.Payload) + x.Correction
		}
	}
	return out
}
