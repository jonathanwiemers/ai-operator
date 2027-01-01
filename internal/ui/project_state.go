package ui

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// ProjectStateKind is what is going on in a project. When several apply, the
// first one in this order wins.
type ProjectStateKind string

const (
	// ProjectNeedsYou: something in the Inbox waits for an owner.
	ProjectNeedsYou ProjectStateKind = "needsYou"
	// ProjectOverdue: a run is stalled, for any reason.
	ProjectOverdue ProjectStateKind = "overdue"
	// ProjectSlow: a tool call runs for more than SlowAfter.
	ProjectSlow ProjectStateKind = "slow"
	// ProjectWorking: a run is in progress.
	ProjectWorking ProjectStateKind = "working"
	// ProjectWaiting: nothing runs and something is in the way.
	ProjectWaiting ProjectStateKind = "waiting"
	// ProjectIdle: nothing to do.
	ProjectIdle ProjectStateKind = "idle"
)

// SlowAfter is how long a tool call runs before it is slow. The web reads it
// from here: it turns a line from working to slow without a reload.
const SlowAfter = 10 * time.Minute

// ProjectState says what is going on in a project, as data: the web builds the
// words. It names no command.
type ProjectState struct {
	State ProjectStateKind `json:"state" tstype:"'needsYou' | 'overdue' | 'slow' | 'working' | 'waiting' | 'idle'"`
	// Needs is what waits for an owner, set with needsYou only.
	Needs *StateNeeds `json:"needs,omitempty"`
	// Runs is the number of Implement and planning runs in progress. A pilot
	// run alone is no work of the project.
	Runs int `json:"runs,omitempty"`
	// Run is the run that needs attention most: overdue, then slow, then the
	// longest running. Also with needsYou.
	Run *StateRun `json:"run,omitempty"`
	// NextSlow is the run whose tool call turns slow first, while Run works:
	// it takes Run's place then.
	NextSlow *StateRun `json:"nextSlow,omitempty"`
	// Wait is what is in the way, set with waiting. Also with needsYou while
	// nothing runs and a held issue is fixed and in CI (WorkHeld).
	Wait *StateWait `json:"wait,omitempty"`
	// Milestone is the milestone that runs, absent without one.
	Milestone *StateMilestone `json:"milestone,omitempty"`
}

// StateNeeds counts the Inbox items of a project, a milestone or an issue, and
// names the one that waits longest.
type StateNeeds struct {
	Count        int        `json:"count"`
	IssueIID     int64      `json:"issueIID,omitempty"`
	MilestoneIID int64      `json:"milestoneIID,omitempty"`
	Since        *time.Time `json:"since,omitempty"`
}

// RunState is how a run in progress goes.
type RunState string

const (
	RunWorking RunState = "working"
	RunSlow    RunState = "slow"
	RunOverdue RunState = "overdue"
)

// OverdueAction is what happens about an overdue run.
type OverdueAction string

const (
	// OverduePilotLooks: the pilot looks at it, or does so next.
	OverduePilotLooks OverdueAction = "looks"
	// OverduePilotAgain: the pilot left it alone and looks again at LooksAt.
	OverduePilotAgain OverdueAction = "again"
	// OverduePilotRestarts: the pilot restarts it.
	OverduePilotRestarts OverdueAction = "restarts"
	// OverduePilotLeft: the pilot looked twice and leaves it running.
	OverduePilotLeft OverdueAction = "left"
	// OverdueRestart: no pilot acts on it; restart it on the task page.
	OverdueRestart OverdueAction = "restart"
)

// StateRun is a run in progress. A planning run has no issue.
type StateRun struct {
	State        RunState `json:"state" tstype:"'working' | 'slow' | 'overdue'"`
	IssueIID     int64    `json:"issueIID,omitempty"`
	MilestoneIID int64    `json:"milestoneIID,omitempty"`
	Task         string   `json:"task"`
	// Since is the run's start while it works, the tool call's start when it is
	// slow or its command overdue, else the stall's start.
	Since *time.Time `json:"since,omitempty"`
	// Command: Since is the start of a tool call.
	Command bool `json:"command,omitempty"`
	// ProgressAt is the last sign of progress, absent when not known.
	ProgressAt *time.Time `json:"progressAt,omitempty"`
	// Step is the run's current step, such as "9 run implementer", and
	// StepSince its start; both absent when not known.
	Step      string        `json:"step,omitempty"`
	StepSince *time.Time    `json:"stepSince,omitempty"`
	Action    OverdueAction `json:"action,omitempty" tstype:"'looks' | 'again' | 'restarts' | 'left' | 'restart'"`
	LooksAt   *time.Time    `json:"looksAt,omitempty"`
}

// ProjectWait is what a project without a run waits for.
type ProjectWait string

const (
	ProjectWaitUsageLimit  ProjectWait = "usageLimit"
	ProjectWaitGitLabLimit ProjectWait = "gitlabLimit"
	ProjectWaitBudget      ProjectWait = "budget"
	// ProjectWaitRetry: a run that ran out of memory starts again.
	ProjectWaitRetry ProjectWait = "retry"
	// ProjectWaitSuspended: the project is suspended.
	ProjectWaitSuspended ProjectWait = "suspended"
	ProjectWaitPause     ProjectWait = "pause"
	ProjectWaitCI        ProjectWait = "ci"
	ProjectWaitHold      ProjectWait = "hold"
	// ProjectWaitSlot: a free run slot, or room on a node.
	ProjectWaitSlot ProjectWait = "slot"
	// ProjectWaitMilestone: an earlier milestone (BehindIID).
	ProjectWaitMilestone ProjectWait = "milestone"
	// ProjectWaitOperator: the operator's next check, between two steps.
	ProjectWaitOperator ProjectWait = "operator"

	// The others are waits of one issue (WorkState), never of a project.

	// ProjectWaitMerge: ready, it waits for its turn to merge, or is rebased.
	ProjectWaitMerge ProjectWait = "merge"
	// ProjectWaitReview: its merge request waits for the review.
	ProjectWaitReview ProjectWait = "review"
	// ProjectWaitDependency: an issue that is not merged yet (BehindIID).
	ProjectWaitDependency ProjectWait = "dependency"
)

// StateWait is the first thing in the way. Until only when known. BehindIID is
// what comes first: a milestone for the kind milestone, an issue for the kind
// dependency. The kind suspended has an issue when only its task is suspended.
// The kind ci has Started once a pipeline that is not over was seen, and Done
// of Total jobs of its pipelines when they are known. NextIID is, for a held
// issue that is fixed, the first open issue that waits for it.
type StateWait struct {
	Kind         ProjectWait `json:"kind"`
	IssueIID     int64       `json:"issueIID,omitempty"`
	MilestoneIID int64       `json:"milestoneIID,omitempty"`
	BehindIID    int64       `json:"behindIID,omitempty"`
	NextIID      int64       `json:"nextIID,omitempty"`
	Started      bool        `json:"started,omitempty"`
	Done         int32       `json:"done,omitempty"`
	Total        int32       `json:"total,omitempty"`
	Since        *time.Time  `json:"since,omitempty"`
	Until        *time.Time  `json:"until,omitempty"`
}

// StateMilestone is the progress of the running milestone: merged (or skipped)
// of total issues, and next, those that wait in its queue.
type StateMilestone struct {
	IID    int64  `json:"iid"`
	Title  string `json:"title"`
	Merged int    `json:"merged"`
	Total  int    `json:"total"`
	Next   int    `json:"next,omitempty"`
}

// stateNeeds counts items, the Inbox of inboxOf, by project
// ("namespace/name").
func stateNeeds(items []InboxItem) map[string]*StateNeeds {
	out := map[string]*StateNeeds{}
	for i := range items {
		it := &items[i]
		key := it.Namespace + "/" + it.Project
		countNeed(out, key, it)
	}
	return out
}

// countNeed counts it in the needs of key.
func countNeed[K comparable](out map[K]*StateNeeds, key K, it *InboxItem) {
	n := out[key]
	if n == nil {
		n = &StateNeeds{}
		out[key] = n
	}
	n.Count++
	if n.Count == 1 || cmp.Or(compareTimes(it.At, n.Since, -1), cmp.Compare(it.IssueIID, n.IssueIID), cmp.Compare(it.MilestoneIID, n.MilestoneIID)) < 0 {
		n.IssueIID, n.MilestoneIID, n.Since = it.IssueIID, it.MilestoneIID, it.At
	}
}

// stateOf is the state of p from its tasks alone.
func stateOf(p *aiv1.AgentProject, tasks []aiv1.AgentTask, now time.Time) ProjectState {
	key := p.Namespace + "/" + p.Name
	return projectState(p, tasks, stateNeeds(inboxOf(map[string]*aiv1.AgentProject{key: p}, tasks, now))[key], now)
}

// projectState is what goes on in p at now, from its tasks and what of them
// waits for an owner (nil: nothing).
func projectState(p *aiv1.AgentProject, tasks []aiv1.AgentTask, needs *StateNeeds, now time.Time) ProjectState {
	s := scopeState(p, tasks, tasks, needs, now)
	s.Milestone = runningMilestone(p, tasks)
	return s
}

// scopeState is what goes on in scope, some of the tasks of p or all of them:
// the rules of a project and of one milestone. It leaves Milestone out.
func scopeState(p *aiv1.AgentProject, tasks, scope []aiv1.AgentTask, needs *StateNeeds, now time.Time) ProjectState {
	s := ProjectState{State: ProjectIdle, Needs: needs}
	for i := range scope {
		t := &scope[i]
		if t.Spec.Type != aiv1.TaskTypeImplement && t.Spec.Type != aiv1.TaskTypeSpec || !runInProgress(p, t, now) {
			continue
		}
		s.Runs++
		r := stateRun(p, tasks, t, now)
		if s.Run == nil || compareRuns(&r, s.Run) < 0 {
			s.Run = &r
		}
		if slow := slowRun(t, r); slow != nil && (s.NextSlow == nil || cmp.Or(slow.Since.Compare(*s.NextSlow.Since), cmp.Compare(t.Name, s.NextSlow.Task)) < 0) {
			s.NextSlow = slow
		}
	}
	if s.Run != nil && s.Run.State != RunWorking {
		s.NextSlow = nil
	}
	switch {
	case needs != nil:
		if s.State = ProjectNeedsYou; s.Run == nil {
			s.Wait = fixWait(scope)
		}
	case s.Run != nil:
		s.State = ProjectStateKind(s.Run.State)
	default:
		if s.Wait = projectWait(p, scope, now); s.Wait != nil {
			s.State = ProjectWaiting
		}
	}
	return s
}

// slowRun is the working run r of t once its tool call is slow; nil when r
// does not work or runs no tool call.
func slowRun(t *aiv1.AgentTask, r StateRun) *StateRun {
	a := t.Status.Run.Activity
	if r.State != RunWorking || !a.InTool() {
		return nil
	}
	r.State, r.Since, r.Command = RunSlow, optTime(a.Since.Time), true
	return &r
}

// runInProgress reports whether a run of t is in progress: its pod runs or
// starts for it. A pod that only answers a chat while a limit holds the run
// back is none.
func runInProgress(p *aiv1.AgentProject, t *aiv1.AgentTask, now time.Time) bool {
	return t.Status.Phase == aiv1.TaskPhaseRunning && t.RunPending() && (runStarted(t) || limitedUntil(p, t, now) == nil)
}

// runStarted reports whether the runner started the pending run of t; until
// then the last activity is that of the run before.
func runStarted(t *aiv1.AgentTask) bool {
	return t.Status.Run.ActiveRunRequest > t.Status.Run.ObservedRunRequest
}

// runSince is the start of the run in progress of t, nil until the runner
// started it.
func runSince(t *aiv1.AgentTask) *time.Time {
	if a := t.Status.Run.LastActivityTime; a != nil && runStarted(t) {
		return optTime(a.Time)
	}
	return nil
}

// stateRun is the run in progress of t.
func stateRun(p *aiv1.AgentProject, tasks []aiv1.AgentTask, t *aiv1.AgentTask, now time.Time) StateRun {
	run := &t.Status.Run
	r := StateRun{State: RunWorking, Task: t.Name, Since: runSince(t)}
	if t.Spec.Issue != nil && t.Spec.Type == aiv1.TaskTypeImplement {
		r.IssueIID = t.Spec.Issue.IID
	}
	if t.Spec.Milestone != nil {
		r.MilestoneIID = t.Spec.Milestone.IID
	}
	if a := run.Activity; a != nil && a.ProgressAt != nil {
		r.ProgressAt = optTime(a.ProgressAt.Time)
	}
	if r.Step = run.CurrentStep; r.Step != "" && run.CurrentStepSince != nil {
		r.StepSince = optTime(run.CurrentStepSince.Time)
	}
	stall := meta.FindStatusCondition(t.Status.Conditions, aiv1.ConditionStalled)
	switch a := run.Activity; {
	case stall != nil && stall.Status == "True":
		r.State, r.Since = RunOverdue, optTime(stall.LastTransitionTime.Time)
		if stall.Reason == aiv1.StallReasonOverdue && a.InTool() {
			r.Since, r.Command = optTime(a.Since.Time), true
		}
		r.Action, r.LooksAt = overdueAction(p, tasks, t, stall.Reason, stall.LastTransitionTime.Time, now)
	case a.InTool() && now.Sub(a.Since.Time) > SlowAfter:
		r.State, r.Since, r.Command = RunSlow, optTime(a.Since.Time), true
	}
	return r
}

// compareRuns orders the runs by the attention they need: overdue, slow, then
// working, each the longest first.
func compareRuns(a, b *StateRun) int {
	rank := func(s RunState) int { return slices.Index([]RunState{RunOverdue, RunSlow, RunWorking}, s) }
	return cmp.Or(cmp.Compare(rank(a.State), rank(b.State)), compareTimes(a.Since, b.Since, -1), cmp.Compare(a.Task, b.Task))
}

// overdueAction is what happens about the run of t, stalled for reason since
// start, and when the pilot looks at it again. The pilot is not woken for a
// planning run.
func overdueAction(p *aiv1.AgentProject, tasks []aiv1.AgentTask, t *aiv1.AgentTask, reason string, start, now time.Time) (OverdueAction, *time.Time) {
	pilot := pilotOf(tasks, t)
	if t.Spec.Type != aiv1.TaskTypeImplement || t.Spec.Issue == nil || pilot == nil || pilot.Spec.Suspend || pilot.Status.Phase == aiv1.TaskPhaseBlocked {
		return OverdueRestart, nil
	}
	ps, iid := pilot.Status.Pilot, t.Spec.Issue.IID
	if ps == nil {
		return OverduePilotLooks, nil
	}
	if pilotRestarts(p, pilot, iid, start) {
		return OverduePilotRestarts, nil
	}
	// done: the pilot got the event with this key and its look is over.
	done := func(second bool) bool {
		key := aiv1.RunStalledKey(iid, start, second)
		is := func(k string) bool { return k == key || strings.HasPrefix(k, key+"~") }
		return slices.ContainsFunc(ps.Events, is) && !slices.ContainsFunc(pilot.Spec.Source.PilotEvents, func(ev aiv1.PilotEvent) bool {
			return is(ev.Key) && ev.Request > pilot.Status.Run.ObservedRunRequest
		})
	}
	switch at := start.Add(aiv1.SecondLookAfter); {
	case !done(false) || len(ps.Proposed) > 0:
		return OverduePilotLooks, nil
	case reason == aiv1.StallReasonOverdue && at.After(now):
		return OverduePilotAgain, &at
	case reason == aiv1.StallReasonOverdue && !done(true):
		return OverduePilotLooks, nil
	}
	return OverduePilotLeft, nil
}

// pilotOf is the pilot of the milestone or loose issues queue that t belongs
// to; nil without one.
func pilotOf(tasks []aiv1.AgentTask, t *aiv1.AgentTask) *aiv1.AgentTask {
	if t.Spec.Milestone != nil {
		_, coord := milestoneTasks(tasks, t.Spec.Milestone.IID)
		return coord
	}
	if q := queueTask(tasks); q != nil {
		return queuePilot(tasks, q.Name)
	}
	return nil
}

// pilotRestarts reports whether pilot restarts the run of issue iid that is
// stalled since start: its restart is accepted, recommended by a pilot that
// manages, or done while the new run did not start yet.
func pilotRestarts(p *aiv1.AgentProject, pilot *aiv1.AgentTask, iid int64, start time.Time) bool {
	restarts := func(as []aiv1.PilotAction) bool {
		return slices.ContainsFunc(as, func(a aiv1.PilotAction) bool { return a.Tool == "restartRun" && a.IssueIID == iid })
	}
	ps := pilot.Status.Pilot
	return slices.ContainsFunc(ps.Accepted, func(pr aiv1.PilotProposal) bool { return restarts(pr.Actions) }) ||
		p.Spec.Pilot.AutonomyOf(pilot) == aiv1.PilotManaged && slices.ContainsFunc(ps.Proposed, func(pr aiv1.PilotProposal) bool {
			return restarts(pr.Actions) || slices.ContainsFunc(pr.Options, func(o aiv1.PromptOption) bool { return o.Recommended && restarts(o.Actions) })
		}) ||
		slices.ContainsFunc(ps.Acted, func(a aiv1.PilotActed) bool {
			return a.Ran && !a.At.Time.Before(start) && slices.Contains(a.Issues, iid) &&
				slices.ContainsFunc(a.Lines, func(l string) bool { return strings.Contains(l, "**restartRun**") })
		})
}

// projectWait is the first thing in the way of p, which has no run in
// progress; nil when it has nothing to do. A pause that is only about held
// issues is not in the way while one of them is fixed and in CI.
func projectWait(p *aiv1.AgentProject, tasks []aiv1.AgentTask, now time.Time) *StateWait {
	ci := ciWait(p, tasks, now)
	if w := limitWait(p, tasks, ci != nil, now); w != nil {
		return w
	}
	open := openAutopilot(tasks)
	if p.Spec.Suspend && (open != nil || nextItem(tasks) != nil) {
		return &StateWait{Kind: ProjectWaitSuspended}
	}
	if w := pauseWait(tasks); w != nil {
		return w
	}
	if ci != nil {
		return ci
	}
	if w := holdWait(tasks); w != nil {
		return w
	}
	if w := slotWait(tasks); w != nil {
		return w
	}
	if w := milestoneWait(tasks); w != nil {
		return w
	}
	return open
}

// longest is the wait of a and b that lasts longer, of equal ones the lower
// issue's: the tasks come in no fixed order. Either can be nil.
func longest(a, b *StateWait) *StateWait {
	if a == nil || b != nil && cmp.Or(compareTimes(b.Since, a.Since, -1), compareRefs(b, a)) < 0 {
		return b
	}
	return a
}

// compareRefs orders waits by their issue, then their milestone.
func compareRefs(a, b *StateWait) int {
	return cmp.Or(cmp.Compare(a.IssueIID, b.IssueIID), cmp.Compare(a.MilestoneIID, b.MilestoneIID))
}

// waitOf is a wait of kind for the issue and milestone of t.
func waitOf(kind ProjectWait, t *aiv1.AgentTask) *StateWait {
	w := &StateWait{Kind: kind}
	if t.Spec.Issue != nil {
		w.IssueIID = t.Spec.Issue.IID
	}
	if t.Spec.Milestone != nil {
		w.MilestoneIID = t.Spec.Milestone.IID
	}
	return w
}

// projectWork reports whether t is work of its project: an Implement or a
// planning task.
func projectWork(t *aiv1.AgentTask) bool {
	return t.Spec.Type == aiv1.TaskTypeImplement || t.Spec.Type == aiv1.TaskTypeSpec
}

// limitWait is the limit that holds a pending run back, the one that ends
// first; without a pending run and unless CI is what the project waits for
// (ci), the project's own limit that the next issue will run into.
func limitWait(p *aiv1.AgentProject, tasks []aiv1.AgentTask, ci bool, now time.Time) *StateWait {
	first := pendingLimit(p, tasks, now)
	if first != nil || ci {
		return first
	}
	next := nextItem(tasks)
	if next == nil {
		return nil
	}
	return nextLimit(p, tasks, next, now)
}

// pendingLimit is the limit that holds a pending run back, the one that ends
// first, else a used budget.
func pendingLimit(p *aiv1.AgentProject, tasks []aiv1.AgentTask, now time.Time) *StateWait {
	var first, budget *StateWait
	for i := range tasks {
		t := &tasks[i]
		if !projectWork(t) || !t.RunPending() || t.Spec.Suspend || t.Status.Phase == aiv1.TaskPhaseBlocked {
			continue
		}
		until := limitedUntil(p, t, now)
		if until == nil {
			if t.Spec.BudgetStop {
				budget = longest(budget, waitOf(ProjectWaitBudget, t))
			}
			continue
		}
		kind := ProjectWaitUsageLimit
		if _, capped := aiv1.UsageCapHolds(t, p.Status, now); !capped {
			switch t.Status.Run.BlockReason {
			case aiv1.BlockGitLab:
				kind = ProjectWaitGitLabLimit
			case "":
				kind = ProjectWaitRetry
			}
		}
		w := waitOf(kind, t)
		if w.Until = optTime(until.Time); first == nil || cmp.Or(w.Until.Compare(*first.Until), compareRefs(w, first)) < 0 {
			first = w
		}
	}
	return cmp.Or(first, budget)
}

// nextLimit is the limit of the project that next, an issue of tasks, will run
// into; nil without one.
func nextLimit(p *aiv1.AgentProject, tasks []aiv1.AgentTask, next *WorkingNext, now time.Time) *StateWait {
	w := &StateWait{Kind: ProjectWaitUsageLimit, IssueIID: next.IssueIID, MilestoneIID: next.MilestoneIID}
	if c, ok := p.Status.UsageCapHold(now); ok {
		w.Until = optTime(c.Until.Time)
		return w
	}
	w.Until = engineLimit(p, tasks, next, now)
	if g := p.Status.GitLab; w.Until == nil && g != nil && g.RateLimit != nil && g.RateLimit.LimitedUntil != nil && g.RateLimit.LimitedUntil.After(now) {
		w.Kind, w.Until = ProjectWaitGitLabLimit, optTime(g.RateLimit.LimitedUntil.Time)
	}
	if w.Until == nil {
		return nil
	}
	return w
}

// engineLimit is when the implementer of next can start again: the limit of
// its engine, or that of its fallback if that one ends first; nil while one of
// both is free. Only GitLab knows the issue's labels, so the profile is the
// planner's and a model label does not count.
func engineLimit(p *aiv1.AgentProject, tasks []aiv1.AgentTask, next *WorkingNext, now time.Time) *time.Time {
	if len(p.Status.UsageLimits) == 0 {
		return nil
	}
	spec := p.Spec.WithDefaults()
	role := spec.Agents.Implement.RoleSpec
	if st, _ := milestoneTasks(tasks, next.MilestoneIID); st != nil {
		if i := slices.IndexFunc(st.Status.Plan, func(pi aiv1.PlannedIssue) bool { return pi.IID == next.IssueIID }); i >= 0 {
			if pr, ok := spec.Profile(st.Status.Plan[i].Profile); ok {
				role = pr.RoleSpec
			}
		}
	}
	own, limited := p.Status.ActiveUsageLimit(role.Engine, now)
	if !limited {
		return nil
	}
	until := own.Until.Time
	if fb, err := spec.FallbackRole(role); err == nil {
		l, limited := p.Status.ActiveUsageLimit(fb.Engine, now)
		if !limited {
			return nil
		}
		if l.Until.Time.Before(until) {
			until = l.Until.Time
		}
	}
	return optTime(until)
}

// pauseWait is the pause that lasts longest, without those of a milestone or
// queue that moves: only held issues are in its way, and one is on its way.
func pauseWait(tasks []aiv1.AgentTask) (first *StateWait) {
	for i := range tasks {
		t := &tasks[i]
		a := t.Status.Autopilot
		if a == nil || a.Phase != aiv1.AutopilotPaused || anyOnItsWay(t) {
			continue
		}
		w := waitOf(ProjectWaitPause, t)
		w.IssueIID = a.PausedFor
		if a.PauseKind == aiv1.PauseBudget {
			w.Kind = ProjectWaitBudget
		}
		if a.PausedAt != nil {
			w.Since = optTime(a.PausedAt.Time)
		}
		first = longest(first, w)
	}
	return first
}

// ciWait is the issue that waits longest for the pipeline of its push, one that
// is held and fixed also before its pipeline is known.
func ciWait(p *aiv1.AgentProject, tasks []aiv1.AgentTask, now time.Time) *StateWait {
	first := fixWait(tasks)
	for i := range tasks {
		t := &tasks[i]
		if t.Spec.Type != aiv1.TaskTypeImplement || t.Spec.Issue == nil || !waitsForCI(t) && stageOf(t, ciWindow(p), now) != StageCI {
			continue
		}
		first = longest(first, ciWaitOf(t))
	}
	return first
}

// holdWait is the held issue that waits longest.
func holdWait(tasks []aiv1.AgentTask) (first *StateWait) {
	for i := range tasks {
		t := &tasks[i]
		a := t.Status.Autopilot
		if a == nil || a.Phase != aiv1.AutopilotRunning {
			continue
		}
		for _, it := range a.Items {
			if it.Hold == nil || it.State != aiv1.AutopilotItemActive {
				continue
			}
			first = longest(first, holdOf(t, &it))
		}
	}
	return first
}

// holdOf is the wait of the held item it of t, a spec or Queue task.
func holdOf(t *aiv1.AgentTask, it *aiv1.AutopilotItem) *StateWait {
	w := waitOf(ProjectWaitHold, t)
	w.IssueIID = it.IID
	if it.Hold.Kind == aiv1.PauseBudget {
		w.Kind = ProjectWaitBudget
	}
	if !it.Hold.Since.IsZero() {
		w.Since = optTime(it.Hold.Since.Time)
	}
	return w
}

// slotWait is the run that waits longest for a slot or room on a node.
func slotWait(tasks []aiv1.AgentTask) (first *StateWait) {
	for i := range tasks {
		t := &tasks[i]
		if !projectWork(t) || !t.RunPending() || t.Spec.Suspend || t.Status.Phase != aiv1.TaskPhaseQueued {
			continue
		}
		w := waitOf(ProjectWaitSlot, t)
		if t.Status.QueuedAt != nil {
			w.Since = optTime(t.Status.QueuedAt.Time)
		}
		first = longest(first, w)
	}
	return first
}

// milestoneWait is the first milestone that waits for an earlier one.
func milestoneWait(tasks []aiv1.AgentTask) (first *StateWait) {
	for i := range tasks {
		t := &tasks[i]
		if t.Spec.Type != aiv1.TaskTypeSpec || t.Spec.Milestone == nil || liveMilestoneState(t) != MilestoneStateWaiting {
			continue
		}
		if first == nil || t.Spec.Milestone.IID < first.MilestoneIID {
			first = waitOf(ProjectWaitMilestone, t)
			first.IssueIID, first.BehindIID = 0, queuedBehind(t)[0]
		}
	}
	return first
}

// openAutopilot is a wait for the operator's next check while a pending run or
// an autopilot with work left is between two steps; nil without one. A pending
// run comes before an active issue, that before a milestone, each the lowest.
func openAutopilot(tasks []aiv1.AgentTask) *StateWait {
	var run, issue, milestone *StateWait
	for i := range tasks {
		t := &tasks[i]
		if projectWork(t) && t.RunPending() && !t.Spec.Suspend && t.Status.Phase != aiv1.TaskPhaseBlocked {
			run = longest(run, waitOf(ProjectWaitOperator, t))
			continue
		}
		a := t.Status.Autopilot
		if a == nil || a.Phase != aiv1.AutopilotRunning && a.Phase != aiv1.AutopilotPaused {
			continue
		}
		active := slices.IndexFunc(a.Items, func(it aiv1.AutopilotItem) bool { return it.State == aiv1.AutopilotItemActive })
		if active < 0 && t.Spec.Type != aiv1.TaskTypeSpec && !slices.ContainsFunc(a.Items, pendingItem) {
			continue // the loose issues queue is always on
		}
		w := waitOf(ProjectWaitOperator, t)
		if active >= 0 {
			w.IssueIID = a.Items[active].IID
			issue = longest(issue, w)
			continue
		}
		w.IssueIID = 0
		milestone = longest(milestone, w)
	}
	return cmp.Or(run, issue, milestone)
}

// runningMilestone is the progress of the milestone that runs, the first of
// the project's queue; nil without one.
func runningMilestone(p *aiv1.AgentProject, tasks []aiv1.AgentTask) *StateMilestone {
	for _, e := range queue(p.Status.MilestoneOrder, tasks, nil) {
		if e.State != "running" {
			continue
		}
		st, _ := milestoneTasks(tasks, e.IID)
		if liveMilestoneState(st) != MilestoneStateRunning {
			continue
		}
		pr := liveProgress(st)
		m := &StateMilestone{IID: e.IID, Title: e.Title, Merged: pr.Merged, Total: pr.Total}
		for _, it := range st.Status.Autopilot.Items {
			if pendingItem(it) {
				m.Next++
			}
		}
		return m
	}
	return nil
}
