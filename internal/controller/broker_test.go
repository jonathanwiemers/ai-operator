package controller

import (
	"bytes"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/oidcbroker"
	"github.com/jonathanwiemers/ai-operator/internal/research"
)

func testPodBroker(t *testing.T) (PodBroker, *oidcbroker.Credentials) {
	t.Helper()
	key := bytes.Repeat([]byte{7}, 32)
	credentials, err := oidcbroker.NewCredentials(key)
	if err != nil {
		t.Fatal(err)
	}
	return PodBroker{
		Credentials: credentials, URL: "http://broker.example:8080", OrganizationID: "org-1", WorkspaceID: "workspace-1", TTL: time.Hour,
	}, credentials
}

func TestPodBrokerInjectsOnlyIntoAgentContainers(t *testing.T) {
	broker, credentials := testPodBroker(t)
	spec := testProject().Spec.WithDefaults()
	spec.Agents.Vibe = &aiv1.VibeSpec{}
	task := newImplTask("x", 1)
	plan := testPlan()
	researchSpec := researchProject().Spec.WithDefaults()
	researchSpec.Agents.Vibe = &aiv1.VibeSpec{}
	researchSpec.Research.WriterSecret = &aiv1.SecretLogin{Name: "writer", UsernameKey: "user"}
	researchRun := newResearch("morning-news", "0 7 * * *")
	job := newJob("card-1", "paintbox")
	pods := map[string]*corev1.Pod{
		"task":     buildPodWithBroker(task, spec, "", crossRepoLists{}, "", gitIdentity{}, PilotClusterRead{}, broker),
		"plan":     buildPlanPodWithBroker(plan, spec, testPlanConfig, "", gitIdentity{}, broker),
		"research": buildResearchPodWithBroker(researchRun, researchSpec, testRunID, research.DatabaseConfig{Host: "pg", Port: 5432}, "", broker),
		"job":      buildJobPodWithBroker(job, spec, broker),
	}
	for name, pod := range pods {
		agent := envOf(container(pod, AgentContainer))
		runner := envOf(container(pod, RunnerContainer))
		for _, key := range []string{"AI_OIDC_BROKER_URL", "AI_OIDC_PROJECT", "AI_OIDC_POD_CREDENTIAL", "AI_OIDC_ORGANIZATION_ID", "AI_OIDC_WORKSPACE_ID", "AI_OIDC_HELPER_STATE", "VIBE_HOME"} {
			if agent[key].Value == "" {
				t.Errorf("%s: agent %s is empty", name, key)
			}
			if _, ok := runner[key]; ok {
				t.Errorf("%s: runner received %s", name, key)
			}
		}
		if agent["VIBE_HOME"].Value != WorkspaceMountPath+"/home/.vibe" {
			t.Errorf("%s: VIBE_HOME = %q", name, agent["VIBE_HOME"].Value)
		}
		if agent["AI_OIDC_HELPER_STATE"].Value != WorkspaceMountPath+"/home/.vibe/.ai-operator/oidc-token.sha256" {
			t.Errorf("%s: AI_OIDC_HELPER_STATE = %q", name, agent["AI_OIDC_HELPER_STATE"].Value)
		}
		grant, err := credentials.Authenticate(agent["AI_OIDC_POD_CREDENTIAL"].Value)
		if err != nil {
			t.Errorf("%s: credential does not verify: %v", name, err)
		} else if grant.Project != spec.GitLab.Project && name != "research" {
			t.Errorf("%s: grant project = %q", name, grant.Project)
		}
		for _, container := range pod.Spec.Containers {
			for _, env := range container.Env {
				for _, forbidden := range []string{"AI_OIDC_CREDENTIAL_SIGNING_KEY", "AI_OIDC_REFRESH_TOKEN", "AI_OIDC_ENCRYPTION_KEY", "AI_OIDC_METRICS_TOKEN"} {
					if env.Name == forbidden {
						t.Errorf("%s: container %s received %s", name, container.Name, forbidden)
					}
				}
			}
		}
		if pod.Annotations[AnnotationOIDCBroker] == "" {
			t.Errorf("%s: missing broker configuration annotation", name)
		}
	}

	plain := buildPod(task, spec, "", crossRepoLists{}, "", gitIdentity{}, PilotClusterRead{})
	if _, ok := envOf(container(plain, AgentContainer))["AI_OIDC_POD_CREDENTIAL"]; ok {
		t.Fatal("default pod received a broker credential")
	}
	if _, ok := plain.Annotations[AnnotationOIDCBroker]; ok {
		t.Fatal("default pod received a broker annotation")
	}
}

func TestPodBrokerLeavesProjectsWithoutVibeUnchanged(t *testing.T) {
	broker, _ := testPodBroker(t)
	spec := testProject().Spec.WithDefaults()
	spec.Agents.Env = []corev1.EnvVar{{Name: "AI_OIDC_POD_CREDENTIAL", Value: "project-secret"}, {Name: "AI_OIDC_BROKER_URL", Value: "http://project-broker"}}
	task := newImplTask("x", 1)
	pod := buildPodWithBroker(task, spec, "", crossRepoLists{}, "", gitIdentity{}, PilotClusterRead{}, broker)
	agent := envOf(container(pod, AgentContainer))
	for _, key := range []string{"AI_OIDC_BROKER_URL", "AI_OIDC_PROJECT", "AI_OIDC_POD_CREDENTIAL", "AI_OIDC_ORGANIZATION_ID", "AI_OIDC_WORKSPACE_ID", "AI_OIDC_HELPER_STATE", "VIBE_HOME"} {
		if _, ok := agent[key]; ok {
			t.Errorf("project without agents.vibe received %s", key)
		}
	}
	if _, ok := pod.Annotations[AnnotationOIDCBroker]; ok {
		t.Fatal("project without agents.vibe received a broker annotation")
	}
	if podOutdatedWithBroker(pod, task, spec, crossRepoLists{}, PilotClusterRead{}, broker) {
		t.Fatal("broker configuration alone made a non-Vibe pod outdated")
	}
	jobPod := buildJobPodWithBroker(newJob("card-1", "paintbox"), spec, broker)
	if brokerPodOutdated(jobPod, broker.forAgents(spec.Agents), spec.GitLab.Project) {
		t.Fatal("broker configuration alone made a non-Vibe job pod outdated")
	}

	spec.Agents.Vibe = &aiv1.VibeSpec{}
	vibePod := buildPodWithBroker(task, spec, "", crossRepoLists{}, "", gitIdentity{}, PilotClusterRead{}, broker)
	vibeAgent := envOf(container(vibePod, AgentContainer))
	if vibeAgent["AI_OIDC_POD_CREDENTIAL"].Value == "project-secret" || vibeAgent["AI_OIDC_BROKER_URL"].Value != broker.URL {
		t.Fatal("project environment overrode operator-issued OIDC settings")
	}
	spec.Agents.Vibe = nil
	if !podOutdatedWithBroker(vibePod, task, spec, crossRepoLists{}, PilotClusterRead{}, broker) {
		t.Fatal("removing agents.vibe did not retire the old broker pod")
	}
}

func TestPodOutdatedByBrokerConfiguration(t *testing.T) {
	broker, _ := testPodBroker(t)
	spec := testProject().Spec.WithDefaults()
	spec.Agents.Vibe = &aiv1.VibeSpec{}
	task := newImplTask("x", 1)
	pod := buildPodWithBroker(task, spec, "", crossRepoLists{}, "", gitIdentity{}, PilotClusterRead{}, broker)
	if podOutdatedWithBroker(pod, task, spec, crossRepoLists{}, PilotClusterRead{}, broker) {
		t.Fatal("pod with the current broker configuration is outdated")
	}
	changed := broker
	changed.URL = "http://other-broker.example:8080"
	if !podOutdatedWithBroker(pod, task, spec, crossRepoLists{}, PilotClusterRead{}, changed) {
		t.Fatal("broker URL change did not mark the pod outdated")
	}
	rotated := broker
	rotated.KeyHash = "rotated-key-hash"
	if !podOutdatedWithBroker(pod, task, spec, crossRepoLists{}, PilotClusterRead{}, rotated) {
		t.Fatal("signing-key rotation did not mark the pod outdated")
	}
	if !podOutdatedWithBroker(pod, task, spec, crossRepoLists{}, PilotClusterRead{}, PodBroker{}) {
		t.Fatal("disabling the broker did not mark the old pod outdated")
	}
}

func TestOverrideEnvAndBrokerIssuanceError(t *testing.T) {
	base := []corev1.EnvVar{{Name: "A", Value: "old"}, {Name: "B", Value: "keep"}}
	got := overrideEnv(base, []corev1.EnvVar{{Name: "A", Value: "new"}})
	if len(got) != 2 || got[0].Name != "B" || got[1].Name != "A" || got[1].Value != "new" {
		t.Fatalf("overrideEnv = %+v", got)
	}
	broker, _ := testPodBroker(t)
	spec := testProject().Spec.WithDefaults()
	spec.Agents.Vibe = &aiv1.VibeSpec{}
	spec.GitLab.Project = ""
	pod := buildJobPodWithBroker(newJob("card-1", "paintbox"), spec, broker)
	if pod.Annotations[AnnotationOIDCBrokerError] == "" || !brokerPodOutdated(pod, broker, spec.GitLab.Project) {
		t.Fatalf("issuance failure was not marked outdated: %+v", pod.Annotations)
	}
}

func TestReportVibeCondition(t *testing.T) {
	project := testProject()
	spec := testProject().Spec.WithDefaults()
	spec.Agents.Vibe = &aiv1.VibeSpec{}
	reportVibe(project, spec, false)
	if condition := meta.FindStatusCondition(project.Status.Conditions, aiv1.ConditionVibeValid); condition == nil || condition.Status != metav1.ConditionFalse {
		t.Fatalf("broker-disabled Vibe condition = %+v", condition)
	}
	reportVibe(project, spec, true)
	if condition := meta.FindStatusCondition(project.Status.Conditions, aiv1.ConditionVibeValid); condition == nil || condition.Status != metav1.ConditionTrue {
		t.Fatalf("valid Vibe condition = %+v", condition)
	}
	spec.Agents.Vibe = nil
	reportVibe(project, spec, false)
	if condition := meta.FindStatusCondition(project.Status.Conditions, aiv1.ConditionVibeValid); condition != nil {
		t.Fatalf("condition remained without Vibe: %+v", condition)
	}
}
