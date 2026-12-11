package controller

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
)

// The owners' question about the pending issues held for a companion the
// milestone lacks (aiv1.PauseCompanionMissing): one prompt for all of them,
// asked once per set of issues and companions.

// missingCompanionItem is one held issue with the companions its plan entry
// names.
type missingCompanionItem struct {
	iid      int64
	title    string
	projects []string
}

// companionMissingItems are the pending issues held for a missing companion,
// by iid.
func (a *autopilot) companionMissingItems() []missingCompanionItem {
	var out []missingCompanionItem
	for _, it := range a.ap.Items {
		if it.State != aiv1.AutopilotItemPending || !companionMissingHeld(&it) {
			continue
		}
		m := missingCompanionItem{iid: it.IID, projects: a.missingCompanions(it.IID)}
		for _, p := range a.st.Status.Plan {
			if p.IID == it.IID {
				m.title = p.Title
			}
		}
		if len(m.projects) > 0 {
			out = append(out, m)
		}
	}
	slices.SortFunc(out, func(x, y missingCompanionItem) int { return int(x.iid - y.iid) })
	return out
}

// companionMissingKey is the prompt key of a set of held issues: its sorted
// "iid:project" pairs, several projects of one issue joined by "+". "" for
// none.
func companionMissingKey(items []missingCompanionItem) string {
	keys := make([]string, 0, len(items))
	for _, m := range items {
		keys = append(keys, fmt.Sprintf("%d:%s", m.iid, strings.Join(m.projects, "+")))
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

// buildCompanionMissingPrompt is the prompt about items: do it by hand
// (recommended), drop the issues, or decide later. Its context names each
// issue's companion and, when the cluster refuses it now, the reason.
func (a *autopilot) buildCompanionMissingPrompt(items []missingCompanionItem, key string) aiv1.Prompt {
	var list []string
	var skip, drop []aiv1.PilotAction
	for _, m := range items {
		needs := make([]string, 0, len(m.projects))
		for _, project := range m.projects {
			n := fmt.Sprintf("`%s`", inertLine(project, 200))
			if _, why := a.r.resolveCompanion(a.spec, project); why != "" {
				n += " (" + inertLine(why, 300) + ")"
			}
			needs = append(needs, n)
		}
		list = append(list, fmt.Sprintf("- #%d %s: needs %s", m.iid, inertLine(m.title, 200), strings.Join(needs, ", ")))
		skip = append(skip, aiv1.PilotAction{Tool: "skip", IssueIID: m.iid, Note: "done by hand"})
		drop = append(drop, aiv1.PilotAction{Tool: "dropIssue", IssueIID: m.iid})
	}
	p := aiv1.Prompt{
		Source:   aiv1.PromptSource{Kind: aiv1.PromptCompanionMissing, Task: a.st.Name, Key: key},
		Question: "The plan gives these issues a companion repository the cluster does not allow, so they are held before they start. How should they go on?",
		Context:  strings.Join(list, "\n"),
	}
	p.Options = append(p.Options,
		aiv1.PromptOption{Label: "Do it by hand", Recommended: true, Actions: skip,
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
