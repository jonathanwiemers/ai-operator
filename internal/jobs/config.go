// Package jobs holds the registry of the apps (clients) that may start agent
// jobs, and what each of them may ask for.
package jobs

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"sigs.k8s.io/yaml"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// The range of a client's maxTimeout, as the AgentJob CRD limits
// spec.timeoutSeconds.
const (
	minTimeout = 10 * time.Second
	maxTimeout = 24 * time.Hour
)

// The shapes the AgentJob CRD demands of the same values (spec.client,
// spec.model, spec.maxCostUSD): a client that passes here can start jobs.
var (
	namePattern  = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,28}[a-z0-9])?$`)
	modelPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@+\[\]-]{0,199}$`)
	costPattern  = regexp.MustCompile(`^[0-9]{1,6}(\.[0-9]{1,4})?$`)
)

// hostPattern is an exact lowercase host name with an optional port.
var hostPattern = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*)(?::([1-9][0-9]{0,4}))?$`)

// Config is the registry of job clients.
type Config struct {
	Clients []Client `json:"clients"`
}

// Client is an app that may start agent jobs, and its limits.
type Client struct {
	Name string `json:"name"`
	// TokenSecret holds the bearer token the client authenticates with.
	TokenSecret SecretKey `json:"tokenSecret"`
	// Project is the AgentProject whose credentials, image and engine the
	// client's jobs use.
	Project ObjectRef `json:"project"`
	// Models the client may ask for.
	Models []string `json:"models"`
	// MCPHosts and CallbackHosts are the exact hosts, with an optional port,
	// of the URLs the client may give. Without callback hosts it may not ask
	// for callbacks.
	MCPHosts      []string `json:"mcpHosts"`
	CallbackHosts []string `json:"callbackHosts"`
	// MaxCostUSD is the most one job may cost, a decimal string.
	MaxCostUSD string `json:"maxCostUSD"`
	// MaxTimeout is the longest one job may run.
	MaxTimeout time.Duration `json:"-"`
	// MaxConcurrent is how many of the client's jobs run at once.
	MaxConcurrent int `json:"maxConcurrent"`
}

// SecretKey names a key of a Secret.
type SecretKey struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Key       string `json:"key"`
}

// ObjectRef names an object in a namespace.
type ObjectRef struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

// fileClient is a client as the file has it: maxTimeout is text there, so
// that a wrong one is reported with the client's name.
type fileClient struct {
	Client
	MaxTimeout string `json:"maxTimeout"`
}

// Load reads the clients file at path, strictly: unknown keys and invalid
// values are errors.
func Load(path string) (*Config, error) {
	b, err := os.ReadFile(path) // #nosec G304 -- a file named by the operator's configuration, set by the cluster admin
	if err != nil {
		return nil, err
	}
	return Parse(b)
}

// Parse parses a clients file, see Load. It reports all invalid values of the
// file together, each with its client and field; a file of the wrong shape (an
// unknown key, a number where text belongs) fails before that, in the decoder.
func Parse(b []byte) (*Config, error) {
	var file struct {
		Clients []fileClient `json:"clients"`
	}
	if err := yaml.UnmarshalStrict(b, &file); err != nil {
		return nil, fmt.Errorf("jobs: %w", err)
	}
	if len(file.Clients) == 0 {
		return nil, errors.New("jobs: clients: at least one client is required")
	}
	c := &Config{}
	var errs []error
	for i, f := range file.Clients {
		label := strconv.Quote(f.Name)
		if f.Name == "" {
			label = fmt.Sprintf("#%d", i+1)
		}
		report := func(field, format string, args ...any) {
			errs = append(errs, fmt.Errorf("jobs: client %s: %s: %s", label, field, fmt.Sprintf(format, args...)))
		}
		if _, taken := c.Client(f.Name); taken && f.Name != "" {
			report("name", "is used by more than one client")
		}
		c.Clients = append(c.Clients, f.check(report))
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return c, nil
}

// Client returns the client called name.
func (c *Config) Client(name string) (Client, bool) {
	for _, cl := range c.Clients {
		if cl.Name == name {
			return cl, true
		}
	}
	return Client{}, false
}

// check returns the client with its timeout parsed and reports every invalid
// field.
func (f fileClient) check(report func(field, format string, args ...any)) Client {
	c := f.Client
	const required = "is required"
	for _, v := range [][2]string{
		{"name", c.Name},
		{"tokenSecret.namespace", c.TokenSecret.Namespace}, {"tokenSecret.name", c.TokenSecret.Name}, {"tokenSecret.key", c.TokenSecret.Key},
		{"project.namespace", c.Project.Namespace}, {"project.name", c.Project.Name},
		{"maxCostUSD", c.MaxCostUSD}, {"maxTimeout", f.MaxTimeout},
	} {
		if strings.TrimSpace(v[1]) == "" {
			report(v[0], required)
		}
	}
	if c.Name != "" && !namePattern.MatchString(c.Name) {
		report("name", "must be at most 30 lowercase letters, digits and inner hyphens")
	}
	if len(c.Models) == 0 {
		report("models", required)
	}
	for _, m := range c.Models {
		if !modelPattern.MatchString(m) {
			report("models", "%q is not a model name", m)
		}
	}
	if len(c.MCPHosts) == 0 {
		report("mcpHosts", required)
	}
	for _, l := range []struct {
		field string
		hosts []string
	}{{"mcpHosts", c.MCPHosts}, {"callbackHosts", c.CallbackHosts}} {
		for _, h := range l.hosts {
			if !exactHost(h) {
				report(l.field, "%q is not an exact host name", h)
			}
		}
	}
	if c.MaxCostUSD != "" && (!costPattern.MatchString(c.MaxCostUSD) || aiv1.CostOf(c.MaxCostUSD) <= 0) {
		report("maxCostUSD", "%q is not a cost in USD above 0 with at most 4 decimals, e.g. \"1.00\"", c.MaxCostUSD)
	}
	if f.MaxTimeout != "" {
		d, err := time.ParseDuration(f.MaxTimeout)
		if err != nil || d < minTimeout || d > maxTimeout {
			report("maxTimeout", "%q is not a duration from 10s to 24h, e.g. 15m", f.MaxTimeout)
		}
		c.MaxTimeout = d
	}
	if c.MaxConcurrent < 1 {
		report("maxConcurrent", "must be at least 1")
	}
	return c
}

// exactHost reports whether h is an exact lowercase host name with an
// optional port: no scheme, path, wildcard, user info or spaces.
func exactHost(h string) bool {
	m := hostPattern.FindStringSubmatch(h)
	if m == nil || len(m[1]) > 253 {
		return false
	}
	port, _ := strconv.Atoi(m[len(m)-1]) // no port is 0
	return port <= 65535
}
