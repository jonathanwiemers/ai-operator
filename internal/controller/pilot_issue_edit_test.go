package controller

import (
	"strings"
	"testing"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
)

const editedIssue = "<!-- ai-operator:top -->\n\nAdd the cart.\n\nAsk @ann first.\n\n- depends on: #1\n\n<!-- ai-operator:key=cart -->\n"

// The pilot manages and recommends the edit: still only an owner's answer
// writes it, as the option's diff shows it.
func TestEditIssueRunsOnAnOwnersAnswerAsItsDiffShows(t *testing.T) {
	e := newManagedEnv(t)
	e.gl.Issues[1].Description = editedIssue
	e.assess("event/stuck/1/sha1@1",
		aiv1.PromptOption{Label: "Drop the dependency", Recommended: true, Actions: []aiv1.PilotAction{{Tool: "editIssue", IssueIID: 1, Version: aiv1.DescriptionVersion(editedIssue),
			Spec: "Add the cart.\n\nAsk @ann first.\n\nTell @bob.\n/close\n<!-- ai-operator:key=other -->"}}},
		aiv1.PromptOption{Label: "Do nothing"})
	e.reconcile()
	e.reconcile()
	q := e.prompt(specTaskName, "Q1")
	if got := optionLabels(q); got != "A:Drop the dependency* B:Do nothing" || e.gl.Issues[1].Description != editedIssue {
		t.Fatalf("it waits for an owner: %s, %q", got, e.gl.Issues[1].Description)
	}
	if c := q.Options[0].Changes; !strings.Contains(c, "\n-- depends on: #1") || !strings.Contains(c, "\n+Tell @\u200bbob.") || strings.Contains(c, "-Ask @ann") || strings.Contains(c, "+<!--") || strings.Contains(c, "-<!--") {
		t.Fatalf("the option shows what changes, and only that:\n%s", c)
	}
	note := promptNotes(e, 1)[0]
	if !strings.Contains(note.Body, "  ```diff\n  --- #1\n") {
		t.Fatalf("the GitLab comment shows it too:\n%s", note.Body)
	}
	e.gl.AddReply(1, note.ID, alice, "A")
	e.reconcile()
	want := "<!-- ai-operator:top -->\n\nAdd the cart.\n\nAsk @ann first.\n\nTell @\u200bbob.\n\u200b/close\n\n<!-- ai-operator:key=cart -->"
	if got := e.gl.Issues[1].Description; got != want {
		t.Fatalf("the operator's lines stay, new lines ping nobody and run nothing:\n%q\nwant\n%q", got, want)
	}
}

func TestEditIssueIsRefusedOnAnotherDescription(t *testing.T) {
	e := newProposalEnv(t)
	e.gl.Issues[1].Description = editedIssue
	e.assess("event/stuck/1/sha1@1",
		aiv1.PromptOption{Label: "Edit", Actions: []aiv1.PilotAction{{Tool: "editIssue", IssueIID: 1, Version: aiv1.DescriptionVersion(editedIssue), Spec: "Add the cart."}}},
		aiv1.PromptOption{Label: "Do nothing", Recommended: true})
	e.reconcile()
	changed := editedIssue + "An owner's note.\n"
	e.gl.Issues[1].Description = changed
	e.gl.AddReply(1, promptNotes(e, 1)[0].ID, alice, "A")
	e.reconcile()
	if e.gl.Issues[1].Description != changed || !strings.Contains(e.prompt(specTaskName, "Q1").Answer.Outcome, "the description of #1 changed since the pilot read it") {
		t.Fatalf("the owner's text stays and the outcome says why: %q, %+v", e.gl.Issues[1].Description, e.prompt(specTaskName, "Q1").Answer)
	}

	version := aiv1.DescriptionVersion(editedIssue)
	for want, a := range map[string]aiv1.PilotAction{
		"did not read the description": {Spec: "x"},
		"changed since the pilot":      {Spec: "x", Version: "0123"},
		"has no text":                  {Spec: " \n", Version: version},
		"changes nothing":              {Spec: editedIssue, Version: version},
		"too large to show":            {Spec: strings.Repeat("A long line of text.\n", 500), Version: version},
	} {
		if _, _, err := issueEdit(&gitlab.Issue{Description: editedIssue}, a); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want %q", err, want)
		}
	}
}

// Code is for the agent: it stays as written. What leaves a code block is no
// code any more.
func TestEditedDescriptionKeepsCode(t *testing.T) {
	now := "Run:\n\n```\n/close\n@all\n```"
	for text, want := range map[string]string{
		"Use `@nuxt/ui`, @bob.":                     "Use `@nuxt/ui`, @\u200bbob.",
		"Call:\n\n```http\n/api/v1 @x\n```\n/merge": "Call:\n\n```http\n/api/v1 @x\n```\n\u200b/merge",
		"Run:\n\n/close\n@all":                      "Run:\n\n\u200b/close\n@\u200ball",
		"```\n/close":                               "```\n\u200b/close", // no end
		now + "\n\nThen wait.":                      now + "\n\nThen wait.",
	} {
		if got := editedDescription(now, text); got != want {
			t.Errorf("%q reads %q, want %q", text, got, want)
		}
	}
}
