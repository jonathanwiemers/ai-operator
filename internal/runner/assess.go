package runner

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/textutil"
)

// Limits of what an assess call sees: the diff, and the failed jobs with
// the end of each log.
const (
	maxAssessDiff     = 40000
	maxAssessJobs     = 5
	maxAssessLogLines = 200
	maxAssessLogBytes = 16000
)

// runAssess assesses the Dependencies task's entry in state assessing: a
// read-only checkout of the merge request's head and one call of kind
// assess on the pilot role. The verdict, or why there is none, goes into
// the entry; nothing goes to GitLab. A head that moved goes back to pending
// without a call.
func (r *Runner) runAssess(ctx context.Context, gl gitlab.API, task *aiv1.AgentTask, project *aiv1.AgentProject, spec aiv1.AgentProjectSpec) (*Outcome, error) {
	out := &Outcome{}
	var e aiv1.DependencyEntry
	if d := task.Status.Dependencies; d != nil {
		if i := slices.IndexFunc(d.Entries, func(x aiv1.DependencyEntry) bool { return x.State == aiv1.DependencyAssessing }); i >= 0 {
			e = d.Entries[i]
		}
	}
	if e.MR == 0 {
		return out, nil
	}
	glProject := spec.GitLab.Project
	s := r.step(ctx, "read merge request", "mr", e.MR)
	mr, err := gl.GetMergeRequest(ctx, glProject, e.MR)
	if err != nil {
		return out, r.endAssess(ctx, e, nil, s.fail(fmt.Errorf("reading !%d: %w", e.MR, err)))
	}
	if mr.SHA != e.HeadSHA {
		s.done("the head moved to "+shortSHA(mr.SHA)+", back to pending", "headSHA", mr.SHA)
		return out, r.patchEntry(ctx, e, func(x *aiv1.DependencyEntry) { x.State = aiv1.DependencyPending })
	}
	s.done(fmt.Sprintf("!%d at %s", mr.IID, shortSHA(mr.SHA)))
	in, err := r.assessCheckout(ctx, gl, glProject, mr, e)
	if errors.Is(err, errHeadMoved) {
		return out, r.patchEntry(ctx, e, func(x *aiv1.DependencyEntry) { x.State = aiv1.DependencyPending })
	}
	if err != nil {
		return out, r.endAssess(ctx, e, nil, err)
	}
	in.MaxMRLines = spec.MaxMRLines()
	for _, o := range task.Status.Dependencies.Entries {
		if o.MR != e.MR && o.State != aiv1.DependencyLeft {
			in.Others = append(in.Others, o)
		}
	}

	role := spec.Agents.Pilot
	prompt := buildDependencyAssessPrompt(in)
	inv := roleInvocation(role, dependencyAssessSystem, append(slices.Clone(readOnlyTools), "Bash"), dependencyAssessSchema, false)
	inv.Role, inv.Kind, inv.MaxBudgetUSD, inv.Prompt = "pilot", aiv1.CallKindAssess, spec.DependencyUpdates.Budget(), prompt
	inv.DisallowedTools = implementDenied
	s = r.step(ctx, "assess", "engine", role.Engine, "model", role.Model, "mr", e.MR)
	res, err := r.invoke(ctx, role, inv, prompt)
	if res != nil {
		out.CostUSD += res.CostUSD
	}
	var a dependencyAssessment
	if err == nil {
		err = res.Decode(&a)
	}
	if err != nil {
		if budget := aiv1.CostOf(inv.MaxBudgetUSD); res != nil && budget > 0 && res.CostUSD >= budget {
			err = fmt.Errorf("stopped at the $%s assessment budget (dependencyUpdates.maxAssessmentUSD)", aiv1.ShowCost(budget))
		}
		return out, r.endAssess(ctx, e, res, s.fail(err))
	}
	verdict := dependencyVerdict(a, in.MaxMRLines)
	s.done(agentResult(role, res, string(verdict)), "costUSD", res.CostUSD)
	out.Summary = fmt.Sprintf("Assessed !%d: %s", e.MR, verdict)
	now := metav1.NewTime(r.now())
	return out, r.patchEntry(ctx, e, func(x *aiv1.DependencyEntry) {
		x.State, x.AssessedSHA, x.Verdict, x.Reason = aiv1.DependencyAssessed, e.HeadSHA, verdict, ""
		x.Answers = aiv1.DependencyAnswers{Sense: a.Sense, Behaviour: a.Behaviour, Feasibility: a.Feasibility}
		x.ExtraBumps = a.ExtraBumps[:min(len(a.ExtraBumps), 20)] // the CRD's MaxItems
		x.EstimatedLines, x.AssessedAt, x.CostUSD = max(a.EstimatedLines, 0), &now, aiv1.ShowCost(res.CostUSD)
	})
}

// errHeadMoved: the source branch is no longer at the entry's head.
var errHeadMoved = errors.New("the head moved")

// assessCheckout checks out the merge request's head without a push policy
// (nothing can be pushed) and gathers the diff and the failed jobs.
func (r *Runner) assessCheckout(ctx context.Context, gl gitlab.API, glProject string, mr *gitlab.MergeRequest, e aiv1.DependencyEntry) (assessInput, error) {
	in := assessInput{MR: e, TargetBranch: mr.TargetBranch}
	proj, err := gl.GetProject(ctx, glProject)
	if err != nil {
		return in, fmt.Errorf("getting project: %w", err)
	}
	r.Mirror.Policy = nil
	if err := r.syncWorkspace(ctx, proj.HTTPURLToRepo, mr.SourceBranch, mr.TargetBranch, nil); err != nil {
		return in, err
	}
	if sha, _ := r.Mirror.resolve(ctx, "refs/remotes/origin/"+mr.SourceBranch); sha != e.HeadSHA {
		return in, errHeadMoved
	}
	diffs, err := gl.ListMergeRequestDiffs(ctx, glProject, mr.IID)
	if err != nil {
		return in, fmt.Errorf("reading the diff of !%d: %w", mr.IID, err)
	}
	var b strings.Builder
	for _, d := range diffs {
		fmt.Fprintf(&b, "### %s\n\n```diff\n%s\n```\n\n", d.NewPath, strings.ReplaceAll(d.Diff, "`", "'"))
	}
	in.Diff = textutil.Truncate(b.String(), maxAssessDiff)
	if p := mr.HeadPipeline; p != nil {
		in.PipelineStatus = p.Status
		if p.Status == "failed" {
			in.FailedJobs = assessJobLogs(ctx, gl, glProject, p.ID)
		}
	}
	return in, nil
}

// assessJobLogs renders the failed jobs of a pipeline, at most
// maxAssessJobs, with the last maxAssessLogLines lines of each log.
func assessJobLogs(ctx context.Context, gl gitlab.API, glProject string, pipelineID int64) string {
	jobs, err := failedJobs(ctx, gl, glProject, pipelineID)
	if err != nil {
		return fmt.Sprintf("(the failed jobs are not available: %v)", err)
	}
	var b strings.Builder
	for i, j := range jobs {
		if i == maxAssessJobs {
			fmt.Fprintf(&b, "\n%d more failed jobs are not shown.\n", len(jobs)-maxAssessJobs)
			break
		}
		trace, err := gl.JobTrace(ctx, glProject, j.ID)
		if err != nil {
			trace = fmt.Sprintf("(log not available: %v)", err)
		}
		tail := ciTail(textutil.Redact(trace, processSecrets()...), maxAssessLogLines, maxAssessLogBytes)
		fmt.Fprintf(&b, "\n### Job `%s` (stage %s)\n\n```text\n%s\n```\n", j.Name, j.Stage, strings.ReplaceAll(tail, "`", "'"))
	}
	return b.String()
}

// endAssess ends an assessment that failed with err. A usage limit, a
// budget stop of the task or a GitLab outage defers the run: the entry
// stays assessing and the next attempt assesses it. Any other failure
// leaves the entry notAssessed with a short reason, and the run succeeds.
func (r *Runner) endAssess(ctx context.Context, e aiv1.DependencyEntry, res *Result, err error) error {
	if _, limited := AsUsageLimit(err); limited || isBudgetStop(err) || gitLabTransient(err) {
		return err
	}
	now := metav1.NewTime(r.now())
	return r.patchEntry(ctx, e, func(x *aiv1.DependencyEntry) {
		x.State, x.Verdict, x.Reason, x.AssessedAt = aiv1.DependencyNotAssessed, "", textutil.Truncate(oneLine(err.Error()), 300), &now
		x.CostUSD = ""
		if res != nil {
			x.CostUSD = aiv1.ShowCost(res.CostUSD)
		}
	})
}

// patchEntry changes the task's entry of e, read again, if it is still
// assessing e's head: the operator may have changed it meanwhile.
func (r *Runner) patchEntry(ctx context.Context, e aiv1.DependencyEntry, mutate func(*aiv1.DependencyEntry)) error {
	return r.patchStatus(ctx, func(s *aiv1.AgentTaskStatus) {
		if s.Dependencies == nil {
			return
		}
		for i := range s.Dependencies.Entries {
			if x := &s.Dependencies.Entries[i]; x.MR == e.MR && x.HeadSHA == e.HeadSHA && x.State == aiv1.DependencyAssessing {
				mutate(x)
			}
		}
	})
}
