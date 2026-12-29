package runner

import (
	"context"
	"errors"
	"net/http"
	"os"
	"sync"
	"time"

	"k8s.io/client-go/util/retry"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/textutil"
)

const (
	// activityPoll is how often a call's watcher asks for the activity.
	activityPoll = 30 * time.Second
	// activityEvery is how often it writes while the same tool call runs or
	// the model goes on thinking.
	activityEvery = time.Minute
	// activityTimeout bounds one question or write.
	activityTimeout = 10 * time.Second
)

// activityReporter is an Agent that says what its engine call does
// (LocalAgent.Activity).
type activityReporter interface {
	Activity(ctx context.Context) (*aiv1.RunActivity, error)
}

// activityWatch is the watcher of the engine calls in progress; reviewers
// call engines in parallel and share it.
type activityWatch struct {
	mu    sync.Mutex
	calls int
	stop  func()
}

// watchActivity keeps status.run.activity while an engine call runs. Call the
// returned func when the call returns: with the last call it stops the
// watcher, waits for it, so no late write brings the field back, and clears
// the field. Nothing here fails the run, and nothing periodic is logged: the
// operator's stall check reads the silence of this container's log too.
func (r *Runner) watchActivity(ctx context.Context) func() {
	agent, ok := r.Agent.(activityReporter)
	if !ok {
		return func() {}
	}
	w := &r.activity
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.calls++; w.calls == 1 {
		// Another call may go on when this one is cancelled.
		w.stop = r.startActivityWatch(context.WithoutCancel(ctx), agent)
	}
	return func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		if w.calls--; w.calls == 0 {
			w.stop()
		}
	}
}

func (r *Runner) startActivityWatch(ctx context.Context, agent activityReporter) (stop func()) {
	ticks, stopTicks := r.activityTicks, func() {}
	if ticks == nil {
		t := time.NewTicker(activityPoll)
		ticks, stopTicks = t.C, t.Stop
	}
	w := &activityWatcher{r: r, agent: agent, secrets: textutil.EnvSecrets(os.Environ())}
	watch, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer stopTicks()
		for {
			select {
			case <-watch.Done():
				return
			case now := <-ticks:
				if !w.poll(watch, now) {
					return
				}
			}
		}
	}()
	return func() {
		cancel()
		<-done
		w.clear(ctx)
	}
}

type activityWatcher struct {
	r       *Runner
	agent   activityReporter
	secrets []string
	// last is what was written last, at lastAt; nil: nothing yet.
	last   *aiv1.RunActivity
	lastAt time.Time
	// tried: a write was made, so there may be something to clear.
	tried bool
}

// poll asks once, at now, and writes when it is due; false: the agent image is too old
// to answer.
func (w *activityWatcher) poll(ctx context.Context, now time.Time) bool {
	ask, cancel := context.WithTimeout(ctx, activityTimeout)
	defer cancel()
	a, err := w.agent.Activity(ask)
	var status *agentStatusError
	if errors.As(err, &status) && status.code == http.StatusNotFound {
		return false
	}
	if err != nil || a == nil {
		return true
	}
	same := w.last != nil && (a.SameCall(w.last) || !a.InTool() && !w.last.InTool())
	if same && now.Sub(w.lastAt) < activityEvery {
		return true
	}
	asked := *a
	// The runner's own secrets too; the CRD bounds the lengths.
	a.Tool = textutil.Truncate(textutil.Redact(a.Tool, w.secrets...), 190)
	a.Input = textutil.Truncate(textutil.Redact(a.Input, w.secrets...), 990)
	// Not cut off when the call ends: the clear must come after it.
	write, stop := context.WithTimeout(context.WithoutCancel(ctx), activityTimeout)
	defer stop()
	w.tried = true
	if err := w.r.patchRun(write, func(s *aiv1.RunStatus) { s.Activity = a }); err == nil {
		w.last, w.lastAt = &asked, now
	}
	return true
}

// clear removes the field. It tries more than once: a tool call left behind
// would become overdue although it ended.
func (w *activityWatcher) clear(ctx context.Context) {
	if !w.tried {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), activityTimeout)
	defer cancel()
	err := retry.OnError(retry.DefaultBackoff, func(error) bool { return ctx.Err() == nil }, func() error {
		return w.r.patchRun(ctx, func(s *aiv1.RunStatus) { s.Activity = nil })
	})
	if err != nil {
		w.r.log().Info("could not clear the activity", "error", err.Error())
	}
}
