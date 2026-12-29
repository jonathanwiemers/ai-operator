package store_test

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/research/storetest"
)

var (
	jobStart = time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
	artKey   = store.ProjectKey{Namespace: "agents", Name: "art"}
)

func endedJob(uid string, created time.Time, change ...func(*store.Job)) store.Job {
	cost, started := 0.25, created.Add(time.Second)
	j := store.Job{UID: uid, Namespace: "agents", Project: "art", Client: "art", Name: "art-" + uid, Title: "Card " + uid, Link: "https://art.example.com/" + uid,
		Phase: "Succeeded", Message: "ok", Engine: "claude", Model: "sonnet", WebSearch: true, MCPHost: "art.example.com",
		CostUSD: &cost, MaxCostUSD: 0.75, TimeoutSeconds: 600, CreatedAt: created, StartedAt: &started, FinishedAt: created.Add(time.Minute),
		Callback: store.JobCallbackPending, ExpiresAt: jobStart.Add(24 * time.Hour)}
	for _, f := range change {
		f(&j)
	}
	return j
}

func putJobs(t *testing.T, s *store.Store, js ...store.Job) {
	t.Helper()
	for _, j := range js {
		if err := s.PutJob(t.Context(), j); err != nil {
			t.Fatal(err)
		}
	}
}

func jobUIDs(t *testing.T, s *store.Store, q store.JobQuery) string {
	t.Helper()
	js, err := s.Jobs(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	uids := make([]string, len(js))
	for i, j := range js {
		uids[i] = j.UID
	}
	return strings.Join(uids, " ")
}

func sameJob(t *testing.T, got, want store.Job) {
	t.Helper()
	for _, j := range []*store.Job{&got, &want} {
		j.CreatedAt, j.FinishedAt, j.ExpiresAt = j.CreatedAt.UTC(), j.FinishedAt.UTC(), j.ExpiresAt.UTC()
		if j.StartedAt != nil {
			at := j.StartedAt.UTC()
			j.StartedAt = &at
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestPutJob(t *testing.T) {
	s := storetest.New(t)
	never := endedJob("never", jobStart, func(j *store.Job) { j.Phase, j.CostUSD, j.StartedAt, j.Callback = "Failed", nil, nil, "" })
	first := endedJob("a", jobStart, func(j *store.Job) { j.Phase, j.CostUSD = "Cancelled", nil })
	putJobs(t, s, never, first)
	for _, want := range []store.Job{never, first} {
		got, err := s.Job(t.Context(), want.UID)
		if err != nil {
			t.Fatal(err)
		}
		sameJob(t, got, want)
	}

	// The cost of a cancelled job and the callback come after the end.
	late := first
	cost := 0.5
	late.CostUSD, late.Callback, late.CallbackError = &cost, store.JobCallbackFailed, "503"
	putJobs(t, s, late)
	got, err := s.Job(t.Context(), "a")
	if err != nil {
		t.Fatal(err)
	}
	sameJob(t, got, late)
	// A later write that knows no cost takes none away.
	putJobs(t, s, first)
	if got, err := s.Job(t.Context(), "a"); err != nil || got.CostUSD == nil || *got.CostUSD != 0.5 {
		t.Errorf("cost %v, %v", got.CostUSD, err)
	}

	if _, err := s.Job(t.Context(), "nobody"); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("an unknown job: %v", err)
	}
	// What Postgres does not take, and what is too long, does not lose the job.
	putJobs(t, s, endedJob("odd", jobStart, func(j *store.Job) { j.Title, j.Message = "a\x00\xff", strings.Repeat("ü", 5000) }))
	if got, err := s.Job(t.Context(), "odd"); err != nil || got.Title != "a\uFFFD" || len([]rune(got.Message)) != 2000 {
		t.Errorf("odd texts: %q, %d characters, %v", got.Title, len([]rune(got.Message)), err)
	}
}

func TestJobsPages(t *testing.T) {
	s := storetest.New(t)
	putJobs(t, s,
		endedJob("a", jobStart), endedJob("b", jobStart), endedJob("c", jobStart), // one second
		endedJob("d", jobStart.Add(time.Minute), func(j *store.Job) { j.Phase = "Failed" }),
		endedJob("e", jobStart.Add(2*time.Minute), func(j *store.Job) { j.Client = "shop" }),
		endedJob("foreign", jobStart.Add(3*time.Minute), func(j *store.Job) { j.Project = "bank" }),
		endedJob("expired", jobStart, func(j *store.Job) { j.ExpiresAt = jobStart }))
	art := []store.ProjectKey{artKey}
	for want, q := range map[string]store.JobQuery{
		"e d c b a":         {Projects: art, Limit: 20},
		"e d":               {Projects: art, Limit: 2},
		"c b":               {Projects: art, Limit: 2, Before: jobStart.Add(time.Minute), BeforeUID: "d"},
		"a":                 {Projects: art, Limit: 2, Before: jobStart, BeforeUID: "b"},
		"e c a":             {Projects: art, Limit: 20, Except: []string{"b", "d"}},
		"d":                 {Projects: art, Limit: 20, Phase: "Failed"},
		"d c b a":           {Projects: art, Limit: 20, Client: "art"},
		"foreign e d c b a": {Projects: append(art, store.ProjectKey{Namespace: "agents", Name: "bank"}), Limit: 20},
		"":                  {Limit: 20},
	} {
		if got := jobUIDs(t, s, q); got != want {
			t.Errorf("%+v: %q, want %q", q, got, want)
		}
	}
	if n, err := s.DeleteExpiredJobs(t.Context(), time.Now()); err != nil || n != 1 {
		t.Errorf("DeleteExpiredJobs = %d, %v; want 1", n, err)
	}
}

func TestJobFigures(t *testing.T) {
	s := storetest.New(t)
	ctx := t.Context()
	unknown := func(j *store.Job) { j.CostUSD = nil }
	putJobs(t, s,
		endedJob("old", jobStart.Add(-time.Minute)),
		endedJob("a", jobStart), endedJob("b", jobStart.Add(time.Minute), unknown),
		endedJob("never", jobStart.Add(2*time.Minute), unknown, func(j *store.Job) { j.Phase, j.StartedAt = "Failed", nil }),
		endedJob("live", jobStart.Add(3*time.Minute)),
		endedJob("other", jobStart, func(j *store.Job) { j.Client = "shop" }))
	got, err := s.JobSums(ctx, artKey, "art", jobStart, []string{"live"})
	if want := (store.JobSums{Jobs: 3, CostUSD: 0.25, CostUnknown: 1}); err != nil || got != want {
		t.Errorf("JobSums = %+v, %v; want %+v", got, err, want)
	}
	if got, err := s.JobSums(ctx, artKey, "nobody", jobStart, nil); err != nil || got != (store.JobSums{}) {
		t.Errorf("JobSums of a client without jobs = %+v, %v", got, err)
	}
	ends, err := s.LastJobEnds(ctx, artKey, "art", 2, []string{"live"})
	if err != nil || fmt.Sprint(ends[0].Phase, " ", ends[1].Phase) != "Failed Succeeded" || !ends[0].At.Equal(jobStart.Add(3*time.Minute)) {
		t.Errorf("LastJobEnds = %+v, %v", ends, err)
	}
}

func TestJobCalls(t *testing.T) {
	s := storetest.New(t)
	call := func(key, task string, turns int32, tools map[string]store.ToolResultUsage) store.Call {
		return store.Call{Key: key, At: jobStart, Namespace: "agents", Project: "art", Task: task, Run: 1, Kind: "job", CostSource: "unknown",
			Turns: turns, DurationMS: 1000, ToolResults: tools, ExpiresAt: jobStart.Add(time.Hour)}
	}
	if _, err := s.InsertCalls(t.Context(), []store.Call{
		call("job/u1/1", "job/art/x", 3, map[string]store.ToolResultUsage{"get": {Calls: 2}, "save": {Calls: 1}}),
		call("job/u1/2", "job/art/x", 4, map[string]store.ToolResultUsage{"get": {Calls: 1}}),
		call("job/u1/3", "job/art/x", 1, nil),
		call("job/u11/1", "job/art/x", 50, nil), // an earlier job of the same name
	}); err != nil {
		t.Fatal(err)
	}
	got, err := s.JobCalls(t.Context(), artKey, "job/art/x", "job/u1")
	if err != nil || got.Turns != 8 || got.DurationMS != 3000 || !maps.Equal(got.Tools, map[string]int64{"get": 3, "save": 1}) {
		t.Errorf("JobCalls = %+v, %v", got, err)
	}
}
