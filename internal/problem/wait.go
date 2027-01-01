package problem

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// WaitKind is what a pending issue waits for.
type WaitKind string

const (
	// WaitSkipped: an issue it depends on (On) was skipped.
	WaitSkipped WaitKind = "skipped"
	// WaitPending: an issue it depends on (On) is not merged yet.
	WaitPending WaitKind = "pending"
	// WaitLink: open issues outside the queue (Refs) block it by a link.
	WaitLink WaitKind = "link"
	// WaitIssue: an owner made it wait for the open issue On, which is not in
	// the queue.
	WaitIssue WaitKind = "issue"
	// WaitCompanion: the companion merge request Refs[0] of issue On is open.
	WaitCompanion WaitKind = "companion"
	// WaitCompanionMissing: the milestone lacks its companion projects (Refs).
	WaitCompanionMissing WaitKind = "companionMissing"
	// WaitCycle: another pending issue, probably in a cycle.
	WaitCycle WaitKind = "cycle"
)

// Wait is why the pending issue IID cannot start: the first thing it waits
// for. The operator finds it while it looks for the next issue to start.
type Wait struct {
	IID  int64
	Kind WaitKind
	On   int64
	Refs []string
	// Closed: the skipped issue On is closed, but not as done.
	Closed bool
	// Landing: the companion lands by itself.
	Landing bool
}

// waitGroup are the issues that wait for the same thing, which the first
// wait describes.
type waitGroup struct {
	Wait
	iids []int64
}

// groupWaits groups waits by what they wait for, in their order, but those
// that wait for another pending issue last: the others are the cause.
func groupWaits(waits []Wait) []waitGroup {
	var out []waitGroup
	for _, w := range waits {
		i := slices.IndexFunc(out, func(g waitGroup) bool { return g.Kind == w.Kind && g.On == w.On && slices.Equal(g.Refs, w.Refs) })
		if i < 0 {
			i, out = len(out), append(out, waitGroup{Wait: w})
		}
		out[i].iids = append(out[i].iids, w.IID)
	}
	slices.SortStableFunc(out, func(a, b waitGroup) int {
		rank := map[WaitKind]int{WaitPending: 1}
		return rank[a.Kind] - rank[b.Kind]
	})
	return out
}

// text says who waits for what: "#14 and #15 wait for #12, which was skipped".
func (g waitGroup) text() string {
	who := issues(g.iids) + " " + waitVerb(len(g.iids))
	refs := clip(strings.Join(g.Refs, ", "), maxReason/5)
	switch g.Kind {
	case WaitSkipped:
		return fmt.Sprintf("%s for #%d, which was skipped", who, g.On)
	case WaitPending:
		return fmt.Sprintf("%s for #%d", who, g.On)
	case WaitLink:
		return fmt.Sprintf("%s for %s, linked as blocking", who, refs)
	case WaitIssue:
		return fmt.Sprintf("%s for #%d, as an owner chose", who, g.On)
	case WaitCompanion:
		return fmt.Sprintf("%s for %s, the open companion of #%d", who, refs, g.On)
	case WaitCompanionMissing:
		return fmt.Sprintf("%s for the companion %s, which the milestone does not have", who, refs)
	}
	return who + " for other pending issues, probably in a cycle"
}

// waitsSentence is one sentence on groups of at most about n characters, the
// first always whole; cut says that some were left out.
func waitsSentence(groups []waitGroup, n int) (s string, cut bool) {
	for i, g := range groups {
		if t := g.text(); i == 0 {
			s = t
		} else if utf8.RuneCountInString(s+"; "+t) <= n {
			s += "; " + t
		} else {
			left := 0
			for _, g := range groups[i:] {
				left += len(g.iids)
			}
			return fmt.Sprintf("%s; and %d more cannot start.", s, left), true
		}
	}
	return s + ".", false
}

// waitsWhy says why such waits do not end by themselves.
func waitsWhy(waits []Wait) string {
	why := "No other issue of the milestone is left to start."
	if slices.ContainsFunc(waits, func(w Wait) bool { return w.Kind == WaitSkipped }) {
		why += " An issue does not start by itself when one it depends on was skipped."
	}
	return why
}

// stuckFixes are the ways out for groups: first what frees all issues of a
// group, then what frees single ones.
func (in SummaryInput) stuckFixes(groups []waitGroup) []aiv1.ProblemFix {
	var first, single, rest []aiv1.ProblemFix
	prefix := in.Workflow.CommandPrefix
	for _, g := range groups {
		who, refs := issues(g.iids), clip(strings.Join(g.Refs, ", "), 40)
		switch g.Kind {
		case WaitSkipped:
			text := fmt.Sprintf("Unskip #%d, so that it is done first", g.On)
			if g.Closed {
				text = fmt.Sprintf("Reopen #%d and unskip it, so that it is done first", g.On)
			}
			first = append(first, aiv1.ProblemFix{Text: text, Command: command(prefix, fmt.Sprintf("unskip #%d", g.On))})
			for _, iid := range g.iids {
				single = append(single, aiv1.ProblemFix{Text: fmt.Sprintf("Start #%d anyway, without #%d", iid, g.On), Command: command(prefix, fmt.Sprintf("startAnyway #%d", iid))})
			}
			rest = append(rest, aiv1.ProblemFix{Text: in.labels(fmt.Sprintf("Do #%d by hand, then close it with the label `{done}`", g.On))})
		case WaitLink:
			first = append(first, aiv1.ProblemFix{Text: fmt.Sprintf("Finish %s, or remove the \"blocked by\" link of %s", refs, who)})
		case WaitIssue:
			first = append(first, aiv1.ProblemFix{Text: fmt.Sprintf("Finish and close #%d", g.On)})
			for _, iid := range g.iids {
				single = append(single, aiv1.ProblemFix{Text: fmt.Sprintf("Start #%d anyway, without #%d", iid, g.On), Command: command(prefix, fmt.Sprintf("startAnyway #%d", iid))})
			}
		case WaitCompanion:
			first = append(first, aiv1.ProblemFix{Text: fmt.Sprintf("Merge or close %s", refs)})
		case WaitCompanionMissing:
			first = append(first, aiv1.ProblemFix{Text: fmt.Sprintf("Add `%s repo %s` to the milestone description", prefix, refs)})
		case WaitCycle:
			first = append(first, aiv1.ProblemFix{Text: fmt.Sprintf("Remove a dependency or \"blocked by\" link between %s", who)})
		}
		if g.Kind != WaitSkipped && g.Kind != WaitPending {
			rest = append(rest, aiv1.ProblemFix{Text: fmt.Sprintf("Skip #%d and go on without it", g.iids[0]), Command: command(prefix, fmt.Sprintf("skip #%d", g.iids[0]))})
		}
	}
	out := slices.Concat(first, single, rest)
	return out[:min(len(out), maxFixes)]
}

// issues lists iids: "#1, #2 and #3", or the first ones "and 4 more".
func issues(iids []int64) string {
	refs := make([]string, 0, len(iids))
	for _, iid := range iids {
		refs = append(refs, fmt.Sprintf("#%d", iid))
	}
	if n := len(refs) - maxListed; n > 0 {
		refs = append(refs[:maxListed], fmt.Sprintf("%d more", n))
	}
	if len(refs) == 1 {
		return refs[0]
	}
	last := len(refs) - 1
	return strings.Join(refs[:last], ", ") + " and " + refs[last]
}

func waitVerb(n int) string {
	if n == 1 {
		return "waits"
	}
	return "wait"
}
