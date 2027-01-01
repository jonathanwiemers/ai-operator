package ui

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// deskState is what the Desk says about a cluster state: the Inbox, what may
// be pushed, and the counts.
type deskState struct {
	inbox      InboxResponse
	candidates []pushCandidate
	needsYou   int
	milestones []MilestoneRow
}

// desk reads the Desk's answers over tasks in the project agents/orbit.
func desk(t *testing.T, tasks ...aiv1.AgentTask) deskState {
	t.Helper()
	env, pushes := pushEnv(t)
	objects := []client.Object{&aiv1.AgentProject{Namespace: "agents", Name: "orbit"}}
	for i := range tasks {
		tasks[i].Namespace, tasks[i].Spec.ProjectRef = "agents", "orbit"
		objects = append(objects, tasks[i].DeepCopy())
	}
	for _, o := range objects {
		if err := env.reader.Create(t.Context(), o); err != nil {
			t.Fatal(err)
		}
	}
	var s deskState
	var over OverviewView
	var list MilestoneList
	for path, into := range map[string]any{"/api/v1/inbox": &s.inbox, "/api/v1/overview": &over, "/api/v1/milestones?project=agents/orbit": &list} {
		if code := env.get(t, path, into); code != http.StatusOK {
			t.Fatalf("GET %s: %d", path, code)
		}
	}
	var err error
	if s.candidates, err = env.server.pushCandidates(t.Context(), pushes, Principal{Username: "anonymous"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	s.needsYou, s.milestones = over.NeedsYou, list.Milestones
	return s
}

// quiet checks that nobody is asked, and returns the rows of handling.
func (s deskState) quiet(t *testing.T, rows int) []HandlingItem {
	t.Helper()
	if len(s.inbox.Items) != 0 || len(s.candidates) != 0 || s.needsYou != 0 {
		t.Errorf("an owner is asked: items %+v, candidates %+v, needsYou %d", s.inbox.Items, s.candidates, s.needsYou)
	}
	for _, m := range s.milestones {
		if m.NeedsYou {
			t.Errorf("milestone %d needs you", m.IID)
		}
	}
	if len(s.inbox.Handling) != rows {
		t.Fatalf("handling has %d rows, want %d: %+v", len(s.inbox.Handling), rows, s.inbox.Handling)
	}
	return s.inbox.Handling
}

// asked checks that there is one item and one push candidate for it, and
// returns the item.
func (s deskState) asked(t *testing.T) InboxItem {
	t.Helper()
	if len(s.inbox.Items) != 1 || len(s.candidates) != 1 || s.needsYou != 1 || len(s.inbox.Handling) != 0 {
		t.Fatalf("want one item, candidate and count: items %+v, candidates %+v, needsYou %d, handling %+v",
			s.inbox.Items, s.candidates, s.needsYou, s.inbox.Handling)
	}
	it, c := s.inbox.Items[0], s.candidates[0]
	if c.Key != it.Key || c.Category != "problem" || c.Item.Reason != it.Reason {
		t.Errorf("candidate %+v is not of item %+v", c, it)
	}
	return it
}

func ago(d time.Duration) metav1.Time {
	return metav1.NewTime(time.Now().Add(-d).Truncate(time.Second))
}

func ptrAgo(d time.Duration) *metav1.Time { at := ago(d); return &at }

// heldQueue is the loose issues queue with #12 held for red CI and its record,
// changed by f, the failed implement task, and the pilot that tried once.
func heldQueue(f func(*aiv1.ProblemStatus)) []aiv1.AgentTask {
	e := aiv1.ProblemStatus{IssueIID: 12, Kind: string(aiv1.PauseCIRed), OpenedAt: ago(time.Hour), LastProgressAt: ago(time.Hour),
		Summary: &aiv1.ProblemSummary{What: "The job lint of #12 fails.", By: aiv1.SummaryByOperator}}
	if f != nil {
		f(&e)
	}
	return []aiv1.AgentTask{
		{Name: "orbit-queue", Spec: aiv1.AgentTaskSpec{Type: aiv1.TaskTypeQueue}, Status: aiv1.AgentTaskStatus{
			Problems: []aiv1.ProblemStatus{e},
			Autopilot: &aiv1.AutopilotStatus{Phase: aiv1.AutopilotRunning, Items: []aiv1.AutopilotItem{
				{IID: 12, State: aiv1.AutopilotItemActive, Hold: &aiv1.ItemHold{Kind: aiv1.PauseCIRed, Reason: "CI is red", Since: ago(time.Hour)}}}}}},
		{Name: "orbit-12", Spec: aiv1.AgentTaskSpec{Type: aiv1.TaskTypeImplement, RunRequest: 1, Issue: &aiv1.IssueRef{IID: 12, Title: "Refunds"}},
			Status: aiv1.AgentTaskStatus{Run: aiv1.RunStatus{ObservedRunRequest: 1, RunCount: 1, LastResult: aiv1.RunResultFailed}}},
		{Name: "orbit-pilot", Spec: aiv1.AgentTaskSpec{Type: aiv1.TaskTypeCoordinate, QueueTask: "orbit-queue"},
			Status: aiv1.AgentTaskStatus{Pilot: &aiv1.PilotStatus{Acted: []aiv1.PilotActed{
				{At: ago(2 * time.Hour), Summary: "Before the problem", Issues: []int64{12}, Ran: true},
				{At: ago(30 * time.Minute), Summary: "Retry the lint job of #12", Issues: []int64{12}, Ran: true},
				{At: ago(20 * time.Minute), Summary: "Refused", Issues: []int64{12}},
				{At: ago(10 * time.Minute), Summary: "Another issue", Issues: []int64{13}, Ran: true}}}}},
	}
}

func handedOver(d time.Duration) func(*aiv1.ProblemStatus) {
	return func(e *aiv1.ProblemStatus) {
		e.HandedOverAt, e.HandedOverFor = ptrAgo(d), aiv1.HandOverTriesUsed
		e.Summary.What, e.Summary.By = "The clock of #12 is not pinned.", aiv1.SummaryByPilot
	}
}

// Scenario 1: a retry fixes a held issue, and no owner hears of it.
func TestHeldIssueIsHandledQuietly(t *testing.T) {
	row := desk(t, heldQueue(nil)...).quiet(t, 1)[0]
	if row.Project != "orbit" || row.IssueIID != 12 || !row.Queue || row.Title != "Refunds" || row.What != "The job lint of #12 fails." ||
		row.Trying != "Retry the lint job of #12" || time.Since(row.Since) < 59*time.Minute || row.AnswerAt != nil || row.PromptID != "" || row.LeftByOwner {
		t.Errorf("row %+v", row)
	}
	working := heldQueue(nil)
	working[2].Spec.RunRequest = 3
	working[2].Spec.Source.PilotEvents = []aiv1.PilotEvent{{Key: "stuck/12/", IssueIID: 12, Request: 3}}
	working[2].Status.Phase, working[2].Status.Run.ActiveRunRequest, working[2].Status.Run.ObservedRunRequest = aiv1.TaskPhaseRunning, 3, 2
	if row := desk(t, working...).quiet(t, 1)[0]; row.Trying != "The pilot looks into it" {
		t.Errorf("trying %q while the pilot assesses it", row.Trying)
	}
	working[2].Status.Run.CurrentStep = "read the job log"
	if row := desk(t, working...).quiet(t, 1)[0]; row.Trying != "The pilot looks into it: read the job log" {
		t.Errorf("trying %q in a step", row.Trying)
	}

	fixed := heldQueue(nil)
	fixed[0].Status.Problems, fixed[0].Status.Autopilot.Items[0].Hold = nil, nil
	fixed[1].Status.Run.LastResult = aiv1.RunResultSucceeded
	desk(t, fixed...).quiet(t, 0)
}

// Scenario 2: after the hand-over there is one item and one push, which say
// what is wrong. The failed task and the open prompt have none of their own.
func TestHandedOverIssueAsksOnce(t *testing.T) {
	tasks := heldQueue(handedOver(time.Minute))
	tasks[0].Status.Prompts = []aiv1.Prompt{
		{ID: "Q1", State: aiv1.PromptOpen, Question: "Pin it?", PostedAt: ptrAgo(time.Minute), Source: aiv1.PromptSource{Kind: aiv1.PromptAssessment, IssueIID: 12}},
		{ID: "Q2", State: aiv1.PromptOpen, Question: "Revisit D1?", PostedAt: ptrAgo(time.Minute), Source: aiv1.PromptSource{Kind: aiv1.PromptRevisit, IssueIID: 12}}}
	tasks[1].Status.Prompts = []aiv1.Prompt{{ID: "Q1", State: aiv1.PromptOpen, Question: "Which clock?", PostedAt: ptrAgo(time.Hour), Source: aiv1.PromptSource{Kind: aiv1.PromptNeedsInput, IssueIID: 12}}}
	it := desk(t, tasks...).asked(t)
	at := tasks[0].Status.Problems[0].HandedOverAt
	if it.Kind != "problem" || it.IssueIID != 12 || it.Title != "Refunds" || it.Reason != "The clock of #12 is not pinned." || !it.Hold ||
		it.Key != "agents/orbit/problem//12/"+strconv.FormatInt(at.Unix(), 10) {
		t.Errorf("item %+v", it)
	}

	tasks[0].Status.Problems[0].Summary.What = "The time zone of #12 is wrong."
	if again := desk(t, tasks...).asked(t); again.Key != it.Key || again.Reason == it.Reason {
		t.Errorf("a later summary: key %q, reason %q", again.Key, again.Reason)
	}
	tasks[0].Status.Problems[0].HandedOverAt = ptrAgo(0)
	if again := desk(t, tasks...).asked(t); again.Key == it.Key {
		t.Errorf("a second hand-over keeps the key %q", again.Key)
	}
}

// An item has the newest open question about its problem and the issues it
// blocks, and waits since the hand-over.
func TestHandedOverIssueQuestionAndBlocks(t *testing.T) {
	q := func(id, text string, before time.Duration) aiv1.Prompt {
		return aiv1.Prompt{ID: id, State: aiv1.PromptOpen, Question: text, PostedAt: ptrAgo(before), Source: aiv1.PromptSource{Kind: aiv1.PromptAssessment, IssueIID: 12}}
	}
	tasks := heldQueue(handedOver(2 * time.Hour))
	it := desk(t, tasks...).asked(t)
	if it.Question != "" || it.QuestionID != "" || it.Blocks != nil || it.At == nil || !it.At.Equal(tasks[0].Status.Problems[0].HandedOverAt.Time) {
		t.Errorf("without a question: %+v", it)
	}
	tasks[0].Status.Prompts = []aiv1.Prompt{q("Q1", "Pin it?", time.Hour), q("Q2", strings.Repeat("é", 200), time.Minute)}
	tasks[0].Status.Autopilot.Items = append(tasks[0].Status.Autopilot.Items,
		aiv1.AutopilotItem{IID: 13, State: aiv1.AutopilotItemPending, WaitsFor: []int64{12}}, aiv1.AutopilotItem{IID: 14, State: aiv1.AutopilotItemPending})
	it = desk(t, tasks...).asked(t)
	if it.QuestionID != "Q2" || it.Question != strings.Repeat("é", 139)+"…" || it.PromptID != "" || !slices.Equal(it.Blocks, []int64{13}) {
		t.Errorf("with two questions: %+v", it)
	}
}

// Scenario: a question that recommends doing nothing stays with the operator,
// and can be answered in its row.
func TestQuestionThatNeedsNobody(t *testing.T) {
	tasks := heldQueue(nil)
	tasks[0].Status.Prompts = []aiv1.Prompt{{ID: "Q4", State: aiv1.PromptOpen, Question: "Let it land on its own?", PostedAt: ptrAgo(time.Minute),
		Options: []aiv1.PromptOption{{Label: "Do nothing", Recommended: true}}, Source: aiv1.PromptSource{Kind: aiv1.PromptAssessment, IssueIID: 12}}}
	if row := desk(t, tasks...).quiet(t, 1)[0]; row.PromptID != "Q4" || row.Task != "orbit-queue" || row.AnswerAt != nil || row.What != "The job lint of #12 fails." {
		t.Errorf("row %+v", row)
	}
}

// Once the cause is fixed nobody is asked, also in the moment before the
// operator takes the hand-over back.
func TestFixedIssueIsHandledQuietly(t *testing.T) {
	tasks := heldQueue(handedOver(time.Hour))
	tasks[0].Status.Autopilot.Items[0].Hold.OnItsWaySince = ptrAgo(time.Minute)
	if row := desk(t, tasks...).quiet(t, 1)[0]; row.Trying != fixInCI {
		t.Errorf("row %+v", row)
	}
	tasks[0].Status.Problems[0].HandedOverAt, tasks[0].Status.Problems[0].HandedOverFor = nil, ""
	v, _ := queueView(t, tasks)
	if r := v.Reports[0]; r.Section != LooseSectionWorking || r.Trying != fixInCI || r.Report.Progress == nil || r.Report.Progress.Text != fixInCI || r.HandOverAt != nil {
		t.Errorf("report %+v", r)
	}
}

func TestHandOverWaitsForTheSummary(t *testing.T) {
	byOperator := func(d time.Duration) func(*aiv1.ProblemStatus) {
		return func(e *aiv1.ProblemStatus) { handedOver(d)(e); e.Summary.By = aiv1.SummaryByOperator }
	}
	desk(t, heldQueue(byOperator(5*time.Minute))...).quiet(t, 1)
	desk(t, heldQueue(byOperator(16*time.Minute))...).asked(t)
}

func TestProblemLeftByOwner(t *testing.T) {
	left := heldQueue(func(e *aiv1.ProblemStatus) { handedOver(time.Hour)(e); e.LeftByOwner = true })
	if row := desk(t, left...).quiet(t, 1)[0]; !row.LeftByOwner {
		t.Errorf("row %+v is not marked", row)
	}
}

// Right after an upgrade no problem is recorded yet.
func TestUnrecordedProblemIsHandled(t *testing.T) {
	tasks := heldQueue(nil)
	tasks[0].Status.Problems = nil
	if row := desk(t, tasks...).quiet(t, 1)[0]; row.What != "held (ciRed): CI is red" || row.Since.IsZero() {
		t.Errorf("row %+v", row)
	}
}

// timedMilestone is an autopilot milestone whose agent of #7 asks two
// questions, posted before ago.
func timedMilestone(before time.Duration, answerAt *metav1.Time) []aiv1.AgentTask {
	ask := func(id string) aiv1.Prompt {
		return aiv1.Prompt{ID: id, State: aiv1.PromptOpen, Question: "Which db?", PostedAt: ptrAgo(before), AnswerAt: answerAt,
			Source: aiv1.PromptSource{Kind: aiv1.PromptNeedsInput, IssueIID: 7}}
	}
	ms := &aiv1.MilestoneRef{IID: 5, Title: "Poker"}
	return []aiv1.AgentTask{
		{Name: "orbit-spec", Spec: aiv1.AgentTaskSpec{Type: aiv1.TaskTypeSpec, Autopilot: true, Milestone: ms}, Status: aiv1.AgentTaskStatus{
			Plan:      []aiv1.PlannedIssue{{IID: 7, Title: "Blinds"}},
			Autopilot: &aiv1.AutopilotStatus{Phase: aiv1.AutopilotRunning, Items: []aiv1.AutopilotItem{{IID: 7, State: aiv1.AutopilotItemActive}}}}},
		{Name: "orbit-7", Spec: aiv1.AgentTaskSpec{Type: aiv1.TaskTypeImplement, RunRequest: 1, Milestone: ms, Issue: &aiv1.IssueRef{IID: 7, Title: "Blinds"}},
			Status: aiv1.AgentTaskStatus{Prompts: []aiv1.Prompt{ask("Q1"), ask("Q2")},
				Run: aiv1.RunStatus{ObservedRunRequest: 1, RunCount: 1, LastResult: aiv1.RunResultNeedsInput}}},
	}
}

// Scenario 4: the operator answers a question by itself; nobody is notified,
// with and without the problem's record.
func TestTimedQuestionIsQuiet(t *testing.T) {
	at := metav1.NewTime(time.Now().Add(time.Hour).Truncate(time.Second))
	for name, recorded := range map[string]bool{"no record": false, "recorded": true} {
		t.Run(name, func(t *testing.T) {
			tasks := timedMilestone(time.Hour, &at)
			if recorded {
				tasks[0].Status.Problems = []aiv1.ProblemStatus{{IssueIID: 7, Kind: string(aiv1.PauseNeedsInput), OpenedAt: ago(time.Hour)}}
			}
			row := desk(t, tasks...).quiet(t, 1)[0]
			if row.AnswerAt == nil || !row.AnswerAt.Equal(at.Time) || row.PromptID != "Q1" || row.Task != "orbit-7" || row.IssueIID != 7 || row.MilestoneIID != 5 || row.Title != "Blinds" {
				t.Errorf("row %+v", row)
			}
		})
	}
	t.Run("of the milestone", func(t *testing.T) {
		tasks := timedMilestone(time.Hour, &at)[:1]
		tasks[0].Status.Prompts = []aiv1.Prompt{{ID: "Q4", State: aiv1.PromptOpen, Question: "Fix the flaky job?", PostedAt: ptrAgo(time.Minute), AnswerAt: &at,
			Source: aiv1.PromptSource{Kind: aiv1.PromptMainHealth, Key: "event/flaky/9"}}}
		if row := desk(t, tasks...).quiet(t, 1)[0]; row.PromptID != "Q4" || row.Task != "orbit-spec" || row.What != "Fix the flaky job?" || row.Title != "Poker" {
			t.Errorf("row %+v", row)
		}
		// Its answer lapsed: it has no problem, so it is a question of its own.
		tasks[0].Status.Prompts[0].AnswerLapsed = true
		if s := desk(t, tasks...); len(s.inbox.Handling) != 0 || len(s.candidates) != 1 || s.candidates[0].Category != "question" {
			t.Errorf("a lapsed answer: handling %+v, candidates %+v", s.inbox.Handling, s.candidates)
		}
	})
}

// A question no problem is recorded for is quiet while it is new only.
func TestUntimedQuestionIsNeverLost(t *testing.T) {
	desk(t, timedMilestone(time.Minute, nil)...).quiet(t, 1)
	s := desk(t, timedMilestone(time.Hour, nil)...)
	if len(s.inbox.Items) != 1 || s.inbox.Items[0].Kind != "prompt" || len(s.candidates) != 1 || len(s.inbox.Handling) != 0 {
		t.Errorf("an old question: items %+v, handling %+v", s.inbox.Items, s.inbox.Handling)
	}
}

// Scenario 10: an owner's pause notifies nobody, and the milestone shows as
// paused.
func TestOwnersPauseIsQuiet(t *testing.T) {
	tasks := timedMilestone(time.Hour, nil)[:1]
	a := tasks[0].Status.Autopilot
	a.Phase, a.PauseKind, a.PausedReason, a.PausedAt = aiv1.AutopilotPaused, aiv1.PauseOwner, "paused by @ada", ptrAgo(time.Minute)
	s := desk(t, tasks...)
	s.quiet(t, 0)
	if len(s.milestones) != 1 || s.milestones[0].State != MilestoneStatePaused {
		t.Errorf("milestones %+v", s.milestones)
	}
}

// The Overview and the milestones count what is handed over only.
func TestCountsOfAHandedOverMilestone(t *testing.T) {
	tasks := timedMilestone(time.Hour, nil)[:1]
	a := tasks[0].Status.Autopilot
	a.Phase, a.PauseKind, a.PausedReason, a.PausedAt = aiv1.AutopilotPaused, aiv1.PauseBudget, "budget spent", ptrAgo(time.Hour)
	tasks[0].Status.Prompts = []aiv1.Prompt{{ID: "Q1", State: aiv1.PromptOpen, Question: "Raise it?", PostedAt: ptrAgo(time.Hour), Source: aiv1.PromptSource{Kind: aiv1.PromptBudget}}}
	tasks[0].Status.Problems = []aiv1.ProblemStatus{{Kind: string(aiv1.PauseBudget), OpenedAt: ago(time.Hour), HandedOverAt: ptrAgo(time.Minute),
		HandedOverFor: aiv1.HandOverOwnersChoice, Summary: &aiv1.ProblemSummary{What: "The budget is spent."}}}
	s := desk(t, tasks...)
	if it := s.asked(t); it.IssueIID != 0 || it.MilestoneIID != 5 || it.Title != "Poker" || it.PauseKind != aiv1.PauseBudget {
		t.Errorf("item %+v", it)
	}
	if len(s.milestones) != 1 || !s.milestones[0].NeedsYou {
		t.Errorf("milestones %+v", s.milestones)
	}
}

func TestBlockedQueueIssueHasOneItem(t *testing.T) {
	blocked := func(f func(*aiv1.ProblemStatus)) []aiv1.AgentTask {
		tasks := heldQueue(f)
		tasks[0].Status.Autopilot.Items[0].Hold = nil
		tasks[0].Status.Problems[0].Kind = "blocked"
		tasks[1].Status.Phase = aiv1.TaskPhaseBlocked
		return tasks
	}
	desk(t, blocked(nil)...).quiet(t, 1)
	if it := desk(t, blocked(handedOver(time.Minute))...).asked(t); it.Hold || it.IssueIID != 12 {
		t.Errorf("item %+v", it)
	}
}

// Without autopilot a milestone's problem, questions and tasks are items at
// once, timed or not.
func TestMilestoneWithoutAutopilotKeepsItsItems(t *testing.T) {
	at := metav1.NewTime(time.Now().Add(time.Hour))
	tasks := timedMilestone(time.Minute, &at)
	tasks[0].Spec.Autopilot, tasks[0].Status.Autopilot = false, nil
	tasks[0].Status.Prompts = []aiv1.Prompt{{ID: "Q3", State: aiv1.PromptOpen, Question: "Split?", PostedAt: ptrAgo(time.Minute), Source: aiv1.PromptSource{Kind: aiv1.PromptAssessment, IssueIID: 7}}}
	tasks = append(tasks, aiv1.AgentTask{Name: "orbit-8", Spec: aiv1.AgentTaskSpec{Type: aiv1.TaskTypeImplement, RunRequest: 1, Issue: &aiv1.IssueRef{IID: 8}},
		Status: aiv1.AgentTaskStatus{Run: aiv1.RunStatus{ObservedRunRequest: 1, LastResult: aiv1.RunResultFailed}}})
	s := desk(t, tasks...)
	var keys []string
	for _, it := range s.inbox.Items {
		keys = append(keys, it.Key)
	}
	slices.Sort(keys)
	if want := []string{"agents/orbit/problem/5/7/open", "agents/orbit/prompt/orbit-7/Q1", "agents/orbit/prompt/orbit-7/Q2", "agents/orbit/task/orbit-8"}; !slices.Equal(keys, want) {
		t.Errorf("keys %q, want %q", keys, want)
	}
	if len(s.inbox.Handling) != 0 || len(s.candidates) != 4 {
		t.Errorf("handling %+v, candidates %+v", s.inbox.Handling, s.candidates)
	}
}
