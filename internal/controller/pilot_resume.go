package controller

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// refuseOwnResume is why the pilot may not resume issue iid (0: the milestone
// or the loose issues queue) without an owner, nil when it may: a held issue
// that has something new since its hold, while the others run or a stuck pause
// is on, a stuck pause once one of its held issues has, and the pause for a
// failed final release, which its tries allow once. Every other pause is the
// owners' or ends once its cause is gone. ap is st's autopilot as it is now. manage asks it, runAccepted, and
// the autopilot right before the command runs (refusedOwn).
func refuseOwnResume(st *aiv1.AgentTask, ap *aiv1.AutopilotStatus, tasks map[int64]*aiv1.AgentTask, iid int64) error {
	what := "the milestone"
	if st.Spec.Type == aiv1.TaskTypeQueue {
		what = "the loose issues queue"
	}
	running := ap != nil && ap.Phase == aiv1.AutopilotRunning
	switch {
	case ap == nil || ap.Phase != aiv1.AutopilotPaused && (iid == 0 || !running):
		return fmt.Errorf("%s is not paused", what)
	case !running && ap.PauseKind == aiv1.PauseRelease && iid == 0:
		return nil
	case !running && ap.PauseKind != aiv1.PauseStuck:
		return fmt.Errorf("a pause of kind `%s` is not the pilot's to end", cmp.Or(string(ap.PauseKind), "unknown"))
	case iid != 0 && heldItem(ap, iid) == nil:
		return fmt.Errorf("#%d is not held", iid)
	}
	for _, it := range ap.Items {
		if (iid == 0 || it.IID == iid) && heldItem(ap, it.IID) != nil && newSinceHold(it.Hold, tasks[it.IID]) {
			return nil
		}
	}
	if iid != 0 {
		return fmt.Errorf("#%d has no new push, run or answer since it was held", iid)
	}
	return errors.New("no held issue has a new push, run or answer since it was held")
}

// newSinceHold reports whether the issue of task (nil: none) has another
// pushed head, a run asked for or an answered question since hold h began. A
// hold that did not record its start knows of answers only. A needsInput hold
// whose newest run brought nothing (inputUnchanged) has nothing new.
func newSinceHold(h *aiv1.ItemHold, task *aiv1.AgentTask) bool {
	if task == nil || h.Kind == aiv1.PauseCompanionMissing {
		return false
	}
	head, request := task.Status.Run.PushedSHA, task.Spec.RunRequest
	if h.Kind == aiv1.PauseNeedsInput && runIdle(task) && head == h.InputHead && request == h.InputRunRequest {
		return false
	}
	if h.StartRunRequest != 0 && (head != "" && head != h.StartHead || request > h.StartRunRequest) {
		return true
	}
	return slices.ContainsFunc(task.Status.Prompts, func(p aiv1.Prompt) bool {
		return p.State == aiv1.PromptAnswered && p.Answer != nil && p.Answer.At.After(h.Since.Time)
	})
}

// refusedOwn is the last check of a command the pilot queued on its own (one
// without an owner): an owner may have paused since. For a resume, the pause may
// also have changed, or an owner stopped the pilot (coord, nil: none). A refused
// one is said in one line on the tracking issue; the caller counts it as
// handled, so it is not tried again. An owner's pause gives its try back.
func (a *autopilot) refusedOwn(ctx context.Context, coord *aiv1.AgentTask, c aiv1.PilotCommand) (bool, error) {
	if c.Owner != "" {
		return false, nil
	}
	iid, resume := c.Action.IssueIID, c.Action.Tool == "resume"
	var err error
	if resume {
		err = refuseOwnResume(a.st, a.ap, a.tasks, iid)
	} else if why := a.refusedByOwnersPause(coord, c.Action); why != "" {
		err = errors.New(why)
	}
	if err == nil && resume && (coord == nil || a.spec.Pilot.AutonomyOf(coord) != aiv1.PilotManaged) {
		err = errors.New("the pilot only proposes now")
	}
	if err == nil {
		return false, nil
	}
	a.log.Info("the pilot's own command is refused", "tool", c.Action.Tool, "issue", iid, "reason", err.Error())
	if err := a.comment(ctx, fmt.Sprintf("🧭 The pilot's %s was not run: %s.", actionName(c.Action), err)); err != nil || !ownerPaused(a.ap) {
		return true, err
	}
	return true, a.r.refundCommand(ctx, coord, c.Action)
}
