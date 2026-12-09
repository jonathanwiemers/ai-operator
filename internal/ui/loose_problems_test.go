package ui

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/naming"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

const shopLooseProblem = shopLoose + "/problems/"

// withLooseQueue turns the shop's loose issues queue on (or off) and adds
// withQueue's Queue task owned by ada@example.com and its pilot.
func withLooseQueue(t *testing.T, env *testEnv, enabled bool) {
	t.Helper()
	ctx := context.Background()
	var ap aiv1.AgentProject
	if err := env.reader.Get(ctx, client.ObjectKey{Namespace: "team-a", Name: "shop"}, &ap); err != nil {
		t.Fatal(err)
	}
	ap.Spec.LooseIssues = aiv1.LooseIssuesSpec{Enabled: enabled}
	if err := env.reader.Update(ctx, &ap); err != nil {
		t.Fatal(err)
	}
	withQueue(t, env, "ada@example.com")
	pilot := &aiv1.AgentTask{ObjectMeta: metav1.ObjectMeta{Namespace: "team-a", Name: "shop-queue-pilot"},
		Spec: aiv1.AgentTaskSpec{ProjectRef: "shop", Type: aiv1.TaskTypeCoordinate, QueueTask: naming.QueueTask("shop")}}
	if err := env.reader.Create(ctx, pilot); err != nil {
		t.Fatal(err)
	}
}

func TestLooseProblemThreadNotFound(t *testing.T) {
	env, _ := looseEnv(t, true)
	if code := env.get(t, shopLooseProblem+"51", nil); code != http.StatusNotFound {
		t.Errorf("no Queue task: status %d", code)
	}
	withQueue(t, env, "ada@example.com")
	for _, ref := range []string{"50", "49", "0", "x"} {
		if code := env.get(t, shopLooseProblem+ref, nil); code != http.StatusNotFound {
			t.Errorf("%s without a card: status %d", ref, code)
		}
	}

	off, _ := looseEnv(t, false)
	withQueue(t, off, "ada@example.com")
	if code := off.get(t, shopLooseProblem+"51", nil); code != http.StatusNotFound {
		t.Errorf("queue off: status %d", code)
	}
}

func TestLooseProblemThreadWithoutHistory(t *testing.T) {
	env, _ := looseEnv(t, true)
	withQueue(t, env, "ada@example.com")
	var th ProblemThread
	if code := env.get(t, shopLooseProblem+"51", &th); code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	p := th.Problem
	if th.History || len(th.Events) != 0 || th.Older != "" || p.ID != 0 || p.IssueIID != 51 || p.Title != "Runner timeout" ||
		p.State != store.ProblemOpen || p.Cause != "held (stuck): CI stays red" || p.OpenedAt.IsZero() {
		t.Errorf("thread without history: %+v", th)
	}
	if th.Facts == nil || th.Facts.IID != 51 || th.Facts.Issue.Title != "Runner timeout" || !th.Permissions.Chat ||
		th.Prompts == nil || th.Exits == nil || th.Prompt != nil || th.Pilot != "" {
		t.Errorf("thread parts: facts %+v, permissions %+v, prompt %+v, pilot %q", th.Facts, th.Permissions, th.Prompt, th.Pilot)
	}
}

func TestLooseProblemThread(t *testing.T) {
	owner, reader, chat := chatStores(t)
	rules := []Rule{
		{Roles: []string{"chatters"}, Projects: []string{"team-a/shop"}, Chat: true, Conversation: true},
		{Roles: []string{"viewers"}, Projects: []string{"team-a/shop"}},
	}
	env := chatEnv(t, rules, reader, chat)
	withLooseQueue(t, env, true)
	loginAs(t, env, "chatters")
	ctx := context.Background()
	now := time.Now()

	ev := func(key string, at time.Time, milestone int64, kind string) store.Event {
		return store.Event{Key: key, At: at, Namespace: "team-a", Project: "shop", MilestoneIID: milestone, IssueIID: 51,
			Kind: kind, Summary: key, Data: map[string]any{}, ExpiresAt: now.Add(24 * time.Hour)}
	}
	if _, err := owner.InsertEvents(ctx, []store.Event{
		ev("before", now.Add(-10*time.Minute), 0, "run.finished"),
		ev("hold", now.Add(time.Second), 0, "hold.set"),
		ev("acted", now.Add(2*time.Second), 0, "pilot.acted"),
		ev("in-milestone", now.Add(3*time.Second), 3, "run.finished"),
	}); err != nil {
		t.Fatal(err)
	}
	user := func(i int, task, body string) int64 {
		id, _, err := chat.InsertUserMessage(ctx, store.ChatMessage{Namespace: "team-a", Project: "shop", Task: task, Author: "u1",
			Body: body, ClientKey: "k" + strconv.Itoa(i), ExpiresAt: now.Add(time.Hour)})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	asked := user(0, "shop-queue-pilot", "problem: #51 why is it red?")
	user(1, "shop-queue-pilot", "how is the queue?")
	user(2, "shop-queue-pilot", "problem: #510 not this one")
	user(3, "shop-51-runner-timeout", "use the sandbox")
	if _, err := owner.InsertReply(ctx, store.ChatMessage{Namespace: "team-a", Project: "shop", Task: "shop-queue-pilot",
		Role: "agent", Body: "lint fails on main", ReplyTo: asked, ExpiresAt: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}

	bodies := func(th ProblemThread) []string {
		var got []string
		for _, e := range th.Events {
			if body, _ := e.Data["body"].(string); body != "" {
				got = append(got, body)
			} else {
				got = append(got, e.Summary)
			}
		}
		return got
	}
	var th ProblemThread
	if code := env.get(t, shopLooseProblem+"51", &th); code != http.StatusOK || !th.History || th.Pilot != "shop-queue-pilot" {
		t.Fatalf("thread: %d %+v", code, th)
	}
	got := bodies(th)
	for _, want := range []string{"hold", "acted", "problem: #51 why is it red?", "lint fails on main", "use the sandbox"} {
		if !slices.Contains(got, want) {
			t.Errorf("thread misses %q: %q", want, got)
		}
	}
	for _, not := range []string{"before", "in-milestone", "how is the queue?", "problem: #510 not this one"} {
		if slices.Contains(got, not) {
			t.Errorf("thread has %q: %q", not, got)
		}
	}
	for i := 1; i < len(th.Events); i++ {
		if th.Events[i].At.After(th.Events[i-1].At) {
			t.Errorf("not newest first: %q", got)
		}
	}

	// Paging: before the newest event leaves it out.
	newest := th.Events[0]
	var older ProblemThread
	if code := env.get(t, shopLooseProblem+"51?before="+url.QueryEscape(formatStreamCursor(newest)), &older); code != http.StatusOK ||
		len(older.Events) != len(th.Events)-1 || older.Events[0].ID == newest.ID && older.Events[0].Kind == newest.Kind {
		t.Errorf("before %s: %d %q", formatStreamCursor(newest), code, bodies(older))
	}
	if code := env.get(t, shopLooseProblem+"51?before=x", nil); code != http.StatusBadRequest {
		t.Errorf("bad cursor: status %d", code)
	}

	// Without the conversation grant the bodies are redacted, and only
	// an owner may write.
	loginAs(t, env, "viewers")
	th = ProblemThread{}
	if code := env.get(t, shopLooseProblem+"51", &th); code != http.StatusOK || th.Permissions.Chat {
		t.Fatalf("viewer thread: %d %+v", code, th.Permissions)
	}
	redacted := 0
	for _, e := range th.Events {
		if e.Data["body"] != nil {
			t.Errorf("viewer reads a body: %+v", e)
		}
		if e.Redacted {
			redacted++
		}
	}
	if redacted != 3 {
		t.Errorf("redacted %d chat events, want 3: %+v", redacted, th.Events)
	}
}
