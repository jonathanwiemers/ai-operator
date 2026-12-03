# Renovate merge requests that are harmless or need a small fix get merged, and risky ones wait for you

Status: the milestone's spec as built, run by autopilot. Narrowed
requirements and in-flight changes go into the
[Steering log](#steering-log). The behaviour is in the
[guide](../guides/dependency-updates.md); when this file and the docs
disagree, the docs win.

## Goal

1. A Renovate merge request assessed as **Harmless** or **Same behaviour**
   merges without anyone stepping in, through the loose issues queue's merge
   gate: CI green and review clean. A needed code change and up to 3 extra
   bumps land in the same merge. Renovate's merge request then shows merged,
   or is closed with a note naming the one that landed it.
2. A **Risky** or **Doesn't make sense** one, or one whose fix grows past
   `houseRules.maxMRLines`, waits for an owner, with the reason in the Inbox
   and on the Dependencies page. **Go ahead** hands it to the queue; **Close
   MR** closes it with a note.
3. A merged fix that bumped a dependency with its own open Renovate merge
   request closes that one as superseded.
4. The Dependencies page and tab show where each merge request stands.

## Decisions (locked)

1. **Fixes land through the loose issues queue**, as an issue "Update ‹title›
   (Renovate !N)" the operator takes itself. The run branches from the
   assessed head into `agent/renovate-N`. Rejected: pushing to `renovate/`
   branches.
2. **Harmless goes the same way**, and its run may add no commit. Rejected:
   merging Renovate's merge request directly.
3. **What merges alone**: Harmless and Same behaviour, through the gate. A fix
   over `maxMRLines`, or one that changes behaviour, is held.
4. **Extra bumps**: at most 3, from the assessment's list. Afterwards the
   open Renovate merge requests of the bumped dependencies are closed
   ("Superseded by !N"), by the assessment's matching rule.
5. **After the merge**, a still-open Renovate merge request is closed
   ("Landed in !N").
6. **Waiting merge requests reach owners** in the Inbox; Go ahead, Close MR
   and Dismiss, in the Desk and as `/agent renovate go|close !N`.
7. **Needs the queue**: with it off, nothing is handed over.
8. **A new head while in work** does not change the run; it is assessed on its
   own.

## Requirements

- **R1** The entry fields `issue`, `landedMR`, `handover`, `waitingReason`.
- **R2** The hand-over, once per merge request.
- **R3** An implement run from a base commit, with no commit of its own
  allowed.
- **R4** Holding a fix that grew.
- **R5** Closing after the merge.
- **R6** The commands and the operator side of the buttons.
- **R7** The Inbox entry and the routes of the UI server.
- **R8** The *State* column, row menu, queue note and sidebar badge.
- **R9** The docs: the [guide](../guides/dependency-updates.md), the
  [loose issues guide](../guides/loose-issues.md), the
  [commands](../reference/commands.md), the
  [status reference](../reference/status-and-history.md), the
  [internals](../contributing/dependency-updates.md) and this spec.

## Non-goals

- Changing `renovate.json` or Renovate's own automerge settings.
- Merging Risky merge requests without an owner, or raising their line cap.
- Grouping several Renovate merge requests beyond the extra bumps.
- Companion repositories and bots other than Renovate.

## Steering log

- 2026-12-03 #971 (R9): docs only. The internals went into a section of
  `contributing/dependency-updates.md`. No requirement was narrowed and no
  follow-up is open.
