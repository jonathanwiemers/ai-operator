package controller

import (
	"strings"
	"testing"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
)

// companionPromptEnv is newParallelEnv with owner alice (she answers in the
// Desk), the companion target group/cluster (autoMerge as given) and a plan
// that gives #1 and #4 the companion project, which the milestone has no repo
// line for.
func companionPromptEnv(t *testing.T, project string, autoMerge bool) *projectEnv {
	t.Helper()
	e := newParallelEnv(t, 2, false)
	e.r.CrossRepoAllowed = []string{"group/cluster"}
	e.patchProject(func(p *aiv1.AgentProject) {
		p.Spec.CrossRepo = &aiv1.CrossRepoSpec{Targets: []aiv1.CrossRepoTarget{{Project: "group/cluster", Paths: []string{"apps/"}, AutoMerge: autoMerge}}}
	})
	e.gl.Users = []gitlab.User{alice, mallory}
	e.gl.Milestones[0].Description += "\n/agent owners @alice\n/agent owner-subjects alice@example.com"
	e.setMissingCompanion(1, project)
	e.setMissingCompanion(4, project)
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
	e := companionPromptEnv(t, "group/cluster", true)
	p := e.oneCompanionPrompt()
	if p.Source.Key != "1:group/cluster,4:group/cluster" || !strings.Contains(p.Context, "- #1 API: needs `group/cluster`") || !strings.Contains(p.Context, "- #4 Docs: needs `group/cluster`") {
		t.Fatalf("the prompt lists both issues: %+v", p)
	}
	if got, want := optionLabels(p), "A:Add `/agent repo group/cluster merge` and re-plan* B:Do it by hand C:Drop the issues D:Decide later"; got != want {
		t.Fatalf("options:\n%s\nwant\n%s", got, want)
	}
	if a := p.Options[0].Actions; len(a) != 1 || a[0] != (aiv1.PilotAction{Tool: "addRepo", Repo: "group/cluster"}) {
		t.Fatalf("one addRepo per target: %+v", a)
	}
	if a := p.Options[1].Actions; len(a) != 2 || a[1] != (aiv1.PilotAction{Tool: "skip", IssueIID: 4, Note: "done by hand"}) {
		t.Fatalf("one skip per issue: %+v", a)
	}
	if !strings.Contains(trackingComments(e), "#4 Docs: needs `group/cluster`") {
		t.Fatalf("the prompt is on the tracking issue:\n%s", trackingComments(e))
	}
	for range 3 {
		e.reconcile()
	}
	e.oneCompanionPrompt()

	// A re-plan that gives #1 its companion changes the set: the old prompt
	// gives way, a new one asks about #4 alone.
	e.setMissingCompanion(1, "")
	e.reconcile()
	e.reconcile()
	ps := e.companionPrompts()
	if len(ps) != 2 || ps[0].State != aiv1.PromptSuperseded || ps[1].State != aiv1.PromptOpen || ps[1].Source.Key != "4:group/cluster" {
		t.Fatalf("the changed set asks again: %s", promptStates(e.task(specTaskName)))
	}
	// Nothing held any more: the open prompt closes.
	e.setMissingCompanion(4, "")
	e.reconcile()
	e.reconcile()
	if ps := e.companionPrompts(); len(ps) != 2 || ps[1].State != aiv1.PromptSuperseded || ps[1].ClosedReason != aiv1.ClosedPauseOver {
		t.Fatalf("no hold, no prompt: %+v", ps)
	}
}

func TestCompanionMissingPromptAddRepo(t *testing.T) {
	e := companionPromptEnv(t, "group/cluster", false)
	p := e.oneCompanionPrompt()
	if r := e.deskCommand(401, "alice@example.com", answerBody(p.ID, "A")); !strings.Contains(r, "answered") {
		t.Fatalf("the owner's answer: %q", r)
	}
	desc := e.gl.Milestones[0].Description
	if strings.Count(desc, "/agent repo group/cluster") != 1 || strings.Contains(desc, "group/cluster merge") || !strings.HasPrefix(desc, "/agent autopilot\n/agent repo group/cluster\n") {
		t.Fatalf("one repo line after the operator lines:\n%s", desc)
	}
	if got := e.prompt(specTaskName, p.ID); got.State != aiv1.PromptAnswered || !strings.Contains(got.Answer.Outcome, "added `/agent repo group/cluster`") {
		t.Fatalf("the outcome: %+v", got.Answer)
	}
	for range 2 {
		e.reconcile()
	}
	if len(e.companionPrompts()) != 1 {
		t.Fatalf("the answered set is not asked again: %s", promptStates(e.task(specTaskName)))
	}

	// The line is there already: the action changes nothing.
	st := e.task(specTaskName)
	spec := e.project().Spec
	spec.Workflow.CommandPrefix = "/agent" // defaulted by the reconciler
	out, err := e.r.addRepo(e.ctx, e.gl, spec, st, "group/cluster")
	if err != nil || out != "the milestone has a repo line for it already" || e.gl.Milestones[0].Description != desc {
		t.Fatalf("addRepo again: %q, %v", out, err)
	}
}

func TestCompanionMissingPromptByHandAndDrop(t *testing.T) {
	for _, tc := range []struct{ option, want string }{{"B", "done by hand"}, {"C", "Dropped from the plan"}} {
		t.Run(tc.option, func(t *testing.T) {
			e := companionPromptEnv(t, "group/cluster", true)
			p := e.oneCompanionPrompt()
			e.deskCommand(401, "alice@example.com", answerBody(p.ID, tc.option))
			e.reconcile()
			e.reconcile()
			if s := e.states(); s[1] != aiv1.AutopilotItemSkipped || s[4] != aiv1.AutopilotItemSkipped {
				t.Fatalf("both issues are skipped: %v", s)
			}
			closed := e.gl.Issues[4].State == "closed"
			if tc.option == "C" != closed {
				t.Fatalf("closed: %v", closed)
			}
			if tc.option == "C" && !strings.Contains(strings.Join(botComments(e, 4), "\n"), "Dropped from the plan (prompt "+p.ID+", answered by `@alice`)") {
				t.Fatalf("the drop is commented: %q", botComments(e, 4))
			}
			if got := e.prompt(specTaskName, p.ID); !strings.Contains(got.Answer.Outcome, tc.want) && tc.option == "B" {
				t.Fatalf("the outcome names the reason: %+v", got.Answer)
			}
			if strings.Contains(e.gl.Milestones[0].Description, "/agent repo") {
				t.Fatal("no repo line is added")
			}
		})
	}
}

// A companion that is no target of the project: no option adds it.
func TestCompanionMissingPromptNoTarget(t *testing.T) {
	e := companionPromptEnv(t, "group/other", false)
	if got, want := optionLabels(e.oneCompanionPrompt()), "A:Do it by hand* B:Drop the issues C:Decide later"; got != want {
		t.Fatalf("options:\n%s\nwant\n%s", got, want)
	}
}

func TestCompanionOwnerToolsAreNotTheModels(t *testing.T) {
	e := companionPromptEnv(t, "group/cluster", true)
	st := e.task(specTaskName)
	project := e.project()
	for _, a := range []aiv1.PilotAction{{Tool: "addRepo", Repo: "group/cluster"}, {Tool: "dropIssue", IssueIID: 4}} {
		if _, err := e.r.checkAction(e.ctx, e.gl, &project, project.Spec, st, nil, nil, &a, true, false); err == nil || !strings.Contains(err.Error(), "only offered by the operator") {
			t.Fatalf("%s from the model: %v", a.Tool, err)
		}
		if _, err := e.r.checkAction(e.ctx, e.gl, &project, project.Spec, st, nil, nil, &a, false, true); err != nil {
			t.Fatalf("%s from the operator: %v", a.Tool, err)
		}
	}
}
