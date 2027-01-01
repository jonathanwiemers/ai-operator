package rules

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

// planner is the Requirements section and the Suggested order of the
// milestone planner's description (13 requirements).
const planner = `## Requirements

### Groundwork (Go)

- **R1** ` + "`AgentPlan`" + ` CRD types, ` + "`make generate manifests`" + `, chart RBAC for
  the UI writer (Decision 1). No controller yet.
- **R2** Config: plan.idleTimeout, plan.retention (Decision 7).
- **R3** Migration: chat_messages.plan column; tests.

### Operator and runner (Go)

- **R4** Plan controller: pod lifecycle (Decisions 2, 6).
- **R5** Chat dispatch for plan targets onto the plan pod (Decision 3).
- **R6** Runner plan turn: resume session, budget cap (Decisions 2–4, 7).

### UI server (Go)

- **R7** Plan endpoints; view structs, ` + "`make ts-types`" + `.
- **R8** Create milestone from a plan (Decision 8), sharing code with
  createFollowUp; tests with a fake GitLab.
- **R9** Estimate endpoint (Decision 10) with store query and tests.

### Web

- **R10** Plans list page and entry points (Decision 11).
- **R11** Plan page: chat, draft editor, newer-draft diff (Decision 5).
- **R12** Create dialog with toggles and the estimate (Decisions 8, 10).

### Docs

- **R13** docs/ui.md (Planner); close #47 with a link.

## Constraints

- Under 50 production lines per MR; Go and web in separate MRs; R1–R3 first.

## Suggested order

R1, R2, R3 → R4 → R5 → R6 → R7 → R8, R9 → R10 → R11 → R12 → R13.
`

func TestCountRequirements(t *testing.T) {
	for _, c := range []struct {
		name, desc string
		want       int
	}{
		{"empty", "", 0},
		{"bold", "- **R1** One\n- **R2** Two", 2},
		{"plain", "- R1 One\n* R2 Two\n+ R3 Three", 3},
		{"colon", "R1: One\n  R2: Two", 2},
		{"numbered", "1. R1 One\n2) **R2** Two", 2},
		{"table", "| R | What |\n|---|---|\n| R1 One | a |\n| **R2** Two | b |", 2},
		{"duplicates", "- **R1** One\n- R1 again\n- R01 padded", 1},
		{"prose", "Like R1 before, see R3.\n- Depends on R2.\n- **R4** Real", 1},
		{"not an ID", "- Rx\n- R1a\n- Release\nRR1", 0},
		{"fenced", "- R1 One\n```\n- R2 code\n```\n~~~md\nR3: code\n~~~\n- R4 Four", 2},
		{"unclosed fence", "- R1 One\n```\n- R2 code", 1},
		{"planner", planner, 13},
	} {
		if got := CountRequirements(c.desc); got != c.want {
			t.Errorf("%s: CountRequirements = %d, want %d", c.name, got, c.want)
		}
	}
}

func TestCountRequirementsSpec(t *testing.T) {
	b, err := os.ReadFile("../../docs/specs/desk-queue-closeout.spec.md")
	if err != nil {
		t.Fatal(err)
	}
	if got := CountRequirements(string(b)); got != 8 {
		t.Errorf("desk-queue-closeout: CountRequirements = %d, want 8", got)
	}
}

func TestRequirements(t *testing.T) {
	desc := "## Requirements\n\nR0: zero\n- **R1** `status.a[]. B` gets [two](https://x.y/z). Each *change* counts,\n  see R3.\n\n  More.\n" +
		"- **R2 Bold title.** Then text.\n| R3 | Login | a page |\n|---|---|\n### Web\n\nProse.\n\n1. R04: e.g. this _and_ snake_case_name\n" +
		"```\n- R9 code\n# not a heading\n```\n- R5 " + strings.Repeat("é", 130) + "\n## Suggested order\n\nR1 → R2\n\nafter\n"
	want := []Requirement{
		{"0", "zero", "zero"},
		{"1", "status.a[]. B gets two.", "`status.a[]. B` gets [two](https://x.y/z). Each *change* counts,\n  see R3.\n\n  More."},
		{"2", "Bold title.", "Bold title.** Then text."},
		{"3", "Login", ""},
		{"4", "e.g. this and snake_case_name", "e.g. this _and_ snake_case_name\n```\n- R9 code\n# not a heading\n```"},
		{"5", strings.Repeat("é", 119) + "…", strings.Repeat("é", 130)},
	}
	got := Requirements(desc)
	if len(got) != len(want) {
		t.Fatalf("got %d: %+v", len(got), got)
	}
	for i, w := range want {
		if got[i].Number != w.Number || got[i].Title != w.Title || w.Text != "" && got[i].Text != w.Text {
			t.Errorf("R%s:\n%+v\nwant\n%+v", w.Number, got[i], w)
		}
	}
}

func TestCompareRequirements(t *testing.T) {
	base := "- R1 Page\n- R2 List. Old words.\n- R3 Export\n"
	for _, c := range []struct {
		name, now string
		changes   []string
		removed   string
	}{
		{"unchanged, other whitespace", "- **R1**  Page\n\n- R2 List.\n  Old words.\n- R3 Export", []string{"", "", ""}, ""},
		{"added", base + "- R4 Search", []string{"", "", "", "new"}, ""},
		{"reworded", "- R1 Page\n- R2 List. New words.\n- R3 Download", []string{"", "changed", "changed"}, ""},
		{"reordered", "- R3 Export\n- R1 Page\n- R2 List. Old words.", []string{"", "", ""}, ""},
		{"renumbered by one put in", "- R1 Login\n- R2 Page\n- R3 List. Old words.\n- R4 Export", []string{"new", "", "", ""}, ""},
		{"renumbered and reworded", "- R1 List. New words.\n- R2 Page\n- R3 Export", []string{"changed", "", ""}, ""},
		{"removed", "- R1 Page\n- R2 Export", []string{"", ""}, "2"},
		{"removed all", "Only text.", []string{}, "123"},
		{"equal texts", "- R1 Page\n- R2 Page\n- R3 Export", []string{"", "changed", ""}, ""},
	} {
		changes, removed := CompareRequirements(Requirements(base), Requirements(c.now))
		var gone strings.Builder
		for _, r := range removed {
			gone.WriteString(r.Number)
		}
		if !slices.Equal(changes, c.changes) || gone.String() != c.removed {
			t.Errorf("%s: %q, removed %q; want %q, %q", c.name, changes, gone.String(), c.changes, c.removed)
		}
	}
}

// A draft of the largest size with a requirement per line, all of them other ones
// than before, once took 12 seconds to compare. Allocations do not depend on the
// machine: they grow with the number of requirements, not with its square.
func TestCompareRequirementsMany(t *testing.T) {
	many := func(from int, text string) []Requirement {
		var b strings.Builder
		for i := range 7000 {
			fmt.Fprintf(&b, "R%d %s\n", from+i, text)
		}
		return Requirements(b.String())
	}
	before, now := many(1, "x"), many(10000, "y")
	var changes []string
	var removed []Requirement
	allocs := testing.AllocsPerRun(1, func() { changes, removed = CompareRequirements(before, now) })
	if len(changes) != 7000 || changes[0] != RequirementNew || len(removed) != 7000 {
		t.Errorf("%d changes, %d removed; want 7000 new and 7000 removed", len(changes), len(removed))
	}
	if allocs > 30*7000 {
		t.Errorf("%.0f allocations for 7000 requirements", allocs)
	}
}

func TestSameText(t *testing.T) {
	for _, c := range []struct {
		a, b string
		same bool
	}{{"", "", true}, {"", " \n", true}, {"a b", "a\n  b\n", true}, {"a b", "ab", false}, {"a b", "b a", false}} {
		if got := SameText(c.a, c.b); got != c.same {
			t.Errorf("SameText(%q, %q) = %v", c.a, c.b, got)
		}
	}
}
