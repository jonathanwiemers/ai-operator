package controller

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"sigs.k8s.io/controller-runtime/pkg/log"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/rules"
)

// The owners' question about the pending issues held for a companion the
// milestone lacks (aiv1.PauseCompanionMissing): one prompt for all of them,
// asked once per set of issues and companions.

// missingCompanionItem is one held issue with the companion its plan entry
// names.
type missingCompanionItem struct {
	iid     int64
	title   string
	project string
}

// companionMissingItems are the pending issues held for a missing companion,
// by iid.
func (a *autopilot) companionMissingItems() []missingCompanionItem {
	var out []missingCompanionItem
	for _, it := range a.ap.Items {
		if it.State != aiv1.AutopilotItemPending || !companionMissingHeld(&it) {
			continue
		}
		m := missingCompanionItem{iid: it.IID, project: a.missingCompanion(it.IID)}
		for _, p := range a.st.Status.Plan {
			if p.IID == it.IID {
				m.title = p.Title
			}
		}
		if m.project != "" {
			out = append(out, m)
		}
	}
	slices.SortFunc(out, func(x, y missingCompanionItem) int { return int(x.iid - y.iid) })
	return out
}

// companionMissingKey is the prompt key of a set of held issues: its sorted
// "iid:project" pairs. "" for none.
func companionMissingKey(items []missingCompanionItem) string {
	keys := make([]string, 0, len(items))
	for _, m := range items {
		keys = append(keys, fmt.Sprintf("%d:%s", m.iid, m.project))
	}
	return strings.Join(keys, ",")
}

// companionMissingPrompt asks the owners once what to do with the issues
// held for a missing companion. A set asked about before (open, answered or
// closed) is not asked again; another set is a new prompt, and the lifetime
// sync closes the old one (companionMissingOver).
func (a *autopilot) companionMissingPrompt(ctx context.Context) error {
	items := a.companionMissingItems()
	key := companionMissingKey(items)
	if key == "" || slices.ContainsFunc(a.st.Status.Prompts, func(p aiv1.Prompt) bool {
		return p.Source.Kind == aiv1.PromptCompanionMissing && p.Source.Key == key
	}) {
		return nil
	}
	q, err := a.r.addPrompt(ctx, a.gl, a.st, a.st, a.buildCompanionMissingPrompt(items, key))
	if err != nil {
		return fmt.Errorf("posting the companion prompt: %w", err)
	}
	a.log.Info("companion prompt posted", "prompt", q.ID, "key", key)
	return nil
}

// buildCompanionMissingPrompt is the prompt about items: add the repo lines
// of the companions that are targets of the project (recommended, offered
// only when there is one), do it by hand (recommended without the first),
// drop the issues, or decide later.
func (a *autopilot) buildCompanionMissingPrompt(items []missingCompanionItem, key string) aiv1.Prompt {
	prefix := a.spec.Workflow.CommandPrefix
	targets := a.r.crossRepoTargets(a.spec)
	var list, lines []string
	var add, skip, drop []aiv1.PilotAction
	for _, m := range items {
		list = append(list, fmt.Sprintf("- #%d %s: needs `%s`", m.iid, inertLine(m.title, 200), inertLine(m.project, 200)))
		skip = append(skip, aiv1.PilotAction{Tool: "skip", IssueIID: m.iid, Note: "done by hand"})
		drop = append(drop, aiv1.PilotAction{Tool: "dropIssue", IssueIID: m.iid})
		t, ok := aiv1.FindCrossRepoTarget(targets, m.project)
		if !ok || slices.ContainsFunc(add, func(x aiv1.PilotAction) bool { return x.Repo == t.Project }) {
			continue
		}
		add = append(add, aiv1.PilotAction{Tool: "addRepo", Repo: t.Project})
		lines = append(lines, "`"+repoLine(prefix, t)+"`")
	}
	p := aiv1.Prompt{
		Source:   aiv1.PromptSource{Kind: aiv1.PromptCompanionMissing, Task: a.st.Name, Key: key},
		Question: "The plan gives these issues a companion repository the milestone has no repo line for, so they are held before they start. How should they go on?",
		Context:  strings.Join(list, "\n"),
	}
	if len(add) > 0 {
		p.Options = append(p.Options, aiv1.PromptOption{Label: cutText("Add "+strings.Join(lines, ", ")+" and re-plan", aiv1.MaxPromptOptionLabel),
			Recommended: true, Actions: add, Consequence: "The milestone is planned again with the companion.",
			Detail: "The line goes into the milestone description after its operator lines; issues whose companion is no target of this project stay held."})
	}
	p.Options = append(p.Options,
		aiv1.PromptOption{Label: "Do it by hand", Recommended: len(add) == 0, Actions: skip,
			Consequence: fmt.Sprintf("The issues are skipped; one closed with `%s` counts as merged.", a.spec.Workflow.DoneLabel),
			Detail:      "Make the change yourself, then close the issue with the done label so the issues that wait for it can start."},
		aiv1.PromptOption{Label: "Drop the issues", Actions: drop, Consequence: "The issues are closed with a comment and skipped.",
			Detail: "Use this when the milestone does not need the change."},
		aiv1.PromptOption{Label: "Decide later", Detail: "Nothing changes; the issues stay held."})
	for i := range p.Options {
		p.Options[i].ID = string(rune('A' + i))
	}
	return p
}

// repoLine is the repo line of target t: with merge when it lets autopilot
// merge there.
func repoLine(prefix string, t aiv1.CrossRepoTarget) string {
	if t.AutoMerge {
		return prefix + " repo " + t.Project + " merge"
	}
	return prefix + " repo " + t.Project
}

// companionMissingOver reports whether companionMissing prompt p is about a
// set of held issues that is no longer the milestone's (spec task st): none
// is held any more, or a re-plan changed the set.
func companionMissingOver(p aiv1.Prompt, st *aiv1.AgentTask) bool {
	if st == nil || st.Status.Autopilot == nil {
		return false
	}
	a := &autopilot{st: st, ap: st.Status.Autopilot}
	return companionMissingKey(a.companionMissingItems()) != p.Source.Key
}

// validDrop checks a dropIssue against the queue of st: a pending or skipped
// issue of it, never an active or merged one.
func validDrop(iid int64, st *aiv1.AgentTask) error {
	if !queueRunning(st) {
		return errors.New("this milestone has no autopilot queue")
	}
	i := slices.IndexFunc(st.Status.Autopilot.Items, func(it aiv1.AutopilotItem) bool { return it.IID == iid })
	switch {
	case i < 0:
		return fmt.Errorf("#%d is not an issue of the queue", iid)
	case st.Status.Autopilot.Items[i].State != aiv1.AutopilotItemPending && st.Status.Autopilot.Items[i].State != aiv1.AutopilotItemSkipped:
		return fmt.Errorf("#%d is %s; only a pending or skipped issue can be dropped", iid, strings.ToLower(string(st.Status.Autopilot.Items[i].State)))
	}
	return nil
}

// addRepo appends the repo line of companion target project to the
// milestone description, read again; a repo line for it there already
// changes nothing. The next poll re-plans the milestone as for any repo-line
// change. It returns what happened.
func (r *AgentProjectReconciler) addRepo(ctx context.Context, gl gitlab.API, spec aiv1.AgentProjectSpec, st *aiv1.AgentTask, project string) (string, error) {
	t, ok := aiv1.FindCrossRepoTarget(r.crossRepoTargets(spec), project)
	if !ok {
		return "", fmt.Errorf("`%s` is no companion target of this project any more", inertLine(project, 200))
	}
	prefix := spec.Workflow.CommandPrefix
	m, err := gl.GetMilestone(ctx, spec.GitLab.Project, st.Spec.Milestone.ID)
	if err != nil {
		return "", fmt.Errorf("reading the milestone: %w", err)
	}
	desc := rules.AddRepo(m.Description, prefix, t.Project, t.AutoMerge)
	if desc == m.Description {
		return "the milestone has a repo line for it already", nil
	}
	if _, err := gl.UpdateMilestoneDescription(ctx, spec.GitLab.Project, m.ID, desc); err != nil {
		return "", err
	}
	log.FromContext(ctx).Info("milestone repo line added", "milestone", st.Spec.Milestone.Title, "project", t.Project, "merge", t.AutoMerge)
	return "added `" + repoLine(prefix, t) + "`", nil
}

// dropIssue closes issue iid as dropped from the plan at an owner's answer
// (how), the comment first: GitLab issues have no close reason, the comment
// records it.
func dropIssue(ctx context.Context, gl gitlab.API, spec aiv1.AgentProjectSpec, how string, iid int64) error {
	body := fmt.Sprintf("🤖 Dropped from the plan (%s): the issue is closed and autopilot skips it.", how)
	if _, err := gl.CreateIssueNote(ctx, spec.GitLab.Project, iid, body); err != nil {
		return fmt.Errorf("commenting on #%d: %w", iid, err)
	}
	wf := spec.Workflow
	if _, err := gl.UpdateIssue(ctx, spec.GitLab.Project, iid, gitlab.UpdateIssueOptions{
		StateEvent: "close", RemoveLabels: append(wf.ActiveLabels(), wf.DraftLabel),
	}); err != nil {
		return fmt.Errorf("closing #%d: %w", iid, err)
	}
	return nil
}
