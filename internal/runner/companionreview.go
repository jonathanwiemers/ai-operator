package runner

import (
	"context"
	"fmt"
	"slices"
	"strings"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// The reviewers of a task with companion changes see every changed tree in
// one input, under tree headers (docs/specs/cross-repo-changes.spec.md,
// decision 6): the home tree first, then each companion in label order.
// The security reviewer gets a note on what the companions mean for
// production. Without a companion change the input is the home tree's
// alone, as before.

// reviewInput is what the reviewers see: the home tree's diff against its
// default branch and, with companion changes, each changed companion's.
type reviewInput struct {
	// project is the home project, base its default branch.
	project, base string
	stat, diff    string
	// companions are the changed companion trees in label order; empty
	// without a companion change.
	companions []*companionReview
}

// companionReview is one companion tree's part of the reviewer input.
type companionReview struct {
	project string
	paths   []string
	// dir is the companion checkout as the agent sees it, base its default
	// branch.
	dir, base  string
	stat, diff string
}

// reviewInput reads the diffs of every tree. A companion tree without
// changes is left out of the input.
func (run *implementRun) reviewInput(ctx context.Context) (reviewInput, error) {
	r := run.r
	diff, stat, err := r.Agent.Diff(ctx, homeTree, run.base)
	if err != nil {
		return reviewInput{}, err
	}
	in := reviewInput{project: run.glProject, base: run.base, stat: stat, diff: diff}
	for _, c := range run.companions {
		cdiff, cstat, err := r.companionDiff(ctx, c)
		if err != nil {
			return reviewInput{}, fmt.Errorf("companion %s: %w", c.spec.Project, err)
		}
		if strings.TrimSpace(cdiff) != "" {
			in.companions = append(in.companions, &companionReview{project: c.spec.Project, paths: c.spec.Paths,
				dir: CompanionDir(agentWorkspaceRoot, c.slug), base: c.base, stat: cstat, diff: cdiff})
		}
	}
	return in, nil
}

// reviews reports whether the input carries project's companion tree.
func (in reviewInput) reviews(project string) bool {
	return slices.ContainsFunc(in.companions, func(c *companionReview) bool { return sameProject(c.project, project) })
}

// buildTreesReviewPrompt renders the diffs of every tree under their tree
// headers, home first. maxInline caps the combined diff: when all diffs
// together exceed it, every tree, home included, is listed by its stat
// only, so no companion is ever cut off silently.
func buildTreesReviewPrompt(b *strings.Builder, in reviewInput, maxInline int) {
	total := len(in.diff)
	for _, c := range in.companions {
		total += len(c.diff)
	}
	inline := total <= maxInline
	tooLarge := "The diffs of both trees are too large to include."
	if len(in.companions) > 1 {
		tooLarge = "The diffs of all trees are too large to include."
	}
	fmt.Fprintf(b, "## Tree: home (%s)\n\n", inertText(in.project))
	fmt.Fprintf(b, "### Changed files\n\n```\n%s\n```\n\n", in.stat)
	if inline {
		fmt.Fprintf(b, "### Diff\n\n```diff\n%s\n```\n\n", in.diff)
	} else {
		fmt.Fprintf(b, "%s Inspect this one with `git diff origin/%s...HEAD -- <file>`.\n\n", tooLarge, in.base)
	}
	for i, c := range in.companions {
		if i > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(b, "## Tree: companion (%s, allowed paths: %s; lands after the home change is released)\n\n",
			inertText(c.project), companionPathsText(c.paths))
		fmt.Fprintf(b, "Its checkout is `%s`.\n\n", c.dir)
		fmt.Fprintf(b, "### Changed files\n\n```\n%s\n```\n", c.stat)
		if inline {
			fmt.Fprintf(b, "\n### Diff\n\n```diff\n%s\n```\n", c.diff)
		} else {
			fmt.Fprintf(b, "\n%s Inspect this one with `git -C %s diff origin/%s...HEAD -- <file>`.\n", tooLarge, c.dir, c.base)
		}
	}
}

// reviewerNote is the extra text of a reviewer's prompt: the companion note
// for the security reviewer of a change with companions, else nothing. It
// goes into the user prompt: the system prompts stay the same (prompt
// cache).
func reviewerNote(kind aiv1.ReviewerKind, in reviewInput) string {
	if kind != aiv1.ReviewerSecurity || len(in.companions) == 0 {
		return ""
	}
	const checks = "flag secrets and plaintext credentials (encrypted SealedSecrets are fine), RBAC widening " +
		"(new or broader roles, cluster roles, bindings or service account permissions), and changes that would break " +
		"when applied before the home change is released (fields or values the running release does not know yet).\n"
	if len(in.companions) == 1 {
		return fmt.Sprintf("\n## Companion repository\n\n"+
			"The companion repository `%s` is applied to production by Flux when its merge request is merged. In its diff, "+checks,
			inertText(in.companions[0].project))
	}
	projects := make([]string, len(in.companions))
	for i, c := range in.companions {
		projects[i] = inertText(c.project)
	}
	return fmt.Sprintf("\n## Companion repositories\n\n"+
		"The companion repositories %s are applied to production by Flux when their merge requests are merged. In each of their diffs, "+checks,
		inlineCodeList(projects))
}

// reviewedHeads names the heads of a review key (aiv1.ReviewHeads) for the
// run's summary: the home head, then the companion heads in the key's
// order (sorted by project).
func reviewedHeads(key string) string {
	parts := strings.Split(key, "+")
	home := "`" + shortSHA(parts[0]) + "`"
	switch len(parts) {
	case 1:
		return home
	case 2:
		return fmt.Sprintf("%s and the companion's `%s`", home, shortSHA(parts[1]))
	}
	heads := make([]string, len(parts)-1)
	for i, h := range parts[1:] {
		heads[i] = shortSHA(h)
	}
	return fmt.Sprintf("%s and the companions' %s", home, inlineCodeList(heads))
}
