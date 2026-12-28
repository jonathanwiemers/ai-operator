# One merge request per release: the planner cuts milestones at their releases

## Problem

The planner cuts a milestone to a line budget (`houseRules.maxMRLines`, 300)
and by layer: at most two of migration, store, controller, API types and web
UI per issue. Users get nothing from most of those cuts, and each one pays
for its own CI, review, landing and rebase.

Measured on the merge requests ai-operator opened from 28 November to
28 December 2026 (cost as the engines report it):

- **Bloop, 500 merge requests:** about $3 per merge request before size
  matters, then about $0.30 per 100 production lines. The time from opening
  to merge is 0.6 to 0.7 h at every size. 42 of 74 finished milestones had
  one release point, yet they used 286 merge requests.
- **ai-operator, 285 merge requests:** about $0.80 per merge request, then
  about $1.10 per 100 lines. 116 were under 150 lines. 18 of 47 finished
  milestones had one release and used 57 merge requests, at a median of about
  210 lines per milestone.
- Large merge requests that changed what the pilot may do on its own took up
  to 11 review rounds; most large display changes took 1 to 3. Risk explains
  the cost of a review better than size does.

## Goals

- One issue, and so one merge request, per release of a milestone.
- The planner splits a release only for a reason it names, and the issue
  shows that reason.
- No line limit on merge requests, neither as a default nor as a setting.

## Non-goals

- Enforcing the rule outside the prompts. A milestone's own Constraints still
  win, also when they name a size limit.
- `agents.implement.maxStepLines`: it bounds the commits inside a merge
  request.
- How a project releases. Bloop's CI releases every merge, whatever the plan
  says; the planner is told that every merge may be released.
- Milestones that are already planned.

## Approach

1. **Planning agent** (`specSystemPrompt`): list the releases first (a step a
   user can notice on its own, or one that must be live before the next), then
   plan one issue for each with every layer, its tests and its docs. Reasons to
   split: a risky part that needs its own review (permissions, security,
   concurrency, a migration of existing data, what the software may do without
   asking), another repository that must merge first, or a size limit in the
   milestone's Constraints. An earlier part of a split release stays hidden or
   harmless until the last one is merged. The layer rule and the size section
   of the prompt are gone.
2. **Split reason**: plan items carry a required `splitWhy`, empty for a whole
   release. The runner writes its first line, at most 200 characters, as
   `**Split:** <why>` under the `**Release:**` line and drops a copy the
   planner wrote itself.
3. **Plan chat** (`planSystemPrompt`, `houseRules`): Suggested order names the
   releases; the house rules say "One merge request per release" in place of
   the line budget.
4. **`houseRules.maxMRLines` is removed**, with its default and accessor.
5. **Dependency updates** shared that number for something else: a fix that
   grows past it waits for an owner. That hold stays, as the constant
   `maxFixLines` (300) next to `maxExtraBumps` (3).
6. **Docs, `milestone-spec` skill and template** follow the new rule.

## Risks

- One failed review or red pipeline now holds a whole release. The risky parts
  are the ones that are still split off.
- A large merge request conflicts more easily on a rebase. Milestones run one
  after another, and fewer merge requests land in between.
- A re-plan keeps the release decision of an issue that has started. When the
  new plan makes that issue one part of a larger release, its release still
  comes first, without the rest.
- A manifest that still sets `houseRules.maxMRLines` is rejected by
  `kubectl apply`; the upgrade guide says what to delete.
- Milestones written before this change have "Under 300 production lines per
  merge request" in their Constraints and are still split to it until an owner
  removes the line.

## Test plan

- The plan schema requires `splitWhy`; the split line is written once, only
  with a reason, and replaces the planner's own.
- The plan turn's house rules name the release rule before the project's
  constraints.
- The dependency verdict and the hold apply at 301 lines and not at 300.
- By hand after the release: plan one milestone and compare its issues with its
  releases. After five milestones per project, compare the cost per 100 merged
  production lines and the share of merge requests with a fix round.

## Delivery

One merge request here. The agent guides of the other repositories that name a
line limit change in one merge request each.

## Steering log

- 2026-12-28: the owner chose releases over size as the unit, and leaves
  smaller steps to the planner where they mean several releases.
- 2026-12-28: a limit of 1,000 lines (450 for ai-operator) was drafted and
  dropped: "we go purely by the new rule of releases". The field was removed
  instead of kept unused.
- 2026-12-28: spec approved by the owner.
