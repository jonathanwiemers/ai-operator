package ui

import (
	"context"
	"net/http"
	"testing"

	"sigs.k8s.io/controller-runtime/pkg/client"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/naming"
)

const shopMR = "/api/v1/projects/team-a/shop/dependencies/45/"

// enableQueue turns team-a/shop's loose issues queue on.
func enableQueue(t *testing.T, env *testEnv) {
	t.Helper()
	var ap aiv1.AgentProject
	if err := env.reader.Get(context.Background(), client.ObjectKey{Namespace: "team-a", Name: "shop"}, &ap); err != nil {
		t.Fatal(err)
	}
	ap.Spec.LooseIssues.Enabled = true
	if err := env.reader.Update(context.Background(), &ap); err != nil {
		t.Fatal(err)
	}
}

func TestDependencyActionsInsertCommand(t *testing.T) {
	owner, reader, chat := chatStores(t)
	env := depsEnv(t, reader, chat, "ada@example.com")
	enableQueue(t, env)
	for _, action := range []string{"go", "close", "dismiss"} {
		if code, out := env.postChat(t, shopMR+action, map[string]string{}); code != http.StatusCreated || out["id"] == nil {
			t.Fatalf("%s: %d %+v", action, code, out)
		}
	}
	msgs, err := owner.ChatMessages(t.Context(), "team-a", "shop", naming.DependenciesTask("shop"), 0, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{
		`{"cmd":"renovate","action":"go","mr":45}`:      true,
		`{"cmd":"renovate","action":"close","mr":45}`:   true,
		`{"cmd":"renovate","action":"dismiss","mr":45}`: true,
	}
	if len(msgs) != 3 {
		t.Fatalf("messages %+v", msgs)
	}
	for _, m := range msgs {
		if m.Kind != "command" || !want[m.Body] || m.Author != "ada@example.com" {
			t.Errorf("message %+v", m)
		}
	}
}

func TestDependencyActionsRefused(t *testing.T) {
	env := depsEnv(t, nil, nil, "bob@example.com")
	code, msg := env.postChatErr(t, shopMR+"close", map[string]string{})
	if code != http.StatusForbidden || msg != "only the project's owners may use Close MR: bob@example.com" {
		t.Errorf("non-owner: %d %q", code, msg)
	}
	for _, path := range []string{
		"/api/v1/projects/team-a/shop/dependencies/99/go",     // unknown MR
		"/api/v1/projects/team-a/shop/dependencies/x/close",   // not a number
		"/api/v1/projects/team-a/legacy/dependencies/1/close", // off
		"/api/v1/projects/team-z/hidden/dependencies/2/close", // invisible
	} {
		if code, _ := env.postChatErr(t, path, map[string]string{}); code != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", path, code)
		}
	}
	off := newTestEnv(t, &Config{Auth: AuthConfig{Mode: AuthNone}})
	if code, _ := off.postChatErr(t, shopMR+"dismiss", map[string]string{}); code != http.StatusNotFound {
		t.Errorf("chat off: %d, want 404", code)
	}
}

func TestDependencyActionsOwner(t *testing.T) {
	env := depsEnv(t, nil, nil, "ada@example.com")
	// The queue is off: Go ahead is refused, Close MR is not.
	code, msg := env.postChatErr(t, shopMR+"go", map[string]string{})
	if code != http.StatusConflict || msg != "Fixing and merging needs the loose issues queue" {
		t.Errorf("go with the queue off: %d %q", code, msg)
	}
	if code, _ := env.postChatErr(t, shopMR+"close", map[string]string{}); code != http.StatusServiceUnavailable {
		t.Errorf("close past every check without the chat database: %d, want 503", code)
	}
	// The same user, whose rule now lacks the chat grant.
	env.server.authz = NewAuthorizer(oidcConfig(Rule{Roles: []string{"leads"}, Projects: []string{"team-a/*", "team-b/*"}}))
	code, msg = env.postChatErr(t, shopMR+"dismiss", map[string]string{})
	if code != http.StatusForbidden || msg != "no access to chat: Dismiss is a Desk command and needs the chat grant" {
		t.Errorf("owner without chat: %d %q", code, msg)
	}
}

func TestOwnersOnly(t *testing.T) {
	if got := ownersOnly(nil, "go"); got != "only owners may use Go ahead, and the project has none: set spec.looseIssues.ownerSubjects" {
		t.Errorf("no owners: %q", got)
	}
}
