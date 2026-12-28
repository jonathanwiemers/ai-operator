package command

import (
	"testing"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/marker"
)

func TestLooseRefusal(t *testing.T) {
	tracking := gitlab.Issue{IID: 2, Labels: []string{"ai-generated"}, Description: marker.TrackingIssue}
	mainRed := &aiv1.MainHealthStatus{IssueIID: 7, AutoFixIssueIID: 12}
	for _, tc := range []struct {
		name string
		ap   *aiv1.AgentProject
		is   gitlab.Issue
		want string
	}{
		{"normal", &aiv1.AgentProject{Spec: aiv1.AgentProjectSpec{Workflow: aiv1.WorkflowSpec{GeneratedLabel: "ai-generated"}}}, gitlab.Issue{IID: 1, Title: "Flaky helm-lint"}, ""},
		{"tracking issue", &aiv1.AgentProject{Spec: aiv1.AgentProjectSpec{Workflow: aiv1.WorkflowSpec{GeneratedLabel: "ai-generated"}}}, tracking, "#2 is a tracking issue of the operator"},
		{"marker only", &aiv1.AgentProject{Spec: aiv1.AgentProjectSpec{Workflow: aiv1.WorkflowSpec{GeneratedLabel: "ai-generated"}}}, gitlab.Issue{IID: 3, Description: marker.TrackingIssue}, ""},
		{"main-red issue", &aiv1.AgentProject{Status: aiv1.AgentProjectStatus{MainHealth: mainRed}}, gitlab.Issue{IID: 7}, "#7 is the main-red issue"},
		{"auto-fix issue", &aiv1.AgentProject{Status: aiv1.AgentProjectStatus{MainHealth: mainRed}}, gitlab.Issue{IID: 12}, "#12 is the main-red issue"},
		{"empty generated label", &aiv1.AgentProject{}, tracking, "#2 is a tracking issue of the operator"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := LooseRefusal(tc.ap, tc.is); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}
