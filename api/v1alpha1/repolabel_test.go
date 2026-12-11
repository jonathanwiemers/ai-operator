package v1alpha1

import "testing"

func TestRepoLabelProject(t *testing.T) {
	for _, c := range []struct {
		label, project string
		ok             bool
	}{
		{"agent-repo:g/a", "g/a", true},
		{"agent-repo::g/c", "g/c", true},
		{"agent-repo:", "", true},
		{"agent::review", "", false},
		{"agent-repos:g/a", "", false},
	} {
		if p, ok := RepoLabelProject(c.label); p != c.project || ok != c.ok {
			t.Errorf("RepoLabelProject(%q) = %q, %v; want %q, %v", c.label, p, ok, c.project, c.ok)
		}
	}
	if got := RepoLabel("g/a"); got != "agent-repo:g/a" {
		t.Errorf("RepoLabel = %q", got)
	}
}
