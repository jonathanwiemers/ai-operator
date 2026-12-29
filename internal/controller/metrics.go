package controller

import (
	"slices"
	"sync"

	"github.com/prometheus/client_golang/prometheus"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/metrics"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
)

// taskStalled is 1 while a task's run is stalled (condition Stalled=True).
// The series is deleted when the stall clears or the task is gone, so
// cardinality stays at the stalled tasks.
var taskStalled = prometheus.NewGaugeVec(prometheus.GaugeOpts{
	Name: "ai_operator_task_stalled",
	Help: "1 while the task's run is stalled (condition Stalled=True)",
}, []string{"namespace", "task", "reason"})

// gitlabRequests counts the HTTP requests sent to GitLab, retries included,
// by kind (rest, graphql), owner (the AgentProject or AgentProjectSet name)
// and op (the client method, e.g. ListIssues; "unknown" when the client does
// not say).
var gitlabRequests = prometheus.NewCounterVec(prometheus.CounterOpts{
	Name: "ai_operator_gitlab_requests_total",
	Help: "HTTP requests sent to GitLab, retries included, by kind (rest, graphql), owner and op (client method)",
}, []string{"kind", "owner", "op"})

// projectSyncs counts AgentProject reconciles by what they read from
// GitLab: full (every issue and MR), light (milestones only) or skipped
// (a webhook or the project set covered it, nothing read).
var projectSyncs = prometheus.NewCounterVec(prometheus.CounterOpts{
	Name: "ai_operator_project_syncs_total",
	Help: "AgentProject reconciles by kind: full, light (milestones only) or skipped (covered by webhooks or the set)",
}, []string{"namespace", "project", "kind"})

// gitlabRateLimitRemaining is the bot's latest RateLimit-Remaining, by GitLab
// user: the bucket is per user, so projects sharing a token share a series.
var gitlabRateLimitRemaining = prometheus.NewGaugeVec(prometheus.GaugeOpts{
	Name: "ai_operator_gitlab_ratelimit_remaining",
	Help: "GitLab API requests the user has left in the current rate limit window (RateLimit-Remaining)",
}, []string{"user"})

// gitlabPacedSeconds reads the operator's GitLab calls' waits for the rate
// limit's reset, by priority.
func gitlabPacedSeconds(p gitlab.Priority) prometheus.CounterFunc {
	return prometheus.NewCounterFunc(prometheus.CounterOpts{
		Name:        "ai_operator_gitlab_paced_seconds_total",
		Help:        "Seconds the operator's GitLab calls waited for the rate limit's reset, by priority (background, work)",
		ConstLabels: prometheus.Labels{"priority": p.String()},
	}, func() float64 { return gitlab.PacedSeconds(p) })
}

func init() {
	metrics.Registry.MustRegister(taskStalled, gitlabRequests, projectSyncs, gitlabRateLimitRemaining,
		gitlabPacedSeconds(gitlab.Background), gitlabPacedSeconds(gitlab.Work), queuedForRoom, fitRefusals)
}

// countGitLabRequests adds what a client sent to the counter. Call it once
// per client, after its last use. Values that are 0 create no series.
func countGitLabRequests(owner string, gl any) {
	c, ok := gl.(interface{ Stats() gitlab.Stats })
	if !ok {
		return
	}
	st := c.Stats()
	byKind := map[string]int64{"rest": st.Requests - st.GraphQL, "graphql": st.GraphQL}
	for k, n := range st.Ops {
		if n > 0 {
			gitlabRequests.WithLabelValues(k.Kind, owner, k.Op).Add(float64(n))
			byKind[k.Kind] -= n
		}
	}
	for kind, n := range byKind {
		if n > 0 {
			gitlabRequests.WithLabelValues(kind, owner, "unknown").Add(float64(n))
		}
	}
}

// stallMetricReasons are the only Stalled=True reasons exported as a series.
var stallMetricReasons = []string{
	aiv1.StallReasonSilent,
	aiv1.StallReasonPodPending,
	aiv1.StallReasonCrashLoop,
	aiv1.StallReasonOverdue,
}

// setTaskStalled replaces any series for the task with reason=1.
func setTaskStalled(namespace, task, reason string) {
	clearTaskStalled(namespace, task)
	taskStalled.WithLabelValues(namespace, task, reason).Set(1)
}

// clearTaskStalled removes every stalled series for the task.
func clearTaskStalled(namespace, task string) {
	taskStalled.DeletePartialMatch(prometheus.Labels{"namespace": namespace, "task": task})
}

// syncTaskStalledMetric drives the gauge from the persisted Stalled
// condition after a successful status patch. Unknown reasons are cleared
// so a status write cannot grow cardinality.
func syncTaskStalledMetric(task *aiv1.AgentTask) {
	if c := meta.FindStatusCondition(task.Status.Conditions, aiv1.ConditionStalled); c != nil && c.Status == metav1.ConditionTrue &&
		slices.Contains(stallMetricReasons, c.Reason) {
		setTaskStalled(task.Namespace, task.Name, c.Reason)
		return
	}
	clearTaskStalled(task.Namespace, task.Name)
}

// queuedForRoom is the number of tasks whose last room check refused them,
// by node ("" when no node matches the agents' selector and tolerations).
// A node's series is deleted when it drops to 0.
var queuedForRoom = prometheus.NewGaugeVec(prometheus.GaugeOpts{
	Name: "ai_operator_queued_for_room",
	Help: "Agent tasks queued because no node has room for their pod, by node",
}, []string{"node"})

// fitRefusals counts the room checks that kept a task queued, by node.
var fitRefusals = prometheus.NewCounterVec(prometheus.CounterOpts{
	Name: "ai_operator_fit_refusals_total",
	Help: "Room checks that kept an agent run queued, by node",
}, []string{"node"})

// roomWaits maps each task refused for room (namespace/name) to its node;
// it drives queuedForRoom. After a restart it refills within one queueRetry.
var roomWaits = struct {
	sync.Mutex
	nodes map[types.NamespacedName]string
}{nodes: map[types.NamespacedName]string{}}

// setQueuedForRoom records a refused room check of the task on node.
func setQueuedForRoom(task types.NamespacedName, node string) {
	fitRefusals.WithLabelValues(node).Inc()
	updateRoomWait(task, node, true)
}

// clearQueuedForRoom forgets the task's wait for room, if any.
func clearQueuedForRoom(task types.NamespacedName) {
	updateRoomWait(task, "", false)
}

func updateRoomWait(task types.NamespacedName, node string, waiting bool) {
	roomWaits.Lock()
	defer roomWaits.Unlock()
	old, had := roomWaits.nodes[task]
	if waiting {
		roomWaits.nodes[task] = node
	} else {
		delete(roomWaits.nodes, task)
	}
	var affected []string
	if had {
		affected = append(affected, old)
	}
	if waiting && (!had || node != old) {
		affected = append(affected, node)
	}
	for _, n := range affected {
		count := 0
		for _, v := range roomWaits.nodes {
			if v == n {
				count++
			}
		}
		if count == 0 {
			queuedForRoom.DeleteLabelValues(n)
		} else {
			queuedForRoom.WithLabelValues(n).Set(float64(count))
		}
	}
}
