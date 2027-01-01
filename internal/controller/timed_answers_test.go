package controller

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// timedClock gives e a clock that only the returned function moves.
func timedClock(e *projectEnv) (pass func(time.Duration)) {
	now := e.r.now().Truncate(time.Second)
	e.r.Now = func() time.Time { return now }
	return func(d time.Duration) { now = now.Add(d) }
}

func recommendedDraft(question string) aiv1.QuestionDraft {
	return aiv1.QuestionDraft{Question: question, Options: []aiv1.PromptOption{
		{ID: "A", Label: "Yes: " + question, Recommended: true}, {ID: "B", Label: "No"}}}
}

// ask finishes the run of issue iid with questions and polls once.
func (e *projectEnv) ask(iid int64, questions ...aiv1.QuestionDraft) {
	e.t.Helper()
	impl := e.implTaskOf(iid)
	e.patchStatus(impl.Name, func(s *aiv1.AgentTaskStatus) {
		s.Run.LastResult, s.Run.RunCount, s.Run.ObservedRunRequest = aiv1.RunResultNeedsInput, 7, impl.Spec.RunRequest
		s.Run.MergeRequestIID, s.Run.Questions = 0, questions
	})
	e.reconcile()
}

// wantAnswerAt checks when the prompts of issue iid are answered, from now on;
// 0: they wait for an owner.
func (e *projectEnv) wantAnswerAt(what string, iid int64, in time.Duration) {
	e.t.Helper()
	for _, p := range e.implTaskOf(iid).Status.Prompts {
		if in == 0 && p.AnswerAt != nil || in != 0 && (p.AnswerAt == nil || p.AnswerAt.Sub(e.r.now()) != in) {
			e.t.Fatalf("%s: %s is answered at %v, want in %v", what, p.ID, p.AnswerAt, in)
		}
	}
}

func TestQuestionsAreAnsweredAfterTwoHours(t *testing.T) {
	for name, start := range map[string]func(t *testing.T) (*projectEnv, int64){
		"milestone": func(t *testing.T) (*projectEnv, int64) { return newAnswerEnv(t), 1 },
		"queue":     func(t *testing.T) (*projectEnv, int64) { e, _ := newQueuePilotEnv(t); return e, 350 },
		"alone": func(t *testing.T) (*projectEnv, int64) {
			e := newProjectEnv(t)
			e.gl.Users = []gitlab.User{alice}
			e.r.DefaultOwners = []string{"alice"}
			e.gl.AddIssue(42, "Add PayPal button", "agent::working")
			e.reconcile()
			return e, 42
		},
	} {
		t.Run(name, func(t *testing.T) {
			e, iid := start(t)
			pass := timedClock(e)
			var acted []store.CaseAction
			e.r.recordCaseAction = func(a store.CaseAction) { acted = append(acted, a) }
			e.ask(iid, recommendedDraft("PostgreSQL?"), recommendedDraft("Drop v1?"))
			runs := e.implTaskOf(iid).Spec.RunRequest
			e.wantAnswerAt("posted", iid, 2*time.Hour)
			at := e.implTaskOf(iid).Status.Prompts[0].AnswerAt.UTC().Format("2006-01-02 15:04")
			notes := promptNotes(e, iid)
			if len(notes) != 2 || !strings.Contains(notes[0].Body, "the operator takes **A** at "+at+" UTC") {
				t.Fatalf("the comments announce it: %+v", notes)
			}

			pass(2*time.Hour - time.Second)
			e.reconcile()
			if impl := e.implTaskOf(iid); impl.Spec.RunRequest != runs || promptStates(impl) != strings.ReplaceAll(promptStates(impl), "answered", "") {
				t.Fatalf("nothing before the time: %s", promptStates(impl))
			}
			edits := e.gl.NoteEdits
			pass(time.Second)
			e.reconcile()
			e.reconcile()
			impl := e.implTaskOf(iid)
			if impl.Spec.RunRequest != runs+1 || len(impl.Spec.Source.PromptAnswers) != 2 {
				t.Fatalf("one run with both answers: %d → %d, %+v", runs, impl.Spec.RunRequest, impl.Spec.Source.PromptAnswers)
			}
			for i, p := range impl.Status.Prompts {
				d := impl.Spec.Source.PromptAnswers[i]
				if d.OptionID != "A" || d.By != "" || d.Via != aiv1.AnsweredViaTimeout || d.After == nil || d.After.Duration != 2*time.Hour || d.Request != runs+1 {
					t.Fatalf("the agent hears that no owner answered: %+v", d)
				}
				if a := p.Answer; p.State != aiv1.PromptAnswered || p.ClosedBy != aiv1.ResolvedByOperator || a.OptionID != "A" || a.By != "" ||
					a.Via != aiv1.AnsweredViaTimeout || a.After.Duration != 2*time.Hour {
					t.Fatalf("%s names no owner: %+v %+v", p.ID, p, a)
				}
			}
			if e.gl.NoteEdits != edits+2 {
				t.Fatalf("each comment is edited once: %d", e.gl.NoteEdits-edits)
			}
			for _, b := range botComments(e, iid)[len(botComments(e, iid))-2:] {
				if !strings.Contains(b, "taken by the operator, no owner answered within 2 h") || strings.Contains(b, "cc @") {
					t.Fatalf("the reply says so and mentions nobody: %s", b)
				}
			}
			acted = slices.DeleteFunc(acted, func(a store.CaseAction) bool { return a.Action != "answer" })
			if len(acted) != 2 || acted[0].By != store.CaseByOperator || acted[0].Actor != "" || acted[0].IssueIID != iid || acted[0].Project.Name != "shop" {
				t.Fatalf("the case has the operator's answers: %+v", acted)
			}
			if l := e.labelsOf(iid); !slices.Contains(l, "agent::working") {
				t.Fatalf("the issue works again: %v", l)
			}
		})
	}
}

func TestQuestionsThatWaitForAnOwner(t *testing.T) {
	yes := recommendedDraft("PostgreSQL?")
	for name, tc := range map[string]struct {
		questions []aiv1.QuestionDraft
		set       func(e *projectEnv) // after the announcement
		announced bool
	}{
		"options without a recommendation": {[]aiv1.QuestionDraft{{Question: "Delete the old data?",
			Options: []aiv1.PromptOption{{ID: "A", Label: "Yes"}, {ID: "B", Label: "No"}}}}, nil, false},
		"one without a recommendation": {[]aiv1.QuestionDraft{yes, {Question: "Which name?", AllowFreeText: true}}, nil, false},
		"answerAfter 0": {[]aiv1.QuestionDraft{yes}, func(e *projectEnv) {
			e.patchProject(func(p *aiv1.AgentProject) { p.Spec.Pilot.AnswerAfter = &metav1.Duration{} })
		}, true},
		"autonomy propose": {[]aiv1.QuestionDraft{yes}, func(e *projectEnv) {
			e.patchProject(func(p *aiv1.AgentProject) { p.Spec.Pilot.Autonomy = aiv1.PilotPropose })
		}, true},
		"pilot stop": {[]aiv1.QuestionDraft{yes}, func(e *projectEnv) {
			e.gl.AddNote(e.autopilot().TrackingIssueIID, alice, "/pilot stop")
			e.reconcile() // reads it
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			e := newAnswerEnv(t)
			pass := timedClock(e)
			e.ask(1, tc.questions...)
			runs := e.implTaskOf(1).Spec.RunRequest
			if tc.announced {
				e.wantAnswerAt("announced", 1, 2*time.Hour)
				tc.set(e)
			}
			pass(3 * time.Hour)
			e.reconcile()
			e.reconcile()
			e.wantAnswerAt("off", 1, 0)
			if impl := e.implTaskOf(1); impl.Spec.RunRequest != runs || strings.Contains(promptStates(impl), "answered") {
				t.Fatalf("it keeps waiting: %s", promptStates(impl))
			}
			if n := promptNotes(e, 1)[0]; strings.Contains(n.Body, "⏳") {
				t.Fatalf("the comment announces nothing any more: %s", n.Body)
			}
		})
	}
}

// An issue an owner took out of the work is not started again by its questions,
// whatever was announced.
func TestQuestionsOfAStoppedIssueWait(t *testing.T) {
	for name, tc := range map[string]struct {
		queue bool
		words string
		state aiv1.AutopilotItemState
	}{
		"skipped in a milestone": {false, "/agent skip #1", aiv1.AutopilotItemSkipped},
		"dropped from the queue": {true, "/agent drop #350", aiv1.AutopilotItemLeft},
		"pilot stopped":          {false, "/pilot stop", active},
		"queue's pilot stopped":  {true, "/pilot stop", active},
	} {
		t.Run(name, func(t *testing.T) {
			var e *projectEnv
			iid, holder, who := int64(1), specTaskName, alice
			if tc.queue {
				e, _ = newQueuePilotEnv(t)
				iid, holder, who = 350, queueTaskName, bob
			} else {
				e = newAnswerEnv(t)
			}
			pass := timedClock(e)
			e.ask(iid, recommendedDraft("PostgreSQL?"))
			e.wantAnswerAt("announced", iid, 2*time.Hour)
			runs := e.implTaskOf(iid).Spec.RunRequest
			e.gl.AddNote(e.task(holder).Status.Autopilot.TrackingIssueIID, who, tc.words)
			pass(2 * time.Hour)
			e.reconcile() // due in the very poll that reads it
			items := e.task(holder).Status.Autopilot.Items
			if i := slices.IndexFunc(items, func(it aiv1.AutopilotItem) bool { return it.IID == iid }); i < 0 || items[i].State != tc.state {
				t.Fatalf("the issue is out: %+v", items)
			}
			pass(3 * time.Hour)
			e.reconcile()
			e.wantAnswerAt("taken back", iid, 0)
			impl := e.implTaskOf(iid)
			if impl.Spec.RunRequest != runs || promptStates(impl) != "Q1=open" {
				t.Fatalf("nothing starts: %d → %d, %s", runs, impl.Spec.RunRequest, promptStates(impl))
			}
		})
	}
}

// An owner's answer at the very moment wins, and the run is asked for once; so
// does an owner's command.
func TestAnOwnersAnswerAtTheMomentWins(t *testing.T) {
	e := newAnswerEnv(t)
	pass := timedClock(e)
	e.ask(1, recommendedDraft("PostgreSQL?"))
	runs := e.implTaskOf(1).Spec.RunRequest
	pass(2 * time.Hour)
	e.implCommand(401, "alice@example.com", answerBody("Q1", "B"))
	e.reconcile()
	impl := e.implTaskOf(1)
	if a := impl.Status.Prompts[0].Answer; impl.Spec.RunRequest != runs+1 || len(impl.Spec.Source.PromptAnswers) != 1 || a == nil || a.OptionID != "B" || a.By != "alice" {
		t.Fatalf("the owner's answer, once: %d → %d %+v", runs, impl.Spec.RunRequest, a)
	}

	e = newAnswerEnv(t)
	pass = timedClock(e)
	e.ask(1, recommendedDraft("PostgreSQL?"))
	runs = e.implTaskOf(1).Spec.RunRequest
	pass(2 * time.Hour)
	e.gl.AddNote(1, alice, "/agent use MySQL instead")
	e.reconcile()
	if impl := e.implTaskOf(1); impl.Spec.RunRequest != runs+1 || len(impl.Spec.Source.PromptAnswers) != 0 {
		t.Fatalf("the owner's command runs alone: %d → %d %+v", runs, impl.Spec.RunRequest, impl.Spec.Source.PromptAnswers)
	}
}

// What an owner may have said is unread after a failed step, during the queue's
// round note and in a Desk command that just came in: the answer waits.
func TestQuestionsWaitForUnreadCommands(t *testing.T) {
	e := newAnswerEnv(t)
	pass := timedClock(e)
	e.ask(1, recommendedDraft("PostgreSQL?"))
	pass(2 * time.Hour)
	project := e.project()
	poll := func(edit func(p *projectPoll, impl *aiv1.AgentTask)) int64 {
		impl := e.implTaskOf(1)
		runs := impl.Spec.RunRequest
		pilot := e.pilot()
		p := &projectPoll{r: e.r, gl: e.gl, gate: &commandGate{}, project: &project, spec: project.Spec.WithDefaults(),
			issues:      map[int64]gitlab.Issue{1: {IID: 1, State: "opened", Milestone: &gitlab.Milestone{IID: 3}}},
			implTasks:   map[int64]*aiv1.AgentTask{1: impl},
			byMilestone: map[int64]*aiv1.AgentTask{3: e.task(specTaskName)}, pilots: map[int64]*aiv1.AgentTask{3: &pilot}}
		edit(p, impl)
		p.takeQuestions(e.ctx)
		return e.implTaskOf(1).Spec.RunRequest - runs
	}
	if n := poll(func(p *projectPoll, _ *aiv1.AgentTask) { p.errs = []error{errors.New("the comments were not read")} }); n != 0 {
		t.Fatalf("a failed step: %d runs", n)
	}
	if n := poll(func(p *projectPoll, _ *aiv1.AgentTask) { p.gate.unread = true }); n != 0 {
		t.Fatalf("comments that did not reach the pilot: %d runs", n)
	}
	if n := poll(func(p *projectPoll, _ *aiv1.AgentTask) {
		p.spec.LooseIssues.Enabled = true
		p.issues[1] = gitlab.Issue{IID: 1, State: "opened"}
		p.queueTask = &aiv1.AgentTask{Spec: aiv1.AgentTaskSpec{Type: aiv1.TaskTypeQueue}, Status: aiv1.AgentTaskStatus{Autopilot: &aiv1.AutopilotStatus{
			Round: &aiv1.LooseRound{NoteRequest: 1}, Items: []aiv1.AutopilotItem{{IID: 1, State: active}}}}}
	}); n != 0 {
		t.Fatalf("the round note: %d runs", n)
	}
	late := func(id int64) {
		impl := e.implTaskOf(1)
		impl.Spec.Source.ChatMessages = []aiv1.ChatMessage{{ID: 401, Kind: "command", Text: answerBody("Q1", "B"), Author: "alice@example.com"}}
		impl.Spec.Source.LastChatCommandID = id
		if err := e.c.Update(e.ctx, impl); err != nil {
			t.Fatal(err)
		}
	}
	if n := poll(func(*projectPoll, *aiv1.AgentTask) { late(0) }); n != 0 {
		t.Fatalf("a Desk command that came in since: %d runs", n)
	}
	late(401)
	if n := poll(func(*projectPoll, *aiv1.AgentTask) {}); n != 1 {
		t.Fatalf("else it is taken: %d runs", n)
	}
}

// An owner's "/pilot stop" that the due poll could not read, or not hand to the
// pilot, still comes before the timed answer of a pilot's prompt.
func TestPilotPromptsWaitForUnreadComments(t *testing.T) {
	failed := errors.New("GitLab is down")
	noOwners := func(e *projectEnv, _ int64) (undo func()) {
		e.gl.FindUserError = failed
		return func() { e.gl.FindUserError = nil }
	}
	noNotes := func(e *projectEnv, tracking int64) (undo func()) {
		e.gl.ListNoteErrors = map[int64]error{tracking: failed}
		return func() { e.gl.ListNoteErrors = nil }
	}
	for name, tc := range map[string]struct {
		queue, onIssue bool
		fail           func(e *projectEnv, tracking int64) (undo func())
	}{
		"milestone, comments not listed":       {fail: noNotes},
		"milestone, comments not handed over":  {fail: noOwners},
		"milestone, issue comment not handed":  {onIssue: true, fail: noOwners},
		"queue, comments not listed":           {queue: true, fail: noNotes},
		"queue, comments not handed over":      {queue: true, fail: noOwners},
		"queue, comment on the issue not read": {queue: true, onIssue: true, fail: noOwners},
	} {
		t.Run(name, func(t *testing.T) {
			var e *projectEnv
			iid, holder, who := int64(1), specTaskName, alice
			if tc.queue {
				e, _ = newQueuePilotEnv(t)
				iid, holder, who = 350, queueTaskName, bob
			} else {
				e = newAnswerEnv(t)
			}
			pass := timedClock(e)
			p := stuckPrompt()
			p.Options[0].Actions[0].IssueIID = iid
			st := e.task(holder)
			tracking := st.Status.Autopilot.TrackingIssueIID
			e.addPrompt(st, st, p)
			e.reconcile()
			runs := e.implTaskOf(iid).Spec.RunRequest
			pass(2 * time.Hour)
			on := tracking
			if tc.onIssue {
				on = iid
			}
			e.gl.AddNote(on, who, "/pilot stop")
			undo := tc.fail(e, tracking)
			e.reconcileFailing()
			if p := e.prompt(holder, "Q1"); p.State != aiv1.PromptOpen || p.AnswerAt == nil || e.implTaskOf(iid).Spec.RunRequest != runs {
				t.Fatalf("announced still, not taken: %+v", p)
			}
			undo()
			e.reconcile()
			e.reconcile()
			if p := e.prompt(holder, "Q1"); p.State != aiv1.PromptOpen || p.AnswerAt != nil || e.implTaskOf(iid).Spec.RunRequest != runs {
				t.Fatalf("the stop holds: %+v", p)
			}
		})
	}
}

// One failed poll only delays the answer, and a skipped issue's prompt is an
// owner's again.
func TestPilotPromptAfterAFailedPollAndASkip(t *testing.T) {
	for name, skip := range map[string]bool{"failed poll": false, "skipped issue": true} {
		t.Run(name, func(t *testing.T) {
			e := newAnswerEnv(t)
			pass := timedClock(e)
			st := e.task(specTaskName)
			tracking := e.autopilot().TrackingIssueIID
			e.addPrompt(st, st, stuckPrompt())
			e.reconcile()
			runs := e.implTaskOf(1).Spec.RunRequest
			pass(2 * time.Hour)
			if skip {
				e.gl.AddNote(tracking, alice, "/agent skip #1")
				e.reconcile()
				pass(3 * time.Hour)
				e.reconcile()
				if p := e.prompt(specTaskName, "Q1"); p.State != aiv1.PromptOpen || p.AnswerAt != nil || e.implTaskOf(1).Spec.RunRequest != runs {
					t.Fatalf("nothing starts on a skipped issue: %+v", p)
				}
				return
			}
			e.gl.ListNoteErrors = map[int64]error{tracking: errors.New("GitLab is down")}
			e.reconcileFailing()
			e.gl.ListNoteErrors = nil
			e.reconcile()
			if p := e.prompt(specTaskName, "Q1"); p.State != aiv1.PromptAnswered || e.implTaskOf(1).Spec.RunRequest != runs+1 {
				t.Fatalf("taken by the next poll: %+v", p)
			}
		})
	}
}

// The queue's prompts that closed before they had comments get none now.
func TestOldQueuePromptsGetNoComment(t *testing.T) {
	e, tracking := newQueuePilotEnv(t)
	at := metav1.NewTime(e.r.now())
	p := stuckPrompt()
	p.ID, p.State, p.PostedAt, p.ClosedAt = "Q1", aiv1.PromptAnswered, &at, &at
	p.Answer = &aiv1.PromptAnswer{OptionID: "B", By: "bob", At: at, Via: "desk"}
	e.patchStatus(queueTaskName, func(s *aiv1.AgentTaskStatus) { s.Prompts, s.LastPrompt = []aiv1.Prompt{p}, 1 })
	e.reconcile()
	if n := promptNotes(e, tracking); len(n) != 0 || e.prompt(queueTaskName, "Q1").MirroredState != aiv1.PromptAnswered {
		t.Fatalf("no comment for an old answer: %+v", n)
	}
}

// A question open for days before the upgrade is announced first; a later
// answerAfter moves the time, a shorter one does not.
func TestOldQuestionsAreAnnouncedFirst(t *testing.T) {
	e := newAnswerEnv(t)
	pass := timedClock(e)
	set := func(d time.Duration) {
		e.patchProject(func(p *aiv1.AgentProject) { p.Spec.Pilot.AnswerAfter = &metav1.Duration{Duration: d} })
		e.reconcile()
	}
	set(0)
	e.ask(1, recommendedDraft("PostgreSQL?"))
	runs := e.implTaskOf(1).Spec.RunRequest
	pass(72 * time.Hour)
	e.reconcile()
	e.wantAnswerAt("before the upgrade", 1, 0)
	set(2 * time.Hour)
	e.wantAnswerAt("announced", 1, 2*time.Hour)
	set(time.Hour)
	e.wantAnswerAt("never sooner", 1, 2*time.Hour)
	set(75 * time.Hour)
	e.wantAnswerAt("later", 1, 3*time.Hour)
	pass(3 * time.Hour)
	e.reconcile()
	if impl := e.implTaskOf(1); impl.Spec.RunRequest != runs+1 || promptStates(impl) != "Q1=answered" {
		t.Fatalf("answered at the announced time: %s", promptStates(impl))
	}
}

func recordActed(e *projectEnv) *[]store.CaseAction {
	acted := &[]store.CaseAction{}
	e.r.recordCaseAction = func(a store.CaseAction) { *acted = append(*acted, a) }
	return acted
}

func TestPilotPromptIsAnsweredAfterTwoHours(t *testing.T) {
	for name, start := range map[string]func(t *testing.T) (e *projectEnv, holder, pilot string, iid int64){
		"milestone": func(t *testing.T) (*projectEnv, string, string, int64) {
			return newAnswerEnv(t), specTaskName, pilotTaskName, 1
		},
		"queue": func(t *testing.T) (*projectEnv, string, string, int64) {
			e, _ := newQueuePilotEnv(t)
			return e, e.queue().Name, queuePilotName, 350
		},
	} {
		t.Run(name, func(t *testing.T) {
			e, holder, pilot, iid := start(t)
			pass, acted := timedClock(e), recordActed(e)
			p := stuckPrompt()
			p.Options[0].Actions[0].IssueIID = iid
			st := e.task(holder)
			tracking := st.Status.Autopilot.TrackingIssueIID
			e.addPrompt(st, st, p)
			runs := e.implTaskOf(iid).Spec.RunRequest
			e.reconcile()
			if p := e.prompt(holder, "Q1"); p.AnswerAt == nil || p.AnswerAt.Sub(e.r.now()) != 2*time.Hour {
				t.Fatalf("announced for 2 h: %+v", p)
			}
			body := func() string {
				if notes := promptNotes(e, tracking); len(notes) > 0 {
					return notes[0].Body
				}
				return ""
			}
			if !strings.Contains(body(), "⏳ Unless an owner answers first, the operator takes **A** at") {
				t.Fatalf("the comment announces it: %q", body())
			}
			pass(2*time.Hour - time.Second)
			e.reconcile()
			if p := e.prompt(holder, "Q1"); p.State != aiv1.PromptOpen || e.implTaskOf(iid).Spec.RunRequest != runs {
				t.Fatalf("nothing before the time: %+v", p)
			}
			pass(time.Second)
			e.reconcile()
			e.reconcile()
			got := e.prompt(holder, "Q1")
			if a := got.Answer; got.State != aiv1.PromptAnswered || got.ClosedBy != aiv1.ResolvedByOperator || a.By != "" || a.OptionID != "A" ||
				a.Via != aiv1.AnsweredViaTimeout || a.After.Duration != 2*time.Hour || !strings.Contains(a.Outcome, "**retry** #") || strings.Contains(a.Outcome, "not run") {
				t.Fatalf("taken by the operator, and run: %+v %+v", got, a)
			}
			if n := e.implTaskOf(iid).Spec.RunRequest; n != runs+1 {
				t.Fatalf("the option runs once: %d → %d", runs, n)
			}
			if b := body(); !strings.Contains(b, "taken by the operator, no owner answered within 2 h") || strings.Contains(b, "cc @") {
				t.Fatalf("the comment says so and mentions nobody: %q", b)
			}
			ps := e.task(pilot).Status.Pilot
			count := int32(0)
			for _, tr := range ps.Tries {
				count += tr.Count
			}
			if count != 1 || len(ps.Accepted) != 0 {
				t.Fatalf("it counts as a try: %+v", ps)
			}
			if len(*acted) != 1 || (*acted)[0].By != store.CaseByOperator || (*acted)[0].Action != "retry" || (*acted)[0].Actor != "" {
				t.Fatalf("the case has the operator only: %+v", *acted)
			}
		})
	}
}

func TestWaitsForOwner(t *testing.T) {
	e := newAnswerEnv(t)
	st, pilot := e.task(specTaskName), e.pilot()
	tasks := map[int64]*aiv1.AgentTask{1: e.implTaskOf(1)}
	tried := func(n int, a aiv1.PilotAction) func(*aiv1.AgentTask) {
		return func(c *aiv1.AgentTask) {
			key := problemOf(a, aiv1.PilotProposal{}, st, tasks)
			c.Status.Pilot.Tries = map[string]aiv1.PilotTries{key: {}}
			for range n {
				c.Status.Pilot.Tries[key] = addTry(c.Status.Pilot.Tries[key], a, time.Now())
			}
		}
	}
	tool := func(name string) func(*aiv1.Prompt) {
		return func(p *aiv1.Prompt) { p.Options[0].Actions[0].Tool = name }
	}
	kind := func(k aiv1.PromptKind) func(*aiv1.Prompt) { return func(p *aiv1.Prompt) { p.Source.Kind = k } }
	out := func(iid int64, state aiv1.AutopilotItemState) func(*aiv1.AutopilotStatus) {
		return func(ap *aiv1.AutopilotStatus) { ap.Items = []aiv1.AutopilotItem{{IID: iid, State: state}} }
	}
	for name, tc := range map[string]struct {
		prompt func(*aiv1.Prompt)
		holder func(*aiv1.AutopilotStatus)
		coord  func(*aiv1.AgentTask)
		spec   func(*aiv1.PilotSpec)
		want   string
	}{
		"assessment":        {},
		"main health":       {prompt: kind(aiv1.PromptMainHealth)},
		"proposal":          {prompt: kind(aiv1.PromptProposal)},
		"budget":            {prompt: kind(aiv1.PromptBudget), want: "an owner's"},
		"revisit":           {prompt: kind(aiv1.PromptRevisit), want: "an owner's"},
		"companion missing": {prompt: kind(aiv1.PromptCompanionMissing), want: "an owner's"},
		"tries used":        {prompt: func(p *aiv1.Prompt) { p.TriesUsed = true }, want: "used up"},
		"chat proposal": {prompt: func(p *aiv1.Prompt) { p.Source.Kind, p.Source.Key = aiv1.PromptProposal, "chat/31" },
			want: "Desk chat"},
		"nothing to do recommended": {prompt: func(p *aiv1.Prompt) { p.Options[0].Recommended, p.Options[1].Recommended = false, true }, want: "no action"},
		"one action is not safe": {prompt: func(p *aiv1.Prompt) {
			p.Options[0].Actions = append(p.Options[0].Actions, aiv1.PilotAction{Tool: "skip", IssueIID: 2})
		}, want: "an owner's to choose"},
		"skip":          {prompt: tool("skip"), want: "an owner's to choose"},
		"raise budget":  {prompt: tool("raiseBudget"), want: "an owner's to choose"},
		"spec edit":     {prompt: tool("editSpec"), want: "an owner's to choose"},
		"tier":          {prompt: tool("setTier"), want: "an owner's to choose"},
		"mark done":     {prompt: tool("markDone"), want: "an owner's to choose"},
		"a fix by hand": {prompt: func(p *aiv1.Prompt) { p.Options[0].Actions, p.Options[0].Steps = nil, "Raise the limit." }, want: "recommends no action"},
		"start anyway":  {prompt: tool("startAnyway"), want: "an owner's to choose"},
		"edit an issue": {prompt: tool("editIssue"), want: "an owner's to choose"},
		"an issue that others wait for": {prompt: func(p *aiv1.Prompt) {
			p.Options[0].Actions[0] = aiv1.PilotAction{Tool: "openIssue", Title: "x", Blocks: []int64{2}}
		}, want: "an owner's to choose"},
		"owner's words": {prompt: func(p *aiv1.Prompt) { p.Options[0].Actions[0].Owner = "alice" },
			want: "an owner's to choose"},
		"skipped issue":            {holder: out(1, aiv1.AutopilotItemSkipped), want: "skipped"},
		"issue that left":          {holder: out(1, aiv1.AutopilotItemLeft), want: "skipped"},
		"another issue is skipped": {holder: out(2, aiv1.AutopilotItemSkipped)},
		"skipped main-red fix": {holder: func(ap *aiv1.AutopilotStatus) {
			ap.MainRedFix = &aiv1.AutopilotItem{IID: 1, State: aiv1.AutopilotItemSkipped}
		}, want: "skipped"},
		"resume of a running milestone": {prompt: tool("resume"), want: "is not held"},
		"the same retry again":          {coord: tried(1, aiv1.PilotAction{Tool: "retry", IssueIID: 1})},
		"no tries left":                 {coord: tried(3, aiv1.PilotAction{Tool: "rebase", IssueIID: 1}), want: "no tries left"},
		"refinement waits": {coord: func(c *aiv1.AgentTask) { c.Spec.Source.PromptRefines = []aiv1.PromptRefine{{Prompt: "Q1"}} },
			want: "in words"},
		"option from an answer": {prompt: func(p *aiv1.Prompt) { p.Options = append(p.Options, aiv1.PromptOption{ID: "C", FromAnswer: true}) },
			want: "in words"},
		"answered in words, no option came of it": {prompt: func(p *aiv1.Prompt) { p.AnsweredInWords = true }, want: "in words"},
		"stopped": {coord: func(c *aiv1.AgentTask) {
			c.Status.Pilot.AutonomyOverride = &aiv1.PilotAutonomyOverride{Autonomy: aiv1.PilotPropose}
		}, want: "no pilot manages"},
		"propose": {spec: func(s *aiv1.PilotSpec) { s.Autonomy = aiv1.PilotPropose }, want: "no pilot manages"},
		"off":     {spec: func(s *aiv1.PilotSpec) { s.AnswerAfter = &metav1.Duration{} }, want: "answerAfter"},
	} {
		p, c, spec := stuckPrompt(), pilot.DeepCopy(), e.project().Spec.WithDefaults()
		p.ID = "Q1"
		if c.Status.Pilot == nil {
			c.Status.Pilot = &aiv1.PilotStatus{}
		}
		if tc.prompt != nil {
			tc.prompt(&p)
		}
		st := st.DeepCopy()
		if tc.holder != nil {
			tc.holder(st.Status.Autopilot)
		}
		if tc.coord != nil {
			tc.coord(c)
		}
		if tc.spec != nil {
			tc.spec(&spec.Pilot)
		}
		if got := waitsForOwner(spec, st, c, tasks, p); (got == "") != (tc.want == "") || !strings.Contains(got, tc.want) {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
	if got := waitsForOwner(e.project().Spec.WithDefaults(), st, nil, nil, stuckPrompt()); got != "no pilot manages" {
		t.Errorf("without a pilot: %q", got)
	}
}

// "/pilot stop" takes an announcement back, "/pilot go" announces it anew.
func TestPilotStopAndGoOfATimedPrompt(t *testing.T) {
	e := newAnswerEnv(t)
	pass := timedClock(e)
	st := e.task(specTaskName)
	tracking := e.autopilot().TrackingIssueIID
	e.addPrompt(st, st, stuckPrompt())
	e.reconcile()
	runs := e.implTaskOf(1).Spec.RunRequest
	pass(2 * time.Hour)
	e.gl.AddNote(tracking, alice, "/pilot stop") // in the very poll it is due
	e.reconcile()
	pass(time.Hour)
	e.reconcile()
	if p := e.prompt(specTaskName, "Q1"); p.State != aiv1.PromptOpen || p.AnswerAt != nil || e.implTaskOf(1).Spec.RunRequest != runs {
		t.Fatalf("stopped: %+v", p)
	}
	e.gl.AddNote(tracking, alice, "/pilot go")
	e.reconcile()
	if p := e.prompt(specTaskName, "Q1"); p.State != aiv1.PromptOpen || p.AnswerAt == nil || p.AnswerAt.Sub(e.r.now()) != 2*time.Hour {
		t.Fatalf("announced for the full time again: %+v", p)
	}
	pass(2 * time.Hour)
	e.reconcile()
	if p := e.prompt(specTaskName, "Q1"); p.State != aiv1.PromptAnswered || e.implTaskOf(1).Spec.RunRequest != runs+1 {
		t.Fatalf("answered: %+v", p)
	}
}

func TestOwnersAnswerToATimedPromptWins(t *testing.T) {
	e := newAnswerEnv(t)
	pass, acted := timedClock(e), recordActed(e)
	st := e.task(specTaskName)
	e.addPrompt(st, st, stuckPrompt())
	e.reconcile()
	runs := e.implTaskOf(1).Spec.RunRequest
	pass(2 * time.Hour)
	e.deskCommand(301, "alice@example.com", answerBody("Q1", "A"))
	e.reconcile()
	if p := e.prompt(specTaskName, "Q1"); p.Answer == nil || p.Answer.By != "alice" || p.ClosedBy != aiv1.ResolvedByOwner || e.implTaskOf(1).Spec.RunRequest != runs+1 {
		t.Fatalf("the owner's, run once: %+v", p)
	}
	if len(*acted) != 1 || (*acted)[0].By != store.CaseByOwner {
		t.Fatalf("the case is the owner's: %+v", *acted)
	}
}

// A prompt of the queue closes with its cause: nothing is taken on a head that
// is gone.
func TestQueuePromptClosesWithItsCause(t *testing.T) {
	e, _ := newQueuePilotEnv(t)
	pass := timedClock(e)
	p := stuckPrompt()
	p.Source.Key, p.Source.IssueIID, p.Options[0].Actions[0].IssueIID = "event/stuck/350/sha1@1", 350, 350
	e.patchStatus(e.taskOf(350), func(s *aiv1.AgentTaskStatus) { s.Run.PushedSHA = "sha1" })
	st := e.queue()
	e.addPrompt(st, st, p)
	e.reconcile()
	runs := e.implTaskOf(350).Spec.RunRequest
	e.patchStatus(e.taskOf(350), func(s *aiv1.AgentTaskStatus) { s.Run.PushedSHA = "sha2" })
	pass(2 * time.Hour)
	e.reconcile()
	if q := e.prompt(st.Name, "Q1"); q.State != aiv1.PromptSuperseded || e.implTaskOf(350).Spec.RunRequest != runs {
		t.Fatalf("superseded, nothing run: %+v", q)
	}
}

// An option that does not apply at the time leaves the prompt open and hands its
// problem over to the owners, whose answer it is from then on; a proposal that expires before is not announced.
func TestTimedPromptThatCannotBeAnswered(t *testing.T) {
	e := newAnswerEnv(t)
	pass := timedClock(e)
	e.flakyIssue(40, 1) // failed once: only an owner hands it over
	st := e.task(specTaskName)
	e.addPrompt(st, st, flakyPrompt())
	e.reconcile()
	pass(2 * time.Hour)
	e.reconcile()
	due := e.r.now()
	want := func(what string) {
		t.Helper()
		if p := e.prompt(specTaskName, "Q1"); p.State != aiv1.PromptOpen || p.AnswerAt == nil || !p.AnswerAt.Time.Equal(due) || !p.AnswerLapsed {
			t.Fatalf("%s: open, with the time that passed: %+v", what, p)
		}
		if p := e.problemOn(specTaskName, 0); p.HandedOverFor != aiv1.HandOverOwnersChoice || p.HandedOverAt == nil || !p.HandedOverAt.Time.Equal(due) {
			t.Fatalf("%s: handed over at once: %+v", what, p)
		}
	}
	want("due")
	e.flakyAgain(40, 950) // the action applies now, but the owners were asked
	pass(3 * time.Hour)
	e.reconcile()
	want("later")
	coord := e.pilot()
	for _, tr := range pilotTries(&coord) {
		if tr.Count != 0 {
			t.Fatalf("no try is counted: %+v", tr)
		}
	}

	e.patchProject(func(p *aiv1.AgentProject) { p.Spec.Pilot.AnswerAfter = &metav1.Duration{} })
	p := stuckPrompt()
	p.Source.Kind, p.Source.Key = aiv1.PromptProposal, "note/9"
	st = e.task(specTaskName)
	e.addPrompt(st, st, p)
	pass(23 * time.Hour)
	e.patchProject(func(p *aiv1.AgentProject) { p.Spec.Pilot.AnswerAfter = nil })
	e.reconcile()
	if p := e.prompt(specTaskName, "Q2"); p.State != aiv1.PromptOpen || p.AnswerAt != nil {
		t.Fatalf("it expires in an hour, so nothing is announced: %+v", p)
	}
}

// A lapsed answer stays an owner's: neither their action on the problem nor
// one that applies again brings it back.
func TestLapsedAnswerIsNotTakenAfterAnOwnerActed(t *testing.T) {
	e := newAnswerEnv(t)
	pass := timedClock(e)
	e.flakyIssue(40, 1)
	st := e.task(specTaskName)
	e.addPrompt(st, st, flakyPrompt())
	e.reconcile()
	pass(2 * time.Hour)
	e.reconcile()
	e.wantHandOver("it did not apply", specTaskName, 0, aiv1.HandOverOwnersChoice)
	e.flakyAgain(40, 950) // it applies now
	e.gl.AddNote(e.autopilot().TrackingIssueIID, alice, "/agent pause")
	pass(time.Minute)
	e.reconcile()
	e.gl.AddNote(e.autopilot().TrackingIssueIID, alice, "/agent resume")
	for range 3 {
		pass(time.Hour)
		e.reconcile()
	}
	e.r.noteOwnerActed(e.ctx, e.task(specTaskName), 0)
	e.wantHandOver("an owner acted", specTaskName, 0, "")
	pass(time.Minute)
	e.reconcile()
	e.wantHandOver("the poll after", specTaskName, 0, "")
	if p := e.prompt(specTaskName, "Q1"); p.State != aiv1.PromptOpen || !p.AnswerLapsed || e.gl.Issues[40].Milestone != nil {
		t.Fatalf("nothing runs, the prompt stays open: %+v", p)
	}
	if n := promptNotes(e, e.autopilot().TrackingIssueIID); len(n) == 0 || strings.Contains(n[0].Body, "Unless an owner answers first") {
		t.Fatalf("the comment announces nothing any more: %+v", n)
	}
	if r := e.deskCommand(301, "alice@example.com", answerBody("Q1", "A")); !strings.HasPrefix(r, "Q1 answered") {
		t.Fatalf("an owner still can: %q", r)
	}
}

// GitLab not answering is no refusal: the answer is taken once it does, or
// lapses after takeGrace.
func TestTimedAnswerWaitsForGitLab(t *testing.T) {
	start := func(t *testing.T) (*projectEnv, func(time.Duration)) {
		e := newAnswerEnv(t)
		pass := timedClock(e)
		e.flakyIssue(40, 2)
		st := e.task(specTaskName)
		e.addPrompt(st, st, flakyPrompt())
		e.reconcile()
		e.gl.ListNoteErrors = map[int64]error{40: &gitlab.Error{StatusCode: 502}}
		pass(2 * time.Hour)
		e.reconcile()
		if p := e.prompt(specTaskName, "Q1"); p.State != aiv1.PromptOpen || p.AnswerLapsed {
			t.Fatalf("tried again later: %+v", p)
		}
		e.wantHandOver("not yet", specTaskName, 0, "")
		return e, pass
	}
	t.Run("it answers", func(t *testing.T) {
		e, pass := start(t)
		e.gl.ListNoteErrors = nil
		pass(time.Minute)
		e.reconcile()
		if p := e.prompt(specTaskName, "Q1"); p.State != aiv1.PromptAnswered || p.Answer.Via != aiv1.AnsweredViaTimeout {
			t.Fatalf("taken: %+v", p)
		}
	})
	t.Run("it does not", func(t *testing.T) {
		e, pass := start(t)
		pass(takeGrace)
		e.reconcile()
		e.wantHandOver("after the grace", specTaskName, 0, aiv1.HandOverOwnersChoice)
		e.gl.ListNoteErrors = nil
		pass(time.Minute)
		e.reconcile()
		if p := e.prompt(specTaskName, "Q1"); p.State != aiv1.PromptOpen || !p.AnswerLapsed {
			t.Fatalf("the owners were asked: %+v", p)
		}
	})
}

// The clock can pass the time between the step that takes answers and the end
// of the poll: the next poll takes it, for a question as for a prompt.
func TestAnswerDueAtTheEndOfAPollIsNotLost(t *testing.T) {
	e, _ := newLooseRunEnv(t, 0)
	e.reconcile()
	pass := timedClock(e)
	e.gl.SetLabels(350, "agent::needs-input") // as the runner does
	e.ask(350, recommendedDraft("keep the old API?"))
	e.reconcile()
	sync := func() {
		t.Helper()
		qt, pilot := e.queue(), e.queuePilot()
		if err := e.r.syncProblems(e.ctx, e.r.newProblemRecord(e.project().Spec.WithDefaults(), nil, qt, pilot, map[int64]*aiv1.AgentTask{350: e.implTaskOf(350)}, nil)); err != nil {
			t.Fatal(err)
		}
	}
	pass(2 * time.Hour)
	sync()
	e.wantHandOver("due", queueTaskName, 350, "")
	pass(takeGrace)
	sync()
	e.wantHandOver("no poll took it", queueTaskName, 350, aiv1.HandOverOwnersChoice)
	runs := e.implTaskOf(350).Spec.RunRequest
	e.reconcile()
	if q := e.implTaskOf(350).Status.Prompts[0]; q.State != aiv1.PromptOpen || !q.AnswerLapsed || e.implTaskOf(350).Spec.RunRequest != runs {
		t.Fatalf("the question is an owner's: %+v", q)
	}
}

func TestReadFailed(t *testing.T) {
	for want, errs := range map[bool][]error{
		true:  {fmt.Errorf("getting: %w", &gitlab.Error{StatusCode: 502}), &gitlab.PacedError{}, fmt.Errorf("x: %w", context.DeadlineExceeded), context.Canceled},
		false: {fmt.Errorf("getting: %w", &gitlab.Error{StatusCode: 404}), errors.New("#40 is closed")},
	} {
		for _, err := range errs {
			if readFailed(err) != want {
				t.Errorf("%v: want %v", err, want)
			}
		}
	}
}

// The try of a taken answer that fails without effect is given back.
func TestTimedAnswerThatFailsGivesItsTryBack(t *testing.T) {
	e := newAnswerEnv(t)
	project := e.project()
	st := e.task(specTaskName)
	p := stuckPrompt()
	p.Options[0].Actions = []aiv1.PilotAction{{Tool: "rebase", IssueIID: 1}}
	e.patchStatus(specTaskName, func(s *aiv1.AgentTaskStatus) {
		s.Pilot.Commands = nil
		for i := range maxPilotCommands { // no room for another command
			s.Pilot.Commands = append(s.Pilot.Commands, aiv1.PilotCommand{Seq: int64(1000 + i), Action: aiv1.PilotAction{Tool: "unknown"}})
		}
	})
	coord := e.pilot()
	accepted := aiv1.PilotProposal{Prompt: "Q1", Actions: p.Options[0].Actions, State: "x"}
	spec := project.Spec.WithDefaults()
	tasks := map[int64]*aiv1.AgentTask{1: e.implTaskOf(1)}
	e.patchStatus(coord.Name, func(s *aiv1.AgentTaskStatus) {
		if s.Pilot == nil {
			s.Pilot = &aiv1.PilotStatus{}
		}
		accepted.Problems, s.Pilot.Tries, _ = ownTries(spec, st, tasks, nil, accepted, e.r.now())
		s.Pilot.Accepted = []aiv1.PilotProposal{accepted}
	})
	coord = e.pilot()
	if err := e.r.runAccepted(e.ctx, e.gl, &project, spec, e.task(specTaskName), &coord, nil, 0); err != nil {
		t.Fatal(err)
	}
	if tr := e.pilot().Status.Pilot.Tries[accepted.Problems[0]]; tr.Count != 0 || len(tr.Actions) != 0 {
		t.Fatalf("given back: %+v", tr)
	}
}

func TestNotWorkedOn(t *testing.T) {
	holder := func(state aiv1.AutopilotItemState, autopilot bool) *aiv1.AgentTask {
		return &aiv1.AgentTask{Name: "shop-queue", Spec: aiv1.AgentTaskSpec{Type: aiv1.TaskTypeQueue, Autopilot: autopilot},
			Status: aiv1.AgentTaskStatus{Autopilot: &aiv1.AutopilotStatus{Items: []aiv1.AutopilotItem{{IID: 1, State: state}}}}}
	}
	inMilestone, loose := gitlab.Issue{IID: 1, Milestone: &gitlab.Milestone{IID: 3}}, gitlab.Issue{IID: 1}
	for name, tc := range map[string]struct {
		st    *aiv1.AgentTask
		is    gitlab.Issue
		red   bool
		waits bool
	}{
		"active":                         {st: holder(active, true), is: inMilestone},
		"pending on autopilot":           {st: holder(pending, true), is: inMilestone, waits: true},
		"pending, autopilot off":         {st: holder(pending, false), is: inMilestone},
		"skipped, autopilot off":         {st: holder(aiv1.AutopilotItemSkipped, false), is: inMilestone, waits: true},
		"another issue":                  {st: holder(aiv1.AutopilotItemSkipped, true), is: gitlab.Issue{IID: 2, Milestone: inMilestone.Milestone}},
		"never on autopilot":             {st: &aiv1.AgentTask{}, is: inMilestone},
		"no milestone, no queue":         {is: loose},
		"the skipped main-red fix":       {st: holder(aiv1.AutopilotItemSkipped, true), is: loose, red: true, waits: true},
		"skipped in an unrelated branch": {st: holder(aiv1.AutopilotItemSkipped, true), is: loose},
	} {
		p := &projectPoll{project: testProject(), byMilestone: map[int64]*aiv1.AgentTask{3: tc.st}, lane: tc.st}
		if tc.red {
			p.mainRed = 1
			fix := tc.st.Status.Autopilot.Items[0]
			tc.st.Status.Autopilot.Items, tc.st.Status.Autopilot.MainRedFix = nil, &fix
		}
		if got := p.notWorkedOn(tc.is); (got != "") != tc.waits {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// An owner's words keep the prompt for the owners, also when the pilot made no
// option of them.
func TestPromptAnsweredInWordsWaits(t *testing.T) {
	for name, res := range map[string]*aiv1.PromptRefinement{
		"follow-up question": {FollowUp: "Which branch?"},
		"error":              {Error: "the budget is used up"},
		"no actions":         {Option: pilotOption("wait")},
		"run without answer": nil,
	} {
		t.Run(name, func(t *testing.T) {
			e := newAnswerEnv(t)
			pass := timedClock(e)
			st := e.task(specTaskName)
			p := stuckPrompt()
			p.AllowFreeText = true
			e.addPrompt(st, st, p)
			e.reconcile()
			if e.prompt(specTaskName, "Q1").AnswerAt == nil {
				t.Fatal("announced before the owner writes")
			}
			runs := e.implTaskOf(1).Spec.RunRequest
			e.deskText(301, "alice@example.com", textBody("Q1", "don't retry, the branch is wrong"))
			if p := e.problemOn(specTaskName, 0); p.OwnerActedAt == nil || p.HandedOverAt != nil {
				t.Fatalf("their words are an owner's action: %+v", p)
			}
			if res != nil {
				e.refine(301, *res)
			} else {
				e.patchStatus(pilotTaskName, func(s *aiv1.AgentTaskStatus) { s.Run.ObservedRunRequest = e.pilot().Spec.RunRequest })
				e.reconcile()
			}
			if n := len(e.pilot().Spec.Source.PromptRefines); n != 0 {
				t.Fatalf("the refinement is used: %d left", n)
			}
			for range 3 {
				pass(2 * time.Hour)
				e.reconcile()
			}
			if p := e.prompt(specTaskName, "Q1"); p.State != aiv1.PromptOpen || p.AnswerAt != nil || e.implTaskOf(1).Spec.RunRequest != runs {
				t.Fatalf("it waits for the owner: %+v", p)
			}
		})
	}
}
