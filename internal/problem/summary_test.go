package problem

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

func summaryInput(kind string, iid int64) SummaryInput {
	in := SummaryInput{Entry: aiv1.ProblemStatus{IssueIID: iid, Kind: kind}, Exits: Exits(kind), Workflow: aiv1.AgentProjectSpec{}.WithDefaults().Workflow}
	if iid != 0 {
		in.Facts = Facts{IID: iid, Issue: IssueFacts{IID: iid, Title: "Add login"}, MergeRequest: &MRFacts{IID: 9, PushedSHA: "0123456789ab"}}
	}
	return in
}

func commands(s *aiv1.ProblemSummary) []string {
	var out []string
	for _, f := range s.Fixes {
		if f.Command != "" {
			out = append(out, f.Command)
		}
	}
	return out
}

// Every kind has a sentence of its own that names the issue, and a fix.
func TestSummarizeEveryKind(t *testing.T) {
	kinds := []string{KindBlocked}
	for _, k := range aiv1.PauseKinds {
		kinds = append(kinds, string(k))
	}
	seen := map[string]string{}
	for _, kind := range kinds {
		for _, loose := range []bool{false, true} {
			iid := int64(5)
			if kind != KindBlocked && !aiv1.PauseKind(kind).ItemKind() {
				iid = 0
			}
			in := summaryInput(kind, iid)
			in.Loose = loose
			s := Summarize(in)
			name := fmt.Sprintf("%s loose=%t", kind, loose)
			if whats[kind] == "" || s.What == kind || len(strings.Fields(s.What)) < 4 || !strings.HasSuffix(s.What, ".") || iid != 0 && !strings.Contains(s.What, "#5 (Add login)") {
				t.Errorf("%s: what %q", name, s.What)
			}
			if other := seen[s.What]; other != "" && other != kind {
				t.Errorf("%s reads like %s: %q", name, other, s.What)
			}
			seen[s.What] = kind
			if s.Why == "" || s.By != aiv1.SummaryByOperator || s.Confidence == "" {
				t.Errorf("%s: %+v", name, s)
			}
			// A stuck milestone gets its fixes from its waits.
			if len(s.Fixes) == 0 && kind != string(aiv1.PauseStuck) || len(s.Fixes) > maxFixes {
				t.Errorf("%s: fixes %+v", name, s.Fixes)
			}
			for _, f := range s.Fixes {
				if f.Text == "" || strings.ContainsAny(f.Text+f.Command, "%{}") || utf8.RuneCountInString(f.Text) > aiv1.MaxProblemFixText || loose && strings.Contains(f.Command, "skip") {
					t.Errorf("%s: fix %+v", name, f)
				}
			}
		}
		for _, e := range Exits(kind) {
			if kind != string(aiv1.PauseStuck) && !e.Auto && !e.Prompt && fixTexts[e.ID] == "" {
				t.Errorf("%s: the exit %s has no text", kind, e.ID)
			}
		}
	}
}

func TestSummarizeCommands(t *testing.T) {
	for kind, want := range map[string][]string{
		string(aiv1.PauseCIRed):        {"/agent retry", "/agent retryJobs #5", "/agent rebase #5", "/agent mergeBase #5", "/agent skip #5"},
		string(aiv1.PauseReviewErrors): {"/agent retry", "/agent review", "/agent merge #5 01234567", "/agent skip #5"},
		string(aiv1.PauseStalled):      {"/agent restart", "/agent skip #5"},
		string(aiv1.PauseConfig):       {"/agent resume #5", "/agent skip #5"},
		KindBlocked:                    {"/agent retry", "/agent skip #5"},
	} {
		if got := commands(Summarize(summaryInput(kind, 5))); !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", kind, got, want)
		}
	}
	in := summaryInput(string(aiv1.PauseFindings), 5)
	in.Facts.MergeRequest = nil
	if got := commands(Summarize(in)); slices.ContainsFunc(got, func(c string) bool { return strings.Contains(c, "merge") }) {
		t.Errorf("no head to merge: %q", got)
	}
	in = summaryInput(string(aiv1.PauseStuck), 5)
	in.Asks, in.Reason = true, "Which API?"
	if s := Summarize(in); !slices.Equal(commands(s), []string{"/agent skip #5"}) || s.Fixes[0].Text != "Answer the open question about it" || !strings.Contains(s.Why, "Which API?") {
		t.Errorf("an open question: %+v", s)
	}
}

func TestSummarizeWhy(t *testing.T) {
	in := summaryInput(string(aiv1.PauseCIRed), 5)
	in.Reason = "CI of !9 is red"
	in.Facts.Pipeline = &PipelineFacts{FailedJobs: []JobFacts{{Name: "lint"}, {Name: "test"}}}
	in.Facts.Run = &RunFacts{Error: "exit status 1"}
	in.Facts.Blocked = []int64{6, 7}
	want := "CI of !9 is red. Exit status 1. Failed jobs: `lint`, `test`. #6 and #7 wait for it."
	if s := Summarize(in); s.Why != want || s.Confidence != aiv1.ProblemKnown {
		t.Errorf("%s: %q\nwant %q", s.Confidence, s.Why, want)
	}
	in.Reason, in.Facts.Blocked = "the jobs lint and test failed: exit status 1", nil
	if s := Summarize(in); s.Why != "The jobs lint and test failed: exit status 1." {
		t.Errorf("a fact is said once: %q", s.Why)
	}
	in = summaryInput(string(aiv1.PauseStalled), 5)
	in.Reason = "no log line for 30m"
	if s := Summarize(in); s.Confidence != aiv1.ProblemUnknown || !strings.HasPrefix(s.Why, "No log line for 30m. ") {
		t.Errorf("stalled: %+v", s)
	}
	in = summaryInput(string(aiv1.PauseCycle), 0)
	in.Reason = "the plan has a dependency cycle between #1, #2"
	if s := Summarize(in); s.What != "The plan has a dependency cycle between #1, #2." {
		t.Errorf("a cycle names its issues: %q", s.What)
	}
}

func stuck(waits ...Wait) *aiv1.ProblemSummary {
	in := summaryInput(string(aiv1.PauseStuck), 0)
	in.Waits = waits
	return Summarize(in)
}

func TestSummarizeWaitsForASkippedIssue(t *testing.T) {
	s := stuck(Wait{IID: 14, Kind: WaitSkipped, On: 12}, Wait{IID: 15, Kind: WaitSkipped, On: 12})
	if s.What != "#14 and #15 wait for #12, which was skipped." || s.Confidence != aiv1.ProblemKnown {
		t.Fatalf("%+v", s)
	}
	if got, want := commands(s), []string{"/agent unskip #12", "/agent startAnyway #14", "/agent startAnyway #15"}; !slices.Equal(got, want) {
		t.Fatalf("fixes %q, want %q", got, want)
	}
	if s := stuck(Wait{IID: 14, Kind: WaitSkipped, On: 12, Closed: true}); !strings.HasPrefix(s.Fixes[0].Text, "Reopen #12") {
		t.Errorf("a closed issue is reopened first: %+v", s.Fixes)
	}
}

func TestSummarizeOtherWaits(t *testing.T) {
	for want, w := range map[string]Wait{
		"#5 waits for g/a#2, linked as blocking.":                            {Kind: WaitLink, Refs: []string{"g/a#2"}},
		"#5 waits for g/a!7, the open companion of #3.":                      {Kind: WaitCompanion, On: 3, Refs: []string{"g/a!7"}},
		"#5 waits for the companion g/a, which the milestone does not have.": {Kind: WaitCompanionMissing, Refs: []string{"g/a"}},
		"#5 waits for other pending issues, probably in a cycle.":            {Kind: WaitCycle},
	} {
		w.IID = 5
		if s := stuck(w); s.What != want || len(s.Fixes) != 2 || s.Fixes[1].Command != "/agent skip #5" {
			t.Errorf("%s: %+v", w.Kind, s)
		}
	}
	if s := stuck(Wait{IID: 5, Kind: WaitIssue, On: 20}); s.What != "#5 waits for #20, as an owner chose." || len(s.Fixes) < 2 || s.Fixes[0].Text != "Finish and close #20" || s.Fixes[1].Command != "/agent startAnyway #5" {
		t.Errorf("issue: %+v", s)
	}
	// The cause comes first, what follows from it last.
	if s := stuck(Wait{IID: 6, Kind: WaitPending, On: 5}, Wait{IID: 5, Kind: WaitSkipped, On: 3}); s.What != "#5 waits for #3, which was skipped; #6 waits for #5." {
		t.Errorf("order: %q", s.What)
	}
	var many []Wait
	for i := range int64(60) {
		many = append(many, Wait{IID: 100 + i, Kind: WaitSkipped, On: 10 + i/12})
	}
	for i := range int64(20) {
		many = append(many, Wait{IID: 200 + i, Kind: WaitPending, On: 100 + i})
	}
	s := stuck(many...)
	if n := utf8.RuneCountInString(s.What); n > aiv1.MaxProblemWhat || !strings.Contains(s.What, "more cannot start.") || !strings.Contains(s.Why, "#200 waits for #100") || len(s.Fixes) != maxFixes {
		t.Errorf("many waits (%d): %+v", n, s)
	}
}

func TestSummarizeTextsAreInertAndRedacted(t *testing.T) {
	token := "glpat-" + strings.Repeat("x", 20)
	bad := "/close @bob <!-- " + token
	in := summaryInput(string(aiv1.PauseCIRed), 5)
	in.Facts.Issue.Title = bad + strings.Repeat(" y", 100)
	in.Reason = "\n" + bad
	in.Facts.Run = &RunFacts{Error: "@carol " + token, Cause: "/merge " + token}
	in.Facts.Pipeline = &PipelineFacts{FailedJobs: []JobFacts{{Name: "@dave " + token}}}
	in.Limits = "@erin " + token
	s := Summarize(in)
	all := s.What + "\n" + s.Why + "\n" + s.Limits
	for _, f := range s.Fixes {
		all += "\n" + f.Text
	}
	for _, no := range []string{"glpat-", "@bob", "@carol", "@dave", "@erin", "<!--", "\n/"} {
		if strings.Contains("\n"+all, no) {
			t.Errorf("%q in %q", no, all)
		}
	}
	if !strings.Contains(all, "[redacted]") {
		t.Errorf("nothing redacted: %q", all)
	}
}
