package v1alpha1

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// A change keeps the version before it, one of the companions alone too; a
// new draft and a save that changes nothing keep none.
func TestPlanDraftChange(t *testing.T) {
	var s AgentPlanStatus
	d := &s.Drafts[s.AddDraft(metav1.Now())]
	one := PlanDraftVersion{Draft: "One", Title: "T", By: "agent"}
	if d.Change(one); d.Previous != nil || d.Revision != 1 || d.Key != 1 || d.CreatedAt == nil {
		t.Fatalf("new draft: %+v", d)
	}
	if d.Change(PlanDraftVersion{Draft: "One", Title: "T", By: "owner"}); d.Previous != nil || d.Revision != 2 || d.By != "owner" {
		t.Fatalf("unchanged: %+v", d)
	}
	two := PlanDraftVersion{Draft: "One", Title: "T", Companions: []string{"g/p"}, By: "agent"}
	d.Change(two)
	if !reflect.DeepEqual(d.Previous, &PlanDraftVersion{Draft: "One", Title: "T", By: "owner"}) || d.Revision != 3 {
		t.Fatalf("companions: %+v", d)
	}
}

func TestPlanDraftUndo(t *testing.T) {
	// A draft from before the fields: its first change can be undone.
	d := &PlanDraft{Key: 2, Title: "Old", Draft: "One", Companions: []string{"g/p"}, Revision: 4, By: "agent"}
	if before := *d; d.Undo() || !reflect.DeepEqual(*d, before) {
		t.Fatalf("undone without a previous version: %+v", d)
	}
	d.Change(PlanDraftVersion{Title: "New", Draft: "Two", By: "agent"})
	if !d.Undo() || d.Title != "Old" || d.Draft != "One" || !reflect.DeepEqual(d.Companions, []string{"g/p"}) ||
		d.By != "owner" || d.Revision != 6 || !reflect.DeepEqual(d.Previous, &PlanDraftVersion{Title: "New", Draft: "Two", By: "agent", Undone: true}) {
		t.Fatalf("undo: %+v %+v", d, d.Previous)
	}
	if !d.Undo() || d.Title != "New" || d.Draft != "Two" || d.Companions != nil || d.Revision != 7 || d.Previous.Undone || d.Previous.Draft != "One" {
		t.Fatalf("redo: %+v %+v", d, d.Previous)
	}
	d.Undo()
	if d.Change(PlanDraftVersion{Title: "Old", Draft: "Three", By: "agent"}); d.Previous.Undone || d.Previous.Draft != "One" {
		t.Fatalf("a change after an undo: %+v", d.Previous)
	}
}

// A plan of five drafts of the largest size, each with a previous version,
// and 20 waiting messages stays well under etcd's limit for an object.
func TestAgentPlanSize(t *testing.T) {
	fill := func(n int) string {
		return strings.Repeat("- **R1** One line of a requirement, as \"planners\" write it.\n", n/60+1)[:n]
	}
	p := &AgentPlan{}
	for range 5 {
		d := &p.Status.Drafts[p.Status.AddDraft(metav1.Now())]
		d.Change(PlanDraftVersion{Draft: fill(65536), Title: fill(255), By: "agent"})
		d.Change(PlanDraftVersion{Draft: fill(65535) + "x", Title: fill(254), By: "owner"})
	}
	for range 20 {
		p.Spec.ChatMessages = append(p.Spec.ChatMessages, ChatMessage{Kind: "message", Text: fill(16384)})
	}
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d bytes", len(b))
	if limit := 3 << 19; len(b) >= limit {
		t.Errorf("the plan has %d bytes, want under %d (1.5 MiB)", len(b), limit)
	}
}
