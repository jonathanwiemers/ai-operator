# Desk: see your conversation with the queue's pilot, and each queue problem's history, on the Loose issues tab

Status: built. Narrowed requirements go into the
[Steering log](#steering-log).

## Goal

1. On a project's **Loose issues** tab, an owner who sends a message to the
   queue's pilot sees it right under the composer. A typing indicator shows
   while the pilot works on an answer, and the answer appears in the same
   place. The tab no longer says "The pilot answers on its task page".
2. The conversation reads like every Desk chat: newest first, 20 entries,
   *Show older* at the bottom. Accept, Reject and answered questions each show
   as one short line, for example "You accepted P3".
3. In a project's Cockpit and in the Overview's Cockpit, a pilot chat step
   says whose pilot it was: a *Loose issues* chip for the queue's pilot, the
   `%iid` chip for a milestone's pilot.
4. Each problem card on the Loose issues tab has a *History* button. It opens
   the problem's thread under the card: the issue's events since it got
   stuck, and the chat with the pilot about it. An owner can write to the
   pilot about the problem from there (closes #864).
5. The queue's pilot answers Desk messages knowing the queue's current state,
   and the facts of the issue when a message is about a problem.

## Decisions (locked)

1. **D1. The conversation shows on the Loose issues tab, under the
   composer, using `DeskChat`.** It reads the pilot task's chat, newest
   first, 20 entries, *Show older* paging back with `before`. A typing
   indicator shows from a send until the pilot's reply arrives, for at most 5
   minutes, as in the milestone Cockpit. Rejected: a composer for the queue's
   pilot in the project Cockpit, and copying Desk turns to the
   `🤖 Loose issues` issue.
2. **D2. Pilot chat steps in the Cockpit say whose pilot they are.** Stream
   events whose task is the Queue task or its pilot get `queue: true`. Chat
   events get the `milestoneIID` of their task's milestone. `CockpitStep`
   shows a *Loose issues* chip for `queue` and the `%iid` chip for a
   milestone. Rejected: only the Loose issues chip, and no Cockpit change.
3. **D3. Commands show as one short line each.** `accept`, `reject`,
   `answer` and any other command become "You accepted P3", "You rejected
   P3", "You answered Q4: B" and "You sent `<cmd>`". An error reply of the
   operator ends the line with "failed: <first sentence>". Rejected: hiding
   commands, which leaves no record of a decision once its card is gone.
4. **D4. Each queue problem card gets its thread (#864).** A *History*
   button opens the thread under the card and closes it again. It shows the
   issue's events, the chat of the issue's tasks, and the queue pilot's
   `problem: #N` messages with their replies. Owners get a text box that
   sends `problem: #N` to the queue's pilot. Rejected: a problem page of its
   own for the queue.
5. **D5. The queue pilot's Desk chat turns get the queue's state and the
   problem's facts.** In `chatTurn`, the queue's pilot is treated like a
   milestone pilot, with `queuePilotState` in place of `pilotState`. Rejected:
   chat turns without state.
6. **D6. Queue problem threads are built live from the Queue task, not
   stored.** A thread exists while the issue is open with a card, and starts
   one minute before it got stuck. No `desk_problems` rows are written for the
   queue. Rejected: recording `problem.opened` for the Queue task.
7. **D7. The existing `Composer` stays as the text box**, in `DeskChat`'s
   `prompt` slot, so the queue's pilot keeps *interrupt*. Read-only viewers
   see the conversation and the read-only line.

## Non-goals

- No composer for the queue's pilot in the project Cockpit, and no copying
  of Desk turns to GitLab.
- No stored `desk_problems` rows for the queue, and no list of resolved
  queue problems.
- No change to who may write to the queue's pilot.
- No chat on the task page again.

## Steering log

- R4, the conversation on the tab, was implemented by #1047 (commit "the
  conversation with the queue's pilot under the composer").
- R1, the queue pilot's chat turns read the queue's state, by #1048.
- R2 and R5, `queue` and `milestoneIID` on stream events and the Cockpit's
  place chips, by #1049.
- R3, the thread route for an open queue problem, by #1050.
- R6, the *History* button on each problem card, by #1051 (closes #864).
- R7, these docs and this spec, by #1052.
- No requirement was narrowed, so there is no follow-up issue.
