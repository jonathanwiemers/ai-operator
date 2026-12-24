package v1alpha1

import (
	"context"
	"strings"
	"testing"
	"time"

	"k8s.io/apiextensions-apiserver/pkg/apiserver/schema/cel"
	"k8s.io/apimachinery/pkg/util/validation/field"
)

// jobSample is the AgentJob sample with the field at path (below spec) set to
// value, or removed when value is nil.
func jobSample(t *testing.T, path string, value any) map[string]any {
	t.Helper()
	obj := readSample(t, "agentjob.yaml", func(s string) string { return s })
	spec(obj)["timeoutSeconds"] = int64(600) // the API server keeps integers, the YAML reader does not
	if path == "" {
		return obj
	}
	m, keys := spec(obj), strings.Split(path, ".")
	for _, k := range keys[:len(keys)-1] {
		m = m[k].(map[string]any)
	}
	if last := keys[len(keys)-1]; value == nil {
		delete(m, last)
	} else {
		m[last] = value
	}
	return obj
}

func TestJobSchemaAdmits(t *testing.T) {
	crd := loadCRD(t, "agentjobs")
	for name, tc := range map[string]struct {
		path  string
		value any
	}{
		"sample":            {"", nil},
		"no callback":       {"callbackURL", nil},
		"longest prompt":    {"prompt", strings.Repeat("ü", 32768)},
		"one letter client": {"client", "p"},
		"longest client":    {"client", strings.Repeat("a", 30)},
		"model with suffix": {"model", "us.anthropic.claude-x-v1:0[1m]"},
		"whole dollars":     {"maxCostUSD", "2"},
		"shortest timeout":  {"timeoutSeconds", int64(10)},
		"longest timeout":   {"timeoutSeconds", int64(86400)},
		"port and query":    {"mcp.url", "https://app.example.com:8443/mcp?a=b%20c&at=x@y"},
		"host only":         {"mcp.url", "https://app.example.com"},
	} {
		if _, errs := crd.admit(jobSample(t, tc.path, tc.value)); len(errs) > 0 {
			t.Errorf("%s: %v", name, errs)
		}
	}
}

func TestJobSchemaRejects(t *testing.T) {
	crd := loadCRD(t, "agentjobs")
	rejects := func(path string, value any) {
		t.Helper()
		if _, errs := crd.admit(jobSample(t, path, value)); !strings.Contains(strings.Join(errs, "\n"), "spec."+path) {
			t.Errorf("%s = %.60v: errors %.200v, want one on the field", path, value, errs)
		}
	}
	for path, values := range map[string][]any{
		"projectRef":         {nil, ""},
		"client":             {nil, "", "Paintbox", "paint_box", "-paintbox", "paintbox-", strings.Repeat("a", 31)},
		"prompt":             {nil, "", strings.Repeat("x", 32769)},
		"model":              {nil, "", "-p", "son net", "sonnet;x", strings.Repeat("a", 201)},
		"timeoutSeconds":     {nil, int64(9), int64(86401), "600"},
		"maxCostUSD":         {nil, "", "-1", "1.", ".5", "0.12345", "1234567", "1e3", "$1", 0.5},
		"mcp":                {nil},
		"mcp.name":           {nil, "", "Paintbox", "paint_box", "1paintbox", strings.Repeat("a", 33)},
		"mcp.tokenSecretRef": {nil},
		"mcp.url":            {nil},
		"mcp.token":          {"secret"},
		"effort":             {"high"},
	} {
		for _, v := range values {
			rejects(path, v)
		}
	}
	for _, path := range []string{"mcp.url", "callbackURL"} {
		for _, v := range []string{
			"",
			"https://",
			"http://paintbox.example.com/mcp",
			"HTTPS://paintbox.example.com/mcp",
			"https:///mcp",
			"https://user@paintbox.example.com/mcp",
			"https://user:pass@paintbox.example.com/mcp",
			"https://paintbox.example.com:443@evil.example.com/mcp",
			`https://evil.example.com\@paintbox.example.com/mcp`,
			"https://paintbox.example.com/a b",
			"https://paintbox.example.com/mcp\n",
			"https://paintbox.example.com/\u00a0",
			"https://paintbox.example.com/${CLAUDE_CODE_OAUTH_TOKEN}",
			"https://${CLAUDE_CODE_OAUTH_TOKEN}.example.com/",
			"https://paintbox.example.com/$HOME",
			"https://paintbox.example.com/{id}",
			"https://paintbox.example.com/" + strings.Repeat("a", 2048),
		} {
			rejects(path, v)
		}
	}
	if _, errs := crd.admit(map[string]any{"metadata": map[string]any{"name": "x"}}); !strings.Contains(strings.Join(errs, "\n"), "spec in body is required") {
		t.Errorf("job without spec: errors %v", errs)
	}
}

// TestJobSpecImmutable evaluates the transition rule on AgentJobSpec like the
// API server does on update.
func TestJobSpecImmutable(t *testing.T) {
	crd := loadCRD(t, "agentjobs")
	if v := crd.structural.Properties["spec"].XValidations; len(v) != 1 || v[0].Rule != "self == oldSelf" || v[0].Message != "spec is immutable" {
		t.Fatalf("rule: %+v", v)
	}
	validator := cel.NewValidator(crd.structural, true, 1_000_000)
	if validator == nil {
		t.Fatal("no CEL validator for the CRD")
	}
	withStatus := jobSample(t, "", nil)
	withStatus["status"] = map[string]any{"phase": "Running"}
	for name, tc := range map[string]struct {
		obj    map[string]any
		reject bool
	}{
		"prompt":          {jobSample(t, "prompt", "something else"), true},
		"cost":            {jobSample(t, "maxCostUSD", "5"), true},
		"url":             {jobSample(t, "mcp.url", "https://other.example.com/"), true},
		"callback gone":   {jobSample(t, "callbackURL", nil), true},
		"unchanged":       {jobSample(t, "", nil), false},
		"status only":     {withStatus, false},
		"secret key":      {jobSample(t, "mcp.tokenSecretRef.key", "other"), true},
		"timeout changed": {jobSample(t, "timeoutSeconds", int64(601)), true},
	} {
		oldObj, errs := crd.admit(jobSample(t, "", nil))
		if len(errs) > 0 {
			t.Fatal(errs)
		}
		newObj, errs := crd.admit(tc.obj)
		if len(errs) > 0 {
			t.Fatalf("%s: %v", name, errs)
		}
		celErrs, _ := validator.Validate(context.Background(), field.NewPath(""), crd.structural, newObj, oldObj, 10_000_000)
		if got := len(celErrs) == 1 && strings.Contains(celErrs[0].Error(), "spec is immutable"); got != tc.reject || len(celErrs) > 1 {
			t.Errorf("%s: errors %v, want rejected %v", name, celErrs, tc.reject)
		}
	}
}

func TestJobStatusSchema(t *testing.T) {
	crd := loadCRD(t, "agentjobs")
	call := map[string]any{"seq": int64(1), "at": "2026-12-24T10:00:00Z", "kind": CallKindJob, "engine": "claude", "costSource": CostUnknown}
	for name, tc := range map[string]struct {
		key   string
		value any
		want  string // "" admits
	}{
		"outcome":       {"outcome", "Failed", ""},
		"calls":         {"calls", repeat(call, 50), ""},
		"51 calls":      {"calls", repeat(call, 51), "status.calls"},
		"wrong phase":   {"phase", "Done", "status.phase"},
		"wrong outcome": {"outcome", "Cancelled", "status.outcome"},
	} {
		obj := jobSample(t, "", nil)
		obj["status"] = map[string]any{"phase": "Running", tc.key: tc.value}
		_, errs := crd.admit(obj)
		if got := strings.Join(errs, "\n"); (got == "") != (tc.want == "") || !strings.Contains(got, tc.want) {
			t.Errorf("%s: errors %q, want %q", name, got, tc.want)
		}
	}
}

func TestJobFinishedAndTimeout(t *testing.T) {
	for phase, want := range map[JobPhase]bool{
		"": false, JobPhasePending: false, JobPhaseRunning: false,
		JobPhaseSucceeded: true, JobPhaseFailed: true, JobPhaseCancelled: true,
	} {
		j := AgentJob{Status: AgentJobStatus{Phase: phase}}
		if j.Finished() != want {
			t.Errorf("Finished in phase %q = %v", phase, !want)
		}
	}
	// The runner's outcome alone does not end a job.
	j := AgentJob{Spec: AgentJobSpec{TimeoutSeconds: 90}, Status: AgentJobStatus{Phase: JobPhaseRunning, Outcome: JobOutcomeSucceeded}}
	if j.Finished() || j.Timeout() != 90*time.Second {
		t.Errorf("Finished %v, Timeout %v", j.Finished(), j.Timeout())
	}
}
