package ui

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab/gitlabfake"
	"github.com/jonathanwiemers/ai-operator/internal/marker"
	"github.com/jonathanwiemers/ai-operator/internal/naming"
)

const (
	shopLoose     = "/api/v1/projects/team-a/shop/loose-issues"
	shopLooseOpen = shopLoose + "/open"
)

// looseEnv logs in ada@example.com with steer and chat on team-a, connects
// their GitLab and turns the shop's loose issues queue on (or off). Its
// GitLab has #50, #51 and #53 without a milestone and #54 in one.
func looseEnv(t *testing.T, enabled bool) (*testEnv, *gitlabfake.Fake) {
	t.Helper()
	env, _ := steeringEnvOf(t, withChat(oidcConfig(Rule{Roles: []string{"leads"}, Projects: []string{"team-a/*"}, Steer: true, Chat: true})))
	env.idp.user = map[string]any{"sub": "u1", "email": "ada@example.com"}
	env.idp.info = map[string]any{"urn:zitadel:iam:org:project:roles": map[string]any{"leads": map[string]any{}}}
	env.login(t, "/")
	env.connectGitLab(t, "good-code")
	fake := followUpGitLab(env)
	fake.AddIssue(50, "Flaky helm-lint", "ci::flaky")
	fake.AddIssue(51, "Runner timeout")
	fake.AddIssue(53, "<b>Docs</b>")
	fake.AddIssue(54, "In a milestone").Milestone = &gitlab.Milestone{Title: "Checkout"}
	var ap aiv1.AgentProject
	ctx := context.Background()
	if err := env.reader.Get(ctx, client.ObjectKey{Namespace: "team-a", Name: "shop"}, &ap); err != nil {
		t.Fatal(err)
	}
	ap.Spec.LooseIssues = aiv1.LooseIssuesSpec{Enabled: enabled, MaxParallel: 2}
	if err := env.reader.Update(ctx, &ap); err != nil {
		t.Fatal(err)
	}
	return env, fake
}

// withQueue adds the shop's Queue task owned by subjects, with #50 pending,
// #51 active and held, #49 merged and #48 left, and #51's implement task.
func withQueue(t *testing.T, env *testEnv, subjects ...string) {
	t.Helper()
	ctx := context.Background()
	merged := metav1.Now()
	q := &aiv1.AgentTask{
		Namespace: "team-a", Name: naming.QueueTask("shop"),
		Spec: aiv1.AgentTaskSpec{ProjectRef: "shop", Type: aiv1.TaskTypeQueue, OwnerSubjects: subjects},
		Status: aiv1.AgentTaskStatus{Autopilot: &aiv1.AutopilotStatus{Phase: aiv1.AutopilotRunning, FrozenAt: &merged, Items: []aiv1.AutopilotItem{
			{IID: 50, State: aiv1.AutopilotItemPending, Title: "Flaky helm-lint"},
			{IID: 51, State: aiv1.AutopilotItemActive, MergeRequestIID: 7, MergeRequestURL: "https://gitlab.example/mr/7",
				Hold: &aiv1.ItemHold{Kind: aiv1.PauseStuck, Reason: "CI stays red", Since: merged}},
			{IID: 49, State: aiv1.AutopilotItemMerged, MergedAt: &merged},
			{IID: 48, State: aiv1.AutopilotItemLeft, LeftReason: "dropped by @ada"},
		}}},
	}
	impl := &aiv1.AgentTask{
		Namespace: "team-a", Name: "shop-51-runner-timeout",
		Spec:   aiv1.AgentTaskSpec{ProjectRef: "shop", Type: aiv1.TaskTypeImplement, Issue: &aiv1.IssueRef{IID: 51, Title: "Runner timeout"}},
		Status: aiv1.AgentTaskStatus{Run: aiv1.RunStatus{PushedSHA: "abc123"}},
	}
	for _, o := range []*aiv1.AgentTask{q, impl} {
		if err := env.reader.Create(ctx, o); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLooseIssuesView(t *testing.T) {
	env, _ := looseEnv(t, true)
	withQueue(t, env, "ada@example.com")
	var v LooseIssues
	if code := env.get(t, shopLoose, &v); code != http.StatusOK {
		t.Fatalf("GET: %d", code)
	}
	if v.Queue == nil || v.Queue.Phase != aiv1.AutopilotRunning || v.Queue.MaxParallel != 2 || v.Queue.FrozenAt == nil || v.Queue.PausedAt != nil {
		t.Fatalf("queue %+v", v.Queue)
	}
	if !v.Take || v.QueueTask != naming.QueueTask("shop") || len(v.OwnerSubjects) != 1 {
		t.Errorf("take %v, task %q, owners %v", v.Take, v.QueueTask, v.OwnerSubjects)
	}
	if len(v.Items) != 4 {
		t.Fatalf("items %+v", v.Items)
	}
	held := v.Items[1]
	if held.Title != "Runner timeout" || held.HoldReason != "CI stays red" || held.Task != "shop-51-runner-timeout" ||
		held.HeadSHA != "abc123" || held.MergeRequestIID != 7 || held.WebURL != env.server.cfg.GitLab.URL+"/acme/shop/-/issues/51" {
		t.Errorf("held item %+v", held)
	}
	if v.Items[2].MergedAt == nil || v.Items[3].LeftReason != "dropped by @ada" || v.Items[0].Title != "Flaky helm-lint" {
		t.Errorf("items %+v", v.Items)
	}
}

// The queue shows its titles without GitLab: when it fails, and for a user who
// has not connected an account. Neither makes a call.
func TestLooseIssuesWithoutGitLab(t *testing.T) {
	for name, connected := range map[string]bool{"GitLab fails": true, "not connected": false} {
		t.Run(name, func(t *testing.T) {
			env, _ := looseEnv(t, true)
			withQueue(t, env, "ada@example.com", "bob@example.com")
			if !connected { // the browser's connection is ada's
				env.idp.user = map[string]any{"sub": "u2", "email": "bob@example.com"}
				env.login(t, "/")
			}
			calls := 0
			env.server.gitlab.newClient = func(string, string) gitlab.API {
				calls++
				return failingIssues{gitlabfake.New(), http.StatusBadGateway}
			}
			var v LooseIssues
			if code := env.get(t, shopLoose, &v); code != http.StatusOK || calls != 0 {
				t.Fatalf("GET: %d, %d GitLab clients", code, calls)
			}
			if len(v.Items) != 4 || v.Items[0].Title != "Flaky helm-lint" || v.Items[1].Title != "Runner timeout" || !v.Take {
				t.Errorf("take %v, items %+v", v.Take, v.Items)
			}
		})
	}
}

func TestLooseOpenIssues(t *testing.T) {
	env, _ := looseEnv(t, true)
	withQueue(t, env, "bob@example.com") // reading needs no owner
	var v LooseOpen
	if code := env.get(t, shopLooseOpen, &v); code != http.StatusOK {
		t.Fatalf("GET: %d", code)
	}
	// Newest first, no milestone issue.
	want := []struct {
		iid     int64
		inQueue bool
	}{{53, false}, {51, true}, {50, true}}
	if len(v.Issues) != len(want) {
		t.Fatalf("issues %+v", v.Issues)
	}
	for i, w := range want {
		if is := v.Issues[i]; is.IID != w.iid || is.InQueue != w.inQueue {
			t.Errorf("issue %d = #%d inQueue %v; want #%d %v", i, is.IID, is.InQueue, w.iid, w.inQueue)
		}
	}
	if is := v.Issues[0]; is.Title != "<b>Docs</b>" || is.Labels == nil || is.UpdatedAt == nil || is.WebURL == "" {
		t.Errorf("issue %+v", is)
	}
	if v.Issues[2].Labels[0] != "ci::flaky" {
		t.Errorf("labels %v", v.Issues[2].Labels)
	}
}

// The open list leaves out what the queue never takes: its tracking issue,
// a milestone's tracking issue, and the main-red issue and its fix. A
// normal issue and one with only the marker stay.
func TestLooseOpenIssuesNeverTaken(t *testing.T) {
	env, fake := looseEnv(t, true)
	withQueue(t, env, "bob@example.com")
	fake.AddIssue(60, "Normal")
	tr := fake.AddIssue(61, "🤖 Checkout", "ai-generated")
	tr.Description = marker.TrackingIssue
	mk := fake.AddIssue(62, "Pasted marker")
	mk.Description = marker.TrackingIssue
	fake.AddIssue(63, "Main red")
	fake.AddIssue(64, "Fix main")
	own := fake.AddIssue(65, "🤖 Loose issues", "ai-generated")
	own.Description = marker.TrackingIssue
	var ap aiv1.AgentProject
	if err := env.reader.Get(context.Background(), client.ObjectKey{Namespace: "team-a", Name: "shop"}, &ap); err != nil {
		t.Fatal(err)
	}
	ap.Status.MainHealth = &aiv1.MainHealthStatus{IssueIID: 63, AutoFixIssueIID: 64}
	if err := env.reader.Update(context.Background(), &ap); err != nil {
		t.Fatal(err)
	}
	var v LooseOpen
	if code := env.get(t, shopLooseOpen, &v); code != http.StatusOK {
		t.Fatalf("GET: %d", code)
	}
	got := make([]int64, len(v.Issues))
	for i, is := range v.Issues {
		got[i] = is.IID
	}
	want := []int64{62, 60, 53, 51, 50}
	if !slices.Equal(got, want) {
		t.Errorf("open issues %v, want %v", got, want)
	}
}

func TestLooseQueuePausedAt(t *testing.T) {
	env, _ := looseEnv(t, true)
	withQueue(t, env, "ada@example.com")
	pausedAt := metav1.NewTime(time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC))
	var q aiv1.AgentTask
	if err := env.reader.Get(context.Background(), client.ObjectKey{Namespace: "team-a", Name: naming.QueueTask("shop")}, &q); err != nil {
		t.Fatal(err)
	}
	q.Status.Autopilot.Phase, q.Status.Autopilot.PausedAt = aiv1.AutopilotPaused, &pausedAt
	q.Status.Autopilot.PausedReason = "paused by ada via the Desk"
	if err := env.reader.Update(context.Background(), &q); err != nil {
		t.Fatal(err)
	}
	var v LooseIssues
	if code := env.get(t, shopLoose, &v); code != http.StatusOK {
		t.Fatalf("GET: %d", code)
	}
	if v.Queue == nil || v.Queue.Phase != aiv1.AutopilotPaused || v.Queue.PausedAt == nil || !v.Queue.PausedAt.Equal(&pausedAt) {
		t.Fatalf("paused queue %+v", v.Queue)
	}
	code, out := env.getJSON(t, shopLoose)
	queue, _ := out["queue"].(map[string]any)
	if code != http.StatusOK || queue["pausedAt"] == nil {
		t.Errorf("paused JSON %v", out["queue"])
	}

	if err := env.reader.Get(context.Background(), client.ObjectKey{Namespace: "team-a", Name: naming.QueueTask("shop")}, &q); err != nil {
		t.Fatal(err)
	}
	q.Status.Autopilot.Phase = aiv1.AutopilotRunning
	if err := env.reader.Update(context.Background(), &q); err != nil {
		t.Fatal(err)
	}
	v = LooseIssues{}
	if code := env.get(t, shopLoose, &v); code != http.StatusOK {
		t.Fatalf("GET running: %d", code)
	}
	if v.Queue == nil || v.Queue.PausedAt != nil {
		t.Errorf("running queue still has pausedAt: %+v", v.Queue)
	}
	_, out = env.getJSON(t, shopLoose)
	queue, _ = out["queue"].(map[string]any)
	if _, ok := queue["pausedAt"]; ok {
		t.Errorf("running JSON has pausedAt: %v", queue)
	}
}

// failingIssues is a GitLab that does not list issues, nor name its user.
type failingIssues struct {
	*gitlabfake.Fake
	status int
}

func (f failingIssues) ListIssues(context.Context, string, gitlab.ListIssuesOptions) ([]gitlab.Issue, error) {
	return nil, &gitlab.Error{StatusCode: f.status, Method: "GET", Path: "issues"}
}

func (f failingIssues) CurrentUser(context.Context) (*gitlab.User, error) {
	return nil, &gitlab.Error{StatusCode: f.status, Method: "GET", Path: "user"}
}

func TestLooseOpenIssuesErrors(t *testing.T) {
	failing := func(status int) func(*testEnv) {
		return func(env *testEnv) {
			env.server.gitlab.newClient = func(string, string) gitlab.API { return failingIssues{gitlabfake.New(), status} }
			env.server.gitlab.newFixed = env.server.gitlab.newClient
		}
	}
	fixed := func(status int, user string) func(*testEnv) {
		return func(env *testEnv) {
			failing(status)(env)
			env.server.gitlab.cfg.GitLab.TokenUser, env.server.gitlab.cfg.GitLabToken = "ada@example.com", "pat"
			env.server.gitlab.fixedUser = user
		}
	}
	// The browser's connection is ada's: it does not count for bob.
	connectedByAnother := func(env *testEnv) {
		env.idp.user = map[string]any{"sub": "u2", "email": "bob@example.com"}
		env.login(t, "/")
	}
	for name, tc := range map[string]struct {
		setup func(*testEnv)
		want  int
		err   string
		login bool
	}{
		"another GitLab": {func(env *testEnv) { env.server.gitlab.cfg.GitLab.URL = "https://other.example" }, http.StatusNotImplemented, "this project's GitLab is not connected to the UI", false},
		"not reachable":  {fixed(http.StatusBadGateway, ""), http.StatusServiceUnavailable, "GitLab is not reachable right now", false},
		"not connected":  {connectedByAnother, http.StatusConflict, "connect your GitLab account first", true},
		"token rejected": {failing(http.StatusUnauthorized), http.StatusConflict, "connect your GitLab account again", true},
		"fixed rejected": {fixed(http.StatusUnauthorized, "ada"), http.StatusBadGateway, "GitLab rejected the configured token; it must be renewed", false},
		"GitLab fails":   {failing(http.StatusInternalServerError), http.StatusBadGateway, "GitLab did not return the issues", false},
	} {
		t.Run(name, func(t *testing.T) {
			env, _ := looseEnv(t, true)
			withQueue(t, env, "ada@example.com")
			tc.setup(env)
			code, out := env.getJSON(t, shopLooseOpen)
			if code != tc.want || out["error"] != tc.err || (out["login"] == pathGitLabLogin) != tc.login {
				t.Errorf("%d %v, want %d %q", code, out, tc.want, tc.err)
			}
		})
	}
}

func TestLooseIssuesTakeNeedsOwnerSubject(t *testing.T) {
	env, _ := looseEnv(t, true)
	withQueue(t, env, "bob@example.com")
	var v LooseIssues
	if code := env.get(t, shopLoose, &v); code != http.StatusOK || v.Take || v.OwnerSubjects[0] != "bob@example.com" {
		t.Fatalf("another login: %d take %v owners %v", code, v.Take, v.OwnerSubjects)
	}
}

func TestLooseIssuesWithoutQueueTask(t *testing.T) {
	env, _ := looseEnv(t, true)
	code, out := env.getJSON(t, shopLoose)
	if code != http.StatusOK || out["queue"] != nil || out["take"] != false {
		t.Fatalf("no Queue task: %d %v", code, out)
	}
	_, out = env.getJSON(t, shopLooseOpen)
	if issues, _ := out["issues"].([]any); len(issues) != 3 {
		t.Errorf("issues %v", out["issues"])
	}
}

func TestLooseIssuesOff(t *testing.T) {
	env, _ := looseEnv(t, false)
	withQueue(t, env, "ada@example.com")
	env.server.gitlab.newClient = func(string, string) gitlab.API {
		t.Error("GitLab is read with the queue off")
		return gitlabfake.New()
	}
	code, out := env.getJSON(t, shopLoose)
	if code != http.StatusOK || out["queue"] != nil {
		t.Fatalf("off: %d %v", code, out)
	}
	if items, _ := out["items"].([]any); items == nil || len(items) != 0 {
		t.Errorf("items %v", out["items"])
	}
	code, out = env.getJSON(t, shopLooseOpen)
	if issues, _ := out["issues"].([]any); code != http.StatusOK || issues == nil || len(issues) != 0 {
		t.Errorf("open issues: %d %v", code, out)
	}
	var d ProjectDetail
	if env.get(t, "/api/v1/projects/team-a/shop", &d); d.LooseIssues {
		t.Error("ProjectDetail.looseIssues with the queue off")
	}
	for _, path := range []string{"", "/open"} {
		if code, _ := env.getJSON(t, "/api/v1/projects/team-a/nope/loose-issues"+path); code != http.StatusNotFound {
			t.Errorf("unknown project%s: %d", path, code)
		}
	}
}

func TestProjectDetailLooseIssues(t *testing.T) {
	env, _ := looseEnv(t, true)
	var d ProjectDetail
	if env.get(t, "/api/v1/projects/team-a/shop", &d); !d.LooseIssues {
		t.Error("ProjectDetail.looseIssues with the queue on")
	}
	for _, task := range d.Unplanned {
		if task.Name == naming.QueueTask("shop") {
			t.Error("the Queue task is on the Unplanned board")
		}
	}
}

// The badge of the tab counts what waits for an owner, not what the operator
// works on or an owner left.
func TestProjectDetailLooseNeedsYou(t *testing.T) {
	left := func(e *aiv1.ProblemStatus) { handedOver(time.Minute)(e); e.LeftByOwner = true }
	for name, tc := range map[string]struct {
		tasks []aiv1.AgentTask
		off   bool
		want  int
	}{
		"no queue":    {},
		"in work":     {tasks: heldQueue(nil)},
		"handed over": {tasks: heldQueue(handedOver(time.Minute)), want: 1},
		"left":        {tasks: heldQueue(left)},
		"queue off":   {tasks: heldQueue(handedOver(time.Minute)), off: true},
	} {
		t.Run(name, func(t *testing.T) {
			ap := &aiv1.AgentProject{Spec: aiv1.AgentProjectSpec{LooseIssues: aiv1.LooseIssuesSpec{Enabled: !tc.off}}}
			if d := detail(ap, tc.tasks, time.Now()); d.LooseNeedsYou != tc.want {
				t.Errorf("looseNeedsYou %d, want %d", d.LooseNeedsYou, tc.want)
			}
		})
	}
}

// One running, one held and one pending issue: each is in one section, and the
// running one has its step.
func TestLooseIssuesSections(t *testing.T) {
	tasks := heldQueue(nil)
	taken := ago(3 * time.Hour)
	tasks[0].Status.Autopilot.Items = append(tasks[0].Status.Autopilot.Items,
		aiv1.AutopilotItem{IID: 13, State: aiv1.AutopilotItemActive},
		aiv1.AutopilotItem{IID: 14, State: aiv1.AutopilotItemPending, TakenBy: "@ada", TakenAt: &taken},
		aiv1.AutopilotItem{IID: 15, State: aiv1.AutopilotItemLeft, LeftAt: &taken})
	tasks = append(tasks, aiv1.AgentTask{Name: "orbit-13",
		Spec: aiv1.AgentTaskSpec{Type: aiv1.TaskTypeImplement, RunRequest: 1, Issue: &aiv1.IssueRef{IID: 13, Title: "Search"}},
		Status: aiv1.AgentTaskStatus{Phase: aiv1.TaskPhaseRunning,
			Run: aiv1.RunStatus{ActiveRunRequest: 1, CurrentStep: "9 run implementer", CurrentStepSince: ptrAgo(time.Minute)}}})
	v, _ := queueView(t, tasks)
	want := []LooseSection{LooseSectionOnIt, LooseSectionWorking, LooseSectionNext, LooseSectionFinished}
	if len(v.Items) != len(want) {
		t.Fatalf("items %+v", v.Items)
	}
	for i, it := range v.Items {
		if it.Section != want[i] || (it.Doing != nil) != (it.State == aiv1.AutopilotItemActive) {
			t.Errorf("#%d: section %q, doing %+v; want %q", it.IID, it.Section, it.Doing, want[i])
		}
	}
	if d := v.Items[1].Doing; d == nil || d.Step != "9 run implementer" || d.Since == nil || d.LiveTask != "orbit-13" || d.Wait != "" {
		t.Errorf("running %+v", d)
	}
	if it := v.Items[2]; it.TakenBy != "@ada" || !it.TakenAt.Equal(&taken) || !v.Items[3].LeftAt.Equal(&taken) {
		t.Errorf("taken %+v, left %+v", it, v.Items[3])
	}
	if len(v.Reports) != 1 || v.Reports[0].Section != LooseSectionOnIt {
		t.Errorf("reports %+v", v.Reports)
	}
	if q := v.Queue; q.SlotsUsed != 2 || q.SlotsHeld != 1 || q.BlockedBy != LooseBlockedSlots {
		t.Errorf("queue %+v", q)
	}
}

func TestLooseOpenIssuesCap(t *testing.T) {
	env, fake := looseEnv(t, true)
	for i := int64(100); i < 700; i++ {
		fake.AddIssue(i, "issue")
	}
	var v LooseOpen
	if env.get(t, shopLooseOpen, &v); len(v.Issues) != 500 || v.Issues[0].IID != 699 {
		t.Fatalf("%d issues, first #%d", len(v.Issues), v.Issues[0].IID)
	}
}

// TestLooseIssuesPilot checks the queue's problems, its open prompts, its
// pilot's proposals and the round in the view: #51 is held for red CI.
func TestLooseIssuesPilot(t *testing.T) {
	env, _ := looseEnv(t, true)
	withQueue(t, env, "ada@example.com")
	ctx := context.Background()
	var ap aiv1.AgentProject
	if err := env.reader.Get(ctx, client.ObjectKey{Namespace: "team-a", Name: "shop"}, &ap); err != nil {
		t.Fatal(err)
	}
	five := int32(5)
	ap.Spec.LooseIssues.Pilot.RoundIssues = &five
	if err := env.reader.Update(ctx, &ap); err != nil {
		t.Fatal(err)
	}
	var q aiv1.AgentTask
	if err := env.reader.Get(ctx, client.ObjectKey{Namespace: "team-a", Name: naming.QueueTask("shop")}, &q); err != nil {
		t.Fatal(err)
	}
	started := metav1.NewTime(time.Date(2026, 11, 26, 9, 12, 0, 0, time.UTC))
	q.Status.Autopilot.Round = &aiv1.LooseRound{Number: 3, StartedAt: started, Finished: 2, CostUSD: "1.2000", StartCostUSD: "4.0000"}
	q.Status.Prompts = []aiv1.Prompt{
		{ID: "Q1", State: aiv1.PromptAnswered, Question: "Old?", Source: aiv1.PromptSource{Kind: aiv1.PromptAssessment, IssueIID: 49}},
		{ID: "Q2", State: aiv1.PromptOpen, Question: "Retry #51?", Source: aiv1.PromptSource{Kind: aiv1.PromptAssessment, IssueIID: 51}},
	}
	if err := env.reader.Update(ctx, &q); err != nil {
		t.Fatal(err)
	}
	if err := env.reader.Create(ctx, &aiv1.AgentTask{
		Namespace: "team-a", Name: "shop-pilot-queue",
		Spec: aiv1.AgentTaskSpec{ProjectRef: "shop", Type: aiv1.TaskTypeCoordinate, QueueTask: q.Name},
		Status: aiv1.AgentTaskStatus{Run: aiv1.RunStatus{CostUSD: "5.4000"},
			Pilot: &aiv1.PilotStatus{Proposals: []aiv1.PilotProposal{{ID: 7, Summary: "retry the failed job of #51"}}}},
	}); err != nil {
		t.Fatal(err)
	}
	var v LooseIssues
	if code := env.get(t, shopLoose, &v); code != http.StatusOK {
		t.Fatalf("GET: %d", code)
	}
	if len(v.Problems) != 1 {
		t.Fatalf("problems %+v", v.Problems)
	}
	if f := v.Problems[0]; f.IID != 51 || f.Issue.Title != "Runner timeout" || f.Issue.URL != env.server.cfg.GitLab.URL+"/acme/shop/-/issues/51" ||
		f.MergeRequest != nil || len(f.Blocked) != 0 {
		t.Errorf("problem %+v", f)
	}
	if v.PilotTask != "shop-pilot-queue" || len(v.Proposals) != 1 || v.Proposals[0].ID != 7 {
		t.Errorf("pilot %q proposals %+v", v.PilotTask, v.Proposals)
	}
	if len(v.Prompts) != 1 || v.Prompts[0].ID != "Q2" || !v.Prompts[0].CanAnswer || v.Prompts[0].Target.Task != "shop-pilot-queue" {
		t.Errorf("prompts %+v", v.Prompts)
	}
	// The pilot spent 1.40 since the round started, more than recorded.
	want := LooseRoundView{Number: 3, Finished: 2, RoundIssues: 5, RoundHours: 24, CostUSD: "1.40"}
	if r := v.Round; r == nil || !r.StartedAt.Equal(&started) || (LooseRoundView{Number: r.Number, Finished: r.Finished,
		RoundIssues: r.RoundIssues, RoundHours: r.RoundHours, CostUSD: r.CostUSD}) != want {
		t.Errorf("round %+v, want %+v", v.Round, want)
	}
}

func TestLooseRound(t *testing.T) {
	zero := int32(0)
	ap := &aiv1.AgentProject{Spec: aiv1.AgentProjectSpec{LooseIssues: aiv1.LooseIssuesSpec{
		Pilot: aiv1.LooseIssuesPilotSpec{RoundIssues: &zero, RoundHours: &zero}}}}
	q := &aiv1.AgentTask{Status: aiv1.AgentTaskStatus{Autopilot: &aiv1.AutopilotStatus{}}}
	if r := looseRound(ap, q, nil); r != nil {
		t.Errorf("before the first round: %+v", r)
	}
	q.Status.Autopilot.Round = &aiv1.LooseRound{Number: 1, CostUSD: "0.5"}
	if r := looseRound(ap, q, nil); r == nil || r.RoundIssues != 0 || r.RoundHours != 0 || r.CostUSD != "0.50" {
		t.Errorf("limits off, no pilot: %+v", r)
	}
}

// queueView reads the loose issues view of the shop with tasks as its queue.
func queueView(t *testing.T, tasks []aiv1.AgentTask) (LooseIssues, *testEnv) {
	t.Helper()
	env, _ := looseEnv(t, true)
	for i := range tasks {
		tasks[i].Namespace, tasks[i].Spec.ProjectRef = "team-a", "shop"
		if err := env.reader.Create(context.Background(), &tasks[i]); err != nil {
			t.Fatal(err)
		}
	}
	var v LooseIssues
	if code := env.get(t, shopLoose, &v); code != http.StatusOK {
		t.Fatalf("GET: %d", code)
	}
	return v, env
}

// TestLooseIssuesReports checks what the view says of a queue problem: in
// work, handed over, left by an owner, and not recorded yet.
func TestLooseIssuesReports(t *testing.T) {
	left := func(e *aiv1.ProblemStatus) { handedOver(time.Minute)(e); e.LeftByOwner = true }
	for name, tc := range map[string]struct {
		change     func(*aiv1.ProblemStatus)
		unrecorded bool
		what       string
		over, left bool
		prompts    []string
	}{
		"in work":      {what: "The job lint of #12 fails.", prompts: []string{"Q1", "Q2"}},
		"handed over":  {change: handedOver(time.Minute), what: "The clock of #12 is not pinned.", over: true, prompts: []string{"Q1", "Q2"}},
		"left":         {change: left, what: "The clock of #12 is not pinned.", over: true, left: true, prompts: []string{"Q1", "Q2"}},
		"not recorded": {unrecorded: true, what: "held (ciRed): CI is red", prompts: []string{"Q1", "Q2"}},
	} {
		t.Run(name, func(t *testing.T) {
			tasks := heldQueue(tc.change)
			if tc.unrecorded {
				tasks[0].Status.Problems = nil
			}
			tasks[0].Status.Prompts = []aiv1.Prompt{
				{ID: "Q1", State: aiv1.PromptOpen, Source: aiv1.PromptSource{Kind: aiv1.PromptAssessment, IssueIID: 12}},
				{ID: "Q2", State: aiv1.PromptOpen, Source: aiv1.PromptSource{Kind: aiv1.PromptRevisit, IssueIID: 12}},
				{ID: "Q3", State: aiv1.PromptAnswered, Source: aiv1.PromptSource{Kind: aiv1.PromptAssessment, IssueIID: 12}},
				{ID: "Q4", State: aiv1.PromptOpen, Source: aiv1.PromptSource{Kind: aiv1.PromptRevisit, IssueIID: 13}},
			}
			v, _ := queueView(t, tasks)
			if len(v.Reports) != 1 || len(v.Problems) != 1 {
				t.Fatalf("reports %+v, problems %+v", v.Reports, v.Problems)
			}
			r := v.Reports[0]
			if r.IssueIID != 12 || r.What != tc.what || r.Trying != "Retry the lint job of #12" || r.OpenedAt.IsZero() || !slices.Equal(r.Prompts, tc.prompts) {
				t.Errorf("report %+v", r)
			}
			if tc.unrecorded {
				if r.Report != nil {
					t.Errorf("a record: %+v", r.Report)
				}
				return
			}
			if p := r.Report; p == nil || p.Summary == nil || (p.HandedOverAt != nil) != tc.over || p.LeftByOwner != tc.left || len(p.Tried) != 1 {
				t.Errorf("record %+v", p)
			}
		})
	}
}

// A blocked issue is no hold: its record alone gives it facts, a report and a
// thread.
func TestLooseIssuesBlockedReport(t *testing.T) {
	tasks := heldQueue(func(e *aiv1.ProblemStatus) { handedOver(time.Minute)(e); e.Kind = "blocked" })
	tasks[0].Status.Autopilot.Items[0].Hold = nil
	v, env := queueView(t, tasks)
	if len(v.Problems) != 1 || v.Problems[0].IID != 12 || v.Problems[0].Issue.Title != "Refunds" || len(v.Reports) != 1 || v.Reports[0].Report == nil {
		t.Fatalf("problems %+v, reports %+v", v.Problems, v.Reports)
	}
	var th ProblemThread
	if code := env.get(t, shopLooseProblem+"12", &th); code != http.StatusOK {
		t.Fatalf("thread: %d", code)
	}
	if p := th.Problem; p.Title != "Refunds" || p.Cause != "The clock of #12 is not pinned." || p.Report == nil || p.Report.HandedOverAt == nil ||
		time.Since(p.OpenedAt) < 30*time.Minute || th.Facts == nil {
		t.Errorf("thread %+v", th)
	}
}
