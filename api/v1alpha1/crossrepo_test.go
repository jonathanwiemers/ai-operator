package v1alpha1

import (
	"strings"
	"testing"
)

func TestCrossRepoPathProblems(t *testing.T) {
	for _, tc := range []struct {
		name  string
		paths []string
		want  []string // a part of each problem, in order
	}{
		{name: "valid", paths: []string{"clusters/my-cluster/applications/ai-operator/"}},
		{name: "valid with a file", paths: []string{"clusters/my-cluster/applications/orbit/", "README.md"}},
		{name: "empty paths", want: []string{"paths is empty"}},
		{name: "not compiling", paths: []string{"!secrets/"}, want: []string{`paths[0]: pattern "!secrets/": negation`}},
		{name: ".gitlab-ci.yml", paths: []string{"clusters/", ".gitlab-ci.yml"}, want: []string{`paths[1] ".gitlab-ci.yml" matches .gitlab-ci.yml`}},
		{name: "*.yml", paths: []string{"*.yml"}, want: []string{`paths[0] "*.yml" matches .gitlab-ci.yml`}},
		{name: ".gitlab/**", paths: []string{".gitlab/**"}, want: []string{`paths[0] ".gitlab/**" matches .gitlab/`}},
		{name: "**", paths: []string{"**"}, want: []string{"matches .gitlab-ci.yml", "matches .gitlab/", `paths[0] "**" matches the whole tree`}},
		{name: "*", paths: []string{"*"}, want: []string{"matches .gitlab-ci.yml", "matches .gitlab/", `paths[0] "*" matches the whole tree`}},
		{name: "*/", paths: []string{"*/"}, want: []string{"matches .gitlab/", `paths[0] "*/" matches the whole tree`}},
		{name: "/", paths: []string{"/"}, want: []string{`paths[0]: pattern "/": empty pattern`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			problems := crossRepoPathProblems(tc.paths)
			if len(problems) != len(tc.want) {
				t.Fatalf("problems = %q, want %d like %q", problems, len(tc.want), tc.want)
			}
			for i, w := range tc.want {
				if !strings.Contains(problems[i], w) {
					t.Errorf("problem %d = %q, want it to contain %q", i, problems[i], w)
				}
			}
		})
	}
}

func TestReviewKeyAndCompanionUnreviewed(t *testing.T) {
	s := RunStatus{PushedSHA: "home"}
	if s.ReviewKey() != "home" || s.CompanionUnreviewed() {
		t.Fatalf("without a companion the key is the home head: %q", s.ReviewKey())
	}
	s.Companions = []CompanionRun{{Project: "group/infra"}}
	if s.ReviewKey() != "home" || s.CompanionUnreviewed() {
		t.Fatalf("a companion without a pushed head adds nothing: %q", s.ReviewKey())
	}
	s.Companions[0].PushedSHA = "c1"
	if s.ReviewKey() != "home+c1" || !s.CompanionUnreviewed() {
		t.Fatalf("a pushed companion head is part of the key and unreviewed: %q", s.ReviewKey())
	}
	s.Companions[0].ReviewedSHA = "c1"
	if s.CompanionUnreviewed() {
		t.Fatal("reviewed at its pushed head")
	}
	s.Companions[0].PushedSHA = "c2"
	if s.ReviewKey() != ReviewHeads("home", "c2") || !s.CompanionUnreviewed() {
		t.Fatal("a companion-only push is unreviewed again")
	}
}
