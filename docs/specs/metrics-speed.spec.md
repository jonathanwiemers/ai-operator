# Desk: the Metrics page shows its figures within two seconds

Status: the milestone's spec, run by autopilot. The first issue (#1262)
built R1, R2, R3 and R6 and its part of R7; the second (#1263) added R4, R5
and the rest of R7. The times after the release are still to be measured. What was built differently or measured on the way is
in the [Steering log](#steering-log). Where this spec and the docs disagree,
the docs win: [Design](../contributing/design.md) and the
[Desk API](../reference/desk-api.md).

## Goal

1. The Metrics page with its default range shows its first figures within one second and is complete within two. On 2026-12-28 it took 6.1 seconds and showed nothing before that.
2. Each part of the page appears when its own answer is there. A slow part no longer holds back the others.
3. An open Desk tab no longer makes the database add up spend that no screen shows.
4. The spend queries no longer write temp files in normal use.
5. Every figure on the page stays the same.

## Background

Measured in Chrome on the live Desk on 2026-12-28, before this milestone:
last 30 days, all projects. The page waited for the slowest request.

| Request | Before |
|---|---|
| `/costs` | 6.1 s |
| `/metrics/code` | 5.3 s |
| `/costs/top` | 2.9 s |
| `/costs/metrics` | 2.5 s |
| `/metrics/cases` | 0.9 s |
| `/metrics/flow`, `/metrics/pauses`, `/metrics/findings` | 0.1 to 0.5 s |
| `/projects`, three times during the same load | 1.5, 3.1 and 3.6 s |

- **No index on `kind`.** Every spend query looks for `run.finished` and `checkpoint` events, and each of the two read all of `history_events`: 52,860 rows, growing by 6,000 to 9,000 a week.
- **A bad estimate.** The third statement of `/metrics/code` joined 915 issues with their calls in a nested loop and dropped 5.4 million row pairs.
- **`/costs` repeated itself.** Nine of its ten statements built the calls of their period from scratch, seven of them for the same period.
- **The project list's cost.** `GET /api/v1/projects` added up all calls ever stored for a figure no screen reads. It took about 44% of all database time.
- **Temp files.** `work_mem` was 4 MB, the calls of one spend query need up to 11 MB: 3.6 TB of temp files since 2026-11-17.

## Decisions (locked)

1. **One index on `history_events (kind, at)`.** It serves both parts of the spend queries and the queries for merged, paused and started events in a range. Rejected: two partial indexes, which only serve the spend queries. Rejected: a table of daily sums, which needs upkeep and is not needed at this size.
2. **The project list has no cost.** A single project's answer keeps it, from the calls as before. Rejected: caching a figure nobody sees.
3. **`/costs` builds the calls of a period once.** The range, the period before and the month are three periods. The answer does not change. Rejected: running the ten statements at the same time, which only moves the load, since Postgres has one CPU.
4. **The page shows each part when it arrives.** Parts keep their order. One that is still loading holds its place. Rejected: one endpoint for the whole page, which would again wait for the slowest part.
5. **The project list is loaded once per change.** The Metrics page uses the list the rail has. The first opening of the event stream does not load the rail again; a reconnect still does.
6. **`work_mem` becomes 16 MB, only for this database.** CPU, memory limits and `shared_buffers` stay.
7. **No cache of answers.** With the index the queries are fast enough, and a figure that is a minute old would raise questions.

## Requirements

- **R1, the index** (Decision 1). A migration adds it. Conditions that only steer the planner go where the plan is at least as good without them; where they stay, a comment says why. Tests check the plans.
- **R2, `/costs` reads each period once** (Decision 3). At most four statements, the first research call included. A test compares every field of the answer with values recorded from the old code.
- **R3, the project list without cost** (Decision 2). The list answers without a research store and with one that fails, and runs no query. A single project answers as before.
- **R4, parts appear on their own** (Decision 4). A part that is loading shows a skeleton of about its later height. A failed part is left out. After a change of range or filter the old figures stay, dimmed, until the new ones are there, and an answer to an older filter is dropped.
- **R5, the project list is loaded once** (Decision 5).
- **R6, `work_mem`** (Decision 6), in the companion `jo.wiemers/infra/cluster`.
- **R7, docs**: the design page, the web UI page, the Desk API page and this spec, with the request times measured again after the release.

## Constraints

- No figure, filter, CSV column or permission changes. A difference in a figure is a bug, also when the new one looks more plausible.
- The reader login stays read only: no temp tables and no new rights.
- No test asserts a time. Tests count statements and check plans.
- No new dependencies.

## Non-goals

- More CPU or memory for Postgres.
- A table of daily sums, a cache, or another database.
- Dropping the full-text index on `history_events`.
- A cost for Cursor calls, which report neither cost nor tokens.
- Faster Overview, Inbox or milestone pages, beyond what the index and the list without cost bring.

## Acceptance

1. `/metrics` with the last 30 days and all projects on the live Desk shows the tiles within one second and is complete within two.
2. With `/metrics/code` held back, the other parts are there, and *Code* shows that it is loading.
3. Changing the range twice quickly ends with the figures of the second range in every part.
4. Opening `/metrics` loads `/projects` once, and that request runs no database query.
5. `EXPLAIN` of a spend query on the live database shows no sequential scan of `history_events`.
6. A day after the change to `work_mem`, the count of temp files of `ai_operator` in `pg_stat_database` has hardly grown.
7. For a range in the past, `/costs` gives the same answer before and after the release.

## Steering log

The local times below are from Postgres 16.10 with made-up data: 55,020
events and 25,200 calls of 12 projects, best of three. They compare plans and
say nothing about the live Desk.

- R1 (#1262): the index is `history_events_kind_at_idx`.
  `history_events_at_idx` stays (planner decision D1262-P6), although the
  Metrics queries no longer use it.
- R1 (#1262), steering that went: every `expires_at + interval '0 seconds'`,
  in the code, cases, flow, pauses and timeline queries. With the new index
  the plans and times were the same without it for 7, 30 and 365 days.
- R1 (#1262), steering that stayed: the projects compared as one string,
  `namespace || '/' || project`, in the code, cases, flow and pauses queries.
  As a row comparison the planner also read an index by project and joined per
  project: over 12 projects the merged lines took 11 instead of 4 ms for 30
  days, and the cases query 7 instead of 1 ms for 7 days. The comment on
  `pausesInRangeSQL` says so.
- R1 (#1262): the index alone did not cure the third statement of
  `/metrics/code`, which kept its nested loop (1448 ms before, 1389 ms with
  the index). It now sums the calls per issue before the join: 176 ms, with
  the same answers.
- R1 (#1262): the pauses query no longer reads in the order of its answer and
  stops at its limit. It sorts the few pause events the new index finds, which
  took 1 instead of 16 ms.
- R2 (#1262): built as planned, ten statements became four. On the local data
  the answer for 30 days took 0.7 instead of 1.2 to 1.4 s (two runs each) with `work_mem` 4 MB, with
  the index in both cases.
- R3 (#1262): built as planned. The project inside the task answer keeps its
  cost through a type of its own, `ProjectWithCost`.
- R4 (#1263): built as planned. Parts may come before `/costs` (planner
  decision D1263-P1), and old figures are dimmed only while figures of two
  filters are on the page (D1263-P2). After an error of `/costs` the next load
  starts with placeholders, not with the figures from before the error.
- R4 (#1263), narrowed: the placeholders' heights are estimates. No browser
  ran where this was built, so they were not measured against real data, and
  sections below a part may move when its answer comes. What is above it
  does not. No follow-up issue exists: the implementing agent cannot open one.
- R4 (#1263): the Metrics route went over its bundle cap by 0.5 kB. Dropping
  four Chart.js scales that nobody registers brought it to 177.4 of 182.8 kB.
- R4 (#1263): axe passes on the new states in light and dark but for one older
  finding, which the check lets through: the active pill of *Where it goes* in
  dark (dark text on `--primary`, about 3.2:1). All pills of the Desk share
  it, and `known-a11y.ts` leaves it to #641.
- R5 (#1263): built as planned. An opening of the event stream after failed
  first attempts counts as a reconnect and loads the rail (planner decision
  D1263-P6). Overview, Lessons and the plan upload still load the list
  themselves (D1263-P8).
- R6 (#1262): set in the companion as planned.
- R7 (#1262, #1263): the docs are complete, but the times of the requests
  after the release are open. The implementing agent reaches neither the live
  Desk nor GitLab, so it could not measure them or open a follow-up issue.
  The owner measures them after the release, as the check "Times of the
  requests" in #1263 says, and adds them here.
