package runner

import (
	"context"
	"fmt"
	"github.com/jonathanwiemers/ai-operator/internal/textutil"
	"github.com/jonathanwiemers/ai-operator/internal/timefmt"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// recordUsage keeps an engine's newest usage reading on the task and in the
// project status the run works with. Reviewers call engines in parallel, so
// the whole list is written under a lock. A reading that cannot be written
// never fails the run.
func (r *Runner) recordUsage(ctx context.Context, engine aiv1.Engine, u *aiv1.EngineUsage) {
	if u == nil {
		return
	}
	reading := *u
	reading.Engine, reading.ObservedAt = engine, metav1.Time{Time: r.now()}
	r.usageMu.Lock()
	defer r.usageMu.Unlock()
	r.usage = aiv1.MergeEngineUsage(r.usage, reading)
	r.projectStatus.EngineUsage = aiv1.MergeEngineUsage(r.projectStatus.EngineUsage, reading)
	usage := r.usage
	if err := r.patchRun(ctx, func(s *aiv1.RunStatus) { s.EngineUsage = usage }); err != nil {
		r.log().Info("could not record the engine's usage", "engine", engine, "error", err.Error())
	}
}

// activeLimit returns the engine's limit the project knows of, including
// those runs of this task went around.
func (r *Runner) activeLimit(engine aiv1.Engine) (aiv1.UsageLimit, bool) {
	r.usageMu.Lock()
	defer r.usageMu.Unlock()
	return r.projectStatus.ActiveUsageLimit(engine, r.now())
}

// fallBack runs a limited role's request on its fallback: the same
// invocation with the fallback's model and effort. A session is resumed only
// if it belongs to the fallback's engine; otherwise the fallback starts
// fresh with the full prompt. Without a usable fallback, or while its engine
// is limited too, the limit stands and the run is deferred.
func (r *Runner) fallBack(ctx context.Context, role aiv1.RoleSpec, inv Invocation, fullPrompt string, res *Result, err error, lim *UsageLimitError) (*Result, error) {
	fb, ferr := r.projectSpec.FallbackRole(role)
	if ferr != nil {
		r.log().Info("fallback ignored", "role", inv.Role, "error", ferr.Error())
		return res, err
	}
	if l, limited := r.activeLimit(fb.Engine); limited {
		lim.FallbackEngine, lim.FallbackModel, lim.FallbackUntil = fb.Engine, fb.Model, l.Until.Time
		return res, err
	}
	r.routeAround(ctx, lim, inv.Role, fb)
	r.usageMu.Lock()
	if r.sessionEngines[inv.Resume] != fb.Engine {
		inv.Resume = ""
	}
	r.usageMu.Unlock()
	inv.Model, inv.Effort, inv.FallbackFrom = fb.Model, fb.Effort, lim.Engine
	fres, ferr := r.invokeOn(ctx, fb, inv, fullPrompt)
	if flim, limited := AsUsageLimit(ferr); limited {
		if lim.Soft {
			// The fallback has nothing left either: the role's own engine,
			// which has, runs after all.
			return nil, err
		}
		// No agent has usage left: the run waits for the first of both.
		lim.FallbackEngine, lim.FallbackModel, lim.FallbackUntil = fb.Engine, fb.Model, r.resetOrBackoff(flim.ResetAt)
		return fres, lim
	}
	if lim.Soft {
		r.run.noteFallback(fmt.Sprintf("↪️ `%s`'s %s, so %s ran on `%s/%s` instead.", lim.Engine, lim.Message, inv.Role, fb.Engine, fb.Model))
	}
	if fres != nil {
		fres.FallbackFrom = lim.Engine
		if res != nil {
			fres.CostUSD += res.CostUSD
		}
	}
	return fres, ferr
}

// routeAround records a limit a fallback goes around: in the run's project
// status, so later calls of the run skip the engine, and on the task, so the
// operator tells the other tasks. A limit without a reset time is tried
// again after lifecycle.usageLimitBackoff. The run log says which role ran
// where.
func (r *Runner) routeAround(ctx context.Context, lim *UsageLimitError, role string, fb aiv1.RoleSpec) {
	if lim.Soft {
		r.log().Info("usage window over the threshold, running on the fallback", "role", role, "engine", lim.Engine, "usage", lim.Message, "fallback", fb.Engine, "model", fb.Model)
		return
	}
	until := r.resetOrBackoff(lim.ResetAt)
	l := aiv1.UsageLimit{Engine: lim.Engine, Until: metav1.Time{Time: until}, Message: textutil.Truncate(lim.Message, 300)}
	r.log().Info("usage limit reached, running on the fallback", "role", role, "engine", lim.Engine, "until", until.UTC(), "fallback", fb.Engine, "model", fb.Model)
	r.run.noteFallback(fmt.Sprintf("↪️ `%s` reached its usage limit (until %s), so %s ran on `%s/%s` instead.",
		lim.Engine, timefmt.UTCMinute(until), role, fb.Engine, fb.Model))
	r.usageMu.Lock()
	defer r.usageMu.Unlock()
	r.routed = aiv1.MergeUsageLimit(r.routed, l)
	r.projectStatus.UsageLimits = aiv1.MergeUsageLimit(r.projectStatus.UsageLimits, l)
	routed := r.routed
	if err := r.patchRun(ctx, func(s *aiv1.RunStatus) { s.UsageLimits = routed }); err != nil {
		r.log().Info("could not record the usage limit", "engine", lim.Engine, "error", err.Error())
	}
}

// fallsBack reports whether invoke runs role on its fallback after a usage
// limit: one FallbackRole accepts, whose engine is not limited.
func (r *Runner) fallsBack(role aiv1.RoleSpec) bool {
	if role.Fallback == nil {
		return false
	}
	fb, err := r.projectSpec.FallbackRole(role)
	if err != nil {
		return false
	}
	_, limited := r.activeLimit(fb.Engine)
	return !limited
}

// rememberSession notes the engine of a session the run started or resumed.
func (r *Runner) rememberSession(res *Result) {
	if res == nil || res.SessionID == "" {
		return
	}
	r.usageMu.Lock()
	defer r.usageMu.Unlock()
	if r.sessionEngines == nil {
		r.sessionEngines = map[string]aiv1.Engine{}
	}
	r.sessionEngines[res.SessionID] = res.Engine
}

// ranOn is the engine a call ran on: the fallback's, if one stood in.
func ranOn(role aiv1.RoleSpec, res *Result) aiv1.Engine {
	if res != nil && res.Engine != "" {
		return res.Engine
	}
	return role.Engine
}

// nearLimit returns a soft limit when the role has a fallback and either
// its engine is cursor and the account is in Cursor's slow pool, or its
// engine's freshest reading has a window, not reset since, at or over
// agents.fallbackAtPercent; the fullest such window counts.
func (r *Runner) nearLimit(ctx context.Context, role aiv1.RoleSpec) *UsageLimitError {
	if role.Fallback == nil {
		return nil
	}
	if role.Engine == aiv1.EngineCursor {
		slow, reset, err := r.Cursor.SlowPool(ctx, r.now())
		if err != nil {
			r.log().Info("could not read Cursor's usage", "error", err.Error())
		}
		if slow {
			msg := "plan is used up (slow pool)"
			if !reset.IsZero() {
				msg = fmt.Sprintf("plan is used up (slow pool until %s)", timefmt.UTCMinute(reset))
			}
			return &UsageLimitError{Engine: role.Engine, ResetAt: reset, Soft: true, Message: msg}
		}
	}
	at := r.projectSpec.Agents.FallbackAtPercent
	if at == nil {
		return nil
	}
	now := r.now()
	r.usageMu.Lock()
	defer r.usageMu.Unlock()
	w, ok := r.projectStatus.FullestWindow(role.Engine, now)
	if !ok || w.Percent < *at {
		return nil
	}
	return &UsageLimitError{Engine: role.Engine, ResetAt: w.ResetsAt.Time, Soft: true,
		Message: fmt.Sprintf("%s window is at %d %% (fallbackAtPercent: %d)", w.Name, w.Percent, *at)}
}

// classifyLimit is classifyLimit with the project's credits: an empty API
// credit lasts until the engine's next credit reset day. Without a credit for
// the engine the reset stays zero and the usual backoff applies.
func (r *Runner) classifyLimit(engine aiv1.Engine, err error, res *Result) error {
	err = classifyLimit(engine, err, res)
	if lim, ok := AsUsageLimit(err); ok && lim.Credit {
		if credit, ok := r.projectSpec.Agents.Credit(lim.Engine); ok {
			_, lim.ResetAt = aiv1.CreditPeriod(int(credit.ResetDay), r.now())
		}
	}
	return err
}

// resetOrBackoff is a limit's reset time, or lifecycle.usageLimitBackoff from
// now when the engine named none.
func (r *Runner) resetOrBackoff(reset time.Time) time.Time {
	if now := r.now(); !reset.After(now) {
		return now.Add(r.projectSpec.Lifecycle.Backoff(1))
	}
	return reset
}

// agentName is "<engine>/<model>", or the engine when it picks the model.
func agentName(engine aiv1.Engine, model string) string {
	if model == "" {
		return string(engine)
	}
	return string(engine) + "/" + model
}
