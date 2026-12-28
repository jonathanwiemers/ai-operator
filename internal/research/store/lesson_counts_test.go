package store_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/research/storetest"
)

func TestLessonIssues(t *testing.T) {
	owner := storetest.New(t)
	s := asReader(t, owner)
	now := time.Now().UTC().Truncate(time.Second)
	at := func(h int) time.Time { return now.Add(time.Duration(h-100) * time.Hour) }
	f := &lessonFixture{exp: now.Add(24 * time.Hour)}
	call := func(p store.ProjectKey, issue int64, kind string, h int) { f.call(p, issue, kind, at(h), 1, 0) }
	merged := func(p store.ProjectKey, issue int64, h int) { f.event(p, 0, issue, 100+issue, "merged", at(h)) }
	ci := func(p store.ProjectKey, issue int64, state string, h int, jobs any) *store.Event {
		e := f.event(p, 0, issue, 100+issue, "ci", at(h))
		e.Data = map[string]any{"state": state, "failedJobs": jobs}
		return e
	}
	const landing = 50

	// #1 starts before the landing and merges after it, with a failure after
	// the merge; its later calls and the review before them do not matter.
	call(shop, 1, "review", 9)
	call(shop, 1, "implement", 10)
	call(shop, 1, "implement", 60)
	merged(shop, 1, 70)
	ci(shop, 1, "Failed", 71, []string{"lint", "web"})
	// #2 is not merged: open, and closed without a merge request.
	call(shop, 2, "implement", 11)
	ci(shop, 2, "Failed", 12, []string{"web"})
	f.event(shop, 0, 2, 0, "closed", at(13))
	// #3 merges twice, and the job fails in two pipelines, in another case.
	call(shop, 3, "implement", 20)
	ci(shop, 3, "Fixing", 21, []string{" WEB:Check "})
	ci(shop, 3, "Failed", 22, []string{"web:check"})
	merged(shop, 3, 23)
	merged(shop, 3, 24)
	// #4 is merged by hand. Only other jobs or states, or no list.
	call(shop, 4, "implement", 30)
	ci(shop, 4, "Failed", 31, []string{"lint", "web:e2e"})
	ci(shop, 4, "BaseFailing", 31, []string{"web"})
	ci(shop, 4, "Failed", 31, "web")
	f.event(shop, 0, 4, 104, "closed", at(32))
	// #5 has its first call before the range.
	call(shop, 5, "implement", 4)
	call(shop, 5, "implement", 40)
	merged(shop, 5, 41)
	// #6 has no implement call, and calls without an issue count nowhere.
	call(shop, 6, "fix", 40)
	merged(shop, 6, 41)
	call(shop, 0, "implement", 40)
	// #7 is another project's, whose #1 and #4 do not mix with the shop's.
	call(blog, 7, "implement", 40)
	merged(blog, 7, 41)
	call(blog, 1, "implement", 5)
	ci(blog, 4, "Failed", 31, []string{"web"})
	merged(blog, 2, 41)
	// Expired: the merge of #8, the call of #9, the failure of #10.
	for i := range int64(3) {
		call(shop, 8+i, "implement", 45)
		merged(shop, 8+i, 46)
	}
	f.events[len(f.events)-3].ExpiresAt = at(99)
	f.calls[len(f.calls)-2].ExpiresAt = at(99)
	ci(shop, 10, "Failed", 46, []string{"web"}).ExpiresAt = at(99)
	// #11 starts exactly at the landing.
	call(shop, 11, "implement", landing)
	merged(shop, 11, 51)
	f.insert(t, owner)

	first := []store.LessonIssueStart{{at(10), true}, {at(20), true}, {at(30), false}, {at(45), false}}
	last := store.LessonIssueStart{Started: at(landing)}
	jobs := []string{"web", "Web:check "}
	for name, c := range map[string]struct {
		jobs []string
		from int
		want []store.LessonIssueStart
	}{
		"all":                   {jobs, 5, append(first[:4:4], last)},
		"since the landing":     {jobs, landing, []store.LessonIssueStart{last}},
		"after every issue":     {jobs, landing + 1, []store.LessonIssueStart{}},
		"one job, in two cases": {[]string{"web:CHECK"}, 15, []store.LessonIssueStart{{at(20), true}, first[2], first[3], last}},
		"no jobs":               {nil, 15, []store.LessonIssueStart{{at(20), false}, first[2], first[3], last}},
	} {
		got, err := s.LessonIssues(t.Context(), shop, c.jobs, at(c.from), now)
		if err != nil {
			t.Fatal(err)
		}
		for i := range got {
			got[i].Started = got[i].Started.UTC()
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v\nwant %+v", name, got, c.want)
		}
	}
}

// TestLessonIssuesUsesIndexes: calls are found by time and events by issue.
// The planner needs rows for it: on empty tables all indexes cost the same.
func TestLessonIssuesUsesIndexes(t *testing.T) {
	owner := storetest.New(t)
	for _, sql := range []string{
		`INSERT INTO agent_calls (key, at, namespace, project, issue_iid, task, seq, kind, cost_source, expires_at)
			SELECT 'c' || n, now() - n * interval '1 day', $1, $2, n, 't', 1, 'implement', 'unknown', now() + interval '1 day'
			FROM generate_series(1, 3000) n`,
		`INSERT INTO history_events (key, at, namespace, project, issue_iid, kind, expires_at)
			SELECT 'e' || n, now() - n * interval '1 day', $1, $2, n, 'merged', now() + interval '1 day'
			FROM generate_series(1, 3000) n`,
	} {
		if _, err := owner.Pool().Exec(t.Context(), sql, shop.Namespace, shop.Name); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := owner.Pool().Exec(t.Context(), `ANALYZE agent_calls, history_events`); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	sql, args := store.LessonIssuesQuery(shop, []string{"web"}, now.Add(-90*24*time.Hour), now)
	for _, index := range []string{"agent_calls_project_at_idx", "history_events_issue_idx"} {
		assertUsesIndex(t, owner.Pool(), sql, args, index)
	}
}
