package runner

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/textutil"
)

// planDependencyDir is the folder in .plan-context of a plan started from a
// Renovate merge request (spec.source.dependencyUpdate).
const planDependencyDir = "dependency-update"

// writePlanDependency writes <root>/dependency-update/ for the Renovate merge
// request src: assessment.md and open-renovate.md from deps, the Dependencies
// task's status (nil: not readable), merge-request.md and diff.patch from one
// GetMergeRequest and one ListMergeRequestDiffs. Every file opens with
// planUntrusted. A file that fails says so; the others are still written and
// the errors are returned joined.
func writePlanDependency(ctx context.Context, root string, gl planGitLab, project string, src *aiv1.PlanDependencyUpdate, deps *aiv1.DependenciesStatus) error {
	dir := filepath.Join(root, planDependencyDir)
	if err := os.MkdirAll(dir, 0o755); err != nil { // #nosec G301 -- plan context for the agent in the runner's exchange dir; the pod runs every container as uid/gid 1000
		return err
	}
	var entries []aiv1.DependencyEntry
	if deps != nil {
		entries = deps.Entries
	}
	var errs []error
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(planUntrusted+"\n\n"+body), 0o644); err != nil { // #nosec G306 -- plan context for the agent, read by the agent container (same uid)
			errs = append(errs, err)
		}
	}
	var entry *aiv1.DependencyEntry
	if i := slices.IndexFunc(entries, func(e aiv1.DependencyEntry) bool { return e.MR == src.MR }); i >= 0 {
		entry = &entries[i]
	}
	write("assessment.md", planAssessment(src, entry))
	if mr, err := gl.GetMergeRequest(ctx, project, src.MR); err != nil {
		errs = append(errs, fmt.Errorf("merge request !%d: %w", src.MR, err))
		write("merge-request.md", fmt.Sprintf("# !%d\n\nThe merge request could not be read from GitLab this turn.\n", src.MR))
	} else {
		write("merge-request.md", planMergeRequest(mr))
	}
	if diffs, err := gl.ListMergeRequestDiffs(ctx, project, src.MR); err != nil {
		errs = append(errs, fmt.Errorf("diffs of !%d: %w", src.MR, err))
		write("diff.patch", fmt.Sprintf("# The diff of !%d could not be read from GitLab this turn.\n", src.MR))
	} else {
		write("diff.patch", planDiff(diffs, src.MR, planMilestoneMax-len(planUntrusted)-2))
	}
	write("open-renovate.md", planOpenRenovate(entries, src.MR))
	return errors.Join(errs...)
}

// planAssessment is assessment.md: the entry's assessment, or one line that
// none is listed.
func planAssessment(src *aiv1.PlanDependencyUpdate, e *aiv1.DependencyEntry) string {
	if e == nil {
		return fmt.Sprintf("# Assessment of !%d\n\nNo assessment of !%d is listed in the Dependencies task; the plan started from the assessment of %s.\n", src.MR, src.MR, src.AssessedSHA)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Assessment of !%d %s\n\n", e.MR, e.Title)
	fmt.Fprintf(&b, "- Merge request: !%d %s\n", e.MR, e.WebURL)
	fmt.Fprintf(&b, "- State: %s\n", e.State)
	fmt.Fprintf(&b, "- Verdict: %s\n", cmp.Or(string(e.Verdict), "none"))
	fmt.Fprintf(&b, "- Does it make sense: %s\n", cmp.Or(e.Answers.Sense, "no answer"))
	fmt.Fprintf(&b, "- Behaviour: %s\n", cmp.Or(e.Answers.Behaviour, "no answer"))
	fmt.Fprintf(&b, "- Feasibility: %s\n", cmp.Or(e.Answers.Feasibility, "no answer"))
	if len(e.ExtraBumps) == 0 {
		b.WriteString("- Extra bumps: none\n")
	} else {
		b.WriteString("- Extra bumps:\n")
		for _, x := range e.ExtraBumps {
			fmt.Fprintf(&b, "  - %s %s → %s", x.Name, x.From, x.To)
			if x.MR > 0 {
				fmt.Fprintf(&b, " (!%d)", x.MR)
			}
			b.WriteString("\n")
		}
	}
	fmt.Fprintf(&b, "- Estimated lines: %d\n", e.EstimatedLines)
	fmt.Fprintf(&b, "- CI: %s\n", cmp.Or(e.PipelineStatus, "none"))
	fmt.Fprintf(&b, "- Assessed SHA: %s\n", cmp.Or(e.AssessedSHA, "none"))
	if e.Reason != "" {
		fmt.Fprintf(&b, "- Reason: %s\n", e.Reason)
	}
	if e.HeadSHA != "" && e.HeadSHA != e.AssessedSHA {
		fmt.Fprintf(&b, "\nA newer head %s is not assessed yet; this assessment is for %s.\n", e.HeadSHA, cmp.Or(e.AssessedSHA, "no head"))
	}
	return b.String()
}

// planMergeRequest is merge-request.md: Renovate's title, URL, state and
// description (the release notes), at most planMilestoneMax bytes.
func planMergeRequest(mr *gitlab.MergeRequest) string {
	s := fmt.Sprintf("# !%d %s\n\nURL: %s\nState: %s\n\n## Description\n\n%s\n", mr.IID, mr.Title, mr.WebURL, mr.State, mr.Description)
	return textutil.Truncate(strings.ToValidUTF8(s, "�"), planMilestoneMax-len(planUntrusted)-2-len("…"))
}

// planDiff is diff.patch: a git-style header per file and its diff, a comment
// line for a file GitLab sends without content. Longer than limit bytes it is
// cut at a line boundary and ends with a truncation line naming !mr.
func planDiff(diffs []gitlab.Diff, mr int64, limit int) string {
	if len(diffs) == 0 {
		return "# GitLab lists no changed files.\n"
	}
	var b strings.Builder
	for _, d := range diffs {
		old, nw := "a/"+d.OldPath, "b/"+d.NewPath
		fmt.Fprintf(&b, "diff --git %s %s\n", old, nw)
		switch {
		case d.TooLarge:
			fmt.Fprintf(&b, "# %s: too large, GitLab sends no content\n", d.NewPath)
			continue
		case d.Collapsed:
			fmt.Fprintf(&b, "# %s: collapsed, GitLab sends no content\n", d.NewPath)
			continue
		}
		if d.NewFile {
			old = "/dev/null"
		}
		if d.DeletedFile {
			nw = "/dev/null"
		}
		if d.Diff != "" {
			fmt.Fprintf(&b, "--- %s\n+++ %s\n%s", old, nw, d.Diff)
			if !strings.HasSuffix(d.Diff, "\n") {
				b.WriteString("\n")
			}
		}
	}
	s := strings.ToValidUTF8(b.String(), "�")
	if len(s) <= limit {
		return s
	}
	s = s[:strings.LastIndexByte(s[:limit], '\n')+1]
	return s + fmt.Sprintf("# … truncated at 64 KiB; the full diff is on !%d\n", mr)
}

// planOpenRenovate is open-renovate.md: one line per open Renovate merge
// request of the project other than the plan's, or "none".
func planOpenRenovate(entries []aiv1.DependencyEntry, source int64) string {
	open := slices.DeleteFunc(slices.Clone(entries), func(e aiv1.DependencyEntry) bool {
		return e.State == aiv1.DependencyLeft || e.MR == source
	})
	slices.SortFunc(open, func(x, y aiv1.DependencyEntry) int { return cmp.Compare(x.MR, y.MR) })
	var b strings.Builder
	b.WriteString("# Other open Renovate merge requests\n\n")
	if len(open) == 0 {
		b.WriteString("none\n")
	}
	for _, e := range open {
		status := string(e.State)
		if e.Verdict != "" {
			status = string(e.Verdict)
		}
		handover := cmp.Or(string(e.Handover), "not handed over")
		switch {
		case e.Handover == aiv1.HandoverPlanned && e.Milestone > 0:
			handover = fmt.Sprintf("planned (%%%d)", e.Milestone)
		case e.Handover == aiv1.HandoverPlanned:
			handover = "planned (plan " + e.Plan + ")"
		case e.Handover == aiv1.HandoverWaiting && e.WaitingReason != "":
			handover = "waiting: " + e.WaitingReason
		}
		fmt.Fprintf(&b, "- !%d %s · %s · %s\n", e.MR, e.Title, status, handover)
	}
	return b.String()
}
