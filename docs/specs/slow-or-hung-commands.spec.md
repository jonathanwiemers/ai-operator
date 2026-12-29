# See at a glance what every run is doing, and a command that hangs is restarted without you

Status: the milestone's spec, run by autopilot. Release 1 (R1–R5 and its part
of R8) and release 2 (R6, R7 and the rest of R8) are built. Narrowed requirements go into the [Steering log](#steering-log).

## Goal

1. When a command in an agent's run hangs, the pilot notices it within about 20 minutes and restarts the run. No owner is asked or mentioned.
2. A command that is only slow is not restarted while it still makes progress.
3. The Desk shows which command runs in the current step, for how long and up to which limit, so a slow run no longer looks like a stuck one.
4. The sidebar, the Overview and the project page say in one line per project what is going on: working, slow, overdue, waiting, needs you or idle, on which issue and for how long. An owner knows the state of every project without opening one.

## Background

File refs are at origin/main ce4b3ee7, 2026-12-29. No other milestone is open, so this one is planned at once.

On 2026-12-29 an owner restarted Bloop #1343 because it looked stuck. The Desk showed `run implementer, step 2` for 1h45. The agent was working through its tool calls all that time. The last one, a test, had run for 5 minutes. After the restart the same test passed in 4m39s, so the restart gained nothing.

What exists:

- **Stall check.** `checkStall` and `stallOf` (`internal/controller/stall.go:50`, `:117`) set `Stalled=True` after `lifecycle.stallAfter` (30m) without a log line of either container. It runs every `stallCheckInterval` (5m) and only for runs older than `stallAfter`.
- **Pilot.** `runStalledEvent` (`internal/controller/pilot_events.go:265`) wakes the pilot once per stall of an Implement task, with the step, the pod and both log ends. `restartRun` (`restart.go:37`, `pilotRestart` `:110`) deletes the pod and counts an interruption. `pilot_validate.go:101` refuses it unless `Stalled=True`. The runbook is in `internal/runner/prompts.go:907`.
- **Saved work.** After a lost pod the next one saves the uncommitted edits as a checkpoint. In #1343 all 11 files survived.
- **Status.** `status.run` has `currentStep` and `currentStepSince`, but not the tool call that runs in the step.
- **Log.** `logEvent` (`internal/runner/transcript.go:32`) logs the start of a tool call, not its end. The log does not say whether a command still runs or the model thinks.
- **Desk.** `taskHealth` (`internal/ui/api.go:157`) gives the step, its age and the `Stalled` condition. `RestartRun.vue` asks for a confirmation without saying what runs.

- **Sidebar.** `projectItem` (`web/src/railItems.ts`) shows a dot (running, needs you, idle), a count and a sub-line from `projectStateLine` with the number of active milestones. It names no issue, no time and no reason for waiting. `ProjectSummary` (`internal/ui/view.go`) has only counts per stage.
- **Overview and project page.** `workingNow` (`internal/ui/overview.go`) gives the running issue with its step and the step's age, and `ProjectCards.vue` shows `#1343 … · run implementer, step 2 · 1h45`. A step that takes hours looks the same whether it moves or hangs.

How long healthy runs are silent, from the agent logs of 30 days (2,358 runs), as the time between two log lines within a run:

| Silent for more than | Times | Runs |
| --- | --- | --- |
| 5 min | 908 | 365 |
| 10 min | 176 | 112 |
| 15 min | 27 | 14 |
| 30 min | 1 | 1 |

Each of these runs went on by itself. The table cannot show a run whose pod ended while it was silent. Long commands usually carry their own limit of at most 10 minutes, after which the engine ends them and the agent goes on. Many of the longest silences were commands that waited for a build in the background, several of them in a container at its memory limit.

## Decisions (locked)

1. **The current tool call is a fact in the status.** `status.run.activity` holds the tool, the first line of its input (redacted and cut like the log line), its start, its own time limit if it has one, the CPU time used in the last 5 minutes, and the memory used of the limit. It is empty while the model thinks. CPU counts every process in the agent container except the agent server and the engine's CLI, so a build in the background counts too. Rejected: a heartbeat line in the log, since the stall check reads silence from the log.
2. **Overdue means at least 15 minutes.** A tool call is overdue 5 minutes after its own limit, but never before it has run for 15 minutes. Without a limit it is overdue at 15 minutes. This is a new reason `Overdue` of `Stalled=True`. The 30 minutes of silence stay as they are. By the table this wakes the pilot about once every two days. Rejected: 5 or 10 minutes, which would have flagged 365 or 112 healthy runs.
3. **The pilot decides, not a timer.** `Overdue` wakes the pilot with the activity and the logs. With less than 3 seconds of CPU time in the last 5 minutes it restarts. With more it leaves the run alone and gets one second look 15 minutes later. Then it restarts, unless the logs show progress. Rejected: a restart by the operator alone, which cannot tell a slow build from a hung one.
4. **A restart of the run, not a kill of the one command.** The engine's own limit already ends a command. One that outlives its limit by 5 minutes shows that this did not work, so the pod is replaced.
5. **No owner.** With `pilot.autonomy: managed`, the default on autopilot milestones, the restart runs without a card or a mention. An owner is asked only when the pilot's tries for the problem or the restarts of the run (`MaxInterruptions`) are used up, as today. With `propose` it stays a proposal, as today.
6. **No new setting.** The 15 minutes, the 5 minutes, the 3 seconds and the 10 minutes of Decision 7 are constants.
7. **One state per project, worked out by the UI server.** The sidebar, the Overview, the project page and the milestone page show the same answer. When several apply, the first one wins:
   - *Needs you*: something in the Inbox waits for an owner. The line also says what still runs, such as *Needs you: 1 · working on #1350*.
   - *Overdue*: a run is stalled, for any reason. The line says what the operator does about it.
   - *Slow*: a tool call has run for more than 10 minutes and is not overdue.
   - *Working*: a run is in progress.
   - *Waiting*: nothing runs, and something is in the way: CI, a pause, a held issue, a usage limit or an earlier milestone. The line names it, and until when if that is known.
   - *Idle*: nothing to do.

   Rejected: working the state out in each view, which is how the views came to differ.
8. **The line names no command.** In the sidebar and on the Overview it says *one command for 12m*. The command itself is one click deeper, for users who may see the transcript.

## Requirements

### Agent server and runner (Go)

- **R1** The agent server keeps the tool calls that run, for the Claude and the Cursor engine, samples `/proc` and the memory cgroup, and answers a new RPC with the activity. With parallel calls the oldest one counts. It logs `tool done` with the tool and its duration (Decision 1). The transcript in the Desk keeps its look. Tests: start and end of a call for each engine, two parallel calls, a call that never ends, the CPU sum with a process in the background, a command with a secret is redacted.
- **R2** During a call the runner asks for the activity every 30 seconds and writes `status.run.activity` when the tool call changes since the last write, otherwise at most once a minute. It clears the field when the engine call or the run ends, also after a lost pod. A failed question or write never fails the run. Tests: the number of writes over a call with many short tool calls, cleared at the end, an agent server without the RPC.

### Operator (Go)

- **R3** The stall check sets `Overdue` by Decision 2, also for runs younger than `stallAfter`, with a message that names the command, its age and its limit. It clears when that tool call ends. A new tool call that becomes overdue is a new stall. Without `activity` (an older agent image) the check behaves as today. The metric `ai_operator_task_stalled` knows the new reason. Tests with a fake clock: 14 minutes is fine and 16 is overdue; a limit of 20 minutes is overdue only after 25; a limit of 2 minutes only after 15; the end of the call clears it; no activity keeps the 30 minutes. Regression for #1343: a command of 6 minutes raises nothing.
- **R4** The `run-stalled` event names the command, its age, limit, CPU and memory, framed as untrusted like the logs. The runbook in the pilot's prompt says Decision 3. `restartRun` is accepted for `Overdue` and checked again right before it runs. A stall that the pilot left alone raises one more event after 15 minutes, and no third one. Tests: one event per stall, one second look, a restart without an owner's answer or mention, refused when the command has ended in between, a proposal only with `propose`, an owner is asked when tries or restarts are used up.

### Desk (Go and web)

- **R5** `TaskHealth` carries the activity. Under the step the task page shows the command, its age and its limit, or *Thinking* when no tool call runs, and the health line shows *Overdue*. The dialog of *Restart run* names the running command and its age, and says that a command that still uses CPU is probably only slow. The button stays usable at any time. The command is shown only to users who may see the transcript. Light and dark, 375 and 1280 px. Tests: the API with and without the transcript permission; one browser check of the task page with a running, an overdue and no command, and of the dialog.
- **R6** `ProjectSummary` carries the state of Decision 7: state, issue, since when, the reason for waiting with its end if known, the number of runs in progress, the time of the last sign of progress, and the merged, total and queued issues of the running milestone. It comes from the tasks that are loaded already, without a database query and without a GitLab call. *Needs you* counts what the Inbox counts for that project. Tests: one case per state, the order when several apply, two runs at once, a project without milestones.
- **R7** The views show it:
  - **Sidebar:** the dot has the colour of the state. The first sub-line is the state, such as *Working on #1343 for 1h52*, *Slow: one command for 12m on #1343*, *Waiting for CI on #1343 for 8m*, *Waiting: usage limit until 14:40* or *Idle*. The second is the milestone's progress, such as *4 of 9 merged · 3 next*, and is left out without a running milestone. With two or more runs the line says how many and describes the one that needs attention most.
  - **Overview:** a row above the cards counts the projects per state, and a click on a count shows only those. Each card starts with the same line, and a running issue shows its last sign of progress (*active 20s ago*) instead of the step's age alone.
  - **Project and milestone page:** the header has the same line, with the running issues below it: step, last sign of progress, age of the run, restarts, and CI state. Each links to its task page.
  - Colour is never the only sign. Times count up without a reload of the lists. Light and dark, 375 and 1280 px, and the phone's *Projects* sheet.
  Tests: unit tests for the words of each state; browser checks of the sidebar and the Overview with one project in each state, and of the project header.

### Docs

- **R8** `docs/guides/pauses.md` (when a run is stalled and what the pilot does), `docs/reference/lifecycle-and-ci.md` (the reasons of `Stalled`, `status.run.activity`), `docs/guides/desk.md` (the command under the step, the dialog, and a table of the states with what each means and whether you have to act), new screenshots of the sidebar and the Overview, `docs/contributing/design.md` (*Stall detection*), `docs/specs/slow-or-hung-commands.spec.md` with a steering log, and a line in `docs/specs/README.md`.

## Constraints

- One merge request per release, in commits that can be read one by one. No line limit. Each has its own part of R8.
- `stallAfter`, `stallCheckInterval`, the reasons `Silent`, `PodPending` and `CrashLoop`, `MaxInterruptions` and the pilot's tries stay as they are. Existing tests pass unchanged.
- The operator and the agent images update at different times: every new part works with an older counterpart.
- The UI role stays read only. Only the operator deletes pods.
- The sidebar stays fast: the lists reload at most every 30 seconds because of a run's activity, and `GET /projects` gets no slower.
- No test asserts real time; use the fake clock.
- Nuxt UI first, a green axe check, and the bundle budgets stay.
- When a requirement has to be narrowed, open a follow-up issue and say so in the steering log; every R has an issue or a steering log line.
- No new dependencies.
- After API or CRD changes run `make generate manifests` and `make ts-types`. After `web/` changes: `make ui-e2e-journey`, `cd web && npm run knip`, `cd web && git add -A && npm run e2e:changed`. As the last step `git add -A && mise run check`. Do not run `make test`.

## Non-goals

- An agent that waits again and again for a build in the background that does not move. Each wait is within its limit, so this check does not see it. It needs its own milestone, together with the 4 GiB memory limit of the agents.
- A model call that hangs without a tool call. The 30 minutes of silence cover it.
- Waking the pilot for stalled Spec and Coordinate runs.
- Showing the output of a command while it runs.
- A setting for the times.
- An estimate of when an issue or a milestone is done.
- New charts or figures on the Metrics page.

## Suggested order

Release 1: R1–R5. Hung commands are restarted, and the task page shows the command. Release 2: R6, R7. The state of each project everywhere; it needs `status.run.activity` of release 1.

## Acceptance

1. In a run whose command hangs without using CPU, the pilot restarts the run within about 20 minutes of that command's start. The issue has a note about the restart, and no owner got a card or a mention. (Goal 1)
2. After that restart the branch has the edits that were not committed before it. (Goal 1)
3. A build of 18 minutes that uses CPU all the time finishes without a restart. (Goal 2)
4. A test of 6 minutes raises no event, and the Desk shows its command, its age and its limit under the step. (Goals 2, 3)
5. While the model thinks, the task page says *Thinking*. (Goal 3)
6. *Restart run* during a running command names that command and its age in the dialog. (Goal 3)
7. With one project working, one waiting for CI and one with an open question, the sidebar alone tells which is which, on which issue and for how long. (Goal 4)
8. The same project has the same state in the sidebar, on the Overview, on its own page and on its milestone's page. (Goal 4)
9. A run in a 12 minute command is *Slow* everywhere. When it is overdue, the line says that the pilot looks at it, and an owner has nothing to do. (Goals 1, 4)
10. A project that waits for a usage limit says so and until when. (Goal 4)

## Steering log

Release 1 (#1267, !1250): R1–R5 and its part of R8.

- **R1, D1267-P2:** a call that waits for a subagent does not count; the
  subagent's own calls do.
- **R2, D1267-P1:** while the model thinks, `status.run.activity` holds only
  `sampledAt` and `progressAt`. A missing field means not known. The operator
  also clears it when it creates a pod: otherwise the command of the pod it
  just deleted looked overdue again.
- **R3, D1267-P10:** the condition does not wake the project's sync; the
  regular poll picks it up.
- **R4, D1267-P3:** an overdue run may be restarted more than once, while tries
  and interruptions are left. The other reasons keep one restart per problem.
- **R4, D1267-P4:** "Do nothing" of a managing pilot asks nobody, and neither
  does an answer that comes after the command ended.
- **R4, D1267-P5:** a restart still runs when another issue changed its state
  during the look, while the same stall holds.
- **R4, D1267-P6:** the second look is for `Overdue` only, counted from the
  start of the stall. A pilot that does nothing twice gets no third look; the
  30 minutes of silence do not start one either while the call is overdue.
- **R4, D1267-P7:** the operator does not enforce the 3 seconds. When the CPU
  time is not known, the first look does nothing.
- **R4:** the check right before a restart holds for every reason, not only for
  `Overdue`.
- **R5, D1267-P8:** pauses, notes and problems say "one command for 16m (limit
  10m)" without the command.
- **R5, D1267-P9:** the UI server sends activity updates as their own event
  kind, on which only the task and issue pages reload.
- **R5:** the dialog also says how much CPU time the command used, when that is
  known.
- **R8, D1267-P11:** the claim mapping and the research rules moved from the
  Desk guide to [Desk access](../guides/desk-access.md), because the guide was
  at its page cap.
- **Release 2:** R6, R7, and of R8 the table of the states and the screenshots
  of the sidebar and the Overview.

Release 2 (#1268, !1251): R6, R7 and the rest of R8.

- **R6, D1268-P1:** *Needs you* counts only the Inbox items of the project's
  tasks. Lessons and a user's own plans belong to no task and do not count.
- **R6:** an overdue run no pilot acts on says so and points to the task page;
  a pilot that decided to leave a run alone is named too.
- **R6:** a project between two steps, with nothing else in the way, is
  *Waiting for the next check*.
- **R7, D1268-P5:** *Waiting for CI* counts from the end of the run that pushed.
- **R7, D1268-P7:** a milestone page shows the state of its project, and below
  it only the milestone's own running issues.
- **R7, D1268-P9:** the Overview filters by one state at a time, in the address
  (`?state=`). States without a project have no count.
- **R7:** the lists follow activity-only updates at most every 30 seconds.
- **R8:** the screenshot of the sidebar and the Overview is defined
  (`overview-projects` in `web/e2e/docs.shots.ts`) but not rendered: the agent's
  container cannot start a browser. Left for a follow-up issue: run
  `make docs-screenshots`, commit the images and show the new one in the Desk
  guide.
