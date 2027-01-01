package runner

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-logr/logr/funcr"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab/gitlabfake"
)

// webJSON is the web subagent's --agents entry without a model.
func webJSON(t *testing.T, model string) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"web": agentEntry((&aiv1.WebResearch{Model: model}).Subagent())})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func agentEntry(s aiv1.Subagent) map[string]any {
	m := map[string]any{"description": s.Description, "prompt": s.Prompt, "tools": s.Tools}
	if s.Model != "" {
		m["model"] = s.Model
	}
	return m
}

// argValue is the value after flag in args, "" without the flag.
func argValue(args []string, flag string) string {
	i := slices.Index(args, flag)
	if i < 0 || i+1 >= len(args) {
		return ""
	}
	return args[i+1]
}

func TestApplyWebResearchNilIsUnchanged(t *testing.T) {
	inv := Invocation{SystemPrompt: "sys", AllowedTools: []string{"Read"}, Agents: scoutJSON}
	got, err := applyWebResearch(nil, scout(), inv)
	if err != nil || got.SystemPrompt != "sys" || got.Agents != scoutJSON || !slices.Equal(got.AllowedTools, []string{"Read"}) {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestApplyWebResearch(t *testing.T) {
	tools := []string{"Read", "WebFetch", "Grep"}
	got, err := applyWebResearch(&aiv1.WebResearch{Model: "haiku"}, scout(), Invocation{SystemPrompt: "sys", AllowedTools: tools})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"Read", "WebFetch", "Grep", "WebSearch"}; !slices.Equal(got.AllowedTools, want) {
		t.Errorf("tools %v, want %v", got.AllowedTools, want)
	}
	if !slices.Equal(tools, []string{"Read", "WebFetch", "Grep"}) {
		t.Errorf("the input slice changed: %v", tools)
	}
	if got.SystemPrompt != "sys\n\n"+webResearchNote {
		t.Errorf("system prompt %q", got.SystemPrompt)
	}
	want := `{"scout":` + strings.TrimSuffix(strings.TrimPrefix(scoutJSON, `{"scout":`), "}") + "," + strings.TrimPrefix(webJSON(t, "haiku"), "{")
	if got.Agents != want {
		t.Errorf("agents\n%s\nwant\n%s", got.Agents, want)
	}
}

func TestApplyWebResearchKeepsASharedSliceIntact(t *testing.T) {
	// A full backing array must not be written past its length either.
	shared := make([]string, 1, 4)
	shared[0] = "Read"
	a, _ := applyWebResearch(&aiv1.WebResearch{}, nil, Invocation{AllowedTools: shared})
	b := append(shared, "Edit")
	if !slices.Equal(a.AllowedTools, []string{"Read", "WebSearch", "WebFetch"}) || !slices.Equal(b, []string{"Read", "Edit"}) {
		t.Fatalf("a %v, b %v", a.AllowedTools, b)
	}
}

func TestApplyWebResearchReplacesASameNamedSubagent(t *testing.T) {
	own := []aiv1.Subagent{{Name: "web", Description: "mine", Prompt: "anything", Tools: []string{"Bash"}}}
	got, err := applyWebResearch(&aiv1.WebResearch{}, own, Invocation{})
	if err != nil || got.Agents != webJSON(t, "") {
		t.Fatalf("agents %q, %v", got.Agents, err)
	}
}

// webPlanEngine answers every planner call with a one-item plan.
type webPlanEngine struct {
	mu    sync.Mutex
	calls []Invocation
}

func (p *webPlanEngine) Run(_ context.Context, inv Invocation) (*Result, error) {
	p.mu.Lock()
	p.calls = append(p.calls, inv)
	p.mu.Unlock()
	b, _ := json.Marshal(SpecPlan{Issues: []PlannedItem{{Key: "code", Title: "The feature", Description: "Code."}}})
	return &Result{SessionID: "sess-spec", Structured: b}, nil
}

// runWebSpec runs a spec task with the given agents and project status and
// returns the planner's call and the runner's log lines.
func runWebSpec(t *testing.T, agents aiv1.AgentsSpec, status aiv1.AgentProjectStatus) (Invocation, *logLines) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	tmp := t.TempDir()
	origin := filepath.Join(tmp, "origin.git")
	seed := filepath.Join(tmp, "seed")
	gitCmd(t, tmp, "init", "--bare", "--initial-branch=main", origin)
	gitCmd(t, tmp, "clone", origin, seed)
	_ = os.WriteFile(filepath.Join(seed, "README.md"), []byte("app\n"), 0o644)
	gitCmd(t, seed, "add", ".")
	gitCmd(t, seed, "commit", "-m", "init")
	gitCmd(t, seed, "push", "origin", "HEAD:main")

	home := gitlabfake.New()
	home.Project.HTTPURLToRepo = origin
	home.Milestones = []gitlab.Milestone{{ID: 11, IID: 3, Title: "Look it up", Description: "/agent spec\nBuild it."}}
	scheme := runtime.NewScheme()
	_ = aiv1.AddToScheme(scheme)
	project := &aiv1.AgentProject{
		Name: "shop", Namespace: "agents",
		Spec:   aiv1.AgentProjectSpec{GitLab: aiv1.GitLabSpec{Project: "group/app"}, Agents: agents},
		Status: status,
	}
	task := &aiv1.AgentTask{
		Name: "shop-spec-m3-look-it-up", Namespace: "agents",
		Spec: aiv1.AgentTaskSpec{ProjectRef: "shop", Type: aiv1.TaskTypeSpec, RunRequest: 1,
			Milestone: &aiv1.MilestoneRef{ID: 11, IID: 3, Title: "Look it up"}},
	}
	k8s := fake.NewClientBuilder().WithScheme(scheme).WithObjects(project, task).
		WithStatusSubresource(&aiv1.AgentTask{}).Build()
	engine := &webPlanEngine{}
	r := newTestRunner(t, tmp, k8s, gitlabfake.NewProjects(home), engine, task.Name)
	logs := &logLines{}
	r.Log = funcr.New(func(_, args string) {
		logs.mu.Lock()
		logs.lines = append(logs.lines, args)
		logs.mu.Unlock()
	}, funcr.Options{})
	if ran, err := r.Step(context.Background()); err != nil || !ran {
		t.Fatalf("ran=%v err=%v", ran, err)
	}
	if len(engine.calls) != 1 {
		t.Fatalf("planner calls: %d", len(engine.calls))
	}
	return engine.calls[0], logs
}

func specAgents(role aiv1.RoleSpec, wr *aiv1.WebResearch) aiv1.AgentsSpec {
	return aiv1.AgentsSpec{Image: "x", Spec: aiv1.SpecRoleSpec{RoleSpec: role, WebResearch: wr}}
}

func TestSpecRunWithWebResearch(t *testing.T) {
	claude := aiv1.RoleSpec{Engine: aiv1.EngineClaude, Model: "claude-opus-5-5"}
	withScout := claude
	withScout.Subagents = scout()
	withTools := claude
	withTools.AllowedTools = []string{"Read", "WebSearch", "Bash(git log:*)"}
	for _, tc := range []struct {
		name   string
		role   aiv1.RoleSpec
		wr     *aiv1.WebResearch
		agents string
		tools  []string
	}{
		{"default tools", claude, &aiv1.WebResearch{}, webJSON(t, ""), append(slices.Clone(readOnlyTools), "WebSearch", "WebFetch")},
		{"model and scout", withScout, &aiv1.WebResearch{Model: "claude-haiku-5-5"},
			strings.TrimSuffix(scoutJSON, "}") + "," + strings.TrimPrefix(webJSON(t, "claude-haiku-5-5"), "{"), append(slices.Clone(readOnlyTools), "WebSearch", "WebFetch")},
		{"role allowedTools", withTools, &aiv1.WebResearch{}, webJSON(t, ""), []string{"Read", "WebSearch", "Bash(git log:*)", "WebFetch"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inv, _ := runWebSpec(t, specAgents(tc.role, tc.wr), aiv1.AgentProjectStatus{})
			args := (&ClaudeCLI{}).Args(inv)
			if got := argValue(args, "--agents"); got != tc.agents {
				t.Errorf("--agents\n%s\nwant\n%s", got, tc.agents)
			}
			if got, want := argValue(args, "--allowedTools"), strings.Join(tc.tools, ","); got != want {
				t.Errorf("--allowedTools %q, want %q", got, want)
			}
			if !strings.HasSuffix(inv.SystemPrompt, "\n\n"+webResearchNote) {
				t.Errorf("system prompt …%q", inv.SystemPrompt[max(0, len(inv.SystemPrompt)-200):])
			}
		})
	}
}

func TestSpecRunWebResearchWithReadGateAndScout(t *testing.T) {
	role := aiv1.RoleSpec{Engine: aiv1.EngineClaude, Model: "claude-opus-5-5", Subagents: scout(), ReadGate: &aiv1.ReadGate{}}
	inv, _ := runWebSpec(t, specAgents(role, &aiv1.WebResearch{}), aiv1.AgentProjectStatus{})
	gate := readGateNote(role.ReadGate.Lines(), true)
	if !strings.HasSuffix(inv.SystemPrompt, "\n\n"+delegationLine+" "+gate+"\n\n"+webResearchNote) {
		t.Errorf("system prompt …%q", inv.SystemPrompt[max(0, len(inv.SystemPrompt)-600):])
	}
	if inv.Settings != readGateSettings(role.ReadGate.Lines(), []string{"scout"}) {
		t.Errorf("the read gate names more than scout: %s", inv.Settings)
	}
}

func TestSpecRunWebResearchOnACursorFallback(t *testing.T) {
	role := aiv1.RoleSpec{Engine: aiv1.EngineClaude, Model: "claude-opus-5-5", Fallback: &aiv1.RoleFallback{Engine: aiv1.EngineCursor, Model: "auto"}}
	agents := specAgents(role, &aiv1.WebResearch{})
	agents.Models = append(aiv1.DefaultModels(), aiv1.ModelOption{Engine: aiv1.EngineCursor, Model: "auto"})
	status := aiv1.AgentProjectStatus{UsageLimits: []aiv1.UsageLimit{{Engine: aiv1.EngineClaude, Until: metav1.NewTime(time.Now().Add(24 * time.Hour)), Message: "weekly"}}}
	inv, logs := runWebSpec(t, agents, status)
	if inv.Model != "auto" {
		t.Fatalf("the planner ran on %q, want the cursor fallback", inv.Model)
	}
	if inv.Agents != "" || slices.Contains(inv.AllowedTools, "WebSearch") || slices.Contains(inv.AllowedTools, "WebFetch") || strings.Contains(inv.SystemPrompt, webResearchNote) {
		t.Errorf("web research on cursor: agents %q, tools %v", inv.Agents, inv.AllowedTools)
	}
	if n := logs.count("web research is claude only; ignored for role spec on cursor"); n != 1 {
		t.Errorf("%d warnings, want 1", n)
	}
}

func TestSpecRunWithoutWebResearchIsUnchanged(t *testing.T) {
	role := aiv1.RoleSpec{Engine: aiv1.EngineClaude, Model: "claude-opus-5-5", Subagents: scout()}
	inv, _ := runWebSpec(t, specAgents(role, nil), aiv1.AgentProjectStatus{})
	args := (&ClaudeCLI{}).Args(inv)
	if argValue(args, "--agents") != scoutJSON || argValue(args, "--allowedTools") != strings.Join(readOnlyTools, ",") ||
		!strings.HasSuffix(inv.SystemPrompt, "\n\n"+delegationLine) {
		t.Errorf("args %q", args)
	}
	// The same call without the subagent and its line is what it was before
	// web research existed.
	want := inv
	want.Agents, want.SystemPrompt = "", strings.TrimSuffix(inv.SystemPrompt, "\n\n"+delegationLine)
	plain, _ := runWebSpec(t, specAgents(aiv1.RoleSpec{Engine: aiv1.EngineClaude, Model: "claude-opus-5-5"}, nil), aiv1.AgentProjectStatus{})
	if !slices.Equal((&ClaudeCLI{}).Args(plain), (&ClaudeCLI{}).Args(want)) {
		t.Errorf("args\n%q\nwant\n%q", (&ClaudeCLI{}).Args(plain), (&ClaudeCLI{}).Args(want))
	}
}

// planWebEnv is a plan env whose spec role is role with wr.
func planWebEnv(t *testing.T, role aiv1.RoleSpec, wr *aiv1.WebResearch) (*planEnv, *logLines) {
	t.Helper()
	e := newPlanEnv(t, planAnswer("sess-plan-1", "Which page?", ""))
	e.project.Spec.Agents.Spec = aiv1.SpecRoleSpec{RoleSpec: role, WebResearch: wr}
	logs := &logLines{}
	e.run.Log = funcr.New(func(_, args string) {
		logs.mu.Lock()
		logs.lines = append(logs.lines, args)
		logs.mu.Unlock()
	}, funcr.Options{})
	e.turn(t, 10, "use the current Go release")
	return e, logs
}

func TestPlanTurnWithWebResearch(t *testing.T) {
	role := aiv1.RoleSpec{Engine: aiv1.EngineClaude, Subagents: scout(), ReadGate: &aiv1.ReadGate{}}
	e, _ := planWebEnv(t, role, &aiv1.WebResearch{})
	inv := e.engine.calls[0]
	args := (&ClaudeCLI{}).Args(inv)
	if got := argValue(args, "--agents"); got != webJSON(t, "") {
		t.Errorf("--agents %s, want only web", got)
	}
	if got, want := argValue(args, "--allowedTools"), strings.Join(append(slices.Clone(planTools), "WebSearch", "WebFetch"), ","); got != want {
		t.Errorf("--allowedTools %q, want %q", got, want)
	}
	if inv.SystemPrompt != planSystemPrompt+"\n\n"+webResearchNote || inv.Settings != "" {
		t.Errorf("system prompt %q, settings %q", inv.SystemPrompt, inv.Settings)
	}
}

func TestPlanTurnWebResearchOnCursor(t *testing.T) {
	e, logs := planWebEnv(t, aiv1.RoleSpec{Engine: aiv1.EngineCursor, Model: "auto"}, &aiv1.WebResearch{})
	inv := e.engine.calls[0]
	if inv.Agents != "" || !slices.Equal(inv.AllowedTools, planTools) || inv.SystemPrompt != planSystemPrompt {
		t.Errorf("web research on cursor: agents %q, tools %v", inv.Agents, inv.AllowedTools)
	}
	if n := logs.count("plan turn without web research"); n != 1 {
		t.Errorf("%d log lines, want 1", n)
	}
}

func TestWebResearchOnVibeIsIgnored(t *testing.T) {
	r := &Runner{Log: funcr.New(func(_, _ string) {}, funcr.Options{})}
	inv := r.withWebResearch(aiv1.RoleSpec{Engine: aiv1.EngineVibe}, Invocation{WebResearch: &aiv1.WebResearch{}})
	if inv.WebResearch != nil || inv.Agents != "" || slices.Contains(inv.AllowedTools, "WebSearch") {
		t.Errorf("Vibe received claude-only web research: %+v", inv)
	}
}

func TestPlanTurnWithoutWebResearchIsUnchanged(t *testing.T) {
	e, _ := planWebEnv(t, aiv1.RoleSpec{Engine: aiv1.EngineClaude, Subagents: scout()}, nil)
	inv := e.engine.calls[0]
	want := inv
	want.SystemPrompt, want.AllowedTools, want.Agents, want.Settings = planSystemPrompt, planTools, "", ""
	if got := (&ClaudeCLI{}).Args(inv); !slices.Equal(got, (&ClaudeCLI{}).Args(want)) {
		t.Errorf("args\n%q\nwant\n%q", got, (&ClaudeCLI{}).Args(want))
	}
}

func TestOtherRolesNeverGetWebResearch(t *testing.T) {
	rec, _ := subagentEnv(t, func(a *aiv1.AgentsSpec) { a.Spec.WebResearch = &aiv1.WebResearch{} }, nil)
	if len(rec.calls) == 0 {
		t.Fatal("no calls recorded")
	}
	for _, c := range rec.calls {
		if c.WebResearch != nil || slices.Contains(c.AllowedTools, "WebSearch") || strings.Contains(c.SystemPrompt, webResearchNote) {
			t.Errorf("role %s got web research", c.Role)
		}
	}
}
