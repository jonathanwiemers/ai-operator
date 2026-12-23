package ui

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/naming"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

const shopLessons = "/api/v1/projects/team-a/shop/lessons/"

// addLesson stores an open proposal of team-a/shop, changed by edit, and
// returns its ID.
func addLesson(t *testing.T, owner *store.Store, edit func(*store.Lesson)) int64 {
	t.Helper()
	l := shopLesson(0, "")
	l.Run, l.CreatedAt, l.ExpiresAt = "shop-lessons#1", time.Now(), time.Now().AddDate(1, 0, 0)
	l.Files = []string{"CLAUDE.md"}
	if edit != nil {
		edit(&l)
	}
	if n, err := owner.InsertLessons(t.Context(), []store.Lesson{l}); err != nil || n != 1 {
		t.Fatalf("inserted %d: %v", n, err)
	}
	open, err := owner.OpenLessons(t.Context(), shopKey)
	if err != nil || len(open) == 0 {
		t.Fatalf("open lessons %v: %v", open, err)
	}
	return open[0].ID
}

func storedLesson(t *testing.T, st *store.Store, id int64) store.Lesson {
	t.Helper()
	l, err := st.GetLesson(t.Context(), shopKey[0], id)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// ownLessons makes ada an owner of team-a/shop's lessons.
func ownLessons(t *testing.T, env *testEnv) {
	t.Helper()
	update(t, env, "shop", func(ap *aiv1.AgentProject) { ap.Spec.LooseIssues.OwnerSubjects = []string{"ada@example.com"} })
}

func lessonPath(id int64, action string) string {
	return shopLessons + strconv.FormatInt(id, 10) + "/" + action
}

func TestLessonDismiss(t *testing.T) {
	owner, reader, _ := chatStores(t)
	env := lessonsEnv(t, nil)
	env.server.SetResearchStore(reader)
	ownLessons(t, env)
	id := addLesson(t, owner, nil)
	path := lessonPath(id, "dismiss")
	for name, body := range map[string]any{"too long": map[string]string{"reason": strings.Repeat("é", 501)},
		"NUL": map[string]string{"reason": "a\x00b"}, "unknown field": map[string]string{"why": "x"}} {
		if code, _ := env.postJSON(t, path, body); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, code)
		}
	}
	if code, out := env.postJSON(t, path, map[string]string{"reason": " " + strings.Repeat("é", 500) + " "}); code != http.StatusNoContent {
		t.Fatalf("dismiss: %d %v", code, out)
	}
	if l := storedLesson(t, owner, id); l.State != store.LessonDismissed || l.DecidedBy != "ada@example.com" || l.Reason != strings.Repeat("é", 500) {
		t.Errorf("dismissed lesson %+v", l)
	}
	if code, out := env.postJSON(t, path, map[string]string{}); code != http.StatusConflict || out["error"] != "the proposal is already decided" {
		t.Errorf("again: %d %v", code, out)
	}
	if code, _ := env.postJSON(t, lessonPath(id+1, "dismiss"), map[string]string{}); code != http.StatusNotFound {
		t.Errorf("unknown proposal: %d, want 404", code)
	}
	// The reason is optional, and so is the body.
	id = addLesson(t, owner, func(l *store.Lesson) { l.Title = "Another" })
	if code := env.do(t, http.MethodPost, lessonPath(id, "dismiss"), nil, nil).StatusCode; code != http.StatusNoContent {
		t.Errorf("without a body: %d", code)
	}
}

// TestLessonDecisionRefused: who may not decide, before the database is asked.
func TestLessonDecisionRefused(t *testing.T) {
	env := lessonsEnv(t, nil)
	refused := func(what, path string, want int, msg string) {
		t.Helper()
		if code, out := env.postJSON(t, path, map[string]string{}); code != want || msg != "" && out["error"] != msg {
			t.Errorf("%s: %d %v, want %d %q", what, code, out, want, msg)
		}
	}
	for _, action := range []string{"accept", "dismiss"} {
		update(t, env, "shop", func(ap *aiv1.AgentProject) { ap.Spec.LooseIssues.OwnerSubjects = nil })
		refused("no owners", lessonPath(1, action), 403, "only owners may act on lessons, and the project has none: set spec.looseIssues.ownerSubjects")
		update(t, env, "shop", func(ap *aiv1.AgentProject) { ap.Spec.LooseIssues.OwnerSubjects = []string{"bob@example.com"} })
		refused("not an owner", lessonPath(1, action), 403, "only the project's owners may act on its lessons: bob@example.com")
		ownLessons(t, env)
		refused("not a number", shopLessons+"x/"+action, 404, "")
		refused("invisible", "/api/v1/projects/team-b/billing/lessons/1/"+action, 404, "")
		refused("no database", lessonPath(1, action), 503, "the history database is not connected yet")
		authz := env.server.authz
		env.server.authz = NewAuthorizer(oidcConfig(Rule{Roles: []string{"devs"}, Projects: []string{"team-a/*"}, Chat: true}))
		refused("owner without steer", lessonPath(1, action), 403, "no access to steering")
		env.server.authz = authz
	}
}

func addLessonsTask(t *testing.T, env *testEnv) {
	t.Helper()
	if err := env.reader.Create(t.Context(), &aiv1.AgentTask{Namespace: "team-a", Name: naming.LessonsTask("shop"),
		Spec: aiv1.AgentTaskSpec{ProjectRef: "shop", Type: aiv1.TaskTypeLessons}}); err != nil {
		t.Fatal(err)
	}
}

func TestLessonsRun(t *testing.T) {
	owner, reader, chat := chatStores(t)
	env := lessonsEnv(t, nil)
	env.server.SetResearchStore(reader)
	env.server.SetChatStore(chat)
	ownLessons(t, env)
	addLessonsTask(t, env)
	if code, out := env.postJSON(t, shopLessons+"run", map[string]string{}); code != http.StatusCreated || out["id"] == nil {
		t.Fatalf("run: %d %v", code, out)
	}
	msgs, err := owner.ChatMessages(t.Context(), "team-a", "shop", naming.LessonsTask("shop"), 0, 0, 50)
	if err != nil || len(msgs) != 1 || msgs[0].Kind != "command" || msgs[0].Body != `{"cmd":"lessons"}` || msgs[0].Author != "ada@example.com" {
		t.Errorf("messages %+v: %v", msgs, err)
	}
}

func TestLessonsRunRefused(t *testing.T) {
	env := lessonsEnv(t, nil)
	refused := func(what string, want int, msg string) {
		t.Helper()
		if code, out := env.postJSON(t, shopLessons+"run", map[string]string{}); code != want || out["error"] != msg {
			t.Errorf("%s: %d %v, want %d %q", what, code, out, want, msg)
		}
	}
	update(t, env, "shop", func(ap *aiv1.AgentProject) { ap.Spec.LooseIssues.OwnerSubjects = []string{"bob@example.com"} })
	refused("not an owner", 403, "only the project's owners may act on its lessons: bob@example.com")
	ownLessons(t, env)
	refused("no task", 409, "the operator has not set up this project's lessons yet, try again in a few minutes")
	addLessonsTask(t, env)
	refused("past every check, no database", 503, "the chat database is not connected yet")
	off, on := false, true
	update(t, env, "shop", func(ap *aiv1.AgentProject) { ap.Spec.Agents.Chat = &off })
	refused("project chat off", 409, chatOffError)
	update(t, env, "shop", func(ap *aiv1.AgentProject) { ap.Spec.Agents.Chat, ap.Spec.Lessons.Enabled = &on, &off })
	refused("lessons off", 409, "lessons are off for this project (spec.lessons.enabled: false)")
	env.server.authz = NewAuthorizer(oidcConfig(Rule{Roles: []string{"devs"}, Projects: []string{"team-a/*"}, Steer: true}))
	refused("no chat grant", 403, "no access to chat: Run now is a Desk command and needs the chat grant")
	env.server.cfg.ChatDBUser = ""
	if code, _ := env.postJSON(t, shopLessons+"run", nil); code != http.StatusNotFound {
		t.Errorf("Desk chat off: %d, want 404", code)
	}
}
