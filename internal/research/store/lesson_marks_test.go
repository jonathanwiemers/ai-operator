package store_test

import (
	"slices"
	"testing"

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
