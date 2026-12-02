package gitlab_test

import (
	"context"
	"testing"

	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab/gitlabfake"
)

func TestHeadHasPipelineSkipsSkippedOnes(t *testing.T) {
	ctx := context.Background()
	gl := gitlabfake.New()
	gl.AddPipeline("other", "main", "running")
	gl.AddPipeline("head", "feature", "skipped")
	if has, err := gitlab.HeadHasPipeline(ctx, gl, home, "head"); err != nil || has {
		t.Fatalf("a skipped pipeline or another head's must not count: %v, %v", has, err)
	}
	gl.AddPipeline("head", "refs/merge-requests/1/head", "canceled")
	if has, err := gitlab.HeadHasPipeline(ctx, gl, home, "head"); err != nil || !has {
		t.Fatalf("any other pipeline of the head counts: %v, %v", has, err)
	}
}
