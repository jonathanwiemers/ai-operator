package runner

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/go-logr/logr"
	"k8s.io/apimachinery/pkg/api/equality"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

func TestRunRecordsReviewFindings(t *testing.T) {
	e := newLimitEnv(t, &scriptedEngine{})
	if !e.step() {
		t.Fatal("the run should happen")
	}
	run := e.task().Status.Run
	at := metav1.Time{Time: e.now}
	// Two reviewers: the first round finds a blocker, the second a nit.
	wantRounds := []aiv1.ReviewRound{{Run: 1, Round: 1, At: at, Blocking: 1, Reviewers: 2}, {Run: 1, Round: 2, At: at, Other: 1, Reviewers: 2}}
	if !equality.Semantic.DeepEqual(run.ReviewRounds, wantRounds) {
		t.Errorf("rounds:\n got %+v\nwant %+v", run.ReviewRounds, wantRounds)
	}
	got := run.ReviewFindings
	for i := range got {
		if !got[i].At.Time.Equal(e.now) {
			t.Errorf("finding %d at %v, want %v", i, got[i].At, e.now)
		}
		got[i].At = metav1.Time{}
	}
	want := []aiv1.ReviewFinding{
		{Run: 1, Round: 1, Reviewer: "bugbot", Severity: "blocker", Blocking: true, Title: "nil deref", File: "paypal.go"},
		{Run: 1, Round: 2, Reviewer: "bugbot", Severity: "nit", Title: "naming", File: "paypal.go"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("findings:\n got %+v\nwant %+v", got, want)
	}
}

// The pod of run 1 was lost after its first round, a clean one.
func TestInterruptedRunNumbersItsRoundsOn(t *testing.T) {
	e := newLimitEnv(t, &scriptedEngine{})
	task := e.task()
	mustUpdateStatus(t, e.k8s, client.ObjectKeyFromObject(&task), func(task *aiv1.AgentTask) {
		task.Status.Run.ActiveRunRequest = 1
		task.Status.Run.ReviewRounds = []aiv1.ReviewRound{{Run: 1, Round: 1, At: metav1.Time{Time: e.now}, Reviewers: 2}}
	})
	e.step()
	if got, want := record(e.task().Status.Run), "1/1; 1/2 nil deref; 1/3 naming"; got != want {
		t.Fatalf("%q, want %q", got, want)
	}
}

func TestReviewFindingsAreSortedAndCut(t *testing.T) {
	got := reviewFindings([]Finding{
		{Severity: "nit", Title: "n1"},
		{Severity: "major", Title: " " + strings.Repeat("ü", 300) + "\n", File: strings.Repeat("f", 400), Line: 7},
		{Severity: strings.Repeat("s", 90), Title: "n2"},
		{Severity: "blocker", Title: "b"},
	}, time.Now())
	if len(got) != 4 || got[0].Severity != "major" || got[1].Title != "b" || got[2].Title != "n1" || got[3].Title != "n2" {
		t.Fatalf("want the blocking ones first, else in order: %+v", got)
	}
	if f := got[0]; !f.Blocking || f.Line != 7 || !strings.HasPrefix(f.Title, "ü") || !strings.HasSuffix(f.Title, "…") ||
		!utf8.ValidString(f.Title) || utf8.RuneCountInString(f.Title) > maxFindingTitle || utf8.RuneCountInString(f.File) != maxFindingFile {
		t.Errorf("title and file should be cut: %+v", f)
	}
	if n := utf8.RuneCountInString(got[3].Severity); n != maxFindingSeverity {
		t.Errorf("severity has %d characters, want %d", n, maxFindingSeverity)
	}
}

// roundEnv is a runner whose status patches fail, or reach the server without
// an answer, as the next entries of outcomes say.
type roundEnv struct {
	*Runner
	outcomes []string
}

func newRoundEnv(t *testing.T, run int32) *roundEnv {
	t.Helper()
	scheme := runtime.NewScheme()
	_ = aiv1.AddToScheme(scheme)
	task := &aiv1.AgentTask{Name: "t", Namespace: "agents"}
	e := &roundEnv{}
	k8s := interceptor.NewClient(fake.NewClientBuilder().WithScheme(scheme).WithObjects(task).WithStatusSubresource(task).Build(), interceptor.Funcs{
		SubResourcePatch: func(ctx context.Context, c client.Client, sub string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
			outcome := "ok"
			if len(e.outcomes) > 0 {
				outcome, e.outcomes = e.outcomes[0], e.outcomes[1:]
			}
			if outcome == "refused" {
				return errors.New("apiserver unavailable")
			}
			if err := c.SubResource(sub).Patch(ctx, obj, patch, opts...); err != nil || outcome == "ok" {
				return err
			}
			return errors.New("the answer was lost")
		},
	})
	e.Runner = &Runner{K8s: k8s, Namespace: "agents", TaskName: "t", Log: logr.Discard()}
	e.startRun(&aiv1.RunStatus{RunCount: run - 1})
	return e
}

func (e *roundEnv) status(t *testing.T) aiv1.RunStatus {
	t.Helper()
	return mustGet[aiv1.AgentTask](t, e.K8s, types.NamespacedName{Namespace: "agents", Name: "t"}).Status.Run
}

// record lists the stored rounds and findings by their round.
func record(st aiv1.RunStatus) string {
	var out []string
	for _, r := range st.ReviewRounds {
		s := fmt.Sprintf("%d/%d", r.Run, r.Round)
		for _, f := range st.ReviewFindings {
			if f.Run == r.Run && f.Round == r.Round {
				s += " " + f.Title
			}
		}
		out = append(out, s)
	}
	return strings.Join(out, "; ")
}

func TestReviewRoundIsWrittenOnceWhenItsPatchFails(t *testing.T) {
	for _, outcome := range []string{"refused", "answer lost"} {
		e, ctx := newRoundEnv(t, 2), context.Background()
		e.outcomes = []string{outcome}
		e.recordRound(ctx, []Finding{{Severity: "major", Title: "first"}}, 1, 0)
		if len(e.pendingRounds) != 1 {
			t.Fatalf("%s: pending %+v, want the round", outcome, e.pendingRounds)
		}
		e.recordRound(ctx, nil, 1, 0)
		e.recordRound(ctx, []Finding{{Severity: "nit", Title: "third"}}, 1, 0)
		if got, want := record(e.status(t)), "2/1 first; 2/2; 2/3 third"; got != want || len(e.pendingRounds) != 0 {
			t.Errorf("%s: %q, want %q; %d pending", outcome, got, want, len(e.pendingRounds))
		}
	}
}

// The runner outlives its runs: each one counts its rounds from 1.
func TestReviewRoundsOfANewRunStartAtOne(t *testing.T) {
	e, ctx := newRoundEnv(t, 2), context.Background()
	e.recordRound(ctx, nil, 1, 0)
	e.recordRound(ctx, nil, 1, 0)
	st := e.status(t)
	st.RunCount = 2 // run 2 ended
	e.startRun(&st)
	e.recordRound(ctx, []Finding{{Severity: "nit", Title: "new"}}, 1, 0)
	if got, want := record(e.status(t)), "3/1 new"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
}

// A run that starts again (its pod was lost, or it was deferred) goes on with
// the next number, also behind a clean round and behind one that no status
// patch could write yet.
func TestReviewRoundsGoOnWhenTheRunStartsAgain(t *testing.T) {
	e, ctx := newRoundEnv(t, 3), context.Background()
	e.recordRound(ctx, []Finding{{Severity: "major", Title: "first"}}, 1, 0)
	e.recordRound(ctx, nil, 1, 0)

	again := func(r *Runner) *Runner {
		st := e.status(t)
		st.RunCount = 2 // the run did not end
		r.startRun(&st)
		return r
	}
	next := again(&Runner{K8s: e.K8s, Namespace: "agents", TaskName: "t", Log: logr.Discard()}) // a new pod
	next.recordRound(ctx, []Finding{{Severity: "major", Title: "third"}}, 1, 0)
	e.outcomes = []string{"refused"}
	next.recordRound(ctx, []Finding{{Severity: "nit", Title: "fourth"}}, 1, 0)
	again(next).recordRound(ctx, []Finding{{Severity: "nit", Title: "fifth"}}, 1, 0)
	if got, want := record(e.status(t)), "3/1 first; 3/2; 3/3 third; 3/4 fourth; 3/5 fifth"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
}
