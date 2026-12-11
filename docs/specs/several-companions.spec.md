# One issue can change several projects at once

Milestone: One issue can change several projects at once. Ran on autopilot.

## Goal

1. One issue can change any number of other projects besides its own, in the
   same run and the same agent session. The planner gives an issue every
   project it needs, and an owner sets the list with
   `/agent repo <project> [<project>…]`.
2. Each other project gets its own branch and its own draft merge request.
   The home merge request lists all of them, and so does the task header in
   the Desk.
3. Review, CI and the merge gate cover every tree. The home change merges
   only when every companion is green, reviewed at its head and mergeable.
4. Each companion lands on its own, by the existing rules, after the home
   change is live. Autopilot merges each one, and the milestone is done only
   when all of them have landed.
5. `spec.crossRepo` is gone from the AgentProject and AgentProjectSet CRDs.

## Locked decisions

1. **D3 and D9: any number of companions per issue.** No cap. Each companion
   is resolved on its own, and a refused one gives its own gap or notice.
   Rejected: a cap of 3.
2. **D11: one unscoped label per companion.** The label is
   `agent-repo:<project>` (one colon, so GitLab allows several). An existing
   `agent-repo::<project>` label still counts, as one more entry. An owner's
   `/agent repo A B` sets exactly that list, and `/agent repo none` clears
   all. The counting rule applies to each label on its own: bot or owner, or
   a milestone line for that project. Rejected: keeping the list only in a
   description marker, which would lose labelling by hand.
3. **API lists.** `AgentTask.spec.companions` (map by `project`),
   `status.run.companions`, `status.ci.companions`, `PlannedItem.Repos` and
   `PlannedIssue.MissingCompanions`. The single fields are read as a
   one-entry list for one release, so tasks running at the upgrade go on. The
   operator and the runner write only the lists. `ReviewHeads` is the home
   head plus each companion head, sorted by project.
4. **All or nothing per run.** The runner checks every companion tree before
   any push. One violation in any tree fails the run and no tree is pushed. A
   tree without a change gets no branch and no merge request; its merge
   request is closed when an earlier change was reverted.
5. **One token.** Every companion uses the home token, so the pod keeps one
   `GITLAB_COMPANION_TOKEN`. `AnnotationCompanion` lists all companion
   projects. The agent container holds no GitLab token.
6. **Review, CI, merge gate.** The reviewers see the home diff first, then
   each companion in label order; when the diffs are too big, every tree is
   listed by its changed files. CI follows every companion pipeline, and the
   shared fix rounds fix home first, then companions in label order. The merge
   gate needs every companion green at its pushed head, reviewed at that head,
   open and mergeable; the first blocking one names the pause (`ciRed`,
   `notReviewed`, `companion`).
7. **Landing and queue stay per companion.** Each companion has its own
   `status.companions` entry and lands by the existing rules. The queue rule
   (no second open companion on project P from the same milestone) is per
   project, so an issue with companions on P and Q waits for both. The
   milestone is done once all of them have landed.
8. **D6: `spec.crossRepo` leaves the CRDs**, with `status.droppedTargets` and
   the `CrossRepoReady` condition. `crossRepoPathProblems` and its probes stay
   for the path limits. A manifest that still carries the field fails to
   apply. Rejected: keeping the field ignored for good.

## Steering log

- **Split by layer.** R5 (trees, checks and push) and R6 (merge requests and
  review) were split by layer: the runner's trees first, then the merge
  requests and the review input on top.
- **R7 split in two.** The CI loop and the merge gate became separate issues,
  since the gate reads what the CI loop records per companion.
- **CI and rebase status per companion in the API issue.**
  `status.ci.companions` and the per-companion rebase marker were added with
  the API lists (R2), not with R7, so the later issues only read them.
- **Follow-up for the next milestone.** After one release, an issue removes
  the single fields: `spec.companion`, `status.run.companion`,
  `status.ci.companion`, `PlannedItem.Repo`, `MissingCompanion`,
  `MissingCompanionTarget` and the legacy `Invocation.Companion`. It is not
  part of this milestone, because the fallback has to live one release (the
  planning decision D1075-P1).
- **Docs (R10).** The user pages, the design page and this spec describe the
  result; the chart README and the project references were updated by the
  `spec.crossRepo` removal issue and only checked here.
