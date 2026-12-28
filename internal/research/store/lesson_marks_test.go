package store_test

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/research/storetest"
)

func TestLiveLessons(t *testing.T) {
	s := storetest.New(t)
	ids := addLessons(t, s, shop, lessonNow, "first", "not live", "final", "with jobs", "open", "last")
	addLessons(t, s, blog, lessonNow, "foreign")
	exec(t, s.Pool(), `UPDATE lesson_proposals SET state = 'accepted', issue_url = 'https://gitlab.example/i/1', live_at = $1`, lessonNow)
	for title, set := range map[string]string{"not live": "live_at = NULL", "final": "final_at = live_at", "with jobs": "jobs = '{web}'", "open": "state = 'open'"} {
		exec(t, s.Pool(), "UPDATE lesson_proposals SET "+set+" WHERE id = $1", ids[title])
	}
	for limit, want := range map[int][]string{20: {"last", "first"}, 1: {"last"}} {
		if got, err := s.LiveLessons(t.Context(), shop, limit); err != nil || !slices.Equal(titles(got), want) {
			t.Errorf("at most %d: %q, %v, want %q", limit, titles(got), err, want)
		}
	}
}

// lessonDay is n days after lessonNow.
func lessonDay(n int) time.Time { return lessonNow.AddDate(0, 0, n) }

// addMilestone stores a milestone; done is nil while it runs.
func addMilestone(t *testing.T, s *store.Store, p store.ProjectKey, iid int64, started, done *time.Time) {
	t.Helper()
	exec(t, s.Pool(), `INSERT INTO desk_milestones (namespace, project, iid, state, started_at, done_at, updated_at, expires_at)
		VALUES ($1, $2, $3, 'open', $4, $5, now(), $6)
		ON CONFLICT (namespace, project, iid) DO UPDATE SET done_at = EXCLUDED.done_at`, p.Namespace, p.Name, iid, started, done, lessonDay(365))
}

func marked(kind, text string, milestones ...int64) store.MarkedEvidence {
	return store.MarkedEvidence{LessonEvidence: store.LessonEvidence{Ref: "E1", Kind: kind, Text: text, Milestones: milestones}, At: lessonNow}
}

// wantMilestones compares the rows of lesson_milestones, each as "lesson
// milestone: day seen: texts".
func wantMilestones(t *testing.T, what string, want ...string) {
	t.Helper()
	var got []string
	for _, r := range storetest.Rows(t, `SELECT l.title || ' ' || milestone_iid || ': ' || coalesce(to_char(seen_at AT TIME ZONE 'UTC', 'MM-DD'), '-') || ': '
			|| coalesce((SELECT string_agg(e->>'text', ', ' ORDER BY n) FROM jsonb_array_elements(m.evidence) WITH ORDINALITY AS x (e, n)), '')
		FROM lesson_milestones m JOIN lesson_proposals l ON l.id = m.lesson_id ORDER BY l.title, milestone_iid`) {
		got = append(got, r[0])
	}
	if !slices.Equal(got, want) {
		t.Fatalf("%s:\n%s\nwant\n%s", what, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// wantObservations compares LessonMilestones, each as "start day" and "!" for
// a case.
func wantObservations(t *testing.T, s *store.Store, what string, id int64, now time.Time, want ...string) {
	t.Helper()
	ms, err := s.LessonMilestones(t.Context(), getLesson(t, s, shop, id), now)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, m := range ms {
		o := fmt.Sprint(int(m.Started.Sub(lessonNow).Hours() / 24))
		if m.Case {
			o += "!"
		}
		got = append(got, o)
	}
	if !slices.Equal(got, want) {
		t.Errorf("%s: observations %q, want %q", what, got, want)
	}
}

func TestSaveLessonMarks(t *testing.T) {
	s := storetest.New(t)
	ids := addLessons(t, s, shop, lessonNow, "a", "b")
	foreign := addLessons(t, s, blog, lessonNow, "foreign")["foreign"]
	exec(t, s.Pool(), "UPDATE lesson_proposals SET checked_at = $1", lessonNow)
	exec(t, s.Pool(), "UPDATE lesson_proposals SET final_at = $1 WHERE id = $2", lessonNow, ids["b"])
	addMilestone(t, s, shop, 1, new(lessonDay(-30)), new(lessonDay(-25)))
	addMilestone(t, s, shop, 2, new(lessonDay(-5)), new(lessonDay(-1)))
	addMilestone(t, s, shop, 3, new(lessonDay(-4)), new(lessonDay(0)))
	addMilestone(t, s, shop, 4, new(lessonDay(-3)), nil)
	addMilestone(t, s, shop, 5, nil, new(lessonDay(-2)))
	addMilestone(t, s, blog, 6, new(lessonDay(-5)), new(lessonDay(-1)))
	save := func(since, at time.Time, marks ...store.LessonMarks) {
		t.Helper()
		if err := s.SaveLessonMarks(t.Context(), shop, marks, since, at); err != nil {
			t.Fatal(err)
		}
	}
	save(lessonDay(-90), lessonNow)
	wantMilestones(t, "no lessons")

	// 1 started before the run's evidence, 3 is done with the run and not
	// before it, 4 runs.
	first := []store.LessonMarks{
		{Lesson: ids["a"], Evidence: []store.MarkedEvidence{marked("finding", "Missing test", 1, 2, 2, 4), marked("finding", "missing TEST", 2)}},
		{Lesson: ids["b"]},
		{Lesson: foreign, Evidence: []store.MarkedEvidence{marked("finding", "Missing test", 6)}},
	}
	after := []string{"a 1: -: Missing test", "a 2: 12-23: Missing test", "a 4: -: Missing test", "b 2: 12-23: "}
	save(lessonDay(-10), lessonNow, first...)
	wantMilestones(t, "first run", after...)
	wantObservations(t, s, "first run", ids["a"], lessonNow, "-5!")
	wantObservations(t, s, "first run, no mark", ids["b"], lessonNow, "-5")
	for title, id := range ids {
		if got := getLesson(t, s, shop, id).CheckedAt; (got == nil) != (title == "a") {
			t.Errorf("%s: checked at %v, want only the one that is not final due", title, got)
		}
	}
	save(lessonDay(-10), lessonNow, first...)
	wantMilestones(t, "repeated", after...)

	addMilestone(t, s, shop, 4, new(lessonDay(-3)), new(lessonDay(2)))
	save(lessonDay(-10), lessonDay(7), store.LessonMarks{Lesson: ids["a"], Evidence: []store.MarkedEvidence{
		marked("finding", "MISSING test", 2, 3), marked("problem", "Missing test", 2), marked("finding", "Other", 2)}})
	wantMilestones(t, "second run", "a 1: -: Missing test", "a 2: 12-23: Missing test, Missing test, Other", "a 3: 12-30: MISSING test",
		"a 4: 12-30: Missing test", "b 2: 12-23: ")
	wantObservations(t, s, "second run", ids["a"], lessonNow, "-5!", "-4!", "-3!")
	wantObservations(t, s, "expired milestones", ids["a"], lessonDay(365))

	if got := storetest.Rows(t, `SELECT evidence->0->>'kind', evidence->0->>'ref', (evidence->0->'milestones' = '[1, 2, 2, 4]')::text, ((evidence->0->>'at')::timestamptz = $2)::text
		FROM lesson_milestones WHERE lesson_id = $1 AND milestone_iid = 1`, ids["a"], lessonNow); len(got) != 1 || !slices.Equal(got[0], []string{"finding", "E1", "true", "true"}) {
		t.Errorf("stored evidence %q", got)
	}
	exec(t, s.Pool(), "DELETE FROM lesson_proposals WHERE id = $1", ids["a"])
	wantMilestones(t, "lesson deleted", "b 2: 12-23: ")
}

// TestLessonMarked: the Desk's login reads the marks of the asked lessons, an
// item of several milestones and runs once.
func TestLessonMarked(t *testing.T) {
	s := storetest.New(t)
	ids := addLessons(t, s, shop, lessonNow, "a", "many", "none", "not asked")
	at := func(day int, ref string, e store.MarkedEvidence, issues ...int64) store.MarkedEvidence {
		e.At, e.Ref, e.Issues = lessonDay(day), ref, issues
		return e
	}
	many := store.LessonMarks{Lesson: ids["many"]}
	for i := range 25 {
		many.Evidence = append(many.Evidence, at(i, "E1", marked("finding", fmt.Sprintf("m%02d", i), 1)))
	}
	for _, marks := range [][]store.LessonMarks{
		{{Lesson: ids["a"], Evidence: []store.MarkedEvidence{at(1, "E1", marked("finding", "Missing test", 1, 2), 11, 12), at(2, "E2", marked("prompt", "Why?", 2))}},
			many, {Lesson: ids["none"]}, {Lesson: ids["not asked"], Evidence: []store.MarkedEvidence{marked("finding", "x", 1)}}},
		{{Lesson: ids["a"], Evidence: []store.MarkedEvidence{at(3, "E7", marked("finding", "missing TEST", 2, 3), 12, 13)}}},
	} {
		if err := s.SaveLessonMarks(t.Context(), shop, marks, lessonDay(-90), lessonNow); err != nil {
			t.Fatal(err)
		}
	}
	got, err := asReader(t, s).LessonMarked(t.Context(), []int64{ids["a"], ids["many"], ids["none"]})
	if err != nil || len(got) != 2 {
		t.Fatalf("LessonMarked = %+v, %v", got, err)
	}
	want := []store.LessonEvidence{
		{Ref: "E7", Kind: "finding", Text: "missing TEST", Milestones: []int64{1, 2, 3}, Issues: []int64{11, 12, 13}},
		{Ref: "E2", Kind: "prompt", Text: "Why?", Milestones: []int64{2}, Issues: []int64{}},
	}
	if !reflect.DeepEqual(got[ids["a"]], want) {
		t.Errorf("marked %+v, want %+v", got[ids["a"]], want)
	}
	if m := got[ids["many"]]; len(m) != 20 || m[0].Text != "m24" || m[19].Text != "m05" {
		t.Errorf("many: %+v", m)
	}
}

// TestLessonMilestonesCited: a cited milestone is a case without a mark, once
// a run has seen it.
func TestLessonMilestonesCited(t *testing.T) {
	s := storetest.New(t)
	l := lesson(shop, "a", lessonNow)
	l.Evidence = []store.LessonEvidence{{Ref: "E1", Kind: "finding", Text: "x", Milestones: []int64{1}}, {Ref: "E2", Kind: "finding", Text: "y", Milestones: []int64{3}}}
	if _, err := s.InsertLessons(t.Context(), []store.Lesson{l}); err != nil {
		t.Fatal(err)
	}
	proposed, err := s.RunLessons(t.Context(), shop, l.Run)
	if err != nil || !slices.Equal(titles(proposed), []string{"a"}) {
		t.Fatalf("RunLessons = %q, %v", titles(proposed), err)
	}
	for p, run := range map[store.ProjectKey]string{shop: "run-2", blog: l.Run} {
		if got, err := s.RunLessons(t.Context(), p, run); err != nil || len(got) != 0 {
			t.Errorf("RunLessons of %v, %s = %q, %v", p, run, titles(got), err)
		}
	}
	addMilestone(t, s, shop, 1, new(lessonDay(-9)), new(lessonDay(-8)))
	addMilestone(t, s, shop, 2, new(lessonDay(-7)), new(lessonDay(-6)))
	addMilestone(t, s, shop, 3, new(lessonDay(-5)), nil)
	addMilestone(t, s, blog, 1, new(lessonDay(-4)), new(lessonDay(-3)))
	id := proposed[0].ID
	if err := s.SaveLessonMarks(t.Context(), shop, []store.LessonMarks{{Lesson: id}}, lessonDay(-90), lessonNow); err != nil {
		t.Fatal(err)
	}
	wantObservations(t, s, "cited", id, lessonNow, "-9!", "-7")
}

// TestLessonMilestonesMigration: for a lesson from before the table, the run
// that proposed it has seen the finished milestones of its 90 days.
func TestLessonMilestonesMigration(t *testing.T) {
	s := storetest.New(t)
	exec(t, s.Pool(), "DROP TABLE lesson_milestones")
	exec(t, s.Pool(), "DELETE FROM schema_migrations WHERE version = 20261228195910")
	ids := addLessons(t, s, shop, lessonNow, "a", "with jobs")
	addLessons(t, s, blog, lessonNow, "foreign")
	exec(t, s.Pool(), "UPDATE lesson_proposals SET jobs = '{web}' WHERE id = $1", ids["with jobs"])
	addMilestone(t, s, shop, 1, new(lessonDay(-91)), new(lessonDay(-80)))
	addMilestone(t, s, shop, 2, new(lessonDay(-90)), new(lessonDay(-80)))
	addMilestone(t, s, shop, 3, new(lessonDay(-5)), new(lessonDay(-1)))
	addMilestone(t, s, shop, 4, new(lessonDay(-5)), new(lessonDay(1)))
	addMilestone(t, s, shop, 5, new(lessonDay(-5)), nil)
	addMilestone(t, s, shop, 6, nil, new(lessonDay(-1)))
	if err := s.Migrate(t.Context(), store.Grants{}); err != nil {
		t.Fatal(err)
	}
	wantMilestones(t, "backfill", "a 2: 12-23: ", "a 3: 12-23: ")
}

// TestLessonMilestoneGrants: the Desk's login reads the milestones of a lesson
// and changes none.
func TestLessonMilestoneGrants(t *testing.T) {
	owner := storetest.New(t)
	id := addLessons(t, owner, shop, lessonNow, "a")["a"]
	addMilestone(t, owner, shop, 1, new(lessonDay(-5)), new(lessonDay(-1)))
	marks := []store.LessonMarks{{Lesson: id, Evidence: []store.MarkedEvidence{marked("finding", "x", 1)}}}
	if err := owner.SaveLessonMarks(t.Context(), shop, marks, lessonDay(-90), lessonNow); err != nil {
		t.Fatal(err)
	}
	reader := asReader(t, owner)
	wantObservations(t, reader, "the reader", id, lessonNow, "-5!")
	for _, stmt := range []string{"UPDATE lesson_milestones SET seen_at = NULL", "DELETE FROM lesson_milestones",
		"INSERT INTO lesson_milestones (lesson_id, milestone_iid) VALUES (1, 2)"} {
		mustFail(t, reader.Pool(), "reader", stmt)
	}
}
