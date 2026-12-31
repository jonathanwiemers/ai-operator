package runner

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"k8s.io/apimachinery/pkg/types"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

func TestIssueBriefGoal(t *testing.T) {
	for _, tc := range []struct{ name, desc, want string }{
		{"first paragraph, its lines joined", "Pay with\n**PayPal** in `cart`.\n\nMore.", "Pay with **PayPal** in `cart`."},
		{"ends at a list", "Pay with PayPal:\n- a button", "Pay with PayPal:"},
		{"windows line ends", "One.\r\n\r\nTwo.", "One."},
		{"headings", "# Title\n## Goal\n**Context**\n\nTitle two\n===\n\nTitle three\n---\nPay.", "Pay."},
		{"lists with wrapped and indented lines", "- a\nwrapped\n\n  second paragraph\n1. b\n\nPay.", "Pay."},
		{"tables, quotes and lines", "| a | b |\n|---|---|\n\n> quoted\n\n***\n\nPay.", "Pay."},
		{"code fences", "```sh\necho no\n\nno\n```\n~~~~\n~~~\nno\n~~~~\n    indented\n\nPay.", "Pay."},
		{"a code span at the start is prose", "```make``` builds it.", "```make``` builds it."},
		{"comments", "<!-- one\n\ntwo --> <!-- ai-operator:key=api -->\n\nPay<!-- hidden --> `<!-- shown -->`.", "Pay `<!-- shown -->`."},
		{"an open comment hides the rest", "<!-- Pay.", ""},
		{"HTML", "<details>\n<summary>More</summary>\n\nPay.", "Pay."},
		{"quick actions", "/label ~bug\n/agent autopilot\n\n/api/pay answers.", "/api/pay answers."},
		{"links", "Closes #42\n[Mock-up](https://example.com/a), ![x](/uploads/1.png)\nMilestone: group/app%3\n<https://example.com>\n\nSee [the guide](https://example.com) first.", "See [the guide](https://example.com) first."},
		{"the operator's lines", "**Release:** not after this issue\n\n**Split:** too big\n\nTier: **strong** (opus)\n\n### Depends on\n\n- #3\n\n_The planning agent's decisions are in a comment below._", ""},
	} {
		got := ""
		if b := issueBrief(tc.desc); b != nil {
			got = b.Goal
		}
		if got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestIssueBriefAcceptance(t *testing.T) {
	for _, tc := range []struct {
		name, desc string
		want       []string
	}{
		{"markers and tasks", "## Acceptance criteria\n\n- a `x`\n* b\n+ c\n1. d\n2) e\n- [ ] f\n- [x] g", []string{"a `x`", "b", "c", "d", "e", "f", "g"}},
		{"any level, case and a colon", "#### ACCEPTANCE Scenarios:\n- a", []string{"a"}},
		{"numbered and closed heading", "## 3. Acceptance ##\n- a", []string{"a"}},
		{"setext heading", "Acceptance\n---\n- a", []string{"a"}},
		{"bold line", "**Acceptance:**\n- a\n\n**Test plan**\n- no", []string{"a"}},
		{"bold line, colon behind", "__Acceptance__:\n- a\n### Next\n- no", []string{"a"}},
		{"up to a heading of its level", "### Acceptance\n- a\n#### Phone\n- b\n### Test plan\n- no", []string{"a", "b"}},
		{"up to a heading above", "### Acceptance\n- a\n## Test plan\n- no", []string{"a"}},
		{"two sections", "## Acceptance\n- a\n## Plan\n- no\n## Acceptance scenarios\n- b", []string{"a", "b"}},
		{"not the lists the operator adds", "## Acceptance\n- a\n\n**Release:** not after this issue\n\n### Depends on\n\n- #3\n\n### Open questions\n\n1. Why?", []string{"a"}},
		{"continuation lines", "## Acceptance\n- a\nwrapped\n  and indented\n\n  own paragraph\n\nNot an item.\n- b", []string{"a wrapped and indented own paragraph", "b"}},
		{"nested items are joined", "## Acceptance\n- Export works for:\n  - csv\n    - utf-8\n  - json\n- b", []string{"Export works for: csv; utf-8; json", "b"}},
		{"an indented list is not nested", "## Acceptance\n  - a\n  - b", []string{"a", "b"}},
		{"code in an item", "## Acceptance\n- a\n  ```\n  - no\n  ```\n- b", []string{"a", "b"}},
		{"empty items", "## Acceptance\n-\n- a", []string{"a"}},
		{"another heading, and prose", "## Accepted risks\n- no\n## Acceptance\nIt works.", nil},
	} {
		var got []string
		if b := issueBrief("Goal.\n\n" + tc.desc); b != nil {
			got = b.Acceptance
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestIssueBriefIsNilWithoutGoalAndPoints(t *testing.T) {
	for _, desc := range []string{"", "## Plan\n\n- a\n\n<!-- ai-operator:key=a -->"} {
		if b := issueBrief(desc); b != nil {
			t.Errorf("%q: %+v, want nil", desc, b)
		}
	}
}

// What the schema refuses would fail the whole status patch.
func TestIssueBriefStaysInsideTheSchemasBounds(t *testing.T) {
	long := strings.Repeat("ü`<", 400)
	b := issueBrief(long + "\n\n## Acceptance\n" + strings.Repeat("- "+long+"\n", 20))
	if n := utf8.RuneCountInString(b.Goal); n > aiv1.MaxBriefGoal || !utf8.ValidString(b.Goal) || !strings.HasSuffix(b.Goal, "…") {
		t.Errorf("goal has %d characters: %q", n, b.Goal)
	}
	if len(b.Acceptance) != aiv1.MaxBriefAcceptance {
		t.Fatalf("%d points, want %d", len(b.Acceptance), aiv1.MaxBriefAcceptance)
	}
	if n := utf8.RuneCountInString(b.Acceptance[0]); n > aiv1.MaxBriefPoint || !strings.HasSuffix(b.Acceptance[0], "…") {
		t.Errorf("a point has %d characters", n)
	}
}

// lookingEngine calls look before each call of the implementer.
type lookingEngine struct {
	scriptedEngine
	look func()
}

func (l *lookingEngine) Run(ctx context.Context, inv Invocation) (*Result, error) {
	if !inv.ReadOnly && inv.JSONSchema != describeSchema {
		l.look()
	}
	return l.scriptedEngine.Run(ctx, inv)
}

func TestRunShowsTheIssuesBriefWhileItWorks(t *testing.T) {
	var during *aiv1.IssueBrief
	engine := &lookingEngine{}
	e := newLimitEnv(t, engine)
	engine.look = func() { during = e.task().Status.Run.Brief }
	e.gl.Issues[42].Description = "Pay with PayPal.\n\n## Acceptance\n- The button shows."
	e.step()
	if want := (&aiv1.IssueBrief{Goal: "Pay with PayPal.", Acceptance: []string{"The button shows."}}); fmt.Sprint(during) != fmt.Sprint(want) {
		t.Fatalf("brief during the run %v, want %v", during, want)
	}
	// The next run works on what the description says then.
	e.gl.Issues[42].Description = "- no goal"
	e.requestRun(nil)
	e.step()
	if b := e.task().Status.Run.Brief; during != nil || b != nil {
		t.Fatalf("brief %v, afterwards %v, want none", during, b)
	}
}

// The plan's briefs are for the Desk: no prompt grows by them.
func TestPilotStateLeavesOutTheBriefs(t *testing.T) {
	e := newPilotEnv(t, "")
	ctx := context.Background()
	spec := mustGet[aiv1.AgentTask](t, e.k8s, types.NamespacedName{Namespace: "agents", Name: "shop-spec-m3-checkout-v2"})
	spec.Status.Plan = []aiv1.PlannedIssue{{Key: "api", IID: 1, Title: "API", Brief: &aiv1.IssueBrief{Goal: "Only in the brief."}}}
	if err := e.k8s.Status().Update(ctx, spec); err != nil {
		t.Fatal(err)
	}
	project := mustGet[aiv1.AgentProject](t, e.k8s, types.NamespacedName{Namespace: "agents", Name: "shop"})
	state, _, _, err := e.r.pilotState(ctx, e.gl, new(e.task(t)), project, project.Spec)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(state, `"key": "api"`) || strings.Contains(state, "Only in the brief.") || strings.Contains(state, `"brief"`) {
		t.Errorf("the plan belongs to the state, its briefs do not:\n%s", state)
	}
}
