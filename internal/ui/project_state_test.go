package ui

import (
	"slices"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// stateNow is the fixed now of the state tests: 14:00 UTC.
var stateNow = time.Date(2026, 12, 29, 14, 0, 0, 0, time.UTC)

// minutesAgo is n minutes before stateNow, a negative n after it.
func minutesAgo(n int) *metav1.Time {
	return &metav1.Time{Time: stateNow.Add(-time.Duration(n) * time.Minute)}
}

// stateTask is the Implement task of #iid of %12, with its first run requested.
func stateTask(iid int64, phase aiv1.TaskPhase, mutate func(*aiv1.AgentTask)) aiv1.AgentTask {
	t := aiv1.AgentTask{Namespace: "team-a", Name: "shop-" + string(rune('0'+iid)),
		Spec: aiv1.AgentTaskSpec{ProjectRef: "shop", Type: aiv1.TaskTypeImplement, RunRequest: 1,
			Issue: &aiv1.IssueRef{IID: iid}, Milestone: &aiv1.MilestoneRef{IID: 12, Title: "Checkout"}},
		Status: aiv1.AgentTaskStatus{Phase: phase}}
	if mutate != nil {
		mutate(&t)
	}
	return t
}

// stateRunning is stateTask with a run since ago minutes.
func stateRunning(iid int64, ago int, mutate func(*aiv1.AgentTask)) aiv1.AgentTask {
	return stateTask(iid, aiv1.TaskPhaseRunning, func(t *aiv1.AgentTask) {
		t.Status.Run.ActiveRunRequest, t.Status.Run.LastActivityTime = 1, minutesAgo(ago)
		if mutate != nil {
			mutate(t)
		}
	})
}

// stateSpec is the spec task of %12 with autopilot a.
func stateSpec(a *aiv1.AutopilotStatus) aiv1.AgentTask {
	return aiv1.AgentTask{Namespace: "team-a", Name: "shop-m12",
		Spec: aiv1.AgentTaskSpec{ProjectRef: "shop", Type: aiv1.TaskTypeSpec, RunRequest: 1, Autopilot: a != nil,
			Milestone: &aiv1.MilestoneRef{IID: 12, Title: "Checkout"}},
		Status: aiv1.AgentTaskStatus{Phase: aiv1.TaskPhaseHibernated, Autopilot: a,
			Run: aiv1.RunStatus{ObservedRunRequest: 1, LastResult: aiv1.RunResultSucceeded}}}
}

// statePilot is the pilot of %12.
func statePilot(ps *aiv1.PilotStatus, events ...aiv1.PilotEvent) aiv1.AgentTask {
	t := aiv1.AgentTask{Namespace: "team-a", Name: "shop-pilot", Spec: aiv1.AgentTaskSpec{ProjectRef: "shop", Type: aiv1.TaskTypeCoordinate,
		Autopilot: true, Milestone: &aiv1.MilestoneRef{IID: 12}}, Status: aiv1.AgentTaskStatus{Phase: aiv1.TaskPhaseIdle, Pilot: ps}}
	t.Spec.Source.PilotEvents = events
	return t
}

func inCommand(ago int) func(*aiv1.AgentTask) {
	return func(t *aiv1.AgentTask) {
		t.Status.Run.Activity = &aiv1.RunActivity{Tool: "Bash", Input: "make secret-build", Since: minutesAgo(ago), ProgressAt: minutesAgo(1)}
	}
}

func stalled(reason string, since int) func(*aiv1.AgentTask) {
	return func(t *aiv1.AgentTask) {
		t.Status.Conditions = []metav1.Condition{{Type: aiv1.ConditionStalled, Status: metav1.ConditionTrue, Reason: reason, LastTransitionTime: *minutesAgo(since)}}
	}
}

func both(fs ...func(*aiv1.AgentTask)) func(*aiv1.AgentTask) {
	return func(t *aiv1.AgentTask) {
		for _, f := range fs {
			f(t)
		}
	}
}

func autopilotOf(phase aiv1.AutopilotPhase, items ...aiv1.AutopilotItem) *aiv1.AutopilotStatus {
	return &aiv1.AutopilotStatus{Phase: phase, Items: items}
}

func item(iid int64, state aiv1.AutopilotItemState) aiv1.AutopilotItem {
	return aiv1.AutopilotItem{IID: iid, State: state}
}

// at is the JSON time n minutes before stateNow.
func atJSON(n int) string { return `"` + minutesAgo(n).UTC().Format(time.RFC3339) + `"` }

func TestProjectStateRuns(t *testing.T) {
	spec := func(mutate func(*aiv1.AgentTask)) aiv1.AgentTask {
		s := stateSpec(nil)
		s.Status.Phase, s.Status.Run = aiv1.TaskPhaseRunning, aiv1.RunStatus{ActiveRunRequest: 1, LastActivityTime: minutesAgo(4)}
		if mutate != nil {
			mutate(&s)
		}
		return s
	}
	needs := &StateNeeds{Count: 1, IssueIID: 7, Since: &minutesAgo(120).Time}
	for name, c := range map[string]struct {
		tasks []aiv1.AgentTask
		needs *StateNeeds
		want  string
	}{
		"no tasks": {want: `{"state":"idle"}`},
		"working, no activity (an older agent image)": {tasks: []aiv1.AgentTask{stateRunning(3, 112, nil)},
			want: `{"state":"working","runs":1,"run":{"state":"working","issueIID":3,"milestoneIID":12,"task":"shop-3","since":` + atJSON(112) + `}}`},
		"the pod starts: no start of the run": {tasks: []aiv1.AgentTask{stateTask(3, aiv1.TaskPhaseRunning, func(t *aiv1.AgentTask) { t.Status.Run.LastActivityTime = minutesAgo(500) })},
			want: `{"state":"working","runs":1,"run":{"state":"working","issueIID":3,"milestoneIID":12,"task":"shop-3"}}`},
		"a command of 10 minutes is not slow yet": {tasks: []aiv1.AgentTask{stateRunning(3, 60, inCommand(10))},
			want: `{"state":"working","runs":1,"run":{"state":"working","issueIID":3,"milestoneIID":12,"task":"shop-3","since":` + atJSON(60) + `,"progressAt":` + atJSON(1) + `},
				"nextSlow":{"state":"slow","issueIID":3,"milestoneIID":12,"task":"shop-3","since":` + atJSON(10) + `,"command":true,"progressAt":` + atJSON(1) + `}}`},
		"slow": {tasks: []aiv1.AgentTask{stateRunning(3, 60, inCommand(12))},
			want: `{"state":"slow","runs":1,"run":{"state":"slow","issueIID":3,"milestoneIID":12,"task":"shop-3","since":` + atJSON(12) + `,"command":true,"progressAt":` + atJSON(1) + `}}`},
		"slow before the longest running": {tasks: []aiv1.AgentTask{stateRunning(2, 300, nil), stateRunning(3, 60, inCommand(12))},
			want: `{"state":"slow","runs":2,"run":{"state":"slow","issueIID":3,"milestoneIID":12,"task":"shop-3","since":` + atJSON(12) + `,"command":true,"progressAt":` + atJSON(1) + `}}`},
		"overdue before slow": {tasks: []aiv1.AgentTask{stateRunning(2, 60, inCommand(14)), stateRunning(3, 50, stalled("Silent", 5))},
			want: `{"state":"overdue","runs":2,"run":{"state":"overdue","issueIID":3,"milestoneIID":12,"task":"shop-3","since":` + atJSON(5) + `,"action":"restart"}}`},
		"the longest running of two": {tasks: []aiv1.AgentTask{stateRunning(2, 30, nil), stateRunning(3, 60, nil)},
			want: `{"state":"working","runs":2,"run":{"state":"working","issueIID":3,"milestoneIID":12,"task":"shop-3","since":` + atJSON(60) + `}}`},
		"planning": {tasks: []aiv1.AgentTask{spec(nil)},
			want: `{"state":"working","runs":1,"run":{"state":"working","milestoneIID":12,"task":"shop-m12","since":` + atJSON(4) + `}}`},
		"a stalled planning run has no pilot": {tasks: []aiv1.AgentTask{spec(stalled("Silent", 2)), statePilot(nil)},
			want: `{"state":"overdue","runs":1,"run":{"state":"overdue","milestoneIID":12,"task":"shop-m12","since":` + atJSON(2) + `,"action":"restart"}}`},
		"a pilot run alone is no work": {tasks: []aiv1.AgentTask{func() aiv1.AgentTask {
			p := statePilot(nil)
			p.Spec.RunRequest, p.Status.Phase, p.Status.Run.ActiveRunRequest = 1, aiv1.TaskPhaseRunning, 1
			return p
		}()}, want: `{"state":"idle"}`},
		"needs you says what still runs": {tasks: []aiv1.AgentTask{stateRunning(3, 60, stalled("Silent", 5))}, needs: needs,
			want: `{"state":"needsYou","needs":{"count":1,"issueIID":7,"since":` + atJSON(120) + `},"runs":1,
				"run":{"state":"overdue","issueIID":3,"milestoneIID":12,"task":"shop-3","since":` + atJSON(5) + `,"action":"restart"}}`},
		"needs you before waiting": {tasks: []aiv1.AgentTask{stateTask(3, aiv1.TaskPhaseQueued, nil)}, needs: needs,
			want: `{"state":"needsYou","needs":{"count":1,"issueIID":7,"since":` + atJSON(120) + `}}`},
	} {
		t.Run(name, func(t *testing.T) {
			sameJSON(t, projectState(&aiv1.AgentProject{Namespace: "team-a", Name: "shop"}, c.tasks, c.needs, stateNow), c.want)
		})
	}
}

// TestProjectStateOverdueAction: what happens about an overdue command, from
// the keys of its two events and what the pilot answered.
func TestProjectStateOverdueAction(t *testing.T) {
	key := func(since int, second bool) string { return aiv1.RunStalledKey(3, minutesAgo(since).Time, second) }
	restart := []aiv1.PilotAction{{Tool: "restartRun", IssueIID: 3}}
	recommended := []aiv1.PilotProposal{{Options: []aiv1.PromptOption{{Recommended: true, Actions: restart}}}}
	for name, c := range map[string]struct {
		since  int
		reason string
		pilot  *aiv1.PilotStatus
		events []aiv1.PilotEvent
		mode   aiv1.PilotAutonomy
		want   OverdueAction
	}{
		"not handed over yet":         {since: 1, want: OverduePilotLooks},
		"the pilot's run looks":       {since: 5, pilot: &aiv1.PilotStatus{Events: []string{key(5, false)}}, events: []aiv1.PilotEvent{{Key: key(5, false), Request: 1}}, want: OverduePilotLooks},
		"left alone, one look ahead":  {since: 5, pilot: &aiv1.PilotStatus{Events: []string{key(5, false)}}, want: OverduePilotAgain},
		"the same after a try":        {since: 5, pilot: &aiv1.PilotStatus{Events: []string{key(5, false) + "~1"}}, want: OverduePilotAgain},
		"another stall's event":       {since: 5, pilot: &aiv1.PilotStatus{Events: []string{key(50, false)}}, want: OverduePilotLooks},
		"the second look is due":      {since: 15, pilot: &aiv1.PilotStatus{Events: []string{key(15, false)}}, want: OverduePilotLooks},
		"left alone twice":            {since: 20, pilot: &aiv1.PilotStatus{Events: []string{key(20, false), key(20, true)}}, want: OverduePilotLeft},
		"silent gets no second look":  {since: 5, reason: "Silent", pilot: &aiv1.PilotStatus{Events: []string{key(5, false)}}, want: OverduePilotLeft},
		"an accepted restart":         {since: 5, pilot: &aiv1.PilotStatus{Accepted: []aiv1.PilotProposal{{Actions: restart}}}, want: OverduePilotRestarts},
		"a managing pilot recommends": {since: 5, pilot: &aiv1.PilotStatus{Proposed: recommended}, want: OverduePilotRestarts},
		"a proposing pilot asks":      {since: 5, mode: aiv1.PilotPropose, pilot: &aiv1.PilotStatus{Proposed: recommended}, want: OverduePilotLooks},
		"restarted, not started yet":  {since: 5, pilot: &aiv1.PilotStatus{Acted: []aiv1.PilotActed{{At: *minutesAgo(1), Ran: true, Issues: []int64{3}, Lines: []string{"- **restartRun** #3: done"}}}}, want: OverduePilotRestarts},
		"an earlier stall's restart":  {since: 5, pilot: &aiv1.PilotStatus{Acted: []aiv1.PilotActed{{At: *minutesAgo(9), Ran: true, Issues: []int64{3}, Lines: []string{"- **restartRun** #3: done"}}}}, want: OverduePilotLooks},
	} {
		t.Run(name, func(t *testing.T) {
			reason := c.reason
			if reason == "" {
				reason = aiv1.StallReasonOverdue
			}
			p := &aiv1.AgentProject{Namespace: "team-a", Name: "shop"}
			p.Spec.Pilot.Autonomy = c.mode
			s := projectState(p, []aiv1.AgentTask{stateRunning(3, 60, both(inCommand(c.since+15), stalled(reason, c.since))), statePilot(c.pilot, c.events...)}, nil, stateNow)
			if s.State != ProjectOverdue || s.Run.Action != c.want {
				t.Fatalf("state %s, action %q, want %q", s.State, s.Run.Action, c.want)
			}
			if again := s.Run.LooksAt; (again != nil) != (c.want == OverduePilotAgain) || again != nil && !again.Equal(minutesAgo(c.since-15).Time) {
				t.Errorf("looks again at %v", again)
			}
			// An overdue command counts from its own start, a silent run from the stall's.
			want := c.since
			if s.Run.Command {
				want += 15
			}
			if s.Run.Command != (reason == aiv1.StallReasonOverdue) || !s.Run.Since.Equal(minutesAgo(want).Time) {
				t.Errorf("since %v, command %v", s.Run.Since, s.Run.Command)
			}
		})
	}
}

func TestProjectStateWaits(t *testing.T) {
	deferred := func(reason aiv1.BlockReason, in int) func(*aiv1.AgentTask) {
		return func(t *aiv1.AgentTask) {
			t.Status.Run.BlockReason, t.Status.Run.DeferredUntil = reason, minutesAgo(-in)
		}
	}
	ci := func(iid int64, ended int) aiv1.AgentTask {
		return stateTask(iid, aiv1.TaskPhaseHibernated, func(t *aiv1.AgentTask) {
			t.Status.Run = aiv1.RunStatus{ObservedRunRequest: 1, LastResult: aiv1.RunResultSucceeded, LastActivityTime: minutesAgo(ended)}
			t.Status.CI = &aiv1.CIStatus{State: aiv1.CIStateRunning}
		})
	}
	paused := autopilotOf(aiv1.AutopilotPaused, item(3, aiv1.AutopilotItemActive))
	paused.PausedAt, paused.PausedFor, paused.PauseKind = minutesAgo(90), 3, aiv1.PauseCIRed
	budget := paused.DeepCopy()
	budget.PauseKind = aiv1.PauseBudget
	held := item(3, aiv1.AutopilotItemActive)
	held.Hold = &aiv1.ItemHold{Kind: aiv1.PauseCIRed, Since: *minutesAgo(30)}
	behind := stateSpec(autopilotOf(aiv1.AutopilotRunning))
	behind.Spec.RunRequest, behind.Spec.QueuedBehind, behind.Status.Run = 0, []int64{11, 10}, aiv1.RunStatus{}
	next := stateSpec(autopilotOf(aiv1.AutopilotRunning, item(1, aiv1.AutopilotItemMerged), item(3, aiv1.AutopilotItemPending), item(4, aiv1.AutopilotItemPending)))
	usageCap := aiv1.AgentProjectStatus{UsageCap: &aiv1.UsageCap{Engine: "claude", Until: *minutesAgo(-40)}}
	limits := aiv1.AgentProjectStatus{UsageLimits: []aiv1.UsageLimit{{Engine: "codex", Until: *minutesAgo(-90)}, {Engine: "claude", Until: *minutesAgo(-40)}, {Engine: "cursor", Until: *minutesAgo(5)}}}
	const at12 = `"milestoneIID":12`

	for name, c := range map[string]struct {
		tasks   []aiv1.AgentTask
		status  aiv1.AgentProjectStatus
		suspend bool
		want    string // the wait, "" for idle
	}{
		// Acceptance 10.
		"a usage limit until 14:40": {tasks: []aiv1.AgentTask{stateTask(3, aiv1.TaskPhaseWaiting, deferred(aiv1.BlockQuota, 40))},
			want: `{"kind":"usageLimit","issueIID":3,` + at12 + `,"until":"2026-12-29T14:40:00Z"}`},
		"the limit that ends first": {tasks: []aiv1.AgentTask{stateTask(2, aiv1.TaskPhaseWaiting, deferred(aiv1.BlockQuota, 60)), stateTask(3, aiv1.TaskPhaseWaiting, deferred(aiv1.BlockGitLab, 5))},
			want: `{"kind":"gitlabLimit","issueIID":3,` + at12 + `,"until":` + atJSON(-5) + `}`},
		"the usage cap holds a run": {tasks: []aiv1.AgentTask{stateTask(3, aiv1.TaskPhaseWaiting, nil)}, status: usageCap,
			want: `{"kind":"usageLimit","issueIID":3,` + at12 + `,"until":` + atJSON(-40) + `}`},
		"the usage cap, the next issue": {tasks: []aiv1.AgentTask{next}, status: usageCap,
			want: `{"kind":"usageLimit","issueIID":3,` + at12 + `,"until":` + atJSON(-40) + `}`},
		"the engine's limit, the next issue": {tasks: []aiv1.AgentTask{next}, status: limits,
			want: `{"kind":"usageLimit","issueIID":3,` + at12 + `,"until":` + atJSON(-40) + `}`},
		"the engine's limit is not in the way of CI": {tasks: []aiv1.AgentTask{next, ci(2, 8)}, status: limits,
			want: `{"kind":"ci","issueIID":2,` + at12 + `,"since":` + atJSON(8) + `}`},
		"an engine's limit without work": {status: limits},
		"the project's GitLab limit": {tasks: []aiv1.AgentTask{next}, status: aiv1.AgentProjectStatus{GitLab: &aiv1.GitLabProjectStatus{RateLimit: &aiv1.GitLabRateLimitStatus{LimitedUntil: minutesAgo(-7)}}},
			want: `{"kind":"gitlabLimit","issueIID":3,` + at12 + `,"until":` + atJSON(-7) + `}`},
		"out of memory": {tasks: []aiv1.AgentTask{stateTask(3, aiv1.TaskPhaseWaiting, deferred("", 1))},
			want: `{"kind":"retry","issueIID":3,` + at12 + `,"until":` + atJSON(-1) + `}`},
		"a used budget": {tasks: []aiv1.AgentTask{stateTask(3, aiv1.TaskPhaseWaiting, func(t *aiv1.AgentTask) { t.Spec.BudgetStop = true })},
			want: `{"kind":"budget","issueIID":3,` + at12 + `}`},
		"a budget pause": {tasks: []aiv1.AgentTask{stateSpec(budget)}, want: `{"kind":"budget","issueIID":3,` + at12 + `,"since":` + atJSON(90) + `}`},
		"a pause before CI": {tasks: []aiv1.AgentTask{stateSpec(paused), ci(2, 8)},
			want: `{"kind":"pause","issueIID":3,` + at12 + `,"since":` + atJSON(90) + `}`},
		"a suspended project":              {tasks: []aiv1.AgentTask{next}, suspend: true, want: `{"kind":"suspended"}`},
		"a suspended project without work": {suspend: true},
		"the longest wait for CI": {tasks: []aiv1.AgentTask{ci(2, 3), ci(3, 8)},
			want: `{"kind":"ci","issueIID":3,` + at12 + `,"since":` + atJSON(8) + `}`},
		"CI before a held issue": {tasks: []aiv1.AgentTask{stateSpec(autopilotOf(aiv1.AutopilotRunning, held)), ci(2, 8)},
			want: `{"kind":"ci","issueIID":2,` + at12 + `,"since":` + atJSON(8) + `}`},
		"a held issue": {tasks: []aiv1.AgentTask{stateSpec(autopilotOf(aiv1.AutopilotRunning, held))},
			want: `{"kind":"hold","issueIID":3,` + at12 + `,"since":` + atJSON(30) + `}`},
		"a free slot": {tasks: []aiv1.AgentTask{stateTask(3, aiv1.TaskPhaseQueued, func(t *aiv1.AgentTask) { t.Status.QueuedAt = minutesAgo(6) })},
			want: `{"kind":"slot","issueIID":3,` + at12 + `,"since":` + atJSON(6) + `}`},
		"an earlier milestone": {tasks: []aiv1.AgentTask{behind}, want: `{"kind":"milestone",` + at12 + `,"behindIID":10}`},
		"between two steps": {tasks: []aiv1.AgentTask{stateSpec(autopilotOf(aiv1.AutopilotRunning, item(3, aiv1.AutopilotItemActive)))},
			want: `{"kind":"operator","issueIID":3,` + at12 + `}`},
		"a milestone that is done": {tasks: []aiv1.AgentTask{stateSpec(autopilotOf(aiv1.AutopilotDone, item(3, aiv1.AutopilotItemMerged)))}},
		"a suspended task":         {tasks: []aiv1.AgentTask{stateTask(3, aiv1.TaskPhaseHibernated, func(t *aiv1.AgentTask) { t.Spec.Suspend = true })}},
	} {
		t.Run(name, func(t *testing.T) {
			p := &aiv1.AgentProject{Namespace: "team-a", Name: "shop", Status: c.status}
			p.Spec.Suspend = c.suspend
			s := projectState(p, c.tasks, nil, stateNow)
			if c.want == "" {
				if s.State != ProjectIdle || s.Wait != nil {
					t.Fatalf("state %s, wait %+v, want idle", s.State, s.Wait)
				}
				return
			}
			if s.State != ProjectWaiting {
				t.Fatalf("state %s, want waiting", s.State)
			}
			sameJSON(t, s.Wait, c.want)
		})
	}
	s := projectState(&aiv1.AgentProject{}, []aiv1.AgentTask{next}, nil, stateNow)
	sameJSON(t, s.Milestone, `{"iid":12,"title":"Checkout","merged":1,"total":3,"next":2}`)
}

// Only a limit of the engines the next issue can run on is in its way.
func TestProjectStateEngineLimit(t *testing.T) {
	queued := stateTask(3, aiv1.TaskPhaseQueued, nil)
	planned := stateSpec(nil)
	planned.Status.Plan = []aiv1.PlannedIssue{{IID: 3, Profile: "fast"}}
	limit := func(e aiv1.Engine, in int) aiv1.UsageLimit {
		return aiv1.UsageLimit{Engine: e, Until: *minutesAgo(-in)}
	}
	for name, c := range map[string]struct {
		tasks    []aiv1.AgentTask
		limits   []aiv1.UsageLimit
		fallback bool // of agents.implement, to cursor
		want     int  // minutes until the limit ends, 0: waits for a slot
	}{
		"its engine":                       {[]aiv1.AgentTask{queued}, []aiv1.UsageLimit{limit("claude", 40)}, false, 40},
		"another engine":                   {[]aiv1.AgentTask{queued}, []aiv1.UsageLimit{limit("cursor", 40)}, false, 0},
		"a free fallback":                  {[]aiv1.AgentTask{queued}, []aiv1.UsageLimit{limit("claude", 40)}, true, 0},
		"the fallback's limit ends first":  {[]aiv1.AgentTask{queued}, []aiv1.UsageLimit{limit("claude", 40), limit("cursor", 20)}, true, 20},
		"its own limit ends first":         {[]aiv1.AgentTask{queued}, []aiv1.UsageLimit{limit("claude", 40), limit("cursor", 90)}, true, 40},
		"the planned profile's engine":     {[]aiv1.AgentTask{planned, queued}, []aiv1.UsageLimit{limit("cursor", 40)}, false, 40},
		"not the planned profile's engine": {[]aiv1.AgentTask{planned, queued}, []aiv1.UsageLimit{limit("claude", 40)}, false, 0},
	} {
		t.Run(name, func(t *testing.T) {
			p := &aiv1.AgentProject{Status: aiv1.AgentProjectStatus{UsageLimits: c.limits}}
			p.Spec.Agents.Models = []aiv1.ModelOption{{Engine: "cursor", Model: "auto"}}
			p.Spec.Agents.Profiles = []aiv1.AgentProfile{{Name: "fast", RoleSpec: aiv1.RoleSpec{Engine: "cursor", Model: "auto"}}}
			if c.fallback {
				p.Spec.Agents.Implement.Fallback = &aiv1.RoleFallback{Engine: "cursor", Model: "auto"}
			}
			want := `{"kind":"slot","issueIID":3,"milestoneIID":12}`
			if c.want != 0 {
				want = `{"kind":"usageLimit","issueIID":3,"milestoneIID":12,"until":` + atJSON(-c.want) + `}`
			}
			sameJSON(t, projectState(p, c.tasks, nil, stateNow).Wait, want)
		})
	}
}

// The client lists the tasks in no fixed order: the answer must not depend on it.
func TestProjectStateTaskOrder(t *testing.T) {
	active := func(milestone, iid int64) aiv1.AgentTask {
		s := stateSpec(autopilotOf(aiv1.AutopilotRunning, item(iid, aiv1.AutopilotItemActive)))
		s.Spec.Milestone.IID = milestone
		return s
	}
	waiting := func(until *metav1.Time) func(*aiv1.AgentTask) {
		return func(t *aiv1.AgentTask) { t.Status.Run.DeferredUntil, t.Status.Run.BlockReason = until, aiv1.BlockQuota }
	}
	inTool := func(t *aiv1.AgentTask) { t.Status.Run.Activity = &aiv1.RunActivity{Tool: "Bash", Since: minutesAgo(3)} }
	idle := stateSpec(autopilotOf(aiv1.AutopilotRunning))
	idle.Spec.Milestone.IID = 9
	for name, c := range map[string]struct {
		tasks []aiv1.AgentTask
		want  int64
	}{
		"active issues":       {[]aiv1.AgentTask{active(12, 5), active(14, 4), idle}, 4},
		"pending runs":        {[]aiv1.AgentTask{stateTask(7, aiv1.TaskPhaseWaiting, nil), stateTask(6, aiv1.TaskPhaseWaiting, nil), active(12, 4)}, 6},
		"equal limits":        {[]aiv1.AgentTask{stateTask(7, aiv1.TaskPhaseWaiting, waiting(minutesAgo(-5))), stateTask(6, aiv1.TaskPhaseWaiting, waiting(minutesAgo(-5)))}, 6},
		"equal waits":         {[]aiv1.AgentTask{stateTask(7, aiv1.TaskPhaseQueued, nil), stateTask(6, aiv1.TaskPhaseQueued, nil)}, 6},
		"equal long commands": {[]aiv1.AgentTask{stateRunning(7, 9, inTool), stateRunning(6, 5, inTool)}, 6},
	} {
		t.Run(name, func(t *testing.T) {
			for range 2 {
				s := projectState(&aiv1.AgentProject{}, c.tasks, nil, stateNow)
				got := int64(0)
				switch {
				case s.NextSlow != nil:
					got = s.NextSlow.IssueIID
				case s.Wait != nil:
					got = s.Wait.IssueIID
				}
				if got != c.want {
					t.Fatalf("#%d, want #%d: %+v", got, c.want, s)
				}
				slices.Reverse(c.tasks)
			}
		})
	}
	items := []InboxItem{{Namespace: "a", Project: "b", IssueIID: 7}, {Namespace: "a", Project: "b", IssueIID: 6}}
	for range 2 {
		if n := stateNeeds(items)["a/b"]; n.IssueIID != 6 || n.Count != 2 {
			t.Fatalf("needs %+v, want #6", n)
		}
		slices.Reverse(items)
	}
}
