package ui

import (
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

func TestShortDuration(t *testing.T) {
	for d, want := range map[time.Duration]string{
		time.Minute:                 "1m",
		90 * time.Second:            "1m30s",
		2 * time.Hour:               "2h",
		2*time.Hour + 5*time.Minute: "2h5m",
		30 * time.Second:            "30s",
	} {
		if got := shortDuration(d); got != want {
			t.Errorf("shortDuration(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestStageOf(t *testing.T) {
	task := func(typ aiv1.TaskType, requested, observed int64, phase aiv1.TaskPhase, result aiv1.RunResult, ci *aiv1.CIStatus) *aiv1.AgentTask {
		return &aiv1.AgentTask{
			Spec: aiv1.AgentTaskSpec{Type: typ, RunRequest: requested},
			Status: aiv1.AgentTaskStatus{
				Phase: phase,
				Run:   aiv1.RunStatus{ObservedRunRequest: observed, LastResult: result},
				CI:    ci,
			},
		}
	}
	impl, spec := aiv1.TaskTypeImplement, aiv1.TaskTypeSpec
	cases := []struct {
		name string
		t    *aiv1.AgentTask
		want Stage
	}{
		{"new", task(impl, 0, 0, aiv1.TaskPhasePending, "", nil), StagePending},
		{"requested", task(impl, 1, 0, aiv1.TaskPhaseRunning, "", nil), StageWorking},
		{"follow-up requested", task(impl, 2, 1, aiv1.TaskPhaseIdle, aiv1.RunResultSucceeded, nil), StageWorking},
		{"queued", task(impl, 1, 0, aiv1.TaskPhaseQueued, "", nil), StageWaiting},
		{"usage limit", task(impl, 1, 0, aiv1.TaskPhaseWaiting, aiv1.RunResultDeferred, nil), StageWaiting},
		{"blocked", task(impl, 3, 1, aiv1.TaskPhaseBlocked, aiv1.RunResultFailed, nil), StageBlocked},
		{"questions", task(impl, 1, 1, aiv1.TaskPhaseIdle, aiv1.RunResultNeedsInput, nil), StageNeedsInput},
		{"failed", task(impl, 1, 1, aiv1.TaskPhaseIdle, aiv1.RunResultFailed, nil), StageFailed},
		{"pipeline running", task(impl, 1, 1, aiv1.TaskPhaseIdle, aiv1.RunResultSucceeded, &aiv1.CIStatus{State: aiv1.CIStateRunning}), StageCI},
		{"pipeline red for good", task(impl, 1, 1, aiv1.TaskPhaseIdle, aiv1.RunResultSucceeded, &aiv1.CIStatus{State: aiv1.CIStateFailed}), StageNeedsInput},
		{"green", task(impl, 1, 1, aiv1.TaskPhaseHibernated, aiv1.RunResultSucceeded, &aiv1.CIStatus{State: aiv1.CIStateSuccess}), StageReview},
		{"red on main too", task(impl, 1, 1, aiv1.TaskPhaseIdle, aiv1.RunResultSucceeded, &aiv1.CIStatus{State: aiv1.CIStateBaseFailing}), StageReview},
		{"planned", task(spec, 1, 1, aiv1.TaskPhaseIdle, aiv1.RunResultSucceeded, nil), StagePlanned},
	}
	for _, tc := range cases {
		if got := StageOf(tc.t, 10*time.Minute, time.Now()); got != tc.want {
			t.Errorf("%s: stage %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestStageOfPush(t *testing.T) {
	now := time.Now()
	pushed := func(ago time.Duration, ci *aiv1.CIStatus) *aiv1.AgentTask {
		at := metav1.NewTime(now.Add(-ago))
		return &aiv1.AgentTask{
			Spec: aiv1.AgentTaskSpec{Type: aiv1.TaskTypeImplement, RunRequest: 2},
			Status: aiv1.AgentTaskStatus{
				Phase: aiv1.TaskPhaseIdle,
				Run:   aiv1.RunStatus{ObservedRunRequest: 2, LastResult: aiv1.RunResultSucceeded, PushedSHA: "new", PushedAt: &at},
				CI:    ci,
			},
		}
	}
	const window = 10 * time.Minute
	cases := []struct {
		name     string
		t        *aiv1.AgentTask
		ciWindow time.Duration
		want     Stage
	}{
		{"no pipeline followed yet", pushed(time.Minute, nil), window, StageCI},
		{"previous commit's pipeline failed", pushed(time.Minute, &aiv1.CIStatus{SHA: "old", State: aiv1.CIStateFailed}), window, StageCI},
		{"pipeline of the push is green", pushed(time.Minute, &aiv1.CIStatus{SHA: "new", State: aiv1.CIStateSuccess}), window, StageReview},
		{"CI disabled", pushed(time.Minute, nil), 0, StageReview},
		// The issue went to review before the operator followed the push:
		// nothing will record its pipeline any more.
		{"push never followed", pushed(time.Hour, nil), window, StageReview},
		{"push never followed, old pipeline green", pushed(time.Hour, &aiv1.CIStatus{SHA: "old", State: aiv1.CIStateSuccess}), window, StageReview},
		{"push never followed, old pipeline being fixed", pushed(time.Hour, &aiv1.CIStatus{SHA: "old", State: aiv1.CIStateFixing}), window, StageReview},
		{"push never followed, old pipeline red", pushed(time.Hour, &aiv1.CIStatus{SHA: "old", State: aiv1.CIStateFailed}), window, StageReview},
	}
	for _, tc := range cases {
		if got := StageOf(tc.t, tc.ciWindow, now); got != tc.want {
			t.Errorf("%s: stage %q, want %q", tc.name, got, tc.want)
		}
	}

	suspended := pushed(time.Minute, nil)
	suspended.Spec.Suspend = true
	suspended.Spec.RunRequest = 3
	suspended.Status.Phase = aiv1.TaskPhaseHibernated
	if got := StageOf(suspended, window, now); got != StageWaiting {
		t.Errorf("suspended task with a requested run: stage %q, want %q", got, StageWaiting)
	}
}

func TestCIWindow(t *testing.T) {
	p := &aiv1.AgentProject{}
	if got := ciWindow(p); got != 11*time.Minute {
		t.Errorf("default: %v", got)
	}
	// A poll longer than the timeout: the operator follows the push on its
	// first poll after it.
	p.Spec.CI.NoPipelineTimeout = metav1.Duration{Duration: 3 * time.Minute}
	p.Spec.PollInterval = metav1.Duration{Duration: 15 * time.Minute}
	if got := ciWindow(p); got != 18*time.Minute {
		t.Errorf("configured: %v", got)
	}
	p.Spec.CI.Disabled = true
	if got := ciWindow(p); got != 0 {
		t.Errorf("disabled: %v", got)
	}
}

func TestAutopilotWaitingFor(t *testing.T) {
	ap := &aiv1.AutopilotStatus{Phase: aiv1.AutopilotPaused, PausedFor: 288, ResumeWhenReady: true}
	working := aiv1.AgentTask{Spec: aiv1.AgentTaskSpec{Issue: &aiv1.IssueRef{IID: 288}, RunRequest: 3}, Status: aiv1.AgentTaskStatus{Run: aiv1.RunStatus{ObservedRunRequest: 2}}}
	idle := working
	idle.Spec.RunRequest = 2
	if got := waitingFor(ap, []aiv1.AgentTask{working}); got != 288 {
		t.Fatalf("a run works on the paused issue: %d", got)
	}
	if got := waitingFor(ap, []aiv1.AgentTask{idle}); got != 0 {
		t.Fatalf("no run: the pause needs a human: %d", got)
	}
	needsHuman := *ap
	needsHuman.ResumeWhenReady = false
	if got := waitingFor(&needsHuman, []aiv1.AgentTask{working}); got != 0 {
		t.Fatalf("a pause that does not end by itself: %d", got)
	}
}

func TestSummarizeMilestoneCounts(t *testing.T) {
	p := &aiv1.AgentProject{Status: aiv1.AgentProjectStatus{ActiveMilestones: 6}}
	s := summarize(p, nil, time.Now())
	if s.ActiveMilestones != 6 {
		t.Fatalf("count = %d active", s.ActiveMilestones)
	}
}

// TestSummarizeUsageCap: the summary carries status.usageCapPercent and the
// hold only while UsageCapHold reports it ahead of now.
func TestSummarizeUsageCap(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	until := metav1.NewTime(now.Add(2 * time.Hour))
	cap := &aiv1.UsageCap{Engine: aiv1.EngineClaude, Window: "five_hour", Percent: 82, CapPercent: 80, Until: until}
	p := &aiv1.AgentProject{Status: aiv1.AgentProjectStatus{UsageCapPercent: 80, UsageCap: cap}}
	s := summarize(p, nil, now)
	if s.UsageCapPercent != 80 {
		t.Fatalf("usageCapPercent = %d, want 80", s.UsageCapPercent)
	}
	if s.UsageCap == nil || s.UsageCap.Window != "five_hour" || s.UsageCap.Percent != 82 ||
		s.UsageCap.CapPercent != 80 || !s.UsageCap.Until.Equal(&until) {
		t.Fatalf("usageCap = %+v, want the hold", s.UsageCap)
	}
	s = summarize(p, nil, until.Add(time.Minute))
	if s.UsageCap != nil {
		t.Fatalf("usageCap = %+v after until, want nil", s.UsageCap)
	}
	if s.UsageCapPercent != 80 {
		t.Fatalf("usageCapPercent = %d after until, want 80", s.UsageCapPercent)
	}
}

func TestDetailHidesTheQueueAndLessonsTasks(t *testing.T) {
	p := &aiv1.AgentProject{}
	p.Name = "shop"
	loose := aiv1.AgentTask{Spec: aiv1.AgentTaskSpec{Type: aiv1.TaskTypeImplement, Issue: &aiv1.IssueRef{IID: 7, Title: "Loose"}},
		Name: "shop-7-loose"}
	queueTask := aiv1.AgentTask{Spec: aiv1.AgentTaskSpec{Type: aiv1.TaskTypeQueue},
		Status: aiv1.AgentTaskStatus{Autopilot: &aiv1.AutopilotStatus{Phase: aiv1.AutopilotRunning, TrackingIssueIID: 9}},
		Name:   "shop-loose-issues"}
	lessons := aiv1.AgentTask{Spec: aiv1.AgentTaskSpec{Type: aiv1.TaskTypeLessons}, Name: "shop-lessons"}
	d := detail(p, []aiv1.AgentTask{loose, queueTask, lessons}, time.Now())
	if len(d.Unplanned) != 1 || d.Unplanned[0].Name != "shop-7-loose" {
		t.Fatalf("the Queue and Lessons tasks are not on the Unplanned board: %+v", d.Unplanned)
	}
	if len(d.Milestones) != 0 || len(d.Autopilots) != 0 {
		t.Fatalf("the Queue task is no milestone: %+v %+v", d.Milestones, d.Autopilots)
	}
}

// TestSummarizeLastActivityAt: the newest status.run.lastActivityTime of the
// tasks, a deferral's among them; nil without one.
func TestSummarizeLastActivityAt(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	at := func(d time.Duration) *metav1.Time { m := metav1.NewTime(now.Add(-d)); return &m }
	task := func(run aiv1.RunStatus) aiv1.AgentTask { return aiv1.AgentTask{Status: aiv1.AgentTaskStatus{Run: run}} }
	deferred := task(aiv1.RunStatus{LastActivityTime: at(time.Minute), DeferredUntil: at(-time.Hour), LastResult: aiv1.RunResultDeferred})
	cases := []struct {
		name  string
		tasks []aiv1.AgentTask
		want  *metav1.Time
	}{
		{"no tasks", nil, nil},
		{"tasks without lastActivityTime", []aiv1.AgentTask{task(aiv1.RunStatus{}), task(aiv1.RunStatus{})}, nil},
		{"the newest wins", []aiv1.AgentTask{task(aiv1.RunStatus{LastActivityTime: at(2 * time.Hour)}),
			task(aiv1.RunStatus{LastActivityTime: at(time.Hour)}), task(aiv1.RunStatus{}),
			task(aiv1.RunStatus{LastActivityTime: at(3 * time.Hour)})}, at(time.Hour)},
		{"a deferral counts", []aiv1.AgentTask{task(aiv1.RunStatus{LastActivityTime: at(time.Hour)}), deferred}, at(time.Minute)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := summarize(&aiv1.AgentProject{}, c.tasks, now).LastActivityAt
			if (got == nil) != (c.want == nil) || (got != nil && !got.Equal(c.want)) {
				t.Fatalf("lastActivityAt = %v, want %v", got, c.want)
			}
		})
	}
}
