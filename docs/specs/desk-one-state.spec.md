# Desk: tables and the map show each run's state in the same words and colours

Status: the milestone's spec, built in one merge request (#1274, !1259).
Changes made while building are in the [Steering log](#steering-log).

## Goal

1. Every place on the Desk that lists a running issue or milestone says what is going on: working, slow, overdue, waiting, failed or needs you, for how long, and when the run last showed progress. You no longer open an issue to find out.
2. The same run has the same state, word and colour everywhere: in the sidebar, on the Overview, in the tables, on the Board, in *Now & next*, on the issue page and on the map.
3. Each colour has one meaning. Orange always means that you have to act, and nothing else is orange.
4. Rows where nothing happens stay as short as today, so long tables stay easy to scan.

## Decisions (locked)

1. **D1, what a row shows.** The state as a badge, and one short line under the title, only where something is going on. Finished issues and issues that have not started keep their row as it is. Rejected: details in a tooltip (does not work on a phone), and a line on every row (long tables get twice as long).
2. **D2, one set of colours: the map's rule.**

   | Colour | Meaning |
   | --- | --- |
   | Purple | works or runs, also when it is slow, or its pipeline runs |
   | Green | done: merged, released, passed |
   | Red | overdue or failed |
   | Grey | waiting, paused, held, idle, skipped, not started |
   | Orange | needs you, and nothing else |

   A slow run has the word *Slow* but no alarm colour, because nobody has to act. Orange is the map's orange (`--accent-2`) for dots and the `warning` tone for badges and text, which has the contrast that text needs. Rejected: the sidebar's colours (amber would mean both slow and needs you), and leaving the colours as they are.
3. **D3, the places.** The milestone's issues table with its lanes and Board, the project's In progress table, the loose issues queue, *Now & next* on all its pages, the issue page, and the map with its list. The headers of the Cockpit's threads come along, because they share their text with *Now & next*. The places that have the state today take the new colours. Rejected: only the tables and the map (two versions of one state on the same page), and plans, research and jobs (they have their own states).
4. **D4, the map.** Only its words, its colours and the last sign of progress change. Rejected: starting release 2 of the map here.
5. **D5, the words.** Projects, issues and agents are *Working*. Milestones, releases and pipelines are *Running*: a milestone also runs while it only waits for CI. Rejected: one word for all, which would say that a milestone works while no agent runs.
6. **D6, the server works the state out.** Each issue and each milestone gets a field `work` from the same Go code as the project's state. The web builds the words in one module. Rejected: working it out in each view, which is how the views came to differ.
7. **D7, a project that needs you is orange on the map**, with the word *Needs you*, as in the sidebar. The card that has the question stays orange too, and a milestone around it keeps its small dot. This replaces the dot on the project's card. Rejected: a purple or grey project with a dot, which disagrees with the sidebar.
8. **D8, a milestone's row.** The badge stays the milestone's own state, such as *Running* or *Paused*. The line below describes the issue in it that needs attention most, with its number. Rejected: replacing the badge, which would hide whether the autopilot runs.
9. **D9, failed is not needs you.** An issue needs you only when the Inbox has an item for it. A failed or blocked issue without one is *Failed* in red. The Board's *Needs you* column follows the same rule. Rejected: the column as it is, which also lists what the pilot handles.
10. **D10, one release.** Colours and lines ship together. Rejected: colours first, which makes you learn the Desk twice.

## Requirements

### UI server (Go)

**R1. Issues and milestones have a state of their own.**

- A field `work` with the shape of `ProjectState`, without `milestone`, says what is going on in one issue or one milestone. It reuses `StateRun`, `StateWait` and `StateNeeds`, so `nextSlow` works for it as well. `StateRun` also gets `step`, the run's current step.
- For an issue the first that applies wins: needs you, overdue, slow, working, waiting, failed.
  - *Needs you* counts the Inbox items of that issue.
  - *Waiting* covers the kinds of `StateWait` that apply to a single issue, plus three new ones: `merge` (ready, or being merged), `review` (waits for a review) and `dependency` (an unmerged issue, with its number).
  - *Failed* means: no run, nothing in the Inbox, no hold, and the last run failed, is blocked or ended with an open problem.
- For a milestone the rules are those of the project, read from the milestone's own tasks and Inbox items. Limits of the project count too.
- `work` is absent for finished issues, for issues that have not started, and for a milestone in which nothing goes on. An issue that has not started has no run so far and nothing in the Inbox. If only a limit or a free slot holds its first run back, it has `work`.
- These carry it: the issues of a milestone and the issue page's answer, the queue items, the tasks in the project's and the milestone's answers, the loose issues, a project's queue entries and its milestones, the milestone's answer, and the map's issue and milestone cards.
- The project's state gets no new values and no new rules.
- It comes from the tasks and projects that are loaded already: no database query and no GitLab call. The Inbox is worked out once per request.
- `work` never has the command. The command stays on the task page and the map, for users who may see the transcript.
- Run `make ts-types`.

Tests, as table tests with a fixed time:
- One case per state and per kind of waiting, and the order when several apply.
- An issue with an Inbox item and a run, a failed issue with and without an Inbox item, a held issue, a finished one and one that has not started.
- A milestone with two runs, of which one is overdue.
- A project with one running issue: the project, its milestone and the issue have the same state and the same times in all answers.
- No answer has the command in `work`.

**R2. The map uses the same state.**

- An issue card takes its state from `work`, so it can be *Slow*, *Overdue* or *Failed*.
- A project that needs you has a state of its own on the map instead of `waiting`.
- A merge request whose pipeline failed is `running` while an agent fixes it (`Fixing`), and `failed` when nobody does or when the default branch fails too.
- The stream still sends only cards that changed.

Tests, in `internal/ui/map_test.go`: an issue in each state, a project that needs you, a merge request in each pipeline state.

### Web

**R3. One module for the words and colours.**

- One module gives the word, the colour and the line for a state, for a project, a milestone, an issue and an agent. `projectState.ts`, `runningIssue.ts`, `map/describe.ts`, `looseIssues.ts`, `cockpitLive.ts` and `nowAndNext.ts` take them from there.
- The line next to a badge does not repeat the badge's word. Without a badge the word comes first, as in *Slow: one command for 12m*.

  | Badge | Line, for example |
  | --- | --- |
  | Working | *For 1h 52m · implementing · active 20s ago* |
  | Slow | *One command for 12m · active 20s ago* |
  | Overdue | *One command for 17m · the pilot looks at it* |
  | In CI | *For 8m* |
  | Waiting | *Usage limit until 14:40*, *Held for 2h*, *After #281* |
  | Failed | *The last run failed 3m ago* |
  | Needs you | *1 item in the Inbox for 2h · working for 12m* |

- Steps show in words (`stepWords`), never as *3 run implementer*.
- Without a last sign of progress (an older agent image) that part is left out, and the step shows its age as today.
- The colours follow Decision 2 in every tone function for these states:
  - `stateColor`, and `stateTone` and `issueStateTone` in `milestoneRows.ts`;
  - `queueTone` in `projectQueue.ts` and in `milestoneQueue.ts`, `queueBadge` in `looseIssues.ts`;
  - `stageInfo`, `phaseTone` and `ciTone` in `format.ts`, `releaseTone` in `releaseRows.ts`, and the map's `words`.
- That means in particular:
  - Paused, held, queued, suspended, skipped, a canceled pipeline and the badges for usage and GitLab limits are grey.
  - A running pipeline is purple. One that fails on the default branch too is red.
  - A failed release is red.
  - *Operator on it* in the loose issues queue is purple, and *Needs you* there is orange.
- The counts of what needs you in the sidebar (Inbox, Dependencies and the projects) are orange instead of red.
- A milestone page's eyebrow *Autopilot paused* is orange when the pause is in the Inbox, else grey.
- Banners keep their colours. They already mean that something needs attention.

Tests: unit tests for the word, colour and line of every state; every tone function against the table of Decision 2; *Working* that turns *Slow* at 10 minutes without a request.

**R4. The tables and lists show it.**

- **Issues table of a milestone:** the State column shows the badge of `work`, else the item's state as today. The line is under the title. It links to the task page, or for *Needs you* to where you answer.
- **Lanes below the table:** the same badge and line. The hold's reason and the wait for other issues stay, and nothing is said twice.
- **Board:** the card shows the badge and the line instead of the stage and the spinning step. The *Needs you* column has only issues with *Needs you*. Failed and blocked ones without an Inbox item are in *In progress*. The columns' top edges follow Decision 2: purple, orange, purple for *CI* and grey for *Review*.
- **In progress table of a project:** the line of Decision 8 is under the title, for example *Slow: one command for 12m on #1343 · 2 runs*. A paused milestone shows it only for *Needs you* or a run, since its reason is there already. A milestone that waits for its turn has no line.
- **Loose issues queue:** a row *Working* takes the badge and the line of its issue. The badges *Needs you*, *Left by an owner*, *Operator on it* and *Next* and their texts stay.
- **Now & next**, on the Overview, the project and the milestone page: each running or waiting row has a dot and the line with its word. The sections and their counts stay. The headers of the Cockpit's threads use the same line.
- **Issue page:** the eyebrow is the state of `work`, with the line below the title.
- **Overview cards and the running issues in the headers:** the same words, *Slow* and *Overdue* included.
- Colour is never the only sign: a word stands next to every dot.
- Times count up without a request. Tables follow a run's activity at most every 30 seconds, through the answers that reload for it today. The list of milestones (`GET /api/v1/milestones`), which reads the database, is not loaded more often: the In progress table takes `work` from the project's answer.
- At 375 px the line wraps under the title and nothing scrolls sideways.

Tests, browser checks at every width, light and dark, with the axe check:
- A milestone with one issue each in working, slow, overdue, waiting for CI, held, failed, needs you, merged and not started: the issues table, the lanes and the Board.
- The In progress table with a running, a paused and a waiting milestone, one of them with a question.
- The loose issues queue, *Now & next* on its three pages, and the issue page.
- The row of an issue that is merged or has not started has no line.

**R5. The map shows it.**

- Issue cards show the badge's word and the line of R3 instead of the fixed sentence of the stage.
- Agent circles are *Working*, *Slow* or *Overdue*, and show the last sign of progress from the third step on (`step > 2` in `MapCardView.vue`), where they show their facts.
- *Slow* is purple. A project that needs you is orange with the word *Needs you* (Decision 7).
- A card that needs you has the word *Needs you* in its badge at every step and in the list.
- Milestone cards show the milestone's `work` as the fact *Now*.
- Skipped and closed issues are grey.
- The list shows the same words, colours and lines.
- *N need you* counts and visits the same cards as today.

Tests: `web/test/map.test.mjs` for each kind of card and state; `web/e2e/map.spec.ts` with a slow agent, an overdue one and a project that needs you, on the map and in the list.

**R6. One state in all places.** A browser check opens one project with a slow run and reads the state in the sidebar, on the Overview, in the In progress table, in the issues table, in *Now & next*, on the issue page and on the map. The word and the colour are the same everywhere. Extend `web/e2e/project-state.spec.ts`.

### Docs

**R7. Docs.**

- `docs/guides/desk.md`: the table of states gets a column for the colour and names the places. The page has 392 lines and its cap is 400, so change lines instead of adding them, or move a part to another page.
- `docs/guides/live-map.md`: the table of colours. *Slow* is purple, and a project that needs you is orange.
- `docs/guides/loose-issues.md`: the badges and the line of a row at work.
- `docs/reference/project-state.md`: `work` with an example, its states, the new kinds of waiting and `step`.
- `docs/reference/desk-api.md`: name `work` in the rows of the endpoints that have it. The page is at its cap of 400 lines, so edit the rows only.
- `docs/contributing/web-ui.md`: the section *Project state* says which module holds the words and colours and lists the places. Keep its heading, because other sections link to it. Correct every other section that names an old colour or word.
- New screenshots of the sidebar, the Overview, the milestone's issues, the project page and the map (`make docs-screenshots`).
- `docs/specs/desk-one-state.spec.md` with a steering log, and its line in `docs/specs/README.md`. Do not rewrite `desk-live-map.spec.md` or `slow-or-hung-commands.spec.md`.

Done when `go test ./internal/docscheck/` passes.

### This repository's areas file

**R8. Keep `.ai-operator/areas.yaml` current.**

- Add an area "Live map" with `web/src/views/Map.vue`, `web/src/map`, `web/src/ui/MapCanvas.vue` and `internal/ui/map*.go`.
- Add the module of R3, `web/src/projectState.ts` and `internal/ui/project_state.go` to "Desk Overview and Inbox".
- Keep every description within 200 characters.

Done when `go test ./internal/planarea/` passes.

## Constraints

House rules:

- One merge request per release. Split a release only when a part is risky and needs a review of its own, or must be merged in another repository first.
- When a requirement has to be narrowed, open a follow-up issue for the rest and say so in the steering log.
- Run `make generate manifests` after changing API types and `make ts-types` after changing view structs; the CI drift job fails on stale files.

For this milestone:

- Commits that can be read one by one: the server's state, the words and colours, the tables, the map, the docs.
- No CRD change, no new permission, no new setting and no new dependency.
- When a run is slow or overdue, and what the pilot does about it, stays as it is.
- Fields that the API has today stay. `work` is added next to them.
- `GET /projects` gets no slower (`BenchmarkProjects`), and building the map stays under 20 ms (`BenchmarkMap`).
- Nuxt UI first, a green axe check, one vertical scroller per page, and no raised bundle cap. If a cap breaks, say so in the merge request instead of raising it.
- Titles, steps, hold reasons and questions are untrusted and shown as text, or as today's markdown without HTML.
- An existing test may change only where it names an old colour, an old word or the Board's old column. The merge request lists these tests.
- No test asserts real time.
- Before pushing, follow `CLAUDE.md`: the tests of the changed packages, `git add -A && mise run check`, and the steps for `web/` changes. The agent container may not be able to start Chromium (#1265). In that case say in the merge request which browser checks did not run and rely on CI, and open a follow-up issue for the screenshots.

## Non-goals

- Acting on the map: answering, chatting, planning or pausing there. That is release 2 of the map and gets its own milestone.
- New states for plans, research, jobs, dependency updates and lessons.
- The Timeline and the charts on the Metrics page. They show how time was spent, not what happens now, and keep their colours.
- The words and rules of the project's state, apart from its colours.
- Showing the command in a table or in the sidebar.
- An estimate of when an issue or a milestone is done.
- Sorting or filtering the tables by state.
- Changing what lands in the Inbox.

## Acceptance

1. **Issues table.** On a milestone with an issue whose command has run for 12 minutes, the issue's row says *Slow* in purple with *One command for 12m* and the last sign of progress. (Goals 1, 2)
2. **Same everywhere.** That issue is *Slow* in purple in the sidebar, on the Overview, in the In progress table, on the Board, in *Now & next*, on its issue page and on the map. (Goal 2)
3. **Overdue.** When the command becomes overdue, all these places turn red and say that the pilot looks at it. (Goals 1, 2)
4. **Waiting.** After the push the row says *Waiting* in grey, with CI and for how long. (Goal 1)
5. **Orange means you.** With one paused milestone that waits for no owner and one issue with a question, only the issue, its project and the counts of what needs you are orange. The paused milestone is grey. (Goal 3)
6. **Failed is not needs you.** An issue whose run failed and that the pilot handles is *Failed* in red and in the Board's *In progress* column. Once it is in the Inbox, it moves to *Needs you* and turns orange. (Goals 1, 3)
7. **Quiet rows.** In a milestone with 20 merged issues and one at work, only the one at work has a second line. (Goal 4)
8. **In progress table.** A milestone with two runs, one of them overdue, keeps its badge *Running* and names the overdue issue below its title. (Goals 1, 2)
9. **Map.** An agent's circle shows *active 20s ago* when you zoom in. A project with an open question is orange with the word *Needs you*, on the map and in the list. (Goals 1–3)
10. **Phone.** At 375 px every line wraps under its title and no page scrolls sideways. (Goal 1)

/agent spec
/agent autopilot

## Steering log

- **R1, a failure behind a hold:** the autopilot holds an issue because its run
  failed. The issue is *Failed* then, not *Waiting: held*, while its last run
  really failed. Otherwise no failed issue on autopilot would ever be red.
- **R1, more fields:** `work.failed` has the kind of the failure and its time, and
  a run also has `stepSince`. The lines need them. The rows of the Overview and
  its held and waiting issues have `work` too, for *Now & next*.
- **R1, a milestone's turn:** a milestone behind another waits for its turn
  whatever limit it would run into, and its row has no line.
- **R1, a skipped issue** or one that left the loose issues queue has `work` only
  while it still runs or is in the Inbox, so that the Board agrees with the
  Inbox (review).
- **R3, how far orange goes:** the rule covers runs, issues, milestones, releases
  and pipelines. Limits, forms and notices keep the `warning` tone.
- **R3, a used budget** is grey unless it is in the Inbox.
- **R4, thread headers:** the Cockpit has no header per thread. The line shows
  next to the issue filter, for an issue whose run is live, and like the live
  transcript only with the `transcript` grant.
- **R4, lanes:** in the *Waiting* lane a row has the line only when it says more
  than the lane, such as a usage limit that holds back the first run. The lane
  then does not say *for a free slot* (review).
- **R4, links:** a Board card stays one link to its task. A milestone's line is
  text: its title is the link.
- **R5, circles:** the arcs around an agent say that it works. From the second
  step any other state, also *Slow*, is a word too, so the colour is not the only
  sign. A card that needs you has its own state as a fact.
- **R5, the map's new look** was merged while this was built. Its cards take
  their words and colours from here: *Slow* is purple, a project that needs you is
  orange, and an issue in work and its agent show the line of the run, as on the
  other pages.
- **R7, screenshots:** not rendered. Chromium does not start in the agent's
  container (#1265). They need a follow-up issue: `make docs-screenshots` on a
  machine with Chromium and `cwebp`.
- **Constraints, 20 ms for the map:** not shown. `BenchmarkMap` took 61 to 65 ms
  before and 33 to 46 ms after on the agent's shared node. It got faster, but
  the limit has to be checked on another machine.
- **Decision 2, *In CI* (2026-12-31):** an issue that only waits for the pipeline of
  its push is purple, with the word *In CI*, no longer grey and *Waiting*. The
  owner decided it with [the living map](desk-live-map.spec.md#the-living-map).
  The answer of the server stays `waiting` with the wait `ci`; `shownState` in
  `workState.ts` turns it into `inCI`.
- **R7, screenshots (2027-01-01, #1298):** rendered now, in an agent pod with Chromium. The sidebar,
  the Overview, the milestone's issues, the project page and the map show the states and
  colours of this spec. The entry above is settled, without a follow-up issue.
