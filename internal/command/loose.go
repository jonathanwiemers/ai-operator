package command

import (
	"fmt"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/marker"
)

// LooseRefusal is why the loose issues queue never takes is, or "" when it
// may. These refusals never change with the queue's state, so the Desk can
// leave such issues out of the list of issues an owner may take.
func LooseRefusal(ap *aiv1.AgentProject, is gitlab.Issue) string {
	wf := ap.Spec.Workflow.WithDefaults()
	if mh := ap.Status.MainHealth; mh != nil && (mh.IssueIID == is.IID || mh.AutoFixIssueIID == is.IID) {
		return fmt.Sprintf("#%d is the main-red issue", is.IID)
	}
	if is.HasLabel(wf.GeneratedLabel) && marker.IsTrackingIssue(is.Description) {
		return fmt.Sprintf("#%d is a tracking issue of the operator", is.IID)
	}
	return ""
}
