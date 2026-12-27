package gitlabfake

import (
	"context"
	"errors"
	"testing"

	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
)

func TestListIssuesNoMilestone(t *testing.T) {
	ctx := context.Background()
	f := New()
	f.Issues[1] = &gitlab.Issue{IID: 1, State: "opened"}
	f.Issues[2] = &gitlab.Issue{IID: 2, State: "opened", Milestone: &gitlab.Milestone{Title: "M1"}}
	f.Issues[3] = &gitlab.Issue{IID: 3, State: "opened"}
	f.Issues[4] = &gitlab.Issue{IID: 4, State: "closed"}

	got, err := f.ListIssues(ctx, "group/app", gitlab.ListIssuesOptions{NoMilestone: true, NewestFirst: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].IID != 3 || got[1].IID != 1 {
		t.Fatalf("NoMilestone, newest first = %+v; want #3, #1", got)
	}
	if _, err := f.ListIssues(ctx, "group/app", gitlab.ListIssuesOptions{NoMilestone: true, Milestone: "M1"}); !errors.Is(err, gitlab.ErrMilestoneFilter) {
		t.Fatalf("both filters: err = %v", err)
	}
}

func TestListIssuesMaxPages(t *testing.T) {
	f := New()
	for i := int64(1); i <= 150; i++ {
		f.Issues[i] = &gitlab.Issue{IID: i, State: "opened"}
	}
	got, err := f.ListIssues(context.Background(), "group/app", gitlab.ListIssuesOptions{MaxPages: 1, NewestFirst: true})
	if err != nil || len(got) != 100 || got[0].IID != 150 {
		t.Fatalf("MaxPages 1 = %d issues (first #%d), %v", len(got), got[0].IID, err)
	}
}

func TestPilotReadsOfTheFake(t *testing.T) {
	p := NewProjects(New())
	ctx := context.Background()
	f := p.Default
	f.AddIssue(1, "Login fails")
	f.AddIssue(2, "Secret login hole").Confidential = true
	f.Links = []Link{{ID: 1, From: 1, To: 2, Type: gitlab.LinkRelatesTo}}
	f.MRs[5] = &gitlab.MergeRequest{IID: 5}
	f.Commits = map[string][]gitlab.Commit{"main": {{ID: "b"}, {ID: "a"}}}

	if got, err := p.ListIssues(ctx, "group/app", gitlab.ListIssuesOptions{Search: "LOGIN"}); err != nil || len(got) != 2 {
		t.Errorf("search = %+v, %v", got, err)
	}
	if got, err := p.ListIssues(ctx, "group/app", gitlab.ListIssuesOptions{Search: "login", ConfidentialOnly: true}); err != nil || len(got) != 1 || got[0].IID != 2 {
		t.Errorf("confidential = %+v, %v", got, err)
	}
	if got, err := p.ListIssueLinks(ctx, "group/app", 1); err != nil || len(got) != 1 || got[0].Confidential == nil || !*got[0].Confidential {
		t.Errorf("links = %+v, %v", got, err)
	}
	if got, err := p.ListCommits(ctx, "group/app", "main", 1); err != nil || len(got) != 1 || got[0].ID != "b" {
		t.Errorf("commits = %+v, %v", got, err)
	}
	if got, err := p.GetMergeRequestApprovals(ctx, "group/app", 5); err != nil || got.Approved {
		t.Errorf("no approvals = %+v, %v", got, err)
	}
	f.Approvals = map[int64]*gitlab.Approvals{5: {Approved: true}}
	if got, err := p.GetMergeRequestApprovals(ctx, "group/app", 5); err != nil || !got.Approved {
		t.Errorf("approvals = %+v, %v", got, err)
	}
	if _, err := p.ListCommits(ctx, "group/app", "gone", 1); !gitlab.IsNotFound(err) {
		t.Errorf("unknown ref: %v", err)
	}
	if _, err := p.GetMergeRequestApprovals(ctx, "group/app", 6); !gitlab.IsNotFound(err) {
		t.Errorf("unknown MR: %v", err)
	}
	if _, err := p.ListCommits(ctx, "no/project", "", 1); err == nil {
		t.Error("commits of an unknown project")
	}
	if _, err := p.GetMergeRequestApprovals(ctx, "no/project", 1); err == nil {
		t.Error("approvals of an unknown project")
	}
}
