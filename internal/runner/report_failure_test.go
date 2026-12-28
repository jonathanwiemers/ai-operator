package runner

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab/gitlabfake"
)

// limitedOnce answers the first note and the first label update with a 429,
// as a rate-limited GitLab does, and passes every later call on.
type limitedOnce struct {
	*gitlabfake.Fake
	notes, updates int
}

var errLimited = &gitlab.Error{StatusCode: http.StatusTooManyRequests, Method: "POST", Path: "/notes"}

func (l *limitedOnce) CreateIssueNote(ctx context.Context, project string, iid int64, body string) (*gitlab.Note, error) {
	if l.notes++; l.notes == 1 {
		return nil, errLimited
	}
	return l.Fake.CreateIssueNote(ctx, project, iid, body)
}

func (l *limitedOnce) UpdateIssue(ctx context.Context, project string, iid int64, opts gitlab.UpdateIssueOptions) (*gitlab.Issue, error) {
	if l.updates++; l.updates == 1 {
		return nil, errLimited
	}
	return l.Fake.UpdateIssue(ctx, project, iid, opts)
}

func TestReportFailureRetriesTheNoteAndTheLabelOnA429(t *testing.T) {
	defer gitlab.SetRetryBackoff(time.Millisecond)()
	e := newImplementEnv(t)
	e.configure(t, func(*aiv1.AgentProjectSpec) {}, func(s *aiv1.AgentTaskSpec) { s.Issue.WebURL = issueURL })
	e.gl.SetLabels(42, "agent::working")
	gl := &limitedOnce{Fake: e.gl}
	r := newTestRunner(t, e.tmp, e.k8s, gl, &describingEngine{}, e.task.Name)
	r.run = newRunLog(r.Log, e.task)
	out, task := &Outcome{}, e.task.DeepCopy()
	task.Spec.Issue.WebURL = issueURL
	r.reportFailure(context.Background(), gl, e.k8sProjectSpec(t), task, out, errors.New("engine exploded"), "")
	notes := e.gl.IssueNotes[42]
	if gl.notes != 2 || len(notes) == 0 || !strings.Contains(notes[len(notes)-1].Body, "The agent run failed") {
		t.Fatalf("the failure note is posted on the retry: %d calls, notes %+v", gl.notes, notes)
	}
	if out.NeedsInputURL == "" {
		t.Fatalf("the retried note's URL is recorded: %+v", out)
	}
	if labels := e.gl.Issues[42].Labels; gl.updates != 2 || !slices.Contains(labels, "agent::needs-input") || slices.Contains(labels, "agent::working") {
		t.Fatalf("the label moves on the retry: %d calls, labels %v", gl.updates, labels)
	}
}

func TestReportSpecFailureRetriesTheNoteOnA429(t *testing.T) {
	defer gitlab.SetRetryBackoff(time.Millisecond)()
	e := newImplementEnv(t)
	gl := &limitedOnce{Fake: e.gl}
	r := newTestRunner(t, e.tmp, e.k8s, gl, &describingEngine{}, e.task.Name)
	r.run = newRunLog(r.Log, e.task)
	task := e.task.DeepCopy()
	task.Status.Autopilot = &aiv1.AutopilotStatus{TrackingIssueIID: 42}
	r.reportSpecFailure(context.Background(), gl, e.k8sProjectSpec(t), task, &Outcome{}, errors.New("planner exploded"), "")
	notes := e.gl.IssueNotes[42]
	if gl.notes != 2 || len(notes) == 0 || !strings.Contains(notes[len(notes)-1].Body, "Planning failed") {
		t.Fatalf("the planning failure note is posted on the retry: %d calls, notes %+v", gl.notes, notes)
	}
}

// On autopilot and in the loose issues queue the operator works on a failed
// run, so its comment mentions nobody.
func TestFailureCommentMentionsOnlyWithoutAutopilot(t *testing.T) {
	const human, operator = "waits for you", "the operator works on it"
	for name, scope := range map[string]struct {
		autopilot bool
		milestone *aiv1.MilestoneRef
	}{
		"autopilot": {true, &aiv1.MilestoneRef{IID: 3}},
		"queue":     {true, nil},
		"neither":   {false, nil},
	} {
		for _, tc := range []struct {
			name    string
			block   aiv1.BlockReason
			retried bool
			pings   bool // outside of autopilot
			blocked bool // the comment says who goes on
		}{
			{"failed", "", false, true, false},
			{"retry ahead", aiv1.BlockInfra, false, false, false},
			{"retry failed", aiv1.BlockInfra, true, true, true},
			{"quota", aiv1.BlockQuota, false, true, true},
		} {
			t.Run(name+"/"+tc.name, func(t *testing.T) {
				e := newImplementEnv(t)
				r := newTestRunner(t, e.tmp, e.k8s, e.gl, &describingEngine{}, e.task.Name)
				r.run = newRunLog(r.Log, e.task)
				task := e.task.DeepCopy()
				task.Spec.Owners, task.Spec.Autopilot, task.Spec.Milestone = []string{"alice"}, scope.autopilot, scope.milestone
				if tc.retried {
					task.Spec.Source.InfraRetry = task.Spec.RunRequest
				}
				r.reportFailure(context.Background(), e.gl, e.k8sProjectSpec(t), task, &Outcome{}, errors.New("pod lost"), tc.block)
				notes := e.gl.IssueNotes[42]
				body := notes[len(notes)-1].Body
				if got, want := strings.Contains(body, "cc @alice"), tc.pings && !scope.autopilot; got != want {
					t.Errorf("mention %t, want %t:\n%s", got, want, body)
				}
				if strings.Contains(body, human) != (tc.blocked && !scope.autopilot) || strings.Contains(body, operator) != (tc.blocked && scope.autopilot) {
					t.Errorf("who goes on:\n%s", body)
				}
			})
		}
	}
}
