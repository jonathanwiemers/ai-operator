# A milestone that needs a companion repository gets one, and an issue no agent can reach stops the queue once instead of looping

Milestone: A milestone that needs a companion repository gets one, and an
issue no agent can reach stops the queue once instead of looping. Ran on
autopilot.

## Goal

1. A plan whose drafts change a companion repository (one of the project's
   `spec.crossRepo.targets`) creates a milestone that already carries the
   `/agent repo <project> [merge]` line, so the planner and the implementers
   get that companion.
2. When the planner still plans an issue for a companion that is a valid
   target of the project but not on the milestone, the operator does not
   quietly drop the companion and hand the issue to an implementer that
   cannot reach it. It holds the issue before any run and asks the owners
   once: add the companion and re-plan, do it by hand, or drop the issue.
3. Resuming (`/agent resume`, `/agent resume #N`, Desk "go on") an issue
   held `needsInput` whose head has not changed and that has no new
   instruction is refused, with the reason and the exits that work, instead
   of re-pausing a second later.

## Background

Incident, 2026-12-06: %82 ("Planner and plan chat look things up on the web
through a subagent") stopped for about 10 h on #1004 and held %83 and %84
behind it.

- %82 was written in the Desk plan chat. Its draft named
  `jo.wiemers/infra/cluster` four times (R5 edits the AgentProjectSet in
  that repository), but the milestone header had no `/agent repo` line.
- The ai-operator AgentProject allows that companion
  (`spec.crossRepo.targets`, `autoMerge: true`). Nothing in the plan flow
  used it: the plan chat was told to write no operator lines and was not
  told the targets, and the Desk create (`createPlanMilestone`,
  `milestoneHeader`) had no way to add a companion.
- The planner planned R5 with `repo: jo.wiemers/infra/cluster` anyway;
  `resolveRepo` cleared it with a plan comment, and the issue was created
  as an ordinary issue. The implementer twice found the file missing from
  its workspace, pushed nothing, and the issue was held `needsInput`.
- From 11:12 the milestone looped: held, paused `stuck`, resumed from the
  Desk, held again in the same second (`resumeAll` lifts every hold, the
  gate holds again). The tracking issue showed about ten resume/pause pairs
  in half an hour. It ended when the owner merged the infra change by hand
  and closed #1004 with `agent::done`.

Builds on `/agent repo` lines and the planner's companion section
(cross-repo-changes spec), `resumeCIRed` and `pilot.escalateAfter` (%71),
and plan prompts in the Desk (%59, %64).

## Decisions (locked)

1. **The plan chat names companions in a structured field, the Desk turns
   them into repo lines.** The plan turn lists the project's targets. Each
   draft gets a `companions` array, validated against the targets. The Desk
   create dialog shows the targets as checkboxes, prechecked from the
   draft's `companions`, each with a "merge" toggle defaulted from the
   target's `autoMerge`; `milestoneHeader` writes `/agent repo <project>
   [merge]` for each checked one. The rule "write no operator lines" stays
   for the draft text. Rejected: letting the plan chat write `/agent repo`
   into the text (the owner would not see the choice, and the text is not
   validated).
2. **A plan item for a valid target missing from the milestone is held,
   not demoted.** The issue is created with the plan's text and held
   `companionMissing` before it can start; one plan prompt on the tracking
   issue offers **Add `/agent repo X` and re-plan**, **Do it by hand**
   (skip) and **Drop the issue** (closed as not planned). A repo that is no
   target at all keeps today's behaviour plus the same hold, with only the
   last two answers.
3. **Resume on an unchanged `needsInput` hold is refused.** When the
   pushed head is the one the hold was set on and no `/agent` instruction
   or pilot `instruct` arrived since, the hold stays and the operator
   replies once per issue and head with why and the exits. Other held
   issues and the milestone pause resume as today. The Desk "go on" button
   for such an issue is disabled with the same reason. Rejected: an
   automatic retry (a run without new input fails the same way).
4. **No change to `pilot.escalateAfter`, intervention counting or the
   stuck-pause logic** beyond Decision 3; with the loop gone, the existing
   escalation fires once.

## Requirements

### Operator

- **R1** Plan chat companions: the plan turn lists the targets;
  `planTurnSchema` gets `companions` per draft; `PlanDraft.Companions`
  stores the valid ones; unknown projects are dropped and named in the
  reply.
- **R2** Held instead of demoted: `HoldCompanionMissing` with exits and
  labels, set in `applyPlan`; one plan prompt per milestone and plan run
  listing every such issue; answer handlers add the repo line, skip with a
  reason, or close as not planned.
- **R3** Resume refusal: the hold records the head and time it was set;
  `resumeAll` and `resumeItem` skip unchanged `needsInput` holds and post
  the refusal once per issue and head.

### Web

- **R4** Create-milestone dialog: targets as checkboxes with merge
  toggles, prechecked from the draft; `milestoneHeaderOpts.Repos`; the plan
  chat shows a draft's companions.
- **R5** Desk "go on" disabled with the reason for an issue R3 would
  refuse; the `companionMissing` prompt renders with its answers like other
  pause prompts.

### Docs

- **R6** Write a milestone, Cross-repo changes, Pauses, Desk API, this
  spec with a steering log, and its line in the specs index.

## Constraints

- Under 300 production lines per merge request, about 150 per commit.
- A project without `crossRepo.targets` behaves exactly as before in the
  plan chat, the create dialog and the planner.
- No new dependencies; the "add companion" answer is one milestone update.
- Desk: Nuxt UI only, CSP `style-src 'self'`, one scroller, top-down chats.

## Non-goals

- Implementers reaching repositories that are not companions of their issue.
- Companions for loose issues or follow-up milestones (`followUpDescription`
  is unchanged).
- Turning a "Do it by hand" answer into a tracked owner to-do.
- Changing `pilot.escalateAfter`, intervention caps or the stuck detector.

## Acceptance

- Replay of %82 in a project with an infra target: the plan chat's draft
  lists the companion, the create dialog prechecks it, the milestone gets
  `/agent repo jo.wiemers/infra/cluster merge`, and the planner gives R5
  the companion.
- The same milestone created without the line: the planner creates R5 held
  `companionMissing`, no run starts, one prompt appears; "Add" re-plans
  with the companion.
- An issue held `needsInput` with no new push or instruction: pressing
  "go on" five times gives one refusal comment and no new pause entries.

## Steering log

One line per change of plan or narrowed requirement: `- YYYY-MM-DD, Rn (#issue): what changed and why; follow-up #n`.

- 2026-12-06, plan: split into five issues: plan-chat companions (R1),
  the planner's `companionMissing` hold (R2, planner side), the owners'
  prompt and its answers (R2, operator side), resume refusal (R3), and the
  Desk with the docs (R4, R5 and the rest of R6, #1022).
- 2026-12-07, R4 (#1022): as planned. A repo line the owner typed for a
  project the dialog names is replaced; other repo lines stay. Create all
  sends each draft's companions with the `autoMerge` default, without
  per-draft toggles. The badges sit at the top of the draft's tab, which
  is the plan's draft view (the title is the tab label). No narrowing.
- 2026-12-07, R5 (#1022): as planned, plus `resumeRefused` on the Desk's
  hold and autopilot views. The Inbox now names every prompt kind
  readably, not only `companionMissing`. No narrowing.
- 2026-12-07, R6 (#1022): Write a milestone, Desk API and Pauses updated;
  Cross-repo changes and the `companionMissing` part of Pauses came with
  the operator issues. No narrowing.
