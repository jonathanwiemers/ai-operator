# Desk: every Cockpit step shows its state, and the pilot's comments say Pilot

Status: the milestone's spec, run by autopilot. The milestone description in
GitLab holds the full text, with its background and file references. This
file keeps the goal, the decisions, the requirements, the constraints, the
acceptance and the [Steering log](#steering-log). It extends Decision 6 of
[Desk: one scroll, newest first](desk-chat-feed.spec.md) (a step is one
line). The code is described in
[Web UI development](../contributing/web-ui.md#cockpit).

[Desk: Cockpit steps group what belongs together](desk-cockpit-rounds.spec.md)
extends its Decision 2: a story step's badges run *needs you* first, then
run, CI and review, then the ending (*merged*, *closed*, *skipped* or
*held*).

## Goal

1. Every step in the milestone, project and Overview Cockpits has a state
   badge on its line. It names the step's state in the words and colour of
   the step's card, or the step's kind in a neutral tone when it has no
   state.
2. A folded step that mixes runs, CI and reviews shows one badge per
   outcome, for example "Failed · failed · 2 findings".
3. A step of GitLab comments names who wrote the newest comment: **Pilot**
   for the operator's bot account, **You** for your own account, and
   **@username** for anyone else.
4. A comment step's line shows what the newest comment says
   ("🧭 Retrospective · 3 comments").
5. A folded step that holds only a finished run says "1 run", not
   "1 event".

## Decisions

1. **Every step has a badge.** A step without a state shows its kind in the
   neutral tone: "comment", "decision", "proposal" or "message".
2. **Groups show one badge per outcome kind**, in a fixed order: run, CI,
   review. A group with none of these shows its newest event's badge.
3. **A comment step's actor is the author of its newest comment.** The bot
   account (`data.bot`) is `pilot`, the viewer's GitLab username is `you`,
   and anyone else is the new actor `person`, shown as `@<username>`.
4. **A comment step's summary is the newest comment**, followed by
   "· N comments" when there are several. A note without a body falls back
   to its server summary.
5. **A lone finished run counts as a run.** When a group has no
   `run.started`, its `run.finished` events count as runs. When both are
   present, only `run.started` counts.
6. **The comment summary is plain text.** Heading, list and quote markers,
   `**`, `__`, backticks and link syntax are removed; the link text and
   emoji stay. The line is cut at 120 characters with "…" and shown as
   text, never as HTML.
7. **One badge table, the card's words.** Each `StreamKind` maps to its
   badge in one `Record`, so a new kind fails the type check. Your message
   shows the state behind its state line.

## Requirements

- **R1** `stepBadges(step, ctx)` replaces `stepBadge`: one badge for an
  event, message or note thread, and one to three badges for a group.
- **R2** `CockpitStep.vue` renders every badge. The badges wrap with the
  chips below 760 px, and the axe check stays green.
- **R3** `cockpitFeed` takes `me`, and a `notes` step names its newest
  comment's author (Decision 3) with the summary of Decisions 4 and 6.
- **R4** `groupSummary` counts a lone `run.finished` as a run.
- **R5** The Cockpit guide, the glossary, the web-ui section, this spec and
  a note in [Desk: one scroll, newest first](desk-chat-feed.spec.md).

## Constraints

- Under 300 production lines per merge request.
- Web only: no Go change, no API or view change, no new stream kind, route
  or dependency.
- Nuxt UI wherever it fits. The `raw-control`, `raw-scroll` and axe checks
  stay green.
- The feed order, the folding, the issue filter, *Expand all*, the chips,
  the message state line, `EventCard` and `NoteThread` stay as they are.
- Comment bodies are untrusted: shown as text, never as HTML.

## Acceptance

1. On a running milestone's Cockpit every step line has a badge, for
   example "Operator · #919 held: CI is red" with *held*.
2. The project and Overview Cockpits are the same.
3. A folded step "#919 · 2 runs, 4 CI rounds, 2 pushes, review: 2 findings"
   shows *Failed*, *failed* and *2 findings*, in that order. A step of only
   pushes shows *pushed*.
4. The %72 thread on #920, which has three bot comments, reads
   "Pilot · 🧭 Retrospective · 3 comments" with *comment*. Your own comment
   shows "You", and another user's comment shows their `@name`.
5. The step "Agent #920 · 1 event" reads "#920 · 1 run" with *Succeeded*.
6. Adding a `StreamKind` without a badge row fails `make ui`.

## Steering log

- 2026-12-03 `cockpit-step-badges` (R1, R2, #973, `3c88d887`): the badge
  table `kindBadge` and `stepBadges` landed as specified. The opened cards
  are unchanged.
- 2026-12-03 `cockpit-comment-author` (R3, R4, R5, #974): comment steps
  name Pilot, You or `@name` with the newest comment through
  `commentLine`, and `groupSummary` counts a lone finished run. The docs
  shipped in the same merge request (D974-P4). Nothing was narrowed. The
  Overview still folds comments into project groups, as the spec's
  non-goals say.
