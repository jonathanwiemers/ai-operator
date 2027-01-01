# Desk: "Needs you" only when you are needed, and what is really going on otherwise

Status: approved by the owner on 2027-01-01, built in
[!1284](https://gitlab.com/jo.wiemers/ai-operator/-/merge_requests/1284) for issue #1294. Changes made
during the work are in the [Steering log](#steering-log).

## Goal

1. Orange and *Needs you* mean that something waits for a decision or a step that only an owner can take. Nothing else is orange, counted in the Inbox or sent as a notification.
2. A held issue whose cause is fixed, and whose pipeline still runs, says so: *In CI*, "Fixed, 1 of 11 jobs done". It no longer shows the old reason as if it still counted.
3. A milestone follows its issues. It says "#1383 is in CI, then #1384" instead of "paused, nothing can move" while something moves.
4. The pilot asks nothing about an issue while an agent or a pipeline still works on it.
5. Each thing that does need an owner says what to decide, what it blocks and how long it has waited.

## Background

File refs are at origin/main 5de87237, 2027-01-01. No other milestone is open.

**Builds on** !1283 ("Desk: an owner's answer takes effect, or says what is left to do"), on main since 5de87237, with the spec `docs/specs/desk-answers-take-effect.spec.md`. It added the to-do after an option done by hand (`HandOverToDo`, `problem.ToDo`, `InboxItem.toDo`), which stays in *Needs you* until it is done, and a failed plan turn with *Send again*. This milestone repeats none of it.

**What happened** in `jo.wiemers/Bloop` on 2027-01-01, with #1383 and !1743:

- #1383 was held since 2026-12-31 23:40 UTC: "1 blocking review findings remain on !1743". On 2027-01-01 an owner passed on what was missing, and the agent's second run fixed it. The new head was reviewed without a blocking finding, and its pipeline started at 13:49.
- At 13:56 the pilot asked Q4, "let it land on its own?", and recommended *Do nothing*. Its own summary said that the finding had been dealt with and that the hold ends by itself.
- Q4 handed the problem over (`handedOverFor: ownersChoice`). The issue, its project and the Inbox showed *Needs you*, and the milestone showed "nothing can move: every running issue is held".

**Why:**

- **The hold keeps its old reason.** It ends only when the merge gate passes, so reviewed and green (`resumeItem`, `internal/controller/autopilot_resume.go:238`). Until then the gate answers `gateCIUnfinished` (`internal/controller/autopilot_gate.go:128`), and nothing records that the cause is gone.
- **A new head is a new event.** The key of a hold's event ends with the pushed commit (`pilotEvents`, `internal/controller/pilot_events.go:69` and `:110`), so the push that fixed it woke the pilot to assess the old reason again.
- **The question alone hands over.** `handOverCause` checks prompts that only an owner answers before it checks whether something is under way (`internal/controller/problem_handover.go:37`). `waitsForOwner` counts a prompt as one when it "recommends no action" (`internal/controller/timed_answers.go:39`), which *Do nothing* always does.
- **A hand-over stays** until an owner acts or the problem ends.
- **Needs comes first in the views.** An Inbox item beats every other state (`issueState`, `internal/ui/work_state.go`, and `scopeState`, `internal/ui/project_state.go:207`). Without one, an issue in CI already shows as *In CI*, also while it is held. A milestone does not: its pause comes before its pipeline (`projectWait`, `internal/ui/project_state.go:376`).
- **The milestone's page works it out a second time,** in the browser: an open question without an announced answer counts as *needs you* there (`working` in `web/src/needsOpen.ts`).
- **Orange items say little.** The button on a map card shows the item's title or its reason (`asksFor`, `web/src/map/describe.ts:266`), which for a held issue is the cause and not the question. Which issues it blocks is known (`blocked`, `internal/problem/facts.go:118`) but is not in the item.
- **A plan whose turn failed** is called *Plan ready* in the Inbox and in its notification (`web/src/components/InboxList.vue:56`, `web/src/inboxNotify.ts:89`).

## Decisions (locked)

1. **The operator decides whether an owner is needed, and every view reads that.** The Inbox, the map, the Overview, the milestone's page and the notifications must never disagree. Rejected: hiding such items in the map only.
2. **"On its way" has one exact meaning:** the issue is held, the hold is one that a later run can end (`resumeWhenReady`), no run is pending, and the merge gate lacks only the end of the pipeline of the pushed head, or of a companion's. So the run succeeded, and the head is reviewed without blocking findings. Rejected: any running pipeline, since one can run while findings remain.
3. **The hold stays in place until the gate passes.** Only what is shown and asked changes. Nothing merges earlier. Rejected: ending the hold when the review is clean, which would hold again after a red pipeline and lose the time since the first hold.
4. **The badge is the existing *In CI*, in purple.** "Landing" already means that the merge itself runs. The old reason becomes one grey line: "Was held for 14 h: 1 blocking review finding". Rejected: a new state with a new colour.
5. **An issue on its way needs nobody.** A hand-over from before is taken back, and its open assessment is closed as superseded. If the pipeline then fails, the problem goes the normal way: the CI fix rounds, the pilot, and a hand-over when they cannot get further.
6. **A question that recommends doing nothing is no reason to hand over.** It stays open and can be answered under *The operator is on it*. If nothing moves for `pilot.escalateAfter` (2 h), the problem is handed over as today. With `escalateAfter: 0`, such a question is handed over at once as today, or nobody would hear of it. Rejected: dropping the question, since the owner may want the other option.
7. **Stuck still shows as stuck.** A milestone whose holds are all real, an owner's pause, a used-up budget and a pipeline that never starts look as they do today.
8. **No new state is stored for the milestone.** Its phase stays `Paused` while every running issue is held. The views say what moves.

## Requirements

### Operator (Go)

- **R1** At each poll the operator records on a hold whether the issue is on its way (Decision 2), with the time since when. It clears that when it no longer holds. The field is optional, and a hold without it behaves as today. Tests: each condition of Decision 2 alone missing; a companion whose pipeline still runs; a red pipeline; a new run; a new head; CI disabled.
- **R2** The pilot gets no event for a hold while the issue is on its way, or while a run that is neither stalled nor blocked works on it. The event comes at the next poll once that is over and the hold is still there, with the head and reason of that time. Events for a stalled run, a red default branch, a budget and a talk with the pilot are not held back. An assessment that was running when the issue got on its way posts no question. Tests: the sequence of #1383 from hold to merge without a question; the same with a pipeline that fails; a run that stalls.
- **R3** When an issue gets on its way, its hand-over is taken back, and open assessments about it are superseded with a reason of their own, which *Handled* shows as "the cause was fixed". Nobody gets a comment or a notification for it. A later failure of the same issue can be handed over again, with one new comment. A pipeline that has not started within `pilot.escalateAfter` is handed over as today. Tests: each of these, and a to-do by hand that is open at that moment, which ends with it.
- **R4** A question whose recommended option does nothing (`PromptOption.DoesNothing`) does not hand over by itself (Decision 6). A problem that is handed over for another reason still shows the question. Tests: with and without `escalateAfter`; after 2 h without progress; a question that recommends steps by hand, or that an owner opened again, which both still hand over; an open to-do, which stays in *Needs you*; a used-up budget.

### UI server (Go)

- **R5** An issue on its way has the state *waiting* with the wait `ci`, plus the fact that it was held, since when and why. The map, the milestone's rows, *Now and next* and the loose issues get the same answer. Tests: the same issue in each of these views; held and on its way; held for good; an older task without the field of R1.
- **R6** A milestone, and the loose issues queue, whose pause is only that every running issue is held (pause kind `stuck`, `problem.NoneOfItsOwn`) shows *In CI* while one of them is on its way. It names that issue and the next one that waits for it. Its project follows. With one issue on its way and another one handed over, the milestone needs you and still says what is in CI. An owner's pause always shows as a pause. Tests: each of these, on the map, the Overview and the milestone's page.
- **R7** An Inbox item about a problem has its open question, if there is one, and the issues it blocks. The time it waits counts from the hand-over. Tests: with and without a question; two questions; an issue that blocks none; nothing about a project the user may not see.

### Web

- **R8** The milestone's page takes *needs you* from the server's answer and no longer works it out from the prompts (`web/src/needsOpen.ts`, `web/src/whereItStands.ts`, and `promptWaits` in `web/src/promptCard.ts`). Its badge, the Inbox and the map always count the same problems. Tests: unit tests with the data of #1383 before and after; a question with an announced answer; one that recommends nothing.
- **R9** An issue on its way reads, wherever the Desk shows an issue's state: the badge *In CI*, the line "Fixed, 1 of 11 jobs done" or "Fixed, the pipeline runs" where the jobs are not known, and in the details "Merges by itself when green" and "Was held for 14 h: …". It has no hand and no orange. Its CI step on the map runs like any other. Tests at 375, 768, 1280 and 1440 px, light and dark; the list of the map; a screen reader's text.
- **R10** Each orange item, in the Inbox, on the map and on the milestone's page, says first what to decide: the question, else what is wrong in one sentence. Then "Blocks #1384 and #1385" when it blocks some, and "Waiting for you for 2 h". On a map card that has no room, the question stays and the rest goes to the panel. Tests: a long question, no question, five blocked issues, every size of the card.
- **R11** A plan whose last turn failed is *Plan stopped* in the Inbox and in its notification, with the reason as the second line. *Plan ready* stays for one that is ready. Tests: both, and a plan that failed and then finished.

### Docs

- **R12** `docs/guides/when-you-are-needed.md`: "When you hear" and "What stays quiet" get the rules of Decisions 5 and 6. `docs/guides/pauses.md`: what a hold shows while its fix is in CI. `docs/guides/live-map.md` and `docs/guides/desk.md`: the words of R9 and R10. `docs/guides/pilot.md`: when it does not ask. `docs/guides/notifications.md`: *Plan stopped*. `docs/reference/desk-api.md`: the new fields. The pages `live-map.md`, `pauses.md`, `pilot.md` and `desk.md` have 396 to 400 lines and the cap is 400, so make room there first. `docs/contributing/web-ui.md`, section "Project state": the order of states with R5 and R6.
- **R13** `docs/specs/desk-real-state.spec.md` with this spec and a steering log, and a line in `docs/specs/README.md`. In `docs/specs/desk-answers-take-effect.spec.md` the status line and the delivery table still call !1283 open: it is merged and released as 2027.1.5.

## Constraints

- One merge request per release. When a requirement has to be narrowed, open a follow-up issue for the rest and say so in the steering log.
- The merge gate, the order of merges, the CI fix rounds, the pilot's tries and the defaults of `pilot.*` stay as they are. No issue merges earlier or later than today.
- When it is not clear whether an owner is needed, they are asked. Nothing may stay unseen: each open problem is in the Inbox as an item or under *The operator is on it*.
- New fields in the CRD are optional. Tasks from before the update keep working.
- No new request to GitLab per poll, no new right in the cluster or GitLab, no new dependency.
- Questions, reasons and titles are untrusted text and are shown as text only.
- Desk work follows `docs/contributing/web-ui.md`: components of Nuxt UI, one vertical scroller, one meaning per colour, and a word or a sign with every colour.
- Run `make generate manifests` after changing API types and `make ts-types` after changing view structs.
- The checks in `CLAUDE.md` for Go, `web/` and docs, with the browser checks of the changed views at every width. If Chromium does not start in the container, follow what `CLAUDE.md` says and never report browser checks as passed.

## Non-goals

- The to-do after a step by hand, the pilot's new tools, and the budget of a failed plan turn. They are in `docs/specs/desk-answers-take-effect.spec.md`.
- The text of the tracking issue in GitLab, and deleting a comment that asked an owner before.
- Renovate merge requests that stayed open after their issue was closed. They stay in the Inbox as they are.
- Milestones without autopilot, and loose issues outside the queue.
- An estimate of when a pipeline ends.
- Snoozing or muting Inbox items.

## Suggested order

One release: R1–R13. The views need what the operator records, and the operator's part alone would leave the milestone as "paused".

## Acceptance

- On a milestone with a held issue, the agent pushes a fix and the review finds nothing. While the pipeline runs, the issue and the milestone say *In CI*, nothing about them is orange, the Inbox has no item for them, and the pilot asks nothing. Once green, it merges by itself.
- The same with a pipeline that fails and that the fix rounds and the pilot cannot repair: the issue turns orange once, with one comment and one notification.
- A problem that was handed over, and is then fixed by a run, leaves the Inbox when the new head is reviewed, not when its pipeline is done.
- A question that recommends *Do nothing* stands under *The operator is on it*. After 2 h without progress the issue needs you.
- A milestone whose only running issue is held with open findings still shows as paused and, once handed over, as needing you.
- An orange card on the map shows the question. Its panel and the Inbox also say which issues it blocks and how long it has waited.
- The map, the Inbox, the Overview and the milestone's page name the same problems at the same time.
- A plan whose turn failed is called *Plan stopped* in the Inbox.

## Steering log

- 2027-01-01, from the plan: one merge request for R1 to R13. The operator's part
  alone would leave the milestone showing as paused.
- 2027-01-01, from the plan: while CI runs, the gate answers `gateWaiting`, not
  `gateCIUnfinished`, because the issue keeps the *working* label as long as the CI loop
  follows the pipeline. The gate and the marker (`ItemHold.onItsWaySince`) share the
  checks behind the labels, so they cannot drift apart. A red pipeline beside an
  unfinished one rules the marker out.
- 2027-01-01, from the plan: only a hold can be on its way. At a limit of 1 the same
  problem pauses the milestone, and a pause shows as before until the gate passes. The
  requirements speak of held issues, so none was narrowed. The guide on pauses says it.
- 2027-01-01, while building R3: a pipeline that does not start within
  `pilot.escalateAfter` is handed over. Once it runs, the hand-over is taken back.
- 2027-01-01, while building R4: an agent's question still hands its problem over. None
  of its options has an action, so each of them "does nothing".
- 2027-01-01, while building R6: an owner's pause and a budget pause stop the merge, so
  an issue below one shows its pause and no `held`.
- 2027-01-01, while building R7: a push message leaves out `blocks`, which the device
  does not show.
- 2027-01-01, while building R8: the server sends a milestone's Inbox items with its
  view (`inbox`), so the page cannot count other problems than the Inbox. An owner's
  own pause is no Inbox item and no longer says *needs you* there.
- 2027-01-01, while building R10: a map card shows what a need blocks and how long it
  waits only where there is room for one more button. The panel, the card's page, the
  map's list and the name for a screen reader always have it.
