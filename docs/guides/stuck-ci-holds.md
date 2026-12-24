# A red merge request and a stuck milestone

This page shows what happens when an issue is held because its merge
request's CI is red, and what you hear when the
[pilot](../concepts/glossary.md#pilot) cannot move a milestone. Read
[When autopilot pauses](pauses.md#cired) first for the pause kinds.

## Run the failed jobs again

A held `ciRed` merge request is often red on one flaky job whose own retry
([`ci.retryFailedJobs`](../reference/lifecycle-and-ci.md#specci)) is used up.
Three things run its failed jobs again:

- `/agent retryJobs #12` on the tracking issue, or the pilot's `retryJobs`
  tool. It works only when the head pipeline is red and on the pushed head.
  The [hold](../concepts/glossary.md#hold) ends while the jobs run, and the
  pilot's use of it counts as a [try](when-you-are-needed.md#tries-per-problem).
- `/agent rebase #12` on a merge request that is already on the default
  branch's head. GitLab would do nothing, so the failed jobs run again
  instead and the tracking issue says "!12 is already on `main`: its failed
  jobs run again instead". When the issue is not held or paused `ciRed`, the
  rebase is refused with that reason, and a pilot rebase is not counted.
- `/agent resume #12`, a stuck or `ciRed` `/agent resume`, and the Desk's
  Resume button. Each runs one remedy per `ciRed` issue: a rebase when the
  merge request is behind the default branch, else a retry of the failed
  jobs. The button reads *Rebase* or *Retry failed jobs*. A second resume on
  the same head while the jobs run does nothing more. Other hold kinds
  resume as before.

## When the milestone stays stuck

When a milestone is paused [`stuck`](pauses.md#stuck) and every held issue
has used up its [tries](when-you-are-needed.md#tries-per-problem)
([`pilot.maxTriesPerProblem`](../reference/agentproject.md#specpilot)), you
get one prompt per problem that lists what was already tried. A new push does
not start the tries again.

An issue may have no such prompt, for example because the milestone has no
pilot. Then the operator waits
[`pilot.escalateAfter`](../reference/agentproject.md#specpilot) and
posts one comment on the tracking issue. It mentions the owners and
lists each held issue with its reason and the ways out. The Desk raises a
*Problems* [notification](../reference/notifications.md) "Milestone stuck ·
<milestone>" that opens that event. A new pause, a new head or a resume
arms it again.

## Next

- [When autopilot pauses](pauses.md): every pause kind and its ways out.
- [When you are needed](when-you-are-needed.md): what the pilot solves alone,
  and what waits for you.
- [The pilot](pilot.md): what it does on its own.
- [Commands](../reference/commands.md): `retryJobs #N` and `resume`.
