package store

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/romanitalian/paytriage/migrations"
)

// testStore opens the throwaway test database (see TestMigrateIdempotent) and migrates it.
func testStore(t *testing.T) *Store {
	t.Helper()
	url := os.Getenv("PAYTRIAGE_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("PAYTRIAGE_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	st, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	migs, err := LoadMigrations(migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Migrate(ctx, st.Pool, migs); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Pool.Exec(ctx, `TRUNCATE sessions, answers CASCADE`); err != nil {
		t.Fatal(err)
	}
	return st
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestSessionLifecycle(t *testing.T) {
	st, ctx := testStore(t), context.Background()
	id, err := st.CreateSession(ctx)
	must(t, err)
	if list, err := st.ListSessions(ctx, 10); err != nil || len(list) != 0 {
		t.Fatalf("an empty session is not listed: %v %v", list, err)
	}

	m1, err := st.AppendMessage(ctx, ChatMessage{SessionID: id, Role: "user", Kind: "message", Content: "why pay_7Hq2?"}, nil)
	must(t, err)
	m2, err := st.AppendMessage(ctx, ChatMessage{SessionID: id, Role: "assistant", Kind: "diagnosis", Content: "Cause: timeout", Payload: []byte(`{"root_cause":"timeout"}`)},
		&AnswerRow{Kind: "chat", Question: "why pay_7Hq2?", Answer: "Cause: timeout", Topic: "t", Model: "m"})
	must(t, err)
	if m1.Seq != 1 || m2.Seq != 2 || m2.AnswerID == "" || m2.Status != "complete" {
		t.Fatalf("%+v %+v", m1, m2)
	}
	must(t, st.SetSessionState(ctx, id, []byte(`{"merchant":"m_017"}`)))
	must(t, st.RenameSession(ctx, id, "Declined payment"))

	s, msgs, err := st.GetSession(ctx, id)
	must(t, err)
	if s.Title != "Declined payment" || len(msgs) != 2 || string(msgs[1].Payload) == "" || msgs[1].AnswerID != m2.AnswerID {
		t.Fatalf("%+v %+v", s, msgs)
	}
	list, err := st.ListSessions(ctx, 10)
	must(t, err)
	if len(list) != 1 || list[0].Messages != 2 {
		t.Fatalf("%+v", list)
	}
	must(t, st.SaveFeedback(ctx, m2.AnswerID, false, "vague"))

	must(t, st.DeleteSession(ctx, id))
	var left int
	must(t, st.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM sessions) + (SELECT count(*) FROM messages)
		+ (SELECT count(*) FROM answers) + (SELECT count(*) FROM feedback)`).Scan(&left))
	if left != 0 {
		t.Fatalf("%d rows left after delete", left)
	}
}

func TestUnknownSession(t *testing.T) {
	st, ctx := testStore(t), context.Background()
	_, _, err := st.GetSession(ctx, "ses_x")
	_, aerr := st.AppendMessage(ctx, ChatMessage{SessionID: "ses_x", Role: "user", Kind: "message", Content: "hi"},
		&AnswerRow{Kind: "chat", Question: "q", Answer: "a"})
	for _, e := range []error{err, aerr, st.RenameSession(ctx, "ses_x", "t"), st.DeleteSession(ctx, "ses_x"), st.SetSessionState(ctx, "ses_x", []byte(`{}`))} {
		if !errors.Is(e, ErrUnknownSession) {
			t.Fatalf("got %v", e)
		}
	}
	var n int
	must(t, st.Pool.QueryRow(ctx, `SELECT count(*) FROM answers`).Scan(&n))
	if n != 0 {
		t.Fatal("an answer was stored without its session")
	}
}

func TestStoreRefusesCardNumbers(t *testing.T) {
	st, ctx := testStore(t), context.Background()
	id, err := st.CreateSession(ctx)
	must(t, err)
	const pan = "4111 1111 1111 1111"
	_, e1 := st.AppendMessage(ctx, ChatMessage{SessionID: id, Role: "user", Kind: "message", Content: "card " + pan}, nil)
	_, e2 := st.AppendMessage(ctx, ChatMessage{SessionID: id, Role: "assistant", Kind: "answer", Content: "ok", Payload: []byte(`{"x":"4111111111111111"}`)}, nil)
	_, e3 := st.AppendMessage(ctx, ChatMessage{SessionID: id, Role: "assistant", Kind: "answer", Content: "ok"}, &AnswerRow{Kind: "chat", Question: pan, Answer: "a"})
	for _, e := range []error{e1, e2, e3, st.RenameSession(ctx, id, pan), st.SetSessionState(ctx, id, []byte(`{"f":"4111111111111111"}`))} {
		if !errors.Is(e, ErrUnredacted) {
			t.Fatalf("got %v", e)
		}
	}
}

func TestConcurrentAppendsGetDistinctSeq(t *testing.T) {
	st, ctx := testStore(t), context.Background()
	id, err := st.CreateSession(ctx)
	must(t, err)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if _, err := st.AppendMessage(ctx, ChatMessage{SessionID: id, Role: "user", Kind: "message", Content: "x"}, nil); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	_, msgs, err := st.GetSession(ctx, id)
	must(t, err)
	for i, m := range msgs {
		if m.Seq != i+1 {
			t.Fatalf("seq %d at %d", m.Seq, i)
		}
	}
	if len(msgs) != 8 {
		t.Fatalf("%d messages", len(msgs))
	}
}

func TestPurgeSessions(t *testing.T) {
	st, ctx := testStore(t), context.Background()
	var ids []string
	for range 3 {
		id, err := st.CreateSession(ctx)
		must(t, err)
		_, err = st.AppendMessage(ctx, ChatMessage{SessionID: id, Role: "assistant", Kind: "answer", Content: "a"}, &AnswerRow{Kind: "chat", Question: "q", Answer: "a"})
		must(t, err)
		ids = append(ids, id)
	}
	_, err := st.Pool.Exec(ctx, `UPDATE sessions SET updated_at = now() - interval '91 days' WHERE id = ANY($1)`, ids[:2])
	must(t, err)
	n, err := st.PurgeSessions(ctx, 90*24*time.Hour)
	must(t, err)
	var answers int
	must(t, st.Pool.QueryRow(ctx, `SELECT count(*) FROM answers`).Scan(&answers))
	if n != 2 || answers != 1 {
		t.Fatalf("purged %d, answers left %d", n, answers)
	}
	if n, err := st.PurgeSessions(ctx, 0); err != nil || n != 0 {
		t.Fatalf("0 keeps everything: %d %v", n, err)
	}
}

func TestCorrections(t *testing.T) {
	st, ctx := testStore(t), context.Background()
	id, err := st.CreateSession(ctx)
	must(t, err)
	add := func(role, kind, status string) int {
		m, err := st.AppendMessage(ctx, ChatMessage{SessionID: id, Role: role, Kind: kind, Content: "x", Status: status}, nil)
		must(t, err)
		return m.Seq
	}
	user, reply := add("user", "message", ""), add("assistant", "answer", "")
	failed, outside := add("assistant", "answer", "failed"), add("assistant", "out_of_case", "")
	for _, seq := range []int{user, failed, outside, 99} {
		if err := st.SetCorrection(ctx, id, seq, "no"); !errors.Is(err, ErrNotCorrectable) {
			t.Errorf("seq %d: %v", seq, err)
		}
	}
	if err := st.SetCorrection(ctx, "ses_x", reply, "no"); !errors.Is(err, ErrUnknownSession) {
		t.Error(err)
	}
	if err := st.SetCorrection(ctx, id, reply, "card 4111 1111 1111 1111"); !errors.Is(err, ErrUnredacted) {
		t.Error(err)
	}
	must(t, st.SetCorrection(ctx, id, reply, "first"))
	must(t, st.SetCorrection(ctx, id, reply, "second"))
	_, msgs, err := st.GetSession(ctx, id)
	must(t, err)
	if len(msgs) != 4 || msgs[1].Correction != "second" || msgs[0].Correction != "" {
		t.Fatalf("%+v", msgs)
	}
	for range MaxCorrections - 1 {
		must(t, st.SetCorrection(ctx, id, add("assistant", "answer", "stopped"), "more"))
	}
	if err := st.SetCorrection(ctx, id, add("assistant", "answer", ""), "one too many"); !errors.Is(err, ErrTooManyCorrections) {
		t.Error(err)
	}
	must(t, st.SetCorrection(ctx, id, reply, "changing one is fine"))
	must(t, st.SetCorrection(ctx, id, reply, ""))
	must(t, st.SetCorrection(ctx, id, reply, "")) // removing twice is fine
	must(t, st.DeleteSession(ctx, id))
	var n int
	must(t, st.Pool.QueryRow(ctx, `SELECT count(*) FROM corrections`).Scan(&n))
	if n != 0 {
		t.Fatalf("%d corrections left", n)
	}
}
