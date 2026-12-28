package ui

import (
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// triedQueue is heldQueue after n tries of the pilot on #12, the last a rebase.
func triedQueue(n int32) []aiv1.AgentTask {
	tasks := heldQueue(nil)
	tasks[2].Status.Pilot.Tries = map[string]aiv1.PilotTries{"12/ciRed": {Count: n, LastAt: ptrAgo(4 * time.Minute),
		Actions: []aiv1.PilotTriedAction{{Tool: "retry", At: ago(30 * time.Minute)}, {Tool: "rebase", At: ago(4 * time.Minute)}}}}
	return tasks
}

// Milestone scenario 2, the data: the pilot is on its second try.
func TestLooseIssuesSecondTry(t *testing.T) {
	tasks := triedQueue(2)
	tasks[1].Status.Run.PushedSHA = "abc"
	tasks[1].Status.CI = &aiv1.CIStatus{SHA: "abc", State: aiv1.CIStateRunning}
	v, _ := queueView(t, tasks)
	if len(v.Reports) != 1 {
		t.Fatalf("reports %+v", v.Reports)
	}
	r, e := v.Reports[0], tasks[0].Status.Problems[0]
	if r.Section != LooseSectionOnIt || r.Try == nil || r.Try.Used != 2 || r.Try.Max != 3 || r.Try.Action != "rebase" || !r.Try.Running || r.Try.At == nil ||
		r.Next != "The operator checks whether this try helped." {
		t.Errorf("report %+v, try %+v", r, r.Try)
	}
	if want := e.LastProgressAt.Add(aiv1.DefaultPilotEscalateAfter); r.HandOverAt == nil || !r.HandOverAt.Equal(want) {
		t.Errorf("handed over at %v, want %v", r.HandOverAt, want)
	}
}

func TestLooseTries(t *testing.T) {
	const (
		again   = "The pilot looks at it again."
		looks   = "The pilot looks into it."
		checks  = "The operator checks whether this try helped."
		answers = "The operator takes the recommended answer unless you answer first."
		last    = "The pilot explains it, then it is handed over to the owners."
	)
	type change = func(ap *aiv1.AgentProject, tasks []aiv1.AgentTask)
	record := func(f func(e *aiv1.ProblemStatus)) change {
		return func(_ *aiv1.AgentProject, tasks []aiv1.AgentTask) { f(&tasks[0].Status.Problems[0]) }
	}
	queue := func(f func(s *aiv1.AgentTaskStatus)) change {
		return func(_ *aiv1.AgentProject, tasks []aiv1.AgentTask) { f(&tasks[0].Status) }
	}
	timed := aiv1.Prompt{ID: "Q1", State: aiv1.PromptOpen, AnswerAt: ptrAgo(-time.Hour), Source: aiv1.PromptSource{Kind: aiv1.PromptAssessment, IssueIID: 12}}
	question := timed
	question.Source.Kind = aiv1.PromptNeedsInput
	pilotRuns := func(_ *aiv1.AgentProject, tasks []aiv1.AgentTask) {
		tasks[2].Spec.RunRequest = 3
		tasks[2].Spec.Source.PilotEvents = []aiv1.PilotEvent{{Key: "stuck/12/", IssueIID: 12, Request: 3}}
		tasks[2].Status.Phase, tasks[2].Status.Run.ActiveRunRequest, tasks[2].Status.Run.ObservedRunRequest = aiv1.TaskPhaseRunning, 3, 2
	}
	// red: the default branch is red on issue 40, which stops the queue. The
	// pilot tried once on either.
	red := func(ap *aiv1.AgentProject, tasks []aiv1.AgentTask) {
		ap.Status.MainHealth = &aiv1.MainHealthStatus{State: aiv1.MainHealthRed, IssueIID: 40}
		st := &tasks[0].Status
		st.Problems[0].IssueIID, st.Problems[0].Kind = 0, string(aiv1.PauseMainRed)
		st.Autopilot.Phase, st.Autopilot.PauseKind = aiv1.AutopilotPaused, aiv1.PauseMainRed
		tasks[2].Status.Pilot.Tries = map[string]aiv1.PilotTries{
			"0/mainRed":  {Count: 1, LastAt: ptrAgo(20 * time.Minute), Actions: []aiv1.PilotTriedAction{{Tool: "retryPipeline", At: ago(20 * time.Minute)}}},
			"40/mainRed": {Count: 1, LastAt: ptrAgo(40 * time.Minute), Actions: []aiv1.PilotTriedAction{{Tool: "retry", At: ago(40 * time.Minute)}}},
		}
	}
	for name, tc := range map[string]struct {
		tries   int32
		changes []change
		used    int32
		action  string
		running bool
		next    string
		// at is when it is handed over, from now; 0: not by time.
		at time.Duration
	}{
		"no try":         {next: again, at: time.Hour},
		"the second try": {tries: 2, used: 2, action: "rebase", next: again, at: time.Hour},
		"its run is pending": {tries: 2, changes: []change{func(_ *aiv1.AgentProject, tasks []aiv1.AgentTask) { tasks[1].Spec.RunRequest = 2 }},
			used: 2, action: "rebase", running: true, next: checks, at: time.Hour},
		"a push not followed yet": {tries: 1, changes: []change{func(_ *aiv1.AgentProject, tasks []aiv1.AgentTask) {
			tasks[1].Status.Run.PushedSHA, tasks[1].Status.Run.LastResult = "abc", aiv1.RunResultSucceeded
		}}, used: 1, action: "rebase", running: true, next: checks, at: time.Hour},
		"without the CI loop": {tries: 1, changes: []change{func(ap *aiv1.AgentProject, tasks []aiv1.AgentTask) {
			ap.Spec.CI.Disabled = true
			tasks[1].Status.Run.PushedSHA, tasks[1].Status.Run.LastResult = "abc", aiv1.RunResultSucceeded
		}}, used: 1, action: "rebase", next: again, at: time.Hour},
		"tries used up": {tries: 3, used: 3, action: "rebase", next: last, at: time.Hour},
		"a usage limit": {tries: 1, changes: []change{func(_ *aiv1.AgentProject, tasks []aiv1.AgentTask) {
			tasks[1].Spec.RunRequest, tasks[1].Status.Run.DeferredUntil = 2, ptrAgo(-5*time.Hour)
		}}, used: 1, action: "rebase", running: true, next: checks, at: 7 * time.Hour},
		"a timed question": {tries: 2, changes: []change{pilotRuns, queue(func(s *aiv1.AgentTaskStatus) { s.Prompts = []aiv1.Prompt{timed} })},
			used: 2, action: "rebase", next: answers},
		"a timed question of its agent": {changes: []change{func(_ *aiv1.AgentProject, tasks []aiv1.AgentTask) { tasks[1].Status.Prompts = []aiv1.Prompt{question} }}, next: answers},
		"its answer is on the way": {changes: []change{func(_ *aiv1.AgentProject, tasks []aiv1.AgentTask) {
			tasks[1].Status.Prompts = []aiv1.Prompt{question}
			tasks[1].Spec.Source.PromptAnswers = []aiv1.PromptAnswerDelivery{{Prompt: "Q1"}}
		}}, next: again, at: time.Hour},
		"the pilot runs": {tries: 1, changes: []change{pilotRuns}, used: 1, action: "rebase", next: looks, at: time.Hour},
		"no pilot":       {changes: []change{func(_ *aiv1.AgentProject, tasks []aiv1.AgentTask) { tasks[2].Spec.QueueTask = "" }}, at: time.Hour},
		"escalateAfter 0": {changes: []change{func(ap *aiv1.AgentProject, _ []aiv1.AgentTask) {
			ap.Spec.Pilot.EscalateAfter = &metav1.Duration{}
		}}, next: again},
		"an owner paused the queue": {changes: []change{queue(func(s *aiv1.AgentTaskStatus) {
			s.Autopilot.Phase, s.Autopilot.PauseKind = aiv1.AutopilotPaused, aiv1.PauseOwner
		})}, next: again},
		"not recorded yet":   {changes: []change{queue(func(s *aiv1.AgentTaskStatus) { s.Problems = nil })}, next: again},
		"red default branch": {changes: []change{red}, used: 2, action: "retry the pipeline", next: again, at: time.Hour},
		"red, an active issue waits for a limit": {changes: []change{red, func(_ *aiv1.AgentProject, tasks []aiv1.AgentTask) {
			tasks[0].Status.Autopilot.Items[0].Hold = nil
			tasks[0].Status.Autopilot.MainRedFix = &aiv1.AutopilotItem{IID: 40, State: aiv1.AutopilotItemActive}
			tasks[1].Spec.RunRequest, tasks[1].Status.Run.DeferredUntil = 2, ptrAgo(-5*time.Hour)
		}}, used: 2, action: "retry the pipeline", next: again, at: 7 * time.Hour},
		"red, a milestone looks after it": {changes: []change{func(ap *aiv1.AgentProject, tasks []aiv1.AgentTask) {
			ap.Status.MainHealth = &aiv1.MainHealthStatus{State: aiv1.MainHealthRed, IssueIID: 40}
			tasks[0].Status.Problems[0].Kind = string(aiv1.PauseMainRed)
			tasks[3] = aiv1.AgentTask{Spec: aiv1.AgentTaskSpec{Type: aiv1.TaskTypeSpec, Autopilot: true, Milestone: &aiv1.MilestoneRef{IID: 3}},
				Status: aiv1.AgentTaskStatus{Autopilot: &aiv1.AutopilotStatus{Phase: aiv1.AutopilotRunning}, Problems: []aiv1.ProblemStatus{{IssueIID: 40}}}}
		}}, next: again},
	} {
		t.Run(name, func(t *testing.T) {
			tasks := append(heldQueue(nil), aiv1.AgentTask{})
			if tc.tries > 0 {
				tasks = append(triedQueue(tc.tries), aiv1.AgentTask{})
			}
			ap := &aiv1.AgentProject{}
			for _, f := range tc.changes {
				f(ap, tasks)
			}
			now := time.Now()
			got := looseProblems(ap, &tasks[0], queuePilot(tasks, "orbit-queue"), tasks, looseStateOf(&tasks[0], tasks, now), now)
			if len(got) == 0 {
				t.Fatal("no problem")
			}
			r := got[0]
			if r.Section != LooseSectionOnIt || r.Next != tc.next {
				t.Errorf("section %q, next %q, want %q", r.Section, r.Next, tc.next)
			}
			if tc.used == 0 {
				if r.Try != nil {
					t.Errorf("try %+v", r.Try)
				}
			} else if r.Try == nil || r.Try.Used != tc.used || r.Try.Max != 3 || r.Try.Action != tc.action || r.Try.Running != tc.running ||
				r.Try.At == nil || now.Sub(r.Try.At.Time) > 21*time.Minute {
				t.Errorf("try %+v", r.Try)
			}
			if (r.HandOverAt != nil) != (tc.at != 0) {
				t.Fatalf("handed over at %v, want in %v", r.HandOverAt, tc.at)
			}
			if tc.at != 0 && r.HandOverAt.Sub(now.Add(tc.at)).Abs() > 5*time.Second {
				t.Errorf("handed over at %v, want in %v", r.HandOverAt, tc.at)
			}
		})
	}
	for name, f := range map[string]change{
		"handed over": record(handedOver(time.Minute)),
		"left":        record(func(e *aiv1.ProblemStatus) { e.LeftByOwner = true }),
	} {
		tasks := triedQueue(2)
		f(nil, tasks)
		now := time.Now()
		r := looseProblems(&aiv1.AgentProject{}, &tasks[0], &tasks[2], tasks, looseStateOf(&tasks[0], tasks, now), now)[0]
		if r.Section != LooseSectionNeedsYou || r.Try != nil || r.Next != "" || r.HandOverAt != nil {
			t.Errorf("%s: %+v", name, r)
		}
	}
}
