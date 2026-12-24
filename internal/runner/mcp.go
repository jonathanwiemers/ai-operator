package runner

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/jonathanwiemers/ai-operator/internal/streamjson"
	"github.com/jonathanwiemers/ai-operator/internal/textutil"
)

// mcpEnv is the extra environment of a call with an MCP server.
//
// The discovery cache could report a server as "pending" at the init line
// (https://code.claude.com/docs/en/mcp). File mentions are expanded by the
// CLI itself, also without any tools: "@/some/file" in the prompt of an app
// would put that file of the agent container into the model's context
// (https://code.claude.com/docs/en/env-vars, seen with 2.1.354).
var mcpEnv = []string{"MCP_DISCOVERY_CACHE=0", "CLAUDE_CODE_DISABLE_FILE_MENTIONS=1"}

// validMCPToken reports whether a bearer token matches
// ^[A-Za-z0-9._~+/=-]{16,4096}$ (a repeat count Go's regexp refuses): nothing
// the CLI would expand (${VAR}), nothing that breaks the header or a JSON
// string.
func validMCPToken(token string) bool {
	return len(token) >= 16 && len(token) <= 4096 && mcpTokenChars.MatchString(token)
}

var mcpTokenChars = regexp.MustCompile(`^[A-Za-z0-9._~+/=-]+$`)

const bearerPrefix = "Bearer "

// mcpConfig is claude's MCP configuration file.
type mcpConfig struct {
	Servers map[string]mcpServerConfig `json:"mcpServers"`
}

type mcpServerConfig struct {
	Type    string            `json:"type"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
}

// openMCP checks that the server's configuration is a file inside the
// exchange directory and returns the server with the token read from it.
func (a *LocalAgent) openMCP(m MCPServer) (*MCPServer, error) {
	if err := a.checkPath(m.ConfigPath); err != nil {
		return nil, fmt.Errorf("MCP configuration: %w", err)
	}
	b, err := os.ReadFile(m.ConfigPath)
	if err != nil {
		return nil, fmt.Errorf("reading the MCP configuration: %w", err)
	}
	var cfg mcpConfig
	if json.Unmarshal(b, &cfg) != nil {
		return nil, errors.New("the MCP configuration is not valid JSON")
	}
	token, ok := strings.CutPrefix(cfg.Servers[m.Name].Headers["Authorization"], bearerPrefix)
	if !ok || !validMCPToken(token) {
		return nil, fmt.Errorf("the MCP configuration has no usable bearer token for the server %q", m.Name)
	}
	m.token = token
	return &m, nil
}

// scrub takes the server's token out of CLI output. It works on whole lines,
// before anything cuts them: a part of a cut token is not found any more.
func (m *MCPServer) scrub(out []byte) []byte {
	if m == nil || m.token == "" {
		return out
	}
	return bytes.ReplaceAll(out, []byte(m.token), []byte(textutil.RedactedText))
}

// redact takes the token out of a call's texts and its error.
func (m *MCPServer) redact(res *Result, err error) (*Result, error) {
	if res != nil {
		res.Text = textutil.Redact(res.Text, m.token)
		for i, e := range res.Errors {
			res.Errors[i] = textutil.Redact(e, m.token)
		}
	}
	if err != nil && strings.Contains(err.Error(), m.token) {
		err = errors.New(textutil.Redact(err.Error(), m.token))
	}
	return res, err
}

// unreachable starts the error of a call whose server did not connect.
func (m *MCPServer) unreachable() string {
	return fmt.Sprintf("the MCP server %s is not reachable", m.Name)
}

// checkInit returns an error when line is claude's init line and does not
// list the server as connected. A server whose configuration the CLI refused
// is not listed at all.
func (m *MCPServer) checkInit(line []byte) error {
	if m == nil {
		return nil
	}
	if ev := streamjson.ParseEvent(line); ev.Type != "system" || ev.Subtype != "init" {
		return nil
	}
	var init struct {
		Servers []struct {
			Name   string `json:"name"`
			Status string `json:"status"`
		} `json:"mcp_servers"`
	}
	_ = json.Unmarshal(line, &init) // unreadable: not listed
	status := "not listed by the CLI"
	for _, s := range init.Servers {
		if s.Name != m.Name {
			continue
		}
		if s.Status == "connected" {
			return nil
		}
		status = textutil.Truncate(s.Status, 100)
	}
	return fmt.Errorf("%s (%s)", m.unreachable(), status)
}
