package ui

import (
	"context"
	"net/http"
	"testing"

	"sigs.k8s.io/controller-runtime/pkg/client"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// setShopChat sets team-a/shop's spec.agents.chat and returns the project.
func setShopChat(t *testing.T, env *testEnv, chat *bool) *aiv1.AgentProject {
	t.Helper()
	ctx := context.Background()
	var ap aiv1.AgentProject
	if err := env.reader.Get(ctx, client.ObjectKey{Namespace: "team-a", Name: "shop"}, &ap); err != nil {
		t.Fatal(err)
	}
	ap.Spec.Agents.Chat = chat
	if err := env.reader.Update(ctx, &ap); err != nil {
		t.Fatal(err)
	}
	return &ap
}

// TestProjectChatFollowsAgentsChat: every chat-driven permission is off on a
// project with agents.chat: false, and on for nil and true; chatOff says so.
func TestProjectChatFollowsAgentsChat(t *testing.T) {
	on, off := true, false
	for name, tc := range map[string]struct {
		chat *bool
		want bool
	}{"nil": {nil, true}, "true": {&on, true}, "false": {&off, false}} {
		t.Run(name, func(t *testing.T) {
			env, _ := looseEnv(t, true)
			withQueue(t, env, "ada@example.com")
			if err := env.reader.Create(context.Background(), depsTask("team-a", "shop", nil)); err != nil {
				t.Fatal(err)
			}
			ap := setShopChat(t, env, tc.chat)
			ap.Spec.DependencyUpdates.Enabled = true
			ap.Spec.LooseIssues.OwnerSubjects = []string{"ada@example.com"}
			if err := env.reader.Update(context.Background(), ap); err != nil {
				t.Fatal(err)
			}

			var d ProjectDetail
			if code := env.get(t, "/api/v1/projects/team-a/shop", &d); code != http.StatusOK {
				t.Fatalf("project: %d", code)
			}
			if d.QueueCommands != tc.want || d.ChatOff == tc.want {
				t.Errorf("project queueCommands %v chatOff %v, want %v", d.QueueCommands, d.ChatOff, tc.want)
			}
			var task TaskResponse
			if code := env.get(t, "/api/v1/projects/team-a/shop/tasks/shop-51-runner-timeout", &task); code != http.StatusOK || task.Permissions == nil {
				t.Fatalf("task: %d %+v", code, task.Permissions)
			}
			if task.Permissions.Chat != tc.want {
				t.Errorf("task chat %v, want %v", task.Permissions.Chat, tc.want)
			}
			var loose LooseIssues
			if code := env.get(t, shopLoose, &loose); code != http.StatusOK || loose.Take != tc.want {
				t.Errorf("loose: %d take %v, want %v", code, loose.Take, tc.want)
			}
			var deps DependenciesView
			if code := env.get(t, "/api/v1/dependencies?project=team-a/shop", &deps); code != http.StatusOK || len(deps.Projects) != 1 {
				t.Fatalf("dependencies: %d %+v", code, deps.Projects)
			}
			if dp := deps.Projects[0]; dp.CheckNow != tc.want || dp.CanAct != tc.want || dp.ChatOff == tc.want {
				t.Errorf("dependencies %+v, want chat %v", dp, tc.want)
			}
			// Milestones and decisions share the helper.
			p := Principal{Username: "ada@example.com", Roles: []string{"leads"}}
			if mp := env.server.milestonePermissions(p, ap, true, []string{p.Username}); mp.Chat != tc.want || mp.Merge != tc.want {
				t.Errorf("milestone chat %v merge %v, want %v", mp.Chat, mp.Merge, tc.want)
			}
			if got := env.server.projectChat(p, ap); got != tc.want {
				t.Errorf("projectChat %v, want %v", got, tc.want)
			}
		})
	}
}

// TestChatOffOnlyForChatters: chatOff stays false for a caller without the
// chat grant, so the notice shows only to who would otherwise chat.
func TestChatOffOnlyForChatters(t *testing.T) {
	env := newTestEnv(t, withChat(oidcConfig(Rule{Roles: []string{"viewers"}, Projects: []string{"team-a/*"}})))
	env.idp.user = map[string]any{"sub": "u1", "email": "ada@example.com"}
	env.idp.info = map[string]any{"urn:zitadel:iam:org:project:roles": map[string]any{"viewers": map[string]any{}}}
	env.login(t, "/")
	off := false
	setShopChat(t, env, &off)
	var d ProjectDetail
	if code := env.get(t, "/api/v1/projects/team-a/shop", &d); code != http.StatusOK || d.ChatOff || d.QueueCommands {
		t.Errorf("viewer: %d chatOff %v queueCommands %v", code, d.ChatOff, d.QueueCommands)
	}
}

// TestPostChatChatOffWithoutStore: the refusal comes before the chat store,
// so it holds without a database (else 503).
func TestPostChatChatOffWithoutStore(t *testing.T) {
	env := newTestEnv(t, withChat(oidcConfig(Rule{Roles: []string{"chatters"}, Projects: []string{"team-a/shop"}, Chat: true})))
	addChatPilot(t, env)
	env.idp.user = map[string]any{"sub": "u1", "email": "ada@example.com"}
	env.idp.info = map[string]any{"urn:zitadel:iam:org:project:roles": map[string]any{"chatters": map[string]any{"1": "acme"}}}
	env.login(t, "/")
	off := false
	setShopChat(t, env, &off)
	for _, kind := range []string{"message", "command"} {
		body := map[string]any{"body": `{"cmd":"restart"}`, "kind": kind, "clientKey": kind}
		code, errBody := env.postChatErr(t, "/api/v1/projects/team-a/shop/tasks/"+chatPilotTask+"/chat", body)
		if code != http.StatusConflict || errBody != chatOffError {
			t.Errorf("%s: %d %q, want 409 %q", kind, code, errBody, chatOffError)
		}
	}
}

// TestDependenciesCanPlanWithChatOff: plans never need agents.chat.
func TestDependenciesCanPlanWithChatOff(t *testing.T) {
	env := planWriterEnv(t, "leads")
	enableDependencies(t, env, true)
	off := false
	setShopChat(t, env, &off)
	var v DependenciesView
	if code := env.get(t, "/api/v1/dependencies?project=team-a/shop", &v); code != http.StatusOK || len(v.Projects) != 1 {
		t.Fatalf("status %d %+v", code, v.Projects)
	}
	if !v.Projects[0].CanPlan {
		t.Error("plan owner on a chat-off project: canPlan false")
	}
}

// chatRows counts the stored messages of task in team-a/shop.
func chatRows(t *testing.T, st *store.Store, task string) int {
	t.Helper()
	msgs, err := st.ChatMessages(t.Context(), "team-a", "shop", task, 0, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	return len(msgs)
}
