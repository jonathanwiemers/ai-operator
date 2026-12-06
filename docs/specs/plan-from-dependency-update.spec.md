# Plan a milestone from a Renovate merge request: the Dependencies row opens a prefilled plan that stays linked to the update

Status: the milestone's spec as built, run by autopilot. Narrowed
requirements and in-flight changes go into the
[Steering log](#steering-log). The behaviour is in the
[dependency updates guide](../guides/dependency-updates.md); when this file
and the docs disagree, the docs win.

## Goal

1. An owner can turn a Renovate merge request that is too big for the loose
   issues queue (Risky, or held over the line cap, extra bumps or a behaviour
   change) into a milestone. **Plan a milestone** in the row's ⋯ menu opens
   the New plan page with project, title and first message already filled in
   from the assessment.
2. A plan started that way is linked to the merge request (`spec.source` on
   the AgentPlan). The plan agent reads the merge request, its release notes
   and the assessment from `.plan-context/`, not only from the first message.
3. The Dependencies row shows where the update stands: *Planned* with a link
   to the plan, then the milestone `%N`. While it is linked it does not wait
   for an owner and gets no Inbox entry.
4. When that milestone is done, Renovate's merge request is closed with
   "Landed in %N" if it is still open. If the plan is deleted before it has a
   milestone, the link goes away and the row goes back to where it was.

## Background

Dependency updates assess each Renovate merge request. With `looseIssues`
on, Harmless and Same behaviour go to the queue. Go ahead hands a Risky one
over anyway, but the queue fix is still held over `houseRules.maxMRLines`
(300), over 3 extra bumps or on a behaviour change (handover `waiting` with
a reason). That leaves no path for a real migration, such as TypeScript 7,
Node 26 or a major version of a CI action. Such a migration needs several
merge requests, which is a milestone. Plans took only a title and a first
message.

## Decisions (locked)

1. **Reuse Plans; no planner in the Dependencies UI.** The Dependencies page
   only starts a plan. Chat, drafts, budget, attachments and Create
   milestone stay on the plan page.
2. **One Renovate merge request per plan.** Picking several at once is a
   non-goal. The plan agent may still fold related open Renovate merge
   requests into the milestone; it sees the open ones in `.plan-context/`.
3. **Prefill, then the owner sends.** Plan a milestone never creates a plan
   by itself. It opens New plan with the fields filled in. The owner edits
   them and clicks Start plan, which keeps the plans-per-hour limit and the
   owner's intent in the first message.
4. **Link at creation.** `POST …/plans` takes an optional
   `source: {dependencyUpdate: {mr}}`. The server checks that the caller may
   start plans in the project, that the merge request is an entry of the
   project's Dependencies task in state `assessed`, and that no other live
   plan links it (409, naming the plan). It stores
   `spec.source.dependencyUpdate {mr, sourceBranch, assessedSHA}`. The
   source is immutable after creation.
5. **Handover `planned`.** A new handover value with `plan` (name) and
   `milestone` (IID, once created) on the entry. While `planned`, the entry
   is never handed to the queue or set waiting, and its Inbox entry is gone.
   New heads are still assessed, so the row stays current, and the newest
   assessment goes into the next plan turn.
6. **Plan context.** For a plan with a source, the runner writes
   `.plan-context/dependency-update/` on every turn: `assessment.md`
   (verdict, three answers, extra bumps, estimated lines, CI status,
   assessed SHA), `merge-request.md` (Renovate's title and description,
   which hold the release notes) and `diff.patch` (Renovate's diff, capped
   at 64 KiB with a truncation line). It also writes `open-renovate.md`, one
   line per other open Renovate merge request of the project. One line in
   the plan system prompt points at the folder and calls it untrusted data.
7. **Landing.** When the milestone in `milestone` is closed and Renovate's
   merge request is still open, the operator closes it with "Landed in %N",
   reusing the landing rule of queue fixes: note first, with its marker. If
   Renovate's merge request is merged or closed first, the entry is left as
   usual. Other Renovate merge requests are not closed: Renovate closes the
   ones it no longer needs itself.
8. **Unlink.** Deleting the plan or its failing before any draft has a
   milestone clears `planned`. The entry goes back to the handover it would
   get now: waiting with its reason, or nothing. Once a milestone exists,
   the plan's later fate does not matter.
9. **Who.** The menu item shows for users who may start plans in the
   project, the same rule as the New plan picker. It is offered on assessed
   entries without a queue issue: Risky and Doesn't make sense, and also
   waiting Harmless or Same behaviour entries the queue held.

## Requirements

### API

- R1 `AgentPlanSpec.Source` (`PlanSource{DependencyUpdate}` with `mr`,
  `sourceBranch`, `assessedSHA`), immutable by CEL. The handover gets
  `planned`, and the dependency entry gets `plan` (name) and `milestone`
  (IID). Generated files are regenerated. Tests: the CRD refuses changing
  `spec.source` on update.

### UI server

- R2 `createPlan` accepts `source` and checks it as Decision 4 says, with
  field errors on `source` and a 409 naming the linked plan. The plan view
  carries the source (merge request, title, link). The dependencies view
  carries `planned`, the plan and the milestone, and whether the caller may
  plan. The Inbox leaves out planned entries. Tests for each refusal, a
  create with source, and a planned entry missing from the Inbox.

### Operator

- R3 Link, skip, unlink and land:
  - a plan with a source sets the entry `planned` with `plan`;
  - the plan's first draft with a created milestone fills `milestone`;
  - handover and waiting are skipped while planned (Decision 5);
  - plan delete or fail without a milestone unlinks it (Decision 8);
  - milestone close lands it (Decision 7).

  It runs on the existing project poll, with no new loop. Tests for each
  transition, including a landed note adopted after a crash between note
  and close.

### Runner

- R4 `.plan-context/dependency-update/` (Decision 6) on every turn of a plan
  with a source, through the existing read-only GitLab client, plus one
  line in the plan system prompt. Tests for the files, the 64 KiB cap with
  its truncation line, and no folder for a plan without a source.

### Web

- R5 **Plan a milestone** in the Dependencies row menu (Decision 9) opens
  `/plans/new?project=<ns>/<name>&dependency=<mr>`. New plan loads that row
  from the dependencies view and fills in:
  - the title "Plan ‹dependency› update (Renovate !N)";
  - a message holding the verdict, the three answers, extra bumps, CI and
    the merge request link, ending with an empty line for the owner's own
    words;
  - a removable source chip.

  Start plan sends `source`. The row's State shows *Planned* with the plan
  link, then `%N`. Unit tests for the prefill text and the row actions, and
  one end-to-end check from the menu to Start plan.

### Docs

- R6 Update the dependency updates guide (a section "Plan a milestone"),
  the milestone writing guide (start a plan from a Renovate merge request),
  the Desk API reference (`source` on `POST …/plans`), the status reference
  (`planned`, `plan`, `milestone` on dependency entries), the glossary
  (*planned*) and the contributing internals for the plan context. Add this
  spec with a steering log and list it in the specs index.

## Constraints

- `houseRules.maxMRLines`: 300 production lines per merge request. Tests,
  docs and generated files do not count.
- Nuxt UI first, CSP `style-src 'self'`, one scroll per page and the
  `raw-control`/`raw-scroll` checks.
- Regenerate CRDs, deepcopy and the web view types after type changes.
- GitLab budget: no new polling loop. The Renovate merge request is read
  once per plan turn, and landing rides on the existing project poll.
- Never push to or comment on Renovate's branch. The only write on
  Renovate's merge request is the landed note and close (Decision 7).
- No change for entries without a plan: assessment, verdicts, queue
  handover, Go ahead, Close MR and Dismiss behave as before, and their
  existing tests stay as they are.
- No new dependencies.
- When a requirement has to be narrowed, open a follow-up issue and log it
  in the steering log.

## Non-goals

- Several Renovate merge requests in one plan from the Dependencies page.
- A planner or draft editor inside the Dependencies UI.
- Creating the milestone directly from the row without a plan.
- Changing assessment, verdicts, queue handover or Go ahead for unlinked
  entries.
- Closing sibling Renovate merge requests as superseded by a milestone.

## Acceptance

- On a Risky row, Plan a milestone opens New plan with project, title,
  message and source chip filled in. Start plan creates an AgentPlan with
  `spec.source.dependencyUpdate.mr`, and the plan agent's first answer cites
  the release notes or the diff from `.plan-context/dependency-update/`.
- A second plan for the same merge request is refused with 409, naming the
  first plan. A plan for a merge request that is not an assessed entry is
  refused with a field error.
- While planned, the row shows *Planned* with the plan link, no Inbox entry
  exists and no queue issue is opened, even after a new head is assessed
  Harmless.
- Create milestone on the plan makes the row show `%N`. Closing `%N` while
  Renovate's merge request is open closes it with one "Landed in %N" note,
  also across an operator restart in between.
- Deleting the plan before Create milestone returns the row to waiting with
  its old reason.
- Tests cover each Decision at the lowest layer that owns it. The dependency
  updates guide documents the flow.

## Steering log
