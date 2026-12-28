package store_test

import (
	"fmt"
	"maps"
	"reflect"
	"testing"
	"time"

	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/research/storetest"
)

func TestLessonChanges(t *testing.T) {
	owner := storetest.New(t)
	live := lessonNow
	at := func(days int) time.Time { return live.AddDate(0, 0, days) }
	ids := addLessons(t, owner, shop, at(-30), "own", "other", "early", "waiting", "busy")
	foreign := addLessons(t, owner, blog, at(-30), "foreign")["foreign"]
	for id, day := range map[int64]int{ids["own"]: 0, ids["other"]: 3, ids["early"]: -8, ids["busy"]: 40, foreign: 1} {
		exec(t, owner.Pool(), `UPDATE lesson_proposals SET state = 'accepted', live_at = $2 WHERE id = $1`, id, at(day))
	}
	// The release that made the lesson live changes its own prompt, spec, and
	// another one. The first rows are no change.
	for day, hashes := range map[int]map[string]string{-6: {"spec": "A", "plan": "A"}, -5: {"retrospective": "A"},
		0: {"spec": "B", "plan": "B"}, 5: {"spec": "C"}, 11: {"spec": "D"}} {
		for role, hash := range hashes {
			exec(t, owner.Pool(), `INSERT INTO builtin_prompts (role, hash, since) VALUES ($1, $2, $3)`, role, hash, at(day))
		}
	}
	n := 0
	call := func(p store.ProjectKey, kind, role, model string, day int) {
		n++
		exec(t, owner.Pool(), `INSERT INTO agent_calls (key, at, namespace, project, task, seq, kind, role, model, cost_source, expires_at)
			VALUES ($1, $2, $3, $4, 't', 1, $5, $6, $7, 'unknown', $8)`, fmt.Sprint(n), at(day), p.Namespace, p.Name, kind, role, model, at(400))
	}
	call(shop, "implement", "implement", "old", -8)
	call(shop, "implement", "implement", "old", -6)
	call(shop, "implement", "implement", "new", -6)
	call(shop, "fix", "implement", "new", 2)
	call(shop, "review", "bugbot", "old", 2) // new for this role
	call(shop, "implement", "implement", "late", 11)
	call(shop, "implement", "implement", "", 2)
	call(shop, "research", "research", "deep", 2)
	call(blog, "implement", "implement", "blog-model", 4)

	s := asReader(t, owner)
	span := func(id int64, p store.ProjectKey, prompts ...string) store.LessonSpan {
		return store.LessonSpan{ID: id, Project: p, Live: live, End: at(10), Prompts: prompts}
	}
	get := func(spans ...store.LessonSpan) map[int64]store.LessonChanges {
		t.Helper()
		got, err := s.LessonChanges(t.Context(), spans)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range got {
			for i := range c.Items {
				c.Items[i].At = c.Items[i].At.UTC()
			}
		}
		return got
	}
	model := func(role, model string, day int) store.LessonChange {
		return store.LessonChange{Kind: "model", At: at(day), Role: role, Model: model}
	}
	prompt := func(role string, day int) store.LessonChange {
		return store.LessonChange{Kind: "prompt", At: at(day), Role: role}
	}
	other := func(title string, id int64, day int) store.LessonChange {
		return store.LessonChange{Kind: "lesson", At: at(day), LessonID: id, Title: title}
	}
	// Both lessons in one call, each with the changes of its own project.
	late := span(foreign, blog)
	late.Live = at(1)
	want := map[int64]store.LessonChanges{
		ids["own"]: {Items: []store.LessonChange{model("implement", "new", -6), prompt("plan", 0), model("bugbot", "old", 2),
			other("other", ids["other"], 3), prompt("spec", 5)}},
		foreign: {Items: []store.LessonChange{prompt("plan", 0), prompt("spec", 0), model("implement", "blog-model", 4), prompt("spec", 5)}},
	}
	if got := get(span(ids["own"], shop, "spec", "implement"), late); !reflect.DeepEqual(got, want) {
		t.Errorf("changes\n%+v, want\n%+v", got, want)
	}

	// 12 more models: the 10 oldest changes, and the number of the rest.
	for i := range 12 {
		call(shop, "chat", "chat", fmt.Sprintf("m%02d", i), 6)
	}
	got := get(span(ids["own"], shop, "spec"))[ids["own"]]
	if len(got.Items) != 10 || got.More != 7 || got.Items[4] != prompt("spec", 5) || got.Items[9] != model("chat", "m04", 6) {
		t.Errorf("many changes: %+v", got)
	}
	if got := get(); len(got) != 0 {
		t.Errorf("no lessons: %+v", got)
	}
}

func TestLessonRunCosts(t *testing.T) {
	owner := storetest.New(t)
	run := lessonNow
	f := &lessonFixture{exp: time.Now().AddDate(1, 0, 0)}
	docs := store.ProjectKey{Namespace: "team-a", Name: "docs"}
	f.call(shop, 0, "lessons", run.Add(-time.Second), 5, 0) // the run before
	f.call(shop, 0, "lessons", run, 1.25, 0)
	f.call(shop, 0, "lessons", run.Add(time.Hour), 0.5, 0)
	f.call(shop, 0, "lessons", run.Add(time.Hour), -1, 0) // unknown
	f.call(shop, 1, "implement", run.Add(time.Hour), 9, 0)
	f.call(blog, 0, "lessons", run, 2, 0)
	f.call(docs, 0, "lessons", run, -1, 0)
	f.insert(t, owner)
	s := asReader(t, owner)
	got, err := s.LessonRunCosts(t.Context(), map[store.ProjectKey]time.Time{shop: run, blog: run.Add(time.Minute), docs: run})
	if want := map[store.ProjectKey]float64{shop: 1.75}; err != nil || !maps.Equal(got, want) {
		t.Errorf("costs %v, %v, want %v", got, err, want)
	}
	if got, err := s.LessonRunCosts(t.Context(), nil); err != nil || len(got) != 0 {
		t.Errorf("no runs: %v, %v", got, err)
	}
}
