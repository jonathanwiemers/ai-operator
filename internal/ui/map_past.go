package ui

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"
	"time"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// maxPastMilestones caps the rows of GET …/milestones/past.
const maxPastMilestones = 2000

// PastMilestones is the answer of GET …/milestones/past: the done milestones of
// a project, the newest end first, those without one last. History: the history
// database answered, so those whose tasks are gone are in it. More: older ones
// were cut. Titles are untrusted text.
type PastMilestones struct {
	Milestones []store.PastMilestone `json:"milestones"`
	History    bool                  `json:"history"`
	More       bool                  `json:"more"`
}

// pastReader reads the snapshot's done milestones (the history store).
type pastReader interface {
	DoneMilestones(ctx context.Context, projects []store.ProjectKey) (map[store.ProjectKey][]int64, error)
	PastMilestones(ctx context.Context, project store.ProjectKey, limit int) ([]store.PastMilestone, error)
}

// pastStore is the reader of done milestones, nil without the history database.
func (s *Server) pastStore() pastReader {
	return storeOr(s.pastReads, s.spendStore())
}

// doneMilestones are the numbers of the done milestones that are known, by
// project (namespace/name).
type doneMilestones map[string]map[int64]bool

// seeLive adds the milestones of tasks that are done and drops those that are
// not: a live state is newer than a stored one. What it added stays when its
// tasks are gone.
func (d doneMilestones) seeLive(projects map[string]*aiv1.AgentProject, tasks []aiv1.AgentTask) {
	for i := range tasks {
		st := &tasks[i]
		key := st.Namespace + "/" + st.Spec.ProjectRef
		if projects[key] == nil || st.Spec.Type != aiv1.TaskTypeSpec || st.Spec.Milestone == nil || st.Spec.Milestone.IID == 0 {
			continue
		}
		if liveMilestoneState(st) == MilestoneStateDone {
			d.add(key, st.Spec.Milestone.IID)
		} else {
			delete(d[key], st.Spec.Milestone.IID)
		}
	}
}

func (d doneMilestones) add(project string, iids ...int64) {
	if d[project] == nil {
		d[project] = map[int64]bool{}
	}
	for _, iid := range iids {
		d[project][iid] = true
	}
}

// storedDone are the done milestones in the snapshot of the projects p may see:
// none without the history database.
func (s *Server) storedDone(ctx context.Context, p Principal) (doneMilestones, error) {
	out := doneMilestones{}
	st := s.pastStore()
	if st == nil {
		return out, nil
	}
	visible, _, err := s.viewableInbox(ctx, p)
	if err != nil {
		return out, err
	}
	keys := make([]store.ProjectKey, 0, len(visible))
	for _, ap := range visible {
		keys = append(keys, store.ProjectKey{Namespace: ap.Namespace, Name: ap.Name})
	}
	stored, err := st.DoneMilestones(ctx, keys)
	if err != nil {
		return out, err
	}
	for k, iids := range stored {
		out.add(k.Namespace+"/"+k.Name, iids...)
	}
	return out, nil
}

// pastMilestones lists the done milestones of a project: those with live tasks
// and, with the history database, those whose tasks are gone. A failing
// database is logged and leaves the live ones.
func (s *Server) pastMilestones(w http.ResponseWriter, r *http.Request) {
	ap, tasks, ok := s.loadProject(w, r)
	if !ok {
		return
	}
	live := map[int64]*aiv1.AgentTask{}
	for i := range tasks {
		if st := &tasks[i]; st.Spec.Type == aiv1.TaskTypeSpec && st.Spec.Milestone != nil && st.Spec.Milestone.IID != 0 {
			live[st.Spec.Milestone.IID] = st
		}
	}
	out := PastMilestones{Milestones: []store.PastMilestone{}}
	var stored []store.PastMilestone
	if db := s.pastStore(); db != nil {
		var err error
		// One more than the cap tells whether there are more, and a live one that
		// is open again takes no place.
		stored, err = db.PastMilestones(r.Context(), store.ProjectKey{Namespace: ap.Namespace, Name: ap.Name}, maxPastMilestones+1+len(live))
		if err != nil {
			s.log.Error(err, "cannot read the past milestones", "namespace", ap.Namespace, "project", ap.Name)
			stored = nil
		}
		out.History = err == nil
	}
	snapshots := map[int64]store.PastMilestone{}
	for _, m := range stored {
		snapshots[m.IID] = m
		if live[m.IID] == nil {
			m.WebURL = cmp.Or(m.WebURL, milestoneWebURL(ap, m.IID))
			out.Milestones = append(out.Milestones, m)
		}
	}
	for iid, st := range live {
		if liveMilestoneState(st) == MilestoneStateDone {
			out.Milestones = append(out.Milestones, livePastMilestone(ap, st, snapshots[iid]))
		}
	}
	slices.SortFunc(out.Milestones, func(a, b store.PastMilestone) int {
		return cmp.Or(compareTimes(optTime(b.DoneAt), optTime(a.DoneAt), 1), cmp.Compare(b.IID, a.IID))
	})
	if len(out.Milestones) > maxPastMilestones {
		out.Milestones, out.More = out.Milestones[:maxPastMilestones], true
	}
	writeJSON(w, http.StatusOK, out)
}

func milestoneWebURL(ap *aiv1.AgentProject, iid int64) string {
	return fmt.Sprintf("%s/-/milestones/%d", gitLabRef(ap).WebURL, iid)
}

// livePastMilestone is the row of the done milestone of st. Its snapshot, zero
// without one, gives the times, and the version of a release the status has
// dropped.
func livePastMilestone(ap *aiv1.AgentProject, st *aiv1.AgentTask, snapshot store.PastMilestone) store.PastMilestone {
	m := store.PastMilestone{IID: st.Spec.Milestone.IID, Title: st.Spec.Milestone.Title, WebURL: milestoneWebURL(ap, st.Spec.Milestone.IID),
		Total: liveProgress(st).Total, Version: snapshot.Version}
	m.StartedAt, m.DoneAt = milestoneTimes(st, snapshot.StartedAt, snapshot.DoneAt)
	for _, it := range st.Status.Autopilot.Items {
		if it.IID != 0 && it.State == aiv1.AutopilotItemMerged {
			m.Merged++
		}
	}
	for _, r := range liveReleases(st) {
		if (r.State == aiv1.ReleaseReleased || r.State == aiv1.ReleaseAlreadyReleased) && r.Version != "" {
			m.Version = r.Version
		}
	}
	return m
}

// milestoneTimes are the start and end of the milestone of the spec task st:
// those of its snapshot, zero without one. Else it started with its task, and a
// done one ended with its last merge or release. One that is not done has no
// end.
func milestoneTimes(st *aiv1.AgentTask, started, done time.Time) (time.Time, time.Time) {
	if started.IsZero() {
		started = st.CreationTimestamp.Time
	}
	if liveMilestoneState(st) != MilestoneStateDone {
		return started, time.Time{}
	}
	if !done.IsZero() {
		return started, done
	}
	for _, at := range mergedTimes(st) {
		if at.After(done) {
			done = *at
		}
	}
	for _, r := range liveReleases(st) {
		if r.EndedAt != nil && r.EndedAt.After(done) {
			done = *r.EndedAt
		}
	}
	return started, done
}
