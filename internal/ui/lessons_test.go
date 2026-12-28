package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/naming"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// fakeLessons is a lessonReader over rows, newest first. It answers for the
// asked projects only, as the store does.
type fakeLessons struct {
	rows   []store.Lesson
	landed map[string]time.Time // by namespace/project#issue
	figure store.LessonFigure
	from   []time.Time // of the figures asked for
	err    error
}

func (f *fakeLessons) pick(projects []store.ProjectKey, keep func(store.Lesson) bool) []store.Lesson {
	var out []store.Lesson
	for _, l := range f.rows {
		if keep(l) && slices.Contains(projects, store.ProjectKey{Namespace: l.Namespace, Name: l.Project}) {
			out = append(out, l)
		}
	}
	return out
}

func (f *fakeLessons) OpenLessons(_ context.Context, projects []store.ProjectKey) ([]store.Lesson, error) {
	return f.pick(projects, func(l store.Lesson) bool { return l.State == store.LessonOpen }), f.err
}

func (f *fakeLessons) DecidedLessons(_ context.Context, projects []store.ProjectKey, before int64, limit int) ([]store.Lesson, error) {
	out := f.pick(projects, func(l store.Lesson) bool { return l.State != store.LessonOpen && (before == 0 || l.ID < before) })
	return out[:min(limit, len(out))], f.err
}

func (f *fakeLessons) LessonLanded(_ context.Context, p store.ProjectKey, issue int64, _ time.Time) (*time.Time, error) {
	if at, ok := f.landed[fmt.Sprintf("%s/%s#%d", p.Namespace, p.Name, issue)]; ok {
		return &at, nil
	}
	return nil, nil
}

func (f *fakeLessons) LessonFigure(_ context.Context, p store.ProjectKey, metric string, from, _, _ time.Time) (store.LessonFigure, error) {
	if p != shopKey[0] || metric != "fixCallsPerIssue" {
		return store.LessonFigure{}, fmt.Errorf("asked for %s of %v", metric, p)
	}
	f.from = append(f.from, from)
	return f.figure, nil
}

func shopLesson(id int64, state string) store.Lesson {
	return store.Lesson{ID: id, Namespace: "team-a", Project: "shop", Title: fmt.Sprintf("Lesson %d", id), Target: "repo",
		Change: "Run gofmt.", Why: "It keeps failing.", Metric: "fixCallsPerIssue", State: state,
		CreatedAt: time.Date(2026, 12, 1, 0, 0, int(id), 0, time.UTC)}
}

// lessonsEnv logs ada in with steer and chat on team-a/*. team-b/billing
// exists but is invisible. fake nil: the database is not connected yet.
func lessonsEnv(t *testing.T, fake *fakeLessons) *testEnv {
	t.Helper()
	env := newTestEnv(t, withChat(oidcConfig(Rule{Roles: []string{"devs"}, Projects: []string{"team-a/*"}, Steer: true, Chat: true})))
	if fake != nil {
		env.server.lessonReads = fake
	}
	env.idp.user = map[string]any{"sub": "u1", "email": "ada@example.com"}
	env.idp.info = map[string]any{"urn:zitadel:iam:org:project:roles": map[string]any{"devs": map[string]any{}}}
	env.login(t, "/")
	return env
}

func lessonIDs(v LessonsView) []int64 {
	var out []int64
	for _, r := range v.Rows {
		out = append(out, r.ID)
	}
	return out
}

func getLessons(t *testing.T, env *testEnv, query string) LessonsView {
	t.Helper()
	var v LessonsView
	if code := env.get(t, "/api/v1/lessons"+query, &v); code != http.StatusOK {
		t.Fatalf("lessons%s: status %d", query, code)
	}
	return v
}

// TestLessonsPaging: open proposals first, then 20 decided ones; the 21st is
// on the next page, which has no open ones. An invisible project's never
// show, and naming it is a 404.
func TestLessonsPaging(t *testing.T) {
	fake := &fakeLessons{}
	hidden := shopLesson(99, store.LessonOpen)
	hidden.Namespace, hidden.Project = "team-b", "billing"
	fake.rows = append(fake.rows, hidden, shopLesson(23, store.LessonDismissed), shopLesson(22, store.LessonOpen))
	for id := int64(21); id > 2; id-- {
		fake.rows = append(fake.rows, shopLesson(id, store.LessonExpired))
	}
	fake.rows = append(fake.rows, shopLesson(2, store.LessonOpen), shopLesson(1, store.LessonDismissed))
	env := lessonsEnv(t, fake)
	for _, q := range []string{"", "?project=team-a/shop"} {
		v := getLessons(t, env, q)
		ids := lessonIDs(v)
		if len(ids) != 22 || !slices.Equal(ids[:4], []int64{22, 2, 23, 21}) || ids[21] != 3 || v.Older != "3" {
			t.Errorf("first page%s = %v, older %q", q, ids, v.Older)
		}
	}
	if v := getLessons(t, env, "?before=3"); !slices.Equal(lessonIDs(v), []int64{1}) || v.Older != "" {
		t.Errorf("second page = %v, older %q", lessonIDs(v), v.Older)
	}
	for q, want := range map[string]int{"?project=team-b/billing": 404, "?project=team-a/nope": 404, "?before=x": 400, "?before=-1": 400} {
		if code := env.get(t, "/api/v1/lessons"+q, nil); code != want {
			t.Errorf("%s: status %d, want %d", q, code, want)
		}
	}
	fake.err = errors.New("down")
	if code := env.get(t, "/api/v1/lessons", nil); code != http.StatusInternalServerError {
		t.Errorf("failing database: status %d", code)
	}
}

func TestLessonsRow(t *testing.T) {
	at := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	l := shopLesson(7, store.LessonDismissed)
	l.Files, l.DecidedBy, l.DecidedAt, l.Reason = []string{"CLAUDE.md"}, "ada@example.com", &at, "Too broad"
	l.Evidence = []store.LessonEvidence{{Ref: "E1", Kind: "finding", Text: "Missing error handling", Milestones: []int64{3}, Issues: []int64{42}}}
	env := lessonsEnv(t, &fakeLessons{rows: []store.Lesson{l}})
	web := gitLabRef(get[aiv1.AgentProject](t, env, "shop")).WebURL
	sameJSON(t, getLessons(t, env, "").Rows[0], `{"id": 7, "namespace": "team-a", "project": "shop", "createdAt": "2026-12-01T00:00:07Z",
		"title": "Lesson 7", "target": "repo", "files": ["CLAUDE.md"], "change": "Run gofmt.", "why": "It keeps failing.",
		"evidence": [{"ref": "E1", "kind": "finding", "text": "Missing error handling",
			"milestones": [{"iid": 3, "webURL": "`+web+`/-/milestones/3"}], "issues": [{"iid": 42, "webURL": "`+web+`/-/issues/42"}]}],
		"metric": "fixCallsPerIssue", "state": "dismissed", "decidedBy": "ada@example.com", "decidedAt": "2026-12-05T00:00:00Z",
		"reason": "Too broad"}`)
}

// TestLessonsAfter: the after figure waits for the landing, is too early with
// 4 issues merged since and measured with 5, over the proposal's own project
// also when its issue is in another one.
func TestLessonsAfter(t *testing.T) {
	landed := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	accepted := func(id int64, ns, project string, issue int64) store.Lesson {
		l := shopLesson(id, store.LessonAccepted)
		l.Baseline = json.RawMessage(`{"value": 2.5, "issues": 12, "milestones": 3}`)
		l.IssueNamespace, l.IssueProject, l.IssueIID = ns, project, issue
		if issue != 0 {
			l.IssueURL = "https://gitlab.example/x/-/issues/1"
		}
		return l
	}
	broken := accepted(1, "", "", 0)
	broken.Baseline = json.RawMessage(`"x"`)
	fake := &fakeLessons{landed: map[string]time.Time{"team-b/billing#5": landed},
		rows: []store.Lesson{accepted(4, "team-b", "billing", 5), accepted(3, "team-a", "shop", 6), accepted(2, "", "", 0), broken}}
	env := lessonsEnv(t, fake)
	value := 1.5
	for issues, want := range map[int64]string{
		4: `{"state": "tooEarly", "issues": 4, "milestones": 2, "landedAt": "2026-12-10T00:00:00Z"}`,
		5: `{"state": "measured", "value": 1.5, "issues": 5, "milestones": 2, "landedAt": "2026-12-10T00:00:00Z"}`,
	} {
		fake.figure = store.LessonFigure{Value: &value, Issues: issues, Milestones: 2}
		rows := getLessons(t, env, "").Rows
		sameJSON(t, rows[0].After, want)
		sameJSON(t, rows[0].Baseline, `{"value": 2.5, "issues": 12, "milestones": 3}`)
		// The issue is in a project the caller may not see: no Desk link.
		sameJSON(t, rows[0].Issue, `{"iid": 5, "webURL": "https://gitlab.example/x/-/issues/1"}`)
		sameJSON(t, rows[1].Issue, `{"iid": 6, "webURL": "https://gitlab.example/x/-/issues/1", "namespace": "team-a", "project": "shop"}`)
		for _, r := range rows[1:] {
			sameJSON(t, r.After, `{"state": "waiting", "issues": 0, "milestones": 0}`)
		}
		if rows[2].Issue != nil || rows[3].Baseline != nil {
			t.Errorf("issue of a claim %+v, broken baseline %+v", rows[2].Issue, rows[3].Baseline)
		}
	}
	// The lesson's own merge is not among the issues since.
	if len(fake.from) != 2 || !fake.from[0].After(landed) || fake.from[0].Sub(landed) > time.Millisecond {
		t.Errorf("figures from %v, landed %v", fake.from, landed)
	}
}

// TestLessonsNoMetric: an accepted proposal without a metric has no figures,
// also once its issue landed, and nothing asks the store for one.
func TestLessonsNoMetric(t *testing.T) {
	l := shopLesson(1, store.LessonAccepted)
	l.Metric, l.IssueNamespace, l.IssueProject, l.IssueIID = "", "team-a", "shop", 5
	fake := &fakeLessons{rows: []store.Lesson{l}, landed: map[string]time.Time{"team-a/shop#5": time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)}}
	rows := getLessons(t, lessonsEnv(t, fake), "").Rows
	if len(rows) != 1 || rows[0].Metric != "" || rows[0].Baseline != nil || rows[0].After != nil || len(fake.from) != 0 {
		t.Errorf("rows %+v, figures from %v", rows, fake.from)
	}
}

func TestLessonsProjects(t *testing.T) {
	env := lessonsEnv(t, &fakeLessons{})
	project := func() LessonProject {
		t.Helper()
		v := getLessons(t, env, "")
		if len(v.Projects) != 1 || v.Projects[0].Name != "shop" {
			t.Fatalf("projects %+v", v.Projects)
		}
		return v.Projects[0]
	}
	if p := project(); !p.Enabled || p.Running || p.CanAct || p.CanRun || p.LastRun != nil {
		t.Errorf("without an owner or a run: %+v", p)
	}

	last := metav1.NewTime(time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC))
	next := metav1.NewTime(last.AddDate(0, 0, 7))
	update(t, env, "shop", func(ap *aiv1.AgentProject) {
		ap.Spec.LooseIssues.OwnerSubjects = []string{"ada@example.com"}
		ap.Status.Lessons = &aiv1.LessonsProjectStatus{LastRun: &last, NextRun: &next, LastOutcome: "2 proposals"}
	})
	if err := env.reader.Create(t.Context(), &aiv1.AgentTask{Namespace: "team-a", Name: naming.LessonsTask("shop"),
		Spec: aiv1.AgentTaskSpec{ProjectRef: "shop", Type: aiv1.TaskTypeLessons, RunRequest: 1}}); err != nil {
		t.Fatal(err)
	}
	if p := project(); !p.CanAct || !p.CanRun || !p.Running || !p.LastRun.Equal(&last) || !p.NextRun.Equal(&next) || p.LastOutcome != "2 proposals" {
		t.Errorf("owner: %+v", p)
	}

	// Without chat an owner still decides, but cannot run.
	off := false
	update(t, env, "shop", func(ap *aiv1.AgentProject) { ap.Spec.Agents.Chat, ap.Spec.Lessons.Enabled = &off, &off })
	if p := project(); !p.CanAct || p.CanRun || p.Enabled {
		t.Errorf("owner without chat, lessons off: %+v", p)
	}
	update(t, env, "shop", func(ap *aiv1.AgentProject) { ap.Spec.LooseIssues.OwnerSubjects = []string{"zoe@example.com"} })
	if p := project(); p.CanAct || p.CanRun {
		t.Errorf("not an owner: %+v", p)
	}
}

// TestLessonsNoDatabase: without one the list is empty, before it is
// connected the answer is 503.
func TestLessonsNoDatabase(t *testing.T) {
	if code := lessonsEnv(t, nil).get(t, "/api/v1/lessons", nil); code != http.StatusServiceUnavailable {
		t.Errorf("not connected: status %d", code)
	}
	if v := getLessons(t, milestonesEnv(t), ""); v.Rows == nil || len(v.Rows) != 0 || len(v.Projects) != 1 {
		t.Errorf("without a database: %+v", v)
	}
}
