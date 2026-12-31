package webhook

import (
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"strings"
	"time"

	"github.com/go-logr/logr"
	"github.com/prometheus/client_golang/prometheus"
	"sigs.k8s.io/controller-runtime/pkg/metrics"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/textutil"
)

// The longest texts, in bytes, taken from a job event. GitLab allows 255
// characters in a job's name, and two jobs must not become one by the cut.
const (
	maxJobName   = 255
	maxJobStage  = 60
	maxJobRunner = 120
)

// JobEvent is what a job event tells of one job. Its texts are untrusted,
// cut to a constant length, and for people to look at only.
type JobEvent struct {
	PipelineID, ID      int64
	SHA                 string
	Name, Stage, Runner string
	// State is the job's while its pipeline runs (aiv1.CIJobStateOf).
	State aiv1.CIJobState
	// Created is true for the event of the job's creation.
	Created bool
	// The times are zero when GitLab sends none.
	CreatedAt, StartedAt, FinishedAt, ChangedAt time.Time
}

// JobSink takes the job events of a GitLab project (normalized path) for the
// AgentTasks of namespace, the one whose webhook secret signed them.
type JobSink interface {
	RecordJob(namespace, project string, ev JobEvent) JobResult
}

// JobResult is what became of a job event.
type JobResult string

const (
	// JobRecorded: the job of a pipeline an AgentTask has changed.
	JobRecorded JobResult = "recorded"
	// JobWaiting: kept, no AgentTask has the pipeline yet.
	JobWaiting JobResult = "waiting"
	// JobStale: older than what is known of the job, or the same.
	JobStale JobResult = "stale"
	// JobBroken: without an ID, of an unknown status or unreadable.
	JobBroken JobResult = "broken"
	// JobOff: the project has spec.webhook.jobEvents: false.
	JobOff JobResult = "off"
	// JobDropped: over a bound of the recorder, or nothing records.
	JobDropped JobResult = "dropped"
)

// jobEvents counts the job events with a valid token by JobResult, once per
// namespace that has the project.
var jobEvents = prometheus.NewCounterVec(prometheus.CounterOpts{
	Name: "ai_operator_ci_job_events_total",
	Help: "GitLab job events by result (recorded, waiting, stale, broken, off, dropped)",
}, []string{"result"})

func init() {
	metrics.Registry.MustRegister(jobEvents)
}

// isJobEvent reports whether the delivery is a job event, by its header or by
// its body: either is enough to keep it from waking anything.
func isJobEvent(header string, body []byte) bool {
	if eventLabel(header) == "job" {
		return true
	}
	var ev struct {
		ObjectKind string `json:"object_kind"`
	}
	return json.Unmarshal(body, &ev) == nil && ev.ObjectKind == "build"
}

// recordJob hands a job event on path to Jobs, once for each namespace with
// an AgentProject of projects on it, or else a set of sets that hooked it. It wakes nothing and leaves Deliveries alone. It returns false when
// path is nobody's.
func (r *Receiver) recordJob(projects []*aiv1.AgentProject, sets []*aiv1.AgentProjectSet, path string, body []byte) bool {
	on := map[string]bool{} // by namespace: one of its owners wants job events
	for _, p := range projects {
		if strings.EqualFold(p.Spec.GitLab.Project, path) {
			on[p.Namespace] = on[p.Namespace] || p.Spec.Webhook.WantsJobEvents()
		}
	}
	bySet := map[string]bool{}
	for _, set := range hookedSets(sets, path) {
		if _, ok := on[set.Namespace]; ok {
			continue // the AgentProject's setting counts
		}
		tmpl, err := set.Spec.DecodeTemplate()
		bySet[set.Namespace] = bySet[set.Namespace] || err == nil && tmpl.Webhook.WantsJobEvents()
	}
	maps.Copy(on, bySet)
	ev, err := decodeJob(body)
	for namespace, wanted := range on {
		result := JobDropped
		switch {
		case !wanted:
			result = JobOff
		case err != nil:
			result = JobBroken
		case r.Jobs != nil:
			result = r.Jobs.RecordJob(namespace, aiv1.NormalizeProject(path), ev)
		}
		jobEvents.WithLabelValues(string(result)).Inc()
	}
	return len(on) > 0
}

var errBrokenJob = errors.New("broken job event")

// decodeJob reads a job event's body.
func decodeJob(body []byte) (JobEvent, error) {
	var ev struct {
		PipelineID   int64   `json:"pipeline_id"`
		SHA          string  `json:"sha"`
		ID           int64   `json:"build_id"`
		Name         string  `json:"build_name"`
		Stage        string  `json:"build_stage"`
		Status       string  `json:"build_status"`
		AllowFailure bool    `json:"build_allow_failure"`
		CreatedAt    jobTime `json:"build_created_at"`
		StartedAt    jobTime `json:"build_started_at"`
		FinishedAt   jobTime `json:"build_finished_at"`
		ChangedAt    jobTime `json:"build_status_changed_at"`
		CreatedISO   jobTime `json:"build_created_at_iso"`
		StartedISO   jobTime `json:"build_started_at_iso"`
		FinishedISO  jobTime `json:"build_finished_at_iso"`
		ChangedISO   jobTime `json:"build_status_changed_at_iso"`
		Runner       struct {
			Description string `json:"description"`
		} `json:"runner"`
	}
	if err := json.Unmarshal(body, &ev); err != nil {
		return JobEvent{}, errBrokenJob // err may quote the payload
	}
	state, ok := aiv1.CIJobStateOf(ev.Status, ev.AllowFailure)
	if !ok || ev.PipelineID <= 0 || ev.ID <= 0 || ev.Name == "" {
		return JobEvent{}, errBrokenJob
	}
	return JobEvent{
		PipelineID: ev.PipelineID, ID: ev.ID, SHA: textutil.Cut(ev.SHA, 64),
		Name: JobName(ev.Name), Stage: JobStage(ev.Stage),
		Runner: textutil.Truncate(ev.Runner.Description, maxJobRunner),
		State:  state, Created: ev.Status == "created",
		CreatedAt: ev.CreatedISO.or(ev.CreatedAt), StartedAt: ev.StartedISO.or(ev.StartedAt),
		FinishedAt: ev.FinishedISO.or(ev.FinishedAt), ChangedAt: ev.ChangedISO.or(ev.ChangedAt),
	}, nil
}

// JobName and JobStage cut a job's name and stage to the length kept of them.
func JobName(s string) string  { return textutil.Truncate(s, maxJobName) }
func JobStage(s string) string { return textutil.Truncate(s, maxJobStage) }

// jobTime reads the times of a job event: ISO 8601, or as older versions of
// GitLab write them, "2026-01-01 10:00:00 UTC". null and "" are no time. A
// year no job has is broken: the API server refuses a status with a time after
// 9999, and with it the task's other jobs.
type jobTime struct{ time.Time }

func (t *jobTime) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil || s == "" {
		return err
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05 MST", "2006-01-02 15:04:05 -0700"} {
		v, err := time.Parse(layout, s)
		if err != nil {
			continue
		}
		if v = v.UTC(); v.Year() < 2000 || v.Year() > 9999 {
			break
		}
		t.Time = v
		return nil
	}
	return errBrokenJob
}

func (t jobTime) or(o jobTime) time.Time {
	if t.IsZero() {
		return o.Time
	}
	return t.Time
}

// serveJob answers a job event. A broken one is accepted too: GitLab
// disables a hook that keeps failing. path is nobody's: refused like any
// other delivery.
func (r *Receiver) serveJob(sw *statusWriter, log logr.Logger, projects []*aiv1.AgentProject, sets []*aiv1.AgentProjectSet, path string, body []byte) {
	sw.event = "job"
	if !r.recordJob(projects, sets, path, body) {
		refuseUnknown(sw, log)
		return
	}
	sw.result = "job"
	log.V(1).Info("Webhook job event taken, nothing woken", "project", textutil.Truncate(path, 256))
	sw.WriteHeader(http.StatusAccepted)
}
