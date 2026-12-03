# Renovate merge requests get an assessment and a Dependencies page in the Desk

Status: the milestone's spec, run by autopilot. Narrowed requirements and
in-flight changes go into the [Steering log](#steering-log). The behaviour is
in the [guide](../guides/dependency-updates.md); when this file and the docs
disagree, the docs win.

## Goal

1. In a project with `spec.dependencyUpdates.enabled`, every open merge
   request whose source branch starts with `renovate/` gets an assessment by
   an agent. The branch must be in the project itself, not a fork, and when
   `authors` is set the author must be one of them. It answers three
   questions: does the update make sense, is it harmless or does it need a
   code change that keeps the behaviour the same, and is it feasible if other
   dependencies must move too.
2. The assessment ends in one verdict: **Harmless**, **Same behaviour**,
   **Risky** or **Doesn't make sense**. It is posted as a comment on the merge
   request. The milestone changes no code and merges nothing.
3. The Desk has a **Dependencies** page after Plans and a **Dependencies** tab
   on each enabled project, with verdict, CI state, time and cost.
4. An owner can check on demand: **Check now**, or `/agent renovate`.
5. In a project set, a project with an open Renovate merge request counts as
   active, so a dormant project gets its child back.

## Decisions (locked)

1. **Two milestones.** This one finds, assesses and shows; the next fixes and
   merges.
2. **Where it shows.** A sidebar page and a project tab. Rejected: a
   pseudo-project "Renovate", a tab only.
3. **Fixes land in the next milestone**, through a linked loose issue.
4. **What may merge, in the next milestone.** Harmless and Same behaviour,
   within `houseRules.maxMRLines`, with green CI and a clean review.
5. **Which MRs count.** Every open one on the prefix, whether or not GitLab
   auto-merge is set; the author matters only when `authors` is set.
6. **Opt in per project** with `spec.dependencyUpdates`; a set template passes
   it on, an entry overrides it. Rejected: always on.
7. **On demand, no timer.** Check now, `/agent renovate`, a delivery for a
   matching branch, and one listing per `webhook.fallbackInterval`.
8. **Extra bumps** are listed; more than 3 makes the verdict Risky.
9. **No forks.** A fork can name any branch `renovate/x`.
10. **Owners.** `looseIssues.ownerSubjects` press Check now,
    `looseIssues.owners` (else `notify.users`) run `/agent renovate`. No
    owner fields of its own.
11. **One `Dependencies` task per project**, with the list in
    `status.dependencies` and each assessment a call of kind `assess`.
12. **When it runs and what it costs.** After the pipeline finished or 30
    minutes, once per head, stopping at `maxAssessmentUSD` (`"1.00"`).
13. **Pilot role's engine and model.** Rejected: an `agents.assess` role.
14. **`authors`** are GitLab usernames matched ignoring case, for a set in
    the template or an entry.

## Requirements

- **R1** The API: `spec.dependencyUpdates`, `TaskType` `Dependencies` and
  `status.dependencies`.
- **R2** The task lists the open matching merge requests and keeps the last 20
  that left.
- **R3** The `assess` call and the verdict rules.
- **R4** One note per head with a hidden marker.
- **R5** `/agent renovate` and the Desk Check now.
- **R6** Set discovery with the group's open merge requests.
- **R7** The UI server's view, routes and the `dependencies` feature.
- **R8** The Dependencies page.
- **R9** The Dependencies tab.
- **R10** The docs: the
  [guide](../guides/dependency-updates.md), the references, the glossary, the
  [internals](../contributing/dependency-updates.md) and this spec.

## Non-goals

- Fixing or merging any merge request: the next milestone.
- Pushing to `renovate/` branches, other bots or other prefixes.
- Finding the Renovate user by itself, reading `renovate.json` or the
  Dependency Dashboard issue.
- A timer that re-assesses unchanged merge requests.
- A separate `agents.assess` role.

## Steering log

- 2026-12-03 #959 (R10): the internals went into a new page,
  `contributing/dependency-updates.md`, because `design.md` has no section
  for task types beyond the loose issues queue (D959-P1). The steps before
  it landed as: the API (`spec.dependencyUpdates`, `Dependencies` task), set
  discovery, the `assess` call, the task and the webhook trigger, the UI
  server view and Check now, the page, the tab and `/agent renovate`.
  No requirement was narrowed and no follow-up is open.
