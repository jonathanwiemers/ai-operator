package v1alpha1

import (
	"reflect"
	"testing"
)

func TestCompanionListReadsSingleFieldAsOneEntry(t *testing.T) {
	a := CompanionSpec{Project: "group/a", Branch: "agent/a"}
	b := CompanionSpec{Project: "group/b", Branch: "agent/b"}
	old := CompanionSpec{Project: "group/old", Branch: "agent/old"}
	for _, tc := range []struct {
		name string
		spec AgentTaskSpec
		want []CompanionSpec
	}{
		{"none", AgentTaskSpec{}, nil},
		{"single", AgentTaskSpec{Companion: &old}, []CompanionSpec{old}},
		{"list", AgentTaskSpec{Companions: []CompanionSpec{a, b}}, []CompanionSpec{a, b}},
		{"list wins", AgentTaskSpec{Companion: &old, Companions: []CompanionSpec{b}}, []CompanionSpec{b}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.spec.CompanionList()
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("CompanionList() = %+v, want %+v", got, tc.want)
			}
			if len(got) == 1 && tc.spec.Companion != nil && len(tc.spec.Companions) == 0 {
				got[0].Branch = "changed"
				if tc.spec.Companion.Branch == "changed" {
					t.Fatal("CompanionList returned the single field itself")
				}
			}
		})
	}

	s := AgentTaskSpec{Companion: &old, Companions: []CompanionSpec{a, b}}
	if c := s.CompanionSpecFor(" Group/B/ "); c == nil || c.Branch != "agent/b" {
		t.Fatalf("CompanionSpecFor(group/b) = %+v", c)
	}
	if c := s.CompanionSpecFor("group/old"); c != nil {
		t.Fatalf("CompanionSpecFor ignores the single field next to the list, got %+v", c)
	}
	if c := (AgentTaskSpec{Companion: &old}).CompanionSpecFor("GROUP/OLD"); c == nil || c.Branch != "agent/old" {
		t.Fatalf("CompanionSpecFor(old single) = %+v", c)
	}
}

func TestRunStatusCompanionList(t *testing.T) {
	old := CompanionRun{Project: "group/old", PushedSHA: "o1"}
	a := CompanionRun{Project: "group/a", PushedSHA: "a1"}
	if got := (RunStatus{}).CompanionList(); got != nil {
		t.Fatalf("empty = %+v", got)
	}
	if got := (RunStatus{Companion: &old}).CompanionList(); !reflect.DeepEqual(got, []CompanionRun{old}) {
		t.Fatalf("single = %+v", got)
	}
	s := RunStatus{Companion: &old, Companions: []CompanionRun{a}}
	if got := s.CompanionList(); !reflect.DeepEqual(got, []CompanionRun{a}) {
		t.Fatalf("list wins = %+v", got)
	}
	if c := s.CompanionRun("Group/A"); c == nil || c.PushedSHA != "a1" {
		t.Fatalf("CompanionRun(group/a) = %+v", c)
	}
	if c := s.CompanionRun("group/old"); c != nil {
		t.Fatalf("CompanionRun(group/old) = %+v, want nil", c)
	}
}

func TestSetCompanionRun(t *testing.T) {
	old := CompanionRun{Project: "group/old", PushedSHA: "o1"}
	a := CompanionRun{Project: "group/a", PushedSHA: "a1"}
	s := RunStatus{Companion: &old}
	if c := s.FirstCompanion(); c == nil || c.Project != "group/old" {
		t.Fatalf("FirstCompanion(single) = %+v", c)
	}
	s.SetCompanionRun("group/a", &a)
	if s.Companion != nil || !reflect.DeepEqual(s.Companions, []CompanionRun{old, a}) {
		t.Fatalf("add: single %+v, list %+v; want the single entry moved to the list", s.Companion, s.Companions)
	}
	a2 := CompanionRun{Project: "group/a", PushedSHA: "a2"}
	s.SetCompanionRun("GROUP/A", &a2)
	if !reflect.DeepEqual(s.Companions, []CompanionRun{old, a2}) {
		t.Fatalf("replace: %+v", s.Companions)
	}
	s.SetCompanionRun("group/old", nil)
	if !reflect.DeepEqual(s.Companions, []CompanionRun{a2}) {
		t.Fatalf("remove: %+v", s.Companions)
	}
	if c := s.FirstCompanion(); c == nil || c.PushedSHA != "a2" {
		t.Fatalf("FirstCompanion = %+v", c)
	}
	s.SetCompanionRun("group/a", nil)
	if s.Companions != nil || s.Companion != nil || s.FirstCompanion() != nil {
		t.Fatalf("remove last: %+v", s)
	}
	s = RunStatus{Companion: &old}
	s.SetCompanionRun("group/old", nil)
	if s.Companion != nil || s.Companions != nil {
		t.Fatalf("remove single: %+v", s)
	}
}

func TestCIStatusCompanionList(t *testing.T) {
	var nilStatus *CIStatus
	if nilStatus.CompanionList() != nil || nilStatus.CompanionCI("group/a") != nil {
		t.Fatal("a nil CIStatus has no companions")
	}
	old := CompanionCI{SHA: "o1", State: CIStatePending}
	s := &CIStatus{Companion: &old}
	if got := s.CompanionList(); !reflect.DeepEqual(got, []CompanionCI{old}) {
		t.Fatalf("single = %+v", got)
	}
	if c := s.CompanionCI("group/any"); c == nil || c.SHA != "o1" {
		t.Fatalf("single without project matches any project, got %+v", c)
	}
	s.Companion.Project = "group/old"
	if c := s.CompanionCI("group/other"); c != nil {
		t.Fatalf("single with another project = %+v, want nil", c)
	}
	if c := s.CompanionCI("Group/Old"); c == nil {
		t.Fatal("single with its project not found")
	}

	a := CompanionCI{Project: "group/a", SHA: "a1", State: CIStateSuccess}
	s.Companions = []CompanionCI{a}
	if got := s.CompanionList(); !reflect.DeepEqual(got, []CompanionCI{a}) {
		t.Fatalf("list wins = %+v", got)
	}
	if c := s.CompanionCI("group/old"); c != nil {
		t.Fatalf("CompanionCI ignores the single field next to the list, got %+v", c)
	}
	if c := s.CompanionCI("group/a"); c == nil || c.SHA != "a1" {
		t.Fatalf("CompanionCI(group/a) = %+v", c)
	}
}

func TestMissingCompanionList(t *testing.T) {
	for _, tc := range []struct {
		name string
		p    PlannedIssue
		want []string
	}{
		{"none", PlannedIssue{}, nil},
		{"single", PlannedIssue{MissingCompanion: "group/old"}, []string{"group/old"}},
		{"list wins", PlannedIssue{MissingCompanion: "group/old", MissingCompanions: []MissingCompanion{{Project: "group/a"}, {Project: "group/b", Target: true}}}, []string{"group/a", "group/b"}},
	} {
		if got := tc.p.MissingCompanionList(); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: MissingCompanionList() = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestReviewHeadsAndKeySortedByProject(t *testing.T) {
	if got := ReviewHeads("h"); got != "h" {
		t.Fatalf("ReviewHeads(h) = %q", got)
	}
	if got := ReviewHeads("h", "", "b1", "", "a1"); got != "h+b1+a1" {
		t.Fatalf("ReviewHeads keeps the given order and skips empty heads, got %q", got)
	}

	// One companion, old single field: byte-identical to the key before lists.
	single := RunStatus{PushedSHA: "home", Companion: &CompanionRun{Project: "group/infra", PushedSHA: "c1"}}
	if got := single.ReviewKey(); got != "home+c1" {
		t.Fatalf("single ReviewKey = %q, want home+c1", got)
	}
	listed := RunStatus{PushedSHA: "home", Companions: []CompanionRun{{Project: "group/infra", PushedSHA: "c1"}}}
	if listed.ReviewKey() != single.ReviewKey() {
		t.Fatalf("one-entry list key %q differs from the single field's %q", listed.ReviewKey(), single.ReviewKey())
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
		Companion: &CompanionRun{PushedSHA: "x2", ReviewedSHA: "x1"}}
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
		{"old single pending", &CIStatus{State: CIStateSuccess, Companion: &CompanionCI{State: CIStatePending}}, false},
		{"old single red", &CIStatus{State: CIStatePending, Companion: &CompanionCI{State: CIStateFailed}}, true},
		{"no companion", &CIStatus{State: CIStateSuccess}, true},
	} {
		if got := tc.s.Done(); got != tc.want {
			t.Errorf("%s: Done() = %v, want %v", tc.name, got, tc.want)
		}
	}
}
