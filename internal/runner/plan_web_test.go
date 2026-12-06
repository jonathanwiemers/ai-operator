package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

func TestNormalizeWebURL(t *testing.T) {
	for _, tc := range []struct{ in, norm, host string }{
		{"HTTPS://Example.COM/Docs", "https://example.com/Docs", "example.com"},
		{"https://example.com:443/a", "https://example.com/a", "example.com"},
		{"http://example.com:80/a", "http://example.com/a", "example.com"},
		{"http://example.com:443/a", "http://example.com:443/a", "example.com"},
		{"https://example.com:8443/a", "https://example.com:8443/a", "example.com"},
		{"https://example.com/a?b=1&c=2#part", "https://example.com/a?b=1&c=2", "example.com"},
		{"https://example.com/a/", "https://example.com/a", "example.com"},
		{"https://example.com/", "https://example.com", "example.com"},
		{"https://example.com", "https://example.com", "example.com"},
		{" https://user:pw@example.com/a ", "https://example.com/a", "example.com"},
		{"https://[::1]:443/a", "https://[::1]/a", "::1"},
	} {
		norm, host, ok := normalizeWebURL(tc.in)
		if !ok || norm != tc.norm || host != tc.host {
			t.Errorf("%q: %q %q %v, want %q %q", tc.in, norm, host, ok, tc.norm, tc.host)
		}
	}
	for _, in := range []string{"ftp://example.com/a", "javascript:alert(1)", "not a url", "", "http://%zz", "https:///path", "http:foo",
		"https://example.com/" + strings.Repeat("a", maxWebURLLen)} {
		if norm, _, ok := normalizeWebURL(in); ok {
			t.Errorf("%q accepted as %q", in, norm)
		}
	}
}

func fetch(url string, subagent bool) WebCall {
	return WebCall{Tool: "WebFetch", URL: url, Subagent: subagent}
}

func TestTurnWeb(t *testing.T) {
	src := func(url string, helpful int32) planTurnSource {
		return planTurnSource{URL: url, Title: "T " + url, Helpful: helpful, UsedFor: "for " + url}
	}
	for _, tc := range []struct {
		name    string
		sources []planTurnSource
		calls   []WebCall
		want    *aiv1.TurnWeb
	}{
		{"nothing", nil, nil, nil},
		{"listed and opened by web", []planTurnSource{src("https://a.dev/x", 3)}, []WebCall{fetch("https://a.dev/x", true)},
			&aiv1.TurnWeb{Sources: []aiv1.WebSource{{URL: "https://a.dev/x", Title: "T https://a.dev/x", Host: "a.dev", Helpful: 3,
				UsedFor: "for https://a.dev/x", Opened: true, By: "web"}}}},
		{"listed only", []planTurnSource{src("https://a.dev/x", 1)}, nil,
			&aiv1.TurnWeb{Sources: []aiv1.WebSource{{URL: "https://a.dev/x", Title: "T https://a.dev/x", Host: "a.dev", Helpful: 1,
				UsedFor: "for https://a.dev/x"}}}},
		{"opened only", nil, []WebCall{fetch("https://A.dev/y/", true)},
			&aiv1.TurnWeb{Sources: []aiv1.WebSource{{URL: "https://a.dev/y", Title: "a.dev", Host: "a.dev", Opened: true, By: "web"}}}},
		{"failed fetch", []planTurnSource{src("https://a.dev/x", 2)}, []WebCall{{Tool: "WebFetch", URL: "https://a.dev/x", Failed: true},
			{Tool: "WebFetch", URL: "https://b.dev", Failed: true, Subagent: true}},
			&aiv1.TurnWeb{Sources: []aiv1.WebSource{{URL: "https://a.dev/x", Title: "T https://a.dev/x", Host: "a.dev", Helpful: 2,
				UsedFor: "for https://a.dev/x"}}}},
		{"planner's own fetch", []planTurnSource{src("https://a.dev/x", 2)}, []WebCall{fetch("https://a.dev/x", false)},
			&aiv1.TurnWeb{Sources: []aiv1.WebSource{{URL: "https://a.dev/x", Title: "T https://a.dev/x", Host: "a.dev", Helpful: 2,
				UsedFor: "for https://a.dev/x", Opened: true, By: "planner"}}}},
		{"fetched by both: web wins", nil, []WebCall{fetch("https://a.dev", false), fetch("https://a.dev/", true), fetch("https://a.dev", false)},
			&aiv1.TurnWeb{Sources: []aiv1.WebSource{{URL: "https://a.dev", Title: "a.dev", Host: "a.dev", Opened: true, By: "web"}}}},
		{"duplicate with another fragment", []planTurnSource{{URL: "https://a.dev/x#one", Helpful: 1, UsedFor: "first"},
			{URL: "https://a.dev/x#two", Title: "X", Helpful: 3, UsedFor: "second"}}, nil,
			&aiv1.TurnWeb{Sources: []aiv1.WebSource{{URL: "https://a.dev/x", Title: "X", Host: "a.dev", Helpful: 3, UsedFor: "first"}}}},
		{"rating order, clamped, non-http dropped", []planTurnSource{src("https://a.dev/1", 0), src("ftp://a.dev/f", 3), src("https://a.dev/3", 9)},
			[]WebCall{fetch("https://z.dev", true), fetch("javascript:x", false)},
			&aiv1.TurnWeb{Sources: []aiv1.WebSource{
				{URL: "https://a.dev/3", Title: "T https://a.dev/3", Host: "a.dev", Helpful: 3, UsedFor: "for https://a.dev/3"},
				{URL: "https://a.dev/1", Title: "T https://a.dev/1", Host: "a.dev", Helpful: 1, UsedFor: "for https://a.dev/1"},
				{URL: "https://z.dev", Title: "z.dev", Host: "z.dev", Opened: true, By: "web"}}}},
		{"duplicate searches", nil, []WebCall{{Tool: "WebSearch", Query: "go vet"}, {Tool: "WebSearch", Query: " "},
			{Tool: "WebSearch", Query: "go vet", Subagent: true}, {Tool: "WebSearch", Query: "gofmt"}},
			&aiv1.TurnWeb{Searches: []string{"go vet", "gofmt"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := turnWeb(tc.sources, tc.calls); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %+v\nwant %+v", got, tc.want)
			}
		})
	}
}

func TestTurnWebLimits(t *testing.T) {
	var sources []planTurnSource
	var calls []WebCall
	for i := range 40 {
		sources = append(sources, planTurnSource{URL: fmt.Sprintf("https://a.dev/%d", i), Helpful: 1})
		calls = append(calls, WebCall{Tool: "WebSearch", Query: fmt.Sprintf("q%d", i)})
	}
	sources = append(sources, planTurnSource{URL: "https://b.dev", Title: strings.Repeat("t", 500) + "<!-- x",
		Helpful: 3, UsedFor: "  " + strings.Repeat("u", 500)})
	calls = append(calls, fetch("https://c.dev", true))
	w := turnWeb(sources, calls)
	if len(w.Sources) != maxTurnSources || len(w.Searches) != maxTurnSearches || w.Searches[9] != "q9" {
		t.Fatalf("%d sources, searches %v", len(w.Sources), w.Searches)
	}
	b := w.Sources[0] // the 3 goes first; the opened-only page falls off the end
	if b.URL != "https://b.dev" || len([]rune(b.Title)) != maxWebTitleLen || len([]rune(b.UsedFor)) != maxWebUsedFor ||
		!strings.HasPrefix(b.UsedFor, "u") || w.Sources[29].URL != "https://a.dev/28" {
		t.Fatalf("first %+v, last %+v", b, w.Sources[29])
	}
	if in := turnWeb([]planTurnSource{{URL: "https://b.dev", Title: "a <!-- b", Helpful: 1}}, nil); in.Sources[0].Title != "a &lt;!-- b" {
		t.Fatalf("title not inert: %q", in.Sources[0].Title)
	}
}

func TestFoldWebSources(t *testing.T) {
	t1, t2 := metav1.NewTime(time.Unix(100, 0)), metav1.NewTime(time.Unix(200, 0))
	if in := []aiv1.PlanWebSource{{URL: "u"}}; &foldWebSources(in, nil, t1)[0] != &in[0] ||
		&foldWebSources(in, &aiv1.TurnWeb{Searches: []string{"q"}}, t1)[0] != &in[0] {
		t.Fatal("a turn without sources changed the list")
	}
	list := foldWebSources(nil, &aiv1.TurnWeb{Sources: []aiv1.WebSource{
		{URL: "https://a.dev", Title: "A", Host: "a.dev", Helpful: 2, UsedFor: "draft"},
		{URL: "https://b.dev", Title: "b.dev", Host: "b.dev"},
	}}, t1)
	list = foldWebSources(list, &aiv1.TurnWeb{Sources: []aiv1.WebSource{
		{URL: "https://b.dev", Title: "B", Host: "b.dev", Helpful: 3, UsedFor: "decision"},
		{URL: "https://a.dev", Title: "a.dev", Host: "a.dev", Opened: true},
	}}, t2)
	want := []aiv1.PlanWebSource{
		{URL: "https://b.dev", Title: "B", Host: "b.dev", Score: 3, Turns: 2, Best: 3, LastAt: t2, UsedFor: "decision"},
		{URL: "https://a.dev", Title: "A", Host: "a.dev", Score: 2, Turns: 2, Best: 2, LastAt: t2, UsedFor: "draft"},
	}
	if !reflect.DeepEqual(list, want) {
		t.Fatalf("got %+v\nwant %+v", list, want)
	}
	// Ties: more turns first, then the latest use.
	tied := foldWebSources([]aiv1.PlanWebSource{
		{URL: "old", Score: 2, Turns: 1, LastAt: t1},
		{URL: "two", Score: 2, Turns: 2, LastAt: t1},
	}, &aiv1.TurnWeb{Sources: []aiv1.WebSource{{URL: "new", Title: "N", Helpful: 2}}}, t2)
	if got := []string{tied[0].URL, tied[1].URL, tied[2].URL}; !slices.Equal(got, []string{"two", "new", "old"}) {
		t.Fatalf("order %v", got)
	}
	// The 50 cap.
	var full []aiv1.PlanWebSource
	for i := range maxPlanSources {
		full = append(full, aiv1.PlanWebSource{URL: fmt.Sprint(i), Score: 1, Turns: 1, LastAt: t1})
	}
	capped := foldWebSources(full, &aiv1.TurnWeb{Sources: []aiv1.WebSource{{URL: "top", Helpful: 3}, {URL: "zero"}}}, t2)
	if len(capped) != maxPlanSources || capped[0].URL != "top" || slices.ContainsFunc(capped, func(s aiv1.PlanWebSource) bool { return s.URL == "zero" }) {
		t.Fatalf("capped: %d, first %q", len(capped), capped[0].URL)
	}
}

// planSourced answers with sources and reports calls as the stream's web calls.
func planSourced(sources []planTurnSource, calls ...WebCall) func(Invocation) (*Result, error) {
	return func(Invocation) (*Result, error) {
		b, _ := json.Marshal(PlanTurn{Reply: "Here.", Sources: sources})
		return &Result{SessionID: "s", CostUSD: 0.1, Structured: b, CallUsage: &CallUsage{WebCalls: calls}}, nil
	}
}

func TestPlanTurnStoresWebSources(t *testing.T) {
	e := newPlanEnv(t,
		planSourced([]planTurnSource{{URL: "https://a.dev/x", Title: "A", Helpful: 3, UsedFor: "the decision"}},
			fetch("https://a.dev/x", true), WebCall{Tool: "WebSearch", Query: "a"}),
		planAnswer("s", "No lookups.", ""),
		planSourced(nil, fetch("https://a.dev/x/", false)))
	p := e.turn(t, 10, "look it up")
	rep := lastReply(t, p, 10)
	if rep.Web == nil || len(rep.Web.Sources) != 1 || !rep.Web.Sources[0].Opened || rep.Web.Sources[0].By != "web" ||
		!slices.Equal(rep.Web.Searches, []string{"a"}) {
		t.Fatalf("web: %+v", rep.Web)
	}
	if ws := p.Status.WebSources; len(ws) != 1 || ws[0].Score != 3 || ws[0].Turns != 1 || ws[0].Title != "A" {
		t.Fatalf("webSources: %+v", ws)
	}
	before := p.Status.WebSources
	p = e.turn(t, 11, "and now")
	if rep := lastReply(t, p, 11); rep.Web != nil || !reflect.DeepEqual(p.Status.WebSources, before) {
		t.Fatalf("a turn without web use: web %+v, webSources %+v", rep.Web, p.Status.WebSources)
	}
	p = e.turn(t, 12, "again")
	if ws := p.Status.WebSources; lastReply(t, p, 12).Web.Sources[0].By != "planner" || len(ws) != 1 || ws[0].Turns != 2 || ws[0].Score != 3 || ws[0].Title != "A" {
		t.Fatalf("webSources: %+v", ws)
	}
}

func TestPlanTurnWithoutWebUse(t *testing.T) {
	e := newPlanEnv(t, planAnswer("s", "Hi.", ""))
	p := e.turn(t, 10, "hi")
	if rep := lastReply(t, p, 10); rep.Web != nil || p.Status.WebSources != nil {
		t.Fatalf("web %+v, webSources %+v", rep.Web, p.Status.WebSources)
	}
}

// A failed turn stores no sources, even when the stream showed web calls.
func TestPlanFailedTurnStoresNoWebSources(t *testing.T) {
	e := newPlanEnv(t, func(Invocation) (*Result, error) {
		return &Result{SessionID: "s", Text: "half", CallUsage: &CallUsage{WebCalls: []WebCall{fetch("https://a.dev", true)}}},
			errors.New("claude exited with status 1")
	})
	p := e.turn(t, 10, "look it up")
	if rep := lastReply(t, p, 10); rep.Error == "" || rep.Web != nil || p.Status.WebSources != nil {
		t.Fatalf("reply %+v, webSources %+v", rep, p.Status.WebSources)
	}
}

// An interrupted turn stores no sources, even when the engine still answered.
func TestPlanInterruptedTurnStoresNoWebSources(t *testing.T) {
	e := newPlanEnv(t, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.run.wake = e.run.watchObject(ctx, &aiv1.AgentPlanList{}, "shop-plan-1")
	e.engine.answers[0] = func(inv Invocation) (*Result, error) {
		e.engine.mu.Lock()
		turnCtx := e.engine.ctxs[len(e.engine.ctxs)-1]
		e.engine.mu.Unlock()
		e.post(t, chatMsg(11, "interrupt", "stop", "alice"))
		<-turnCtx.Done()
		return planSourced([]planTurnSource{{URL: "https://a.dev", Helpful: 3}}, fetch("https://a.dev", true))(inv)
	}
	e.post(t, chatMsg(10, "message", "look it up", "alice"))
	if _, err := e.run.tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	p := e.plan(t)
	if rep, _ := replyFor(p, 10); rep.Error != "interrupted" || rep.Web != nil || p.Status.WebSources != nil {
		t.Fatalf("reply %+v, webSources %+v", rep, p.Status.WebSources)
	}
}
