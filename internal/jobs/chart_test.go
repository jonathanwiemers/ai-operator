package jobs

import (
	"os"
	"os/exec"
	"reflect"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/yaml"
)

// TestChartJobsConfig feeds the jobs.yaml that the chart renders for
// hack/helm-jobs-values.yaml to the operator's parser. make helm-lint sets
// HELM, which makes helm mandatory; elsewhere the test skips without it.
func TestChartJobsConfig(t *testing.T) {
	helm := os.Getenv("HELM")
	if helm == "" {
		helm = "helm"
		if _, err := exec.LookPath(helm); err != nil {
			t.Skip("helm not installed")
		}
	}
	cmd := exec.Command(helm, "template", "ai-operator", "../../charts/ai-operator",
		"--namespace", "ai-operator-system", "-f", "../../hack/helm-jobs-values.yaml",
		"--show-only", "templates/jobs-configmap.yaml")
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var cm corev1.ConfigMap
	if err := yaml.Unmarshal(out, &cm); err != nil {
		t.Fatal(err)
	}
	got, err := Parse([]byte(cm.Data["jobs.yaml"]))
	if err != nil {
		t.Fatal(err)
	}
	want := &Config{Clients: []Client{{
		Name:           "paintbox",
		OIDC:           &OIDCLogin{Issuer: "https://login.example.com", Audience: "312345678901234567", Subject: "298765432109876543"},
		CallbackSecret: &SecretKey{Namespace: "ai-operator-system", Name: "paintbox-jobs", Key: "callback"},
		Project:        ObjectRef{Namespace: "agents", Name: "paintbox"},
		Models:         []string{"sonnet"},
		MCPHosts:       []string{"paintbox.example.com"},
		CallbackHosts:  []string{"paintbox.example.com"},
		MaxCostUSD:     "1.00",
		MaxTimeout:     15 * time.Minute,
		MaxConcurrent:  2,
	}, {
		Name:          "scribe",
		TokenSecret:   &SecretKey{Namespace: "ai-operator-system", Name: "scribe-jobs", Key: "bearer"},
		Project:       ObjectRef{Namespace: "studio", Name: "scribe"},
		Models:        []string{"haiku", "sonnet"},
		MCPHosts:      []string{"scribe.example.com:8443"},
		WebSearch:     true,
		MaxCostUSD:    "0.5",
		MaxTimeout:    5 * time.Minute,
		MaxConcurrent: 1,
	}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the chart's clients are %+v, want %+v", got, want)
	}
}
