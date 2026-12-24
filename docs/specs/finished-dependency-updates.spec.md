# Dependency updates that are finished close their own issues

Status: the milestone's spec as built, run by autopilot. Narrowed
requirements and in-flight changes go into the
[Steering log](#steering-log). The behaviour is in the
[guide](../guides/dependency-updates.md#when-renovates-merge-request-is-merged-or-closed);
when this file and the docs disagree, the docs win.

## Goal

1. When a Renovate merge request that was handed to the loose issues queue is
   merged or closed, by Renovate, by GitLab auto-merge or by hand, its queue
   issue closes by itself within one full poll. Nobody has to clean up.
2. The queue never starts a run for an update that is already merged or
   closed.
3. Nothing of a finished update stays behind: no open agent merge request, no
   hold, no open question and no Inbox entry.
4. The Dependencies page says truthfully how an update ended: merged by
   itself, landed in the agent's merge request, or closed.
5. Finished updates that are stuck are cleaned up on the first full poll after
   the upgrade.

## Background

A Harmless or Same behaviour merge request becomes the issue "Update ‹title›
(Renovate !N)" in the loose issues queue, and its run works on
`agent/renovate-N`. Before this milestone nothing led back from Renovate's
merge request to that issue:

- An entry whose merge request was no longer open became `left`. Whether it
  was merged or closed was not read, and the issue stayed open.
- The queue started the next pending issue without looking at Renovate's merge
  request.
- A run on an update that was already in the default branch opened a merge
  request without changes. The reviewers skip an empty one, so the gate held
  it as not reviewed, for good.
- An issue closed by hand with the done label counted as merged, also without
  a merged merge request. The entry then stayed `queued`, or Renovate's open
  merge request was closed with "Landed in !N" although nothing had landed.
- The status forgot all but the newest 20 left entries, also when the issue of
  an older one was still open.

Counted on 2026-12-23 over 5 projects, 13 issues had been closed by hand:

- In two projects Renovate's merge request merged itself 1 to 3 minutes after
  the hand-over. The agent still ran 15 to 20 minutes later and opened an
  empty draft. One of them was in the Inbox for 4 days.
- One Harmless update was held for 17 days, although an owner had merged
  Renovate's merge request by hand.
- At least three pending issues belonged to updates that had been merged for 4
  to 16 days. Each was going to cost a run.

## Decisions (locked)

1. **Renovate's merge request decides.** Once it is merged or closed, the
   queue issue is finished, whatever state the issue, its run or its hold is
   in. Rejected: only cleaning up empty agent merge requests; asking the owner
   each time.
2. **The agent's own commits do not keep the issue open.** The default branch
   took the update without the fix. The agent's branch is kept, so its work
   can be picked up by hand. Rejected: holding the issue when the agent wrote
   lines of its own.
3. **A landed fix comes first.** If the agent's merge request is merged, the
   normal landing applies, also when GitLab marks Renovate's one as merged by
   the same push. While the operator is merging the agent's merge request, the
   entry waits for the next poll.
4. **Merged and closed end differently.**
   - Merged: the issue closes with the done label, the queue item is Merged,
     and the entry becomes `merged` with Renovate's own number as `landedMR`.
   - Closed: the issue closes without the done label, the item leaves the
     queue with "Renovate !N was closed", and the entry becomes `closed`
     without `closedBy`.
5. **A run in progress is ended** as when a person closes the issue. Nothing
   new cancels runs. Rejected: letting the run finish.
6. **One note each, before closing**, on the issue and on an open agent merge
   request. The note has a marker, so a retry after a failed close posts no
   second one.
7. **Check again right before a start**, with one read of Renovate's merge
   request. If it fails, the issue does not start in this poll. Rejected:
   relying on the last listing, which can be `webhook.fallbackInterval` old.
8. **Only the operator's own issues.** An issue is closed only when the bot
   wrote it and it has the hand-over marker, an agent merge request only when
   the bot opened it from `agent/renovate-N`. Issues in a milestone and
   `planned` entries are left alone.
9. **No switch.** It is always on with `dependencyUpdates.enabled`.

## Requirements

- **R1** Finish the issue when the update ended: the agent's merge request,
  the issue and its labels, the queue item and the entry, for pending, active
  and held items. A failed step is tried again on the next poll.
- **R2** Check before a start. An update that ended is finished instead of
  started, and the next pending issue starts in the same poll.
- **R3** Record issues closed by hand correctly. Only a merged agent merge
  request counts as landed. While Renovate's one is open, the entry waits with
  "#N was closed, but !M is still open".
- **R4** Clean up what is stuck: keep unfinished entries past 20, finish queue
  items without an entry, correct `queued` entries whose item is through, and
  start a reopened merge request over with a new issue.
- **R5** Nothing stays in the Inbox: prompts close with `issueDone`, and holds,
  assessments, proposals and the entry go.
- **R6** The Dependencies page, tab and detail page show "Merged by itself",
  the agent's merge request, or "Closed" without a name.
- **R7** The docs: the [guide](../guides/dependency-updates.md), the
  [loose issues guide](../guides/loose-issues.md), the
  [status reference](../reference/status-and-history.md), the
  [internals](../contributing/dependency-updates.md#finished-by-renovates-merge-request)
  and this spec.

## Constraints

- An open Renovate merge request behaves as before: assessment, hand-over,
  merge gate, Go ahead, Close MR and Dismiss.
- No extra GitLab call for a project without unfinished updates. A finished
  entry is not read again.
- No new dependencies, CRD fields or settings.

## Non-goals

- Waiting with the hand-over while GitLab auto-merge is set on Renovate's
  merge request.
- Changing `renovate.json`, Renovate's automerge or the assessment.
- Empty agent merge requests of issues that are not dependency updates.
- Smarter fixes for held updates that are still open.
- One Inbox entry instead of two for an issue that is held and asks a question
  at the same time.
- Plans and milestones linked to an update (`planned`).

## Steering log

R1 to R5 were compared with the merged code. R1 to R4 name the commit on
`main` instead of the issue.

- 2026-12-24 R1 (`cdca9ac1`, "Finish the queue issue when Renovate's merge
  request was merged or closed"): built as written. Added: a merge request
  that is gone counts as closed, and while a run without an open merge request
  is busy the entry stays unfinished for one more poll, so a draft that shows
  up late is closed too.
- 2026-12-24 R2 (`104f7068`, "Check an update before its issue starts, and
  clean up the ones that are stuck"): built as written. A merge request GitLab
  has locked does not start either; it waits for the next poll.
- 2026-12-24 R3 (`cdca9ac1`, with R1): narrowed in its wording. The entry waits
  with "#N was closed, but !M is still open" when the issue was closed as done.
  Closed without the done label, it keeps the older reason "#N left the queue:
  closed". Both end once Renovate's merge request does.
- 2026-12-24 R4 (`104f7068`, with R2): built as written. Queue items without an
  entry are looked up only on a poll that listed the merge requests. A reopened
  merge request gets a new issue, but its run goes on from `agent/renovate-N`
  while that branch exists.
- 2026-12-24 #1190 (R5, `436f8dd5`): built as written. Proposals stored before
  prompts existed go too, once all their issues are through or they expired.
- 2026-12-24 #1191 (R6): built as written. "Merged by itself" has no link of
  its own, and it also covers a merge by hand, as who merged is not stored.
- 2026-12-24 #1191 (R7): docs only, with this spec written last from the merged
  code.
- Follow-up issues: none known when this was written.
