package jobs

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	"sigs.k8s.io/yaml"
)

const example = `clients:
  - name: paintbox
    tokenSecret: {namespace: ai-operator-system, name: paintbox-jobs, key: token}
    callbackSecret: {namespace: ai-operator-system, name: paintbox-jobs, key: callback}
    project: {namespace: agents, name: paintbox}
    models: [sonnet]
    mcpHosts: [paintbox.example.com]
    callbackHosts: [paintbox.example.com]
    maxCostUSD: "1.00"
    maxTimeout: 15m
    maxConcurrent: 2
`

func TestLoadExample(t *testing.T) {
	path := filepath.Join(t.TempDir(), "clients.yaml")
	if err := os.WriteFile(path, []byte(example), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	want := Client{
		Name:           "paintbox",
		TokenSecret:    &SecretKey{Namespace: "ai-operator-system", Name: "paintbox-jobs", Key: "token"},
		CallbackSecret: &SecretKey{Namespace: "ai-operator-system", Name: "paintbox-jobs", Key: "callback"},
		Project:        ObjectRef{Namespace: "agents", Name: "paintbox"},
		Models:         []string{"sonnet"},
		MCPHosts:       []string{"paintbox.example.com"},
		CallbackHosts:  []string{"paintbox.example.com"},
		MaxCostUSD:     "1.00",
		MaxTimeout:     15 * time.Minute,
		MaxConcurrent:  2,
	}
	if c, err := parse([]byte(edit(t, "callbackHosts", "webSearch: true\n    callbackHosts: [paintbox.example.com]"))); err != nil || !c.Clients[0].WebSearch {
		t.Errorf("webSearch: true is not read: %+v, %v", c, err)
	}
	if got, ok := c.Client("paintbox"); !ok || !reflect.DeepEqual(got, want) {
		t.Errorf("client %+v, %v; want %+v", got, ok, want)
	}
	if _, ok := c.Client("other"); ok {
		t.Error("found a client that is not registered")
	}
	if _, err := Load(path + ".missing"); err == nil {
		t.Error("a missing file loaded")
	}
}

// edit is the example with the line of field replaced; "" removes it.
func edit(t *testing.T, field, line string) string {
	t.Helper()
	lines := strings.Split(example, "\n")
	for i, l := range lines {
		if rest, ok := strings.CutPrefix(strings.TrimLeft(l, " -"), field+":"); ok && rest != "" {
			indent := l[:len(l)-len(strings.TrimLeft(l, " -"))]
			if line == "" {
				return strings.Join(append(lines[:i:i], lines[i+1:]...), "\n")
			}
			lines[i] = indent + line
			return strings.Join(lines, "\n")
		}
	}
	t.Fatalf("no field %s in the example", field)
	return ""
}

// oidcLine is a complete oidc login with the issuer.
func oidcLine(issuer string) string {
	return `oidc: {issuer: "` + issuer + `", audience: "312345678901234567", subject: "298765432109876543"}`
}

func TestParseAccepts(t *testing.T) {
	for name, tc := range map[string]struct{ field, line string }{
		"no callback hosts": {"callbackHosts", ""},
		"oidc":              {"tokenSecret", oidcLine("https://login.example.com")},
		"issuer with path":  {"tokenSecret", oidcLine("https://login.example.com:8443/realms/apps/")},
		"port":              {"mcpHosts", `mcpHosts: ["app.example.com:8443", localhost]`},
		"smallest cost":     {"maxCostUSD", `maxCostUSD: "0.0001"`},
		"shortest timeout":  {"maxTimeout", "maxTimeout: 10s"},
		"longest timeout":   {"maxTimeout", "maxTimeout: 24h"},
		"longest name":      {"name", "name: " + strings.Repeat("a", 30)},
	} {
		if _, err := parse([]byte(edit(t, tc.field, tc.line))); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestParseRefuses(t *testing.T) {
	const (
		paintbox  = `jobs: client "paintbox": `
		noLogin   = "exactly one login is required, tokenSecret or oidc"
		badIssuer = "oidc.issuer: must be an https URL without user info, query or fragment"
	)
	for name, tc := range map[string]struct{ field, line, want string }{
		"empty name":            {"name", `name: ""`, `jobs: client #1: name: is required`},
		"invalid name":          {"name", "name: Paint_Box", `jobs: client "Paint_Box": name: must be`},
		"long name":             {"name", "name: " + strings.Repeat("a", 31), "name: must be"},
		"no token secret":       {"tokenSecret", "", paintbox + noLogin},
		"empty login":           {"tokenSecret", "tokenSecret:", paintbox + noLogin},
		"both logins":           {"tokenSecret", "tokenSecret: {namespace: a, name: b, key: c}\n    " + oidcLine("https://login.example.com"), paintbox + noLogin},
		"empty token secret":    {"tokenSecret", "tokenSecret: {}", paintbox + "tokenSecret.name: is required"},
		"no issuer":             {"tokenSecret", `oidc: {audience: a, subject: b}`, paintbox + "oidc.issuer: is required"},
		"no audience":           {"tokenSecret", `oidc: {issuer: "https://a", subject: b}`, paintbox + "oidc.audience: is required"},
		"no subject":            {"tokenSecret", `oidc: {issuer: "https://a", audience: b}`, paintbox + "oidc.subject: is required"},
		"http issuer":           {"tokenSecret", oidcLine("http://login.example.com"), paintbox + badIssuer},
		"issuer with user":      {"tokenSecret", oidcLine("https://me:pw@login.example.com"), paintbox + badIssuer},
		"issuer with query":     {"tokenSecret", oidcLine("https://login.example.com?a=b"), paintbox + badIssuer},
		"issuer, empty query":   {"tokenSecret", oidcLine("https://login.example.com?"), paintbox + badIssuer},
		"issuer with fragment":  {"tokenSecret", oidcLine("https://login.example.com#a"), paintbox + badIssuer},
		"issuer without host":   {"tokenSecret", oidcLine("https:///a"), paintbox + badIssuer},
		"issuer with a space":   {"tokenSecret", oidcLine("https://login.example.com/a "), paintbox + badIssuer},
		"unknown oidc key":      {"tokenSecret", "oidc: {clientID: a}", `clientID`},
		"no callback secret":    {"callbackSecret", "", paintbox + "callbackSecret: is required with callbackHosts"},
		"no callback key":       {"callbackSecret", "callbackSecret: {namespace: a, name: b}", paintbox + "callbackSecret.key: is required"},
		"no token key":          {"tokenSecret", "tokenSecret: {namespace: a, name: b}", paintbox + "tokenSecret.key: is required"},
		"no token namespace":    {"tokenSecret", "tokenSecret: {name: b, key: c}", paintbox + "tokenSecret.namespace: is required"},
		"no project":            {"project", "", paintbox + "project.name: is required"},
		"no project namespace":  {"project", "project: {name: a}", paintbox + "project.namespace: is required"},
		"no models":             {"models", "", paintbox + "models: is required"},
		"empty model":           {"models", `models: [sonnet, ""]`, paintbox + `models: "" is not a model name`},
		"model like a flag":     {"models", `models: ["-p"]`, paintbox + `models: "-p" is not a model name`},
		"no MCP hosts":          {"mcpHosts", "", paintbox + "mcpHosts: is required"},
		"no cost":               {"maxCostUSD", "", paintbox + "maxCostUSD: is required"},
		"cost 0":                {"maxCostUSD", `maxCostUSD: "0.00"`, paintbox + `maxCostUSD: "0.00" is not`},
		"negative cost":         {"maxCostUSD", `maxCostUSD: "-1"`, paintbox + `maxCostUSD: "-1" is not`},
		"cost in words":         {"maxCostUSD", "maxCostUSD: NaN dollars", paintbox + `maxCostUSD: "NaN dollars" is not`},
		"unquoted cost":         {"maxCostUSD", "maxCostUSD: 1.00", "clients.0.maxCostUSD of type string"},
		"no timeout":            {"maxTimeout", "", paintbox + "maxTimeout: is required"},
		"timeout too short":     {"maxTimeout", "maxTimeout: 9s", paintbox + `maxTimeout: "9s" is not`},
		"timeout too long":      {"maxTimeout", "maxTimeout: 24h1s", paintbox + `maxTimeout: "24h1s" is not`},
		"timeout without unit":  {"maxTimeout", "maxTimeout: 900", paintbox + `maxTimeout: "900" is not`},
		"no concurrency":        {"maxConcurrent", "", paintbox + "maxConcurrent: must be at least 1"},
		"concurrency 0":         {"maxConcurrent", "maxConcurrent: 0", paintbox + "maxConcurrent: must be at least 1"},
		"unknown client key":    {"maxConcurrent", "maxParallel: 2", `unknown field "maxParallel"`},
		"unknown secret key":    {"tokenSecret", "tokenSecret: {namespace: a, name: b, key: c, value: d}", "value"},
		"wrong type":            {"maxConcurrent", "maxConcurrent: many", "maxConcurrent"},
		"wildcard callback":     {"callbackHosts", `callbackHosts: ["*.example.com"]`, paintbox + `callbackHosts: "*.example.com" is not an exact host name`},
		"wildcard MCP, exactly": {"mcpHosts", `mcpHosts: ["*.example.com"]`, paintbox + `mcpHosts: "*.example.com" is not an exact host name`},
	} {
		c, err := parse([]byte(edit(t, tc.field, tc.line)))
		if err == nil || c != nil || !strings.HasPrefix(err.Error(), "jobs: ") || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error %v, want %q", name, err, tc.want)
		}
		if err != nil && strings.Contains(err.Error(), "me:pw") {
			t.Errorf("%s: the error quotes the issuer's user info: %v", name, err)
		}
	}
	for _, file := range []string{"", "clients: []", "clients:"} {
		if _, err := parse([]byte(file)); err == nil || !strings.Contains(err.Error(), "at least one client") {
			t.Errorf("file %q: error %v", file, err)
		}
	}
	if _, err := parse([]byte(example + "enabled: true\n")); err == nil || !strings.Contains(err.Error(), "enabled") {
		t.Errorf("unknown key: error %v", err)
	}
}

func TestExactHost(t *testing.T) {
	for _, h := range []string{
		"", " ", "App.example.com", "https://app.example.com", "app.example.com/", "app.example.com/mcp", "*", "user@app.example.com",
		"app.example.com ", "app .example.com", "app.example.com\n", "app..example.com", ".example.com", "app.example.com.", "-app.example.com",
		"app-.example.com", "app_1.example.com", "app.example.com:", "app.example.com:0", "app.example.com:65536", "app.example.com:https",
		"app.example.com:443:443", "[::1]", strings.Repeat("a", 64) + ".com", strings.Repeat("a.", 127) + "a",
	} {
		if exactHost(h) {
			t.Errorf("%q passed as an exact host name", h)
		}
	}
	for _, h := range []string{"app.example.com", "a", "app-1.example.com:65535", "app.example.com:443"} {
		if !exactHost(h) {
			t.Errorf("%q refused", h)
		}
	}
}

// Two clients must not share a login; the error names both.
func TestParseRefusesSharedLogins(t *testing.T) {
	const login = `oidc: {issuer: "https://login.example.com", audience: "1", subject: "2"}`
	for name, tc := range map[string]struct{ first, second, want string }{
		"token secret":   {"tokenSecret: {namespace: a, name: b, key: c}", "tokenSecret: {namespace: a, name: b, key: c}", `tokenSecret: is also the login of client "paintbox"`},
		"other key":      {"tokenSecret: {namespace: a, name: b, key: c}", "tokenSecret: {namespace: a, name: b, key: d}", ""},
		"oidc":           {login, login, `oidc: is also the login of client "paintbox"`},
		"other audience": {login, strings.Replace(login, `"1"`, `"3"`, 1), `oidc: is also the login of client "paintbox"`},
		"other subject":  {login, strings.Replace(login, `"2"`, `"3"`, 1), ""},
		"other issuer":   {login, strings.Replace(login, "login.", "id.", 1), ""},
	} {
		second := strings.Replace(edit(t, "tokenSecret", tc.second), "name: paintbox\n", "name: gallery\n", 1)
		_, err := parse([]byte(edit(t, "tokenSecret", tc.first) + strings.TrimPrefix(second, "clients:\n")))
		want := `jobs: client "gallery": ` + tc.want
		if tc.want == "" && err != nil || tc.want != "" && (err == nil || err.Error() != want) {
			t.Errorf("%s: error %v, want %q", name, err, tc.want)
		}
	}
}

// All errors of a file come together, each with its client.
func TestParseReportsAllErrors(t *testing.T) {
	second := strings.TrimPrefix(example, "clients:\n")
	_, err := parse([]byte(strings.Replace(edit(t, "maxCostUSD", `maxCostUSD: "0"`), "15m", "2d", 1) + second +
		strings.Replace(strings.Replace(second, "paintbox", "gallery", 1), "maxConcurrent: 2", "maxConcurrent: -1", 1)))
	if err == nil {
		t.Fatal("no error")
	}
	lines := strings.Split(err.Error(), "\n")
	want := []string{
		`jobs: client "paintbox": maxCostUSD: "0" is not`,
		`jobs: client "paintbox": maxTimeout: "2d" is not`,
		`jobs: client "paintbox": name: is used by more than one client`,
		`jobs: client "paintbox": tokenSecret: is also the login of client "paintbox"`,
		`jobs: client "gallery": maxConcurrent: must be at least 1`,
		`jobs: client "gallery": tokenSecret: is also the login of client "paintbox"`,
	}
	if len(lines) != len(want) {
		t.Fatalf("errors:\n%v", err)
	}
	for i := range want {
		if !strings.HasPrefix(lines[i], want[i]) {
			t.Errorf("error %d is %q, want %q", i, lines[i], want[i])
		}
	}
}

// The registry accepts the names, models and costs the CRD accepts.
func TestPatternsMatchCRD(t *testing.T) {
	data, err := os.ReadFile("../../config/crd/bases/ai.wiemers.me_agentjobs.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var crd apiextensionsv1.CustomResourceDefinition
	if err := yaml.Unmarshal(data, &crd); err != nil {
		t.Fatal(err)
	}
	props := crd.Spec.Versions[0].Schema.OpenAPIV3Schema.Properties["spec"].Properties
	for field, got := range map[string]string{
		"client": namePattern.String(), "model": modelPattern.String(), "maxCostUSD": costPattern.String(),
	} {
		if want := props[field].Pattern; got != want {
			t.Errorf("%s: pattern %s, the CRD has %s", field, got, want)
		}
	}
	mcp := props["mcp"].Properties
	if mcp["name"].Pattern != mcpNamePattern.String() || mcp["url"].Pattern != urlPattern.String() || *mcp["url"].MaxLength != maxURL {
		t.Errorf("mcp: the CRD has %+v", mcp)
	}
	if link, title := props["link"], props["title"]; link.Pattern != urlPattern.String() || *title.MaxLength != maxTitle {
		t.Errorf("the CRD has title %+v and link %+v", title, link)
	}
	if p := props["timeoutSeconds"]; *p.Minimum != minTimeout.Seconds() || *p.Maximum != maxTimeout.Seconds() {
		t.Errorf("timeoutSeconds: the CRD has %v to %v", *p.Minimum, *p.Maximum)
	}
}
