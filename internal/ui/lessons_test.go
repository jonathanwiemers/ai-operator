package ui

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/lessons"
	"github.com/jonathanwiemers/ai-operator/internal/naming"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// fakeLessons is a lessonReader over rows, newest first. It answers for the
// asked projects only, as the store does.
type fakeLessons struct {
	rows    []store.Lesson
	landed  map[string]time.Time // by namespace/project#issue
	figure  store.LessonFigure
	changes map[int64]store.LessonChanges
	spans   []store.LessonSpan // asked for
	marked  map[int64][]store.LessonEvidence
	asked   [][]int64 // the lessons whose marks were asked for, per query
	costs   map[store.ProjectKey]float64
	runs    map[store.ProjectKey]time.Time // asked for
	from    []time.Time                    // of the figures asked for
	err     error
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

// fakeRank is the place of l's verdict in the results.
func fakeRank(l store.Lesson) int {
	if l.State != store.LessonAccepted {
		return map[string]int{store.LessonDismissed: 6, store.LessonExpired: 7}[l.State]
	}
	if i := slices.Index([]string{"gotWorse", "helped", "noChange", "tooEarly"}, l.Verdict); i >= 0 {
		return i + 1
	}
	return 5
}

func (f *fakeLessons) LessonResults(_ context.Context, projects []store.ProjectKey, after store.LessonCursor, wanted int64, limit int) ([]store.Lesson, *store.LessonCursor, error) {
	out := f.pick(projects, func(l store.Lesson) bool {
		r := fakeRank(l)
		return l.State != store.LessonOpen && (r > after.Rank || r == after.Rank && l.ID < after.ID)
	})
	slices.SortFunc(out, func(a, b store.Lesson) int { return cmp.Or(fakeRank(a)-fakeRank(b), int(b.ID-a.ID)) })
	limit = max(limit, 1+slices.IndexFunc(out, func(l store.Lesson) bool { return l.ID == wanted }))
	if len(out) <= limit {
		return out, nil, f.err
	}
	return out[:limit], &store.LessonCursor{Rank: fakeRank(out[limit-1]), ID: out[limit-1].ID}, f.err
}

func (f *fakeLessons) LessonNumbers(_ context.Context, projects []store.ProjectKey) (store.LessonNumbers, error) {
	open := len(f.pick(projects, func(l store.Lesson) bool { return l.State == store.LessonOpen }))
	return store.LessonNumbers{Open: int64(open), Decided: int64(len(f.pick(projects, func(store.Lesson) bool { return true })) - open)}, f.err
}

func (f *fakeLessons) LessonChanges(_ context.Context, spans []store.LessonSpan) (map[int64]store.LessonChanges, error) {
	f.spans = spans
	return f.changes, f.err
}

func (f *fakeLessons) LessonMarked(_ context.Context, lessons []int64) (map[int64][]store.LessonEvidence, error) {
	f.asked = append(f.asked, lessons)
	return f.marked, f.err
}

func (f *fakeLessons) LessonRunCosts(_ context.Context, since map[store.ProjectKey]time.Time) (map[store.ProjectKey]float64, error) {
	f.runs = since
	return f.costs, f.err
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

// TestLessonsViews: decide has the open proposals, results the others by
// verdict over pages whose border is inside one, up to a linked lesson. Both
// numbers are in every answer, without those of an invisible project.
func TestLessonsViews(t *testing.T) {
	fake := &fakeLessons{}
	add := func(id int64, state, verdict string) {
		l := shopLesson(id, state)
		l.Verdict = verdict
		fake.rows = append([]store.Lesson{l}, fake.rows...)
	}
	add(1, store.LessonExpired, "")
	add(2, store.LessonDismissed, "")
	add(3, store.LessonAccepted, "") // not checked yet
	for id := int64(4); id <= 28; id++ {
		add(id, store.LessonAccepted, map[bool]string{true: "gotWorse", false: "tooEarly"}[id%2 == 0])
	}
	add(29, store.LessonOpen, "")
	add(30, store.LessonOpen, "")
	for i, state := range []string{store.LessonOpen, store.LessonExpired, store.LessonAccepted} {
		add(int64(90+i), state, "gotWorse")
		fake.rows[0].Namespace, fake.rows[0].Project = "team-b", "billing"
	}
	want := []int64{}
	for id := int64(28); id >= 4; id -= 2 {
		want = append(want, id)
	}
	for id := int64(27); id >= 5; id -= 2 {
		want = append(want, id)
	}
	want = append(want, 3, 2, 1)
	env := lessonsEnv(t, fake)
	for _, only := range []string{"", "&project=team-a/shop"} {
		first := getLessons(t, env, "?view=results"+only)
		if !slices.Equal(lessonIDs(first), want[:20]) || first.Older == "" {
			t.Fatalf("first page%s = %v, older %q, want %v", only, lessonIDs(first), first.Older, want[:20])
		}
		second := getLessons(t, env, "?view=results"+only+"&before="+first.Older)
		if !slices.Equal(lessonIDs(second), want[20:]) || second.Older != "" {
			t.Errorf("second page%s = %v, older %q, want %v", only, lessonIDs(second), second.Older, want[20:])
		}
		decide := getLessons(t, env, "?view=decide"+only)
		if !slices.Equal(lessonIDs(decide), []int64{30, 29}) || decide.Older != "" {
			t.Errorf("decide%s = %v, older %q", only, lessonIDs(decide), decide.Older)
		}
		for _, v := range []LessonsView{first, second, decide, getLessons(t, env, "?"+only)} {
			sameJSON(t, v.Counts, `{"decide": 2, "results": 28}`)
		}
	}
	linked := getLessons(t, env, "?view=results&lesson=5")
	if !slices.Equal(lessonIDs(linked), want[:25]) {
		t.Errorf("up to the linked lesson: %v, want %v", lessonIDs(linked), want[:25])
	}
	if rest := getLessons(t, env, "?view=results&before="+linked.Older); !slices.Equal(lessonIDs(rest), want[25:]) {
		t.Errorf("after the linked lesson: %v, want %v", lessonIDs(rest), want[25:])
	}
	for _, id := range []string{"92", "30", "12345"} {
		if v := getLessons(t, env, "?view=results&lesson="+id); !slices.Equal(lessonIDs(v), want[:20]) {
			t.Errorf("lesson %s: %v, want the first page", id, lessonIDs(v))
		}
	}
	for _, q := range []string{"view=runs", "view=results&before=20", "view=results&before=0-4", "view=results&before=8-4", "view=results&before=1-x",
		"view=results&before=1-0", "view=results&before=1-4-4", "view=results&lesson=x", "view=decide&before=1-4", "before=1-4"} {
		if code := env.get(t, "/api/v1/lessons?"+q, nil); code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", q, code)
		}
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

// TestLessonsResult: a row has its result as the operator stored it. One that
// was not checked yet is not live, an open proposal has counts only when it
// names jobs, and counts that cannot be read are left out.
func TestLessonsResult(t *testing.T) {
	live := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	counts, err := json.Marshal(lessons.Counts{Unit: lessons.Issues, Before: lessons.Before{Tally: lessons.Tally{Cases: 37, Total: 475}, Days: 30},
		After: lessons.Tally{Cases: 2, Total: 47}, Expected: new(3.5), Needed: new(int64(0)),
		Weeks: []lessons.Week{{Week: "2026-12-07", Tally: lessons.Tally{Cases: 1, Total: 9}}}})
	if err != nil {
		t.Fatal(err)
	}
	counted := shopLesson(6, store.LessonAccepted)
	counted.Problem, counted.Jobs = "The lint job fails first.", []string{"lint"}
	counted.LessonResult = store.LessonResult{LandedAt: new(live.Add(-time.Hour)), LiveAt: &live, Verdict: "noChange", Counts: counts, FinalAt: new(live.Add(lessons.ResultFor))}
	unchecked := shopLesson(5, store.LessonAccepted)
	broken := shopLesson(4, store.LessonAccepted)
	broken.Verdict, broken.Counts = "tooEarly", json.RawMessage(`"x"`)
	withJobs := shopLesson(3, store.LessonOpen)
	withJobs.Jobs, withJobs.Counts = []string{"lint"}, counts
	rows := []store.Lesson{counted, unchecked, broken, withJobs, shopLesson(2, store.LessonOpen), shopLesson(1, store.LessonDismissed)}
	env := lessonsEnv(t, &fakeLessons{rows: rows})
	got := map[int64]LessonRow{}
	for _, view := range []string{"decide", "results"} {
		for _, r := range getLessons(t, env, "?view="+view).Rows {
			got[r.ID] = r
		}
	}
	const stored = `{"unit": "issues", "before": {"cases": 37, "total": 475, "days": 30}, "after": {"cases": 2, "total": 47},
		"expected": 3.5, "needed": 0, "weeks": [{"week": "2026-12-07", "cases": 1, "total": 9}]}`
	r := got[6]
	sameJSON(t, r.Counts, stored)
	if r.Problem != counted.Problem || !slices.Equal(r.Jobs, counted.Jobs) || r.Verdict != "noChange" || !r.Final ||
		!r.LandedAt.Equal(live.Add(-time.Hour)) || !r.LiveAt.Equal(live) || !r.Until.Equal(live.AddDate(0, 0, 90)) {
		t.Errorf("counted: %+v", r)
	}
	if r := got[5]; r.Verdict != "notLive" || r.Counts != nil || r.LiveAt != nil || r.Until != nil || r.Final {
		t.Errorf("unchecked: %+v", r)
	}
	if r := got[4]; r.Verdict != "tooEarly" || r.Counts != nil {
		t.Errorf("broken counts: %+v", r)
	}
	sameJSON(t, got[3].Counts, stored)
	if got[3].Verdict != "" || got[2].Counts != nil || got[2].Verdict != "" || got[1].Verdict != "" || len(got) != 6 {
		t.Errorf("without a verdict: %+v", got)
	}
}

// TestLessonsUndoAndMarked: a row has its undo issue, without the name of a
// project the caller may not see, and the marked evidence with links, read
// with one query.
func TestLessonsUndoAndMarked(t *testing.T) {
	undone := func(id int64, namespace, project string) store.Lesson {
		l := shopLesson(id, store.LessonAccepted)
		l.UndoIID, l.UndoURL, l.UndoNamespace, l.UndoProject = 9, "https://gitlab.example/x/-/issues/9", namespace, project
		return l
	}
	claimed := shopLesson(1, store.LessonAccepted)
	claimed.UndoBy, claimed.UndoAt = "ada", new(time.Now())
	fake := &fakeLessons{rows: []store.Lesson{undone(3, "team-a", "shop"), undone(2, "team-b", "billing"), claimed},
		marked: map[int64][]store.LessonEvidence{3: {{Ref: "E4", Kind: "finding", Text: "<b>again</b>", Milestones: []int64{5}, Issues: []int64{42}}}}}
	env := lessonsEnv(t, fake)
	rows := getLessons(t, env, "?view=results").Rows
	if len(rows) != 3 || len(fake.asked) != 1 || !slices.Equal(fake.asked[0], []int64{3, 2, 1}) {
		t.Fatalf("%d rows, marks asked for %v", len(rows), fake.asked)
	}
	issue := LessonIssue{IID: 9, WebURL: "https://gitlab.example/x/-/issues/9"}
	if got := rows[1].Undo; got == nil || *got != issue {
		t.Errorf("invisible project: undo %+v, want %+v", got, issue)
	}
	issue.Namespace, issue.Project = "team-a", "shop"
	if got := rows[0].Undo; got == nil || *got != issue {
		t.Errorf("undo %+v, want %+v", got, issue)
	}
	if rows[2].Undo != nil || rows[2].Marked != nil {
		t.Errorf("a claim: %+v", rows[2])
	}
	web := gitLabRef(get[aiv1.AgentProject](t, env, "shop")).WebURL
	sameJSON(t, rows[0].Marked, fmt.Sprintf(`[{"ref": "E4", "kind": "finding", "text": "<b>again</b>",
		"milestones": [{"iid": 5, "webURL": "%[1]s/-/milestones/5"}], "issues": [{"iid": 42, "webURL": "%[1]s/-/issues/42"}]}]`, web))
}

// TestLessonsChanged: a live lesson has what else changed until its end or
// now, with long titles cut on whole characters. One that is not live has
// none, also when an accept is only a claim.
func TestLessonsChanged(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	accepted := func(id int64, liveDays int) store.Lesson {
		l := shopLesson(id, store.LessonAccepted)
		if liveDays > 0 {
			l.LiveAt = new(now.AddDate(0, 0, -liveDays))
		}
		return l
	}
	final := accepted(4, 200)
	final.FinalAt = new(final.LiveAt.AddDate(0, 0, 30))
	operator := accepted(3, 10)
	operator.Target, operator.Files = "operator", []string{"prompt:spec"}
	fake := &fakeLessons{rows: []store.Lesson{final, operator, accepted(2, 100), accepted(1, 0)}, changes: map[int64]store.LessonChanges{
		3: {More: 4, Items: []store.LessonChange{{Kind: "lesson", At: now, LessonID: 9, Title: strings.Repeat("ü", 81)},
			{Kind: "prompt", At: now, Role: "plan"}, {Kind: "model", At: now, Role: "implement", Model: "claude-opus-5-6"}}}}}
	rows := getLessons(t, lessonsEnv(t, fake), "?view=results").Rows
	at := now.Format(time.RFC3339)
	sameJSON(t, rows[1].Changed, `{"more": 4, "items": [{"kind": "lesson", "at": "`+at+`", "lessonID": 9, "title": "`+strings.Repeat("ü", 79)+`…"},
		{"kind": "prompt", "at": "`+at+`", "role": "plan"}, {"kind": "model", "at": "`+at+`", "role": "implement", "model": "claude-opus-5-6"}]}`)
	sameJSON(t, rows[0].Changed, `{"more": 0, "items": []}`)
	if rows[3].Changed != nil || len(fake.spans) != 3 {
		t.Fatalf("not live: %+v, asked for %+v", rows[3].Changed, fake.spans)
	}
	if s := fake.spans; !s[0].End.Equal(*final.FinalAt) || s[1].End.Before(now) || !s[2].End.Equal(now.AddDate(0, 0, -10)) ||
		!slices.Equal(s[1].Prompts, []string{"spec"}) || s[0].Prompts != nil || s[0].Project != shopKey[0] {
		t.Errorf("spans %+v", s)
	}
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
	fake := &fakeLessons{costs: map[store.ProjectKey]float64{}}
	env := lessonsEnv(t, fake)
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
	if p := project(); !p.CanAct || !p.CanRun || !p.Running || !p.LastRun.Equal(&last) || !p.NextRun.Equal(&next) || p.LastOutcome != "2 proposals" || p.LastCostUSD != nil {
		t.Errorf("owner: %+v", p)
	}
	fake.costs[shopKey[0]] = 1.25
	if p := project(); p.LastCostUSD == nil || *p.LastCostUSD != 1.25 || len(fake.runs) != 1 || !fake.runs[shopKey[0]].Equal(last.Time) {
		t.Errorf("cost of the last run: %+v, asked for %v", p, fake.runs)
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
