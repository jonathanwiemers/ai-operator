package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/lessons"
)

// maxLessonsDropped bounds the reasons in status.lessons.dropped: an answer
// can hold any number of proposals and marks.
const maxLessonsDropped = 20

// runLessons asks the lessons role for proposals from the digest in
// spec.lessons: a read-only checkout of the default branch and one call. The
// proposals that pass lessons.Check, the marks that pass
// lessons.CheckRecurrences and why the others did not go to status.lessons;
// nothing goes to GitLab. A failed call leaves the status as it is, and Step
// defers or fails the run.
func (r *Runner) runLessons(ctx context.Context, gl gitlab.API, task *aiv1.AgentTask, spec aiv1.AgentProjectSpec) (*Outcome, error) {
	out := &Outcome{Result: aiv1.RunResultSucceeded}
	if done := task.Status.Lessons; done != nil && done.Request == task.Spec.RunRequest {
		// Cut off after the result was written: not paid for twice.
		out.Summary = lessons.Summary(done)
		return out, nil
	}
	req := task.Spec.Lessons
	if req == nil {
		return out, errors.New("the task has no lessons request (spec.lessons)")
	}
	var digest lessons.Digest
	if err := json.Unmarshal([]byte(req.Digest), &digest); err != nil {
		return out, fmt.Errorf("reading the digest of spec.lessons: %w", err)
	}
	guide, err := r.lessonsCheckout(ctx, gl, spec.GitLab.Project)
	if err != nil {
		return out, err
	}

	role := spec.Lessons.Agent
	prompt := buildLessonsPrompt(req, guide, spec.Agents)
	inv := roleInvocation(role, lessonsSystemPrompt, readOnlyTools, lessonsSchema, true)
	inv.Role, inv.Kind = "lessons", aiv1.CallKindLessons
	inv = withNoPersistence(inv, role.Engine)
	setting := "lessons.agent.maxBudgetUSD"
	if own := aiv1.CostOf(role.MaxBudgetUSD); own <= 0 || own > aiv1.CostOf(spec.Lessons.MaxUSD) {
		inv.MaxBudgetUSD, setting = spec.Lessons.MaxUSD, "lessons.maxUSD"
	}
	s := r.step(ctx, "propose lessons", "engine", role.Engine, "model", role.Model)
	a, res, err := invokeAs[lessonsAnswer](ctx, r, role, inv, prompt, &out.CostUSD)
	// The role is read-only; discard anything it touched anyway.
	resetErr := r.Agent.Reset(ctx, homeTree)
	switch budget := aiv1.CostOf(inv.MaxBudgetUSD); {
	case err != nil && res != nil && budget > 0 && res.CostUSD >= budget:
		err = fmt.Errorf("stopped at the $%s budget of a lessons run (%s): %w", aiv1.ShowCost(budget), setting, err)
	case err == nil && a.Proposals == nil:
		err = errors.New("the answer has no list of proposals")
	case err == nil:
		err = resetErr
	}
	if err != nil {
		return out, s.fail(err)
	}
	result := &aiv1.LessonsResult{Request: task.Spec.RunRequest}
	var dropped, droppedMarks []string
	result.Proposals, dropped = lessons.Check(a.Proposals, &digest, req.PastTitles, req.OperatorTarget)
	// No list of marks is no failure: the call is paid for, and the proposals
	// are useful without them.
	result.Recurrences, droppedMarks = lessons.CheckRecurrences(a.Recurrences, &digest, req.Live)
	result.Dropped = lessons.JoinDropped(dropped, droppedMarks, maxLessonsDropped)
	out.Summary = lessons.Summary(result)
	s.done(agentResult(role, res, out.Summary), "costUSD", res.CostUSD, "proposals", len(result.Proposals), "marks", len(result.Recurrences), "dropped", len(result.Dropped))
	return out, r.patchStatus(ctx, func(s *aiv1.AgentTaskStatus) { s.Lessons = result })
}

// lessonsCheckout checks out the default branch without a push policy
// (nothing can be pushed) and returns the CLAUDE.md at its head, "" without
// one.
func (r *Runner) lessonsCheckout(ctx context.Context, gl gitlab.API, glProject string) (string, error) {
	proj, err := gl.GetProject(ctx, glProject)
	if err != nil {
		return "", fmt.Errorf("getting project: %w", err)
	}
	r.Mirror.Policy = nil
	if err := r.syncWorkspace(ctx, proj.HTTPURLToRepo, proj.DefaultBranch, proj.DefaultBranch, nil); err != nil {
		return "", err
	}
	ref := "refs/remotes/origin/" + proj.DefaultBranch
	list, err := r.Mirror.run(ctx, false, "ls-tree", "--name-only", "--end-of-options", ref, "--", "CLAUDE.md")
	if err != nil || list == "" {
		return "", err
	}
	return r.Mirror.run(ctx, false, "cat-file", "blob", ref+":CLAUDE.md")
}
