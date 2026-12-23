package store_test

import (
	"context"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/research/storetest"
)

func TestChatGrants(t *testing.T) {
	owner := storetest.New(t)
	ctx := t.Context()
	suffix := randomHex(t)
	readerRole, writerRole, chatRole := "r_"+suffix, "agents.w_"+suffix, "cw_"+suffix
	reader, writer, chat := storetest.Role(t, readerRole), storetest.Role(t, writerRole), storetest.Role(t, chatRole)
	if err := owner.Migrate(ctx, store.Grants{Reader: readerRole, Writers: []string{writerRole}, ChatWriter: chatRole}); err != nil {
		t.Fatal(err)
	}

	exp := time.Now().Add(time.Hour)
	id, created, err := chat.InsertUserMessage(ctx, store.ChatMessage{
		Namespace: "agents", Project: "orbit", Task: "issue-1", Author: "sub-1",
		Body: "hello", ClientKey: "k1", ExpiresAt: exp,
	})
	if err != nil || !created || id == 0 {
		t.Fatalf("chat writer InsertUserMessage = %d, %v, %v", id, created, err)
	}
	if _, created, err := chat.InsertUserMessage(ctx, store.ChatMessage{
		Namespace: "agents", Project: "orbit", Plan: "p1", Author: "sub-1", ClientKey: "k2", ExpiresAt: exp,
		Decisions: []store.DecisionAnswer{{ID: "D1", Version: 1, Keep: true}},
	}); err != nil || !created {
		t.Fatalf("chat writer InsertUserMessage with answers = %v, %v", created, err)
	}
	var seen int64
	if err := chat.Pool().QueryRow(ctx, "SELECT id FROM chat_messages WHERE id = $1", id).Scan(&seen); err != nil || seen != id {
		t.Fatalf("chat writer select: %d, %v", seen, err)
	}

	mustDeny(t, chat.Pool(), "chat agent role", `INSERT INTO chat_messages
		(namespace, project, task, role, body, expires_at) VALUES ('agents', 'orbit', 't', 'agent', 'no', $1)`, exp)
	mustDeny(t, chat.Pool(), "chat delivered state", `INSERT INTO chat_messages
		(namespace, project, task, role, body, state, expires_at) VALUES ('agents', 'orbit', 't', 'user', 'no', 'delivered', $1)`, exp)
	mustDeny(t, chat.Pool(), "chat with reply_to", `INSERT INTO chat_messages
		(namespace, project, task, role, body, reply_to, expires_at) VALUES ('agents', 'orbit', 't', 'user', 'no', $1, $2)`, id, exp)
	mustDeny(t, chat.Pool(), "chat oversized body", `INSERT INTO chat_messages
		(namespace, project, task, role, body, expires_at) VALUES ('agents', 'orbit', 't', 'user', repeat('x', 16385), $1)`, exp)
	mustFail(t, chat.Pool(), "chat update", "UPDATE chat_messages SET body = 'x'")
	mustFail(t, chat.Pool(), "chat delete", "DELETE FROM chat_messages")

	mustFail(t, writer.Pool(), "research writer select chat", "SELECT * FROM chat_messages")
	mustFail(t, writer.Pool(), "research writer insert chat", `INSERT INTO chat_messages
		(namespace, project, task, role, body, expires_at) VALUES ('agents', 'orbit', 't', 'user', 'no', $1)`, exp)

	exec(t, reader.Pool(), "SELECT * FROM chat_messages")
	mustFail(t, reader.Pool(), "reader insert chat", `INSERT INTO chat_messages
		(namespace, project, task, role, body, expires_at) VALUES ('agents', 'orbit', 't', 'user', 'no', $1)`, exp)
}

// mustDeny fails the test unless sql is rejected (privilege or RLS).
func mustDeny(t *testing.T, pool *pgxpool.Pool, what, sql string, args ...any) {
	t.Helper()
	_, err := pool.Exec(t.Context(), sql, args...)
	if err == nil {
		t.Errorf("%s: %s succeeded, want denial", what, sql)
		return
	}
	msg := err.Error()
	if !strings.Contains(msg, "permission denied") && !strings.Contains(msg, "row-level security") {
		t.Errorf("%s: %s: %v, want permission denied or RLS", what, sql, err)
	}
}

func TestInsertUserMessage(t *testing.T) {
	s := storetest.New(t)
	ctx := t.Context()
	exp := time.Now().Add(time.Hour)
	base := store.ChatMessage{Namespace: "agents", Project: "orbit", Task: "issue-1", Author: "sub", Body: "hi", ExpiresAt: exp}

	id1, created, err := s.InsertUserMessage(ctx, withKey(base, "a"))
	if err != nil || !created {
		t.Fatalf("first = %d, %v, %v", id1, created, err)
	}
	id2, created, err := s.InsertUserMessage(ctx, withKey(base, "a"))
	if err != nil || created || id2 != id1 {
		t.Fatalf("idempotent = %d, %v, %v; want %d, false", id2, created, err, id1)
	}
	id3, created, err := s.InsertUserMessage(ctx, withKey(base, "b"))
	if err != nil || !created || id3 == id1 {
		t.Fatalf("other key = %d, %v, %v", id3, created, err)
	}
	nil1, created, err := s.InsertUserMessage(ctx, base)
	if err != nil || !created {
		t.Fatalf("nil key 1 = %d, %v, %v", nil1, created, err)
	}
	nil2, created, err := s.InsertUserMessage(ctx, base)
	if err != nil || !created || nil2 == nil1 {
		t.Fatalf("nil key 2 = %d, %v, %v; want new row", nil2, created, err)
	}
}

func TestQueuedAndState(t *testing.T) {
	s := storetest.New(t)
	ctx := t.Context()
	exp := time.Now().Add(time.Hour)
	var ids []int64
	for _, key := range []string{"q1", "q2", "q3"} {
		id, _, err := s.InsertUserMessage(ctx, store.ChatMessage{
			Namespace: "agents", Project: "orbit", Task: "t", Author: "a",
			Body: key, ClientKey: key, ExpiresAt: exp,
		})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	got, err := s.QueuedMessages(ctx, 2)
	if err != nil || len(got) != 2 || got[0].ID != ids[0] || got[1].ID != ids[1] {
		t.Fatalf("QueuedMessages = %+v, %v; want first two %v", got, err, ids[:2])
	}
	if err := s.SetMessageState(ctx, []int64{ids[0]}, "delivered", ""); err != nil {
		t.Fatal(err)
	}
	got, err = s.QueuedMessages(ctx, 10)
	if err != nil || len(got) != 2 || got[0].ID != ids[1] || got[1].ID != ids[2] {
		t.Fatalf("after deliver = %+v, %v", got, err)
	}
	if err := s.SetMessageState(ctx, ids[1:], "failed", "no chat"); err != nil {
		t.Fatal(err)
	}
	got, err = s.QueuedMessages(ctx, 10)
	if err != nil || len(got) != 0 {
		t.Fatalf("all done = %+v, %v", got, err)
	}

	// A reply that lands before the operator marks its message delivered
	// (a re-dispatch after a crash) keeps the message answered.
	if _, err := s.InsertReply(ctx, store.ChatMessage{
		Namespace: "agents", Project: "orbit", Task: "t", Role: "agent",
		Body: "done", ReplyTo: ids[0], ExpiresAt: exp,
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetMessageState(ctx, []int64{ids[0]}, "delivered", ""); err != nil {
		t.Fatal(err)
	}
	var state string
	if err := s.Pool().QueryRow(ctx, "SELECT state FROM chat_messages WHERE id = $1", ids[0]).Scan(&state); err != nil || state != "answered" {
		t.Fatalf("state after late delivered = %q, %v; want answered", state, err)
	}
}

func TestInsertReply(t *testing.T) {
	s := storetest.New(t)
	ctx := t.Context()
	exp := time.Now().Add(time.Hour)
	id, _, err := s.InsertUserMessage(ctx, store.ChatMessage{
		Namespace: "agents", Project: "orbit", Task: "t", Author: "a",
		Body: "q", ClientKey: "r1", ExpiresAt: exp,
	})
	if err != nil {
		t.Fatal(err)
	}
	reply := store.ChatMessage{
		Namespace: "agents", Project: "orbit", Task: "t", Role: "agent",
		Body: "a", ReplyTo: id, ExpiresAt: exp,
	}
	created, err := s.InsertReply(ctx, reply)
	if err != nil || !created {
		t.Fatalf("InsertReply = %v, %v", created, err)
	}
	created, err = s.InsertReply(ctx, reply)
	if err != nil || created {
		t.Fatalf("second InsertReply = %v, %v; want false", created, err)
	}
	msgs, err := s.ChatMessages(ctx, "agents", "orbit", "t", 0, 0, 10)
	if err != nil || len(msgs) != 2 {
		t.Fatalf("ChatMessages = %+v, %v", msgs, err)
	}
	var user, agent store.ChatMessage
	for _, m := range msgs {
		switch m.Role {
		case "user":
			user = m
		case "agent":
			agent = m
		}
	}
	if user.State != "answered" {
		t.Errorf("user state = %q, want answered", user.State)
	}
	// NULL reply_to and client_key read as zero values.
	if user.ReplyTo != 0 || user.ClientKey != "r1" || agent.ReplyTo != id || agent.ClientKey != "" {
		t.Errorf("user = %+v, agent = %+v; want reply_to only on the agent's, client_key only on the user's", user, agent)
	}
}

func TestChatMessagesPaging(t *testing.T) {
	s := storetest.New(t)
	ctx := t.Context()
	exp := time.Now().Add(time.Hour)
	var ids []int64
	for i := range 5 {
		id, _, err := s.InsertUserMessage(ctx, store.ChatMessage{
			Namespace: "agents", Project: "orbit", Task: "page", Author: "a",
			Body: "m", ClientKey: "p" + string(rune('a'+i)), ExpiresAt: exp,
		})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	newest, err := s.ChatMessages(ctx, "agents", "orbit", "page", 0, 0, 2)
	if err != nil || len(newest) != 2 || newest[0].ID != ids[4] || newest[1].ID != ids[3] {
		t.Fatalf("newest = ids %v, %v; want %d,%d", msgIDs(newest), err, ids[4], ids[3])
	}
	older, err := s.ChatMessages(ctx, "agents", "orbit", "page", newest[1].ID, 0, 2)
	if err != nil || len(older) != 2 || older[0].ID != ids[2] || older[1].ID != ids[1] {
		t.Fatalf("before = ids %v, %v; want %d,%d", msgIDs(older), err, ids[2], ids[1])
	}
	newer, err := s.ChatMessages(ctx, "agents", "orbit", "page", 0, ids[1], 2)
	if err != nil || len(newer) != 2 || newer[0].ID != ids[3] || newer[1].ID != ids[2] {
		t.Fatalf("after page = ids %v, %v; want %d,%d (oldest of newer)", msgIDs(newer), err, ids[3], ids[2])
	}
	allNewer, err := s.ChatMessages(ctx, "agents", "orbit", "page", 0, ids[1], 10)
	if err != nil || len(allNewer) != 3 || allNewer[0].ID != ids[4] || allNewer[2].ID != ids[2] {
		t.Fatalf("after all = ids %v, %v", msgIDs(allNewer), err)
	}
}

func TestChatContext(t *testing.T) {
	s := storetest.New(t)
	ctx := t.Context()
	exp := time.Now().Add(time.Hour)
	user := func(key, kind, body string) int64 {
		t.Helper()
		id, _, err := s.InsertUserMessage(ctx, store.ChatMessage{
			Namespace: "agents", Project: "orbit", Task: "ctx", Author: "a", Kind: kind,
			Body: body, ClientKey: key, ExpiresAt: exp,
		})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	reply := func(to int64, role, body string) {
		t.Helper()
		if _, err := s.InsertReply(ctx, store.ChatMessage{
			Namespace: "agents", Project: "orbit", Task: "ctx", Role: role, Body: body, ReplyTo: to, ExpiresAt: exp,
		}); err != nil {
			t.Fatal(err)
		}
	}
	reply(user("c1", "", "first"), "agent", "first answer")
	reply(user("c2", "command", `{"cmd":"retry"}`), "system", "retrying")
	reply(user("c3", "", "second"), "agent", "second answer")
	user("c4", "", "still queued")
	user("c5", "interrupt", "stop")
	if _, _, err := s.InsertUserMessage(ctx, store.ChatMessage{
		Namespace: "agents", Project: "orbit", Task: "other", Author: "a", Body: "elsewhere", ClientKey: "c6", ExpiresAt: exp,
	}); err != nil {
		t.Fatal(err)
	}

	msgs, err := s.ChatContext(ctx, "agents", "orbit", "ctx", 3)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, m := range msgs {
		got = append(got, m.Role+":"+m.Body)
	}
	if want := []string{"agent:first answer", "user:second", "agent:second answer"}; strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("ChatContext = %q, want %q", got, want)
	}
}

func TestListenChat(t *testing.T) {
	s := storetest.New(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	got := make(chan int64, 1)
	var wg sync.WaitGroup
	wg.Go(func() {
		_ = s.ListenChat(ctx, func(id int64) {
			select {
			case got <- id:
			case <-ctx.Done():
			}
		})
	})
	// Give LISTEN time to register before the insert.
	time.Sleep(100 * time.Millisecond)
	id, _, err := s.InsertUserMessage(t.Context(), store.ChatMessage{
		Namespace: "agents", Project: "orbit", Task: "t", Author: "a",
		Body: "ping", ClientKey: "listen", ExpiresAt: time.Now().Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	// The channel is the database's: tests of other packages notify on it too.
	timeout := time.After(5 * time.Second)
	for n := int64(0); n != id; {
		select {
		case n = <-got:
		case <-timeout:
			t.Fatalf("no notification of %d", id)
		}
	}
	cancel()
	wg.Wait()
}

func TestDeleteExpiredChat(t *testing.T) {
	s := storetest.New(t)
	ctx := t.Context()
	now := time.Now()
	keep, _, err := s.InsertUserMessage(ctx, store.ChatMessage{
		Namespace: "agents", Project: "orbit", Task: "t", Author: "a",
		Body: "keep", ClientKey: "keep", ExpiresAt: now.Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	var gone []int64
	for i := range 3 {
		id, _, err := s.InsertUserMessage(ctx, store.ChatMessage{
			Namespace: "agents", Project: "orbit", Task: "t", Author: "a",
			Body: "gone", ClientKey: "gone" + string(rune('0'+i)), ExpiresAt: now.Add(-time.Minute),
		})
		if err != nil {
			t.Fatal(err)
		}
		gone = append(gone, id)
	}
	// A reply that expires later than its message outlives it.
	if _, err := s.InsertReply(ctx, store.ChatMessage{
		Namespace: "agents", Project: "orbit", Task: "t", Role: "agent",
		Body: "reply", ReplyTo: gone[0], ExpiresAt: now.Add(time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	n, err := s.DeleteExpiredChat(ctx, now)
	if err != nil || n != 3 {
		t.Fatalf("DeleteExpiredChat = %d, %v; want 3", n, err)
	}
	msgs, err := s.ChatMessages(ctx, "agents", "orbit", "t", 0, 0, 10)
	if err != nil || len(msgs) != 2 || msgs[1].ID != keep || msgs[0].Body != "reply" || msgs[0].ReplyTo != 0 {
		t.Fatalf("left = %+v, %v; want the reply (reply_to cleared) and id %d", msgs, err, keep)
	}
}

func TestPlanMessages(t *testing.T) {
	s := storetest.New(t)
	ctx := t.Context()
	exp := time.Now().Add(time.Hour)
	plan := store.ChatMessage{Namespace: "agents", Project: "orbit", Plan: "p1", Author: "a", Body: "plan this", ClientKey: "pk", ExpiresAt: exp}
	id, created, err := s.InsertUserMessage(ctx, plan)
	if err != nil || !created {
		t.Fatalf("InsertUserMessage plan = %d, %v, %v", id, created, err)
	}
	again, created, err := s.InsertUserMessage(ctx, plan)
	if err != nil || created || again != id {
		t.Fatalf("idempotent plan insert = %d, %v, %v; want %d, false", again, created, err, id)
	}
	// A task row with task '' in the same project must not mix with the plan.
	taskID, _, err := s.InsertUserMessage(ctx, store.ChatMessage{
		Namespace: "agents", Project: "orbit", Author: "a", Body: "task chat", ClientKey: "tk", ExpiresAt: exp,
	})
	if err != nil {
		t.Fatal(err)
	}

	queued, err := s.QueuedMessages(ctx, 10)
	if err != nil || len(queued) != 2 || queued[0].ID != id || queued[0].Plan != "p1" || queued[1].Plan != "" {
		t.Fatalf("QueuedMessages = %+v, %v; want the plan row (Plan p1) and the task row", queued, err)
	}
	if err := s.SetMessageState(ctx, []int64{id}, "delivered", ""); err != nil {
		t.Fatal(err)
	}
	delivered, err := s.DeliveredMessages(ctx, time.Now().Add(time.Minute), 10)
	if err != nil || len(delivered) != 1 || delivered[0].ID != id || delivered[0].Plan != "p1" {
		t.Fatalf("DeliveredMessages = %+v, %v; want the plan row", delivered, err)
	}
	if created, err := s.InsertReply(ctx, store.ChatMessage{
		Namespace: "agents", Project: "orbit", Plan: "p1", Role: "agent", Body: "questions first", ReplyTo: id, ExpiresAt: exp,
	}); err != nil || !created {
		t.Fatalf("InsertReply plan = %v, %v", created, err)
	}

	msgs, err := s.PlanMessages(ctx, "agents", "orbit", "p1", 0, 0, 10)
	if err != nil || len(msgs) != 2 {
		t.Fatalf("PlanMessages = %+v, %v; want user and reply", msgs, err)
	}
	if r, u := msgs[0], msgs[1]; r.Role != "agent" || r.Plan != "p1" || r.Task != "" || r.ReplyTo != id || u.ID != id || u.State != "answered" {
		t.Errorf("PlanMessages = %+v; want the reply (plan p1, task '') then the answered user row", msgs)
	}
	if other, err := s.PlanMessages(ctx, "agents", "orbit", "p2", 0, 0, 10); err != nil || len(other) != 0 {
		t.Errorf("PlanMessages p2 = %+v, %v; want none", other, err)
	}

	stream, err := s.ChatStream(ctx, []store.ProjectKey{{Namespace: "agents", Name: "orbit"}}, nil, nil, nil, nil, 50)
	if err != nil || len(stream) != 1 || stream[0].ID != taskID {
		t.Errorf("ChatStream = %+v, %v; want only the task row %d", stream, err, taskID)
	}
	task, err := s.ChatMessages(ctx, "agents", "orbit", "", 0, 0, 10)
	if err != nil || len(task) != 1 || task[0].ID != taskID {
		t.Errorf("ChatMessages task '' = %+v, %v; want only the task row %d", task, err, taskID)
	}
	if c, err := s.ChatContext(ctx, "agents", "orbit", "", 10); err != nil || len(c) != 0 {
		t.Errorf("ChatContext task '' = %+v, %v; want no plan messages", c, err)
	}
}

func TestPlanMessageDecisions(t *testing.T) {
	s := storetest.New(t)
	ctx := t.Context()
	exp := time.Now().Add(time.Hour)
	two := int32(2)
	answers := []store.DecisionAnswer{
		{ID: "D1", Version: 1, Keep: true},
		{ID: "D2", Version: 3, Option: &two},
		{ID: "D3", Version: 1, Other: "Use Postgres"},
	}
	withAnswers, _, err := s.InsertUserMessage(ctx, store.ChatMessage{Namespace: "agents", Project: "orbit", Plan: "p1",
		Author: "a", ClientKey: "k1", ExpiresAt: exp, Decisions: answers})
	if err != nil {
		t.Fatal(err)
	}
	plain, _, err := s.InsertUserMessage(ctx, store.ChatMessage{Namespace: "agents", Project: "orbit", Plan: "p1",
		Author: "a", Body: "hi", ClientKey: "k2", ExpiresAt: exp})
	if err != nil {
		t.Fatal(err)
	}
	var null bool
	if err := s.Pool().QueryRow(ctx, "SELECT decisions IS NULL FROM chat_messages WHERE id = $1", plain).Scan(&null); err != nil || !null {
		t.Fatalf("decisions IS NULL of a message without answers = %v, %v; want NULL", null, err)
	}
	msgs, err := s.PlanMessages(ctx, "agents", "orbit", "p1", 0, 0, 10)
	if err != nil || len(msgs) != 2 || msgs[0].ID != plain || msgs[1].ID != withAnswers {
		t.Fatalf("PlanMessages = %+v, %v", msgs, err)
	}
	if msgs[0].Decisions != nil {
		t.Errorf("Decisions without answers = %+v, want nil", msgs[0].Decisions)
	}
	got := msgs[1].Decisions
	if len(got) != 3 || !got[0].Keep || got[0].Option != nil || got[1].Option == nil || *got[1].Option != 2 ||
		got[1].Version != 3 || got[2].Other != "Use Postgres" || got[1].Keep || msgs[1].Body != "" {
		t.Errorf("Decisions = %+v, body %q; want the answers round-tripped", got, msgs[1].Body)
	}
	queued, err := s.QueuedMessages(ctx, 10)
	if err != nil || len(queued) != 2 || len(queued[0].Decisions) != 3 || queued[1].Decisions != nil {
		t.Errorf("QueuedMessages = %+v, %v; want the answers on the first row only", queued, err)
	}
}

func withKey(m store.ChatMessage, key string) store.ChatMessage {
	m.ClientKey = key
	return m
}

func msgIDs(msgs []store.ChatMessage) []int64 {
	ids := make([]int64, len(msgs))
	for i, m := range msgs {
		ids[i] = m.ID
	}
	return ids
}

func TestInsertReplyWeb(t *testing.T) {
	s := storetest.New(t)
	ctx := t.Context()
	exp := time.Now().Add(time.Hour)
	var ids [2]int64
	for i, key := range []string{"w1", "w2"} {
		id, _, err := s.InsertUserMessage(ctx, store.ChatMessage{Namespace: "agents", Project: "orbit", Plan: "p1", Author: "a", Body: "q", ClientKey: key, ExpiresAt: exp})
		if err != nil {
			t.Fatal(err)
		}
		ids[i] = id
	}
	web := &store.TurnWeb{Searches: []string{"go jsonb"}, Sources: []store.WebSource{
		{URL: "https://a.example/x", Title: "A", Host: "a.example", Helpful: 3, UsedFor: "settled D1", Opened: true, By: "web"},
		{URL: "https://b.example", Title: "b.example", Host: "b.example"},
	}}
	for i, w := range []*store.TurnWeb{web, nil} {
		if created, err := s.InsertReply(ctx, store.ChatMessage{Namespace: "agents", Project: "orbit", Plan: "p1", Role: "agent",
			Body: "a", ReplyTo: ids[i], ExpiresAt: exp, Web: w}); err != nil || !created {
			t.Fatalf("InsertReply %d = %v, %v", i, created, err)
		}
	}
	msgs, err := s.PlanMessages(ctx, "agents", "orbit", "p1", 0, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	got := map[int64]*store.TurnWeb{}
	for _, m := range msgs {
		if m.Role == "agent" {
			got[m.ReplyTo] = m.Web
		}
	}
	if !reflect.DeepEqual(got[ids[0]], web) || got[ids[1]] != nil {
		t.Errorf("web = %+v, %+v; want %+v and nil", got[ids[0]], got[ids[1]], web)
	}
}
