package ui

import (
	"cmp"
	"slices"
	"time"

	"k8s.io/apimachinery/pkg/types"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// WorkStateKind is what goes on in an issue or a milestone. When several
// apply, the first one in this order wins.
type WorkStateKind string

const (
	WorkNeedsYou WorkStateKind = "needsYou"
	WorkOverdue  WorkStateKind = "overdue"
	WorkSlow     WorkStateKind = "slow"
	WorkWorking  WorkStateKind = "working"
	WorkWaiting  WorkStateKind = "waiting"
	// WorkFailed: of an issue only. Nothing runs or waits, and its last run
	// left a problem that is not in the Inbox.
	WorkFailed WorkStateKind = "failed"
)

// WorkState says what goes on in one issue or one milestone, as data like
// ProjectState. It has times and never ages, and names no command.
type WorkState struct {
	State WorkStateKind `json:"state" tstype:"'needsYou' | 'overdue' | 'slow' | 'working' | 'waiting' | 'failed'"`
	// Needs is what waits for an owner, set with needsYou only.
	Needs *StateNeeds `json:"needs,omitempty"`
	// Runs, Run and NextSlow are as in ProjectState. Run also with needsYou.
	Runs     int       `json:"runs,omitempty"`
	Run      *StateRun `json:"run,omitempty"`
	NextSlow *StateRun `json:"nextSlow,omitempty"`
	// Wait is as in ProjectState. Of a paused milestone also next to a run: the
	// held issue whose fix is in CI.
	Wait *StateWait `json:"wait,omitempty"`
	// Held is set for an issue that waits for CI and was held: the cause is
	// fixed, and it merges by itself once the pipeline is green.
	Held *WorkHeld `json:"held,omitempty"`
	// Failed is set with failed only.
	Failed *WorkFailure `json:"failed,omitempty"`
}

// WorkHeld is the hold of an issue whose cause is fixed: the issue merges by
// itself once its pipeline is green.
type WorkHeld struct {
	Since *time.Time `json:"since,omitempty"`
	// FixedAt is when the fix was reviewed and only its pipeline was missing.
	FixedAt *time.Time     `json:"fixedAt,omitempty"`
	Kind    aiv1.PauseKind `json:"kind"`
	// Reason is what held it. Untrusted: it can quote titles and job names.
	Reason string `json:"reason"`
}

// WorkFailureKind is how an issue failed.
type WorkFailureKind string

const (
	// WorkFailureRun: the last run failed.
	WorkFailureRun WorkFailureKind = "run"
	// WorkFailureBlocked: the task hit a safety limit.
	WorkFailureBlocked WorkFailureKind = "blocked"
	// WorkFailureProblem: the last run ended with an open problem.
	WorkFailureProblem WorkFailureKind = "problem"
)

// WorkFailure is the failure of an issue. Since is the end of its last run.
type WorkFailure struct {
	Kind  WorkFailureKind `json:"kind" tstype:"'run' | 'blocked' | 'problem'"`
	Since *time.Time      `json:"since,omitempty"`
}

// workNeeds are the Inbox items counted by project ("namespace/name"), by
// milestone, by issue and by task ("namespace/name"). Issue IIDs are unique in
// a project.
type workNeeds struct {
	projects, tasks    map[string]*StateNeeds
	milestones, issues map[milestoneKey]*StateNeeds
}

func workNeedsOf(items []InboxItem) workNeeds {
	n := workNeeds{projects: stateNeeds(items), tasks: map[string]*StateNeeds{}, milestones: map[milestoneKey]*StateNeeds{}, issues: map[milestoneKey]*StateNeeds{}}
	for i := range items {
		it := &items[i]
		if it.MilestoneIID != 0 {
			countNeed(n.milestones, milestoneKey{it.Namespace, it.Project, it.MilestoneIID}, it)
		} else if it.Queue || it.IssueIID != 0 && it.Kind != "dependency" {
			countNeed(n.milestones, milestoneKey{it.Namespace, it.Project, 0}, it) // the loose issues queue
		}
		if it.IssueIID != 0 {
			countNeed(n.issues, milestoneKey{it.Namespace, it.Project, it.IssueIID}, it)
		}
		if it.Task != "" {
			countNeed(n.tasks, it.Namespace+"/"+it.Task, it)
		}
	}
	return n
}

// works answers what goes on in a project, its milestones and its issues.
type works struct {
	p     *aiv1.AgentProject
	tasks []aiv1.AgentTask
	needs workNeeds
	now   time.Time
	// byMilestone are parts of tasks; 0: those without a milestone.
	byMilestone map[int64][]aiv1.AgentTask
	// impl are the indexes in tasks of the Implement tasks, by issue.
	impl   map[int64]int
	items  map[int64]workItem
	behind map[int64]int64 // the milestone each one waits its turn for
	issues map[int64]*WorkState
}

// workItem is an autopilot item and the index of its spec or Queue task.
type workItem struct {
	*aiv1.AutopilotItem
	holder int
}

func milestoneOf(t *aiv1.AgentTask) int64 {
	if t.Spec.Milestone == nil {
		return 0
	}
	return t.Spec.Milestone.IID
}

// worksOf is what goes on in p from its tasks alone: it reads their Inbox.
func worksOf(p *aiv1.AgentProject, tasks []aiv1.AgentTask, now time.Time) *works {
	items := inboxOf(map[string]*aiv1.AgentProject{p.Namespace + "/" + p.Name: p}, tasks, now)
	return newWorks(p, tasks, workNeedsOf(items), now)
}

// newWorks is what goes on in p, from its tasks and the needs of the Inbox. It
// leaves tasks as they are and copies them unless they are grouped by milestone.
func newWorks(p *aiv1.AgentProject, tasks []aiv1.AgentTask, needs workNeeds, now time.Time) *works {
	seen, last := map[int64]bool{}, int64(-1)
	for i := range tasks {
		m := milestoneOf(&tasks[i])
		if m != last && seen[m] {
			tasks = slices.Clone(tasks)
			break
		}
		seen[m], last = true, m
	}
	w := &works{p: p, tasks: tasks, needs: needs, now: now, byMilestone: groupTasks(tasks, milestoneOf),
		impl: map[int64]int{}, items: map[int64]workItem{}, behind: map[int64]int64{}, issues: map[int64]*WorkState{}}
	for i := range tasks {
		t := &tasks[i]
		if t.Spec.Type == aiv1.TaskTypeImplement && t.Spec.Issue != nil {
			w.impl[t.Spec.Issue.IID] = i
		}
		a := t.Status.Autopilot
		if a == nil {
			continue
		}
		for j := range a.Items {
			w.addItem(&a.Items[j], i)
		}
		if a.MainRedFix != nil {
			w.addItem(a.MainRedFix, i)
		}
	}
	for _, e := range queue(p.Status.MilestoneOrder, tasks, nil) {
		if e.HoldingFor != 0 {
			w.behind[e.IID] = e.HoldingFor
		}
	}
	return w
}

// addItem keeps the active item of an issue that is in two queues, such as one
// that left the loose issues queue for a milestone.
func (w *works) addItem(it *aiv1.AutopilotItem, holder int) {
	if old, ok := w.items[it.IID]; !ok || old.State == aiv1.AutopilotItemLeft || old.State != aiv1.AutopilotItemActive && it.State == aiv1.AutopilotItemActive {
		w.items[it.IID] = workItem{it, holder}
	}
}

func (w *works) key(iid int64) milestoneKey { return milestoneKey{w.p.Namespace, w.p.Name, iid} }

func (w *works) project() ProjectState {
	return projectState(w.p, w.tasks, w.needs.projects[types.NamespacedName{Namespace: w.p.Namespace, Name: w.p.Name}.String()], w.now)
}

// milestone is what goes on in the milestone iid, by the rules of a project;
// nil when nothing does.
func (w *works) milestone(iid int64) *WorkState {
	s := scopeState(w.p, w.tasks, w.byMilestone[iid], w.needs.milestones[w.key(iid)], w.now)
	if behind := w.behind[iid]; behind != 0 && s.Needs == nil && s.Run == nil {
		// Its turn comes first, whatever limit it runs into then.
		return &WorkState{State: WorkWaiting, Wait: &StateWait{Kind: ProjectWaitMilestone, MilestoneIID: iid, BehindIID: behind}}
	}
	if s.State == ProjectIdle {
		return nil
	}
	if s.Run != nil && slices.ContainsFunc(w.byMilestone[iid], isPaused) {
		// The run is of another held issue: its pause is none all the same.
		s.Wait = fixWait(w.byMilestone[iid])
	}
	return &WorkState{State: WorkStateKind(s.State), Needs: s.Needs, Runs: s.Runs, Run: s.Run, NextSlow: s.NextSlow, Wait: s.Wait}
}

// isPaused reports whether the milestone or queue of its spec or Queue task t is paused.
func isPaused(t aiv1.AgentTask) bool {
	return t.Status.Autopilot != nil && t.Status.Autopilot.Phase == aiv1.AutopilotPaused
}

// queue is what goes on in the loose issues queue.
func (w *works) queue() *WorkState { return w.milestone(0) }

// task is what goes on in the issue of the Implement task t. A pilot has cards
// next to them, and a state only while its own Inbox items wait for an owner.
func (w *works) task(t *aiv1.AgentTask) *WorkState {
	if t.Spec.Type == aiv1.TaskTypeCoordinate {
		s := &WorkState{State: WorkNeedsYou, Needs: w.needs.tasks[t.Namespace+"/"+t.Name]}
		if s.Needs == nil {
			return nil
		}
		w.setRun(s, t)
		return s
	}
	if t.Spec.Type != aiv1.TaskTypeImplement || t.Spec.Issue == nil {
		return nil
	}
	return w.issue(t.Spec.Issue.IID)
}

// setRun sets the run in progress of t in s.
func (w *works) setRun(s *WorkState, t *aiv1.AgentTask) {
	if runInProgress(w.p, t, w.now) {
		r := stateRun(w.p, w.tasks, t, w.now)
		s.Runs, s.Run, s.NextSlow = 1, &r, slowRun(t, r)
	}
}

// setRunning sets what goes on in the issues of rows, all of this project.
func (w *works) setRunning(rows []WorkingNow) {
	for i := range rows {
		r := &rows[i]
		r.Work = w.issue(r.IssueIID)
		for j := range r.Held {
			r.Held[j].Work = w.issue(r.Held[j].IssueIID)
		}
		for j := range r.CIWaits {
			r.CIWaits[j].Work = w.issue(r.CIWaits[j].IssueIID)
		}
	}
}

// issue is what goes on in issue iid; nil for a finished one and for one that
// has not started. One that was skipped or left the loose issues queue goes on
// without the autopilot: it has a state while it runs or needs an owner.
func (w *works) issue(iid int64) *WorkState {
	s, ok := w.issues[iid]
	if !ok {
		s = w.issueState(iid)
		w.issues[iid] = s
	}
	return s
}

func (w *works) issueState(iid int64) *WorkState {
	it := w.items[iid]
	out := false // the autopilot does not go on with it
	if it.AutopilotItem != nil {
		switch it.State {
		case aiv1.AutopilotItemPending, aiv1.AutopilotItemActive:
		case aiv1.AutopilotItemLeft, aiv1.AutopilotItemSkipped:
			out = true
		default:
			return nil
		}
	}
	var one []aiv1.AgentTask // its Implement task, none before it exists
	if i, ok := w.impl[iid]; ok {
		one = w.tasks[i : i+1]
	}
	s := &WorkState{Needs: w.needs.issues[w.key(iid)]}
	if len(one) > 0 {
		w.setRun(s, &one[0])
	}
	switch {
	case s.Needs != nil:
		s.State = WorkNeedsYou
		return s
	case s.Run != nil:
		s.State = WorkStateKind(s.Run.State)
		return s
	case out || len(one) == 0:
		return nil
	}
	t := &one[0]
	if !hasRun(t) {
		// Only a limit or a free slot shows before the first run.
		if s.Wait = cmp.Or(w.issueLimit(one), slotWait(one)); s.Wait == nil {
			return nil
		}
		s.State = WorkWaiting
		return s
	}
	failed := w.failed(t)
	if s.Wait = w.issueWait(it, one, failed != nil); s.Wait != nil {
		s.State = WorkWaiting
		if h := w.onItsWay(it); h != nil && s.Wait.Kind == ProjectWaitCI {
			s.Held = &WorkHeld{Since: optTime(h.Since.Time), FixedAt: optTime(h.OnItsWaySince.Time), Kind: h.Kind, Reason: h.Reason}
		}
		return s
	}
	s.State, s.Failed = WorkFailed, failed
	return s
}

// onItsWay is the hold of it while its fix is on its way, else nil.
func (w *works) onItsWay(it workItem) *aiv1.ItemHold {
	if it.AutopilotItem == nil {
		return nil
	}
	return onItsWay(&w.tasks[it.holder], it.IID)
}

// hasRun reports whether t started a run so far. A blocked task counts: it
// shows why it does not run.
func hasRun(t *aiv1.AgentTask) bool {
	return t.Status.Run.ObservedRunRequest > 0 || runStarted(t) || t.Status.Run.LastResult != "" || t.Status.Phase == aiv1.TaskPhaseBlocked
}

// failed is how the last run of t failed; nil when it did not, or when a new
// run is requested.
func (w *works) failed(t *aiv1.AgentTask) *WorkFailure {
	f := &WorkFailure{}
	switch stageOf(t, ciWindow(w.p), w.now) {
	case StageFailed:
		f.Kind = WorkFailureRun
	case StageBlocked:
		f.Kind = WorkFailureBlocked
	case StageNeedsInput:
		f.Kind = WorkFailureProblem
	default:
		return nil
	}
	if a := t.Status.Run.LastActivityTime; a != nil {
		f.Since = optTime(a.Time)
	}
	return f
}

// issueLimit is the limit in the way of the run requested for the task one.
func (w *works) issueLimit(one []aiv1.AgentTask) *StateWait {
	if l := pendingLimit(w.p, one, w.now); l != nil {
		return l
	}
	if next := nextItem(one); next != nil {
		return nextLimit(w.p, w.tasks, next, w.now)
	}
	return nil
}

// recordsFailure reports whether a hold or pause of kind is how the autopilot
// records a failed run: it does not make the issue wait.
func recordsFailure(kind aiv1.PauseKind) bool {
	return kind == aiv1.PauseRunFailed || kind == aiv1.PauseNeedsInput || kind == aiv1.PauseCIRed
}

// issueWait is the first thing in the way of the task one, whose last run
// failed or not; nil when only that failure is. it is its autopilot item, empty
// without one.
func (w *works) issueWait(it workItem, one []aiv1.AgentTask, failed bool) *StateWait {
	t := &one[0]
	if l := w.issueLimit(one); l != nil {
		return l
	}
	if w.p.Spec.Suspend {
		return &StateWait{Kind: ProjectWaitSuspended}
	}
	if t.Spec.Suspend {
		return waitOf(ProjectWaitSuspended, t)
	}
	if ci := ciWait(w.p, one, w.now); ci != nil {
		return ci
	}
	if w.onItsWay(it) != nil {
		return ciWaitOf(t) // also before its pipeline is known
	}
	if it.AutopilotItem != nil {
		if l := w.autopilotWait(it, failed); l != nil {
			return l
		}
	}
	if s := slotWait(one); s != nil {
		return s
	}
	if failed {
		return nil
	}
	if it.AutopilotItem != nil {
		if d := w.dependencyWait(it); d != nil {
			return d
		}
		if it.ReadyAt != nil || it.RebasedFrom != "" {
			l, at := waitOf(ProjectWaitMerge, t), cmp.Or(it.ReadyAt, it.RebasedAt)
			if at != nil {
				l.Since = optTime(at.Time)
			}
			return l
		}
	}
	if stageOf(t, ciWindow(w.p), w.now) == StageReview {
		return waitOf(ProjectWaitReview, t)
	}
	return waitOf(ProjectWaitOperator, t)
}

// autopilotWait is the hold of the active item it, else the pause of its
// autopilot. What only records the failure of its last run is none.
func (w *works) autopilotWait(it workItem, failed bool) *StateWait {
	holder := &w.tasks[it.holder]
	a := holder.Status.Autopilot
	if a.Phase != aiv1.AutopilotRunning && a.Phase != aiv1.AutopilotPaused {
		return nil
	}
	if h := it.Hold; h != nil && it.State == aiv1.AutopilotItemActive && !(failed && recordsFailure(h.Kind)) {
		return holdOf(holder, it.AutopilotItem)
	}
	if a.PausedFor == it.IID && failed && recordsFailure(a.PauseKind) {
		return nil
	}
	return pauseWait(w.tasks[it.holder : it.holder+1])
}

// dependencyWait is the first planned dependency that the pending item it
// waits for.
func (w *works) dependencyWait(it workItem) *StateWait {
	holder := &w.tasks[it.holder]
	i := slices.IndexFunc(holder.Status.Plan, func(p aiv1.PlannedIssue) bool { return p.IID == it.IID })
	if it.State != aiv1.AutopilotItemPending {
		return nil
	}
	var deps []int64
	if i >= 0 {
		deps = holder.Status.Plan[i].DependsOn
	}
	waits := openWaits(it.AutopilotItem, deps, func(d int64) *aiv1.AutopilotItem {
		if dep := w.items[d]; dep.holder == it.holder {
			return dep.AutopilotItem
		}
		return nil
	})
	if len(waits) == 0 {
		return nil
	}
	l := waitOf(ProjectWaitDependency, holder)
	l.IssueIID, l.BehindIID = it.IID, waits[0]
	return l
}
