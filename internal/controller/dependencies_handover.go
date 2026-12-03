package controller

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"k8s.io/apimachinery/pkg/api/equality"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/log"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/marker"
	"github.com/jonathanwiemers/ai-operator/internal/naming"
	"github.com/jonathanwiemers/ai-operator/internal/textutil"
)

// needsQueue is an entry's waiting reason while the loose issues queue is
// off (Decision 7); its handover stays empty.
const needsQueue = "Fixing and merging needs the loose issues queue"

// verdictNames name the verdicts that wait for an owner in a waiting reason.
var verdictNames = map[aiv1.DependencyVerdict]string{
	aiv1.VerdictRisky:       "Risky",
	aiv1.VerdictNotSensible: "Doesn't make sense",
}

// handOverDependencies hands each entry whose head is assessed and that is
// not handed over yet (handover empty, or waiting without an issue) to the
// loose issues queue: a Harmless or Same behaviour one as a queue issue, a
// Risky or Doesn't make sense one waits for an owner. Each changed entry is
// saved at once, so a taken issue is recorded before the next one.
func (p *projectPoll) handOverDependencies(ctx context.Context) error {
	task := p.depsTask
	if task.Status.Dependencies == nil {
		return nil
	}
	var errs []error
	for i := range task.Status.Dependencies.Entries {
		due := handOverDue(task.Status.Dependencies.Entries[i])
		run := p.handedOverRun(task.Status.Dependencies.Entries[i])
		if !due && run == nil {
			continue
		}
		orig := task.DeepCopy()
		e := &task.Status.Dependencies.Entries[i]
		if !due {
			p.mirrorFixHold(e, run)
		} else if err := p.handOverEntry(ctx, e); err != nil {
			errs = append(errs, fmt.Errorf("!%d: %w", e.MR, err))
		}
		if !equality.Semantic.DeepEqual(orig.Status.Dependencies.Entries[i], *e) {
			if err := p.saveDeps(ctx, orig, "dependencies.handover"); err != nil {
				return errors.Join(append(errs, err)...)
			}
		}
	}
	return errors.Join(errs...)
}

// handOverDue reports whether e's assessed head may be handed over: once per
// merge request, unless it waits without an issue.
func handOverDue(e aiv1.DependencyEntry) bool {
	return e.State == aiv1.DependencyAssessed && e.HeadSHA != "" && e.AssessedSHA == e.HeadSHA &&
		(e.Handover == "" || e.Handover == aiv1.HandoverWaiting && e.Issue == 0)
}

// handedOverRun is the run status of the implement task of e's queue issue
// while e is queued or waiting with it; nil otherwise. A waiting entry
// without HandedOver was never queued (a refused take): no fix holds it.
func (p *projectPoll) handedOverRun(e aiv1.DependencyEntry) *aiv1.RunStatus {
	if e.Issue == 0 || e.HandedOver == nil || e.Handover != aiv1.HandoverQueued && e.Handover != aiv1.HandoverWaiting {
		return nil
	}
	return p.implementRun(e.Issue)
}

// implementRun is the run status of the dependency update's implement task
// of issue iid; nil when there is none.
func (p *projectPoll) implementRun(iid int64) *aiv1.RunStatus {
	for i, t := range p.tasks.Items {
		if t.Spec.Type == aiv1.TaskTypeImplement && t.Spec.ProjectRef == p.project.Name && t.Spec.Issue.IID == iid && t.Spec.DependencyUpdate != nil {
			return &p.tasks.Items[i].Status.Run
		}
	}
	return nil
}

// mirrorFixHold shows a fix that grew on its entry (D966-P1): a queued entry
// whose run stopped with cause dependencyHold waits with the run's hold
// reason, the issue stays held in the queue; once the run goes on without
// that cause, the entry is queued again while its issue is in the queue (one
// that left waits, see landDependencies).
func (p *projectPoll) mirrorFixHold(e *aiv1.DependencyEntry, run *aiv1.RunStatus) {
	held := run.NeedsInputCause == aiv1.NeedsInputDependencyHold
	if !held && e.Handover == aiv1.HandoverWaiting {
		if _, it := p.queueItem(e.Issue); it == nil {
			return
		}
	}
	switch {
	case held && e.Handover == aiv1.HandoverQueued:
		reason := "the fix is held"
		if run.Dependency != nil && run.Dependency.HoldReason != "" {
			reason = run.Dependency.HoldReason
		}
		p.waitDependency(e, inertLine(reason, 299))
	case !held && e.Handover == aiv1.HandoverWaiting:
		e.Handover, e.WaitingReason, e.WaitingSince = aiv1.HandoverQueued, "", nil
	}
}

// handOverEntry applies e's verdict to its handover.
func (p *projectPoll) handOverEntry(ctx context.Context, e *aiv1.DependencyEntry) error {
	switch e.Verdict {
	case aiv1.VerdictRisky, aiv1.VerdictNotSensible:
		reason := "Assessed " + verdictNames[e.Verdict]
		if why := inertLine(e.Reason, 260); why != "" {
			reason += ": " + why
		}
		p.waitDependency(e, reason)
	case aiv1.VerdictHarmless, aiv1.VerdictSameBehaviour:
		if !p.spec.LooseIssues.Enabled {
			e.Handover, e.WaitingReason, e.WaitingSince = "", needsQueue, nil
			return nil
		}
		refusal, err := p.handOver(ctx, e, "")
		if err != nil {
			return err
		}
		if refusal != "" {
			p.waitDependency(e, textutil.Truncate(refusal, 299))
		}
	}
	return nil
}

// waitDependency makes e wait for an owner with reason; waitingSince moves
// when the reason does.
func (p *projectPoll) waitDependency(e *aiv1.DependencyEntry, reason string) {
	if e.Handover == aiv1.HandoverWaiting && e.WaitingReason == reason && e.WaitingSince != nil {
		return
	}
	now := metav1.NewTime(p.r.now())
	e.Handover, e.WaitingReason, e.WaitingSince = aiv1.HandoverWaiting, reason, &now
}

// handOver opens the queue issue of e, or adopts the one a crash left, and
// takes it into the loose issues queue by the dependency updates, or by
// acceptedBy, the owner who pressed Go ahead. Taken, e is queued with the
// issue and its assessed head as the fix's base commit. It returns the take's
// refusal; the issue is recorded then too.
func (p *projectPoll) handOver(ctx context.Context, e *aiv1.DependencyEntry, acceptedBy string) (refusal string, err error) {
	by := "the dependency updates"
	if acceptedBy != "" {
		by = acceptedBy
	}
	by += fmt.Sprintf(" (Renovate !%d)", e.MR)
	iid := e.Issue
	if iid == 0 {
		if iid, err = p.dependencyIssue(ctx, *e); err != nil {
			return "", err
		}
	}
	why, err := p.takeIntoQueue(ctx, iid, by)
	if err != nil {
		return "", fmt.Errorf("taking issue #%d into the loose issues queue: %w", iid, err)
	}
	e.Issue = iid
	if acceptedBy != "" {
		e.AcceptedBy = acceptedBy
	}
	if why != "" {
		return why, nil
	}
	e.Handover, e.WaitingReason, e.WaitingSince = aiv1.HandoverQueued, "", nil
	e.HandedOver = &aiv1.DependencyUpdateRef{MR: e.MR, SourceBranch: e.SourceBranch, BaseSHA: e.AssessedSHA, Verdict: e.Verdict,
		ExtraBumps: slices.Clone(e.ExtraBumps[:min(len(e.ExtraBumps), 3)]), AcceptedBy: e.AcceptedBy}
	log.FromContext(ctx).Info("dependency update handed to the loose issues queue", "mr", e.MR, "issue", iid, "by", by)
	return "", nil
}

// dependencyIssue is the open issue of the bot with e's hand-over marker,
// one a crash between creating and recording left, or else a new one.
func (p *projectPoll) dependencyIssue(ctx context.Context, e aiv1.DependencyEntry) (int64, error) {
	wf, glProject := p.spec.Workflow, p.spec.GitLab.Project
	mark := marker.DependencyHandover(e.MR)
	// The newest page holds an issue of the last polls.
	list, err := p.gl.ListIssues(ctx, glProject, gitlab.ListIssuesOptions{Labels: []string{wf.GeneratedLabel}, NewestFirst: true, MaxPages: 1})
	if err != nil {
		return 0, fmt.Errorf("listing the generated issues: %w", err)
	}
	bot := p.project.Status.BotUserID
	if i := slices.IndexFunc(list, func(is gitlab.Issue) bool {
		return bot != 0 && is.Author.ID == bot && strings.Contains(is.Description, mark)
	}); i >= 0 {
		return list[i].IID, nil
	}
	is, err := p.gl.CreateIssue(ctx, glProject, gitlab.CreateIssueOptions{
		Title:       fmt.Sprintf("Update %s (Renovate !%d)", inertLine(e.Title, 200), e.MR),
		Description: renderHandoverIssue(e),
		Labels:      wf.GeneratedLabel,
	})
	if err != nil {
		return 0, fmt.Errorf("opening the issue: %w", err)
	}
	log.FromContext(ctx).Info("dependency update issue opened", "mr", e.MR, "issue", is.IID)
	return is.IID, nil
}

// renderHandoverIssue is the description of e's queue issue: the merge
// request, the assessment and the marker.
func renderHandoverIssue(e aiv1.DependencyEntry) string {
	var b strings.Builder
	fmt.Fprintf(&b, "The dependency updates hand Renovate's merge request !%d to the loose issues queue. "+
		"The fix starts from its assessed head `%s`, so Renovate's commits land with it.\n\n", e.MR, short(e.AssessedSHA))
	writeAssessment(&b, e)
	fmt.Fprintf(&b, "Estimated lines of a fix: %d\n\n%s\n", e.EstimatedLines, marker.DependencyHandover(e.MR))
	return b.String()
}

// dependencyUpdateOf is the Renovate merge request a Dependencies entry handed
// to issue iid, for its implement task; nil when none did. The issue phases
// run before the Dependencies task is synced, so it is looked up here.
func (p *projectPoll) dependencyUpdateOf(iid int64) *aiv1.DependencyUpdateRef {
	name := naming.DependenciesTask(p.project.Name)
	for _, t := range p.tasks.Items {
		if t.Spec.Type != aiv1.TaskTypeDependencies || t.Name != name || t.Status.Dependencies == nil {
			continue
		}
		for _, e := range t.Status.Dependencies.Entries {
			if e.Issue == iid && e.HandedOver != nil {
				return e.HandedOver.DeepCopy()
			}
		}
	}
	return nil
}
