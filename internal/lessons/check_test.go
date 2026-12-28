package lessons

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// checkDigest has E1 to E4 of the milestones 1 to 4, and E5 of 1, 2 and 3. E3
// to E5 are CI jobs, the others findings.
func checkDigest() *Digest {
	d := &Digest{}
	for i := range int64(4) {
		d.Items = append(d.Items, Item{Ref: fmt.Sprintf("E%d", i+1), Milestones: []int64{i + 1}})
	}
	d.Items = append(d.Items, Item{Ref: "E5", Milestones: []int64{1, 2, 3}})
	for i := range d.Items {
		if d.Items[i].Kind = store.LessonFinding; i >= 2 {
			d.Items[i].Kind = store.LessonCIJob
		}
	}
	return d
}

func proposal(mutate func(*aiv1.LessonProposal)) aiv1.LessonProposal {
	p := aiv1.LessonProposal{Title: "Name the test command", Target: aiv1.LessonTargetRepo, Files: []string{"CLAUDE.md"},
		Change: "Run `make test-fast`.", Why: "Three milestones failed on it.", Evidence: []string{"E1", "E2", "E3"}, Problem: "The tests fail in CI."}
	if mutate != nil {
		mutate(&p)
	}
	return p
}

func TestLessonCheckOneProposal(t *testing.T) {
	type P = aiv1.LessonProposal
	for name, tc := range map[string]struct {
		mutate   func(*P)
		operator bool
		want     string // in the reason; "" for a valid proposal
	}{
		"valid, exactly 3 milestones":     {},
		"one ref of 3 milestones":         {mutate: func(p *P) { p.Evidence = []string{"E5"} }},
		"no title":                        {mutate: func(p *P) { p.Title = " \n" }, want: "no title"},
		"title without letters":           {mutate: func(p *P) { p.Title = "?!" }, want: "no letters"},
		"title of 120 multi-byte":         {mutate: func(p *P) { p.Title = strings.Repeat("ü", MaxTitle) }},
		"title of 121":                    {mutate: func(p *P) { p.Title = strings.Repeat("ü", MaxTitle+1) }, want: "title has 121 characters, at most 120"},
		"no change":                       {mutate: func(p *P) { p.Change = "" }, want: "no change"},
		"change at its limit":             {mutate: func(p *P) { p.Change = strings.Repeat("→", MaxChange) }},
		"change over its limit":           {mutate: func(p *P) { p.Change = strings.Repeat("→", MaxChange+1) }, want: "change has 2001"},
		"change with a NUL":               {mutate: func(p *P) { p.Change = "a\x00b" }, want: "NUL"},
		"no why":                          {mutate: func(p *P) { p.Why = "" }, want: "no why"},
		"why over its limit":              {mutate: func(p *P) { p.Why = strings.Repeat("x", MaxWhy+1) }, want: "why has 1001"},
		"no problem":                      {mutate: func(p *P) { p.Problem = " \n" }, want: "no problem"},
		"problem of 200 multi-byte":       {mutate: func(p *P) { p.Problem = strings.Repeat("ü", MaxProblem) }},
		"problem of 201":                  {mutate: func(p *P) { p.Problem = strings.Repeat("ü", MaxProblem+1) }, want: "problem has 201 characters, at most 200"},
		"problem with a NUL":              {mutate: func(p *P) { p.Problem = "a\x00b" }, want: "its problem has a NUL"},
		"a cited job":                     {mutate: func(p *P) { p.Jobs = []string{"E3"} }},
		"a job that is not cited":         {mutate: func(p *P) { p.Jobs = []string{"E3", "E4"} }, want: `its job "E4" is not in its evidence`},
		"a job of another kind":           {mutate: func(p *P) { p.Jobs = []string{"E1"} }, want: `its job "E1" is not a CI job`},
		"no target":                       {mutate: func(p *P) { p.Target = "" }, want: "no target"},
		"unknown target":                  {mutate: func(p *P) { p.Target = "cluster" }, want: `unknown target "cluster"`},
		"no files":                        {mutate: func(p *P) { p.Files = nil }, want: "names no files"},
		"too many files":                  {mutate: func(p *P) { p.Files = slices.Repeat([]string{"CLAUDE.md"}, maxFiles+1) }, want: "names 11 files"},
		"a file and a field":              {mutate: func(p *P) { p.Files = []string{"CLAUDE.md", "spec.agents.spec.instructions"} }, want: "next to other places"},
		"one bad file of two":             {mutate: func(p *P) { p.Files = []string{"CLAUDE.md", "main.go"} }, want: `"main.go" is not a place`},
		"no evidence":                     {mutate: func(p *P) { p.Evidence = nil }, want: "no evidence"},
		"unknown ref":                     {mutate: func(p *P) { p.Evidence = []string{"E1", "E2", "E3", "E99"} }, want: `"E99" is not in the digest`},
		"2 milestones":                    {mutate: func(p *P) { p.Evidence = []string{"E1", "E2", "E1"} }, want: "spans 2 milestones, at least 3"},
		"past title":                      {mutate: func(p *P) { p.Title = "Keep MRs small" }, want: "title repeats"},
		"past title written otherwise":    {mutate: func(p *P) { p.Title = "keep  mrs: SMALL!" }, want: "title repeats"},
		"operator while off":              {mutate: func(p *P) { p.Target, p.Files = aiv1.LessonTargetOperator, []string{"prompt:spec"} }, want: "operator proposals are off"},
		"operator while on":               {mutate: func(p *P) { p.Target, p.Files = aiv1.LessonTargetOperator, []string{"prompt:spec"} }, operator: true},
		"operator with a file":            {mutate: func(p *P) { p.Target = aiv1.LessonTargetOperator }, operator: true, want: "with target operator"},
		"operator with an unknown prompt": {mutate: func(p *P) { p.Target, p.Files = aiv1.LessonTargetOperator, []string{"prompt:root"} }, operator: true, want: "with target operator"},
		"repo with a prompt":              {mutate: func(p *P) { p.Files = []string{"prompt:spec"} }, operator: true, want: "with target repo"},
	} {
		t.Run(name, func(t *testing.T) {
			valid, dropped := Check([]aiv1.LessonProposal{proposal(tc.mutate)}, checkDigest(), []string{"Keep MRs small."}, tc.operator)
			if tc.want == "" {
				if len(valid) != 1 || len(dropped) != 0 {
					t.Fatalf("want it valid, dropped: %q", dropped)
				}
				return
			}
			if len(valid) != 0 || len(dropped) != 1 || !strings.Contains(dropped[0], tc.want) {
				t.Fatalf("valid %+v, dropped %q, want a reason with %q", valid, dropped, tc.want)
			}
		})
	}
}

func TestLessonCheckPlaces(t *testing.T) {
	for f, want := range map[string]bool{
		"CLAUDE.md": true, "AGENTS.md": true, "web/CLAUDE.md": true, "a/b/AGENTS.md": true,
		".claude/skills/x/SKILL.md": true, ".agents/a.md": true, ".cursor/rules/go.mdc": true, "skills/x/SKILL.md": true, "docs/guides/a b.md": true,
		"spec.agents.spec.instructions": true, "spec.agents.implement.instructions": true, "spec.agents.review.instructions": true,
		"spec.agents.describe.instructions": true, "spec.agents.pilot.instructions": true, "spec.agents.profiles[strong-2].instructions": true,

		".claude/settings.json": false, ".claude/hooks/x.sh": false, "../x.md": false, "docs/../../x.md": false, "docs/../main.md": false,
		"/etc/CLAUDE.md": false, "/docs/x.md": false, "./CLAUDE.md": false, "docs//x.md": false, "docs/": false, "docs": false, "": false, ".": false,
		"main.go": false, "docs/x.go": false, "README.md": false, "internal/x.md": false, "web/docs/x.md": false, "docsx/a.md": false,
		"claude.md": false, "docs/*.md": false, `docs\x.md`: false, "docs/a\nb.md": false, "docs/`x`.md": false, "docs/\u202ex.md": false,
		"docs/" + strings.Repeat("a", maxPlace) + ".md": false,
		"spec.agents.maxEffort":                         false, "spec.agents.spec.model": false, "spec.agents.lessons.instructions": false,
		"spec.agents.profiles[].instructions": false, "spec.agents.profiles[a].b].instructions": false,
		"spec.agents.spec.instructions\n": false, "xspec.agents.spec.instructions": false,
	} {
		if got := placeProblem(aiv1.LessonTargetRepo, []string{f}, true) == ""; got != want {
			t.Errorf("%q allowed: %v, want %v", f, got, want)
		}
	}
	for _, role := range PromptRoles {
		if why := placeProblem(aiv1.LessonTargetOperator, []string{"prompt:" + role}, true); why != "" {
			t.Errorf("prompt:%s: %s", role, why)
		}
	}
}

func TestLessonCheckTheAnswer(t *testing.T) {
	var in []aiv1.LessonProposal
	for i := range MaxProposals {
		in = append(in, proposal(func(p *aiv1.LessonProposal) { p.Title = fmt.Sprintf(" Rule\n%d ", i) }))
	}
	in[0].Evidence, in[0].Jobs, in[0].Problem = []string{"E1", "E1", "E2", "E3"}, []string{"E3", "E3"}, " It\nfails "
	valid, dropped := Check(in, checkDigest(), nil, false)
	if len(valid) != MaxProposals || len(dropped) != 0 {
		t.Fatalf("exactly %d are valid: %d, dropped %q", MaxProposals, len(valid), dropped)
	}
	if valid[0].Title != "Rule 0" || !slices.Equal(valid[0].Evidence, []string{"E1", "E2", "E3"}) {
		t.Fatalf("one line, no repeated refs: %+v", valid[0])
	}

	if valid[0].Problem != "It fails" || !slices.Equal(valid[0].Jobs, []string{"E3"}) || len(valid[1].Jobs) != 0 {
		t.Fatalf("problem on one line, no repeated jobs: %+v, %+v", valid[0], valid[1])
	}

	in[1].Title = "rule-0"
	in = append(in, proposal(nil))
	valid, dropped = Check(in, checkDigest(), nil, false)
	if len(valid) != 4 || len(dropped) != 2 || dropped[0] != `"rule-0": its title repeats another proposal` || !strings.Contains(dropped[1], "only the first 5") {
		t.Fatalf("a repeated title and the sixth: %d valid, dropped %q", len(valid), dropped)
	}

	if valid, dropped = Check(nil, checkDigest(), nil, false); len(valid)+len(dropped) != 0 {
		t.Fatalf("an empty answer: %v %v", valid, dropped)
	}
}

func TestSummary(t *testing.T) {
	for want, res := range map[string]*aiv1.LessonsResult{
		"0 proposals": {},
		"1 proposal, 2 dropped: it has no title; it has no why": {Proposals: make([]aiv1.LessonProposal, 1),
			Dropped: []string{"it has no title", "it has no why"}},
		"3 proposals": {Proposals: make([]aiv1.LessonProposal, 3)},
	} {
		if got := Summary(res); got != want {
			t.Errorf("Summary = %q, want %q", got, want)
		}
	}
	if got := Summary(&aiv1.LessonsResult{Dropped: []string{strings.Repeat("ä", 2000)}}); len(got) > MaxOutcome+len("…") {
		t.Errorf("%d bytes, status.lessons.lastOutcome would refuse it", len(got))
	}
}

func TestPrompts(t *testing.T) {
	got := Prompts([]string{"prompt:spec", "CLAUDE.md", "prompt:nobody", "prompt:review"})
	if want := []string{"spec", "review"}; !slices.Equal(got, want) {
		t.Errorf("Prompts = %q, want %q", got, want)
	}
}
