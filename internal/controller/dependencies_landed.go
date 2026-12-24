package controller

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"k8s.io/apimachinery/pkg/api/equality"
	"sigs.k8s.io/controller-runtime/pkg/log"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/marker"
)

// landDependencies follows the queue issue of each handed-over entry. Once
// its queue item merged as !N, the open Renovate merge requests of the
// dependencies the run bumped are closed as superseded by !N (Decision 4),
// and Renovate's own one, if GitLab did not mark it merged, is closed as
// landed in !N (Decision 5). Once the item left without a merge, the entry
// waits with the reason (D967-P2). Each changed entry is saved at once.
// An item that left because Renovate's merge request ended, or one the queue's
// status dropped although its issue is closed (looked up only on a poll that
// listed the merge requests), ends the entry as that one ended.
// finishDependencies owns the entries whose merge request left.
func (p *projectPoll) landDependencies(ctx context.Context, listed bool) error {
	task := p.depsTask
	if task.Status.Dependencies == nil {
		return nil
	}
	qt := p.queueTask
	if qt == nil {
		qt = p.findQueueTask()
	}
	var errs []error
	for i := range task.Status.Dependencies.Entries {
		e := task.Status.Dependencies.Entries[i]
		if unfinishedUpdate(e) || e.Issue == 0 || e.HandedOver == nil || e.Handover != aiv1.HandoverQueued && e.Handover != aiv1.HandoverWaiting {
			continue
		}
		it := lastQueueItem(qt, e.Issue)
		orig := task.DeepCopy()
		switch {
		case it == nil && qt == nil && !p.spec.LooseIssues.Enabled:
			p.waitDependency(&task.Status.Dependencies.Entries[i], fmt.Sprintf("#%d left the queue: the queue was switched off", e.Issue))
		case it == nil:
			if !listed || e.Handover != aiv1.HandoverQueued {
				continue
			}
			is, err := p.gl.GetIssue(ctx, p.spec.GitLab.Project, e.Issue)
			if err != nil && !gitlab.IsNotFound(err) {
				errs = append(errs, fmt.Errorf("!%d: getting issue #%d: %w", e.MR, e.Issue, err))
				continue
			}
			if err == nil && is.State == "opened" {
				continue
			}
			if err := p.endOrWait(ctx, i); err != nil {
				errs = append(errs, fmt.Errorf("!%d: %w", e.MR, err))
			}
		case it.State == aiv1.AutopilotItemLeft && it.LeftReason == updateEnded(e.MR, false):
			if err := p.endOrWait(ctx, i); err != nil {
				errs = append(errs, fmt.Errorf("!%d: %w", e.MR, err))
			}
		case it.State == aiv1.AutopilotItemLeft:
			p.waitDependency(&task.Status.Dependencies.Entries[i], inertLine(fmt.Sprintf("#%d left the queue: %s", e.Issue, it.LeftReason), 299))
		case it.State == aiv1.AutopilotItemMerged:
			if err := p.landMerged(ctx, i, it.MergeRequestIID); err != nil {
				errs = append(errs, fmt.Errorf("!%d: %w", e.MR, err))
			}
		}
		if !equality.Semantic.DeepEqual(orig.Status.Dependencies.Entries, task.Status.Dependencies.Entries) {
			if err := p.saveDeps(ctx, orig, "dependencies.landed"); err != nil {
				return errors.Join(append(errs, err)...)
			}
		}
	}
	return errors.Join(errs...)
}

// landMerged ends entry i, whose queue item is Merged with !n. Only a merged
// !n landed it: an issue closed as done by hand is Merged too, without a
// merge request or with one that was not merged. Then Renovate's own one
// decides.
func (p *projectPoll) landMerged(ctx context.Context, i int, n int64) error {
	e := &p.depsTask.Status.Dependencies.Entries[i]
	if waitsClosed(*e) {
		return nil
	}
	if n != 0 && n != e.MR {
		mr, err := p.gl.GetMergeRequest(ctx, p.spec.GitLab.Project, n)
		if err != nil && !gitlab.IsNotFound(err) {
			return fmt.Errorf("reading the agent's merge request !%d: %w", n, err)
		}
		if err == nil && mr.State == "merged" {
			return p.landEntry(ctx, i, n)
		}
	}
	return p.endOrWait(ctx, i)
}

// stillOpen is why an entry waits whose issue was closed before Renovate's
// merge request ended.
func stillOpen(e aiv1.DependencyEntry) string {
	return fmt.Sprintf("#%d was closed, but !%d is still open", e.Issue, e.MR)
}

// waitsClosed reports whether e waits with stillOpen already: the listing
// sees its merge request end, so it is not read again.
func waitsClosed(e aiv1.DependencyEntry) bool {
	return e.Handover == aiv1.HandoverWaiting && e.WaitingReason == stillOpen(e)
}

// endOrWait ends entry i, whose issue is through without a landed fix, as
// Renovate's merge request ended. While that one is open the entry waits for
// an owner.
func (p *projectPoll) endOrWait(ctx context.Context, i int) error {
	e := &p.depsTask.Status.Dependencies.Entries[i]
	if waitsClosed(*e) {
		return nil
	}
	open, err := p.finishEntry(ctx, i)
	if err == nil && open {
		p.waitDependency(e, stillOpen(*e))
	}
	return err
}

// lastQueueItem is the newest item of issue iid in the queue of qt; nil when
// there is none.
func lastQueueItem(qt *aiv1.AgentTask, iid int64) *aiv1.AutopilotItem {
	if qt == nil || qt.Status.Autopilot == nil {
		return nil
	}
	return newestItem(qt.Status.Autopilot.Items, iid)
}

// newestItem is the newest of items of issue iid; nil when there is none.
func newestItem(items []aiv1.AutopilotItem, iid int64) *aiv1.AutopilotItem {
	for i := len(items) - 1; i >= 0; i-- {
		if items[i].IID == iid {
			return &items[i]
		}
	}
	return nil
}

// landEntry records that entry i landed in the agent's merge request !n:
// first the superseded merge requests are closed and recorded, then
// Renovate's own one is closed if it is still open, and the entry is merged.
// On an error the entry stays as it is, so the next poll tries again.
func (p *projectPoll) landEntry(ctx context.Context, i int, n int64) error {
	entries := p.depsTask.Status.Dependencies.Entries
	for _, j := range p.supersededBy(i) {
		closed, err := p.closeSuperseded(ctx, entries[j].MR, n)
		if err != nil {
			return fmt.Errorf("closing !%d as superseded: %w", entries[j].MR, err)
		}
		if closed {
			o := &entries[j]
			o.Handover, o.LandedMR, o.WaitingReason, o.WaitingSince = aiv1.HandoverSuperseded, n, "", nil
		}
	}
	e := &entries[i]
	mr, err := p.gl.GetMergeRequest(ctx, p.spec.GitLab.Project, e.MR)
	if err != nil && !gitlab.IsNotFound(err) {
		return fmt.Errorf("reading the merge request: %w", err)
	}
	// Merged by GitLab, closed by someone or deleted meanwhile: nothing to close.
	if err == nil && mr.State == "opened" {
		if err := p.closeLanded(ctx, e.MR, marker.DependencyLanded(n), fmt.Sprintf("Landed in !%d.", n)); err != nil {
			return err
		}
	}
	e.Handover, e.LandedMR, e.WaitingReason, e.WaitingSince = aiv1.HandoverMerged, n, "", nil
	log.FromContext(ctx).Info("dependency update landed", "mr", e.MR, "landedIn", n)
	return nil
}

// supersededBy are the indexes of the entries whose dependency the run of
// entry i's issue bumped: an entry the assessment named for the bump, or
// else one whose title names the dependency as a whole token. Only entries
// still open and without a queue issue of their own count.
func (p *projectPoll) supersededBy(i int) []int {
	entries := p.depsTask.Status.Dependencies.Entries
	e := entries[i]
	run := p.implementRun(e.Issue)
	if run == nil || run.Dependency == nil {
		return nil
	}
	bumps := slices.Concat(e.HandedOver.ExtraBumps, e.ExtraBumps)
	var out []int
	for _, name := range run.Dependency.Bumped {
		var named []int64
		for _, b := range bumps {
			if b.Name == name && b.MR != 0 {
				named = append(named, b.MR)
			}
		}
		for j, o := range entries {
			if j == i || o.State == aiv1.DependencyLeft || o.Issue != 0 || o.Handover != "" && o.Handover != aiv1.HandoverWaiting || slices.Contains(out, j) {
				continue
			}
			if len(named) > 0 && slices.Contains(named, o.MR) || len(named) == 0 && titleNames(o.Title, name) {
				out = append(out, j)
			}
		}
	}
	return out
}

// titleNames reports whether title has name as a whole token: a word
// between spaces, without surrounding quotes, brackets or punctuation.
func titleNames(title, name string) bool {
	if name == "" {
		return false
	}
	for f := range strings.FieldsSeq(title) {
		if strings.EqualFold(strings.Trim(f, "`'\"()[]{},;:."), name) {
			return true
		}
	}
	return false
}

// closeSuperseded closes !iid as superseded by !n if it is still open and a
// dependency update by the matching rule, read again from GitLab: a merge
// request a person opened is never closed. It reports whether it closed it.
func (p *projectPoll) closeSuperseded(ctx context.Context, iid, n int64) (bool, error) {
	mr, err := p.gl.GetMergeRequest(ctx, p.spec.GitLab.Project, iid)
	if err != nil {
		return false, fmt.Errorf("reading the merge request: %w", err)
	}
	if mr.State != "opened" || !dependencyMR(p.spec.DependencyUpdates, *mr) {
		return false, nil
	}
	return true, p.closeLanded(ctx, iid, marker.DependencyLanded(n), fmt.Sprintf("Superseded by !%d.", n))
}

// closeLanded posts text with mark on !iid and closes it (closeWithNote).
func (p *projectPoll) closeLanded(ctx context.Context, iid int64, mark, text string) error {
	if err := closeWithNote(ctx, p.gl, p.spec.GitLab.Project, p.project.Status.BotUserID, iid, mark, text); err != nil {
		return err
	}
	log.FromContext(ctx).Info("dependency update closed", "mr", iid, "note", text)
	return nil
}

// closeWithNote posts text with mark on !iid, or adopts the note of bot with
// mark a crash left, and then closes !iid: note first, so a retry after a
// failed close posts no second note (D967-P3).
func closeWithNote(ctx context.Context, gl gitlab.API, glProject string, bot, iid int64, mark, text string) error {
	notes, err := gl.ListMergeRequestNotes(ctx, glProject, iid)
	if err != nil {
		return fmt.Errorf("listing notes: %w", err)
	}
	if !botNoted(notes, bot, mark) {
		if _, err := gl.CreateMergeRequestNote(ctx, glProject, iid, text+"\n\n"+mark); err != nil {
			return fmt.Errorf("posting the note: %w", err)
		}
	}
	if _, err := gl.UpdateMergeRequest(ctx, glProject, iid, gitlab.UpdateMergeRequestOptions{StateEvent: "close"}); err != nil {
		return fmt.Errorf("closing: %w", err)
	}
	return nil
}

// botNoted reports whether bot wrote one of notes with mark.
func botNoted(notes []gitlab.Note, bot int64, mark string) bool {
	return slices.ContainsFunc(notes, func(nt gitlab.Note) bool {
		return bot != 0 && nt.Author.ID == bot && !nt.System && strings.Contains(nt.Body, mark)
	})
}
