package controller

import (
	"slices"
	"strings"
	"testing"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/marker"
)

// newActionEnv is newHandoverEnv with !45 assessed as verdict, bob the
// owner (notify.users) and note deliveries; issue #40 takes the commands.
func newActionEnv(t *testing.T, off bool, verdict aiv1.DependencyVerdict) (*projectEnv, *gitlab.MergeRequest) {
	t.Helper()
	e, mr := newHandoverEnv(t, off)
	e.gl.Users = []gitlab.User{bob, mallory}
	withDeliveries(e)
	e.gl.AddIssue(40, "Some bug")
	e.assess45(verdict, "the API changed")
	e.reconcile()
	return e, mr
}

// renovateSay comments body on #40 as author and polls.
func (e *projectEnv) renovateSay(author gitlab.User, body string) {
	e.t.Helper()
	e.gl.AddNote(40, author, body)
	e.r.Deliveries.RecordRenovateNote(shopName, 40)
	e.reconcile()
}

// lastBotComment is the bot's newest comment on #40.
func (e *projectEnv) lastBotComment() string {
	e.t.Helper()
	got := botComments(e, 40)
	if len(got) == 0 {
		e.t.Fatal("no bot comment on #40")
	}
	return got[len(got)-1]
}

func TestRenovateNoteAction(t *testing.T) {
	type res struct {
		action string
		mr     int64
		ok     bool
	}
	for body, want := range map[string]res{
		"":           {ok: true},
		"go !45":     {"go", 45, true},
		"Close !7":   {"close", 7, true},
		"go 45":      {},
		"go !0":      {},
		"go !-3":     {},
		"go !x":      {},
		"dismiss !4": {},
		"merge !4":   {},
		"go":         {},
		"go !4 now":  {},
	} {
		a, mr, ok := renovateNoteAction(strings.Fields(body))
		if (res{a, mr, ok}) != want {
			t.Errorf("%q = %q %d %v, want %+v", body, a, mr, ok, want)
		}
	}
	if got := renovateWords("/agent: renovate go !45", "/agent"); !slices.Equal(got, []string{"go", "!45"}) {
		t.Errorf("renovateWords = %q", got)
	}
}

func TestRenovateGoAheadOnRisky(t *testing.T) {
	e, _ := newActionEnv(t, false, aiv1.VerdictRisky)
	if en := e.entry45(); en.Handover != aiv1.HandoverWaiting || en.Issue != 0 {
		t.Fatalf("risky waits first: %+v", en)
	}

	e.renovateSay(mallory, "/agent renovate go !45")
	if !strings.Contains(e.lastBotComment(), "can run `/agent renovate`: @bob.") {
		t.Fatalf("non-owner: %q", e.lastBotComment())
	}
	if en := e.entry45(); en.Issue != 0 || en.AcceptedBy != "" || len(e.handoverIssues()) != 0 {
		t.Fatalf("a non-owner changed the entry: %+v", en)
	}

	e.renovateSay(bob, "/agent renovate go !45")
	issues := e.handoverIssues()
	if len(issues) != 1 {
		t.Fatalf("one issue, got %d; comments %q", len(issues), botComments(e, 40))
	}
	iid := issues[0].IID
	en := e.entry45()
	if en.Issue != iid || en.Handover != aiv1.HandoverQueued || en.AcceptedBy != "@bob" || en.HandedOver == nil ||
		en.HandedOver.AcceptedBy != "@bob" || en.HandedOver.BaseSHA != headA {
		t.Fatalf("entry: %+v", en)
	}
	if it := e.looseItem(iid); it.TakenBy != "@bob (Renovate !45)" || finished(it) {
		t.Fatalf("queue item: %+v", it)
	}
	if got := e.lastBotComment(); !strings.Contains(got, "🤖 !45 is handed to the loose issues queue as #") || !strings.Contains(got, "accepted by @bob") {
		t.Fatalf("reply: %q", got)
	}

	e.renovateSay(bob, "/agent renovate go !45")
	if got := e.lastBotComment(); !strings.Contains(got, "is handed over as #") || !strings.Contains(got, "`/agent resume #") || len(e.handoverIssues()) != 1 {
		t.Fatalf("second go: %q", got)
	}

	// Close is refused while the fix is in the queue.
	e.renovateSay(bob, "/agent renovate close !45")
	if got := e.lastBotComment(); !strings.Contains(got, "drop it from the queue first") || e.gl.MRs[45].State != "opened" {
		t.Fatalf("close in the queue: %q", got)
	}
}

func TestRenovateCloseMR(t *testing.T) {
	e, mr := newActionEnv(t, false, aiv1.VerdictNotSensible)
	e.renovateSay(mallory, "/agent renovate close !45")
	if mr.State != "opened" || len(e.gl.MRNotes[45]) != 1 || e.entry45().Handover != aiv1.HandoverWaiting {
		t.Fatalf("a non-owner closed: %s %q", mr.State, e.mrNotes(45))
	}

	e.renovateSay(bob, "/agent renovate close !45")
	want := "Closed by @bob from GitLab: Renovate will ignore this version.\n\n" + marker.DependencyClosed(headA)
	if got := e.mrNotes(45); mr.State != "closed" || !slices.Contains(got, want) {
		t.Fatalf("closed %s, notes %q", mr.State, got)
	}
	if en := e.entry45(); en.Handover != aiv1.HandoverClosed || en.ClosedBy != "@bob" || en.WaitingReason != "" {
		t.Fatalf("entry: %+v", en)
	}
	if got := e.lastBotComment(); !strings.Contains(got, "🤖 !45 is closed") {
		t.Fatalf("reply: %q", got)
	}
}

func TestRenovateCloseRetryPostsOneNote(t *testing.T) {
	e, mr := newActionEnv(t, false, aiv1.VerdictRisky)
	// A note of a failed earlier try is adopted.
	if _, err := e.gl.CreateMergeRequestNote(e.ctx, "", 45, "earlier\n\n"+marker.DependencyClosed(headA)); err != nil {
		t.Fatal(err)
	}
	e.renovateSay(bob, "/agent renovate close !45")
	if mr.State != "closed" || countNotes(e.mrNotes(45), marker.DependencyClosed(headA)) != 1 {
		t.Fatalf("closed %s, notes %q", mr.State, e.mrNotes(45))
	}
}

func countNotes(notes []string, sub string) int {
	n := 0
	for _, b := range notes {
		if strings.Contains(b, sub) {
			n++
		}
	}
	return n
}

func TestRenovateGoAheadNeedsTheQueue(t *testing.T) {
	e, _ := newActionEnv(t, true, aiv1.VerdictRisky)
	e.renovateSay(bob, "/agent renovate go !45")
	if got := e.lastBotComment(); !strings.Contains(got, "🤖 Fixing and merging needs the loose issues queue.") {
		t.Fatalf("reply: %q", got)
	}
	if en := e.entry45(); en.Issue != 0 || en.AcceptedBy != "" || len(e.handoverIssues()) != 0 {
		t.Fatalf("entry: %+v", en)
	}
}

func TestRenovateUsageAndUnknownMR(t *testing.T) {
	e, _ := newActionEnv(t, false, aiv1.VerdictRisky)
	e.renovateSay(bob, "/agent renovate merge !45")
	if got := e.lastBotComment(); !strings.Contains(got, "`/agent renovate go !N` hands !N") {
		t.Fatalf("usage: %q", got)
	}
	e.renovateSay(bob, "/agent renovate go !99")
	if got := e.lastBotComment(); !strings.Contains(got, "!99 is not an open Renovate merge request") {
		t.Fatalf("unknown MR: %q", got)
	}
	e.renovateSay(bob, "/agent renovate")
	if got := e.lastBotComment(); !strings.Contains(got, "🤖 Renovate check: 1 open") {
		t.Fatalf("check: %q", got)
	}
}

func TestRenovateDeskActions(t *testing.T) {
	e, mr := newActionEnv(t, false, aiv1.VerdictRisky)
	task := e.tasks()[depsTaskName]
	task.Spec.Source.ChatMessages = []aiv1.ChatMessage{
		{ID: 5, Kind: "command", Text: `{"cmd":"renovate","action":"dismiss","mr":45}`, Author: "alice@example.com"},
		{ID: 6, Kind: "command", Text: `{"cmd":"renovate","action":"close","mr":45}`, Author: "eve@x"},
		{ID: 7, Kind: "command", Text: `{"cmd":"renovate","action":"nope","mr":45}`, Author: "alice@example.com"},
		{ID: 8, Kind: "command", Text: `{"cmd":"renovate","action":"close","mr":45}`, Author: "alice@example.com", AuthorName: "Alice"},
	}
	if err := e.c.Update(e.ctx, &task); err != nil {
		t.Fatal(err)
	}
	e.reconcile()
	task = e.tasks()[depsTaskName]
	var got []string
	for _, a := range task.Spec.Source.ChatAnswers {
		got = append(got, a.Text)
	}
	want := []string{"!45 is dismissed from the Inbox.", notOwnerDependenciesDesk,
		"renovate takes nothing, or an action (go, close, dismiss) and mr > 0", "!45 is closed: Renovate will ignore this version."}
	if !slices.Equal(got, want) || task.Spec.Source.LastChatCommandID != 8 {
		t.Fatalf("answers = %q, mark %d", got, task.Spec.Source.LastChatCommandID)
	}
	en := e.entry45()
	if en.DismissedAt == nil || en.Handover != aiv1.HandoverClosed || en.ClosedBy != "Alice" || mr.State != "closed" {
		t.Fatalf("entry: %+v, MR %s", en, mr.State)
	}
	if !slices.ContainsFunc(e.mrNotes(45), func(b string) bool { return strings.HasPrefix(b, "Closed by Alice from the Desk:") }) {
		t.Fatalf("notes: %q", e.mrNotes(45))
	}
}
