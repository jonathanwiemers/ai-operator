package ui

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

const shopMR70 = "https://gitlab.com/acme/shop/-/merge_requests/70"

// factsOf are those of #7 in %12: its item in state, with plan and releases.
func factsOf(t *testing.T, state aiv1.AutopilotItemState, brief *aiv1.IssueBrief, releases []aiv1.ReleaseRecord, tasks ...aiv1.AgentTask) *MapIssueFacts {
	t.Helper()
	st := stateSpec(autopilotOf(aiv1.AutopilotRunning, item(7, state), item(8, aiv1.AutopilotItemPending)))
	st.Status.Plan = []aiv1.PlannedIssue{{IID: 7, Title: "Seven", Brief: brief}, {IID: 8, Title: "Eight"}}
	st.Status.Autopilot.Releases = releases
	return cardOf(t, mapShop(nil, append(tasks, st)...), shopI7).IssueInfo.Facts
}

func TestMapFactsOfAnIssue(t *testing.T) {
	const active = aiv1.AutopilotItemActive
	idle := func(mutate func(*aiv1.AgentTask)) aiv1.AgentTask { return stateTask(7, aiv1.TaskPhaseIdle, mutate) }
	ran := func(mutate func(*aiv1.RunStatus)) aiv1.AgentTask {
		return idle(func(t *aiv1.AgentTask) {
			t.Status.Run.RunCount = 2
			if mutate != nil {
				mutate(&t.Status.Run)
			}
		})
	}
	// paused is a first run as the runner leaves it when it puts it off: still pending,
	// not counted.
	paused := func(mutate func(*aiv1.RunStatus)) aiv1.AgentTask {
		return stateTask(7, aiv1.TaskPhasePending, func(t *aiv1.AgentTask) {
			t.Status.Run.LastActivityTime, t.Status.Run.LastResult = minutesAgo(1), aiv1.RunResultDeferred
			if mutate != nil {
				mutate(&t.Status.Run)
			}
		})
	}
	limited := func(r *aiv1.RunStatus) {
		r.Deferrals, r.BlockReason, r.DeferredUntil = 1, aiv1.BlockQuota, minutesAgo(-60)
	}
	// lost is a first run whose pod is gone, before the runner starts it again.
	lost := func(r *aiv1.RunStatus) { r.ActiveRunRequest, r.LastResult = 1, "" }
	inCI := func(sha string) aiv1.AgentTask {
		return idle(func(t *aiv1.AgentTask) {
			t.Status.Run.PushedSHA = "abc"
			t.Status.CI = &aiv1.CIStatus{SHA: sha, State: aiv1.CIStateRunning}
		})
	}
	plan := &aiv1.IssueBrief{Goal: "Of the plan"}
	full := func(r *aiv1.RunStatus) {
		r.Brief = &aiv1.IssueBrief{Goal: "Pay by card", Acceptance: []string{"a", "b", "c", "d"}, AcceptanceLeftOut: 2}
		r.Change = &aiv1.MergeRequestChange{Why: "not sent", What: "Adds cards"}
		r.MergeRequestIID, r.MergeRequestURL = 70, shopMR70
	}
	round := func(run int64, n int32) aiv1.ReviewRound { return aiv1.ReviewRound{Run: run, Round: n, Reviewers: 3} }
	last := round(2, 1)
	failed := []aiv1.ReleaseRecord{{ID: 3, State: aiv1.ReleaseFailed, AfterIssue: 8, Reason: "no runner", Version: "2026.12.4"}}
	mr := &MapIssueMergeRequest{IID: 70, URL: shopMR70}

	for name, tt := range map[string]struct {
		state    aiv1.AutopilotItemState
		brief    *aiv1.IssueBrief
		releases []aiv1.ReleaseRecord
		tasks    []aiv1.AgentTask
		want     *MapIssueFacts
	}{
		"not begun, without a task":  {active, plan, failed, nil, nil},
		"not begun, with a task":     {active, plan, failed, []aiv1.AgentTask{idle(nil)}, nil},
		"nothing but runs":           {active, nil, nil, []aiv1.AgentTask{ran(nil)}, &MapIssueFacts{Runs: 2}},
		"in its first run":           {active, plan, nil, []aiv1.AgentTask{stateRunning(7, 1, nil)}, &MapIssueFacts{Goal: "Of the plan"}},
		"first run at a usage limit": {active, plan, nil, []aiv1.AgentTask{paused(limited)}, &MapIssueFacts{Goal: "Of the plan"}},
		"first run at the budget":    {active, plan, nil, []aiv1.AgentTask{paused(nil)}, &MapIssueFacts{Goal: "Of the plan"}},
		"first run lost its pod":     {active, plan, nil, []aiv1.AgentTask{paused(lost)}, &MapIssueFacts{Goal: "Of the plan"}},
		"CI of the last push":        {active, nil, nil, []aiv1.AgentTask{inCI("abc")}, &MapIssueFacts{CI: aiv1.CIStateRunning}},
		"CI of an older push":        {active, nil, nil, []aiv1.AgentTask{inCI("old")}, &MapIssueFacts{}},
		"the last round, in any order": {active, nil, nil, []aiv1.AgentTask{ran(func(r *aiv1.RunStatus) {
			r.ReviewRounds, r.BlockingFindings = []aiv1.ReviewRound{last, round(1, 1), round(1, 2)}, 1
		})}, &MapIssueFacts{Runs: 2, Rounds: 3, Review: &last, Blocking: 1}},
		"all texts, a planned release":  {active, plan, failed, []aiv1.AgentTask{ran(full)}, &MapIssueFacts{Runs: 2, MergeRequest: mr, Goal: "Pay by card", Acceptance: []string{"a", "b", "c"}, AcceptanceLeftOut: 3, Change: "Adds cards", Release: &MapIssueRelease{ID: 3, State: aiv1.ReleaseFailed, AfterIssue: 8, Reason: "no runner", Version: "2026.12.4"}}},
		"merged: all but the texts":     {aiv1.AutopilotItemMerged, plan, failed, []aiv1.AgentTask{ran(full)}, &MapIssueFacts{Runs: 2, MergeRequest: mr, Release: &MapIssueRelease{ID: 3, State: aiv1.ReleaseFailed, AfterIssue: 8, Version: "2026.12.4"}}},
		"skipped before it was started": {aiv1.AutopilotItemSkipped, plan, failed, nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			if got := factsOf(t, tt.state, tt.brief, tt.releases, tt.tasks...); !reflect.DeepEqual(got, tt.want) {
				g, _ := json.Marshal(got)
				w, _ := json.Marshal(tt.want)
				t.Errorf("facts = %s\nwant    %s", g, w)
			}
		})
	}
}

// Nobody knows with which release a loose issue goes out.
func TestMapFactsOfALooseIssue(t *testing.T) {
	three := item(3, aiv1.AutopilotItemActive)
	three.MergeRequestIID, three.MergeRequestURL = 70, shopMR70
	queue := aiv1.AgentTask{Namespace: "team-a", Name: "shop-queue", Spec: aiv1.AgentTaskSpec{ProjectRef: "shop", Type: aiv1.TaskTypeQueue},
		Status: aiv1.AgentTaskStatus{Autopilot: autopilotOf(aiv1.AutopilotRunning, three)}}
	run := stateRunning(3, 1, func(t *aiv1.AgentTask) {
		t.Spec.Milestone, t.Status.Run.Brief = nil, &aiv1.IssueBrief{Goal: "Loose"}
	})
	want := &MapIssueFacts{MergeRequest: &MapIssueMergeRequest{IID: 70, URL: shopMR70}, Goal: "Loose"}
	if got := cardOf(t, mapShop(nil, queue, run), "team-a/shop/queue/i3").IssueInfo.Facts; !reflect.DeepEqual(got, want) {
		t.Errorf("facts = %+v, want %+v", got, want)
	}
}

func TestMapFactsAreCut(t *testing.T) {
	long := strings.Repeat("ü", 201)
	f := factsOf(t, aiv1.AutopilotItemActive, nil, []aiv1.ReleaseRecord{{ID: 1, State: aiv1.ReleaseFailed, AfterIssue: 7, Reason: long}}, stateTask(7, aiv1.TaskPhaseIdle, func(t *aiv1.AgentTask) {
		t.Status.Run.RunCount = 1
		t.Status.Run.Brief = &aiv1.IssueBrief{Goal: long, Acceptance: []string{long, long[2:]}}
		t.Status.Run.Change = &aiv1.MergeRequestChange{What: long}
	}))
	cut := strings.Repeat("ü", 199) + "…"
	for what, got := range map[string]string{"goal": f.Goal, "point": f.Acceptance[0], "change": f.Change, "reason": f.Release.Reason} {
		if got != cut {
			t.Errorf("%s has %d characters and ends in %q", what, utf8.RuneCountInString(got), got[len(got)-4:])
		}
	}
	if f.Acceptance[1] != long[2:] {
		t.Error("a text of 200 characters is cut")
	}
}

// The cases are those of releaseOf in web/test/mapPages.test.mjs.
func TestReleaseOf(t *testing.T) {
	r := func(id int64, state aiv1.ReleaseState, after int64, issues ...int64) ReleaseView {
		return ReleaseView{ID: id, State: state, AfterIssue: after, Issues: issues}
	}
	out, soon, late := r(1, aiv1.ReleaseReleased, 1, 1), r(2, aiv1.ReleasePlanned, 3), r(3, aiv1.ReleasePlanned, 4)
	all := []ReleaseView{late, r(4, aiv1.ReleaseDropped, 2), soon, out}
	had, next, failed := r(5, aiv1.ReleaseAlreadyReleased, 3), r(6, aiv1.ReleasePlanned, 4), r(7, aiv1.ReleaseFailed, 1)
	both := []ReleaseView{had, next}
	for name, tt := range map[string]struct {
		iid      int64
		releases []ReleaseView
		merged   map[int64]int // hour
		want     int64
	}{
		"it names the issue":                {1, all, nil, 1},
		"the next one, not a dropped one":   {2, all, nil, 2},
		"the one right after it":            {3, all, nil, 2},
		"the one behind it":                 {4, all, nil, 3},
		"no release":                        {1, nil, nil, 0},
		"one failed, a later one has it":    {1, []ReleaseView{r(8, aiv1.ReleaseFailed, 1, 1), out}, nil, 1},
		"out before its turn":               {3, both, map[int64]int{3: 12}, 5},
		"merged before that":                {1, both, map[int64]int{1: 11, 3: 12}, 5},
		"merged after that":                 {2, both, map[int64]int{2: 13, 3: 12}, 6},
		"behind it, merged before":          {4, both, map[int64]int{4: 11, 3: 12}, 5},
		"a failed one does not come before": {1, []ReleaseView{failed, had, next}, map[int64]int{1: 11, 3: 12}, 5},
		"without the times nobody knows":    {1, both, map[int64]int{1: 11}, 6},
	} {
		t.Run(name, func(t *testing.T) {
			var rows []MilestoneIssueRow
			for iid := int64(1); iid <= 4; iid++ {
				row := MilestoneIssueRow{IID: iid}
				if h, ok := tt.merged[iid]; ok {
					row.MergedAt = optTime(time.Date(2026, 12, 31, h, 0, 0, 0, time.UTC))
				}
				rows = append(rows, row)
			}
			var got int64
			if r := releaseOf(tt.iid, tt.releases, rows); r != nil {
				got = r.ID
			}
			if got != tt.want {
				t.Errorf("release %d, want %d", got, tt.want)
			}
		})
	}
}

// fullMap is a map with 40 issues at work, each with an agent, a merge request, a
// running pipeline with jobs and all texts as long as they are stored.
func fullMap(jobs int) MapSnapshot {
	text := func(n int) string { return strings.Repeat("Text of an issue ", n/17+1)[:n] }
	names := make([]string, jobs)
	for i := range names {
		names[i] = fmt.Sprintf("integration-test-%d", i)
	}
	var items []aiv1.AutopilotItem
	var tasks []aiv1.AgentTask
	for iid := int64(100); iid < 140; iid++ {
		it := item(iid, aiv1.AutopilotItemActive)
		it.Title, it.MergeRequestIID, it.MergeRequestURL = text(70), iid+1000, fmt.Sprintf("https://gitlab.com/acme/shop/-/merge_requests/%d", iid+1000)
		items = append(items, it)
		task := stateRunning(iid, 5, func(t *aiv1.AgentTask) {
			t.Name = fmt.Sprintf("shop-issue-%d", iid)
			r := &t.Status.Run
			r.PushedSHA, r.RunCount, r.CurrentStep = "abc", 3, "6 review round 2"
			r.Brief = &aiv1.IssueBrief{Goal: text(300), Acceptance: []string{text(240), text(240), text(240), text(240)}}
			r.Change = &aiv1.MergeRequestChange{Why: text(600), What: text(1500)}
			r.ReviewRounds = []aiv1.ReviewRound{{Run: 3, Round: 2, At: *minutesAgo(9), Blocking: 2, Other: 4, Reviewers: 3, Errors: 1}}
			cs := jobsOf(iid, names...)
			for i := range cs.Items {
				cs.Items[i].ID, cs.Items[i].Stage, cs.Items[i].StartedAt, cs.Items[i].FinishedAt = 11_000_000_000+int64(i), "test", minutesAgo(4), minutesAgo(2)
			}
			t.Status.CI = &aiv1.CIStatus{SHA: "abc", State: aiv1.CIStateRunning, PipelineID: iid, PipelineURL: fmt.Sprintf("%s%d", shopPipelines, iid), Jobs: cs}
		})
		inCommand(2)(&task)
		tasks = append(tasks, task)
	}
	st := stateSpec(autopilotOf(aiv1.AutopilotRunning, items...))
	st.Status.Autopilot.Releases = []aiv1.ReleaseRecord{{ID: 1, State: aiv1.ReleaseFailed, AfterIssue: 139, Reason: text(400), DecidedAt: metav1.Time{Time: stateNow}}}
	return mapShop(func(in *mapInput) { in.transcript = func(string, string) bool { return true } }, append(tasks, st)...)
}

func TestMapSizeWithFortyIssuesAtWork(t *testing.T) {
	m := fullMap(12)
	kinds := map[MapKind]int{}
	for _, c := range m.Cards {
		kinds[c.Kind]++
	}
	if kinds[MapKindIssue] != 40 || kinds[MapKindAgent] != 40 || kinds[MapKindMergeRequest] != 40 || kinds[MapKindPipeline] != 40 {
		t.Fatalf("cards = %v", kinds)
	}
	b, more := mapJSON(m), mapJSON(fullMap(30))
	t.Logf("12 jobs each: %d KiB, 30 jobs each: %d KiB", len(b)>>10, len(more)>>10)
	if len(b) >= 256<<10 {
		t.Errorf("the snapshot has %d KiB, want less than 256", len(b)>>10)
	}
}
