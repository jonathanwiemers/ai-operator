# Finished milestones close by themselves, oldest first

Status: archived. The milestone's spec, run by autopilot. The docs
requirement (R6, issue #1033) wrote this file. It supersedes
[Autopilot closes its milestone](autopilot-close-milestone.spec.md). Where
this spec and the docs disagree, the docs win: see
[The pilot](../guides/pilot.md#the-retrospective),
[Commands](../reference/commands.md) and the
[glossary](../concepts/glossary.md#stale-issue).

## Goal

1. When autopilot is done with a milestone and the pilot's retrospective is in (posted or failed), the operator closes the GitLab milestone on its next poll. It does not wait for the retrospective's follow-ups and has no 7-day window.
2. Issues still open in a done milestone are closed as stale when it closes. Each gets a comment saying why. The milestone's closing comment lists them. Only an issue an agent is working on right now holds the close, until its run ends.
3. Milestones that are done and still open close on the first poll after the rollout, lowest milestone number (oldest) first, with no manual step and no migration.
4. A closed milestone keeps its leftovers. Its Desk page still shows the retrospective and its open follow-ups, and an owner can still create a follow-up milestone from them there.
5. The "settling" state is gone. No milestone waits up to 7 days, the 15-minute settling sync is removed, and the Desk no longer shows "settling" or "finishing" counts that only meant "waiting for follow-ups".

## Background

Before this milestone a done autopilot milestone closed only once its retrospective's follow-ups were settled (opened, taken over, dismissed with `create none`, failed, or posted 7 days ago) and no issue besides the tracking issue was open. A done milestone with unsettled follow-ups was *settling*: it took a short sync at most every 15 minutes, counted in `status.settlingMilestones`, and showed as "M settling" in the Desk's sidebar and "N finishing" on the Overview's project cards. Milestones synced in map order. A hand-made issue nobody planned could hold a milestone open for weeks, and the backlog on 2026-12-07 was %36, %68–%77 and %79–%85, all done and still open.

Follow-ups of a closed milestone already worked: the history recorder keeps them, the closed milestone's Desk page creates a follow-up milestone from them, and `/agent followup-of` takes them.

## Decisions

1. **D1, close without the follow-up window.** A done milestone closes as soon as its retrospective is on the spec task: posted, or failed, or no pilot exists to write one. Follow-ups no longer hold it. Owners pick up leftovers from the closed milestone's Retrospective tab (*Create follow-up milestone*) or with `/agent followup-of`. `FollowUpWindow` is removed. Rejected: a 24 h window; keeping 7 days.
2. **D2, open leftover issues are closed as stale.** When a done milestone closes, every open issue in it except the tracking issue is closed, apart from D7's case. Each gets a comment first: "🧹 Closed as stale: the milestone %N is done and closes. Reopen this issue and give it a new milestone if you still want it." Then it is closed, with the active labels and the draft label removed. The issues stay in the closed milestone, and no new label is added. Rejected: leaving them open in the closed milestone; moving them out of it; waiting for them.
3. **D3, no migration for the backlog.** The new rule closes every done milestone that is still open on the first poll after the rollout. The autopilot phase syncs milestones in ascending milestone IID order, so the oldest closes first. Rejected: one close per poll.
4. **D4, what still holds a done milestone open.** A pending re-plan, the retrospective still being written, and a companion that has not landed. The final release and companions before `Done` stay as they were. Rejected: closing as soon as every planned issue is through.
5. **D5, autopilot milestones only.** Milestones planned without autopilot (`/agent spec` alone) are not closed by the operator. Rejected: closing them once every planned issue is closed.
6. **D6, the stale issue's own merge request is closed too.** If the issue's autopilot item records a merge request that is still open, the operator comments on it ("🧹 Closed as stale with #n: the milestone %N is done.") and closes it. The branch stays. Other merge requests that mention the issue are not touched. Rejected: leaving such merge requests open.
7. **D7, an issue an agent is working on holds the close.** An open issue with the working label is not closed as stale. The milestone stays open while it has that label. It is named on the tracking issue and in `closeWaitsFor` ("📌 The milestone stays open while #n is being worked on …"), and Finishing shows it. Once the label is gone, the issue is closed as stale like the others. Rejected: closing it mid-run, which ends the agent's task.
8. **D8, settling is retired.** With D1 a done milestone only waits for D4's and D7's holds, and all of them take the full sync. The settling path goes: the short sync and its 15-minute interval, `status.settlingMilestones`, `status.autopilot.settleSyncedAt`, the webhook's note times, the Desk's "M settling" and "N finishing" counts, and the Finishing hold *Follow-ups to settle*. The Finishing list itself stays. The plan index shows a done, still open milestone as `finishing`. Rejected: keeping settling for the minutes between done and close.

## Requirements

- **R1, the new close rule** (D1, D2, D4, D6, D7). `closeMilestone` drops the follow-ups hold, closes each open issue but the tracking issue as stale with its open autopilot merge request, holds for an issue with the working label, and closes the milestone after the issues. The closing comment is "🏁 The milestone is closed.", followed by " Closed as stale: #a, #b." when there were any. A failed close is returned as an error and retried on the next poll; an issue GitLab already reports closed counts as done. `FollowUpWindow` leaves `FollowUpsSettled` in the same change.
- **R2, oldest first** (D3). The autopilot phase syncs milestones in ascending IID order.
- **R3, retire settling in the operator** (D8). The settling sync, its skip, its count, the requeue stretch and the set's idle rule go, and so do the webhook's note times. The pilot is kept until the retrospective is on the spec task. The plan index shows a done, open milestone as `finishing`.
- **R4, API and Desk** (D8). `status.settlingMilestones`, `status.autopilot.settleSyncedAt`, the view's settling count and the Finishing follow-ups flag go. The sidebar shows "N active", the project cards lose the "N finishing" link, and the hold of an issue reads "Being worked on: #n", with *Close issue* kept.
- **R5, the retrospective points at the Desk** (D1). The follow-ups list ends with "The milestone closes now. Owners can open these later from the milestone's Retrospective tab on the Desk (*Create follow-up milestone*) or with `/agent followup-of <milestone> <numbers>` in a new milestone." `create` and `create none` keep working while the milestone is open.
- **R6, docs.** The pilot guide's end of a milestone, the commands, AgentProject and AgentProjectSet references, the project-sets and Desk guides, the glossary (*Stale issue* instead of *Settling*), the design and web UI notes, and this spec.

## Non-goals

- Closing milestones without autopilot (D5), and closing paused or stuck milestones.
- The pilot's draft of a follow-up milestone on a closed milestone.
- `create 1 2` / `create none` replies after the close; on a closed milestone the Desk's Retrospective tab is the place for them.
- Moving stale issues to another milestone or to the loose issues queue, or labelling them.
- Reopening a closed milestone when a stale issue is reopened.
- A setting for the close rule, such as a configurable follow-up window.
- Changing the Finishing list beyond R4, or the History tab's layout.

## Acceptance

1. A done milestone with a posted retrospective whose follow-ups nobody answered closes on the next poll, and the tracking issue says "🏁 The milestone is closed."
2. An open issue that was never planned gets the 🧹 stale comment, is closed without agent labels, and is named in the closing comment; the milestone closes in the same poll.
3. A skipped issue with an open merge request: both are closed with comments, and the branch still exists.
4. A leftover issue with the working label keeps the milestone open and Finishing shows "Being worked on: #n". Once the label is gone, the issue is closed as stale and the milestone closes.
5. After the rollout, the done backlog closes on the first poll, its closing comments in milestone-number order.
6. On a closed milestone's Retrospective tab, an owner creates a follow-up milestone from an open follow-up; it carries `/agent followup-of`, and the follow-up then shows as taken.
7. The sidebar shows no settling part, the project cards no finishing link, and no project's status has `settlingMilestones`. A done milestone held only by a companion shows in Finishing with *Companions not landed*.

## Steering log

One line per change of plan or narrowed requirement: `- YYYY-MM-DD, Rn (#issue): what changed and why; follow-up #n`.

- 2026-12-07, R3 and R2: shipped together in the settling-removal merge request, which also sorts the autopilot phase by milestone IID. No narrowing.
- 2026-12-07, R1 and R5: shipped together in the close-rule merge request, so no build had a follow-up hold without a time limit. A retried stale close does not repeat its comment: the issue's notes are checked for "🧹 Closed as stale" first. The closing comment lists only the issues closed in the sync that closes the milestone; those closed on an earlier, failed attempt are not listed. No narrowing.
- 2026-12-07, R4: runs in parallel with R6 and touches no Markdown. No narrowing.
- 2026-12-07, R6 (#1033): docs as planned, plus the end of a milestone in How it works and the Finishing holds in the Desk steering guide. No narrowing.
