package store_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/research/storetest"
)

var (
	shop = store.ProjectKey{Namespace: "team-a", Name: "shop"}
	blog = store.ProjectKey{Namespace: "team-a", Name: "blog"}
	// lessonNow is whole seconds, as Postgres keeps microseconds only.
	lessonNow = time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
)

func lesson(p store.ProjectKey, title string, at time.Time) store.Lesson {
	return store.Lesson{Namespace: p.Namespace, Project: p.Name, Run: "run-1", CreatedAt: at, Title: title, Target: "repo",
		Change: "Run gofmt.", Metric: "fixCallsPerIssue", ExpiresAt: at.Add(365 * 24 * time.Hour)}
}

// addLessons inserts a proposal per title, created at at, and returns their
// IDs by title.
func addLessons(t *testing.T, s *store.Store, p store.ProjectKey, at time.Time, titles ...string) map[string]int64 {
	t.Helper()
	var ls []store.Lesson
	for _, title := range titles {
		ls = append(ls, lesson(p, title, at))
	}
	if n, err := s.InsertLessons(t.Context(), ls); err != nil || n != int64(len(ls)) {
		t.Fatalf("InsertLessons = %d, %v, want %d", n, err, len(ls))
	}
	open, err := s.OpenLessons(t.Context(), []store.ProjectKey{p})
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]int64{}
	for _, l := range open {
		ids[l.Title] = l.ID
	}
	return ids
}

func getLesson(t *testing.T, s *store.Store, p store.ProjectKey, id int64) store.Lesson {
	t.Helper()
	l, err := s.GetLesson(t.Context(), p, id)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func wantErr(t *testing.T, what string, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Errorf("%s = %v, want %v", what, got, want)
	}
}

func titles(ls []store.Lesson) []string {
	var out []string
	for _, l := range ls {
		out = append(out, l.Title)
	}
	return out
}

// lessonEvents are the kinds of the stored lesson events, by key.
func lessonEvents(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, r := range storetest.Rows(t, `SELECT kind || ' ' || summary FROM history_events WHERE key LIKE 'lesson/%' ORDER BY id`) {
		out = append(out, r[0])
	}
	return out
}

func TestInsertLessons(t *testing.T) {
	s := storetest.New(t)
	ctx := t.Context()
	if n, err := s.InsertLessons(ctx, nil); n != 0 || err != nil {
		t.Errorf("InsertLessons(nil) = %d, %v", n, err)
	}
	full := lesson(shop, "Full", lessonNow)
	full.Files, full.Why = []string{"CLAUDE.md", "docs/a.md"}, "It keeps failing."
	full.Evidence = []store.LessonEvidence{{Ref: "E1", Kind: "finding", Text: `"quoted"`, Milestones: []int64{1, 2, 3}, Issues: []int64{7}}}
	full.Problem, full.Jobs = "Merge requests fail on formatting.", []string{"lint", "web:check"}
	bare := lesson(shop, "Bare", lessonNow)
	if n, err := s.InsertLessons(ctx, []store.Lesson{full, bare}); err != nil || n != 2 {
		t.Fatalf("InsertLessons = %d, %v, want 2", n, err)
	}
	// The run stored again writes only what is new, and no second event.
	changed := full
	changed.Change = "something else"
	other := full
	other.Run = "run-2"
	if n, err := s.InsertLessons(ctx, []store.Lesson{changed, bare, other}); err != nil || n != 1 {
		t.Fatalf("InsertLessons again = %d, %v, want 1", n, err)
	}
	open, err := s.OpenLessons(ctx, []store.ProjectKey{shop})
	if err != nil || !slices.Equal(titles(open), []string{"Full", "Bare", "Full"}) {
		t.Fatalf("OpenLessons = %v, %v", titles(open), err)
	}
	got := open[2]
	want := full
	want.ID, want.State, want.CreatedAt, want.ExpiresAt = got.ID, store.LessonOpen, got.CreatedAt, got.ExpiresAt
	if !reflect.DeepEqual(got, want) || !got.CreatedAt.Equal(full.CreatedAt) || !got.ExpiresAt.Equal(full.ExpiresAt) {
		t.Errorf("stored = %+v, want %+v", got, want)
	}
	if ev := lessonEvents(t); !slices.Equal(ev, []string{"lesson.proposed Full", "lesson.proposed Bare", "lesson.proposed Full"}) {
		t.Errorf("events = %v", ev)
	}
	evs, err := s.Stream(ctx, store.StreamQuery{Projects: []store.ProjectKey{shop}, Kinds: []string{store.KindLessonProposed}})
	if err != nil || len(evs) != 3 {
		t.Fatalf("Stream = %d events, %v", len(evs), err)
	}
	e := evs[2]
	if e.Key != fmt.Sprintf("lesson/%d/proposed", got.ID) || !e.At.Equal(full.CreatedAt) || !e.ExpiresAt.Equal(full.ExpiresAt) ||
		!reflect.DeepEqual(e.Data, map[string]any{"lessonID": float64(got.ID), "target": "repo"}) {
		t.Errorf("event = %+v", e)
	}
}

func TestLessonDecisions(t *testing.T) {
	s := storetest.New(t)
	ctx := t.Context()
	ids := addLessons(t, s, shop, lessonNow, "a", "d")
	a, d := ids["a"], ids["d"]
	issue := store.LessonIssue{URL: "https://gitlab.example/x/-/issues/9", Project: store.ProjectKey{Namespace: "ops", Name: "operator"}, IID: 9}

	wantErr(t, "issue of an open one", s.SetLessonIssue(ctx, shop, a, issue), store.ErrLessonDecided)
	_, err := s.AcceptLesson(ctx, blog, a, "ada", nil, lessonNow)
	wantErr(t, "accept in another project", err, store.ErrNotFound)
	wantErr(t, "dismiss in another project", s.DismissLesson(ctx, blog, a, "ada", "", lessonNow), store.ErrNotFound)

	claim, err := s.AcceptLesson(ctx, shop, a, "ada", json.RawMessage(`{"value": 1.5}`), lessonNow)
	if err != nil || claim.State != store.LessonAccepted || claim.DecidedBy != "ada" || !claim.DecidedAt.Equal(lessonNow) ||
		string(claim.Baseline) != `{"value": 1.5}` {
		t.Fatalf("AcceptLesson = %+v, %v", claim, err)
	}
	_, err = s.AcceptLesson(ctx, shop, a, "bob", nil, lessonNow.Add(time.Minute))
	wantErr(t, "accept within a minute", err, store.ErrLessonDecided)
	wantErr(t, "dismiss a claim", s.DismissLesson(ctx, shop, a, "bob", "", lessonNow), store.ErrLessonDecided)

	// Given back, it is as before; accepted again, a second claim after more
	// than a minute takes over, which the first can no longer give back.
	if err := s.ReopenLesson(ctx, claim); err != nil {
		t.Fatal(err)
	}
	if l := getLesson(t, s, shop, a); l.State != store.LessonOpen || l.DecidedBy != "" || l.DecidedAt != nil || l.Baseline != nil {
		t.Errorf("reopened = %+v", l)
	}
	if claim, err = s.AcceptLesson(ctx, shop, a, "ada", nil, lessonNow); err != nil || claim.Baseline != nil {
		t.Fatalf("AcceptLesson after reopen = %+v, %v", claim, err)
	}
	second, err := s.AcceptLesson(ctx, shop, a, "bob", nil, lessonNow.Add(61*time.Second))
	if err != nil || second.DecidedBy != "bob" {
		t.Fatalf("repeated accept = %+v, %v", second, err)
	}
	wantErr(t, "reopen a claim taken over", s.ReopenLesson(ctx, claim), store.ErrLessonDecided)

	if err := s.SetLessonIssue(ctx, shop, a, issue); err != nil {
		t.Fatal(err)
	}
	if l := getLesson(t, s, shop, a); l.IssueURL != issue.URL || l.IssueNamespace != "ops" || l.IssueProject != "operator" || l.IssueIID != 9 {
		t.Errorf("with issue = %+v", l)
	}
	wantErr(t, "second issue", s.SetLessonIssue(ctx, shop, a, issue), store.ErrLessonDecided)
	wantErr(t, "reopen with an issue", s.ReopenLesson(ctx, second), store.ErrLessonDecided)
	_, err = s.AcceptLesson(ctx, shop, a, "ada", nil, lessonNow.Add(time.Hour))
	wantErr(t, "accept with an issue", err, store.ErrLessonDecided)

	if err := s.DismissLesson(ctx, shop, d, "ada", "not worth it", lessonNow); err != nil {
		t.Fatal(err)
	}
	if l := getLesson(t, s, shop, d); l.State != store.LessonDismissed || l.DecidedBy != "ada" || l.Reason != "not worth it" || !l.DecidedAt.Equal(lessonNow) {
		t.Errorf("dismissed = %+v", l)
	}
	wantErr(t, "dismiss twice", s.DismissLesson(ctx, shop, d, "bob", "", lessonNow), store.ErrLessonDecided)
	_, err = s.AcceptLesson(ctx, shop, d, "bob", nil, lessonNow.Add(time.Hour))
	wantErr(t, "accept a dismissed one", err, store.ErrLessonDecided)
}

// TestAcceptLessonConcurrently: of concurrent accepts, of an open proposal
// and of a stale claim, exactly one wins.
func TestAcceptLessonConcurrently(t *testing.T) {
	s := storetest.New(t)
	id := addLessons(t, s, shop, lessonNow, "a")["a"]
	for round := range 2 {
		now := lessonNow.Add(time.Duration(round) * time.Hour)
		errs := make([]error, 8)
		var wg sync.WaitGroup
		for i := range errs {
			wg.Go(func() { _, errs[i] = s.AcceptLesson(t.Context(), shop, id, fmt.Sprint(i), nil, now) })
		}
		wg.Wait()
		won := 0
		for _, err := range errs {
			if err == nil {
				won++
			} else {
				wantErr(t, "losing accept", err, store.ErrLessonDecided)
			}
		}
		if won != 1 {
			t.Errorf("round %d: %d accepts won, want 1", round, won)
		}
	}
}

// gotWorse accepts the shop's proposal id with an issue and gives it the
// verdict that allows an undo.
func gotWorse(t *testing.T, s *store.Store, id int64) {
	t.Helper()
	if _, err := s.AcceptLesson(t.Context(), shop, id, "ada", nil, lessonNow); err != nil {
		t.Fatal(err)
	}
	if err := s.SetLessonIssue(t.Context(), shop, id, store.LessonIssue{URL: "https://gitlab.example/i/1", Project: shop, IID: 1}); err != nil {
		t.Fatal(err)
	}
	setVerdict(t, s, id, "gotWorse")
}

func setVerdict(t *testing.T, s *store.Store, id int64, verdict string) {
	t.Helper()
	if err := s.SaveLessonResult(t.Context(), shop, id, store.LessonResult{Verdict: verdict}); err != nil {
		t.Fatal(err)
	}
}

func TestLessonUndo(t *testing.T) {
	s := storetest.New(t)
	ctx := t.Context()
	id := addLessons(t, s, shop, lessonNow, "a")["a"]
	issue := store.LessonIssue{URL: "https://gitlab.example/i/9", Project: store.ProjectKey{Namespace: "ops", Name: "operator"}, IID: 9}
	refused := func(what string, p store.ProjectKey, now time.Time, want error) {
		t.Helper()
		_, err := s.ClaimLessonUndo(ctx, p, id, "bob", now)
		wantErr(t, what, err, want)
	}
	refused("an open proposal", shop, lessonNow, store.ErrLessonNotWorse)
	gotWorse(t, s, id)
	refused("another project's", blog, lessonNow, store.ErrNotFound)
	for _, v := range []string{"", "notLive", "tooEarly", "helped", "noChange"} {
		setVerdict(t, s, id, v)
		refused("verdict "+v, shop, lessonNow, store.ErrLessonNotWorse)
	}
	setVerdict(t, s, id, "gotWorse")
	wantErr(t, "issue without a claim", s.SetLessonUndo(ctx, shop, id, issue), store.ErrLessonUndone)

	before := getLesson(t, s, shop, id)
	claim, err := s.ClaimLessonUndo(ctx, shop, id, "ada", lessonNow)
	if err != nil || claim.UndoBy != "ada" || claim.UndoAt == nil || !claim.UndoAt.Equal(lessonNow) {
		t.Fatalf("claim = %+v, %v", claim, err)
	}
	refused("a claim within a minute", shop, lessonNow.Add(time.Minute), store.ErrLessonUndone)
	if err := s.ReleaseLessonUndo(ctx, claim); err != nil {
		t.Fatal(err)
	}
	if got := getLesson(t, s, shop, id); !reflect.DeepEqual(got, before) {
		t.Errorf("released = %+v, want %+v", got, before)
	}
	// A claim older than a minute is taken over, and the first one can no
	// longer give it back.
	if claim, err = s.ClaimLessonUndo(ctx, shop, id, "ada", lessonNow); err != nil {
		t.Fatal(err)
	}
	second, err := s.ClaimLessonUndo(ctx, shop, id, "bob", lessonNow.Add(61*time.Second))
	if err != nil || second.UndoBy != "bob" {
		t.Fatalf("second claim = %+v, %v", second, err)
	}
	wantErr(t, "release a claim taken over", s.ReleaseLessonUndo(ctx, claim), store.ErrLessonUndone)

	// The issue exists, so a verdict that changed since does not matter.
	setVerdict(t, s, id, "noChange")
	if err := s.SetLessonUndo(ctx, shop, id, issue); err != nil {
		t.Fatal(err)
	}
	if l := getLesson(t, s, shop, id); l.UndoURL != issue.URL || l.UndoNamespace != "ops" || l.UndoProject != "operator" || l.UndoIID != 9 || l.IssueIID != 1 {
		t.Errorf("with its undo issue = %+v", l)
	}
	refused("with an undo issue", shop, lessonNow.Add(time.Hour), store.ErrLessonUndone)
	wantErr(t, "second undo issue", s.SetLessonUndo(ctx, shop, id, issue), store.ErrLessonUndone)
	wantErr(t, "release with an undo issue", s.ReleaseLessonUndo(ctx, second), store.ErrLessonUndone)
}

// TestClaimLessonUndoConcurrently: of concurrent undos exactly one wins.
func TestClaimLessonUndoConcurrently(t *testing.T) {
	s := storetest.New(t)
	id := addLessons(t, s, shop, lessonNow, "a")["a"]
	gotWorse(t, s, id)
	errs := make([]error, 8)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Go(func() { _, errs[i] = s.ClaimLessonUndo(t.Context(), shop, id, fmt.Sprint(i), lessonNow) })
	}
	wg.Wait()
	won := 0
	for _, err := range errs {
		if err == nil {
			won++
		} else {
			wantErr(t, "losing undo", err, store.ErrLessonUndone)
		}
	}
	if won != 1 {
		t.Errorf("%d undos won, want 1", won)
	}
}

func TestSettleLessons(t *testing.T) {
	s := storetest.New(t)
	ctx := t.Context()
	day := 24 * time.Hour
	old := addLessons(t, s, shop, lessonNow.Add(-30*day), "day30")["day30"]
	ids := addLessons(t, s, shop, lessonNow.Add(-29*day), "day29", "accepted", "dismissed")
	foreign := addLessons(t, s, blog, lessonNow.Add(-40*day), "foreign")["foreign"]
	exec(t, s.Pool(), "DELETE FROM history_events") // the proposed ones
	if _, err := s.AcceptLesson(ctx, shop, ids["accepted"], "ada", nil, lessonNow.Add(-2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := s.DismissLesson(ctx, shop, ids["dismissed"], "bob", "no", lessonNow.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	settle := func(want int64) {
		t.Helper()
		if n, err := s.SettleLessons(ctx, shop, lessonNow, lessonNow.Add(day)); err != nil || n != want {
			t.Fatalf("SettleLessons = %d, %v, want %d", n, err, want)
		}
	}
	settle(2) // not the accepted one, which has no issue yet
	settle(0)
	if err := s.SetLessonIssue(ctx, shop, ids["accepted"], store.LessonIssue{URL: "https://gitlab.example/i/1", Project: shop, IID: 1}); err != nil {
		t.Fatal(err)
	}
	settle(1)
	settle(0)
	if ev := lessonEvents(t); !slices.Equal(ev, []string{"lesson.dismissed dismissed", "lesson.expired day30", "lesson.accepted accepted"}) {
		t.Errorf("events = %v", ev)
	}
	for id, want := range map[int64]string{old: store.LessonExpired, ids["day29"]: store.LessonOpen} {
		if l := getLesson(t, s, shop, id); l.State != want {
			t.Errorf("%s is %s, want %s", l.Title, l.State, want)
		}
	}
	if l := getLesson(t, s, blog, foreign); l.State != store.LessonOpen {
		t.Errorf("another project's proposal is %s, want open", l.State)
	}
	_, err := s.AcceptLesson(ctx, shop, old, "ada", nil, lessonNow)
	wantErr(t, "accept an expired one", err, store.ErrLessonDecided)

	evs, err := s.Stream(ctx, store.StreamQuery{Projects: []store.ProjectKey{shop}})
	if err != nil || len(evs) != 3 {
		t.Fatalf("Stream = %d events, %v", len(evs), err)
	}
	base := func(title string, more map[string]any) map[string]any {
		id := ids[title]
		if title == "day30" {
			id = old
		}
		m := map[string]any{"lessonID": float64(id), "target": "repo"}
		for k, v := range more {
			m[k] = v
		}
		return m
	}
	for i, want := range []struct {
		title, actor string
		at           time.Time
		more         map[string]any
	}{
		{"day30", "", lessonNow, nil},
		{"dismissed", "bob", lessonNow.Add(-time.Hour), map[string]any{"by": "bob", "reason": "no"}},
		{"accepted", "ada", lessonNow.Add(-2 * time.Hour), map[string]any{"by": "ada", "issueURL": "https://gitlab.example/i/1"}},
	} {
		e := evs[i]
		if e.Summary != want.title || e.Actor != want.actor || !e.At.Equal(want.at) || !e.ExpiresAt.Equal(lessonNow.Add(day)) ||
			!reflect.DeepEqual(e.Data, base(want.title, want.more)) {
			t.Errorf("event %d = %+v, want %+v", i, e, want)
		}
	}
}

func TestLessonLists(t *testing.T) {
	s := storetest.New(t)
	ctx := t.Context()
	both := []store.ProjectKey{shop, blog}
	var all []string
	for i := range 23 {
		all = append(all, fmt.Sprintf("t%02d", i))
	}
	for _, id := range addLessons(t, s, shop, lessonNow, all...) {
		if err := s.DismissLesson(ctx, shop, id, "ada", "", lessonNow); err != nil {
			t.Fatal(err)
		}
	}
	addLessons(t, s, shop, lessonNow, "open")
	addLessons(t, s, blog, lessonNow, "blog open")
	slices.Reverse(all)

	first, err := s.DecidedLessons(ctx, both, 0, 0)
	if err != nil || !slices.Equal(titles(first), all[:20]) {
		t.Fatalf("first page = %v, %v", titles(first), err)
	}
	rest, err := s.DecidedLessons(ctx, both, first[19].ID, 1000)
	if err != nil || !slices.Equal(titles(rest), all[20:]) {
		t.Errorf("second page = %v, %v", titles(rest), err)
	}
	for _, c := range []struct {
		projects []store.ProjectKey
		want     []string
	}{{both, []string{"blog open", "open"}}, {[]store.ProjectKey{blog}, []string{"blog open"}}, {nil, nil}} {
		if got, err := s.OpenLessons(ctx, c.projects); err != nil || !slices.Equal(titles(got), c.want) {
			t.Errorf("OpenLessons(%v) = %v, %v, want %v", c.projects, titles(got), err, c.want)
		}
	}
	if got, err := s.DecidedLessons(ctx, []store.ProjectKey{blog}, 0, 5); err != nil || len(got) != 0 {
		t.Errorf("DecidedLessons of blog = %v, %v", titles(got), err)
	}
}

func TestPastLessonTitles(t *testing.T) {
	s := storetest.New(t)
	ctx := t.Context()
	since := lessonNow.Add(-90 * 24 * time.Hour)
	addLessons(t, s, shop, since.Add(-time.Second), "too old")
	ids := addLessons(t, s, shop, since, "expired", "accepted", "dismissed", "open")
	addLessons(t, s, blog, lessonNow, "foreign")
	again := lesson(shop, "expired", lessonNow)
	again.Run = "run-2"
	if _, err := s.InsertLessons(ctx, []store.Lesson{again}); err != nil {
		t.Fatal(err)
	}
	for title, id := range ids {
		if title != "open" && title != "too old" {
			exec(t, s.Pool(), "UPDATE lesson_proposals SET state = $1 WHERE id = $2", title, id)
		}
	}
	got, err := s.PastLessonTitles(ctx, shop, since)
	if want := []string{"expired", "open", "dismissed", "accepted"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("PastLessonTitles = %v, %v, want %v", got, err, want)
	}
}

func TestDeleteExpiredLessons(t *testing.T) {
	s := storetest.New(t)
	addLessons(t, s, shop, lessonNow.Add(-366*24*time.Hour), "old")
	addLessons(t, s, shop, lessonNow, "kept")
	if n, err := s.DeleteExpiredLessons(t.Context(), lessonNow); err != nil || n != 1 {
		t.Fatalf("DeleteExpiredLessons = %d, %v, want 1", n, err)
	}
	if open, err := s.OpenLessons(t.Context(), []store.ProjectKey{shop}); err != nil || !slices.Equal(titles(open), []string{"kept"}) {
		t.Errorf("left = %v, %v", titles(open), err)
	}
}

// TestLessonResultsMigration: a proposal from before the migration gets the
// names of the CI jobs it cites, one without CI job evidence gets none.
func TestLessonResultsMigration(t *testing.T) {
	s := storetest.New(t)
	exec(t, s.Pool(), "DROP TABLE lesson_milestones, lesson_proposals")
	exec(t, s.Pool(), "DELETE FROM schema_migrations WHERE version IN (20261223092916, 20261228173258, 20261228195910, 20261228205538)")
	old := embeddedPlus(t, nil)
	delete(old, "migrations/20261228173258_lesson_results.sql")
	delete(old, "migrations/20261228195910_lesson_milestones.sql")
	delete(old, "migrations/20261228205538_lesson_undo.sql")
	if err := s.MigrateFS(t.Context(), old, store.Grants{}); err != nil {
		t.Fatal(err)
	}
	for title, evidence := range map[string]string{
		"jobs": `[{"ref": "E2", "kind": "ciJob", "text": "web:check"}, {"ref": "E1", "kind": "finding", "text": "lint"},
			{"ref": "E5", "kind": "ciJob", "text": "check"}, {"ref": "E9", "kind": "ciJob", "text": "Web:Check"}]`,
		"no jobs":     `[{"ref": "E1", "kind": "finding", "text": "lint"}]`,
		"no evidence": `[]`,
	} {
		exec(t, s.Pool(), `INSERT INTO lesson_proposals (namespace, project, run, created_at, title, target, change, evidence, metric, expires_at)
			VALUES ('team-a', 'shop', 'run-1', now(), $1, 'repo', 'x', $2, 'fixCallsPerIssue', now())`, title, evidence)
	}
	if err := s.Migrate(t.Context(), store.Grants{}); err != nil {
		t.Fatal(err)
	}
	open, err := s.OpenLessons(t.Context(), []store.ProjectKey{shop})
	if err != nil || len(open) != 3 {
		t.Fatalf("OpenLessons = %v, %v", titles(open), err)
	}
	for _, l := range open {
		want := []string{}
		if l.Title == "jobs" {
			want = []string{"web:check", "check"}
		}
		if !reflect.DeepEqual(l.Jobs, want) || l.Problem != "" || l.Metric != "fixCallsPerIssue" {
			t.Errorf("%s: jobs %q, problem %q, metric %q, want jobs %q", l.Title, l.Jobs, l.Problem, l.Metric, want)
		}
	}
	// The new default: a proposal needs no metric any more.
	exec(t, s.Pool(), `INSERT INTO lesson_proposals (namespace, project, run, created_at, title, target, change, expires_at)
		VALUES ('team-a', 'shop', 'run-2', now(), 'new', 'repo', 'x', now())`)
}

// TestLessonGrants: the Desk's login decides proposals through the store,
// and can change nothing else; a research writer has no right at all.
func TestLessonGrants(t *testing.T) {
	s := storetest.New(t)
	ctx := t.Context()
	suffix := randomHex(t)
	readerRole, writerRole := "r_"+suffix, "agents.research_writer_"+suffix
	reader, writer := storetest.Role(t, readerRole), storetest.Role(t, writerRole)
	if err := s.Migrate(ctx, store.Grants{Reader: readerRole, Writers: []string{writerRole}}); err != nil {
		t.Fatal(err)
	}
	ids := addLessons(t, s, shop, lessonNow, "a", "d")

	claim, err := reader.AcceptLesson(ctx, shop, ids["a"], "ada", json.RawMessage(`{}`), lessonNow)
	if err != nil {
		t.Fatal(err)
	}
	if err := reader.ReopenLesson(ctx, claim); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.AcceptLesson(ctx, shop, ids["a"], "ada", nil, lessonNow); err != nil {
		t.Fatal(err)
	}
	if err := reader.SetLessonIssue(ctx, shop, ids["a"], store.LessonIssue{URL: "https://gitlab.example/i/1", Project: shop, IID: 1}); err != nil {
		t.Fatal(err)
	}
	if err := reader.DismissLesson(ctx, shop, ids["d"], "ada", "no", lessonNow); err != nil {
		t.Fatal(err)
	}
	setVerdict(t, s, ids["a"], "gotWorse")
	if claim, err = reader.ClaimLessonUndo(ctx, shop, ids["a"], "ada", lessonNow); err != nil {
		t.Fatal(err)
	}
	if err := reader.ReleaseLessonUndo(ctx, claim); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.ClaimLessonUndo(ctx, shop, ids["a"], "ada", lessonNow); err != nil {
		t.Fatal(err)
	}
	if err := reader.SetLessonUndo(ctx, shop, ids["a"], store.LessonIssue{URL: "https://gitlab.example/i/2", Project: shop, IID: 2}); err != nil {
		t.Fatal(err)
	}

	for _, col := range []string{"id", "namespace", "project", "run", "created_at", "title", "target", "files", "change", "why",
		"evidence", "metric", "expires_at", "problem", "jobs", "landed_at", "live_at", "checked_at", "final_at", "verdict", "counts"} {
		mustFail(t, reader.Pool(), "reader changes "+col, "UPDATE lesson_proposals SET "+col+" = "+col)
	}
	mustFail(t, reader.Pool(), "reader inserts", insertLesson)
	mustFail(t, reader.Pool(), "reader deletes", "DELETE FROM lesson_proposals")
	for _, stmt := range []string{"SELECT * FROM lesson_proposals", insertLesson, "UPDATE lesson_proposals SET state = 'open'",
		"DELETE FROM lesson_proposals"} {
		mustFail(t, writer.Pool(), "writer", stmt)
	}
}
