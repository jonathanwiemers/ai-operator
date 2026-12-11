# Cross-repo changes

Some changes span two repositories: a feature in your application, and the
configuration in an infrastructure repository that turns it on. An issue can
change any number of [companion repositories](../concepts/glossary.md#companion-repository)
besides its own project, in the same run and the same agent session. This
page shows how the cluster allows companions, how an issue gets them, what
the agent may change there, and how each companion's merge request lands
after the home change.

## An example

Your application lives in `my-group/shop`, and Flux applies
`my-group/infra/cluster` to production. You allow companions once, for the
whole cluster, in the Helm values of ai-operator:

```yaml
crossRepo:
  allowedProjects:
    - my-group/**
  neverProjects:
    - my-group/secrets
  pathLimits:
    - project: my-group/infra/cluster
      paths:
        - clusters/my-cluster/applications/
```

Now any issue of any project may change any project below `my-group`,
except `my-group/secrets` and its own project. In `my-group/infra/cluster`
it may change only files under `clusters/my-cluster/applications/`.

Your milestone needs no extra line:

```text
/agent spec
/agent autopilot
/agent owners @alice
```

When its spec needs the cluster configuration, the planner gives the
issue the companion. The issue gets the label
`agent-repo:my-group/infra/cluster`, its own branch in the companion, and a
draft merge request there. On autopilot, that merge request merges by itself
once the shop's change is released. An issue that needs two projects gets
one label for each, and one branch and one draft merge request in each.

## The cluster gate

One gate decides which projects may be a companion, and no model decides
it. A project may be a companion of an issue when:

- the chart value `crossRepo.allowedProjects` matches it, by full path or by
  glob (`my-group/**` is every project below `my-group`, `*` stays within
  one path segment);
- `crossRepo.neverProjects`, which takes the same globs, does not match it.
  The never-list wins;
- it is not the issue's own project;
- GitLab finds it.

An empty allow-list turns cross-repo changes off. See the
[chart values](../../charts/ai-operator/README.md#values) for the defaults.
No `AgentProject` and no milestone has to name the project. The
`AgentProject` field `spec.crossRepo` is removed, see
[below](#speccrossrepo-is-removed).

The operator keeps the allowed projects in
[`status.companionProjects`](../reference/agentproject.md#statuscompanionprojects)
of each `AgentProject`, newest activity first. The planner, the plan chat
and the Desk offer this list. It is no gate: a project the cluster allows
counts even when the list misses it.

## Path limits

By default, a companion change may touch the whole tree of its project
except the [fixed guard](#what-the-agent-does). The chart value
`crossRepo.pathLimits` narrows that. Each entry has a `project`, a full path
or glob, and `paths`, written like `.gitignore` lines: `*` and `?` within a
name, `**` across folders, a trailing `/` for a folder.

- A companion in a project that one or more entries match may change only
  the union of their `paths`.
- A limit holds for every home project.
- A pattern that matches `.gitlab-ci.yml`, `.gitlab/` or the whole tree is
  invalid. An invalid entry stops the operator at startup, so a typo never
  widens a limit quietly.

## Which issues get a companion

- **The planner** sees the allowed projects. It gives an issue every allowed
  project that its change needs (`repos` in the plan item), and the issue
  gets one label `agent-repo:<project>` for each. On a re-plan, a label the
  planner set follows the new plan: one that is no longer in the list is
  removed.
- **The milestone line** `/agent repo <project>` (a full path such as
  `my-group/infra/cluster`, or its GitLab URL) is optional. It pins the
  project into the planner's list, with the files under its path limit, or
  the top two levels of its tree. It is part of the spec, so changing it
  plans the milestone again. A trailing `merge` is accepted and ignored.
- **You**, as an owner, set the companions of one issue with
  `/agent repo <project> [<project>…]` on the issue, for example
  `/agent repo my-group/app-a my-group/app-b`. The projects the cluster
  grants become the new list, and a project you do not name loses its label.
  The reply names each refused project; if none is granted, the labels stay
  as they are. `/agent repo none` clears all of them. You can also set the labels by hand. A label you set stays on a
  re-plan.

The label has one colon, `agent-repo:<project>`, so GitLab lets an issue
carry several. An older `agent-repo::<project>` label still counts, as one
more companion.

Each label counts on its own for an allowed project when an owner or the bot
added it. Anyone else's label counts only under a milestone line for that
project. Any other label, and a label for a project the cluster refuses, is
ignored, and the issue is told once with the reason. The issue's other
labels still count. Changing the list starts no run. See
[Labels](../reference/labels.md) and [Commands](../reference/commands.md).

## When the plan names a refused project

Sometimes the planner gives an issue a project the cluster refuses: one
that is not allowed or is never-listed, the home project, or one GitLab
does not find. The issue is still created, with the plan's text but no
`agent-repo:` label for it, and the plan comment names the reason. Each
refused project gets its own line:

```text
The plan gives this issue the companion `my-group/secrets`, but the cluster
refuses it. Reason: is never a valid target (--cross-repo-never-projects).
The issue does not get this companion. Do the change by hand (then close the issue with
the done label) or drop the issue; autopilot holds it until then.
```

On autopilot, the issue is held as
[`companionMissing`](pauses.md#companionmissing) before it starts, so no
implementer runs without the companion. The other issues go on, and the
milestone does not pause for it.

The operator asks the owners once, with one prompt on the tracking issue
and in the Desk that lists every held issue:

```text
The plan gives these issues a companion repository the cluster does not
allow, so they are held before they start. How should they go on?
- #14 Rotate the keys: needs `my-group/secrets`

A: Do it by hand (recommended)
B: Drop the issues
C: Decide later
```

- **Do it by hand**: the issues are skipped. Make the change yourself, then
  set `agent::done` on the issue and close it: it counts as merged.
- **Drop the issues**: they are closed with a comment that names who
  answered, and skipped.
- **Decide later**: nothing changes; the issues stay held.

Only owners can answer; the [pilot](pilot.md) never proposes dropping an
issue. The same set of issues is asked about once. A re-plan that changes
the set replaces the prompt. Instead of answering, you can also allow the
project in the chart and re-plan, close the issue with `agent::done`, or
`/agent skip #14`. Without autopilot, you get the plan comment only.

## What you see

**In the Desk**, a milestone with companion merge requests lists them under
*Companions* on its *Issues* tab, also after the issue's task is gone. A
task's header links the merge request of every companion. A companion that is ready
for you to merge is an Inbox item, with a [browser notification](notifications.md). On the
*Metrics* tab, an issue with companions has a *companion* marker: its calls
edit all trees and count to the home issue. See [The Desk](desk.md).

**In GitLab**, each companion's merge request:

- is opened as a **draft** in the companion project, titled
  `<home title> (companion of <home project>#<iid>)`, with the label
  `agent::companion`;
- says `Lands after: <home project>!<home MR> is merged and live.`;
- stays a draft until it can land: the operator marks it ready then.

The home merge request's description gets one line
`Companion: <project>!<iid>` for each companion. A companion without a
change in a run gets no branch and no merge request. If a later run ends
without a change in a companion that had one (the agent reverted it, or the
issue lost its label), only that merge request is closed and its branch
deleted, and the run report says so.

## What the agent does

The agent gets a checkout of every companion on its companion branch, next
to its own project, and edits all of them in one session. Its prompt names what it may
change there: the paths of the matching path limits, or the whole repository
except `.gitlab-ci.yml`, `.gitlab/`, `.gitmodules`, symlinks and submodules.
The companion uses the home project's GitLab token, which stays in the
trusted runner; the agent never sees it. An implementer on cursor runs on
claude for such a run (see
[Fallback engine](../reference/agents-and-models.md#fallback-engine)).

Before any push, the runner checks every commit of every companion branch.
It is all or nothing: one violation in any tree fails the run, and no
repository is pushed, not even a clean one. The check fails when a commit:

- changes a file outside the path limit, when one matches (also a deletion
  or a rename);
- touches `.gitlab-ci.yml`, a `.gitlab/` folder or `.gitmodules`;
- adds a symlink or a submodule;
- is a merge commit;
- or when the files it adds or changes add up to more than 1 MiB.

All but the first are the fixed guard: it holds for every companion, and no
setting turns it off. A file added and removed again later still fails the
check, since a push publishes every commit. The report on the issue names
the path and the reason.

## Review and CI

**The reviewers see every tree** in one input, the home change first, then
each companion in label order. When the diffs together are too big to show
inline, every tree is listed by its changed files, so no companion is cut
off.
The security reviewer is told that the companion goes to production on
merge, and looks for secrets, wider permissions and changes that break when
they apply before the home release.

**CI follows every companion.** Each companion's pipeline gets the same
rules as the home one: failed jobs are retried once, and a red pipeline gets
a CI fix run. All trees share the fix rounds: home is fixed first, then the
companions in label order. The issue stays in `agent::working` until all are
green. A companion still red after the rounds needs your input, with a
comment naming it. See
[CI feedback](while-the-agent-works.md#ci-feedback).

**Before the home merge**, the [merge gate](autopilot.md#the-merge-gate)
needs every companion green at its pushed head, reviewed at that head, open
and mergeable. Autopilot asks GitLab to rebase one once when it needs one.
The first companion that blocks names the pause: a red one pauses as
[`ciRed`](pauses.md#cired), an unreviewed one as
[`notReviewed`](pauses.md#notreviewed), anything else as
[`companion`](pauses.md#companion).

## How a companion lands

Each companion lands on its own, in no fixed order among them. After the
home merge, the operator checks every companion's merge request on every
poll, by fixed rules:

1. **The home change must be live.**
   - A home merge of docs only (`docs/` and Markdown files) is live at
     merge.
   - For ai-operator's own repository (the chart value `selfProject`), the
     running operator must be a release that contains the merge.
   - For a project that tags its default branch (one of its 20 newest tags
     is on a commit from the last 30 days), a tag must contain the merge.
     On autopilot, the companion asks for that release by itself, see
     [Releases](releases.md#a-companion-that-waits).
   - Any other project: merged is enough.
2. **Rebase** once if GitLab says it needs one or has a conflict.
3. **Green and mergeable:** a green pipeline on its head, and GitLab
   reports it mergeable.

Then it is ready, and someone merges it.

**Autopilot merges every companion** of an autopilot milestone, one by
one. At that
moment, the milestone must still be on autopilot and the cluster must still
allow the project. Remove the autopilot marker and autopilot stops. It marks
the merge request ready, waits for its pipeline, merges the checked head,
and then waits for the companion's default branch to be green. Mark the
merge request draft again to take it over yourself.

**Otherwise you merge it.** The operator marks it ready and comments once
on it, mentioning the milestone's [owners](owners-and-pings.md), with the
home merge request, the release that made the home change live, and why
autopilot does not merge it. The Desk shows it in the Inbox. After 7 days
still open, it gets one reminder.

**Blocked.** A failed rebase, a conflict after the rebase, a red pipeline,
an approval it needs, unresolved discussions, or a push by someone else
block the companion. An autopilot milestone then pauses as
[`companion`](pauses.md#companion). The pause ends by itself once nothing
blocks it any more, and `/agent resume` checks it again with one more
rebase and merge. Outside autopilot, the companion's merge request gets one
comment per block, mentioning the owners. A merge or close by hand at any
point is recorded and ends the pause about it.

## Companions and the queue

The next issue does not wait for a companion to land, with one exception:
an issue with a companion on project P does not start while another
companion on P from the same milestone is open. The wait is per project, so
an issue with companions on P and Q waits for an open companion on either.
Two changes to the same companion land one after the other. The tracking issue says what it waits
for (`waits for the companion my-group/infra/cluster!12 of #4 to land`).
This is a wait, not a pause.

The milestone is done only once all its companions have landed, after its
[final release](releases.md#the-final-release). Until then the tracking
issue names the companions it waits for.

A companion of a skipped issue is different: it never lands by itself, and
it does not hold the milestone's done. It does hold the other issues with a
companion on the same project, and if nothing else can go on, the milestone
pauses as [`stuck`](pauses.md#stuck). Merge or close its merge request to
let them start, or to clean it up.

The [retrospective](pilot.md#the-retrospective) lists each companion with
its merge request, state, release and who merged it.

## `spec.crossRepo` is removed

Earlier releases listed companions in the `AgentProject` field
`spec.crossRepo.targets`, and in `crossRepo` of a project set's template.
Both fields are gone from the CRDs: a manifest that still has one fails to
apply, so delete it first, and move any paths you want to keep into
`crossRepo.pathLimits`.

## Next

- [Releases](releases.md): the release a companion waits for.
- [When autopilot pauses](pauses.md#companion): the `companion` pause and
  its ways out.
- [Security](../concepts/security.md#companion-repositories): the fence
  around companions.
- [Chart values](../../charts/ai-operator/README.md#values): the
  `crossRepo` values and their defaults.
