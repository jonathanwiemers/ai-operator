# Desk: a Jobs page shows what other apps let the agents do

Status: approved by the maintainer on 2026-12-29. Changes on the way go
into the [Steering log](#steering-log). When this file and the docs disagree,
the docs win.

## Problem

Registered apps start agent jobs through the
[jobs API](agent-jobs-api.spec.md), so far only Art. The Desk does not show
them. To see what runs, what failed or what a job cost, you need
`kubectl get agentjobs`, and only for a day: 24 hours after its end a job is
deleted. What stays is its engine call in `agent_calls`, with cost, duration
and tools, but not whether the job succeeded. A job also has no name a person
could recognise, only an ID like `art-0bd3ff71…`.

Art started 30 jobs from 24 to 29 December 2026. They cost $6.44 together and
took 80 seconds on average.

## Goal

1. The Desk has a **Jobs** page with the jobs of all registered apps, newest
   first: what waits, runs and ended, what it cost and why it failed.
2. An ended job stays visible as long as the rest of the history.
3. An app can give a job a title and a link back to its own page.
4. What an app or its agent wrote is shown to the owners only.
5. An owner can cancel a waiting or running job.
6. Without a registered app nothing changes in the Desk.

## Decisions

Decision 2 is the maintainer's, of 2026-12-29. The others are proposals until
this spec is approved.

1. **A page of its own in the navigation**, after *Dependencies*, shown when
   you may see the project of a registered app. A job is neither a milestone
   nor an issue. Rejected: a tab on the project page, which hides the jobs of
   several apps from each other; a section in Metrics, which is about figures.
   The project page gets no part of it; the Jobs page links to the project.
2. **Instructions are for owners only.** They can hold personal details, such
   as the text of a family postcard.
3. **The same goes for every text of the app or its agent:** title, link and
   message. Rejected: showing titles to everybody who sees the project; a title
   can say as much as the instructions. Without these texts a row shows the
   app, the short ID, state, model, times, cost and tools.
4. **An owner is one of `looseIssues.ownerSubjects` of the app's project**, as
   on the Dependencies page, and must be able to see the project. The server
   leaves the texts out of its answer; the page does not just hide them. Without
   login (`auth.mode: none`) nobody is an owner, as for the other owner actions.
5. **Instructions are never stored in the database.** They are readable while
   the job exists, up to 24 hours after its end. Afterwards the row says so.
6. **The operator records each job in a table `agent_jobs`.** Rejected: keeping
   `AgentJob` objects longer, because each holds up to 32 KiB of instructions
   and a Secret; guessing the result from `agent_calls`, which has none and has
   no row for a job that never ran.
7. **The history starts with this release.** Jobs that still exist at the
   update are recorded, older ones are not: their result is unknown. Their
   cost stays in Metrics.
8. **`title` and `link` are optional fields of the start request.** The link
   must be `https` on a host of the client's `mcpHosts`, so an app cannot send
   an owner to a foreign page. Rejected: a new list `linkHosts`, until an app
   needs it.
9. **Details open in the row**, by the Desk's
   [rule](../contributing/web-ui.md#views-badges-and-details). `?job=<uid>`
   opens one, so it can be linked.
10. **No Inbox entries and no push.** The app hears of its own failures. When
    the last 3 ended jobs of an app all failed, its card on the page says so.
11. **Figures cover the last 24 hours and the last 7 days**, not calendar days,
    so the server needs no time zone. A job of unknown cost is counted beside
    the sum, never as $0.
12. **Cancel comes in a second release**, because it gives the Desk its first
    right to change jobs.

## The page

- **A card per app:** running jobs and slots (`1 of 3`), waiting jobs, number
  and cost of the last 24 hours and 7 days, and the warning of Decision 10. The
  app's name links to its project.
- **One list**, 20 entries and *Show older*. A filter by state (*Waiting*,
  *Running*, *Succeeded*, *Failed*, *Cancelled*) and, with more than one app,
  by app. Both are in the URL.
- **A row:** a state badge, the title or else `Art job 0bd3ff71`, app, model and
  start time, duration, and the cost with a thin bar against the job's limit. A
  failed job shows its reason in the row, a waiting one why it waits.
- **Opened:** the tools with their number of calls, turns, cost and time against
  their limits, web search, the host of the MCP server, the callback (delivered,
  failed with its error, or none), the instructions folded, *Open in Art*, and
  with the second release *Cancel job*.
- The page updates live like the others. On a phone a row has two lines.
- Empty: "No jobs yet" with the link to the guide.

## Requirements

### Release 1: the page

- **R1 API and resource.** `AgentJob.spec` gets `title` (at most 120
  characters, no control characters) and `link` (at most 2048 characters).
  `POST /api/v1/jobs` takes both. A bad shape is 400, a foreign host 422. They
  count for the comparison of a repeated `Idempotency-Key`. The agent never
  sees them, and they never reach a log line, a label or a name.
- **R2 History.** A migration creates `agent_jobs`: the job's UID as unique
  key, namespace, project, client, name, title, link, phase, message, engine,
  model, web search, MCP host, cost limit, cost (NULL when unknown), timeout,
  the times of creation, start and end, the callback's state, and `expires_at`
  from `research.historyRetention`. It has no instructions, tokens or full MCP
  and callback URLs.
  - The controller writes the row when a job has ended, again when the job
    changes and right before it deletes the job, which catches a late cost and
    the callback. A new status
    field says that the first write is done.
  - A database that is down never keeps a job longer. A failed first write is
    tried again like the calls today.
  - Retention deletes expired rows. Of the other database logins only the Desk's
    reader may read the table; the research writers are refused.
- **R3 Desk API.** `GET /api/v1/jobs?state=&client=&before=` returns the apps
  with their figures and 20 jobs. `GET /api/v1/jobs/{uid}` returns one with its
  tools and, for owners, its instructions.
  - A job that still exists comes from the cluster, also when it has a row. The
    others come from `agent_jobs`, their tools from `agent_calls`.
  - A job of a project you may not see does not exist for you: 404, and no live
    event.
  - Without the database the page shows the existing jobs and says that older
    ones are not kept.
- **R4 Configuration and rights.** With `jobs.enabled`, the chart gives the Desk
  the name, project and `maxConcurrent` of each client, no Secret names and no
  login data. The Desk may get, list and watch `agentjobs`. A feature `jobs`
  turns the navigation entry on.
- **R5 The page** as described above.
- **R6 Docs.** The guide for apps (title and link, and that both are kept with
  the history), the references of the jobs API, `AgentJob` and the Desk API, the
  Desk guide, the security page (who sees what, what is stored), the chart
  README, and a note at the non-goal of the jobs API spec.

### In Art, after release 1 is live

- **R7** Art sends a title made of what the job does and the name of the
  project, and a link to the project's page. An operator without R1 refuses
  unknown fields with 400, so this must not go live earlier.

### Release 2: cancel

- **R8** `POST /api/v1/jobs/{uid}/cancel` sets the annotation the jobs API uses.
  It needs an owner with the `steer` grant and answers 409 for an ended job.
  The button asks once. The row then says *Cancelling* until the operator has
  ended the job, and the app reads `Cancelled` as if it had cancelled itself.
- **R9** The Desk may patch `agentjobs` in the namespaces of the registered
  apps only. The rest of a job cannot be changed: its spec is immutable and its
  status is a resource of its own.

## Non-goals

- Starting or repeating a job from the Desk. Only the app has the MCP token.
- The live transcript of a job, or what its tools returned.
- Limits per day or month.
- Results of the job itself, such as pictures: they live in the app.

## Affected files

- `api/v1alpha1/agentjob_types.go` and the generated CRD
- `internal/jobs/` (request), `internal/controller/agentjob_controller.go`
- `internal/research/store/` (migration, `agent_jobs`, retention)
- `internal/ui/` (config, features, jobs view), `cmd/` of the Desk
- `web/src/` (route, navigation, page), `web/e2e/`
- `charts/ai-operator/` (`_helpers.tpl`, `ui-rbac.yaml`, README)
- `docs/`

## Risks

| Risk | What limits it |
|------|----------------|
| Personal details reach the wrong person | Texts are removed on the server; tests check the answer itself for a viewer who is no owner. |
| Titles stay in the database for the retention time, a year by default | The guide says so; an app that does not want it sends no title. |
| The Desk's process now holds the instructions of existing jobs in memory | The API leaves them out for everybody but owners, and they are never logged. The Desk gets no access to Secrets, so no MCP tokens. |
| A title or message tries to inject markup | Both are rendered as plain text. |
| A job in the cluster and its row disagree | The cluster wins while the job exists; the last write comes right before its deletion. |

## Test plan

- **API:** title and link accepted, too long, control characters, `http`, a
  foreign host, a repeated key with another title.
- **Controller:** a row for a succeeded, failed, cancelled and never started
  job; a late cost and callback; database down at the end and at the deletion;
  an existing finished job after the update; no instructions in the row.
- **Store:** paging over equal times, filters, sums with unknown costs,
  retention.
- **Desk API:** owner, viewer, and somebody who may not see the project, for
  list, details and live events; the job in both places appears once; no
  database.
- **Chart:** rights and configuration with jobs on and off.
- **Web:** list, filters, opened row by link, failed and waiting rows, viewer
  without texts, phone width, accessibility checks, with fixtures.
- **On the cluster:** a real Art job is followed from waiting to ended.

## Delivery

| Release | Merge request | Status |
|---------|---------------|--------|
| 1. The page | ai-operator: R1 to R6 with this spec | in review |
| Title and link | Art: R7, after release 1 is live | not started |
| 2. Cancel | ai-operator: R8 and R9, split off because it adds a right to change jobs | not started |

## Steering log

- 2026-12-29, by the maintainer: instructions are for owners only (Decision 2).
- 2026-12-29, while building release 1:
  - One row is open at a time, as `?job=` names one. A linked job that the list
    does not show stands above the list.
  - The whole card of an app links to its project, because it is the Desk's
    shared stat tile.
  - The reason of a failed job and why a job waits are messages, so only owners
    see them (Decision 2). Others see the state.
  - The history row is also written when an ended job changes, not only before
    the job is deleted: one failed last write would have left a wrong callback
    or cost for a year.
  - While the Desk has no connection to the database, a job that is only in the
    history answers 503, not 404.
