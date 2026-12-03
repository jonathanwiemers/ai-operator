package controller

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/types"
	clocktesting "k8s.io/utils/clock/testing"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/chatcmd"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/webhook"
)

var shopName = types.NamespacedName{Namespace: ns, Name: "shop"}

// withDeliveries gives e webhook deliveries.
func withDeliveries(e *projectEnv) *webhook.Deliveries {
	e.r.Deliveries = webhook.NewDeliveries(clocktesting.NewFakeClock(e.gl.Clock))
	return e.r.Deliveries
}

// renovateOn comments "/agent renovate" on issue iid as author, with its
// note delivery.
func renovateOn(e *projectEnv, iid int64, author gitlab.User) gitlab.Note {
	n := e.gl.AddNote(iid, author, "/agent renovate")
	e.r.Deliveries.RecordRenovateNote(shopName, iid)
	return n
}

func TestRenovateCommandWord(t *testing.T) {
	for body, want := range map[string]bool{
		"/agent renovate": true, "/agent Renovate": true, "/agent: renovate": true, "/agent renovate please": true,
		"/agent review": false, "/agents renovate": false, "renovate": false, "/agent": false,
	} {
		if got := renovateCommand(gitlab.Note{Body: body, Author: alice}, 1, "/agent"); got != want {
			t.Errorf("renovateCommand(%q) = %v, want %v", body, got, want)
		}
	}
	if renovateCommand(gitlab.Note{Body: "/agent renovate", Author: alice}, alice.ID, "/agent") {
		t.Error("the bot's own note is no command")
	}
}

func TestRenovateReplyText(t *testing.T) {
	for c, want := range map[dependencyCheck]string{
		{}:                            "Renovate check: no open Renovate merge requests.",
		{Open: 3, New: 1, NewHead: 1}: "Renovate check: 3 open, 1 new, 1 with a new head.",
		{Open: 4, New: 2, NewHead: 2}: "Renovate check: 4 open, 2 new, 2 with new heads.",
		{Open: 1}:                     "Renovate check: 1 open, 0 new, 0 with new heads.",
	} {
		if got := renovateReply(c); got != want {
			t.Errorf("renovateReply(%+v) = %q, want %q", c, got, want)
		}
	}
}

func TestRenovateCommandOwnerAndNonOwner(t *testing.T) {
	e := newDepsEnv(t, nil)
	e.patchProject(func(p *aiv1.AgentProject) { p.Spec.LooseIssues.Owners = []string{"alice"} })
	e.gl.Users = []gitlab.User{alice, mallory}
	withDeliveries(e)
	e.addMR(1, "renovate/a", "renovate-bot", "a1", false)
	e.addMR(2, "renovate/b", "renovate-bot", "b1", false)
	e.gl.AddIssue(40, "Some bug")
	e.reconcile()

	e.gl.MRs[1].SHA = "a2"
	e.addMR(3, "renovate/c", "renovate-bot", "c1", false)
	renovateOn(e, 40, alice)
	last := renovateOn(e, 40, mallory)
	e.reconcile()

	if got := countComments(e, 40, "🤖 Renovate check: 3 open, 1 new, 1 with a new head."); got != 1 {
		t.Fatalf("owner's reply: %d, comments %q", got, botComments(e, 40))
	}
	if got := countComments(e, 40, "can run `/agent renovate`: @alice."); got != 1 {
		t.Fatalf("non-owner's refusal: %d, comments %q", got, botComments(e, 40))
	}
	st := e.deps()
	if st.LastCommandNoteID != last.ID {
		t.Fatalf("watermark = %d, want %d", st.LastCommandNoteID, last.ID)
	}
	if got := entryMRs(st); !slices.Equal(got, []int64{3, 2, 1}) {
		t.Fatalf("entries = %v", got)
	}

	// Another delivery on the issue answers nothing again.
	e.r.Deliveries.RecordRenovateNote(shopName, 40)
	e.reconcile()
	if got := len(botComments(e, 40)); got != 2 {
		t.Fatalf("a second poll answered again: %q", botComments(e, 40))
	}
}

func TestRenovateCommandWithoutMRs(t *testing.T) {
	e := newDepsEnv(t, nil)
	e.gl.Users = []gitlab.User{{ID: 9, Username: "bob"}}
	withDeliveries(e)
	e.gl.AddIssue(40, "Some bug")
	e.reconcile()
	renovateOn(e, 40, gitlab.User{ID: 9, Username: "bob"})
	e.reconcile()
	if got := botComments(e, 40); len(got) != 1 || !strings.Contains(got[0], "🤖 Renovate check: no open Renovate merge requests.") {
		t.Fatalf("comments %q", got)
	}
}

func TestRenovateCommandWhileOff(t *testing.T) {
	e := newProjectEnv(t)
	withDeliveries(e)
	e.gl.AddIssue(40, "Some bug")
	renovateOn(e, 40, alice)
	e.reconcile()
	e.r.Deliveries.RecordRenovateNote(shopName, 40)
	e.reconcile()
	if got := countComments(e, 40, "`spec.dependencyUpdates.enabled`"); got != 1 || len(botComments(e, 40)) != 1 {
		t.Fatalf("one 'off' reply, comments %q", botComments(e, 40))
	}
}

func TestRenovateOnTrackingIssueAnsweredOnce(t *testing.T) {
	e := newAutopilotEnv(t)
	e.patchProject(func(p *aiv1.AgentProject) {
		p.Spec.DependencyUpdates.Enabled = true
		p.Spec.LooseIssues.Owners = []string{"alice"}
	})
	e.gl.Users = []gitlab.User{alice}
	withDeliveries(e)
	e.reconcile()
	tracking := e.autopilot().TrackingIssueIID
	before := len(botComments(e, tracking))
	renovateOn(e, tracking, alice)
	e.r.Deliveries.RecordNote(shopName, tracking)
	e.reconcile()
	e.reconcile()
	comments := botComments(e, tracking)
	if len(comments) != before+1 || countComments(e, tracking, "🤖 Renovate check:") != 1 {
		t.Fatalf("one answer on the tracking issue, got %q", comments[before:])
	}
}

func TestRenovateDeskCommand(t *testing.T) {
	e := newDepsEnv(t, nil)
	e.patchProject(func(p *aiv1.AgentProject) { p.Spec.LooseIssues.OwnerSubjects = []string{"ada@x"} })
	e.addMR(1, "renovate/a", "renovate-bot", "a1", false)
	e.reconcile()
	task := e.tasks()[depsTaskName]
	if !chatCommandAllowed(task, chatcmd.Command{Cmd: "renovate"}) || chatCommandAllowed(task, chatcmd.Command{Cmd: "take"}) {
		t.Fatal("the Dependencies task takes renovate only")
	}
	if chatCommandAllowed(aiv1.AgentTask{Spec: aiv1.AgentTaskSpec{Type: aiv1.TaskTypeQueue}}, chatcmd.Command{Cmd: "renovate"}) {
		t.Fatal("the queue does not take renovate")
	}
	e.addMR(2, "renovate/b", "renovate-bot", "b1", false)
	task.Spec.Source.ChatMessages = []aiv1.ChatMessage{
		{ID: 5, Kind: "command", Text: `{"cmd":"renovate"}`, Author: "ada@x"},
		{ID: 6, Kind: "command", Text: `{"cmd":"renovate"}`, Author: "eve@x"},
		{ID: 7, Kind: "command", Text: `{"cmd":"pause"}`, Author: "ada@x"},
	}
	if err := e.c.Update(e.ctx, &task); err != nil {
		t.Fatal(err)
	}
	e.reconcile()
	e.reconcile()
	task = e.tasks()[depsTaskName]
	var got []string
	for _, a := range task.Spec.Source.ChatAnswers {
		got = append(got, a.Text)
	}
	want := []string{"Renovate check: 2 open, 1 new, 0 with new heads.", notOwnerDependenciesDesk, "pause is not a command of the Dependencies task."}
	if !slices.Equal(got, want) || task.Spec.Source.LastChatCommandID != 7 {
		t.Fatalf("answers = %q, mark %d", got, task.Spec.Source.LastChatCommandID)
	}
}

func TestRenovateCommandRetriedAfterAFailure(t *testing.T) {
	e := newDepsEnv(t, nil)
	e.patchProject(func(p *aiv1.AgentProject) { p.Spec.LooseIssues.Owners = []string{"alice"} })
	e.gl.Users = []gitlab.User{alice}
	withDeliveries(e)
	e.gl.AddIssue(40, "Some bug")
	e.gl.AddIssue(41, "Other bug")
	e.reconcile()

	// #40's notes cannot be read: neither command is answered, and both
	// issues are read again.
	renovateOn(e, 40, alice)
	renovateOn(e, 41, alice)
	e.gl.ListNoteErrors = map[int64]error{40: errors.New("boom")}
	e.reconcileFailing()
	if len(botComments(e, 40))+len(botComments(e, 41)) != 0 || e.deps().LastCommandNoteID != 0 {
		t.Fatalf("answered despite a failed listing: %q %q", botComments(e, 40), botComments(e, 41))
	}
	e.gl.ListNoteErrors = nil

	// The reply on #40 fails: #41's waits too, and both are tried again.
	e.gl.NoteErrors = map[int64]error{40: errors.New("boom")}
	e.reconcileFailing()
	if len(botComments(e, 41)) != 0 {
		t.Fatalf("#41 answered before #40: %q", botComments(e, 41))
	}
	e.gl.NoteErrors = nil
	e.reconcile()
	if countComments(e, 40, "🤖 Renovate check:") != 1 || countComments(e, 41, "🤖 Renovate check:") != 1 {
		t.Fatalf("answers after the retry: %q %q", botComments(e, 40), botComments(e, 41))
	}
}
