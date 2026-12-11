# Agents change any allowed project without companion setup

Milestone: Agents change any allowed project without companion setup. Ran
on autopilot.

## Goal

1. An issue can change any GitLab project the cluster allows
   (`crossRepo.allowedProjects`, minus `crossRepo.neverProjects`), besides
   its own. No project lists its companions any more, and the milestone
   needs no `/agent repo` line.
2. The planner and the Desk plan chat see the allowed projects. When the
   planner gives an issue another project, the issue gets that companion
   right away. It is held `companionMissing` only when the project is not
   allowed, is on the never-list, is the home project or does not exist.
3. In another project, an agent may change the whole tree except the fixed
   guard: `.gitlab-ci.yml`, anything under `.gitlab/` and `.gitmodules`;
   symlinks and submodules; merge commits; more than 1 MiB of added or
   changed files. The one narrowing left is the cluster's
   `crossRepo.pathLimits`.
4. On an autopilot milestone, autopilot merges every companion's merge
   request once it can land. No milestone line ending in `merge` and no
   `autoMerge` flag is needed any more.
5. `spec.crossRepo` on an AgentProject or a project set template is
   ignored, and the project says so in a condition. The netcup01 projects
   no longer carry it.

## Background

Before this milestone a companion took three gates, and all had to agree
(see [Cross-repo changes: companion repositories](cross-repo-changes.spec.md)
and [A milestone that needs a companion repository gets one](companion-plan-gap.spec.md)):

- **Cluster.** The chart's `crossRepo.allowedProjects` and
  `crossRepo.neverProjects` (flags `--cross-repo-allowed-projects`,
  `--cross-repo-never-projects`), both globs of `internal/projectglob`.
- **AgentProject.** `spec.crossRepo.targets[]` with `project`, `paths`
  (at least one), `autoMerge` and `tokenSecretRef`, checked by
  `ValidateCrossRepo`. Project sets copied template targets to their
  children and reported the ones `exclude` matched in
  `status.droppedTargets`.
- **Milestone.** `/agent repo <project> [merge]` lines (`internal/rules/repo.go`),
  checked against the valid targets by `milestoneRepos`.

Every operator use went through `crossRepoTargets`: `milestoneRepos`,
`syncCompanion`, the owner command `/agent repo`, `mergeSwitches`, the
`companionMissing` prompt and its `addRepo` answer, and `buildPod`. The
GitLab guard built its `Policy` from the same targets. The planner was
offered only the milestone's repo lines (`planTargets`), and `resolveRepo`
cleared any other `repo` and reported a gap. The plan chat listed the
unvalidated targets. The Desk create dialogs offered the targets as
checkboxes and wrote repo lines. Autopilot merged a companion only with a
`merge` line, the milestone on autopilot and the target's `autoMerge`.

The setup cost showed in practice: every new companion needed an
AgentProject change through the infra repository and a milestone line,
and a plan that named a project without a line held its issue.

The CRDs are strict: Flux fails to apply a manifest with a field the
installed CRD does not know. So `spec.crossRepo` can only leave the CRD
after the manifests stop using it.

## Decisions (locked)

1. **D1: the cluster is the only gate.** A project may be a companion when
   the allow-list matches it, the never-list does not, it is not the home
   project, and GitLab finds it. Both lists keep their globs; the
   never-list wins; an empty allow-list turns cross-repo changes off.
   Rejected: only projects the operator watches; every project the bot
   token reaches (the bot is group Maintainer and could read a secrets
   repository).
2. **One resolver.** `aiv1.ResolveCompanion(home, project, allowed, never,
   limits)` returns the companion's effective `project` and `paths`, or the
   reason it is refused. Every former user of `crossRepoTargets` and the
   guard's `Policy` switch to it. The `spec.crossRepo` types stay in the CRD
   until the next milestone.
3. **D2: no milestone line needed.** The planner may set `repo:` to any
   allowed project. A plan label (set by the bot) or an owner's label or
   `/agent repo <project>` counts with or without a line; anyone else's
   label counts only under a line. A `/agent repo` line pins a project into
   the planner's list with its tree; its `merge` word is parsed and
   ignored. `companionMissing` stays for a refused project; its prompt
   offers *Do it by hand*, *Drop* and *Decide later* (`addRepo` removed).
4. **D4: whole tree by default.** A companion's `paths` is empty unless a
   path limit matches. Empty `paths` means the whole tree minus the fixed
   guard.
5. **D12, D10: path limits move to the cluster.** The chart value
   `crossRepo.pathLimits`, a list of `{project, paths}` (project a full path
   or glob, paths gitignore-style), rendered as `--cross-repo-path-limits`
   (JSON). A matching companion gets the union of the matching entries'
   paths. No pattern may match `.gitlab-ci.yml`, `.gitlab/` or the whole
   tree; an invalid entry stops the operator at startup. The limit holds
   for every home project.
6. **D6: `spec.crossRepo` is removed in two steps.** This milestone ignores
   it: an object that still has it gets `CrossRepoReady=False`, reason
   `Ignored`, message `spec.crossRepo is ignored and will be removed:
   delete it`; without it, no condition. Sets no longer drop or report
   template targets. The netcup01 manifests drop the field as an infra
   companion that lands after the release. The next milestone, "One issue
   can change several projects at once", removes the types.
7. **D5: autopilot merges every companion.** `CompanionSpec.AutoMerge` is
   true exactly when the home issue's milestone is on autopilot;
   `mergeSwitches` checks at merge time that it still is and that the
   project is still allowed. Every companion uses the home token.
8. **D7: the project list.** `AgentProject.status.companionProjects`: the
   allowed projects by full path, newest activity first, at most 200,
   without archived, home and never-listed projects, refreshed at most
   every 15 minutes, empty without an allow-list. Exact entries are checked
   with `GetProject`, glob entries listed through the group of their fixed
   leading segments. Not a gate. File trees (200 entries in total) are read
   only for pinned projects: under the path limit, else the top two levels.
9. **D8: the Desk create dialogs drop the repo checkboxes.** Draft
   companions stay as badges, validated against `companionProjects`. The
   create request still accepts `repos` for compatibility.

## Requirements

- **R1** Resolver, path limits, flag, chart value and startup validation.
- **R2** Guard: `NewPolicy` from the allow and never lists; `ForCompanion`
  allows writes only in the task's companion, merges only with its
  `autoMerge`.
- **R3** `status.companionProjects` and `companionProjectsAt`.
- **R4** Issues, `/agent repo`, merge, the pod token, the `Ignored`
  condition, sets, and the three-answer `companionMissing` prompt.
- **R5** Planner and plan chat offer the pinned lines and
  `companionProjects`; `resolveRepo` grants any allowed project and names
  the reason of a refusal.
- **R6** `checkCompanion` with empty `paths` checks only the fixed guard;
  prompts say "the whole repository except `.gitlab-ci.yml`, `.gitlab/`,
  `.gitmodules`, symlinks and submodules".
- **R7** Desk: `PlanView.CompanionProjects`, `companionRepos` validates
  against it, both create dialogs drop the checkboxes.
- **R8** Infra: remove `spec.crossRepo` from every manifest under
  `clusters/netcup01/applications/ai-operator/projects/` in
  `jo.wiemers/infra/cluster`.
- **R9** Docs: the cross-repo guide, AgentProject and AgentProjectSet
  reference, glossary, security, pauses, write a milestone, commands, Desk
  API, chart README, and this spec.

## Constraints

- Under 300 production lines per merge request.
- No CRD field is removed: manifests that still carry `spec.crossRepo` must
  keep applying.
- With an empty `crossRepo.allowedProjects` nothing changes: no companion,
  no project list, prompts unchanged.
- Never-listed projects never reach an agent pod, a planner tree or a
  prompt list.
- The runner's fixed guard and the home-first landing rules stay as they
  are. The agent container never holds a GitLab token.
- One companion per issue; the label stays `agent-repo::<project>`.
- No new dependencies. At most one listing per allow-list entry every 15
  minutes per AgentProject.

## Non-goals

- Several companions per issue, and removing `spec.crossRepo` from the CRD
  (next milestone).
- Changing the chart values of the netcup01 HelmRelease: the owner sets
  `allowedProjects`, `neverProjects` and `pathLimits` by hand.
- Per-home-project path limits, or a per-project brake on autopilot
  merging.
- Planner trees for every allowed project, or reading files on demand.
- Changing the landing order or the queue rule for two companions on one
  project.

## Acceptance

- **Goal 1.** With `crossRepo.allowedProjects: ["jo.wiemers/**"]` and no
  `spec.crossRepo`, a milestone without a repo line whose plan needs
  `jo.wiemers/some-app` gives the issue `agent-repo::jo.wiemers/some-app`,
  both checkouts, and a draft merge request there.
- **Goal 2.** The planner's prompt and the plan chat list the allowed
  projects. A never-listed project in a plan holds the issue
  `companionMissing` with three answers; an allowed one creates no hold.
- **Goal 3.** A companion change anywhere in an unlimited project passes; a
  change outside a matching path limit, or touching `.gitlab-ci.yml`, fails
  before any push and names the path.
- **Goal 4.** On autopilot the companion merges by itself once the home
  change is live and it is green; with the autopilot marker removed, the
  owners are asked.
- **Goal 5.** An AgentProject with `spec.crossRepo` shows
  `CrossRepoReady=False`, reason `Ignored`; no manifest under
  `clusters/netcup01/applications/ai-operator/projects/` has `crossRepo`.

## Steering log

One line per change of plan or narrowed requirement:
`- YYYY-MM-DD, Rn (#issue or commit): what changed and why; follow-up`.

- 2026-12-10, plan: R1 and R2 built together (one resolver and the guard
  policy built from it, commit 3fe843f7); R4 split in two merge requests,
  the gate for issues, commands, merge and the pod token (b8a0ab67), then
  the `Ignored` condition, sets and the three-answer prompt (b8b6ddb5).
  R6 came first (92a2d441), R3 (1ba0f6b2), R7 (c4c0013f) and R5 (be9e58a4)
  followed. The docs and the infra change (R8, R9) are one issue, #1060,
  last, so its companion lands after the release with R4.
- 2026-12-10, R5 (be9e58a4): widened slightly. The plan chat keeps a draft
  companion the gate grants even when `companionProjects` misses it (the
  list is not a gate, Decision 8), and drops only refused names with a
  note. No follow-up.
- 2026-12-10, R4 (b8a0ab67, b8b6ddb5): as planned. The Go doc comments of
  `mergeSwitches` and `CompanionSpec.AutoMerge` still mention the `merge`
  line and the target's `autoMerge`; the code does not check them.
  Follow-up: correct the comments with the next milestone, which removes
  the types (not opened by the docs issue, which cannot open issues).
- 2026-12-11, R8 (#1060): the first run's companion commit carried a
  `mise.lock` rewritten by a tool install in the companion checkout and was
  refused by the runner's allowed paths; redone with only the manifest. The
  diff removes the three `crossRepo` blocks (bloop, ai-operator, lintel)
  of the netcup01 AgentProjectSet with the comments that described them.
  No narrowing.
- 2026-12-11, R9 (#1060): as planned, plus Labels, Project sets
  and the cross-repo section of the design page, which still described the
  three gates. The chart README no longer says an empty allow-list sets
  `CrossRepoReady=False`: without `spec.crossRepo` there is no condition.
  No narrowing.
