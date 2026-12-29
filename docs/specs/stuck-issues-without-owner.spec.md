# Stuck issues get solved without you

Milestone: none. One merge request, asked for by the owner on 2026-12-29.

## Goal

1. Resuming, retrying and retrying with a hint happen without an owner, on
   autopilot milestones and on the loose issues queue.
2. An owner is asked only for what needs one: a contradiction in the spec, the
   scope or a skip, permissions, a budget, and work done by hand.
3. When an owner is asked, the card says what is wrong, what each try achieved,
   what the choices do and what happens afterwards, with one list of actions.
4. While the operator works on a problem, its card shows the progress and no
   button in sight.

## Before

Of 65 pilot questions answered since 2026-11-05, about 47 were answered with a
retry, a resume, a rebase or a stronger tier. The causes:

- Any action ran once per problem, so a second rebase or retry asked an owner.
- Opening a follow-up issue used a try, and one proposal with the same action
  twice used two. An issue lost its three tries within seconds.
- Only an owner could raise the tier. An issue waited more than six hours for
  the strong tier and then passed at once.
- The queue's pilot never resumed a held issue. After a status patch its state
  could also say that it only proposes.
- A `stuck` pause that was only its held issues asked about the pause as well.

## Decisions

- **D1, what may repeat.** `retry`, `reReview`, `retryJobs`, `rebase` and
  `mergeBase` may run again while tries are left. An `instruct` with the same
  hint may not, unless the tier changed since. Rejected: a higher
  `maxTriesPerProblem`, since the limit was not what stopped the pilot.
- **D2, what uses no try.** `openIssue` and `setTier`, as they do not try to
  solve the problem. The issues opened per problem have the same limit.
- **D3, the tier.** Once per issue, after a try that did not help, up to the
  first tier with another engine or model. Never over a model or effort label.
  The raised tier gets at least one try. The budgets stay as they are.
- **D4, resume.** A held issue with a new push, run or answer, also on the queue
  and while other issues run. An owner's own pause stays theirs: until they end
  it, the pilot is not woken, no timed answer is taken and nobody is asked,
  except for a red or flaky default branch and a run that hangs. Afterwards it
  looks at each problem anew.
- **D5, one problem, one question.** A `stuck` pause made only of held issues
  raises no event of its own. Only with `escalateAfter: "0"`, which hands
  nothing over, is it assessed once it has not changed for `stuckAfter`.
- **D6, no new setting.** `pilot.autonomy: propose` and `/pilot stop` turn all of
  this off, as before.

## Requirements

- **R1:** D1 to D5 in the operator, checked again right before an action runs.
- **R2:** the pilot's prompts say the same rules, so that it does not recommend
  what is refused, and recommend an owner's option only for the cases in Goal 2.
- **R3:** `tierRaised` in each entry of `status.pilot.tries`.
- **R4:** the Desk API: `result` and `steps` per try, and `report.progress`
  while no owner has to act.
- **R5:** the cards: progress, *Step in yourself*, results, *What you can do*,
  *What ends it by itself*, "Then, without you", how long a problem is stuck,
  and what waits for it. A problem with progress does not count as *needs you*.
- **R6:** the docs of the pilot, of when an owner is needed, and of the Desk.

## Not in this change

Issues the bot opens itself, such as flaky tests and follow-ups, still wait for
an owner to hand them over.

## Steering log

- **What the review changed (R1).** A try that a stronger tier gave is taken back
  when the tier could not change, and nothing proposed with it runs on the old
  tier. A fix made on an older state runs only while the issue's own hold or
  pause and the spec are the same (`issueState`).

- **The card keeps the actions, folded (R5).** The draft showed no way to act
  while the operator works. An owner who knows better still needs one, so the
  actions are one click away.
- **An owner's pause that was on already (D4).** A fix assessed during the pause
  still ran, since nothing had changed. As a question instead it was lost when
  they resumed, so the pilot now waits for the end of the pause.
- **The queue's pilot status (R1).** The queue's reconcile did not pass its
  pilot on, which hid that it manages. Found by the test for D4.
