package v1alpha1

import (
	"cmp"
	"slices"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// MaxCIJobs bounds the jobs kept of one pipeline (CIJobs.Items). The counts
// are those of all jobs.
const MaxCIJobs = 30

// CIJobState is where one job of a pipeline stands.
// +kubebuilder:validation:Enum=Failed;Running;Waiting;MayFail;Passed;NotRun
type CIJobState string

const (
	// CIJobFailed: failed, and it fails the pipeline.
	CIJobFailed CIJobState = "Failed"
	// CIJobRunning: a runner works on it.
	CIJobRunning CIJobState = "Running"
	// CIJobWaiting: created or pending. While the pipeline runs, a manual or
	// skipped job is shown so too: GitLab sends no event for it.
	CIJobWaiting CIJobState = "Waiting"
	// CIJobMayFail: failed, but it may (allow_failure).
	CIJobMayFail CIJobState = "MayFail"
	// CIJobPassed: succeeded.
	CIJobPassed CIJobState = "Passed"
	// CIJobNotRun: canceled, or manual, skipped or never started once the
	// pipeline ended.
	CIJobNotRun CIJobState = "NotRun"
)

// CIJob is one job of a pipeline. Its name and stage come from GitLab:
// untrusted text, shown and never put into a prompt.
type CIJob struct {
	// ID of the job in GitLab.
	ID    int64      `json:"id"`
	Name  string     `json:"name"`
	State CIJobState `json:"state"`
	// +optional
	Stage string `json:"stage,omitempty"`
	// +optional
	StartedAt *metav1.Time `json:"startedAt,omitempty"`
	// +optional
	FinishedAt *metav1.Time `json:"finishedAt,omitempty"`
}

// CIJobs are the jobs of one pipeline, from GitLab's job events. They are
// for people to look at: nothing decides by them.
type CIJobs struct {
	// PipelineID the jobs are of. They count only while it is the pipeline
	// of the object that holds them (Of).
	PipelineID int64 `json:"pipelineID"`
	// The jobs of the pipeline by state, those not in Items included.
	// +optional
	Failed int32 `json:"failed,omitempty"`
	// +optional
	Running int32 `json:"running,omitempty"`
	// +optional
	Waiting int32 `json:"waiting,omitempty"`
	// +optional
	MayFail int32 `json:"mayFail,omitempty"`
	// +optional
	Passed int32 `json:"passed,omitempty"`
	// +optional
	NotRun int32 `json:"notRun,omitempty"`
	// Items are the first jobs in the order Failed, Running, Waiting,
	// MayFail, Passed, NotRun, then by start and ID.
	// +optional
	// +listType=atomic
	// +kubebuilder:validation:MaxItems=30
	Items []CIJob `json:"items,omitempty"`
}

// CIJobStates are the states in the order of Items.
var CIJobStates = []CIJobState{CIJobFailed, CIJobRunning, CIJobWaiting, CIJobMayFail, CIJobPassed, CIJobNotRun}

// NewCIJobs counts and sorts the jobs of a pipeline and keeps the first
// MaxCIJobs; nil without a job. It sorts jobs in place.
func NewCIJobs(pipelineID int64, jobs []CIJob) *CIJobs {
	if len(jobs) == 0 {
		return nil
	}
	out := &CIJobs{PipelineID: pipelineID}
	for _, j := range jobs {
		if n := out.Count(j.State); n != nil {
			*n++
		}
	}
	slices.SortFunc(jobs, compareCIJobs)
	out.Items = slices.Clone(jobs[:min(len(jobs), MaxCIJobs)])
	return out
}

func compareCIJobs(a, b CIJob) int {
	if c := cmp.Compare(slices.Index(CIJobStates, a.State), slices.Index(CIJobStates, b.State)); c != 0 {
		return c
	}
	switch {
	case a.StartedAt != nil && b.StartedAt == nil:
		return -1
	case a.StartedAt == nil && b.StartedAt != nil:
		return 1
	case a.StartedAt != nil:
		if c := a.StartedAt.Time.Compare(b.StartedAt.Time); c != 0 {
			return c
		}
	}
	return cmp.Compare(a.ID, b.ID)
}

// Count is the count of a state, nil for an unknown one.
func (j *CIJobs) Count(s CIJobState) *int32 {
	switch s {
	case CIJobFailed:
		return &j.Failed
	case CIJobRunning:
		return &j.Running
	case CIJobWaiting:
		return &j.Waiting
	case CIJobMayFail:
		return &j.MayFail
	case CIJobPassed:
		return &j.Passed
	case CIJobNotRun:
		return &j.NotRun
	}
	return nil
}

// Total is the number of jobs of the pipeline, those not in Items included.
func (j *CIJobs) Total() int32 {
	if j == nil {
		return 0
	}
	return j.Failed + j.Running + j.Waiting + j.MayFail + j.Passed + j.NotRun
}

// Of returns the jobs if they are of the pipeline, else nil. Every reader
// asks it with the pipeline ID next to the jobs: the CI loop sets a new
// pipeline on a status that still has the jobs of the one before.
func (j *CIJobs) Of(pipelineID int64) *CIJobs {
	if j == nil || pipelineID == 0 || j.PipelineID != pipelineID {
		return nil
	}
	return j
}

// WithoutJobs returns a copy without the jobs of the home pipeline and of
// the companions', for prompts: job names are text from outside.
func (s *CIStatus) WithoutJobs() *CIStatus {
	out := s.DeepCopy()
	if out == nil {
		return nil
	}
	out.Jobs = nil
	for i := range out.Companions {
		out.Companions[i].Jobs = nil
	}
	return out
}

// DropJobs removes every stored job from the status: those of its pipeline,
// of the companions' and of the releases'. Whatever shows a whole task to a
// model calls it on a copy first.
func (s *AgentTaskStatus) DropJobs() {
	s.CI = s.CI.WithoutJobs()
	if s.Autopilot != nil {
		for i := range s.Autopilot.Releases {
			s.Autopilot.Releases[i].Jobs = nil
		}
	}
}

// WantsJobEvents reports whether the hook sends job events and the operator
// uses them: jobEvents is on when unset, as in a set's template.
func (w WebhookSpec) WantsJobEvents() bool { return w.JobEvents == nil || *w.JobEvents }

// CIJobStateOf is the state of a job with a status of GitLab while its
// pipeline runs, and false for an unknown status. A manual or skipped job is
// Waiting until the pipeline ends.
func CIJobStateOf(status string, allowFailure bool) (CIJobState, bool) {
	switch status {
	case "created", "waiting_for_resource", "preparing", "waiting_for_callback", "pending", "scheduled", "manual", "skipped":
		return CIJobWaiting, true
	case "running", "canceling":
		return CIJobRunning, true
	case "success":
		return CIJobPassed, true
	case "failed":
		if allowFailure {
			return CIJobMayFail, true
		}
		return CIJobFailed, true
	case "canceled":
		return CIJobNotRun, true
	}
	return "", false
}
