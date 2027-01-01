package ui

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/milestoneorder"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// MilestoneState is where a milestone row stands.
type MilestoneState string

const (
	// MilestoneStateRunning: autopilot works on it.
	MilestoneStateRunning MilestoneState = "running"
	// MilestoneStatePaused: autopilot paused.
	MilestoneStatePaused MilestoneState = "paused"
	// MilestoneStateWaiting: autopilot waits for its turn to be planned.
	MilestoneStateWaiting MilestoneState = "waiting"
	// MilestoneStateDone: autopilot is done or the milestone is closed.
	MilestoneStateDone MilestoneState = "done"
	// MilestoneStatePlanned: a spec milestone without autopilot.
	MilestoneStatePlanned MilestoneState = "planned"
)

// MilestoneProgress counts a milestone's issues: merged (or skipped) of
// total, open the others.
type MilestoneProgress struct {
	Merged int `json:"merged"`
	Total  int `json:"total"`
	Open   int `json:"open"`
}

// MilestoneRow is one milestone of the dashboard's lists. State and
// progress come from the live tasks, spend from agent_calls (the tasks'
// costs without the history database). Phase is the autopilot's, in lower
// case, empty without autopilot. FollowUpsOpen are the retrospective's
// leftovers still open. NeedsYou: the milestone has an Inbox item. Stored:
// its tasks are gone, the row is the snapshot's. QueuePosition is the
// milestone's place in its project's autopilot queue (milestoneorder.RunOrder),
// from 1; 0 when it is not in the queue (done, no autopilot).
//
// It stays a view because a live row is built from the tasks, not the
// snapshot, and the snapshot's state (open, closed), counts and spend
// take another shape here. The snapshot's row carries iid, title, web URL,
// phase, times and follow-ups; Namespace, Project and State shadow its
// fields of those names, which stay out of the JSON.
type MilestoneRow struct {
	store.MilestoneRow `tstype:",extends"`
	Namespace          string            `json:"namespace"`
	Project            string            `json:"project"`
	State              MilestoneState    `json:"state"`
	Progress           MilestoneProgress `json:"progress"`
	Cost               `tstype:",extends"`
	NeedsYou           bool `json:"needsYou"`
	// InCI: it is paused, and the fix of a held issue of it is in CI, so it
	// moves by itself.
	InCI          bool `json:"inCI,omitempty"`
	Stored        bool `json:"stored"`
	QueuePosition int  `json:"queuePosition,omitempty"`
}

// MilestoneList is the answer of GET /api/v1/milestones. History: the
// history database answered, so done milestones whose tasks are gone are
// in it.
type MilestoneList struct {
	Milestones []MilestoneRow `json:"milestones"`
	History    bool           `json:"history"`
}

// Limits of GET /api/v1/milestones.
const (
	defaultMilestoneRows = 50
	maxMilestoneRows     = store.MaxMilestones
)

// milestoneLister reads the snapshot's milestone rows (the history store).
type milestoneLister interface {
	Milestones(ctx context.Context, q store.MilestoneQuery) ([]store.MilestoneRow, error)
}

// milestoneStore is the reader of milestone rows, nil without the history
// database.
func (s *Server) milestoneStore() milestoneLister {
	return storeOr(s.milestoneRows, s.spendStore())
}

// milestones lists the milestones of the projects the user may see: those
// with live spec tasks and, with the history database, the done ones whose
// tasks are gone. state is open (default), done or all; limit caps the rows;
// project (namespace/name) narrows them to one project, 404 when the user
// may not see it.
func (s *Server) milestones(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	state := cmp.Or(q.Get("state"), "open")
	if state != "open" && state != "done" && state != "all" {
		badRequest(w, "state must be open, done or all")
		return
	}
	limit := defaultMilestoneRows
	if l := q.Get("limit"); l != "" {
		n, err := strconv.Atoi(l)
		if err != nil || n <= 0 {
			badRequest(w, "limit must be a positive number")
			return
		}
		limit = min(n, maxMilestoneRows)
	}
	visible, tasks, ok := s.visibleProjects(w, r)
	if !ok {
		return
	}
	if visible, ok = projectFilter(w, r, visible); !ok {
		return
	}
	rows, history := s.mergedMilestoneRows(r.Context(), visible, tasks, time.Now())
	out := MilestoneList{Milestones: []MilestoneRow{}, History: history}
	for _, m := range rows {
		if state == "all" || (state == "done") == (m.State == MilestoneStateDone) {
			out.Milestones = append(out.Milestones, m)
		}
	}
	sortMilestoneRows(out.Milestones)
	if len(out.Milestones) > limit {
		out.Milestones = out.Milestones[:limit]
	}
	writeJSON(w, http.StatusOK, out)
}

// mergedMilestoneRows builds the milestone rows of the projects, in every
// state and unsorted: the live rows from the tasks, merged with the
// history snapshot. history: the snapshot answered; a failing one is
// logged and leaves the live rows.
func (s *Server) mergedMilestoneRows(ctx context.Context, visible map[string]*aiv1.AgentProject, tasks []aiv1.AgentTask, now time.Time) (rows []MilestoneRow, history bool) {
	live := liveMilestoneRows(visible, tasks, now)
	var stored []store.MilestoneRow
	if st := s.milestoneStore(); st != nil {
		keys := make([]store.ProjectKey, 0, len(visible))
		for _, ap := range visible {
			keys = append(keys, store.ProjectKey{Namespace: ap.Namespace, Name: ap.Name})
		}
		var err error
		// All states: an open snapshot may be done live, a closed one may
		// still have its tasks; the caller filters after the merge.
		if stored, err = st.Milestones(ctx, store.MilestoneQuery{Projects: keys, Limit: store.MaxMilestones}); err != nil {
			s.log.Error(err, "cannot read the milestones' snapshot")
			stored = nil
		} else {
			history = true
		}
	}
	return mergeMilestoneRows(live, stored), history
}

// visibleProjects lists the projects the user may see, by namespace/name,
// and all tasks, once each.
func (s *Server) visibleProjects(w http.ResponseWriter, r *http.Request) (map[string]*aiv1.AgentProject, []aiv1.AgentTask, bool) {
	p := principalOf(r)
	var projects aiv1.AgentProjectList
	if err := s.reader.List(r.Context(), &projects); err != nil {
		s.internalError(w, err)
		return nil, nil, false
	}
	var tasks aiv1.AgentTaskList
	if err := s.reader.List(r.Context(), &tasks); err != nil {
		s.internalError(w, err)
		return nil, nil, false
	}
	visible := map[string]*aiv1.AgentProject{}
	for i := range projects.Items {
		ap := &projects.Items[i]
		if s.authz.CanView(p, ap.Namespace, ap.Name) {
			visible[ap.Namespace+"/"+ap.Name] = ap
		}
	}
	return visible, tasks.Items, true
}

// projectFilter narrows visible to the project of ?project=namespace/name,
// if any: 404 when the user may not see it or it does not exist.
func projectFilter(w http.ResponseWriter, r *http.Request, visible map[string]*aiv1.AgentProject) (map[string]*aiv1.AgentProject, bool) {
	ref := r.URL.Query().Get("project")
	if ref == "" {
		return visible, true
	}
	ap := visible[ref]
	if ap == nil {
		notFound(w)
		return nil, false
	}
	return map[string]*aiv1.AgentProject{ref: ap}, true
}

// milestoneKey is a milestone across projects.
type milestoneKey struct {
	namespace, project string
	iid                int64
}

// liveMilestoneRows builds a row for every spec task of the projects, with
// the tasks' costs, needsYou from the Inbox.
func liveMilestoneRows(projects map[string]*aiv1.AgentProject, tasks []aiv1.AgentTask, now time.Time) []MilestoneRow {
	return milestoneRowsWith(projects, tasks, inboxOf(projects, tasks, now))
}

// milestoneRowsWith is liveMilestoneRows with the Inbox items at hand.
func milestoneRowsWith(projects map[string]*aiv1.AgentProject, tasks []aiv1.AgentTask, items []InboxItem) []MilestoneRow {
	byProject := map[string][]aiv1.AgentTask{}
	for _, t := range tasks {
		if k := t.Namespace + "/" + t.Spec.ProjectRef; projects[k] != nil {
			byProject[k] = append(byProject[k], t)
		}
	}
	needs := map[milestoneKey]bool{}
	for _, it := range items {
		if it.MilestoneIID != 0 {
			needs[milestoneKey{it.Namespace, it.Project, it.MilestoneIID}] = true
		}
	}
	var rows []MilestoneRow
	for k, pt := range byProject {
		ap := projects[k]
		positions := queuePositions(ap.Status.MilestoneOrder, pt)
		for i := range pt {
			st := &pt[i]
			if st.Spec.Type != aiv1.TaskTypeSpec || st.Spec.Milestone == nil || st.Spec.Milestone.IID == 0 {
				continue
			}
			row := liveMilestoneRow(ap, pt, st)
			row.NeedsYou = needs[milestoneKey{row.Namespace, row.Project, row.IID}]
			row.QueuePosition = positions[row.IID]
			rows = append(rows, row)
		}
	}
	return rows
}

// queuePositions is the queue position, from 1, of every open autopilot
// milestone of one project's tasks, in milestoneorder.RunOrder over the
// project's stored order: the order the plan agent's milestone index shows. Done milestones and those without
// autopilot (or with it turned off) have none.
func queuePositions(order []int64, tasks []aiv1.AgentTask) map[int64]int {
	seen := map[int64]bool{}
	var entries []milestoneorder.Entry
	for i := range tasks {
		t, ms := &tasks[i], tasks[i].Spec.Milestone
		if ms == nil || ms.IID == 0 || t.Spec.Type != aiv1.TaskTypeSpec || !t.Spec.Autopilot || seen[ms.IID] ||
			t.Status.Autopilot != nil && t.Status.Autopilot.Phase == aiv1.AutopilotOff {
			continue
		}
		seen[ms.IID] = true
		entries = append(entries, milestoneorder.EntryOf(ms.IID, t))
	}
	positions := map[int64]int{}
	for i, iid := range milestoneorder.RunOrder(order, entries) {
		positions[iid] = i + 1
	}
	return positions
}

// liveMilestoneRow is the row of the milestone of the spec task st, one of
// the project's tasks. Its issues are the plan's and the autopilot's items,
// as the snapshot counts them.
func liveMilestoneRow(p *aiv1.AgentProject, tasks []aiv1.AgentTask, st *aiv1.AgentTask) MilestoneRow {
	ms := st.Spec.Milestone
	row := MilestoneRow{IID: ms.IID, Title: ms.Title,
		WebURL: fmt.Sprintf("%s/-/milestones/%d", gitLabRef(p).WebURL, ms.IID), StartedAt: st.CreationTimestamp.Time,
		Namespace: p.Namespace, Project: p.Name, State: liveMilestoneState(st)}
	row.InCI = row.State == MilestoneStatePaused && anyOnItsWay(st)
	if ap := st.Status.Autopilot; ap != nil {
		row.Phase = strings.ToLower(string(ap.Phase))
	}
	row.Progress = liveProgress(st)
	if ps := st.Status.Pilot; ps != nil && ps.Retrospective != nil {
		for i := range ps.Retrospective.FollowUps {
			if ps.Retrospective.Created[strconv.Itoa(i+1)] == 0 {
				row.FollowUpsOpen++
			}
		}
	}
	var cost float64
	for i := range tasks {
		if t := &tasks[i]; t.Spec.Milestone != nil && t.Spec.Milestone.IID == ms.IID {
			cost += aiv1.CostOf(t.Status.Run.CostUSD)
		}
	}
	row.Cost = tasksCost(cost)
	return row
}

// liveProgress counts the issues of the milestone of the spec task st: the
// plan's and the autopilot's items.
func liveProgress(st *aiv1.AgentTask) MilestoneProgress {
	issues := map[int64]bool{}
	for _, pi := range st.Status.Plan {
		if pi.IID != 0 {
			issues[pi.IID] = false
		}
	}
	if ap := st.Status.Autopilot; ap != nil {
		for _, it := range ap.Items {
			if it.IID != 0 {
				issues[it.IID] = it.State == aiv1.AutopilotItemMerged || it.State == aiv1.AutopilotItemSkipped
			}
		}
	}
	p := MilestoneProgress{Total: len(issues)}
	for _, merged := range issues {
		if merged {
			p.Merged++
		}
	}
	p.Open = p.Total - p.Merged
	return p
}

// liveMilestoneState is where the milestone of the spec task st stands.
func liveMilestoneState(st *aiv1.AgentTask) MilestoneState {
	ap := st.Status.Autopilot
	switch {
	case ap == nil:
		return MilestoneStatePlanned
	case ap.Phase == aiv1.AutopilotPaused:
		return MilestoneStatePaused
	case ap.Phase == aiv1.AutopilotDone:
		return MilestoneStateDone
	case ap.Phase == aiv1.AutopilotRunning && len(queuedBehind(st)) > 0:
		return MilestoneStateWaiting
	case ap.Phase == aiv1.AutopilotRunning:
		return MilestoneStateRunning
	}
	return MilestoneStatePlanned
}

// storedMilestoneState is where a snapshot milestone without live tasks
// stands: done once closed or done, else planned (in no work).
func storedMilestoneState(m store.MilestoneRow) MilestoneState {
	if m.State == "closed" || m.Phase == "done" {
		return MilestoneStateDone
	}
	return MilestoneStatePlanned
}

// mergeMilestoneRows merges the live rows with the snapshot's: a live row
// keeps its state, title and progress and takes the snapshot's spend,
// merged lines, times and follow-ups. A snapshot row without live tasks is a stored row
// if it is done; an open one without tasks is in no work (the operator
// deletes the tasks of milestones no longer planned) and stays out.
func mergeMilestoneRows(live []MilestoneRow, stored []store.MilestoneRow) []MilestoneRow {
	byKey := map[milestoneKey]int{}
	for i, m := range live {
		byKey[milestoneKey{m.Namespace, m.Project, m.IID}] = i
	}
	out := live
	for _, sm := range stored {
		cost := callsCost(sm.Spend)
		// The list has no room for the breakdown; the milestone's view has it.
		cost.Spend = nil
		if i, ok := byKey[milestoneKey{sm.Project.Namespace, sm.Project.Name, sm.IID}]; ok {
			m := &out[i]
			m.Cost, m.FollowUpsOpen, m.MergedLines = cost, sm.FollowUpsOpen, sm.MergedLines
			if !sm.StartedAt.IsZero() {
				m.StartedAt = sm.StartedAt
			}
			if m.State == MilestoneStateDone {
				m.DoneAt = sm.DoneAt
			}
			continue
		}
		if sm.State != "closed" && sm.Phase != "done" {
			continue
		}
		out = append(out, MilestoneRow{MilestoneRow: sm, Namespace: sm.Project.Namespace, Project: sm.Project.Name,
			State: MilestoneStateDone, Progress: MilestoneProgress{Merged: sm.Merged, Total: sm.Issues, Open: sm.Open},
			Cost: cost, Stored: true})
	}
	return out
}

// optTime is t, nil when zero.
func optTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// milestoneRank orders the open rows: needs you, then running, then the
// others (waiting, paused, planned). Done rows come last.
func milestoneRank(m MilestoneRow) int {
	switch {
	case m.State == MilestoneStateDone:
		return 3
	case m.NeedsYou:
		return 0
	case m.State == MilestoneStateRunning || m.InCI:
		return 1
	}
	return 2
}

// sortMilestoneRows sorts open rows by rank, the oldest first within one,
// then done rows, the newest done first. Rows without the time come last.
func sortMilestoneRows(rows []MilestoneRow) {
	slices.SortStableFunc(rows, func(a, b MilestoneRow) int {
		if c := cmp.Compare(milestoneRank(a), milestoneRank(b)); c != 0 {
			return c
		}
		var c int
		if a.State == MilestoneStateDone {
			c = compareTimes(optTime(b.DoneAt), optTime(a.DoneAt), 1)
		} else {
			c = compareTimes(optTime(a.StartedAt), optTime(b.StartedAt), -1)
		}
		return cmp.Or(c, cmp.Compare(a.Namespace, b.Namespace), cmp.Compare(a.Project, b.Project), cmp.Compare(a.IID, b.IID))
	})
}

// compareTimes compares a and b; nil is greater than any time when
// nilOrder is -1 (it sorts last ascending), smaller when it is 1 (last
// descending).
func compareTimes(a, b *time.Time, nilOrder int) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return -nilOrder
	case b == nil:
		return nilOrder
	}
	return a.Compare(*b)
}
