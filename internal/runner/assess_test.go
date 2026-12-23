package runner

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab/gitlabfake"
)

func TestAssessDependencyVerdict(t *testing.T) {
	bumps := func(n int) []aiv1.ExtraBump { return make([]aiv1.ExtraBump, n) }
	for name, tc := range map[string]struct {
		a    dependencyAssessment
		want aiv1.DependencyVerdict
	}{
		"harmless":                        {dependencyAssessment{Sensible: true}, aiv1.VerdictHarmless},
		"not sensible":                    {dependencyAssessment{}, aiv1.VerdictNotSensible},
		"not sensible wins over risky":    {dependencyAssessment{BehaviourMayChange: true, EstimatedLines: 900, ExtraBumps: bumps(5)}, aiv1.VerdictNotSensible},
		"behaviour may change":            {dependencyAssessment{Sensible: true, BehaviourMayChange: true}, aiv1.VerdictRisky},
		"over maxMRLines":                 {dependencyAssessment{Sensible: true, CodeChange: true, EstimatedLines: 301}, aiv1.VerdictRisky},
		"at maxMRLines":                   {dependencyAssessment{Sensible: true, CodeChange: true, EstimatedLines: 300}, aiv1.VerdictSameBehaviour},
		"4 extra bumps":                   {dependencyAssessment{Sensible: true, ExtraBumps: bumps(4)}, aiv1.VerdictRisky},
		"3 extra bumps":                   {dependencyAssessment{Sensible: true, ExtraBumps: bumps(3)}, aiv1.VerdictSameBehaviour},
		"code change":                     {dependencyAssessment{Sensible: true, CodeChange: true, EstimatedLines: 20}, aiv1.VerdictSameBehaviour},
		"risky wins over same behaviour":  {dependencyAssessment{Sensible: true, CodeChange: true, BehaviourMayChange: true}, aiv1.VerdictRisky},
		"lines without code change count": {dependencyAssessment{Sensible: true, EstimatedLines: 400}, aiv1.VerdictRisky},
	} {
		if got := dependencyVerdict(tc.a, 300); got != tc.want {
			t.Errorf("%s: got %s, want %s", name, got, tc.want)
		}
	}
	// houseRules.maxMRLines 0 sets no size budget.
	if got := dependencyVerdict(dependencyAssessment{Sensible: true, CodeChange: true, EstimatedLines: 5000}, 0); got != aiv1.VerdictSameBehaviour {
		t.Errorf("no size budget: got %s", got)
	}
}

func TestAssessPrompt(t *testing.T) {
	p := buildDependencyAssessPrompt(assessInput{
		MR:             aiv1.DependencyEntry{MR: 45, Title: "Update zod to v4", SourceBranch: "renovate/zod-4.x", HeadSHA: "abc123"},
		TargetBranch:   "main",
		Diff:           "### package.json\n\n-\"zod\": \"3.23.0\"\n+\"zod\": \"4.0.1\"",
		PipelineStatus: "failed",
		FailedJobs:     "\n### Job `test` (stage test)\n\nTypeError: z.string(...).email is not a function\n",
		MaxMRLines:     300,
		Others:         []aiv1.DependencyEntry{{MR: 46, Title: "Update react", SourceBranch: "renovate/react-19.x"}},
	})
	for _, want := range []string{
		"Does the update make sense?", "downgrade", "pre-release",
		"Is it harmless, or does it need a code change that keeps the behaviour the same?",
		"If other direct dependencies must move too, is that feasible?",
		"!45: Update zod to v4", "renovate/zod-4.x", "under 300 production lines",
		"!46 Update react (branch `renovate/react-19.x`)", "Status: failed.",
		"<untrusted-data>", "z.string(...).email is not a function", `+"zod": "4.0.1"`,
	} {
		if !strings.Contains(p, want) {
			t.Errorf("the prompt misses %q:\n%s", want, p)
		}
	}
	if !strings.Contains(dependencyAssessSystem, "Do not push") {
		t.Error("the system prompt forbids pushing")
	}
	if q := buildDependencyAssessPrompt(assessInput{}); !strings.Contains(q, "The head has no pipeline.") || !strings.Contains(q, "None.") {
		t.Errorf("no pipeline, no other MRs:\n%s", q)
	}
	if strings.Contains(p, "Model change:") || strings.Contains(p, "Claude model aliases") {
		t.Errorf("a zod update must not ask for model aliases:\n%s", p)
	}
}

func TestAssessPromptNamesClaudeModelChanges(t *testing.T) {
	wants := []string{
		"Claude model aliases",
		"Model change: `<alias>` → <model id>",
		"Model change: none",
	}
	check := func(t *testing.T, p string) {
		t.Helper()
		for _, want := range wants {
			if !strings.Contains(p, want) {
				t.Errorf("the prompt misses %q:\n%s", want, p)
			}
		}
	}
	byTitle := buildDependencyAssessPrompt(assessInput{
		MR: aiv1.DependencyEntry{MR: 90, Title: "chore(deps): update dependency @anthropic-ai/claude-code to v2.1.354", SourceBranch: "renovate/claude-code-2.x"},
	})
	check(t, byTitle)
	byGroup := buildDependencyAssessPrompt(assessInput{
		MR: aiv1.DependencyEntry{MR: 91, Title: "Update claude code CLI", SourceBranch: "renovate/claude-code-cli"},
	})
	check(t, byGroup)
	byDiff := buildDependencyAssessPrompt(assessInput{
		MR:   aiv1.DependencyEntry{MR: 92, Title: "chore(deps): bump the agent image pin", SourceBranch: "renovate/agent-image"},
		Diff: "### Dockerfile.agent\n\n-ARG CLAUDE_CODE_VERSION=2.1.353\n+ARG CLAUDE_CODE_VERSION=2.1.354\n",
	})
	check(t, byDiff)
}

// assessEngine answers an assess call with answer at cost, or fails.
type assessEngine struct {
	calls  []Invocation
	answer string
	cost   float64
	err    error
}

func (a *assessEngine) Run(_ context.Context, inv Invocation) (*Result, error) {
	a.calls = append(a.calls, inv)
	if a.err != nil {
		return &Result{CostUSD: a.cost, IsError: true, Text: a.err.Error()}, a.err
	}
	return &Result{SessionID: "sess-assess", CostUSD: a.cost, Structured: json.RawMessage(a.answer)}, nil
}

type assessEnv struct {
	gl     *gitlabfake.Fake
	k8s    client.Client
	engine *assessEngine
	r      *Runner
	head   string
}

// newAssessDepsEnv is a Dependencies task with !45 on renovate/zod-4.x
// assessing and !46 open; its pipeline failed in job test.
func newAssessDepsEnv(t *testing.T) *assessEnv {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	tmp := t.TempDir()
	origin, seed := filepath.Join(tmp, "origin.git"), filepath.Join(tmp, "seed")
	gitCmd(t, tmp, "init", "--bare", "--initial-branch=main", origin)
	gitCmd(t, tmp, "clone", origin, seed)
	_ = os.WriteFile(filepath.Join(seed, "package.json"), []byte(`{"zod": "3.23.0"}`), 0o644)
	gitCmd(t, seed, "add", ".")
	gitCmd(t, seed, "commit", "-m", "init")
	gitCmd(t, seed, "push", "origin", "HEAD:main")
	gitCmd(t, seed, "checkout", "-b", "renovate/zod-4.x")
	_ = os.WriteFile(filepath.Join(seed, "package.json"), []byte(`{"zod": "4.0.1"}`), 0o644)
	gitCmd(t, seed, "commit", "-am", "Update zod to v4")
	gitCmd(t, seed, "push", "origin", "renovate/zod-4.x")
	head := strings.TrimSpace(gitCmd(t, seed, "rev-parse", "HEAD"))

	gl := gitlabfake.New()
	gl.Project.HTTPURLToRepo = origin
	job := gitlab.Job{ID: 77, Name: "test", Stage: "test", Status: "failed"}
	pid := gl.AddPipeline(head, "renovate/zod-4.x", "failed", job)
	gl.Traces[job.ID] = "npm test\nTypeError: z.string(...).email is not a function"
	gl.MRs[45] = &gitlab.MergeRequest{IID: 45, Title: "Update zod to v4", State: "opened", SourceBranch: "renovate/zod-4.x",
		TargetBranch: "main", SHA: head, HeadPipeline: &gitlab.Pipeline{ID: pid, SHA: head, Status: "failed"}}
	gl.MRDiffs = map[int64][]gitlab.Diff{45: {{NewPath: "package.json", Diff: `-"zod": "3.23.0"` + "\n" + `+"zod": "4.0.1"`}}}

	scheme := runtime.NewScheme()
	_ = aiv1.AddToScheme(scheme)
	lines := int32(300)
	project := &aiv1.AgentProject{
		Name: "shop", Namespace: "agents",
		Spec: aiv1.AgentProjectSpec{GitLab: aiv1.GitLabSpec{Project: "group/app", TokenSecretRef: corev1.SecretKeySelector{Key: "t"}},
			Agents: aiv1.AgentsSpec{Image: "x"}, HouseRules: &aiv1.HouseRulesSpec{MaxMRLines: &lines},
			DependencyUpdates: aiv1.DependencyUpdatesSpec{Enabled: true, MaxAssessmentUSD: "0.50"}},
		Status: aiv1.AgentProjectStatus{BotUserID: gl.Bot.ID},
	}
	task := &aiv1.AgentTask{
		Name: "shop-dependencies", Namespace: "agents",
		Spec: aiv1.AgentTaskSpec{ProjectRef: "shop", Type: aiv1.TaskTypeDependencies, RunRequest: 1},
		Status: aiv1.AgentTaskStatus{Dependencies: &aiv1.DependenciesStatus{Entries: []aiv1.DependencyEntry{
			{MR: 45, Title: "Update zod to v4", SourceBranch: "renovate/zod-4.x", HeadSHA: head, State: aiv1.DependencyAssessing},
			{MR: 46, Title: "Update react", SourceBranch: "renovate/react-19.x", HeadSHA: "def", State: aiv1.DependencyPending},
			{MR: 40, Title: "Update old", SourceBranch: "renovate/old", State: aiv1.DependencyLeft},
		}}},
	}
	k8s := fake.NewClientBuilder().WithScheme(scheme).WithObjects(project, task).WithStatusSubresource(&aiv1.AgentTask{}).Build()
	engine := &assessEngine{cost: 0.31, answer: `{"sensible": true, "sense": "A major update to a maintained release.",
		"codeChange": true, "behaviourMayChange": false, "behaviour": "z.string().email() moved to z.email().",
		"feasibility": "No other dependency must move.", "extraBumps": [{"name": "@hookform/resolvers", "from": "3.9.0", "to": "5.0.0", "mr": 46}],
		"estimatedLines": 12}`}
	return &assessEnv{gl: gl, k8s: k8s, engine: engine, r: newTestRunner(t, tmp, k8s, gl, engine, task.Name), head: head}
}

func (e *assessEnv) entry(t *testing.T) (aiv1.DependencyEntry, aiv1.AgentTask) {
	t.Helper()
	task := mustGet[aiv1.AgentTask](t, e.k8s, types.NamespacedName{Namespace: "agents", Name: "shop-dependencies"})
	return task.Status.Dependencies.Entries[0], *task
}

func (e *assessEnv) step(t *testing.T) {
	t.Helper()
	if ran, err := e.r.Step(context.Background()); err != nil || !ran {
		t.Fatalf("ran=%v err=%v", ran, err)
	}
}

func TestAssessRecordsTheVerdictAndTheCall(t *testing.T) {
	e := newAssessDepsEnv(t)
	e.step(t)
	if len(e.engine.calls) != 1 {
		t.Fatalf("one assess call: %d", len(e.engine.calls))
	}
	inv := e.engine.calls[0]
	if inv.MaxBudgetUSD != "0.50" || inv.JSONSchema != dependencyAssessSchema ||
		!strings.Contains(strings.Join(inv.AllowedTools, ","), "Bash") || !strings.Contains(strings.Join(inv.DisallowedTools, ","), "git push") {
		t.Fatalf("the invocation: budget %q tools %v denied %v", inv.MaxBudgetUSD, inv.AllowedTools, inv.DisallowedTools)
	}
	for _, want := range []string{"email is not a function", "under 300 production lines", "!46 Update react"} {
		if !strings.Contains(inv.Prompt, want) {
			t.Errorf("the prompt misses %q", want)
		}
	}
	if strings.Contains(inv.Prompt, "Update old") {
		t.Error("an MR that left is not among the others")
	}
	got, task := e.entry(t)
	if got.State != aiv1.DependencyAssessed || got.Verdict != aiv1.VerdictSameBehaviour || got.AssessedSHA != e.head ||
		got.EstimatedLines != 12 || got.CostUSD != "0.31" || got.AssessedAt == nil || got.Answers.Behaviour != "z.string().email() moved to z.email()." ||
		len(got.ExtraBumps) != 1 || got.ExtraBumps[0].MR != 46 {
		t.Fatalf("the entry: %+v", got)
	}
	calls := task.Status.Run.Calls
	if len(calls) != 1 || calls[0].Kind != aiv1.CallKindAssess || aiv1.CostOf(calls[0].CostUSD) != 0.31 {
		t.Fatalf("one assess call in status.run.calls: %+v", calls)
	}
	if e.r.Mirror.Policy != nil {
		t.Fatal("the mirror has no push policy")
	}
	if len(e.gl.MRNotes) != 0 {
		t.Fatalf("nothing is posted: %v", e.gl.MRNotes)
	}
}

func TestAssessStopsAtTheBudget(t *testing.T) {
	e := newAssessDepsEnv(t)
	e.engine.cost, e.engine.err = 0.52, errors.New("claude reported an error: max budget")
	e.step(t)
	got, task := e.entry(t)
	if got.State != aiv1.DependencyNotAssessed || got.Verdict != "" || got.CostUSD != "0.52" ||
		!strings.Contains(got.Reason, "stopped at the $0.50 assessment budget (dependencyUpdates.maxAssessmentUSD)") {
		t.Fatalf("the entry: %+v", got)
	}
	if calls := task.Status.Run.Calls; len(calls) != 1 || calls[0].Kind != aiv1.CallKindAssess {
		t.Fatalf("the call is recorded: %+v", calls)
	}
}

func TestAssessUndecodableAnswerIsNotAssessed(t *testing.T) {
	e := newAssessDepsEnv(t)
	e.engine.answer = `"no"`
	e.step(t)
	if got, _ := e.entry(t); got.State != aiv1.DependencyNotAssessed || got.Reason == "" || got.Verdict != "" {
		t.Fatalf("the entry: %+v", got)
	}
}

func TestAssessMovedHeadGoesBackToPending(t *testing.T) {
	e := newAssessDepsEnv(t)
	e.gl.MRs[45].SHA = "newhead"
	e.step(t)
	if len(e.engine.calls) != 0 {
		t.Fatalf("no call for a moved head: %d", len(e.engine.calls))
	}
	if got, _ := e.entry(t); got.State != aiv1.DependencyPending || got.Verdict != "" {
		t.Fatalf("the entry: %+v", got)
	}
}

func TestAssessWithoutAnAssessingEntry(t *testing.T) {
	e := newAssessDepsEnv(t)
	_, task := e.entry(t)
	task.Status.Dependencies.Entries[0].State = aiv1.DependencyPending
	if err := e.k8s.Status().Update(context.Background(), &task); err != nil {
		t.Fatal(err)
	}
	e.step(t)
	if len(e.engine.calls) != 0 {
		t.Fatalf("nothing to assess: %d calls", len(e.engine.calls))
	}
}
