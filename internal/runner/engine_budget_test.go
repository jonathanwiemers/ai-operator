package runner

import (
	"errors"
	"strings"
	"testing"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// The lines of a claude call that went over --max-budget-usd with its answer,
// as claude 2.1.352 writes them (plan-20261231-h4aiyn, 2027-01-01).
const (
	answerCallLine = `{"type":"assistant","session_id":"s1","message":{"id":"m1","content":[{"type":"tool_use","id":"t1","name":"StructuredOutput","input":{"status":"done"}}]}}`
	answerOKLine   = `{"type":"user","session_id":"s1","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"Structured output provided successfully"}]}}`
	overBudgetLine = `{"type":"result","subtype":"error_max_budget_usd","is_error":true,"session_id":"s1","errors":["Reached maximum budget ($2.1626)"],"total_cost_usd":2.344,"num_turns":8,"stop_reason":"tool_use"}`
)

func TestClaudeRunUsesAnswerOverBudget(t *testing.T) {
	res, err := runStream(t, answerCallLine, answerOKLine, overBudgetLine)
	if err != nil {
		t.Fatal(err)
	}
	var got struct{ Status string }
	if err := res.Decode(&got); err != nil || got.Status != "done" {
		t.Fatalf("Decode = %+v, %v; want the accepted answer", got, err)
	}
	if res.CostUSD != 2.344 || res.IsError || res.SessionID != "s1" {
		t.Errorf("result %+v, want the whole cost and no error", res)
	}
}

func TestClaudeRunOverBudgetWithoutAcceptedAnswer(t *testing.T) {
	refused := strings.Replace(answerOKLine, `"type":"tool_result",`, `"type":"tool_result","is_error":true,`, 1)
	sub := func(line string) string {
		return strings.Replace(line, `"session_id":"s1",`, `"session_id":"s1","parent_tool_use_id":"task1",`, 1)
	}
	for name, lines := range map[string][]string{
		"no answer":               {overBudgetLine},
		"answer without a result": {answerCallLine, overBudgetLine},
		"answer refused":          {answerCallLine, refused, overBudgetLine},
		"a subagent's answer":     {sub(answerCallLine), sub(answerOKLine), overBudgetLine},
		"answer of a turn before": {answerCallLine, answerOKLine, laterLine, overBudgetLine},
	} {
		t.Run(name, func(t *testing.T) {
			res, err := runStream(t, lines...)
			if err == nil || !strings.Contains(err.Error(), "Reached maximum budget ($2.1626)") {
				t.Fatalf("err = %v, want claude's reason", err)
			}
			if _, limited := asUsageLimit(classifyLimit(aiv1.EngineClaude, err, res)); limited {
				t.Error("the call's own budget is taken for a usage limit")
			}
		})
	}
}

// Only the budget ends a call after its answer: any other error fails it.
func TestClaudeRunFailsOnOtherErrorAfterAcceptedAnswer(t *testing.T) {
	_, err := runStream(t, answerCallLine, answerOKLine, `{"type":"result","subtype":"error_during_execution","is_error":true,"session_id":"s1"}`)
	if err == nil || !strings.HasSuffix(err.Error(), "reported an error: error_during_execution") {
		t.Fatalf("err = %v, want the subtype as the reason", err)
	}
}

func TestPlanTurnOverBudgetWithoutAnswer(t *testing.T) {
	over := func(Invocation) (*Result, error) {
		return &Result{SessionID: "s", CostUSD: 0.4, Subtype: subtypeMaxBudget, IsError: true, Structured: []byte("null")},
			errors.New("claude reported an error: Reached maximum budget ($0.30)")
	}
	e := newPlanEnv(t, over, over)
	e.run.MaxBudgetUSD = "0.3"
	if rep := lastReply(t, e.turn(t, 10, "one"), 10); rep.Error != "this turn reached the plan's budget of $0.30" || rep.Text != "" {
		t.Errorf("reply %+v, want the plan's budget as the reason and no text", rep)
	}

	e.run.MaxBudgetUSD = "5"
	e.project.Spec.Agents.Spec.MaxBudgetUSD = "0.3"
	if rep := lastReply(t, e.turn(t, 11, "two"), 11); rep.Error != "this turn reached the spec agent's budget of $0.30 per call" {
		t.Errorf("reply %+v, want the role's budget as the reason", rep)
	}
}
