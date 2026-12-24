package controller

import (
	"slices"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// retryPrompt is a prompt of kind with source issue iid (0: none) whose
// recommended option retries the issues named.
func retryPrompt(kind aiv1.PromptKind, key string, iid int64, named ...int64) aiv1.Prompt {
	p := aiv1.Prompt{Source: aiv1.PromptSource{Kind: kind, IssueIID: iid, Key: key}, Question: "Retry?",
		Options: []aiv1.PromptOption{{ID: "A", Label: "Retry", Recommended: true}, {ID: "B", Label: "Do nothing"}}}
	for _, n := range named {
		p.Options[0].Actions = append(p.Options[0].Actions, aiv1.PilotAction{Tool: "retry", IssueIID: n})
	}
	return p
}

// oldProposal is a proposal from before prompts, posted at posted, that
// retries the issues named.
func oldProposal(id int64, posted time.Time, named ...int64) aiv1.PilotProposal {
	at := metav1.NewTime(posted)
	p := aiv1.PilotProposal{ID: id, Summary: "retry", State: "0123456789abcdef", PostedAt: &at}
	for _, n := range named {
		p.Actions = append(p.Actions, aiv1.PilotAction{Tool: "retry", IssueIID: n})
	}
	return p
}

// setOldProposals makes list the old proposals of the queue's pilot.
func (e *projectEnv) setOldProposals(list ...aiv1.PilotProposal) {
	e.t.Helper()
	e.patchStatus(queuePilotName, func(s *aiv1.AgentTaskStatus) {
		if s.Pilot == nil {
			s.Pilot = &aiv1.PilotStatus{}
		}
		s.Pilot.Proposals = list
	})
}

// oldProposals are the ids of the old proposals of the queue's pilot.
func (e *projectEnv) oldProposals() []int64 {
	e.t.Helper()
	var ids []int64
	if ps := e.queuePilot().Status.Pilot; ps != nil {
		for _, p := range ps.Proposals {
			ids = append(ids, p.ID)
		}
	}
	return ids
}

// wantIssueDone checks that the operator closed every prompt of t but those
// in open with issueDone.
func wantIssueDone(t *testing.T, task *aiv1.AgentTask, open ...string) {
	t.Helper()
	if len(task.Status.Prompts) == 0 {
		t.Fatalf("%s has no prompts", task.Name)
	}
	for _, p := range task.Status.Prompts {
		if slices.Contains(open, p.ID) {
			if p.State != aiv1.PromptOpen {
				t.Errorf("%s of %s closed: %+v", p.ID, task.Name, p)
			}
			continue
		}
		if p.State != aiv1.PromptSuperseded || p.ClosedReason != aiv1.ClosedIssueDone || p.ClosedBy != aiv1.ResolvedByOperator || p.ClosedAt == nil {
			t.Errorf("%s of %s: %s %q by %q", p.ID, task.Name, p.State, p.ClosedReason, p.ClosedBy)
		}
	}
}

// Nothing of a finished update stays in the Inbox: its question, hold,
// assessment, proposals and entry, while those of another issue do.
func TestFinishClosesWhatTheInboxShows(t *testing.T) {
	for _, state := range []string{"merged", "closed"} {
		t.Run(state, func(t *testing.T) {
			e, mr := newHandoverEnv(t, false)
			iid := e.queue45()
			e.agentMR45(iid, false)
			e.gl.AddIssue(350, "Other")
			e.sayLoose(e.queue().Status.Autopilot.TrackingIssueIID, bob, "/agent take #350")
			e.hold45(iid)

			impl, qt := e.task(e.taskOf(iid)), e.queue()
			// Due: the poll that finishes the update must not take it.
			e.addPrompt(impl, impl, retryPrompt(aiv1.PromptNeedsInput, "", iid))
			due := metav1.NewTime(e.gl.Clock)
			e.patchStatus(impl.Name, func(s *aiv1.AgentTaskStatus) { s.Prompts[0].AnswerAt = &due })
			e.addPrompt(qt, qt, retryPrompt(aiv1.PromptAssessment, "event/stuck/a", iid, iid))
			e.addPrompt(qt, qt, retryPrompt(aiv1.PromptProposal, "a", iid, iid))
			e.addPrompt(qt, qt, retryPrompt(aiv1.PromptProposal, "b", 0, iid))
			other := e.addPrompt(qt, qt, retryPrompt(aiv1.PromptProposal, "c", 0, iid, 350))
			e.setOldProposals(oldProposal(1, e.gl.Clock, iid), oldProposal(2, e.gl.Clock, iid, 350))
			runs := e.task(impl.Name).Spec.RunRequest

			e.end45(mr, state)
			e.reconcile()
			e.wantFinished(iid, state == "merged")
			after := e.task(impl.Name)
			wantIssueDone(t, after)
			if after.Spec.RunRequest != runs || len(after.Spec.Source.PromptAnswers) != 0 {
				t.Fatalf("an answer was taken or a run requested: %d, was %d, %+v", after.Spec.RunRequest, runs, after.Spec.Source.PromptAnswers)
			}
			wantIssueDone(t, e.queue(), other.ID)
			if got := e.oldProposals(); !slices.Equal(got, []int64{2}) {
				t.Fatalf("old proposals: %v", got)
			}

			e.reconcile()
			if _, ok := e.tasks()[impl.Name]; ok {
				t.Fatal("the implement task stays after the finish")
			}
			wantIssueDone(t, e.queue(), other.ID)
		})
	}
}

// A question on an issue that was closed before the upgrade goes with its
// task, its queue item is pruned, and the Queue task's prompts close.
func TestPromptsOfAnIssueClosedBefore(t *testing.T) {
	e, _ := newHandoverEnv(t, false)
	iid := e.queue45()
	e.endRun45(iid, 0)
	impl, qt := e.task(e.taskOf(iid)), e.queue()
	e.addPrompt(impl, impl, retryPrompt(aiv1.PromptNeedsInput, "", iid))
	e.addPrompt(qt, qt, retryPrompt(aiv1.PromptAssessment, "event/stuck/a", iid, iid))
	e.addPrompt(qt, qt, retryPrompt(aiv1.PromptProposal, "b", 0, iid))
	e.gl.Issues[iid].State = "closed"
	e.patchStatus(queueTaskName, func(s *aiv1.AgentTaskStatus) {
		at := metav1.NewTime(e.gl.Clock.Add(-time.Hour))
		s.Autopilot.Items = []aiv1.AutopilotItem{{IID: iid, State: aiv1.AutopilotItemLeft, LeftReason: "closed", LeftAt: &at}}
		for n := range int64(maxLooseFinished) { // newer ones
			s.Autopilot.Items = append(s.Autopilot.Items, aiv1.AutopilotItem{IID: 1000 + n, State: aiv1.AutopilotItemLeft, LeftAt: &metav1.Time{Time: e.gl.Clock}})
		}
	})
	e.reconcile()
	if _, ok := e.tasks()[impl.Name]; ok {
		t.Fatal("the task with the open question stays")
	}
	wantIssueDone(t, e.queue())
	if it := lastQueueItem(e.queue(), iid); it != nil {
		t.Fatalf("the question keeps the item: %+v", it)
	}
}

func TestDropOldProposals(t *testing.T) {
	e := newLooseEnv(t, nil)
	e.reconcile()
	now := e.gl.Clock
	qt := e.queue()
	qt.Status.Autopilot.Items = []aiv1.AutopilotItem{{IID: 5, State: merged}, {IID: 6, State: aiv1.AutopilotItemLeft},
		{IID: 7, State: aiv1.AutopilotItemActive}, {IID: 8, State: aiv1.AutopilotItemLeft}, {IID: 8, State: aiv1.AutopilotItemPending}}
	drop := func() {
		t.Helper()
		if err := e.r.dropOldProposals(e.ctx, qt, e.queuePilot()); err != nil {
			t.Fatal(err)
		}
	}
	unposted := oldProposal(9, now, 7)
	unposted.PostedAt = nil
	e.setOldProposals(
		oldProposal(1, now, 5), oldProposal(2, now, 5, 6), oldProposal(3, now.Add(-proposalTTL), 7), unposted, // go
		oldProposal(4, now, 5, 7), oldProposal(5, now, 7), oldProposal(6, now), oldProposal(7, now, 8), oldProposal(8, now, 99))
	drop()
	if got := e.oldProposals(); !slices.Equal(got, []int64{4, 5, 6, 7, 8}) {
		t.Fatalf("kept: %v", got)
	}
	before := e.queuePilot().ResourceVersion
	drop()
	if got := e.queuePilot().ResourceVersion; got != before {
		t.Fatal("written although nothing goes")
	}
}
