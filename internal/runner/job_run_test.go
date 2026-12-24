package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-logr/logr/funcr"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

var jobKey = types.NamespacedName{Namespace: "agents", Name: "job-1"}

// jobAgent is an agent container with one answer.
type jobAgent struct {
	Agent
	ready error
	run   func(context.Context, Invocation) (*Result, error)
	calls []Invocation
}

func (a *jobAgent) Ready(context.Context) error { return a.ready }

func (a *jobAgent) Run(ctx context.Context, _ aiv1.Engine, inv Invocation) (*Result, error) {
	a.calls = append(a.calls, inv)
	return a.run(ctx, inv)
}

type jobEnv struct {
	k8s  client.Client
	jr   *JobRun
	logs strings.Builder
}

func newJobEnv(t *testing.T, agent Agent, mutate func(*aiv1.AgentJob), funcs interceptor.Funcs) *jobEnv {
	t.Helper()
	scheme := runtime.NewScheme()
	_ = aiv1.AddToScheme(scheme)
	job := &aiv1.AgentJob{
		ObjectMeta: metav1.ObjectMeta{Name: jobKey.Name, Namespace: jobKey.Namespace},
		Spec: aiv1.AgentJobSpec{ProjectRef: "shop", Client: "paintbox", Prompt: "Draw a cat.", Model: "sonnet",
			TimeoutSeconds: 300, MaxCostUSD: "1.00", MCP: aiv1.JobMCPServer{Name: "paintbox", URL: "https://paintbox.example/mcp"}},
		// The runner may start before the operator set Running.
		Status: aiv1.AgentJobStatus{Phase: aiv1.JobPhasePending, Engine: aiv1.EngineClaude},
	}
	if mutate != nil {
		mutate(job)
	}
	e := &jobEnv{k8s: fake.NewClientBuilder().WithScheme(scheme).WithObjects(job).WithStatusSubresource(job).WithInterceptorFuncs(funcs).Build()}
	log := funcr.New(func(prefix, args string) { e.logs.WriteString(prefix + " " + args + "\n") }, funcr.Options{Verbosity: 5})
	e.jr = &JobRun{K8s: e.k8s, Namespace: jobKey.Namespace, Name: jobKey.Name, Agent: agent, Token: testMCPToken,
		Exchange: t.TempDir(), Log: log, now: func() time.Time { return researchNow }}
	return e
}

func (e *jobEnv) status(t *testing.T) aiv1.AgentJobStatus {
	t.Helper()
	var job aiv1.AgentJob
	if err := e.k8s.Get(context.Background(), jobKey, &job); err != nil {
		t.Fatal(err)
	}
	return job.Status
}

// run carries out the job and checks what holds for every one: the operator's
// fields stay, the configuration is gone, the token is nowhere.
func (e *jobEnv) run(t *testing.T) aiv1.AgentJobStatus {
	t.Helper()
	before := e.status(t)
	if err := e.jr.Run(t.Context()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	st := e.status(t)
	if st.Phase != before.Phase || st.Engine != before.Engine || st.FinishedAt != nil {
		t.Errorf("the operator's fields must stay: %+v", st)
	}
	if left, _ := os.ReadDir(e.jr.Exchange); len(left) != 0 {
		t.Errorf("the MCP configuration must be removed: %v", left)
	}
	b, _ := json.Marshal(st)
	for where, s := range map[string]string{"status": string(b), "log": e.logs.String()} {
		if strings.Contains(s, "TESTSECRET") {
			t.Errorf("the token is in the %s:\n%s", where, s)
		}
	}
	return st
}

func TestJobRunSucceeded(t *testing.T) {
	agent := &jobAgent{}
	e := newJobEnv(t, agent, nil, interceptor.Funcs{})
	agent.run = func(ctx context.Context, inv Invocation) (*Result, error) {
		fi, err := os.Stat(inv.MCP.ConfigPath)
		if err != nil || fi.Mode().Perm() != 0o600 || filepath.Dir(inv.MCP.ConfigPath) != e.jr.Exchange {
			t.Errorf("configuration %v, %v", fi, err)
		}
		if b, _ := os.ReadFile(inv.MCP.ConfigPath); string(b) != testMCPConfig(testMCPToken) {
			t.Errorf("configuration %s", b)
		}
		if m, err := (&LocalAgent{Exchange: e.jr.Exchange}).openMCP(*inv.MCP); err != nil || m.token != testMCPToken {
			t.Errorf("the agent side must read the token back: %v", err)
		}
		if d, ok := ctx.Deadline(); !ok || time.Until(d) < 290*time.Second || time.Until(d) > 300*time.Second {
			t.Errorf("the call must have the job's timeout, got %v", time.Until(d))
		}
		return &Result{Text: "secret answer", Subtype: "success", CostUSD: 0.4, Usage: &aiv1.EngineUsage{Status: "allowed"},
			CallUsage: &CallUsage{InputTokens: 50}}, nil
	}
	st := e.run(t)
	if st.Outcome != aiv1.JobOutcomeSucceeded || st.Message != "" || st.CostUSD != "0.4000" || len(st.UsageLimits) != 0 {
		t.Errorf("status %+v", st)
	}
	if len(st.Calls) != 1 || st.Calls[0].Seq != 1 || st.Calls[0].Kind != aiv1.CallKindJob || st.Calls[0].CostUSD != "0.4000" || st.Calls[0].InputTokens != 50 {
		t.Errorf("calls %+v", st.Calls)
	}
	if len(st.EngineUsage) != 1 || st.EngineUsage[0].Engine != aiv1.EngineClaude || !st.EngineUsage[0].ObservedAt.Time.Equal(researchNow) {
		t.Errorf("engineUsage %+v", st.EngineUsage)
	}
	if b, _ := json.Marshal(st); strings.Contains(string(b), "secret answer") {
		t.Errorf("the agent's text must not be stored: %s", b)
	}
	inv := agent.calls[0]
	if inv.Prompt != "Draw a cat." || inv.Model != "sonnet" || inv.MaxBudgetUSD != "1.00" || !inv.ReadOnly || !inv.NoPersistence ||
		inv.Role != "job" || inv.SystemPrompt != jobSystemPrompt || inv.MCP.Name != "paintbox" || inv.WebSearch {
		t.Errorf("invocation %+v", inv)
	}
}

func TestJobRunWebSearch(t *testing.T) {
	agent := &jobAgent{run: func(context.Context, Invocation) (*Result, error) { return &Result{Subtype: "success"}, nil }}
	newJobEnv(t, agent, func(j *aiv1.AgentJob) { j.Spec.WebSearch = true }, interceptor.Funcs{}).run(t)
	if inv := agent.calls[0]; !inv.WebSearch || inv.AllowedTools != nil || inv.SystemPrompt != jobSystemPrompt+jobWebSearchPrompt {
		t.Errorf("invocation %+v", inv)
	}
}

func TestJobRunFailed(t *testing.T) {
	reset := researchNow.Add(3 * time.Hour)
	for name, tc := range map[string]struct {
		res    *Result
		err    error
		msg    string
		cost   string
		limits int
	}{
		"budget":            {&Result{Subtype: "error_max_budget_usd", CostUSD: 1.01, Errors: []string{"x"}}, nil, "the job reached its budget of $1.00", "1.0100", 0},
		"budget, is_error":  {&Result{Subtype: "error_max_budget_usd", CostUSD: 1.01, IsError: true}, errors.New("claude reported an error: "), "the job reached its budget of $1.00", "1.0100", 0},
		"another subtype":   {&Result{Subtype: "error_during_execution", CostUSD: 0.2, Errors: []string{"boom " + testMCPToken}}, nil, "claude ended with error_during_execution: boom [redacted]", "0.2000", 0},
		"error with a cost": {&Result{Subtype: "success", CostUSD: 0.1, IsError: true}, errors.New("claude reported an error: API Error"), "claude reported an error: API Error", "0.1000", 0},
		"no result":         {nil, errors.New("claude failed: exit status 1"), "claude failed: exit status 1", "", 0},
		"unreachable":       {nil, errors.New("the MCP server paintbox is not reachable (failed)"), "the MCP server paintbox is not reachable (failed)", "", 0},
		"usage limit": {nil, fmt.Errorf("Claude AI usage limit reached|%d", reset.Unix()),
			fmt.Sprintf("claude usage limit until %s: Claude AI usage limit reached|%d", reset.Format(time.RFC3339), reset.Unix()), "", 1},
		"token across the cut": {nil, errors.New(strings.Repeat("x", maxJobMessage-20) + testMCPToken), strings.Repeat("x", maxJobMessage-20) + "[redacted]", "", 0},
	} {
		t.Run(name, func(t *testing.T) {
			e := newJobEnv(t, &jobAgent{run: func(context.Context, Invocation) (*Result, error) { return tc.res, tc.err }}, nil, interceptor.Funcs{})
			st := e.run(t)
			if st.Outcome != aiv1.JobOutcomeFailed || st.Message != tc.msg || st.CostUSD != tc.cost || len(st.UsageLimits) != tc.limits || len(st.Calls) != 1 {
				t.Errorf("status %+v, want message %q, cost %q", st, tc.msg, tc.cost)
			}
			if tc.limits == 1 && !st.UsageLimits[0].Until.Time.Equal(reset) {
				t.Errorf("limit %+v", st.UsageLimits)
			}
		})
	}
}

// TestJobRunServerNamedLikeALimit: an unreachable server called rate-limit
// must not hold up the project's other runs as a usage limit.
func TestJobRunServerNamedLikeALimit(t *testing.T) {
	const msg = "the MCP server rate-limit is not reachable (failed)"
	e := newJobEnv(t, &jobAgent{run: func(context.Context, Invocation) (*Result, error) { return nil, errors.New(msg) }},
		func(j *aiv1.AgentJob) { j.Spec.MCP.Name = "rate-limit" }, interceptor.Funcs{})
	if st := e.run(t); st.Message != msg || len(st.UsageLimits) != 0 {
		t.Errorf("status %+v", st)
	}
}

func TestJobRunLimitWithoutResetAndLongMessage(t *testing.T) {
	e := newJobEnv(t, &jobAgent{run: func(context.Context, Invocation) (*Result, error) {
		return nil, errors.New("You've hit your usage limit")
	}}, nil, interceptor.Funcs{})
	if st := e.run(t); len(st.UsageLimits) != 1 || !st.UsageLimits[0].Until.Time.Equal(researchNow.Add(jobLimitBackoff)) {
		t.Errorf("limits %+v", st.UsageLimits)
	}
	e = newJobEnv(t, &jobAgent{run: func(context.Context, Invocation) (*Result, error) { return nil, errors.New(strings.Repeat("ä", 2000)) }}, nil, interceptor.Funcs{})
	if st := e.run(t); len(st.Message) > maxJobMessage || !strings.HasSuffix(st.Message, "…") {
		t.Errorf("message of %d bytes", len(st.Message))
	}
}

func TestJobRunTimeout(t *testing.T) {
	e := newJobEnv(t, &jobAgent{run: func(ctx context.Context, _ Invocation) (*Result, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}}, func(j *aiv1.AgentJob) { j.Spec.TimeoutSeconds = 1 }, interceptor.Funcs{})
	if st := e.run(t); st.Outcome != aiv1.JobOutcomeFailed || st.Message != "the job did not finish within 1 s" || st.CostUSD != "" {
		t.Errorf("status %+v", st)
	}
}

func TestJobRunWithoutCall(t *testing.T) {
	oldWait, oldEvery := jobReadyTimeout, agentReadyInterval
	jobReadyTimeout, agentReadyInterval = 30*time.Millisecond, 5*time.Millisecond
	t.Cleanup(func() { jobReadyTimeout, agentReadyInterval = oldWait, oldEvery })
	for name, tc := range map[string]struct {
		token string
		ready error
		msg   string
	}{
		"expanded token":  {"${CLAUDE_CODE_OAUTH_TOKEN}", nil, "the token of the MCP server is not usable"},
		"line break":      {"abcdefghijklmnop\nX-Evil: 1", nil, "the token of the MCP server is not usable"},
		"trailing break":  {"abcdefghijklmnop\n", nil, "the token of the MCP server is not usable"},
		"short token":     {"abc", nil, "the token of the MCP server is not usable"},
		"long token":      {strings.Repeat("a", 4097), nil, "the token of the MCP server is not usable"},
		"agent not ready": {testMCPToken, errors.New("connection refused"), "the agent container did not get ready: connection refused"},
	} {
		t.Run(name, func(t *testing.T) {
			agent := &jobAgent{ready: tc.ready}
			e := newJobEnv(t, agent, nil, interceptor.Funcs{})
			e.jr.Token = tc.token
			st := e.run(t)
			if st.Outcome != aiv1.JobOutcomeFailed || !strings.HasPrefix(st.Message, tc.msg) || st.CostUSD != "" || len(st.Calls) != 0 || len(agent.calls) != 0 {
				t.Errorf("status %+v, %d calls", st, len(agent.calls))
			}
			if strings.Contains(st.Message+e.logs.String(), tc.token) {
				t.Error("the refused token must not be quoted")
			}
		})
	}
}

func TestJobRunAlreadyEnded(t *testing.T) {
	for name, mutate := range map[string]func(*aiv1.AgentJob){
		"outcome":    func(j *aiv1.AgentJob) { j.Status.Outcome = aiv1.JobOutcomeSucceeded },
		"finishedAt": func(j *aiv1.AgentJob) { j.Status.FinishedAt = &metav1.Time{Time: researchNow} },
		"cancelled":  func(j *aiv1.AgentJob) { j.Status.Phase = aiv1.JobPhaseCancelled },
	} {
		agent := &jobAgent{}
		e := newJobEnv(t, agent, mutate, interceptor.Funcs{SubResourcePatch: noJobPatch(t)})
		if err := e.jr.Run(t.Context()); err != nil || len(agent.calls) != 0 {
			t.Errorf("%s: %v, %d calls", name, err, len(agent.calls))
		}
	}
}

func noJobPatch(t *testing.T) func(context.Context, client.Client, string, client.Object, client.Patch, ...client.SubResourcePatchOption) error {
	return func(context.Context, client.Client, string, client.Object, client.Patch, ...client.SubResourcePatchOption) error {
		t.Error("the runner must not write the status")
		return nil
	}
}

func TestJobRunTerminated(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	e := newJobEnv(t, &jobAgent{run: func(ctx context.Context, _ Invocation) (*Result, error) {
		cancel()
		return nil, ctx.Err()
	}}, nil, interceptor.Funcs{SubResourcePatch: noJobPatch(t)})
	if err := e.jr.Run(ctx); err != nil {
		t.Fatal(err)
	}
}

// TestJobRunCancelledWhileReporting: the operator cancels the job between the
// runner's read and its patch. The conflict makes the runner read again.
func TestJobRunCancelledWhileReporting(t *testing.T) {
	patches := 0
	e := newJobEnv(t, &jobAgent{run: func(context.Context, Invocation) (*Result, error) { return &Result{Subtype: "success"}, nil }}, nil,
		interceptor.Funcs{SubResourcePatch: func(ctx context.Context, c client.Client, sub string, obj client.Object, p client.Patch, opts ...client.SubResourcePatchOption) error {
			patches++
			var job aiv1.AgentJob
			if err := c.Get(ctx, jobKey, &job); err != nil {
				return err
			}
			job.Status.Phase = aiv1.JobPhaseCancelled
			if err := c.Status().Update(ctx, &job); err != nil {
				return err
			}
			return c.SubResource(sub).Patch(ctx, obj, p, opts...)
		}})
	if err := e.jr.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if st := e.status(t); patches != 1 || st.Phase != aiv1.JobPhaseCancelled || st.Outcome != "" {
		t.Errorf("%d patches, status %+v", patches, st)
	}
}

func TestJobRunNotRecorded(t *testing.T) {
	forbidden := apierrors.NewForbidden(schema.GroupResource{Resource: "agentjobs"}, jobKey.Name, errors.New("no"))
	e := newJobEnv(t, &jobAgent{run: func(context.Context, Invocation) (*Result, error) { return &Result{}, nil }}, nil,
		interceptor.Funcs{SubResourcePatch: func(context.Context, client.Client, string, client.Object, client.Patch, ...client.SubResourcePatchOption) error {
			return forbidden
		}})
	if err := e.jr.Run(t.Context()); err == nil || !strings.Contains(err.Error(), "forbidden") {
		t.Fatalf("Run = %v, want an error when nothing could be recorded", err)
	}
}
