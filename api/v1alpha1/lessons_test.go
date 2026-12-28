package v1alpha1

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestLessonsDefaults(t *testing.T) {
	l := AgentProjectSpec{}.WithDefaults().Lessons
	if !l.On() || l.Enabled == nil || l.MaxUSD != "5" {
		t.Errorf("defaults: %+v", l)
	}
	if l.Agent.Engine != EngineClaude || l.Agent.Model != "opus" || l.Agent.Effort != "high" {
		t.Errorf("agent defaults: %+v", l.Agent)
	}

	off := false
	in := AgentProjectSpec{Lessons: LessonsSpec{Enabled: &off, MaxUSD: "2.50", Agent: RoleSpec{Engine: EngineCursor, Model: "auto"}}}
	l = in.WithDefaults().Lessons
	if l.On() || l.MaxUSD != "2.50" || l.Agent.Engine != EngineCursor || l.Agent.Model != "auto" || l.Agent.Effort != "" {
		t.Errorf("set values must stay: %+v", l)
	}
}

func TestLessonsFallbackErrors(t *testing.T) {
	s := AgentProjectSpec{Lessons: LessonsSpec{Agent: RoleSpec{Fallback: &RoleFallback{Engine: EngineClaude, Model: "opus"}}}}.WithDefaults()
	if errs := s.FallbackErrors(); len(errs) != 1 || !strings.HasPrefix(errs[0], "lessons: ") {
		t.Errorf("a fallback on the role's own engine must be refused: %v", errs)
	}
}

func TestLessonsProjectSchema(t *testing.T) {
	crd := loadCRD(t, "agentprojects")
	admit := func(s map[string]any) (map[string]any, string) {
		obj, errs := crd.admit(map[string]any{"spec": s})
		if obj == nil {
			t.Fatalf("rejected: %v", errs)
		}
		l, _ := spec(obj)["lessons"].(map[string]any)
		return l, strings.Join(errs, "\n")
	}
	l, errs := admit(map[string]any{})
	if l["enabled"] != true || l["maxUSD"] != "5" || strings.Contains(errs, "lessons") {
		t.Errorf("without spec.lessons: %v, %s", l, errs)
	}

	// enabled: false survives the Go type and the CRD.
	off := false
	raw, err := json.Marshal(AgentProjectSpec{Lessons: LessonsSpec{Enabled: &off}})
	if err != nil {
		t.Fatal(err)
	}
	var sent map[string]any
	if err := json.Unmarshal(raw, &sent); err != nil {
		t.Fatal(err)
	}
	l, errs = admit(map[string]any{"lessons": sent["lessons"]})
	if l["enabled"] != false || l["maxUSD"] != "5" || strings.Contains(errs, "lessons") {
		t.Errorf("enabled false: %v, %s", l, errs)
	}

	if _, errs := admit(map[string]any{"lessons": map[string]any{"maxUSD": "abc"}}); !strings.Contains(errs, "maxUSD") {
		t.Errorf("bad budget admitted: %s", errs)
	}
}

func TestLessonsTaskSchema(t *testing.T) {
	crd := loadCRD(t, "agenttasks")
	task := func(edit func(p map[string]any), n int) map[string]any {
		var ps []any
		for range n {
			p := map[string]any{"title": "Say it once", "target": "repo", "files": []any{"CLAUDE.md"}, "change": "x", "why": "y",
				"evidence": []any{"E1", "E2", "E3"}, "problem": "z", "jobs": []any{"E2"}}
			edit(p)
			ps = append(ps, p)
		}
		return map[string]any{
			"spec": map[string]any{"projectRef": "shop", "type": "Lessons", "runRequest": int64(1), "lessons": map[string]any{
				"digest": "{}", "pastTitles": []any{"Old"}, "operatorTarget": true, "requestedAt": "2026-12-23T00:00:00Z"}},
			"status": map[string]any{"lessons": map[string]any{"request": int64(1), "proposals": ps, "dropped": []any{"cites 2 milestones"}}},
		}
	}
	keep := func(map[string]any) {}
	// A stored proposal from before problem and jobs stays valid.
	old := func(p map[string]any) { delete(p, "problem"); delete(p, "jobs") }
	if _, errs := crd.admit(task(old, 1)); strings.Contains(strings.Join(errs, "\n"), "lessons") {
		t.Errorf("a proposal without a problem rejected: %v", errs)
	}
	if _, errs := crd.admit(task(keep, 5)); strings.Contains(strings.Join(errs, "\n"), "lessons") || strings.Contains(strings.Join(errs, "\n"), "spec.type") {
		t.Errorf("Lessons task rejected: %v", errs)
	}
	long := task(keep, 1)
	spec(long)["lessons"].(map[string]any)["digest"] = strings.Repeat("x", 65537)
	for want, obj := range map[string]map[string]any{
		"digest":    long,
		"proposals": task(keep, 6),
		"title":     task(func(p map[string]any) { p["title"] = strings.Repeat("x", 121) }, 1),
		"target":    task(func(p map[string]any) { p["target"] = "cluster" }, 1),
		"problem":   task(func(p map[string]any) { p["problem"] = strings.Repeat("x", 201) }, 1),
	} {
		if _, errs := crd.admit(obj); !strings.Contains(strings.Join(errs, "\n"), want) {
			t.Errorf("bad %s admitted: %v", want, errs)
		}
	}
}

func TestLessonsOwners(t *testing.T) {
	project := &AgentProject{Namespace: "agents", Name: "shop"}
	task := func(ref string, typ TaskType, owners ...string) AgentTask {
		return AgentTask{Namespace: "agents", Spec: AgentTaskSpec{ProjectRef: ref, Type: typ, OwnerSubjects: owners}}
	}
	gone := task("shop", TaskTypeSpec, "gone")
	gone.DeletionTimestamp = &metav1.Time{}
	elsewhere := task("shop", TaskTypeSpec, "elsewhere")
	elsewhere.Namespace = "other"
	tasks := []AgentTask{task("shop", TaskTypeSpec, "zoe", "bob"), task("shop", TaskTypeSpec, "bob", "amy"),
		task("shop", TaskTypeImplement, "impl"), task("blog", TaskTypeSpec, "eve"), gone, elsewhere}

	if got := LessonsOwners(project, tasks); !slices.Equal(got, []string{"amy", "bob", "zoe"}) {
		t.Errorf("fallback to the Spec tasks: %v", got)
	}
	if got := LessonsOwners(project, tasks[2:]); len(got) != 0 {
		t.Errorf("no owners: %v", got)
	}
	project.Spec.LooseIssues.OwnerSubjects = []string{"queue"}
	if got := LessonsOwners(project, tasks); !slices.Equal(got, []string{"queue"}) {
		t.Errorf("the queue's owners win: %v", got)
	}
}
