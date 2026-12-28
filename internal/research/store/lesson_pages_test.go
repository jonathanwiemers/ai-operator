package store_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/research/storetest"
)

// TestLessonResults: 70 decided proposals, ten of each kind and inserted in
// turns, come by verdict and newest first over pages whose borders are inside
// a verdict, each once.
func TestLessonResults(t *testing.T) {
	owner := storetest.New(t)
	kinds := []struct{ state, verdict string }{{"accepted", "gotWorse"}, {"accepted", "helped"}, {"accepted", "noChange"},
		{"accepted", "tooEarly"}, {"accepted", "notLive"}, {"dismissed", ""}, {"expired", ""}}
	want := make([][]int64, len(kinds))
	for i := range 70 {
		kind := (i * 3) % len(kinds)
		k, title := kinds[kind], fmt.Sprintf("Lesson %d", i)
		if k.verdict == "notLive" && i%2 == 0 {
			k.verdict = "" // not checked yet
		}
		id := addLessons(t, owner, shop, lessonNow, title)[title]
		exec(t, owner.Pool(), `UPDATE lesson_proposals SET state = $2, verdict = $3 WHERE id = $1`, id, k.state, k.verdict)
		want[kind] = append([]int64{id}, want[kind]...)
	}
	all := slices.Concat(want...)
	open := addLessons(t, owner, shop, lessonNow, "open", "open too")["open"]
	foreign := addLessons(t, owner, blog, lessonNow, "foreign")["foreign"]
	exec(t, owner.Pool(), `UPDATE lesson_proposals SET state = 'accepted', verdict = 'gotWorse' WHERE id = $1`, foreign)

	s := asReader(t, owner)
	page := func(projects []store.ProjectKey, after store.LessonCursor, wanted int64, limit int) ([]int64, *store.LessonCursor) {
		t.Helper()
		ls, older, err := s.LessonResults(t.Context(), projects, after, wanted, limit)
		if err != nil {
			t.Fatal(err)
		}
		var ids []int64
		for _, l := range ls {
			ids = append(ids, l.ID)
		}
		return ids, older
	}
	only := []store.ProjectKey{shop}
	for _, limit := range []int{7, 14, 20, 70} {
		var got []int64
		pages := 0
		for next := new(store.LessonCursor); next != nil; pages++ {
			var ids []int64
			if ids, next = page(only, *next, 0, limit); len(ids) == 0 || len(ids) > limit {
				t.Fatalf("a page of %d rows, limit %d", len(ids), limit)
			}
			got = append(got, ids...)
		}
		if !slices.Equal(got, all) || pages != (70+limit-1)/limit {
			t.Errorf("limit %d: %d pages\n%v, want\n%v", limit, pages, got, all)
		}
	}

	// The wanted one is on page 3: the page goes on to it, and the next page
	// from there.
	ids, older := page(only, store.LessonCursor{}, all[45], 20)
	if !slices.Equal(ids, all[:46]) || older == nil {
		t.Fatalf("up to the wanted one: %d rows, older %v", len(ids), older)
	}
	if ids, _ = page(only, *older, all[3], 20); !slices.Equal(ids, all[46:66]) {
		t.Errorf("after the wanted one, with one that came before: %v, want %v", ids, all[46:66])
	}
	for name, id := range map[string]int64{"on the first page": all[5], "open": open, "of another project": foreign, "unknown": 1 << 40} {
		if ids, older := page(only, store.LessonCursor{}, id, 20); !slices.Equal(ids, all[:20]) || older == nil {
			t.Errorf("wanted %s: %v, older %v", name, ids, older)
		}
	}
	if ids, older := page(only, store.LessonCursor{}, all[69], 20); len(ids) != 70 || older != nil {
		t.Errorf("wanted the last one: %d rows, older %v", len(ids), older)
	}
	if ids, _ := page([]store.ProjectKey{shop, blog}, store.LessonCursor{}, 0, 1); !slices.Equal(ids, []int64{foreign}) {
		t.Errorf("both projects start with %v, want %d", ids, foreign)
	}
	if ids, older := page(nil, store.LessonCursor{}, 0, 20); len(ids) != 0 || older != nil {
		t.Errorf("no projects: %v, %v", ids, older)
	}

	for name, c := range map[string]struct {
		projects []store.ProjectKey
		want     store.LessonNumbers
	}{
		"one":  {only, store.LessonNumbers{Open: 2, Decided: 70}},
		"both": {[]store.ProjectKey{shop, blog}, store.LessonNumbers{Open: 2, Decided: 71}},
		"none": {nil, store.LessonNumbers{}},
	} {
		if got, err := s.LessonNumbers(t.Context(), c.projects); err != nil || got != c.want {
			t.Errorf("numbers of %s: %+v, %v, want %+v", name, got, err, c.want)
		}
	}
}

// TestLessonResultsCap: a wanted proposal behind 200 others ends the page at
// 200 rows, and the next one with the same wish reaches it.
func TestLessonResultsCap(t *testing.T) {
	s := storetest.New(t)
	exec(t, s.Pool(), `INSERT INTO lesson_proposals (namespace, project, run, created_at, title, target, change, state, expires_at)
		SELECT $1, $2, 'r', now(), 'Lesson ' || n, 'repo', 'x', 'dismissed', now() + interval '1 day' FROM generate_series(1, 230) n`,
		shop.Namespace, shop.Name)
	only := []store.ProjectKey{shop}
	first, older, err := s.LessonResults(t.Context(), only, store.LessonCursor{}, 5, 20)
	if err != nil || len(first) != 200 || older == nil || older.ID != 31 {
		t.Fatalf("first page: %d rows, older %v, %v", len(first), older, err)
	}
	next, older, err := s.LessonResults(t.Context(), only, *older, 5, 20)
	if err != nil || len(next) != 26 || next[25].ID != 5 || older == nil {
		t.Errorf("second page: %d rows, older %v, %v", len(next), older, err)
	}
}
