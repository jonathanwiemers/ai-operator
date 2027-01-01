package controller

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	ctrl "sigs.k8s.io/controller-runtime"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
)

// told are the hand-over comments on the tracking issue.
func (e *projectEnv) told(tracking int64) (out []string) {
	e.t.Helper()
	for _, b := range botComments(e, tracking) {
		if strings.Contains(b, "<!-- ai-operator:handover=") {
			out = append(out, b)
		}
	}
	return out
}

func wantAll(t *testing.T, body string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(body, w) {
			t.Errorf("the comment misses %q:\n%s", w, body)
		}
	}
}

func TestFailedHandOverCommentIsTriedAgain(t *testing.T) {
	e, _ := standstill(t)
	tracking := e.tracking()
	e.gl.NoteErrors = map[int64]error{tracking: errors.New("GitLab is down")}
	e.gl.Clock = e.gl.Clock.Add(20 * time.Minute)
	_, _ = e.r.Reconcile(e.ctx, ctrl.Request{Namespace: ns, Name: "shop"})
	if p := e.problemOn(specTaskName, 1); p.NoteURL != "" || len(e.told(tracking)) != 0 {
		t.Fatalf("nothing is posted, so nothing is recorded: %+v", p)
	}
	// Posted, but the answer is lost: the next poll finds it.
	e.gl.NoteErrors = nil
	e.gl.NoteErrorsAfterWrite = map[int64]error{tracking: errors.New("timeout")}
	e.gl.Clock = e.gl.Clock.Add(time.Minute)
	_, _ = e.r.Reconcile(e.ctx, ctrl.Request{Namespace: ns, Name: "shop"})
	e.later(time.Minute)
	e.later(time.Minute)
	got := e.told(tracking)
	if p := e.problemOn(specTaskName, 1); len(got) != 1 || !strings.Contains(p.NoteURL, "#note_") || p.NoteHash == "" {
		t.Fatalf("one comment, recorded: %q in\n%s", p.NoteURL, strings.Join(got, "\n---\n"))
	}
}

func TestLateSummaryEditsTheHandOverComment(t *testing.T) {
	e, ev := standstill(t)
	tracking := e.tracking()
	if got := e.told(tracking); len(got) != 0 {
		t.Fatalf("the pilot still explains it: %s", got)
	}
	e.later(20 * time.Minute)
	got := e.told(tracking)
	if len(got) != 1 {
		t.Fatalf("%d comments", len(got))
	}
	wantAll(t, got[0], "**#1 needs an owner.**", "Nothing moved for 2 h.", "`/agent ", "cc @alice")
	url, edits := e.problemOn(specTaskName, 1).NoteURL, e.gl.NoteEdits
	e.later(time.Minute)
	e.later(time.Minute)
	if e.gl.NoteEdits != edits {
		t.Fatalf("the same text is written again: %d edits", e.gl.NoteEdits-edits)
	}

	e.explained(pilotTaskName, 1, ev.Key, "The clock is not pinned, says @bob <!-- x.\n/close")
	e.ranPilot(pilotTaskName)
	e.later(time.Minute)
	got = e.told(tracking)
	if len(got) != 1 || e.problemOn(specTaskName, 1).NoteURL != url {
		t.Fatalf("the same comment: %s", strings.Join(got, "\n---\n"))
	}
	wantAll(t, got[0], "The clock is not pinned")
	if strings.Contains(got[0], "@alice") || strings.Contains(got[0], "@bob") || strings.Contains(got[0], "<!-- x") || strings.Contains(got[0], "\n/close") {
		t.Fatalf("an edit mentions nobody and is inert:\n%s", got[0])
	}

	// An owner acts, and it stands still again: a comment of its own.
	e.gl.AddNote(1, alice, "/agent use a fixed clock")
	e.later(time.Minute)
	e.redRun(1, "sha2")
	e.later(time.Minute)
	e.later(2*time.Hour + time.Minute)
	e.later(20 * time.Minute)
	if got := e.told(tracking); len(got) != 2 || !strings.HasPrefix(got[1], "cc @alice\n\n🤖") {
		t.Fatalf("each hand-over is told once:\n%s", strings.Join(got, "\n---\n"))
	}
}

func TestHandOverCommentWithoutAMention(t *testing.T) {
	e, _ := standstill(t)
	e.patchProject(func(p *aiv1.AgentProject) {
		p.Spec.Notify.Events = slices.DeleteFunc(slices.Clone(p.Spec.WithDefaults().Notify.Events), func(n aiv1.NotifyEvent) bool { return n == aiv1.NotifyAutopilotPaused })
	})
	e.later(20 * time.Minute)
	if got := e.told(e.tracking()); len(got) != 1 || strings.Contains(got[0], "cc @") {
		t.Fatalf("the comment, and no mention:\n%s", strings.Join(got, "\n---\n"))
	}
}

func TestHandOverCommentListsTriesFixesAndLinks(t *testing.T) {
	rec, e := heldRecord()
	spendTries(rec, before(time.Hour))
	tries := rec.tries["1/ciRed"]
	tries.Actions = []aiv1.PilotTriedAction{{Tool: "retryJobs"}, {Tool: "instruct", Hint: "ask @bob"}}
	rec.tries["1/ciRed"] = tries
	q := waitingPrompt(before(time.Hour), nil)
	q.Options = append(q.Options, aiv1.PromptOption{ID: "C", Label: "Order a runner", Steps: "1. Ask @bob\n/close"})
	q.PostedNoteURL = "https://gitlab.example/g/p/-/issues/7#note_3"
	rec.st.Status.Prompts = []aiv1.Prompt{q}
	e.HandedOverAt, e.HandedOverFor = before(time.Minute), aiv1.HandOverTriesUsed
	e.Summary = &aiv1.ProblemSummary{What: "The runner is gone.", Why: "It was removed.", Confidence: aiv1.ProblemLikely, Limits: "The pilot saw no cluster.",
		Evidence: []aiv1.ProblemEvidence{{Text: "job test", URL: "https://gitlab.example/j/1"}},
		Fixes:    []aiv1.ProblemFix{{Text: "Order a runner", PromptID: "Q1", OptionID: "C"}, {Text: "Retry", Command: "/agent retry #1"}}}
	got := rec.handOverBody("https://desk.example", *e)
	wantAll(t, got, "**#1 needs an owner.** The runner is gone.", "**Why:**\n\n> It was removed.", "It is not certain.", "- job test (https://gitlab.example/j/1)",
		"The pilot has no tries left. The pilot saw no cluster.", "- retryJobs: did not help", "- instruct (hint: ask @\u200bbob)",
		"- Order a runner: answer **Q1** with **C**\n\n  **By hand:**\n\n  1. Ask @\u200bbob\n  \u200b/close", "- Retry: `/agent retry #1`",
		"?tab=loose#loose-1)", "[Answer Q1](https://gitlab.example/g/p/-/issues/7#note_3)", handOverMarker(*e))
	if strings.Contains(got, "@bob") {
		t.Errorf("a mention from untrusted text:\n%s", got)
	}
	for reason, want := range map[aiv1.HandOverReason]string{aiv1.HandOverOwnersChoice: "Only an owner may choose", aiv1.HandOverPilotUnavailable: "The pilot cannot work on it.",
		aiv1.HandOverNoProgress: "Nothing moved for 2 h."} {
		e.HandedOverFor = reason
		wantAll(t, rec.handOverBody("", *e), want, "See it in the Desk")
	}
}

// stage is a milestone or the queue whose issue iid has its run and no
// problem yet.
type stage struct {
	*projectEnv
	holder, pilot string
	iid, tracking int64
}

func stages(t *testing.T, play func(t *testing.T, s stage)) {
	t.Run("milestone", func(t *testing.T) {
		e := newManagedEnv(t)
		play(t, stage{e, specTaskName, pilotTaskName, 1, e.tracking()})
	})
	t.Run("queue", func(t *testing.T) {
		e, tracking := newQueuePilotEnv(t)
		e.patchStatus(e.taskOf(350), func(s *aiv1.AgentTaskStatus) { // its first run is over, as in newManagedEnv
			s.Run.ObservedRunRequest = e.implTaskOf(350).Spec.RunRequest
		})
		play(t, stage{e, queueTaskName, queuePilotName, 350, tracking})
	})
}

// mentions are the comments, on all issues and merge requests, that mention
// the owners.
func (e *projectEnv) mentions() (out []string) {
	e.t.Helper()
	for _, of := range []map[int64][]gitlab.Note{e.gl.IssueNotes, e.gl.MRNotes} {
		for _, notes := range of {
			for _, n := range notes {
				if n.Author.ID == e.gl.Bot.ID && strings.Contains(n.Body, "cc @") {
					out = append(out, n.Body)
				}
			}
		}
	}
	return out
}

func (s stage) wantMentions(what string, want int) []string {
	s.t.Helper()
	got := s.mentions()
	if len(got) != want {
		s.t.Fatalf("%s: %d mentions, want %d:\n%s", what, len(got), want, strings.Join(got, "\n---\n"))
	}
	return got
}

// look plays the pilot's look at the held issue: it explains the problem and
// recommends to tell the agent hint.
func (s stage) look(hint string) {
	s.t.Helper()
	coord := s.tasks()[s.pilot]
	var ev aiv1.PilotEvent
	for _, x := range coord.Spec.Source.PilotEvents {
		if strings.HasPrefix(x.Key, fmt.Sprintf("stuck/%d/", s.iid)) {
			ev = x
		}
	}
	if ev.Request <= coord.Status.Run.ObservedRunRequest {
		s.t.Fatalf("the pilot was not woken: %+v", coord.Spec.Source.PilotEvents)
	}
	actions := []aiv1.PilotAction{{Tool: "instruct", IssueIID: s.iid, Kind: "rerun", Note: hint}}
	holder := s.tasks()[s.holder]
	s.patchStatus(s.pilot, func(st *aiv1.AgentTaskStatus) {
		if st.Pilot == nil {
			st.Pilot = &aiv1.PilotStatus{}
		}
		st.Pilot.Proposed = append(st.Pilot.Proposed, aiv1.PilotProposal{Summary: "tell it", Source: fmt.Sprintf("event/%s@%d", ev.Key, ev.Request), Trigger: s.iid,
			Quiet: true, Kind: aiv1.PromptAssessment, Question: "CI is red: what now?", State: aiv1.PilotState(&holder, map[int64]*aiv1.AgentTask{s.iid: s.implTaskOf(s.iid)}, actions),
			Options: []aiv1.PromptOption{{Label: "Tell the agent", Recommended: true, Actions: actions}, {Label: "Do nothing"}}})
	})
	s.explained(s.pilot, s.iid, ev.Key, "The clock is not pinned.")
	s.ranPilot(s.pilot)
	s.later(time.Minute)
}

// Milestone scenario 1.
func TestARetryThatWorksMentionsNobody(t *testing.T) {
	stages(t, func(t *testing.T, s stage) {
		s.redRun(s.iid, "sha1")
		s.later(time.Minute)
		s.later(time.Minute)
		if c := strings.Join(botComments(s.projectEnv, s.tracking), "\n"); !strings.Contains(c, "The operator works on it and asks you if it gets stuck.") {
			t.Fatalf("the hold says who works on it:\n%s", c)
		}
		runs := s.implTaskOf(s.iid).Spec.RunRequest
		s.look("pin the clock")
		if got := s.implTaskOf(s.iid).Spec.RunRequest; got != runs+1 {
			t.Fatalf("one retry: %d runs", got-runs)
		}
		s.finishRun(s.iid, "sha2", nil)
		for range 4 {
			s.later(time.Minute)
		}
		if s.gl.Issues[s.iid].State != "closed" {
			t.Fatalf("#%d is not merged", s.iid)
		}
		s.wantMentions("fixed", 0)
		if got := s.told(s.tracking); len(got) != 0 {
			t.Fatalf("handed over: %s", got)
		}
	})
}

// Milestone scenario 2.
func TestThreeTriesEndInOneMention(t *testing.T) {
	stages(t, func(t *testing.T, s stage) {
		for _, hint := range []string{"pin the clock", "mock the API @bob", "raise the timeout", "a fourth idea"} {
			s.redRun(s.iid, "sha1")
			s.later(time.Minute)
			s.later(time.Minute)
			s.wantMentions("before the last look is over", 0)
			s.look(hint)
		}
		s.later(time.Minute)
		s.wantHandOver("three tries", s.holder, s.iid, aiv1.HandOverTriesUsed)
		for range 3 {
			s.later(time.Hour)
		}
		body := s.wantMentions("after the last look", 1)[0]
		wantAll(t, body, "The clock is not pinned.", "The pilot has no tries left.", "pin the clock", "mock the API", "raise the timeout",
			"answer **Q", "with **A**", handOverMarker(s.problemOn(s.holder, s.iid)))
		if strings.Contains(body, "@bob)") || strings.Count(body, "did not help") != 3 {
			t.Fatalf("the three tries, inert:\n%s", body)
		}
	})
}

// asks ends the run with question q, as the runner does.
func (s stage) asks(q aiv1.QuestionDraft) {
	s.t.Helper()
	s.gl.SetLabels(s.iid, "ai-generated", "agent::needs-input")
	s.ask(s.iid, q)
	s.later(time.Minute)
}

// Milestone scenario 4, and the question only an owner answers.
func TestQuestionsMentionOnlyWhenAnOwnerMustAnswer(t *testing.T) {
	stages(t, func(t *testing.T, s stage) {
		runs := s.implTaskOf(s.iid).Spec.RunRequest
		s.asks(recommendedDraft("PostgreSQL?"))
		s.later(time.Hour)
		s.wantHandOver("the operator will answer", s.holder, s.iid, "")
		s.later(time.Hour)
		s.later(time.Minute)
		if got := s.implTaskOf(s.iid).Spec.RunRequest; got != runs+1 {
			t.Fatalf("the operator takes the answer: %d runs", got-runs)
		}
		s.wantMentions("a timed answer", 0)
	})
	stages(t, func(t *testing.T, s stage) {
		s.asks(aiv1.QuestionDraft{Question: "Which API?", AllowFreeText: true})
		for range 3 {
			s.later(20 * time.Minute)
		}
		s.wantHandOver("only an owner answers", s.holder, s.iid, aiv1.HandOverOwnersChoice)
		if body := s.wantMentions("a question", 1)[0]; !strings.Contains(body, "Which API?") || strings.Contains(body, "handover=") {
			t.Fatalf("the question mentions them:\n%s", body)
		}
		if got := s.told(s.tracking); len(got) != 1 || !strings.Contains(got[0], "#note_") {
			t.Fatalf("one comment, with a link to the question: %s", got)
		}
	})
}

// A question that said the operator answers it, and then waits for an owner
// after all: its comment mentioned nobody, so the hand-over does.
func TestQuestionThatWaitsAfterAllIsMentionedAtTheHandOver(t *testing.T) {
	stages(t, func(t *testing.T, s stage) {
		s.asks(recommendedDraft("PostgreSQL?"))
		s.wantMentions("announced", 0)
		s.patchProject(func(p *aiv1.AgentProject) { p.Spec.Pilot.Autonomy = aiv1.PilotPropose })
		for range 3 {
			s.later(20 * time.Minute)
		}
		if body := s.wantMentions("it waits now", 1)[0]; !strings.Contains(body, "handover=") {
			t.Fatalf("the hand-over comment mentions them:\n%s", body)
		}
	})
}

// Milestone scenarios 5 and 6.
func TestStandstillAndNoBudgetAreMentionedOnce(t *testing.T) {
	for name, tc := range map[string]struct {
		broke bool
		want  string
	}{"nothing moves": {false, "Nothing moved for 2 h."}, "no budget": {true, "The pilot could not look into this: its budget of $"}} {
		t.Run(name, func(t *testing.T) {
			stages(t, func(t *testing.T, s stage) {
				if tc.broke {
					s.patchStatus(s.pilot, func(st *aiv1.AgentTaskStatus) { st.Run.CostUSD = "1000" })
				}
				s.redRun(s.iid, "sha1")
				s.later(time.Minute)
				s.later(time.Minute)
				if !tc.broke {
					s.wantMentions("the pilot works on it", 0)
				}
				s.later(2*time.Hour + time.Minute)
				s.later(20 * time.Minute)
				s.later(time.Hour)
				wantAll(t, s.wantMentions(name, 1)[0], tc.want, "**Ways to fix it**")
			})
		})
	}
}

func TestPromptMentions(t *testing.T) {
	holder := func(typ aiv1.TaskType, autopilot bool) *aiv1.AgentTask {
		h := &aiv1.AgentTask{Spec: aiv1.AgentTaskSpec{Type: typ, Autopilot: autopilot}}
		if autopilot && typ != aiv1.TaskTypeImplement {
			h.Status.Autopilot = &aiv1.AutopilotStatus{Phase: aiv1.AutopilotRunning}
		}
		return h
	}
	ms, impl := holder(aiv1.TaskTypeSpec, true), holder(aiv1.TaskTypeImplement, true)
	at := before(0)
	src := func(k aiv1.PromptKind, iid int64, key string) aiv1.PromptSource {
		return aiv1.PromptSource{Kind: k, IssueIID: iid, Key: key}
	}
	problems := []aiv1.ProblemStatus{{IssueIID: 1, Kind: "ciRed", NoteURL: "https://gitlab.example/n"}, {IssueIID: 0, Kind: string(aiv1.PauseBudget)}}
	for name, tc := range map[string]struct {
		holder *aiv1.AgentTask
		p      aiv1.Prompt
		want   bool
	}{
		"assessment":                      {ms, aiv1.Prompt{Source: src(aiv1.PromptAssessment, 9, "event/stuck/9/x@1")}, false},
		"assessment without autopilot":    {holder(aiv1.TaskTypeSpec, false), aiv1.Prompt{Source: src(aiv1.PromptAssessment, 1, "")}, true},
		"proposal about a problem":        {ms, aiv1.Prompt{Source: src(aiv1.PromptProposal, 1, "event/a")}, false},
		"proposal about none":             {ms, aiv1.Prompt{Source: src(aiv1.PromptProposal, 2, "event/a")}, true},
		"desk chat":                       {ms, aiv1.Prompt{Source: src(aiv1.PromptProposal, 1, "chat/4")}, true},
		"revisit of a troubled issue":     {ms, aiv1.Prompt{Source: src("revisit", 1, "")}, true},
		"budget pause":                    {ms, aiv1.Prompt{Source: src(aiv1.PromptBudget, 0, "")}, false},
		"companion missing, no pause":     {ms, aiv1.Prompt{Source: src(aiv1.PromptCompanionMissing, 0, "")}, true},
		"flaky job":                       {ms, aiv1.Prompt{Source: src(aiv1.PromptMainHealth, 40, "event/flaky/9@1")}, true},
		"flaky job, the operator answers": {ms, aiv1.Prompt{Source: src(aiv1.PromptMainHealth, 40, "event/flaky/9@1"), AnswerAt: at}, false},
		"question":                        {impl, aiv1.Prompt{Source: src(aiv1.PromptNeedsInput, 2, "")}, true},
		"question of a told problem":      {impl, aiv1.Prompt{Source: src(aiv1.PromptNeedsInput, 1, "")}, false},
		"question the operator answers":   {impl, aiv1.Prompt{Source: src(aiv1.PromptNeedsInput, 2, ""), AnswerAt: at}, false},
		"question without autopilot":      {holder(aiv1.TaskTypeImplement, false), aiv1.Prompt{Source: src(aiv1.PromptNeedsInput, 2, ""), AnswerAt: at}, true},
		"quiet":                           {impl, aiv1.Prompt{Source: src(aiv1.PromptNeedsInput, 2, ""), Quiet: true}, false},
	} {
		if got := promptMentions(aiv1.AgentProjectSpec{}.WithDefaults(), tc.holder, tc.p, problems); got != tc.want {
			t.Errorf("%s: mentions %v, want %v", name, got, tc.want)
		}
	}
}

func TestOwnersKindsLeaveTheOperatorOut(t *testing.T) {
	for kind, want := range map[aiv1.PauseKind]bool{aiv1.PauseCIRed: true, aiv1.PauseStuck: true, aiv1.PauseBudget: false, aiv1.PauseCompanionMissing: false, aiv1.PauseEmptyPlan: false} {
		if got := workedOn(kind) != ""; got != want {
			t.Errorf("%s: says that the operator works on it: %v", kind, got)
		}
	}
}

// An unfinished code block or tag of the model hides neither the mention nor
// the ways to fix it.
func TestModelTextCannotSwallowTheHandOverComment(t *testing.T) {
	rec, e := heldRecord()
	rec.st.Spec.Owners = []string{"alice"}
	e.HandedOverAt, e.HandedOverFor = before(time.Minute), aiv1.HandOverNoProgress
	e.Summary = &aiv1.ProblemSummary{What: "It broke <details>", Why: "The log:\n\n```\npanic <pre>\n\n</x", Evidence: []aiv1.ProblemEvidence{{Text: "<textarea>"}},
		Fixes: []aiv1.ProblemFix{{Text: "Retry <!DOCTYPE", Command: "/agent retry #1"}}}
	if got := rec.handOverMention(*e); got != "cc @alice\n\n" {
		t.Fatalf("the mention comes first: %q", got)
	}
	got := rec.handOverBody("", *e)
	wantAll(t, got, "> The log:\n>\n> ```\n> panic <\u200bpre>\n>\n> <\u200b/x\n\n", "- <\u200btextarea>", "- Retry <\u200b!DOCTYPE: `/agent retry #1`")
	if tags := openTag.FindAllString(strings.Replace(got, handOverMarker(*e), "", 1), -1); len(tags) != 0 {
		t.Fatalf("tags %q in:\n%s", tags, got)
	}
}

// With autopilotPaused off the hand-over comment told nobody, so a later
// question still mentions the owners.
func TestQuestionAfterAnUnmentionedHandOver(t *testing.T) {
	impl := &aiv1.AgentTask{Spec: aiv1.AgentTaskSpec{Type: aiv1.TaskTypeImplement, Autopilot: true}}
	q := aiv1.Prompt{Source: aiv1.PromptSource{Kind: aiv1.PromptNeedsInput, IssueIID: 1}}
	problems := []aiv1.ProblemStatus{{IssueIID: 1, NoteURL: "https://gitlab.example/n"}}
	for event, want := range map[aiv1.NotifyEvent]bool{aiv1.NotifyNeedsInput: true, aiv1.NotifyAutopilotPaused: false} {
		spec := aiv1.AgentProjectSpec{}.WithDefaults()
		spec.Notify.Events = []aiv1.NotifyEvent{event}
		if got := promptMentions(spec, impl, q, problems); got != want {
			t.Errorf("only %s: mentions %v, want %v", event, got, want)
		}
	}
}

// A flaky job is no problem, so no hand-over follows: its prompt asks once it
// waits for an owner after all.
func TestFlakyPromptAsksOnceItWaitsAfterAll(t *testing.T) {
	for name, stop := range map[string]func(e *projectEnv){
		"stopped": func(e *projectEnv) { e.gl.AddNote(e.tracking(), alice, "/pilot stop") },
		"lapsed": func(e *projectEnv) {
			e.patchStatus(specTaskName, func(s *aiv1.AgentTaskStatus) { s.Prompts[0].AnswerLapsed = true })
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newAnswerEnv(t)
			e.flakyIssue(40, 2)
			e.setMainHealthStatus(aiv1.MainHealthStatus{State: aiv1.MainHealthFlaky, PipelineID: 901, Flaky: []aiv1.FlakyJobReport{{Job: "rust:test", IssueIID: 40}}})
			q := flakyPrompt()
			q.Source = aiv1.PromptSource{Kind: aiv1.PromptMainHealth, IssueIID: 40, Key: "event/flaky/901/40@1"}
			st := e.task(specTaskName)
			e.addPrompt(st, st, q)
			e.reconcile()
			e.reconcile()
			if p := e.prompt(specTaskName, "Q1"); p.AnswerAt == nil || p.PostedNoteID == 0 || len(e.mentions()) != 0 {
				t.Fatalf("the operator answers it, so nobody is asked: %+v %s", p, e.mentions())
			}
			stop(e)
			for range 3 {
				e.later(time.Minute)
			}
			if got := e.mentions(); len(got) != 1 || !strings.Contains(got[0], "**Q1** waits for an owner's answer after all.") {
				t.Fatalf("asked once: %s in %+v", strings.Join(got, "\n---\n"), e.prompt(specTaskName, "Q1"))
			}
			if name == "stopped" { // and announced again: they were asked
				e.gl.AddNote(e.tracking(), alice, "/pilot go")
				e.later(time.Minute)
				e.gl.AddNote(e.tracking(), alice, "/pilot stop")
				e.later(time.Minute)
				e.later(time.Minute)
				if got := e.mentions(); len(got) != 1 {
					t.Fatalf("asked again: %s", strings.Join(got, "\n---\n"))
				}
			}
		})
	}
}
