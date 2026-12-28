package v1alpha1

import (
	"reflect"
	"testing"
)

func TestCompanionByProject(t *testing.T) {
	spec := AgentTaskSpec{Companions: []CompanionSpec{{Project: "group/a", Branch: "agent/a"}, {Project: "group/b", Branch: "agent/b"}}}
	if c := spec.CompanionSpecFor(" Group/B/ "); c == nil || c.Branch != "agent/b" {
		t.Fatalf("CompanionSpecFor(group/b) = %+v", c)
	}
	if c := spec.CompanionSpecFor("group/c"); c != nil {
		t.Fatalf("CompanionSpecFor(group/c) = %+v, want nil", c)
	}
	run := RunStatus{Companions: []CompanionRun{{Project: "group/a", PushedSHA: "a1"}}}
	if c := run.CompanionRun("Group/A"); c == nil || c.PushedSHA != "a1" {
		t.Fatalf("CompanionRun(group/a) = %+v", c)
	}
	if c := run.CompanionRun("group/b"); c != nil {
		t.Fatalf("CompanionRun(group/b) = %+v, want nil", c)
	}
	var none *CIStatus
	if c := none.CompanionCI("group/a"); c != nil {
		t.Fatalf("a nil CIStatus has no companions, got %+v", c)
	}
	ci := &CIStatus{Companions: []CompanionCI{{Project: "group/a", SHA: "a1"}}}
	if c := ci.CompanionCI("GROUP/A"); c == nil || c.SHA != "a1" {
		t.Fatalf("CompanionCI(group/a) = %+v", c)
	}
	if c := ci.CompanionCI("group/b"); c != nil {
		t.Fatalf("CompanionCI(group/b) = %+v, want nil", c)
	}
}

func TestSetCompanionRun(t *testing.T) {
	a, b := CompanionRun{Project: "group/a", PushedSHA: "a1"}, CompanionRun{Project: "group/b", PushedSHA: "b1"}
	var s RunStatus
	s.SetCompanionRun("group/a", &a)
	s.SetCompanionRun("group/b", &b)
	if !reflect.DeepEqual(s.Companions, []CompanionRun{a, b}) {
		t.Fatalf("add: %+v", s.Companions)
	}
	b2 := CompanionRun{Project: "group/b", PushedSHA: "b2"}
	s.SetCompanionRun("GROUP/B", &b2)
	if !reflect.DeepEqual(s.Companions, []CompanionRun{a, b2}) {
		t.Fatalf("replace: %+v", s.Companions)
	}
	s.SetCompanionRun("group/a", nil)
	if !reflect.DeepEqual(s.Companions, []CompanionRun{b2}) {
		t.Fatalf("remove: %+v", s.Companions)
	}
	s.SetCompanionRun("group/b", nil)
	if s.Companions != nil {
		t.Fatalf("remove last: %+v", s.Companions)
	}
}

func TestReviewHeadsAndKeySortedByProject(t *testing.T) {
	if got := ReviewHeads("h"); got != "h" {
		t.Fatalf("ReviewHeads(h) = %q", got)
	}
	if got := ReviewHeads("h", "", "b1", "", "a1"); got != "h+b1+a1" {
		t.Fatalf("ReviewHeads keeps the given order and skips empty heads, got %q", got)
	}

	single := RunStatus{PushedSHA: "home", Companions: []CompanionRun{{Project: "group/infra", PushedSHA: "c1"}}}
	if got := single.ReviewKey(); got != "home+c1" {
		t.Fatalf("single ReviewKey = %q, want home+c1", got)
	}

	// Two companions in label order b, a: the key sorts by project.
	s := RunStatus{PushedSHA: "home", Companions: []CompanionRun{
		{Project: "group/b", PushedSHA: "b1"},
		{Project: "group/a", PushedSHA: "a1"},
	}}
	if got := s.ReviewKey(); got != "home+a1+b1" {
		t.Fatalf("ReviewKey = %q, want home+a1+b1", got)
	}
	if s.Companions[0].Project != "group/b" {
		t.Fatal("ReviewKey reordered the receiver's list")
	}
	before := s.ReviewKey()
	s.Companions[0].PushedSHA = "b2"
	if s.ReviewKey() == before || s.ReviewKey() != "home+a1+b2" {
		t.Fatalf("ReviewKey after a new head of group/b = %q", s.ReviewKey())
	}
	s.Companions[1].PushedSHA = ""
	if got := s.ReviewKey(); got != "home+b2" {
		t.Fatalf("ReviewKey without group/a's head = %q", got)
	}
}

func TestUnreviewedCompanionWithTwo(t *testing.T) {
	s := RunStatus{
		PushedSHA: "home", ReviewedSHA: "home", LastResult: RunResultSucceeded,
		Companions: []CompanionRun{
			{Project: "group/b", PushedSHA: "b1", ReviewedSHA: "b1"},
			{Project: "group/a", PushedSHA: "a1", ReviewedSHA: "a1"},
		},
	}
	if s.CompanionUnreviewed() || s.UnreviewedCompanion() != "" || !s.FullyReviewed() {
		t.Fatal("both companions reviewed at their heads")
	}
	s.Companions[1].PushedSHA = "a2"
	if !s.CompanionUnreviewed() || s.UnreviewedCompanion() != "group/a" || s.FullyReviewed() {
		t.Fatalf("group/a unreviewed: got %q", s.UnreviewedCompanion())
	}
	s.Companions[0].PushedSHA = "b2"
	if got := s.UnreviewedCompanion(); got != "group/b" {
		t.Fatalf("UnreviewedCompanion = %q, want the first in list order, group/b", got)
	}
	noProject := RunStatus{PushedSHA: "home", ReviewedSHA: "home", LastResult: RunResultSucceeded,
		Companions: []CompanionRun{{PushedSHA: "x2", ReviewedSHA: "x1"}}}
	if !noProject.CompanionUnreviewed() || noProject.FullyReviewed() {
		t.Fatal("an unreviewed companion without a project still counts as unreviewed")
	}
	s.Companions[0] = CompanionRun{Project: "group/b"}
	s.Companions[1].ReviewedSHA = "a2"
	if s.CompanionUnreviewed() || !s.FullyReviewed() {
		t.Fatal("a companion without a pushed head is not unreviewed")
	}
}

func TestCIStatusDoneWithTwoCompanions(t *testing.T) {
	two := func(home, a, b CIState) *CIStatus {
		return &CIStatus{State: home, Companions: []CompanionCI{
			{Project: "group/a", State: a},
			{Project: "group/b", State: b},
		}}
	}
	for _, tc := range []struct {
		name string
		s    *CIStatus
		want bool
	}{
		{"one red, one pending", two(CIStateSuccess, CIStateFailed, CIStatePending), true},
		{"home red, companions pending", two(CIStateFailed, CIStatePending, CIStatePending), true},
		{"one pending", two(CIStateSuccess, CIStateSuccess, CIStatePending), false},
		{"all green", two(CIStateSuccess, CIStateSuccess, CIStateSuccess), true},
		{"companions green, home pending", two(CIStatePending, CIStateSuccess, CIStateSuccess), false},
		{"no companion", &CIStatus{State: CIStateSuccess}, true},
	} {
		if got := tc.s.Done(); got != tc.want {
			t.Errorf("%s: Done() = %v, want %v", tc.name, got, tc.want)
		}
	}
}
