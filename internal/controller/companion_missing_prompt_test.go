package controller

import (
	"reflect"
	"strings"
	"testing"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
)

// companionPromptEnv is newParallelEnv with owner alice (she answers in the
// Desk), a cluster that allows group/cluster and never group/secrets, and a
// plan that gives #1 and #4 the companion project, held companionMissing.
func companionPromptEnv(t *testing.T, project string) *projectEnv {
	t.Helper()
	e := newParallelEnv(t, 2, false)
	e.r.CrossRepoAllowed = []string{"group/cluster"}
	e.r.CrossRepoNever = []string{"group/secrets"}
	e.gl.Users = []gitlab.User{alice, mallory}
	e.gl.Milestones[0].Description += "\n/agent owners @alice\n/agent owner-subjects alice@example.com"
	e.setMissingCompanions(1, project)
	e.setMissingCompanions(4, project)
	e.reconcile()
	e.reconcile()
	return e
}

// companionPrompts are the companionMissing prompts of the milestone.
func (e *projectEnv) companionPrompts() []aiv1.Prompt {
	e.t.Helper()
	var out []aiv1.Prompt
	for _, p := range e.task(specTaskName).Status.Prompts {
		if p.Source.Kind == aiv1.PromptCompanionMissing {
			out = append(out, p)
		}
	}
	return out
}

// onePrompt is the only companionMissing prompt, failing unless it is open.
func (e *projectEnv) oneCompanionPrompt() aiv1.Prompt {
	e.t.Helper()
	ps := e.companionPrompts()
	if len(ps) != 1 || ps[0].State != aiv1.PromptOpen {
		e.t.Fatalf("want one open companion prompt: %+v", ps)
	}
	return ps[0]
}

func TestCompanionMissingPromptOnceForTheSet(t *testing.T) {
	e := companionPromptEnv(t, "group/secrets")
	p := e.oneCompanionPrompt()
	if p.Source.Key != "1:group/secrets,4:group/secrets" || !strings.Contains(p.Context, "- #1 API: needs `group/secrets` (is never a valid target") || !strings.Contains(p.Context, "- #4 Docs: needs `group/secrets`") {
		t.Fatalf("the prompt lists both issues with the reason: %+v", p)
	}
	if !strings.Contains(p.Question, "a companion repository the cluster does not allow") {
		t.Fatalf("the question: %q", p.Question)
	}
	if got, want := optionLabels(p), "A:Do it by hand* B:Drop the issues C:Decide later"; got != want {
		t.Fatalf("options:\n%s\nwant\n%s", got, want)
	}
	if a := p.Options[0].Actions; len(a) != 2 || !reflect.DeepEqual(a[1], aiv1.PilotAction{Tool: "skip", IssueIID: 4, Note: "done by hand"}) {
		t.Fatalf("one skip per issue: %+v", a)
	}
	if !strings.Contains(trackingComments(e), "#4 Docs: needs `group/secrets`") {
		t.Fatalf("the prompt is on the tracking issue:\n%s", trackingComments(e))
	}
	for range 3 {
		e.reconcile()
	}
	e.oneCompanionPrompt()

	// A re-plan that gives #1 its companion changes the set: the old prompt
	// gives way, a new one asks about #4 alone.
	e.setMissingCompanions(1)
	e.reconcile()
	e.reconcile()
	ps := e.companionPrompts()
	if len(ps) != 2 || ps[0].State != aiv1.PromptSuperseded || ps[1].State != aiv1.PromptOpen || ps[1].Source.Key != "4:group/secrets" {
		t.Fatalf("the changed set asks again: %s", promptStates(e.task(specTaskName)))
	}
	// Nothing held any more: the open prompt closes.
	e.setMissingCompanions(4)
	e.reconcile()
	e.reconcile()
	if ps := e.companionPrompts(); len(ps) != 2 || ps[1].State != aiv1.PromptSuperseded || ps[1].ClosedReason != aiv1.ClosedPauseOver {
		t.Fatalf("no hold, no prompt: %+v", ps)
	}
}

// A project the cluster allows by now: the issue is listed without a reason.
func TestCompanionMissingPromptAllowedByNow(t *testing.T) {
	e := companionPromptEnv(t, "group/cluster")
	if p := e.oneCompanionPrompt(); !strings.Contains(p.Context, "- #1 API: needs `group/cluster`\n") || strings.Contains(p.Context, "(") {
		t.Fatalf("no reason for an allowed project: %q", p.Context)
	}
}

func TestCompanionMissingPromptByHandAndDrop(t *testing.T) {
	for _, tc := range []struct{ option, want string }{{"A", "done by hand"}, {"B", "Dropped from the plan"}} {
		t.Run(tc.option, func(t *testing.T) {
			e := companionPromptEnv(t, "group/secrets")
			p := e.oneCompanionPrompt()
			e.deskCommand(401, "alice@example.com", answerBody(p.ID, tc.option))
			e.reconcile()
			e.reconcile()
			if s := e.states(); s[1] != aiv1.AutopilotItemSkipped || s[4] != aiv1.AutopilotItemSkipped {
				t.Fatalf("both issues are skipped: %v", s)
			}
			closed := e.gl.Issues[4].State == "closed"
			if tc.option == "B" != closed {
				t.Fatalf("closed: %v", closed)
			}
			if tc.option == "B" && !strings.Contains(strings.Join(botComments(e, 4), "\n"), "Dropped from the plan (prompt "+p.ID+", answered by `@alice`)") {
				t.Fatalf("the drop is commented: %q", botComments(e, 4))
			}
			if got := e.prompt(specTaskName, p.ID); !strings.Contains(got.Answer.Outcome, tc.want) && tc.option == "A" {
				t.Fatalf("the outcome names the reason: %+v", got.Answer)
			}
			if strings.Contains(e.gl.Milestones[0].Description, "/agent repo") {
				t.Fatal("no repo line is added")
			}
		})
	}
}

// A prompt posted before the "Add the repo line" answer was removed: that
// answer is refused cleanly, the issues stay held and the other answers work.
func TestCompanionMissingPromptOldAddRepoAnswer(t *testing.T) {
	e := companionPromptEnv(t, "group/secrets")
	p := e.oneCompanionPrompt()
	desc := e.gl.Milestones[0].Description
	e.patchStatus(specTaskName, func(s *aiv1.AgentTaskStatus) {
		for i := range s.Prompts {
			if s.Prompts[i].ID == p.ID {
				s.Prompts[i].Options = append(s.Prompts[i].Options, aiv1.PromptOption{ID: "D", Label: "Add `/agent repo group/secrets` and re-plan",
					Actions: []aiv1.PilotAction{{Tool: "addRepo", Repo: "group/secrets"}}})
			}
		}
	})
	r := e.deskCommand(401, "alice@example.com", answerBody(p.ID, "D"))
	e.reconcile()
	if !strings.Contains(r, "Q1 D is gone: a companion needs no repo line any more") {
		t.Fatalf("the reply says the option is gone: %q", r)
	}
	if got := e.prompt(specTaskName, p.ID); got.State != aiv1.PromptOpen || got.Answer != nil {
		t.Fatalf("the prompt stays open: %+v", got)
	}
	if e.gl.Milestones[0].Description != desc {
		t.Fatalf("the milestone is not changed:\n%s", e.gl.Milestones[0].Description)
	}
	if s := e.states(); s[1] != aiv1.AutopilotItemPending || s[4] != aiv1.AutopilotItemPending {
		t.Fatalf("both issues stay held: %v", s)
	}
	// Another answer of the same prompt still works.
	e.deskCommand(402, "alice@example.com", answerBody(p.ID, "A"))
	e.reconcile()
	if s := e.states(); s[1] != aiv1.AutopilotItemSkipped || s[4] != aiv1.AutopilotItemSkipped {
		t.Fatalf("by hand skips both issues: %v", s)
	}

	// An addRepo accepted before the upgrade is refused when it runs.
	st := e.task(specTaskName)
	if err := validAction(aiv1.PilotAction{Tool: "addRepo", Repo: "group/secrets"}, st, nil, nil); err == nil || !strings.Contains(err.Error(), "this option is gone") {
		t.Fatalf("validAction: %v", err)
	}
}

func TestCompanionOwnerToolsAreNotTheModels(t *testing.T) {
	e := companionPromptEnv(t, "group/secrets")
	st := e.task(specTaskName)
	project := e.project()
	a := aiv1.PilotAction{Tool: "dropIssue", IssueIID: 4}
	if _, _, err := e.r.checkAction(e.ctx, e.gl, &project, project.Spec, st, nil, nil, &a, true, false); err == nil || !strings.Contains(err.Error(), "only offered by the operator") {
		t.Fatalf("%s from the model: %v", a.Tool, err)
	}
	if _, _, err := e.r.checkAction(e.ctx, e.gl, &project, project.Spec, st, nil, nil, &a, false, true); err != nil {
		t.Fatalf("%s from the operator: %v", a.Tool, err)
	}
}
