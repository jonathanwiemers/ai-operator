package ui

import (
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/go-logr/logr/funcr"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab/gitlabfake"
	"github.com/jonathanwiemers/ai-operator/internal/naming"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/research/storetest"
)

const lessonAda = "ada@example.com"

// acceptEnv is ada, an owner of team-a/shop's lessons with steer and chat on
// team-a/*, a GitLab with acme/shop and acme/operator, and the database.
type acceptEnv struct {
	*testEnv
	db             *store.Store
	shop, operator *gitlabfake.Fake
}

func newAcceptEnv(t *testing.T, connect bool) *acceptEnv {
	t.Helper()
	owner, reader, chat := chatStores(t)
	env, _ := steeringEnvOf(t, withChat(oidcConfig(Rule{Roles: []string{"leads"}, Projects: []string{"team-a/*"}, Steer: true, Chat: true})))
	env.server.SetResearchStore(reader)
	env.server.SetChatStore(chat)
	env.idp.user = map[string]any{"sub": "u1", "email": lessonAda}
	env.idp.info = map[string]any{"urn:zitadel:iam:org:project:roles": map[string]any{"leads": map[string]any{}}}
	env.login(t, "/")
	if connect {
		env.connectGitLab(t, "good-code")
	}
	shop := gitlabfake.New()
	shop.Project.PathWithNamespace = "acme/shop"
	projects := gitlabfake.NewProjects(shop)
	operator := projects.Add("acme/operator")
	env.server.gitlab.newClient = func(string, string) gitlab.API { return projects }
	ownLessons(t, env)
	return &acceptEnv{env, owner, shop, operator}
}

// addOperator adds the AgentProject of acme/operator on the GitLab url and
// sets it as the operator project.
func (e *acceptEnv) addOperator(t *testing.T, ns, name, url string) {
	t.Helper()
	ap := &aiv1.AgentProject{Namespace: ns, Name: name}
	ap.Spec.GitLab = aiv1.GitLabSpec{URL: url, Project: "Acme/Operator"}
	if err := e.reader.Create(t.Context(), ap); err != nil {
		t.Fatal(err)
	}
	e.server.SetLessonsOperatorProject("acme/operator")
}

// queueOn turns the loose issues queue of team-a/name on, with owners.
func (e *acceptEnv) queueOn(t *testing.T, name string, owners ...string) {
	t.Helper()
	update(t, e.testEnv, name, func(ap *aiv1.AgentProject) { ap.Spec.LooseIssues.Enabled = true })
	if err := e.reader.Create(t.Context(), &aiv1.AgentTask{Namespace: "team-a", Name: naming.QueueTask(name),
		Spec: aiv1.AgentTaskSpec{ProjectRef: name, Type: aiv1.TaskTypeQueue, OwnerSubjects: owners}}); err != nil {
		t.Fatal(err)
	}
}

// takes are the commands on the Queue task of team-a/name.
func (e *acceptEnv) takes(t *testing.T, name string) []string {
	t.Helper()
	msgs, err := e.db.ChatMessages(t.Context(), "team-a", name, naming.QueueTask(name), 0, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, m := range msgs {
		out = append(out, m.Author+" "+m.Kind+" "+m.Body)
	}
	return out
}

func (e *acceptEnv) accept(t *testing.T, id int64) (int, map[string]any) {
	t.Helper()
	return e.postJSON(t, lessonPath(id, "accept"), map[string]string{})
}

func toOperator(l *store.Lesson) { l.Target, l.Files = "operator", []string{"prompt:review"} }

const waits = " The agent implements the issue, and the merge waits for a person."

func TestLessonAcceptRepo(t *testing.T) {
	for _, tc := range []struct {
		name     string
		setup    func(*testing.T, *acceptEnv)
		taken    bool
		notTaken string
	}{
		{"queue off", func(*testing.T, *acceptEnv) {}, false, "The project's loose issues queue is off." + waits},
		{"queue on", func(t *testing.T, e *acceptEnv) { e.queueOn(t, "shop", lessonAda) }, true, ""},
		{"no Queue task yet", func(t *testing.T, e *acceptEnv) { enableQueue(t, e.testEnv) }, false, "The project's loose issues queue is not set up yet." + waits},
		{"not an owner of the queue", func(t *testing.T, e *acceptEnv) { e.queueOn(t, "shop", "bob@example.com") }, false,
			"You are not an owner of the project's loose issues queue." + waits},
		{"chat off", func(t *testing.T, e *acceptEnv) {
			e.queueOn(t, "shop", lessonAda)
			off := false
			update(t, e.testEnv, "shop", func(ap *aiv1.AgentProject) { ap.Spec.Agents.Chat = &off })
		}, false, "You cannot use the Desk chat in that project, which takes issues into its queue." + waits},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newAcceptEnv(t, true)
			var mu sync.Mutex
			logs := ""
			env.server.log = funcr.New(func(_, args string) { mu.Lock(); defer mu.Unlock(); logs += args + "\n" }, funcr.Options{})
			tc.setup(t, env)
			id := addLesson(t, env.db, nil)
			code, out := env.accept(t, id)
			web := gitLabRef(get[aiv1.AgentProject](t, env.testEnv, "shop")).WebURL + "/-/issues/1"
			issue, _ := out["issue"].(map[string]any)
			reason, _ := out["notTaken"].(string)
			if code != http.StatusCreated || out["taken"] != tc.taken || reason != tc.notTaken || issue["webURL"] != web || issue["project"] != "shop" {
				t.Fatalf("accept: %d %v", code, out)
			}
			labels, takes := []string{"ai-generated", "agent::ready"}, []string(nil)
			if tc.taken {
				labels, takes = labels[:1], []string{lessonAda + ` command {"cmd":"take","issues":[1]}`}
			}
			is := env.shop.Issues[1]
			if len(env.shop.Issues) != 1 || !slices.Equal(is.Labels, labels) || is.Title != "Lesson: Lesson 0" ||
				!strings.Contains(is.Description, env.server.cfg.ExternalURL+"/lessons?project=team-a%2Fshop#lesson-") {
				t.Errorf("issues %+v, want one with labels %v", is, labels)
			}
			if got := env.takes(t, "shop"); !slices.Equal(got, takes) {
				t.Errorf("takes %v, want %v", got, takes)
			}
			l := storedLesson(t, env.db, id)
			if l.State != store.LessonAccepted || l.DecidedBy != lessonAda || l.IssueURL != web || l.IssueIID != 1 ||
				l.IssueNamespace != "team-a" || l.IssueProject != "shop" {
				t.Errorf("stored %+v", l)
			}
			mu.Lock()
			defer mu.Unlock()
			if !strings.Contains(logs, `"lesson.accept"`) || strings.Contains(logs, "gofmt") {
				t.Errorf("audit log %s", logs)
			}
		})
	}
}

// TestLessonAcceptOldMetric: a proposal that was stored with a metric is
// accepted like any other, and its unused columns stay as they are.
func TestLessonAcceptOldMetric(t *testing.T) {
	env := newAcceptEnv(t, true)
	id := addLesson(t, env.db, nil)
	storetest.Exec(t, `UPDATE lesson_proposals SET metric = 'fixCallsPerIssue'`)
	if code, out := env.accept(t, id); code != http.StatusCreated {
		t.Fatalf("accept: %d %v", code, out)
	}
	if l := storedLesson(t, env.db, id); l.State != store.LessonAccepted || l.IssueIID != 1 {
		t.Errorf("stored %+v", l)
	}
	if got := storetest.Rows(t, `SELECT metric, coalesce(baseline::text, 'none') FROM lesson_proposals`); len(got) != 1 || got[0][0] != "fixCallsPerIssue" || got[0][1] != "none" {
		t.Errorf("metric and baseline %v", got)
	}
}

func TestLessonAcceptOperator(t *testing.T) {
	env := newAcceptEnv(t, true)
	id := addLesson(t, env.db, toOperator)
	code, out := env.accept(t, id)
	if code != http.StatusConflict || out["error"] != "no operator project is set: set the Helm value lessons.operatorProject" {
		t.Errorf("no operator project: %d %v", code, out)
	}
	env.server.SetLessonsOperatorProject("acme/operator")
	code, out = env.accept(t, id)
	if code != http.StatusConflict || out["error"] != "this Desk has no AgentProject for the operator project acme/operator" {
		t.Errorf("no AgentProject: %d %v", code, out)
	}
	if l := storedLesson(t, env.db, id); l.State != store.LessonOpen {
		t.Errorf("after the refusals %+v", l)
	}
	// The same path on another GitLab comes first by name and is not meant.
	env.addOperator(t, "team-a", "a-mirror", "https://other.example")
	env.addOperator(t, "team-a", "operator", env.server.cfg.GitLab.URL)
	env.queueOn(t, "operator", lessonAda)
	if code, out = env.accept(t, id); code != http.StatusCreated || out["taken"] != true {
		t.Fatalf("accept: %d %v", code, out)
	}
	if len(env.shop.Issues) != 0 || len(env.operator.Issues) != 1 || len(env.takes(t, "operator")) != 1 {
		t.Errorf("issues in shop %d, operator %d, takes %v", len(env.shop.Issues), len(env.operator.Issues), env.takes(t, "operator"))
	}
	if l := storedLesson(t, env.db, id); l.IssueProject != "operator" || !strings.HasSuffix(l.IssueURL, "/Acme/Operator/-/issues/1") {
		t.Errorf("stored %+v", l)
	}
}

// TestLessonAcceptOperatorInvisible: an owner who may not see the operator's
// AgentProject still opens the issue there, without its name in the answer.
func TestLessonAcceptOperatorInvisible(t *testing.T) {
	env := newAcceptEnv(t, true)
	env.addOperator(t, "team-b", "operator", env.server.cfg.GitLab.URL)
	code, out := env.accept(t, addLesson(t, env.db, toOperator))
	issue, _ := out["issue"].(map[string]any)
	if code != http.StatusCreated || out["taken"] != false || issue["project"] != nil || len(env.operator.Issues) != 1 {
		t.Errorf("accept: %d %v, %d issues", code, out, len(env.operator.Issues))
	}
}

func TestLessonAcceptRefused(t *testing.T) {
	env := newAcceptEnv(t, true)
	id := addLesson(t, env.db, nil)
	if code, _ := env.accept(t, id+1); code != http.StatusNotFound {
		t.Errorf("unknown proposal: %d", code)
	}
	for status, want := range map[int]struct {
		code int
		msg  string
	}{
		403: {403, "GitLab did not let you create an issue"},
		422: {409, "GitLab refused the issue"},
		500: {502, "GitLab did not create the issue"},
	} {
		env.shop.CreateIssueError = &gitlab.Error{StatusCode: status}
		if code, out := env.accept(t, id); code != want.code || out["error"] != want.msg {
			t.Errorf("GitLab answers %d: %d %v", status, code, out)
		}
		if l := storedLesson(t, env.db, id); l.State != store.LessonOpen || l.DecidedBy != "" {
			t.Errorf("GitLab answers %d: the proposal is %+v", status, l)
		}
	}
	env.shop.CreateIssueError = nil
	update(t, env.testEnv, "shop", func(ap *aiv1.AgentProject) { ap.Spec.LooseIssues.OwnerSubjects = []string{"bob@example.com"} })
	if code, _ := env.accept(t, id); code != http.StatusForbidden {
		t.Errorf("not an owner: %d", code)
	}
	ownLessons(t, env.testEnv)
	if err := env.db.DismissLesson(t.Context(), shopKey[0], id, "bob@example.com", "", storedLesson(t, env.db, id).CreatedAt); err != nil {
		t.Fatal(err)
	}
	if code, out := env.accept(t, id); code != http.StatusConflict || out["error"] != "the proposal is already decided" {
		t.Errorf("dismissed: %d %v", code, out)
	}
	if len(env.shop.Issues) != 0 {
		t.Errorf("issues %+v", env.shop.Issues)
	}
}

func TestLessonAcceptWithoutGitLab(t *testing.T) {
	env := newAcceptEnv(t, false)
	id := addLesson(t, env.db, nil)
	if code, out := env.accept(t, id); code != http.StatusConflict || out["login"] != pathGitLabLogin {
		t.Errorf("accept: %d %v", code, out)
	}
	if l := storedLesson(t, env.db, id); l.State != store.LessonOpen {
		t.Errorf("stored %+v", l)
	}
}

// TestLessonAcceptTakeFails: the issue exists, so the accept stands.
func TestLessonAcceptTakeFails(t *testing.T) {
	env := newAcceptEnv(t, true)
	env.queueOn(t, "shop", lessonAda)
	env.server.SetChatStore(nil)
	id := addLesson(t, env.db, nil)
	code, out := env.accept(t, id)
	if code != http.StatusCreated || out["taken"] != false || out["notTaken"] != "The loose issues queue could not be told to take the issue. Take it on the Loose issues tab." {
		t.Errorf("accept: %d %v", code, out)
	}
	if l := storedLesson(t, env.db, id); l.State != store.LessonAccepted || l.IssueIID != 1 {
		t.Errorf("stored %+v", l)
	}
}

func TestLessonAcceptTwice(t *testing.T) {
	env := newAcceptEnv(t, true)
	id := addLesson(t, env.db, nil)
	codes := make([]int, 4)
	var wg sync.WaitGroup
	for i := range codes {
		wg.Go(func() {
			resp, err := env.client.Post(env.srv.URL+lessonPath(id, "accept"), "application/json", nil)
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
