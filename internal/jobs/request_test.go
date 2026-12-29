package jobs

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const mcpToken = "mcp-token-0123456789"

// startBody is a valid body with the field at path ("mcp.url") set to value,
// or removed when value is nil.
func startBody(path string, value any) string {
	mcp := map[string]any{"name": "paintbox", "url": "https://paintbox.example.com/mcp", "token": mcpToken}
	body := map[string]any{"prompt": "Design a postcard", "model": "sonnet", "timeoutSeconds": 300, "maxCostUSD": "0.50",
		"mcp": mcp, "callbackUrl": "https://paintbox.example.com/jobs/done"}
	m := body
	if name, ok := strings.CutPrefix(path, "mcp."); ok {
		m, path = mcp, name
	}
	if m[path] = value; value == nil {
		delete(m, path)
	}
	b, _ := json.Marshal(body)
	return string(b)
}

func limitedClient() Client {
	return Client{Name: "paintbox", Project: ObjectRef{Namespace: "agents", Name: "cards"}, Models: []string{"sonnet"},
		MCPHosts: []string{"paintbox.example.com", "tools.example.com:8443"}, CallbackHosts: []string{"paintbox.example.com:443"},
		MaxCostUSD: "1.00", MaxTimeout: 15 * time.Minute, MaxConcurrent: 1}
}

// check parses the request and checks it against the client's limits.
func check(c Client, body string, keys ...string) error {
	r := httptest.NewRequest(http.MethodPost, Path, strings.NewReader(body))
	for _, k := range keys {
		r.Header.Add("Idempotency-Key", k)
	}
	_, req, err := parseStart(httptest.NewRecorder(), r)
	if err != nil {
		return err
	}
	return req.checkLimits(c)
}

func wantRefusal(t *testing.T, name string, err error, status int, message string) {
	t.Helper()
	var re *requestError
	if !errors.As(err, &re) || re.status != status || !strings.Contains(re.message, message) {
		t.Errorf("%s: error %v; want %d with %q", name, err, status, message)
	} else if strings.Contains(re.message, mcpToken) {
		t.Errorf("%s: the message has the MCP token: %s", name, re.message)
	}
}

func TestStartRequestAccepted(t *testing.T) {
	for _, tc := range []struct {
		path  string
		value any
	}{
		{"callbackUrl", nil}, {"webSearch", false},
		{"prompt", strings.Repeat("x", maxPrompt)},
		{"maxCostUSD", "1.00"}, {"maxCostUSD", "1"}, {"maxCostUSD", "0.0001"},
		{"timeoutSeconds", 10}, {"timeoutSeconds", 900},
		{"mcp.url", "https://PaintBox.example.com/mcp"}, {"mcp.url", "https://paintbox.example.com:443/mcp"},
		{"mcp.url", "https://tools.example.com:8443"},
		{"title", strings.Repeat("ü", maxTitle)}, {"title", ""}, {"link", ""}, {"link", "https://paintbox.example.com/projects/7?tab=drafts"},
		{"mcp.token", strings.Repeat("a", 16)}, {"mcp.token", strings.Repeat("a", 4096)},
	} {
		if err := check(limitedClient(), startBody(tc.path, tc.value), strings.Repeat("k", 200)); err != nil {
			t.Errorf("%s = %.60v: %v", tc.path, tc.value, err)
		}
	}
}

func TestStartRequestMalformed(t *testing.T) {
	c, valid := limitedClient(), startBody("prompt", "x")
	for name, keys := range map[string][]string{
		"no key": nil, "empty key": {""}, "long key": {strings.Repeat("k", 201)}, "space": {"a b"}, "not ASCII": {"ü"}, "two keys": {"a", "b"},
	} {
		wantRefusal(t, name, check(c, valid, keys...), 400, "Idempotency-Key")
	}
	wantRefusal(t, "too large", check(c, valid+strings.Repeat(" ", maxBody), "k"), 413, "64 KiB")
	for body, message := range map[string]string{
		"": "one JSON object", "null": "one JSON object", "[" + valid + "]": "one JSON object", "{": "not valid JSON",
		valid + "{}": "nothing after it", valid + "x": "nothing after it",
		startBody(mcpToken, 1): "unknown field", startBody("mcp."+mcpToken, 1): "unknown field",
	} {
		wantRefusal(t, body, check(c, body, "k"), 400, message)
	}
	for _, path := range []string{"prompt", "model", "timeoutSeconds", "maxCostUSD", "mcp.name", "mcp.url", "mcp.token"} {
		wantRefusal(t, "no "+path, check(c, startBody(path, nil), "k"), 400, path+" is required")
	}
	wantRefusal(t, "no mcp", check(c, startBody("mcp", nil), "k"), 400, "mcp.name is required")
	for path, values := range map[string][]any{
		"prompt":         {strings.Repeat("x", maxPrompt+1), 1},
		"model":          {"-p", "son net"},
		"timeoutSeconds": {"300", 1.5, int64(1) << 40},
		"webSearch":      {"true", 1},
		"maxCostUSD":     {"-1", "1e1", "0.12345", 0.5},
		"mcp.name":       {"Paintbox", "paint_box", strings.Repeat("a", 33)},
		"mcp.token":      {strings.Repeat("a", 15), strings.Repeat("a", 4097), "${ANTHROPIC_API_KEY}", mcpToken + "\n"},
		"mcp.url": {"http://paintbox.example.com", "https://user@paintbox.example.com", "https://paintbox.example.com#x", "https://",
			"https://paintbox.example.com/${HOME}", "https://paintbox.example.com/%zz", "https://paintbox.example.com/" + strings.Repeat("a", maxURL)},
		"callbackUrl": {"http://paintbox.example.com", "https://paintbox.example.com:x@evil.test/", "/done"},
		"title":       {strings.Repeat("ü", maxTitle+1), "a\nb", "a\x00b", "a\u0085b", 1},
		"link":        {"http://paintbox.example.com", "javascript:alert(1)", "https://user@paintbox.example.com", "/projects/7"},
	} {
		for _, v := range values {
			wantRefusal(t, path, check(c, startBody(path, v), "k"), 400, path)
		}
	}
}

func TestStartRequestOverLimit(t *testing.T) {
	for _, tc := range []struct {
		path    string
		value   any
		message string
	}{
		{"model", "opus", "the model opus is not in this client's models"},
		{"maxCostUSD", "2.00", "maxCostUSD 2.00 is over this client's limit of 1.00"},
		{"maxCostUSD", "1.0001", "maxCostUSD 1.0001 is over this client's limit of 1.00"},
		{"maxCostUSD", "0.00", "maxCostUSD must be above 0"},
		{"timeoutSeconds", 9, "timeoutSeconds 9 is under the minimum of 10"},
		{"timeoutSeconds", 901, "timeoutSeconds 901 is over this client's limit of 900"},
		{"mcp.url", "https://evil.example/mcp", "the host evil.example is not in this client's mcpHosts"},
		{"mcp.url", "https://paintbox.example.com.evil.test", "the host paintbox.example.com.evil.test is not"},
		{"mcp.url", "https://evil.test?@paintbox.example.com/", "the host evil.test is not"},
		{"mcp.url", "https://paintbox.example.com:8443", "the host paintbox.example.com:8443 is not"},
		{"mcp.url", "https://tools.example.com", "the host tools.example.com is not"},
		{"link", "https://evil.example/", "the host evil.example of link is not in this client's mcpHosts"},
		{"webSearch", true, "webSearch is not allowed for this client"},
		{"callbackUrl", "https://tools.example.com:8443/", "the host tools.example.com:8443 is not in this client's callbackHosts"},
	} {
		wantRefusal(t, tc.path, check(limitedClient(), startBody(tc.path, tc.value), "k"), 422, tc.message)
	}
	c := limitedClient()
	c.CallbackHosts = nil
	wantRefusal(t, "no callbackHosts", check(c, startBody("model", "sonnet"), "k"), 422, "callbackHosts")
}
