package store_test

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/history"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/research/storetest"
)

var lessonShop = store.ProjectKey{Namespace: "agents", Name: "shop"}

// lessonRows returns the shop's evidence of a kind since a time, read as the
// reader role, with times in UTC.
func lessonRows(t *testing.T, owner *store.Store, kind string, since time.Time) []store.LessonRow {
	t.Helper()
	all, err := asReader(t, owner).LessonEvidence(t.Context(), lessonShop, since)
	if err != nil {
		t.Fatal(err)
	}
	out := []store.LessonRow{}
	for _, r := range all {
		if r.Kind == kind {
			r.At = r.At.UTC()
			out = append(out, r)
		}
	}
	return out
}

func checkLessons(t *testing.T, got, want []store.LessonRow) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("rows =\n%+v\nwant\n%+v", got, want)
	}
}

func insertLessonEvents(t *testing.T, s *store.Store, events ...store.Event) {
	t.Helper()
	for i := range events {
		e := &events[i]
		if e.Namespace == "" {
			e.Namespace = "agents"
		}
		if e.Project == "" {
			e.Project = "shop"
		}
		if e.ExpiresAt.IsZero() {
			e.ExpiresAt = time.Now().Add(time.Hour)
		}
	}
	if _, err := s.InsertEvents(t.Context(), events); err != nil {
		t.Fatal(err)
	}
}

func TestLessonFindings(t *testing.T) {
	s := storetest.New(t)
	now := time.Now().UTC().Truncate(time.Second)
	since, exp := now.Add(-90*24*time.Hour), now.Add(time.Hour)
	at := func(h int) time.Time { return now.Add(time.Duration(h-100) * time.Hour) }
	rows := []store.Finding{
		{At: at(1), Title: "missing test", MilestoneIID: 3, IssueIID: 31, Blocking: true},
		{At: at(2), Title: "Missing test", MilestoneIID: 1, IssueIID: 11},
		{At: at(3), Title: " Missing Test ", MilestoneIID: 1, IssueIID: 11, Blocking: true},
		// Without a milestone or issue: it counts, but adds neither.
		{At: at(2), Title: "Missing test"},
		{At: at(4), Title: "Typo", MilestoneIID: 2, IssueIID: 21},
		// Left out: no title, too old, expired, other projects.
		{At: at(4), MilestoneIID: 9},
		{At: since.Add(-time.Second), Title: "Typo", MilestoneIID: 9},
		{At: at(4), Title: "Typo", MilestoneIID: 9, ExpiresAt: now.Add(-time.Hour)},
		{At: at(4), Title: "Typo", MilestoneIID: 9, Project: "billing"},
		{At: at(4), Title: "Typo", MilestoneIID: 9, Namespace: "other"},
	}
	for i := range rows {
		f := &rows[i]
		f.Key, f.Task, f.Run = fmt.Sprintf("f/%d", i), "t", 1
		if f.Namespace == "" {
			f.Namespace = "agents"
		}
		if f.Project == "" {
			f.Project = "shop"
		}
		if f.ExpiresAt.IsZero() {
			f.ExpiresAt = exp
		}
	}
	if _, err := s.InsertFindings(t.Context(), rows); err != nil {
		t.Fatal(err)
	}
	checkLessons(t, lessonRows(t, s, store.LessonFinding, since), []store.LessonRow{
		{Kind: "finding", Text: "Typo", Count: 1, Milestones: []int64{2}, Issues: []int64{21}, At: at(4)},
		{Kind: "finding", Text: "Missing Test", Count: 4, Blocking: 2, Milestones: []int64{1, 3}, Issues: []int64{11, 31}, At: at(3)},
	})
}

// TestLessonPrompts writes the prompts' events with the history's differ, so
// it breaks when their keys or summaries change.
func TestLessonPrompts(t *testing.T) {
	s := storetest.New(t)
	now := time.Now().UTC().Truncate(time.Second)
	since := now.Add(-90 * 24 * time.Hour)
	at := func(h int) time.Time { return now.Add(time.Duration(h-100) * time.Hour) }
	options := []aiv1.PromptOption{{ID: "A", Label: "Keep it"}, {ID: "B", Label: "Drop it"}}
	prompt := func(id string, kind aiv1.PromptKind, issue int64, question string, posted time.Time) aiv1.Prompt {
		p := metav1.NewTime(posted)
		return aiv1.Prompt{ID: id, State: aiv1.PromptOpen, Question: question, Options: options, PostedAt: &p,
			Source: aiv1.PromptSource{Kind: kind, IssueIID: issue}}
	}
	end := func(p aiv1.Prompt, state aiv1.PromptState, option string) aiv1.Prompt {
		p.State = state
		if state == aiv1.PromptAnswered {
			p.Answer = &aiv1.PromptAnswer{OptionID: option, By: "alice", At: metav1.NewTime(now)}
		} else {
			c := metav1.NewTime(now)
			p.ClosedAt = &c
		}
		return p
	}
	posted := []aiv1.Prompt{
		prompt("Q1", aiv1.PromptNeedsInput, 11, "Too old?", since.Add(-time.Second)),
		prompt("Q2", aiv1.PromptNeedsInput, 11, "Q9 posted: which\nstore?", at(2)),
		prompt("Q3", aiv1.PromptNeedsInput, 12, "What name?", at(3)),
		prompt("Q4", aiv1.PromptNeedsInput, 13, "Still open?", at(4)),
		prompt("Q5", aiv1.PromptNeedsInput, 0, "Answered elsewhere?", at(5)),
		prompt("Q6", aiv1.PromptRevisit, 14, "Revisit D14-1?", at(6)),
		prompt("Q7", aiv1.PromptRevisit, 14, "Revisit D14-2?", at(7)),
		prompt("Q8", aiv1.PromptBudget, 14, "Raise the budget?", at(8)),
	}
	ended := []aiv1.Prompt{
		end(posted[0], aiv1.PromptAnswered, "A"), end(posted[1], aiv1.PromptAnswered, "B"),
		end(posted[2], aiv1.PromptAnswered, ""), posted[3], end(posted[4], aiv1.PromptSuperseded, ""),
		end(posted[5], aiv1.PromptAnswered, "A"), end(posted[6], aiv1.PromptSuperseded, ""), posted[7],
	}
	for _, project := range []string{"shop", "billing"} {
		task := func(version string, prompts []aiv1.Prompt) *aiv1.AgentTask {
			return &aiv1.AgentTask{
				ObjectMeta: metav1.ObjectMeta{Name: "spec", Namespace: "agents", UID: types.UID("u-" + project), ResourceVersion: version},
				Spec:       aiv1.AgentTaskSpec{ProjectRef: project, Milestone: &aiv1.MilestoneRef{IID: 5}},
				Status:     aiv1.AgentTaskStatus{Prompts: prompts},
			}
		}
		d := history.NewDiffer()
		insertLessonEvents(t, s, d.Update(task("1", nil), task("2", posted), now)...)
		insertLessonEvents(t, s, d.Update(task("2", posted), task("3", ended), now)...)
	}

	row := func(kind, text, state, answer string, issues []int64, at time.Time) store.LessonRow {
		return store.LessonRow{Kind: kind, Text: text, State: state, Answer: answer, Count: 1, Milestones: []int64{5}, Issues: issues, At: at}
	}
	checkLessons(t, lessonRows(t, s, store.LessonQuestion, since), []store.LessonRow{
		row("question", "Answered elsewhere?", "superseded", "", []int64{}, at(5)),
		row("question", "Still open?", "open", "", []int64{13}, at(4)),
		row("question", "What name?", "answered", "", []int64{12}, at(3)),
		row("question", "Q9 posted: which\nstore?", "answered", "Drop it", []int64{11}, at(2)),
	})
	checkLessons(t, lessonRows(t, s, store.LessonRevisit, since), []store.LessonRow{
		row("revisit", "Revisit D14-2?", "superseded", "", []int64{14}, at(7)),
		row("revisit", "Revisit D14-1?", "answered", "Keep it", []int64{14}, at(6)),
	})
}

func TestLessonProblems(t *testing.T) {
	s := storetest.New(t)
	now := time.Now().UTC().Truncate(time.Second)
	since := now.Add(-90 * 24 * time.Hour)
	at := func(h int) time.Time { return now.Add(time.Duration(h-100) * time.Hour) }
	ev := func(kind string, milestone, issue int64, at time.Time, project, cause string) store.Event {
		return store.Event{Key: fmt.Sprintf("p/%s/%s/%d/%d/%d", project, kind, milestone, issue, at.Unix()), Kind: kind, At: at,
			Project: project, MilestoneIID: milestone, IssueIID: issue, Data: map[string]any{"cause": cause}}
	}
	insertLessonEvents(t, s,
		ev(store.KindProblemOpened, 1, 11, at(1), "shop", "held (ci): red"),
		// Back within a day: the same problem, last seen at 3.
		ev(store.KindProblemResolved, 1, 11, at(2), "shop", ""),
		ev(store.KindProblemOpened, 1, 11, at(3), "shop", "held (ci): red"),
		// The milestone itself has no issue.
		ev(store.KindProblemOpened, 2, 0, at(2), "shop", "Held (CI): red"),
		ev(store.KindProblemOpened, 2, 22, at(4), "shop", "needs attention"),
		// Left out: without a cause, too old, another project.
		ev(store.KindProblemOpened, 9, 91, at(4), "shop", ""),
		ev(store.KindProblemOpened, 9, 92, since.Add(-time.Second), "shop", "needs attention"),
		ev(store.KindProblemOpened, 9, 93, at(4), "billing", "needs attention"))
	checkLessons(t, lessonRows(t, s, store.LessonProblem, since), []store.LessonRow{
		{Kind: "problem", Text: "needs attention", Count: 1, Milestones: []int64{2}, Issues: []int64{22}, At: at(4)},
		{Kind: "problem", Text: "held (ci): red", Count: 2, Milestones: []int64{1, 2}, Issues: []int64{11}, At: at(3)},
	})
}

func TestLessonCIJobs(t *testing.T) {
	s := storetest.New(t)
	now := time.Now().UTC().Truncate(time.Second)
	since := now.Add(-90 * 24 * time.Hour)
	at := func(h int) time.Time { return now.Add(time.Duration(h-100) * time.Hour) }
	ev := func(task string, pipeline int, state string, milestone, issue int64, at time.Time, jobs any) store.Event {
		return store.Event{Key: fmt.Sprintf("task/%s/ci/%d/%s", task, pipeline, state), Kind: "ci", At: at,
			MilestoneIID: milestone, IssueIID: issue, Data: map[string]any{"state": state, "failedJobs": jobs}}
	}
	expired := ev("a", 6, "Failed", 9, 91, at(6), []string{"test"})
	expired.ExpiresAt = now.Add(-time.Hour)
	other := ev("b", 7, "Failed", 9, 92, at(6), []string{"test"})
	other.Project = "billing"
	insertLessonEvents(t, s,
		// One pipeline in two states counts once.
		ev("a", 1, "Fixing", 1, 11, at(1), []string{"test", "lint"}),
		ev("a", 1, "Failed", 1, 11, at(2), []string{"test", "lint"}),
		ev("a", 2, "Failed", 1, 11, at(3), []string{"test"}),
		ev("c", 3, "Failed", 2, 21, at(4), []string{"test"}),
		// A loose issue has no milestone.
		ev("d", 4, "Failed", 0, 41, at(5), []string{"test"}),
		// Left out: the target branch's failure, a pass, no list, too old,
		// expired, another project.
		ev("a", 5, "BaseFailing", 9, 93, at(6), []string{"test"}),
		ev("a", 8, "Success", 9, 94, at(6), nil),
		ev("a", 9, "Failed", 9, 95, at(6), "test"),
		ev("a", 10, "Failed", 9, 96, since.Add(-time.Second), []string{"test"}),
		expired, other)
	checkLessons(t, lessonRows(t, s, store.LessonCIJob, since), []store.LessonRow{
		{Kind: "ciJob", Text: "test", Count: 4, Milestones: []int64{1, 2}, Issues: []int64{11, 21, 41}, At: at(5)},
		{Kind: "ciJob", Text: "lint", Count: 1, Milestones: []int64{1}, Issues: []int64{11}, At: at(2)},
	})
}

func TestLessonFollowUps(t *testing.T) {
	s := storetest.New(t)
	now := time.Now().UTC().Truncate(time.Second)
	since := now.Add(-90 * 24 * time.Hour)
	at := func(h int) time.Time { return now.Add(time.Duration(h-100) * time.Hour) }
	save := func(p store.ProjectKey, iid int64, posted, done, expires time.Time, fs ...store.FollowUpSnapshot) {
		t.Helper()
		m := store.MilestoneSnapshot{Project: p, IID: iid, State: "closed", RetroPostedAt: posted, DoneAt: done, FollowUps: fs}
		if _, err := s.SaveMilestone(t.Context(), m, expires); err != nil {
			t.Fatal(err)
		}
	}
	exp := now.Add(time.Hour)
	left := store.FollowUpSnapshot{Number: 1, Title: "Left out", State: store.FollowUpOpen}
	save(lessonShop, 1, at(1), at(0), exp,
		store.FollowUpSnapshot{Number: 1, Title: "Split the parser", State: store.FollowUpOpen},
		store.FollowUpSnapshot{Number: 2, Title: "Cache the build", State: store.FollowUpIssue, TargetIID: 77})
	// Without the retrospective's time, the milestone's end counts. The
	// target is a milestone here, not an issue.
	save(lessonShop, 2, time.Time{}, at(2), exp,
		store.FollowUpSnapshot{Number: 1, Title: "Drop v1", State: store.FollowUpMilestone, TargetIID: 3})
	save(lessonShop, 8, since.Add(-time.Second), at(3), exp, left)
	save(lessonShop, 9, at(3), at(3), now.Add(-time.Hour), left)
	save(store.ProjectKey{Namespace: "agents", Name: "billing"}, 1, at(3), at(3), exp, left)
	row := func(text, state string, milestone int64, issues []int64, at time.Time) store.LessonRow {
		return store.LessonRow{Kind: "followUp", Text: text, State: state, Count: 1, Milestones: []int64{milestone}, Issues: issues, At: at}
	}
	checkLessons(t, lessonRows(t, s, store.LessonFollowUp, since), []store.LessonRow{
		row("Drop v1", "milestone", 2, []int64{}, at(2)),
		row("Split the parser", "open", 1, []int64{}, at(1)),
		row("Cache the build", "issue", 1, []int64{77}, at(1)),
	})
}

// TestLessonEvidenceUsesIndexes: no statement scans its whole table. On an empty
// one the indexes of history_events by project and by kind cost the same.
func TestLessonEvidenceUsesIndexes(t *testing.T) {
	owner := storetest.New(t)
	sqls, args := store.LessonQueries(lessonShop, time.Now().Add(-90*24*time.Hour))
	want := []string{"review_findings_project_at_idx", "history_events_", "history_events_",
		"desk_problems_milestone_idx", "history_events_", "desk_follow_ups_pkey"}
	if len(sqls) != len(want) {
		t.Fatalf("%d statements, want %d", len(sqls), len(want))
	}
	for i, sql := range sqls {
		assertUsesIndex(t, owner.Pool(), sql, args[i], want[i])
	}
}
