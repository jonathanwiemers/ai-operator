package store_test

import (
	"encoding/json"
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
