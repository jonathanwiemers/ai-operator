package ui

import (
	"slices"
	"sort"
	"strings"
	"time"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/problem"
)

// questionGrace is how long an agent's question on an issue the operator works
// on counts as handled before its problem is recorded, which takes a poll or
// two. After it the question is an Inbox item: it never stays unseen.
const questionGrace = 10 * time.Minute

// HandlingItem is a problem the operator or its pilot works on, one an owner
// left, or a prompt whose recommended answer the operator takes by itself. It
// needs nobody: it is no Inbox item, has no notification category and counts
// nowhere.
type HandlingItem struct {
	Namespace    string `json:"namespace"`
	Project      string `json:"project"`
	MilestoneIID int64  `json:"milestoneIID,omitempty"`
	// IssueIID is unset for the milestone or the queue itself.
	IssueIID int64 `json:"issueIID,omitempty"`
	// Queue: it is the loose issues queue's.
	Queue bool `json:"queue,omitempty"`
	// Title is the issue's, else the milestone's.
	Title string `json:"title"`
	// What is wrong, or the prompt's question. Untrusted.
	What string `json:"what"`
	// Trying is what the pilot does about it now, or did last. Untrusted.
	Trying string    `json:"trying,omitempty"`
	Since  time.Time `json:"since"`
	// PromptID is an open question about it; Task holds it. The operator
	// answers it at AnswerAt with its recommended option, unless an owner
	// answers first. Without AnswerAt nobody has to answer it, such as one that
	// recommends doing nothing.
	PromptID string     `json:"promptID,omitempty"`
	Task     string     `json:"task,omitempty"`
	AnswerAt *time.Time `json:"answerAt,omitempty"`
	// LeftByOwner: an owner chose to do nothing about it.
	LeftByOwner bool `json:"leftByOwner,omitempty"`
}

// handOvers splits the problems of the autopilot milestones and loose issues
// queues into those that need an owner and those that do not.
type handOvers struct {
	items    []InboxItem
	handling []HandlingItem
	// folded are the prompts (promptRef) an item or a handling row stands for.
	folded map[string]bool
	// active are the issues (issueRef) the operator works on: their tasks are
	// no items.
	active map[issueKey]bool
}

// issueKey is an issue of a project. It is no string: the Inbox makes one for
// each task on every load.
type issueKey struct {
	namespace, project string
	iid                int64
}

func issueRef(t *aiv1.AgentTask, iid int64) issueKey {
	return issueKey{t.Namespace, t.Spec.ProjectRef, iid}
}

func promptRef(t *aiv1.AgentTask, id string) string { return t.Namespace + "/" + t.Name + "/" + id }

// handsOver reports whether the operator hands the problems of t over to the
// owners (status.problems): the Queue task, or the spec task of an autopilot
// milestone, while the autopilot is on.
func handsOver(t *aiv1.AgentTask) bool {
	a := t.Status.Autopilot
	return a != nil && a.Phase != aiv1.AutopilotOff && a.Phase != aiv1.AutopilotDone &&
		(t.Spec.Type == aiv1.TaskTypeQueue || t.Spec.Type == aiv1.TaskTypeSpec && t.Spec.Milestone != nil && t.Spec.Autopilot)
}

func handOversOf(projects map[string]*aiv1.AgentProject, tasks []aiv1.AgentTask, now time.Time) handOvers {
	h := handOvers{folded: map[string]bool{}, active: map[issueKey]bool{}}
	impl, pilots := implTasks(tasks), []*aiv1.AgentTask{}
	for i := range tasks {
		if t := &tasks[i]; t.Spec.Type == aiv1.TaskTypeCoordinate {
			pilots = append(pilots, t)
		}
	}
	for i := range tasks {
		st := &tasks[i]
		if ap := projects[st.Namespace+"/"+st.Spec.ProjectRef]; ap != nil && handsOver(st) {
			w := handOverWork{handOvers: &h, project: ap.Name, st: st, pilot: pilotFor(pilots, st), tasks: tasks, impl: impl, now: now}
			w.problems()
			w.prompts()
		}
	}
	return h
}

// implTasks are the implement tasks by issueRef.
func implTasks(tasks []aiv1.AgentTask) map[issueKey]*aiv1.AgentTask {
	out := map[issueKey]*aiv1.AgentTask{}
	for i := range tasks {
		if t := &tasks[i]; t.Spec.Type == aiv1.TaskTypeImplement && t.Spec.Issue != nil {
			out[issueRef(t, t.Spec.Issue.IID)] = t
		}
	}
	return out
}

// handlingOf lists what the operator is on, newest first.
func handlingOf(projects map[string]*aiv1.AgentProject, tasks []aiv1.AgentTask, now time.Time) []HandlingItem {
	out := append([]HandlingItem{}, handOversOf(projects, tasks, now).handling...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Since.After(out[j].Since) })
	return out
}

// pilotFor is the one of pilots, the Coordinate tasks, of st, a spec or Queue
// task; nil without one.
func pilotFor(pilots []*aiv1.AgentTask, st *aiv1.AgentTask) *aiv1.AgentTask {
	for _, t := range pilots {
		if t.Namespace != st.Namespace || t.Spec.ProjectRef != st.Spec.ProjectRef {
			continue
		}
		if st.Spec.Type == aiv1.TaskTypeQueue && t.Spec.QueueTask == st.Name ||
			st.Spec.Milestone != nil && t.Spec.Milestone != nil && t.Spec.Milestone.IID == st.Spec.Milestone.IID {
			return t
		}
	}
	return nil
}

// handOverWork adds the problems and prompts of one spec or Queue task st.
type handOverWork struct {
	*handOvers
	project   string
	st, pilot *aiv1.AgentTask
	tasks     []aiv1.AgentTask
	impl      map[issueKey]*aiv1.AgentTask // by issueRef
	now       time.Time
}

// problems adds an item or a handling row for each problem of st: those
// recorded, and the open ones the operator has not recorded yet.
func (w handOverWork) problems() {
	for _, e := range openProblems(w.st, func(iid int64) *aiv1.AgentTask { return w.impl[issueRef(w.st, iid)] }, w.now) {
		w.problem(e)
	}
}

// openProblems are the problems of st: those recorded, and the open ones the
// operator has not recorded yet, which are not handed over. task is the
// implement task of an issue, nil without one.
func openProblems(st *aiv1.AgentTask, task func(iid int64) *aiv1.AgentTask, now time.Time) []aiv1.ProblemStatus {
	var entries []aiv1.ProblemStatus
	if handsOver(st) {
		entries = slices.Clone(st.Status.Problems)
	}
	for _, iid := range problem.Open(st) {
		if iid == 0 && problem.NoneOfItsOwn(st.Status.Autopilot) ||
			slices.ContainsFunc(entries, func(e aiv1.ProblemStatus) bool { return e.IssueIID == iid }) {
			continue
		}
		e := aiv1.ProblemStatus{IssueIID: iid, Kind: problem.Kind(st, task(iid), iid)}
		e.OpenedAt.Time = problemSince(st, iid, now)
		entries = append(entries, e)
	}
	return entries
}

func (w handOverWork) problem(e aiv1.ProblemStatus) {
	task := w.impl[issueRef(w.st, e.IssueIID)]
	var timed *aiv1.Prompt
	holder := w.st
	questions := openAgentQuestions(task)
	for _, q := range questions {
		w.folded[promptRef(task, q.ID)] = true
		if timed == nil && problem.AnswerAhead(q) {
			timed, holder = &q, task
		}
	}
	for _, q := range w.st.Status.Prompts {
		if timed == nil && !q.State.Closed() && problem.About(e, q) && problem.AnswerAhead(q) {
			timed = &q
		}
	}
	toDo := problem.ToDo(e, w.st.Status.Prompts)
	// The operator takes a hand-over back on its next poll once the cause is
	// fixed.
	due := timed == nil && (toDo != nil || problem.Due(e, w.now)) && !problem.OnItsWay(w.st, e.IssueIID)
	question := problem.Question(e, w.st.Status.Prompts, questions)
	for _, q := range w.st.Status.Prompts {
		// A row that nobody is told of does not hide a prompt that only acts on
		// the problem, such as a revisit: the operator does not hand it over.
		if q.ToDo() != nil && problem.About(e, q) || !q.State.Closed() && (problem.About(e, q) || due && problem.ActsOn(e, q) && !problem.AnswerAhead(q)) {
			w.folded[promptRef(w.st, q.ID)] = true
		}
	}
	what := causeOf(w.st, e.IssueIID)
	if !due {
		row := w.row(e.IssueIID, what, e.OpenedAt.Time)
		row.Trying, row.LeftByOwner = tryingFor(w.st, w.pilot, e), e.LeftByOwner
		if t := w.impl[issueRef(w.st, e.IssueIID)]; row.Trying != "" && t != nil && t.RunPending() && t.Status.Phase == aiv1.TaskPhaseQueued {
			row.Trying += " (waits for a free slot)"
		}
		if timed == nil {
			if timed = question; question == problem.Question(e, nil, questions) {
				holder = task
			}
		}
		row.answers(holder, timed)
		w.handling = append(w.handling, row)
		return
	}
	it := InboxItem{Namespace: w.st.Namespace, Project: w.project, Kind: "problem", Task: w.st.Name, Queue: onQueue(w.st),
		IssueIID: e.IssueIID, Title: w.title(e.IssueIID), Reason: what}
	if ms := w.st.Spec.Milestone; ms != nil {
		it.MilestoneIID = ms.IID
	}
	if e.HandedOverAt != nil {
		at := e.HandedOverAt.Time
		it.HandedOverAt, it.At = &at, &at
	}
	// A cause they were asked about since is more than the to-do.
	if toDo != nil && (e.HandedOverAt == nil || e.HandedOverFor == aiv1.HandOverToDo || !e.HandedOverAt.After(toDo.Answer.At.Time)) {
		at := toDo.Answer.At.Time
		it.ToDo, it.At = toDo.ToDo().Label, &at
	}
	ap := w.st.Status.Autopilot
	if kind, ok := problemKind(ap, e.IssueIID); ok {
		since := problemSince(w.st, e.IssueIID, w.now)
		it.PauseKind, it.PausedSince = kind, &since
		it.Hold = e.IssueIID != 0 && heldItem(ap, e.IssueIID)
	}
	it.asks(question)
	it.Blocks = problem.Blocked(w.st, e.IssueIID)
	w.items = append(w.items, it)
}

// prompts adds a handling row for each timed prompt no problem stands for, and
// for the questions of the active issues' agents while they are new.
func (w handOverWork) prompts() {
	for _, q := range w.st.Status.Prompts {
		if ref := promptRef(w.st, q.ID); !q.State.Closed() && !w.folded[ref] && problem.AnswerAhead(q) {
			w.folded[ref] = true
			w.prompt(w.st, q, q.Source.IssueIID)
		}
	}
	ap := w.st.Status.Autopilot
	items := ap.Items
	if ap.MainRedFix != nil {
		items = append(slices.Clone(items), *ap.MainRedFix)
	}
	for _, ai := range items {
		if ai.State != aiv1.AutopilotItemActive {
			continue
		}
		w.active[issueRef(w.st, ai.IID)] = true
		task := w.impl[issueRef(w.st, ai.IID)]
		questions := slices.DeleteFunc(openAgentQuestions(task), func(q aiv1.Prompt) bool { return w.folded[promptRef(task, q.ID)] })
		if len(questions) == 0 {
			continue
		}
		// One row or item stands for all questions of the issue's agent.
		q := questions[0]
		quiet := problem.AnswerAhead(q) || q.PostedAt == nil || w.now.Sub(q.PostedAt.Time) < questionGrace
		for i, other := range questions {
			w.folded[promptRef(task, other.ID)] = quiet || i > 0
		}
		if quiet {
			w.prompt(task, q, ai.IID)
		}
	}
}

// prompt adds the handling row of q, which holder has, about issue iid.
func (w handOverWork) prompt(holder *aiv1.AgentTask, q aiv1.Prompt, iid int64) {
	since := w.now
	if q.PostedAt != nil {
		since = q.PostedAt.Time
	}
	row := w.row(iid, truncateRunes(q.Question, problem.MaxWhy), since)
	row.answers(holder, &q)
	w.handling = append(w.handling, row)
}

func (w handOverWork) row(iid int64, what string, since time.Time) HandlingItem {
	row := HandlingItem{Namespace: w.st.Namespace, Project: w.project, IssueIID: iid, Queue: onQueue(w.st), Title: w.title(iid), What: what, Since: since}
	if ms := w.st.Spec.Milestone; ms != nil {
		row.MilestoneIID = ms.IID
	}
	return row
}

// answers names prompt q of holder on the row and when it is answered.
func (row *HandlingItem) answers(holder *aiv1.AgentTask, q *aiv1.Prompt) {
	if q == nil {
		return
	}
	row.PromptID, row.Task = q.ID, holder.Name
	if problem.AnswerAhead(*q) {
		at := q.AnswerAt.Time
		row.AnswerAt = &at
	}
}

// title is the title of issue iid, else the milestone's or the queue's.
func (w handOverWork) title(iid int64) string {
	if t := issueTitle(w.st, iid); t != "" {
		return t
	}
	if t := w.impl[issueRef(w.st, iid)]; t != nil && t.Spec.Issue.Title != "" {
		return t.Spec.Issue.Title
	}
	if ms := w.st.Spec.Milestone; ms != nil {
		return ms.Title
	}
	return "Loose issues"
}

// tryingFor is what happens with the problem e of st: its fix is in CI, or what
// pilot, which can be nil, does about it, which is the step of its run while that
// assesses e, else the last action that ran for it since it opened.
func tryingFor(st, pilot *aiv1.AgentTask, e aiv1.ProblemStatus) string {
	if onItsWay(st, e.IssueIID) != nil {
		return fixInCI
	}
	if pilot == nil {
		return ""
	}
	if pilotLooksAt(pilot, e) {
		if step := pilot.Status.Run.CurrentStep; step != "" {
			return "The pilot looks into it: " + step
		}
		return "The pilot looks into it"
	}
	if tried := triedFor(pilot, e); len(tried) > 0 {
		return tried[0].What
	}
	return ""
}

// pilotLooksAt reports whether the run of pilot, which can be nil, assesses e now.
func pilotLooksAt(pilot *aiv1.AgentTask, e aiv1.ProblemStatus) bool {
	mainRed := e.Kind == string(aiv1.PauseMainRed)
	return pilot != nil && pilot.RunPending() && pilot.Status.Phase == aiv1.TaskPhaseRunning &&
		slices.ContainsFunc(pilot.Spec.Source.PilotEvents, func(ev aiv1.PilotEvent) bool {
			return ev.Request == pilot.Status.Run.ActiveRunRequest && (ev.IssueIID == e.IssueIID || mainRed && strings.HasPrefix(ev.Key, aiv1.MainRedEventPrefix))
		})
}

// openAgentQuestions are the open questions of the agent of t, which can be nil.
func openAgentQuestions(t *aiv1.AgentTask) []aiv1.Prompt {
	if t == nil {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(t.Status.Prompts), func(q aiv1.Prompt) bool {
		return q.State.Closed() || q.Source.Kind != aiv1.PromptNeedsInput
	})
}
