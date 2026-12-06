# Desk: one scroll, newest first, and a Cockpit that reads like a chat of steps

Status: the milestone's spec, run by autopilot. The milestone description in
GitLab holds the full text, with its background and file references; this
file keeps the goal, the decisions, the requirements, the constraints and
the acceptance, and the [Steering log](#steering-log). It builds on
[Desk: the Cockpit newest first by issue](desk-cockpit-now-and-next.spec.md)
and replaces its Decisions 2 and 3. The rules are in
[Web UI development](../contributing/web-ui.md#scrolling-and-order).
[Desk: every Cockpit step shows its state](desk-cockpit-step-badges.spec.md)
extends its Decision 6: every step line has a state badge, and a comment
step names who wrote its newest comment.
[Desk: Cockpit steps group what belongs together](desk-cockpit-rounds.spec.md)
extends its Decision 5: steps now group an issue's round, a release, a pause
and the milestone's finish, while there are still no threads per issue.

## Goal

1. On every Desk page and subpage, the page body is the only thing that
   scrolls up and down. No card, pane, chat or log inside it has its own
   vertical scroll.
2. Every chat follows the same rules: the text box at the top and not
   pinned, the newest message under it, older ones going down, *Show older*
   at the bottom.
3. Every list that grows over time shows its newest 20 entries first and
   loads more with *Show older*.
4. A milestone's Cockpit is one feed of steps, newest first. Each step is
   one line: who acted, a short summary, the issue and the time. A message
   you send shows its state under it, and the pilot's answer appears under
   it without a reload.
5. A *Where it stands* card under the text box says what the milestone is
   doing and what it waits for, with the remedy buttons of the top need.
6. `CLAUDE.md` and `docs/contributing/web-ui.md` state these rules, and
   `npm test` fails on a new inner scroll area.

## Decisions

1. **One vertical scroller per page.** The page body scrolls; the page header
   and the tab row may stay above it. Exceptions: menus, list boxes, the
   search palette, the nav rail, slide-over sheets, dialogs and a text box
   growing with its text. Sideways scroll of wide tables and the Timeline
   stays. Long content is cut with *Show more* or *Show older*.
2. **One chat order everywhere.** `DeskChat` turns around: text box first,
   not sticky, newest message under it, *Show older* at the bottom.
3. **Logs keep time order.** `TaskLogs` and `LiveTranscript` stay oldest
   first, show the last 200 lines and *Show earlier lines* above them.
4. **Page size 20.** New entries that arrive while you read go in at the top;
   scrolled down, the page does not move and a "N new" button appears.
5. **The Cockpit is one feed by time**, replacing the issue threads.
6. **A step is one line, closed by default**; expanding shows the event card.
7. **Your message and its answer stay together**, with a state line.
8. **Where it stands.** One card under the text box replaces `MilestoneNeeds`.
9. **Which pages get the feed.** The milestone, project and Overview Cockpits.
10. **The rules are written down and checked** by the `raw-scroll` check.

## Requirements

- **R1** The `raw-scroll` check with its allow-list, first as a report; no
  inner scroll in `Conversation`, `PromptCard`, `ChartTable` and
  `PlanDraftTab`.
- **R2** `TaskLogs` and `LiveTranscript` without their own scroll.
- **R3** `DeskChat` newest first. **R4** The plan, issue, problem and task
  pages without fixed-height chat boxes or sticky panes.
- **R5** Growing lists with 20 entries and *Show older*.
- **R6** `cockpitFeed(events)` in `stream.ts`. **R7** `CockpitStep.vue`.
- **R8** `WhereItStands.vue`. **R9** The project and Overview Cockpits on
  the feed.
- **R10** `CLAUDE.md`, the web-ui section and the user pages.

## Constraints

- Under 300 production lines per merge request.
- Nuxt UI components wherever one fits; the `raw-control` and axe checks stay
  green.
- No new dependencies, routes or API changes. Old URLs keep working.

## Acceptance

1. At 1280 px and 390 px the mouse wheel anywhere scrolls the page, never a
   box inside it.
2. The plan, problem and issue pages show the text box at the top, the
   newest message under it, 20 messages and *Show older*.
3. The project Decisions tab shows 20 cards and *Show older*.
4. A running milestone's Cockpit shows one line per step.
5. A sent message shows "Sent", then the answer under it.
6. A paused milestone's *Where it stands* card has the remedy buttons.
7. Adding `max-h-60 overflow-y-auto` to a card makes the `raw-scroll` check
   point at the web-ui section.

## Steering log

- R5 (#942): the Decisions tabs, the Inbox (Open and Handled), the Plans
  list and the research runs show the newest 20 with *Show older*. The
  "N new" button is wired on the Decisions tabs only; the Inbox, Plans and
  research rows have no stable entry keys yet, so their live arrivals still
  land at the top without the button. Decisions keep the server's order
  (plan order, then ID), as the issue says to keep each list's order.
- 2026-12-03 `cockpit-steps` (R7, #944): the Cockpit renders `cockpitFeed`
  as `CockpitStep` lines on all three Cockpits; `CockpitThread`,
  `CockpitConversation`, `CockpitItem` and `cockpitThreads` are gone. The
  thread header's issue title, state and running step went with the
  threads; the Live transcript of a running issue moved under the issue
  filter's chip (`#issue-<iid>?live=1` still opens it). A step shows the
  clock time, as the event cards do, not a relative time. The Overview has
  no issue filter until R9's project chips, as issue numbers repeat across
  projects.
- 2026-12-03 `where-it-stands` (R8, #945): `WhereItStands` replaces
  `MilestoneNeeds` on the milestone and project Cockpits. The card lists
  open needs only; resolved problems keep their problem pages (old links
  and the feed lead there) but have no list of their own any more. The
  plain Cockpit opens no thread; the problem route shows the card, then
  the thread in the page flow.
- 2026-12-03 `desk-rules-docs` (R10, #947): `CLAUDE.md`, the web-ui
  "Scrolling and order" section, the milestone-spec template and the
  Desk guides carry the rules. R1 (`afb5dd62`), R2 (`d764d47f`), R3
  (`8874ee81`), R4 (`1f64c856`) and R6 (`96ecb57e`) landed as specified; the
  `raw-scroll` check went from a report to enforced with R4. R9 landed in
  `53fbe30e`: project and Overview steps carry milestone and project chips
  that link; they are no filter, so the Overview still has no issue filter,
  as issue numbers repeat across projects.
- 2026-12-06: the milestone "Desk: the newest chat message sits right under
  the text box" ([spec](desk-chat-newest-first.spec.md)) replaced Decision
  7's pairing for `DeskChat`: every message is its own entry, newest first,
  and an answer is no longer under its message. The Cockpit keeps its
  message steps with the answers inside.
- Docs screenshots (R10): not retaken here. The Cockpit screenshots of the
  docs show the Desk after the earlier milestone issues; run
  `make docs-screenshots` in an `agent-web` pod to refresh them.
