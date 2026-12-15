package runner

import (
	"context"
	"fmt"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/timefmt"
)

// deferForUsageCap postpones a run that would start while the project's usage
// cap holds, to the cap's until. It is recorded like a usage-limit deferral
// minus the limit: no deferring limit, no usage limit entry, no deferral
// counted towards MaxDeferrals, no checkpoint and no GitLab comment. The
// active request is left alone.
func (r *Runner) deferForUsageCap(ctx context.Context, c aiv1.UsageCap) error {
	now := r.now()
	r.log().Info("the usage cap holds, deferring run", "window", c.Window, "percent", c.Percent, "cap", c.CapPercent, "until", c.Until.UTC())
	return r.patchRun(ctx, func(s *aiv1.RunStatus) {
		s.DeferredUntil = &metav1.Time{Time: c.Until.Time}
		s.BlockReason = aiv1.BlockQuota
		s.LastActivityTime = &metav1.Time{Time: now}
		s.LastResult = aiv1.RunResultDeferred
		s.Summary = fmt.Sprintf("Waiting: %s %s at %d %% (usage cap %d %%) until %s",
			c.Engine, c.Window, c.Percent, c.CapPercent, timefmt.UTCMinute(c.Until.Time))
	})
}
