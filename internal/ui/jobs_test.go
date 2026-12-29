package ui

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/jobs"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// fakeJobs is the history of ended jobs, filtered like the store does it.
type fakeJobs struct {
	rows  []store.Job
	calls store.JobCalls
	err   error
	// asked are the arguments of the last JobCalls.
	asked string
}

func (f *fakeJobs) Jobs(_ context.Context, q store.JobQuery) ([]store.Job, error) {
	var out []store.Job
	for _, j := range f.rows {
		if slices.Contains(q.Projects, store.ProjectKey{Namespace: j.Namespace, Name: j.Project}) && !slices.Contains(q.Except, j.UID) &&
			(q.Client == "" || q.Client == j.Client) && (q.Phase == "" || q.Phase == j.Phase) &&
			(q.Before.IsZero() || newerJob(store.Job{CreatedAt: q.Before, UID: q.BeforeUID}, j) < 0) {
			out = append(out, j)
		}
	}
	slices.SortFunc(out, newerJob)
	return out[:min(len(out), q.Limit)], f.err
}

func (f *fakeJobs) Job(_ context.Context, uid string) (store.Job, error) {
	for _, j := range f.rows {
		if j.UID == uid {
			return j, f.err
		}
	}
	return store.Job{}, pgx.ErrNoRows
}

func (f *fakeJobs) JobCalls(_ context.Context, p store.ProjectKey, task, key string) (store.JobCalls, error) {
	f.asked = fmt.Sprint(p, task, key)
	return f.calls, f.err
}

func (f *fakeJobs) JobSums(_ context.Context, _ store.ProjectKey, client string, since time.Time, except []string) (store.JobSums, error) {
	var sum store.JobSums
	for _, j := range f.rows {
		if j.Client == client && !j.CreatedAt.Before(since) && !slices.Contains(except, j.UID) {
			sum.Jobs++
			if j.CostUSD != nil {
				sum.CostUSD += *j.CostUSD
			} else {
				sum.CostUnknown++
			}
		}
	}
	return sum, f.err
}

func (f *fakeJobs) LastJobEnds(_ context.Context, _ store.ProjectKey, client string, n int, except []string) ([]store.JobEnd, error) {
	var out []store.JobEnd
	for _, j := range f.rows {
		if j.Client == client && !slices.Contains(except, j.UID) {
			out = append(out, store.JobEnd{Phase: j.Phase, At: j.FinishedAt})
		}
	}
	slices.SortFunc(out, func(a, b store.JobEnd) int { return b.At.Compare(a.At) })
	return out[:min(len(out), n)], f.err
}

const jobSecret = "SECRET"

// pastJob is a row of the app art, created age ago, that ran for a minute.
func pastJob(uid string, age time.Duration, phase aiv1.JobPhase) store.Job {
	created, cost := time.Now().Add(-age).UTC().Truncate(time.Second), 0.5
	return store.Job{UID: uid, Namespace: "team-a", Project: "shop", Client: "art", Name: "art-" + uid, Phase: string(phase), Model: "sonnet",
		Title: jobSecret + " title", Link: "https://art.example.com/" + jobSecret, Message: jobSecret + " message", MCPHost: "art.example.com",
		CostUSD: &cost, MaxCostUSD: 1, TimeoutSeconds: 600, CreatedAt: created, StartedAt: &created, FinishedAt: created.Add(time.Minute),
		Callback: store.JobCallbackFailed, CallbackError: jobSecret + " callback"}
}

func liveJob(uid string, age time.Duration, phase aiv1.JobPhase) *aiv1.AgentJob {
	created := metav1.NewTime(time.Now().Add(-age).Truncate(time.Second))
	j := &aiv1.AgentJob{ObjectMeta: metav1.ObjectMeta{Namespace: "team-a", Name: "art-" + uid, UID: types.UID(uid), CreationTimestamp: created},
		Spec: aiv1.AgentJobSpec{ProjectRef: "shop", Client: "art", Prompt: jobSecret + " prompt", Title: jobSecret + " title", Model: "sonnet",
			MaxCostUSD: "1", TimeoutSeconds: 600, MCP: aiv1.JobMCPServer{Name: "art", URL: "https://art.example.com/mcp"}},
		Status: aiv1.AgentJobStatus{Phase: phase, Message: jobSecret + " message"}}
	if phase != aiv1.JobPhasePending {
		j.Status.StartedAt = &created
	}
	if phase != aiv1.JobPhasePending && phase != aiv1.JobPhaseRunning {
		end := metav1.NewTime(created.Add(time.Minute))
		j.Status.FinishedAt, j.Status.CostUSD = &end, "0.25"
	}
	return j
}

func jobClient(name, namespace, project string) JobClient {
	return JobClient{Name: name, Project: jobs.ObjectRef{Namespace: namespace, Name: project}, MaxConcurrent: 3}
}

// jobsEnv is a Desk with the app art on team-a/shop, which the user sees, and
// bank on team-b/billing, which they do not. owner makes them an owner of both.
func jobsEnv(t *testing.T, owner bool, history *fakeJobs, live ...*aiv1.AgentJob) *testEnv {
	t.Helper()
	cfg := withResearch(oidcConfig(Rule{Roles: []string{"shop-devs"}, Projects: []string{"team-a/shop"}}), false)
	cfg.Jobs.Clients = []JobClient{jobClient("bank", "team-b", "billing"), jobClient("art", "team-a", "shop")}
	env := newTestEnv(t, cfg)
	if history != nil {
		env.server.jobReads = history
	}
	for _, j := range live {
		if err := env.reader.Create(t.Context(), j); err != nil {
			t.Fatal(err)
		}
	}
	if owner {
		for ns, name := range map[string]string{"team-a": "shop", "team-b": "billing"} {
			ap := &aiv1.AgentProject{}
			if err := env.reader.Get(t.Context(), client.ObjectKey{Namespace: ns, Name: name}, ap); err != nil {
				t.Fatal(err)
			}
			ap.Spec.LooseIssues.OwnerSubjects = []string{"ada@example.com"}
			if err := env.reader.Update(t.Context(), ap); err != nil {
				t.Fatal(err)
			}
		}
	}
	env.idp.user = map[string]any{"sub": "u1", "email": "ada@example.com"}
	env.idp.info = map[string]any{"urn:zitadel:iam:org:project:roles": map[string]any{"shop-devs": map[string]any{}}}
	env.login(t, "/")
	return env
}

func (e *testEnv) jobs(t *testing.T, query string) (JobsView, string) {
	t.Helper()
	var v JobsView
	if code := e.get(t, "/api/v1/jobs"+query, &v); code != http.StatusOK {
		t.Fatalf("%s: status %d", query, code)
	}
	uids := make([]string, len(v.Jobs))
	for i, j := range v.Jobs {
		uids[i] = j.UID
	}
	return v, strings.Join(uids, " ")
}

// A job is in the list once: from the cluster while it exists, then from the
// history. Filters and pages go over both.
func TestJobsList(t *testing.T) {
	history := &fakeJobs{rows: []store.Job{
		pastJob("ended", 2*time.Hour, aiv1.JobPhaseFailed), // still exists, with a newer status
		pastJob("old", 48*time.Hour, aiv1.JobPhaseSucceeded),
		pastJob("cancelled", 3*time.Hour, aiv1.JobPhaseCancelled),
	}}
	foreign := liveJob("foreign", time.Minute, aiv1.JobPhaseRunning)
	foreign.Namespace, foreign.Spec.ProjectRef, foreign.Spec.Client = "team-b", "billing", "bank"
	env := jobsEnv(t, false, history, foreign, liveJob("ended", 2*time.Hour, aiv1.JobPhaseSucceeded),
		liveJob("running", time.Hour, aiv1.JobPhaseRunning), liveJob("waiting", time.Minute, aiv1.JobPhasePending))
	for query, want := range map[string]string{
		"":                               "waiting running ended cancelled old",
		"?state=waiting":                 "waiting",
		"?state=running":                 "running",
		"?state=succeeded":               "ended old",
		"?state=failed":                  "",
		"?state=cancelled&client=art":    "cancelled",
		"?client=bank":                   "",
		"?state=succeeded&client=nobody": "",
	} {
		v, got := env.jobs(t, query)
		if got != want || v.History != "on" || v.Next != "" {
			t.Errorf("%s: %q, history %s, next %q; want %q", query, got, v.History, v.Next, want)
		}
	}
	for _, query := range []string{"?state=done", "?before=x", "?before=2026-01-01T00:00:00Z_"} {
		if code := env.get(t, "/api/v1/jobs"+query, nil); code != http.StatusBadRequest {
			t.Errorf("%s: status %d", query, code)
		}
	}

	v, _ := env.jobs(t, "")
	if len(v.Apps) != 1 {
		t.Fatalf("apps %+v, want art only", v.Apps)
	}
	app := v.Apps[0]
	// Day: the four of today, 0.25 for ended and 0.5 for cancelled.
	if app.Name != "art" || app.Slots != 3 || app.Running != 1 || app.Waiting != 1 || app.Failing || app.Week == nil ||
		app.Day != (JobFigures{Jobs: 4, CostUSD: 0.75}) || *app.Week != (JobFigures{Jobs: 5, CostUSD: 1.25}) {
		t.Errorf("app %+v, week %+v", app, app.Week)
	}
}

func TestJobsPages(t *testing.T) {
	history := &fakeJobs{}
	var live []*aiv1.AgentJob
	for i := range 45 {
		age := time.Duration(i+1) * time.Hour
		if uid := fmt.Sprintf("j%02d", i); i%10 == 0 {
			live = append(live, liveJob(uid, age, aiv1.JobPhaseSucceeded))
		} else {
			history.rows = append(history.rows, pastJob(uid, age, aiv1.JobPhaseSucceeded))
		}
	}
	env := jobsEnv(t, false, history, live...)
	var got []string
	query := ""
	for page := range 3 {
		v, uids := env.jobs(t, query)
		got = append(got, strings.Fields(uids)...)
		if (v.Next == "") != (page == 2) {
			t.Fatalf("page %d: next %q", page, v.Next)
		}
		query = "?before=" + v.Next
	}
	if len(got) != 45 || !slices.IsSorted(got) {
		t.Errorf("%d jobs over the pages: %v", len(got), got)
	}
}

// The texts of an app and its agent are for the owners of the project.
func TestJobTextsForOwners(t *testing.T) {
	for _, owner := range []bool{true, false} {
		env := jobsEnv(t, owner, &fakeJobs{rows: []store.Job{pastJob("past", 48*time.Hour, aiv1.JobPhaseFailed)}},
			liveJob("live", time.Hour, aiv1.JobPhaseSucceeded))
		for path, want := range map[string]int{
			"/api/v1/jobs":      5, // both titles and messages, one link
			"/api/v1/jobs/live": 3, // title, message, prompt
			"/api/v1/jobs/past": 4, // title, link, message, callback error; no prompt is stored
		} {
			code, _, body := env.getText(t, path)
			if !owner {
				want = 0
			}
			if n := strings.Count(body, jobSecret); code != http.StatusOK || n != want || strings.Contains(body, `"owner":true`) != owner {
				t.Errorf("owner %v, %s: %d with %d texts, want %d: %s", owner, path, code, n, want, body)
			}
		}
	}
}

func TestJobDetail(t *testing.T) {
	history := &fakeJobs{rows: []store.Job{pastJob("past", 48*time.Hour, aiv1.JobPhaseSucceeded), pastJob("hidden", time.Hour, aiv1.JobPhaseSucceeded)},
		calls: store.JobCalls{Turns: 7, Tools: map[string]int64{"b": 2, "a": 2, "save": 5}}}
	history.rows[1].Namespace, history.rows[1].Project = "team-b", "billing"
	hidden := liveJob("hidden-live", time.Hour, aiv1.JobPhaseRunning)
	hidden.Namespace, hidden.Spec.ProjectRef = "team-b", "billing"
	env := jobsEnv(t, true, history, hidden)
	var d JobDetail
	if code := env.get(t, "/api/v1/jobs/past", &d); code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	if d.State != "succeeded" || d.Turns != 7 || fmt.Sprint(d.Tools) != "[{save 5} {a 2} {b 2}]" || d.Callback != "failed" || d.MCPHost != "art.example.com" {
		t.Errorf("detail %+v", d)
	}
	if want := fmt.Sprint(store.ProjectKey{Namespace: "team-a", Name: "shop"}, jobs.CallTask("art", "art-past"), jobs.CallKey("past")); history.asked != want {
		t.Errorf("asked for the calls of %s, want %s", history.asked, want)
	}
	for _, uid := range []string{"hidden", "hidden-live", "nobody"} {
		if code := env.get(t, "/api/v1/jobs/"+uid, nil); code != http.StatusNotFound {
			t.Errorf("%s: status %d", uid, code)
		}
	}
}

// Without the database the page lists the jobs that exist and says so.
func TestJobsWithoutHistory(t *testing.T) {
	live := func() *aiv1.AgentJob { return liveJob("live", time.Hour, aiv1.JobPhaseSucceeded) }
	for name, tc := range map[string]struct {
		history *fakeJobs
		off     bool
		want    string
		past    int // the answer for a job that is only in the history
	}{
		"off":           {nil, true, "off", http.StatusNotFound},
		"not connected": {nil, false, "down", http.StatusServiceUnavailable},
		"failing":       {&fakeJobs{err: errors.New("connection reset"), rows: []store.Job{pastJob("past", 48*time.Hour, aiv1.JobPhaseFailed)}}, false, "down", http.StatusInternalServerError},
	} {
		env := jobsEnv(t, false, tc.history, live())
		if tc.off {
			env.server.cfg.Research = ResearchConfig{}
		}
		v, _ := env.jobs(t, "")
		if v.History != tc.want || !slices.ContainsFunc(v.Jobs, func(j JobRow) bool { return j.UID == "live" }) {
			t.Errorf("%s: %+v", name, v)
		}
		if a := v.Apps[0]; a.Week != nil || a.Day != (JobFigures{Jobs: 1, CostUSD: 0.25}) {
			t.Errorf("%s: app %+v", name, a)
		}
		for uid, code := range map[string]int{"live": http.StatusOK, "past": tc.past} {
			if got := env.get(t, "/api/v1/jobs/"+uid, nil); got != code {
				t.Errorf("%s: job %s: %d, want %d", name, uid, got, code)
			}
		}
	}
}

// The card warns when the last three ended jobs failed, live ones included.
func TestJobAppFailing(t *testing.T) {
	failed, ok := aiv1.JobPhaseFailed, aiv1.JobPhaseSucceeded
	for name, tc := range map[string]struct {
		past []aiv1.JobPhase // newest first, after the live one
		live aiv1.JobPhase
		want bool
	}{
		"three failed":         {[]aiv1.JobPhase{failed, failed, ok}, failed, true},
		"the last succeeded":   {[]aiv1.JobPhase{failed, failed, failed}, ok, false},
		"only two":             {[]aiv1.JobPhase{failed}, failed, false},
		"a running one is not": {[]aiv1.JobPhase{failed, failed, failed}, aiv1.JobPhaseRunning, true},
		"a cancelled between":  {[]aiv1.JobPhase{aiv1.JobPhaseCancelled, failed, failed}, failed, false},
	} {
		history := &fakeJobs{}
		for i, p := range tc.past {
			history.rows = append(history.rows, pastJob(fmt.Sprint("p", i), time.Duration(i+2)*time.Hour, p))
		}
		app, err := jobApp(t.Context(), history, jobClient("art", "team-a", "shop"), []*aiv1.AgentJob{liveJob("l", time.Hour, tc.live)}, nil, time.Now())
		if err != nil || app.Failing != tc.want {
			t.Errorf("%s: failing %v, %v", name, app.Failing, err)
		}
	}
}

// An unknown cost is counted beside the sum. A job that never started, and one
// that has not ended, has no cost to miss.
func TestJobFiguresUnknownCost(t *testing.T) {
	now := time.Now()
	unknown := pastJob("a", time.Hour, aiv1.JobPhaseCancelled)
	unknown.CostUSD = nil
	never, running, old := unknown, unknown, pastJob("b", 25*time.Hour, aiv1.JobPhaseSucceeded)
	never.StartedAt, running.FinishedAt = nil, time.Time{}
	var f JobFigures
	for _, j := range []store.Job{unknown, never, running, old, pastJob("c", time.Hour, aiv1.JobPhaseSucceeded)} {
		f.count(j, now.Add(-jobsDay))
	}
	if f != (JobFigures{Jobs: 4, CostUSD: 0.5, CostUnknown: 1}) {
		t.Errorf("figures %+v", f)
	}
}

// The page is there for who sees the project of a registered app.
func TestJobsFeature(t *testing.T) {
	has := func(env *testEnv) bool {
		var got featuresResponse
		env.get(t, "/api/v1/features", &got)
		return slices.Contains(got.Features, Feature{Name: FeatureNameJobs})
	}
	env := jobsEnv(t, false, &fakeJobs{})
	if !has(env) {
		t.Error("no jobs feature for a user who sees art's project")
	}
	env.server.cfg.Jobs.Clients = []JobClient{jobClient("bank", "team-b", "billing")}
	if v, _ := env.jobs(t, ""); has(env) || len(v.Apps) != 0 {
		t.Errorf("a jobs feature or an app for a user who sees no app's project: %+v", v)
	}
	env.server.cfg.Jobs.Clients = nil
	for _, path := range []string{"/api/v1/jobs", "/api/v1/jobs/x"} {
		if code := env.get(t, path, nil); code != http.StatusNotFound || has(env) {
			t.Errorf("%s without apps: status %d", path, code)
		}
	}
}

func TestJobEvent(t *testing.T) {
	e, ok := eventOf(liveJob("a", time.Hour, aiv1.JobPhaseRunning))
	if !ok || e != (Event{Kind: EventJob, Namespace: "team-a", Name: "art-a", Project: "shop"}) {
		t.Errorf("event %+v, %v", e, ok)
	}
}
