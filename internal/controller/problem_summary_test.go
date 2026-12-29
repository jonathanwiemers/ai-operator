package controller

import (
	"slices"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
)

// #2 and #4 wait for the skipped #1: the entry names them and the ways out.
func TestProblemSummaryOfAStuckMilestone(t *testing.T) {
	e := newAutopilotEnv(t)
	docs := e.gl.AddIssue(4, "Docs", "ai-generated", "agent::draft")
	m := e.gl.Milestones[0]
	docs.Milestone, docs.Description = &m, "Write it.\n<!-- ai-operator:key=docs -->"
	e.patchStatus(specTaskName, func(s *aiv1.AgentTaskStatus) {
		s.Plan = append(s.Plan, aiv1.PlannedIssue{Key: "docs", IID: 4, Title: "Docs", DependsOn: []int64{1}})
	})
	e.reconcile()
	e.say(e.autopilot().TrackingIssueIID, gitlab.User{ID: 1, Username: "jonathan"}, "/agent: skip #1")
	s := e.problemOn(specTaskName, 0).Summary
	if s == nil || s.What != "#2 and #4 wait for #1, which was skipped." || s.By != aiv1.SummaryByOperator || s.Confidence != aiv1.ProblemKnown {
		t.Fatalf("summary %+v", s)
	}
	var cmds []string
	for _, f := range s.Fixes {
		if f.Command != "" {
			cmds = append(cmds, f.Command)
		}
	}
	if want := []string{"/agent unskip #1", "/agent startAnyway #2", "/agent startAnyway #4"}; !slices.Equal(cmds, want) {
		t.Fatalf("fixes %q, want %q", cmds, want)
	}
	if got, want := e.autopilot().PausedReason, "nothing can start: #2 waits for the skipped #1, #4 waits for the skipped #1; merge the issues"; !strings.HasPrefix(got, want) {
		t.Fatalf("the pause reason changed: %q", got)
	}

	// The same facts keep the text and its time; a poll that does not look
	// for an issue to start keeps it too.
	at := s.At
	e.later(10 * time.Minute)
	if s := e.problemOn(specTaskName, 0).Summary; !s.At.Equal(&at) {
		t.Fatalf("rewritten without a change: %+v", s)
	}
	st := e.tasks()[specTaskName]
	rec := problemRecord{spec: e.project().Spec.WithDefaults(), st: &st, pilot: &aiv1.AgentTask{}, now: metav1.NewTime(e.gl.Clock)}
	if got := rec.next()[0].Summary; got.What != s.What || !got.At.Equal(&at) {
		t.Fatalf("no waits known: %+v", got)
	}

	// An owner lets one start: it is no problem any more.
	e.say(e.autopilot().TrackingIssueIID, gitlab.User{ID: 1, Username: "jonathan"}, "/agent startAnyway #2")
	e.wantProblems("#2 starts", specTaskName)
}

func TestProblemSummaryFollowsTheFacts(t *testing.T) {
	rec, _ := heldRecord()
	rec.st.Status.Problems = nil
	rec.st.Status.Autopilot.Items[0].Hold.Reason = "CI of !9 is red"
	rec.tasks[1].Spec.Issue = &aiv1.IssueRef{IID: 1, Title: "Add login"}
	rec.tasks[1].Status.CI.PipelineID, rec.tasks[1].Status.CI.FailedJobs = 7, []string{"lint"}
	next := func() *aiv1.ProblemSummary {
		t.Helper()
		rec.st.Status.Problems = rec.next()
		rec.now = metav1.NewTime(rec.now.Add(time.Minute))
		return rec.st.Status.Problems[0].Summary
	}
	first := next()
	if first.What != "#1 (Add login) cannot be merged: its pipeline is red." || first.Why != "CI of !9 is red. Failed jobs: `lint`." || first.Limits != "" {
		t.Fatalf("summary %+v", first)
	}
	if s := next(); !s.At.Equal(&first.At) {
		t.Fatalf("no new facts: %+v", s)
	}
	rec.tasks[1].Status.CI.FailedJobs = []string{"test"}
	if s := next(); s.At.Equal(&first.At) || !strings.Contains(s.Why, "`test`") {
		t.Fatalf("other failed jobs: %+v", s)
	}

	pilots := aiv1.ProblemSummary{What: "The cache is corrupt.", By: aiv1.SummaryByPilot, At: rec.now}
	rec.st.Status.Problems[0].Summary = &pilots
	rec.tasks[1].Status.CI.FailedJobs = []string{"build"}
	if s := next(); s.What != pilots.What || s.By != aiv1.SummaryByPilot {
		t.Fatalf("the pilot's summary stays: %+v", s)
	}
}

func TestProblemSummaryReasons(t *testing.T) {
	rec, _ := heldRecord()
	rec.st.Status.Autopilot.Items[0].Hold = nil
	entry := aiv1.ProblemStatus{IssueIID: 1}
	rec.st.Status.Prompts = []aiv1.Prompt{{ID: "Q1", State: aiv1.PromptOpen, Question: "Which API?", Source: aiv1.PromptSource{Kind: aiv1.PromptAssessment, IssueIID: 1}}}
	want := func(want string) {
		t.Helper()
		if got := rec.reason(entry); got != want {
			t.Errorf("reason %q, want %q", got, want)
		}
	}
	want("Which API?")
	stalled := metav1.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	for msg, text := range map[string]string{
		"no log line for 42m in step build":                      "no log line in step build",
		"pod pending for 1h5m":                                   "pod pending",
		"container agent in CrashLoopBackOff, 1h0m into the run": "container agent in CrashLoopBackOff",
	} {
		rec.tasks[1].Status.Conditions = []metav1.Condition{{Type: aiv1.ConditionStalled, Status: metav1.ConditionTrue, Message: msg, LastTransitionTime: stalled}}
		want(text + " (stalled since 2026-12-27 10:00 UTC)")
	}
	// An overdue command: no growing age, and never the command.
	for _, msg := range []string{"one command for 16m (limit 10m): Bash make @all", "one command for 1h16m (limit 10m): Bash make @all"} {
		rec.tasks[1].Status.Conditions = []metav1.Condition{{Type: aiv1.ConditionStalled, Status: metav1.ConditionTrue, Reason: aiv1.StallReasonOverdue, Message: msg, LastTransitionTime: stalled}}
		want("one command (limit 10m) (stalled since 2026-12-27 10:00 UTC)")
	}
	rec.tasks[1].Status.Blocked = &aiv1.BlockedStatus{Reason: aiv1.BlockInfra, Message: "the pod was lost"}
	want("the pod was lost")
	entry.IssueIID = 9
	want("")
}

// The owners read why there is no deeper analysis.
func TestProblemSummaryLimits(t *testing.T) {
	for want, set := range map[string]func(*problemRecord){
		"there is no pilot": func(rec *problemRecord) { rec.pilot = nil },
		"is used up":        func(rec *problemRecord) { rec.pilot.Status.Run.CostUSD = rec.spec.Pilot.MaxBudgetUSD },
		"assessment failed": func(rec *problemRecord) { failAssessment(rec, before(time.Minute)) },
	} {
		rec, e := heldRecord()
		rec.st.Status.Problems = []aiv1.ProblemStatus{*e}
		set(rec)
		got := rec.next()[0]
		if got.HandedOverFor != aiv1.HandOverPilotUnavailable || !strings.Contains(got.Summary.Limits, want) {
			t.Errorf("%s: handed over for %q, limits %q", want, got.HandedOverFor, got.Summary.Limits)
		}
		// The hand-over stays when a pilot could look again, and so does why.
		again, _ := heldRecord()
		again.st.Status.Problems = []aiv1.ProblemStatus{got}
		if s := again.next()[0].Summary; !strings.Contains(s.Limits, want) {
			t.Errorf("%s: forgotten: %q", want, s.Limits)
		}
	}
}
