package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-logr/logr/funcr"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

const (
	testMCPToken = "mcp-TESTSECRET.token~1234567890+/="
	mcpInitOK    = `{"type":"system","subtype":"init","session_id":"s1","mcp_servers":[{"name":"other","status":"failed"},{"name":"paintbox","status":"connected"}]}`
	mcpSuccess   = `{"type":"result","subtype":"success","is_error":false,"result":"done","session_id":"s1","total_cost_usd":0.25}`
)

func TestClaudeArgsMCP(t *testing.T) {
	every := []string{"-p", "--output-format", "stream-json", "--verbose", "--permission-mode", "acceptEdits", "--model", "sonnet"}
	denied := []string{"--disallowedTools", "ScheduleWakeup,CronCreate,CronDelete,RemoteTrigger"}
	mcp := &MCPServer{Name: "paintbox", ConfigPath: "/exchange/mcp.json"}
	beside := &MCPServer{Name: "paintbox", ConfigPath: "/exchange/mcp.json", KeepTools: true}
	job := []string{"--strict-mcp-config", "--mcp-config", "/exchange/mcp.json", "--tools", "", "--allowedTools", "mcp__paintbox"}
	for name, tc := range map[string]struct {
		inv  Invocation
		want []string
	}{
		"without MCP":        {Invocation{Model: "sonnet"}, slices.Concat(every, denied)},
		"without MCP, tools": {Invocation{Model: "sonnet", AllowedTools: []string{"Read", "Bash"}}, slices.Concat(every, []string{"--allowedTools", "Read,Bash"}, denied)},
		"with MCP":           {Invocation{Model: "sonnet", MCP: mcp}, slices.Concat(every, job, denied)},
		"MCP and web search": {Invocation{Model: "sonnet", MCP: mcp, WebSearch: true, AllowedTools: []string{"Bash", "WebFetch"}}, slices.Concat(every,
			[]string{"--strict-mcp-config", "--mcp-config", "/exchange/mcp.json", "--tools", "WebSearch", "--allowedTools", "mcp__paintbox,WebSearch"}, denied)},
		"MCP beside the tools": {Invocation{Model: "sonnet", MCP: beside, AllowedTools: readOnlyTools}, slices.Concat(every, []string{"--strict-mcp-config", "--mcp-config", "/exchange/mcp.json",
			"--tools", "Read,Grep,Glob,Bash", "--allowedTools", "Read,Grep,Glob,Bash(git log:*),Bash(git show:*),Bash(git diff:*),Bash(ls:*),mcp__paintbox"}, denied)},
		"MCP beside the tools, subagents": {Invocation{Model: "sonnet", MCP: beside, AllowedTools: []string{"Read"}, Agents: "{}"}, slices.Concat(every, []string{"--strict-mcp-config", "--mcp-config", "/exchange/mcp.json",
			"--tools", "Read,Agent", "--allowedTools", "Read,mcp__paintbox"}, denied, []string{"--agents", "{}"})},
		"web search without MCP": {Invocation{Model: "sonnet", WebSearch: true}, slices.Concat(every, denied)},
		"MCP replaces the tools": {Invocation{Model: "sonnet", MCP: mcp, AllowedTools: []string{"Bash"}}, slices.Concat(every, job, denied)},
	} {
		if got := (&ClaudeCLI{}).Args(tc.inv); !slices.Equal(got, tc.want) {
			t.Errorf("%s:\n got %q\nwant %q", name, got, tc.want)
		}
	}
}

func TestMCPRefused(t *testing.T) {
	for _, name := range []string{"", "Paint", "paint_box", "-x", "a b", "a,Bash", strings.Repeat("a", 33)} {
		if err := checkEngineArgs(Invocation{MCP: &MCPServer{Name: name, ConfigPath: "/exchange/m"}}); err == nil {
			t.Errorf("server name %q must be refused", name)
		}
	}
	for _, path := range []string{"", "--tools"} {
		if err := checkEngineArgs(Invocation{MCP: &MCPServer{Name: "paintbox", ConfigPath: path}}); err == nil {
			t.Errorf("configuration path %q must be refused", path)
		}
	}
	inv := Invocation{MCP: &MCPServer{Name: "paintbox", ConfigPath: "/exchange/m"}}
	if _, err := (&CursorCLI{}).Run(t.Context(), inv); err == nil || err.Error() != "MCP servers need the claude engine" {
		t.Errorf("cursor: %v", err)
	}
	a := &LocalAgent{Engines: map[aiv1.Engine]Engine{aiv1.EngineClaude: &fakeSessionEngine{}}}
	if _, err := a.OpenSession(t.Context(), aiv1.EngineClaude, inv); err == nil || !strings.Contains(err.Error(), "one-shot") {
		t.Errorf("session: %v", err)
	}
}

// mcpCall is one call with an MCP server through the agent server, against a
// fake claude that writes its arguments and environment next to itself.
type mcpCall struct {
	res             *Result
	err             error
	args, env, logs string
}

func runMCPCall(t *testing.T, script, config string, timeout time.Duration) mcpCall {
	t.Helper()
	bin := sessionFake(t, "#!/bin/sh\nd=$(dirname \"$0\")\nprintf '[%s]' \"$@\" > \"$d/args\"\nenv > \"$d/env\"\n"+script)
	var mu sync.Mutex
	var logs strings.Builder
	log := funcr.New(func(prefix, args string) {
		mu.Lock()
		defer mu.Unlock()
		logs.WriteString(prefix + " " + args + "\n")
	}, funcr.Options{Verbosity: 5})
	dir := t.TempDir()
	exchange := filepath.Join(dir, "exchange")
	client := serveAgent(t, &AgentServer{Log: log, Agent: &LocalAgent{
		Workspace: &Workspace{Dir: filepath.Join(dir, "repo")},
		Exchange:  exchange,
		Engines:   map[aiv1.Engine]Engine{aiv1.EngineClaude: &ClaudeCLI{Binary: bin, Env: os.Environ()}},
	}})
	path := filepath.Join(exchange, "mcp.json")
	if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	defer cancel()
	var c mcpCall
	c.res, c.err = client.Run(ctx, aiv1.EngineClaude, Invocation{Prompt: "draw", ReadOnly: true, Role: "job",
		MCP: &MCPServer{Name: "paintbox", ConfigPath: path}})
	args, _ := os.ReadFile(filepath.Join(filepath.Dir(bin), "args"))
	env, _ := os.ReadFile(filepath.Join(filepath.Dir(bin), "env"))
	mu.Lock()
	defer mu.Unlock()
	c.args, c.env, c.logs = string(args), string(env), logs.String()
	return c
}

func testMCPConfig(token string) string {
	return `{"mcpServers":{"paintbox":{"type":"http","url":"https://paintbox.example/mcp","headers":{"Authorization":"Bearer ` + token + `"}}}}`
}

// assertNoToken fails when the token, or a part of it, is anywhere in the
// call's arguments, environment, logs, result or error.
func assertNoToken(t *testing.T, c mcpCall) {
	t.Helper()
	res, _ := json.Marshal(c.res)
	for where, s := range map[string]string{"arguments": c.args, "environment": c.env, "logs": c.logs, "result": string(res), "error": fmt.Sprint(c.err)} {
		if strings.Contains(s, "TESTSECRET") || strings.Contains(s, "1234567890+/=") {
			t.Errorf("the token is in the %s:\n%s", where, s)
		}
	}
}

func echoLines(lines ...string) string {
	return "cat <<'EOF'\n" + strings.Join(lines, "\n") + "\nEOF\n"
}

func TestMCPCall(t *testing.T) {
	long := strings.Repeat("x", 1985)
	for name, tc := range map[string]struct {
		script  string
		subtype string
		cost    float64
		errors  []string
		err     string // "" is no error
		noRes   bool
	}{
		"success": {script: echoLines(mcpInitOK, mcpSuccess), subtype: "success", cost: 0.25},
		"error with a cost": {script: echoLines(mcpInitOK, `{"type":"result","subtype":"error_during_execution","is_error":true,"errors":["boom"],"total_cost_usd":0.5}`),
			subtype: "error_during_execution", cost: 0.5, errors: []string{"boom"}, err: "claude reported an error"},
		"budget without is_error": {script: echoLines(mcpInitOK, `{"type":"result","subtype":"error_max_budget_usd","is_error":false,"errors":["Reached maximum budget ($1)"],"total_cost_usd":1.01}`),
			subtype: "error_max_budget_usd", cost: 1.01, errors: []string{"Reached maximum budget ($1)"}},
		"server failed": {script: echoLines(`{"type":"system","subtype":"init","mcp_servers":[{"name":"paintbox","status":"failed"}]}`) + "exec sleep 30\n",
			noRes: true, err: "the MCP server paintbox is not reachable (failed)"},
		"server pending": {script: echoLines(`{"type":"system","subtype":"init","mcp_servers":[{"name":"paintbox","status":"pending"}]}`, mcpSuccess),
			noRes: true, err: "the MCP server paintbox is not reachable (pending)"},
		"server missing": {script: echoLines(`{"type":"system","subtype":"init","mcp_servers":[]}`, mcpSuccess),
			noRes: true, err: "the MCP server paintbox is not reachable (not listed by the CLI)"},
		// The error keeps the last 2000 bytes of the text: the cut goes through the token.
		"token echoed": {script: echoLines(mcpInitOK,
			`{"type":"assistant","message":{"content":[{"type":"text","text":"it says `+testMCPToken+`"},{"type":"tool_use","id":"t1","name":"mcp__paintbox__`+testMCPToken+`","input":{"v":"`+testMCPToken+`"}}]}}`,
			`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"`+testMCPToken+`"}]}}`,
			`{"type":"result","subtype":"success","is_error":true,"result":"`+testMCPToken+long+`","errors":["`+testMCPToken+`"],"total_cost_usd":0.1}`),
			subtype: "success", cost: 0.1, errors: []string{"[redacted]"}, err: "claude reported an error"},
		"token on stderr": {script: "printf '%s' '" + testMCPToken + long + "' >&2\nexit 3\n", noRes: true, err: "exit status 3"},
	} {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			c := runMCPCall(t, tc.script, testMCPConfig(testMCPToken), time.Minute)
			if took := time.Since(start); took > 20*time.Second {
				t.Errorf("the call took %v: the CLI must be ended at once", took)
			}
			assertNoToken(t, c)
			if got := fmt.Sprint(c.err); tc.err == "" && c.err != nil || !strings.Contains(got, tc.err) && tc.err != "" {
				t.Errorf("err = %v, want %q", c.err, tc.err)
			}
			if (c.res == nil) != tc.noRes {
				t.Fatalf("result %+v, want none: %v", c.res, tc.noRes)
			}
			if c.res != nil && (c.res.Subtype != tc.subtype || c.res.CostUSD != tc.cost || !slices.Equal(c.res.Errors, tc.errors)) {
				t.Errorf("result %+v", c.res)
			}
			if !strings.Contains(c.args, "[--strict-mcp-config][--mcp-config]") || !strings.Contains(c.args, "[--tools][][--allowedTools][mcp__paintbox]") {
				t.Errorf("arguments %s", c.args)
			}
			for _, kv := range mcpEnv {
				if !strings.Contains(c.env, kv+"\n") {
					t.Errorf("%s is not set", kv)
				}
			}
		})
	}
}

func TestMCPCallTimeout(t *testing.T) {
	c := runMCPCall(t, echoLines(mcpInitOK)+"exec sleep 30\n", testMCPConfig(testMCPToken), 500*time.Millisecond)
	assertNoToken(t, c)
	if c.res != nil || !errors.Is(c.err, context.DeadlineExceeded) {
		t.Errorf("got %+v, %v; want the deadline without a result", c.res, c.err)
	}
}

func TestMCPConfigRefused(t *testing.T) {
	for name, config := range map[string]string{
		"no JSON":                `{"x`,
		"another server":         strings.Replace(testMCPConfig(testMCPToken), "paintbox", "other", 1),
		"a token to be expanded": testMCPConfig("${CLAUDE_CODE_OAUTH_TOKEN}"),
	} {
		if c := runMCPCall(t, echoLines(mcpInitOK, mcpSuccess), config, time.Minute); c.err == nil || c.args != "" {
			t.Errorf("%s: err %v, claude ran with %q", name, c.err, c.args)
		}
	}
	a := &LocalAgent{Exchange: "/exchange"}
	for _, path := range []string{"/etc/passwd", "/exchange/../etc/passwd", "/exchange", "mcp.json"} {
		if _, err := a.openMCP(MCPServer{Name: "paintbox", ConfigPath: path}); err == nil || !strings.Contains(err.Error(), "outside the exchange") {
			t.Errorf("%s: %v", path, err)
		}
	}
}

// TestParseResultErrors: an errors field of another shape leaves the result
// readable.
func TestParseResultErrors(t *testing.T) {
	res, err := ParseResult([]byte(`{"type":"result","subtype":"error_x","errors":[{"message":"m"}],"total_cost_usd":0.5}`))
	if err != nil || res.Subtype != "error_x" || res.CostUSD != 0.5 {
		t.Fatalf("%+v, %v", res, err)
	}
}
