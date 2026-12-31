package runner

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/types"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
)

func TestIssueBriefGoal(t *testing.T) {
	for _, tc := range []struct{ name, desc, want string }{
		{"first paragraph, its lines joined", "Pay with\n**PayPal** in `cart`.\n\nMore.", "Pay with **PayPal** in `cart`."},
		{"ends at a list", "Pay with PayPal:\n- a button", "Pay with PayPal:"},
		{"windows line ends", "One.\r\n\r\nTwo.", "One."},
		{"headings", "Title\n===\n## Context\n**Why**\nPay.", "Pay."},

		// The section "Goal" wins.
		{"goal section", "Pay later.\n## Context\nNo.\n## Goal\n\nPay\nnow.\n\nMore.", "Pay now."},
		{"goal heading, numbered, closed, with a colon", "Pay later.\n#### 2. GOALS: ####\nPay now.", "Pay now."},
		{"bold goal line", "Pay later.\n\n**Goal**:\nPay now.", "Pay now."},
		{"goal label", "Implements R1.\n**Goal:** Pay\nnow.\n\nMore.", "Pay now."},
		{"goal list", "Pay later.\n## Goal\n1. Pay now.\n2. Pay by\n   card\n   - Visa\n\n3. or cash\n\nMore.\n- no", "Pay now. Pay by card; Visa; or cash"},
		{"prose of a goal before its list", "## Goal\nPay now.\n- no", "Pay now."},
		{"goal below another heading of its section", "## Goal\n### For users\nPay now.", "Pay now."},
		{"empty goal section", "Pay later.\n## Goal\n\n## Context\nNo.", "Pay later."},
		{"no goal section", "Pay later.\n## Goal state\nNo.\n## Non-goals\nNo.", "Pay later."},

		// What stands before the first heading, but not the place in the plan.
		{"nothing after a heading when something stands before it", "Implements R1.\n## Context\nNo.", ""},
		{"also after a list", "- a\n## Context\nNo.", ""},
		{"a label is no goal", "**Hard rule (D6):** no score is deleted by age.\n\n**Note**: no.\n## Context\nNo.", ""},
		{"first section only", "# Title\n## Context\n- a\n# Plan\nNo.", ""},
		{"links before the first heading are nothing", "Part of #12\n/label ~bug\n<!-- x -->\n## Problem\nPayPal fails.", "PayPal fails."},
		{"no goal in the acceptance section", "## Acceptance\nIt works.", ""},
		{"words that only look like a place", "Release notes show the price.", "Release notes show the price."},

		// Openings of real issues.
		{"ai-operator 1281", "Implements R1 to R5 of the milestone, in one merge request.\n\n## Context\n\nThe wizard shows Back and Next.", ""},
		{"ai-operator 1274", "Implements all of the milestone \"Desk: tables\": R1 to R8, Acceptance 1 to 10. One release, one merge request.\n\n## Goal\n\n1. Every place on the Desk says what is going on.\n2. The same run has the same state.\n\n## Context\n\nNo.", "Every place on the Desk says what is going on. The same run has the same state."},
		{"ai-operator 1268", "Implements **R6, R7** and this release's part of **R8**. It builds on release 1.\n\n## Goal\n\nThe sidebar and the Overview say in one line per project what is going on.\n\n## Context", "The sidebar and the Overview say in one line per project what is going on."},
		{"ai-operator 1267", "Implements **R1**. This is release 1.\n\n## Goal\n\n- When a command hangs, the pilot restarts the run.\n- A command that is only slow is not restarted.\n", "When a command hangs, the pilot restarts the run. A command that is only slow is not restarted."},
		{"Bloop 1375", "Release 5 and the last issue of the milestone \"Leaner images\". Implements **R7** and closes the spec.\n\n## Context\n\nNo.", ""},
		{"Bloop 1373", "Last part of release 3 of the milestone \"Leaner images\". Completes **R4 (#236)**.\n\n## Context\n\nNo.", ""},
		{"Bloop 1367", "Implements the **first step of R10** of the milestone.\n\nAfter this release every server accepts both kinds of token.\n\n## Context\n\nNo.", "After this release every server accepts both kinds of token."},
		{"Bloop 1365", "Implements **R7** of the milestone \"Safer and faster lobby\". Paths are in `crates/server-lobby/`.\n\nPart 1 of 2 of the database release; `db-upkeep` is the second.\n\n## Context\n\nNo.", ""},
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

func TestIssueBriefCountsThePointsLeftOut(t *testing.T) {
	b := issueBrief("## Acceptance\n" + strings.Repeat("- a\n", 20) + "-\n")
	if len(b.Acceptance) != aiv1.MaxBriefAcceptance || b.AcceptanceLeftOut != 20-aiv1.MaxBriefAcceptance {
		t.Fatalf("%d points and %d left out of 20, want %d", len(b.Acceptance), b.AcceptanceLeftOut, aiv1.MaxBriefAcceptance)
	}
}

// Text that is cut anyway is not collected: adding to it line by line would
// take quadratic time.
func TestExtendStopsBehindTheLongestText(t *testing.T) {
	text := ""
	for range 10 * aiv1.MaxBriefGoal {
		extend(&text, " ", "abc")
	}
	if len(text) <= aiv1.MaxBriefGoal || len(text) > aiv1.MaxBriefGoal+4 {
		t.Errorf("%d bytes, want just more than %d", len(text), aiv1.MaxBriefGoal)
	}
}

// A long description takes milliseconds. With quadratic time these take
// minutes together, so the guard is far from both, also with -race.
func TestIssueBriefReadsLongDescriptions(t *testing.T) {
	const size = 128 << 10
	descriptions := map[string]string{}
	for _, shape := range []string{"[#1", "[a](#1 ", "[a](", "https://a#1 ", "```", "`", "<!--", "<!-- -->", "~~~\n", "a\n", "- a\n", "  - a\n", " ", "\t", "**", "#", "# a\n", "Goal: a\n"} {
		long := strings.Repeat(shape, size/len(shape))
		descriptions[shape] = long
	}
	for _, shape := range []string{"a\n", "- a\n", "  - a\n"} {
		long := strings.Repeat(shape, size/len(shape))
		descriptions["point, then "+shape] = "## Acceptance\n- a\n" + long
		descriptions["goal, then "+shape] = "## Goal\n- a\n" + long
	}
	done, reading := make(chan struct{}), atomic.Value{}
	go func() {
		defer close(done)
		for name, d := range descriptions {
			reading.Store(name)
			issueBrief(d)
		}
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Minute):
		t.Fatalf("still reading %q", reading.Load())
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

// Every run starts with recordBrief: without a change it must not wake the
// controllers.
func TestBriefIsWrittenOnlyWhenItChanged(t *testing.T) {
	e := newLimitEnv(t, &scriptedEngine{})
	record := func(goal string) string {
		task := e.task()
		run := &implementRun{r: e.r, task: &task, issue: &gitlab.Issue{Description: goal}}
		run.recordBrief(context.Background())
		return e.task().ResourceVersion
	}
	first := record("Pay with PayPal.")
	if again := record("Pay with PayPal."); again != first {
		t.Error("the same brief is written again")
	}
	if changed := record("Pay with a card."); changed == first {
		t.Error("a changed brief is not written")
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
