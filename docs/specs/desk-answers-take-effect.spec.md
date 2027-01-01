# Desk: an owner's answer always takes effect, or says what is left to do

Status: approved by the owner on 2027-01-01, built, merged and released as 2027.1.5. Changes made during the
work are in the [Steering log](#steering-log).

## Problem

An owner answered in the Desk twice and nothing happened.

**Case 1, an option done by hand.** In `jo.wiemers/Bloop`, #1383 was held. The
owner chose *Run the trial yourself* (Q1), then *Move the trial out of #1383*
(Q2). Both options had only `steps`, so the operator ran nothing.

- The card draws such an option like any other: a button with the option's
  label, in the primary colour when it is recommended. "By hand:" stands below.
- The choice closes the question, and its steps leave *Needs you*.
- The answer counts as an owner's action, so `pilot.escalateAfter` (2 h) starts
  again. Then the problem is handed over as "nothing has moved", and the pilot
  asks once more: Q1 at 23:47, Q2 at 02:29, Q3 at 10:26 UTC.
- Most of Q2's steps were work a tool could do. The pilot can open an issue and
  instruct the agent. It cannot edit an issue's description or make an issue
  wait for another one.
- One step could not be done at all: GitLab has "blocked by" links only on
  Premium, and the group is on Free.

**Case 2, a plan turn that failed.** In plan `plan-20261231-h4aiyn` the owner
answered D1 to D5. The reply was `error: claude reported an error: ` and `null`.

- **Cause: the plan's budget.** The cap is $5 and the first turn cost $2.8374,
  so the second started with `--max-budget-usd 2.1626`. It cost $2.3440, because
  the session of 8 hours before was no longer cached.
- The agent had finished: its `StructuredOutput` call was accepted. claude
  checks the budget after that call and then ends with
  `subtype: error_max_budget_usd`, `is_error: true` and
  `errors: ["Reached maximum budget ($2.1626)"]`, without `result` and
  `structured_output`. A call with a cap of $0.0001 (claude 2.1.352) gave
  exactly this. The pod's log has no subtype, so for the plan itself it follows
  from the amounts.
- The runner reads only `result`, so the reason was lost. It reads the answer
  only from `structured_output`, so a finished answer was thrown away. `null`
  is the empty `structured_output` as the agent container passes it on.
- A failed turn applies no answers. They are still in the chat message, but the
  Desk offers no way to send them again, and with the budget used every new
  message is refused.

## Goals

1. Before the click it is clear that the owner has to do the work.
2. After the click the steps stay in *Needs you* until they are done, and the
   pilot does not ask the same again meanwhile.
3. The pilot offers work it can run, and can run the common steps.
4. A finished answer is used, also when it went over the budget.
5. A failed plan turn says why, keeps the answers and can be sent again with
   one click.

## Non-goals

- Other reasons for a repeated question, and the times of `pilot.escalateAfter`.
- Reminders for an open to-do.
- A higher default budget for plans, and cheaper turns after a long break.
- The live objects of both cases: nobody answers or changes them in this work.

## Decisions

1. **D1, the button.** An option by hand shows its label as text with a badge
   *By hand*, its steps, and a neutral button *I'll do this myself*. It is
   never the primary button, also when recommended. The compact card shows
   *By hand: see the steps* as a link to the full card instead of a button.
   Rejected: only another colour or icon.
2. **D2, the to-do.** After the choice the card stays in *Needs you* as *To do*
   with the steps and two buttons: *Done, check again* and *Choose another
   answer*. The first wakes the pilot at once: it checks the result and goes on,
   or says what is missing. The second opens the question again. The to-do also
   ends when its problem does.
3. **D3, no second question.** While the to-do is open, "nothing has moved" does
   not hand the problem over again. A new cause, such as a new failure, still
   does. Rejected: a longer time before the pilot asks again.
4. **D4, what the pilot recommends.** Its instructions say: put every step a
   tool can do into `actions`, and recommend an option by hand only when no
   option with actions solves the problem. Rejected: enforcing this in code,
   because an option with actions can be the worse one.
5. **D5, two new abilities**, both only on an owner's choice:
   - `editIssue` replaces an issue's description. The option shows the diff. It
     keeps the operator's marker lines, and is refused when the description
     changed since the pilot read it, like `editSpec`. The pilot names the
     version it read, which the read tool shows only with the whole, unmasked
     text. So only an assessment can offer it, as the chat does not read.
   - `waitFor` makes a pending issue wait until another issue is closed, and
     `openIssue` can name the issues that wait for the new one. The operator
     keeps this in the queue, so it works on GitLab Free, and also links the
     issues in GitLab. `startAnyway` lifts it. An issue of another autopilot
     milestone is refused, as that runs in its own turn. A queue that waits only for such
     an issue outside it does not pause as `stuck`: the owner chose the wait.
6. **D6, an answer over the budget counts.** When claude ends with
   `error_max_budget_usd` after an accepted `StructuredOutput` call, the runner
   uses that answer, in every role. The money is spent either way. Every other
   error still fails the turn.
7. **D7, the reason.** Without a `result`, the error text is claude's `errors`,
   else its `subtype`. A plan turn stopped by the budget says "This turn reached
   the plan's budget of $5".
8. **D8, try again.** A failed plan turn shows a red notice: the reason, "Your 5
   answers were not applied" and *Send again*, which sends the same text and
   answers. With the budget used, the button is *Raise to $10 and send again*
   ($5 more, up to the plan's limit). If the decisions changed meanwhile, the
   decision window opens with the old picks. Rejected: storing the answers on
   the plan as well, because the chat message already has them.

## Approach and files

| Part | Paths |
|------|-------|
| To-do state (`answer.stepsDone`), commands `done` and `reopen` | `api/v1alpha1/prompt.go`, `internal/chatcmd`, `internal/controller/prompt_answer.go`, `prompt_lifetime.go`, `prompt_mirror.go` |
| No hand-over during a to-do, wake the pilot after *Done* | `internal/controller/problem_handover.go`, `pilot_events.go` |
| Inbox and *Needs you* | `internal/ui/prompt.go`, `handling.go`, `problems.go`, `loose_state.go` |
| The pilot's instructions and tools | `internal/runner/prompts.go`, `pilot_assess.go`, `pilot_read_gitlab.go`, `internal/controller/pilot_actions.go`, `pilot_validate.go`, `pilot_issue_edit.go`, `autopilot_waits.go`, `autopilot.go`, `internal/gitlab/blocking.go`, `internal/problem/wait.go` |
| An answer over the budget, error text | `internal/runner/engine.go`, `engine_budget.go`, `plan.go` |
| Desk | `web/src/components/PromptCard.vue`, `PromptToDo.vue`, `PlanChat.vue`, `PlanFailedTurn.vue`, `web/src/promptCard.ts`, `planFailed.ts` |
| Docs | guides *When you are needed*, *The pilot*, *Write a milestone*, *Budgets and spend*; reference *commands*, *agentplan*; contributing *web-ui*, *design* |

The Desk parts use Nuxt UI components only.

## Risks

- **An open to-do nobody does** holds the issue without another question. It
  stays in *Needs you*, which is where the owner looks.
- **`editIssue` changes what the reviewer checks.** So it runs only on an
  owner's choice, with the diff shown.
- **Answers over the budget** can exceed a cap by one model call, as today.
  The next turn is refused as today.
- New CRD fields are optional; older prompts and plans stay valid. Questions
  answered by hand before the upgrade become to-dos only if their problem is
  still open.

## Tests

- Runner: the recorded claude output of a budget stop, with and without an
  accepted answer; an answer claude refused; another error after an answer; the
  error text, and that it is not taken for a usage limit.
- Plan: answers over the budget are applied; a failed turn stores no `null`.
- Controller: a choice by hand stays a to-do, asks nothing after 2 h, still
  hands over a new failure; *Done* wakes the pilot once; *Choose another answer*
  opens the question; the to-do ends with its problem. `editIssue` and `waitFor`:
  owner only, changed description, closed issue, cycle, `startAnyway`.
- Web: unit tests for the card's and the retry's logic; browser checks at 375,
  768 and 1280 px for the option by hand, the to-do, and a failed turn with and
  without budget left.

## Delivery

One merge request, one release, in this order of commits: spec, runner, plan
chat, to-do, pilot's tools, docs.

| Merge request | Status |
|---------------|--------|
| [!1283](https://gitlab.com/jo.wiemers/ai-operator/-/merge_requests/1283) | merged, released as 2027.1.5 |

## Steering log

- 2027-01-01, owner: "Build it", with the two new abilities.
- 2027-01-01, while building D5: the diff of an `editIssue` is stored on the
  option (`changes`), so the Desk and the GitLab comment show the same text that
  the answer approves. It is capped at 8 KiB because it lives in the task's
  status. The compact card links to the full card for such an option too.
- 2027-01-01, from the review: an issue cannot wait for one of another autopilot
  milestone, because both could then wait for each other without a word. Code in
  a new description keeps its `@` and `/`. *Done, check again* wakes the pilot
  before it ends the to-do, so a failed step is repeated.
