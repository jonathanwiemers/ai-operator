package ui

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/naming"
)

func workProject() *aiv1.AgentProject { return &aiv1.AgentProject{Namespace: "team-a", Name: "shop"} }

// ended is an issue whose last run ended with result ago minutes.
func ended(iid int64, result aiv1.RunResult, ago int, mutate func(*aiv1.AgentTask)) aiv1.AgentTask {
	return stateTask(iid, aiv1.TaskPhaseHibernated, func(t *aiv1.AgentTask) {
		t.Status.Run = aiv1.RunStatus{ObservedRunRequest: 1, LastResult: result, LastActivityTime: minutesAgo(ago)}
		if mutate != nil {
			mutate(t)
		}
	})
}

// again requests another run.
func again(phase aiv1.TaskPhase) func(*aiv1.AgentTask) {
	return func(t *aiv1.AgentTask) { t.Spec.RunRequest, t.Status.Phase = 2, phase }
}

func heldFor(iid int64, kind aiv1.PauseKind) aiv1.AutopilotItem {
	it := item(iid, aiv1.AutopilotItemActive)
	it.Hold = &aiv1.ItemHold{Kind: kind, Since: *minutesAgo(30)}
	return it
}

func pausedOver(iid int64, kind aiv1.PauseKind, items ...aiv1.AutopilotItem) aiv1.AgentTask {
	a := autopilotOf(aiv1.AutopilotPaused, items...)
	a.PausedAt, a.PausedFor, a.PauseKind = minutesAgo(90), iid, kind
	return stateSpec(a)
}

// TestWorkStateIssue: #3 of %12.
func TestWorkStateIssue(t *testing.T) {
	const at12 = `"issueIID":3,"milestoneIID":12`
	running := func(items ...aiv1.AutopilotItem) aiv1.AgentTask {
		return stateSpec(autopilotOf(aiv1.AutopilotRunning, items...))
	}
	active := item(3, aiv1.AutopilotItemActive)
	ready, rebased := active, active
	ready.ReadyAt = minutesAgo(4)
	rebased.RebasedFrom, rebased.RebasedAt = "abc", minutesAgo(2)
	after := running(item(1, aiv1.AutopilotItemMerged), item(2, aiv1.AutopilotItemActive), item(3, aiv1.AutopilotItemPending))
	after.Status.Plan = []aiv1.PlannedIssue{{IID: 1}, {IID: 2}, {IID: 3, DependsOn: []int64{1, 2}}}
	ok, failed := ended(3, aiv1.RunResultSucceeded, 8, nil), ended(3, aiv1.RunResultFailed, 3, nil)
	ci := ended(3, aiv1.RunResultSucceeded, 8, func(t *aiv1.AgentTask) { t.Status.CI = &aiv1.CIStatus{State: aiv1.CIStateRunning} })
	inbox := []InboxItem{{Namespace: "team-a", Project: "shop", IssueIID: 3, MilestoneIID: 12, At: &minutesAgo(120).Time},
		{Namespace: "team-a", Project: "shop", IssueIID: 4, MilestoneIID: 12}, {Namespace: "team-a", Project: "cart", IssueIID: 3}}
	const needs = `"needs":{"count":1,` + at12 + `,"since":"2026-12-29T12:00:00Z"}`
	const failure = `{"state":"failed","failed":{"kind":"run","since":"2026-12-29T13:57:00Z"}}`
	wait := func(rest string) string { return `{"state":"waiting","wait":{` + rest + `}}` }
	deferred := func(reason aiv1.BlockReason) func(*aiv1.AgentTask) {
		return func(t *aiv1.AgentTask) {
			t.Status.Run.BlockReason, t.Status.Run.DeferredUntil = reason, minutesAgo(-40)
		}
	}
	limited := func(p *aiv1.AgentProject) {
		p.Status.UsageLimits = []aiv1.UsageLimit{{Engine: "claude", Until: *minutesAgo(-40)}}
	}
	suspended := func(p *aiv1.AgentProject) { p.Spec.Suspend = true }

	for name, c := range map[string]struct {
		tasks   []aiv1.AgentTask
		inbox   []InboxItem
		project func(*aiv1.AgentProject)
		want    string // "null": no work
	}{
		"no task":     {tasks: []aiv1.AgentTask{running(active)}, want: `null`},
		"not started": {tasks: []aiv1.AgentTask{running(active), stateTask(3, aiv1.TaskPhasePending, nil)}, want: `null`},
		"merged":      {tasks: []aiv1.AgentTask{running(item(3, aiv1.AutopilotItemMerged)), ok}, inbox: inbox, want: `null`},
		"skipped":     {tasks: []aiv1.AgentTask{running(item(3, aiv1.AutopilotItemSkipped)), failed}, want: `null`},
		"skipped, in the Inbox": {tasks: []aiv1.AgentTask{running(item(3, aiv1.AutopilotItemSkipped)), failed}, inbox: inbox,
			want: `{"state":"needsYou",` + needs + `}`},
		"skipped, still runs": {tasks: []aiv1.AgentTask{running(item(3, aiv1.AutopilotItemSkipped)), stateRunning(3, 12, nil)},
			want: `{"state":"working","runs":1,"run":{"state":"working",` + at12 + `,"task":"shop-3","since":` + atJSON(12) + `}}`},
		"left the queue": {tasks: []aiv1.AgentTask{running(item(3, aiv1.AutopilotItemLeft)), failed}, want: `null`},
		"left the queue, still runs": {tasks: []aiv1.AgentTask{running(item(3, aiv1.AutopilotItemLeft)), stateRunning(3, 12, nil)},
			want: `{"state":"working","runs":1,"run":{"state":"working",` + at12 + `,"task":"shop-3","since":` + atJSON(12) + `}}`},
		"left the queue with a question": {tasks: []aiv1.AgentTask{running(item(3, aiv1.AutopilotItemLeft)), ended(3, aiv1.RunResultNeedsInput, 3, nil)}, inbox: inbox,
			want: `{"state":"needsYou",` + needs + `}`},
		"not started, a usage": {tasks: []aiv1.AgentTask{stateTask(3, aiv1.TaskPhaseWaiting, deferred(aiv1.BlockQuota))}, want: wait(`"kind":"usageLimit",` + at12 + `,"until":` + atJSON(-40))},
		"the first run waits for a slot": {tasks: []aiv1.AgentTask{running(active), stateTask(3, aiv1.TaskPhaseQueued, func(t *aiv1.AgentTask) { t.Status.QueuedAt = minutesAgo(6) })},
			want: wait(`"kind":"slot",` + at12 + `,"since":` + atJSON(6))},
		"the first run runs into the project's limit": {tasks: []aiv1.AgentTask{running(active), stateTask(3, aiv1.TaskPhaseQueued, nil)}, project: limited,
			want: wait(`"kind":"usageLimit",` + at12 + `,"until":` + atJSON(-40))},

		"needs you, before it started": {tasks: []aiv1.AgentTask{running(active)}, inbox: inbox, want: `{"state":"needsYou",` + needs + `}`},
		"needs you while it runs": {tasks: []aiv1.AgentTask{stateRunning(3, 12, nil)}, inbox: inbox,
			want: `{"state":"needsYou",` + needs + `,"runs":1,"run":{"state":"working",` + at12 + `,"task":"shop-3","since":` + atJSON(12) + `}}`},
		"overdue, with a pilot": {tasks: []aiv1.AgentTask{stateRunning(3, 60, both(inCommand(17), stalled(aiv1.StallReasonOverdue, 1))), running(active), statePilot(nil)},
			want: `{"state":"overdue","runs":1,"run":{"state":"overdue",` + at12 + `,"task":"shop-3","since":` + atJSON(17) + `,"command":true,"progressAt":` + atJSON(1) + `,"action":"looks"}}`},
		"slow": {tasks: []aiv1.AgentTask{stateRunning(3, 60, inCommand(12))},
			want: `{"state":"slow","runs":1,"run":{"state":"slow",` + at12 + `,"task":"shop-3","since":` + atJSON(12) + `,"command":true,"progressAt":` + atJSON(1) + `}}`},
		"working, slow next": {tasks: []aiv1.AgentTask{running(heldFor(3, aiv1.PauseMergeRequest)), stateRunning(3, 60, both(inCommand(2), func(t *aiv1.AgentTask) {
			t.Status.Run.CurrentStep, t.Status.Run.CurrentStepSince = "3 run implementer", minutesAgo(50)
		}))},
			want: `{"state":"working","runs":1,"run":{"state":"working",` + at12 + `,"task":"shop-3","since":` + atJSON(60) + `,"progressAt":` + atJSON(1) + `,"step":"3 run implementer","stepSince":` + atJSON(50) + `},
				"nextSlow":{"state":"slow",` + at12 + `,"task":"shop-3","since":` + atJSON(2) + `,"command":true,"progressAt":` + atJSON(1) + `,"step":"3 run implementer","stepSince":` + atJSON(50) + `}}`},

		"a GitLab limit": {tasks: []aiv1.AgentTask{ended(3, aiv1.RunResultDeferred, 8, both(again(aiv1.TaskPhaseWaiting), deferred(aiv1.BlockGitLab)))}, project: suspended,
			want: wait(`"kind":"gitlabLimit",` + at12 + `,"until":` + atJSON(-40))},
		"out of memory": {tasks: []aiv1.AgentTask{ended(3, aiv1.RunResultFailed, 8, both(again(aiv1.TaskPhaseWaiting), deferred("")))}, want: wait(`"kind":"retry",` + at12 + `,"until":` + atJSON(-40))},
		"a used budget": {tasks: []aiv1.AgentTask{ended(3, aiv1.RunResultFailed, 8, both(again(aiv1.TaskPhaseWaiting), func(t *aiv1.AgentTask) { t.Spec.BudgetStop = true }))},
			want: wait(`"kind":"budget",` + at12)},
		"a suspended project before CI": {tasks: []aiv1.AgentTask{ci}, project: suspended, want: wait(`"kind":"suspended"`)},
		"a suspended task":              {tasks: []aiv1.AgentTask{ended(3, aiv1.RunResultSucceeded, 8, func(t *aiv1.AgentTask) { t.Spec.Suspend = true })}, want: wait(`"kind":"suspended",` + at12)},
		"CI before a hold and a pause":  {tasks: []aiv1.AgentTask{pausedOver(4, aiv1.PauseOwner, heldFor(3, aiv1.PauseMergeRequest)), ci}, want: wait(`"kind":"ci",` + at12 + `,"since":` + atJSON(8))},
		"a hold before a pause":         {tasks: []aiv1.AgentTask{pausedOver(4, aiv1.PauseOwner, heldFor(3, aiv1.PauseMergeRequest)), ok}, want: wait(`"kind":"hold",` + at12 + `,"since":` + atJSON(30))},
		"a pause before a slot": {tasks: []aiv1.AgentTask{pausedOver(4, aiv1.PauseOwner, active), ended(3, aiv1.RunResultSucceeded, 8, again(aiv1.TaskPhaseQueued))},
			want: wait(`"kind":"pause","issueIID":4,"milestoneIID":12,"since":` + atJSON(90))},
		"another run waits for a slot": {tasks: []aiv1.AgentTask{running(ready), ended(3, aiv1.RunResultFailed, 8, again(aiv1.TaskPhaseQueued))}, want: wait(`"kind":"slot",` + at12)},
		"after another issue":          {tasks: []aiv1.AgentTask{after, ok}, want: wait(`"kind":"dependency",` + at12 + `,"behindIID":2`)},
		"ready to merge":               {tasks: []aiv1.AgentTask{running(ready), ok}, want: wait(`"kind":"merge",` + at12 + `,"since":` + atJSON(4))},
		"rebased":                      {tasks: []aiv1.AgentTask{running(rebased), ok}, want: wait(`"kind":"merge",` + at12 + `,"since":` + atJSON(2))},
		"review":                       {tasks: []aiv1.AgentTask{running(active), ok}, want: wait(`"kind":"review",` + at12)},
		"between two steps":            {tasks: []aiv1.AgentTask{running(active), ended(3, aiv1.RunResultFailed, 8, again(aiv1.TaskPhasePending))}, want: wait(`"kind":"operator",` + at12)},

		"failed": {tasks: []aiv1.AgentTask{running(active), failed}, want: failure},
		"failed, in the Inbox": {tasks: []aiv1.AgentTask{running(heldFor(3, aiv1.PauseRunFailed)), failed}, inbox: inbox,
			want: `{"state":"needsYou",` + needs + `}`},
		"failed, the hold records it":       {tasks: []aiv1.AgentTask{running(heldFor(3, aiv1.PauseRunFailed)), failed}, want: failure},
		"failed, the pause records it":      {tasks: []aiv1.AgentTask{pausedOver(3, aiv1.PauseRunFailed, active), failed}, want: failure},
		"failed, paused for something":      {tasks: []aiv1.AgentTask{pausedOver(3, aiv1.PauseBudget, active), failed}, want: wait(`"kind":"budget",` + at12 + `,"since":` + atJSON(90))},
		"failed, held for something":        {tasks: []aiv1.AgentTask{running(heldFor(3, aiv1.PauseMergeRequest)), failed}, want: wait(`"kind":"hold",` + at12 + `,"since":` + atJSON(30))},
		"held for a failure that is over":   {tasks: []aiv1.AgentTask{running(heldFor(3, aiv1.PauseRunFailed)), ok}, want: wait(`"kind":"hold",` + at12 + `,"since":` + atJSON(30))},
		"blocked":                           {tasks: []aiv1.AgentTask{ended(3, aiv1.RunResultSucceeded, 3, func(t *aiv1.AgentTask) { t.Status.Phase = aiv1.TaskPhaseBlocked })}, want: `{"state":"failed","failed":{"kind":"blocked","since":` + atJSON(3) + `}}`},
		"a question nobody is asked so far": {tasks: []aiv1.AgentTask{running(heldFor(3, aiv1.PauseNeedsInput)), ended(3, aiv1.RunResultNeedsInput, 3, nil)}, want: `{"state":"failed","failed":{"kind":"problem","since":` + atJSON(3) + `}}`},
	} {
		t.Run(name, func(t *testing.T) {
			p := workProject()
			if c.project != nil {
				c.project(p)
			}
			sameJSON(t, newWorks(p, c.tasks, workNeedsOf(c.inbox), stateNow).issue(3), c.want)
		})
	}
}

func TestWorkStateMilestone(t *testing.T) {
	behind := stateSpec(autopilotOf(aiv1.AutopilotRunning, item(8, aiv1.AutopilotItemPending)))
	behind.Name, behind.Spec.Milestone = "shop-m13", &aiv1.MilestoneRef{IID: 13}
	first := stateSpec(autopilotOf(aiv1.AutopilotRunning, item(2, aiv1.AutopilotItemActive), item(3, aiv1.AutopilotItemActive), item(4, aiv1.AutopilotItemPending)))
	limits := aiv1.AgentProjectStatus{UsageLimits: []aiv1.UsageLimit{{Engine: "claude", Until: *minutesAgo(-40)}}}
	for name, c := range map[string]struct {
		iid    int64
		tasks  []aiv1.AgentTask
		inbox  []InboxItem
		status aiv1.AgentProjectStatus
		want   string
	}{
		"two runs, one overdue": {iid: 12, tasks: []aiv1.AgentTask{first, behind, stateRunning(2, 90, nil), stateRunning(3, 50, stalled("Silent", 5))},
			want: `{"state":"overdue","runs":2,"run":{"state":"overdue","issueIID":3,"milestoneIID":12,"task":"shop-3","since":` + atJSON(5) + `,"action":"restart"}}`},
		"waits for its turn": {iid: 13, tasks: []aiv1.AgentTask{first, behind, stateRunning(2, 90, nil)}, status: limits,
			want: `{"state":"waiting","wait":{"kind":"milestone","milestoneIID":13,"behindIID":12}}`},
		"waits for its turn, with a question": {iid: 13, tasks: []aiv1.AgentTask{first, behind},
			inbox: []InboxItem{{Namespace: "team-a", Project: "shop", MilestoneIID: 13}, {Namespace: "team-a", Project: "shop", MilestoneIID: 12}},
			want:  `{"state":"needsYou","needs":{"count":1,"milestoneIID":13}}`},
		"a limit of the project": {iid: 12, tasks: []aiv1.AgentTask{first}, status: limits,
			want: `{"state":"waiting","wait":{"kind":"usageLimit","issueIID":4,"milestoneIID":12,"until":` + atJSON(-40) + `}}`},
		"done": {iid: 12, tasks: []aiv1.AgentTask{stateSpec(autopilotOf(aiv1.AutopilotDone, item(3, aiv1.AutopilotItemMerged)))}, want: `null`},
		"the loose issues queue": {iid: 0, inbox: []InboxItem{{Namespace: "team-a", Project: "shop", IssueIID: 9}, {Namespace: "team-a", Project: "shop", Queue: true}, {Namespace: "team-a", Project: "shop", IssueIID: 5, Kind: "dependency"}},
			want: `{"state":"needsYou","needs":{"count":2}}`},
	} {
		t.Run(name, func(t *testing.T) {
			p := workProject()
			p.Status = c.status
			sameJSON(t, newWorks(p, c.tasks, workNeedsOf(c.inbox), stateNow).milestone(c.iid), c.want)
		})
	}
}

// TestWorkStatePilot: a pilot has a card on the Board. It needs you while its
// own question or failure is in the Inbox, and has no state otherwise.
func TestWorkStatePilot(t *testing.T) {
	pilot := func(phase aiv1.TaskPhase, run aiv1.RunStatus) aiv1.AgentTask {
		x := stateSpec(nil)
		x.Name, x.Spec.Type, x.Spec.RunRequest, x.Status.Phase, x.Status.Run = "shop-pilot", aiv1.TaskTypeCoordinate, 1, phase, run
		return x
	}
	result := func(r aiv1.RunResult) aiv1.AgentTask {
		return pilot(aiv1.TaskPhaseHibernated, aiv1.RunStatus{ObservedRunRequest: 1, LastResult: r, LastActivityTime: minutesAgo(6)})
	}
	needs := `{"state":"needsYou","needs":{"count":1,"milestoneIID":12,"since":` + atJSON(6) + `}}`
	asks := pilot(aiv1.TaskPhaseRunning, aiv1.RunStatus{ActiveRunRequest: 1, LastActivityTime: minutesAgo(5)})
	asks.Status.Pilot = &aiv1.PilotStatus{Proposals: []aiv1.PilotProposal{{ID: 1, PostedAt: minutesAgo(6)}}}
	for name, c := range map[string]struct {
		task aiv1.AgentTask
		want string
	}{
		"question":               {result(aiv1.RunResultNeedsInput), needs},
		"failed":                 {result(aiv1.RunResultFailed), needs},
		"done":                   {result(aiv1.RunResultSucceeded), `null`},
		"works":                  {pilot(aiv1.TaskPhaseRunning, aiv1.RunStatus{ActiveRunRequest: 1, LastActivityTime: minutesAgo(5)}), `null`},
		"works, with a proposal": {asks, `{"state":"needsYou","needs":{"count":1,"milestoneIID":12,"since":` + atJSON(6) + `},"runs":1,"run":{"state":"working","milestoneIID":12,"task":"shop-pilot","since":` + atJSON(5) + `}}`},
	} {
		t.Run(name, func(t *testing.T) {
			other := result(aiv1.RunResultFailed) // its question is not this pilot's
			other.Name, other.Spec.Milestone = "shop-pilot-13", &aiv1.MilestoneRef{IID: 13}
			tasks := []aiv1.AgentTask{c.task, other}
			sameJSON(t, worksOf(workProject(), tasks, stateNow).task(&tasks[0]), c.want)
		})
	}
}

// An issue that left the loose issues queue for a milestone has two items: the
// active one counts, in either order.
func TestWorkStateTwoQueues(t *testing.T) {
	left := stateSpec(autopilotOf(aiv1.AutopilotRunning, item(3, aiv1.AutopilotItemLeft)))
	left.Name, left.Spec.Type, left.Spec.Milestone = "shop-queue", aiv1.TaskTypeQueue, nil
	spec := stateSpec(autopilotOf(aiv1.AutopilotRunning, item(3, aiv1.AutopilotItemActive)))
	run := stateRunning(3, 5, nil)
	for _, tasks := range [][]aiv1.AgentTask{{left, run, spec}, {spec, left, run}} {
		names := []string{tasks[0].Name, tasks[1].Name, tasks[2].Name}
		w := newWorks(workProject(), tasks, workNeeds{}, stateNow)
		if s := w.issue(3); s == nil || s.State != WorkWorking {
			t.Errorf("%v: %+v, want working", names, s)
		}
		for i := range tasks {
			if tasks[i].Name != names[i] {
				t.Errorf("newWorks moved the caller's tasks: %s at %d", tasks[i].Name, i)
			}
		}
	}
}

// worksIn adds every "work" in v by its path.
func worksIn(v any, path string, out map[string]any) {
	switch v := v.(type) {
	case map[string]any:
		for k, x := range v {
			if k == "work" {
				out[path] = x
			}
			worksIn(x, path+"/"+k, out)
		}
	case []any:
		for _, x := range v {
			worksIn(x, path, out)
		}
	}
}

// TestWorkStateEverywhere: a project with one running issue, of a milestone and
// then a loose one, has the same state and times for the project, its milestone
// and the issue in all answers. None has the command.
func TestWorkStateEverywhere(t *testing.T) {
	env, _ := looseEnv(t, true)
	ago := func(n int) *metav1.Time {
		return &metav1.Time{Time: time.Now().Add(-time.Duration(n) * time.Minute).Truncate(time.Second)}
	}
	update[aiv1.AgentTask](t, env, "shop-42-add-paypal", func(x *aiv1.AgentTask) {
		x.Status.Run.ActiveRunRequest, x.Status.Run.LastActivityTime = x.Spec.RunRequest, ago(60)
		x.Status.Run.Activity = &aiv1.RunActivity{Tool: "Bash", Input: "make web-check", Since: ago(12), ProgressAt: ago(1)}
	})
	update[aiv1.AgentTask](t, env, "shop-spec-m3-checkout", func(x *aiv1.AgentTask) {
		x.Spec.Autopilot, x.Status.Autopilot = true, autopilotOf(aiv1.AutopilotRunning, item(42, aiv1.AutopilotItemActive))
	})
	const shop = "/api/v1/projects/team-a/shop"
	check := func(want map[string][]string) {
		t.Helper()
		var project struct{ State ProjectState }
		env.get(t, shop, &project)
		if project.State.State != ProjectSlow {
			t.Fatalf("project = %+v", project.State)
		}
		state := project.State
		state.Milestone = nil
		same, _ := json.Marshal(state)
		check := func(path string, body []byte) {
			t.Helper()
			if strings.Contains(string(body), "web-check") {
				t.Errorf("%s has the command", path)
			}
			var v any
			_ = json.Unmarshal(body, &v)
			got := map[string]any{}
			worksIn(v, "", got)
			for _, at := range want[path] {
				if _, ok := got[at]; !ok {
					t.Errorf("%s: no work at %s in %v", path, at, got)
				}
			}
			for _, w := range got {
				sameJSON(t, w, string(same))
			}
		}
		for path := range want {
			if path != "map" {
				check(path, raw(t, env, path))
			}
		}
		m, err := env.server.mapOf(context.Background(), Principal{Username: "ada@example.com", Roles: []string{"leads"}}, mapStored{done: doneMilestones{}})
		if err != nil {
			t.Fatal(err)
		}
		check("map", mapJSON(m))
		if strings.Contains(string(raw(t, env, "/api/v1/projects")), `"work"`) {
			t.Error("GET /projects has work")
		}
	}
	check(map[string][]string{
		shop:                               {"/milestones", "/milestones/tasks", "/queue", "/working"},
		shop + "/milestones/3":             {"", "/issues", "/tasks", "/autopilot/items", "/working"},
		shop + "/milestones/3/issues/42":   {""},
		shop + "/tasks/shop-42-add-paypal": {"/task"},
		"/api/v1/overview":                 {"/working"},
		"map":                              {"/cards/milestoneInfo", "/cards/issueInfo"},
	})

	withQueue(t, env)
	update[aiv1.AgentTask](t, env, "shop-spec-m3-checkout", func(x *aiv1.AgentTask) { x.Status.Autopilot, x.Spec.Autopilot = nil, false })
	update[aiv1.AgentTask](t, env, "shop-42-add-paypal", func(x *aiv1.AgentTask) { x.Spec.Milestone = nil })
	update[aiv1.AgentTask](t, env, naming.QueueTask("shop"), func(x *aiv1.AgentTask) {
		x.Status.Autopilot = autopilotOf(aiv1.AutopilotRunning, item(42, aiv1.AutopilotItemActive))
	})
	check(map[string][]string{
		shop:                   {"/unplanned", "/working"},
		shop + "/loose-issues": {"/items"},
		"map":                  {"/cards/milestoneInfo", "/cards/issueInfo"},
	})
}
