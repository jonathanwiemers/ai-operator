package controller

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-logr/logr"
	"k8s.io/utils/clock"
	ctrl "sigs.k8s.io/controller-runtime"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/history"
	"github.com/jonathanwiemers/ai-operator/internal/problem"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/research/storetest"
)

// recordCases keeps the newest list of open cases the polls of e record.
func recordCases(e *projectEnv) *store.CaseSet {
	set := &store.CaseSet{}
	e.r.recordCases = func(s store.CaseSet) { *set = s }
	return set
}

// caseLines are set's cases as "milestone|queue/issue kind", sorted.
func caseLines(set *store.CaseSet) string {
	var out []string
	for _, c := range set.Open {
		where := fmt.Sprint(c.MilestoneIID)
		if c.Queue {
			where = "queue"
		}
		out = append(out, fmt.Sprintf("%s/%d %s", where, c.IssueIID, c.Kind))
	}
	slices.Sort(out)
	return strings.Join(out, ", ")
}

func wantCases(t *testing.T, what string, set *store.CaseSet, want string) {
	t.Helper()
	if got := caseLines(set); got != want {
		t.Fatalf("%s: cases %q, want %q", what, got, want)
	}
}

// wantRedCase checks the one case of set, a red CI held at since.
func wantRedCase(t *testing.T, set *store.CaseSet, key string, since time.Time) {
	t.Helper()
	c := set.Open[0]
	if set.Project != (store.ProjectKey{Namespace: ns, Name: "shop"}) || set.At.IsZero() || !c.OpenedAt.Equal(since) ||
		c.Key != fmt.Sprintf("case/%s/shop/%s/ciRed/%d", ns, key, since.Unix()) || !strings.HasPrefix(c.Cause, "held (ciRed): CI of !") ||
		!slices.Equal(c.FailedJobs, []string{"test"}) || c.Fingerprint != problem.Fingerprint("ciRed", []string{"test"}, c.Cause) {
		t.Fatalf("case of a red CI held since %v: %+v", since, set)
	}
}

func TestCasesHeldIssueOfAMilestone(t *testing.T) {
	e := newParallelEnv(t, 2, false)
	set := recordCases(e)
	e.reconcile()
	e.reconcile()
	wantCases(t, "nothing held", set, "")
	e.redRun(1, "sha-1")
	e.reconcile()
	wantCases(t, "#1 held", set, "3/1 ciRed")
	wantRedCase(t, set, "3/1", e.wantHeld("#1", 1, aiv1.PauseCIRed).Since.Time)

	// The same state is the same list, but for its times.
	before := *set
	e.reconcile()
	set.Open[0].TriedUntil = before.Open[0].TriedUntil
	if !reflect.DeepEqual(set.Open, before.Open) || !slices.Equal(set.Merged, before.Merged) {
		t.Fatalf("an unchanged poll changed the list:\n%+v\n%+v", before, *set)
	}

	e.mergeItem(2)
	e.reconcile()
	wantCases(t, "#2 merged", set, "3/1 ciRed")
	if !slices.Equal(set.Merged, []int64{2}) {
		t.Fatalf("merged %v, want #2", set.Merged)
	}
	e.finishRun(1, "sha-1b", nil) // a later green run ends the hold
	e.reconcile()
	wantCases(t, "the hold ended", set, "")
}

func TestCasesHeldIssueOfTheLooseQueue(t *testing.T) {
	e, _ := newLooseRunEnv(t, 2)
	set := recordCases(e)
	e.reconcile()
	e.redRun(350, "sha-350")
	e.reconcile()
	wantCases(t, "#350 held", set, "queue/350 ciRed")
	wantRedCase(t, set, "queue/350", e.looseItem(350).Hold.Since.Time)
	e.mergeLoose(421)
	e.reconcile()
	if !slices.Equal(set.Merged, []int64{421}) {
		t.Fatalf("merged %v, want #421", set.Merged)
	}
}

func TestCasesMilestonePause(t *testing.T) {
	e := newParallelEnv(t, 2, false)
	set := recordCases(e)
	e.reconcile()
	e.reconcile()
	e.gl.AddNote(e.autopilot().TrackingIssueIID, gitlab.User{ID: 1, Username: "jonathan"}, "/agent pause")
	e.reconcile()
	wantCases(t, "paused", set, "3/0 owner")
	if c, at := set.Open[0], e.autopilot().PausedAt; at == nil || !c.OpenedAt.Equal(at.Time) || !strings.HasPrefix(c.Cause, "paused (owner): ") {
		t.Fatalf("the pause's case: %+v, paused at %v", c, at)
	}
}

func TestCasesAgentQuestions(t *testing.T) {
	e := newAnswerEnv(t)
	set := recordCases(e)
	e.askQuestions(1, 1)
	e.reconcile()
	wantCases(t, "two questions are one case", set, "3/1 needsInput")
	if c, p := set.Open[0], e.task(e.taskOf(1)).Status.Prompts[0]; !c.OpenedAt.Equal(p.PostedAt.Time) || !strings.HasPrefix(c.Cause, "question: ") {
		t.Fatalf("the question's case: %+v", c)
	}
	e.implCommand(401, "alice@example.com", answerBody("Q1", "A"))
	wantCases(t, "one question is still open", set, "3/1 needsInput")
	e.implCommand(402, "alice@example.com", `{"cmd":"answer","prompt":"Q2","text":"No."}`)
	wantCases(t, "answered", set, "")
}

func TestCasesAgentQuestionWithoutAMilestone(t *testing.T) {
	e := newProjectEnv(t)
	set := recordCases(e)
	e.gl.AddIssue(42, "Add PayPal button", "agent::ready")
	e.reconcile()
	e.askQuestions(42, 1)
	e.reconcile()
	wantCases(t, "asked", set, "0/42 needsInput")

	impl := e.task(e.taskOf(42))
	impl.Spec.RunRequest++ // a newer run supersedes the questions
	if err := e.c.Update(e.ctx, impl); err != nil {
		t.Fatal(err)
	}
	e.reconcile()
	wantCases(t, "superseded", set, "")
}

// A hold that comes back within 24 hours reopens its case in the store.
func TestCasesReopenInTheStore(t *testing.T) {
	s := storetest.New(t)
	e := newParallelEnv(t, 2, false)
	e.r.recordCases = func(set store.CaseSet) {
		if err := s.SyncCases(t.Context(), set); err != nil {
			t.Error(err)
		}
	}
	e.reconcile()
	e.reconcile()
	want := func(what, want string) {
		t.Helper()
		got := storetest.Rows(t, `SELECT milestone_iid::text, issue_iid::text, kind, (closed_at IS NULL)::text, (reopened_at IS NOT NULL)::text FROM pilot_cases`)
		if fmt.Sprint(got) != want {
			t.Fatalf("%s: %v, want %s", what, got, want)
		}
	}
	e.redRun(1, "sha-1")
	e.reconcile()
	want("held", "[[3 1 ciRed true false]]")
	e.patchStatus(e.taskOf(1), func(s *aiv1.AgentTaskStatus) { s.CI = &aiv1.CIStatus{SHA: "sha-1", State: aiv1.CIStatePending} })
	e.gl.AddNote(e.autopilot().TrackingIssueIID, gitlab.User{ID: 1, Username: "jonathan"}, "/agent resume")
	e.reconcile()
	want("the hold ended", "[[3 1 ciRed false false]]")
	e.redRun(1, "sha-1c")
	e.reconcile()
	want("held again", "[[3 1 ciRed true true]]")
}

// A poll that could not list the milestones records no list: every case
// would close. Without a database there is no recorder.
func TestCasesNotRecorded(t *testing.T) {
	e := newProjectEnv(t)
	if e.r.caseRecorder() != nil {
		t.Fatal("a case recorder without a database")
	}
	e.reconcile() // runs without one
	e.r.recordCases = func(set store.CaseSet) { t.Errorf("recorded %+v", set) }
	e.gl.ListMilestonesError = errors.New("GitLab is down")
	_, _ = e.r.Reconcile(e.ctx, ctrl.Request{Namespace: ns, Name: "shop"})

	e.r.recordCases = nil
	e.r.History = history.NewRecorder(nil, time.Hour, clock.RealClock{}, logr.Discard())
	if e.r.caseRecorder() == nil {
		t.Fatal("no case recorder with a database")
	}
}
