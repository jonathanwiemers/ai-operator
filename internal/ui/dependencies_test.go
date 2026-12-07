package ui

import (
	"context"
	"net/http"
	"slices"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/naming"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

const shopCheck = "/api/v1/projects/team-a/shop/dependencies/check"

// depsEnv logs in ada@example.com with chat on team-a and team-b. The shop
// (owned by owners) and billing have dependencyUpdates on, each with its
// Dependencies task; team-a/legacy has a task but is off, and team-z/hidden
// is on but invisible. reader and chat are the chat stores, nil for none.
func depsEnv(t *testing.T, reader, chat *store.Store, owners ...string) *testEnv {
	t.Helper()
	env := newTestEnv(t, withChat(oidcConfig(Rule{Roles: []string{"leads"}, Projects: []string{"team-a/*", "team-b/*"}, Chat: true})))
	if reader != nil {
		env.server.SetResearchStore(reader)
		env.server.SetChatStore(chat)
	}
	ctx := context.Background()
	for _, key := range []client.ObjectKey{{Namespace: "team-a", Name: "shop"}, {Namespace: "team-b", Name: "billing"}} {
		var ap aiv1.AgentProject
		if err := env.reader.Get(ctx, key, &ap); err != nil {
			t.Fatal(err)
		}
		ap.Spec.DependencyUpdates.Enabled = true
		if key.Name == "shop" {
			ap.Spec.LooseIssues.OwnerSubjects = owners
		}
		if err := env.reader.Update(ctx, &ap); err != nil {
			t.Fatal(err)
		}
	}
	seen := metav1.Now()
	objs := []client.Object{
		&aiv1.AgentProject{ObjectMeta: metav1.ObjectMeta{Namespace: "team-a", Name: "legacy"},
			Spec: aiv1.AgentProjectSpec{GitLab: aiv1.GitLabSpec{Project: "acme/legacy"}}},
		&aiv1.AgentProject{ObjectMeta: metav1.ObjectMeta{Namespace: "team-z", Name: "hidden"},
			Spec: aiv1.AgentProjectSpec{GitLab: aiv1.GitLabSpec{Project: "acme/hidden"},
				DependencyUpdates: aiv1.DependencyUpdatesSpec{Enabled: true}}},
		depsTask("team-a", "shop", &seen,
			aiv1.DependencyEntry{MR: 45, Title: "Update zod to v4", State: aiv1.DependencyAssessed, Verdict: aiv1.VerdictRisky},
			aiv1.DependencyEntry{MR: 40, Title: "Update vite", State: aiv1.DependencyLeft},
			aiv1.DependencyEntry{MR: 41, Title: "Update react", State: aiv1.DependencyLeft, Handover: aiv1.HandoverMerged, LandedMR: 50},
			aiv1.DependencyEntry{MR: 42, Title: "Update eslint", State: aiv1.DependencyLeft, Handover: aiv1.HandoverSuperseded}),
		depsTask("team-b", "billing", nil, aiv1.DependencyEntry{MR: 9, Title: "Update pgx", State: aiv1.DependencyPending}),
		depsTask("team-a", "legacy", nil, aiv1.DependencyEntry{MR: 1, Title: "Update legacy", State: aiv1.DependencyPending}),
		depsTask("team-z", "hidden", nil, aiv1.DependencyEntry{MR: 2, Title: "Update hidden", State: aiv1.DependencyPending}),
	}
	for _, o := range objs {
		if err := env.reader.Create(ctx, o); err != nil {
			t.Fatal(err)
		}
	}
	env.idp.user = map[string]any{"sub": "u1", "email": "ada@example.com"}
	env.idp.info = map[string]any{"urn:zitadel:iam:org:project:roles": map[string]any{"leads": map[string]any{}}}
	env.login(t, "/")
	return env
}

func depsTask(ns, project string, lastCheck *metav1.Time, entries ...aiv1.DependencyEntry) *aiv1.AgentTask {
	return &aiv1.AgentTask{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: naming.DependenciesTask(project)},
		Spec:       aiv1.AgentTaskSpec{ProjectRef: project, Type: aiv1.TaskTypeDependencies},
		Status:     aiv1.AgentTaskStatus{Dependencies: &aiv1.DependenciesStatus{Entries: entries, LastCheck: lastCheck}},
	}
}

func rowMRs(v DependenciesView) []string {
	var out []string
	for _, r := range v.Rows {
		out = append(out, r.Namespace+"/"+r.Project+"!"+r.Title)
	}
	slices.Sort(out)
	return out
}

func TestDependenciesList(t *testing.T) {
	env := depsEnv(t, nil, nil, "ada@example.com")
	var v DependenciesView
	if code := env.get(t, "/api/v1/dependencies", &v); code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	// Open entries of both enabled projects and the left ones that ended
	// merged or superseded; not the plain left one, not legacy (off), not hidden
	// (invisible).
	if got, want := rowMRs(v), []string{"team-a/shop!Update eslint", "team-a/shop!Update react", "team-a/shop!Update zod to v4", "team-b/billing!Update pgx"}; !slices.Equal(got, want) {
		t.Fatalf("rows %q, want %q", got, want)
	}
	for _, r := range v.Rows {
		if r.Project == "shop" && r.Title == "Update zod to v4" && (r.ProjectPath != "acme/shop" || r.MR != 45 || r.Verdict != aiv1.VerdictRisky) {
			t.Errorf("shop row %+v", r)
		}
	}
	if len(v.Projects) != 2 || v.Projects[0].Name != "shop" || v.Projects[1].Name != "billing" {
		t.Fatalf("projects %+v", v.Projects)
	}
	shop, billing := v.Projects[0], v.Projects[1]
	if shop.LastCheck == nil || !shop.CheckNow || !shop.CanAct || !shop.NeedsQueue || !slices.Equal(shop.OwnerSubjects, []string{"ada@example.com"}) {
		t.Errorf("shop %+v", shop)
	}
	if billing.LastCheck != nil || billing.CheckNow || billing.CanAct || billing.OwnerSubjects == nil {
		t.Errorf("billing %+v", billing)
	}
}

func TestDependenciesProjectFilter(t *testing.T) {
	env := depsEnv(t, nil, nil)
	var v DependenciesView
	if code := env.get(t, "/api/v1/dependencies?project=team-b/billing", &v); code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	if got := rowMRs(v); !slices.Equal(got, []string{"team-b/billing!Update pgx"}) || len(v.Projects) != 1 {
		t.Fatalf("rows %q projects %+v", got, v.Projects)
	}
	for _, p := range []string{"team-a/legacy", "team-z/hidden", "team-a/nope", "shop"} {
		if code := env.get(t, "/api/v1/dependencies?project="+p, nil); code != http.StatusNotFound {
			t.Errorf("?project=%s: %d, want 404", p, code)
		}
	}
}

func TestDependenciesCheckRefused(t *testing.T) {
	env := depsEnv(t, nil, nil, "bob@example.com")
	code, msg := env.postChatErr(t, shopCheck, map[string]string{})
	if code != http.StatusForbidden || msg != "only the project's owners may check now: bob@example.com" {
		t.Errorf("non-owner: %d %q", code, msg)
	}
	if got := ownersOnly(nil, ""); got != "only owners may check now, and the project has none: set spec.looseIssues.ownerSubjects" {
		t.Errorf("no owners: %q", got)
	}
	for _, path := range []string{
		"/api/v1/projects/team-a/legacy/dependencies/check", // off
		"/api/v1/projects/team-z/hidden/dependencies/check", // invisible
		"/api/v1/projects/team-a/nope/dependencies/check",
	} {
		if code, _ := env.postChatErr(t, path, map[string]string{}); code != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", path, code)
		}
	}
	// Enabled, but without its Dependencies task yet.
	var task aiv1.AgentTask
	_ = env.reader.Get(context.Background(), client.ObjectKey{Namespace: "team-b", Name: naming.DependenciesTask("billing")}, &task)
	if err := env.reader.Delete(context.Background(), &task); err != nil {
		t.Fatal(err)
	}
	if code, _ := env.postChatErr(t, "/api/v1/projects/team-b/billing/dependencies/check", map[string]string{}); code != http.StatusNotFound {
		t.Errorf("without a task: %d, want 404", code)
	}
}

func TestDependenciesCheckOwnerWithoutChatGrant(t *testing.T) {
	env := depsEnv(t, nil, nil, "ada@example.com")
	// The same user, whose rule now lacks the chat grant.
	env.server.authz = NewAuthorizer(oidcConfig(Rule{Roles: []string{"leads"}, Projects: []string{"team-a/*", "team-b/*"}}))
	code, msg := env.postChatErr(t, shopCheck, map[string]string{})
	if code != http.StatusForbidden || msg != "no access to chat: Check now is a Desk command and needs the chat grant" {
		t.Errorf("owner without chat: %d %q", code, msg)
	}
}

func TestDependenciesCheckWithoutChat(t *testing.T) {
	// An owner past every check, without a chat database: 503.
	env := depsEnv(t, nil, nil, "ada@example.com")
	if code, _ := env.postChatErr(t, shopCheck, map[string]string{}); code != http.StatusServiceUnavailable {
		t.Errorf("without the chat database: %d, want 503", code)
	}
	// Chat off: 404, as the other chat routes.
	off := newTestEnv(t, &Config{Auth: AuthConfig{Mode: AuthNone}})
	if code, _ := off.postChatErr(t, shopCheck, map[string]string{}); code != http.StatusNotFound {
		t.Errorf("chat off: %d, want 404", code)
	}
}

func TestDependenciesCheckInsertsCommand(t *testing.T) {
	owner, reader, chat := chatStores(t)
	env := depsEnv(t, reader, chat, "ada@example.com")
	if code, out := env.postChat(t, shopCheck, map[string]string{}); code != http.StatusCreated || out["id"] == nil {
		t.Fatalf("owner: %d %+v", code, out)
	}
	msgs, err := owner.ChatMessages(t.Context(), "team-a", "shop", naming.DependenciesTask("shop"), 0, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 || msgs[0].Kind != "command" || msgs[0].Body != `{"cmd":"renovate"}` || msgs[0].Author != "ada@example.com" {
		t.Fatalf("messages %+v", msgs)
	}
}

func TestDependenciesFeature(t *testing.T) {
	has := func(env *testEnv) bool {
		var got featuresResponse
		if code := env.get(t, "/api/v1/features", &got); code != http.StatusOK {
			t.Fatalf("status %d", code)
		}
		return slices.ContainsFunc(got.Features, func(f Feature) bool { return f.Name == FeatureNameDependencies })
	}
	if !has(depsEnv(t, nil, nil)) {
		t.Error("no dependencies feature with enabled projects")
	}
	if has(newTestEnv(t, &Config{Auth: AuthConfig{Mode: AuthNone}})) {
		t.Error("dependencies feature without an enabled project")
	}
}

func TestProjectDetailDependencies(t *testing.T) {
	env := depsEnv(t, nil, nil)
	var d ProjectDetail
	if env.get(t, "/api/v1/projects/team-a/shop", &d); !d.Dependencies {
		t.Error("ProjectDetail.dependencies with dependencyUpdates on")
	}
	for _, task := range d.Unplanned {
		if task.Name == naming.DependenciesTask("shop") {
			t.Error("the Dependencies task is on the Unplanned board")
		}
	}
	if env.get(t, "/api/v1/projects/team-a/legacy", &d); d.Dependencies {
		t.Error("ProjectDetail.dependencies with dependencyUpdates off")
	}
}

func TestCostKindsAssess(t *testing.T) {
	if !slices.Contains(callKinds, aiv1.CallKindAssess) {
		t.Error("the assess call kind is not a cost kind")
	}
}

// TestDependenciesCanPlan: canPlan follows the New plan picker's rule (the
// steer grant, among the Spec owners, chat and a writer), and the planned
// fields reach the row.
func TestDependenciesCanPlan(t *testing.T) {
	canPlan := func(env *testEnv) (bool, DependencyRow) {
		t.Helper()
		var v DependenciesView
		if code := env.get(t, "/api/v1/dependencies?project=team-a/shop", &v); code != http.StatusOK || len(v.Projects) != 1 {
			t.Fatalf("status %d %+v", code, v.Projects)
		}
		var planned DependencyRow
		for _, r := range v.Rows {
			if r.MR == 745 {
				planned = r
			}
		}
		return v.Projects[0].CanPlan, planned
	}
	env := planWriterEnv(t, "leads")
	enableDependencies(t, env, true)
	ok, row := canPlan(env)
	if !ok {
		t.Error("plan owner: canPlan false")
	}
	if row.Handover != aiv1.HandoverPlanned {
		t.Errorf("planned row %+v", row)
	}
	setOwners(t, env, "bea")
	if ok, _ := canPlan(env); ok {
		t.Error("not among the Spec owners: canPlan true")
	}

	// Chat grant but no steer grant (depsEnv), and no writer.
	if ok, _ := canPlan(depsEnv(t, nil, nil, "ada@example.com")); ok {
		t.Error("without the steer grant: canPlan true")
	}
	viewer := planEnv(t, true, "devs")
	viewer.server.SetResearchWriter(viewer.reader)
	enableDependencies(t, viewer, true)
	if ok, _ := canPlan(viewer); ok {
		t.Error("viewer: canPlan true")
	}
}

func TestDependencyDetail(t *testing.T) {
	env := depsEnv(t, nil, nil, "ada@example.com")
	const base = "/api/v1/projects/team-a/shop/dependencies/"
	var open, left DependencyDetail
	if code := env.get(t, base+"45", &open); code != http.StatusOK {
		t.Fatalf("open: %d", code)
	}
	if open.Row.MR != 45 || open.Row.Namespace != "team-a" || open.Row.Project != "shop" || open.Row.ProjectPath != "acme/shop" ||
		open.Row.Verdict != aiv1.VerdictRisky || open.Project.Name != "shop" {
		t.Errorf("open %+v", open)
	}
	// MR 40 left without a handover: the list hides it, the detail returns it.
	if code := env.get(t, base+"40", &left); code != http.StatusOK || left.Row.State != aiv1.DependencyLeft {
		t.Fatalf("left: %d %+v", code, left.Row)
	}
	var list DependenciesView
	env.get(t, "/api/v1/dependencies?project=team-a/shop", &list)
	if len(list.Projects) != 1 || list.Projects[0].CheckNow != open.Project.CheckNow || list.Projects[0].CanAct != open.Project.CanAct ||
		list.Projects[0].CanPlan != open.Project.CanPlan || list.Projects[0].NeedsQueue != open.Project.NeedsQueue ||
		!open.Project.CheckNow || !open.Project.CanAct {
		t.Errorf("list %+v, detail %+v", list.Projects, open.Project)
	}

	ctx := context.Background()
	var task aiv1.AgentTask
	if err := env.reader.Get(ctx, client.ObjectKey{Namespace: "team-b", Name: naming.DependenciesTask("billing")}, &task); err != nil {
		t.Fatal(err)
	}
	if err := env.reader.Delete(ctx, &task); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{
		"team-a/nope/dependencies/45", "team-z/hidden/dependencies/2", "team-a/legacy/dependencies/1",
		"team-b/billing/dependencies/9", "team-a/shop/dependencies/abc", "team-a/shop/dependencies/0",
		"team-a/shop/dependencies/-1", "team-a/shop/dependencies/999",
	} {
		if code := env.get(t, "/api/v1/projects/"+p, nil); code != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", p, code)
		}
	}
}

func TestDependencyDetailFlagsMatchList(t *testing.T) {
	for _, owner := range []string{"ada@example.com", "bob@example.com"} {
		env := depsEnv(t, nil, nil, owner)
		var list DependenciesView
		var d DependencyDetail
		env.get(t, "/api/v1/dependencies?project=team-a/shop", &list)
		if code := env.get(t, "/api/v1/projects/team-a/shop/dependencies/45", &d); code != http.StatusOK || len(list.Projects) != 1 {
			t.Fatalf("%s: %d", owner, code)
		}
		if l := list.Projects[0]; l.CanAct != d.Project.CanAct || l.CanPlan != d.Project.CanPlan || l.CheckNow != d.Project.CheckNow {
			t.Errorf("%s: list %+v, detail %+v", owner, l, d.Project)
		}
		if d.Project.CanAct != (owner == "ada@example.com") {
			t.Errorf("%s: canAct %v", owner, d.Project.CanAct)
		}
	}
}
