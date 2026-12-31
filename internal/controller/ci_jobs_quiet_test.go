package controller

import (
	"testing"

	"github.com/go-logr/logr"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// Stored jobs are no progress on a problem and move no queue: the times of
// stuck pauses and problems stay.
func TestJobsAreNoProgress(t *testing.T) {
	rec, _ := heldRecord()
	a := &autopilot{ap: rec.st.Status.Autopilot, project: &aiv1.AgentProject{}, st: rec.st, tasks: rec.tasks, log: logr.Discard()}
	hashes := func() string { return rec.progressHash(1) + rec.progressHash(0) + a.stateHash() }
	rec.tasks[1].Status.CI.Companions = []aiv1.CompanionCI{{Project: "g/c", State: aiv1.CIStateRunning}}
	rec.st.Status.Autopilot.Releases = []aiv1.ReleaseRecord{{ID: 1, State: aiv1.ReleaseRunning}}
	before := hashes()

	jobs := &aiv1.CIJobs{PipelineID: 7, Running: 1}
	rec.tasks[1].Status.CI.Jobs, rec.tasks[1].Status.CI.Companions[0].Jobs, rec.st.Status.Autopilot.Releases[0].Jobs = jobs, jobs, jobs
	if hashes() != before {
		t.Fatal("jobs count as progress")
	}
	rec.tasks[1].Status.CI.State = aiv1.CIStateRunning
	if hashes() == before {
		t.Fatal("the pipeline's state does count")
	}
}
