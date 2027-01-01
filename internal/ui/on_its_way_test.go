package ui

import (
	"slices"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// fixedItem is an issue held for findings for 14 hours whose fix was reviewed
// 8 minutes ago.
func fixedItem(iid int64) aiv1.AutopilotItem {
	it := item(iid, aiv1.AutopilotItemActive)
	it.Hold = &aiv1.ItemHold{Kind: aiv1.PauseFindings, Reason: "1 blocking review finding", ResumeWhenReady: true,
		Since: *minutesAgo(14*60 + 8), OnItsWaySince: minutesAgo(8)}
	return it
}

// ciRuns is the task of an issue whose last run ended ago minutes ago and whose
// pipeline 7 is in state, with 1 of its 11 jobs done.
func ciRuns(iid int64, ago int, state aiv1.CIState) aiv1.AgentTask {
	return ended(iid, aiv1.RunResultSucceeded, ago, func(t *aiv1.AgentTask) {
		t.Status.Run.PushedSHA = "sha"
		t.Status.CI = &aiv1.CIStatus{SHA: "sha", State: state, PipelineID: 7, Jobs: &aiv1.CIJobs{PipelineID: 7, Passed: 1, Running: 4, Waiting: 6}}
	})
}

// stuckWith is %12 paused only because each running issue is held: items, then
// #4 and #5, which wait for #3 and for #4.
func stuckWith(items ...aiv1.AutopilotItem) aiv1.AgentTask {
	st := pausedOver(0, aiv1.PauseStuck, append(items, item(4, aiv1.AutopilotItemPending), item(5, aiv1.AutopilotItemPending))...)
	st.Status.Plan = []aiv1.PlannedIssue{{IID: 3}, {IID: 4, DependsOn: []int64{3}}, {IID: 5, DependsOn: []int64{4}}}
	return st
}

const held3 = `"held":{"since":"2026-12-28T23:52:00Z","fixedAt":"2026-12-29T13:52:00Z","kind":"findings","reason":"1 blocking review finding"}`

// TestOnItsWayViews: #3 of %12, held and fixed, and what its milestone says.
func TestOnItsWayViews(t *testing.T) {
	const ci3 = `"kind":"ci","issueIID":3,"milestoneIID":12`
	since, jobs := `"since":`+atJSON(8), `,"started":true,"done":1,"total":11`
	needs2 := []InboxItem{{Namespace: "team-a", Project: "shop", IssueIID: 2, MilestoneIID: 12, At: &minutesAgo(120).Time}}
	const needs = `"needs":{"count":1,"issueIID":2,"milestoneIID":12,"since":"2026-12-29T12:00:00Z"}`
	forGood := fixedItem(3)
	forGood.Hold.OnItsWaySince = nil
	ownerPaused := stuckWith(fixedItem(3))
	ownerPaused.Status.Autopilot.PauseKind = aiv1.PauseOwner
	late := stuckWith(fixedItem(3))
	late.Status.Problems = []aiv1.ProblemStatus{{IssueIID: 3, HandedOverFor: aiv1.HandOverNoProgress, HandedOverAt: minutesAgo(1)}}
	running := stuckWith(fixedItem(3))
	running.Status.Autopilot.Phase, running.Status.Autopilot.PauseKind = aiv1.AutopilotRunning, ""
	noCI := ciRuns(3, 8, aiv1.CIStateRunning)
	noCI.Status.CI = nil
	other := stuckWith(item(6, aiv1.AutopilotItemActive))
	other.Name, other.Spec.Milestone = "shop-m13", &aiv1.MilestoneRef{IID: 13}
	other.Status.Autopilot.PauseKind = aiv1.PauseOwner

	for name, c := range map[string]struct {
		tasks            []aiv1.AgentTask
		inbox            []InboxItem
		issue, milestone string
	}{
		"fixed, its pipeline runs": {tasks: []aiv1.AgentTask{stuckWith(fixedItem(3)), ciRuns(3, 8, aiv1.CIStateRunning)},
			issue:     `{"state":"waiting","wait":{` + ci3 + jobs + `,` + since + `},` + held3 + `}`,
			milestone: `{"state":"waiting","wait":{` + ci3 + `,"nextIID":4` + jobs + `,` + since + `}}`},
		"fixed, in a milestone that runs": {tasks: []aiv1.AgentTask{running, ciRuns(3, 8, aiv1.CIStateRunning)},
			issue:     `{"state":"waiting","wait":{` + ci3 + jobs + `,` + since + `},` + held3 + `}`,
			milestone: `{"state":"waiting","wait":{` + ci3 + `,"nextIID":4` + jobs + `,` + since + `}}`},
		"fixed, no pipeline yet": {tasks: []aiv1.AgentTask{stuckWith(fixedItem(3)), noCI},
			issue:     `{"state":"waiting","wait":{` + ci3 + `,` + since + `},` + held3 + `}`,
			milestone: `{"state":"waiting","wait":{` + ci3 + `,"nextIID":4,` + since + `}}`},
		"another one needs an owner": {tasks: []aiv1.AgentTask{stuckWith(heldFor(2, aiv1.PauseFindings), fixedItem(3)), ciRuns(3, 8, aiv1.CIStateRunning)}, inbox: needs2,
			issue:     `{"state":"waiting","wait":{` + ci3 + jobs + `,` + since + `},` + held3 + `}`,
			milestone: `{"state":"needsYou",` + needs + `,"wait":{` + ci3 + `,"nextIID":4` + jobs + `,` + since + `}}`},
		"another held one has a run": {tasks: []aiv1.AgentTask{stuckWith(heldFor(2, aiv1.PauseFindings), fixedItem(3)), stateRunning(2, 5, nil), ciRuns(3, 8, aiv1.CIStateRunning)},
			issue:     `{"state":"waiting","wait":{` + ci3 + jobs + `,` + since + `},` + held3 + `}`,
			milestone: `{"state":"working","runs":1,"run":{"state":"working","task":"shop-2","issueIID":2,"milestoneIID":12,"since":` + atJSON(5) + `},"wait":{` + ci3 + `,"nextIID":4` + jobs + `,` + since + `}}`},
		"the one that waits longest": {tasks: []aiv1.AgentTask{stuckWith(fixedItem(2), fixedItem(3)), ciRuns(2, 3, aiv1.CIStateRunning), ciRuns(3, 8, aiv1.CIStateRunning)},
			issue:     `{"state":"waiting","wait":{` + ci3 + jobs + `,` + since + `},` + held3 + `}`,
			milestone: `{"state":"waiting","wait":{` + ci3 + `,"nextIID":4` + jobs + `,` + since + `}}`},
		"held for good, or an older task": {tasks: []aiv1.AgentTask{stuckWith(forGood), ended(3, aiv1.RunResultSucceeded, 8, nil)},
			issue:     `{"state":"waiting","wait":{"kind":"hold","issueIID":3,"milestoneIID":12,"since":"2026-12-28T23:52:00Z"}}`,
			milestone: `{"state":"waiting","wait":{"kind":"pause","milestoneIID":12,"since":` + atJSON(90) + `}}`},
		"its pipeline did not move, handed over": {tasks: []aiv1.AgentTask{late, ciRuns(3, 8, aiv1.CIStateRunning)},
			issue:     `{"state":"waiting","wait":{` + ci3 + jobs + `,` + since + `}}`,
			milestone: `{"state":"waiting","wait":{"kind":"pause","milestoneIID":12,"since":` + atJSON(90) + `}}`},
		"an owner's pause": {tasks: []aiv1.AgentTask{ownerPaused, ciRuns(3, 8, aiv1.CIStateRunning)},
			issue:     `{"state":"waiting","wait":{` + ci3 + jobs + `,` + since + `}}`,
			milestone: `{"state":"waiting","wait":{"kind":"pause","milestoneIID":12,"since":` + atJSON(90) + `}}`},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorks(workProject(), c.tasks, workNeedsOf(c.inbox), stateNow)
			sameJSON(t, w.issue(3), c.issue)
			sameJSON(t, w.milestone(12), c.milestone)
		})
	}

	// The project follows its milestone, but an owner's pause of another one
	// comes before the work in CI, as it always did.
	tasks := []aiv1.AgentTask{stuckWith(fixedItem(3)), ciRuns(3, 8, aiv1.CIStateRunning)}
	sameJSON(t, projectState(workProject(), tasks, nil, stateNow).Wait, `{`+ci3+`,"nextIID":4`+jobs+`,`+since+`}`)
	sameJSON(t, projectState(workProject(), append(tasks, other), nil, stateNow).Wait, `{"kind":"pause","milestoneIID":13,"since":`+atJSON(90)+`}`)
}

// TestCIWaitJobs: the jobs are those of the pushed heads, home and companions,
// and are left out while those of a pipeline that is not over are not known.
func TestCIWaitJobs(t *testing.T) {
	companion := func(state aiv1.CIState, jobs *aiv1.CIJobs) func(t *aiv1.AgentTask) {
		return func(t *aiv1.AgentTask) {
			t.Status.Run.Companions = []aiv1.CompanionRun{{Project: "g/infra", PushedSHA: "c1"}}
			t.Status.CI.Companions = []aiv1.CompanionCI{{Project: "g/infra", SHA: "c1", State: state, PipelineID: 9, Jobs: jobs}}
		}
	}
	for name, c := range map[string]struct {
		change      func(t *aiv1.AgentTask)
		done, total int32
		started     bool
	}{
		"home":                     {nil, 1, 11, true},
		"with a companion":         {companion(aiv1.CIStateRunning, &aiv1.CIJobs{PipelineID: 9, Failed: 1, MayFail: 1, NotRun: 1, Waiting: 2}), 4, 16, true},
		"a companion without jobs": {companion(aiv1.CIStateRunning, nil), 0, 0, true},
		"a companion that is over": {companion(aiv1.CIStateSuccess, nil), 1, 11, true},
		"a companion with no CI yet": {func(t *aiv1.AgentTask) {
			t.Status.Run.Companions = []aiv1.CompanionRun{{Project: "g/infra", PushedSHA: "c1"}}
		}, 0, 0, true},
		"the jobs of an old pipeline": {func(t *aiv1.AgentTask) { t.Status.CI.PipelineID = 8 }, 0, 0, true},
		"no pipeline yet":             {func(t *aiv1.AgentTask) { t.Status.CI.PipelineID, t.Status.CI.State = 0, aiv1.CIStatePending }, 0, 0, false},
		"CI of an older head":         {func(t *aiv1.AgentTask) { t.Status.Run.PushedSHA = "new" }, 0, 0, false},
	} {
		t.Run(name, func(t *testing.T) {
			task := ciRuns(3, 8, aiv1.CIStateRunning)
			if c.change != nil {
				c.change(&task)
			}
			if w := ciWaitOf(&task); w.Done != c.done || w.Total != c.total || w.Started != c.started {
				t.Fatalf("%d of %d, started %t; want %d of %d, %t", w.Done, w.Total, w.Started, c.done, c.total, c.started)
			}
		})
	}
}

// A paused milestone with a fix in CI runs, as the Overview counts it.
func TestOverviewCountsAMilestoneThatMovesAsRunning(t *testing.T) {
	env, _ := overviewEnv(t)
	update[aiv1.AgentTask](t, env, "shop-spec-m5", func(x *aiv1.AgentTask) {
		x.Status.Autopilot.PauseKind = aiv1.PauseStuck
		x.Status.Autopilot.Items = []aiv1.AutopilotItem{{IID: 51, State: aiv1.AutopilotItemActive,
			Hold: &aiv1.ItemHold{Kind: aiv1.PauseFindings, ResumeWhenReady: true, Since: metav1.Now(), OnItsWaySince: &metav1.Time{Time: metav1.Now().Time}}}}
	})
	var o OverviewView
	env.get(t, "/api/v1/overview", &o)
	if o.Running != 3 || o.Paused != 0 {
		t.Fatalf("running %d, paused %d, want 3 and 0", o.Running, o.Paused)
	}
	var l MilestoneList
	env.get(t, "/api/v1/milestones", &l)
	for _, m := range l.Milestones {
		if m.InCI != (m.Project == "shop" && m.IID == 5) {
			t.Errorf("%%%d of %s: inCI %t", m.IID, m.Project, m.InCI)
		}
	}
}

// The map, the Inbox, the Overview and the milestone's page name the same
// issue that needs an owner, #2, and the same one in CI, #3. The pilot works on
// #7, and nobody can see another project's #9.
func TestTheSameIssuesNeedAnOwnerEverywhere(t *testing.T) {
	p := workProject()
	st := stateSpec(autopilotOf(aiv1.AutopilotRunning, heldFor(2, aiv1.PauseFindings), fixedItem(3), item(4, aiv1.AutopilotItemPending), item(6, aiv1.AutopilotItemActive), heldFor(7, aiv1.PauseCIRed)))
	st.Spec.Autopilot = true
	st.Status.Plan = []aiv1.PlannedIssue{{IID: 4, DependsOn: []int64{2, 3}}}
	over := func(iid int64) aiv1.ProblemStatus {
		return aiv1.ProblemStatus{IssueIID: iid, OpenedAt: *minutesAgo(900), HandedOverAt: minutesAgo(120), NoteURL: "told", HandedOverFor: aiv1.HandOverTriesUsed}
	}
	st.Status.Problems = []aiv1.ProblemStatus{over(2), over(3), {IssueIID: 7, OpenedAt: *minutesAgo(30)}}
	foreign := st.DeepCopy()
	foreign.Name, foreign.Spec.ProjectRef = "secret-m12", "secret"
	foreign.Status.Problems = []aiv1.ProblemStatus{over(9)}
	tasks := []aiv1.AgentTask{st, ciRuns(2, 130, aiv1.CIStateSuccess), ciRuns(3, 8, aiv1.CIStateRunning), stateRunning(6, 5, nil), ciRuns(7, 30, aiv1.CIStateFailed), *foreign}
	projects := map[string]*aiv1.AgentProject{"team-a/shop": p}
	check := func(view string, needs, ci []int64) {
		t.Helper()
		if slices.Sort(needs); !slices.Equal(needs, []int64{2}) || !slices.Equal(ci, []int64{3}) {
			t.Errorf("%s: needs you %v, in CI %v", view, needs, ci)
		}
	}
	split := func(iid int64, w *WorkState, needs, ci *[]int64) {
		if w != nil && w.State == WorkNeedsYou {
			*needs = append(*needs, iid)
		} else if w != nil && w.Held != nil {
			*ci = append(*ci, iid)
		}
	}

	items := inboxOf(projects, tasks, stateNow)
	var needs, ci []int64
	for _, it := range items {
		needs = append(needs, it.IssueIID)
		if !slices.Equal(it.Blocks, []int64{4}) {
			t.Errorf("blocks %v", it.Blocks)
		}
	}
	for _, h := range handlingOf(projects, tasks, stateNow) {
		if h.Trying == fixInCI {
			ci = append(ci, h.IssueIID)
		}
	}
	check("the Inbox", needs, ci)

	needs, ci = nil, nil
	for _, c := range buildMap(mapInput{projects: projects, tasks: tasks, transcript: func(string, string) bool { return false }}, stateNow).Cards {
		if c.Kind == MapKindIssue {
			split(c.IID, c.IssueInfo.Work, &needs, &ci)
			if (len(c.Needs) > 0) != (c.IID == 2) {
				t.Errorf("the card of #%d has %d items", c.IID, len(c.Needs))
			}
		}
	}
	check("the map", needs, ci)

	needs, ci = nil, nil
	rows := workingNow(projects, tasks, stateNow)
	setOverviewWork(rows, projects, slices.Clone(tasks), items, stateNow)
	for _, h := range rows[0].Held {
		split(h.IssueIID, h.Work, &needs, &ci)
	}
	for _, w := range rows[0].CIWaits {
		split(w.IssueIID, w.Work, &needs, &ci)
	}
	check("the Overview", needs, ci)

	needs, ci = nil, nil
	v := milestoneView(p, tasks[:5], &tasks[0], nil, stateNow)
	for _, it := range v.Autopilot.Items {
		split(it.IID, it.Work, &needs, &ci)
	}
	check("the milestone's queue", needs, ci)
	if len(v.Inbox) != 1 || v.Inbox[0].Key != items[0].Key || v.Work.Needs.Count != 1 {
		t.Errorf("the milestone's items %+v, work %+v", v.Inbox, v.Work)
	}
}

// The map: the milestone runs, its issue is in CI, and the cards leave the
// jobs to the pipelines they carry. Its state in the API stays paused.
func TestMapShowsAFixInCI(t *testing.T) {
	m := buildMap(mapInput{projects: map[string]*aiv1.AgentProject{"team-a/shop": workProject()},
		tasks: []aiv1.AgentTask{stuckWith(fixedItem(3)), ciRuns(3, 8, aiv1.CIStateRunning)}}, stateNow)
	project, ms, issue := cardOf(t, m, "team-a/shop"), cardOf(t, m, "team-a/shop/m12"), cardOf(t, m, "team-a/shop/m12/i3")
	if project.State != MapStateRunning || ms.State != MapStateRunning || ms.MilestoneInfo.State != MilestoneStatePaused || issue.State != MapStateRunning {
		t.Errorf("project %s, milestone %s (%s), issue %s", project.State, ms.State, ms.MilestoneInfo.State, issue.State)
	}
	if h := issue.IssueInfo.Work.Held; h == nil || h.Reason == "" || issue.IssueInfo.Hold != "" || len(issue.Pipelines) != 1 {
		t.Errorf("issue = %+v", issue)
	}
	for _, w := range []*StateWait{project.ProjectInfo.State.Wait, ms.MilestoneInfo.Work.Wait, issue.IssueInfo.Work.Wait} {
		if w == nil || w.Kind != ProjectWaitCI || w.Total != 0 || !w.Started {
			t.Errorf("wait = %+v", w)
		}
	}
}
