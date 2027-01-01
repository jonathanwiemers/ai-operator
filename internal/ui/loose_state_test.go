package ui

import (
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// ask is an open question of the Queue task about issue iid.
func ask(iid int64, answerAt *metav1.Time) aiv1.Prompt {
	return aiv1.Prompt{ID: "Q1", State: aiv1.PromptOpen, AnswerAt: answerAt, Source: aiv1.PromptSource{Kind: aiv1.PromptRevisit, IssueIID: iid}}
}

func TestLooseSection(t *testing.T) {
	const pending, active, merged, left = aiv1.AutopilotItemPending, aiv1.AutopilotItemActive, aiv1.AutopilotItemMerged, aiv1.AutopilotItemLeft
	over := &aiv1.ProblemStatus{IssueIID: 12, HandedOverAt: ptrAgo(time.Minute)}
	leftBy := &aiv1.ProblemStatus{IssueIID: 12, HandedOverAt: ptrAgo(time.Minute), LeftByOwner: true}
	inWork := &aiv1.ProblemStatus{IssueIID: 12}
	waiting, timed := ask(12, nil), ask(12, ptrAgo(-time.Hour))
	lapsed, closed := ask(12, ptrAgo(time.Hour)), ask(12, nil)
	lapsed.AnswerLapsed, closed.State = true, aiv1.PromptAnswered
	fixed := *over
	fixed.Kind = "fixed"
	for name, tc := range map[string]struct {
		state   aiv1.AutopilotItemState
		held    bool
		problem *aiv1.ProblemStatus
		prompts []aiv1.Prompt
		want    LooseSection
		needs   int
	}{
		"pending":                      {state: pending, want: LooseSectionNext},
		"active":                       {state: active, want: LooseSectionWorking},
		"merged":                       {state: merged, want: LooseSectionFinished},
		"left":                         {state: left, want: LooseSectionFinished},
		"handed over":                  {state: active, held: true, problem: over, want: LooseSectionNeedsYou, needs: 1},
		"handed over without a hold":   {state: active, problem: over, want: LooseSectionNeedsYou, needs: 1},
		"handed over while pending":    {state: pending, problem: over, want: LooseSectionNeedsYou, needs: 1},
		"handed over, then fixed":      {state: active, held: true, problem: &fixed, want: LooseSectionWorking},
		"left by an owner":             {state: active, held: true, problem: leftBy, want: LooseSectionNeedsYou},
		"in work":                      {state: active, held: true, problem: inWork, want: LooseSectionOnIt},
		"held, not recorded yet":       {state: active, held: true, want: LooseSectionOnIt},
		"merged with an old problem":   {state: merged, problem: over, want: LooseSectionFinished},
		"left with an old problem":     {state: left, problem: inWork, want: LooseSectionFinished},
		"merged with a question":       {state: merged, prompts: []aiv1.Prompt{waiting}, want: LooseSectionFinished},
		"question, active":             {state: active, prompts: []aiv1.Prompt{waiting}, want: LooseSectionNeedsYou, needs: 1},
		"question, pending":            {state: pending, prompts: []aiv1.Prompt{waiting}, want: LooseSectionNeedsYou, needs: 1},
		"timed question":               {state: active, prompts: []aiv1.Prompt{timed}, want: LooseSectionOnIt},
		"timed question, pending":      {state: pending, prompts: []aiv1.Prompt{timed}, want: LooseSectionOnIt},
		"a timed and a waiting one":    {state: active, prompts: []aiv1.Prompt{waiting, timed}, want: LooseSectionNeedsYou, needs: 1},
		"lapsed question":              {state: active, prompts: []aiv1.Prompt{lapsed}, want: LooseSectionNeedsYou, needs: 1},
		"answered question":            {state: active, prompts: []aiv1.Prompt{closed}, want: LooseSectionWorking},
		"question of a problem":        {state: active, held: true, problem: inWork, prompts: []aiv1.Prompt{waiting}, want: LooseSectionOnIt},
		"question and handed over":     {state: active, held: true, problem: over, prompts: []aiv1.Prompt{waiting}, want: LooseSectionNeedsYou, needs: 1},
		"question about another issue": {state: active, prompts: []aiv1.Prompt{ask(13, ptrAgo(-time.Hour))}, want: LooseSectionWorking},
		"question about the queue":     {state: active, prompts: []aiv1.Prompt{ask(0, nil)}, want: LooseSectionWorking, needs: 1},
	} {
		t.Run(name, func(t *testing.T) {
			it := aiv1.AutopilotItem{IID: 12, State: tc.state}
			if tc.held {
				it.Hold = &aiv1.ItemHold{Kind: aiv1.PauseCIRed, Reason: "CI is red", Since: ago(time.Hour)}
			}
			if tc.problem == &fixed {
				it.Hold.OnItsWaySince = ptrAgo(0)
			}
			qt := &aiv1.AgentTask{Spec: aiv1.AgentTaskSpec{Type: aiv1.TaskTypeQueue}, Status: aiv1.AgentTaskStatus{Prompts: tc.prompts,
				Autopilot: &aiv1.AutopilotStatus{Phase: aiv1.AutopilotRunning, Items: []aiv1.AutopilotItem{it}}}}
			if tc.problem != nil {
				qt.Status.Problems = []aiv1.ProblemStatus{*tc.problem}
			}
			s := looseStateOf(qt, nil, time.Now())
			if got := s.section(12); got != tc.want {
				t.Errorf("section %q, want %q", got, tc.want)
			}
			if got := s.needsYou(nil); got != tc.needs {
				t.Errorf("needs you %d, want %d", got, tc.needs)
			}
			pilot := &aiv1.AgentTask{Status: aiv1.AgentTaskStatus{Pilot: &aiv1.PilotStatus{Proposals: []aiv1.PilotProposal{{ID: 1}, {ID: 2}}}}}
			if got := s.needsYou(pilot); got != tc.needs+2 {
				t.Errorf("needs you with two proposals %d, want %d", got, tc.needs+2)
			}
		})
	}
}

func TestLooseDoing(t *testing.T) {
	const url = "https://gitlab.example/pipelines/9"
	now := time.Now()
	early, late, soon, later := ptrAgo(time.Hour), ptrAgo(time.Minute), ptrAgo(-time.Hour), ptrAgo(-2*time.Hour)
	capped := aiv1.AgentProjectStatus{UsageCap: &aiv1.UsageCap{Until: *soon}}
	// run is an implement task with a pending run; pushed is one whose agent has
	// finished, with a pipeline in state ci for commit sha.
	run := func(phase aiv1.TaskPhase, change func(*aiv1.AgentTask)) *aiv1.AgentTask {
		x := &aiv1.AgentTask{Name: "shop-12", Spec: aiv1.AgentTaskSpec{Type: aiv1.TaskTypeImplement, RunRequest: 2},
			Status: aiv1.AgentTaskStatus{Phase: phase, Run: aiv1.RunStatus{ObservedRunRequest: 1, LastActivityTime: early}}}
		if change != nil {
			change(x)
		}
		return x
	}
	started := func(x *aiv1.AgentTask) { x.Status.Run.ActiveRunRequest = 2 }
	pushed := func(sha string, ci aiv1.CIState) *aiv1.AgentTask {
		return &aiv1.AgentTask{Spec: aiv1.AgentTaskSpec{Type: aiv1.TaskTypeImplement}, Status: aiv1.AgentTaskStatus{Phase: aiv1.TaskPhaseIdle,
			CI:  &aiv1.CIStatus{SHA: sha, State: ci, PipelineURL: url},
			Run: aiv1.RunStatus{LastResult: aiv1.RunResultSucceeded, PushedSHA: "abc", PushedAt: late}}}
	}
	for name, tc := range map[string]struct {
		item   aiv1.AutopilotItem
		task   *aiv1.AgentTask
		status aiv1.AgentProjectStatus
		want   LooseDoing
	}{
		"step": {task: run(aiv1.TaskPhaseRunning, func(x *aiv1.AgentTask) {
			started(x)
			x.Status.Run.CurrentStep, x.Status.Run.CurrentStepSince = "9 run implementer", late
		}), want: LooseDoing{Step: "9 run implementer", Since: late, LiveTask: "shop-12"}},
		"step with a pipeline": {task: run(aiv1.TaskPhaseRunning, func(x *aiv1.AgentTask) {
			started(x)
			x.Status.Run.CurrentStep, x.Status.Run.PushedSHA = "fix", "abc"
			x.Status.CI = &aiv1.CIStatus{SHA: "abc", State: aiv1.CIStateFixing, PipelineURL: url}
		}), want: LooseDoing{Step: "fix", LiveTask: "shop-12", CI: aiv1.CIStateFixing, PipelineURL: url}},
		"started without a step": {task: run(aiv1.TaskPhaseRunning, started), want: LooseDoing{Step: "Starting", Since: early, LiveTask: "shop-12"}},
		"pod starts":             {task: run(aiv1.TaskPhaseRunning, nil), want: LooseDoing{Step: "Starting", LiveTask: "shop-12"}},
		"started before the cap": {task: run(aiv1.TaskPhaseRunning, started), status: capped, want: LooseDoing{Step: "Starting", Since: early, LiveTask: "shop-12"}},
		"usage cap":              {task: run(aiv1.TaskPhaseWaiting, nil), status: capped, want: LooseDoing{Wait: LooseWaitUsageLimit, Until: soon}},
		"usage cap with a pod":   {task: run(aiv1.TaskPhaseRunning, nil), status: capped, want: LooseDoing{Wait: LooseWaitUsageLimit, Until: soon}},
		"deferred": {task: run(aiv1.TaskPhaseWaiting, func(x *aiv1.AgentTask) { x.Status.Run.DeferredUntil = soon }),
			want: LooseDoing{Wait: LooseWaitUsageLimit, Until: soon}},
		"deferred past the cap": {task: run(aiv1.TaskPhaseWaiting, func(x *aiv1.AgentTask) { x.Status.Run.DeferredUntil = later }), status: capped,
			want: LooseDoing{Wait: LooseWaitUsageLimit, Until: later}},
		"deferral over": {task: run(aiv1.TaskPhaseWaiting, func(x *aiv1.AgentTask) { x.Status.Run.DeferredUntil = late }),
			want: LooseDoing{Wait: LooseWaitOperator}},
		"slot": {task: run(aiv1.TaskPhaseQueued, func(x *aiv1.AgentTask) { x.Status.QueuedAt = late }),
			want: LooseDoing{Wait: LooseWaitSlot, Since: late}},
		"ci":              {task: pushed("abc", aiv1.CIStateRunning), want: LooseDoing{Wait: LooseWaitCI, Since: late, CI: aiv1.CIStateRunning, PipelineURL: url}},
		"ci not followed": {task: pushed("old", aiv1.CIStateSuccess), want: LooseDoing{Wait: LooseWaitCI, Since: late}},
		"merge": {item: aiv1.AutopilotItem{ReadyAt: early}, task: pushed("abc", aiv1.CIStateSuccess),
			want: LooseDoing{Wait: LooseWaitMerge, Since: early, CI: aiv1.CIStateSuccess, PipelineURL: url}},
		"rebase": {item: aiv1.AutopilotItem{RebasedFrom: "abc", RebasedAt: early}, task: pushed("abc", aiv1.CIStateSuccess),
			want: LooseDoing{Wait: LooseWaitMerge, Since: early, CI: aiv1.CIStateSuccess, PipelineURL: url}},
		"review":       {task: pushed("abc", aiv1.CIStateSuccess), want: LooseDoing{Wait: LooseWaitReview, CI: aiv1.CIStateSuccess, PipelineURL: url}},
		"ci given up":  {task: pushed("abc", aiv1.CIStateFailed), want: LooseDoing{Wait: LooseWaitOperator, CI: aiv1.CIStateFailed, PipelineURL: url}},
		"no task yet":  {want: LooseDoing{Wait: LooseWaitOperator}},
		"no run asked": {task: &aiv1.AgentTask{}, want: LooseDoing{Wait: LooseWaitOperator}},
	} {
		t.Run(name, func(t *testing.T) {
			got := looseDoing(&aiv1.AgentProject{Status: tc.status}, tc.item, tc.task, now)
			if !got.Since.Equal(tc.want.Since) || !got.Until.Equal(tc.want.Until) {
				t.Errorf("since %v until %v, want %v and %v", got.Since, got.Until, tc.want.Since, tc.want.Until)
			}
			got.Since, got.Until, tc.want.Since, tc.want.Until = nil, nil, nil, nil
			if *got != tc.want {
				t.Errorf("doing %+v, want %+v", *got, tc.want)
			}
		})
	}
}

func TestLooseBlocked(t *testing.T) {
	running := aiv1.AutopilotItem{State: aiv1.AutopilotItemActive}
	held := aiv1.AutopilotItem{State: aiv1.AutopilotItemActive, Hold: &aiv1.ItemHold{Reason: "CI is red"}}
	others := []aiv1.AutopilotItem{{State: aiv1.AutopilotItemPending}, {State: aiv1.AutopilotItemMerged}, {State: aiv1.AutopilotItemLeft}}
	until := ptrAgo(-time.Hour)
	for name, tc := range map[string]struct {
		phase      aiv1.AutopilotPhase
		frozen     bool
		items      []aiv1.AutopilotItem
		until      *metav1.Time
		used, held int32
		by         LooseBlock
		blocked    string
	}{
		"something can start": {items: []aiv1.AutopilotItem{held}, used: 1, held: 1},
		"empty":               {},
		"cap over":            {until: ptrAgo(time.Minute)},
		"paused before all": {phase: aiv1.AutopilotPaused, frozen: true, items: []aiv1.AutopilotItem{held, held}, until: until, used: 2, held: 2,
			by: LooseBlockedPaused, blocked: "Nothing starts while the queue is paused."},
		"frozen before slots": {frozen: true, items: []aiv1.AutopilotItem{running, held}, until: until, used: 2, held: 1,
			by: LooseBlockedFrozen, blocked: "Nothing starts or merges until the default branch is green."},
		"all held": {items: []aiv1.AutopilotItem{held, held}, until: until, used: 2, held: 2,
			by: LooseBlockedSlots, blocked: "Nothing starts until one is solved or dropped."},
		"some held": {items: []aiv1.AutopilotItem{running, held}, used: 2, held: 1,
			by: LooseBlockedSlots, blocked: "The next issue starts when one merges, or a held one is solved or dropped."},
		"none held": {items: []aiv1.AutopilotItem{running, running, running}, used: 3, // maxParallel was lowered
			by: LooseBlockedSlots, blocked: "The next issue starts when one of these is finished."},
		"usage cap": {items: []aiv1.AutopilotItem{running}, until: until, used: 1,
			by: LooseBlockedUsageCap, blocked: "No run starts until the usage window resets."},
	} {
		t.Run(name, func(t *testing.T) {
			ap := &aiv1.AgentProject{}
			if tc.until != nil {
				ap.Status.UsageCap = &aiv1.UsageCap{Until: *tc.until}
			}
			q := LooseQueue{Phase: tc.phase, MaxParallel: 2}
			if tc.frozen {
				q.FrozenAt = ptrAgo(time.Minute)
			}
			q.setSlots(ap, append(tc.items, others...), time.Now())
			if q.SlotsUsed != tc.used || q.SlotsHeld != tc.held || q.BlockedBy != tc.by || q.Blocked != tc.blocked {
				t.Errorf("queue %+v", q)
			}
			if capped := tc.by == LooseBlockedUsageCap; capped != (q.BlockedUntil != nil) || capped && !q.BlockedUntil.Equal(until) {
				t.Errorf("blocked until %v", q.BlockedUntil)
			}
		})
	}
}
