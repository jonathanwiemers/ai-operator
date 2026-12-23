package controller

import (
	"cmp"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/history"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/research/storetest"
)

// caseActions are the case actions the polls of an env recorded.
type caseActions struct {
	t   *testing.T
	got []store.CaseAction
}

func recordActions(e *projectEnv) *caseActions {
	c := &caseActions{t: e.t}
	e.r.recordCaseAction = func(a store.CaseAction) { c.got = append(c.got, a) }
	return c
}

// want fails unless exactly the actions want were recorded since the last
// call, for the project shop and by an owner unless they say so.
func (c *caseActions) want(what string, want ...store.CaseAction) {
	c.t.Helper()
	got := c.got
	c.got = nil
	if len(got) != len(want) {
		c.t.Fatalf("%s: actions %+v, want %+v", what, got, want)
	}
	for i, w := range want {
		g := got[i]
		if g.At.IsZero() {
			c.t.Fatalf("%s: no time: %+v", what, g)
		}
		w.Project, w.By, w.At = shopKey, cmp.Or(w.By, store.CaseByOwner), g.At
		if g != w {
			c.t.Fatalf("%s: action %d\n%+v, want\n%+v", what, i, g, w)
		}
	}
}

// onIssue is an action on issue iid of milestone 3.
func onIssue(iid int64, key, actor, action, hint string) store.CaseAction {
	return store.CaseAction{CaseScope: store.CaseScope{MilestoneIID: 3, IssueIID: iid}, Key: key, Actor: actor, Action: action, Hint: hint}
}

func TestOwnersCommentsOnAHeldIssueAreActions(t *testing.T) {
	e := ownedParallelEnv(t, 2)
	e.reconcile()
	e.redRun(1, "sha-1")
	e.reconcile()
	e.wantHeld("#1", 1, aiv1.PauseCIRed)
	acts := recordActions(e)

	// Two comments before one poll are two actions; mallory's counts as a
	// command (commandsFrom: members), but is no owner's.
	hint := e.gl.AddNote(1, alice, "/agent the helper test needs\na fixed clock")
	e.gl.AddNote(1, mallory, "/agent do it my way")
	retry := e.gl.AddNote(1, alice, "/agent")
	before := e.task(e.taskOf(1)).DeepCopy()
	e.reconcile()
	want := []store.CaseAction{onIssue(1, noteKey(hint), "alice", "instruct", "the helper test needs\na fixed clock"), onIssue(1, noteKey(retry), "alice", "retry", "")}
	acts.want("comments", want...)
	e.reconcile()
	acts.want("read before")

	// A poll whose save was lost runs again with the same keys.
	task := e.task(e.taskOf(1))
	task.Spec.Source = before.Spec.Source
	if err := e.c.Update(e.ctx, task); err != nil {
		t.Fatal(err)
	}
	e.reconcile()
	acts.want("replayed", want...)

	effort := e.gl.AddNote(1, alice, "/agent effort high")
	e.gl.AddNote(1, alice, "/agent use claude no-such-model")
	e.gl.AddNote(1, mallory, "/agent effort low")
	e.reconcile()
	acts.want("routing: neither the refused one nor mallory's", onIssue(1, noteKey(effort), "alice", "effort", ""))
}

func TestNoteAction(t *testing.T) {
	for body, want := range map[string]string{
		"/agent":                         "retry ",
		"/agent: retry":                  "retry ",
		"/agent review":                  "reReview ",
		"/agent review the tests first":  "instruct review the tests first",
		"/agent instruct use a fake":     "instruct use a fake",
		"/agent Instruct: use a fake":    "instruct use a fake",
		"/agent retry with more logging": "instruct retry with more logging",
		"/agent\nfix the lint job":       "instruct fix the lint job",
	} {
		a := noteAction(gitlab.Note{ID: 7, Body: body}, "/agent")
		if got := a.Action + " " + a.Hint; got != want || a.Key != "note/7" {
			t.Errorf("%q: %q (%s), want %q", body, got, a.Key, want)
		}
	}
}

func TestOwnersDeskCommandsOnAnIssueAreActions(t *testing.T) {
	e := newAnswerEnv(t)
	acts := recordActions(e)
	key := "chat/" + e.taskOf(1) + "/"
	for i, c := range []struct{ body, action string }{
		{`{"cmd":"retry"}`, "retry"},
		{`{"cmd":"budget","usd":"40"}`, "budget"},
		{`{"cmd":"budget","usd":"-1"}`, ""},
		{`{"cmd":"review"}`, ""},  // nothing pushed
		{`{"cmd":"restart"}`, ""}, // no run
	} {
		id := int64(401 + i)
		e.implCommand(id, "alice@example.com", c.body)
		if c.action == "" {
			acts.want(c.body)
			continue
		}
		acts.want(c.body, onIssue(1, key+fmt.Sprint(id), "alice", c.action, ""))
	}
	e.implCommand(410, "mallory@x", `{"cmd":"retry"}`)
	acts.want("not an owner's")
}

func TestOwnersAnswersToAgentQuestionsAreActions(t *testing.T) {
	e := newAnswerEnv(t)
	e.askQuestions(1, 1)
	e.reconcile()
	acts := recordActions(e)
	impl := e.task(e.taskOf(1))
	q1, q2 := impl.Status.Prompts[0], impl.Status.Prompts[1]

	e.implCommand(400, "mallory@x", answerBody("Q1", "A"))
	acts.want("not an owner's")
	e.implCommand(401, "alice@example.com", answerBody("Q1", "B"))
	acts.want("an option", onIssue(1, promptKey(impl, q1, 401), "alice", "answer", "SQLite"))
	e.implCommand(402, "alice@example.com", answerBody("Q1", "A"))
	acts.want("answered already")
	e.implCommand(403, "alice@example.com", `{"cmd":"answer","prompt":"Q2","text":"No, drop it."}`)
	acts.want("free text", onIssue(1, promptKey(impl, q2, 403), "alice", "answer", "No, drop it."))
	if k := promptKey(impl, q2, 403); !strings.HasSuffix(k, "/403") || k == promptKey(impl, q1, 403) {
		t.Fatalf("the key %s", k)
	}
}

// An issue without a milestone or the queue has a case of its own.
func TestOwnersCommentWithoutAMilestoneIsAnAction(t *testing.T) {
	e := newProjectEnv(t)
	e.gl.Users = []gitlab.User{alice}
	e.r.DefaultOwners = []string{"alice"}
	e.gl.AddIssue(42, "Add PayPal button", "agent::working")
	e.reconcile()
	acts := recordActions(e)
	n := e.gl.AddNote(42, alice, "/agent use the sandbox")
	e.reconcile()
	acts.want("no milestone", store.CaseAction{CaseScope: store.CaseScope{IssueIID: 42}, Key: noteKey(n), Actor: "alice", Action: "instruct", Hint: "use the sandbox"})
}

// onMilestone is an action on milestone 3 itself.
func onMilestone(key, actor, action, hint string) store.CaseAction {
	return onIssue(0, key, actor, action, hint)
}

func TestOwnersCommandsOnTheTrackingIssueAreActions(t *testing.T) {
	e := ownedParallelEnv(t, 2)
	e.reconcile()
	e.redRun(1, "sha-1")
	e.redRun(2, "sha-2")
	e.reconcile()
	tracking := e.autopilot().TrackingIssueIID
	acts := recordActions(e)
	say := func(who gitlab.User, body string) string {
		n := e.gl.AddNote(tracking, who, body)
		e.reconcile()
		return noteKey(n)
	}
	say(mallory, "/agent pause") // counts (commandsFrom: members), but is no owner's
	acts.want("not an owner's")
	k := say(alice, "/agent resume")
	acts.want("resume for all counts per issue", onIssue(1, k+"/1", "alice", "resume", ""), onIssue(2, k+"/2", "alice", "resume", ""), onMilestone(k, "alice", "resume", ""))
	e.reconcile()
	acts.want("read before")
	say(alice, "/agent resume #4")
	acts.want("#4 is not held")
	say(alice, "/agent dance")
	acts.want("unknown")
	k = say(alice, "/agent parallel 3")
	acts.want("3 is no issue", onMilestone(k, "alice", "parallel", ""))
	k = say(alice, "/agent skip #4")
	acts.want("skip", onIssue(4, k, "alice", "skip", ""))
}

func TestOwnersDeskResumeOfAHeldIssueIsAnAction(t *testing.T) {
	e := ownedParallelEnv(t, 2)
	e.reconcile()
	e.redRun(1, "sha-1")
	e.reconcile()
	e.wantHeld("#1", 1, aiv1.PauseCIRed)
	acts := recordActions(e)
	key := "chat/" + specTaskName + "/"
	e.sendCommand(specTaskName, 101, "mallory@x", `{"cmd":"retryjobs","issue":4}`)
	acts.want("refused")
	e.sendCommand(specTaskName, 102, "ada@x", `{"cmd":"resume","issue":1}`)
	acts.want("resume", onIssue(1, key+"102", "ada", "resume", ""))
	e.sendCommand(specTaskName, 103, "ada@x", `{"cmd":"move","to":"top"}`)
	e.sendCommand(specTaskName, 104, "ada@x", `{"cmd":"restart"}`)
	acts.got = nil // a move that changes nothing may count
	e.sendCommand(specTaskName, 105, "ada@x", `{"cmd":"endmilestone"}`)
	acts.want("end", onMilestone(key+"105", "ada", "endMilestone", ""))
}

// A resume of an issue held for input with nothing new is refused.
func TestRefusedResumeIsNoAction(t *testing.T) {
	e := ownedParallelEnv(t, 2)
	e.reconcile()
	e.holdForInput(1, "sha-1")
	e.reconcile()
	e.wantHeld("#1", 1, aiv1.PauseNeedsInput)
	acts := recordActions(e)
	e.sendCommand(specTaskName, 101, "ada@x", `{"cmd":"resume","issue":1}`)
	e.sendCommand(specTaskName, 102, "ada@x", `{"cmd":"resume"}`)
	e.gl.AddNote(e.autopilot().TrackingIssueIID, alice, "/agent resume")
	e.reconcile()
	if e.heldOf(1) == nil {
		t.Fatal("#1 stays held")
	}
	acts.want("refused")
}

func TestOwnersCommandsOnTheLooseQueueAreActions(t *testing.T) {
	e, tracking := newLooseRunEnv(t, 2)
	e.reconcile()
	e.redRun(350, "sha-350")
	e.redRun(421, "sha-421")
	e.reconcile()
	if e.looseItem(350).Hold == nil || e.looseItem(421).Hold == nil {
		t.Fatalf("both are held: %v", e.looseItems())
	}
	acts := recordActions(e)
	onQueue := func(iid int64, key, actor, action string) store.CaseAction {
		return store.CaseAction{CaseScope: store.CaseScope{Queue: true, IssueIID: iid}, Key: key, Actor: actor, Action: action}
	}
	e.gl.AddNote(tracking, mallory, "/agent resume #350")
	e.gl.AddNote(tracking, bob, "/agent resume #46")
	n := e.gl.AddNote(tracking, bob, "/agent resume #350")
	e.reconcile()
	acts.want("resume", onQueue(350, noteKey(n), "bob", "resume"))

	e.sendCommand(queueTaskName, 1, "mallory@example.com", `{"cmd":"drop","issue":421}`)
	acts.want("not an owner's")
	e.sendCommand(queueTaskName, 2, "alice@example.com", `{"cmd":"drop","issue":421}`)
	acts.want("drop", onQueue(421, "chat/"+queueTaskName+"/2", "alice", "drop"))

	h := e.gl.AddNote(350, bob, "/agent pin the image")
	e.reconcile()
	want := onQueue(350, noteKey(h), "bob", "instruct")
	want.Hint = "pin the image"
	acts.want("a comment on its issue", want)
}

func TestOwnersPromptAnswersAreActions(t *testing.T) {
	const hint = "re-review it, then retry"
	e := newAnswerEnv(t)
	st := e.task(specTaskName)
	e.addPrompt(st, st, freeTextPrompt())
	e.addPrompt(st, st, flakyPrompt())
	e.reconcile()
	acts := recordActions(e)
	var events []store.Event
	e.r.recordEvent = func(ev store.Event) { events = append(events, ev) }
	st = e.task(specTaskName)
	q1, q2 := st.Status.Prompts[0], st.Status.Prompts[1]

	e.deskText(301, "mallory@x", textBody("Q1", hint))
	acts.want("not an owner's")
	e.deskText(302, "alice@example.com", textBody("Q1", hint))
	acts.want("free text", onIssue(q1.Source.IssueIID, promptKey(st, q1, 302), "alice", "answer", hint))
	e.deskCommand(303, "alice@example.com", answerBody("Q2", "E"))
	acts.want("no such option")
	e.deskCommand(304, "alice@example.com", answerBody("Q2", "B"))
	acts.want("without actions", onMilestone(promptKey(st, q2, 304), "alice", "answer", ""))
	e.deskCommand(305, "alice@example.com", answerBody("Q1", "A"))
	acts.want("an option's tools", onIssue(q1.Source.IssueIID, promptKey(st, q1, 305), "alice", "retry", ""))
	e.deskCommand(306, "alice@example.com", answerBody("Q1", "A"))
	acts.want("answered already")

	events = append(events, history.NewDiffer().Update(st, e.task(specTaskName), e.r.now())...)
	if b, err := json.Marshal(events); err != nil || strings.Contains(string(b), hint) {
		t.Fatalf("an event has the hint: %s %v", b, err)
	}
}

// storeCases has the polls of e write to a store, and returns the check of
// the stored actions, oldest first, each with its case.
func storeCases(t *testing.T, e *projectEnv) func(what, want string) {
	t.Helper()
	s := storetest.New(t)
	e.r.recordCases = func(set store.CaseSet) {
		if err := s.SyncCases(t.Context(), set); err != nil {
			t.Error(err)
		}
	}
	e.r.recordCaseAction = func(a store.CaseAction) {
		a.ExpiresAt = a.At.Add(time.Hour)
		for range 2 { // as when the poll runs twice
			if _, err := s.AddCaseActions(t.Context(), []store.CaseAction{a}); err != nil {
				t.Error(err)
			}
		}
	}
	return func(what, want string) {
		t.Helper()
		got := storetest.Rows(t, `SELECT c.issue_iid::text, c.kind, c.handled_by, a.by, a.actor, a.action, a.hint, a.result
			FROM pilot_case_actions a JOIN pilot_cases c ON c.key = a.case_key ORDER BY a.at, a.key`)
		if fmt.Sprint(got) != want {
			t.Fatalf("%s: %v, want %s", what, got, want)
		}
	}
}

// untilMerged polls until #1 is merged and that is recorded.
func (e *projectEnv) untilMerged() {
	e.t.Helper()
	for range 5 {
		if e.states()[1] == merged {
			break
		}
		e.reconcile()
	}
	e.reconcile()
}

// The hint of a comment on a held issue is stored on its case, once, and
// worked when the issue merged.
func TestOwnersHintWorkedInTheStore(t *testing.T) {
	e := ownedParallelEnv(t, 2)
	want := storeCases(t, e)
	e.reconcile()
	e.redRun(1, "sha-1")
	e.reconcile()
	e.wantHeld("#1", 1, aiv1.PauseCIRed)
	e.gl.AddNote(1, alice, "/agent use a fixed clock")
	e.reconcile()
	want("commented", "[[1 ciRed owner owner alice instruct use a fixed clock pending]]")
	e.finishRun(1, "sha-1b", nil)
	e.untilMerged()
	want("merged", "[[1 ciRed owner owner alice instruct use a fixed clock worked]]")
}
