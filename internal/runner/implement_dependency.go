package runner

import (
	"cmp"
	"context"
	"fmt"
	"strings"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// startDependencyBranch creates the work branch of a dependency update at
// Renovate's assessed head (D965-P1): it fetches the default branch and
// Renovate's source branch, then pushes dep.BaseSHA to branch. Renovate's
// branch is only read, never pushed to; the push guard allows agent/ only.
func (r *Runner) startDependencyBranch(ctx context.Context, branch, base string, dep *aiv1.DependencyUpdateRef) error {
	s := r.step(ctx, "start from Renovate's head", "mr", dep.MR, "sourceBranch", dep.SourceBranch, "sha", dep.BaseSHA)
	// The mirror's remote was set by syncWorkspace just before.
	if err := r.Mirror.Sync(ctx, r.Mirror.remoteURL, base, dep.SourceBranch); err != nil {
		return s.fail(err)
	}
	if err := r.Mirror.StartBranchAt(ctx, branch, dep.BaseSHA, dep.SourceBranch); err != nil {
		return s.fail(err)
	}
	s.done(fmt.Sprintf("%s at %s of !%d", branch, shortSHA(dep.BaseSHA), dep.MR))
	return nil
}

// verdictWords are the assessment's verdicts as the Desk names them.
var verdictWords = map[aiv1.DependencyVerdict]string{
	aiv1.VerdictHarmless:      "Harmless",
	aiv1.VerdictSameBehaviour: "Same behaviour",
	aiv1.VerdictRisky:         "Risky",
	aiv1.VerdictNotSensible:   "Doesn't make sense",
}

// dependencyUpdateNote tells the implementer of a dependency update what it
// may do: keep behaviour the same, bump only the listed dependencies (at
// most 3) and stay within maxLines production lines of its own (0: no cap).
// The bump names come from the assessment, kept on one line each.
func dependencyUpdateNote(dep *aiv1.DependencyUpdateRef, maxLines int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "## Dependency update\n\nThis issue lands the dependency update of Renovate !%d (assessed %s). "+
		"Your branch starts at Renovate's head %s, so its commits are already on it and part of this merge request. "+
		"The assessment is in the issue. If the update needs no change, commit nothing: that is a finished run.\n\n",
		dep.MR, cmp.Or(verdictWords[dep.Verdict], string(dep.Verdict)), shortSHA(dep.BaseSHA))
	b.WriteString("Any fix must keep the behaviour the same.")
	if maxLines > 0 {
		fmt.Fprintf(&b, " It may add at most %d production lines of its own (tests and generated files do not count).", maxLines)
	}
	b.WriteString("\n\n")
	bumps := dep.ExtraBumps[:min(len(dep.ExtraBumps), 3)]
	if len(bumps) == 0 {
		b.WriteString("Bump no other dependency.\n\n")
	} else {
		b.WriteString("Besides Renovate's update you may bump these direct dependencies, and nothing else:\n\n")
		for _, x := range bumps {
			fmt.Fprintf(&b, "- %s from %s to %s\n", oneLine(x.Name), oneLine(x.From), oneLine(x.To))
		}
		b.WriteString("\n")
	}
	b.WriteString("If the fix needs more lines or other bumps, or would change behaviour, stop and say so in your summary instead of making it.")
	if dep.AcceptedBy != "" {
		fmt.Fprintf(&b, "\n\n@%s accepted the risk with Go ahead; the line cap still holds.", oneLine(dep.AcceptedBy))
	}
	return b.String()
}
