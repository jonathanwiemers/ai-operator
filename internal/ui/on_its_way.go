package ui

import (
	"slices"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/problem"
)

// fixInCI is what happens with an issue on its way.
const fixInCI = "Fixed. It merges by itself once its pipeline is green."

// onItsWay is the hold of issue iid of holder, a spec or Queue task, while the
// issue is on its way (problem.OnItsWay) and holder lets it merge: an owner's
// pause, or one for a budget, is in the way first. Nil otherwise.
func onItsWay(holder *aiv1.AgentTask, iid int64) *aiv1.ItemHold {
	a := holder.Status.Autopilot
	if a == nil || a.Phase != aiv1.AutopilotRunning && !(a.PauseKind == aiv1.PauseStuck && problem.NoneOfItsOwn(a)) || !problem.OnItsWay(holder, iid) {
		return nil
	}
	i := slices.IndexFunc(a.Items, func(it aiv1.AutopilotItem) bool { return it.IID == iid && it.State == aiv1.AutopilotItemActive })
	return a.Items[i].Hold
}

// anyOnItsWay reports whether an issue of holder is on its way.
func anyOnItsWay(holder *aiv1.AgentTask) bool {
	a := holder.Status.Autopilot
	return a != nil && slices.ContainsFunc(a.Items, func(it aiv1.AutopilotItem) bool { return onItsWay(holder, it.IID) != nil })
}

// fixWait is the wait for CI of the issue that waits longest of those on their
// way in tasks, with the first open issue that waits for it.
func fixWait(tasks []aiv1.AgentTask) (first *StateWait) {
	impl := map[int64]*aiv1.AgentTask{}
	for i := range tasks {
		if t := &tasks[i]; t.Spec.Type == aiv1.TaskTypeImplement && t.Spec.Issue != nil {
			impl[t.Spec.Issue.IID] = t
		}
	}
	for i := range tasks {
		holder := &tasks[i]
		if holder.Status.Autopilot == nil {
			continue
		}
		for _, it := range holder.Status.Autopilot.Items {
			if t := impl[it.IID]; t != nil && onItsWay(holder, it.IID) != nil {
				w := ciWaitOf(t)
				if next := problem.Blocked(holder, it.IID); len(next) > 0 {
					w.NextIID = next[0]
				}
				first = longest(first, w)
			}
		}
	}
	return first
}

// ciWaitOf is the wait of t for the pipelines of its pushed heads, with their
// jobs when each pipeline that is not over has them. status.ci has no start
// time: the run ends right after its push.
func ciWaitOf(t *aiv1.AgentTask) *StateWait {
	w := waitOf(ProjectWaitCI, t)
	if a := t.Status.Run.LastActivityTime; a != nil {
		w.Since = optTime(a.Time)
	}
	ci := currentCI(t)
	if ci == nil {
		return w
	}
	known := true
	add := func(id int64, state aiv1.CIState, jobs *aiv1.CIJobs) {
		jobs = jobs.Of(id)
		if !state.Final() {
			w.Started = w.Started || id != 0
			known = known && jobs.Total() > 0
		}
		if jobs != nil {
			w.Total += jobs.Total()
			w.Done += jobs.Total() - jobs.Running - jobs.Waiting
		}
	}
	add(ci.PipelineID, ci.State, ci.Jobs)
	for _, c := range t.Status.Run.Companions {
		if c.PushedSHA == "" {
			continue
		}
		if cc := ci.CompanionCI(c.Project); cc != nil && cc.SHA == c.PushedSHA {
			add(cc.PipelineID, cc.State, cc.Jobs)
		} else {
			known = false
		}
	}
	if !known {
		w.Done, w.Total = 0, 0
	}
	return w
}

// withoutJobs is w without its jobs: a card of the map has those of its
// pipelines, and a job that ends changes the card of its issue only.
func (w *StateWait) withoutJobs() *StateWait {
	if w == nil || w.Total == 0 {
		return w
	}
	c := *w
	c.Done, c.Total = 0, 0
	return &c
}

// withoutJobs is s for a card of the map.
func (s *WorkState) withoutJobs() *WorkState {
	if s == nil || s.Wait == nil {
		return s
	}
	c := *s
	c.Wait = s.Wait.withoutJobs()
	return &c
}
