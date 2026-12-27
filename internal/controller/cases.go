package controller

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"sigs.k8s.io/controller-runtime/pkg/log"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/command"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/problem"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// syncCases records the project's open cases as the poll left them: the
// problems of its milestones and of the loose issues queue, and the agents'
// open questions. It runs after the pilots, when the poll's prompts, holds
// and pauses are final, and only in a poll that listed every milestone: a
// case missing from the list closes. What was tried on a case until
// two polls ago did not help once the tries have ended (tryEnded); the margin
// is for commands, which apply a poll after they are recorded. Recording never
// fails the poll.
func (p *projectPoll) syncCases() {
	record := p.r.caseRecorder()
	if record == nil {
		return
	}
	now := p.r.now()
	set := store.CaseSet{Project: store.ProjectKey{Namespace: p.project.Namespace, Name: p.project.Name}, At: now}
	hasCase := map[int64]bool{} // by issue
	add := func(st *aiv1.AgentTask, sc store.CaseScope, kind, cause string, since time.Time) {
		jobs := failedJobs(p.implTasks[sc.IssueIID])
		c := store.Case{CaseScope: sc, Key: caseKey(set.Project, sc, kind, since), Kind: kind, Cause: cause,
			Fingerprint: problem.Fingerprint(kind, jobs, cause), FailedJobs: jobs, OpenedAt: since}
		if tryEnded(p.spec, st, p.implTasks[sc.IssueIID], sc.IssueIID, now) {
			c.TriedUntil = now.Add(-2 * p.spec.PollInterval.Duration)
		}
		set.Open = append(set.Open, c)
		hasCase[sc.IssueIID] = true
	}
	holders := slices.Clone(p.specTasks)
	if p.queueTask != nil {
		holders = append(holders, p.queueTask)
	}
	for _, st := range holders {
		sc := caseScope(st)
		for _, iid := range problem.Open(st) {
			sc.IssueIID = iid
			add(st, sc, problem.Kind(st, p.implTasks[iid], iid), problem.Why(st, iid), caseSince(st, iid))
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
		add(nil, sc, string(aiv1.PauseNeedsInput), problem.Why(t, iid), caseSince(t, iid))
	}
	// The queue drops merged items one by one and milestones come in GitLab's
	// order: a fixed order keeps an unchanged list the same.
	slices.SortFunc(set.Open, func(a, b store.Case) int { return cmp.Compare(a.Key, b.Key) })
	slices.Sort(set.Merged)
	record(set)
}

// caseScope is the scope of the cases of st, a milestone's spec task or the
// Queue task, without an issue.
func caseScope(st *aiv1.AgentTask) store.CaseScope {
	if st.Spec.Milestone == nil {
		return store.CaseScope{Queue: true}
	}
	return store.CaseScope{MilestoneIID: st.Spec.Milestone.IID}
}

// failedJobs are the failed jobs of t (nil: none), sorted, as a case has them.
func failedJobs(t *aiv1.AgentTask) []string {
	if t == nil || t.Status.CI == nil {
		return nil
	}
	return slices.Sorted(slices.Values(t.Status.CI.FailedJobs))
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

// ownerActed records what an owner did about issue iid (0: the milestone) of
// st, the milestone's spec task or the Queue task; for an issue without
// either st is nil and a has its project and milestone. a brings its Key,
// Actor, Action and Hint, and the same Key for a command that is applied
// again. Every owner's action goes through here, once it was applied, but for an
// answer to a prompt, which may be about no problem (answerPrompt): it also
// starts the pilot's tries on the issue again (restartTries) and is progress on
// the open problem (noteOwnerActed). coord is the
// poll's copy of the pilot, nil when it has none.
func (r *AgentProjectReconciler) ownerActed(ctx context.Context, st, coord *aiv1.AgentTask, iid int64, a store.CaseAction) {
	a.By = store.CaseByOwner
	r.acted(st, iid, a)
	r.noteOwnerActed(ctx, st, iid)
	r.ownerRestartsTries(ctx, st, coord, iid, a.Action)
}

// ownerRestartsTries is restartTries after an owner's action, which counts also
// when it fails.
func (r *AgentProjectReconciler) ownerRestartsTries(ctx context.Context, st, coord *aiv1.AgentTask, iid int64, action string) {
	if err := r.restartTries(ctx, st, coord, iid); err != nil {
		log.FromContext(ctx).Info("the pilot's tries do not start again after an owner's action", "issue", iid, "action", action, "error", err.Error())
	}
}

// acted records action a, with its By, on issue iid (0: the milestone) of st
// (see ownerActed). The store drops it when the issue has no case.
func (r *AgentProjectReconciler) acted(st *aiv1.AgentTask, iid int64, a store.CaseAction) {
	record := r.recordCaseAction
	if record == nil {
		if r.History == nil {
			return
		}
		record = r.History.RecordCaseAction
	}
	if st != nil {
		a.Project = store.ProjectKey{Namespace: st.Namespace, Name: st.Spec.ProjectRef}
		a.CaseScope = caseScope(st)
	}
	a.IssueIID, a.At = iid, r.now()
	record(a)
}

// actionNames are the commands' words whose action on a case is one of the
// pilot's tools, or is not in lower case.
var actionNames = map[string]string{"mergebase": "mergeBase", "retryjobs": "retryJobs", "startanyway": "startAnyway", "endmilestone": "endMilestone"}

// issueWords are the commands whose first argument is an issue.
var issueWords = []string{"skip", "unskip", "startAnyway", "merge", "rebase", "mergeBase", "retryJobs", "no-release", "drop"}

// stopped are the issues that are held or paused for, and 0 while the whole
// milestone is paused.
func (a *autopilot) stopped() []int64 {
	var out []int64
	for _, it := range a.ap.Items {
		if heldItem(a.ap, it.IID) != nil {
			out = append(out, it.IID)
		}
	}
	if iid := aiv1.ProblemIssue(a.ap); a.ap.Phase == aiv1.AutopilotPaused && !slices.Contains(out, iid) {
		out = append(out, iid)
	}
	return out
}

// ownerDid records the applied command word arg of an owner: on the issue it
// names, else on the milestone or queue. A resume counts for what it let go
// on of before, what was stopped until then: nothing when it was refused.
// One without an issue counts for the milestone too.
func (a *autopilot) ownerDid(ctx context.Context, key, actor, word, arg string, before []int64) {
	word = cmp.Or(actionNames[word], word)
	first, _, _ := strings.Cut(arg, " ")
	iid, _ := strconv.ParseInt(strings.TrimPrefix(first, "#"), 10, 64)
	act := store.CaseAction{Key: key, Actor: actor, Action: word}
	if word != "resume" {
		if !slices.Contains(issueWords, word) {
			iid = 0
		}
		a.r.ownerActed(ctx, a.st, a.pilotTask, iid, act)
		return
	}
	after := a.stopped()
	went := slices.DeleteFunc(slices.Clone(before), func(n int64) bool { return slices.Contains(after, n) })
	if iid == 0 && len(went) > 0 && !slices.Contains(went, 0) {
		went = append(went, 0)
	}
	for _, n := range went {
		act.Key = key
		if n != iid {
			act.Key = fmt.Sprintf("%s/%d", key, n)
		}
		a.r.ownerActed(ctx, a.st, a.pilotTask, n, act)
	}
}

// ownersNotes are the notes written by one of owners. A failed lookup is
// logged and counts as no owner: recording never fails the poll.
func (g *commandGate) ownersNotes(ctx context.Context, notes []gitlab.Note, owners []string) []gitlab.Note {
	return slices.DeleteFunc(slices.Clone(notes), func(n gitlab.Note) bool {
		ok, err := g.isOwner(ctx, n.Author.ID, owners)
		if err != nil {
			log.FromContext(ctx).Info("a command is not recorded on its case", "note", n.ID, "error", err.Error())
		}
		return !ok
	})
}

// noteAction is what the command note n asks for on its issue: a review, a
// run with the words after the prefix as its hint, or without words a retry.
// The words "retry" and "instruct", which the ways out of a hold name, are
// read as such.
func noteAction(n gitlab.Note, prefix string) store.CaseAction {
	a := store.CaseAction{Key: noteKey(n), Actor: n.Author.Username, Action: "instruct"}
	if command.IsReview(n.Body, prefix) {
		a.Action = "reReview"
		return a
	}
	words := strings.TrimLeft(strings.TrimPrefix(strings.TrimSpace(n.Body), prefix), ": \t\r\n")
	if f := strings.Fields(words); len(f) > 0 && strings.EqualFold(strings.TrimSuffix(f[0], ":"), "instruct") {
		words = strings.TrimSpace(words[len(f[0]):])
	}
	if words == "" || strings.EqualFold(words, "retry") {
		a.Action = "retry"
		return a
	}
	a.Hint = words
	return a
}

// noteKey and chatKey name the action of a comment, and of the Desk command
// m on task.
func noteKey(n gitlab.Note) string { return fmt.Sprintf("note/%d", n.ID) }

func chatKey(task *aiv1.AgentTask, m aiv1.ChatMessage) string {
	return fmt.Sprintf("chat/%s/%d", task.Name, m.ID)
}

// promptKey names an answer to prompt p of task, given in Desk message msg
// (0: in GitLab).
func promptKey(task *aiv1.AgentTask, p aiv1.Prompt, msg int64) string {
	return fmt.Sprintf("prompt/%s/%s/%s/%d/%d", task.Namespace, task.Name, p.ID, postedUnix(p), msg)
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
