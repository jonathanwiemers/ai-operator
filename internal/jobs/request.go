package jobs

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

const (
	maxBody       = 64 << 10
	maxPrompt     = 32768 // bytes; the CRD allows as many characters
	maxURL        = 2048
	maxTitle      = 120 // characters
	minMCPToken   = 16
	maxMCPToken   = 4096
	requestFields = "prompt, model, timeoutSeconds, maxCostUSD, mcp (name, url, token), webSearch, callbackUrl, title and link"
)

// The shapes of a request's values, next to those of the registry. The name
// and the URL are as the AgentJob CRD demands them.
var (
	keyPattern     = regexp.MustCompile(`^[!-~]{1,200}$`)
	mcpNamePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
	urlPattern     = regexp.MustCompile(`^https://[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?(:[0-9]{1,5})?([/?#][A-Za-z0-9._~:/?#\[\]@!&'()*+,;=%-]*)?$`)
	// The claude CLI expands ${VAR} in an MCP configuration
	// (https://code.claude.com/docs/en/mcp), so a token has no "$".
	mcpTokenPattern = regexp.MustCompile(`^[A-Za-z0-9._~+/=-]+$`)
)

// startRequest is the body of a request to start a job.
type startRequest struct {
	Prompt         string `json:"prompt"`
	Model          string `json:"model"`
	TimeoutSeconds int32  `json:"timeoutSeconds"`
	MaxCostUSD     string `json:"maxCostUSD"`
	MCP            struct {
		Name  string `json:"name"`
		URL   string `json:"url"`
		Token string `json:"token"`
	} `json:"mcp"`
	WebSearch   bool   `json:"webSearch"`
	CallbackURL string `json:"callbackUrl"`
	Title       string `json:"title"`
	Link        string `json:"link"`
}

// requestError is a request the app has to change. Its message never quotes
// the prompt, the key or the MCP token.
type requestError struct {
	status  int
	message string
}

func (e *requestError) Error() string { return e.message }

// malformed is a request of the wrong shape.
func malformed(format string, args ...any) error {
	return &requestError{http.StatusBadRequest, fmt.Sprintf(format, args...)}
}

// overLimit is a well-formed request the client may not make.
func overLimit(format string, args ...any) error {
	return &requestError{http.StatusUnprocessableEntity, fmt.Sprintf(format, args...)}
}

// parseStart reads the idempotency key and the body of a request and checks
// their shape.
func parseStart(w http.ResponseWriter, r *http.Request) (key string, req startRequest, err error) {
	keys := r.Header.Values("Idempotency-Key")
	if len(keys) != 1 || !keyPattern.MatchString(keys[0]) {
		return "", req, malformed("one Idempotency-Key header with 1 to 200 visible ASCII characters is required")
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return "", req, &requestError{http.StatusRequestEntityTooLarge, "the body is over the limit of 64 KiB"}
	}
	if err != nil {
		return "", req, malformed("the body could not be read")
	}
	if err := decodeStrict(body, &req); err != nil {
		return "", req, err
	}
	return keys[0], req, req.checkShape()
}

// decodeStrict decodes one JSON object without unknown fields and with
// nothing after it. The decoder's own errors may quote the body, so they are
// not passed on.
func decodeStrict(body []byte, into any) error {
	if !bytes.HasPrefix(bytes.TrimLeft(body, " \t\r\n"), []byte("{")) {
		return malformed("the body must be one JSON object")
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	err := dec.Decode(into)
	var wrongType *json.UnmarshalTypeError
	switch {
	case errors.As(err, &wrongType):
		return malformed("%s has the wrong type or is out of range", wrongType.Field)
	case err != nil && strings.HasPrefix(err.Error(), "json: unknown field "):
		return malformed("the body has an unknown field; the fields are %s", requestFields)
	case err != nil:
		return malformed("the body is not valid JSON")
	}
	if _, err := dec.Token(); err != io.EOF {
		return malformed("the body must be one JSON object with nothing after it")
	}
	return nil
}

// checkShape reports the first field that is missing or malformed.
func (r startRequest) checkShape() error {
	for _, f := range []struct {
		name    string
		missing bool
	}{
		{"prompt", r.Prompt == ""}, {"model", r.Model == ""}, {"timeoutSeconds", r.TimeoutSeconds == 0},
		{"maxCostUSD", r.MaxCostUSD == ""}, {"mcp.name", r.MCP.Name == ""}, {"mcp.url", r.MCP.URL == ""},
		{"mcp.token", r.MCP.Token == ""},
	} {
		if f.missing {
			return malformed("%s is required", f.name)
		}
	}
	switch n := len(r.MCP.Token); {
	case len(r.Prompt) > maxPrompt:
		return malformed("prompt is over the limit of %d bytes", maxPrompt)
	case !modelPattern.MatchString(r.Model):
		return malformed("model is not a model name")
	case !costPattern.MatchString(r.MaxCostUSD):
		return malformed(`maxCostUSD must be a decimal string with at most 4 decimals, e.g. "0.50"`)
	case !mcpNamePattern.MatchString(r.MCP.Name):
		return malformed("mcp.name must be a lowercase letter, then at most 31 lowercase letters, digits and hyphens")
	case n < minMCPToken || n > maxMCPToken || !mcpTokenPattern.MatchString(r.MCP.Token):
		return malformed("mcp.token must be %d to %d letters, digits and characters of ._~+/=-", minMCPToken, maxMCPToken)
	case urlHost(r.MCP.URL) == "":
		return malformed("mcp.url must be an https URL without user info or fragment")
	case r.CallbackURL != "" && urlHost(r.CallbackURL) == "":
		return malformed("callbackUrl must be an https URL without user info or fragment")
	case utf8.RuneCountInString(r.Title) > maxTitle || strings.ContainsFunc(r.Title, unicode.IsControl):
		return malformed("title must be at most %d characters without control characters", maxTitle)
	case r.Link != "" && urlHost(r.Link) == "":
		return malformed("link must be an https URL without user info or fragment")
	}
	return nil
}

// checkLimits reports the first of the client's limits the request exceeds.
func (r startRequest) checkLimits(c Client) error {
	timeout := time.Duration(r.TimeoutSeconds) * time.Second
	switch {
	case !slices.Contains(c.Models, r.Model):
		return overLimit("the model %s is not in this client's models", r.Model)
	case aiv1.CostOf(r.MaxCostUSD) <= 0:
		return overLimit("maxCostUSD must be above 0")
	case aiv1.CostOf(r.MaxCostUSD) > aiv1.CostOf(c.MaxCostUSD):
		return overLimit("maxCostUSD %s is over this client's limit of %s", r.MaxCostUSD, c.MaxCostUSD)
	case timeout < minTimeout:
		return overLimit("timeoutSeconds %d is under the minimum of %d", r.TimeoutSeconds, minTimeout/time.Second)
	case timeout > c.MaxTimeout:
		return overLimit("timeoutSeconds %d is over this client's limit of %d", r.TimeoutSeconds, c.MaxTimeout/time.Second)
	case !hostAllowed(c.MCPHosts, urlHost(r.MCP.URL)):
		return overLimit("the host %s is not in this client's mcpHosts", urlHost(r.MCP.URL))
	case r.WebSearch && !c.WebSearch:
		return overLimit("webSearch is not allowed for this client")
	case r.CallbackURL != "" && !hostAllowed(c.CallbackHosts, urlHost(r.CallbackURL)):
		return overLimit("the host %s is not in this client's callbackHosts", urlHost(r.CallbackURL))
	case r.Link != "" && !hostAllowed(c.MCPHosts, urlHost(r.Link)):
		// An owner clicks the link: it leads to the app and nowhere else.
		return overLimit("the host %s of link is not in this client's mcpHosts", urlHost(r.Link))
	}
	return nil
}

// urlHost returns the host of an https URL a job may use, in lower case and
// with a port other than 443, or "" for any other URL.
func urlHost(s string) string {
	if len(s) > maxURL || !urlPattern.MatchString(s) || strings.Contains(s, "#") {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil || u.User != nil {
		return ""
	}
	return withoutDefaultPort(strings.ToLower(u.Host))
}

func hostAllowed(allowed []string, host string) bool {
	return slices.ContainsFunc(allowed, func(h string) bool { return withoutDefaultPort(h) == host })
}

func withoutDefaultPort(host string) string { return strings.TrimSuffix(host, ":443") }
