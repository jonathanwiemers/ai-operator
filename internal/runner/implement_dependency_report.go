package runner

import (
	"context"
	"fmt"
	"slices"
	"strings"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/textutil"
)

// dependencyReport measures a dependency update run (D966-P2, D966-P3): its
// own production lines on top of the assessed head and the agent's report of
// behaviour and bumps. It records the report in out.Dependency and returns
// the hold reason, "" when the fix may go on to review. Other runs report
// nothing.
func (run *implementRun) dependencyReport(ctx context.Context) string {
	dep := run.task.Spec.DependencyUpdate
	if dep == nil {
		return ""
	}
	rep := &aiv1.DependencyRunReport{}
	lines, err := run.r.Mirror.ProductionLines(ctx, dep.BaseSHA, run.branch)
	if err != nil {
		// No count holds nothing: the merge gate's own size check still runs.
		run.r.log().Error(err, "counting the fix's own production lines", "base", dep.BaseSHA)
	}
	rep.OwnLines = int32(min(lines, 1<<30)) // #nosec G115 -- bounded just before
	if a := run.answer.Dependency; a != nil {
		rep.BehaviourChanged = a.BehaviourChanged
		for _, b := range a.Bumped {
			if b = textutil.Truncate(oneLine(b), 200); b != "" && !slices.Contains(rep.Bumped, b) && len(rep.Bumped) < 20 {
				rep.Bumped = append(rep.Bumped, b)
			}
		}
	}
	rep.HoldReason = textutil.Truncate(holdReason(rep, dep, run.spec.MaxMRLines()), 299)
	run.out.Dependency = rep
	return rep.HoldReason
}

// holdReason is why a fix may not merge alone (Decisions 3 and 4), "" when
// it may: the first cause found, then the others. maxLines 0 is no cap.
func holdReason(rep *aiv1.DependencyRunReport, dep *aiv1.DependencyUpdateRef, maxLines int) string {
	var causes []string
	if maxLines > 0 && int(rep.OwnLines) > maxLines {
		causes = append(causes, fmt.Sprintf("the fix is bigger than %d lines", maxLines))
	}
	if rep.BehaviourChanged {
		causes = append(causes, "the fix would change behaviour")
	}
	unlisted := ""
	for _, b := range rep.Bumped {
		if !slices.ContainsFunc(dep.ExtraBumps, func(x aiv1.ExtraBump) bool { return strings.EqualFold(strings.TrimSpace(x.Name), strings.TrimSpace(b)) }) {
			unlisted = b
			break
		}
	}
	if len(rep.Bumped) > maxExtraBumps || unlisted != "" {
		c := fmt.Sprintf("the fix needs more extra bumps than allowed (%d)", len(rep.Bumped))
		if unlisted != "" {
			c += ", " + unlisted + " was not in the assessment"
		}
		causes = append(causes, c)
	}
	return strings.Join(causes, "; ")
}
