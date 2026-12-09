package ui

import (
	"net/http"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/history"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/research/storetest"
)

// placeTasks are a milestone's pilot, the loose issues queue and its pilot
// of team-a/shop.
func placeTasks() []*aiv1.AgentTask {
	meta := func(name string) metav1.ObjectMeta { return metav1.ObjectMeta{Namespace: "team-a", Name: name} }
	return []*aiv1.AgentTask{
		{ObjectMeta: meta("shop-pilot-m3"), Spec: aiv1.AgentTaskSpec{ProjectRef: "shop", Type: aiv1.TaskTypeCoordinate,
			Milestone: &aiv1.MilestoneRef{ID: 30, IID: 3, Title: "Checkout"}}},
		{ObjectMeta: meta("shop-loose"), Spec: aiv1.AgentTaskSpec{ProjectRef: "shop", Type: aiv1.TaskTypeQueue}},
		{ObjectMeta: meta("shop-loose-pilot"), Spec: aiv1.AgentTaskSpec{ProjectRef: "shop", Type: aiv1.TaskTypeCoordinate,
			QueueTask: "shop-loose"}},
	}
}

func TestPlaceEvents(t *testing.T) {
	env := newTestEnv(t, &Config{Auth: AuthConfig{Mode: AuthNone}})
	for _, task := range placeTasks() {
		if err := env.reader.Create(t.Context(), task); err != nil {
			t.Fatal(err)
		}
	}
	places, err := env.server.taskPlaces(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := places["team-b/billing-7-invoice"]; !ok {
		t.Fatalf("every namespace: %v", places)
	}
	ev := func(task, kind string, milestone int64) StreamEvent {
		return StreamEvent{Namespace: "team-a", Project: "shop", Task: task, Kind: kind, MilestoneIID: milestone}
	}
	events := []StreamEvent{
		ev("shop-pilot-m3", "chat.user", 0),
		ev("shop-loose-pilot", "chat.agent", 0),
		ev("shop-loose", history.KindHoldSet, 0),
		ev("shop-42-add-paypal", "run.finished", 0),
		ev("shop-42-add-paypal", "run.started", 7),
		ev("gone", "chat.user", 0),
		ev("", "note", 0),
		{Namespace: "team-a", Project: "other", Task: "shop-loose", Kind: "chat.user"},
	}
	placeEvents(events, places)
	want := []struct {
		milestone int64
		queue     bool
	}{{3, false}, {0, true}, {0, true}, {0, false}, {7, false}, {0, false}, {0, false}, {0, false}}
	for i, w := range want {
		if e := events[i]; e.MilestoneIID != w.milestone || e.Queue != w.queue {
			t.Errorf("event %d (%s %s) = milestone %d queue %v, want %d %v", i, e.Task, e.Kind, e.MilestoneIID, e.Queue, w.milestone, w.queue)
		}
	}

	ns, err := env.server.taskPlaces(t.Context(), "team-b")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := ns["team-a/shop-loose"]; ok || len(ns) != 1 {
		t.Fatalf("one namespace: %v", ns)
	}
}

func TestStreamPlaces(t *testing.T) {
	owner, reader, chat := chatStores(t)
	at := time.Now().Add(-time.Hour).Truncate(time.Second)
	expires := at.Add(24 * time.Hour)
	if _, err := owner.InsertEvents(t.Context(), []store.Event{
		{Key: "hold", At: at, Namespace: "team-a", Project: "shop", IssueIID: 421, Task: "shop-loose",
			Kind: history.KindHoldSet, Summary: "Held #421", ExpiresAt: expires},
		{Key: "run", At: at.Add(time.Second), Namespace: "team-a", Project: "shop", MilestoneIID: 3, IssueIID: 42,
			Task: "shop-42-add-paypal", Kind: "run.finished", Summary: "run", ExpiresAt: expires},
	}); err != nil {
		t.Fatal(err)
	}
	for i, task := range []string{"shop-pilot-m3", "shop-loose-pilot", "gone"} {
		if _, _, err := owner.InsertUserMessage(t.Context(), store.ChatMessage{
			Namespace: "team-a", Project: "shop", Task: task, Author: "ada@example.com",
			Body: "hello", ClientKey: task, ExpiresAt: expires,
		}); err != nil {
			t.Fatal(err)
		}
		storetest.Exec(t, `UPDATE chat_messages SET at = $1 WHERE client_key = $2`, at.Add(time.Duration(i+2)*time.Minute), task)
	}
	env := chatEnv(t, []Rule{{Roles: []string{"devs"}, Projects: []string{"team-a/shop"}, Conversation: true}}, reader, chat)
	for _, task := range placeTasks() {
		if err := env.reader.Create(t.Context(), task); err != nil {
			t.Fatal(err)
		}
	}
	env.idp.user = map[string]any{"sub": "u1", "email": "ada@example.com"}
	env.idp.info = map[string]any{"urn:zitadel:iam:org:project:roles": map[string]any{"devs": map[string]any{"1": "acme"}}}
	env.login(t, "/")

	for _, scope := range []string{"project=team-a/shop&", ""} {
		var page StreamPage
		if code := env.get(t, "/api/v1/stream?"+scope+"kinds=chat.user,hold.set,run.finished", &page); code != http.StatusOK {
			t.Fatalf("%q: status %d", scope, code)
		}
		got := map[string]StreamEvent{}
		for _, e := range page.Events {
			got[e.Task] = e
		}
		check := func(task string, milestone int64, queue bool) {
			t.Helper()
			e, ok := got[task]
			if !ok || e.MilestoneIID != milestone || e.Queue != queue {
				t.Errorf("%q: %s = %+v (found %v), want milestone %d queue %v", scope, task, e, ok, milestone, queue)
			}
		}
		check("shop-pilot-m3", 3, false)
		check("shop-loose-pilot", 0, true)
		check("shop-loose", 0, true)
		check("shop-42-add-paypal", 3, false)
		check("gone", 0, false)
	}
}
