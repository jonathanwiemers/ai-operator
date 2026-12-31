# Status and history

This page is for scripts and dashboards that read the status fields the
operator writes on an AgentTask, an AgentProject and an AgentPlan: merged
lines, owner messages, queues, the run order, the [GitLab rate limit](#gitlab-rate-limit) with its metrics, CI,
[an issue's goal and change](#goal-and-change), and [review findings and versions](#review-findings-and-versions). Problems, the
pilot's tries and timed answers are in [Problem status](problem-status.md), the events in
the research database in [History events](history-events.md).

## Example

An autopilot milestone's tracking task after its issue #12 merged:

```yaml
status:
  autopilot:
    items:
      - iid: 12
        state: Merged
        mergeRequestIID: 34
        mergedSHA: 3f2a9c1
        mergedLines:
          production: {added: 40, deleted: 5}
          tests: {added: 60, deleted: 0}
          docs: {added: 10, deleted: 0}
          generated: {added: 0, deleted: 0}
```

## `mergedLines`

The lines one merge request merged, split into the four categories of [Lines of code](../guides/lines-of-code.md). The operator counts them once, from the merge request's diff in GitLab, when the merge request becomes merged.

| Field | Meaning |
|-------|---------|
| `production`, `tests`, `docs`, `generated` | Each `{added, deleted}`: the diff lines that start with `+` or `-`, without the file headers. A binary file counts 0. |
| `partial` | Set when GitLab sent some file's diff without its content (collapsed or too large). Those lines are not counted, so the sums are a lower bound. Absent otherwise. |

`mergedLines` is absent when nothing was measured: the count failed (which only logs, is not tried again and never holds up or fails a merge or a landing), or the merge request merged before the operator counted lines. There is no backfill.

It appears in two places, both read only:

| Field | Where | What |
|-------|-------|------|
| `status.autopilot.items[].mergedLines` | AgentTask (the milestone's tracking task) | The issue's own merge request, counted when autopilot records the merge. |
| `status.companions[].mergedLines` | [AgentProject](agentproject.md#other-spec-fields) | A [companion](../concepts/glossary.md#companion-repository) merge request, counted when its entry becomes merged: a merge by an owner, autopilot's own merge, or a resumed landing. It counts to the home issue. |

## Owner messages

An owner's words for an issue's running [implementer](../concepts/glossary.md#implementer), passed on by the [pilot](../concepts/glossary.md#pilot) (see [Tell a running implementer something](../guides/steer-from-the-desk.md#tell-a-running-implementer-something)). The pilot appends them to the issue's AgentTask; the runner reports where each one went:

```yaml
spec:
  source:
    ownerMessages:
      - id: tell/8812
        owner: alice
        text: use the existing retry helper
        at: "2026-11-22T14:04:51Z"
status:
  run:
    deliveredMessages:
      - id: tell/8812
        call: 3
        how: stream
        at: "2026-11-22T14:05:02Z"
    calls:
      - seq: 3
        role: implementer
```

| Field | Meaning |
|-------|---------|
| `spec.source.ownerMessages[]` | `id` (a stable key from its source, `tell/<note>` or `chat/<message>`, so a message is never appended twice), `owner`, `text` and `at`. At most 20 are kept, the newest; `text` is at most 4000 characters. |
| `status.run.deliveredMessages[]` | One entry per delivered message: `id`, `call` (the `seq` of the call that took it), `how` and `at`. At most 20. |
| `how: stream` | Written into the running claude call while it worked. Recorded once claude replayed it. |
| `how: resume` | The call stopped at its current step and resumed its session with the message. Recorded before the resumed call starts. |
| `how: nextRun` | The issue was not running, or the run ended first: the message went into the next run's prompt. |
| `status.run.calls[].stoppedForMessage` | `true` on a call that was stopped so a message could be resumed into it. Its resumed call follows it. |

- Each message is delivered once. A message with an entry in
  `deliveredMessages` is never sent again, also after a pod restart.
- At most 5 messages per run are delivered while it runs, by `stream` and
  `resume` together; later ones wait for the next run.
- A stop for a message does not count in `status.run.interruptions`, is no failure and takes no checkpoint. The stopped and the resumed call are both in `status.run.calls`, and the run's cost sums them.

## The loose issues queue

The [loose issues queue](../concepts/glossary.md#loose-issues-queue) is one AgentTask of `type: Queue` per project, named `<project>-loose-issues`. It runs no pod. Its `status.autopilot` holds the items, with `phase`, `maxParallel` and `frozenAt` while the queue is frozen.

```yaml
status:
  autopilot:
    phase: Running
    items:
      - {iid: 350, title: "Fix the sort order", state: Merged, mergeRequestIID: 34}
      - {iid: 421, title: "Retry the export", state: Active, takenBy: "@alice"}
      - {iid: 46, title: "Rename the menu", state: Left, leftReason: "dropped by @alice; continues in the manual flow"}
```

`state` is `Pending`, `Active` (with `hold` while held), `Merged` or `Left`. A `Left` item has `leftReason` and `leftAt`. The queue keeps the newest 50 finished items. Switched off, its phase is `Off`.

`title` is the issue's title. It is set when the issue is taken, and each poll updates it until the issue is finished. Items from before the operator stored titles get theirs on the next polls: the finished ones from their task, else from GitLab, at most 5 reads per poll. A finished issue that GitLab no longer has gets its number, such as `#46`. Titles are untrusted text.

### The pilot's round

The queue's [pilot](../concepts/glossary.md#pilot) works in
[rounds](../concepts/glossary.md#round). The current one is
`status.autopilot.round` on the Queue task:

```yaml
status:
  autopilot:
    round:
      number: 3
      startedAt: "2026-11-26T09:12:00Z"
      finished: 2
      costUSD: "1.40"
      startCostUSD: "6.85"
      note: "Merged #350 and #352. #421 is held for red CI: …"
```

| Field | Meaning |
|-------|---------|
| `number` | The round, from 1. |
| `startedAt` | When the round started. |
| `finished` | Queue issues merged or left since `startedAt`. |
| `costUSD` | What the pilot spent in this round. |
| `startCostUSD` | The pilot task's `status.run.costUSD` when the round started: the base of the round's budget. |
| `note` | The previous round's note, at most 1500 characters. |
| `noteRequest` | While the round ends: the pilot's run request for the note. Otherwise absent. |

The pilot is one AgentTask of `type: Coordinate` per queue, without a
milestone, named `<project>-loose-issues-pilot`. Its fields for the queue:

| Field | Meaning |
|-------|---------|
| `spec.queueTask` | The name of the Queue task it pilots. Empty on a milestone's pilot. |
| `spec.source.pilotRound` | The current round, copied from the Queue task: `number`, `startedAt`, `note` and `startCostUSD`. A new `number` starts a fresh session. |
| `spec.source.roundNote` | The run request that asks for the note of the round that ends. |
| `status.pilot.roundNote` | The answer, the newest only: `request`, `note`, or `failed` with why there is no note. Then the operator posts a note of the facts. |

## Dependency updates

The `Dependencies` task keeps one entry per Renovate merge request in
`status.dependencies.entries`: see
[Dependency updates](../guides/dependency-updates.md). Besides the
assessment (`verdict`, `extraBumps`, `estimatedLines`, `assessedSHA`), an
entry says where the merge request stands:

```yaml
- mr: 45
  verdict: sameBehaviour
  issue: 310
  handover: merged
  landedMR: 52
```

| Field | Meaning |
|-------|---------|
| `issue` | The queue issue opened for the merge request. |
| `handover` | `queued`, `merged`, `planned`, `waiting`, `closed` or `superseded`. Empty: not handed over. `planned`: a plan links it, so it is never queued or set waiting and has no Inbox entry. |
| `plan` | The plan that links it (`planned`). It goes when the plan is deleted or fails before it has a milestone. |
| `milestone` | The plan's milestone, once created. After the milestone closes, `handover` is `merged` with `milestone` and no `landedMR`. |
| `waitingReason` | Why it waits for an owner, for example "the fix is bigger than 300 lines". With the queue off it holds "Fixing and merging needs the loose issues queue" and `handover` stays empty. |
| `waitingSince` | When `handover` last became `waiting`. |
| `landedMR` | The agent's merge request that landed it (`merged` or `superseded`). The entry's own `mr`: Renovate's merge request was merged by itself or by hand. |
| `acceptedBy` | The owner who pressed Go ahead. |
| `closedBy` | The owner who pressed Close MR. Empty with `closed`: it was closed on GitLab, for example by Renovate. |
| `dismissedAt` | When an owner dismissed the Inbox entry. It shows again when `waitingSince` is later. |

The implement task of a queue issue made for a merge request has `spec.dependencyUpdate` (`mr`, `sourceBranch`, `baseSHA`, `verdict`, `extraBumps` of at most 3, and `acceptedBy`). Its run reports `status.run.dependency`: `ownLines`, `bumped`, `behaviourChanged` and `holdReason`. A `holdReason` ends the run in needs-input with the cause `dependencyHold`, and the entry turns `waiting`.

## Lessons status

The project's weekly [lessons](../guides/lessons.md) runs. On the AgentProject, read only:

```yaml
status:
  lessons:
    lastRun: "2026-12-16T03:12:00Z"
    nextRun: "2026-12-23T03:12:00Z"
    lastOutcome: 3 proposals
```

| Field | Meaning |
|-------|---------|
| `lastRun`, `nextRun` | When the last run started and when the next is due. `nextRun` is absent while lessons are off. |
| `lastOutcome` | How the last run ended, at most 1000 characters: the number of proposals, the dropped ones and dropped marks with why, `not enough evidence`, or `failed: …`. Empty while it runs. The Desk shows it in the view *Runs* of its *Lessons* page. |

## `milestoneOrder`

The project's [run order](../concepts/glossary.md#run-order): the iids of its
open autopilot milestones, first to run first. On the AgentProject, read only:

```yaml
status:
  milestoneOrder: [5, 7, 6]
```

| Rule | What happens |
|------|--------------|
| Empty list | The operator fills it with the open autopilot milestones by iid. |
| New milestone | It is ranked after the listed ones, by iid, and appended on the next sync. |
| Done, closed or off autopilot | It is dropped on the next sync. |
| `/agent move` or a drag in the Desk | The operator rewrites the list. |

Only the first milestone starts new issues. Change the order with
[`/agent move`](commands.md#on-the-tracking-issue), not by editing the
status.

## `botGitName` and `botGitEmail`

The identity of every commit the operator makes: the GitLab user that owns the
project's token. On the AgentProject, read only, set on each poll:

```yaml
status:
  botGitName: AI Operator
  botGitEmail: 42-ai-operator@users.noreply.gitlab.com
```

The email is the user's commit email, or the GitLab noreply address when the
user has none. See [Commit identity](../concepts/security.md#commit-identity).

## GitLab rate limit

GitLab's [rate limit](../concepts/glossary.md#rate-limit) for the bot's token,
and how a run waits for it. The project's reading is on the AgentProject, read
only, written at most once per poll:

```yaml
status:
  gitLab:
    rateLimit:
      observed: 63
      remaining: 37
      limit: 100
      resetAt: "2026-11-26T23:36:00Z"
      readAt: "2026-11-26T23:35:41Z"
      limitedUntil: "2026-11-26T23:41:27Z"
      peakObserved: 100
      peakAt: "2026-11-26T23:35:02Z"
```

| Field | Meaning |
|-------|---------|
| `observed`, `remaining`, `limit`, `resetAt` | GitLab's `RateLimit-Observed`, `RateLimit-Remaining`, `RateLimit-Limit` and `RateLimit-Reset` headers of the freshest reading, from the operator or a runner. A count of 0 is left out. |
| `readAt` | When that reading was taken. |
| `limitedUntil` | Set while a run of the project is put off by GitLab. A run that would start before then is put off to the same time without calling GitLab. That wait does not count as a put-off. |
| `peakObserved`, `peakAt` | The highest `observed` count of the last hour, and when it was read. |

The project header in the Desk shows "GitLab API 63/100 this minute" and "GitLab rate limit until 23:41".

On the issue's AgentTask, `status.run` says how its run waits:

| Field | Meaning |
|-------|---------|
| `blockReason: gitlab` | The run is put off by a GitLab rate limit or server error. The operator blocks the issue with `agent-blocked::gitlab`. |
| `deferredUntil` | When the run starts again: GitLab's reset plus 10–40 s, so the project's runs do not start at the same second. Without a reset it starts at [`lifecycle.usageLimitBackoff`](lifecycle-and-ci.md#speclifecycle) and doubles with each put-off, up to `maxUsageLimitBackoff`. |
| `deferrals` | Put-offs of this run request, usage limits and GitLab together. After 20 the run fails with `blockReason: infra`. |
| `failureKind: gitlab` | The last run failed on GitLab: a 429 or 5xx that outlasted the put-offs. The operator starts one new run after [`lifecycle.infraRetryAfter`](lifecycle-and-ci.md#speclifecycle). Empty for other failures. |
| `gitLabLimitedAt` | When GitLab first put off this run request. The ⏳ comment of the restarted run names it, then the field is cleared. |
| `gitLabRateLimit` | The runner's latest reading, with the same fields as above. The poll folds it into the project's status. |

**Pacing.** The Helm value `gitlab.rateLimit.reserve` (default `20`) is the number of requests a minute that background reads leave to the work of runs and to writes. At or below it, the operator's and the Desk's background reads wait for the reset. See [Pacing](../concepts/glossary.md#pacing).

**Metrics.** The operator exports two metrics for the limit:

| Metric | Meaning |
|--------|---------|
| `ai_operator_gitlab_ratelimit_remaining{user}` | The requests left this minute for the bot user `user`, from the latest reading. Once that reading's window has reset, it shows the full limit. |
| `ai_operator_gitlab_paced_seconds_total{priority}` | Seconds the operator's calls waited for the limit, by `priority`: `background` or `work`. A rising `background` count means pacing kept the polls off the limit. |

## CI status

On the issue's AgentTask, `status.ci` follows the pipeline of the pushed commit. A new push starts a new one.

```yaml
status:
  ci:
    sha: 3f2a9c1
    state: Success
    pipelineID: 8812
    pipelineURL: https://gitlab.example.com/group/app/-/pipelines/8812
    retried: true
    recoveredAt: "2026-11-27T12:25:04Z"
```

| Field | Meaning |
|-------|---------|
| `state` | Where the CI loop stands, see [`spec.ci`](lifecycle-and-ci.md#specci). |
| `failedJobs` | The jobs that fail the latest failed pipeline. |
| `retried` | The failed jobs were retried once. |
| `recoveredAt` | When the pipeline turned green while the issue was held for red CI (`needsInputCause: ciRed`), and the hold lifted. |
| `jobs` | The jobs of the pipeline `jobs.pipelineID`, for people to look at; they count only while that is `pipelineID`. `failed`, `running`, `waiting`, `mayFail`, `passed` and `notRun` count all jobs. `items` has the first 30 in that order, each with `id`, `name`, `stage`, `state`, `startedAt` and `finishedAt`. They come from [`jobEvents`](agentproject.md#specwebhook), at most every 5 seconds. A manual or skipped job counts as waiting until the pipeline ends. A release that runs or failed has its own in `status.autopilot.releases[].jobs`. |
| `companions` | The same for each companion's pushed head. |

## AgentTask queue status

`status.queuedAt` is when a task first became `Queued` (run slot or node room). It is cleared when the task leaves the queue. Across projects the earlier one runs first, after the urgent lane and review-only runs. A shortfall reads `waiting for room on mbp (needs 3Gi memory, 1.2Gi free)`; a better-ranked task's claim adds `, behind bloop #12` to a pod that would fit. CPU reads `needs 1200m cpu, …`. [Metrics](agentprojectset.md#metrics).

## AgentPlan status

An AgentPlan is a [plan](../concepts/glossary.md#plan-draft) of the Desk. After
each finished turn of its agent, the runner records whose message it answered:

```yaml
status:
  phase: Ready
  answeredFor: jo
```

| Field | Meaning |
|-------|---------|
| `status.answeredFor` | The Desk username whose message the last finished turn answered, also when the turn failed or was interrupted. An interrupted turn keeps the author of the message it was working on. Empty on plans whose last turn finished before the field existed. |

Only this user gets the plan's [Plans ready](notifications.md#ready-plans)
Inbox item and notification. An empty field raises neither.

## Goal and change

What an issue is for, and what its merge request changes:

```yaml
status:
  run:
    brief:
      goal: Customers can pay with PayPal.
      acceptance: [The cart shows a PayPal button.]
    change:
      why: Customers ask for PayPal.
      what: "- PayPal button in the cart"
```

| Field | Meaning |
|-------|---------|
| `status.run.brief`, `status.plan[].brief` | Read from the issue's description: at the start of each run of the issue, and after each planning of the milestone. `acceptance` holds the list items under its headings that start with "Acceptance": the first 12, of 240 characters each. `acceptanceLeftOut` counts the others. `goal` (300 characters) is what stands first under its heading "Goal". Without one it is the first paragraph before any heading that says more than which part of the plan the issue is, or, when nothing stands there, the first paragraph below the first heading. A paragraph that starts with a bold label, such as **Note:**, does not count. An issue with none of these has no `goal`. |
| `status.run.change` | `why` (600 characters) and `what` (1500): the text last written into the description of the task's merge request. A run writes it only when the diff changed since the last description, so an older task gets it with its next changed diff, not with its next run, and a new merge request with the same diff keeps the text. [Companion](../concepts/glossary.md#companion-repository) merge requests have none. |

## Review findings and versions

What the reviewers found, and which prompt and guide each call ran with, to compare runs before and after a change:

```yaml
status:
  run:
    reviewRounds:
      - {run: 2, round: 1, at: "2026-12-23T10:12:00Z", blocking: 1, reviewers: 2}
    reviewFindings:
      - run: 2
        round: 1
        at: "2026-12-23T10:12:00Z"
        reviewer: bugbot
        severity: major
        blocking: true
        title: Nil map write when the project has no labels
        file: labels.yaml
        line: 48
    calls:
      - seq: 7
        kind: review
        promptVersion: 3f9a1c07be42
        guideVersion: a81d5e90c6f3
```

`status.run.reviewRounds` holds the last 20 rounds of the last run with a review: `blocking` and `other` findings, the `reviewers` asked and the `errors`, reviewers that failed. A count of 0 is absent. A round is clean only without findings and without `errors`.

`status.run.reviewFindings` holds at most 50 findings in round order; the
oldest rounds are dropped first. A later run without findings keeps the list, so match `run` and `round` with the entry in `reviewRounds`.

| Field | Meaning |
|-------|---------|
| `run`, `round` | The task's run, and its review round, counted from 1. Runs without `reviewRounds` counted only rounds with findings. |
| `at` | When the round's reviewers finished. |
| `reviewer` | The reviewer that found it, such as `bugbot`. |
| `severity` | `blocker`, `major`, `minor` or `nit`, as the reviewer gave it. |
| `blocking` | `true` when it had to be fixed before the merge. Absent otherwise. |
| `title` | What is wrong, cut to 200 characters. The detail and the suggestion are in the merge request's comments. |
| `file`, `line` | Where, when the reviewer named a place. The file is cut to 300 characters. |

Both versions are fields of `status.run.calls[]`: the first 12 hex
characters of a SHA-256 hash. The same text always gives the same version.

| Field | Covers | Empty when |
|-------|--------|------------|
| `promptVersion` | The call's system prompt, with the role's [`instructions`](agents-and-models.md#roles). | The call has no system prompt. |
| `guideVersion` | `CLAUDE.md` and `AGENTS.md` as committed at the commit the call started on. Edits that are not committed do not count. | The call has no checkout, the repository has neither file, or they could not be read. |

A prompt version also changes with the role's [subagents](agents-and-models.md#subagents) and [read gate](agents-and-models.md#read-gate), the pod's resource limits, changed toolchain pins, the milestone's rules (pilot only) and an operator upgrade that changes a built-in prompt. `--agent-language` does not change it.

The research database keeps both, also of deleted tasks, for `research.historyRetention`
(the [history retention](../../charts/ai-operator/README.md#research)). Older runs are not filled in.

## Next

- [Problem status](problem-status.md): open problems, summaries and tries.
- [History events](history-events.md): the research database's events with their `data`.
- [Lines of code](../guides/lines-of-code.md): written and merged lines.
- [Desk API](desk-api.md#activity-and-spend): endpoints that sum lines and spend.
