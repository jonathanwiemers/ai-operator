# Desk: the newest chat message sits right under the text box

Status: the milestone's spec, run by autopilot. The milestone description in
GitLab holds the full text, with its background and file references; this
file keeps the goal, the decisions, the requirements, the constraints and
the acceptance, and the [Steering log](#steering-log). It replaces
Decision 7 of [Desk: one scroll, newest first, and a Cockpit that reads like
a chat of steps](desk-chat-feed.spec.md) for `DeskChat`. The rules are in
[Web UI development](../contributing/web-ui.md#deskchat).

## Goal

1. In every Desk chat, the newest message sits directly under the text box.
   On the plan page, after the planner answers, the order from the top is
   the text box, the planner's answer, your message, the answer before that,
   your message before that, and so on. The newest message is never at the
   bottom of a block.
2. While an answer is on its way, "Planner is writing…" (or "Pilot is
   writing…") sits directly under the text box, above your message.
3. Your message keeps its state line (*Sent*, *Planner picked it up*,
   *Answered*). An answer that does not sit directly above the message it
   answers shows one quote line, "Answer to: <first sentence of that
   message>", so you can still tell what it answers.
4. This holds on the plan page, the problem page, the issue page and a
   task's Conversation. The Cockpit feed does not change.

## Decisions

1. **Flat, newest first.** Every message is its own entry. Entries sort
   newest first by time; of the same time, the later one comes first. An
   answer is no longer nested or indented under the message it answers. It
   is a normal assistant message on the left. This replaces the pairing of
   Decision 7 of the [chat feed spec](desk-chat-feed.spec.md) for every chat
   on `DeskChat`. The state line stays under your message. Rejected: pairs
   with the answer above your message (an answer to an older message would
   lift the whole pair); today's pairs with the answer below.
2. **Every chat on DeskChat.** The plan page, the problem page, the issue
   page and a task's Conversation all get the flat order, because the
   change is inside `chatEntries` and `DeskChat`. Callers keep their props
   and slots. Rejected: the plan chat only.
3. **The Cockpit stays as it is.** Its steps are closed one-line entries,
   and a message step keeps its answers inside it. `cockpitFeed` and
   `CockpitStep` do not change. Rejected: splitting message and answer into
   separate steps.
4. **The page counts messages.** *Show older* shows 20 more messages, not
   20 pairs. The newest 20 messages show first (`PAGE_SIZE`). `PlanChat`
   keeps loading its newest 100. Rejected: keeping a pair-based count.
5. **The quote line.** An assistant answer shows one dimmed line above its
   text, "Answer to: <firstSentence of the question, max 80 characters>". It
   shows only when the answer's `replyTo` names a loaded owner message that
   is not the entry directly below it. An answer paired by adjacency (no
   `replyTo`) never gets one. The line has no link. Rejected: a jump link to
   the question; a quote on every answer.

## Requirements

- **R1** The flat chat order in `chatEntries` and `DeskChat`: one entry per
  message, newest first; an answered flag by `replyTo` or adjacency for the
  state line; the quote text of Decision 5; the typing indicator on top,
  directly under the text box, keeping `data-chat-typing`; an entry's
  version is its key, so a new answer counts as 1 in "N new". Props, slots,
  `data-entry-key`, `data-chat-state`, the announcer and *Show older* keep
  working. Unit tests in `web/test/chatView.test.mjs`, e2e checks on the
  plan page (`desk-chat-order.spec.ts`) and the problem page.
- **R2** Docs: the DeskChat *Entries* bullet and the UI-kit row in the
  web-ui page, the plan-page and problem-page passages of the Desk guides,
  this spec with its line in the specs index, and a steering note in the
  chat feed spec. `go test ./internal/docscheck/`.

## Constraints

- Under 300 production lines per merge request; tests, generated files and
  docs do not count.
- When a requirement has to be narrowed, open a follow-up issue for the rest
  and say so in the steering log.
- Nuxt UI components (`UChatMessage`, `UChatShimmer`); no new custom
  component. The `raw-control`, `raw-scroll` and axe checks stay green.
- Keep the house order: text box first and not pinned, newest first, 20
  entries, *Show older* at the bottom; one vertical scroller, the page body.
- No API, Go or server change. No new dependencies. `DeskChat`'s props and
  slots stay as they are, so callers do not change.
- `cockpitFeed`, `CockpitStep` and the Cockpit pages do not change.

## Non-goals

- The Cockpit feed and its message steps (Decision 3).
- Logs and live transcripts. They stay oldest first.
- A jump link from the quote line to the question, or threading replies.
- Changing how many messages `PlanChat` loads or polls.
- A reply button on any message that sets `replyTo` from the Desk. That is a
  later milestone.

## Acceptance

1. **Plan page.** On a plan with three earlier exchanges, you send "Split R3
   in two". Right under the text box, "Planner is writing…" shows above your
   message, and your message shows "Sent", then "Planner picked it up". When
   the planner answers, its answer is the first entry under the text box,
   your message with "Answered" is below it, and then the previous answer.
   No reload is needed.
2. **Show older.** On a plan chat with 30 messages, 20 messages show and
   *Show older* shows the other 10.
3. **Late answer.** On a problem page you send two messages, A then B. The
   pilot answers B, then A. The answer to A is on top with "Answer to: <A's
   first sentence>". The answer to B, directly above B, has no quote line.
4. **Other chats.** On an issue page and a task's Conversation, the newest
   message is the first entry under the text box.
5. **Cockpit unchanged.** On a milestone Cockpit, a message you send is
   still one step with the pilot's answer inside it.
6. **Scrolled down.** On a plan chat scrolled past the first entry, an
   arriving answer keeps the page in place and shows "1 new". A click on it
   brings you to the text box with the answer under it.

## Steering log

- 2026-12-06 R1 (#989): `chatEntries` returns one entry per message, newest
  first, and `DeskChat` renders them flat, with the typing indicator on top
  and the quote line above a late answer (commit `2575ba6c`). Landed as
  specified; no requirement was narrowed and no follow-up issue was opened.
- 2026-12-06 R2 (#990): the web-ui DeskChat *Entries* bullet and UI-kit row,
  the plan-page and problem-page passages of the Desk guides, this spec and
  its index line, and a steering note in the chat feed spec. The Cockpit
  passages keep describing a message step with its answers inside, as
  Decision 3 says. Not narrowed.
