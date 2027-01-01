package ui

import (
	"context"
	"fmt"
	"net/http/httptest"
	"testing"
	"testing/fstest"
	"time"

	"github.com/go-logr/logr"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// cacheReader lists deep copies of its objects, as the informer cache does.
type cacheReader struct {
	client.Reader
	projects aiv1.AgentProjectList
	tasks    aiv1.AgentTaskList
}

func (c *cacheReader) List(_ context.Context, l client.ObjectList, _ ...client.ListOption) error {
	switch l := l.(type) {
	case *aiv1.AgentProjectList:
		c.projects.DeepCopyInto(l)
	case *aiv1.AgentTaskList:
		c.tasks.DeepCopyInto(l)
	}
	return nil
}

// benchReader has 40 projects of 5 milestones: 10 issues, a spec task and a
// pilot each, one of them running.
func benchReader() *cacheReader {
	c, now := &cacheReader{}, metav1.NewTime(time.Now().Add(-time.Hour))
	for p := range 40 {
		name := fmt.Sprintf("p%02d", p)
		c.projects.Items = append(c.projects.Items, aiv1.AgentProject{Namespace: "team-a", Name: name})
		add := func(task string, spec aiv1.AgentTaskSpec, st aiv1.AgentTaskStatus) {
			spec.ProjectRef = name
			c.tasks.Items = append(c.tasks.Items, aiv1.AgentTask{Namespace: "team-a", Name: name + "-" + task, Spec: spec, Status: st})
		}
		for m := range int64(5) {
			ms := &aiv1.MilestoneRef{IID: m + 1, Title: "A milestone"}
			st := aiv1.AgentTaskStatus{Phase: aiv1.TaskPhaseHibernated, Run: aiv1.RunStatus{ObservedRunRequest: 1, LastResult: aiv1.RunResultSucceeded, LastActivityTime: &now},
				Autopilot: &aiv1.AutopilotStatus{Phase: aiv1.AutopilotRunning}}
			for i := range int64(10) {
				iid := m*10 + i + 1
				item, impl := aiv1.AutopilotItemMerged, aiv1.AgentTaskStatus{Phase: aiv1.TaskPhaseHibernated, Run: aiv1.RunStatus{ObservedRunRequest: 1, LastResult: aiv1.RunResultSucceeded, LastActivityTime: &now}}
				if i == 9 {
					item, impl.Phase, impl.Run.ObservedRunRequest, impl.Run.ActiveRunRequest = aiv1.AutopilotItemActive, aiv1.TaskPhaseRunning, 0, 1
				}
				st.Autopilot.Items = append(st.Autopilot.Items, aiv1.AutopilotItem{IID: iid, State: item})
				st.Plan = append(st.Plan, aiv1.PlannedIssue{IID: iid, Title: "An issue"})
				add(fmt.Sprintf("i%d", iid), aiv1.AgentTaskSpec{Type: aiv1.TaskTypeImplement, RunRequest: 1, Milestone: ms, Issue: &aiv1.IssueRef{IID: iid, Title: "An issue"}}, impl)
			}
			add(fmt.Sprintf("spec-m%d", m), aiv1.AgentTaskSpec{Type: aiv1.TaskTypeSpec, Autopilot: true, RunRequest: 1, Milestone: ms}, st)
			add(fmt.Sprintf("pilot-m%d", m), aiv1.AgentTaskSpec{Type: aiv1.TaskTypeCoordinate, Milestone: ms}, aiv1.AgentTaskStatus{Phase: aiv1.TaskPhaseIdle})
		}
	}
	return c
}

func benchServer(b *testing.B) *Server {
	cfg := &Config{Auth: AuthConfig{Mode: AuthNone}, ExternalURL: "http://127.0.0.1"}
	cfg.Default()
	s, err := NewServer(cfg, benchReader(), NewHub(), fstest.MapFS{}, logr.Discard())
	if err != nil {
		b.Fatal(err)
	}
	return s
}

// BenchmarkMap is one build of the live map and its comparison with the one
// before.
func BenchmarkMap(b *testing.B) {
	s := benchServer(b)
	p := Principal{Username: "ada"}
	last, err := s.mapOf(b.Context(), p, mapStored{done: doneMilestones{}})
	if err != nil || len(last.Cards) == 0 {
		b.Fatal(len(last.Cards), err)
	}
	for b.Loop() {
		m, err := s.mapOf(b.Context(), p, mapStored{done: doneMilestones{}})
		if err != nil {
			b.Fatal(err)
		}
		mapDiff(last, m)
	}
	b.ReportMetric(float64(len(mapJSON(last)))/1024, "kB")
}

// BenchmarkProjects is GET /projects.
func BenchmarkProjects(b *testing.B) {
	h := benchServer(b).Handler()
	b.ReportAllocs()
	for b.Loop() {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1/api/v1/projects", nil))
		if w.Code != 200 {
			b.Fatal(w.Code, w.Body.String())
		}
	}
}
