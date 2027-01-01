# Desk API

The [Desk](../concepts/glossary.md#desk) is a web app on top of a small
JSON API. This page lists its endpoints with what each is for and the grant
it needs, so you can script against it: read a milestone's state, post a
chat message, or pull the spend into a report. The Desk itself uses nothing
else.

## Example

Log in to the Desk in your browser and copy the value of the
`__Host-ai-operator-session` cookie (without HTTPS it is called
`ai-operator-session`). Then send it with each request:

```sh
DESK=https://ai.example.com
COOKIE='__Host-ai-operator-session=…'

# Who am I, and which roles does the Desk see?
curl -s -b "$COOKIE" "$DESK/api/v1/me"

# What needs me now?
curl -s -b "$COOKIE" "$DESK/api/v1/inbox"

# Ask the agent of a task to retry. Needs Desk chat and the chat grant;
# a project with agents.chat: false answers 409 (see "How it works" below).
# TASK is the task's name, as in the address of its page in the Desk.
TASK=…
curl -s -b "$COOKIE" -H 'Content-Type: application/json' \
  -d '{"kind":"command","body":"{\"cmd\":\"retry\"}","clientKey":"retry-1"}' \
  "$DESK/api/v1/projects/agents/shop/tasks/$TASK/chat"
```

Without login (the chart's `ui.auth.mode: none`), port-forward to the Desk
and leave out the cookie:
`curl -s http://127.0.0.1:9080/api/v1/me`.

## How it works

- **Who may do what.** The Desk's access rules decide it, see
  [Access rules](../guides/desk.md#who-sees-what). A rule that matches you lets you
  *see* its projects with all their tasks, also of confidential issues. The grants `steer`, `chat`, `transcript` and
  `conversation` add more, and research rules (`research: read` or `write`)
  open the research endpoints. The table below names what each endpoint
  needs on top of seeing the project.
- **Projects you may not see do not exist for you.** The API answers 404
  for them, and change events leave them out.
- **Owner subjects.** Some actions also need you to be one of the
  milestone's owner subjects, the users its `/agent owner-subjects` line
  names (see [Commands](commands.md#in-the-milestone-description)). The
  operator checks this again when it acts.
- **GitLab in your name.** Endpoints that write comments, close issues or
  create milestones use *your* GitLab token: connect your account once with
  **Connect GitLab** in the Desk. Without it they answer 409.
- **Errors** are JSON with an `error` text. Invalid input answers 400, often
  with the `field` it is about. Too many requests answer 429.
- **Without the research database**, history, chat, spend and costs answer
  404 or leave their fields out. A cost the Desk cannot know is `""` with
  `costKnown: false`, never `0.00`.
- **Desk chat** means the chart sets `ui.chat.writerSecret`, which needs the
  research database. Without it, sending chat messages and every plan
  endpoint answer 404. A task's messages and commands to a project with
  `agents.chat: false` answer 409 "live chat is off for this project
  (agents.chat: false)", and nothing is stored. Plans never need
  `agents.chat`.
- **Retries are safe** for chat messages: send the same `clientKey` again and you get the same message `id` back. A new plan takes one too, see [Start a plan once](plans-api.md#start-a-plan-once).

## Account

| Method and path | Purpose | Needs |
|-----------------|---------|-------|
| `GET /api/v1/me` | Your user name, your roles and the login mode. | login |
| `GET /api/v1/about` | The Desk's version and the newest release of the operator's own project. | login |
| `GET /api/v1/features` | The sections you may see: factory, history, chat, plans, dependencies, jobs, lessons, research. | login |
| `GET /api/v1/gitlab` | Whether GitLab is set up and your account is connected. | login |
| `GET /api/v1/push` and `PUT`, `DELETE /api/v1/push/subscription` | Whether push notifications are on, and a device's push subscription. See [Push API](push-api.md). | login |

## Projects and milestones

| Method and path | Purpose | Needs |
|-----------------|---------|-------|
| `GET /api/v1/projects` | Your projects, with task counts and each project's [`state`](project-state.md#the-state). The cost is in the answer for a single project, below. A project an AgentProjectSet created has `set`, the set's name. | see |
| `GET /api/v1/projectsets` | Your AgentProjectSets: group, `include` and `exclude`, the last discovery, the counts (`active`, `dormant`, `excluded`, `explicit`, `nameTaken`) and each matched project you may see, with its state and reason. An empty list on a cluster without the AgentProjectSet resource. | see, on the set's name |
| `GET /api/v1/overview` | The dashboard: what is running, paused and waiting, what needs you, spend today and this week. `working` has a row for each running issue: see [Running issues](project-state.md#running-issues), with [`work`](project-state.md#an-issue-or-a-milestone). `?tz=` is an IANA zone such as `Europe/Berlin`: "Spend today" and "Spend 7 days" count from that zone's midnight. A missing or unknown zone, or `Local`, means UTC. | see |
| `GET /api/v1/milestones` | The milestones of your projects. `?state=open` (default), `done` or `all`; `?project=`, `?limit=`. An open autopilot milestone has `queuePosition`, its place in the project's run order, from 1. A paused one has `inCI` while the [fix of a held issue is in CI](project-state.md#a-held-issue-whose-fix-is-in-ci). | see |
| `GET /api/v1/search?q=` | Find tasks by `#issue`, `!merge request` or a part of the title. | see |
| `GET /api/v1/projects/{namespace}/{name}` | One project: its [`state`](project-state.md#the-state), its [running issues](project-state.md#running-issues) as `working`, its tasks by milestone, the autopilot queue (these and the milestones with [`work`](project-state.md#an-issue-or-a-milestone)), finishing milestones and cost. `chatOff` is true when you could chat with its tasks but the project has `agents.chat: false`. `looseNeedsYou` counts what waits for an owner on the Loose issues tab: handed-over problems that no owner left, issues with a question, and the pilot's proposals. It is absent at 0. | see |
| `GET /api/v1/projects/{namespace}/{name}/milestones/past` | The project's finished milestones for its [map](../guides/live-map.md), the newest end first and those without an end last: `iid`, `title`, `webURL`, `startedAt` and `doneAt` if known, `merged` (issues that were merged), `total` (all issues) and the last released `version`. At most 2000; `more` is true when older ones were cut. `history` is false when the research database is off or does not answer: then only milestones whose tasks still exist are in it. | see |
| `GET /api/v1/projects/{namespace}/{name}/milestones/{iid}` | One milestone: the project's [state](project-state.md#the-state) as `projectState`, the milestone's [running issues](project-state.md#running-issues) as `working`, when it started (`startedAt`) and, once it is done, ended (`doneAt`), if known, autopilot state, pause and its ways out, holds, prompts, issues, releases, the pilot and the retrospective. The milestone, its issues, queue items and tasks have [`work`](project-state.md#an-issue-or-a-milestone). A hold, or the autopilot for a `needsInput` pause, has `resumeRefused` when a resume would leave it held: the reason. `inbox` has the milestone's own items of the Inbox: what needs an owner there. The pause and each hold have a `report`: the problem's `summary`, `handedOverAt`, `handedOverFor`, `leftByOwner`, and `tried`, the pilot's last 5 actions on it. See [Problem status](problem-status.md). | see |
| `GET /api/v1/projects/{namespace}/{name}/milestones/{iid}/issues/{issue}` | One issue of the milestone, its figures and its [`work`](project-state.md#an-issue-or-a-milestone). | see |
| `GET /api/v1/projects/{namespace}/{name}/milestones/{iid}/problems` | The milestone's problems, open first: issue, title, status, cause, `report` and times. Without the research database only the open ones. | see |
| `GET /api/v1/projects/{namespace}/{name}/milestones/{iid}/problems/{id}` | One problem's thread: facts, events oldest page first with `older` and `?before=`, its open question, the pilot task and what you may do. `{id}` is the problem's id or `issue-<iid>`. | see |
| `GET /api/v1/projects/{namespace}/{name}/milestones/{iid}/thread` | The comments of the milestone's tracking issue. | see, GitLab connected |
| `POST /api/v1/projects/{namespace}/{name}/milestones/{iid}/notes` | Post `{"body": "…"}` to the milestone's pilot on the tracking issue. | `steer`, GitLab connected |
| `POST /api/v1/projects/{namespace}/{name}/milestones/{iid}/followup` | Create the follow-up milestone of the retrospective's follow-ups. | `steer`, owner subject, GitLab connected |
| `POST /api/v1/projects/{namespace}/{name}/milestones/{iid}/followups/dismiss` | Dismiss the retrospective's remaining follow-ups. | `steer`, owner subject, GitLab connected |
| `POST /api/v1/projects/{namespace}/{name}/milestones/{iid}/issues/{issue}/close` | Close an issue that keeps a done autopilot milestone open. | `steer`, owner subject, GitLab connected |
| `GET /api/v1/projects/{namespace}/{name}/loose-issues` | The [loose issues queue](../concepts/glossary.md#loose-issues-queue), read without GitLab: see [its fields](#the-loose-issues-queue). Empty while the queue is off. An item has [`work`](project-state.md#an-issue-or-a-milestone). Take and drop go to the chat route below, as kind `command` on `queueTask`: `{"cmd":"take","issues":[350,421]}` (1 to 20) and `{"cmd":"drop","issue":350}`; so do `pause`, `resume`, `merge`, `rebase` and `mergeBase`. | see |
| `GET /api/v1/projects/{namespace}/{name}/loose-issues/open` | The project's open `issues` without a milestone, newest first, at most 500: `iid`, `title`, `labels`, `author`, `updatedAt`, `webURL` and `inQueue`, true for an unfinished issue of the queue. Leaves out what the queue never takes: the operator's tracking issues, the main-red issue and its fix issue. Read with your GitLab account: 409 with `login`, the path that connects it, when it is not connected or GitLab refuses your token; 502 when GitLab does not return the issues. Empty while the queue is off. | see, GitLab connected |
| `GET /api/v1/projects/{namespace}/{name}/loose-issues/problems/{iid}` | The thread of an open problem of the loose issues queue, as a `ProblemThread`: facts, the issue's events since it got stuck (newest page first, `older`, `?before=`), its open question, the queue's pilot and what you may do. Answers 404 when the queue is off, it has no Queue task, or the issue has no card. | see |
| `GET /api/v1/projects/{namespace}/{name}/estimate` | Estimated cost of `?plan=` (with `&draft=`, a draft key) or `?milestone=`, from the project's last finished milestones. | see, research database; Desk chat with `?plan=` |
| `GET /api/v1/projects/{namespace}/{name}/decisions` | The agents' decisions with their revisit chain and what *Revisit* does. `?milestone=` (an IID, empty for all), `?q=` (search), `?state=all`, `active` or `superseded`. `available: false` without the history database. | see |

### The loose issues queue

`GET …/loose-issues` answers these fields. Titles, reasons and summaries are untrusted: show them as text.

| Field | Meaning |
|-------|---------|
| `queue` | `phase`, `pausedReason`, `pausedAt`, when the current pause started, `maxParallel`, `frozenAt`; `slotsUsed` and, of those, `slotsHeld` by held issues. While nothing can start, `blockedBy` (`paused`, `frozen`, `slots` or `usageCap`), `blocked`, the reason as a sentence, and for `usageCap` its end, `blockedUntil`. `null` before the operator has created the queue. |
| `items` | The issues in queue order: `iid`, `title`, `webURL`, `state`, `section`, `takenBy`, `takenAt`, `holdReason`, `ciGreenSinceHold`, `leftReason`, `leftAt`, `mergeRequestIID`, `mergeRequestURL`, `mergedAt`, `task`, and `headSHA` for `merge`. `section` is its state, which the Desk shows as a badge or in *Done*: `needsYou`, `onIt`, `working`, `next` or `finished`. |
| `items[].doing` | Of an active issue: `step`, or without a run in progress `wait` (`usageLimit`, `slot`, `ci`, `merge`, `review` or `operator`); `since` and `until` when known; `ci` and `pipelineURL` of the pushed commit; `liveTask`, the task whose run is in progress. |
| `reports` | One per open problem: `issueIID` (0 for the queue's own), `section`, `what`, `trying`, `openedAt`, its `report` as on a milestone, and the IDs of its open `prompts`. In section `onIt` also `try` (`used`, `max`, `action`, `at`, `running`), `next`, a sentence, and `handOverAt`, when it is handed over if nothing moves; absent when that does not happen by time. |
| `problems`, `prompts`, `proposals` | The facts of the issues with a problem, as on a milestone; the open questions; the pilot's open proposals. |
| `take`, `ownerSubjects`, `queueTask`, `pilotTask` | Whether you may act (an owner subject with chat), who may, the task that takes commands, and the queue's pilot, which takes messages and interrupts on the chat route. |
| `round` | The pilot's round: `number`, `startedAt`, `finished`, `roundIssues`, `roundHours`, `costUSD`. |

## Prompts and the pilot's actions

The milestone and task views carry the questions (prompts) and what the pilot did. A closed prompt has `closedReason` (`answered`, `expired`, `stateChanged`, `mainHealthy`, `agentRanAgain`, `budgetResolved`, `pauseOver`, `ciGreen`, `issueDone`, `causeFixed` or `replaced`), `closedBy` (`owner`, `pilot`, `operator`, `selfHealed` or `laterRun`) and, for `replaced`, `replacedBy`, the newer prompt's ID. Prompts closed before these fields existed have none of them. A milestone's `pilot.acted` lists the newest 30 actions the pilot ran without a prompt, newest first. `pilot.interventions` gives the pilot's [tries](../guides/when-you-are-needed.md#tries-per-problem) per problem: the issue (`issueIID`, 0 for the milestone), the `kind` of the problem, such as `ciRed` or `stalled`, and the tries `used` of `max`.

An open prompt has `answerAt` when the operator takes its recommended answer
at that time, unless an owner answers first. Without it, the prompt waits for
an owner. An `answer` has `via`: `desk`, `gitlab`, or `timeout` when no owner
answered. With `timeout`, `by` is empty, `after` says how long nobody
answered (`2h0m0s`), and the prompt's `closedBy` is `operator`.

## Tasks

A task is one issue's work (or a milestone's planning, or its pilot), see
the [glossary](../concepts/glossary.md#task).

| Method and path | Purpose | Needs |
|-----------------|---------|-------|
| `GET /api/v1/projects/{namespace}/{name}/tasks/{task}` | One task with its issue's [`work`](project-state.md#an-issue-or-a-milestone), its cost, its open questions and what you may do on it. `health.activity` is what a running agent does now: `thinking`, or `since`, `timeoutSeconds` and, with `transcript`, the `tool` and its `command`. The task's `status` never has the command; `status.ci` has the [CI jobs](status-and-history.md#ci-status). | see |
| `GET /api/v1/projects/{namespace}/{name}/tasks/{task}/transcript` | Live transcript of the task's run, as server-sent events. | `transcript` |
| `GET /api/v1/projects/{namespace}/{name}/tasks/{task}/logs` | Raw log of the task's pod. `?container=runner` or `agent`, `?tail=`, `?follow=1`. | `steer`, owner subject |
| `GET /api/v1/projects/{namespace}/{name}/tasks/{task}/chat` | The task's chat, newest first. Bodies only with `conversation`. | see, research database |
| `POST /api/v1/projects/{namespace}/{name}/tasks/{task}/chat` | Send a command (retry, pause, answer, revisit, restart, …) to any task. A message or an interrupt goes to a pilot task only, a milestone's or the loose issues queue's; any other task answers 403 "talk to the pilot in the milestone's Cockpit or on the Loose issues tab". | Desk chat, `chat`; 409 "live chat is off for this project (agents.chat: false)" when the project turns chat off; owner subject for `merge`, `start`, `unstart`, `endmilestone`, `parallel`, `restart`, `answer`, `accept`, `reject`, `draft`, `revisit` |
| `POST /api/v1/projects/{namespace}/{name}/tasks/{task}/warm` | Wake the milestone's pilot without a message, so it answers fast. The Desk calls it when you open a problem thread. | owner subject |
| `GET /api/v1/projects/{namespace}/{name}/tasks/{task}/thread` | The comments of the task's issue, merge request and tracking issue. | see, GitLab connected |
| `POST /api/v1/projects/{namespace}/{name}/tasks/{task}/notes` | Post a comment to the issue, the merge request or the tracking issue. | `steer`, GitLab connected |

## Plans

The endpoints of [plans](../concepts/glossary.md#plan-draft), with their drafts,
undo and decisions, are in the [Plans API](plans-api.md).

## Activity and spend

| Method and path | Purpose | Needs |
|-----------------|---------|-------|
| `GET /api/v1/inbox` | What needs you now, in `items`: problems handed over to the owners (kind `problem`, with `handedOverAt`, the newest open `question` and its `questionID`, and in `blocks` the open issues that wait for its issue), questions, prompts, proposals, pauses, plans whose agent answered you (kind `plan`, with `failed` when the turn did not finish), failed runs outside autopilot, budget warnings and open lessons proposals (kind `lesson`, with `lessonID`; left out while the research database is not reachable). `handling` lists what the operator is on, newest first: problems not handed over, or left by an owner (`leftByOwner`), and prompts it answers itself. Each has `title`, `what`, `trying`, `since`, and for an open question `promptID` and `task`, with `answerAt` when the operator takes its answer. It has no `notify` category. `handled` lists what closed in the last 7 days, at most 50 rows, newest first: closed prompts and the pilot's actions, with `kind` (`prompt` or `acted`), `closedReason`, `closedBy`, `by` and `at`. | see |
| `GET /api/v1/events` | Server-sent events that say *what* changed (a project, a task, a research, a job), without content. Kind `activity` is a task of which only the running command or its use changed. | login |
| `GET /api/v1/map/events` | Server-sent events with the [live map](../guides/live-map.md): `map` first, with every card (`cards`, issues and milestones with [`work`](project-state.md#an-issue-or-a-milestone)), line (`links`) and reason why the operator is not healthy (`problems`), then `change` with what is new or different and the IDs of what is gone (`gone`, `goneLinks`). Open issues, and releases that run or failed, have `pipelines`: per pipeline with recorded [CI jobs](status-and-history.md#ci-status) its `url`, its `jobs` and, for a companion, its `project`. An issue that has begun has `issueInfo.facts`, each only if it is known: its number of `runs` and review `rounds`, the last `review`, how many findings are `blocking`, its `mergeRequest`, the `ci` state of the last push and its `release`; while it is open also its `goal`, the first three `acceptance` points and `acceptanceLeftOut`, and its `change`. These texts have at most 200 characters each. While the run of an issue is in progress and has a pod, `issueInfo.transcript` names its `task`, `pod` and `run`, for the task's transcript; the agent of a plan has `agentInfo.noTranscript`. A plan's drafts are cards of kind `draft` (`draftInfo`), and the first 50 numbered requirements of each are cards of kind `requirement` (`requirementInfo`): keys, numbers, titles and what changed, without the draft's text. A draft with a milestone stays until the milestone has a card, at most an hour. Finished milestones have no card: `projectInfo.done` is their number, absent at 0. | see; an agent's command, `issueInfo.transcript` and `agentInfo.noTranscript`: `transcript` |
| `GET /api/v1/stream` | The activity stream: comments, runs, pushes, CI, reviews, prompts, chat, decisions (`decision.recorded`), lesson proposals (`lesson.*`). `?project=`, `?milestone=`, `?issue=`, `?kinds=`, `?q=`. Comment bodies only with `conversation`. An event whose task is the Queue task or its pilot has `queue: true`; a chat event has `milestoneIID`, the milestone of its task. | see, research database |
| `GET /api/v1/projects/{namespace}/{name}/history` | Activity per day: runs, merges, cost. `?days=` (1 to 90), `?tz=`. | see, research database |
| `GET /api/v1/spend` | What a project, milestone, issue, task or run cost, with breakdowns by kind, role and model. A project, milestone or issue also gets its merged issues' merged lines and the cost per 100 merged production lines (`mergedLines`). `?namespace=&project=` are required; narrow it with `&milestone=`, `&issue=`, `&task=` and `&run=` (`run` needs `task`). | see, research database |
| `GET /api/v1/costs` | Costs over a range for the Metrics page. `?range=` or `?from=&to=`, `?group=`, filters. | see, research database |
| `GET /api/v1/costs/top` | The ten costliest milestones, issues and runs of the range. | see, research database |
| `GET /api/v1/costs/metrics` | The cost per 100 merged lines by experiment arm, model, effort and step session, and the median base context and top tools per project, for the range. | see, research database |
| `GET /api/v1/metrics/cases` | How often an owner was needed: the cases (problems and questions that stopped the work) that first opened in the range. It gives the cases an owner handled in total and in milestones (`owner`, `ownerInMilestones`), the milestones with an issue merged in the range while the operator recorded cases (`mergedMilestones`), and `ownerPerMilestone`, the ratio of the two, left out without such a milestone. Per bucket, it gives the cases by who handled them (`owner`, `pilot`, `operator`); per kind, the closed cases and the pilot's share. `causes` are the 10 most frequent causes an owner handled, with their newest wording, count and number of milestones. An open case counts once someone acted on it. `previous` has `owner`, `ownerInMilestones` and `mergedMilestones` of the period of equal length before the range; it is left out when the history does not reach back to that period's start, or when the operator did not record cases yet by then. It takes the parameters of `/api/v1/costs`; only the range and `?project=` apply. | see, research database |
| `GET /api/v1/metrics/code` | The lines of the range. Per bucket, it gives the written lines (the calls' added and deleted lines, by call time) and the merged lines by category (each merge and companion merge at its own time, `partial` when some diff had no count). It also gives the totals, and the issues merged in the range, each whole with its companions and its calls before the range: merged and measured counts, their lines and the cost per 100 merged production lines. Without `?project=`, it gives the same per project; companion lines count under the home project. It takes the parameters of `/api/v1/costs`; only the range and `?project=` apply, and research calls never count. | see, research database |
| `GET /api/v1/metrics/findings` | What the reviewers found in the range: `total`, `counts` by project, reviewer and severity (most severe first), and `titles`, the 10 most frequent finding titles across the projects, each with its count and the number of milestones it came up in. Titles that differ only in case or outer spaces are one, spelled as in the newest finding. Each review round counts. It takes the parameters of `/api/v1/costs`; only the range and `?project=` apply. | see, research database |
| `GET /api/v1/metrics/flow` | The issues merged in the range, each once at its latest merge: merged issues per bucket, the median wall time (first run start to merge) and median agent time (the sum of the issue's call durations), and the review and fix calls per merged issue. An issue counts whole, with its runs and calls before the range. `previous` has the totals of the period of equal length before the range; it is left out when the history does not reach back to that period's start. It takes the parameters of `/api/v1/costs`; only the range and `?project=` apply. | see, research database |
| `GET /api/v1/metrics/pace` | How long the milestones took that finished in the range, each whole, by its last merge. `buckets` (day up to 14 days, week up to 180, month above), `totals` and `previous` (the period of equal length before, left out when the history does not reach back to its start) each have the number of `milestones`, their merged production `lines`, the elapsed minutes per 100 of these lines (start of the first run on one of its issues to the last merge, `elapsedMinPer100`) and the median elapsed seconds. For the milestones with agent calls (`agentMilestones`), they have the same of the added-up durations of all their calls, planning included (`agentMinPer100`, `medianAgentSec`). `milestones` lists the latest 50. `unmeasured` counts the finished milestones without a run start or without measured production lines, companions included; they are in no figure. `partial` counts the milestones in the figures with a merge of which some files were not counted (`lines.partial`): their lines are a lower bound. It takes the parameters of `/api/v1/costs`; only the range and `?project=` apply. | see, research database |
| `GET /api/v1/metrics/pauses` | The milestone pauses that started in the range: per bucket and kind, totals, open now, by kind, resolver and via, per project, and the ten longest with a link to the milestone (`?tab=pilot`, which opens its *Cockpit*). It takes the parameters of `/api/v1/costs`; only the range and `?project=` apply. `truncated` is set when more than 20000 pause events were found, and only the newest were read. | see, research database |
| `GET /api/v1/metrics/versions` | How issues went under each prompt version (`prompts`, by project and role) and guide version (`guides`, by project) with a call in the range: first and last seen, issues and merged issues, review calls, blocking findings and fix calls per issue, and the cost per 100 merged lines. An issue counts under one version per role, the one that cost the most. `low` marks fewer than 5 merged issues. Newest first, at most 200 rows each. It takes the parameters of `/api/v1/costs`; only the range and `?project=` apply. | see, research database |
| `GET /api/v1/jobs` | The [jobs of other apps](../guides/run-jobs-from-your-app.md#see-the-jobs-in-the-desk) in the projects you may see: `apps` with slots, running and waiting jobs, and the number and cost of the last 24 hours (`day`) and 7 days (`week`), and `jobs`, 20 newest first. `?state=` is `waiting`, `running`, `succeeded`, `failed` or `cancelled`, `?client=` an app, `?before=` the `next` of the page before. `title`, `link` and `message` only for an owner of the project (`owner`). `history` is `off` without the database and `down` while it cannot be read: then only jobs that still exist are listed. `404` without a registered app. | see |
| `GET /api/v1/jobs/{uid}` | One job, with its `turns`, `tools`, MCP host and callback, and for an owner the `callbackError` and, while the job exists, the instructions (`prompt`). | see |
| `GET /api/v1/lessons` | The proposals of the lessons runs in `rows`. `?view=decide` lists the open ones, newest first. `?view=results`, also the default, lists the others by verdict: `gotWorse`, `helped`, `noChange`, `tooEarly`, `notLive`, then dismissed and expired, newest first within one. Its pages have 20 rows, with `older` and `?before=`; `?lesson=<id>` extends one until it holds that lesson, up to 200 rows. `?project=<namespace>/<name>` narrows it. `counts` has the number of both views, `decide` and `results`. A row has `problem` and `jobs`, the CI jobs it should keep green. An accepted one has `issue`, `verdict`, `landedAt`, `liveAt`, `until` (when the verdict stops changing), `final`, and once it is live `changed`: the other lessons, built-in prompts and models that started around then, at most 10 in `items`, with the number of the rest in `more`. `marked` is the evidence in which the weekly runs saw its problem, with links, newest first, at most 20. `undo` is the issue that takes a lesson back; like `issue`, it names its project only when you may see that. A row's `counts` has `unit` (`issues` or `milestones`), `before`, `after`, `expected`, `needed` and `weeks` (empty for milestones); an open proposal that names jobs has its count so far. `projects` has each project's `lastRun`, `nextRun`, `lastOutcome`, `lastCostUSD` (when it is known), `enabled` and `running`, and whether you may decide (`canAct`: `steer` and an owner) and start a run (`canRun`: also `chat`). Without the research database `rows` is empty. | see |
| `POST /api/v1/projects/{namespace}/{name}/lessons/{id}/accept` | Accept an open proposal: opens its issue with your GitLab account, in the project or, for target `operator`, in the operator's project. Answers `issue`, `taken` (the project's loose issues queue takes it) and otherwise `notTaken`, the reason. `409` when it is already decided, or when no operator project is set or it has no AgentProject. | `steer`, lessons owner, GitLab connected, research database |
| `POST /api/v1/projects/{namespace}/{name}/lessons/{id}/undo` | Open an issue that takes back a lesson whose verdict is `gotWorse`, with your GitLab account and in the project the lesson landed in. Answers like an accept. `409` for another verdict, when the lesson already has an undo issue, or when the Desk no longer has that project. | `steer`, lessons owner, GitLab connected, research database |
| `POST /api/v1/projects/{namespace}/{name}/lessons/{id}/dismiss` | Dismiss an open proposal. `{"reason": "…"}` is optional, at most 500 characters. Answers `204`, or `409` when the proposal is already decided. | `steer`, lessons owner, research database |
| `POST /api/v1/projects/{namespace}/{name}/lessons/run` | Start a lessons run now: a command to the project's Lessons task, answered with its message `id`. It still needs enough evidence. `409` while lessons or the project's chat are off, or before the operator has created that task. | `chat`, lessons owner |
| `GET /api/v1/timeline` | When each issue ran, waited and was held, for one milestone or a time window. See [Timeline](#timeline). | see |

The stream's `decision.recorded` event is a decision saved for an issue. It
has the milestone, the issue and the decision's posting time, and its `data`
is `{id, title, choice, kind, supersedes}` (`supersedes` only when it
replaces an earlier decision). The history recorder writes one per decision
ID, once. The Cockpit shows it in the issue's thread; the Overview does not.

### Timeline

`GET /api/v1/timeline` draws the [timeline](../guides/milestone-order-and-timeline.md#the-issue-timeline)
in the Desk. You ask for the last day of all your projects like this:

```sh
curl -s -b "$COOKIE" \
  "$DESK/api/v1/timeline?from=2026-11-20T00:00:00Z&to=2026-11-21T00:00:00Z"
```

```json
{
  "history": true,
  "from": "2026-11-20T00:00:00Z",
  "to": "2026-11-21T00:00:00Z",
  "now": "2026-11-21T09:30:00Z",
  "rows": [
    {
      "namespace": "agents", "project": "shop",
      "milestoneIID": 12, "milestoneTitle": "Checkout",
      "issueIID": 340, "issueTitle": "Add coupon field", "wave": 1,
      "segments": [
        {"kind": "running", "start": "2026-11-20T08:00:00Z", "end": "2026-11-20T08:30:00Z"},
        {"kind": "review", "start": "2026-11-20T08:30:00Z", "end": "2026-11-20T08:40:00Z"},
        {"kind": "held", "start": "2026-11-20T08:40:00Z", "end": "2026-11-20T11:00:00Z"},
        {"kind": "running", "start": "2026-11-20T11:00:00Z", "end": "2026-11-20T11:25:00Z"},
        {"kind": "ci", "start": "2026-11-20T11:25:00Z", "end": "2026-11-20T11:40:00Z"}
      ],
      "mergedAt": "2026-11-20T11:40:00Z",
      "deskURL": "/projects/agents/shop/milestones/12/issues/340"
    }
  ],
  "truncated": false
}
```

It has two modes:

- **One milestone**: `?project=namespace/name&milestone=<iid>`. Each issue
  from its first run to now. `from` and `to` are not allowed here.
- **A window**: `?from=&to=`, both RFC 3339 times, across every project
  you may see. Add `?project=namespace/name` for one project. `to` must be
  after `from`, and the window may be at most 7 days.

| Field | Meaning |
|-------|---------|
| `history` | `false` without the research database. Then `rows` is empty. |
| `from`, `to`, `now` | The window and the server's time. For one milestone, `from` is the first segment's start and `to` is now. |
| `rows` | One per issue: project, milestone, issue, `wave` (0 when unknown) and `deskURL`, the issue's page in the Desk. |
| `segments` | `kind` is `running`, `review`, `ci`, `waiting` or `held`, with `start` and `end`. `review` is a reviewer at work, `ci` a pipeline of the issue's merge request. Where they overlap, `review` wins over `running`, `running` over `ci`, and `ci` over `held`. `end` is absent while the segment goes on. Segments are cut at the window's edges. |
| `mergedAt`, `skippedAt` | When the issue merged or was skipped. Absent otherwise. Its life ends there. |
| `truncated` | `true` when more than 500 issues matched. Only the newest are in `rows`. |

Only projects you may see appear. A `project` you may not see answers 404.
A wrong parameter answers 400 with the reason. Holds appear only from the
operator version that records them; older issues show no `held` segments.

## Research

These endpoints exist only with a research database, and only for research
rules. See [Research](../guides/research.md).

| Method and path | Purpose | Needs |
|-----------------|---------|-------|
| `GET /api/v1/researches` | The researches you may read. | `research: read` |
| `GET /api/v1/researches/{namespace}/{name}` | One research and its latest result. | `research: read` |
| `GET /api/v1/researches/{namespace}/{name}/runs` | Its runs, newest first. | `research: read` |
| `GET /api/v1/researches/{namespace}/{name}/runs/{id}` | One run and its result. | `research: read` |
| `GET /api/v1/research/form` | What the one-off form offers: projects, models, depths. | `research: write` |
| `POST /api/v1/researches` | Start a one-off research. | `research: write` |
| `DELETE /api/v1/researches/{namespace}/{name}` | Delete your own one-off research. | `research: write` |

The one-off endpoints also need the chart value `ui.research.allowCreate`;
without it they answer 404.

## Limits

- A chat message is at most 16 KiB, a one-off research request 32 KiB.
- A plan holds at most 5 drafts. A draft is at most 64 KiB, its title at
  most 255 characters on one line.
- A plan chat message may answer at most 30 decisions, and an `other`
  answer is at most 2,000 characters. The agent returns at most 30
  decisions per plan, each with 2 to 5 options. A title is at most 120
  characters, a question and a `why` at most 1,000, an option at most 500.
  The history expires with the chat history retention.
- Chat, comments and plans have rate limits per user; over them the API
  answers 429.
- Event streams (`…/events`, `…/transcript`, `…/logs?follow=1`) end when your
  session expires: open them again. `…/events` sends a heartbeat every 25
  seconds. You may have 20 streams open; more answer 429. `/api/v1/stream` is
  a JSON list: page it with `?before=` and `?after=`.
- If your gateway cuts long requests, set
  `ui.httpRoute.timeouts: {request: 0s}` in the chart to keep the streams
  open.

## Next

- [Commands](commands.md): the `/agent` commands the chat commands mirror.
- [AgentProject](agentproject.md): the project settings, such as
  `agents.chat`, which decides whether a project's tasks take chat messages.
- [Chart values](../../charts/ai-operator/README.md#web-ui): the Desk's
  `ui.*` values.
