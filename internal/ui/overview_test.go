package ui

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// fakeSpendSince answers today's totals for a since within the last day,
// the week's otherwise, or err; it records the queries.
type fakeSpendSince struct {
	day, week store.SpendTotals
	err       error
	projects  [][]store.ProjectKey
	since     []time.Time
}

func (f *fakeSpendSince) SpendSince(_ context.Context, projects []store.ProjectKey, since time.Time) (store.SpendTotals, error) {
	f.projects, f.since = append(f.projects, projects), append(f.since, since)
	if time.Since(since) <= 24*time.Hour {
		return f.day, f.err
	}
	return f.week, f.err
}

// overviewEnv is milestonesEnv plus, in team-a/shop, a second running
// implement task (#43 of %4, running since an hour) and two queued ones
// (#45 of %6, #44 of %4: #44 is next, its milestone is older), and an idle
// project team-a/cart with a usage limit and a running autopilot %2 whose
// next pending issue is #12, and a project team-a/empty with nothing.
func overviewEnv(t *testing.T) (*testEnv, time.Time) {
	t.Helper()
	env := milestonesEnv(t)
	since := time.Now().Add(-time.Hour).Truncate(time.Second)
	impl := func(ns, project string, ms, issue int64, phase aiv1.TaskPhase) *aiv1.AgentTask {
		return &aiv1.AgentTask{
			ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: project + "-" + string(rune('0'+issue%10)) + "-i"},
			Spec: aiv1.AgentTaskSpec{ProjectRef: project, Type: aiv1.TaskTypeImplement, RunRequest: 1,
				Milestone: &aiv1.MilestoneRef{IID: ms}, Issue: &aiv1.IssueRef{IID: issue, Title: "Issue " + string(rune('0'+issue%10))}},
			Status: aiv1.AgentTaskStatus{Phase: phase},
		}
	}
	running := impl("team-a", "shop", 4, 43, aiv1.TaskPhaseRunning)
	running.Status.Run.LastActivityTime = &metav1.Time{Time: since}
	limit := []aiv1.UsageLimit{{Engine: "claude", Until: metav1.NewTime(since.Add(3 * time.Hour)), Message: "5-hour limit"}}
	cart := &aiv1.AgentProject{ObjectMeta: metav1.ObjectMeta{Namespace: "team-a", Name: "cart"},
		Spec:   aiv1.AgentProjectSpec{GitLab: aiv1.GitLabSpec{URL: "https://gitlab.example.com", Project: "acme/cart"}},
		Status: aiv1.AgentProjectStatus{UsageLimits: limit}}
	empty := &aiv1.AgentProject{ObjectMeta: metav1.ObjectMeta{Namespace: "team-a", Name: "empty"}}
	m2 := specTask("team-a", "cart", 2, 0, &aiv1.AutopilotStatus{Phase: aiv1.AutopilotRunning, Items: []aiv1.AutopilotItem{
		{IID: 11, State: aiv1.AutopilotItemMerged}, {IID: 12, State: aiv1.AutopilotItemPending}, {IID: 13, State: aiv1.AutopilotItemPending}}})
	m2.Status.Plan = []aiv1.PlannedIssue{{Key: "a", IID: 11}, {Key: "b", IID: 12, Title: "Coupons"}}
	for _, o := range []client.Object{running, impl("team-a", "shop", 6, 45, aiv1.TaskPhaseQueued),
		impl("team-a", "shop", 4, 44, aiv1.TaskPhaseQueued), cart, empty, m2} {
		if err := env.reader.Create(context.Background(), o); err != nil {
			t.Fatal(err)
		}
	}
	return env, since
}

func TestOverviewWithoutDatabase(t *testing.T) {
	env, since := overviewEnv(t)
	var o OverviewView
	if code := env.get(t, "/api/v1/overview", &o); code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	// shop %4 and cart %2 run, %5 is paused, %6 waits; billing's %8 is not
	// visible.
	if o.Running != 2 || o.Paused != 1 || o.Waiting != 1 {
		t.Errorf("strip = %+v", o)
	}
	var inbox struct{ Items []InboxItem }
	env.get(t, "/api/v1/inbox", &inbox)
	if o.NeedsYou == 0 || o.NeedsYou != len(inbox.Items) {
		t.Errorf("needsYou = %d, inbox has %d", o.NeedsYou, len(inbox.Items))
	}
	if o.SpendToday != nil || o.Spend7d != nil || o.History {
		t.Errorf("spend without a database = %v, %v, history %v", o.SpendToday, o.Spend7d, o.History)
	}

	// cart: idle, its next issue and limit; shop: #43 since an hour, then
	// testObjects' #42 without a start; both with shop's next, #44. empty
	// has no work and stays out.
	next := &WorkingNext{IssueIID: 44, Title: "Issue 4", MilestoneIID: 4}
	type entry struct {
		project string
		issue   int64
		task    string
		next    WorkingNext
	}
	var got []entry
	for _, w := range o.Working {
		e := entry{w.Project, w.IssueIID, w.Task, WorkingNext{}}
		if w.Next != nil {
			e.next = *w.Next
		}
		got = append(got, e)
	}
	want := []entry{
		{"cart", 0, "", WorkingNext{IssueIID: 12, Title: "Coupons", MilestoneIID: 2}},
		{"shop", 43, "shop-3-i", *next},
		{"shop", 42, "shop-42-add-paypal", *next},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("working:\n got %+v\nwant %+v", got, want)
	}
	if c := o.Working[0]; len(c.UsageLimits) != 1 || c.UsageLimits[0].Message != "5-hour limit" || c.Since != nil || c.Title != "" {
		t.Errorf("idle cart = %+v", c)
	}
	if w := o.Working[1]; w.Since == nil || !w.Since.Equal(since) || w.MilestoneIID != 4 || w.Title != "Issue 3" || w.Namespace != "team-a" {
		t.Errorf("running #43 = %+v", w)
	}
}

// TestOverviewNowAndNext: a running task's step and CI state, and the
// project's held issues and its running and next milestone of the queue,
// repeated on each of its entries.
func TestOverviewNowAndNext(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	stepSince := now.Add(-4 * time.Minute)
	ap := &aiv1.AgentProject{ObjectMeta: metav1.ObjectMeta{Namespace: "team-a", Name: "shop"},
		Status: aiv1.AgentProjectStatus{MilestoneOrder: []int64{4, 5, 6}}}
	spec := func(iid int64, ap *aiv1.AutopilotStatus) aiv1.AgentTask {
		s := *specTask("team-a", "shop", iid, int(iid), ap)
		s.Spec.Autopilot = true
		return s
	}
	hold := func(reason string) *aiv1.ItemHold { return &aiv1.ItemHold{Kind: aiv1.PauseKind("ci"), Reason: reason} }
	// %4 runs: #41 is held (its title from the plan), #42 has a hold but is
	// merged, #43 runs a step. %5 is paused, with a held issue that stays
	// out; %6 waits for its turn and is next.
	m4 := spec(4, &aiv1.AutopilotStatus{Phase: aiv1.AutopilotRunning, Items: []aiv1.AutopilotItem{
		{IID: 41, State: aiv1.AutopilotItemActive, Hold: hold("CI red twice")},
		{IID: 42, State: aiv1.AutopilotItemMerged, Hold: hold("stale")},
		{IID: 43, State: aiv1.AutopilotItemActive}}})
	m4.Status.Plan = []aiv1.PlannedIssue{{Key: "a", IID: 41, Title: "Refunds"}}
	m5 := spec(5, &aiv1.AutopilotStatus{Phase: aiv1.AutopilotPaused, Items: []aiv1.AutopilotItem{
		{IID: 51, State: aiv1.AutopilotItemActive, Hold: hold("paused anyway")}}})
	m6 := spec(6, &aiv1.AutopilotStatus{Phase: aiv1.AutopilotRunning})
	impl := func(name string, issue int64, step string, ci aiv1.CIState) aiv1.AgentTask {
		t := aiv1.AgentTask{ObjectMeta: metav1.ObjectMeta{Namespace: "team-a", Name: name},
			Spec: aiv1.AgentTaskSpec{ProjectRef: "shop", Type: aiv1.TaskTypeImplement, Milestone: &aiv1.MilestoneRef{IID: 4},
				Issue: &aiv1.IssueRef{IID: issue, Title: "Issue"}},
			Status: aiv1.AgentTaskStatus{Phase: aiv1.TaskPhaseRunning, CI: &aiv1.CIStatus{State: ci}}}
		if step != "" {
			t.Status.Run.CurrentStep, t.Status.Run.CurrentStepSince = step, &metav1.Time{Time: stepSince}
		}
		return t
	}
	// #45 is between runs while its pipeline runs: a CI wait. #46's pipeline
	// is pending too, but its task is archived.
	idle, archived := impl("shop-45", 45, "", aiv1.CIStateRunning), impl("shop-46", 46, "", aiv1.CIStatePending)
	idle.Status.Phase, archived.Status.Phase = aiv1.TaskPhaseIdle, aiv1.TaskPhaseArchived
	tasks := []aiv1.AgentTask{m4, m5, m6, impl("shop-43", 43, "3 run implementer", aiv1.CIStateSuccess),
		impl("shop-44", 44, "", aiv1.CIStateRunning), idle, archived}

	got := workingNow(map[string]*aiv1.AgentProject{"team-a/shop": ap}, tasks, now)
	if len(got) != 2 {
		t.Fatalf("working = %+v", got)
	}
	steps := map[int64]WorkingNow{got[0].IssueIID: got[0], got[1].IssueIID: got[1]}
	if w := steps[43]; w.Step != "3 run implementer" || w.StepSince == nil || !w.StepSince.Equal(stepSince) || w.CI != aiv1.CIStateSuccess {
		t.Errorf("#43 = %+v", w)
	}
	if w := steps[44]; w.Step != "" || w.StepSince != nil || w.CI != aiv1.CIStateRunning {
		t.Errorf("#44 between runs = %+v", w)
	}
	wantHeld := []HeldItem{{IssueIID: 41, Title: "Refunds", MilestoneIID: 4, Reason: "CI red twice"}}
	wantMilestones := []OverviewMilestone{{IID: 4, Title: "M4", State: "running"}, {IID: 6, Title: "M6", State: "next"}}
	wantCI := []WorkingNext{{IssueIID: 45, Title: "Issue", MilestoneIID: 4}}
	for _, w := range got {
		if !slices.Equal(w.Held, wantHeld) || !slices.Equal(w.Milestones, wantMilestones) || !slices.Equal(w.CIWaits, wantCI) {
			t.Errorf("#%d: held %+v, milestones %+v, CI waits %+v", w.IssueIID, w.Held, w.Milestones, w.CIWaits)
		}
	}

	// Without a running milestone (the first is paused), the next one is
	// the first waiting for its turn.
	q := []QueueEntry{{IID: 5, Title: "M5", State: "paused"}, {IID: 6, Title: "M6", State: "holding"}, {IID: 7, State: "waiting"}}
	if m := overviewMilestones(q); !slices.Equal(m, []OverviewMilestone{{IID: 6, Title: "M6", State: "next"}}) {
		t.Errorf("paused first = %+v", m)
	}
	if m := overviewMilestones(nil); m != nil {
		t.Errorf("empty queue = %+v", m)
	}
}

// TestOverviewUsageCap: WorkingNow carries status.usageCap only while the
// hold is still ahead of now (UsageCapHold).
func TestOverviewUsageCap(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	until := metav1.NewTime(now.Add(2 * time.Hour))
	cap := &aiv1.UsageCap{Engine: aiv1.EngineClaude, Window: "five_hour", Percent: 82, CapPercent: 80, Until: until}
	held := &aiv1.AgentProject{ObjectMeta: metav1.ObjectMeta{Namespace: "team-a", Name: "held"},
		Status: aiv1.AgentProjectStatus{UsageCap: cap}}
	passed := &aiv1.AgentProject{ObjectMeta: metav1.ObjectMeta{Namespace: "team-a", Name: "passed"},
		Status: aiv1.AgentProjectStatus{UsageCap: &aiv1.UsageCap{Engine: aiv1.EngineClaude, Window: "five_hour",
			Percent: 90, CapPercent: 80, Until: metav1.NewTime(now.Add(-time.Minute))}}}
	// A running autopilot keeps both projects in Working even without a
	// running implement task.
	spec := func(project string) aiv1.AgentTask {
		return *specTask("team-a", project, 1, 0, &aiv1.AutopilotStatus{Phase: aiv1.AutopilotRunning,
			Items: []aiv1.AutopilotItem{{IID: 10, State: aiv1.AutopilotItemPending}}})
	}
	got := workingNow(map[string]*aiv1.AgentProject{"team-a/held": held, "team-a/passed": passed},
		[]aiv1.AgentTask{spec("held"), spec("passed")}, now)
	by := map[string]WorkingNow{}
	for _, w := range got {
		by[w.Project] = w
	}
	if w := by["held"]; w.UsageCap == nil || w.UsageCap.Window != "five_hour" || w.UsageCap.Percent != 82 ||
		w.UsageCap.CapPercent != 80 || !w.UsageCap.Until.Equal(&until) {
		t.Errorf("held = %+v", w.UsageCap)
	}
	if w := by["passed"]; w.UsageCap != nil {
		t.Errorf("passed until must drop usageCap: %+v", w.UsageCap)
	}
}

func TestOverviewDays(t *testing.T) {
	now := time.Date(2026, 11, 21, 23, 30, 0, 0, time.UTC)
	utcDay := time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC)
	berlin := time.Date(2026, 11, 21, 23, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, query string
		today       time.Time
		week        time.Time
	}{
		{"berlin", "tz=Europe/Berlin", berlin, time.Date(2026, 11, 15, 23, 0, 0, 0, time.UTC)},
		{"missing", "", utcDay, utcDay.AddDate(0, 0, -6)},
		{"unknown", "tz=Nowhere/Else", utcDay, utcDay.AddDate(0, 0, -6)},
		{"local", "tz=Local", utcDay, utcDay.AddDate(0, 0, -6)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q, _ := url.ParseQuery(tc.query)
			today, week := overviewDays(now, q)
			if !today.Equal(tc.today) || !week.Equal(tc.week) {
				t.Errorf("got %v, %v; want %v, %v", today, week, tc.today, tc.week)
			}
		})
	}
}

func TestOverviewTZUnknownAnswers200(t *testing.T) {
	env, _ := overviewEnv(t)
	env.server.overviewSpend = &fakeSpendSince{}
	for _, q := range []string{"", "?tz=Nowhere/Else", "?tz=Local", "?tz=Europe/Berlin"} {
		var o OverviewView
		if code := env.get(t, "/api/v1/overview"+q, &o); code != http.StatusOK || !o.History {
			t.Errorf("%q: status %d, history %v", q, code, o.History)
		}
	}
}

func TestOverviewWithSpend(t *testing.T) {
	env, _ := overviewEnv(t)
	fake := &fakeSpendSince{day: store.SpendTotals{CostUSD: store.USD(1.5), InputTokens: 100, Calls: 2},
		week: store.SpendTotals{CostUSD: store.USD(12), InputTokens: 900, OutputTokens: 100, Calls: 9}}
	env.server.overviewSpend = fake
	var o OverviewView
	if code := env.get(t, "/api/v1/overview", &o); code != http.StatusOK || !o.History {
		t.Fatalf("status %d, history %v", code, o.History)
	}
	if d := o.SpendToday; d == nil || d.CostUSD != "1.50" || !d.CostKnown || d.Tokens != 100 || d.CostFrom != CostFromCalls || d.Spend != nil {
		t.Errorf("spendToday = %+v", d)
	}
	if w := o.Spend7d; w == nil || w.CostUSD != "12.00" || w.Tokens != 1000 {
		t.Errorf("spend7d = %+v", w)
	}
	// The visible projects only; today from UTC midnight, the week the 6
	// days before it too.
	if len(fake.projects) != 2 {
		t.Fatalf("%d queries", len(fake.projects))
	}
	keys := slices.SortedFunc(slices.Values(fake.projects[0]), func(a, b store.ProjectKey) int {
		return compareKeys(a, b)
	})
	if !slices.Equal(keys, []store.ProjectKey{{Namespace: "team-a", Name: "cart"}, {Namespace: "team-a", Name: "empty"},
		{Namespace: "team-a", Name: "shop"}}) {
		t.Errorf("projects = %v", keys)
	}
	y, m, d := time.Now().UTC().Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	if !fake.since[0].Equal(today) || !fake.since[1].Equal(today.AddDate(0, 0, -6)) {
		t.Errorf("since = %v", fake.since)
	}

	// A failing store: unknown spend, no history.
	fake.err = errors.New("connection refused")
	o = OverviewView{}
	if code := env.get(t, "/api/v1/overview", &o); code != http.StatusOK || o.History || o.SpendToday != nil || o.Spend7d != nil {
		t.Errorf("failing store: status %d, %+v", code, o)
	}
	if o.Running != 2 || len(o.Working) != 3 {
		t.Errorf("failing store keeps the live parts: %+v", o)
	}
}

func compareKeys(a, b store.ProjectKey) int {
	return cmp.Or(cmp.Compare(a.Namespace, b.Namespace), cmp.Compare(a.Name, b.Name))
}

func TestOverviewFinishing(t *testing.T) {
	env, _ := overviewEnv(t)
	// done-only: one done autopilot milestone held open, nothing else running.
	doneOnly := &aiv1.AgentProject{ObjectMeta: metav1.ObjectMeta{Namespace: "team-a", Name: "done-only"},
		Spec: aiv1.AgentProjectSpec{GitLab: aiv1.GitLabSpec{URL: "https://gitlab.example.com", Project: "acme/done-only"}}}
	m9 := specTask("team-a", "done-only", 9, 0, &aiv1.AutopilotStatus{Phase: aiv1.AutopilotDone, CloseWaitsFor: []int64{50}})
	m9.Spec.Autopilot = true
	// cart already has a running autopilot; add a finishing milestone too.
	m3 := specTask("team-a", "cart", 3, 0, &aiv1.AutopilotStatus{Phase: aiv1.AutopilotDone, CloseWaitsFor: []int64{99}})
	m3.Spec.Autopilot = true
	for _, o := range []client.Object{doneOnly, m9, m3} {
		if err := env.reader.Create(context.Background(), o); err != nil {
			t.Fatal(err)
		}
	}
	var o OverviewView
	if code := env.get(t, "/api/v1/overview", &o); code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	byProject := map[string][]WorkingNow{}
	for _, w := range o.Working {
		byProject[w.Project] = append(byProject[w.Project], w)
	}
	if got := byProject["done-only"]; len(got) != 1 || got[0].Finishing != 1 || got[0].IssueIID != 0 || got[0].Next != nil {
		t.Errorf("finishing-only card = %+v", got)
	}
	if got := byProject["cart"]; len(got) != 1 || got[0].Finishing != 1 || got[0].Next == nil {
		t.Errorf("finishing with other work = %+v", got)
	}
	for _, w := range byProject["shop"] {
		if w.Finishing != 0 {
			t.Errorf("shop without Spec.Autopilot done = finishing %d on %+v", w.Finishing, w)
		}
	}
	if _, ok := byProject["empty"]; ok {
		t.Errorf("empty with finishing 0 must stay out: %+v", byProject["empty"])
	}
}
