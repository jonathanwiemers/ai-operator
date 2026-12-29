# Measure a prompt change

This page shows how you find out whether a change to a prompt or to your
house rules helped. The Desk's Metrics page lists how issues went under each
version of them: review calls, blocking findings, fix calls and cost. You
read the numbers and decide; nothing changes on its own.

## The two versions

Every agent call carries two versions. Each is a short hash: the same text
always gives the same version, and any change to it gives a new one.

- **Prompt version:** the system prompt of a [role](../concepts/roles.md),
  with the `instructions` you gave that role. Each role has its own.
- **Guide version:** the repository's `CLAUDE.md` and `AGENTS.md`, as
  committed where the call started. All roles of a project share it.

For example, you add a rule to the implementer in the AgentProject:

```yaml
spec:
  agents:
    implement:
      instructions: |
        Add a test for every error path you touch.
```

The next implement call has a new prompt version. When you merge a change to
`CLAUDE.md` instead, the next issue that starts from it has a new guide
version.

## Compare two versions

1. **Change one thing.** Edit the role's `instructions`, or merge a change
   to `CLAUDE.md` or `AGENTS.md`. Note the day.
2. **Let issues run** until at least 5 of them are merged under the new
   version.
3. **Open *Metrics*** in the rail, pick the project, and pick a range that
   covers issues from before and after the change, such as 90 days.
4. **Find the two rows** in *Prompt versions*. A change to `instructions`
   is in the table *Prompt versions*, in the rows of that role. A change to
   `CLAUDE.md` or `AGENTS.md` is in the table *Guide versions*. The newest
   version comes first: *First seen* is the day of your change, and the row
   of the same role below it is the version before.
5. **Compare the figures** of the two rows.

For the rule above, the implementer's rows could read:

| Role | Version | First seen | Last seen | Issues | Review calls per issue | Blocking findings per issue | Fix calls per issue | Per 100 written lines |
|------|---------|------------|-----------|--------|------------------------|-----------------------------|---------------------|-----------------------|
| implement | `3f9a1c07be42` | 12/1/2026 | 12/22/2026 | 9 · 7 merged | 1.4 | 0.6 | 0.4 | $11.20 |
| implement | `a81d5e90c6f3` | 11/2/2026 | 11/30/2026 | 14 · 12 merged | 2.1 | 1.7 | 1.2 | $13.90 |

Under the new version, reviewers block less often and fewer fix calls
follow. The cost per 100 written lines fell too, so the rule pays for the
tests it asks for. If the blocking findings had stayed the same and the cost
had risen, you would take the rule out again.

What the figures count:

- **Issues** with calls in the range, and how many of them are merged.
- **Review calls, blocking findings and fix calls** are means over those
  issues. A finding reported in two review
  [rounds](../concepts/glossary.md#round) counts twice.
- **Per 100 written lines** is the known cost of the row's issues, all their
  calls included, for every 100
  [written lines](../concepts/glossary.md#written-lines) of the merged ones.
- **First seen** and **Last seen** look at all stored calls, also outside
  the range.
- *—* means there is nothing to count: no issue, or no written lines.

Each table shows 5 rows; *Show all* adds the rest. The section follows the
range and the project filter. Without that filter it shows one project,
which you pick there.

## Which version an issue counts for

An issue can run under several versions, for example when you change
`CLAUDE.md` while it is in review. It still counts once per role, as a
whole: for the version whose calls cost the most in the range.

- For the implementer and for the guide version, only the implement calls
  decide, not its fix, CI and conflict calls.
- For any other role, such as the reviewer, that role's calls decide.
- When calls without a version cost the most, the issue counts for none.

A version can therefore have calls but no issues. Its row shows *0 · 0
merged* and no figures.

## See what reviewers find

The *Review findings* section says what is behind the blocking findings. It
has two tables for the range:

- **By reviewer and severity:** how many findings each reviewer had per
  project, from `blocker` to `nit`.
- **Most frequent titles:** the 10 titles that come up most often, with
  their count and the number of
  [milestones](../concepts/glossary.md#milestone) they came up in.

Use it to pick the next change. A title that returns in several milestones,
such as "Error is dropped without a log line", is a good candidate for a
rule in `CLAUDE.md`. After the change, pick a range that starts on that day
and check that the title is gone. The weekly [lessons](lessons.md) look for
such titles too and propose the rule. For an accepted one they show
[whether the problem came back](lessons.md#see-whether-the-problem-came-back).

Titles match only when they are the same text; upper and lower case and
outer spaces do not matter. Two wordings of one problem count as two titles.

## Limits

- **At least 5 merged issues.** A row with fewer is greyed out with "too few
  to compare". A few big issues still move a row with more.
- **No data from before the release.** Calls and findings from before
  ai-operator recorded them have no version and are not filled in. Older
  data also expires with the
  [history retention](../../charts/ai-operator/README.md#research).
- **Your change is not the only cause.** A prompt version also changes with
  an operator upgrade, the role's subagents or read gate, the pod's resource
  limits and changed toolchain pins. The full list is in
  [Review findings and versions](../reference/status-and-history.md#review-findings-and-versions).
- **The hash does not say what changed.** Match *First seen* with your own
  changes and upgrades.
- **Other things move the figures too:** the model, the effort, the
  reviewers and the kind of issues. Change one thing at a time. To compare
  models or effort side by side, run an experiment, see
  [Cost levers](cost-levers.md).

## Next

- [Review findings and versions](../reference/status-and-history.md#review-findings-and-versions):
  the fields on a task.
- [Lessons](lessons.md): weekly proposals for such changes, with their
  evidence.
- [The Metrics page](metrics-page.md): its other
  sections and filters.
- [Agents and models](../reference/agents-and-models.md#roles): the
  `instructions` of each role.
