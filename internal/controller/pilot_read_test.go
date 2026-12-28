package controller

import (
	"slices"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/runner"
)

// testPilotRead is the read access as the chart passes it for the test
// namespace.
func testPilotRead() PilotClusterRead {
	return PilotClusterRead{
		Namespaces:        []string{ns, "studio", "ai-operator-system"},
		AgentNamespaces:   []string{ns, "studio"},
		OperatorNamespace: "ai-operator-system",
		ServiceAccount:    aiv1.DefaultServiceAccount,
	}
}

func newPilotTask(name string) *aiv1.AgentTask {
	task := newImplTask(name, 1)
	task.Labels[LabelType] = "coordinate"
	task.Spec.Type = aiv1.TaskTypeCoordinate
	return task
}

// hasReadEnv reports whether c has one of the variables that turn the
// cluster operations on.
func hasReadEnv(c corev1.Container) bool {
	return slices.ContainsFunc(c.Env, func(e corev1.EnvVar) bool {
		return e.Name == PilotReadNamespacesEnv || e.Name == OperatorNamespaceEnv
	})
}

func TestPilotPodReadsTheCluster(t *testing.T) {
	spec := testProject().Spec.WithDefaults()
	pod := buildPod(newPilotTask("pilot"), spec, "", crossRepoLists{}, "", gitIdentity{}, testPilotRead())
	if got := pod.Spec.ServiceAccountName; got != "ai-operator-agent-pilot" {
		t.Fatalf("service account %q", got)
	}
	env := map[string]string{}
	for _, e := range container(pod, RunnerContainer).Env {
		env[e.Name] = e.Value
	}
	if env[PilotReadNamespacesEnv] != ns+",studio,ai-operator-system" || env[OperatorNamespaceEnv] != "ai-operator-system" {
		t.Fatalf("runner environment: %q, %q", env[PilotReadNamespacesEnv], env[OperatorNamespaceEnv])
	}
	if a := pod.Spec.AutomountServiceAccountToken; a == nil || *a {
		t.Fatal("the token must not be mounted automatically")
	}
	for _, c := range append(pod.Spec.InitContainers, pod.Spec.Containers...) {
		token := slices.ContainsFunc(c.VolumeMounts, func(m corev1.VolumeMount) bool { return m.Name == "kube-api-access" })
		if runner := c.Name == RunnerContainer; token != runner || hasReadEnv(c) != runner {
			t.Errorf("container %s: token mounted %v, read variables %v", c.Name, token, hasReadEnv(c))
		}
	}
}

// The runner reads the variables under the names the operator sets.
func TestRunnerReadsThePilotsNamespaces(t *testing.T) {
	task := newPilotTask("shop-pilot")
	spec := aiv1.AgentProjectSpec{}
	spec.Agents.ServiceAccountName = aiv1.DefaultServiceAccount
	env := map[string]string{}
	for _, e := range testPilotRead().env(task, spec) {
		env[e.Name] = e.Value
	}
	got := runner.ClusterReadsFromEnv(func(k string) string { return env[k] }, nil)
	if !slices.Equal(got.Namespaces, testPilotRead().Namespaces) || got.OperatorNamespace != "ai-operator-system" {
		t.Fatalf("%+v from %v", got, env)
	}
}

func TestOtherPodsKeepTheirAccount(t *testing.T) {
	check := func(name string, task *aiv1.AgentTask, spec aiv1.AgentProjectSpec, read PilotClusterRead) {
		t.Helper()
		pod := buildPod(task, spec, "", crossRepoLists{}, "", gitIdentity{}, read)
		if got := pod.Spec.ServiceAccountName; got != spec.Agents.ServiceAccountName {
			t.Errorf("%s: service account %q, want %q", name, got, spec.Agents.ServiceAccountName)
		}
		if hasReadEnv(*container(pod, RunnerContainer)) || hasReadEnv(*container(pod, AgentContainer)) {
			t.Errorf("%s: the pod has a read variable", name)
		}
	}
	spec := testProject().Spec.WithDefaults()
	for _, typ := range []aiv1.TaskType{aiv1.TaskTypeImplement, aiv1.TaskTypeSpec, aiv1.TaskTypeQueue} {
		task := newImplTask("x", 1)
		task.Spec.Type = typ
		check(string(typ), task, spec, testPilotRead())
	}
	check("feature off", newPilotTask("pilot"), spec, PilotClusterRead{})

	own := testProject().Spec.WithDefaults()
	own.Agents.ServiceAccountName = "shop-agent"
	check("account of the project's own", newPilotTask("pilot"), own, testPilotRead())

	// The operator's namespace is readable, but has no pilot account.
	for _, other := range []string{"elsewhere", "ai-operator-system"} {
		task := newPilotTask("pilot")
		task.Namespace = other
		check("namespace "+other, task, spec, testPilotRead())
	}
}

func TestPilotPodWithOtherAccountIsReplacedWhenIdle(t *testing.T) {
	e := newTaskEnv(t, newPilotTask("pilot"), newImplTask("x", 1))
	account := func(name string) string {
		t.Helper()
		var pod corev1.Pod
		if !e.exists(&pod, name) {
			t.Fatalf("no pod %s", name)
		}
		return pod.Spec.ServiceAccountName
	}
	e.reconcile("pilot")
	task := e.task("pilot")
	task.Status.Run.ActiveRunRequest = 1
	if err := e.c.Status().Update(e.ctx, task); err != nil {
		t.Fatal(err)
	}

	// The operator restarts with the read access on.
	e.r.PilotRead = testPilotRead()
	e.reconcile("pilot")
	if got := account("pilot"); got != "ai-operator-agent" {
		t.Fatalf("a busy pilot pod is left alone, got account %q", got)
	}
	e.finishRun("pilot")
	e.reconcile("pilot")
	var pod corev1.Pod
	if e.exists(&pod, "pilot") && pod.Spec.ServiceAccountName != "ai-operator-agent-pilot" {
		t.Fatalf("an idle pilot pod with the old account must go, got %q", pod.Spec.ServiceAccountName)
	}

	spec := testProject().Spec.WithDefaults()
	on, off := testPilotRead(), PilotClusterRead{}
	build := func(task *aiv1.AgentTask, read PilotClusterRead) *corev1.Pod {
		return buildPod(task, spec, "", crossRepoLists{}, "", gitIdentity{}, read)
	}
	pilot, impl := newPilotTask("pilot"), newImplTask("x", 1)
	for name, tc := range map[string]struct {
		task       *aiv1.AgentTask
		built, now PilotClusterRead
		want       bool
	}{
		"current":           {pilot, on, on, false},
		"turned on":         {pilot, off, on, true},
		"turned off":        {pilot, on, off, true},
		"off as before":     {pilot, off, off, false},
		"no pilot, on":      {impl, off, on, false},
		"no pilot, current": {impl, on, on, false},
	} {
		if got := podOutdated(build(tc.task, tc.built), tc.task, spec, crossRepoLists{}, tc.now); got != tc.want {
			t.Errorf("%s: outdated %v, want %v", name, got, tc.want)
		}
	}
}

func TestPilotClusterReadValidate(t *testing.T) {
	for _, p := range []PilotClusterRead{{}, {AgentNamespaces: []string{ns}}, testPilotRead()} {
		if err := p.Validate(); err != nil {
			t.Errorf("%+v: %v", p, err)
		}
	}
	for want, change := range map[string]func(*PilotClusterRead){
		"--agent-service-account": func(p *PilotClusterRead) { p.ServiceAccount = "" },
		"--operator-namespace":    func(p *PilotClusterRead) { p.OperatorNamespace = "" },
		"--agent-namespaces":      func(p *PilotClusterRead) { p.AgentNamespaces = nil },
		`"studio"`:                func(p *PilotClusterRead) { p.Namespaces = []string{ns, "ai-operator-system"} },
	} {
		p := testPilotRead()
		change(&p)
		if err := p.Validate(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Validate = %v, want an error with %s", err, want)
		}
	}
}

// The pilot's runner gets the values agents.env takes from Secrets and
// ConfigMaps, to redact them; no other runner does.
func TestPilotRunnerHoldsValuesToRedact(t *testing.T) {
	spec := testProject().Spec.WithDefaults()
	secret := &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: "db"}, Key: "password"}}
	spec.Agents.Env = []corev1.EnvVar{{Name: "PLAIN", Value: "x"}, {Name: "DB", ValueFrom: secret}, {Name: "DB_AGAIN", ValueFrom: secret},
		{Name: "MODE", ValueFrom: &corev1.EnvVarSource{ConfigMapKeyRef: &corev1.ConfigMapKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: "conf"}, Key: "mode"}}},
		{Name: "POD", ValueFrom: &corev1.EnvVarSource{FieldRef: &corev1.ObjectFieldSelector{FieldPath: "metadata.name"}}}}
	build := func(task *aiv1.AgentTask, spec aiv1.AgentProjectSpec) (*corev1.Pod, map[string]corev1.EnvVar) {
		pod := buildPod(task, spec, "", crossRepoLists{}, "", gitIdentity{}, testPilotRead())
		env := map[string]corev1.EnvVar{}
		for _, e := range container(pod, RunnerContainer).Env {
			if strings.HasPrefix(e.Name, "AI_PILOT_REDACT_") {
				env[e.Name] = e
			}
		}
		return pod, env
	}
	pilot := newPilotTask("pilot")
	pod, env := build(pilot, spec)
	if len(env) != 3 || env[aiv1.EnvRedactRefs].Value != "secret/db/password,configmap/conf/mode" {
		t.Fatalf("runner environment: %v", env)
	}
	if s := env[aiv1.EnvRedactValue(0)].ValueFrom.SecretKeyRef; s.Name != "db" || s.Key != "password" || !*s.Optional {
		t.Errorf("secret: %v", s)
	}
	if m := env[aiv1.EnvRedactValue(1)].ValueFrom.ConfigMapKeyRef; m.Name != "conf" || m.Key != "mode" || !*m.Optional {
		t.Errorf("config map: %v", m)
	}
	if secret.SecretKeyRef.Optional != nil {
		t.Error("the project's spec was changed")
	}
	impl := newImplTask("x", 1)
	implPod, env := build(impl, spec)
	if len(env) != 0 {
		t.Errorf("another runner has the values: %v", env)
	}

	changed := spec
	changed.Agents.Env = spec.Agents.Env[:3]
	for name, tc := range map[string]struct {
		pod  *corev1.Pod
		task *aiv1.AgentTask
		spec aiv1.AgentProjectSpec
		want bool
	}{
		"same":     {pod, pilot, spec, false},
		"changed":  {pod, pilot, changed, true},
		"no pilot": {implPod, impl, changed, false},
	} {
		if got := podOutdated(tc.pod, tc.task, tc.spec, crossRepoLists{}, testPilotRead()); got != tc.want {
			t.Errorf("%s: outdated %v, want %v", name, got, tc.want)
		}
	}
}
