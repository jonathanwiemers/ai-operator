package ui

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

const shopPipelines = "https://gitlab.com/acme/shop/-/pipelines/"

func jobsOf(pipeline int64, names ...string) *aiv1.CIJobs {
	var jobs []aiv1.CIJob
	for i, n := range names {
		jobs = append(jobs, aiv1.CIJob{ID: int64(i + 1), Name: n, State: aiv1.CIJobPassed})
	}
	return aiv1.NewCIJobs(pipeline, jobs)
}

// sevenInCI is a map with #7, its merge request !70 and the pipeline 9.
func sevenInCI(ci aiv1.CIStatus, companions ...aiv1.CompanionRun) MapSnapshot {
	seven := item(7, aiv1.AutopilotItemActive)
	seven.MergeRequestIID = 70
	return mapShop(nil, stateSpec(autopilotOf(aiv1.AutopilotRunning, seven)), stateTask(7, aiv1.TaskPhaseIdle, func(t *aiv1.AgentTask) {
		t.Status.Run.PushedSHA, t.Status.Run.Companions = "abc", companions
		t.Status.CI = &ci
	}))
}

func TestMapJobsOfAPipeline(t *testing.T) {
	for name, tt := range map[string]struct {
		sha    string
		state  aiv1.CIState
		jobs   *aiv1.CIJobs
		circle bool
		want   int32
	}{
		"runs":                 {"abc", aiv1.CIStateRunning, jobsOf(9, "lint", "test"), true, 2},
		"failed":               {"abc", aiv1.CIStateFailed, jobsOf(9, "lint"), false, 1},
		"ended":                {"abc", aiv1.CIStateSuccess, jobsOf(9, "lint"), false, 1},
		"of another pipeline":  {"abc", aiv1.CIStateRunning, jobsOf(8, "lint"), true, 0},
		"of an older head":     {"old", aiv1.CIStateRunning, jobsOf(9, "lint"), false, 0},
		"no jobs":              {"abc", aiv1.CIStateRunning, nil, true, 0},
		"a list without a job": {"abc", aiv1.CIStateRunning, &aiv1.CIJobs{PipelineID: 9}, true, 0},
	} {
		t.Run(name, func(t *testing.T) {
			m := sevenInCI(aiv1.CIStatus{SHA: tt.sha, State: tt.state, PipelineID: 9, PipelineURL: shopPipelines + "9", Jobs: tt.jobs})
			if circle := shopI7 + "/mr70/p9"; hasCard(m, circle) != tt.circle {
				t.Errorf("pipeline on the map: %v, want %v", !tt.circle, tt.circle)
			} else if tt.circle {
				// They are sent once: the browser gives them back to it.
				if ps := cardOf(t, m, circle).Pipelines; ps != nil {
					t.Errorf("the pipeline repeats the jobs of its issue: %+v", ps)
				}
			}
			ps := cardOf(t, m, shopI7).Pipelines
			if tt.want == 0 {
				if len(ps) != 0 {
					t.Errorf("the issue has %+v, want no jobs", ps)
				}
				return
			}
			if len(ps) != 1 || ps[0].Jobs.Total() != tt.want || ps[0].Jobs.PipelineID != 9 || ps[0].URL != shopPipelines+"9" || ps[0].Project != "" {
				t.Errorf("the issue has %+v, want %d jobs of pipeline 9", ps, tt.want)
			}
		})
	}
}

// A merged issue has none on the map: its page reads its task.
func TestMapJobsOfAMergedIssue(t *testing.T) {
	m := mapShop(nil, stateSpec(autopilotOf(aiv1.AutopilotRunning, item(7, aiv1.AutopilotItemMerged), item(8, aiv1.AutopilotItemPending))), stateTask(7, aiv1.TaskPhaseIdle, func(t *aiv1.AgentTask) {
		t.Status.Run.PushedSHA = "abc"
		t.Status.CI = &aiv1.CIStatus{SHA: "abc", State: aiv1.CIStateSuccess, PipelineID: 9, Jobs: jobsOf(9, "lint")}
	}))
	if ps := cardOf(t, m, shopI7).Pipelines; ps != nil {
		t.Errorf("pipelines = %+v", ps)
	}
}

func TestMapJobsOfCompanions(t *testing.T) {
	m := sevenInCI(aiv1.CIStatus{SHA: "abc", State: aiv1.CIStateSuccess, PipelineID: 9, Jobs: jobsOf(9, "lint"),
		Companions: []aiv1.CompanionCI{{Project: "acme/api", State: aiv1.CIStateRunning, PipelineID: 11, Jobs: jobsOf(11, "api-test")}}},
		aiv1.CompanionRun{Project: "acme/api", MRIID: 5})
	ps := cardOf(t, m, shopI7).Pipelines
	if len(ps) != 2 || ps[0].Project != "" || ps[1].Project != "acme/api" || ps[1].Jobs.Items[0].Name != "api-test" {
		t.Errorf("issue has %+v, want its own jobs, then those of acme/api", ps)
	}
	if ps := cardOf(t, m, shopI7+"/c/acme/api!5/p11").Pipelines; ps != nil {
		t.Errorf("the companion's pipeline repeats the jobs of its issue: %+v", ps)
	}
}

func TestMapJobsOfAReleasePipeline(t *testing.T) {
	for state, want := range map[aiv1.ReleaseState]bool{aiv1.ReleaseRunning: true, aiv1.ReleaseFailed: true, aiv1.ReleaseReleased: false} {
		st := stateSpec(autopilotOf(aiv1.AutopilotRunning, item(7, aiv1.AutopilotItemActive)))
		st.Status.Autopilot.Releases = []aiv1.ReleaseRecord{
			{ID: 1, State: state, PipelineID: 20, PipelineURL: shopPipelines + "20", ReleaseURL: "https://gitlab.com/acme/shop/-/releases/1", Jobs: jobsOf(20, "image")},
			{ID: 2, State: state, PipelineID: 21, Jobs: jobsOf(20, "image")},
		}
		m := mapShop(nil, st)
		ps := cardOf(t, m, shopM12+"/r1").Pipelines
		if (len(ps) == 1) != want || want && ps[0].URL != shopPipelines+"20" {
			t.Errorf("%s: pipelines = %+v", state, ps)
		}
		if ps := cardOf(t, m, shopM12+"/r2").Pipelines; ps != nil {
			t.Errorf("%s: jobs of another pipeline: %+v", state, ps)
		}
	}
}

// A write of jobs changes only the card of its issue.
func TestMapSendsJobsOnTheirCards(t *testing.T) {
	ci := aiv1.CIStatus{SHA: "abc", State: aiv1.CIStateRunning, PipelineID: 9, Jobs: jobsOf(9, "lint")}
	before := sevenInCI(ci)
	ci.Jobs = jobsOf(9, "lint", "test")
	c, _ := mapDiff(before, sevenInCI(ci))
	var ids []string
	for _, card := range c.Cards {
		ids = append(ids, card.ID)
	}
	if want := []string{shopI7}; !slices.Equal(ids, want) || c.Gone != nil || c.Links != nil {
		t.Errorf("changed cards = %v, want %v", ids, want)
	}
}

// Who may not see a project gets neither a card nor the name of a job.
func TestMapJobsNeedAccess(t *testing.T) {
	env := newTestEnv(t, oidcConfig(Rule{Roles: []string{"*"}, Projects: []string{"team-a/*"}}))
	for _, ns := range []string{"team-a", "team-b"} {
		if err := env.reader.Create(t.Context(), &aiv1.AgentProject{Namespace: ns, Name: "jobs"}); err != nil {
			t.Fatal(err)
		}
		st := stateSpec(autopilotOf(aiv1.AutopilotRunning, item(7, aiv1.AutopilotItemActive)))
		st.Namespace, st.Name, st.Spec.ProjectRef = ns, "jobs-m12", "jobs"
		seven := stateTask(7, aiv1.TaskPhaseIdle, func(t *aiv1.AgentTask) {
			t.Status.Run.PushedSHA = "abc"
			t.Status.CI = &aiv1.CIStatus{SHA: "abc", State: aiv1.CIStateRunning, PipelineID: 9, Jobs: jobsOf(9, "job-of-"+ns)}
		})
		seven.Namespace, seven.Name, seven.Spec.ProjectRef = ns, "jobs-7", "jobs"
		for _, o := range []*aiv1.AgentTask{&st, &seven} {
			if err := env.reader.Create(t.Context(), o); err != nil {
				t.Fatal(err)
			}
		}
	}
	m, err := env.server.mapOf(t.Context(), Principal{Username: "ada@example.com"}, mapStored{done: doneMilestones{}})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(m)
	if !strings.Contains(string(b), "job-of-team-a") || strings.Contains(string(b), "job-of-team-b") {
		t.Errorf("the map has the jobs of the wrong projects: %s", b)
	}
}
