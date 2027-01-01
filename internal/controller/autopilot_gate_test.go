package controller

import (
	"testing"
	"time"

	"github.com/go-logr/logr"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
)

// A run that pushed nothing to its merge request leaves the issue in
// needs-input: the gate pauses for it, by run, with the cause. The config
// pause stays for a review label a human set by hand.
func TestGateNothingPushed(t *testing.T) {
	a := &autopilot{spec: aiv1.AgentProjectSpec{}.WithDefaults(), ap: &aiv1.AutopilotStatus{}, log: logr.Discard()}
	it := &aiv1.AutopilotItem{IID: 4, State: aiv1.AutopilotItemActive, MergeRequestIID: 9}
	run := aiv1.RunStatus{LastResult: aiv1.RunResultSucceeded, NeedsInputCause: aiv1.NeedsInputNothingPushed, NeedsInputURL: testNoteURL}
	task := &aiv1.AgentTask{Status: aiv1.AgentTaskStatus{Run: run}}
	for _, tc := range []struct {
		label  string
		kind   aiv1.PauseKind
		byRun  bool
		reason string
	}{
		{"agent::needs-input", aiv1.PauseNeedsInput, true, "#4 needs input: the run pushed no commits to the merge request (" + testNoteURL + ")"},
		{"agent::review", aiv1.PauseConfig, false, "#4 is in review without a pushed merge request"},
	} {
		t.Run(tc.label, func(t *testing.T) {
			got := a.gateCheck(it, gitlab.Issue{IID: 4, Labels: []string{tc.label}}, task)
			if got.state != gateFailed || got.kind != tc.kind || got.byRun != tc.byRun || got.reason != tc.reason {
				t.Fatalf("got %+v, want %s (byRun %t) %q", got, tc.kind, tc.byRun, tc.reason)
			}
		})
	}
}

// A broken areas file holds the merge in a project without reviewers too: the
// gate looks at the blocking findings before the missing reviewers.
func TestGateBlockingFindingsWithoutReviewers(t *testing.T) {
	spec := aiv1.AgentProjectSpec{}.WithDefaults()
	spec.Agents.Review.Reviewers = nil
	a := &autopilot{spec: spec, ap: &aiv1.AutopilotStatus{}, log: logr.Discard()}
	it := &aiv1.AutopilotItem{IID: 4, State: aiv1.AutopilotItemActive, MergeRequestIID: 9}
	task := &aiv1.AgentTask{Status: aiv1.AgentTaskStatus{Run: aiv1.RunStatus{LastResult: aiv1.RunResultSucceeded, PushedSHA: "abc", BlockingFindings: 1}}}
	got := a.gateCheck(it, gitlab.Issue{IID: 4, Labels: []string{"agent::review"}}, task)
	if got.state != gateFailed || got.kind != aiv1.PauseFindings || got.reason != "1 blocking review findings remain on !9" {
		t.Fatalf("got %+v, want %s", got, aiv1.PauseFindings)
	}
}

// The held #4 of !9 is on its way only while the merge gate lacks nothing but
// the end of a pipeline: each condition alone missing rules it out.
func TestOnItsWay(t *testing.T) {
	type state struct {
		a    *autopilot
		it   *aiv1.AutopilotItem
		task *aiv1.AgentTask
		mr   *gitlab.MergeRequest
	}
	companion := func(s state, ci aiv1.CIState) {
		s.task.Status.Run.Companions = []aiv1.CompanionRun{{Project: "g/infra", PushedSHA: "c1", ReviewedSHA: "c1"}}
		s.task.Status.CI.Companions = []aiv1.CompanionCI{{Project: "g/infra", SHA: "c1", State: ci}}
	}
	for name, tc := range map[string]struct {
		label  string // default: both the working and the review label
		mutate func(s state)
		want   bool
	}{
		"the pipeline runs":       {want: true},
		"the pipeline is pending": {mutate: func(s state) { s.task.Status.CI.State = aiv1.CIStatePending }, want: true},
		"no CI status yet":        {mutate: func(s state) { s.task.Status.CI = nil }, want: true},
		"CI of an older head":     {mutate: func(s state) { s.task.Status.CI.SHA, s.task.Status.CI.State = "old", aiv1.CIStateFailed }, want: true},
		"a companion still runs":  {mutate: func(s state) { s.task.Status.CI.State = aiv1.CIStateSuccess; companion(s, aiv1.CIStateRunning) }, want: true},
		"a companion has no CI":   {mutate: func(s state) { companion(s, aiv1.CIStateNone) }, want: true},
		"an owner's merge override": {mutate: func(s state) {
			s.task.Status.Run.BlockingFindings = 1
			s.a.ap.MergeOverride = &aiv1.MergeOverride{IssueIID: 4, SHA: "abc"}
		}, want: true},

		"home runs, a companion is red":      {mutate: func(s state) { companion(s, aiv1.CIStateFailed) }},
		"home runs, a companion is canceled": {mutate: func(s state) { companion(s, aiv1.CIStateCanceled) }},
		"home runs, a companion is fixed":    {mutate: func(s state) { companion(s, aiv1.CIStateFixing) }},
		"home is red, a companion runs":      {mutate: func(s state) { companion(s, aiv1.CIStateRunning); s.task.Status.CI.State = aiv1.CIStateFailed }},
		"an unreviewed companion":            {mutate: func(s state) { companion(s, aiv1.CIStateRunning); s.task.Status.Run.Companions[0].ReviewedSHA = "c0" }},
		"red pipeline":                       {mutate: func(s state) { s.task.Status.CI.State = aiv1.CIStateFailed }},
		"red like the default branch":        {mutate: func(s state) { s.task.Status.CI.State = aiv1.CIStateBaseFailing }},
		"canceled pipeline":                  {mutate: func(s state) { s.task.Status.CI.State = aiv1.CIStateCanceled }},
		"the agent fixes the pipeline":       {mutate: func(s state) { s.task.Status.CI.State = aiv1.CIStateFixing }},
		"the runner failed it for good": {mutate: func(s state) {
			s.task.Status.CI.PipelineID, s.task.Status.CI.Infra = 7, &aiv1.CIInfraRetry{PipelineID: 7}
		}},
		"green already":     {mutate: func(s state) { s.task.Status.CI.State = aiv1.CIStateSuccess }},
		"CI disabled":       {mutate: func(s state) { s.a.spec.CI.Disabled = true }},
		"a new run":         {mutate: func(s state) { s.task.Spec.RunRequest = 5 }},
		"a blocked run":     {mutate: func(s state) { s.task.Status.Blocked = &aiv1.BlockedStatus{} }},
		"a failed run":      {mutate: func(s state) { s.task.Status.Run.LastResult = aiv1.RunResultFailed }},
		"findings remain":   {mutate: func(s state) { s.task.Status.Run.BlockingFindings = 1 }},
		"reviewers failed":  {mutate: func(s state) { s.task.Status.Run.ReviewErrors = 1 }},
		"head not reviewed": {mutate: func(s state) { s.task.Status.Run.ReviewedSHA = "old" }},
		"a stalled run": {mutate: func(s state) {
			s.task.Status.Conditions = []metav1.Condition{{Type: aiv1.ConditionStalled, Status: metav1.ConditionTrue}}
		}},
		"no run can end it":  {mutate: func(s state) { s.it.Hold.ResumeWhenReady = false }},
		"needs input":        {label: "agent::needs-input"},
		"someone pushed":     {mutate: func(s state) { s.mr.SHA = "foreign" }},
		"closed by a person": {mutate: func(s state) { s.mr.State = "closed" }},
	} {
		labels := []string{"agent::working", "agent::review"}
		if tc.label != "" {
			labels = []string{tc.label}
		}
		for _, label := range labels {
			t.Run(name+" "+label, func(t *testing.T) {
				since := metav1.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
				now := since.Add(time.Hour)
				s := state{
					a:  &autopilot{r: &AgentProjectReconciler{Now: func() time.Time { return now }}, spec: aiv1.AgentProjectSpec{}.WithDefaults(), ap: &aiv1.AutopilotStatus{}, log: logr.Discard()},
					it: &aiv1.AutopilotItem{IID: 4, State: aiv1.AutopilotItemActive, MergeRequestIID: 9, Hold: &aiv1.ItemHold{Kind: aiv1.PauseFindings, ResumeWhenReady: true}},
					task: &aiv1.AgentTask{Status: aiv1.AgentTaskStatus{
						Run: aiv1.RunStatus{LastResult: aiv1.RunResultSucceeded, PushedSHA: "abc", ReviewedSHA: "abc"},
						CI:  &aiv1.CIStatus{SHA: "abc", State: aiv1.CIStateRunning},
					}},
					mr: &gitlab.MergeRequest{IID: 9, State: "opened", SHA: "abc"},
				}
				if tc.mutate != nil {
					tc.mutate(s)
				}
				is := gitlab.Issue{IID: 4, State: "opened", Labels: []string{label}}
				s.a.noteOnItsWay(s.it, is, s.task, s.mr)
				if got := s.it.Hold.OnItsWaySince; (got != nil) != tc.want || got != nil && !got.Time.Equal(now) {
					t.Fatalf("onItsWaySince = %v, want it set now: %t", got, tc.want)
				}
				// The time stays while it is so, and goes once it is not.
				s.it.Hold.OnItsWaySince = &since
				s.a.noteOnItsWay(s.it, is, s.task, s.mr)
				if got := s.it.Hold.OnItsWaySince; (got != nil) != tc.want || got != nil && !got.Equal(&since) {
					t.Fatalf("onItsWaySince = %v, want the old time kept: %t", got, tc.want)
				}
			})
		}
	}
}
