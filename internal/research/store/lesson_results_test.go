package store_test

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/research/storetest"
)

func TestBuiltInPrompts(t *testing.T) {
	s := storetest.New(t)
	ctx := t.Context()
	at := func(h int) time.Time { return lessonNow.Add(time.Duration(h) * time.Hour) }
	for h, spec := range []string{"A", "A", "B", "B", "A"} {
		if err := s.RecordBuiltInPrompts(ctx, map[string]string{"spec": spec, "plan": "P"}, at(h)); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	for _, r := range storetest.Rows(t, `SELECT role, hash FROM builtin_prompts ORDER BY role, since`) {
		got = append(got, r[0]+" "+r[1])
	}
	if want := []string{"plan P", "spec A", "spec B", "spec A"}; !slices.Equal(got, want) {
		t.Fatalf("rows %q, want %q", got, want)
	}
	for name, c := range map[string]struct {
		roles []string
		after time.Time
		want  *time.Time
	}{
		"before the first row": {[]string{"spec"}, at(-1), new(at(0))},
		"at a change":          {[]string{"spec"}, at(0), new(at(2))},
		"the last change":      {[]string{"spec"}, at(3), new(at(4))},
		"one of two roles":     {[]string{"plan", "spec"}, at(1), new(at(2))},
		"no change since":      {[]string{"spec"}, at(4), nil},
		"another role":         {[]string{"plan"}, at(0), nil},
		"no role":              {nil, at(-1), nil},
	} {
		got, err := s.PromptChangedAfter(ctx, c.roles, c.after)
		if err != nil || (got == nil) != (c.want == nil) || got != nil && !got.Equal(*c.want) {
			t.Errorf("%s: %v, %v, want %v", name, got, err, c.want)
		}
	}
}

func TestDueLessons(t *testing.T) {
	s := storetest.New(t)
	ctx := t.Context()
	ids := addLessons(t, s, shop, lessonNow, "accepted", "claimed", "dismissed", "expired", "open", "open with jobs", "final", "fresh", "old")
	addLessons(t, s, blog, lessonNow, "foreign")
	set := func(title, sql string, args ...any) {
		exec(t, s.Pool(), "UPDATE lesson_proposals SET "+sql+" WHERE id = $1", append([]any{ids[title]}, args...)...)
	}
	exec(t, s.Pool(), `UPDATE lesson_proposals SET state = 'accepted', issue_url = 'https://gitlab.example/i/1', jobs = '{web}'`)
	set("claimed", "issue_url = ''")
	set("dismissed", "state = 'dismissed'")
	set("expired", "state = 'expired'")
	set("open", "state = 'open', jobs = '{}'")
	set("open with jobs", "state = 'open'")
	set("final", "final_at = $2", lessonNow)
	set("fresh", "checked_at = $2", lessonNow.Add(-time.Hour+time.Second))
	set("old", "checked_at = $2", lessonNow.Add(-time.Hour))
	due, err := s.DueLessons(ctx, shop, lessonNow)
	if want := []string{"accepted", "open with jobs", "old"}; err != nil || !slices.Equal(titles(due), want) {
		t.Fatalf("due %q, %v, want %q", titles(due), err, want)
	}
}

func TestSaveLessonResult(t *testing.T) {
	s := storetest.New(t)
	ctx := t.Context()
	id := addLessons(t, s, shop, lessonNow, "a")["a"]
	check := func(what string, want store.LessonResult) {
		t.Helper()
		got := getLesson(t, s, shop, id).LessonResult
		for _, at := range []*time.Time{got.LandedAt, got.LiveAt, got.CheckedAt, got.FinalAt} {
			if at != nil {
				*at = at.UTC()
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: %+v, want %+v", what, got, want)
		}
	}
	save := func(p store.ProjectKey, r store.LessonResult) {
		t.Helper()
		if err := s.SaveLessonResult(ctx, p, id, r); err != nil {
			t.Fatal(err)
		}
	}
	check("a new proposal", store.LessonResult{})
	first := store.LessonResult{Verdict: "notLive", CheckedAt: new(lessonNow)}
	save(shop, first)
	check("first check", first)
	final := store.LessonResult{LandedAt: new(lessonNow), LiveAt: new(lessonNow), Verdict: "helped", Counts: json.RawMessage(`{"unit": "issues"}`),
		CheckedAt: new(lessonNow.Add(time.Hour)), FinalAt: new(lessonNow.Add(time.Hour))}
	save(blog, final)
	check("another project's", first)
	save(shop, final)
	check("final", final)
	save(shop, first)
	check("after the end", final)
}

// TestLessonResultGrants: the Desk's login reads the built-in prompts, and
// changes neither them nor a result.
func TestLessonResultGrants(t *testing.T) {
	owner := storetest.New(t)
	id := addLessons(t, owner, shop, lessonNow, "a")["a"]
	reader := asReader(t, owner)
	if _, err := reader.PromptChangedAfter(t.Context(), []string{"spec"}, lessonNow); err != nil {
		t.Fatal(err)
	}
	if err := reader.RecordBuiltInPrompts(t.Context(), map[string]string{"spec": "A"}, lessonNow); err == nil {
		t.Error("the reader recorded a prompt")
	}
	if err := reader.SaveLessonResult(t.Context(), shop, id, store.LessonResult{Verdict: "helped"}); err == nil {
		t.Error("the reader saved a result")
	}
}

// lessonFixture collects the events and calls of a test; every row expires in a
// day unless its test says otherwise.
type lessonFixture struct {
	events []store.Event
	calls  []store.Call
	exp    time.Time
}

func (f *lessonFixture) event(p store.ProjectKey, ms, issue, mr int64, kind string, at time.Time) *store.Event {
	f.events = append(f.events, store.Event{Key: fmt.Sprintf("e/%d", len(f.events)), At: at, Namespace: p.Namespace, Project: p.Name,
		MilestoneIID: ms, IssueIID: issue, MergeRequestIID: mr, Task: "t", Kind: kind, ExpiresAt: f.exp})
	return &f.events[len(f.events)-1]
}

// call adds a call; a negative cost is an unknown one.
func (f *lessonFixture) call(p store.ProjectKey, issue int64, kind string, at time.Time, cost float64, lines int64) {
	c := store.Call{Key: fmt.Sprintf("c/%d", len(f.calls)), At: at, Namespace: p.Namespace, Project: p.Name, IssueIID: issue, Task: "t",
		Run: 1, Seq: int64(len(f.calls)), Kind: kind, Role: kind, Engine: "claude", CostSource: "unknown",
		LinesAdded: lines - lines/4, LinesDeleted: lines / 4, ExpiresAt: f.exp}
	if cost >= 0 {
		c.CostUSD, c.CostSource = &cost, "reported"
	}
	f.calls = append(f.calls, c)
}

func (f *lessonFixture) insert(t *testing.T, s *store.Store) {
	t.Helper()
	if _, err := s.InsertEvents(t.Context(), f.events); err != nil {
		t.Fatal(err)
	}
	if _, err := s.InsertCalls(t.Context(), f.calls); err != nil {
		t.Fatal(err)
	}
}

func TestLessonLanded(t *testing.T) {
	owner := storetest.New(t)
	s := asReader(t, owner)
	now := time.Now().UTC().Truncate(time.Second)
	at := func(h int) time.Time { return now.Add(time.Duration(h) * time.Hour) }
	f := &lessonFixture{exp: now.Add(24 * time.Hour)}
	// #1: the first merged event wins, also over an earlier close.
	f.event(shop, 0, 1, 10, "closed", at(-9))
	f.event(shop, 0, 1, 10, "merged", at(-7))
	f.event(shop, 0, 1, 10, "merged", at(-5))
	// #2: merged by hand, closed with its merge request.
	f.event(shop, 0, 2, 0, "closed", at(-8))
	f.event(shop, 0, 2, 11, "closed", at(-6))
	// #3: closed without one. #4: not closed. #5: another project's.
	f.event(shop, 0, 3, 0, "closed", at(-6))
	f.event(shop, 0, 4, 12, "ci", at(-6))
	f.event(blog, 0, 5, 13, "merged", at(-6))
	f.event(shop, 0, 6, 14, "merged", at(-6)).ExpiresAt = at(-1)
	f.insert(t, owner)
	for issue, want := range map[int64]int{1: -7, 2: -6, 3: 0, 4: 0, 5: 0, 6: 0} {
		got, err := s.LessonLanded(t.Context(), shop, issue, now)
		if err != nil {
			t.Fatal(err)
		}
		if want == 0 && got != nil || want != 0 && (got == nil || !got.Equal(at(want))) {
			t.Errorf("#%d landed %v, want hour %d", issue, got, want)
		}
	}
}

// TestLessonOldMetric: a lesson stored with a metric and a baseline is
// accepted, checked and undone like any other, and another one dismissed. The
// two columns stay as they are.
func TestLessonOldMetric(t *testing.T) {
	owner := storetest.New(t)
	ids := addLessons(t, owner, shop, lessonNow, "old", "no")
	storetest.Exec(t, `UPDATE lesson_proposals SET metric = 'fixCallsPerIssue', baseline = '{"value": 1.5}'`)
	s, ctx := asReader(t, owner), t.Context()
	claim, err := s.AcceptLesson(ctx, shop, ids["old"], "ada", lessonNow)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ReopenLesson(ctx, claim); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AcceptLesson(ctx, shop, ids["old"], "ada", lessonNow); err != nil {
		t.Fatal(err)
	}
	if err := s.SetLessonIssue(ctx, shop, ids["old"], store.LessonIssue{URL: "https://gitlab.example/i/1", Project: shop, IID: 1}); err != nil {
		t.Fatal(err)
	}
	if err := s.DismissLesson(ctx, shop, ids["no"], "ada", "", lessonNow); err != nil {
		t.Fatal(err)
	}
	due, err := owner.DueLessons(ctx, shop, lessonNow)
	if err != nil || !slices.Equal(titles(due), []string{"old"}) {
		t.Fatalf("due = %v, %v", titles(due), err)
	}
	if err := owner.SaveLessonResult(ctx, shop, ids["old"], store.LessonResult{Verdict: "gotWorse", CheckedAt: &lessonNow}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ClaimLessonUndo(ctx, shop, ids["old"], "ada", lessonNow); err != nil {
		t.Fatal(err)
	}
	if l := getLesson(t, s, shop, ids["old"]); l.Verdict != "gotWorse" || l.UndoBy != "ada" {
		t.Errorf("stored %+v", l)
	}
	for _, r := range storetest.Rows(t, `SELECT metric, baseline->>'value' FROM lesson_proposals`) {
		if r[0] != "fixCallsPerIssue" || r[1] != "1.5" {
			t.Errorf("metric and baseline %v", r)
		}
	}
}
