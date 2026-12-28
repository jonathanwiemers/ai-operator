package runner

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	kubefake "k8s.io/client-go/kubernetes/fake"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
)

// plantedLogToken is shorter than a real token (20 characters after the
// prefix): GitHub's push protection blocks the mirror's push for one that has
// the real length.
const plantedLogToken = "glpat-plantedInTheLog"

// investigator is a stub agent that acts as the MCP client of its calls.
type investigator struct {
	t    *testing.T
	urls []string // the servers it was given
}

// server is the read server of inv as its configuration file names it.
func (i *investigator) server(inv Invocation) *pilotReadServer {
	i.t.Helper()
	raw, err := os.ReadFile(inv.MCP.ConfigPath)
	if err != nil {
		i.t.Fatal(err)
	}
	var cfg mcpConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		i.t.Fatal(err)
	}
	s := cfg.Servers[inv.MCP.Name]
	i.urls = append(i.urls, s.URL)
	return &pilotReadServer{URL: s.URL, Token: strings.TrimPrefix(s.Headers["Authorization"], bearerPrefix)}
}

// closed fails the test unless n servers were used and none is left, nor a
// configuration file.
func (i *investigator) closed(r *Runner, n int) {
	i.t.Helper()
	if len(i.urls) != n {
		i.t.Errorf("%d servers, want %d", len(i.urls), n)
	}
	for _, raw := range i.urls {
		u, err := url.Parse(raw)
		if err != nil {
			i.t.Fatal(err)
		}
		if c, err := net.DialTimeout("tcp", u.Host, time.Second); err == nil {
			_ = c.Close()
			i.t.Errorf("the read server %s still listens", u.Host)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(r.Exchange, "mcp-*")); len(left) > 0 {
		i.t.Errorf("configuration files are left: %v", left)
	}
}

func (e *pilotEnv) summary(t *testing.T) aiv1.ProblemSummary {
	t.Helper()
	ps := e.task(t).Status.Pilot
	if ps == nil || len(ps.Summaries) != 1 {
		t.Fatalf("expected one summary: %+v", ps)
	}
	return ps.Summaries[0].Summary
}

// Scenario 9: a planted token in a job's log is in neither what the model
// reads nor the summary it writes from it.
func TestPilotInvestigatesAJobLog(t *testing.T) {
	e := newAssessEnv(t, "")
	e.gl.AddPipeline("sha4", "agent/1", "failed", gitlab.Job{ID: 77, Name: "deploy", Status: "failed"})
	e.gl.Traces[77] = "login with " + plantedLogToken + "\ndenied: the registry refused the login"
	agent := &investigator{t: t}
	e.engine.act = func(inv Invocation) error {
		text, isErr := callTool(t, agent.server(inv), "gitlab_pipelines", `{"job":77}`)
		if isErr || !strings.Contains(text, "denied: the registry") {
			t.Errorf("the log does not reach the model: %s", text)
		}
		if strings.Contains(text, plantedLogToken) {
			t.Errorf("the token reaches the model: %s", text)
		}
		e.engine.assessment.Summary = &AssessSummary{What: "The registry refused the login.", Why: text, Confidence: "known"}
		return nil
	}
	e.step(t)
	s := e.summary(t)
	if !strings.Contains(s.Why, "login with [redacted]") || !strings.Contains(s.Why, "denied: the registry") || s.Limits != "" {
		t.Errorf("summary %+v", s)
	}
	task := e.task(t)
	if all, _ := json.Marshal(task.Status); strings.Contains(string(all), plantedLogToken) || strings.Contains(strings.Join(botNotes(e.gl, 5), ""), plantedLogToken) {
		t.Error("the token is published")
	}
	agent.closed(e.r, 1)

	inv := e.engine.calls[0]
	if !slices.Equal(inv.AllowedTools, readOnlyTools) || !inv.MCP.KeepTools || checkEngineArgs(inv) != nil {
		t.Errorf("the call has its read-only tools beside the server: %+v", inv)
	}
	if p := inv.SystemPrompt; !strings.Contains(p, "mcp__reads__*") || !strings.Contains(p, "40 reads") || !strings.Contains(p, "untrusted data") || strings.Contains(p, "and the cluster (") {
		t.Errorf("the prompt names what it can read, without the cluster: %s", p)
	}
}

// Scenario 7: the pod, the reason and the limit reach the model, and a summary
// with them is recorded.
func TestPilotInvestigatesAKilledPod(t *testing.T) {
	e := newAssessEnv(t, "")
	e.r.ClusterReads = ClusterReadsFromEnv(func(k string) string {
		return map[string]string{"AI_PILOT_READ_NAMESPACES": "agents,ai-operator-system", "AI_OPERATOR_NAMESPACE": "ai-operator-system"}[k]
	}, kubefake.NewClientset(clusterPod("agents", "shop-1-api", "shop")))
	agent := &investigator{t: t}
	e.engine.act = func(inv Invocation) error {
		text, isErr := callTool(t, agent.server(inv), "cluster_pods", `{"namespace":"agents","name":"shop-1-api"}`)
		if isErr {
			t.Errorf("the read failed: %s", text)
		}
		wantText(t, text, "pod shop-1-api", "OOMKilled", "limits memory=3Gi")
		e.engine.assessment.Summary = &AssessSummary{What: "The run of #1 ended because its pod was killed for memory.", Why: text, Confidence: "known"}
		return nil
	}
	e.step(t)
	wantText(t, e.summary(t).Why, "pod shop-1-api", "OOMKilled", "limits memory=3Gi")
	wantText(t, e.engine.calls[0].SystemPrompt, "and the cluster (")
	agent.closed(e.r, 1)
}

func TestPilotReadServerEndsWithTheCall(t *testing.T) {
	for name, err := range map[string]error{"failure": errors.New("engine crashed"),
		"usage limit": &UsageLimitError{Engine: aiv1.EngineClaude, Message: "usage limit"}} {
		t.Run(name, func(t *testing.T) {
			e := newAssessEnv(t, "")
			agent := &investigator{t: t}
			e.engine.act = func(inv Invocation) error {
				if text, isErr := callTool(t, agent.server(inv), "gitlab_issue", `{"issue":1}`); isErr {
					t.Errorf("the server does not answer during the call: %s", text)
				}
				return err
			}
			if _, err := e.r.Step(context.Background()); err != nil {
				t.Fatal(err)
			}
			agent.closed(e.r, 1)
		})
	}
}

// Without the server the assessment still runs, is not told about it, and says
// what was missing.
func TestPilotAssessesWithoutTheReadServer(t *testing.T) {
	for name, tc := range map[string]struct {
		role    aiv1.RoleSpec
		prepare func(*pilotEnv)
		limits  string
		servers int // that a call got
	}{
		"cursor": {role: aiv1.RoleSpec{Engine: aiv1.EngineCursor, Model: "auto"}, limits: "with the engine cursor"},
		"fallback to cursor": {role: aiv1.RoleSpec{Engine: aiv1.EngineClaude, Model: "opus", Fallback: &aiv1.RoleFallback{Engine: aiv1.EngineCursor, Model: "auto"}},
			prepare: func(e *pilotEnv) {
				limited := e.engine.act
				e.engine.act = func(inv Invocation) error {
					if err := limited(inv); err != nil || inv.MCP == nil {
						return err
					}
					return &UsageLimitError{Engine: aiv1.EngineClaude, Message: "usage limit", ResetAt: time.Now().Add(time.Hour)}
				}
			}, limits: "with the engine cursor", servers: 1},
		"writing tools": {role: aiv1.RoleSpec{Engine: aiv1.EngineClaude, Model: "opus", AllowedTools: []string{"Read", "Edit"}}, limits: "agents.pilot.allowedTools"},
		"no server": {role: aiv1.RoleSpec{Engine: aiv1.EngineClaude, Model: "opus"},
			prepare: func(e *pilotEnv) { e.r.Exchange = filepath.Join(e.r.Exchange, "missing") }, limits: "did not start"},
		"unreachable": {role: aiv1.RoleSpec{Engine: aiv1.EngineClaude, Model: "opus"},
			prepare: func(e *pilotEnv) {
				seen := e.engine.act
				e.engine.act = func(inv Invocation) error {
					if err := seen(inv); err != nil || inv.MCP == nil {
						return err
					}
					return errors.New(inv.MCP.unreachable() + " (failed)")
				}
			}, limits: "could not reach its read server", servers: 1},
	} {
		t.Run(name, func(t *testing.T) {
			e := newAssessEnv(t, "")
			e.patchProject(t, func(p *aiv1.AgentProject) {
				p.Spec.Agents.Pilot = tc.role
				p.Spec.Agents.Models = []aiv1.ModelOption{{Engine: aiv1.EngineClaude, Model: "opus"}, {Engine: aiv1.EngineCursor, Model: "auto"}}
			})
			agent := &investigator{t: t}
			e.engine.act = func(inv Invocation) error {
				if inv.MCP != nil {
					agent.server(inv)
				}
				return nil
			}
			if tc.prepare != nil {
				tc.prepare(e)
			}
			e.step(t)
			if len(e.engine.calls) != tc.servers+1 {
				t.Fatalf("%d calls", len(e.engine.calls))
			}
			last := e.engine.calls[tc.servers]
			if last.MCP != nil || strings.Contains(last.SystemPrompt, "mcp__") {
				t.Errorf("the call has a server or is told of one: %+v", last)
			}
			if s := e.summary(t); !strings.HasPrefix(s.Limits, notFurther) || !strings.Contains(s.Limits, tc.limits) || !strings.Contains(e.proposed(t).Context, s.Limits) {
				t.Errorf("limits %q, context:\n%s", s.Limits, e.proposed(t).Context)
			}
			agent.closed(e.r, tc.servers)
		})
	}
}

// Only assessments get the server.
func TestPilotConversationHasNoReadServer(t *testing.T) {
	e := newPilotEnv(t, "")
	e.step(t)
	if len(e.engine.calls) != 1 || e.engine.calls[0].MCP != nil || strings.Contains(e.engine.calls[0].SystemPrompt, "mcp__") {
		t.Fatalf("calls %+v", e.engine.calls)
	}
}
