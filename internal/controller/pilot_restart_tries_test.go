package controller

import (
	"context"
	"errors"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// failTriesPatch makes the next n locked status patches of the pilot's task
// fail with err.
func (e *projectEnv) failTriesPatch(n int, err error) {
	e.r.Client = interceptor.NewClient(e.c.(client.WithWatch), interceptor.Funcs{
		SubResourcePatch: func(ctx context.Context, c client.Client, sub string, obj client.Object, p client.Patch, opts ...client.SubResourcePatchOption) error {
			if obj.GetName() == pilotTaskName && n > 0 {
				n--
				return err
			}
			return c.SubResource(sub).Patch(ctx, obj, p, opts...)
		}})
}

// spent are used-up tries on two kinds of problem of #1, and one of #2.
func spent() map[string]aiv1.PilotTries {
	return map[string]aiv1.PilotTries{"1/stuck": twoTries(), "1/ciRed": twoTries(), "2/stuck": twoTries()}
}

func TestOwnersCommandStartsThePilotsTriesAgain(t *testing.T) {
	conflict := apierrors.NewConflict(schema.GroupResource{Resource: "agenttasks"}, pilotTaskName, errors.New("changed"))
	for _, tc := range []struct {
		name  string
		fails int
		err   error
		again bool
	}{
		{"at once", 0, nil, true},
		{"after a conflict", 1, conflict, true},
		{"not when the write fails", 1, errors.New("boom"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newManagedEnv(t)
			e.setTries(spent())
			runs := e.implTaskOf(1).Spec.RunRequest
			e.failTriesPatch(tc.fails, tc.err)
			e.gl.AddNote(1, alice, "/agent use a fixed clock")
			e.reconcile() // fails the test on an error
			if got := e.implTaskOf(1).Spec.RunRequest; got != runs+1 {
				t.Fatalf("the command runs either way: %d runs, had %d", got, runs)
			}
			tries := e.pilot().Status.Pilot.Tries
			for _, key := range []string{"1/stuck", "1/ciRed"} {
				got := tries[key]
				if again := got.Count == 0 && len(got.Actions) == 0 && got.Seq == 3 && got.ResetSeq == 0; again != tc.again {
					t.Errorf("%s: %+v, want started again: %v", key, got, tc.again)
				}
			}
			if got := tries["2/stuck"]; got.Count != 2 || got.Seq != 2 {
				t.Errorf("another issue's tries stay: %+v", got)
			}
		})
	}
}

// After an owner acted, the pilot has all its tries and may repeat itself.
func TestPilotRepeatsAnActionAfterAnOwnerActed(t *testing.T) {
	e := newManagedEnv(t)
	retry := aiv1.PilotAction{Tool: "retry", IssueIID: 1}
	e.proposeFor(1, "event/a", retry)
	e.reconcile()
	if got := e.pilot().Status.Pilot.Tries["1/stuck"]; got.Count != 1 {
		t.Fatalf("the pilot tried once: %+v", got)
	}
	e.gl.AddNote(1, alice, "/agent")
	e.reconcile()
	before := e.toolEffect()
	e.proposeFor(1, "event/b", retry)
	e.reconcile()
	if got := e.pilot().Status.Pilot.Tries["1/stuck"]; e.toolEffect().runs != before.runs+1 || got.Count != 1 || got.Seq != 3 {
		t.Fatalf("the same action runs again, as the first try: %+v", got)
	}
}

func TestRestartTriesFindsThePilotByName(t *testing.T) {
	e := newManagedEnv(t)
	e.setTries(spent())
	st := e.task(specTaskName)
	if err := e.r.restartTries(e.ctx, st, nil, 2); err != nil {
		t.Fatal(err)
	}
	if tries := e.pilot().Status.Pilot.Tries; tries["2/stuck"].Count != 0 || tries["1/stuck"].Count != 2 {
		t.Fatalf("only #2 starts again: %+v", tries)
	}
	queue := &aiv1.AgentTask{}
	queue.Namespace, queue.Spec.ProjectRef = ns, "shop"
	if err := e.r.restartTries(e.ctx, queue, nil, 2); !apierrors.IsNotFound(err) {
		t.Fatalf("the queue has no pilot: %v", err)
	}
	if err := e.r.restartTries(e.ctx, nil, nil, 2); err != nil {
		t.Fatalf("an issue on no queue: %v", err)
	}
}
