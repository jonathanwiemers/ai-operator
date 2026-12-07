package rules

import (
	"strings"
	"testing"
)

func TestRepos(t *testing.T) {
	desc := strings.Join([]string{
		"/agent spec",
		"/agent repo example/infra",
		"  /agent repo https://gitlab.com/example/Orbit/-/tree/main merge  ",
		"/agent repo https://gitlab.com/example/other.git MERGE\r",
		"/agent repo",
		"/agent repo example/infra merge",
		"/agent repo example/x please",
		"/agent repo infra",
		"/agent repo a/b c d",
		"/agent repository x/y",
		"Also see /agent repo x/y",
		"/agent repo ftp://gitlab.com/a/b",
		"/agent repo ../etc",
		"Build it.",
	}, "\n")
	got := Repos(desc, "/agent")
	want := []RepoLine{
		{Project: "example/infra", Raw: "/agent repo example/infra"},
		{Project: "example/orbit", Merge: true, Raw: "/agent repo https://gitlab.com/example/Orbit/-/tree/main merge"},
		{Project: "example/other", Merge: true, Raw: "/agent repo https://gitlab.com/example/other.git MERGE"},
		{Raw: "/agent repo", Problem: "write"},
		{Raw: "/agent repo example/infra merge", Problem: "repeats the line"},
		{Raw: "/agent repo example/x please", Problem: "only `merge`"},
		{Raw: "/agent repo infra", Problem: "no project path"},
		{Raw: "/agent repo a/b c d", Problem: "write"},
		{Raw: "/agent repo ftp://gitlab.com/a/b", Problem: "no project path"},
		{Raw: "/agent repo ../etc", Problem: "no project path"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d lines, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		g := got[i]
		if g.Project != w.Project || g.Merge != w.Merge || g.Raw != w.Raw || (w.Problem == "") != (g.Problem == "") || !strings.Contains(g.Problem, w.Problem) {
			t.Errorf("line %d: got %+v, want %+v", i, g, w)
		}
	}
	if got := Repos("/agent spec\nBuild it.", "/agent"); got != nil {
		t.Errorf("no repo lines: %+v", got)
	}
}

func TestProjectPath(t *testing.T) {
	for in, want := range map[string]string{
		"example/infra":                          "example/infra",
		"/Example/Infra/":                        "example/infra",
		"https://gitlab.com/example/infra":       "example/infra",
		"https://gitlab.com/example/infra/":      "example/infra",
		"https://gitlab.com/example/infra.git":   "example/infra",
		"https://gitlab.com/example/infra/-/mrs": "example/infra",
		"https://gitlab.example/example/infra/-": "example/infra",
		"http://gitlab.local:8080/a/b?x=1":       "a/b",
		"cluster":                                "",
		"https://gitlab.com/cluster":             "",
		"https://gitlab.com/":                    "",
		"ssh://git@gitlab.com/a/b":               "",
		"a/../b":                                 "",
		"a/b c":                                  "",
		"a//b":                                   "",
		"a/-b":                                   "",
		"":                                       "",
	} {
		got, ok := ProjectPath(in)
		if got != want || ok != (want != "") {
			t.Errorf("ProjectPath(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
}

// The repo lines stay in the spec, so changing one changes the spec
// task's description hash.
func TestRepoLinesArePartOfTheSpec(t *testing.T) {
	desc := spec + "\n/agent repo a/b merge\n/agent owners @alice"
	if got := Spec(desc, "/agent"); !strings.Contains(got, "/agent repo a/b merge") {
		t.Fatalf("the repo line must stay in the spec: %q", got)
	}
	if Spec(desc, "/agent") == Spec(strings.Replace(desc, " merge", "", 1), "/agent") {
		t.Fatal("dropping merge must change the spec")
	}
}

func TestAddRepo(t *testing.T) {
	for _, c := range []struct {
		name, desc string
		merge      bool
		want       string
	}{
		{"after the operator lines", "/agent spec\n/agent autopilot\n\n# Title\n\n/agent not an operator line here\n", true,
			"/agent spec\n/agent autopilot\n/agent repo group/cluster merge\n\n# Title\n\n/agent not an operator line here\n"},
		{"after blank lines between them", "\n/agent spec\n\n/agent repo other/one\nText", false,
			"\n/agent spec\n\n/agent repo other/one\n/agent repo group/cluster\nText"},
		{"only operator lines", "/agent spec", false, "/agent spec\n/agent repo group/cluster\n"},
		{"CRLF", "/agent spec\r\nText", false, "/agent spec\r\n/agent repo group/cluster\r\nText"},
		{"no operator lines", "# Title\n", false, "/agent repo group/cluster\n\n# Title\n"},
		{"empty", "", true, "/agent repo group/cluster merge"},
		{"line exists", "/agent spec\n/agent repo https://gitlab.com/Group/Cluster\n", true, "/agent spec\n/agent repo https://gitlab.com/Group/Cluster\n"},
	} {
		if got := AddRepo(c.desc, "/agent", "group/cluster", c.merge); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
