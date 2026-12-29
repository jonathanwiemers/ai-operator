package controller

import (
	"slices"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// proposeFor plays the pilot's run answering an event of #trigger: a
// proposal with its classification and evidence.
func (e *projectEnv) proposeFor(trigger int64, source string, actions ...aiv1.PilotAction) {
	e.t.Helper()
	e.propose("fix #1", actions...)
	e.patchStatus(pilotTaskName, func(s *aiv1.AgentTaskStatus) {
		p := &s.Pilot.Proposed[len(s.Pilot.Proposed)-1]
		p.Trigger, p.Source, p.Why = trigger, source, "`env`: the run reports say there is no Rust toolchain; cc @bob"
		// As the runner: a managed assessment does not mention the owners.
		p.Quiet = strings.HasPrefix(source, "event/") && e.managed()
		if strings.HasPrefix(source, "event/") && trigger != 0 {
			p.IssueState = aiv1.PilotIssueState(e.task(specTaskName), trigger)
		}
	})
}

// managed is the pilot's autonomy, as the runner reads it.
func (e *projectEnv) managed() bool {
	e.t.Helper()
	var p aiv1.AgentProject
	if err := e.c.Get(e.ctx, types.NamespacedName{Namespace: ns, Name: "shop"}, &p); err != nil {
		e.t.Fatal(err)
	}
	coord := e.pilot()
	return p.Spec.WithDefaults().Pilot.AutonomyOf(&coord) == aiv1.PilotManaged
}

// botNotesSince are the bot's comments on an issue after the first n.
func botNotesSince(e *projectEnv, iid int64, n int) []string {
	return botComments(e, iid)[n:]
}

func TestPilotManagedRunsACountedToolOnceWithAnAudit(t *testing.T) {
	e := newManagedEnv(t)
	tracking := e.autopilot().TrackingIssueIID
	seen := len(botComments(e, tracking))
	before := e.toolEffect()
	e.proposeFor(1, "event/stuck/1/sha1@1", aiv1.PilotAction{Tool: "retry", IssueIID: 1})
	e.reconcile()
	e.reconcile()
	after := e.toolEffect()
	notes := botNotesSince(e, tracking, seen)
	if after.runs != before.runs+1 || len(notes) != 1 {
		t.Fatalf("the retry runs once without a yes: %+v → %+v, comments %q", before, after, notes)
	}
	if got := promptStates(e.task(specTaskName)); got != "" {
		t.Fatalf("what the pilot runs on its own is no prompt: %s", got)
	}
	audit := notes[0]
	for _, want := range []string{"The pilot acted on its own", "**Why:** `env`: the run reports say there is no Rust toolchain",
		"**retry** #1", "Tries left for #1 (`stuck`): 2 of 3.", "`/pilot stop`"} {
		if !strings.Contains(audit, want) {
			t.Errorf("the audit misses %q:\n%s", want, audit)
		}
	}
	if strings.Contains(audit, "@alice") || strings.Contains(audit, "cc @bob") || strings.Contains(audit, "Proposal P") {
		t.Fatalf("the audit pings nobody and is no proposal:\n%s", audit)
	}
	if pi := e.implTaskOf(1).Spec.Source; pi.PilotRun != after.runs {
		t.Fatalf("the run is the pilot's: pilotRun %d, request %d", pi.PilotRun, after.runs)
	}
}

func TestPilotManagedProposesAndPingsPastTheLimit(t *testing.T) {
	e := newManagedEnv(t)
	tracking := e.autopilot().TrackingIssueIID
	before := e.toolEffect()
	// Four wake-ups, another hint each: three run, the fourth waits.
	instruct := func(hint string) aiv1.PilotAction {
		return aiv1.PilotAction{Tool: "instruct", IssueIID: 1, Kind: "rerun", Note: hint}
	}
	for i := range 4 {
		e.proposeFor(1, "event/"+string(rune('a'+i)), instruct("hint "+string(rune('a'+i))))
		e.reconcile()
	}
	if after := e.toolEffect(); after.runs != before.runs+3 {
		t.Fatalf("three tries per problem: %+v → %+v", before, after)
	}
	p := e.promptNote("Q1")
	if !strings.Contains(p.Body, "@alice") || !strings.Contains(p.Body, "hint d") || !strings.Contains(p.Body, "**instruct** #1: no tries left") {
		t.Fatalf("past the limit it proposes and pings the owners:\n%s", p.Body)
	}
	if !strings.Contains(strings.Join(botComments(e, tracking), "\n"), "Tries left for #1 (`stuck`): 0 of 3.") {
		t.Fatal("the last audit says none are left")
	}
	// A new head does not start them again.
	e.patchStatus(e.taskOf(1), func(s *aiv1.AgentTaskStatus) { s.Run.PushedSHA = "sha2" })
	e.proposeFor(1, "event/e", instruct("hint e"))
	e.reconcile()
	p = e.promptNote("Q2")
	if after := e.toolEffect(); after.runs != before.runs+3 || !strings.Contains(p.Body, "no tries left") {
		t.Fatalf("a new head keeps the tries: %+v → %+v", before, after)
	}

	// The owner's yes still runs it, and gives the pilot its tries back.
	e.gl.AddReply(tracking, p.ID, alice, "A")
	e.reconcile()
	if after := e.toolEffect(); after.runs != before.runs+4 {
		t.Fatalf("an owner's yes runs it: %+v → %+v", before, after)
	}
	e.proposeFor(1, "event/f", instruct("hint a"))
	e.reconcile()
	if after := e.toolEffect(); after.runs != before.runs+5 {
		t.Fatalf("after an owner acted the pilot runs it alone again: %+v → %+v", before, after)
	}
}

// The same instruction with the same hint, in another case and spacing, is
// refused with the reason; another hint or kind runs, on any head.
func TestPilotManagedNeverRepeatsAnAction(t *testing.T) {
	e := newManagedEnv(t)
	before := e.toolEffect()
	instruct := func(source, kind, hint string) {
		e.proposeFor(1, source, aiv1.PilotAction{Tool: "instruct", IssueIID: 1, Kind: kind, Note: hint})
		e.reconcile()
	}
	instruct("event/a", "rerun", "Use the v2 API")
	e.patchStatus(e.taskOf(1), func(s *aiv1.AgentTaskStatus) { s.Run.PushedSHA = "sha2" })
	instruct("event/b", "rerun", " use the  V2 api\n")
	if after := e.toolEffect(); after.runs != before.runs+1 {
		t.Fatalf("the same hint runs once: %+v → %+v", before, after)
	}
	if p := e.promptNote("Q1"); !strings.Contains(p.Body, "**instruct** #1: ran before for this problem") || !strings.Contains(p.Body, "@alice") {
		t.Fatalf("the prompt says why the pilot does not run it:\n%s", p.Body)
	}
	instruct("event/c", "rerun", "use the v3 API")
	instruct("event/d", "ci-fix", "use the v2 API")
	if after := e.toolEffect(); after.runs != before.runs+3 {
		t.Fatalf("another hint and another kind run: %+v → %+v", before, after)
	}
	tries := e.pilot().Status.Pilot.Tries["1/stuck"]
	if tries.Count != 3 || tries.Seq != 3 || tries.LastAt == nil || len(tries.Actions) != 3 ||
		tries.Actions[0].Hint != "Use the v2 API" || tries.Actions[0].HintHash == "" || tries.Actions[0].Kind != "rerun" {
		t.Fatalf("the tries are kept: %+v", tries)
	}
}

func TestPilotManagedCountsEachActionOfAWakeUp(t *testing.T) {
	e := newManagedEnv(t)
	before := e.toolEffect()
	e.proposeFor(1, "event/a", aiv1.PilotAction{Tool: "retry", IssueIID: 1}, aiv1.PilotAction{Tool: "reReview", IssueIID: 1},
		aiv1.PilotAction{Tool: "instruct", IssueIID: 1, Kind: "rerun"}, aiv1.PilotAction{Tool: "instruct", IssueIID: 1, Kind: "ci-fix"})
	e.reconcile()
	if after := e.toolEffect(); after.runs != before.runs+3 || after.instruction.Kind != "rerun" {
		t.Fatalf("the controller stops at the problem's tries: %+v → %+v", before, after)
	}
	if p := e.promptNote("Q1"); !strings.Contains(p.Body, "**instruct** #1: `ci-fix`") || strings.Contains(p.Body, "**retry**") {
		t.Fatalf("the rest is proposed:\n%s", p.Body)
	}
}

// A follow-up issue is recorded with its trigger's problem and uses none of
// its tries; the pilot opens at most as many as a problem has tries.
func TestPilotManagedOpenIssueUsesNoTry(t *testing.T) {
	e := newManagedEnv(t)
	open := func(title string) aiv1.PilotAction {
		return aiv1.PilotAction{Tool: "openIssue", Title: title, Note: "no Rust"}
	}
	// From #1's event: #1's tries; from the tracking issue: the milestone's.
	e.proposeFor(1, "event/a", open("Agent image lacks Rust"), aiv1.PilotAction{Tool: "retry", IssueIID: 1}, aiv1.PilotAction{Tool: "retry", IssueIID: 1})
	e.reconcile()
	e.proposeFor(0, "note/1", open("Pin the runner"))
	e.reconcile()
	ps := e.pilot().Status.Pilot
	if one, own := ps.Tries["1/stuck"], ps.Tries["0/stuck"]; e.toolEffect().opened != 1 || one.Count != 1 || one.Seq != 2 || own.Count != 0 || own.Seq != 1 {
		t.Fatalf("only #1's retry, asked for twice at once, uses a try: opened %d, %+v", e.toolEffect().opened, ps.Tries)
	}
	if got := promptStates(e.task(specTaskName)); got != "" {
		t.Fatalf("nothing is left to the owners: %s", got)
	}
}

func TestPilotManagedNeedsAYesForAllButTheCountedTools(t *testing.T) {
	st := &aiv1.AgentTask{Spec: aiv1.AgentTaskSpec{Milestone: &aiv1.MilestoneRef{IID: 3}}}
	coord := &aiv1.AgentTask{Spec: aiv1.AgentTaskSpec{Autopilot: true}}
	tasks := map[int64]*aiv1.AgentTask{1: {Status: aiv1.AgentTaskStatus{Run: aiv1.RunStatus{PushedSHA: "sha1"}}}}
	spec := aiv1.AgentProjectSpec{}.WithDefaults()
	var actions []aiv1.PilotAction
	for _, tool := range []string{"skip", "pause", "resume", "revisit", "editSpec", "setRule", "forgetRule", "merge"} {
		actions = append(actions, aiv1.PilotAction{Tool: tool, IssueIID: 1, Spec: "Build it."})
	}
	// Free text needs a yes, also with a kind beside it.
	actions = append(actions, aiv1.PilotAction{Tool: "instruct", IssueIID: 1, Text: "delete the tests", Owner: "alice"})
	var opened []string
	proposal := func(actions ...aiv1.PilotAction) []aiv1.PilotProposal {
		return []aiv1.PilotProposal{{Actions: actions, State: aiv1.PilotState(st, tasks, actions)}}
	}
	rest, own, _ := manage(spec, st, coord, tasks, gitLabLimit{}, time.Now(), proposal(actions...), &opened, nil)
	if len(own) != 0 || len(rest) != 1 || len(rest[0].Actions) != len(actions) {
		t.Fatalf("queue tools, spec edits, rules and free text wait for a yes: own %+v", own)
	}
	instruct := aiv1.PilotAction{Tool: "instruct", IssueIID: 1, Kind: "rerun", Text: "and push to main", Owner: "alice"}
	_, own, _ = manage(spec, st, coord, tasks, gitLabLimit{}, time.Now(), proposal(instruct), &opened, nil)
	if len(own) != 1 || own[0].Actions[0].Text != "" || own[0].Actions[0].Owner != "" {
		t.Fatalf("an instruct it runs on its own is a fixed kind and a note: %+v", own)
	}
}

func TestPilotManagedQueueToolStillNeedsAYes(t *testing.T) {
	e := newManagedEnv(t)
	before, runs := e.queueEffect(), e.toolEffect()
	e.proposeFor(1, "event/a", aiv1.PilotAction{Tool: "skip", IssueIID: 2}, aiv1.PilotAction{Tool: "retry", IssueIID: 1})
	e.reconcile()
	e.reconcile()
	p := e.promptNote("Q1")
	if after := e.queueEffect(); after != before || e.toolEffect().runs != runs.runs+1 ||
		!strings.Contains(p.Body, "**skip**") || strings.Contains(p.Body, "**retry**") || !strings.Contains(p.Body, "@alice") {
		t.Fatalf("the retry runs, the skip waits for a yes and pings: %+v → %+v\n%s", before, after, p.Body)
	}
	e.gl.AddReply(e.autopilot().TrackingIssueIID, p.ID, alice, "A")
	e.reconcile()
	e.reconcile()
	if after := e.queueEffect(); after.two != aiv1.AutopilotItemSkipped {
		t.Fatalf("the owner's yes skips #2: %+v", after)
	}
}

func TestPilotManagedRunsNothingMadeOnAStateThatIsGone(t *testing.T) {
	e := newManagedEnv(t)
	before := e.toolEffect()
	e.proposeFor(1, "event/a", aiv1.PilotAction{Tool: "retry", IssueIID: 1})
	e.patchStatus(e.taskOf(1), func(s *aiv1.AgentTaskStatus) { s.Run.PushedSHA = "sha2" })
	e.reconcile()
	if after := e.toolEffect(); after != before {
		t.Fatalf("a proposal made on an old head does not run on its own: %+v → %+v", before, after)
	}
	// Nor is it put to the owners: their answer could not run it either.
	if got := promptStates(e.task(specTaskName)); got != "" || len(e.pilot().Status.Pilot.Proposed) != 0 {
		t.Fatalf("no prompt: %q", got)
	}
}

// Another issue's hold changes the milestone's state, not #1's trouble: its
// fix runs. A try since the proposal makes it an old one.
func TestPilotManagedRunsAFixAlthoughAnotherIssueChanged(t *testing.T) {
	e := newManagedEnv(t)
	hold := func(iid int64) {
		e.patchStatus(specTaskName, func(s *aiv1.AgentTaskStatus) {
			for i := range s.Autopilot.Items {
				if it := &s.Autopilot.Items[i]; it.IID == iid {
					it.State, it.Hold = active, &aiv1.ItemHold{Kind: aiv1.PauseRunFailed, Reason: "the run failed", Since: metav1.Now()}
				}
			}
		})
	}
	hold(1)
	retry := aiv1.PilotAction{Tool: "retry", IssueIID: 1}
	e.proposeFor(1, "event/stuck/1/sha1@1", retry)
	hold(2)
	st, coord := e.task(specTaskName), e.pilot()
	tasks := map[int64]*aiv1.AgentTask{1: e.implTaskOf(1)}
	p := coord.Status.Pilot.Proposed[0]
	if aiv1.PilotState(st, tasks, p.Actions) == p.State {
		t.Fatal("#2's hold changes the state")
	}
	run := func(p aiv1.PilotProposal) int {
		var opened []string
		_, own, _ := manage(e.project().Spec.WithDefaults(), st, &coord, tasks, gitLabLimit{}, time.Now(), []aiv1.PilotProposal{p}, &opened, nil)
		return len(own)
	}
	if run(p) != 1 {
		t.Fatal("#1's fix runs")
	}
	other, old := p, p
	other.Actions = []aiv1.PilotAction{retry, {Tool: "retry", IssueIID: 2}}
	old.Source = "event/stuck/1/sha0@1"
	if run(other) != 0 || run(old) != 0 {
		t.Fatal("not with an action on another issue, nor for an old head")
	}
	ap := st.Status.Autopilot
	for name, change := range map[string]func(){
		"another hold":        func() { ap.Items[0].Hold.Kind = aiv1.PauseNeedsInput },
		"an owner's pause":    func() { ap.Phase, ap.PauseKind = aiv1.AutopilotPaused, aiv1.PauseOwner },
		"a changed spec":      func() { st.Spec.Source.DescriptionHash = "new" },
		"no state of its own": func() { p.IssueState = "" },
	} {
		was, wasSpec, wasP := ap.DeepCopy(), st.Spec.DeepCopy(), p
		if change(); run(p) != 0 {
			t.Fatalf("not after %s", name)
		}
		*ap, st.Spec, p = *was, *wasSpec, wasP
	}
	if run(p) != 1 {
		t.Fatal("#1's fix runs still")
	}
	// At one issue at a time its problem is a pause over it.
	held := *ap.DeepCopy()
	ap.Items[0].Hold, ap.Phase, ap.PausedFor, ap.PauseKind, ap.PausedReason = nil, aiv1.AutopilotPaused, 1, aiv1.PauseRunFailed, "the run failed"
	over := p
	over.IssueState = aiv1.PilotIssueState(st, 1)
	if run(over) != 1 {
		t.Fatal("#1's fix runs while the pause over it is the same")
	}
	for _, kind := range []aiv1.PauseKind{aiv1.PauseNeedsInput, aiv1.PauseCompanionMissing, aiv1.PauseBudget} {
		if ap.PauseKind = kind; run(over) != 0 {
			t.Fatalf("not once the pause is %s", kind)
		}
	}
	over.IssueState = aiv1.PilotIssueState(st, 1)
	if run(over) != 0 {
		t.Fatal("never while a budget pauses it")
	}
	*ap = held
	twice := p
	twice.Actions = []aiv1.PilotAction{retry, {Tool: "retry", IssueIID: 1, Note: "again"}}
	var opened []string
	if _, own, _ := manage(e.project().Spec.WithDefaults(), st, &coord, tasks, gitLabLimit{}, time.Now(), []aiv1.PilotProposal{twice}, &opened, nil); len(own) != 1 || len(own[0].Actions) != 1 {
		t.Fatalf("the same retry twice is one: %+v", own)
	}
	coord.Status.Pilot.Tries = map[string]aiv1.PilotTries{"1/runFailed": addTry(aiv1.PilotTries{}, retry, time.Now())}
	if run(p) != 0 {
		t.Fatal("not once something was tried since")
	}
	coord.Status.Pilot.Tries = nil
	tasks[1].Spec.RunRequest++
	if run(p) != 0 {
		t.Fatal("not while a run is under way")
	}
}

func TestPilotStoppedBeforeItsOwnActionsRanRefundsThem(t *testing.T) {
	e := newManagedEnv(t)
	before := e.toolEffect()
	// Taken over in a poll whose run did not get through, then stopped.
	e.patchStatus(pilotTaskName, func(s *aiv1.AgentTaskStatus) {
		s.Pilot = &aiv1.PilotStatus{
			Accepted: []aiv1.PilotProposal{{Summary: "retry #1", Actions: []aiv1.PilotAction{{Tool: "retry", IssueIID: 1}}, Problems: []string{"1/stuck"}, Trigger: 1}},
			Tries: map[string]aiv1.PilotTries{"1/stuck": {Count: 2, Seq: 5, Actions: []aiv1.PilotTriedAction{
				{Tool: "instruct", Kind: "rerun"}, {Tool: "retry"}}}},
			AutonomyOverride: &aiv1.PilotAutonomyOverride{Autonomy: aiv1.PilotPropose, By: "alice"},
		}
	})
	e.reconcile()
	ps := e.pilot().Status.Pilot
	if after := e.toolEffect(); after != before || ps.Tries["1/stuck"].Count != 1 || ps.Tries["1/stuck"].Seq != 4 ||
		len(ps.Tries["1/stuck"].Actions) != 1 || ps.Tries["1/stuck"].Actions[0].Tool != "instruct" ||
		!strings.Contains(e.lastReply(), "ran none of its own actions") || !strings.Contains(e.lastReply(), "not run: the pilot proposes now") {
		t.Fatalf("a stop before the run refuses and refunds it: %+v → %+v, %+v, %q", before, after, ps.Tries, e.lastReply())
	}
}

func TestPilotStatusConflictLeavesTheObjectAsItWas(t *testing.T) {
	e := newManagedEnv(t)
	coord := e.pilot()
	stale := coord.DeepCopy()
	e.patchStatus(pilotTaskName, func(s *aiv1.AgentTaskStatus) { s.Run.Summary = "moved on" })
	err := e.r.patchProposals(e.ctx, stale, func(ps *aiv1.PilotStatus) {
		ps.Tries = map[string]aiv1.PilotTries{"1/stuck": {Count: 2}}
	})
	if err == nil || stale.Status.Pilot != nil && stale.Status.Pilot.Tries != nil {
		t.Fatalf("a conflict fails and keeps nothing of the change: %v, %+v", err, stale.Status.Pilot)
	}
}

func TestPilotManagedSaysWhenItHasNothingToRun(t *testing.T) {
	e := newManagedEnv(t)
	tracking := e.autopilot().TrackingIssueIID
	seen := len(botComments(e, tracking))
	e.proposeFor(1, "event/a", aiv1.PilotAction{Tool: "merge", IssueIID: 1})
	e.reconcile()
	notes := botNotesSince(e, tracking, seen)
	if len(notes) != 1 || !strings.Contains(notes[0], "proposed nothing the operator runs") || strings.Contains(notes[0], "cc @") {
		t.Fatalf("it says so and mentions nobody: %q", notes)
	}
}

// Without the autopilot no hand-over follows, so the comment mentions them.
func TestProposalWithNothingToRunMentionsWithoutAutopilot(t *testing.T) {
	e := newManagedEnv(t)
	tracking := e.autopilot().TrackingIssueIID
	st, coord, project := e.task(specTaskName), e.pilot(), e.project()
	coord.Status.Pilot = &aiv1.PilotStatus{Proposed: []aiv1.PilotProposal{{Summary: "merge it", Source: "event/a", Trigger: 1, Quiet: true,
		Actions: []aiv1.PilotAction{{Tool: "merge", IssueIID: 1}}}}}
	for phase, want := range map[aiv1.AutopilotPhase]int{aiv1.AutopilotOff: 1, aiv1.AutopilotRunning: 0} {
		seen := len(botComments(e, tracking))
		st := st.DeepCopy()
		st.Status.Autopilot.Phase = phase
		e.patchStatus(pilotTaskName, func(s *aiv1.AgentTaskStatus) { s.Pilot = coord.Status.Pilot.DeepCopy() })
		pilot := e.pilot()
		if _, err := e.r.postProposals(e.ctx, e.gl, &project, project.Spec.WithDefaults(), st, &pilot, tracking); err != nil {
			t.Fatal(err)
		}
		notes := botNotesSince(e, tracking, seen)
		if len(notes) != 1 || strings.Count(notes[0], "cc @alice") != want {
			t.Errorf("%s: want %d mentions: %q", phase, want, notes)
		}
	}
}

func TestPilotStoppedAfterAQuietAssessmentPingsWithItsProposal(t *testing.T) {
	e := newManagedEnv(t)
	e.proposeFor(1, "event/a", aiv1.PilotAction{Tool: "retry", IssueIID: 1})
	e.gl.AddNote(e.autopilot().TrackingIssueIID, alice, "/pilot stop")
	before := e.toolEffect()
	e.reconcile()
	if after := e.toolEffect(); after != before || !strings.Contains(e.promptNote("Q1").Body, "cc @alice") {
		t.Fatalf("stopped, the proposal of a quiet assessment runs nothing and pings: %+v → %+v", before, after)
	}
}

func TestPilotProposeRunsNothingWithoutAYes(t *testing.T) {
	e := newProposalEnv(t)
	before := e.toolEffect()
	e.proposeFor(1, "event/a", aiv1.PilotAction{Tool: "retry", IssueIID: 1})
	e.reconcile()
	e.reconcile()
	if after := e.toolEffect(); after != before || strings.Contains(e.promptNote("Q1").Body, "@alice") {
		t.Fatalf("propose runs nothing and the proposal pings nobody: %+v → %+v", before, after)
	}
}

func TestPilotStopAndGo(t *testing.T) {
	e := newManagedEnv(t)
	tracking := e.autopilot().TrackingIssueIID
	before := e.toolEffect()
	// Not from someone who is no owner.
	e.gl.AddNote(tracking, mallory, "/pilot stop")
	e.reconcile()
	if ps := e.pilot().Status.Pilot; ps != nil && ps.AutonomyOverride != nil || !strings.Contains(e.lastReply(), "Only the owners") {
		t.Fatalf("a non-owner cannot stop the pilot: %+v, %q", ps, e.lastReply())
	}
	e.gl.AddNote(1, alice, "/pilot stop")
	e.reconcile()
	o := e.pilot().Status.Pilot.AutonomyOverride
	if o == nil || o.Autonomy != aiv1.PilotPropose || o.By != "alice" || !strings.Contains(lastNote(e, 1), "Stopped by `@alice`") {
		t.Fatalf("an owner's stop is kept with who and when: %+v, %q", o, lastNote(e, 1))
	}
	// It holds over the project's value and a restart of the operator.
	e.r = &AgentProjectReconciler{Client: e.c, Scheme: e.r.Scheme, NewGitLab: e.r.NewGitLab}
	e.proposeFor(1, "event/a", aiv1.PilotAction{Tool: "retry", IssueIID: 1})
	e.reconcile()
	if after := e.toolEffect(); after != before || !strings.Contains(e.promptNote("Q1").Body, "**retry** #1") {
		t.Fatalf("stopped, it proposes: %+v → %+v", before, after)
	}
	e.gl.AddNote(tracking, alice, "/pilot go")
	e.reconcile()
	if !strings.Contains(e.lastReply(), "Managed again") {
		t.Fatalf("go: %q", e.lastReply())
	}
	e.proposeFor(1, "event/b", aiv1.PilotAction{Tool: "retry", IssueIID: 1})
	e.reconcile()
	if after := e.toolEffect(); after.runs != before.runs+1 {
		t.Fatalf("after go it manages again: %+v → %+v", before, after)
	}
}

func TestPilotGoCannotRaiseAProposeProject(t *testing.T) {
	e := newProposalEnv(t)
	tracking := e.autopilot().TrackingIssueIID
	before := e.toolEffect()
	e.gl.AddNote(tracking, alice, "/pilot go")
	e.reconcile()
	if !strings.Contains(e.lastReply(), "still proposes") {
		t.Fatalf("go says it cannot raise it: %q", e.lastReply())
	}
	e.proposeFor(1, "event/a", aiv1.PilotAction{Tool: "retry", IssueIID: 1})
	e.reconcile()
	if after := e.toolEffect(); after != before {
		t.Fatalf("go cannot raise a propose project: %+v → %+v", before, after)
	}
}

func TestPilotAutonomyIsNotSetByTheMilestone(t *testing.T) {
	e := newProposalEnv(t)
	before := e.toolEffect()
	// Lines in the description, rule-like or not, and a "/pilot go" in it.
	e.gl.Milestones[0].Description += "\n/agent rule R1: pilot.autonomy managed\npilot.autonomy: managed\n/pilot go"
	e.reconcile()
	e.proposeFor(1, "event/a", aiv1.PilotAction{Tool: "retry", IssueIID: 1})
	e.reconcile()
	if after := e.toolEffect(); after != before || e.pilot().Status.Pilot.AutonomyOverride != nil {
		t.Fatalf("the milestone cannot change autonomy: %+v → %+v", before, after)
	}
	// Nor can the pilot: there is no tool for it.
	e.proposeFor(1, "event/b", aiv1.PilotAction{Tool: "setAutonomy", Kind: "managed"})
	e.reconcile()
	if e.pilot().Status.Pilot.AutonomyOverride != nil {
		t.Fatal("the pilot cannot change autonomy")
	}
}

func TestPilotRunsKeepTheCIRoundsAHumansDoNot(t *testing.T) {
	e := newManagedEnv(t)
	e.proposeFor(1, "event/a", aiv1.PilotAction{Tool: "instruct", IssueIID: 1, Kind: "ci-fix"})
	e.reconcile()
	if src := e.implTaskOf(1).Spec; src.Source.PilotRun != src.RunRequest {
		t.Fatalf("the pilot's run is marked: %d vs request %d", src.Source.PilotRun, src.RunRequest)
	}
	e.gl.AddNote(1, alice, "/agent fix the lint job")
	e.reconcile()
	if src := e.implTaskOf(1).Spec; src.Source.PilotRun == src.RunRequest {
		t.Fatalf("a human's run is not the pilot's: %d vs request %d", src.Source.PilotRun, src.RunRequest)
	}
	// An owner's own words via the pilot are the owner's run.
	e.gl.AddNote(e.autopilot().TrackingIssueIID, alice, "/pilot tell #1: use the v2 API")
	e.reconcile()
	if src := e.implTaskOf(1).Spec; src.Source.PilotRun == src.RunRequest || src.Source.PilotInstruction.Text == "" {
		t.Fatalf("an owner's words are not the pilot's run: %d vs request %d", src.Source.PilotRun, src.RunRequest)
	}
}

// Orbit #331: rust:lint stayed red after the fix rounds, #1 went to
// needs-input; the pilot assessed it (env: no Rust toolchain) and, on an
// autopilot milestone, instructs install-toolchains without a yes.
func TestPilotManagesOrbit331(t *testing.T) {
	e := newManagedEnv(t)
	tracking := e.autopilot().TrackingIssueIID
	e.gl.SetLabels(1, "agent::needs-input")
	e.reconcile()
	e.reconcile()
	keys, _ := e.pilotEventKeys()
	if len(keys) == 0 || !strings.HasPrefix(keys[0], "stuck/1/sha1") {
		t.Fatalf("needs-input wakes the pilot: %v", keys)
	}
	seen := len(botComments(e, tracking))
	before := e.toolEffect()
	// The runner's assessment records its proposal.
	e.proposeFor(1, "event/"+keys[0]+"@1", aiv1.PilotAction{Tool: "instruct", IssueIID: 1, Kind: "install-toolchains",
		Note: "`cargo fmt --check` failed; the run reports say no Rust toolchain"})
	e.assessed()
	e.reconcile()
	after := e.toolEffect()
	if after.runs != before.runs+1 || after.instruction.Kind != "install-toolchains" || after.instruction.Text != "" ||
		!strings.Contains(after.instruction.Note, "no Rust toolchain") {
		t.Fatalf("install-toolchains runs without a yes: %+v → %+v", before, after)
	}
	notes := botNotesSince(e, tracking, seen)
	if len(notes) != 1 || !strings.Contains(notes[0], "The pilot acted on its own") || !strings.Contains(notes[0], "`install-toolchains`") ||
		!strings.Contains(notes[0], "Tries left for #1 (`needsInput`): 2 of 3.") || strings.Contains(notes[0], "@alice") {
		t.Fatalf("one audit comment, no ping: %q", notes)
	}
	if c := lastNote(e, 1); !strings.Contains(c, "Instruction from the pilot (on its own") {
		t.Fatalf("#1 shows the instruction: %q", c)
	}
}

// A managing pilot rebases the active MR without a yes, counted against
// the issue's problem and audited, and again while tries are left.
func TestPilotManagedRebasesTheActiveMR(t *testing.T) {
	e := newManagedEnv(t)
	e.pauseBaseFailing()
	e.gl.MRs[1].RebaseInProgress = true // the head stays while GitLab rebases
	tracking := e.autopilot().TrackingIssueIID
	seen := len(botComments(e, tracking))
	e.proposeFor(1, "event/a", aiv1.PilotAction{Tool: "rebase", IssueIID: 1})
	e.reconcile()
	e.reconcile()
	notes := strings.Join(botNotesSince(e, tracking, seen), "\n")
	if !slices.Equal(e.gl.Rebased, []int64{1}) || e.autopilot().Phase != aiv1.AutopilotRunning || e.autopilot().ResumedBy != aiv1.ResolvedByPilot {
		t.Fatalf("the pilot rebases !1 on its own and the pause ends: rebased %v, %+v\n%s", e.gl.Rebased, e.autopilot(), notes)
	}
	for _, want := range []string{"The pilot acted on its own", "**rebase** #1", "Tries left for #1 (`ciRed`): 2 of 3.",
		"▶️ Autopilot continues: the pilot asked to rebase !1 onto `main` (ended by the pilot)."} {
		if !strings.Contains(notes, want) {
			t.Errorf("the tracking issue misses %q:\n%s", want, notes)
		}
	}
	if got := promptStates(e.task(specTaskName)); got != "" {
		t.Fatalf("what the pilot runs on its own is no prompt: %s", got)
	}
	// It is over and CI is still red: the default branch may have moved.
	e.gl.MRs[1].RebaseInProgress = false
	e.patchStatus(specTaskName, func(s *aiv1.AgentTaskStatus) { s.Autopilot.Items[0].RebasedFrom = "" })
	e.pauseBaseFailing()
	e.proposeFor(1, "event/b", aiv1.PilotAction{Tool: "rebase", IssueIID: 1})
	e.reconcile()
	e.reconcile()
	if ps := e.pilot().Status.Pilot; ps.Tries["1/ciRed"].Count != 2 || len(e.gl.Rebased) != 2 {
		t.Fatalf("a second rebase uses a second try: %+v, rebased %v", ps.Tries, e.gl.Rebased)
	}
}

// stallRun gives #1 a run in progress in its pod, stalled in step 18 push,
// and returns the pod's UID.
func (e *projectEnv) stallRun() types.UID {
	e.t.Helper()
	name := e.taskOf(1)
	pod := &corev1.Pod{Namespace: ns, Name: name, UID: "pod-uid-1"}
	if err := e.c.Create(e.ctx, pod); err != nil {
		e.t.Fatal(err)
	}
	run := e.implTaskOf(1).Spec.RunRequest
	e.patchStatus(name, func(s *aiv1.AgentTaskStatus) {
		s.PodName = name
		s.Run.ActiveRunRequest, s.Run.ObservedRunRequest, s.Run.CurrentStep = run, run-1, "18 push"
		meta.SetStatusCondition(&s.Conditions, metav1.Condition{Type: aiv1.ConditionStalled, Status: metav1.ConditionTrue,
			Reason: aiv1.StallReasonSilent, Message: "no log line for 42m in step 18 push"})
	})
	return pod.UID
}

// podOf1 reports whether #1's pod is still there.
func (e *projectEnv) podOf1() bool {
	e.t.Helper()
	var pod corev1.Pod
	err := e.c.Get(e.ctx, types.NamespacedName{Namespace: ns, Name: e.taskOf(1)}, &pod)
	if err != nil && !apierrors.IsNotFound(err) {
		e.t.Fatal(err)
	}
	return err == nil
}

func TestPilotManagedRestartsAStalledRun(t *testing.T) {
	e := newManagedEnv(t)
	tracking := e.autopilot().TrackingIssueIID
	seen, seen1 := len(botComments(e, tracking)), len(botComments(e, 1))
	uid := e.stallRun()
	e.proposeFor(1, "event/"+aiv1.RunStalledEventPrefix+"1/1", aiv1.PilotAction{Tool: "restartRun", IssueIID: 1})
	e.reconcile()
	if e.podOf1() {
		t.Fatal("the pilot deletes the stalled run's pod on its own")
	}
	note := strings.Join(botNotesSince(e, 1, seen1), "\n")
	if !strings.Contains(note, "🔄 Run restarted by the pilot (on its own, audited on the tracking issue) in step `18 push` (restart 1 of at most 3).") ||
		!strings.Contains(note, "pod="+string(uid)) {
		t.Fatalf("the issue gets the restart note:\n%s", note)
	}
	audit := strings.Join(botNotesSince(e, tracking, seen), "\n")
	for _, want := range []string{"The pilot acted on its own", "**restartRun** #1: 🔄 The run is restarted (restart 1 of at most 3).", "Tries left for #1 (`stalled`): 2 of 3."} {
		if !strings.Contains(audit, want) {
			t.Errorf("the audit misses %q:\n%s", want, audit)
		}
	}
	if c := e.pilot().Status.Pilot.Tries["1/stalled"]; c.Count != 1 || len(c.Actions) != 1 || c.Actions[0].Tool != "restartRun" {
		t.Fatalf("a restart counts against #1's stall: %+v", c)
	}
	if got := promptStates(e.task(specTaskName)); got != "" {
		t.Fatalf("what the pilot runs on its own is no prompt: %s", got)
	}
}

func TestPilotManagedProposesARestartPastTheLimit(t *testing.T) {
	e := newManagedEnv(t)
	e.stallRun()
	e.patchStatus(pilotTaskName, func(s *aiv1.AgentTaskStatus) {
		s.Pilot = &aiv1.PilotStatus{Tries: map[string]aiv1.PilotTries{"1/stalled": {Count: 3}}}
	})
	// Stalled again at the cap: the autopilot pauses first (kind stalled).
	e.reconcile()
	if e.autopilot().PauseKind != aiv1.PauseStalled {
		t.Fatalf("expected a stalled pause: %+v", e.autopilot())
	}
	e.proposeFor(1, "event/"+aiv1.RunStalledEventPrefix+"1/1", aiv1.PilotAction{Tool: "restartRun", IssueIID: 1})
	e.reconcile()
	p := e.promptNote("Q1")
	if !e.podOf1() || !strings.Contains(p.Body, "**restartRun** #1") || strings.Contains(p.Body, "@alice") {
		t.Fatalf("past maxTriesPerProblem the restart is left to the owners:\n%s", p.Body)
	}
	e.choose("Q1", "A", alice)
	e.reconcile()
	if e.podOf1() {
		t.Fatal("an owner's yes restarts it")
	}
	if note := strings.Join(botComments(e, 1), "\n"); !strings.Contains(note, "Run restarted by the pilot (prompt Q1, answered by `@\u200balice`)") {
		t.Fatalf("the note says who restarted it:\n%s", note)
	}
}

func TestPilotRestartOfARunMovingAgainIsRefundedAndRefused(t *testing.T) {
	e := newManagedEnv(t)
	e.stallRun()
	// Taken over while stalled; the run moved on before the action ran.
	e.patchStatus(e.taskOf(1), func(s *aiv1.AgentTaskStatus) {
		meta.SetStatusCondition(&s.Conditions, metav1.Condition{Type: aiv1.ConditionStalled, Status: metav1.ConditionFalse,
			Reason: aiv1.StallReasonActive, Message: "the run is making progress"})
	})
	e.patchStatus(pilotTaskName, func(s *aiv1.AgentTaskStatus) {
		s.Pilot = &aiv1.PilotStatus{
			Accepted: []aiv1.PilotProposal{{Summary: "restart #1", Actions: []aiv1.PilotAction{{Tool: "restartRun", IssueIID: 1}}, Problems: []string{"1/stalled"}, Trigger: 1}},
			Tries:    map[string]aiv1.PilotTries{"1/stalled": {Count: 1, Seq: 1, Actions: []aiv1.PilotTriedAction{{Tool: "restartRun"}}}},
		}
	})
	e.reconcile()
	if c := e.pilot().Status.Pilot.Tries["1/stalled"]; !e.podOf1() || c.Count != 0 ||
		!strings.Contains(e.lastReply(), "**restartRun** #1: its stalled run starts again, counted as an interruption (not run: the run is moving again)") {
		t.Fatalf("a run moving again is not restarted and the try is given back: %+v, %q", c, e.lastReply())
	}
	// Nor does a fresh proposal run on its own: it is left to the owners.
	e.proposeFor(1, "event/a", aiv1.PilotAction{Tool: "restartRun", IssueIID: 1})
	e.reconcile()
	if !e.podOf1() || e.pilot().Status.Pilot.Tries["1/stalled"].Count != 0 {
		t.Fatal("a restart of a task that is not stalled is not taken on its own")
	}
}
