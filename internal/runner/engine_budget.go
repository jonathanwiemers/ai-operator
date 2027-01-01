package runner

import (
	"cmp"
	"fmt"
	"path/filepath"
	"strings"
)

// structuredOutputTool is the tool claude answers a --json-schema call with.
const structuredOutputTool = "StructuredOutput"

// subtypeMaxBudget ends a claude call that went over --max-budget-usd.
const subtypeMaxBudget = "error_max_budget_usd"

// budgetAnswer makes res, the result line just read, the answer claude had
// accepted before it ended the call for its budget: claude checks the budget
// after the StructuredOutput call and then leaves the answer out, though it is
// complete and paid for. Every other result stays as it is.
func (t *turnReader) budgetAnswer(res *Result) {
	in := t.accepted
	t.accepted = nil
	if in == nil || res.Structured != nil || res.Subtype != subtypeMaxBudget {
		return
	}
	t.log.Info("agent answered and went over its budget, using the answer", "costUSD", res.CostUSD, "errors", res.Errors)
	res.Structured, res.IsError, res.Subtype, res.Errors = in, false, "success", nil
}

// resultError is the error of a result with is_error: its text, else the
// errors or the subtype claude ended with.
func resultError(bin string, res *Result) error {
	why := strings.TrimSpace(res.Text)
	if why == "" {
		why = strings.Join(res.Errors, "; ")
	}
	return fmt.Errorf("%s reported an error: %s", filepath.Base(bin), tail(cmp.Or(why, res.Subtype, "it gave no reason"), 2000))
}

// parseTurnResult is parseResult of the result line that t has just read, with
// the answer of a turn that went over its budget.
func parseTurnResult(line []byte, t *turnReader) (*Result, error) {
	res, err := parseResult(line)
	if err == nil {
		t.budgetAnswer(res)
	}
	return res, err
}
