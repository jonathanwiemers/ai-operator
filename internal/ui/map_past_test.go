package ui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// fakePast is the snapshot's done milestones, newest first, or err.
type fakePast struct {
	rows  map[store.ProjectKey][]store.PastMilestone
	err   error
	reads atomic.Int32 // of DoneMilestones
}

func (f *fakePast) DoneMilestones(_ context.Context, projects []store.ProjectKey) (map[store.ProjectKey][]int64, error) {
	f.reads.Add(1)
	out := map[store.ProjectKey][]int64{}
	for _, p := range projects {
		for _, m := range f.rows[p] {
			out[p] = append(out[p], m.IID)
		}
	}
	return out, f.err
}

func (f *fakePast) PastMilestones(_ context.Context, project store.ProjectKey, limit int) ([]store.PastMilestone, error) {
	rows := f.rows[project]
	return rows[:min(limit, len(rows))], f.err
}

// pastRows are n stored milestones of shop from number 1000 down, a day apart.
func pastRows(n int) *fakePast {
	f := &fakePast{rows: map[store.ProjectKey][]store.PastMilestone{}}
	for i := range n {
		iid := int64(1000 + n - i)
		f.rows[shopProject] = append(f.rows[shopProject], store.PastMilestone{IID: iid, Title: fmt.Sprintf("Milestone %d of the shop with a title as long as they are", iid),
			WebURL:    fmt.Sprintf("https://gitlab.example.com/acme/shop/-/milestones/%d", iid),
			StartedAt: t0.AddDate(0, 0, -i-2), DoneAt: t0.AddDate(0, 0, -i-1), Merged: 8, Total: 9, Version: "2026.11.3"})
	}
	return f
}

func pastIIDs(p PastMilestones) []int64 {
	var out []int64
	for _, m := range p.Milestones {
		out = append(out, m.IID)
	}
	return out
}

const shopPast = "/api/v1/projects/team-a/shop/milestones/past"

// milestonesEnv has %7 done and %4 to %6 not.
func TestPastMilestones(t *testing.T) {
	env := milestonesEnv(t)
	var out PastMilestones
	if code := env.get(t, shopPast, &out); code != http.StatusOK || out.History || out.More || !slices.Equal(pastIIDs(out), []int64{7}) {
		t.Fatalf("without a database: %d, %+v", code, out)
	}
	if m := out.Milestones[0]; !m.DoneAt.IsZero() || !m.StartedAt.Equal(t0) || m.Merged != 1 || m.Total != 1 || m.WebURL != "https://gitlab.example.com/acme/shop/-/milestones/7" {
		t.Errorf("live one without an end = %+v", m)
	}

	fake := &fakePast{rows: map[store.ProjectKey][]store.PastMilestone{shopProject: {
		// Open again: the live state wins.
		{IID: 4, Title: "Reopened", DoneAt: t0.Add(9 * time.Hour)},
		// The snapshot gives the times and a version that the status dropped.
		{IID: 7, Title: "Old title", StartedAt: t0.Add(-time.Hour), DoneAt: t0.Add(5 * time.Hour), Merged: 5, Total: 5, Version: "2026.11.1"},
		{IID: 2, Title: "Second", WebURL: "https://gitlab.example.com/old/2", DoneAt: t0.Add(6 * time.Hour), Merged: 2, Total: 3},
		{IID: 1, Title: "No end"},
	}}}
	env.server.pastReads = fake
	out = PastMilestones{}
	if env.get(t, shopPast, &out); !out.History || !slices.Equal(pastIIDs(out), []int64{2, 7, 1}) {
		t.Fatalf("with a database: %+v", out)
	}
	if m := out.Milestones[1]; m.Title != "M7" || m.Merged != 1 || m.Total != 1 || !m.StartedAt.Equal(t0.Add(-time.Hour)) || !m.DoneAt.Equal(t0.Add(5*time.Hour)) || m.Version != "2026.11.1" {
		t.Errorf("joined = %+v", m)
	}
	if out.Milestones[0].WebURL != "https://gitlab.example.com/old/2" || out.Milestones[2].WebURL != "https://gitlab.example.com/acme/shop/-/milestones/1" {
		t.Errorf("URLs = %+v", out.Milestones)
	}

	fake.err = errors.New("down")
	out = PastMilestones{}
	if code := env.get(t, shopPast, &out); code != http.StatusOK || out.History || !slices.Equal(pastIIDs(out), []int64{7}) {
		t.Errorf("failing database: %d, %+v", code, out)
	}
	for _, path := range []string{"/api/v1/projects/team-b/billing/milestones/past", "/api/v1/projects/team-a/nope/milestones/past"} {
		if code := env.get(t, path, nil); code != http.StatusNotFound {
			t.Errorf("%s: %d", path, code)
		}
	}
}

// The end of a live one without a snapshot is its last merge or release; what
// was skipped is not merged.
func TestPastMilestoneWithoutSnapshot(t *testing.T) {
	env := milestonesEnv(t)
	at := func(h int) *metav1.Time { return &metav1.Time{Time: t0.Add(time.Duration(h) * time.Hour)} }
	done := specTask("team-a", "shop", 9, 1, &aiv1.AutopilotStatus{Phase: aiv1.AutopilotDone,
		Items:    []aiv1.AutopilotItem{{IID: 1, State: aiv1.AutopilotItemMerged, MergedAt: at(5)}, {IID: 2, State: aiv1.AutopilotItemMerged, MergedAt: at(3)}, {IID: 3, State: aiv1.AutopilotItemSkipped}},
		Releases: []aiv1.ReleaseRecord{{ID: 1, State: aiv1.ReleaseReleased, Version: "2026.11.7", EndedAt: at(8)}, {ID: 2, State: aiv1.ReleaseFailed, Version: "2026.11.8", EndedAt: at(7)}}})
	if err := env.reader.Create(t.Context(), done); err != nil {
		t.Fatal(err)
	}
	var out PastMilestones
	env.get(t, shopPast, &out)
	if m := out.Milestones[0]; m.IID != 9 || !m.DoneAt.Equal(at(8).Time) || m.Merged != 2 || m.Total != 3 || m.Version != "2026.11.7" {
		t.Errorf("milestone 9 = %+v", m)
	}
	var v MilestoneView
	env.get(t, "/api/v1/projects/team-a/shop/milestones/9", &v)
	if v.DoneAt == nil || !v.DoneAt.Equal(at(8).Time) || v.StartedAt == nil || !v.StartedAt.Equal(at(1).Time) {
		t.Errorf("its own answer: %v to %v", v.StartedAt, v.DoneAt)
	}
}

func TestPastMilestonesSizeAndCap(t *testing.T) {
	env := milestonesEnv(t)
	size := func() int {
		resp, err := env.client.Get(env.srv.URL + shopPast)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return len(b)
	}
	// One more is the live %7.
	for _, c := range []struct {
		stored, want int
		more         bool
	}{{450, 451, false}, {1999, 2000, false}, {2000, 2000, true}, {2400, 2000, true}} {
		env.server.pastReads = pastRows(c.stored)
		var out PastMilestones
		env.get(t, shopPast, &out)
		if len(out.Milestones) != c.want || out.More != c.more || out.Milestones[0].IID != int64(1000+c.stored) {
			t.Errorf("%d stored: %d, more %v, first %d", c.stored, len(out.Milestones), out.More, out.Milestones[0].IID)
		}
	}
	env.server.pastReads = pastRows(400)
	if n := size(); n > 200<<10 {
		t.Errorf("400 milestones take %d bytes", n)
	}
}

func TestMapCountsDoneMilestones(t *testing.T) {
	env := milestonesEnv(t)
	p := Principal{Username: "ada@example.com", Roles: []string{"devs"}}
	fake := &fakePast{rows: map[store.ProjectKey][]store.PastMilestone{shopProject: {{IID: 1}, {IID: 2}, {IID: 7}, {IID: 4}},
		{Namespace: "team-b", Name: "billing"}: {{IID: 1}}}}
	stored := mapStored{done: doneMilestones{}}
	count := func() int {
		t.Helper()
		m, err := env.server.mapOf(t.Context(), p, stored)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range m.Cards {
			if c.Namespace != "team-a" || strings.HasPrefix(c.ID, "team-a/shop/m7") {
				t.Errorf("card %s", c.ID)
			}
		}
		return cardOf(t, m, "team-a/shop").ProjectInfo.Done
	}
	read := func() error { return env.server.readStored(t.Context(), p, &stored) }

	// Without a database, and with one that fails when the stream opens: %7.
	if err := read(); err != nil || count() != 1 {
		t.Errorf("without a database: %d, %v", count(), err)
	}
	env.server.pastReads, fake.err = fake, errors.New("down")
	if err := read(); err == nil || count() != 1 {
		t.Errorf("failing database: %d, %v", count(), err)
	}
	// %7 counts once, and %4 is open again.
	fake.err = nil
	if err := read(); err != nil || count() != 3 {
		t.Errorf("with a database: %d, %v", count(), err)
	}
	if len(stored.done["team-b/billing"]) > 0 {
		t.Error("counts a project without a grant")
	}
	// %5 ends, and its tasks go before the snapshot is read again.
	m5 := get[aiv1.AgentTask](t, env, "shop-spec-m5")
	m5.Status.Autopilot.Phase = aiv1.AutopilotDone
	if err := env.reader.Update(t.Context(), m5); err != nil {
		t.Fatal(err)
	}
	if n := count(); n != 4 {
		t.Errorf("%d when one ends, want 4", n)
	}
	if err := env.reader.Delete(t.Context(), m5); err != nil {
		t.Fatal(err)
	}
	fake.err = errors.New("down")
	if err := read(); err == nil || count() != 4 {
		t.Errorf("its tasks gone, a failed read: %d, %v", count(), err)
	}
	fake.err = nil
	fake.rows[shopProject] = append(fake.rows[shopProject], store.PastMilestone{IID: 5})
	if err := read(); err != nil || count() != 4 {
		t.Errorf("after the next read: %d, %v", count(), err)
	}
}
