package marker

import "testing"

func TestDependencyLandedMilestoneDiffersFromTheMR(t *testing.T) {
	if got, want := DependencyLandedMilestone(7), "<!-- ai-operator:dependency-landed milestone=7 -->"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if DependencyLandedMilestone(7) == DependencyLanded(7) {
		t.Fatal("%7 and !7 share a marker")
	}
}
