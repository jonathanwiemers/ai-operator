# Dependency updates internals

How the operator finds, assesses and shows Renovate merge requests. For users,
see the [guide](../guides/dependency-updates.md) and the
[fields](../reference/agentproject.md#specdependencyupdates). This page may
name source files and functions.

## The Dependencies task

With `spec.dependencyUpdates.enabled`, the reconciler keeps one AgentTask of
type `Dependencies` per project (`naming.DependenciesTask`,
`syncDependenciesTask` in `internal/controller/dependencies.go`), like the
`Queue` task of the [loose issues queue](design.md#loose-issues-queue). It has
no milestone. Its `owners` and `ownerSubjects` come from `looseIssues`, the
owners falling back to `notify.users`, also while the queue is off. Switched
off, the task is not kept and the cleanup deletes it.

Its state is `status.dependencies`: `lastCheck`, `lastCommandNoteID` (the
watermark of `/agent renovate` comments) and `entries`. An entry has `mr`,
`title`, `author`, `sourceBranch`, `webURL`, `headSHA`, `headSeenAt`,
`pipelineStatus`, `state`, `assessedSHA`, `verdict`, `answers` (`sense`,
`behaviour`, `feasibility`), `extraBumps`, `estimatedLines`, `reason`,
`assessedAt`, `costUSD`, `noteID` and `leftAt`.

| State | Meaning |
|-------|---------|
| `pending` | New, or a new head, waiting for its pipeline or the 30 minutes. |
| `assessing` | One entry per project at a time; its run was requested. |
| `assessed` | Has a verdict for `assessedSHA`. |
| `notAssessed` | No verdict; `reason` says why. |
| `left` | Merged or closed. The status keeps the newest 20 (`maxDependencyLeft`), and past 20 every unfinished one (`pruneLeft`): its queue issue is not through yet. Open entries get the rest of 200, at most 180. |

**Listing.** `checkDependencies` lists the project's open merge requests and
keeps those that `dependencyMR` accepts: source project equal to the project
(no fork) and `DependencyUpdatesSpec.Matches` (prefix, and `authors` ignoring
case). A new or reopened one is `pending`. One with a new head starts over as
`pending`: the old verdict is for code that is gone, and its note stays. One no
longer open becomes `left`.

**Triggers.** A listing runs when `/agent renovate` or a Desk Check now asks
for it, when the receiver flagged a merge request delivery whose source branch
starts with the prefix (`RecordDependencies`, taken by
`dependencyCheckDue`), when none was listed yet, and when the last one is
`webhook.fallbackInterval` old. The receiver checks only the branch; the
author is checked when listing. A light poll does not run the phase, so
`dependenciesDue` makes the reconciler do a full sync for the 30-minute mark
and the end of a run.

**Commands.** `renovateCommands` answers `/agent renovate` on the issues that
note deliveries named (`RecordRenovateNote`) and on the loose issues
tracking issue, and the task's Desk `command` messages (`renovate`, posted
by `POST /api/v1/projects/{namespace}/{name}/dependencies/check`). The reply
is `renovateReply`. GitLab commands need `owners`, the Desk route
`looseIssues.ownerSubjects` and the chat grant.

## Scheduling

`scheduleAssessment` picks the pending entry whose head is oldest and that is
due (`assessmentDue`): its pipeline finished (`success`, `failed`, `canceled`,
`skipped`, `manual`), it has none, or its head is 30 minutes old (`assessWait`).
It sets the entry `assessing` and bumps the task's `runRequest`. An
`assessing` entry whose run ended without writing it becomes `notAssessed`
with the run's end as reason. The run goes through the project's normal run
queue, so `maxConcurrentRuns` applies.

## The assess call

`runAssess` (`internal/runner/assess.go`) runs for the `assessing` entry:

1. Reads the merge request. If its head moved, the entry goes back to
   `pending` without a call.
2. Checks out the head with no push policy, so nothing can be pushed.
3. Builds the input: the diff (at most 40000 characters), the pipeline status,
   up to 5 failed jobs with the last 200 lines of each log (redacted), the
   size limit of a fix (`maxFixLines`, 300) and the other open entries.
4. Makes one call of kind `assess` on the **pilot role** (`agents.pilot`), with
   read tools and `Bash`, so it may build and run tests, and
   `MaxBudgetUSD` = `dependencyUpdates.maxAssessmentUSD`. The call is
   recorded like any other, so its cost shows in Metrics.
5. Decodes the JSON (`dependencyAssessSchema`): `sensible`, `sense`,
   `codeChange`, `behaviourMayChange`, `behaviour`, `feasibility`,
   `extraBumps` and `estimatedLines`. The prompt names the three questions.

`dependencyVerdict` sets the verdict by these rules, in order:

1. `sensible` false: **notSensible**.
2. `behaviourMayChange`, or `estimatedLines` over `maxFixLines` (300), or
   more than 3 extra bumps: **risky**.
3. `codeChange` or any extra bump: **sameBehaviour**.
4. Otherwise **harmless**.

A failure, or a stop at the budget, ends `notAssessed` with a short reason
(`endAssess`). A usage limit, a budget stop of the task or a GitLab outage
defers the run instead: the entry stays `assessing`. Writes to the entry
(`patchEntry`) apply only while it still assesses the same head.

## The note

`postAssessmentNotes` posts one note per assessed head, once `noteID` is
unset. The note (`renderDependencyNote`) holds the verdict, the three
answers, the extra bumps, the estimated lines and the cost. Agent text goes
through `notify.Inert`. It ends with the marker
`<!-- ai-operator:dependency-assessment sha=<head> -->`
(`marker.DependencyAssessment`). Before posting, the operator looks for the
bot's note with that marker, so a crash between posting and saving does not
post twice. A new head adds a new note; old notes are never edited. The only
write to GitLab is this note.

## Set discovery

`DiscoverGroup` adds the group's open merge requests (source branch, author,
source and target project) to the query only when `dependencyUpdatesOn` finds
the field enabled in the template or an entry. `dependencyWork`
(`projectset_plan.go`) marks a project active when a merge request from the
project itself matches its resulting spec: the entry's merged spec, else the
template. The query stays under the complexity score of 200.

## Hand-over, hold and landing

Three steps of the Dependencies poll in the controller move an entry from
assessed to merged, and a fourth ends one whose Renovate merge request was
merged or closed first. After the assessments a poll runs `linkPlans` →
`finishDependencies` → `handOverDependencies` → `landDependencies` →
`landPlanned`; each changed entry is saved at once.

1. **Hand-over** (`handOverDependencies`) runs after the assessments. For an
   entry with an assessed head and no `handover`, it opens the issue "Update
   ‹title› (Renovate !N)" (or adopts the one a crash left), takes it into the
   queue and sets `queued` with `issue` and `handedOver`, which becomes the
   implement task's `spec.dependencyUpdate`. Risky and Doesn't make sense
   entries, and a refused take, become `waiting`. With the queue off the
   entry gets the reason and no handover. Each entry is saved at once, so a
   taken issue is never lost.
2. **Hold**: the implement run measures its own production lines on top of
   `baseSHA`, collects the bumps and the behaviour report into
   `status.run.dependency`, and returns the `holdReason` when a cap is
   exceeded. The task needs input with the cause `dependencyHold`, and the
   poll mirrors the reason into the entry (`waiting`).
3. **Landing** (`landDependencies`) runs when the queue item is `Merged` and
   the agent's MR really is merged: it closes Renovate's MR if still open
   ("Landed in !N") and the open matching MRs of bumped dependencies
   ("Superseded by !N"), then sets `merged` or `superseded` and `landedMR`.
   An issue closed as done by hand is `Merged` too, without a merged MR. Then
   Renovate's MR decides (`endOrWait`): ended, the entry ends like it; open,
   the entry waits with "#N was closed, but !M is still open".
4. **Finish** (`finishDependencies`): see below.

### Finished by Renovate's merge request

An entry is unfinished (`unfinishedUpdate`) while it is `left`, has an issue
and its handover is `queued` or `waiting`. `finishDependencies` reads
Renovate's MR once for each and ends it, before the hand-over can act on it. A
project without unfinished entries makes no extra call, and a finished entry is
not read again. An MR that is gone (404) counts as closed.

`finishUpdate` (`dependencies_finished.go`) does the work for every caller:

1. The agent's MR is merged: the normal landing applies. It is being merged
   (`Landing`, or `locked` on GitLab): nothing changes until the next poll.
2. The issue is not the bot's with the hand-over marker, or has a milestone:
   the issue, its MR and its item stay as they are. Only the entry ends.
3. The agent's open MR, if the bot opened it from `agent/renovate-N` in the
   project itself, gets a note and is closed. Its branch stays.
4. The issue gets a note and is closed without its agent labels; after a merge
   it gets the done label.
5. The queue item becomes `Merged`, or `Left` with "Renovate !N was closed".
   The tracking issue logs either.

Both notes carry `marker.DependencyFinished(N)` and come before the close, so
a retry posts no second one. A failed step leaves the entry for the next poll.
The entry then becomes `merged` with its own number as `landedMR`, or `closed`
without `closedBy`. While a run without an open MR is busy, the entry stays
unfinished for one more poll, because the run may still open its draft. No code
cancels the run: its task goes like that of any closed issue.

- **Before a start.** `pickLoose` calls `updateStarts` for each pending issue
  it is about to start. For an update's issue that is one read of Renovate's MR.
  Only an open one starts; one that ended is finished, and the next pending
  issue starts in the same poll. A failed read holds back only that issue.
  `autopilotPhase` runs before `dependenciesPhase`, so `landDependencies` ends
  the entry of such an issue later in the same poll.
- **Items without an entry.** `finishOrphans` runs only on a poll that listed
  the merge requests. It takes the unfinished queue items whose entry was pruned
  or lost, reads `N` from the marker in the issue
  (`marker.DependencyHandoverMR`) and finishes them the same way.
- **Queued entries whose item is through** are corrected by `landDependencies`.
  When the queue's status dropped the item too, a listing poll reads the issue.
- **Reopened.** `checkDependencies` starts a `left` entry over without its
  issue, and `dependencyIssue` adopts only open issues, so a new one is opened.
  The run goes on from `agent/renovate-N` if that branch still exists.
- **Inbox.** Prompts on the implement and the queue task close with
  `issueDone`; for a proposal and an assessment that is checked before the state
  change (`promptResolved`). `dropOldProposals` removes proposals from before
  prompts whose issues are all through.

### Planned entries

An entry a plan links (`spec.source.dependencyUpdate` on an AgentPlan) skips
the queue, and `finishDependencies` leaves it alone.

- **Link** (`linkPlans`): an open entry with no `handedOver`, no queue issue
  and an empty or `waiting` handover becomes `planned` with `plan`, from the
  oldest live plan naming its MR. Live means not `Failed` without a created
  milestone. The first draft with `createdMilestoneIID` fills `milestone`.
  `handOverDue` and the landing of queue fixes never pick a `planned` entry,
  and a new head keeps `plan` and `milestone`.
- **Unlink**: while `milestone` is 0, a plan that is gone, being deleted or
  `Failed` clears `handover`, `plan` and the waiting fields, so
  `handOverDependencies` in the same poll gives the handover it would give
  now. Once `milestone` is set, the plan no longer matters.
- **Landing** (`landPlanned`): `syncMilestones` keeps the active milestone
  IIDs, so only a planned milestone missing from them is read
  (`GetMilestoneByIID`). Closed: Renovate's MR, if still open, gets
  "Landed in %N." with `marker.DependencyLandedMilestone(N)` through
  `closeLanded` (note first, adopted after a crash), and the entry becomes
  `merged` with `milestone`. Deleted (404): the entry is unlinked, and a
  plan whose milestone is not active does not link anew.

Go ahead and Close MR share one code path for the Desk routes and the
`/agent renovate go|close` commands; only the owner check differs. Go ahead
hands over with `acceptedBy` set, which the run's prompt carries.

## The Desk

`GET /api/v1/dependencies` (`internal/ui/dependencies.go`) lists the open
entries of every enabled project the caller sees, or one with `?project=`.
Each project carries `checkNow`, true for its `ownerSubjects`. The
`dependencies` feature is on while one visible project is enabled. The route
has no kubebuilder RBAC markers: the Desk's service account is the chart's.

## Next

- [Dependency updates](../guides/dependency-updates.md): the user's view.
- [Design](design.md): the other task types.
