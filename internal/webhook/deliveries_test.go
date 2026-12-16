package webhook

import (
	"fmt"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/types"
	clocktesting "k8s.io/utils/clock/testing"
)

func TestDeliveriesRecordsLastPerProject(t *testing.T) {
	clk := clocktesting.NewFakeClock(time.Date(2026, 10, 27, 12, 0, 0, 0, time.UTC))
	d := NewDeliveries(clk)
	other := types.NamespacedName{Namespace: "team", Name: "other"}
	if _, ok := d.Last(app); ok {
		t.Fatal("an empty record has no delivery")
	}
	d.Record(app)
	first := clk.Now()
	clk.Step(time.Minute)
	d.Record(other)
	clk.Step(time.Minute)
	d.Record(app)
	if got, ok := d.Last(app); !ok || !got.Equal(first.Add(2*time.Minute)) {
		t.Errorf("Last(app) = %v, %v, want the later delivery", got, ok)
	}
	if got, ok := d.Last(other); !ok || !got.Equal(first.Add(time.Minute)) {
		t.Errorf("Last(other) = %v, %v, want its own delivery", got, ok)
	}
}

// TestDeliveriesConcurrent is meant for -race: the receiver records while
// the controller reads.
func TestDeliveriesConcurrent(t *testing.T) {
	d := NewDeliveries(clocktesting.NewFakeClock(time.Now()))
	var wg sync.WaitGroup
	for i := range 8 {
		n := types.NamespacedName{Namespace: "team", Name: fmt.Sprintf("p%d", i%3)}
		wg.Add(2)
		go func() {
			defer wg.Done()
			for range 200 {
				d.Record(n)
			}
		}()
		go func() {
			defer wg.Done()
			for range 200 {
				d.Last(n)
			}
		}()
	}
	wg.Wait()
	for i := range 3 {
		if _, ok := d.Last(types.NamespacedName{Namespace: "team", Name: fmt.Sprintf("p%d", i)}); !ok {
			t.Errorf("p%d has no delivery", i)
		}
	}
}

func TestDeliveriesTakeRenovateNotesOnce(t *testing.T) {
	d := NewDeliveries(clocktesting.NewFakeClock(time.Now()))
	other := types.NamespacedName{Namespace: "team", Name: "other"}
	d.RecordRenovateNote(app, 9)
	d.RecordRenovateNote(app, 7)
	d.RecordRenovateNote(app, 9)
	d.RecordRenovateNote(other, 3)
	if got := d.TakeRenovateNotes(app); !slices.Equal(got, []int64{7, 9}) {
		t.Errorf("TakeRenovateNotes(app) = %v, want [7 9]", got)
	}
	if got := d.TakeRenovateNotes(app); len(got) != 0 {
		t.Errorf("a second take = %v, want none", got)
	}
	for i := range MaxNotes + 5 {
		d.RecordRenovateNote(app, int64(i+1))
	}
	if got := d.TakeRenovateNotes(app); len(got) != MaxNotes {
		t.Errorf("took %d issues, want at most %d", len(got), MaxNotes)
	}
	if got := d.TakeRenovateNotes(other); !slices.Equal(got, []int64{3}) {
		t.Errorf("TakeRenovateNotes(other) = %v, want [3]", got)
	}
}

func TestDeliveriesHeartbeatIsTheFirstDeliveryWithinTheWindow(t *testing.T) {
	clk := clocktesting.NewFakeClock(time.Date(2026, 10, 27, 12, 0, 0, 0, time.UTC))
	d := NewDeliveries(clk)
	if !d.Started().Equal(clk.Now()) {
		t.Fatalf("Started() = %v", d.Started())
	}
	d.ExpectHeartbeat(app)
	clk.Step(10 * time.Second)
	if !d.RecordHook(app) {
		t.Fatal("the announced delivery is not a heartbeat")
	}
	if _, ok := d.LastEvent(app); ok {
		t.Fatal("a heartbeat is an event")
	}
	if got, ok := d.Last(app); !ok || !got.Equal(clk.Now()) {
		t.Fatalf("Last(app) = %v, %v: a heartbeat shows the hook works", got, ok)
	}
	// The second delivery in the window is a real one.
	if d.RecordHook(app) {
		t.Fatal("a second delivery is a heartbeat")
	}
	if got, ok := d.LastEvent(app); !ok || !got.Equal(clk.Now()) {
		t.Fatalf("LastEvent(app) = %v, %v", got, ok)
	}
	// A heartbeat that does not arrive within the window: the next delivery
	// is an event.
	d.ExpectHeartbeat(app)
	clk.Step(HeartbeatWindow)
	if d.RecordHook(app) {
		t.Fatal("a delivery after the window is a heartbeat")
	}
	// Record is always an event.
	d.ExpectHeartbeat(app)
	clk.Step(time.Second)
	d.Record(app)
	if got, _ := d.LastEvent(app); !got.Equal(clk.Now()) {
		t.Fatalf("LastEvent(app) = %v", got)
	}
}

func TestDeliveriesTakeReadyOncePerMergeRequest(t *testing.T) {
	d := NewDeliveries(clocktesting.NewFakeClock(time.Date(2026, 10, 27, 12, 0, 0, 0, time.UTC)))
	other := types.NamespacedName{Namespace: "team", Name: "other"}
	d.RecordReady(app, ReadyMR{IID: 7, UserID: 1})
	d.RecordReady(app, ReadyMR{IID: 8, UserID: 1})
	d.RecordReady(app, ReadyMR{IID: 7, UserID: 2}) // marked ready again
	d.RecordReady(other, ReadyMR{IID: 9})
	if got, want := d.TakeReady(app), []ReadyMR{{IID: 8, UserID: 1}, {IID: 7, UserID: 2}}; !slices.Equal(got, want) {
		t.Errorf("TakeReady(app) = %v, want %v", got, want)
	}
	if got := d.TakeReady(app); len(got) != 0 {
		t.Errorf("a second TakeReady(app) = %v, want none", got)
	}
	if got := d.TakeReady(other); !slices.Equal(got, []ReadyMR{{IID: 9}}) {
		t.Errorf("TakeReady(other) = %v, want its own", got)
	}
}

func TestDeliveriesKeepTheNewestReady(t *testing.T) {
	d := NewDeliveries(clocktesting.NewFakeClock(time.Date(2026, 10, 27, 12, 0, 0, 0, time.UTC)))
	for iid := int64(1); iid <= MaxReady+1; iid++ {
		d.RecordReady(app, ReadyMR{IID: iid})
	}
	got := d.TakeReady(app)
	if len(got) != MaxReady || got[0].IID != 2 || got[len(got)-1].IID != MaxReady+1 {
		t.Errorf("kept %d, first %d, want the newest %d", len(got), got[0].IID, MaxReady)
	}
}

func TestDeliveriesTakeOnce(t *testing.T) {
	clk := clocktesting.NewFakeClock(time.Date(2026, 10, 27, 12, 0, 0, 0, time.UTC))
	for _, c := range []struct {
		name   string
		record func(*Deliveries)
		take   func(*Deliveries) any
		want   any
		empty  any
	}{
		{
			name:   "ready",
			record: func(d *Deliveries) { d.RecordReady(app, ReadyMR{IID: 3, UserID: 1}) },
			take:   func(d *Deliveries) any { return d.TakeReady(app) },
			want:   []ReadyMR{{IID: 3, UserID: 1}},
			empty:  []ReadyMR(nil),
		},
		{
			name:   "dependencies",
			record: func(d *Deliveries) { d.RecordDependencies(app) },
			take:   func(d *Deliveries) any { return d.TakeDependencies(app) },
			want:   true,
			empty:  false,
		},
		{
			name:   "notes",
			record: func(d *Deliveries) { d.RecordRenovateNote(app, 5) },
			take:   func(d *Deliveries) any { return d.TakeRenovateNotes(app) },
			want:   []int64{5},
			empty:  []int64(nil),
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := NewDeliveries(clk)
			c.record(d)
			if got := c.take(d); !reflect.DeepEqual(got, c.want) {
				t.Errorf("first take = %#v, want %#v", got, c.want)
			}
			if got := c.take(d); !reflect.DeepEqual(got, c.empty) {
				t.Errorf("second take = %#v, want %#v", got, c.empty)
			}
		})
	}
}
