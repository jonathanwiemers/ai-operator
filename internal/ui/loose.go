package ui

import (
	"cmp"
	"fmt"
	"net/http"
	"slices"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/command"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/problem"
)

// looseIssuePages caps the issues without a milestone the view reads: 5
// pages of 100, the newest.
const looseIssuePages = 5

// LooseIssues is GET .../loose-issues: the project's loose issues queue. The
// open issues an owner may take into it are LooseOpen. Titles are data,
// rendered as text.
type LooseIssues struct {
	// Queue is nil while the project has no Queue task.
	Queue *LooseQueue `json:"queue" tstype:"LooseQueue | null"`
	// Items are the queue's issues, in queue order.
	Items []LooseItem `json:"items"`
	// Take: the caller may take and drop issues (Desk command messages on
	// QueueTask): one of OwnerSubjects, with chat.
	Take bool `json:"take"`
	// OwnerSubjects are the Desk logins who may act on the queue.
	OwnerSubjects []string `json:"ownerSubjects"`
	// QueueTask is the Queue task's name, the chat route's target.
	QueueTask string `json:"queueTask,omitempty"`
	// Problems are the facts of the queue's issues with an open problem, by
	// IID.
	Problems []problem.Facts `json:"problems"`
	// Reports say of each open problem of the queue whether it needs an owner,
	// what is wrong and what is tried: those of Problems, and the queue's own.
	Reports []LooseProblem `json:"reports"`
	// Prompts are the Queue task's questions to its owners, newest first,
	// answered through PilotTask.
	Prompts []PromptView `json:"prompts"`
	// Proposals are the queue pilot's open proposals.
	Proposals []ProposalView `json:"proposals"`
	// PilotTask is the queue's pilot (its Coordinate task), the composer's
	// target; empty without one. Take says whether the caller may write to it.
	PilotTask string `json:"pilotTask,omitempty"`
	// Round is the pilot's current round, absent before the first.
	Round *LooseRoundView `json:"round,omitempty"`
}

// LooseProblem is what the operator knows about an open problem of the queue.
// IssueIID is 0 for the queue's own. What and Trying are untrusted.
type LooseProblem struct {
	IssueIID int64        `json:"issueIID"`
	Section  LooseSection `json:"section"`
	// What is wrong: the summary's sentence, else the operator's reason.
	What string `json:"what"`
	// Trying is what the pilot does about it now, or did last.
	Trying   string    `json:"trying,omitempty"`
	OpenedAt time.Time `json:"openedAt"`
	// Report is unset until the operator recorded the problem: it works on it.
	Report *ProblemReport `json:"report,omitempty"`
	// Prompts are the IDs of the open prompts that belong to it.
	Prompts []string `json:"prompts"`
	// Try is the pilot's newest try, unset before the first. Try, Next and
	// HandOverAt are set only in section onIt.
	Try *LooseTry `json:"try,omitempty"`
	// Next is what the operator does next, one sentence.
	Next string `json:"next,omitempty"`
	// HandOverAt is when the problem is handed over to the owners if nothing
	// moves until then; unset when that does not happen by time.
	HandOverAt *time.Time `json:"handOverAt,omitempty"`
}

// LooseRoundView is the current round of the queue's pilot. RoundIssues and
// RoundHours are the project's limits, 0 for none.
type LooseRoundView struct {
	Number      int32       `json:"number"`
	StartedAt   metav1.Time `json:"startedAt"`
	Finished    int32       `json:"finished"`
	RoundIssues int32       `json:"roundIssues"`
	RoundHours  int32       `json:"roundHours"`
	// CostUSD is what the pilot spent in the round, for display (2 decimals).
	CostUSD string `json:"costUSD"`
}

// LooseQueue is the state of the loose issues queue.
type LooseQueue struct {
	Phase        aiv1.AutopilotPhase `json:"phase"`
	PausedReason string              `json:"pausedReason,omitempty"`
	// PausedAt is when the current pause started. Unset while the queue is not paused.
	PausedAt    *metav1.Time `json:"pausedAt,omitempty"`
	MaxParallel int32        `json:"maxParallel"`
	// FrozenAt is when the freeze began: the default branch is red with
	// mainHealth.freezeAutopilot, nothing starts or merges. Unset: not frozen.
	FrozenAt *metav1.Time `json:"frozenAt,omitempty"`
	// SlotsUsed are the active items, SlotsHeld those of them that are held:
	// they keep their slot.
	SlotsUsed int32 `json:"slotsUsed"`
	SlotsHeld int32 `json:"slotsHeld"`
	// BlockedBy and Blocked, a sentence, say why nothing starts, BlockedUntil
	// when that ends, if known. Unset while something can start.
	BlockedBy    LooseBlock   `json:"blockedBy,omitempty"`
	Blocked      string       `json:"blocked,omitempty"`
	BlockedUntil *metav1.Time `json:"blockedUntil,omitempty"`
}

// LooseItem is one issue of the queue. HeadSHA is the implement task's
// pushed head, what "/agent merge #N <sha>" names.
type LooseItem struct {
	IID     int64                   `json:"iid"`
	Title   string                  `json:"title"`
	WebURL  string                  `json:"webURL"`
	State   aiv1.AutopilotItemState `json:"state"`
	Section LooseSection            `json:"section"`
	// TakenBy is who took the issue: "@user" or "login via the Desk".
	TakenBy         string       `json:"takenBy,omitempty"`
	TakenAt         *metav1.Time `json:"takenAt,omitempty"`
	LeftAt          *metav1.Time `json:"leftAt,omitempty"`
	HoldReason      string       `json:"holdReason,omitempty"`
	LeftReason      string       `json:"leftReason,omitempty"`
	MergeRequestIID int64        `json:"mergeRequestIID,omitempty"`
	MergeRequestURL string       `json:"mergeRequestURL,omitempty"`
	MergedAt        *metav1.Time `json:"mergedAt,omitempty"`
	Task            string       `json:"task,omitempty"`
	HeadSHA         string       `json:"headSHA,omitempty"`
	// CIGreenSinceHold: the held issue's pipeline turned green since the
	// hold (ciGreenSinceHold).
	CIGreenSinceHold bool `json:"ciGreenSinceHold,omitempty"`
	// Doing is set for an active item.
	Doing *LooseDoing `json:"doing,omitempty"`
	// Work is what goes on in the issue; absent for a finished one and one that
	// has not started.
	Work *WorkState `json:"work,omitempty"`
}

// LooseOpen is GET .../loose-issues/open: the open issues without a milestone
// an owner may take into the queue, newest first, at most 500. Titles are
// data, rendered as text.
type LooseOpen struct {
	Issues []LooseIssue `json:"issues"`
}

// LooseIssue is an open GitLab issue without a milestone. InQueue: it is a
// pending, active or held item of the queue.
type LooseIssue struct {
	IID       int64      `json:"iid"`
	Title     string     `json:"title"`
	Labels    []string   `json:"labels"`
	Author    string     `json:"author"`
	UpdatedAt *time.Time `json:"updatedAt,omitempty"`
	WebURL    string     `json:"webURL"`
	InQueue   bool       `json:"inQueue"`
}

// looseIssues returns the project's loose issues queue from the cluster: no
// GitLab calls, so it works without a GitLab connection.
func (s *Server) looseIssues(w http.ResponseWriter, r *http.Request) {
	ap, tasks, ok := s.loadProject(w, r)
	if !ok {
		return
	}
	out := LooseIssues{Items: []LooseItem{}, OwnerSubjects: []string{},
		Problems: []problem.Facts{}, Reports: []LooseProblem{}, Prompts: []PromptView{}, Proposals: []ProposalView{}}
	if !ap.Spec.LooseIssues.Enabled {
		writeJSON(w, http.StatusOK, out)
		return
	}
	queue := queueTask(tasks)
	if queue != nil {
		p, now := principalOf(r), time.Now()
		state, works := looseStateOf(queue, tasks, now), worksOf(ap, tasks, now)
		out.QueueTask = queue.Name
		out.OwnerSubjects = append(out.OwnerSubjects, queue.Spec.OwnerSubjects...)
		out.Take = s.queueTake(p, ap, queue)
		out.Queue = &LooseQueue{Phase: aiv1.AutopilotRunning, MaxParallel: ap.Spec.LooseIssues.Parallel()}
		if st := queue.Status.Autopilot; st != nil {
			if st.Phase != "" {
				out.Queue.Phase = st.Phase
			}
			out.Queue.PausedReason, out.Queue.FrozenAt = st.PausedReason, st.FrozenAt
			if out.Queue.Phase == aiv1.AutopilotPaused {
				out.Queue.PausedAt = st.PausedAt
			}
			out.Items = looseItems(ap, tasks, st.Items)
			for i, it := range st.Items {
				out.Items[i].Section, out.Items[i].Work = state.section(it.IID), works.issue(it.IID)
				if it.State == aiv1.AutopilotItemActive {
					out.Items[i].Doing = looseDoing(ap, it, issueTask(tasks, it.IID), now)
				}
			}
			out.Queue.setSlots(ap, st.Items, now)
		} else {
			out.Queue.setSlots(ap, nil, now)
		}
		out.Problems = queueProblems(projectWeb(ap), queue, tasks, out.Items)
		pilot := queuePilot(tasks, queue.Name)
		out.Reports = looseProblems(ap, queue, pilot, tasks, state, now)
		if pilot != nil {
			out.PilotTask = pilot.Name
			if ps := pilot.Status.Pilot; ps != nil {
				for _, pr := range ps.Proposals {
					out.Proposals = append(out.Proposals, ProposalView{ID: pr.ID, Summary: pr.Summary, PostedAt: pr.PostedAt})
				}
			}
		}
		out.Prompts = slices.DeleteFunc(promptViews(queue, out.PilotTask, p.Username, out.Take),
			func(v PromptView) bool { return v.State.Closed() && !v.ToDo })
		out.Round = looseRound(ap, queue, pilot)
	}
	writeJSON(w, http.StatusOK, out)
}

// looseOpenIssues returns the open issues without a milestone, read with the
// user's token. With the queue off it reads nothing from GitLab.
func (s *Server) looseOpenIssues(w http.ResponseWriter, r *http.Request) {
	ap, tasks, ok := s.loadProject(w, r)
	if !ok {
		return
	}
	out := LooseOpen{Issues: []LooseIssue{}}
	if ap.Spec.LooseIssues.Enabled {
		if out.Issues, ok = s.openLooseIssues(w, r, ap, queueTask(tasks)); !ok {
			return
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// openLooseIssues lists the open issues without a milestone that the queue
// may take, newest first, and marks those in queue, which may be nil. It
// answers the request itself when GitLab does not return them.
func (s *Server) openLooseIssues(w http.ResponseWriter, r *http.Request, ap *aiv1.AgentProject, queue *aiv1.AgentTask) ([]LooseIssue, bool) {
	gl, tok, ok := s.userGitLab(w, r, ap)
	if !ok {
		return nil, false
	}
	issues, err := gl.ListIssues(r.Context(), ap.Spec.GitLab.Project,
		gitlab.ListIssuesOptions{NoMilestone: true, NewestFirst: true, MaxPages: looseIssuePages})
	if err != nil {
		if gitlab.StatusCode(err) == http.StatusUnauthorized {
			s.gitlabRejected(w, tok)
			return nil, false
		}
		s.log.Error(err, "cannot list the issues without a milestone", "namespace", ap.Namespace, "project", ap.Name)
		writeError(w, http.StatusBadGateway, "GitLab did not return the issues")
		return nil, false
	}
	if len(issues) > looseIssuePages*100 {
		issues = issues[:looseIssuePages*100]
	}
	inQueue := map[int64]bool{}
	if queue != nil && queue.Status.Autopilot != nil {
		for _, it := range queue.Status.Autopilot.Items {
			inQueue[it.IID] = it.State == aiv1.AutopilotItemPending || it.State == aiv1.AutopilotItemActive || it.Hold != nil
		}
	}
	out := make([]LooseIssue, 0, len(issues))
	for _, is := range issues {
		if command.LooseRefusal(ap, is) != "" {
			continue
		}
		labels := is.Labels
		if labels == nil {
			labels = []string{}
		}
		out = append(out, LooseIssue{IID: is.IID, Title: is.Title, Labels: labels, Author: is.Author.Username,
			UpdatedAt: is.UpdatedAt, WebURL: is.WebURL, InQueue: inQueue[is.IID]})
	}
	return out, true
}

// looseItems are the views of the queue's items. A title is the item's own,
// else its implement task's: no GitLab calls.
func looseItems(ap *aiv1.AgentProject, tasks []aiv1.AgentTask, items []aiv1.AutopilotItem) []LooseItem {
	web := projectWeb(ap)
	out := make([]LooseItem, 0, len(items))
	for _, it := range items {
		v := LooseItem{IID: it.IID, Title: it.Title, WebURL: fmt.Sprintf("%sissues/%d", web, it.IID), State: it.State,
			TakenBy: it.TakenBy, TakenAt: it.TakenAt, LeftAt: it.LeftAt, LeftReason: it.LeftReason,
			MergeRequestIID: it.MergeRequestIID, MergeRequestURL: it.MergeRequestURL, MergedAt: it.MergedAt}
		if it.Hold != nil {
			v.HoldReason = it.Hold.Reason
		}
		if t := issueTask(tasks, it.IID); t != nil {
			v.Task, v.HeadSHA = t.Name, t.Status.Run.PushedSHA
			v.CIGreenSinceHold = it.State == aiv1.AutopilotItemActive && ciGreenSinceHold(t, it.Hold)
			if v.Title == "" {
				v.Title = t.Spec.Issue.Title
			}
		}
		out = append(out, v)
	}
	return out
}

// queueProblems are the facts of the Queue task qt's problems from its
// implement tasks and the queue's item views (their titles): no GitLab calls.
// The queue has no plan, so no issue is blocked on another.
func queueProblems(web string, qt *aiv1.AgentTask, tasks []aiv1.AgentTask, items []LooseItem) []problem.Facts {
	out, titles, open := []problem.Facts{}, map[int64]string{}, map[int64]bool{}
	for _, it := range items {
		titles[it.IID], open[it.IID] = it.Title, it.State == aiv1.AutopilotItemPending || it.State == aiv1.AutopilotItemActive
	}
	iids := problem.IIDs(qt)
	if handsOver(qt) { // a blocked or stalled issue shows only in its record
		for _, e := range qt.Status.Problems {
			if e.IssueIID != 0 {
				iids = append(iids, e.IssueIID)
			}
		}
	}
	slices.Sort(iids)
	for _, iid := range slices.Compact(iids) {
		is := problem.IssueFacts{IID: iid, Title: titles[iid], URL: fmt.Sprintf("%sissues/%d", web, iid)}
		out = append(out, problem.Build(is, issueTask(tasks, iid), nil, open))
	}
	return out
}

// looseProblems are the open problems of the Queue task qt, by IID. The
// prompts of each are all that act on it, as for its section
// (looseState.belongs): the Inbox lists a revisit of a problem in work by itself.
func looseProblems(ap *aiv1.AgentProject, qt, pilot *aiv1.AgentTask, tasks []aiv1.AgentTask, state looseState, now time.Time) []LooseProblem {
	out, tries := []LooseProblem{}, problemTriesOf(ap, qt, pilot, tasks)
	for _, e := range openProblems(qt, func(iid int64) *aiv1.AgentTask { return issueTask(tasks, iid) }, now) {
		v := LooseProblem{IssueIID: e.IssueIID, Section: state.section(e.IssueIID), What: causeOf(qt, e.IssueIID), Trying: tryingFor(qt, pilot, e), OpenedAt: e.OpenedAt.Time,
			Report: tries.report(e.IssueIID), Prompts: []string{}}
		for _, q := range qt.Status.Prompts {
			if (!q.State.Closed() || q.ToDo() != nil) && problem.ActsOn(e, q) {
				v.Prompts = append(v.Prompts, q.ID)
			}
		}
		if v.Section == LooseSectionOnIt {
			v.Try, v.Next, v.HandOverAt = tries.try(e), tries.next(e), tries.handOverAt(e)
		}
		out = append(out, v)
	}
	slices.SortFunc(out, func(a, b LooseProblem) int { return cmp.Compare(a.IssueIID, b.IssueIID) })
	return out
}

// queuePilot is the pilot of the Queue task named queue, nil without one.
func queuePilot(tasks []aiv1.AgentTask, queue string) *aiv1.AgentTask {
	for i := range tasks {
		if t := &tasks[i]; t.Spec.Type == aiv1.TaskTypeCoordinate && t.Spec.QueueTask == queue {
			return t
		}
	}
	return nil
}

// looseRound is the view of qt's current round, nil before the first. Its
// cost is the round's recorded spend, or what the pilot spent since the
// round started when that is more (the record lags the pilot's runs).
func looseRound(ap *aiv1.AgentProject, qt, pilot *aiv1.AgentTask) *LooseRoundView {
	st := qt.Status.Autopilot
	if st == nil || st.Round == nil {
		return nil
	}
	r, limits := st.Round, ap.Spec.LooseIssues.Pilot
	cost := aiv1.CostOf(r.CostUSD)
	if pilot != nil {
		cost = max(cost, aiv1.CostOf(pilot.Status.Run.CostUSD)-aiv1.CostOf(r.StartCostUSD))
	}
	return &LooseRoundView{Number: r.Number, StartedAt: r.StartedAt, Finished: r.Finished, RoundIssues: limits.Issues(),
		RoundHours: int32(limits.Duration() / time.Hour), CostUSD: aiv1.ShowCost(cost)}
}
