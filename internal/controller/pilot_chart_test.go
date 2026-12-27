package controller

import (
	"bytes"
	"os"
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	"sigs.k8s.io/yaml"
)

// chartObjects are the rendered objects the pilot's access consists of.
type chartObjects struct {
	raw      string
	accounts []corev1.ServiceAccount
	// roles by kind/namespace/name; the namespace of a ClusterRole is empty.
	roles map[string][]rbacv1.PolicyRule
	// bindings of both kinds; the namespace of a ClusterRoleBinding is empty.
	bindings []rbacv1.RoleBinding
	args     []string
}

// renderChart renders the chart with args. make helm-lint sets HELM, which
// makes helm mandatory; elsewhere the test skips without it.
func renderChart(t *testing.T, args ...string) chartObjects {
	t.Helper()
	helm := os.Getenv("HELM")
	if helm == "" {
		helm = "helm"
		if _, err := exec.LookPath(helm); err != nil {
			t.Skip("helm not installed")
		}
	}
	cmd := exec.Command(helm, append([]string{"template", "ai-operator", "../../charts/ai-operator",
		"--namespace", "ai-operator-system"}, args...)...)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	objs := chartObjects{raw: string(out), roles: map[string][]rbacv1.PolicyRule{}}
	read := func(doc []byte, into any) {
		t.Helper()
		if err := yaml.Unmarshal(doc, into); err != nil {
			t.Fatal(err)
		}
	}
	for doc := range bytes.SplitSeq(out, []byte("\n---\n")) {
		var kind struct {
			Kind string `json:"kind"`
		}
		read(doc, &kind)
		switch kind.Kind {
		case "ServiceAccount":
			var sa corev1.ServiceAccount
			read(doc, &sa)
			objs.accounts = append(objs.accounts, sa)
		case "Role", "ClusterRole":
			var role rbacv1.Role
			read(doc, &role)
			objs.roles[kind.Kind+"/"+role.Namespace+"/"+role.Name] = role.Rules
		case "RoleBinding", "ClusterRoleBinding":
			var b rbacv1.RoleBinding
			read(doc, &b)
			objs.bindings = append(objs.bindings, b)
		case "Deployment":
			var d appsv1.Deployment
			read(doc, &d)
			if d.Name == "ai-operator" {
				objs.args = d.Spec.Template.Spec.Containers[0].Args
			}
		}
	}
	return objs
}

// rulesOf are the rules bound to the service account namespace/name, by the
// namespace they hold in; "" is the whole cluster.
func (o chartObjects) rulesOf(t *testing.T, namespace, name string) map[string][]rbacv1.PolicyRule {
	t.Helper()
	rules := map[string][]rbacv1.PolicyRule{}
	for _, b := range o.bindings {
		if !slices.ContainsFunc(b.Subjects, func(s rbacv1.Subject) bool {
			return s.Kind != "ServiceAccount" || s.Namespace == namespace && s.Name == name
		}) {
			continue
		}
		key := b.RoleRef.Kind + "//" + b.RoleRef.Name
		if b.RoleRef.Kind == "Role" {
			key = "Role/" + b.Namespace + "/" + b.RoleRef.Name
		}
		role, ok := o.roles[key]
		if !ok {
			t.Fatalf("binding %s/%s names the role %s, which the chart does not render", b.Namespace, b.Name, key)
		}
		rules[b.Namespace] = append(rules[b.Namespace], role...)
	}
	return rules
}

// TestChartPilotClusterRead resolves every role bound to the pilot's service
// accounts: exactly the read rules besides the operator's own resources.
func TestChartPilotClusterRead(t *testing.T) {
	readRules := []rbacv1.PolicyRule{
		{APIGroups: []string{""}, Resources: []string{"pods", "events"}, Verbs: []string{"get", "list"}},
		{APIGroups: []string{""}, Resources: []string{"pods/log"}, Verbs: []string{"get"}},
	}
	nodeRules := []rbacv1.PolicyRule{{APIGroups: []string{""}, Resources: []string{"nodes"}, Verbs: []string{"get", "list"}}}
	const release = "ai-operator-system"
	for name, tc := range map[string]struct {
		args   []string
		agents []string
	}{
		"plain":                       {[]string{"--set", "agent.namespaces={agents,studio}"}, []string{"agents", "studio"}},
		"jobs":                        {[]string{"-f", "../../hack/helm-jobs-values.yaml"}, []string{"agents", "studio"}},
		"research and UI":             {[]string{"-f", "../../hack/helm-research-values.yaml"}, []string{"agents"}},
		"agents in release namespace": {[]string{"--set", "agent.namespaces={ai-operator-system,agents}"}, []string{release, "agents"}},
	} {
		t.Run(name, func(t *testing.T) {
			objs := renderChart(t, append(tc.args, "--set", "imagePullSecrets[0].name=registry")...)
			readable := slices.Clone(tc.agents)
			if !slices.Contains(readable, release) {
				readable = append(readable, release)
			}
			var got []string
			for _, sa := range objs.accounts {
				if sa.Name != "ai-operator-agent-pilot" {
					continue
				}
				got = append(got, sa.Namespace)
				if len(sa.ImagePullSecrets) != 1 || sa.ImagePullSecrets[0].Name != "registry" {
					t.Errorf("pull secrets of %s/%s: %v", sa.Namespace, sa.Name, sa.ImagePullSecrets)
				}
			}
			if !slices.Equal(got, tc.agents) {
				t.Fatalf("pilot accounts in %v, want %v", got, tc.agents)
			}

			for _, account := range tc.agents {
				bound := objs.rulesOf(t, account, "ai-operator-agent-pilot")
				agent := objs.rulesOf(t, account, "ai-operator-agent")
				if len(agent[account]) == 0 {
					t.Fatalf("no agent role in %s", account)
				}
				want := map[string][]rbacv1.PolicyRule{"": nodeRules}
				for _, ns := range readable {
					// The agent role holds in the account's own namespace.
					want[ns] = append(slices.Clone(agent[ns]), readRules...)
				}
				if !reflect.DeepEqual(bound, want) {
					t.Errorf("rules of the pilot account in %s:\n%v\nwant\n%v", account, bound, want)
				}
				// The agent role reaches the operator's own resources only: no
				// secrets, and no pods to create.
				for _, r := range agent[account] {
					if !slices.Equal(r.APIGroups, []string{"ai.wiemers.me"}) ||
						slices.Contains(r.Resources, "*") || slices.Contains(r.Verbs, "*") {
						t.Errorf("agent role: rule %v", r)
					}
				}
			}

			for _, arg := range []string{
				"--pilot-cluster-read-namespaces=" + strings.Join(readable, ","),
				"--agent-namespaces=" + strings.Join(tc.agents, ","),
				"--operator-namespace=" + release,
				"--agent-service-account=ai-operator-agent",
			} {
				if !slices.Contains(objs.args, arg) {
					t.Errorf("the operator lacks %s: %v", arg, objs.args)
				}
			}
		})
	}

	for name, args := range map[string][]string{
		"off":                 {"--set", "agent.namespaces={agents}", "--set", "agent.pilotClusterRead.enabled=false"},
		"no agent namespaces": nil,
	} {
		t.Run(name, func(t *testing.T) {
			objs := renderChart(t, args...)
			for _, s := range []string{"-pilot", "--agent-namespaces", "--operator-namespace", "--agent-service-account"} {
				if strings.Contains(objs.raw, s) {
					t.Errorf("the chart renders %q", s)
				}
			}
		})
	}
}
