package problem

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/notify"
	"github.com/jonathanwiemers/ai-operator/internal/textutil"
)

// Bounds, in characters or entries, of the parts of a summary.
const (
	maxTitle       = 80
	maxReason      = 700
	maxListed      = 8
	maxFixes       = 6 // the CRD's
	maxFixCommand  = 100
	maxWaitsInWhat = aiv1.MaxProblemWhat - 40 // leaves room for "and N more"
)

// SummaryInput is what the operator knows about a problem.
type SummaryInput struct {
	Entry aiv1.ProblemStatus
	Facts Facts
	// Reason is the text of its hold, pause, block or open question.
	Reason string
	// Waits is what each pending issue waits for, when none can start.
	Waits []Wait
	Exits []aiv1.PauseExit
	// Workflow has the command prefix and the labels.
	Workflow aiv1.WorkflowSpec
	// Branch: the problem is the red default branch itself, on its issue.
	Branch bool
	// Loose: the problem is in the loose issues queue.
	Loose bool
	// Limits says why the pilot could not look into it, if it could not.
	Limits string
	// Asks: a prompt about the problem is open.
	Asks bool
}

// whats say what is wrong, by kind; %s is the issue, milestone or queue.
var whats = map[string]string{
	string(aiv1.PauseOwner):            "%s was paused by an owner.",
	string(aiv1.PauseCycle):            "%s has issues that depend on each other in a cycle.",
	string(aiv1.PauseStuck):            "%s cannot go on.",
	string(aiv1.PauseNeedsInput):       "%s needs an answer before the agent can go on.",
	string(aiv1.PauseRunFailed):        "%s is not finished: the agent's last run failed.",
	string(aiv1.PauseFindings):         "%s cannot be merged: review findings are still open.",
	string(aiv1.PauseReviewErrors):     "%s cannot be merged: the review did not finish.",
	string(aiv1.PauseNotReviewed):      "%s cannot be merged: its newest commit was not reviewed.",
	string(aiv1.PauseCIRed):            "%s cannot be merged: its pipeline is red.",
	string(aiv1.PauseCICanceled):       "%s cannot be merged: its pipeline was canceled.",
	string(aiv1.PauseMergeRequest):     "%s cannot be merged: GitLab or the state of its merge request does not allow it.",
	string(aiv1.PauseMainRed):          "%s has to wait: the default branch is red, so nothing is merged.",
	string(aiv1.PauseConfig):           "%s cannot go on: the setup of the project or the issue does not allow it.",
	string(aiv1.PauseBudget):           "%s has used up its budget.",
	string(aiv1.PauseCompanion):        "%s waits for a companion merge request that cannot be merged.",
	string(aiv1.PauseEmptyPlan):        "%s has no issues: the planning run planned none.",
	string(aiv1.PauseRelease):          "%s is not finished: its final release failed.",
	string(aiv1.PauseStalled):          "%s makes no progress: the agent's run has stalled.",
	string(aiv1.PauseCompanionMissing): "%s cannot start: it needs a companion repository that the milestone does not have.",
	KindBlocked:                        "%s is blocked, and its run does not start again by itself.",
}

// fixTexts say in short what an exit does, by its ID; %s is the issue. The
// exits of a stuck milestone are made from its waits (stuckFixes).
var fixTexts = map[string]string{
	"resume":            "Resume",
	"changePlan":        "Change the milestone description so that the cycle is gone, then resume",
	"skip":              "Skip %s and go on without it",
	"answered":          "Answer the questions on %s, then set its label `{ready}`",
	"retry":             "Run the agent again: comment on %s",
	"review":            "Let the reviewers check it again: comment on %s",
	"mergeAnyway":       "Merge %s without a full review (owners only)",
	"rebase":            "Rebase the merge request of %s",
	"mergeBase":         "Let the agent merge the default branch into %s",
	"retryJobs":         "Run the failed jobs of %s again",
	"fixInGitLab":       "Clear in GitLab what blocks the merge request, then resume",
	"fixCompanion":      "Fix the companion merge request in GitLab, then resume",
	"changeSpec":        "Change the milestone description so that it can be planned into issues",
	"retryRelease":      "Try the final release again",
	"endWithoutRelease": "Finish the milestone without the release",
	"restart":           "Restart the run (owners only): comment on %s",
	"doneByHand":        "Do %s by hand, then close it with the label `{done}`",
}

// Exits are the ways out of a problem of kind.
func Exits(kind string) []aiv1.PauseExit {
	if kind == KindBlocked {
		kind = string(aiv1.PauseRunFailed) // a new run, or without the issue
	}
	return aiv1.PauseExits(aiv1.PauseKind(kind))
}

// Summarize explains a problem from the operator's facts, without a model:
// what is wrong, why, and the ways out. At is left to the caller. Its texts
// are redacted and inert.
func Summarize(in SummaryInput) *aiv1.ProblemSummary {
	s := &aiv1.ProblemSummary{By: aiv1.SummaryByOperator, Limits: inert(in.Limits)}
	var known bool
	if in.stuckOnWaits() {
		groups := groupWaits(in.Waits)
		var cut bool
		if s.What, cut = waitsSentence(groups, maxWaitsInWhat); cut {
			s.Why, _ = waitsSentence(groups, maxReason)
		}
		s.Why = strings.TrimSpace(s.Why + " " + waitsWhy(in.Waits))
		s.Fixes, known = in.stuckFixes(groups), true
	} else {
		s.What = in.what()
		s.Why, known = in.why()
		s.Fixes = in.fixes()
	}
	s.Confidence = aiv1.ProblemKnown
	if !known {
		s.Confidence = aiv1.ProblemUnknown
		s.Why = strings.TrimSpace(s.Why + " The operator's facts do not show the cause.")
	}
	s.What, s.Why = inert(s.What), inert(s.Why)
	for i := range s.Fixes {
		s.Fixes[i].Text = inert(s.Fixes[i].Text)
	}
	return s
}

func (in SummaryInput) stuckOnWaits() bool {
	return in.Entry.IssueIID == 0 && in.Entry.Kind == string(aiv1.PauseStuck) && len(in.Waits) > 0
}

func (in SummaryInput) ref() string { return fmt.Sprintf("#%d", in.Entry.IssueIID) }

// what names the issue with its title. For the milestone the operator's
// reason names the issues of a cycle or a companion.
func (in SummaryInput) what() string {
	if in.Branch {
		return fmt.Sprintf("The default branch is red (%s).", in.ref())
	}
	kind := in.Entry.Kind
	subject := "The milestone"
	switch title := clip(in.Facts.Issue.Title, maxTitle); {
	case in.Entry.IssueIID != 0 && title != "":
		subject = fmt.Sprintf("%s (%s)", in.ref(), title)
	case in.Entry.IssueIID != 0:
		subject = in.ref()
	case in.Reason != "" && (kind == string(aiv1.PauseCycle) || kind == string(aiv1.PauseCompanion)):
		head, _, _ := strings.Cut(in.Reason, ": ")
		return sentence(clip(head, aiv1.MaxProblemWhat-1))
	case in.Loose:
		subject = "The loose issues queue"
	}
	return fmt.Sprintf(cmp.Or(whats[kind], whats[string(aiv1.PauseStuck)]), subject)
}

// why joins what the facts say, each once, and reports whether they show the
// cause.
func (in SummaryInput) why() (string, bool) {
	text := sentence(clip(in.Reason, maxReason))
	add := func(s string) {
		// Compared by its start: the same text can be cut elsewhere.
		start := string([]rune(s)[:min(60, utf8.RuneCountInString(s))])
		if s != "" && !strings.Contains(strings.ToLower(text), strings.ToLower(strings.TrimSuffix(start, "…"))) {
			text = strings.TrimSpace(text + " " + sentence(s))
		}
	}
	var jobs []string
	if p := in.Facts.Pipeline; p != nil {
		for _, j := range p.FailedJobs {
			jobs = append(jobs, clip(j.Name, maxTitle))
		}
	}
	if r := in.Facts.Run; r != nil {
		add(clip(r.Cause, maxReason))
		add(clip(r.Error, maxReason))
	}
	if slices.ContainsFunc(jobs, func(j string) bool { return !strings.Contains(text, j) }) {
		more := ""
		if n := len(jobs) - maxListed; n > 0 {
			jobs, more = jobs[:maxListed], fmt.Sprintf(" and %d more", n)
		}
		add("failed jobs: " + JobList(jobs) + more)
	}
	known := text != ""
	switch in.Entry.Kind {
	case string(aiv1.PauseCIRed):
		known = len(jobs) > 0
	case string(aiv1.PauseStalled), string(aiv1.PauseEmptyPlan), string(aiv1.PauseStuck):
		known = false // that it happened, not why
	}
	if b := in.Facts.Blocked; len(b) > 0 {
		add(fmt.Sprintf("%s %s for it", issues(b), waitVerb(len(b))))
	}
	return text, known
}

// fixes are the exits an owner takes, skip last, with their commands.
func (in SummaryInput) fixes() []aiv1.ProblemFix {
	var out []aiv1.ProblemFix
	iid, ref, prefix := in.Entry.IssueIID, in.ref(), in.Workflow.CommandPrefix
	switch in.Entry.Kind {
	// Their exits happen by themselves, once someone did this.
	case string(aiv1.PauseBudget):
		where := "in the milestone description"
		if iid != 0 {
			where = "in the description of " + ref
		}
		out = append(out, aiv1.ProblemFix{Text: fmt.Sprintf("Raise the budget: `%s budget <usd>` %s", prefix, where)})
	case string(aiv1.PauseMainRed):
		out = append(out, aiv1.ProblemFix{Text: "Repair the default branch, so that its pipeline is green"})
	}
	if in.Asks {
		out = append(out, aiv1.ProblemFix{Text: "Answer the open question about it"})
	}
	var last []aiv1.ProblemFix
	for _, e := range in.Exits {
		text := fixTexts[e.ID]
		onIssue := strings.Contains(text, "%s")
		if e.Auto || e.Prompt || text == "" || onIssue && iid == 0 || in.Loose && e.Command == "skip" {
			continue
		}
		if e.ID == "resume" && iid != 0 && in.Entry.Kind == string(aiv1.PauseStuck) {
			continue // it is not held: `resume #N` would be refused
		}
		arg := ""
		if e.Target != aiv1.ExitTargetImplement && iid != 0 {
			arg = " " + ref
		}
		if e.Command == "merge" {
			mr := in.Facts.MergeRequest
			if mr == nil || mr.PushedSHA == "" {
				continue // it names the head
			}
			arg += " " + textutil.Cut(mr.PushedSHA, 8)
		}
		if onIssue {
			text = fmt.Sprintf(text, ref)
		}
		f := aiv1.ProblemFix{Text: in.labels(text)}
		if e.Command != "" {
			f.Command = command(prefix, e.Command+arg)
		}
		if e.Command == "skip" {
			last = append(last, f)
		} else {
			out = append(out, f)
		}
	}
	out = append(out, last...)
	return out[:min(len(out), maxFixes)]
}

func (in SummaryInput) labels(text string) string {
	return strings.NewReplacer("{ready}", in.Workflow.ReadyLabel, "{done}", in.Workflow.DoneLabel).Replace(text)
}

func command(prefix, words string) string {
	if c := prefix + " " + words; utf8.RuneCountInString(c) <= maxFixCommand {
		return c
	}
	return ""
}

// sentence is s with a capital first letter and a full stop.
func sentence(s string) string {
	if s == "" {
		return ""
	}
	r := []rune(s)
	r[0] = unicode.ToUpper(r[0])
	if s = string(r); strings.ContainsAny(s[len(s)-1:], ".!?") || strings.HasSuffix(s, "…") {
		return s
	}
	return s + "."
}

// clip is s redacted, on one line, at most n characters. It redacts first: a
// cut token would not be found any more.
func clip(s string, n int) string {
	return OneLine(strings.Join(strings.Fields(textutil.Redact(s)), " "), n)
}

func inert(s string) string { return notify.Inert(textutil.Redact(s)) }
