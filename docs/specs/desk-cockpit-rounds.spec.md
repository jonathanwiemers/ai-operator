# Desk: Cockpit steps group what belongs together

Status: the milestone's spec, run by autopilot. The milestone description in
GitLab holds the full text, with its background and file references. This
file keeps the goal, the decisions, the requirements, the acceptance and the
[Steering log](#steering-log). It extends Decision 5 of
[Desk: one scroll, newest first](desk-chat-feed.spec.md) and Decision 2 of
[Desk: every Cockpit step shows its state](desk-cockpit-step-badges.spec.md).
The code is described in
[Web UI development](../contributing/web-ui.md#cockpit-feed).

## Goal

1. On a milestone's and a project's Cockpit, each round of an issue is one
   step. A round runs from one agent run up to the next and holds the run,
   its pushes, CI, reviews, holds and lifts, the pilot's actions, questions,
   problems, decisions and the merge. Its line reads like "#919 · round 2:
   1 push, 2 CI rounds, review clean, held, lifted, merged".
2. A release (decided, started, ended), a pause (paused to resumed) and a
   question outside any issue are one step each.
3. A milestone's finish (*Autopilot done*, the final release, the
   retrospective and the pilot's notes on the tracking issue) is one step.
4. An opened grouped step shows one line per part, oldest first: actor,
   summary, badge and time. Each part opens to its card.
5. A grouped step that holds something waiting for you shows *needs you* as
   its first badge, then the run, CI and review badges, then *held*,
   *merged*, *closed* or *skipped*.

## Decisions

3. **Rounds plus pairs.** An issue's events from one agent run to the next
   are a round; events that start and end one thing are a pair; the
   milestone's finish is one step. Rejected: pairs only, and one step per
   issue (the threads of the chat-feed spec's Decision 5).
4. **One line per part.** An opened step shows the actor, the first line of
   the part's summary, its badge and its time, oldest first. Each line opens
   to the part's `EventCard`.
5. **Open needs join their group.** An open problem, an open prompt and an
   open proposal stay in their group, which shows *needs you* first.
6. **Which Cockpits.** The milestone and project Cockpits group; the
   Overview keeps its per-project fold.
7. **The line.** A round reads `#<issue> · round <n>: <parts>`: counts
   (pushes, CI rounds, the review's verdict, checkpoints; no runs), then the
   badge words of the other kinds in time order, a repeated word once. A
   pair's or the finish's line names the thing and its newest part's badge.
9. **What makes a round.** One (project, milestone, issue); it starts at a
   `run.started` and holds the later round kinds up to the next one; events
   before the first loaded run form a round of their own. The kinds are in
   `roundKind` in `web/src/stream.ts`. The number is the `runCount` of the
   round's `run.finished`, a running round takes the previous number + 1,
   else it has none. Loaded runs are never counted.
10. **What stays alone.** Owner messages with their answers, comment threads
    outside the finish, events of the tracking issue outside the finish and
    the pairs, and runtime events without an issue (they still fold).
11. **Pairs and the finish.** Releases pair by `releaseID`, a pause runs
    from `autopilot.paused` through the next `autopilot.resumed`, prompts
    without an issue pair by `promptID`. The finish starts at `autopilot`
    phase `Done` and holds the final release, the retrospective and the
    bot's notes on the tracking issue. A part is in one step only; the
    finish wins over a release pair.
12. **In the page.** The step type is `story` with its `parts`; its key
    comes from the first part; it sorts by its newest part; the issue filter
    keeps an issue's rounds; an `#event-<id>` link opens the step and the
    part; *Expand all* opens steps, not parts.

## Requirements

- **R1, R2** `cockpitFeed` builds rounds, pairs and the finish for the
  milestone and project scopes, and stays pure; scope `all` is unchanged.
- **R3** `stepSummary`, `stepBadges`, `partLine`, `stepVersion` and
  `holdsEvent` handle `story` steps.
- **R4** `CockpitStep.vue` renders the part lines as `UCollapsible`s;
  `Cockpit.vue` reveals the part of an `#event-<id>` link. No inner scroll;
  the axe check stays green.
- **R5** The Cockpit guide, the glossary, the web-ui section, this spec and
  notes in the two earlier specs.

## Acceptance

1. Where #919 ran twice, the Cockpit shows two steps for it, with no
   separate steps for its hold, lift or merge.
2. A release is one step, and a pause with its resume is one step.
3. On a done milestone the finish is one step at the top.
4. Opening a round shows its part lines, oldest first; opening a part shows
   its card; a `#event-<id>` link to a CI event opens both.
5. A round with an open question shows *needs you* first; answering removes
   it and the step keeps its place.
6. The Overview's Cockpit shows the same steps as before.

## Steering log

- 2026-12-05 `cockpit-rounds-docs` (R5, #987): the guide, the glossary, the
  web-ui section and this spec describe what the earlier merge requests of
  the milestone built. None of them reported a narrowing in its description,
  and no follow-up issue was opened: none.
