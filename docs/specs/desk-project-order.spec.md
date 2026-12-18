# Desk: running projects first, then by last activity

Status: implemented. The milestone description in GitLab holds the full
text; this file keeps the goal, the decisions, the requirements and the
[Steering log](#steering-log).

## Goal

1. In the Desk's sidebar (the rail), the *Projects* group lists the running
   projects first, then every other project by its last activity, newest
   first. Projects that never ran come last, by name.
2. Inside a project set, the set's projects follow the same order. The sets
   are ordered by their most recently active project, below the standalone
   projects.
3. The Overview's *Projects* tab orders its cards the same way, and its
   *Idle:* line by last activity.
4. The order follows the work live: when a run starts in a project, the
   project moves to the top of both lists without a reload.

## Decisions

1. **Two tiers (D1).** First the running projects, then every other project,
   both by last activity, newest first. Projects that need you get no tier
   of their own: their orange dot and count badge already mark them.
   Rejected: a third tier for needs-you between running and idle.
2. **No activity goes last, by name (D2).** A project without any task that
   has `status.run.lastActivityTime` comes after all projects with activity,
   sorted by name, then namespace. Rejected: sorting them by creation time.
3. **Sets (D3).** A set's projects use the same order. The sets are ordered
   by their first project in that order: a set with a running project comes
   before one without, then by the newest activity among its projects. A set
   without visible projects, or whose projects never ran, goes after the
   others, by name. The sets stay below the standalone projects, as today.
   Rejected: sets alphabetical; sets and children unchanged.
4. **Scope: the sidebar and the Overview's Projects tab, live (D4).** Both
   lists use the new order. Both already reload on live `project` and `task`
   events, so a project moves when a run starts or ends. No other list
   changes (Decision 8). Rejected: sidebar only; reordering only on page
   load.
5. **Running is the blue dot (D5).** A project counts as running when
   `projectDot(stages)` is `running` (`stages.working > 0`), on both lists.
   Then the dot and the order never disagree. Rejected: a separate rule per
   list, such as the Overview card's *Building now* content.
6. **Last activity is the newest run time of the project's tasks (D6).** The
   UI server computes `lastActivityAt` in `summarize`: the newest
   `status.run.lastActivityTime` across the project's tasks, left out when
   there is none. Deferrals that set that time count as activity. Tasks that
   were cleaned up count for nothing. Nothing new is stored in a CRD status.
   Rejected: a new status field on AgentProject; reading the history
   database.
7. **The Overview drops its needs-you-first tiers (D7).** On the Projects
   tab the cards follow Decision 1: running first, then by last activity. A
   card that needs you keeps its *N need you* badge. Which projects go to
   the *Idle:* line instead of a card does not change; the line is ordered
   by the same rule. Rejected: keeping needs-you first on the Overview only.
8. **The API keeps its order; one web module sorts (D8).**
   `GET /api/v1/projects` keeps sorting by namespace and name. One pure
   module, `web/src/projectOrder.ts`, holds the comparator, and the rail and
   the Overview both use it. Ties in `lastActivityAt` go by name, then
   namespace.

## Requirements

### UI server (Go)

**R1. `lastActivityAt` on the project summary.** Add `LastActivityAt` (JSON
`lastActivityAt`, omitted when empty) to `ProjectSummary` in
`internal/ui/view.go`. Set it in `summarize` to the newest
`t.Status.Run.LastActivityTime` of the tasks passed in (Decision 6).
`ProjectDetail` gets it through the embedding. Run `make ts-types`.
Tests: table test in `internal/ui/view_test.go`.

### Web

**R2. The order module.** Add `web/src/projectOrder.ts` with
`compareProjects` over
`Pick<ProjectSummary, 'namespace' | 'name' | 'stages' | 'lastActivityAt'>`
(Decisions 1, 2, 5 and 8). Running uses `projectDot`. An unparsable time
counts as no activity.
Tests: `web/test/projectOrder.test.mjs`.

**R3. The sidebar uses the order.** In `groupProjects`
(`web/src/projectSets.ts`), sort standalone projects and each set's children
with `compareProjects`. Order the sets as in Decision 3.
Tests: `web/test/projectSets.test.mjs`, `web/test/railItems.test.mjs`,
`web/e2e/desk-rail.spec.ts`.

**R4. The Overview's Projects tab uses the order.** In `projectCards`
(`web/src/projectCards.ts`), replace the needs-you, building and queued
tiers with one list sorted by `compareProjects` (Decision 7). The idle rule
stays; sort `idle` by the same comparator.
Tests: `web/test/projectCards.test.mjs`, `web/e2e/overview-projects.spec.ts`.

### Repo metadata

**R5. Areas file.** Add `web/src/projectOrder.ts`, `projectSets.ts`,
`railItems.ts` and `projectCards.ts` to **Desk Overview and Inbox** in
`.ai-operator/areas.yaml`, and update its description.
Tests: `go test ./internal/planarea/`.

### Docs

**R6. Docs and spec.** `docs/guides/desk.md` (rail and Overview order; stay
under the page cap), `docs/contributing/web-ui.md` (card order and the
rail's *Projects* group), this file with a steering log, and a line in
`docs/specs/README.md`.
Tests: `go test ./internal/docscheck/`.

## Non-goals

- No change to the order of the search palette, the New plan page, the
  Inbox, Metrics or any project page.
- No own tier for projects that need you (Decision 1).
- No "last active … ago" text on the rail or the cards.
- No stored activity time in AgentProject status and no use of the history
  database (Decision 6).
- No user setting to switch back to the order by name.
- No change to how project sets discover or count projects.

## Acceptance

1. Three standalone projects `alpha` (idle, yesterday), `beta` (idle, an
   hour ago) and `gamma` (working now): the rail lists `gamma`, `beta`,
   `alpha`.
2. A project `aardvark` with no task that ever ran shows below `alpha`.
3. `delta` has a failed task and last ran two days ago: below `alpha`, with
   its badge.
4. Set `zeta` with a project working now before set `eta` with yesterday's
   activity; inside `zeta` the working project is first; an empty set is
   last.
5. On the Overview's *Projects* tab, `gamma`'s card is first, then the
   others by last activity; `delta` shows *1 need you* but is not first; the
   *Idle:* line is newest activity first.
6. Starting a run in `alpha` moves it to the top of the rail and of the
   Overview's cards without a reload.
7. `GET /api/v1/projects` still returns projects by namespace and name, each
   with `lastActivityAt` when it has activity.

## Steering log

- 2026-12-18: R1–R3 and R5 shipped in one merge request (#1149), because a
  standalone order module with no caller would fail `knip`. R4 and R6
  shipped in a second (#1150). No requirement was narrowed; no follow-up
  issue.
