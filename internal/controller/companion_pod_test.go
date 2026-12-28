package controller

import (
	"testing"

	corev1 "k8s.io/api/core/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// TestCompanionTokenOnlyInTheRunner: a task with spec.companions gets
// GITLAB_COMPANION_TOKEN from the home token, in the runner container only,
// without a companion, or with a project the cluster refuses, there is none.
func TestCompanionTokenOnlyInTheRunner(t *testing.T) {
	cr := crossRepoLists{allowed: []string{"group/**"}, never: []string{"group/secrets"}}
	spec := testProject().Spec.WithDefaults()
	withCompanion := func(project string) *aiv1.AgentTask {
		task := newImplTask("x", 1)
		task.Spec.Companions = []aiv1.CompanionSpec{{Project: project, Branch: "agent/app-1-x"}}
		return task
	}
	token := func(c *corev1.Container) *corev1.EnvVar {
		for i, e := range c.Env {
			if e.Name == "GITLAB_COMPANION_TOKEN" {
				return &c.Env[i]
			}
		}
		return nil
	}

	for _, project := range []string{"group/infra", "Group/Some-App"} {
		pod := buildPod(withCompanion(project), spec, "", cr, "", gitIdentity{}, PilotClusterRead{})
		env := token(container(pod, RunnerContainer))
		if env == nil || env.ValueFrom == nil || env.ValueFrom.SecretKeyRef == nil || *env.ValueFrom.SecretKeyRef != spec.GitLab.TokenSecretRef {
			t.Fatalf("%s: runner GITLAB_COMPANION_TOKEN = %+v, want the home token", project, env)
		}
		for _, c := range append(pod.Spec.Containers, pod.Spec.InitContainers...) {
			if c.Name != RunnerContainer && token(&c) != nil {
				t.Fatalf("%s: container %s has the companion token", project, c.Name)
			}
		}
		if pod.Annotations[AnnotationCompanion] != aiv1.NormalizeProject(project) || pod.Annotations[AnnotationAgentResources] == "" {
			t.Fatalf("%s: annotations %v", project, pod.Annotations)
		}
	}

	// Without a companion, and with a project the cluster refuses: no token,
	// no annotation.
	for name, pod := range map[string]*corev1.Pod{
		"no companion":   buildPod(newImplTask("x", 1), spec, "", cr, "", gitIdentity{}, PilotClusterRead{}),
		"never-listed":   buildPod(withCompanion("group/secrets"), spec, "", cr, "", gitIdentity{}, PilotClusterRead{}),
		"home project":   buildPod(withCompanion(spec.GitLab.Project), spec, "", cr, "", gitIdentity{}, PilotClusterRead{}),
		"not allowed":    buildPod(withCompanion("elsewhere/x"), spec, "", cr, "", gitIdentity{}, PilotClusterRead{}),
		"cross-repo off": buildPod(withCompanion("group/infra"), spec, "", crossRepoLists{}, "", gitIdentity{}, PilotClusterRead{}),
	} {
		for _, c := range pod.Spec.Containers {
			if token(&c) != nil {
				t.Fatalf("%s: container %s has GITLAB_COMPANION_TOKEN", name, c.Name)
			}
		}
		if _, ok := pod.Annotations[AnnotationCompanion]; ok {
			t.Fatalf("%s: companion annotation %v", name, pod.Annotations)
		}
	}
}

// TestCrossRepoEnvOnTheRunnerOnly: task and plan pods hand the cluster's
// lists to the runner container, only with a non-empty allow-list.
func TestCrossRepoEnvOnTheRunnerOnly(t *testing.T) {
	cr := crossRepoLists{allowed: []string{"group/**", "other/app"}, never: []string{"group/secrets"},
		limits: []aiv1.PathLimit{{Project: "group/infra", Paths: []string{"clusters/"}}}}
	cfg := testPlanConfig
	cfg.CrossRepoAllowed, cfg.CrossRepoNever, cfg.CrossRepoPathLimits = cr.allowed, cr.never, cr.limits
	spec := testProject().Spec.WithDefaults()
	want := map[string]string{
		"AI_CROSS_REPO_ALLOWED_PROJECTS": "group/**,other/app",
		"AI_CROSS_REPO_NEVER_PROJECTS":   "group/secrets",
		"AI_CROSS_REPO_PATH_LIMITS":      `[{"project":"group/infra","paths":["clusters/"]}]`,
	}
	for name, pod := range map[string]*corev1.Pod{
		"task": buildPod(newImplTask("x", 1), spec, "", cr, "", gitIdentity{}, PilotClusterRead{}),
		"plan": buildPlanPod(testPlan(), testPlanSpec(), cfg, "", gitIdentity{}),
	} {
		runner, agent := envOf(container(pod, RunnerContainer)), envOf(container(pod, AgentContainer))
		for k, v := range want {
			if runner[k].Value != v {
				t.Errorf("%s: runner %s = %q, want %q", name, k, runner[k].Value, v)
			}
			if _, ok := agent[k]; ok {
				t.Errorf("%s: the agent container has %s", name, k)
			}
		}
	}

	// Without an allow-list the pods are as before; no limits is "[]".
	for name, pod := range map[string]*corev1.Pod{
		"task": buildPod(newImplTask("x", 1), spec, "", crossRepoLists{never: cr.never, limits: cr.limits}, "", gitIdentity{}, PilotClusterRead{}),
		"plan": buildPlanPod(testPlan(), testPlanSpec(), testPlanConfig, "", gitIdentity{}),
	} {
		for k := range want {
			if _, ok := envOf(container(pod, RunnerContainer))[k]; ok {
				t.Errorf("%s: %s without an allow-list", name, k)
			}
		}
	}
	if e := envOf(container(buildPod(newImplTask("x", 1), spec, "", crossRepoLists{allowed: cr.allowed}, "", gitIdentity{}, PilotClusterRead{}), RunnerContainer)); e["AI_CROSS_REPO_PATH_LIMITS"].Value != "[]" {
		t.Errorf("no path limits: %q", e["AI_CROSS_REPO_PATH_LIMITS"].Value)
	}
}

// TestPodOutdatedByCompanion: a pod is replaced between runs when the
// companion token it needs changed; pods without a companion stay.
func TestPodOutdatedByCompanion(t *testing.T) {
	spec := testProject().Spec.WithDefaults()
	cr := crossRepoLists{allowed: []string{"group/infra"}}
	plain := newImplTask("x", 1)
	companion := newImplTask("x", 1)
	companion.Spec.Companions = []aiv1.CompanionSpec{{Project: "group/infra", Branch: "agent/app-1-x"}}

	if podOutdated(buildPod(plain, spec, "", cr, "", gitIdentity{}, PilotClusterRead{}), plain, spec, cr, PilotClusterRead{}) {
		t.Fatal("a pod without a companion is current")
	}
	if podOutdated(buildPod(companion, spec, "", cr, "", gitIdentity{}, PilotClusterRead{}), companion, spec, cr, PilotClusterRead{}) {
		t.Fatal("a pod with the companion's token is current")
	}
	if !podOutdated(buildPod(plain, spec, "", cr, "", gitIdentity{}, PilotClusterRead{}), companion, spec, cr, PilotClusterRead{}) {
		t.Fatal("a companion added after the pod started needs a pod with its token")
	}
	if !podOutdated(buildPod(companion, spec, "", cr, "", gitIdentity{}, PilotClusterRead{}), plain, spec, cr, PilotClusterRead{}) {
		t.Fatal("a companion removed needs a pod without its token")
	}
	if !podOutdated(buildPod(companion, spec, "", cr, "", gitIdentity{}, PilotClusterRead{}), companion, spec, crossRepoLists{allowed: []string{"group/other"}}, PilotClusterRead{}) {
		t.Fatal("a project no longer allowed needs a pod without its token")
	}
}

// TestCompanionTokenKeptForTheRecordedCompanion: a task that lost
// spec.companions while status.run.companions still records its merge request
// keeps the token, so its next run can close the merge request; once the
// runner cleared the record, or the project is no longer allowed, it goes.
func TestCompanionTokenKeptForTheRecordedCompanion(t *testing.T) {
	spec := testProject().Spec.WithDefaults()
	cr := crossRepoLists{allowed: []string{"group/infra"}}
	task := newImplTask("x", 1)
	task.Status.Run.Companions = []aiv1.CompanionRun{{Project: "group/infra", MRIID: 3, Branch: "agent/app-1-x"}}

	if ref, project := companionToken(task, spec, cr); ref == nil || project != "group/infra" {
		t.Fatalf("the recorded companion keeps its token: %v %q", ref, project)
	}
	if podOutdated(buildPod(task, spec, "", cr, "", gitIdentity{}, PilotClusterRead{}), task, spec, cr, PilotClusterRead{}) {
		t.Fatal("a pod with the recorded companion's token is current")
	}
	if ref, _ := companionToken(task, spec, crossRepoLists{}); ref != nil {
		t.Fatal("no token for a recorded companion whose project is no longer allowed")
	}
	task.Status.Run.Companions = nil
	if ref, _ := companionToken(task, spec, cr); ref != nil {
		t.Fatal("no token once the record is cleared")
	}
}

// TestCompanionTokenForSeveralCompanions: one GITLAB_COMPANION_TOKEN, in the
// runner only, for every granted companion of the spec plus a recorded one
// no longer in it; the annotation lists them sorted, without the refused one.
func TestCompanionTokenForSeveralCompanions(t *testing.T) {
	spec := testProject().Spec.WithDefaults()
	cr := crossRepoLists{allowed: []string{"group/**"}, never: []string{"group/secrets"}}
	task := newImplTask("x", 1)
	task.Spec.Companions = []aiv1.CompanionSpec{{Project: "group/b"}, {Project: "group/secrets"}, {Project: "group/a"}}
	task.Status.Run.Companions = []aiv1.CompanionRun{{Project: "group/a", MRIID: 1}, {Project: "group/c", MRIID: 2}}
	pod := buildPod(task, spec, "", cr, "", gitIdentity{}, PilotClusterRead{})
	if got := pod.Annotations[AnnotationCompanion]; got != "group/a,group/b,group/c" {
		t.Fatalf("annotation %q", got)
	}
	n := 0
	for _, c := range append(pod.Spec.Containers, pod.Spec.InitContainers...) {
		for _, e := range c.Env {
			if e.Name == "GITLAB_COMPANION_TOKEN" {
				if c.Name != RunnerContainer {
					t.Fatalf("container %s has the companion token", c.Name)
				}
				n++
			}
		}
	}
	if n != 1 {
		t.Fatalf("want exactly one GITLAB_COMPANION_TOKEN, got %d", n)
	}
	if podOutdated(pod, task, spec, cr, PilotClusterRead{}) {
		t.Fatal("the pod is current")
	}
	// group/a stays for its recorded merge request; group/b goes.
	task.Spec.Companions = task.Spec.Companions[2:]
	if !podOutdated(pod, task, spec, cr, PilotClusterRead{}) {
		t.Fatal("a removed companion needs a new pod")
	}
}
