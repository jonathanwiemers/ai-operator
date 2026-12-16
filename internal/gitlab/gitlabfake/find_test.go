package gitlabfake

import (
	"errors"
	"testing"

	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
)

func TestFindCopy(t *testing.T) {
	milestones := []gitlab.Milestone{{ID: 10, IID: 1, Title: "m"}, {ID: 20, IID: 2, Title: "n"}}
	pipelines := []gitlab.Pipeline{{ID: 100, Status: "success"}, {ID: 200, Status: "failed"}}

	for _, tc := range []struct {
		name string
		id   int64
		want string // empty → 404
	}{
		{name: "milestone found", id: 20, want: "n"},
		{name: "milestone missing", id: 99},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := findCopy(milestones, func(m gitlab.Milestone) bool { return m.ID == tc.id }, "milestone")
			if tc.want == "" {
				assertNotFound(t, got, err, "milestone")
				return
			}
			if err != nil || got == nil || got.Title != tc.want {
				t.Fatalf("got %+v, %v; want title %q", got, err, tc.want)
			}
		})
	}

	for _, tc := range []struct {
		name string
		id   int64
		want string // empty → 404
	}{
		{name: "pipeline found", id: 100, want: "success"},
		{name: "pipeline missing", id: 999},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := findCopy(pipelines, func(p gitlab.Pipeline) bool { return p.ID == tc.id }, "pipelines")
			if tc.want == "" {
				assertNotFound(t, got, err, "pipelines")
				return
			}
			if err != nil || got == nil || got.Status != tc.want {
				t.Fatalf("got %+v, %v; want status %q", got, err, tc.want)
			}
		})
	}
}

func assertNotFound[T any](t *testing.T, got *T, err error, path string) {
	t.Helper()
	var ge *gitlab.Error
	if got != nil || !errors.As(err, &ge) || ge.StatusCode != 404 || ge.Method != "GET" || ge.Path != path {
		t.Fatalf("got %+v, %v; want GET %s 404", got, err, path)
	}
}
