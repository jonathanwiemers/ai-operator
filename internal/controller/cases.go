package controller

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"time"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/problem"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// syncCases records the project's open cases as the poll left them: the
// problems of its milestones and of the loose issues queue, and the agents'
// open questions. It runs after the pilots, when the poll's prompts, holds
// and pauses are final, and only in a poll that listed every milestone: a
// case missing from the list closes. Recording never fails the poll.
func (p *projectPoll) syncCases() {
	record := p.r.caseRecorder()
	if record == nil {
		return
	}
	set := store.CaseSet{Project: store.ProjectKey{Namespace: p.project.Namespace, Name: p.project.Name}, At: p.r.now()}
	hasCase := map[int64]bool{} // by issue
	add := func(sc store.CaseScope, kind, cause string, since time.Time) {
		var jobs []string
		if t := p.implTasks[sc.IssueIID]; t != nil && t.Status.CI != nil {
			jobs = slices.Sorted(slices.Values(t.Status.CI.FailedJobs))
		}
		set.Open = append(set.Open, store.Case{CaseScope: sc, Key: caseKey(set.Project, sc, kind, since), Kind: kind, Cause: cause,
			Fingerprint: problem.Fingerprint(kind, jobs, cause), FailedJobs: jobs, OpenedAt: since})
		hasCase[sc.IssueIID] = true
	}
	holders := slices.Clone(p.specTasks)
	if p.queueTask != nil {
		holders = append(holders, p.queueTask)
	}
	for _, st := range holders {
		sc := store.CaseScope{Queue: st.Spec.Milestone == nil}
		if st.Spec.Milestone != nil {
			sc.MilestoneIID = st.Spec.Milestone.IID
		}
		for _, iid := range problem.Open(st) {
			sc.IssueIID = iid
			add(sc, problem.Kind(st, p.implTasks[iid], iid), problem.Why(st, iid), caseSince(st, iid))
		}
		if ap := st.Status.Autopilot; ap != nil {
			for _, it := range ap.Items {
				if it.State == aiv1.AutopilotItemMerged {
					set.Merged = append(set.Merged, it.IID)
				}
			}
		}
	}
	for _, iid := range slices.Sorted(maps.Keys(p.implTasks)) {
		t := p.implTasks[iid]
		if hasCase[iid] || !slices.ContainsFunc(t.Status.Prompts, func(q aiv1.Prompt) bool {
			return q.Source.Kind == aiv1.PromptNeedsInput && q.State == aiv1.PromptOpen
		}) {
			continue
		}
		sc := store.CaseScope{IssueIID: iid}
		if t.Spec.Milestone != nil {
			sc.MilestoneIID = t.Spec.Milestone.IID
		} else if _, it := p.queueItem(iid); it != nil {
			sc.Queue = true
		}
		add(sc, string(aiv1.PauseNeedsInput), problem.Why(t, iid), caseSince(t, iid))
	}
	// The queue drops merged items one by one and milestones come in GitLab's
	// order: a fixed order keeps an unchanged list the same.
	slices.SortFunc(set.Open, func(a, b store.Case) int { return cmp.Compare(a.Key, b.Key) })
	slices.Sort(set.Merged)
	record(set)
}

// caseSince is when the problem iid (0: the milestone) of st started: its
// hold, else the pause over it, else its oldest open prompt. Without any it
// is st's creation, which is the same on every poll.
func caseSince(st *aiv1.AgentTask, iid int64) time.Time {
	if ap := st.Status.Autopilot; ap != nil {
		for _, it := range ap.Items {
			if iid != 0 && it.IID == iid && it.State == aiv1.AutopilotItemActive && it.Hold != nil {
				return it.Hold.Since.Time
			}
		}
		if ap.Phase == aiv1.AutopilotPaused && aiv1.ProblemIssue(ap) == iid && ap.PausedAt != nil {
			return ap.PausedAt.Time
		}
	}
	for _, q := range st.Status.Prompts {
		if q.State == aiv1.PromptOpen && q.Source.IssueIID == iid && q.PostedAt != nil {
			return q.PostedAt.Time
		}
	}
	return st.CreationTimestamp.Time
}

// caseKey names the case of a problem that started at since.
func caseKey(p store.ProjectKey, sc store.CaseScope, kind string, since time.Time) string {
	where := fmt.Sprint(sc.MilestoneIID)
	if sc.Queue {
		where = "queue"
	}
	return fmt.Sprintf("case/%s/%s/%s/%d/%s/%d", p.Namespace, p.Name, where, sc.IssueIID, kind, since.Unix())
}

// caseRecorder is where syncCases records: the test's hook, else History;
// nil without a database.
func (r *AgentProjectReconciler) caseRecorder() func(store.CaseSet) {
	if r.recordCases != nil {
		return r.recordCases
	}
	if r.History == nil {
		return nil
	}
	return r.History.RecordCases
}
