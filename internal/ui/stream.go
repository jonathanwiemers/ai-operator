package ui

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"sigs.k8s.io/controller-runtime/pkg/client"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/history"
	"github.com/jonathanwiemers/ai-operator/internal/problem"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// StreamEvent is one event of a project's stream.
type StreamEvent struct {
	ID              int64     `json:"id"`
	At              time.Time `json:"at"`
	Namespace       string    `json:"namespace"`
	Project         string    `json:"project"`
	MilestoneIID    int64     `json:"milestoneIID,omitempty"`
	IssueIID        int64     `json:"issueIID,omitempty"`
	MergeRequestIID int64     `json:"mergeRequestIID,omitempty"`
	Task            string    `json:"task,omitempty"`
	Kind            string    `json:"kind" tstype:"StreamKind"`
	Actor           string    `json:"actor,omitempty"`
	Summary         string    `json:"summary"`
	Redacted        bool      `json:"redacted,omitempty"`
	// Queue is true when the event's task is the project's Queue task or
	// the queue's pilot.
	Queue bool           `json:"queue,omitempty"`
	Data  map[string]any `json:"data" tstype:"StreamEventData"`
}

// StreamPage is a page of events, newest first.
type StreamPage struct {
	Events []StreamEvent `json:"events"`
	// Older is the cursor of the next page, absent at the end.
	Older string `json:"older,omitempty"`
	// Newest is the cursor of the first event, for asking what is newer.
	Newest string `json:"newest,omitempty"`
	// History is false without a database: there are no events.
	History bool `json:"history"`
}

// Every event kind belongs to one tab of a milestone: pilotKinds to Pilot
// (questions, pauses, what the pilot did, the owners' messages, decisions,
// lessons, the retrospective), runtimeKinds to Stream (runs, pushes, CI, reviews,
// merges). web/src/stream.ts mirrors both lists.
var (
	pilotKinds = []string{history.KindPromptPosted, history.KindPromptAnswered, history.KindPromptClosed,
		history.KindNeeds, history.KindAutopilot, history.KindAutopilotPaused, history.KindAutopilotResumed,
		history.KindProposal, history.KindPilotWriteFailed, history.KindNote, "chat.user", "chat.agent",
		history.KindRetrospective, history.KindReleaseDecided, history.KindReleaseStarted, history.KindReleaseEnded,
		history.KindProblemOpened, history.KindProblemResolved, history.KindHoldSet, history.KindHoldCleared,
		history.KindPilotActed, history.KindMilestoneStarted,
		history.KindDecisionRecorded, history.KindLessonProposed, history.KindLessonAccepted,
		history.KindLessonDismissed, history.KindLessonExpired}
	runtimeKinds = []string{history.KindRunStarted, history.KindRunFinished, history.KindPush, history.KindCI, history.KindCIStarted,
		history.KindReview, history.KindMerged, history.KindClosed, history.KindItemSkipped, history.KindCheckpoint}
)

// streamKinds are the event kinds a stream may be filtered by.
var streamKinds = slices.Concat(pilotKinds, runtimeKinds)

var chatStreamKinds = []string{"chat.user", "chat.agent"}

// historyStreamKinds are the kinds of history_events.
var historyStreamKinds = slices.DeleteFunc(slices.Clone(streamKinds), func(k string) bool {
	return slices.Contains(chatStreamKinds, k)
})

const (
	maxStreamLimit = 100
	maxSearch      = 200
)

// stream returns events of the projects the user may see, of one project,
// or of one milestone, newest first.
func (s *Server) stream(w http.ResponseWriter, r *http.Request) {
	p := principalOf(r)
	q := r.URL.Query()
	if !s.cfg.Research.Enabled() {
		writeJSON(w, http.StatusOK, StreamPage{Events: []StreamEvent{}})
		return
	}
	st := s.research.Load()
	if st == nil {
		writeError(w, http.StatusServiceUnavailable, "the history database is not connected yet")
		return
	}
	var query store.StreamQuery
	if ref := q.Get("project"); ref != "" {
		ns, name, ok := strings.Cut(ref, "/")
		if !ok || !s.authz.CanView(p, ns, name) {
			notFound(w)
			return
		}
		query.Projects = []store.ProjectKey{{Namespace: ns, Name: name}}
		if m := q.Get("milestone"); m != "" {
			iid, err := strconv.ParseInt(m, 10, 64)
			if err != nil || iid <= 0 {
				badRequest(w, "milestone must be a number")
				return
			}
			issues, err := s.milestoneIssues(r, ns, name, iid)
			if err != nil {
				s.internalError(w, err)
				return
			}
			query.Milestone, query.Issues = iid, issues
		}
		if is := q.Get("issue"); is != "" {
			iid, err := strconv.ParseInt(is, 10, 64)
			if err != nil || iid <= 0 || query.Milestone == 0 {
				badRequest(w, "issue must be a number, with a milestone")
				return
			}
			query.Issue = iid
		}
	} else if q.Get("issue") != "" {
		badRequest(w, "issue needs a project and a milestone")
		return
	} else {
		var projects aiv1.AgentProjectList
		if err := s.reader.List(r.Context(), &projects); err != nil {
			s.internalError(w, err)
			return
		}
		for _, ap := range projects.Items {
			if s.authz.CanView(p, ap.Namespace, ap.Name) {
				query.Projects = append(query.Projects, store.ProjectKey{Namespace: ap.Namespace, Name: ap.Name})
			}
		}
	}
	// Chat rows come only when kinds asks for them: their ids are not
	// unique against history events, and clients key events by id.
	wantHistory, wantChat := true, false
	if k := q.Get("kinds"); k != "" {
		wantHistory = false
		for kind := range strings.SplitSeq(k, ",") {
			if !slices.Contains(streamKinds, kind) {
				badRequest(w, "unknown kind "+strconv.Quote(kind))
				return
			}
			query.Kinds = append(query.Kinds, kind)
			if slices.Contains(historyStreamKinds, kind) {
				wantHistory = true
			}
			if slices.Contains(chatStreamKinds, kind) {
				wantChat = true
			}
		}
	}
	query.Text = strings.TrimSpace(q.Get("q"))
	if len(query.Text) > maxSearch {
		badRequest(w, fmt.Sprintf("the search may have up to %d characters", maxSearch))
		return
	}
	conversation := map[store.ProjectKey]bool{}
	for _, pk := range query.Projects {
		if s.authz.CanReadConversation(p, pk.Namespace, pk.Name) {
			conversation[pk] = true
		} else if query.Text != "" {
			query.TextWithoutNotes = append(query.TextWithoutNotes, pk)
		}
	}
	var err error
	if query.Before, err = parseCursor(q.Get("before")); err == nil {
		query.After, err = parseCursor(q.Get("after"))
	}
	if err != nil {
		badRequest(w, err.Error())
		return
	}
	query.Limit = 50
	if l := q.Get("limit"); l != "" {
		if query.Limit, err = strconv.Atoi(l); err != nil || query.Limit < 1 || query.Limit > maxStreamLimit {
			badRequest(w, fmt.Sprintf("limit must be 1 to %d", maxStreamLimit))
			return
		}
	}
	// Chat is not in history_events: fetch both and merge by (at, id).
	// Cursors are shared across tables, so equal timestamps can rarely
	// skip or duplicate a row at a page boundary.
	var events []store.Event
	if wantHistory {
		hq := query
		if len(hq.Kinds) > 0 {
			hq.Kinds = slices.DeleteFunc(slices.Clone(hq.Kinds), func(k string) bool {
				return slices.Contains(chatStreamKinds, k)
			})
			if len(hq.Kinds) == 0 {
				wantHistory = false
			}
		}
		if wantHistory {
			events, err = st.Stream(r.Context(), hq)
			if err != nil {
				s.internalError(w, err)
				return
			}
		}
	}
	var chat []store.ChatMessage
	if wantChat && query.Text == "" {
		var taskNames []string
		if query.Milestone != 0 {
			if taskNames, err = s.milestoneTaskNames(r, query.Projects[0].Namespace, query.Projects[0].Name, query.Milestone, query.Issue); err != nil {
				s.internalError(w, err)
				return
			}
			// A milestone without tasks has no chat (no names would mean
			// every task of the project).
			wantChat = len(taskNames) > 0
		}
		if wantChat {
			chat, err = st.ChatStream(r.Context(), query.Projects, taskNames, chatRoles(query.Kinds), query.Before, query.After, query.Limit)
			if err != nil {
				s.internalError(w, err)
				return
			}
		}
	}
	merged := mergeStream(events, chat, conversation, query.Limit, query.After != nil)
	if len(merged) > 0 {
		ns := ""
		if len(query.Projects) == 1 {
			ns = query.Projects[0].Namespace
		}
		places, err := s.taskPlaces(r.Context(), ns)
		if err != nil {
			s.internalError(w, err)
			return
		}
		placeEvents(merged, places)
	}
	page := StreamPage{Events: merged, History: true}
	if n := len(merged); n > 0 {
		page.Newest = formatStreamCursor(merged[0])
		if n == query.Limit && query.After == nil {
			page.Older = formatStreamCursor(merged[n-1])
		}
	}
	writeJSON(w, http.StatusOK, page)
}

// milestoneTaskNames are the task names of the project's milestone iid,
// with issue those of the issue in it only.
func (s *Server) milestoneTaskNames(r *http.Request, namespace, name string, iid, issue int64) ([]string, error) {
	var list aiv1.AgentTaskList
	if err := s.reader.List(r.Context(), &list, client.InNamespace(namespace)); err != nil {
		return nil, err
	}
	var names []string
	for _, t := range list.Items {
		if t.Namespace == namespace && t.Spec.ProjectRef == name && t.Spec.Milestone != nil && t.Spec.Milestone.IID == iid &&
			(issue == 0 || t.Spec.Issue != nil && t.Spec.Issue.IID == issue) {
			names = append(names, t.Name)
		}
	}
	if issue != 0 {
		return names, nil
	}
	if st, _ := milestoneTasks(list.Items, iid); st != nil && st.Namespace == namespace && st.Spec.ProjectRef == name {
		names = append(names, st.Name)
	}
	return names, nil
}

// chatRoles are the chat roles the stream kinds ask for; nil for both.
func chatRoles(kinds []string) []string {
	user, agent := slices.Contains(kinds, "chat.user"), slices.Contains(kinds, "chat.agent")
	switch {
	case user && !agent:
		return []string{"user"}
	case agent && !user:
		return []string{"agent", "system"}
	}
	return nil
}

func chatStreamKind(role string) string {
	if role == "user" {
		return "chat.user"
	}
	return "chat.agent"
}

// mergeStream merges history events and chat messages by (at, id), newest
// first, up to limit: the newest of them, or with after (paging newer) the
// oldest, so the next page continues without a gap.
func mergeStream(events []store.Event, chat []store.ChatMessage, conversation map[store.ProjectKey]bool, limit int, after bool) []StreamEvent {
	out := make([]StreamEvent, 0, len(events)+len(chat))
	i, j := 0, 0
	for i < len(events) || j < len(chat) {
		takeChat := false
		switch {
		case i >= len(events):
			takeChat = true
		case j >= len(chat):
		default:
			a, b := events[i], chat[j]
			takeChat = b.At.After(a.At) || b.At.Equal(a.At) && b.ID > a.ID
		}
		if takeChat {
			m := chat[j]
			j++
			pk := store.ProjectKey{Namespace: m.Namespace, Name: m.Project}
			out = append(out, chatStreamEvent(m, conversation[pk]))
			continue
		}
		e := events[i]
		i++
		out = append(out, streamEvent(e, conversation[store.ProjectKey{Namespace: e.Namespace, Name: e.Project}]))
	}
	if len(out) > limit {
		if after {
			return out[len(out)-limit:]
		}
		return out[:limit]
	}
	return out
}

// taskPlace is where a task belongs: its project, its milestone (0: none),
// and whether it is the loose issues queue or its pilot.
type taskPlace struct {
	project   string
	milestone int64
	queue     bool
}

// taskPlaces are the places of the tasks in namespace ("": every
// namespace), keyed by namespace/name: one list for a whole page of events.
func (s *Server) taskPlaces(ctx context.Context, namespace string) (map[string]taskPlace, error) {
	var list aiv1.AgentTaskList
	var opts []client.ListOption
	if namespace != "" {
		opts = append(opts, client.InNamespace(namespace))
	}
	if err := s.reader.List(ctx, &list, opts...); err != nil {
		return nil, err
	}
	out := make(map[string]taskPlace, len(list.Items))
	for i := range list.Items {
		t := &list.Items[i]
		pl := taskPlace{project: t.Spec.ProjectRef, queue: onQueue(t)}
		if t.Spec.Milestone != nil {
			pl.milestone = t.Spec.Milestone.IID
		}
		out[t.Namespace+"/"+t.Name] = pl
	}
	return out, nil
}

// onQueue is whether t is a Queue task or the pilot of one.
func onQueue(t *aiv1.AgentTask) bool {
	return t.Spec.Type == aiv1.TaskTypeQueue || t.Spec.Type == aiv1.TaskTypeCoordinate && t.Spec.QueueTask != ""
}

// placeEvents marks the events of the queue's tasks with Queue and gives
// chat events their task's milestone; history events keep their stored
// milestone. An event of a task that no longer exists stays as it is.
func placeEvents(events []StreamEvent, places map[string]taskPlace) {
	for i := range events {
		e := &events[i]
		pl, ok := places[e.Namespace+"/"+e.Task]
		if e.Task == "" || !ok || pl.project != e.Project {
			continue
		}
		e.Queue = pl.queue
		if e.MilestoneIID == 0 && slices.Contains(chatStreamKinds, e.Kind) {
			e.MilestoneIID = pl.milestone
		}
	}
}

func chatStreamEvent(m store.ChatMessage, conversation bool) StreamEvent {
	data := map[string]any{"role": m.Role, "kind": m.Kind, "state": m.State}
	if m.ReplyTo != 0 {
		data["replyTo"] = m.ReplyTo
	}
	if m.AuthorName != "" {
		data["authorName"] = m.AuthorName
	}
	out := StreamEvent{
		ID: m.ID, At: m.At, Namespace: m.Namespace, Project: m.Project, Task: m.Task,
		Kind: chatStreamKind(m.Role), Actor: m.Author, Summary: m.Kind, Data: data,
	}
	if conversation {
		data["body"] = m.Body
		if m.Web != nil {
			data["web"] = m.Web
		}
	} else {
		out.Redacted = true
	}
	return out
}

func formatStreamCursor(e StreamEvent) string {
	return fmt.Sprintf("c:%d:%d", e.At.UnixNano(), e.ID)
}

// streamEvent is e as the user sees it: without the comment's body unless
// they may read the conversation.
func streamEvent(e store.Event, conversation bool) StreamEvent {
	data := e.Data
	if data == nil {
		data = map[string]any{}
	}
	out := StreamEvent{ID: e.ID, At: e.At, Namespace: e.Namespace, Project: e.Project, MilestoneIID: e.MilestoneIID,
		IssueIID: e.IssueIID, MergeRequestIID: e.MergeRequestIID, Task: e.Task, Kind: e.Kind, Actor: e.Actor,
		Summary: e.Summary, Data: data}
	if e.Kind == "note" && !conversation {
		delete(data, "body")
		out.Redacted = true
	}
	return out
}

// milestoneIssues are the issues of the project's milestone iid and its
// tracking issue.
func (s *Server) milestoneIssues(r *http.Request, namespace, name string, iid int64) ([]int64, error) {
	var list aiv1.AgentTaskList
	if err := s.reader.List(r.Context(), &list); err != nil {
		return nil, err
	}
	issues := []int64{}
	var tasks []aiv1.AgentTask
	for _, t := range list.Items {
		if t.Namespace != namespace || t.Spec.ProjectRef != name {
			continue
		}
		tasks = append(tasks, t)
		if t.Spec.Milestone != nil && t.Spec.Milestone.IID == iid && t.Spec.Issue != nil {
			issues = append(issues, t.Spec.Issue.IID)
		}
	}
	if st, coord := milestoneTasks(tasks, iid); st != nil {
		if tr := trackingIssueIID(st, coord); tr != 0 {
			issues = append(issues, tr)
		}
		if ap := st.Status.Autopilot; ap != nil {
			for _, it := range ap.Items {
				issues = append(issues, it.IID)
			}
		}
	}
	return issues, nil
}

// parseCursor reads a cursor: "c:<unix nanoseconds>:<id>" is an event's
// position, "t:<RFC 3339 time>" a point in time (before only: what is older).
func parseCursor(s string) (*store.Cursor, error) {
	if s == "" {
		return nil, nil
	}
	errBad := errors.New("invalid cursor")
	kind, rest, _ := strings.Cut(s, ":")
	switch kind {
	case "c":
		ns, id, ok := strings.Cut(rest, ":")
		n, err1 := strconv.ParseInt(ns, 10, 64)
		i, err2 := strconv.ParseInt(id, 10, 64)
		if !ok || err1 != nil || err2 != nil || i <= 0 {
			return nil, errBad
		}
		return &store.Cursor{At: time.Unix(0, n), ID: i}, nil
	case "t":
		t, err := time.Parse(time.RFC3339, rest)
		if err != nil {
			return nil, errBad
		}
		return &store.Cursor{At: t}, nil
	}
	return nil, errBad
}

// HistoryDay is a project's activity on one day.
type HistoryDay struct {
	Day     string  `json:"day"`
	Runs    int     `json:"runs"`
	Merged  int     `json:"merged"`
	CostUSD float64 `json:"costUSD"`
	Events  int     `json:"events"`
}

// HistoryTotals sums days.
type HistoryTotals struct {
	Runs    int     `json:"runs"`
	Merged  int     `json:"merged"`
	CostUSD float64 `json:"costUSD"`
	Events  int     `json:"events"`
}

// HistoryResponse is a project's activity per day and in total, with the
// totals of the period before for comparison.
type HistoryResponse struct {
	Days     []HistoryDay  `json:"days"`
	Totals   HistoryTotals `json:"totals"`
	Previous HistoryTotals `json:"previous"`
}

const maxHistoryDays = 90

// history returns a project's activity of the last days (default 30) in
// the time zone tz (default UTC), every day, oldest first.
func (s *Server) history(w http.ResponseWriter, r *http.Request) {
	ns, name := r.PathValue("namespace"), r.PathValue("name")
	if !s.cfg.Research.Enabled() || !s.authz.CanView(principalOf(r), ns, name) {
		notFound(w)
		return
	}
	st := s.research.Load()
	if st == nil {
		writeError(w, http.StatusServiceUnavailable, "the history database is not connected yet")
		return
	}
	days := 30
	if d := r.URL.Query().Get("days"); d != "" {
		var err error
		if days, err = strconv.Atoi(d); err != nil || days < 1 || days > maxHistoryDays {
			badRequest(w, fmt.Sprintf("days must be 1 to %d", maxHistoryDays))
			return
		}
	}
	loc := time.UTC
	if tz := r.URL.Query().Get("tz"); tz != "" {
		var err error
		if loc, err = time.LoadLocation(tz); err != nil {
			badRequest(w, "unknown time zone")
			return
		}
	}
	y, m, d := time.Now().In(loc).Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, loc)
	first := today.AddDate(0, 0, -(days - 1))
	rows, err := st.Days(r.Context(), store.ProjectKey{Namespace: ns, Name: name}, first.AddDate(0, 0, -days), loc)
	if err != nil {
		s.internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, historyOf(rows, first, days))
}

// historyOf spreads rows over the days from first on, and sums them and the
// days before first.
func historyOf(rows []store.Day, first time.Time, days int) HistoryResponse {
	byDay := map[string]store.Day{}
	for _, d := range rows {
		byDay[d.Day.Format(time.DateOnly)] = d
	}
	out := HistoryResponse{Days: make([]HistoryDay, 0, days)}
	for i := range days {
		key := first.AddDate(0, 0, i).Format(time.DateOnly)
		d := byDay[key]
		out.Days = append(out.Days, HistoryDay{Day: key, Runs: d.Runs, Merged: d.Merged, CostUSD: d.CostUSD, Events: d.Events})
		out.Totals.add(d)
	}
	start := first.Format(time.DateOnly)
	for _, d := range rows {
		if d.Day.Format(time.DateOnly) < start {
			out.Previous.add(d)
		}
	}
	return out
}

func (t *HistoryTotals) add(d store.Day) {
	t.Runs += d.Runs
	t.Merged += d.Merged
	t.CostUSD += d.CostUSD
	t.Events += d.Events
}

// InboxItem is something that needs a human now.
type InboxItem struct {
	Namespace string `json:"namespace"`
	Project   string `json:"project"`
	Kind      string `json:"kind" tstype:"'task' | 'problem' | 'proposal' | 'pause' | 'prompt' | 'pilotError' | 'companionReady' | 'budgetWarning' | 'plan' | 'dependency' | 'lesson'"`
	Task      string `json:"task,omitempty"`
	// Plan is the name of the plan that is ready or stopped (kind plan).
	Plan         string `json:"plan,omitempty"`
	IssueIID     int64  `json:"issueIID,omitempty"`
	MilestoneIID int64  `json:"milestoneIID,omitempty"`
	ProposalID   int64  `json:"proposalID,omitempty"`
	// MR is the Renovate merge request's IID (kind dependency).
	MR int64 `json:"mr,omitempty"`
	// LessonID is the open lessons proposal (kind lesson).
	LessonID int64 `json:"lessonID,omitempty"`
	// ToDo is the label of the fix by hand that an owner chose for it and has
	// not done yet (kinds problem and prompt). Untrusted.
	ToDo string `json:"toDo,omitempty"`
	// PromptID is the open prompt (kind prompt); Reason is its kind.
	PromptID string `json:"promptID,omitempty"`
	// Question is the newest open question about a problem that waits for an
	// owner, cut, and QuestionID its prompt; unset without one. Untrusted.
	Question   string `json:"question,omitempty"`
	QuestionID string `json:"questionID,omitempty"`
	// Blocks are the open issues that wait for the problem's issue
	// (problem.Blocked).
	Blocks []int64 `json:"blocks,omitempty"`
	// Failed: the last turn of the plan did not finish (kind plan); Reason
	// says why.
	Failed bool   `json:"failed,omitempty"`
	Title  string `json:"title"`
	Reason string `json:"reason"`
	// At is since when it waits: of a problem, its hand-over, or when an owner
	// chose the fix by hand.
	At  *time.Time `json:"at,omitempty"`
	URL string     `json:"url,omitempty"`
	// PauseKind is the cause of a paused autopilot (kind pause).
	PauseKind aiv1.PauseKind `json:"pauseKind,omitempty"`
	// PausedSince is when the pause started (kind pause), from
	// status.autopilot.pausedAt; unset when the operator did not record it.
	PausedSince *time.Time `json:"pausedSince,omitempty"`
	// Hold: the pause item is the hold of one issue (IssueIID) while the
	// milestone may run on, lifted by "resume #IssueIID".
	Hold bool `json:"hold,omitempty"`
	// Queue: the item is the loose issues queue's (its Queue task or its
	// pilot); the web opens the Loose issues tab for it.
	Queue bool `json:"queue,omitempty"`
	// HandedOverAt is when the operator handed the problem over to the owners
	// (kind problem of an autopilot milestone or the queue).
	HandedOverAt *time.Time `json:"handedOverAt,omitempty"`
	// Key identifies the item, stable across loads (inboxKey).
	Key string `json:"key"`
	// Notify is the item's notification category, empty for none
	// (notifyCategory).
	Notify string `json:"notify,omitempty" tstype:"'problem' | 'question' | 'proposal' | 'companion' | 'budget' | 'failed' | 'plan'"`
}

// InboxResponse is GET /api/v1/inbox.
type InboxResponse struct {
	Items []InboxItem `json:"items"`
	// Handling is what the operator is on and nobody has to act on, newest
	// first.
	Handling []HandlingItem `json:"handling"`
	// Handled are the prompts closed and the pilot's actions of the last
	// handledWindow, newest first, at most handledMax.
	Handled []HandledItem `json:"handled"`
}

// HandledItem is a prompt that closed or an action the pilot ran
// (status.pilot.acted) in the last handledWindow.
type HandledItem struct {
	Namespace    string `json:"namespace"`
	Project      string `json:"project"`
	MilestoneIID int64  `json:"milestoneIID,omitempty"`
	// IssueIID is the prompt's issue, or the action's first issue; 0 for
	// the milestone.
	IssueIID int64  `json:"issueIID,omitempty"`
	Kind     string `json:"kind" tstype:"'prompt' | 'acted'"`
	PromptID string `json:"promptID,omitempty"`
	// Title is the prompt's question or the action's summary. Untrusted.
	Title        string                  `json:"title"`
	ClosedReason aiv1.PromptClosedReason `json:"closedReason,omitempty"`
	ClosedBy     aiv1.PauseResolver      `json:"closedBy,omitempty"`
	ReplacedBy   string                  `json:"replacedBy,omitempty"`
	// By is who answered the prompt, or the owner who accepted the action
	// (empty: the pilot on its own, or the operator took a timed answer).
	By string `json:"by,omitempty"`
	// Via is the prompt answer's via (timeout: the operator took it).
	Via string `json:"via,omitempty" tstype:"'desk' | 'gitlab' | 'timeout'"`
	// After is how long no owner answered, for an answer via timeout.
	After string    `json:"after,omitempty"`
	At    time.Time `json:"at"`
}

// inbox lists what needs the user across the projects they may see: tasks
// with questions, failed or blocked, the pilots' open proposals and paused
// autopilots, from the live state, not the history. The open lessons
// proposals come from the database.
func (s *Server) inbox(w http.ResponseWriter, r *http.Request) {
	p := principalOf(r)
	visible, tasks, err := s.viewableInbox(r.Context(), p)
	if err != nil {
		s.internalError(w, err)
		return
	}
	plans, err := s.viewablePlans(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	now := time.Now()
	items := append(inboxOf(visible, tasks, now), planInboxOf(visible, plans, p.Username)...)
	items = append(items, s.lessonItems(r.Context(), visible)...)
	writeJSON(w, http.StatusOK, InboxResponse{Items: items, Handling: handlingOf(visible, tasks, now), Handled: handledOf(visible, tasks, now)})
}

// inboxTitleMax cuts a prompt's question in the Inbox.
const inboxTitleMax = 140

// pilotErrorTTL is how long a rejected status write stays in the Inbox after
// it was last seen.
const pilotErrorTTL = 24 * time.Hour

func truncateRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// inboxOf lists what needs an owner on the tasks of projects, newest first. A
// problem of an autopilot milestone or of the loose issues queue is one only
// once it is handed over (handOversOf), as the push notifications, the
// Overview's count and the milestones' needsYou read this list too.
func inboxOf(projects map[string]*aiv1.AgentProject, tasks []aiv1.AgentTask, now time.Time) []InboxItem {
	over := handOversOf(projects, tasks, now)
	items := append([]InboxItem{}, over.items...)
	for i := range tasks {
		t := &tasks[i]
		ap := projects[t.Namespace+"/"+t.Spec.ProjectRef]
		if ap == nil {
			continue
		}
		base := InboxItem{Namespace: t.Namespace, Project: ap.Name, Task: t.Name, Queue: onQueue(t)}
		if t.Spec.Milestone != nil {
			base.MilestoneIID = t.Spec.Milestone.IID
		}
		if t.Spec.Issue != nil {
			base.IssueIID, base.Title, base.URL = t.Spec.Issue.IID, t.Spec.Issue.Title, t.Spec.Issue.WebURL
		}
		if a := t.Status.Run.LastActivityTime; a != nil {
			at := a.Time
			base.At = &at
		}
		if t.Spec.Type == aiv1.TaskTypeCoordinate && t.Status.Pilot != nil {
			for _, pr := range t.Status.Pilot.Proposals {
				it := base
				it.Kind, it.ProposalID, it.Title, it.Reason = "proposal", pr.ID, pr.Summary, "proposal"
				if pr.PostedAt != nil {
					at := pr.PostedAt.Time
					it.At = &at
				}
				items = append(items, it)
			}
		}
		// Without autopilot a spec task's problems (problem.Open) are one item
		// each; they stand for its assessment prompts, pause and holds.
		problems := problemItems(base, t, now)
		items = append(items, problems...)
		items = append(items, dependencyItems(base, t)...)
		needsInputPrompt := false
		for _, pr := range t.Status.Prompts {
			if pr.State.Closed() && pr.ToDo() == nil || over.folded[promptRef(t, pr.ID)] || (problems != nil && pr.Source.Kind == aiv1.PromptAssessment) {
				continue
			}
			it := base
			it.Kind, it.PromptID, it.Title, it.Reason = "prompt", pr.ID, truncateRunes(pr.Question, inboxTitleMax), string(pr.Source.Kind)
			if pr.Source.Kind == aiv1.PromptNeedsInput {
				needsInputPrompt = true
			}
			it.At = nil
			if pr.PostedAt != nil {
				at := pr.PostedAt.Time
				it.At = &at
			}
			if o := pr.ToDo(); o != nil {
				at := pr.Answer.At.Time
				it.ToDo, it.At = o.Label, &at
			}
			items = append(items, it)
		}
		for _, f := range t.Status.WriteFailures {
			if f.At == nil || now.Sub(f.At.Time) > pilotErrorTTL {
				continue
			}
			it := base
			it.Kind, it.Title, it.Reason = "pilotError", f.Source, f.Error
			at := f.At.Time
			it.At = &at
			items = append(items, it)
		}
		if a := t.Status.Autopilot; a != nil && t.Spec.Milestone != nil && (a.Phase == aiv1.AutopilotPaused || a.Phase == aiv1.AutopilotRunning) {
			paused := a.Phase == aiv1.AutopilotPaused
			if paused && problems == nil && !handsOver(t) {
				it := base
				it.Kind, it.IssueIID, it.Title, it.Reason, it.PauseKind = "pause", a.PausedFor, t.Spec.Milestone.Title, a.PausedReason, a.PauseKind
				if a.PausedAt != nil {
					since := a.PausedAt.Time
					it.PausedSince, it.At = &since, &since
				}
				items = append(items, it)
			}
			for _, ai := range a.Items {
				if h := ai.Hold; h != nil && ai.State == aiv1.AutopilotItemActive && problems == nil && !handsOver(t) {
					it := base
					it.Kind, it.IssueIID, it.Title, it.Reason, it.PauseKind, it.Hold = "pause", ai.IID, t.Spec.Milestone.Title, h.Reason, h.Kind, true
					if !h.Since.IsZero() {
						since := h.Since.Time
						it.PausedSince, it.At = &since, &since
					}
					items = append(items, it)
				}
			}
			if paused {
				continue
			}
		}
		if t.Spec.Type == aiv1.TaskTypeImplement && t.Spec.Issue != nil && over.active[issueRef(t, t.Spec.Issue.IID)] {
			continue // the operator works on it: its problem is the item, once handed over
		}
		switch stage := stageOf(t, ciWindow(ap), now); stage {
		case StageNeedsInput, StageFailed, StageBlocked:
			if needsInputPrompt && stage == StageNeedsInput {
				continue // the prompt is the item
			}
			it := base
			it.Kind, it.Reason = "task", string(stage)
			if it.Title == "" && t.Spec.Milestone != nil {
				it.Title = t.Spec.Milestone.Title
			}
			items = append(items, it)
		}
	}
	items = append(items, companionReadyItems(projects, tasks)...)
	items = append(items, budgetWarningItems(projects, tasks)...)
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i].At, items[j].At
		switch {
		case a == nil:
			return false
		case b == nil:
			return true
		}
		return a.After(*b)
	})
	for i := range items {
		items[i].Key, items[i].Notify = inboxKey(items[i]), notifyCategory(items[i])
	}
	return items
}

// asks names the open question q, which can be nil, on the item of a problem.
func (it *InboxItem) asks(q *aiv1.Prompt) {
	if q != nil {
		it.Question, it.QuestionID = truncateRunes(q.Question, inboxTitleMax), q.ID
	}
}

// inboxKey identifies it across loads: namespace/project/kind and the parts
// of its kind, joined by "/", a zero number or empty string as an empty part.
// A problem is keyed by milestone, issue and the time it was handed over: each
// hand-over is new, another kind of trouble within it is not. One without a
// hand-over has its pause kind ("open" without one) there. The reason, which
// changes over time, is in neither.
func inboxKey(it InboxItem) string {
	num := func(n int64) string {
		if n == 0 {
			return ""
		}
		return strconv.FormatInt(n, 10)
	}
	parts := []string{it.Namespace, it.Project, it.Kind}
	switch it.Kind {
	case "task":
		parts = append(parts, it.Task)
	case "proposal":
		parts = append(parts, num(it.MilestoneIID), num(it.ProposalID))
	case "prompt":
		parts = append(parts, it.Task, it.PromptID)
	case "pause":
		parts = append(parts, num(it.MilestoneIID), num(it.IssueIID), string(it.PauseKind))
		// A hold of one issue is not the milestone's pause over it.
		if it.Hold {
			parts = append(parts, "hold")
		}
	case "pilotError":
		parts = append(parts, it.Task, it.Title, it.Reason)
	case "companionReady":
		parts = append(parts, num(it.IssueIID), it.Title)
	case "budgetWarning":
		// The reason names the budget: a raised one crossed again is new.
		parts = append(parts, num(it.MilestoneIID), num(it.IssueIID), it.Reason)
	case "dependency":
		// A merge request that turns waiting again, at a new time, is new.
		at := ""
		if it.At != nil {
			at = strconv.FormatInt(it.At.Unix(), 10)
		}
		parts = append(parts, num(it.MR), at)
	case "lesson":
		parts = append(parts, num(it.LessonID))
	case "problem":
		kind := string(it.PauseKind)
		switch {
		case it.HandedOverAt != nil:
			kind = strconv.FormatInt(it.HandedOverAt.Unix(), 10)
		case kind == "":
			kind = "open"
		}
		parts = append(parts, num(it.MilestoneIID), num(it.IssueIID), kind)
	}
	return strings.Join(parts, "/")
}

// notifyCategory is the notification category of it, empty for none
// (pilotError, lesson, and what an owner chose to do by hand).
func notifyCategory(it InboxItem) string {
	if it.ToDo != "" {
		return ""
	}
	switch it.Kind {
	case "problem", "pause", "dependency":
		return "problem"
	case "prompt":
		return "question"
	case "proposal":
		return "proposal"
	case "companionReady":
		return "companion"
	case "budgetWarning":
		return "budget"
	case "task":
		switch it.Reason {
		case string(StageNeedsInput):
			return "question"
		case string(StageFailed), string(StageBlocked):
			return "failed"
		}
	}
	return ""
}

// problemItems are the Inbox items of the open problems of t, a spec task of a
// milestone without autopilot, one per issue (0: the milestone); nil for any
// other task. A non-nil result, even empty, means the problems stand for the
// task's assessment prompts, pause and holds.
func problemItems(base InboxItem, t *aiv1.AgentTask, now time.Time) []InboxItem {
	a := t.Status.Autopilot
	if t.Spec.Type != aiv1.TaskTypeSpec || t.Spec.Milestone == nil || handsOver(t) ||
		a != nil && a.Phase != aiv1.AutopilotPaused && a.Phase != aiv1.AutopilotRunning {
		return nil
	}
	items := []InboxItem{}
	for _, iid := range problem.Open(t) {
		it := base
		it.Kind, it.IssueIID, it.Reason = "problem", iid, problem.Why(t, iid)
		if it.Title = issueTitle(t, iid); it.Title == "" {
			it.Title = t.Spec.Milestone.Title
		}
		since := problemSince(t, iid, now)
		it.At = &since
		if kind, ok := problemKind(a, iid); ok {
			it.PauseKind, it.PausedSince = kind, &since
			it.Hold = iid != 0 && heldItem(a, iid)
		}
		e := aiv1.ProblemStatus{IssueIID: iid, Kind: string(it.PauseKind)}
		if q := problem.ToDo(e, t.Status.Prompts); q != nil {
			at := q.Answer.At.Time
			it.ToDo, it.At = q.ToDo().Label, &at
		}
		it.asks(problem.Question(e, t.Status.Prompts, nil))
		it.Blocks = problem.Blocked(t, iid)
		items = append(items, it)
	}
	return items
}

// heldItem is whether iid is an active item of ap with a hold.
func heldItem(ap *aiv1.AutopilotStatus, iid int64) bool {
	for _, it := range ap.Items {
		if it.IID == iid && it.Hold != nil && it.State == aiv1.AutopilotItemActive {
			return true
		}
	}
	return false
}

// handledWindow and handledMax bound the Inbox's Handled list.
const (
	handledWindow = 7 * 24 * time.Hour
	handledMax    = 50
)

// handledOf lists the prompts closed and the pilot's actions run in the last
// handledWindow on the tasks of projects, newest first, at most handledMax.
func handledOf(projects map[string]*aiv1.AgentProject, tasks []aiv1.AgentTask, now time.Time) []HandledItem {
	items := []HandledItem{}
	recent := func(at time.Time) bool { return !at.IsZero() && now.Sub(at) <= handledWindow }
	for i := range tasks {
		t := &tasks[i]
		ap := projects[t.Namespace+"/"+t.Spec.ProjectRef]
		if ap == nil {
			continue
		}
		base := HandledItem{Namespace: t.Namespace, Project: ap.Name}
		if t.Spec.Milestone != nil {
			base.MilestoneIID = t.Spec.Milestone.IID
		}
		for _, pr := range t.Status.Prompts {
			if !pr.State.Closed() || pr.ToDo() != nil || pr.ClosedAt == nil || !recent(pr.ClosedAt.Time) {
				continue
			}
			it := base
			it.Kind, it.PromptID, it.IssueIID = "prompt", pr.ID, pr.Source.IssueIID
			it.Title = truncateRunes(pr.Question, inboxTitleMax)
			it.ClosedReason, it.ClosedBy, it.ReplacedBy, it.At = pr.ClosedReason, pr.ClosedBy, pr.ReplacedBy, pr.ClosedAt.Time
			if pr.Answer != nil {
				it.By, it.Via, it.After = pr.Answer.By, pr.Answer.Via, durationJSON(pr.Answer.After)
				if d := pr.Answer.StepsDone; d != nil {
					it.At = d.At.Time
				}
			}
			items = append(items, it)
		}
		if t.Spec.Type != aiv1.TaskTypeCoordinate || t.Status.Pilot == nil {
			continue
		}
		for _, a := range t.Status.Pilot.Acted {
			if !recent(a.At.Time) {
				continue
			}
			it := base
			it.Kind, it.Title, it.By, it.At = "acted", truncateRunes(a.Summary, inboxTitleMax), a.By, a.At.Time
			for _, iid := range a.Issues {
				if iid != 0 {
					it.IssueIID = iid
					break
				}
			}
			items = append(items, it)
		}
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].At.After(items[j].At) })
	if len(items) > handledMax {
		items = items[:handledMax]
	}
	return items
}

// budgetWarningItems are the issues of autopilot milestones that spent 80 %
// of their own budget (AutopilotItem.BudgetWarned): the operator posted the
// heads-up comment for it and records the threshold, so there is one item
// per crossing. It leaves the Inbox when the issue merges or is skipped,
// its budget is raised (that re-arms the heads-up) or the budget pause for
// it takes over. The milestone's own 80 % is a budget prompt.
func budgetWarningItems(projects map[string]*aiv1.AgentProject, tasks []aiv1.AgentTask) []InboxItem {
	impl := sync.OnceValue(func() map[issueKey]*aiv1.AgentTask { return implTasks(tasks) })
	var items []InboxItem
	for i := range tasks {
		st := &tasks[i]
		ap := projects[st.Namespace+"/"+st.Spec.ProjectRef]
		if ap == nil || st.Spec.Milestone == nil || st.Status.Autopilot == nil {
			continue
		}
		for j := range st.Status.Autopilot.Items {
			it := &st.Status.Autopilot.Items[j]
			if !it.BudgetWarned() {
				continue
			}
			w := InboxItem{Namespace: st.Namespace, Project: ap.Name, Kind: "budgetWarning", IssueIID: it.IID,
				MilestoneIID: st.Spec.Milestone.IID,
				Reason:       fmt.Sprintf("80 %% of the issue's budget of $%s spent", aiv1.ShowCost(aiv1.CostOf(it.Budget.LimitUSD)))}
			// Without its task (not created yet) the item opens the milestone.
			if t := impl()[issueRef(st, it.IID)]; t != nil {
				w.Task, w.Title, w.URL = t.Name, t.Spec.Issue.Title, t.Spec.Issue.WebURL
			}
			if it.BudgetAlertedAt != nil {
				at := it.BudgetAlertedAt.Time
				w.At = &at
			}
			items = append(items, w)
		}
	}
	return items
}

// companionReadyItems are the companion merge requests that are ready and
// wait for the owners to merge them: autopilot does not, and the owners
// were told (status.companions, decision 9 of
// docs/specs/cross-repo-changes.spec.md). Merged and closed ones are no
// longer ready, so they leave the Inbox.
func companionReadyItems(projects map[string]*aiv1.AgentProject, tasks []aiv1.AgentTask) []InboxItem {
	impl := sync.OnceValue(func() map[issueKey]*aiv1.AgentTask { return implTasks(tasks) })
	var items []InboxItem
	for _, k := range slices.Sorted(maps.Keys(projects)) {
		ap := projects[k]
		for i := range ap.Status.Companions {
			c := &ap.Status.Companions[i]
			if c.State != aiv1.LandingReady || c.AutoMerge || c.NotifiedAt == nil {
				continue
			}
			it := InboxItem{Namespace: ap.Namespace, Project: ap.Name, Kind: "companionReady", IssueIID: c.HomeIssueIID,
				MilestoneIID: c.MilestoneIID,
				Title:        companionRef(c.Project, c.MRIID), URL: c.MRURL, Reason: "ready to merge"}
			if t := impl()[issueKey{ap.Namespace, ap.Name, c.HomeIssueIID}]; t != nil {
				it.Task = t.Name
			}
			if c.Release != "" {
				it.Reason = "ready to merge: release " + c.Release + " runs"
			}
			at := c.NotifiedAt.Time
			it.At = &at
			items = append(items, it)
		}
	}
	return items
}
