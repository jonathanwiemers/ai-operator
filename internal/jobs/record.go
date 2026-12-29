package jobs

import (
	"net/url"
	"strings"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

const (
	// CallbackNotSent starts status.callback.error of a callback that is given
	// up without an attempt. A later start of the operator knows it by that.
	CallbackNotSent = "not sent: "
	// MaxCallbackAttempts is how often a callback is tried.
	MaxCallbackAttempts = 5
)

// RecordOf returns job as the history has it: without its prompt, its token
// and the full URLs of its MCP server and callback. FinishedAt is zero while
// the job has not ended.
func RecordOf(job *aiv1.AgentJob) store.Job {
	spec, st := &job.Spec, &job.Status
	out := store.Job{UID: string(job.UID), Namespace: job.Namespace, Project: spec.ProjectRef, Client: spec.Client, Name: job.Name,
		Title: spec.Title, Link: string(spec.Link), Phase: string(st.Phase), Message: st.Message, Engine: string(st.Engine),
		Model: spec.Model, WebSearch: spec.WebSearch, MaxCostUSD: aiv1.CostOf(spec.MaxCostUSD), TimeoutSeconds: spec.TimeoutSeconds,
		CreatedAt: job.CreationTimestamp.Time}
	if st.Phase == "" {
		out.Phase = string(aiv1.JobPhasePending)
	}
	if u, err := url.Parse(string(spec.MCP.URL)); err == nil {
		out.MCPHost = strings.ToLower(u.Host)
	}
	if st.CostUSD != "" {
		cost := aiv1.CostOf(st.CostUSD)
		out.CostUSD = &cost
	}
	if st.StartedAt != nil {
		started := st.StartedAt.Time
		out.StartedAt = &started
	}
	if st.FinishedAt != nil {
		out.FinishedAt = st.FinishedAt.Time
	}
	out.Callback, out.CallbackError = callbackOf(job)
	return out
}

// callbackOf says how telling the app about the job's end goes. A job that
// has not ended has nothing to tell yet.
func callbackOf(job *aiv1.AgentJob) (state store.JobCallback, problem string) {
	if job.Spec.CallbackURL == "" || !job.Finished() {
		return "", ""
	}
	cb := job.Status.Callback
	switch {
	case cb == nil:
		return store.JobCallbackPending, ""
	case cb.DeliveredAt != nil:
		return store.JobCallbackDelivered, ""
	case cb.Attempts >= MaxCallbackAttempts || strings.HasPrefix(cb.Error, CallbackNotSent):
		return store.JobCallbackFailed, cb.Error
	}
	return store.JobCallbackPending, cb.Error
}

// Usage sums what the calls in a job's status used.
func Usage(job *aiv1.AgentJob) store.JobCalls {
	out := store.JobCalls{Tools: map[string]int64{}}
	for _, c := range job.Status.Calls {
		out.Turns += c.Turns
		out.DurationMS += c.DurationMS
		for name, used := range c.ToolResults {
			out.Tools[name] += int64(used.Calls)
		}
	}
	return out
}

// CallTask is the task under which a job's calls are in the history.
func CallTask(client, name string) string { return "job/" + client + "/" + name }

// CallKey starts the keys of a job's calls in the history.
func CallKey(uid string) string { return "job/" + uid }
