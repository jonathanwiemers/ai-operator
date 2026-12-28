package ui

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/problem"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// looseProblemThread returns the thread of the loose issues queue's open
// problem iid, built live from the Queue task: queue problems are not
// stored. 404 with the queue off, without a Queue task, or for an issue
// without a problem card.
func (s *Server) looseProblemThread(w http.ResponseWriter, r *http.Request) {
	ap, tasks, ok := s.loadProject(w, r)
	if !ok {
		return
	}
	iid, err := strconv.ParseInt(r.PathValue("iid"), 10, 64)
	queue := queueTask(tasks)
	if err != nil || iid <= 0 || !ap.Spec.LooseIssues.Enabled || queue == nil || !slices.Contains(problem.IIDs(queue), iid) {
		notFound(w)
		return
	}
	pilot := queuePilot(tasks, queue.Name)
	p := principalOf(r)
	t := ProblemThread{Prompts: []PromptView{}, Exits: []ExitView{}, Events: []StreamEvent{},
		Permissions: MilestonePermissions{Chat: s.queueTake(p, ap, queue)}}
	var items []LooseItem
	if st := queue.Status.Autopilot; st != nil {
		items = looseItems(ap, tasks, st.Items, nil)
	}
	for _, f := range queueProblems(projectWeb(ap), queue, tasks, items) {
		if f.Issue.IID == iid {
			t.Facts = &f
		}
	}
	t.Problem = ProblemView{IssueIID: iid, State: store.ProblemOpen, Status: problemStatus(queue, pilot, iid),
		Cause: causeOf(queue, iid), Report: problemReport(queue, pilot, iid), OpenedAt: problemSince(queue, iid, time.Now())}
	if t.Facts != nil {
		t.Problem.Title = t.Facts.Issue.Title
	}
	if pilot != nil {
		t.Pilot = pilot.Name
	}
	for _, v := range promptViews(queue, t.Pilot, p.Username, t.Permissions.Chat) {
		if v.IssueIID == iid && v.State == aiv1.PromptOpen {
			t.Prompt = &v
			break
		}
	}
	if db := s.spendStore(); db != nil {
		pk := store.ProjectKey{Namespace: ap.Namespace, Name: ap.Name}
		if err := s.threadEvents(r, db, &t, pk, 0, looseTaskNames(tasks, iid), pilot); err != nil {
			if errors.Is(err, errBadCursor) {
				badRequest(w, err.Error())
				return
			}
			s.internalError(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, t)
}

// queueTask is the project's Queue task, nil without one.
func queueTask(tasks []aiv1.AgentTask) *aiv1.AgentTask {
	for i := range tasks {
		if tasks[i].Spec.Type == aiv1.TaskTypeQueue {
			return &tasks[i]
		}
	}
	return nil
}

// queueTake reports whether p may steer the queue and write to its pilot:
// an owner of the Queue task on a project with chat on.
func (s *Server) queueTake(p Principal, ap *aiv1.AgentProject, queue *aiv1.AgentTask) bool {
	return slices.Contains(queue.Spec.OwnerSubjects, p.Username) && s.projectChat(p, ap)
}

// looseTaskNames are the names of the tasks of the loose issue iid: those
// of the issue without a milestone.
func looseTaskNames(tasks []aiv1.AgentTask, iid int64) []string {
	var names []string
	for _, t := range tasks {
		if t.Spec.Milestone == nil && t.Spec.Issue != nil && t.Spec.Issue.IID == iid {
			names = append(names, t.Name)
		}
	}
	return names
}
