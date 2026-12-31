package history

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-logr/logr"
	"github.com/go-logr/logr/testr"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/clock"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
	"github.com/jonathanwiemers/ai-operator/internal/pricing"
	"github.com/jonathanwiemers/ai-operator/internal/research/store"
	"github.com/jonathanwiemers/ai-operator/internal/research/storetest"
)

var now = time.Date(2026, 11, 2, 14, 0, 0, 0, time.UTC)

func task(rv string, mut func(*aiv1.AgentTask)) *aiv1.AgentTask {
	t := &aiv1.AgentTask{
		Name: "orbit-148", Namespace: "agents", UID: "u1", ResourceVersion: rv,
		Spec: aiv1.AgentTaskSpec{ProjectRef: "orbit", RunRequest: 3,
			Issue: &aiv1.IssueRef{IID: 148}, Milestone: &aiv1.MilestoneRef{IID: 20}},
	}
	if mut != nil {
		mut(t)
	}
	return t
}

func kinds(es []store.Event) []string {
	var ks []string
	for _, e := range es {
		ks = append(ks, e.Kind+" "+e.Key)
	}
	return ks
}

func TestDifferTransitions(t *testing.T) {
	cases := []struct {
		name     string
		old, cur func(*aiv1.AgentTask)
		want     []string
	}{
		{"nothing changed", nil, nil, nil},
		{"run starts", nil, func(t *aiv1.AgentTask) { t.Status.Phase = aiv1.TaskPhaseRunning },
			[]string{"run.started task/u1/run/3/start"}},
		{"push", nil, func(t *aiv1.AgentTask) { t.Status.Run.PushedSHA = "abcdef0123" },
			[]string{"push task/u1/push/abcdef0123"}},
		{"ci red", nil, func(t *aiv1.AgentTask) {
			t.Status.CI = &aiv1.CIStatus{State: aiv1.CIStateFailed, PipelineID: 8841, FailedJobs: []string{"test:race"}}
		}, []string{"ci task/u1/ci/8841/Failed"}},
		{"ci running is only a start", nil, func(t *aiv1.AgentTask) {
			t.Status.CI = &aiv1.CIStatus{SHA: "abc", State: aiv1.CIStateRunning, PipelineID: 1}
		}, []string{"ci.started task/u1/ci/abc/1/started"}},
		{"review", nil, func(t *aiv1.AgentTask) {
			t.Status.Run.ReviewedSHA, t.Status.Run.BlockingFindings = "beef", 1
		}, []string{"review task/u1/review/beef"}},
		{"question", nil, func(t *aiv1.AgentTask) {
			t.Status.Run.RunCount, t.Status.Run.LastResult = 1, aiv1.RunResultNeedsInput
		}, []string{"run.finished task/u1/run/1", "needs task/u1/needs/run/1"}},
		{"merged", func(t *aiv1.AgentTask) {
			t.Status.Autopilot = &aiv1.AutopilotStatus{Phase: aiv1.AutopilotRunning,
				Items: []aiv1.AutopilotItem{{IID: 142, State: aiv1.AutopilotItemActive}}}
		}, func(t *aiv1.AgentTask) {
			t.Status.Autopilot = &aiv1.AutopilotStatus{Phase: aiv1.AutopilotRunning,
				Items: []aiv1.AutopilotItem{{IID: 142, State: aiv1.AutopilotItemMerged, MergeRequestIID: 209}}}
		}, []string{"merged task/u1/merged/142"}},
		{"autopilot pauses", func(t *aiv1.AgentTask) {
			t.Status.Autopilot = &aiv1.AutopilotStatus{Phase: aiv1.AutopilotRunning}
		}, func(t *aiv1.AgentTask) {
			t.Status.Autopilot = &aiv1.AutopilotStatus{Phase: aiv1.AutopilotPaused, PausedReason: "CI"}
		}, []string{"autopilot task/u1/autopilot/Paused/2", "autopilot.paused task/u1/autopilot.paused/rv2/"}},
		{"proposal posted, then accepted", func(t *aiv1.AgentTask) {
			t.Status.Pilot = &aiv1.PilotStatus{Proposals: []aiv1.PilotProposal{{ID: 3}}}
		}, func(t *aiv1.AgentTask) {
			t.Status.Pilot = &aiv1.PilotStatus{Proposals: []aiv1.PilotProposal{{ID: 4}},
				Accepted: []aiv1.PilotProposal{{ID: 3, AcceptedBy: "jw"}}}
		}, []string{"proposal task/u1/proposal/4/posted", "proposal task/u1/proposal/3/accepted"}},
		{"prompt posted", nil, func(t *aiv1.AgentTask) {
			t.Status.Prompts = []aiv1.Prompt{{ID: "Q1", State: aiv1.PromptOpen, Question: "Fix?"}}
		}, []string{"prompt.posted task/u1/prompt/Q1/open"}},
		{"prompt answered", func(t *aiv1.AgentTask) {
			t.Status.Prompts = []aiv1.Prompt{{ID: "Q1", State: aiv1.PromptOpen}}
		}, func(t *aiv1.AgentTask) {
			t.Status.Prompts = []aiv1.Prompt{{ID: "Q1", State: aiv1.PromptAnswered,
				Options: []aiv1.PromptOption{{ID: "A", Label: "Yes"}},
				Answer:  &aiv1.PromptAnswer{OptionID: "A", By: "jw", Via: "desk"}}}
		}, []string{"prompt.answered task/u1/prompt/Q1/answered"}},
		{"prompt superseded", func(t *aiv1.AgentTask) {
			t.Status.Prompts = []aiv1.Prompt{{ID: "Q1", State: aiv1.PromptOpen}}
		}, func(t *aiv1.AgentTask) {
			t.Status.Prompts = []aiv1.Prompt{{ID: "Q1", State: aiv1.PromptSuperseded}}
		}, []string{"prompt.closed task/u1/prompt/Q1/superseded"}},
		{"prompt expired", func(t *aiv1.AgentTask) {
			t.Status.Prompts = []aiv1.Prompt{{ID: "Q1", State: aiv1.PromptOpen}}
		}, func(t *aiv1.AgentTask) {
			t.Status.Prompts = []aiv1.Prompt{{ID: "Q1", State: aiv1.PromptExpired}}
		}, []string{"prompt.closed task/u1/prompt/Q1/expired"}},
		{"prompt dropped from the list", func(t *aiv1.AgentTask) {
			t.Status.Prompts = []aiv1.Prompt{{ID: "Q1", State: aiv1.PromptOpen}}
		}, func(t *aiv1.AgentTask) {
			t.Status.Prompts = []aiv1.Prompt{{ID: "Q2", State: aiv1.PromptOpen}}
		}, []string{"prompt.posted task/u1/prompt/Q2/open"}},
		{"prompt unchanged", func(t *aiv1.AgentTask) {
			t.Status.Prompts = []aiv1.Prompt{{ID: "Q1", State: aiv1.PromptAnswered}}
		}, func(t *aiv1.AgentTask) {
			t.Status.Prompts = []aiv1.Prompt{{ID: "Q1", State: aiv1.PromptAnswered}}
			t.Status.Phase = aiv1.TaskPhaseIdle
		}, nil},
		{"write failure new", nil, func(t *aiv1.AgentTask) {
			t.Status.WriteFailures = []aiv1.WriteFailure{{Source: "runner/x", Error: "bad", Key: "k1", Count: 1}}
		}, []string{"pilot.writeFailed task/u1/writefail/k1/1"}},
		{"write failure unchanged", func(t *aiv1.AgentTask) {
			t.Status.WriteFailures = []aiv1.WriteFailure{{Source: "runner/x", Error: "bad", Key: "k1", Count: 1}}
		}, func(t *aiv1.AgentTask) {
			t.Status.WriteFailures = []aiv1.WriteFailure{{Source: "runner/x", Error: "bad", Key: "k1", Count: 1}}
			t.Status.Phase = aiv1.TaskPhaseIdle
		}, nil},
		{"write failure count bumped", func(t *aiv1.AgentTask) {
			t.Status.WriteFailures = []aiv1.WriteFailure{{Source: "runner/x", Error: "bad", Key: "k1", Count: 1}}
		}, func(t *aiv1.AgentTask) {
			t.Status.WriteFailures = []aiv1.WriteFailure{{Source: "runner/x", Error: "bad", Key: "k1", Count: 2}}
		}, []string{"pilot.writeFailed task/u1/writefail/k1/2"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			old := task("1", c.old)
			cur := task("2", c.cur)
			if c.cur == nil && c.old == nil {
				cur = task("1", nil)
			}
			got := kinds(NewDiffer().Update(old, cur, now))
			if !slices.Equal(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}

func TestDifferTimeoutAnswer(t *testing.T) {
	old := task("1", func(t *aiv1.AgentTask) {
		t.Status.Prompts = []aiv1.Prompt{{ID: "Q1", State: aiv1.PromptOpen}}
	})
	cur := task("2", func(t *aiv1.AgentTask) {
		t.Status.Prompts = []aiv1.Prompt{{ID: "Q1", State: aiv1.PromptAnswered,
			Options: []aiv1.PromptOption{{ID: "A", Label: "Yes"}},
			Answer:  &aiv1.PromptAnswer{OptionID: "A", Via: aiv1.AnsweredViaTimeout, After: &metav1.Duration{Duration: 2 * time.Hour}}}}
	})
	var got store.Event
	for _, e := range NewDiffer().Update(old, cur, now) {
		if e.Kind == KindPromptAnswered {
			got = e
		}
	}
	if got.Kind != KindPromptAnswered || got.Actor != "" || got.Data["via"] != aiv1.AnsweredViaTimeout || got.Data["after"] != "2h0m0s" {
		t.Fatalf("timeout answer event = %+v", got)
	}
	if got.Summary != "Q1 taken by the operator, no owner answered within 2 h: Yes" {
		t.Errorf("summary = %q", got.Summary)
	}
}

func TestDifferCIStarted(t *testing.T) {
	ci := func(sha string, s aiv1.CIState, id int64) *aiv1.CIStatus {
		return &aiv1.CIStatus{SHA: sha, State: s, PipelineID: id}
	}
	cases := []struct {
		name      string
		old, cur  *aiv1.CIStatus
		oldPushed string
		want      []string
	}{
		{"new pending pipeline", nil, ci("aaa", aiv1.CIStatePending, 0), "", []string{"task/u1/ci/aaa/0/started"}},
		{"after None", ci("aaa", aiv1.CIStateNone, 0), ci("aaa", aiv1.CIStateRunning, 7), "", []string{"task/u1/ci/aaa/7/started"}},
		{"pending to running on one pipeline", ci("aaa", aiv1.CIStatePending, 7), ci("aaa", aiv1.CIStateRunning, 7), "", nil},
		{"id reported later", ci("aaa", aiv1.CIStatePending, 0), ci("aaa", aiv1.CIStateRunning, 7), "", nil},
		{"rebase in review: new SHA, no push", ci("aaa", aiv1.CIStateSuccess, 7), ci("bbb", aiv1.CIStatePending, 0), "aaa",
			[]string{"task/u1/ci/bbb/0/started"}},
		{"new SHA while running", ci("aaa", aiv1.CIStateRunning, 7), ci("bbb", aiv1.CIStateRunning, 8), "",
			[]string{"task/u1/ci/bbb/8/started"}},
		{"same SHA, new id after Success", ci("aaa", aiv1.CIStateSuccess, 7), ci("aaa", aiv1.CIStateRunning, 9), "",
			[]string{"task/u1/ci/aaa/9/started"}},
		{"same SHA, new id replacing a known one", ci("aaa", aiv1.CIStateRunning, 7), ci("aaa", aiv1.CIStateRunning, 9), "",
			[]string{"task/u1/ci/aaa/9/started"}},
		{"retry after Fixing", ci("aaa", aiv1.CIStateFixing, 7), ci("aaa", aiv1.CIStateRunning, 7), "", nil},
		{"replayed update", ci("aaa", aiv1.CIStateRunning, 7), ci("aaa", aiv1.CIStateRunning, 7), "", nil},
		{"final state", ci("aaa", aiv1.CIStateRunning, 7), ci("aaa", aiv1.CIStateSuccess, 7), "", nil},
		{"fixing", ci("aaa", aiv1.CIStateRunning, 7), ci("aaa", aiv1.CIStateFixing, 7), "", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			old := task("1", func(t *aiv1.AgentTask) { t.Status.CI, t.Status.Run.PushedSHA = c.old, c.oldPushed })
			cur := task("2", func(t *aiv1.AgentTask) {
				t.Status.CI, t.Status.Run.PushedSHA, t.Status.Run.CIRound = c.cur, c.oldPushed, 2
			})
			var got []string
			for _, e := range NewDiffer().Update(old, cur, now) {
				if e.Kind != KindCIStarted {
					continue
				}
				got = append(got, e.Key)
				if e.Summary != "CI started on #148" || !e.At.Equal(now) ||
					e.Data["sha"] != c.cur.SHA || e.Data["pipelineID"] != c.cur.PipelineID || e.Data["round"] != int32(2) {
					t.Errorf("event = %+v", e)
				}
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}

func TestDifferMergedLines(t *testing.T) {
	merge := func(lines *aiv1.MergedLines) []store.Event {
		old := task("1", func(t *aiv1.AgentTask) {
			t.Status.Autopilot = &aiv1.AutopilotStatus{Phase: aiv1.AutopilotRunning,
				Items: []aiv1.AutopilotItem{{IID: 142, State: aiv1.AutopilotItemActive}}}
		})
		cur := task("2", func(t *aiv1.AgentTask) {
			t.Status.Autopilot = &aiv1.AutopilotStatus{Phase: aiv1.AutopilotRunning,
				Items: []aiv1.AutopilotItem{{IID: 142, State: aiv1.AutopilotItemMerged, MergeRequestIID: 209,
					MergedSHA: "abc", MergedLines: lines}}}
		})
		return NewDiffer().Update(old, cur, now)
	}

	lines := &aiv1.MergedLines{
		Production: aiv1.LineCount{Added: 40, Deleted: 5},
		Tests:      aiv1.LineCount{Added: 60},
		Docs:       aiv1.LineCount{Added: 10},
		Partial:    true,
	}
	es := merge(lines)
	if len(es) != 1 || es[0].Kind != KindMerged || es[0].Key != "task/u1/merged/142" {
		t.Fatalf("events = %v, want one merged event with the unchanged key", kinds(es))
	}
	got, err := json.Marshal(es[0].Data["lines"])
	if err != nil {
		t.Fatal(err)
	}
	want := `{"production":{"added":40,"deleted":5},"tests":{"added":60,"deleted":0},` +
		`"docs":{"added":10,"deleted":0},"generated":{"added":0,"deleted":0},"partial":true}`
	if string(got) != want {
		t.Errorf("data.lines = %s, want %s", got, want)
	}
	if es[0].Data["sha"] != "abc" {
		t.Errorf("data.sha = %v, want abc", es[0].Data["sha"])
	}

	es = merge(nil)
	if len(es) != 1 || es[0].Key != "task/u1/merged/142" {
		t.Fatalf("events = %v, want one merged event", kinds(es))
	}
	if _, ok := es[0].Data["lines"]; ok {
		t.Errorf("data = %v, want no lines when they were not counted", es[0].Data)
	}
}

func TestDifferRunDurationAndCost(t *testing.T) {
	d := NewDiffer()
	idle := task("1", func(t *aiv1.AgentTask) { t.Status.Run.CostUSD = "1.50" })
	running := task("2", func(t *aiv1.AgentTask) {
		t.Status.Phase, t.Status.Run.CostUSD = aiv1.TaskPhaseRunning, "1.50"
	})
	done := task("3", func(t *aiv1.AgentTask) {
		t.Status.Phase, t.Status.Run.CostUSD = aiv1.TaskPhaseIdle, "2.75"
		t.Status.Run.RunCount, t.Status.Run.LastResult = 1, aiv1.RunResultSucceeded
	})
	d.Update(idle, running, now)
	es := d.Update(running, done, now.Add(90*time.Second))
	if len(es) != 1 {
		t.Fatalf("events = %v", kinds(es))
	}
	e := es[0]
	if e.Data["durationSec"] != int64(90) || e.Data["costUSD"] != "1.2500" || e.IssueIID != 148 || e.MilestoneIID != 20 {
		t.Errorf("run.finished = %+v", e)
	}
	if e.Project != "orbit" || e.Namespace != "agents" || e.Task != "orbit-148" {
		t.Errorf("event names = %+v", e)
	}
}

func TestDifferDelete(t *testing.T) {
	e := NewDiffer().Delete(task("1", nil), now)
	if e.Kind != KindClosed || e.Key != "task/u1/closed" || e.Summary != "#148 closed" {
		t.Errorf("delete = %+v", e)
	}
}

// withCalls gives the task the calls first..last of run 2.
func withCalls(first, last int64) func(*aiv1.AgentTask) {
	return func(t *aiv1.AgentTask) {
		t.Status.Run.MergeRequestIID = 702
		for seq := first; seq <= last; seq++ {
			t.Status.Run.Calls = append(t.Status.Run.Calls, aiv1.AgentCall{Seq: seq, Run: 2,
				At: metav1.NewTime(now.Add(time.Duration(seq) * time.Minute)), Kind: aiv1.CallKindImplement,
				Role: "implement", Engine: aiv1.EngineClaude, Model: "claude-opus-5-5", CostUSD: "0.5000",
				CostSource: aiv1.CostReported, InputTokens: 10, OutputTokens: 20})
		}
		t.Status.Run.LastCallSeq = last
	}
}

func keys(cs []store.Call) []string {
	var ks []string
	for _, c := range cs {
		ks = append(ks, c.Key)
	}
	return ks
}

func TestCallsOfAnUpdate(t *testing.T) {
	old := task("1", withCalls(1, 2))
	cur := task("2", withCalls(1, 5))
	got := calls(old, cur)
	if want := []string{"call/u1/3", "call/u1/4", "call/u1/5"}; !slices.Equal(keys(got), want) {
		t.Fatalf("keys = %v, want %v", keys(got), want)
	}
	c := got[0]
	if c.Namespace != "agents" || c.Project != "orbit" || c.Task != "orbit-148" || c.MilestoneIID != 20 ||
		c.IssueIID != 148 || c.MergeRequestIID != 702 || c.Run != 2 || c.Seq != 3 || !c.At.Equal(now.Add(3*time.Minute)) {
		t.Errorf("call = %+v", c)
	}
	if c.Kind != "implement" || c.Engine != "claude" || c.Model != "claude-opus-5-5" || c.CostUSD == nil ||
		*c.CostUSD != 0.5 || c.CostSource != "reported" || c.InputTokens != 10 || c.OutputTokens != 20 {
		t.Errorf("call = %+v", c)
	}
	// Calls trimmed from the front of the list are not new.
	trimmed := task("3", withCalls(4, 6))
	if got := keys(calls(cur, trimmed)); !slices.Equal(got, []string{"call/u1/6"}) {
		t.Errorf("after trimming: %v, want call/u1/6", got)
	}
	if got := calls(cur, cur); len(got) != 0 {
		t.Errorf("no change: %v", keys(got))
	}
}

func TestCallsOfAnAdd(t *testing.T) {
	got := calls(nil, task("1", withCalls(7, 9)))
	if want := []string{"call/u1/7", "call/u1/8", "call/u1/9"}; !slices.Equal(keys(got), want) {
		t.Errorf("keys = %v, want %v", keys(got), want)
	}
	if got := calls(nil, task("1", nil)); len(got) != 0 {
		t.Errorf("task without calls: %v", keys(got))
	}
}

func TestCallsCostAndDetail(t *testing.T) {
	cur := task("2", func(t *aiv1.AgentTask) {
		t.Spec.Milestone, t.Spec.Issue = nil, nil
		t.Status.Run.Calls = []aiv1.AgentCall{
			{Seq: 1, Kind: aiv1.CallKindPilot, Engine: aiv1.EngineCursor, FallbackFrom: aiv1.EngineClaude, CostSource: aiv1.CostUnknown, CostUSD: "0.0000"},
			{Seq: 2, Kind: aiv1.CallKindPilot, Engine: aiv1.EngineCursor, CostSource: aiv1.CostEstimated, CostUSD: "0.1200"},
			{Seq: 3, Kind: aiv1.CallKindPilot, Engine: aiv1.EngineCursor},
			{Seq: 4, Kind: aiv1.CallKindImplement, Engine: aiv1.EngineClaude, CostSource: aiv1.CostReported, CostUSD: "1.5000",
				Resumed: true, SubagentCalls: 2, ReadGateBlocks: 3, ContextSeries: []int64{100, 200}, SubagentTurns: []int32{1},
				Checkpoint: "usage-limit", CheckpointSHA: "abc123", LinesAdded: 40, LinesDeleted: 2,
				Models: []aiv1.CallModelUsage{{Model: "claude-opus-5-5", OutputTokens: 9, CostUSD: "1.2500"}, {Model: "claude-haiku-5-5"}}},
		}
	})
	got := calls(nil, cur)
	if len(got) != 4 {
		t.Fatalf("calls = %v", keys(got))
	}
	if c := got[0]; c.CostUSD != nil || c.CostSource != "unknown" || c.FallbackFrom != "claude" || c.MilestoneIID != 0 || c.IssueIID != 0 {
		t.Errorf("unknown cost = %+v; want no cost and no IIDs", c)
	}
	if c := got[1]; c.CostUSD == nil || *c.CostUSD != 0.12 || c.CostSource != "estimated" {
		t.Errorf("estimated = %+v", c)
	}
	if c := got[2]; c.CostUSD != nil || c.CostSource != "unknown" {
		t.Errorf("no source = %+v; want unknown", c)
	}
	c := got[3]
	if !c.Resumed || c.SubagentCalls != 2 || c.ReadGateBlocks != 3 || !slices.Equal(c.ContextSeries, []int64{100, 200}) || !slices.Equal(c.SubagentTurns, []int32{1}) ||
		c.Checkpoint != "usage-limit" || c.CheckpointSHA != "abc123" || c.LinesAdded != 40 || c.LinesDeleted != 2 {
		t.Errorf("detail = %+v", c)
	}
	if len(c.Models) != 2 || c.Models[0].Model != "claude-opus-5-5" || c.Models[0].OutputTokens != 9 ||
		c.Models[0].CostUSD == nil || *c.Models[0].CostUSD != 1.25 || c.Models[1].CostUSD != nil {
		t.Errorf("models = %+v", c.Models)
	}
}

// The recorder estimates the cost of unknown calls with tokens from its
// pricing table; calls without tokens or price stay unknown (NULL), and
// reported costs are kept even when the model has a price.
func TestRecorderEstimatesUnknownCosts(t *testing.T) {
	prices, err := pricing.Parse([]byte(`models: {"cursor/auto": {input: 1, output: 10}, "claude-opus-5-5": {input: 100}}`))
	if err != nil {
		t.Fatal(err)
	}
	cur := task("2", func(t *aiv1.AgentTask) {
		t.Status.Run.Calls = []aiv1.AgentCall{
			{Seq: 1, Engine: aiv1.EngineCursor, Model: "auto", CostSource: aiv1.CostUnknown, InputTokens: 200000, OutputTokens: 30000},
			{Seq: 2, Engine: aiv1.EngineCursor, Model: "auto", CostSource: aiv1.CostUnknown},
			{Seq: 3, Engine: aiv1.EngineCursor, Model: "gpt-5", CostSource: aiv1.CostUnknown, InputTokens: 1000},
			{Seq: 4, Engine: aiv1.EngineClaude, Model: "claude-opus-5-5", CostSource: aiv1.CostReported, CostUSD: "1.5000", InputTokens: 1000},
		}
	})
	r := NewRecorder(nil, time.Hour, clock.RealClock{}, testLogger(t))
	r.Pricing = prices
	r.started.Store(true)
	for _, c := range calls(nil, cur) {
		r.RecordCall(c)
	}
	close(r.calls)
	var got []store.Call
	for c := range r.calls {
		got = append(got, c)
	}
	if len(got) != 4 {
		t.Fatalf("calls = %v", keys(got))
	}
	if c := got[0]; c.CostSource != aiv1.CostEstimated || c.CostUSD == nil || *c.CostUSD != 0.5 {
		t.Errorf("cursor call with tokens = %v %v, want estimated 0.5", c.CostSource, c.CostUSD)
	}
	for _, c := range got[1:3] {
		if c.CostSource != aiv1.CostUnknown || c.CostUSD != nil {
			t.Errorf("call %d = %v %v, want unknown without cost", c.Seq, c.CostSource, c.CostUSD)
		}
	}
	if c := got[3]; c.CostSource != aiv1.CostReported || c.CostUSD == nil || *c.CostUSD != 1.5 {
		t.Errorf("claude call = %v %v, want reported 1.5", c.CostSource, c.CostUSD)
	}

	// Without a table nothing is estimated.
	call := StoreCall(cur.Status.Run.Calls[0])
	Estimate(&call, nil)
	if call.CostSource != aiv1.CostUnknown || call.CostUSD != nil {
		t.Errorf("without pricing = %v %v, want unknown", call.CostSource, call.CostUSD)
	}
}

// TestEstimateCursorCalls: the rows the Spend tab reads for cursor calls as
// the runner records them from ACP (#262). Tokens from PromptResponse.usage
// with a price are estimated; a cost from usage_update stays reported; a
// call with only a context series (usage_update without a USD cost) stays
// unknown, with or without a price, never $0.
func TestEstimateCursorCalls(t *testing.T) {
	prices, err := pricing.Parse([]byte(`models: {"cursor/gpt-5": {input: 1.25, output: 10, cacheRead: 0.1}}`))
	if err != nil {
		t.Fatal(err)
	}
	series := []int64{9800, 14250}
	tokens := aiv1.AgentCall{Engine: aiv1.EngineCursor, Model: "gpt-5", CostSource: aiv1.CostUnknown,
		InputTokens: 2100, OutputTokens: 640, CacheReadTokens: 21000, ContextSeries: series}
	reported := tokens
	reported.CostUSD, reported.CostSource = "0.0897", aiv1.CostReported
	seriesOnly := aiv1.AgentCall{Engine: aiv1.EngineCursor, Model: "gpt-5", CostSource: aiv1.CostUnknown, ContextSeries: series}

	c := StoreCall(tokens)
	Estimate(&c, prices)
	// (2100*1.25 + 640*10 + 21000*0.1) / 1e6 = 0.011125
	if c.CostSource != aiv1.CostEstimated || c.CostUSD == nil || *c.CostUSD != 0.0111 || !slices.Equal(c.ContextSeries, series) {
		t.Errorf("cursor call with tokens = %v %v, want estimated 0.0111", c.CostSource, c.CostUSD)
	}
	c = StoreCall(tokens)
	Estimate(&c, nil)
	if c.CostSource != aiv1.CostUnknown || c.CostUSD != nil {
		t.Errorf("cursor call with tokens, no pricing = %v %v, want unknown", c.CostSource, c.CostUSD)
	}
	c = StoreCall(reported)
	Estimate(&c, prices)
	if c.CostSource != aiv1.CostReported || c.CostUSD == nil || *c.CostUSD != 0.0897 {
		t.Errorf("cursor call with a reported cost = %v %v, want reported 0.0897", c.CostSource, c.CostUSD)
	}
	for _, table := range []*pricing.Table{prices, nil} {
		c = StoreCall(seriesOnly)
		Estimate(&c, table)
		if c.CostSource != aiv1.CostUnknown || c.CostUSD != nil || !slices.Equal(c.ContextSeries, series) {
			t.Errorf("cursor call with a context series only = %v %v, want unknown with its series", c.CostSource, c.CostUSD)
		}
	}
}

// Each call is one row: the same update twice, and the calls of the
// existing tasks the recorder writes at its start (after an operator
// restart), add nothing.
func TestCallsAreWrittenOnce(t *testing.T) {
	s := storetest.New(t)
	ctx := t.Context()
	old, cur := task("1", withCalls(1, 2)), task("2", withCalls(1, 5))
	r := NewRecorder(readyDB{s}, time.Hour, clock.RealClock{}, testLogger(t))
	r.started.Store(true)
	for range 2 {
		for _, c := range calls(old, cur) {
			r.RecordCall(c)
		}
	}
	close(r.calls)
	var queued []store.Call
	for c := range r.calls {
		queued = append(queued, c)
	}
	written := func(calls []store.Call) int64 {
		t.Helper()
		n, err := s.InsertCalls(ctx, calls)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if len(queued) != 6 || !queued[0].ExpiresAt.Equal(now.Add(3*time.Minute+time.Hour)) {
		t.Fatalf("queued %d calls, the first expiring at %v; want 6, an hour after the call", len(queued), queued[0].ExpiresAt)
	}
	if n1, n2 := written(queued[:3]), written(queued[3:]); n1 != 3 || n2 != 0 {
		t.Errorf("the update twice wrote %d and %d rows, want 3 and 0", n1, n2)
	}

	// The restarted operator's recorder writes the calls of every task.
	other := task("1", func(t *aiv1.AgentTask) { t.UID = "u2"; withCalls(1, 1)(t) })
	all := append(calls(nil, cur), calls(nil, other)...)
	r.existing = func(context.Context) ([]store.Call, error) { return all, nil }
	r.writeExisting(ctx)
	for i := range all {
		r.prepare(&all[i])
	}
	if n := written(all); n != 0 {
		t.Errorf("%d calls were missing after the start, want all 6 written", n)
	}
	if n := written(calls(nil, task("4", withCalls(6, 6)))); n != 1 {
		t.Errorf("a new call wrote %d rows, want 1", n)
	}
}

type readyDB struct{ s *store.Store }

func (d readyDB) Ready() <-chan struct{} {
	c := make(chan struct{})
	close(c)
	return c
}

func (d readyDB) Store() *store.Store { return d.s }

type fakeGitLab struct {
	gitlab.API
	notes []gitlab.Note
}

func (f fakeGitLab) ListIssueNotes(context.Context, string, int64) ([]gitlab.Note, error) {
	return f.notes, nil
}

func TestWrapGitLabRecordsNotesOnce(t *testing.T) {
	r := NewRecorder(nil, time.Hour, clock.RealClock{}, testLogger(t))
	if _, wrapped := (*Recorder)(nil).WrapGitLab(fakeGitLab{}, Project{}).(*notesAPI); wrapped {
		t.Errorf("nil recorder wrapped the client")
	}
	r.started.Store(true)
	at := now
	api := r.WrapGitLab(fakeGitLab{notes: []gitlab.Note{
		{ID: 1, Body: "/pilot hold merges", Author: gitlab.User{Username: "jw"}, CreatedAt: &at},
		{ID: 2, Body: "changed the label", System: true},
		{ID: 3, Body: "Done.", Author: gitlab.User{Username: "ai-bot"}, CreatedAt: &at},
	}}, Project{Namespace: "agents", Name: "orbit", WebURL: "https://gitlab.com/jo/orbit/", Bot: "ai-bot"})
	for range 2 {
		if _, err := api.ListIssueNotes(t.Context(), "jo/orbit", 138); err != nil {
			t.Fatal(err)
		}
	}
	close(r.queue)
	var got []store.Event
	for e := range r.queue {
		got = append(got, e)
	}
	if len(got) != 2 {
		t.Fatalf("recorded %d events, want 2: %v", len(got), kinds(got))
	}
	if e := got[0]; e.Key != "note/1" || e.IssueIID != 138 || e.Actor != "jw" ||
		e.Data["url"] != "https://gitlab.com/jo/orbit/-/issues/138#note_1" || e.Data["bot"] != nil || !e.ExpiresAt.Equal(at.Add(time.Hour)) {
		t.Errorf("note 1 = %+v", e)
	}
	if got[1].Data["bot"] != true {
		t.Errorf("bot note = %+v", got[1])
	}
}

func TestRecordDropsWhenNotStartedOrFull(t *testing.T) {
	r := NewRecorder(nil, time.Hour, clock.RealClock{}, testLogger(t))
	r.Record(store.Event{Key: "a"})
	r.RecordCall(store.Call{Key: "a"})
	if len(r.queue) != 0 || len(r.calls) != 0 {
		t.Fatal("recorded before start")
	}
	r.started.Store(true)
	for range queueSize + 5 {
		r.Record(store.Event{Key: "a"})
		r.RecordCall(store.Call{Key: "a"})
	}
	if r.dropped.Load() != 5 || r.droppedCalls.Load() != 5 {
		t.Errorf("dropped = %d events, %d calls, want 5 each", r.dropped.Load(), r.droppedCalls.Load())
	}
}

func testLogger(t *testing.T) logr.Logger { return testr.New(t) }

// pausedTask is the spec task with autopilot in phase, paused for kind at
// at (zero: not paused) over issue 88, and resumedBy.
func pausedTask(rv string, phase aiv1.AutopilotPhase, kind aiv1.PauseKind, reason string, at time.Time, by aiv1.PauseResolver) *aiv1.AgentTask {
	return task(rv, func(t *aiv1.AgentTask) {
		ap := &aiv1.AutopilotStatus{Phase: phase, TrackingIssueIID: 7, ResumedBy: by}
		if phase == aiv1.AutopilotPaused {
			ap.PauseKind, ap.PausedReason, ap.PausedFor, ap.PausedAt = kind, reason, 88, &metav1.Time{Time: at}
		}
		t.Status.Autopilot = ap
	})
}

func pauseEvents(es []store.Event) []store.Event {
	var out []store.Event
	for _, e := range es {
		if e.Kind == KindAutopilotPaused || e.Kind == KindAutopilotResumed {
			out = append(out, e)
		}
	}
	return out
}

func TestDifferPauseAndResume(t *testing.T) {
	start := now.Add(-10 * time.Minute)
	key := func(kind string, at time.Time, pk aiv1.PauseKind) string {
		return fmt.Sprintf("%s task/u1/%s/%d/%s", kind, kind, at.Unix(), pk)
	}
	running := pausedTask("1", aiv1.AutopilotRunning, "", "", time.Time{}, "")
	paused := pausedTask("2", aiv1.AutopilotPaused, aiv1.PauseCIRed, "CI of !735 is red", start, "")

	es := pauseEvents(NewDiffer().Update(running, paused, now))
	if got := kinds(es); !slices.Equal(got, []string{key(KindAutopilotPaused, start, aiv1.PauseCIRed)}) {
		t.Fatalf("pause: %v", got)
	}
	if e := es[0]; e.Data["kind"] != "ciRed" || e.Data["reason"] != "CI of !735 is red" || e.Data["item"] != int64(88) ||
		e.MilestoneIID != 20 || e.IssueIID != 7 || !e.At.Equal(start) {
		t.Errorf("paused event %+v", e)
	}

	for _, by := range []aiv1.PauseResolver{aiv1.ResolvedByOperator, aiv1.ResolvedByPilot, aiv1.ResolvedByOwner, aiv1.ResolvedBySelfHealed, ""} {
		resumed := pausedTask("3", aiv1.AutopilotRunning, "", "", time.Time{}, by)
		es := pauseEvents(NewDiffer().Update(paused, resumed, now))
		if got := kinds(es); !slices.Equal(got, []string{key(KindAutopilotResumed, start, aiv1.PauseCIRed)}) {
			t.Fatalf("resume by %q: %v", by, got)
		}
		want := by
		if want == "" {
			want = aiv1.ResolvedByOperator // a missing resolver
		}
		if e := es[0]; e.Data["resolvedBy"] != string(want) || e.Data["pausedSec"] != int64(600) || e.Data["kind"] != "ciRed" ||
			e.Data["item"] != int64(88) || e.MilestoneIID != 20 {
			t.Errorf("resumed by %q: %+v", by, e)
		}
	}
}

// The resumed event says how the pause ended (status.autopilot.resumedVia);
// without one it ended by itself, turning autopilot off is a command.
func TestDifferPauseResumedVia(t *testing.T) {
	start := now.Add(-10 * time.Minute)
	paused := pausedTask("2", aiv1.AutopilotPaused, aiv1.PauseMergeRequest, "after the rebase, the change of !1 is not the one that was reviewed", start, "")
	for _, c := range []struct {
		phase aiv1.AutopilotPhase
		by    aiv1.PauseResolver
		via   aiv1.PauseResumeVia
		want  string
	}{
		{aiv1.AutopilotRunning, aiv1.ResolvedByLaterRun, aiv1.ResumedViaReReview, "reReview"},
		{aiv1.AutopilotRunning, aiv1.ResolvedByLaterRun, aiv1.ResumedViaTakeover, "takeover"},
		{aiv1.AutopilotRunning, aiv1.ResolvedByOperator, aiv1.ResumedViaMergedByHand, "mergedByHand"},
		{aiv1.AutopilotRunning, aiv1.ResolvedByOperator, "", "causeGone"}, // from before resumedVia
		{aiv1.AutopilotOff, "", "", "command"},
	} {
		cur := pausedTask("3", c.phase, "", "", time.Time{}, c.by)
		cur.Status.Autopilot.ResumedVia = c.via
		es := pauseEvents(NewDiffer().Update(paused, cur, now))
		if len(es) != 1 || es[0].Kind != KindAutopilotResumed || es[0].Data["via"] != c.want {
			t.Errorf("%s by %q via %q: %v %+v", c.phase, c.by, c.via, kinds(es), es)
		}
	}
}

func TestDifferPauseKindChange(t *testing.T) {
	start, later := now.Add(-10*time.Minute), now.Add(-time.Minute)
	ci := pausedTask("2", aiv1.AutopilotPaused, aiv1.PauseCIRed, "CI is red", start, "")

	// A reason change with the same kind is the same pause.
	reworded := pausedTask("3", aiv1.AutopilotPaused, aiv1.PauseCIRed, "CI is red on test:race", start, "")
	if es := pauseEvents(NewDiffer().Update(ci, reworded, now)); len(es) != 0 {
		t.Errorf("reason change: %v", kinds(es))
	}

	// Another kind ends the pause (operator) and starts a new one.
	mr := pausedTask("3", aiv1.AutopilotPaused, aiv1.PauseMergeRequest, "!735 has conflicts", later, "")
	es := pauseEvents(NewDiffer().Update(ci, mr, now))
	want := []string{
		fmt.Sprintf("autopilot.resumed task/u1/autopilot.resumed/%d/ciRed", start.Unix()),
		fmt.Sprintf("autopilot.paused task/u1/autopilot.paused/%d/mergeRequest", later.Unix()),
	}
	if got := kinds(es); !slices.Equal(got, want) {
		t.Fatalf("kind change: %v", got)
	}
	if es[0].Data["resolvedBy"] != "operator" || es[0].Data["via"] != "causeGone" || es[1].Data["kind"] != "mergeRequest" {
		t.Errorf("kind change: %+v", es)
	}

	// Replayed (another resource version, same status): the same keys.
	again := pauseEvents(NewDiffer().Update(ci, pausedTask("4", aiv1.AutopilotPaused, aiv1.PauseMergeRequest, "!735 has conflicts", later, ""), now))
	if got := kinds(again); !slices.Equal(got, want) {
		t.Errorf("replay keys: %v", got)
	}
}

func TestDifferPauseEndsWithThePhase(t *testing.T) {
	start := now.Add(-time.Hour)
	paused := pausedTask("2", aiv1.AutopilotPaused, aiv1.PauseStuck, "#88 waits for the skipped #83", start, "")
	for _, c := range []struct {
		phase aiv1.AutopilotPhase
		by    aiv1.PauseResolver
		want  string
	}{
		{aiv1.AutopilotOff, "", "owner"},
		{aiv1.AutopilotDone, "", "operator"},
		{aiv1.AutopilotDone, aiv1.ResolvedByOwner, "owner"}, // endMilestone by an owner
	} {
		es := pauseEvents(NewDiffer().Update(paused, pausedTask("3", c.phase, "", "", time.Time{}, c.by), now))
		if len(es) != 1 || es[0].Kind != KindAutopilotResumed || es[0].Data["resolvedBy"] != c.want || es[0].Data["pausedSec"] != int64(3600) {
			t.Errorf("%s (%q): %v %+v", c.phase, c.by, kinds(es), es)
		}
	}
	// Running stays running: nothing.
	running := pausedTask("1", aiv1.AutopilotRunning, "", "", time.Time{}, aiv1.ResolvedByOwner)
	if es := pauseEvents(NewDiffer().Update(running, pausedTask("2", aiv1.AutopilotRunning, "", "", time.Time{}, aiv1.ResolvedByOwner), now)); len(es) != 0 {
		t.Errorf("running: %v", kinds(es))
	}
}

func TestDifferRetrospectiveOnce(t *testing.T) {
	spec := func(rv string, noteID int64) *aiv1.AgentTask {
		return task(rv, func(t *aiv1.AgentTask) {
			t.Spec.Type, t.Spec.Issue = aiv1.TaskTypeSpec, nil
			t.Status.Autopilot = &aiv1.AutopilotStatus{TrackingIssueIID: 9}
			t.Status.Pilot = &aiv1.PilotStatus{Retrospective: &aiv1.PilotRetrospective{NoteID: noteID,
				FollowUps: []aiv1.PilotFollowUp{{Title: "a"}, {Title: "b"}}}}
		})
	}
	retros := func(es []store.Event) []store.Event {
		return slices.DeleteFunc(es, func(e store.Event) bool { return e.Kind != KindRetrospective })
	}
	d := NewDiffer()
	es := retros(d.Update(spec("1", 0), spec("2", 77), now))
	if got := kinds(es); !slices.Equal(got, []string{"retrospective retro/77"}) {
		t.Fatalf("posted: %v", got)
	}
	if e := es[0]; e.Summary != "Retrospective posted" || e.Data["noteID"] != int64(77) || e.Data["followUps"] != 2 ||
		e.MilestoneIID != 20 || e.IssueIID != 9 {
		t.Errorf("event %+v", e)
	}
	if es := retros(d.Update(spec("2", 77), spec("3", 77), now)); len(es) != 0 {
		t.Errorf("repeated: %v", kinds(es))
	}
	// A recreated spec task gets the same key, so the store keeps one event.
	if es := retros(NewDiffer().Update(spec("1", 0), spec("2", 77), now)); es[0].Key != "retro/77" {
		t.Errorf("key %q", es[0].Key)
	}
	pilot := spec("2", 78)
	pilot.Spec.Type = aiv1.TaskTypeCoordinate
	if es := retros(d.Update(spec("1", 0), pilot, now)); len(es) != 0 {
		t.Errorf("pilot task: %v", kinds(es))
	}
}

// TestDifferCheckpoints: one checkpoint event per new call-less checkpoint,
// none for a re-diff, and the same keys for an add of the task.
func TestDifferCheckpoints(t *testing.T) {
	pushed := now.Add(-time.Minute)
	withCps := func(rv string, cps ...aiv1.RunCheckpoint) *aiv1.AgentTask {
		return task(rv, func(t *aiv1.AgentTask) {
			t.Status.Run.MergeRequestIID = 702
			t.Status.Run.RunCheckpoints = cps
		})
	}
	lost := aiv1.RunCheckpoint{Reason: "pod-lost", SHA: "aaaaaaaaaa", Run: 2, Step: 3, Files: 1, Added: 3,
		At: metav1.Time{Time: pushed}}
	budget := aiv1.RunCheckpoint{Reason: "budget-stop", SHA: "bbbbbbbbbb", Run: 4, Step: 1, Added: 5, Deleted: 2}
	cps := func(es []store.Event) []store.Event {
		return slices.DeleteFunc(es, func(e store.Event) bool { return e.Kind != KindCheckpoint })
	}
	d := NewDiffer()
	es := cps(d.Update(withCps("1"), withCps("2", lost), now))
	if got := kinds(es); !slices.Equal(got, []string{"checkpoint task/u1/checkpoint/2/aaaaaaaaaa"}) {
		t.Fatalf("first checkpoint: %v", got)
	}
	e := es[0]
	if !e.At.Equal(pushed) || e.MilestoneIID != 20 || e.IssueIID != 148 || e.MergeRequestIID != 702 || e.Task != "orbit-148" ||
		e.Summary != "Checkpoint aaaaaaaa (pod-lost) on #148" {
		t.Errorf("event %+v", e)
	}
	if e.Data["reason"] != "pod-lost" || e.Data["sha"] != "aaaaaaaaaa" || e.Data["run"] != int64(2) || e.Data["step"] != int32(3) ||
		e.Data["added"] != int64(3) || e.Data["deleted"] != int64(0) || e.Data["files"] != int32(1) {
		t.Errorf("data %v", e.Data)
	}
	// Re-diffing the same change, or a change that keeps the list, is no event.
	if es := cps(d.Update(withCps("2", lost), withCps("3", lost), now)); len(es) != 0 {
		t.Errorf("unchanged list: %v", kinds(es))
	}
	es = cps(d.Update(withCps("3", lost), withCps("4", lost, budget), now))
	if got := kinds(es); !slices.Equal(got, []string{"checkpoint task/u1/checkpoint/4/bbbbbbbbbb"}) {
		t.Fatalf("second checkpoint: %v", got)
	}
	if !es[0].At.Equal(now) {
		t.Errorf("a checkpoint without a time is at the update: %v", es[0].At)
	}
	// An add (start, resync) yields the same keys, so the store keeps one each.
	if got := kinds(checkpoints(nil, withCps("4", lost, budget), now)); !slices.Equal(got,
		[]string{"checkpoint task/u1/checkpoint/2/aaaaaaaaaa", "checkpoint task/u1/checkpoint/4/bbbbbbbbbb"}) {
		t.Errorf("add: %v", got)
	}
	// The oldest dropped from the list is no event either.
	if es := cps(d.Update(withCps("4", lost, budget), withCps("5", budget), now)); len(es) != 0 {
		t.Errorf("trimmed list: %v", kinds(es))
	}
}

// TestCheckpointEventsAreWrittenOnce: the restarted operator's recorder
// writes the call-less checkpoints of every task, keeping one row each.
func TestCheckpointEventsAreWrittenOnce(t *testing.T) {
	s := storetest.New(t)
	ctx := t.Context()
	cur := task("1", func(t *aiv1.AgentTask) {
		t.Status.Run.RunCheckpoints = []aiv1.RunCheckpoint{{Reason: "pod-lost", SHA: "aaaaaaaaaa", Run: 2, At: metav1.Time{Time: now}}}
	})
	r := NewRecorder(readyDB{s}, time.Hour, clock.RealClock{}, testLogger(t))
	r.existingEvents = func(context.Context) ([]store.Event, error) { return checkpoints(nil, cur, now), nil }
	r.writeExistingEvents(ctx)
	r.writeExistingEvents(ctx)
	es := checkpoints(nil, cur, now)
	r.prepareEvent(&es[0])
	if !es[0].ExpiresAt.Equal(now.Add(time.Hour)) {
		t.Errorf("expires at %v, want an hour after the push", es[0].ExpiresAt)
	}
	if n, err := s.InsertEvents(ctx, es); err != nil || n != 0 {
		t.Errorf("the start wrote the checkpoint once: inserting it again wrote %d (%v), want 0", n, err)
	}
}

func TestStoreCallCarriesTokenBasis(t *testing.T) {
	if c := StoreCall(aiv1.AgentCall{TokenBasis: aiv1.TokenBasisModels}); c.TokenBasis != 1 {
		t.Errorf("TokenBasis %d, want 1", c.TokenBasis)
	}
	if c := StoreCall(aiv1.AgentCall{}); c.TokenBasis != 0 {
		t.Errorf("TokenBasis %d, want 0", c.TokenBasis)
	}
}

func TestStoreCallCarriesCostLevers(t *testing.T) {
	c := StoreCall(aiv1.AgentCall{Arm: "fresh", StepSession: "fresh", BaseContextTokens: 21000,
		ToolResults: map[string]aiv1.ToolResultUsage{"Read": {Calls: 3, Bytes: 9000}, "mcp__gitlab__get_issue": {Calls: 1, Bytes: 40}}})
	if c.Arm != "fresh" || c.StepSession != "fresh" || c.BaseContextTokens != 21000 || len(c.ToolResults) != 2 ||
		c.ToolResults["Read"] != (store.ToolResultUsage{Calls: 3, Bytes: 9000}) || c.ToolResults["mcp__gitlab__get_issue"].Bytes != 40 {
		t.Errorf("cost-lever fields: %+v", c)
	}
	if c := StoreCall(aiv1.AgentCall{}); c.Arm != "" || c.StepSession != "" || c.ToolResults != nil || c.BaseContextTokens != 0 {
		t.Errorf("a call without them: %+v", c)
	}
}

// TestStoreCallUnknownCost: a call without a cost is stored unknown with no
// cost, never as $0, whatever source it names.
func TestStoreCallUnknownCost(t *testing.T) {
	for _, src := range []string{"", aiv1.CostUnknown, aiv1.CostReported} {
		if c := StoreCall(aiv1.AgentCall{CostSource: src}); c.CostUSD != nil || c.CostSource != aiv1.CostUnknown {
			t.Errorf("source %q: cost %v, source %q", src, c.CostUSD, c.CostSource)
		}
	}
	if c := StoreCall(aiv1.AgentCall{CostSource: aiv1.CostReported, CostUSD: "0.0000"}); c.CostUSD == nil || c.CostSource != aiv1.CostReported {
		t.Errorf("a reported $0 stays reported: %+v", c)
	}
}

// releaseTask is a spec task with the release records recs.
func releaseTask(rv string, recs ...aiv1.ReleaseRecord) *aiv1.AgentTask {
	return task(rv, func(t *aiv1.AgentTask) {
		t.Spec.Type, t.Spec.Issue = aiv1.TaskTypeSpec, nil
		t.Status.Autopilot = &aiv1.AutopilotStatus{Phase: aiv1.AutopilotRunning, TrackingIssueIID: 9, Releases: recs}
	})
}

func releaseEvents(es []store.Event) []store.Event {
	return slices.DeleteFunc(es, func(e store.Event) bool {
		return e.Kind != KindReleaseDecided && e.Kind != KindReleaseStarted && e.Kind != KindReleaseEnded
	})
}

// TestDifferReleases: a decision, its start and its end are one event each,
// by record ID; an unchanged list or a replayed update is none.
func TestDifferReleases(t *testing.T) {
	decided, started, restarted := metav1.NewTime(now.Add(-time.Hour)), metav1.NewTime(now.Add(-30*time.Minute)), metav1.NewTime(now.Add(-20*time.Minute))
	ended, dropAt := metav1.NewTime(now.Add(-2*time.Minute)), metav1.NewTime(now.Add(-time.Minute))
	planned := aiv1.ReleaseRecord{ID: 1, By: aiv1.ReleaseByPlanner, Why: "Users see the Desk", AfterIssue: 148,
		State: aiv1.ReleasePlanned, DecidedAt: decided}
	waiting := planned
	waiting.State, waiting.SHA, waiting.Reason = aiv1.ReleaseWaiting, "abc123", "main is not green yet"
	running := waiting
	running.State, running.ReleasedSHA, running.PipelineID, running.PipelineURL = aiv1.ReleaseRunning, "def4567890", 77, "https://gitlab.example/p/77"
	running.Issues, running.MergeRequests, running.Attempts, running.StartedAt = []int64{148}, []int64{900}, 1, &started
	released := running
	released.State, released.Version, released.ReleaseURL, released.Reason, released.EndedAt = aiv1.ReleaseReleased, "2026.11.4", "https://gitlab.example/r/1", "", &ended
	retry := running
	retry.State, retry.Attempts, retry.StartedAt = aiv1.ReleaseRunning, 2, &restarted
	failed := retry
	failed.State, failed.Reason, failed.EndedAt = aiv1.ReleaseFailed, "the release job failed", &ended
	dropped := failed
	dropped.State, dropped.EndedAt = aiv1.ReleaseDropped, &dropAt
	resumed := failed // /agent resume: attempts back to 0, a new start
	resumed.State, resumed.Attempts, resumed.StartedAt, resumed.EndedAt = aiv1.ReleaseRunning, 1, &dropAt, nil
	owner := aiv1.ReleaseRecord{ID: 2, By: aiv1.ReleaseByOwner, Actor: "@alice", Why: "hotfix", State: aiv1.ReleaseAlreadyReleased,
		Version: "2026.11.3", DecidedAt: decided, EndedAt: &ended}
	notNeeded := aiv1.ReleaseRecord{ID: 3, By: aiv1.ReleaseByFinal, Final: true, State: aiv1.ReleaseNotNeeded, DecidedAt: decided, EndedAt: &ended}
	moved := notNeeded // the final release moved to a newer merge, not needed again
	moved.EndedAt = &dropAt
	s := func(at metav1.Time) int64 { return at.Unix() }

	for _, c := range []struct {
		name     string
		old, cur []aiv1.ReleaseRecord
		want     []string
	}{
		{"decided", nil, []aiv1.ReleaseRecord{planned}, []string{"release.decided task/u1/release/1/decided"}},
		{"waiting", []aiv1.ReleaseRecord{planned}, []aiv1.ReleaseRecord{waiting}, nil},
		{"started", []aiv1.ReleaseRecord{waiting}, []aiv1.ReleaseRecord{running},
			[]string{fmt.Sprintf("release.started task/u1/release/1/started/%d", s(started))}},
		{"released", []aiv1.ReleaseRecord{running}, []aiv1.ReleaseRecord{released},
			[]string{fmt.Sprintf("release.ended task/u1/release/1/ended/%d/Released", s(ended))}},
		{"retried", []aiv1.ReleaseRecord{running}, []aiv1.ReleaseRecord{retry},
			[]string{fmt.Sprintf("release.started task/u1/release/1/started/%d", s(restarted))}},
		{"retry after waiting", []aiv1.ReleaseRecord{waiting}, []aiv1.ReleaseRecord{retry},
			[]string{fmt.Sprintf("release.started task/u1/release/1/started/%d", s(restarted))}},
		{"failed", []aiv1.ReleaseRecord{retry}, []aiv1.ReleaseRecord{failed},
			[]string{fmt.Sprintf("release.ended task/u1/release/1/ended/%d/Failed", s(ended))}},
		{"failed then dropped", []aiv1.ReleaseRecord{failed}, []aiv1.ReleaseRecord{dropped},
			[]string{fmt.Sprintf("release.ended task/u1/release/1/ended/%d/Dropped", s(dropAt))}},
		{"resumed after failing", []aiv1.ReleaseRecord{failed}, []aiv1.ReleaseRecord{resumed},
			[]string{fmt.Sprintf("release.started task/u1/release/1/started/%d", s(dropAt))}},
		{"a new record already ended", []aiv1.ReleaseRecord{released}, []aiv1.ReleaseRecord{released, owner},
			[]string{"release.decided task/u1/release/2/decided", fmt.Sprintf("release.ended task/u1/release/2/ended/%d/AlreadyReleased", s(ended))}},
		{"final moved, not needed again", []aiv1.ReleaseRecord{notNeeded}, []aiv1.ReleaseRecord{moved},
			[]string{fmt.Sprintf("release.ended task/u1/release/3/ended/%d/NotNeeded", s(dropAt))}},
		{"unchanged", []aiv1.ReleaseRecord{released, owner}, []aiv1.ReleaseRecord{released, owner}, nil},
		{"trimmed", []aiv1.ReleaseRecord{released, owner}, []aiv1.ReleaseRecord{owner}, nil},
	} {
		es := releaseEvents(NewDiffer().Update(releaseTask("1", c.old...), releaseTask("2", c.cur...), now))
		if got := kinds(es); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
		// A replayed update (another resource version) is no new event.
		if es := releaseEvents(NewDiffer().Update(releaseTask("2", c.cur...), releaseTask("3", c.cur...), now)); len(es) != 0 {
			t.Errorf("%s replayed: %v", c.name, kinds(es))
		}
	}

	es := releaseEvents(NewDiffer().Update(releaseTask("1"), releaseTask("2", planned), now))
	if e := es[0]; e.Data["why"] != "Users see the Desk" || e.Data["by"] != "planner" || e.Data["afterIssue"] != int64(148) ||
		e.Data["state"] != "Planned" || e.IssueIID != 9 || e.MilestoneIID != 20 || !e.At.Equal(decided.Time) ||
		e.Summary != "Release after #148 decided by planner: Users see the Desk" {
		t.Errorf("decided %+v", e)
	}
	es = releaseEvents(NewDiffer().Update(releaseTask("1", waiting), releaseTask("2", running), now))
	if e := es[0]; e.Data["pipelineID"] != int64(77) || e.Data["releasedSHA"] != "def4567890" ||
		!slices.Equal(e.Data["issues"].([]int64), []int64{148}) || e.Data["pipelineURL"] != "https://gitlab.example/p/77" ||
		!e.At.Equal(started.Time) || e.Summary != "Release after #148 started on def45678" {
		t.Errorf("started %+v", e)
	}
	es = releaseEvents(NewDiffer().Update(releaseTask("1", running), releaseTask("2", released), now))
	if e := es[0]; e.Data["state"] != "Released" || e.Data["version"] != "2026.11.4" || e.Data["releaseURL"] != "https://gitlab.example/r/1" ||
		!e.At.Equal(ended.Time) || e.Summary != "Release after #148: Released 2026.11.4" {
		t.Errorf("ended %+v", e)
	}
	es = releaseEvents(NewDiffer().Update(releaseTask("1", retry), releaseTask("2", failed), now))
	if e := es[0]; e.Data["reason"] != "the release job failed" || e.Summary != "Release after #148: Failed, the release job failed" {
		t.Errorf("failed %+v", e)
	}
	final := aiv1.ReleaseRecord{ID: 3, By: aiv1.ReleaseByFinal, Final: true, Why: strings.Repeat("x", 5000), State: aiv1.ReleaseWaiting, DecidedAt: decided}
	es = releaseEvents(NewDiffer().Update(releaseTask("1"), releaseTask("2", final), now))
	if e := es[0]; e.Data["final"] != true || len(e.Data["why"].(string)) > maxText+4 || len(e.Summary) > maxText+4 ||
		!strings.HasPrefix(e.Summary, "Release of the milestone decided by final: ") {
		t.Errorf("final %+v", e)
	}
	es = releaseEvents(NewDiffer().Update(releaseTask("1"), releaseTask("2", owner), now))
	if es[0].Actor != "@alice" {
		t.Errorf("owner actor %+v", es[0])
	}
}

type statsGitLab struct{ fakeGitLab }

func (statsGitLab) Stats() gitlab.Stats { return gitlab.Stats{Requests: 7, GraphQL: 2} }

// The wrapper keeps the request counts of the client visible.
func TestWrapGitLabKeepsStats(t *testing.T) {
	r := NewRecorder(nil, time.Hour, clock.RealClock{}, testLogger(t))
	s, ok := r.WrapGitLab(statsGitLab{}, Project{}).(interface{ Stats() gitlab.Stats })
	if !ok || s.Stats().Requests != 7 {
		t.Fatalf("stats lost: %v", ok)
	}
	if _, ok := r.WrapGitLab(fakeGitLab{}, Project{}).(interface{ Stats() gitlab.Stats }); ok {
		t.Fatal("stats invented")
	}
}

// StoreCall carries the requested model; Estimate prices a model that ran
// without a price of its own as the requested model, and a priced model
// that ran as itself.
func TestRequestedModelStoreAndEstimate(t *testing.T) {
	prices, err := pricing.Parse([]byte(`models: {"cursor/fast": {input: 1, output: 10}, "cursor/fast-2": {input: 2, output: 20}, "cursor/*": {input: 100, output: 100}}`))
	if err != nil {
		t.Fatal(err)
	}
	call := func(model, requested string) store.Call {
		c := StoreCall(aiv1.AgentCall{Engine: aiv1.EngineCursor, Model: model, RequestedModel: requested,
			CostSource: aiv1.CostUnknown, InputTokens: 1e6, OutputTokens: 1e6})
		Estimate(&c, prices)
		return c
	}
	for _, tc := range []struct {
		name, model, requested string
		want                   float64
	}{
		{"unpriced model, priced request", "fast-2025-12", "fast", 11},
		{"priced model", "fast-2", "fast", 22},
		{"neither priced: the engine's wildcard", "slow-1", "slow", 200},
	} {
		c := call(tc.model, tc.requested)
		if c.RequestedModel != tc.requested || c.CostSource != aiv1.CostEstimated || c.CostUSD == nil || *c.CostUSD != tc.want {
			t.Errorf("%s: requested %q, %v %v; want %q, estimated %v", tc.name, c.RequestedModel, c.CostSource, c.CostUSD, tc.requested, tc.want)
		}
	}
}

// A write of a pipeline's jobs is no event of the history.
func TestDifferIgnoresJobs(t *testing.T) {
	status := func(rv string, jobs *aiv1.CIJobs) *aiv1.AgentTask {
		return task(rv, func(t *aiv1.AgentTask) {
			t.Status.CI = &aiv1.CIStatus{SHA: "a", State: aiv1.CIStateFailed, PipelineID: 7, Jobs: jobs,
				Companions: []aiv1.CompanionCI{{Project: "g/c", SHA: "b", State: aiv1.CIStateRunning, PipelineID: 8, Jobs: jobs}}}
			t.Status.Autopilot = &aiv1.AutopilotStatus{Phase: aiv1.AutopilotRunning,
				Releases: []aiv1.ReleaseRecord{{ID: 1, State: aiv1.ReleaseRunning, PipelineID: 9, Jobs: jobs}}}
		})
	}
	old, cur := status("1", nil), status("2", &aiv1.CIJobs{PipelineID: 7, Failed: 1})
	if es := NewDiffer().Update(old, cur, now); len(es) != 0 {
		t.Fatalf("events %+v", es)
	}
	if len(calls(old, cur)) != 0 || len(findings(old, cur)) != 0 {
		t.Fatal("jobs are no call or finding")
	}
}
