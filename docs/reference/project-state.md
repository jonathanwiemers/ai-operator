# Project state

What the [Desk API](desk-api.md) says about what is going on in a project: its
state, the state of each milestone and issue in it, and the issues that run now.
The Desk builds the badges and lines of all its pages from it.

## The state

`GET /api/v1/projects` and `GET /api/v1/projects/{namespace}/{name}` have it as
`state`, a milestone has its project's as `projectState`. It is the same in
every answer:

```json
{
  "state": "slow",
  "runs": 2,
  "run": {
    "state": "slow", "issueIID": 1343, "milestoneIID": 12, "task": "shop-1343-implement",
    "since": "2026-12-29T14:03:00Z", "command": true, "progressAt": "2026-12-29T14:14:40Z"
  },
  "milestone": { "iid": 12, "title": "Checkout", "merged": 4, "total": 9, "next": 3 }
}
```

When several states apply, the first one wins:

| `state` | Meaning |
| --- | --- |
| `needsYou` | Something in the [Inbox](../guides/when-you-are-needed.md) waits for an owner. `needs` has the `count`, and the issue, milestone and time of the item that waits longest. `wait` is there too while a [held issue's fix is in CI](#a-held-issue-whose-fix-is-in-ci). Lessons and your own plans do not count: they belong to no task of the project. |
| `overdue` | A run is stalled, for any reason. |
| `slow` | One command of a run takes more than 10 minutes. |
| `working` | A run is in progress. |
| `waiting` | Nothing runs and something is in the way: `wait`. |
| `idle` | Nothing to do. |

| Field | Content |
| --- | --- |
| `runs` | How many issues and plans are being worked on. A run of the pilot does not count. |
| `run` | The run that needs attention most: overdue, then slow, then the longest running. Also with `needsYou`. A planning run has no `issueIID`. `since` is the start of the run, or of the command when `command` is true, or of the stall. `progressAt` is the last sign of progress, absent when it is not known. |
| `run.step`, `run.stepSince` | The run's current step, such as `3 run implementer`, and its start. Absent when they are not known. |
| `run.action` | What happens about an overdue run: `looks` (the pilot looks at it), `again` (it looks again at `looksAt`), `restarts`, `left` (the pilot leaves it running) or `restart` (no pilot acts on it, you can restart it). |
| `nextSlow` | While `run` works: the run whose command becomes slow first, with the command's start as `since`. |
| `milestone` | The running milestone: issues `merged` (or skipped) of `total`, and `next`, those still in its queue. |

No answer names the command. It is on the task, for users with the
`transcript` permission.

### What a project waits for

`wait.kind` is the first that applies. `issueIID`, `milestoneIID`, `since` and
`until` are there when they are known.

| `kind` | In the way |
| --- | --- |
| `usageLimit`, `gitlabLimit` | A usage limit that holds a run back, the project's usage cap, or a limit of the engine the next issue runs on while its fallback is limited too or missing; GitLab's rate limit. |
| `budget` | The issue's or the milestone's budget is used. |
| `retry` | A run that ran out of memory starts again. |
| `suspended`, `pause` | The project is suspended; its autopilot is paused. |
| `ci` | The pipeline of the last push. `since` is the end of the run that pushed. `started` is true once the pipeline exists, `done` and `total` count its jobs while it is known; the counts are absent otherwise. |
| `hold` | A held issue. |
| `slot` | A free run slot, or room on a node. |
| `milestone` | An earlier milestone: `behindIID`. |
| `operator` | The operator's next check, between two steps. |

## An issue or a milestone

`work` has the same fields for one issue or one milestone, without `milestone`:

```json
{
  "iid": 281, "title": "Refunds", "state": "active",
  "work": {
    "state": "waiting",
    "wait": { "kind": "ci", "issueIID": 281, "milestoneIID": 14, "since": "2026-12-29T14:06:00Z" }
  }
}
```

It is on the issues, queue items and tasks of a milestone, the issue page's
answer, the loose issues, a project's queue entries and milestones, the rows of
the overview, and the map's cards. It is absent for a finished issue, for one
that has not started and when nothing goes on in a milestone. An issue that was
skipped or left the loose issues queue has it while it still runs or needs you. A pilot's task
has it only while a question, proposal or failure of the pilot is in your Inbox.

The states are those of a project without `idle`. An issue can also be:

| `state` | Meaning |
| --- | --- |
| `failed` | Nothing runs, nothing is in the Inbox, and the last run did not end well. `failed.kind` says how: `run` (it failed), `blocked` (it hit a safety limit) or `problem` (it ended with an open problem). `failed.since` is the end of that run. |

An issue can wait for three more things:

| `wait.kind` | In the way |
| --- | --- |
| `merge` | It is ready to merge, or is being merged. |
| `review` | The review of its merge request. |
| `dependency` | An issue that is not merged yet: `behindIID`. |

### A held issue whose fix is in CI

A held issue that lacks only the end of its pipeline needs nobody. Its state is
`waiting` for `ci`, and `held` has the hold: its `kind`, its `reason`, `since`
and `fixedAt`, when the cause was gone:

```json
{
  "state": "waiting",
  "wait": { "kind": "ci", "issueIID": 1383, "milestoneIID": 33, "nextIID": 1384, "since": "2026-12-31T13:48:00Z", "started": true, "done": 9, "total": 12 },
  "held": { "kind": "findings", "reason": "1 blocking review finding", "since": "2026-12-30T23:10:00Z", "fixedAt": "2026-12-31T13:48:00Z" }
}
```

- Its milestone and project have the same `wait`, with `nextIID`: the first open
  issue that waits for it. This comes before a `pause` that is there only because
  every running issue is held. The milestone's own `state` stays `paused`, and its
  rows have `inCI`.
- A paused milestone has this `wait` also next to a `run`, when another held
  issue of it is being worked on.
- A pause by an owner or for a budget comes first: then there is no `held`.
- A hold from before the update has it from the operator's next check on.

## Running issues

`working` of the overview, a project and a milestone has a row for each issue
with a run in progress, the longest running first:

| Field | Content |
| --- | --- |
| `issueIID`, `title`, `milestoneIID`, `task` | The issue, and the task to open. |
| `since` | The start of the run, absent until it started. |
| `step`, `stepSince` | The current step. |
| `runState` | `working`, `slow` or `overdue`. |
| `commandSince`, `progressAt` | The start of the running command and the last sign of progress. Absent with an older agent image. |
| `restarts` | How often the run was interrupted and started again. |
| `ci` | The state of the pipeline of the last push. |

The overview's rows also have what they share with their project, such as
`next` and `held`. There, a project with work but no run has one row without an
issue.

## Next

- [Desk API](desk-api.md): all routes and what each needs.
- [Lifecycle and CI](lifecycle-and-ci.md): when a run counts as stalled.
- [The Desk](../guides/desk.md): where you see the state.
