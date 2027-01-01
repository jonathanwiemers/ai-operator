# When autopilot pauses

[Autopilot](../concepts/glossary.md#autopilot) pauses instead of guessing.
This page shows what a pause and a hold are, how you see one in the Desk,
how it ends, and then each kind of pause: what it means, what the
[pilot](../concepts/glossary.md#pilot) tries, and what you do.

## Pause or hold

A [pause](../concepts/glossary.md#pause) stops the whole milestone: nothing
new starts and nothing is merged. A [hold](../concepts/glossary.md#hold)
stops one issue only.

- Problems of one issue hold that issue when the milestone runs more than
  one issue at a time (its `/agent parallel` line, else
  [`autopilot.maxParallel`](../reference/agentproject.md#specautopilot)).
  These kinds are `needsInput`, `runFailed`, `findings`, `reviewErrors`,
  `notReviewed`, `ciRed`, `ciCanceled`, `mergeRequest`, `companion`,
  `stalled` and `companionMissing`. The held issue gives up its slot and the
  [landing lane](../concepts/glossary.md#landing-lane), and the other issues
  run, land and merge.
- At a limit of 1, the same problems pause the milestone. A problem of the
  fix of a red default branch always pauses the milestone, with the kind of
  the problem.
- The milestone kinds always pause: `owner`, `budget`, `mainRed`, `config`,
  `cycle`, `emptyPlan`, `release` and `stuck`. When every running issue is
  held and nothing else can start, the milestone pauses as `stuck`.

The [tracking issue](../concepts/glossary.md#tracking-issue) says what
happened. The comment mentions nobody:

```text
⏸️ #12 is held: CI is red after the fix rounds. The other issues go on.

The operator works on it and asks you if it gets stuck.
```

The [owners](owners-and-pings.md) hear once, when the operator cannot get
further, with the cause and the ways to fix it: see
[When you are needed](when-you-are-needed.md). For `budget`, `emptyPlan` and
`companionMissing` only you can choose, so you hear at once.

The comment names the reason and the ways out of its kind: first what ends it by itself, then the commands, labels or GitLab actions that end it, with what each does. Text quoted from GitLab, such as job names, is made inert, so mentions and quick actions in it do nothing. The tracking issue's description lists every hold under its status line.

**While its fix is in CI** a held issue needs nobody. Its run succeeded and was reviewed without blocking findings, so only the end of its pipeline is missing. The Desk shows it as *In CI*: "Fixed, 9 of 12 jobs done. Merges by itself when green. Was held for 14h: 1 blocking review finding". A milestone that is `stuck` only because its running issues are held shows *In CI* too. The hold stays until the pipeline is green; if it fails, the issue is held as before. At a limit of 1 the milestone is paused instead of the issue, and it shows its pause until then.

## In the Desk

The [*Cockpit*](desk.md#where-it-stands) shows a pause or hold of one issue
in that issue's [problem thread](pilot.md#the-problem-thread): what is wrong,
why, what was tried, what ends it by itself, and buttons for the ways out, which send the same
commands as the comments below. A `mainRed` or `budget` pause shows its
[prompt](../concepts/glossary.md#prompt) instead of a bare *Resume*. An ended
pause stays under *Handled*, with who ended it and how. The buttons are in
[Pause and hold cards](steer-from-the-desk.md#pause-and-hold-cards).

## While it is paused

Runs that were already asked for still finish, and your `/agent` comments still reach the agent. Nothing new starts and nothing is merged. A run of the paused issue gets the reason in its prompt, so `/agent investigate the root and fix it` on that issue knows what "it" is.

When the reason of a pause is gone but the issue fails the [merge gate](autopilot.md#the-merge-gate) for another reason, a new comment gives the new reason.

The pilot looks at every pause but your own `/agent pause`. When it
[manages](pilot.md#when-it-acts-on-its-own) the milestone, it may retry,
re-review, rebase, restart a run or move the issue to a stronger tier on its own,
a few times per problem. Else it asks you in a prompt.

## How it ends

Most pauses over an issue end by themselves:

- the merge request was merged by hand, or the issue was closed. Autopilot
  counts it as merged (merged by hand, or closed with `agent::done`) or as
  skipped, and goes on;
- a later run fixed the problem, for example after your `/agent fix the
  findings`: it ran, was reviewed and CI is green, so autopilot merges;
- the merge request got its approval, or whatever else GitLab showed as
  blocking it is gone, or the setup is fixed;
- the default branch is green again after a merge freeze;
- the budget was raised, a companion can go on, or an issue can start again.

The tracking issue then says `▶️ Autopilot continues: …` and who ended it:
"(ended by @alice)", "(ended by Ada via the Desk)", "(ended by the pilot)",
"(ended by a later run of #12)", "(ended by hand: the merge request was
merged)" or "(ended by the operator: the cause went away)". A hold that ends
says `▶️ #12 goes on: <why>`. The retrospective reads these comments.

You end a pause with `/agent resume` on the tracking issue, or *Resume* in
the Desk. It lifts the pause and every hold. `/agent resume #12` lifts the
hold of #12 only. Neither checks the cause: an issue whose problem is still
there is held or paused again on the next poll.

When a pause ends, a block of the issue for `infra` is lifted, unless its run
failed for an outside reason: that waits for a new run. Autopilot asks for one re-review per head: if the
reviewers fail on a head they checked again already, it pauses at once.

**A pause that nothing moves.** If nothing in the pause changes for
[`pilot.stuckAfter`](../reference/agentproject.md#specpilot), the pilot
assesses it once more. A pilot that manages runs its recommended way out if
that is [one it may run alone](pilot.md#when-it-acts-on-its-own), such as a
retry. Otherwise you get a prompt with the ways out as options.

**A status write the cluster refused.** When the cluster refuses to save
the pilot's or the operator's state, the tracking issue gets one line
("⚠️ The API server rejected a status write of the pilot …") and the Desk
Inbox shows *Pilot write rejected* for a day.

## The kinds

### When it pauses

![Milestone Cockpit: the message box to the pilot, the Where it stands card of a paused milestone with its way out and remedies, and the Now & next sidebar](../assets/screenshots/milestone-pilot.webp)

Commands go on the tracking issue unless they say "on the issue". Every
pause over an issue also ends when its merge request is merged by hand or
the issue is closed. For a kind that holds an issue, `/agent resume #N` lifts
that hold.

#### `owner`

An owner paused the milestone with `/agent pause` or *Pause* in the Desk.
Nothing ends it by itself, nobody is notified, the pilot assesses nothing and no
answer is taken for you. A red or flaky default branch and a hanging run go on.

- `/agent resume`, or *Resume* in the Desk: autopilot continues.

#### `cycle`

The plan has a dependency cycle: issues depend on each other in a ring. The
pilot assesses it and asks you in a prompt.

- Change the milestone description so the issues no longer depend on each
  other in a cycle, then `/agent resume`: the milestone is planned again and
  autopilot continues with the new plan.
- `/agent skip #N`: the issue is skipped, which breaks the cycle for the
  issues after it.
- `/agent resume`: autopilot checks the plan again.

#### `stuck`

Nothing can start and no issue runs. The card and the message name each waiting issue and what it waits for, such as "#14 and #15 wait for #12, which was skipped." The remaining issues wait for skipped issues, for issues outside the queue ("blocked by" links), or for each other. Above a limit of 1 it is also `stuck` when every running issue is held. Issues that wait for a running issue, for an issue held as `companionMissing`, or for one outside the milestone because you chose so, are no reason to pause.

It ends by itself once an issue can start: a skipped dependency closed as done, a link removed, an unskip, a start anyway, or a hold that ends. The pilot gives you a prompt with options such as "Mark #83 done" (another milestone replaced it) or "Start #88 anyway". It never runs them without your answer. You can also:

- set `agent::done` on the skipped issue and close it, or merge it by hand:
  it counts as merged, so the issues that wait for it can start;
- remove the "blocked by" link of the waiting issue;
- `/agent unskip #N`: the skipped issue goes back to pending, and autopilot
  picks it once it can start;
- `/agent startAnyway #N`: the waiting issue may start although an issue it
  depends on was skipped, or you made it [wait](pilot.md#an-issues-text-and-what-it-waits-for) for another. Its other dependencies still hold;
- `/agent skip #N`: the waiting issue is skipped, and autopilot goes on with
  the others;
- `/agent resume`: autopilot looks for an issue that can start again.

When every running issue is held, you hear about each held issue, not about the milestone: see [A red merge request and a stuck milestone](stuck-ci-holds.md#when-the-milestone-stays-stuck).

#### `needsInput`

An issue is in `agent::needs-input`. The reason names the cause:

- "#12 needs input: CI is red after the fix rounds: failing jobs `lint`,
  `test` (pipeline link)";
- "#12 needs input: the run failed: <error> (link)". A usage limit names
  the engine and its reset time, for example "resets 2026-11-21 16:00 UTC";
- "#12 needs input: the agent asks: <question> (link to the report)";
- "#12 needs input: the run pushed no commits to the merge request (link
  to the report)". The run succeeded, but its merge request has no pushed
  commit yet, so the issue stays out of review. Comment what to change, or
  close the issue.

It ends by itself once a later run passes the merge gate. The pilot classifies the cause and proposes a retry or an instruction, or runs it when it manages. In the Desk, answer the agent's questions on the issue's task page.

- Answer its questions and set `agent::ready` on the issue: a new run
  starts with the answers.
- `/agent retry` on the issue, or *Retry*: the agent runs again. A run that
  passes the gate ends the pause.
- `/agent skip #N`, or *Skip*: the issue is skipped and autopilot goes on.
  Issues that depend on it wait until it is done by hand.

A resume alone does not help here: the issue would be held again a second later. So when nothing new arrived since the hold (no new push, no `/agent instruct`, retry, answer or pilot instruction), `/agent resume`, `/agent resume #N` and *Go on* leave it held. The tracking issue says why and lists the ways out, once per pushed head. The other held issues still go on, and a `stuck` pause over only such issues stays. After new input, a resume lifts the hold as usual. In the Desk, the hold's *Resume* button (on its card and in the queue) is disabled then, with the reason shown below it.

#### `runFailed`

An issue's run failed. It ends by itself like `needsInput`. The pilot reads the run's report and log, and may retry on its own when it manages. Autopilot also pauses so when the failure report never reached GitLab, see [When runs go wrong](when-runs-go-wrong.md#when-the-failure-report-is-lost).

- `/agent retry` on the issue, or *Retry*: the agent runs again.
- `/agent skip #N`, or *Skip*: the issue is skipped.

#### `findings`

The review left blocker or major findings. It ends by itself like
`needsInput`, for example after `/agent fix the findings` on the issue. The
pilot may retry with the findings.

- `/agent retry` on the issue, or `/agent skip #N`.
- `/agent merge #N <sha>`, or *Merge anyway* (owners only): autopilot merges
  this head without a full review. CI, the merge request's state and
  approvals still apply.

#### `reviewErrors`

Reviewers failed. The reason names each one and why, such as "bugbot failed (usageLimit, resets 2026-11-21 16:00 UTC), coderabbit failed (timeout)". When every reviewer failed for a passing reason, an outage say, autopilot first waits [`agents.review.retryAfter`](../reference/agents-and-models.md#roles) and asks for one review again. It pauses only if that fails too. It ends by itself like `needsInput`. The pilot may ask for another review on its own.

- `/agent review` on the issue, or *Review again*: the reviewers check the
  pushed head again.
- `/agent retry` on the issue, or `/agent skip #N`.
- `/agent merge #N <sha>` (owners only), as for `findings`.

#### `notReviewed`

The review did not see the pushed head, or the pushed head of the
[companion](../concepts/glossary.md#companion-repository). It ends by
itself like `needsInput`.

- `/agent review` on the issue, or *Review again*: the reviewers check the
  pushed head again.
- `/agent retry` on the issue, or `/agent skip #N`.
- `/agent merge #N <sha>` (owners only), as for `findings`.

#### `ciRed`

The merge request's pipeline is red, or the companion's is, and the CI fix rounds did not make it green.
The reason names the failing jobs, and says so when they also fail on the default branch. It ends by
itself like `needsInput`, or when the pipeline of the pushed commit turns green. In the Desk, the issue's
*Held* row and its task page show *CI green since the hold* from then until the hold ends.
If the failing jobs also fail on the default branch, and that branch is green again at a commit the
merge request is not based on, autopilot rebases the merge request once and says so ("`main` is green
at …: rebasing !34"). The new pipeline decides. The pilot may rebase or retry on its own.

What resume, a rebase and `retryJobs` do on a red hold: [A red merge request and a stuck milestone](stuck-ci-holds.md).

- `/agent retryJobs #N`: the red pipeline's failed jobs run again (a flaky job) and the pause ends.
- `/agent rebase #N`: GitLab rebases the merge request onto the default
  branch and the pause ends. The review holds if the change is the same; the
  new pipeline decides.
  On a merge request already on the default branch, the failed jobs run again instead.
- `/agent mergeBase #N`: the agent merges the default branch into the merge
  request and the pause ends. The new head is reviewed and checked by CI.
- `/agent retry` on the issue, or `/agent skip #N`.

#### `ciCanceled`

The merge request's pipeline was canceled. It ends by itself like
`needsInput`.

- `/agent retry` on the issue, or *Retry*.
- `/agent skip #N`, or *Skip*.

#### `mergeRequest`

The merge request cannot be merged: someone pushed to the branch, it was closed or retargeted, it needs an approval, has unresolved discussions or conflicts, is a draft again, GitLab refused the merge, a rebase changed more than a mechanical rebase may, the project requires a pipeline but none ran for the change, or GitLab did not let it merge for [`lifecycle.stallAfter`](../reference/lifecycle-and-ci.md) though everything passed. The reason says which. For a rebase, the difference to the reviewed version is in a 🔁 note on the merge request.

It ends by itself once GitLab shows that the cause is gone: the merge
request is approved, its discussions or conflicts are resolved, or it is
ready, open or on the default branch again, and nothing else blocks it.
If someone pushed to the branch, also to resolve conflicts, the reason says
so and the pause stays. Comment `/agent …` on the issue, so the agent takes
the push over. Autopilot goes on once it is reviewed and green.

- GitLab refused the merge, or the bot may not merge: autopilot cannot see
  when that is fixed. Fix it, then `/agent resume`, or merge by hand.
- No pipeline ran: add a CI job that runs on every merge request, outside
  the `.pre` and `.post` stages (GitLab creates no pipeline with only
  those). Merge that, then `/agent rebase #N`.
- `/agent rebase #N` or `/agent mergeBase #N`, as for `ciRed`.
- `/agent skip #N`: the issue is skipped.

#### `mainRed`

The default branch is red, so autopilot freezes merges ([main health](while-the-agent-works.md#main-health)): the issue that was about to merge is blocked (`agent-blocked::main-red`). The fix issue `ci::main-red`, once handed to the agent, is run and merged by the frozen milestone. The pilot of that milestone gives you a main health prompt: hand the fix to the agent, retry the failed jobs, ignore it, or pause.

If the fix itself cannot be merged, the pause is not `mainRed`: it has the
kind of the problem, such as `ciRed` or `mergeRequest`, and the reason
starts with "the fix of the red default branch (#N) cannot be merged". Use
the ways out of that kind.

It ends by itself when:

- the default branch turns green;
- the merge freeze is switched off (`mainHealth.freezeAutopilot`);
- the default branch's health is no longer watched or checked;
- the issue's merge request is merged by hand, or the issue is closed.

`/agent resume` does not end a freeze. To ship during one, merge by hand.

#### `config`

The setup does not allow a merge: an issue lost its workflow label, no
reviewers are configured, or there is no pushed merge request.

It ends by itself once the setup is fixed: the issue has its workflow label,
[`agents.review.reviewers`](../reference/agents-and-models.md#roles) names a
reviewer, or there is a pushed merge request.

- An issue without a workflow label lost its run. Set `agent::ready` to
  start a new one.
- `/agent resume`: the merge gate checks the issue again at once.
- `/agent skip #N`: the issue is skipped.

#### `budget`

The milestone, or one of its open issues, spent its
[budget](../concepts/glossary.md#budget). The Desk shows a budget prompt
with the choices. It ends by itself once the budget is raised above the
spend or removed: the `/agent budget <usd>` line in the milestone
description, or the comment on the issue for its own budget. `/agent resume`
alone pauses again. See [Budgets and spend](budgets-and-spend.md#when-a-budget-is-reached).

#### `companion`

The companion's merge request cannot follow the home merge: it was closed,
still has conflicts or needs a rebase, needs an approval, has unresolved
discussions, someone pushed to it, or GitLab reports another blocking
status. A red companion pipeline pauses as `ciRed`, an unreviewed one as
`notReviewed`. After the home merge, the same kind pauses the milestone
while a companion is stuck in its [landing](cross-repo-changes.md#how-a-companion-lands).

It ends by itself when the companion's merge request can be merged again,
was rebased or merged by hand (or closed by hand once the home change is
merged), or its default-branch pipeline turned green on a retry.

- Fix the companion's merge request in GitLab (resolve its conflicts or
  discussions, approve it), then `/agent resume`: the merge gate, or the
  companion's landing, checks it again.
- `/agent resume`: the companion is checked again, with one more rebase and
  merge. A companion autopilot merged onto a red default branch is recorded
  as merged; fix its default branch yourself.
- `/agent skip #N`: the issue is skipped. Its companion merge request is
  left to the owners.

#### `emptyPlan`

The planning run succeeded but planned no issues. A planning run that is
pending or failed does not pause. It ends by itself once the milestone is
planned again with issues. If that plan is empty too, it pauses again.

- Change the milestone description so the planner plans issues: the
  milestone is planned again. `/agent resume` alone pauses again.

#### `release`

The milestone's [final release](releases.md#the-final-release) failed twice.
It ends by itself once a tag contains the milestone's last merge, for
example a release you made by hand: autopilot is then done. A pilot that
manages may run the final release again on its own, once.

- `/agent resume`: the operator runs the final release once more.
- `/agent endMilestone` (owners only): the final release is dropped
  ("ended without a release by @you") and autopilot is done.

#### `stalled`

An issue's run hangs, and the pilot cannot help any more: its restart did not help, its [tries](when-you-are-needed.md#tries-per-problem) are used up, the run was interrupted 3 times, or the milestone has no pilot. The [watchdog](../concepts/glossary.md#watchdog) calls a run stalled when it logs nothing for too long, its pod cannot start, or one command is overdue ([the exact rules](../reference/lifecycle-and-ci.md#when-a-run-is-stalled)). The reason holds the evidence, such as "#12's run is stalled again after 1 of 3 pilot tries: no log line for 42m" or "one command for 16m (limit 10m)". The logs are on the task page in the Desk.

Before that, the pilot restarts the run itself, without asking you, and the milestone does not pause. It restarts an overdue command that uses no CPU, and does so again when another one hangs, while tries are left. A slow command that still uses CPU it leaves alone, and looks once more 15 minutes later. The pause ends by itself once the run goes on or ends; a run that ended is then judged by the merge gate.

- Restart the run in the Desk (owners only): *Restart run* on the issue's
  task page, or `{"cmd":"restart"}` in its chat. The pod is deleted and the
  run starts again. `/agent restart` is no GitLab command, and the pause
  card offers *Skip* only. See
  [Restart a stuck run](../reference/commands.md#restart-a-stuck-run).
- `/agent skip #N`, or *Skip*: the issue is skipped and autopilot goes on.
  Issues that depend on it wait until it is done by hand.

#### `companionMissing`

The plan gives an issue a [companion](../concepts/glossary.md#companion-repository)
that the cluster refuses: it is not allowed or never-listed, it is the
home project, or GitLab does not find it. A plan that names an allowed
project creates no hold. The issue is created but held before it starts,
at any limit, and the milestone does not pause: issues that wait only for
it wait too, and the others go on. `/agent resume` does not lift this hold.
See
[When the plan names a refused project](cross-repo-changes.md#when-the-plan-names-a-refused-project).

It ends by itself once a new plan gives the issue a companion the cluster
allows, for example after you allowed the project in the chart and the
milestone was planned again. The issue then runs as a companion change.

One prompt for all held issues has three answers: *Do it by hand* (recommended; the issues are skipped),
*Drop the issues* (closed with a comment and skipped) or *Decide later*.
You can also:

- Make the change by hand, set `agent::done` on the issue and close it: it
  counts as merged. Closed otherwise, it counts as skipped.
- `/agent skip #N`, or *Skip*: the issue is skipped and autopilot goes on.

## Next

- [Autopilot](autopilot.md): the merge gate and the tracking issue.
- [The pilot](pilot.md): its assessments, prompts and what it does alone.
- [When you are needed](when-you-are-needed.md): what waits for you.
- [When runs go wrong](when-runs-go-wrong.md): cut-off runs and usage
  limits, which block an issue without a pause.
- [Commands](../reference/commands.md#on-the-tracking-issue): every command
  on the tracking issue.
