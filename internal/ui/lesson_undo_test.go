package ui

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-logr/logr/funcr"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

const worseCounts = `{"unit": "issues", "before": {"cases": 23, "total": 235, "days": 30}, "after": {"cases": 11, "total": 38}, "weeks": []}`

// worseLesson stores a lesson of team-a/shop, changed by edit, that landed as
// issue 7 of the AgentProject in and got worse.
func (e *acceptEnv) worseLesson(t *testing.T, in store.ProjectKey, edit func(*store.Lesson)) int64 {
	t.Helper()
	id := addLesson(t, e.db, edit)
	if _, err := e.db.AcceptLesson(t.Context(), shopKey[0], id, "bob", nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := e.db.SetLessonIssue(t.Context(), shopKey[0], id, store.LessonIssue{URL: "https://gitlab.example/x/-/issues/7", Project: in, IID: 7}); err != nil {
		t.Fatal(err)
	}
	e.verdict(t, id, "gotWorse")
	return id
}

func (e *acceptEnv) verdict(t *testing.T, id int64, verdict string) {
	t.Helper()
	if err := e.db.SaveLessonResult(t.Context(), shopKey[0], id, store.LessonResult{Verdict: verdict, Counts: json.RawMessage(worseCounts)}); err != nil {
		t.Fatal(err)
	}
}

func (e *acceptEnv) undo(t *testing.T, id int64) (int, map[string]any) {
	t.Helper()
	return e.postJSON(t, lessonPath(id, "undo"), map[string]string{})
}

func TestLessonUndo(t *testing.T) {
	for _, queue := range []bool{false, true} {
		env := newAcceptEnv(t, true)
		var mu sync.Mutex
		logs := ""
		env.server.log = funcr.New(func(_, args string) { mu.Lock(); defer mu.Unlock(); logs += args + "\n" }, funcr.Options{})
		labels, takes, notTaken := []string{"ai-generated", "agent::ready"}, []string(nil), any("The project's loose issues queue is off."+waits)
		if queue {
			env.queueOn(t, "shop", lessonAda)
			labels, takes, notTaken = labels[:1], []string{lessonAda + ` command {"cmd":"take","issues":[1]}`}, nil
		}
		id := env.worseLesson(t, shopKey[0], nil)
		before := storedLesson(t, env.db, id)
		code, out := env.undo(t, id)
		issue, _ := out["issue"].(map[string]any)
		if code != http.StatusCreated || out["taken"] != queue || out["notTaken"] != notTaken || issue["iid"] != 1.0 || issue["project"] != "shop" {
			t.Fatalf("undo: %d %v", code, out)
		}
		is := env.shop.Issues[1]
		if len(env.shop.Issues) != 1 || !slices.Equal(is.Labels, labels) || is.Title != "Undo lesson: Lesson 0" {
			t.Fatalf("issues %+v, want one with labels %v", env.shop.Issues, labels)
		}
		for _, want := range []string{"Run gofmt.", "11 of 38 issues", "23 of 235 in the 30 days", "https://gitlab.example/x/-/issues/7", env.server.lessonURL(before)} {
			if !strings.Contains(is.Description, want) {
				t.Errorf("no %q in\n%s", want, is.Description)
			}
		}
		if got := env.takes(t, "shop"); !slices.Equal(got, takes) {
			t.Errorf("takes %v, want %v", got, takes)
		}
		l := storedLesson(t, env.db, id)
		if l.UndoBy != lessonAda || l.UndoURL != issue["webURL"] || l.UndoIID != 1 || l.UndoNamespace != "team-a" || l.UndoProject != "shop" ||
			l.IssueURL != before.IssueURL || l.DecidedBy != "bob" || l.Verdict != "gotWorse" {
			t.Errorf("stored %+v", l)
		}
		if code, out := env.undo(t, id); code != http.StatusConflict || out["error"] != "the lesson already has an undo issue, or one is being opened" {
			t.Errorf("again: %d %v", code, out)
		}
		mu.Lock()
		if !strings.Contains(logs, `"lesson.undo"`) || strings.Contains(logs, "gofmt") {
			t.Errorf("audit log %s", logs)
		}
		mu.Unlock()
	}
}

func TestLessonUndoRefused(t *testing.T) {
	env := newAcceptEnv(t, true)
	refused := func(what string, id int64, want int, msg string) {
		t.Helper()
		if code, out := env.undo(t, id); code != want || msg != "" && out["error"] != msg {
			t.Errorf("%s: %d %v, want %d %s", what, code, out, want, msg)
		}
	}
	const notWorse = "only a lesson that got worse can be undone"
	refused("open", addLesson(t, env.db, func(l *store.Lesson) { l.Title = "open" }), http.StatusConflict, notWorse)
	id := env.worseLesson(t, shopKey[0], nil)
	refused("unknown", id+1, http.StatusNotFound, "")
	for _, v := range []string{"", "notLive", "tooEarly", "helped", "noChange"} {
		env.verdict(t, id, v)
		refused("verdict "+v, id, http.StatusConflict, notWorse)
	}
	env.verdict(t, id, "gotWorse")

	// GitLab fails after the claim: it is given back each time.
	for status, want := range map[int]int{403: 403, 422: 409, 500: 502} {
		env.shop.CreateIssueError = &gitlab.Error{StatusCode: status}
		refused("GitLab fails", id, want, "")
		if l := storedLesson(t, env.db, id); l.UndoBy != "" || l.UndoAt != nil || l.UndoURL != "" {
			t.Errorf("GitLab answers %d: the lesson is %+v", status, l)
		}
	}
	env.shop.CreateIssueError = nil
	update(t, env.testEnv, "shop", func(ap *aiv1.AgentProject) { ap.Spec.LooseIssues.OwnerSubjects = []string{"bob@example.com"} })
	refused("not an owner", id, http.StatusForbidden, "")
	if len(env.shop.Issues) != 0 {
		t.Errorf("issues %+v", env.shop.Issues)
	}
	ownLessons(t, env.testEnv)
	refused("second try", id, http.StatusCreated, "")
}

// TestLessonUndoNoSteer: an owner without the steer grant opens nothing.
func TestLessonUndoNoSteer(t *testing.T) {
	env := newAcceptEnv(t, true)
	id := env.worseLesson(t, shopKey[0], nil)
	env.server.authz = NewAuthorizer(oidcConfig(Rule{Roles: []string{"leads"}, Projects: []string{"team-a/*"}, Chat: true}))
	if code, _ := env.undo(t, id); code != http.StatusForbidden || len(env.shop.Issues) != 0 {
		t.Errorf("undo: %d, %d issues", code, len(env.shop.Issues))
	}
}

func TestLessonUndoWithoutGitLab(t *testing.T) {
	env := newAcceptEnv(t, false)
	id := env.worseLesson(t, shopKey[0], nil)
	if code, out := env.undo(t, id); code != http.StatusConflict || out["login"] != pathGitLabLogin {
		t.Errorf("undo: %d %v", code, out)
	}
	if l := storedLesson(t, env.db, id); l.UndoAt != nil {
		t.Errorf("stored %+v", l)
	}
}

// TestLessonUndoOperator: the undo opens where the lesson landed, also when
// the operator project is another one by now, and does not name a project the
// caller may not see.
func TestLessonUndoOperator(t *testing.T) {
	env := newAcceptEnv(t, true)
	id := env.worseLesson(t, store.ProjectKey{Namespace: "team-b", Name: "operator"}, toOperator)
	if code, out := env.undo(t, id); code != http.StatusConflict || out["error"] != "this Desk no longer has the AgentProject the lesson landed in" {
		t.Errorf("no AgentProject: %d %v", code, out)
	}
	env.addOperator(t, "team-b", "operator", env.server.cfg.GitLab.URL)
	env.server.SetLessonsOperatorProject("acme/shop")
	code, out := env.undo(t, id)
	issue, _ := out["issue"].(map[string]any)
	if code != http.StatusCreated || out["taken"] != false || issue["project"] != nil || issue["namespace"] != nil ||
		len(env.operator.Issues) != 1 || len(env.shop.Issues) != 0 {
		t.Errorf("undo: %d %v, %d issues", code, out, len(env.operator.Issues))
	}
	if l := storedLesson(t, env.db, id); l.UndoNamespace != "team-b" || l.UndoProject != "operator" {
		t.Errorf("stored %+v", l)
	}
}

func TestLessonUndoTwice(t *testing.T) {
	env := newAcceptEnv(t, true)
	id := env.worseLesson(t, shopKey[0], nil)
	codes := make([]int, 4)
	var wg sync.WaitGroup
	for i := range codes {
		wg.Go(func() {
			resp, err := env.client.Post(env.srv.URL+lessonPath(id, "undo"), "application/json", nil)
			if err != nil {
				t.Error(err)
				return
			}
			resp.Body.Close()
			codes[i] = resp.StatusCode
		})
	}
	wg.Wait()
	slices.Sort(codes)
	if !slices.Equal(codes, []int{201, 409, 409, 409}) || len(env.shop.Issues) != 1 {
		t.Errorf("answers %v, %d issues", codes, len(env.shop.Issues))
	}
}
