package v1alpha1

import (
	"reflect"
	"strings"
	"testing"
)

func TestResolveCompanion(t *testing.T) {
	const home = "example/ai-operator"
	allowed := []string{"example/**"}
	limits := []PathLimit{
		{Project: "example/infra/*", Paths: []string{"clusters/a/", "apps/"}},
		{Project: "example/infra/cluster", Paths: []string{"apps/", "clusters/b/"}},
		{Project: "other/**", Paths: []string{"x/"}},
	}
	for _, tc := range []struct {
		name    string
		project string
		allowed []string
		never   []string
		limits  []PathLimit
		want    CompanionSpec
		reason  string // a part of the refusal reason; empty when granted
	}{
		{name: "allowed glob", project: " Example/Some-App/ ", allowed: allowed, want: CompanionSpec{Project: "example/some-app"}},
		{name: "never wins", project: "example/secrets", allowed: allowed, never: []string{"example/secrets"}, reason: "--cross-repo-never-projects"},
		{name: "home refused", project: "Example/AI-Operator", allowed: allowed, reason: "home project"},
		{name: "empty allow-list is off", project: "example/infra", allowed: []string{" "}, reason: "are off"},
		{name: "not allowed", project: "other/x", allowed: allowed, reason: "not in the cluster's allow-list"},
		{name: "empty project", project: " ", allowed: allowed, reason: "empty"},
		{name: "one limit", project: "example/infra/other", allowed: allowed, limits: limits,
			want: CompanionSpec{Project: "example/infra/other", Paths: []string{"clusters/a/", "apps/"}}},
		{name: "two limits unioned", project: "example/infra/cluster", allowed: allowed, limits: limits,
			want: CompanionSpec{Project: "example/infra/cluster", Paths: []string{"clusters/a/", "apps/", "clusters/b/"}}},
		{name: "no limit matches", project: "example/app", allowed: allowed, limits: limits, want: CompanionSpec{Project: "example/app"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, reason := ResolveCompanion(home, tc.project, tc.allowed, tc.never, tc.limits)
			if tc.reason != "" {
				if !strings.Contains(reason, tc.reason) || !reflect.DeepEqual(got, CompanionSpec{}) {
					t.Fatalf("got %+v, %q; want a zero spec and a reason with %q", got, reason, tc.reason)
				}
				return
			}
			if reason != "" || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %+v, %q; want %+v", got, reason, tc.want)
			}
		})
	}
}

func TestParsePathLimits(t *testing.T) {
	for _, s := range []string{"", "  ", "[]"} {
		if got, err := ParsePathLimits(s); err != nil || len(got) != 0 {
			t.Errorf("ParsePathLimits(%q) = %v, %v; want none", s, got, err)
		}
	}
	got, err := ParsePathLimits(`[{"project":"my-group/infra/cluster","paths":["clusters/a/","apps/**/x.yaml"]}]`)
	want := []PathLimit{{Project: "my-group/infra/cluster", Paths: []string{"clusters/a/", "apps/**/x.yaml"}}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, %v; want %+v", got, err, want)
	}
	for _, tc := range []struct{ name, in, want string }{
		{"bad JSON", `[{"project":`, "not a JSON list"},
		{"not a list", `{"project":"a/b","paths":["x/"]}`, "not a JSON list"},
		{"unknown field", `[{"project":"a/b","path":["x/"]}]`, "not a JSON list"},
		{"trailing data", `[] []`, "trailing data"},
		{"whole tree", `[{"project":"a/b","paths":["**"]}]`, "matches the whole tree"},
		{".gitlab/", `[{"project":"a/b","paths":["ok/"]},{"project":"a/c","paths":[".gitlab/"]}]`, "entry 1 (a/c): paths[0] \".gitlab/\" matches .gitlab/"},
		{".gitlab-ci.yml", `[{"project":"a/b","paths":[".gitlab-ci.yml"]}]`, "matches .gitlab-ci.yml"},
		{"empty paths", `[{"project":"a/b","paths":[]}]`, "entry 0 (a/b): paths is empty"},
		{"missing paths", `[{"project":"a/b"}]`, "paths is empty"},
		{"empty project", `[{"project":" ","paths":["x/"]}]`, "entry 0: the project is empty"},
		{"bad glob", `[{"project":"a/[b","paths":["x/"]}]`, "entry 0 (a/[b)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParsePathLimits(tc.in)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %+v, %v; want an error with %q", got, err, tc.want)
			}
		})
	}
}
