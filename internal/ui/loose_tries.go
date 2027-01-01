package ui

import (
	"fmt"
	"slices"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/problem"
)

// LooseTry is the pilot's newest try on a problem: Used of Max, itself
// included.
type LooseTry struct {
	Used int32 `json:"used"`
	Max  int32 `json:"max"`
	// Action is a short label of what it did, such as "rebase".
	Action string       `json:"action,omitempty"`
	At     *metav1.Time `json:"at,omitempty"`
	// Running: its effect is not known yet, a run is pending or a pipeline is
	// not final.
	Running bool `json:"running,omitempty"`
}

// tryLabels are the labels of the pilot's tools that are not their name.
var tryLabels = map[string]string{
	"reReview": "review again", "openIssue": "open an issue", "fixFlaky": "fix a flaky test", "retryPipeline": "retry the pipeline",
	"retryJobs": "retry the failed jobs", "mergeBase": "merge the default branch", "restartRun": "restart the run",
	"startAnyway": "start anyway", "markDone": "mark as done", "setRule": "set a rule", "forgetRule": "forget a rule",
	"editSpec": "edit the spec", "editIssue": "edit the issue", "waitFor": "wait for an issue", "setTier": "change the tier",
}

// problemTries says of the problems of st, a milestone's Spec task or the Queue
// task, which try runs, what comes next and when they are handed over. spec has
// its defaults.
type problemTries struct {
	spec      aiv1.AgentProjectSpec
	st, pilot *aiv1.AgentTask // pilot is nil without one
	tasks     []aiv1.AgentTask
	redIssue  int64 // the issue of the red default branch, 0 without one
	// redElsewhere: a milestone has that issue's problem, for which the
	// queue's own mainRed problems wait.
	redElsewhere bool
}

func problemTriesOf(ap *aiv1.AgentProject, st, pilot *aiv1.AgentTask, tasks []aiv1.AgentTask) problemTries {
	l := problemTries{spec: ap.Spec.WithDefaults(), st: st, pilot: pilot, tasks: tasks}
	if mh := ap.Status.MainHealth; mh != nil {
		l.redIssue = mh.IssueIID
	}
	// Only the milestone that drives the default branch records its issue.
	l.redElsewhere = l.redIssue != 0 && slices.ContainsFunc(tasks, func(t aiv1.AgentTask) bool {
		return t.Spec.Type == aiv1.TaskTypeSpec && recordedProblem(&t, l.redIssue) != nil
	})
	return l
}

// try is the newest try on e, nil before the first. Those on a red default
// branch can count on its issue: for the queue's own problem both are taken
// together, as the operator does.
func (l problemTries) try(e aiv1.ProblemStatus) *LooseTry {
	if l.pilot == nil || l.pilot.Status.Pilot == nil {
		return nil
	}
	tries, iid := l.pilot.Status.Pilot.Tries, e.IssueIID
	t := tries[fmt.Sprintf("%d/%s", iid, e.Kind)]
	actions := slices.Clone(t.Actions)
	if iid == 0 && e.Kind == string(aiv1.PauseMainRed) && l.redIssue != 0 {
		iid = l.redIssue
		o := tries[fmt.Sprintf("%d/%s", iid, e.Kind)]
		t.Count += o.Count
		if o.LastAt != nil && (t.LastAt == nil || t.LastAt.Before(o.LastAt)) {
			t.LastAt = o.LastAt
		}
		actions = append(actions, o.Actions...)
		slices.SortStableFunc(actions, func(a, b aiv1.PilotTriedAction) int { return a.At.Compare(b.At.Time) })
	}
	if t.Count == 0 {
		return nil
	}
	v := &LooseTry{Used: t.Count, Max: l.spec.Pilot.MaxTriesPerProblem, At: t.LastAt, Running: l.underWay(issueTask(l.tasks, iid))}
	if n := len(actions); n > 0 {
		v.Action = actions[n-1].Tool
		if label := tryLabels[v.Action]; label != "" {
			v.Action = label
		}
	}
	return v
}

// underWay reports whether a run of t, which can be nil, is pending or the
// pipeline of its pushed head is not final. After a run that succeeded, one
// the operator does not follow yet is not.
func (l problemTries) underWay(t *aiv1.AgentTask) bool {
	if t == nil {
		return false
	}
	run, ci := t.Status.Run, t.Status.CI
	switch {
	case t.RunPending():
		return true
	case l.spec.CI.Disabled || run.PushedSHA == "":
		return false
	case ci == nil || ci.SHA != run.PushedSHA:
		return run.LastResult == aiv1.RunResultSucceeded
	}
	return !ci.Done()
}

// next is what happens next with e. Empty without a pilot, when nothing else
// is ahead.
func (l problemTries) next(e aiv1.ProblemStatus) string {
	t := l.try(e)
	switch {
	case l.answerAhead(e):
		return "The operator takes the recommended answer unless you answer first."
	case pilotLooksAt(l.pilot, e):
		return "The pilot looks into it."
	case t != nil && t.Running:
		return "The operator checks whether this try helped."
	case l.pilot == nil:
		return ""
	case t == nil || t.Used < t.Max:
		return "The pilot looks at it again."
	}
	return "The pilot explains it, then it is handed over to the owners."
}

// answerAhead reports whether the operator will answer a question about e, or
// one of its issue's agent, by itself. One whose answer is on its way to the
// agent does not count.
func (l problemTries) answerAhead(e aiv1.ProblemStatus) bool {
	if slices.ContainsFunc(l.st.Status.Prompts, func(q aiv1.Prompt) bool {
		return !q.State.Closed() && problem.About(e, q) && problem.AnswerAhead(q)
	}) {
		return true
	}
	t := issueTask(l.tasks, e.IssueIID)
	return slices.ContainsFunc(openAgentQuestions(t), func(q aiv1.Prompt) bool {
		return problem.AnswerAhead(q) && !slices.ContainsFunc(t.Spec.Source.PromptAnswers, func(d aiv1.PromptAnswerDelivery) bool { return d.Prompt == q.ID })
	})
}

// handOverAt is when the operator hands e over for lack of progress, by its
// own clock (problem.IdleSince). Nil when it does not: without
// pilot.escalateAfter, with a timed answer ahead, once handed over or left,
// while an owner paused the queue, for a red default branch that a milestone
// looks after, and before the operator recorded e.
func (l problemTries) handOverAt(e aiv1.ProblemStatus) *time.Time {
	after, ap := l.spec.Pilot.EscalateAfterOf(), l.st.Status.Autopilot
	switch {
	case after == 0 || e.LastProgressAt.IsZero() || e.HandedOverAt != nil || e.LeftByOwner || l.answerAhead(e),
		ap != nil && ap.Phase == aiv1.AutopilotPaused && ap.PauseKind == aiv1.PauseOwner,
		e.Kind == string(aiv1.PauseMainRed) && l.redElsewhere:
		return nil
	}
	waiting := []*aiv1.AgentTask{l.pilot, issueTask(l.tasks, e.IssueIID)}
	if e.IssueIID == 0 {
		waiting = append(waiting, l.st)
		if ap != nil {
			items := slices.Clone(ap.Items)
			if ap.MainRedFix != nil {
				items = append(items, *ap.MainRedFix)
			}
			for _, it := range items {
				if it.State == aiv1.AutopilotItemActive {
					waiting = append(waiting, issueTask(l.tasks, it.IID))
				}
			}
		}
	}
	at := problem.IdleSince(l.spec, e, waiting).Add(after)
	return &at
}
