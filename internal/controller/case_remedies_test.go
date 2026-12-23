package controller

import (
	"fmt"
	"testing"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// doneBy is a without its owner: by did it.
func doneBy(by store.CaseActor, a store.CaseAction) store.CaseAction {
	a.By = by
	return a
}

func TestPilotsOwnActionsAreActions(t *testing.T) {
	e := newManagedEnv(t)
	acts := recordActions(e)
	key := func(source string, i int) string {
		return fmt.Sprintf("pilot/%s/%s/%s/%d", ns, pilotTaskName, source, i)
	}
	// The milestone's openIssue counts against its trigger; #99 has no task,
	// so its retry never runs.
	e.proposeFor(1, "event/a",
		aiv1.PilotAction{Tool: "instruct", IssueIID: 1, Kind: "rerun", Note: "use a fixed clock"},
		aiv1.PilotAction{Tool: "retry", IssueIID: 99},
		aiv1.PilotAction{Tool: "openIssue", Title: "Agent image lacks Rust", Note: "cargo is missing"})
	e.reconcile()
	acts.want("managed",
		doneBy(store.CaseByPilot, onIssue(1, key("event/a", 0), "", "instruct", "use a fixed clock")),
		doneBy(store.CaseByPilot, onIssue(1, key("event/a", 1), "", "openIssue", "cargo is missing")))
	e.reconcile()
	acts.want("once")

	e.setTries(nil)
	// Without a source two proposals still are two rows.
	e.propose("again", aiv1.PilotAction{Tool: "instruct", IssueIID: 1, Kind: "rerun", Note: "b"})
	e.reconcile()
	e.propose("again", aiv1.PilotAction{Tool: "instruct", IssueIID: 1, Kind: "rerun", Note: "c"})
	e.reconcile()
	if len(acts.got) != 2 || acts.got[0].Key == acts.got[1].Key {
		t.Fatalf("two keys: %+v", acts.got)
	}
}

// What the pilot runs for an owner is the owner's, with the owner's words.
func TestActionsAnOwnerAskedThePilotForAreTheOwners(t *testing.T) {
	e := newProblemChatEnv(t, aiv1.PilotPropose)
	acts := recordActions(e)
	key := func(source string, i int) string {
		return fmt.Sprintf("pilot/%s/%s/%s/%d", ns, pilotTaskName, source, i)
	}
	e.chatMessage(7, "alice@example.com", "problem: #1\nanswer in JSON please")
	e.chatPropose(7, 7, 1, aiv1.PilotAction{Tool: "instruct", IssueIID: 1, Kind: "rerun", Note: "the pilot's words"})
	e.reconcile()
	e.reconcile()
	acts.want("problem chat", onIssue(1, key("chat/7", 0), "alice", "instruct", "answer in JSON please"))

	tell := e.gl.AddNote(e.tracking(), alice, "/pilot tell #1: use the v2 API")
	e.reconcile()
	acts.want("tell", onIssue(1, key(fmt.Sprintf("tell/%d", tell.ID), 0), "alice", "instruct", "use the v2 API"))

	e.legacyProposal(4, "retry it", aiv1.PilotAction{Tool: "openIssue", Title: "Rust", Note: "the pilot's words"})
	e.gl.AddNote(e.tracking(), alice, "/pilot yes P4")
	e.reconcile()
	acts.want("yes", onMilestone(key("acted/4", 0), "alice", "openIssue", ""))

	// A prompt's answer is recorded as the answer only.
	e.propose("retry #1", aiv1.PilotAction{Tool: "reReview", IssueIID: 1})
	e.reconcile()
	q := e.task(specTaskName).Status.Prompts[0]
	e.deskCommand(9, "alice@example.com", answerBody(q.ID, "A"))
	acts.want("prompt", onIssue(q.Source.IssueIID, promptKey(e.task(specTaskName), q, 9), "alice", "reReview", ""))
}

func TestMergeOrCloseByHandIsAnOwnersAction(t *testing.T) {
	for _, tc := range []struct {
		name, actor, action string
		hand                func(e *projectEnv, mr *gitlab.MergeRequest)
	}{
		{"merged", "bob", "mergeByHand", func(_ *projectEnv, mr *gitlab.MergeRequest) {
			mr.State, mr.MergeUser = "merged", &gitlab.User{ID: 77, Username: "bob"}
		}},
		{"merged, by whom is unknown", "", "mergeByHand", func(_ *projectEnv, mr *gitlab.MergeRequest) { mr.State = "merged" }},
		{"closed", "", "closeByHand", func(e *projectEnv, _ *gitlab.MergeRequest) { e.gl.Issues[1].State = "closed" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := heldRed(t)
			since := e.heldOf(1).Since.Unix()
			acts := recordActions(e)
			tc.hand(e, e.gl.MRs[e.tasks()[e.taskOf(1)].Status.Run.MergeRequestIID])
			e.reconcile()
			e.reconcile()
			acts.want(tc.name, onIssue(1, fmt.Sprintf("ended/%s/%s/1/%d", ns, specTaskName, since), tc.actor, tc.action, ""))
		})
	}
}

func TestOperatorsRemediesAreActions(t *testing.T) {
	operator := func(iid int64, key, action string) store.CaseAction {
		return doneBy(store.CaseByOperator, onIssue(iid, key, "", action, ""))
	}
	for limit := range int32(2) {
		t.Run(fmt.Sprintf("cause gone at limit %d", limit+1), func(t *testing.T) {
			e, mr := blockedMR(t, limit+1, func(m *gitlab.MergeRequest) { m.DetailedMergeStatus = "not_approved" })
			acts := recordActions(e)
			mr.DetailedMergeStatus = "mergeable"
			e.reconcile()
			if len(acts.got) != 1 {
				t.Fatalf("one action: %+v", acts.got)
			}
			acts.want("resume", operator(1, acts.got[0].Key, "resume"))
		})
	}
	t.Run("heal", func(t *testing.T) {
		e, _ := baseFailingEnv(t)
		acts := recordActions(e)
		e.mainGreenAt("main-y")
		e.reconcile()
		e.reconcile()
		acts.want("rebase", operator(1, fmt.Sprintf("heal/%s/%s/1/main-y", ns, specTaskName), "rebase"))
	})
	t.Run("heal on the default branch's head", func(t *testing.T) {
		e, name := baseFailingEnv(t)
		acts := recordActions(e)
		e.mainGreenAt("main-y")
		e.gl.BranchHeads = map[string]string{"main": "main-x"} // already the merge request's base
		pid := e.gl.AddPipeline("sha-api", "agent/sha-api", "failed")
		e.patchStatus(name, func(s *aiv1.AgentTaskStatus) { s.CI.PipelineID = pid })
		e.reconcile()
		acts.want("retryJobs", operator(1, fmt.Sprintf("heal/%s/%s/1/main-y", ns, specTaskName), "retryJobs"))
	})
	t.Run("re-review", func(t *testing.T) {
		e, name := reviewersDown(t, true)
		acts := recordActions(e)
		reReviewed(t, e, name)
		e.reconcile()
		acts.want("reReview", operator(1, fmt.Sprintf("rereview/%s/%s/1/%d", ns, specTaskName, e.tasks()[name].Spec.RunRequest), "reReview"))
	})
}

// A command uses the operator's code, and is recorded as the command only.
func TestCommandsAreNotTheOperatorsRemedies(t *testing.T) {
	e := heldRedPiloted(t)
	e.onMainHead(1, true)
	acts := recordActions(e)
	n := e.gl.AddNote(e.autopilot().TrackingIssueIID, alice, "/agent retryJobs #1")
	e.reconcile()
	acts.want("retryJobs", onIssue(1, noteKey(n), "alice", "retryJobs", ""))
}
