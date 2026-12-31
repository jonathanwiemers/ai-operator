package runner

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"k8s.io/apimachinery/pkg/types"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab/gitlabfake"
)

func wantChange(t *testing.T, when string, got, want *aiv1.MergeRequestChange) {
	t.Helper()
	if (got == nil) != (want == nil) || got != nil && *got != *want {
		t.Fatalf("%s: change %+v, want %+v", when, got, want)
	}
}

func TestChangeStaysOverRunsThatDoNotDescribe(t *testing.T) {
	engine := &describingEngine{}
	e := newLimitEnv(t, engine)
	want := &aiv1.MergeRequestChange{Why: "w", What: "- steady"}
	run := func(when, content string) {
		t.Helper()
		engine.content = content
		e.requestRun(nil)
		e.step()
		wantChange(t, when, e.task().Status.Run.Change, want)
	}
	e.step()
	wantChange(t, "first run", e.task().Status.Run.Change, want)
	run("same diff", "")
	engine.failWith = errors.New("boom")
	run("failed describer", "package app // 2\n")
	mustUpdate(t, e.k8s, types.NamespacedName{Namespace: "agents", Name: "shop"}, func(p *aiv1.AgentProject) { p.Spec.Agents.Describe.Disabled = true })
	run("describer disabled", "package app // 3\n")
}

func TestChangeIsNotStoredWhenGitLabRefusesTheDescription(t *testing.T) {
	engine := &describingEngine{}
	e := newLimitEnv(t, engine)
	engine.onDescribe = func() {
		e.gl.MRUpdateErrors = map[int64]error{1: &gitlab.Error{StatusCode: 403, Method: "PUT", Path: "mr"}}
	}
	e.step()
	if engine.describes != 1 {
		t.Fatalf("%d describer calls, want 1", engine.describes)
	}
	wantChange(t, "refused", e.task().Status.Run.Change, nil)
}

// reportFails is a GitLab that answers the run's report with 503 once.
type reportFails struct {
	*gitlabfake.Fake
	failed bool
}

func (g *reportFails) CreateMergeRequestNote(ctx context.Context, project string, iid int64, body string) (*gitlab.Note, error) {
	if strings.HasPrefix(body, "🤖 ") && !g.failed {
		g.failed = true
		return nil, &gitlab.Error{StatusCode: 503, Method: "POST", Path: "notes"}
	}
	return g.Fake.CreateMergeRequestNote(ctx, project, iid, body)
}

// A run put off after it described ends without its final status patch, and
// the next one does not describe the same diff again.
func TestChangeIsStoredByTheRunAfterADeferral(t *testing.T) {
	engine := &describingEngine{}
	e := newLimitEnv(t, engine)
	gl := &reportFails{Fake: e.gl}
	e.r.NewGitLab = func(string, string) gitlab.API { return gl }
	if e.step() || !gl.failed || e.task().Status.Run.LastResult != aiv1.RunResultDeferred {
		t.Fatalf("the run should be put off by its report: %+v", e.task().Status.Run)
	}
	e.now = e.now.Add(24 * time.Hour)
	if !e.step() || engine.describes != 1 {
		t.Fatalf("the next run should end without describing again, %d calls", engine.describes)
	}
	wantChange(t, "after the deferral", e.task().Status.Run.Change, &aiv1.MergeRequestChange{Why: "w", What: "- steady"})
}

func TestChangeStaysInsideTheSchemasBounds(t *testing.T) {
	engine := &describingEngine{what: "\n" + strings.Repeat("ü", 3000)}
	e := newLimitEnv(t, engine)
	e.step()
	c := e.task().Status.Run.Change
	if c == nil {
		t.Fatal("no change stored")
	}
	if n := utf8.RuneCountInString(c.What); n > aiv1.MaxChangeWhat || !strings.HasPrefix(c.What, "ü") || !strings.HasSuffix(c.What, "…") || !utf8.ValidString(c.What) {
		t.Errorf("what has %d characters", n)
	}
}

// homeUndescribed fails the describer of the home merge request only.
type homeUndescribed struct{ companionEngine }

func (h *homeUndescribed) Run(ctx context.Context, inv Invocation) (*Result, error) {
	if inv.JSONSchema == describeSchema && !strings.Contains(inv.Prompt, "Describe the companion merge request") {
		return nil, errors.New("boom")
	}
	return h.companionEngine.Run(ctx, inv)
}

func TestCompanionDescriptionIsNoChange(t *testing.T) {
	e := newCompanionEnv(t)
	_, companion := e.companionRunner(t, companionEdits())
	engine := &homeUndescribed{companionEngine{dir: companion.dir, edit: companion.edit}}
	r := newTestRunner(t, e.tmp, e.k8s, e.gl, engine, e.task.Name)
	r.CompanionToken = "companion-token"
	if ran, err := r.Step(context.Background()); err != nil || !ran {
		t.Fatalf("ran=%v err=%v", ran, err)
	}
	if body, _ := managedDescription(e.infra().MRs[1].Description); !strings.Contains(body, "PayPal button") {
		t.Fatalf("the companion should be described:\n%s", body)
	}
	wantChange(t, "companion only", e.taskStatus(t).Change, nil)
}
