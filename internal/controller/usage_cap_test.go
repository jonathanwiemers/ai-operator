package controller

import (
	"context"
	"errors"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

var capNow = time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

// otherProject is a project in another namespace whose freshest claude
// reading has five_hour at pct.
func otherProject(pct int32) *aiv1.AgentProject {
	return &aiv1.AgentProject{
		ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "other"},
		Status: aiv1.AgentProjectStatus{EngineUsage: []aiv1.EngineUsage{{
			Engine:     aiv1.EngineClaude,
			ObservedAt: metav1.NewTime(capNow.Add(-time.Minute)),
			Windows: []aiv1.UsageWindow{{Name: "five_hour", Percent: pct,
				ResetsAt: ptr.To(metav1.NewTime(capNow.Add(2 * time.Hour)))}},
		}}},
	}
}

func TestProjectSyncSharesUsageCap(t *testing.T) {
	e := newProjectEnv(t)
	e.r.Now = func() time.Time { return capNow }
	if err := e.c.Create(e.ctx, otherProject(85)); err != nil {
		t.Fatal(err)
	}
	e.reconcile()
	var p aiv1.AgentProject
	if err := e.c.Get(e.ctx, types.NamespacedName{Namespace: ns, Name: "shop"}, &p); err != nil {
		t.Fatal(err)
	}
	if len(p.Status.EngineUsage) != 1 || p.Status.EngineUsage[0].Engine != aiv1.EngineClaude {
		t.Fatalf("engineUsage = %+v, want the other project's claude reading", p.Status.EngineUsage)
	}
	c := p.Status.UsageCap
	if c == nil || c.Window != "five_hour" || c.Percent != 85 || c.CapPercent != aiv1.DefaultMaxUsagePercent ||
		!c.Until.Equal(ptr.To(metav1.NewTime(capNow.Add(2*time.Hour)))) {
		t.Fatalf("usageCap = %+v, want five_hour 85 of 80 until the reset", c)
	}
}

func TestApplyUsageCap(t *testing.T) {
	s := testScheme(t)
	for _, tc := range []struct {
		name     string
		override *int32
		install  int32
		pct      int32
		want     bool
		wantPct  int32
	}{
		{"default holds at 85", nil, 0, 85, true, aiv1.DefaultMaxUsagePercent},
		{"project 90 runs at 85", ptr.To[int32](90), 0, 85, false, 90},
		{"install 90 runs at 85", nil, 90, 85, false, 90},
		{"below the cap", nil, 0, 70, false, aiv1.DefaultMaxUsagePercent},
		{"install override percent", nil, 75, 70, false, 75},
		{"project override 60", ptr.To[int32](60), 90, 50, false, 60},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := fake.NewClientBuilder().WithScheme(s).WithObjects(otherProject(tc.pct)).Build()
			r := &AgentProjectReconciler{Client: c, Now: func() time.Time { return capNow }, MaxUsagePercent: tc.install}
			p := testProject()
			p.Status.UsageCap = &aiv1.UsageCap{Window: "stale"}
			if err := r.applyUsageCap(context.Background(), p, aiv1.AgentsSpec{MaxUsagePercent: tc.override}); err != nil {
				t.Fatal(err)
			}
			if got := p.Status.UsageCap != nil; got != tc.want {
				t.Fatalf("usageCap = %+v, want held %v", p.Status.UsageCap, tc.want)
			}
			if p.Status.UsageCapPercent != tc.wantPct {
				t.Fatalf("usageCapPercent = %d, want %d", p.Status.UsageCapPercent, tc.wantPct)
			}
		})
	}
}

func TestApplyUsageCapListError(t *testing.T) {
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(otherProject(10)).
		WithInterceptorFuncs(interceptor.Funcs{List: func(context.Context, client.WithWatch, client.ObjectList, ...client.ListOption) error {
			return errors.New("boom")
		}}).Build()
	r := &AgentProjectReconciler{Client: c, Now: func() time.Time { return capNow }}
	p := testProject()
	p.Status.EngineUsage = otherProject(90).Status.EngineUsage
	if err := r.applyUsageCap(context.Background(), p, aiv1.AgentsSpec{}); err == nil {
		t.Fatal("want the list error")
	}
	if p.Status.UsageCap == nil || p.Status.UsageCap.Percent != 90 {
		t.Fatalf("usageCap = %+v, want it from the own reading", p.Status.UsageCap)
	}
	if p.Status.UsageCapPercent != aiv1.DefaultMaxUsagePercent {
		t.Fatalf("usageCapPercent = %d, want %d despite the list error", p.Status.UsageCapPercent, aiv1.DefaultMaxUsagePercent)
	}
}
