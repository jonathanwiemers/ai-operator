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

func TestDependencyHandoverMR(t *testing.T) {
	for text, want := range map[string]int64{
		"":                          0,
		"Update zod (Renovate !45)": 0,
		"text\n\n" + DependencyHandover(45) + "\n":                          45,
		DependencyHandover(7) + "\nquoted above\n" + DependencyHandover(45): 45,
		DependencyLanded(45):                                               0,
		"<!-- ai-operator:dependency-handover mr=x -->":                    0,
		"<!-- ai-operator:dependency-handover mr=99999999999999999999 -->": 0,
	} {
		if got := DependencyHandoverMR(text); got != want {
			t.Errorf("%q: got %d, want %d", text, got, want)
		}
	}
}
