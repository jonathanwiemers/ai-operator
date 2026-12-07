package controller

import (
	"context"
	"fmt"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// inputHold points at the needsInput snapshot of a hold or of a milestone
// pause over one issue (a limit of 1).
type inputHold struct {
	head    *string
	request *int64
	refused *string // the head the refusal was posted for
	reason  *string // ResumeRefused, for the Desk
}

// inputOf is the snapshot of what stops it: its hold, else the milestone's
// pause over it. ok says whether that is a needsInput one; the pointers are
// nil when neither stops it.
func (a *autopilot) inputOf(it *aiv1.AutopilotItem) (in inputHold, ok bool) {
	if h := it.Hold; h != nil {
		return inputHold{&h.InputHead, &h.InputRunRequest, &h.RefusedHead, &h.ResumeRefused}, h.Kind == aiv1.PauseNeedsInput
	}
	if ap := a.ap; ap.Phase == aiv1.AutopilotPaused && ap.PausedFor == it.IID && it.IID != 0 {
		return inputHold{&ap.PauseInputHead, &ap.PauseInputRunRequest, &ap.PauseRefusedHead, &ap.ResumeRefused}, ap.PauseKind == aiv1.PauseNeedsInput
	}
	return inputHold{}, false
}

// runIdle: no run of task is asked for or running.
func runIdle(task *aiv1.AgentTask) bool {
	return !task.RunPending() && task.Status.Run.ActiveRunRequest <= task.Status.Run.ObservedRunRequest
}

// inputUnchanged: it is stopped for needsInput and nothing came in since:
// the same pushed head, no new run request (an instruct, retry, answered
// question or the pilot's instruct bumps it) and no run pending. A resume
// would only stop it again.
func (a *autopilot) inputUnchanged(it *aiv1.AutopilotItem) bool {
	in, ok := a.inputOf(it)
	task := a.tasks[it.IID]
	return ok && task != nil && runIdle(task) && task.Status.Run.PushedSHA == *in.head && task.Spec.RunRequest == *in.request
}

// snapInput records task's head and run request as the snapshot in.
func snapInput(in inputHold, task *aiv1.AgentTask) {
	if task != nil {
		*in.head, *in.request = task.Status.Run.PushedSHA, task.Spec.RunRequest
	}
}

// confirmInput takes a new snapshot when the gate holds it for needsInput
// again after a newer run request finished: that run brought nothing either.
func (a *autopilot) confirmInput(it *aiv1.AutopilotItem, task *aiv1.AgentTask) {
	if in, ok := a.inputOf(it); ok && task != nil && runIdle(task) && task.Spec.RunRequest != *in.request {
		snapInput(in, task)
	}
}

// noteRefusal refreshes ResumeRefused of what stops it, every poll.
func (a *autopilot) noteRefusal(it *aiv1.AutopilotItem) {
	in, _ := a.inputOf(it)
	if in.reason == nil {
		return
	}
	*in.reason = ""
	if a.inputUnchanged(it) {
		*in.reason = refusedReason(it.IID)
	}
}

// refusedReason says why a resume of iid is refused.
func refusedReason(iid int64) string {
	return fmt.Sprintf("no new push or instruction for #%d since it was held for input; a resume would hold it again", iid)
}

// refuse answers a resume of it, stopped for needsInput with nothing new
// (inputUnchanged): it stays stopped. The tracking issue gets why and the
// exits once per head; the answer is the same text every time.
func (a *autopilot) refuse(ctx context.Context, it *aiv1.AutopilotItem) (string, error) {
	in, _ := a.inputOf(it)
	wf := a.spec.Workflow
	head, key := "nothing pushed", "none"
	if h := *in.head; h != "" {
		head, key = "head "+short(h), h
	}
	text := fmt.Sprintf("#%d stays held: %s (%s).\n\nWays out:\n"+
		"- `%s instruct <what to do>` on #%d: a new run starts with your words; a resume after it lifts the hold.\n"+
		"- `%s skip #%d` here: autopilot goes on without it.\n"+
		"- Do it by hand, label #%d `%s` and close it: it counts as done.\n"+
		"- `%s retry` on #%d: the same run again, only worth it when something outside the issue changed (a fixed setting, a flaky service).",
		it.IID, refusedReason(it.IID), head, wf.CommandPrefix, it.IID, wf.CommandPrefix, it.IID, it.IID, wf.DoneLabel, wf.CommandPrefix, it.IID)
	*in.reason = refusedReason(it.IID)
	if *in.refused != key {
		if err := a.comment(ctx, "⏸️ "+text); err != nil {
			return "", err
		}
		a.log.Info("a resume is refused: nothing new since the hold", "issue", it.IID, "head", key)
		*in.refused = key
	}
	return text, nil
}
