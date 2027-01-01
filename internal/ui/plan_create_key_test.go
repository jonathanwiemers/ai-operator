package ui

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"

	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/uuid"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/ratelimit"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// fakeMessages stores posted messages once per author and client key, as the
// chat table does; err fails the next inserts.
type fakeMessages struct {
	mu   sync.Mutex
	rows []store.ChatMessage
	err  error
}

func (f *fakeMessages) InsertUserMessage(_ context.Context, m store.ChatMessage) (int64, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return 0, false, f.err
	}
	for i, r := range f.rows {
		if m.ClientKey != "" && r.ClientKey == m.ClientKey && r.Author == m.Author {
			return int64(i + 1), false, nil
		}
	}
	f.rows = append(f.rows, m)
	return int64(len(f.rows)), true, nil
}

// keyEnv is planWriterEnv whose cluster gives each new object a UID, with
// stored messages in memory.
func keyEnv(t *testing.T) (*testEnv, *fakeMessages) {
	t.Helper()
	env := planWriterEnv(t, "leads")
	env.server.SetResearchWriter(interceptor.NewClient(env.reader.(client.WithWatch), interceptor.Funcs{
		Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
			obj.SetUID(types.UID(uuid.NewUUID()))
			return c.Create(ctx, obj, opts...)
		},
	}))
	msgs := &fakeMessages{}
	env.server.messages = msgs
	return env, msgs
}

func keyedPlan(key string) map[string]any {
	return map[string]any{"message": "A page with all payments", "clientKey": key}
}

// wantPlans fails unless n plans were started beside the three of planEnv.
func wantPlans(t *testing.T, env *testEnv, n int) {
	t.Helper()
	var list aiv1.AgentPlanList
	if err := env.reader.List(t.Context(), &list); err != nil || len(list.Items) != 3+n {
		t.Errorf("plans: %d %v, want %d new ones", len(list.Items)-3, err, n)
	}
}

func TestCreatePlanKeyInARow(t *testing.T) {
	env, msgs := keyEnv(t)
	env.server.planCreates = ratelimit.NewRateLimiter(2, createsWindow)
	code, first := env.postJSON(t, shopPlans, keyedPlan("k1"))
	name, _ := first["name"].(string)
	if code != http.StatusCreated || !strings.HasPrefix(name, "plan-") {
		t.Fatalf("create: %d %v", code, first)
	}
	// Repeats count nothing of the hourly limit.
	for range 3 {
		if code, out := env.postJSON(t, shopPlans, keyedPlan(" k1 ")); code != http.StatusOK || out["name"] != name {
			t.Fatalf("repeat: %d %v", code, out)
		}
	}
	wantPlans(t, env, 1)
	if len(msgs.rows) != 1 || msgs.rows[0].Plan != name || msgs.rows[0].Body != "A page with all payments" || msgs.rows[0].ClientKey == "k1" {
		t.Errorf("messages %+v", msgs.rows)
	}
	if code, out := env.postJSON(t, shopPlans, map[string]string{"message": "plan"}); code != http.StatusCreated {
		t.Fatalf("without a key: %d %v", code, out)
	}
	if code, _ := env.postJSON(t, shopPlans, keyedPlan("k2")); code != http.StatusTooManyRequests {
		t.Errorf("over the limit: %d", code)
	}
	for _, key := range []string{" ", strings.Repeat("k", maxClientKey+1)} {
		if code, out := env.postJSON(t, shopPlans, keyedPlan(key)); code != http.StatusBadRequest || out["error"] != clientKeyInvalid {
			t.Errorf("key of %d: %d %v", len(key), code, out)
		}
	}
}

func TestCreatePlanKeyAtOnce(t *testing.T) {
	env, msgs := keyEnv(t)
	body, _ := json.Marshal(keyedPlan("k1"))
	codes := make(chan int, 6)
	for range cap(codes) {
		go func() { codes <- env.do(t, http.MethodPost, shopPlans, body, nil).StatusCode }()
	}
	got := map[int]int{}
	for range cap(codes) {
		got[<-codes]++
	}
	if got[http.StatusCreated] != 1 || got[http.StatusOK] != cap(codes)-1 || len(msgs.rows) != 1 {
		t.Errorf("answers %v, messages %+v", got, msgs.rows)
	}
	wantPlans(t, env, 1)
	if len(env.server.planKeys.held) != 0 {
		t.Errorf("locks left: %v", env.server.planKeys.held)
	}
}

// Another UI server may create the plan between the look and the create.
func TestCreatePlanKeyOtherServer(t *testing.T) {
	env, msgs := keyEnv(t)
	name := keyedPlanName("ada@example.com", "team-a", "shop", "k1")
	env.server.SetResearchWriter(interceptor.NewClient(env.reader.(client.WithWatch), interceptor.Funcs{
		Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
			other := obj.DeepCopyObject().(client.Object)
			if err := c.Create(ctx, other); err != nil {
				t.Error(err)
			}
			return c.Create(ctx, obj, opts...)
		},
	}))
	if code, out := env.postJSON(t, shopPlans, keyedPlan("k1")); code != http.StatusOK || out["name"] != name || len(msgs.rows) != 1 {
		t.Errorf("create: %d %v, messages %+v", code, out, msgs.rows)
	}
}

func TestCreatePlanKeyAnotherUser(t *testing.T) {
	env, msgs := keyEnv(t)
	_, first := env.postJSON(t, shopPlans, keyedPlan("k1"))
	env.idp.user = map[string]any{"sub": "u2", "email": "bob@example.com"}
	env.login(t, "/")
	code, out := env.postJSON(t, shopPlans, keyedPlan("k1"))
	if code != http.StatusCreated || out["name"] == first["name"] || out["createdBy"] != "bob@example.com" || len(msgs.rows) != 2 {
		t.Errorf("bob: %d %v, messages %+v", code, out, msgs.rows)
	}
	wantPlans(t, env, 2)
}

// A first message that fails takes its new plan along; on a repeat the plan
// stays, and the next repeat adds the message.
func TestCreatePlanKeyAfterFailedMessage(t *testing.T) {
	env, msgs := keyEnv(t)
	msgs.err = errors.New("no database")
	if code, _ := env.postJSON(t, shopPlans, keyedPlan("k1")); code != http.StatusInternalServerError {
		t.Fatalf("failed message: %d", code)
	}
	wantPlans(t, env, 0)
	// A plan without its message: its UI server stopped between the two.
	name := keyedPlanName("ada@example.com", "team-a", "shop", "k1")
	pl := &aiv1.AgentPlan{Namespace: "team-a", Name: name, Spec: aiv1.AgentPlanSpec{ProjectRef: "shop", CreatedBy: "ada@example.com"}}
	if err := env.reader.Create(t.Context(), pl); err != nil {
		t.Fatal(err)
	}
	if code, _ := env.postJSON(t, shopPlans, keyedPlan("k1")); code != http.StatusInternalServerError || !env.planExists(t, name) {
		t.Fatalf("failed repeat: %d, or it deleted the plan", code)
	}
	msgs.err = nil
	for range 2 {
		if code, out := env.postJSON(t, shopPlans, keyedPlan("k1")); code != http.StatusOK || out["name"] != name || len(msgs.rows) != 1 {
			t.Fatalf("repeat: %d %v, messages %+v", code, out, msgs.rows)
		}
	}
}

// While the plan is being deleted a repeat is refused; afterwards it starts a
// plan with a first message of its own.
func TestCreatePlanKeyAfterDelete(t *testing.T) {
	env, msgs := keyEnv(t)
	_, out := env.postJSON(t, shopPlans, keyedPlan("k1"))
	name, _ := out["name"].(string)
	pl := env.getPlan(t, name)
	pl.Finalizers = []string{"example.com/hold"}
	if err := env.reader.Update(t.Context(), pl); err != nil {
		t.Fatal(err)
	}
	if code := env.del(t, shopPlans+"/"+name); code != http.StatusNoContent {
		t.Fatalf("delete: %d", code)
	}
	if code, out := env.postJSON(t, shopPlans, keyedPlan("k1")); code != http.StatusConflict || out["error"] != "the plan is being deleted; try again in a moment" {
		t.Fatalf("while deleting: %d %v", code, out)
	}
	pl = env.getPlan(t, name)
	pl.Finalizers = nil
	if err := env.reader.Update(t.Context(), pl); err != nil {
		t.Fatal(err)
	}
	if code, out := env.postJSON(t, shopPlans, keyedPlan("k1")); code != http.StatusCreated || out["name"] != name || len(msgs.rows) != 2 {
		t.Errorf("after the delete: %d %v, messages %+v", code, out, msgs.rows)
	}
	// A plan of that name by someone else is not handed out.
	if code := env.del(t, shopPlans+"/"+name); code != http.StatusNoContent {
		t.Fatal(code)
	}
	if err := env.reader.Create(t.Context(), &aiv1.AgentPlan{Namespace: "team-a", Name: name, Spec: aiv1.AgentPlanSpec{ProjectRef: "shop", CreatedBy: "bea"}}); err != nil {
		t.Fatal(err)
	}
	if code, _ := env.postJSON(t, shopPlans, keyedPlan("k1")); code != http.StatusConflict {
		t.Errorf("another's plan: %d", code)
	}
}
