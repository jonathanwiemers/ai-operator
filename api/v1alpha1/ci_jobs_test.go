package v1alpha1

import (
	"fmt"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestNewCIJobsOrderAndCounts(t *testing.T) {
	at := func(min int) *metav1.Time {
		return &metav1.Time{Time: time.Date(2026, 12, 31, 10, min, 0, 0, time.UTC)}
	}
	jobs := []CIJob{
		{ID: 1, State: CIJobNotRun}, {ID: 2, State: CIJobPassed, StartedAt: at(3)}, {ID: 3, State: CIJobPassed, StartedAt: at(1)},
		{ID: 4, State: CIJobMayFail}, {ID: 6, State: CIJobWaiting}, {ID: 5, State: CIJobWaiting},
		{ID: 7, State: CIJobRunning}, {ID: 8, State: CIJobRunning, StartedAt: at(2)}, {ID: 9, State: CIJobFailed},
	}
	for i := range 36 {
		jobs = append(jobs, CIJob{ID: int64(100 + i), State: CIJobPassed, StartedAt: at(10)})
	}
	got := NewCIJobs(7, jobs)
	if len(got.Items) != MaxCIJobs || got.Total() != 45 || got.Passed != 38 || got.Failed != 1 || got.Running != 2 ||
		got.Waiting != 2 || got.MayFail != 1 || got.NotRun != 1 {
		t.Fatalf("jobs %+v", got)
	}
	ids := ""
	for _, j := range got.Items[:9] {
		ids += fmt.Sprint(j.ID, " ")
	}
	if ids != "9 8 7 5 6 4 3 2 100 " {
		t.Fatalf("order %s", ids)
	}
	if NewCIJobs(7, nil) != nil || (*CIJobs)(nil).Total() != 0 {
		t.Fatal("no jobs are no list")
	}
	if got.Of(7) != got || got.Of(8) != nil || (&CIJobs{}).Of(0) != nil || (*CIJobs)(nil).Of(7) != nil {
		t.Fatal("jobs count only for their own pipeline")
	}
}

func TestCIStatusWithoutJobs(t *testing.T) {
	jobs := &CIJobs{PipelineID: 7, Passed: 1}
	s := &CIStatus{SHA: "a", Jobs: jobs, Companions: []CompanionCI{{Project: "g/c", Jobs: jobs}}}
	got := s.WithoutJobs()
	if got.Jobs != nil || got.Companions[0].Jobs != nil || got.SHA != "a" || got.Companions[0].Project != "g/c" {
		t.Fatalf("without jobs %+v", got)
	}
	if s.Jobs == nil || s.Companions[0].Jobs == nil || (*CIStatus)(nil).WithoutJobs() != nil {
		t.Fatal("the original keeps its jobs")
	}
}

func TestCIJobStateOf(t *testing.T) {
	for status, want := range map[string]CIJobState{
		"created": CIJobWaiting, "pending": CIJobWaiting, "manual": CIJobWaiting, "skipped": CIJobWaiting, "running": CIJobRunning,
		"success": CIJobPassed, "failed": CIJobFailed, "canceled": CIJobNotRun, "": "", "dancing": "",
	} {
		if got, ok := CIJobStateOf(status, false); got != want || ok != (want != "") {
			t.Errorf("%q: %q, %v, want %q", status, got, ok, want)
		}
	}
	if got, _ := CIJobStateOf("failed", true); got != CIJobMayFail {
		t.Errorf("a job that may fail: %q", got)
	}
}
