package ui

import (
	"context"
	"slices"
	"sync"

	"k8s.io/apimachinery/pkg/api/equality"
	toolscache "k8s.io/client-go/tools/cache"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// Event tells the browser that a resource changed. It carries no content:
// the browser fetches what it shows again, through the access checks.
type Event struct {
	Kind      string `json:"kind"` // project, task, activity, ci, research, plan or job
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	// Project is the project of a project, task, plan or job, empty for a
	// research.
	Project string `json:"project"`
}

// EventActivity is the kind of an AgentTask's change of nothing but
// status.run.activity, which comes several times a minute while a run works:
// only the views that show it load again, not lists, counts and notifications.
const EventActivity = "activity"

// EventCI is the kind of an AgentTask's change of nothing but the jobs of its
// pipelines (its own, the companions' and those of releases), which comes every
// few seconds while one runs. Only the live map takes it.
const EventCI = "ci"

// EventResearch is the kind of an AgentResearch's events.
const EventResearch = "research"

// EventPlan is the kind of an AgentPlan's events.
const EventPlan = "plan"

// EventJob is the kind of an AgentJob's events.
const EventJob = "job"

// Hub fans out change events to the open event streams.
type Hub struct {
	mu   sync.Mutex
	subs map[*subscription]struct{}
}

type subscription struct {
	ch    chan Event
	allow func(Event) bool
}

// NewHub returns an empty hub.
func NewHub() *Hub {
	return &Hub{subs: map[*subscription]struct{}{}}
}

// Subscribe returns the events allow lets through, until cancel is called.
func (h *Hub) Subscribe(allow func(Event) bool) (events <-chan Event, cancel func()) {
	s := &subscription{ch: make(chan Event, 32), allow: allow}
	h.mu.Lock()
	h.subs[s] = struct{}{}
	h.mu.Unlock()
	return s.ch, func() {
		h.mu.Lock()
		delete(h.subs, s)
		h.mu.Unlock()
	}
}

// Publish sends e to every subscriber that may see it. A subscriber whose
// buffer is full misses it: the events still queued make its browser
// fetch again after this change. An activity or a change of jobs makes it fetch
// little, so these only take the first half of the buffer: another event is
// never missed for them.
func (h *Hub) Publish(e Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.subs {
		if !s.allow(e) || (e.Kind == EventActivity || e.Kind == EventCI) && len(s.ch) >= cap(s.ch)/2 {
			continue
		}
		select {
		case s.ch <- e:
		default:
		}
	}
}

// Watch publishes every change of AgentProjects and AgentTasks in the cache,
// with research of AgentResearches (without, the UI may not read them), with
// plans of AgentPlans (they need the chat login) and with jobs of AgentJobs
// (without a registered app the UI may not read them).
func Watch(ctx context.Context, informers cache.Informers, hub *Hub, research, plans, jobs bool) error {
	objs := []client.Object{&aiv1.AgentProject{}, &aiv1.AgentTask{}}
	if research {
		objs = append(objs, &aiv1.AgentResearch{})
	}
	if plans {
		objs = append(objs, &aiv1.AgentPlan{})
	}
	if jobs {
		objs = append(objs, &aiv1.AgentJob{})
	}
	for _, obj := range objs {
		inf, err := informers.GetInformer(ctx, obj)
		if err != nil {
			return err
		}
		publish := func(o any) {
			if e, ok := eventOf(o); ok {
				hub.Publish(e)
			}
		}
		if _, err := inf.AddEventHandler(toolscache.ResourceEventHandlerFuncs{
			AddFunc: publish,
			UpdateFunc: func(old, o any) {
				if e, ok := eventOf(o); ok {
					if kind := quietKind(old, o); kind != "" {
						e.Kind = kind
					}
					hub.Publish(e)
				}
			},
			DeleteFunc: publish,
		}); err != nil {
			return err
		}
	}
	return nil
}

// quietKind is EventActivity or EventCI for an update from old to o that
// changed the activity of a task's run, or the jobs of its pipelines, and
// nothing else, and "" for any other. A change of both is an activity.
func quietKind(old, o any) string {
	was, ok := old.(*aiv1.AgentTask)
	now, isTask := o.(*aiv1.AgentTask)
	if !ok || !isTask {
		return ""
	}
	kind := ""
	switch {
	case !equality.Semantic.DeepEqual(was.Status.Run.Activity, now.Status.Run.Activity):
		kind = EventActivity
	case !equality.Semantic.DeepEqual(was.Status.CI, now.Status.CI) || !equality.Semantic.DeepEqual(was.Status.Autopilot, now.Status.Autopilot):
		kind = EventCI
	default:
		return ""
	}
	a, b := withoutJobs(was), withoutJobs(now)
	for _, t := range []*aiv1.AgentTask{a, b} { // what every write changes
		t.ResourceVersion, t.ManagedFields, t.Status.Run.Activity = "", nil, nil
	}
	if !equality.Semantic.DeepEqual(a, b) {
		return ""
	}
	return kind
}

// withoutJobs is a copy of t without the jobs of its pipelines. It shares the
// rest with t.
func withoutJobs(t *aiv1.AgentTask) *aiv1.AgentTask {
	out := *t
	out.Status.CI = t.Status.CI.WithoutJobs()
	if ap := t.Status.Autopilot; ap != nil && len(ap.Releases) > 0 {
		short := *ap
		short.Releases = slices.Clone(ap.Releases)
		for i := range short.Releases {
			short.Releases[i].Jobs = nil
		}
		out.Status.Autopilot = &short
	}
	return &out
}

func eventOf(o any) (Event, bool) {
	if d, ok := o.(toolscache.DeletedFinalStateUnknown); ok {
		o = d.Obj
	}
	switch v := o.(type) {
	case *aiv1.AgentProject:
		return Event{Kind: "project", Namespace: v.Namespace, Name: v.Name, Project: v.Name}, true
	case *aiv1.AgentTask:
		return Event{Kind: "task", Namespace: v.Namespace, Name: v.Name, Project: v.Spec.ProjectRef}, true
	case *aiv1.AgentResearch:
		return Event{Kind: EventResearch, Namespace: v.Namespace, Name: v.Name}, true
	case *aiv1.AgentJob:
		return Event{Kind: EventJob, Namespace: v.Namespace, Name: v.Name, Project: v.Spec.ProjectRef}, true
	case *aiv1.AgentPlan:
		return Event{Kind: EventPlan, Namespace: v.Namespace, Name: v.Name, Project: v.Spec.ProjectRef}, true
	}
	return Event{}, false
}
