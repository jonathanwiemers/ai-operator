# A flaky red MR gets its jobs run again, and a milestone that cannot move says so

Status: archived. The milestone's spec, run by autopilot. The docs requirement
(R6, issue #937) wrote this file. Where this spec and the docs disagree, the
docs win: see [The pilot](../guides/pilot.md),
[When autopilot pauses](../guides/pauses.md),
[notifications](../reference/notifications.md) and
[`spec.pilot`](../reference/agentproject.md#specpilot).

## Goal

1. When an active issue is held because its MR's CI is red, the pilot can run that pipeline's failed jobs again (the tool `retryJobs`), and the hold ends while they run.
2. A rebase asked for an MR that is already on the default branch's head does nothing in GitLab. The operator then runs the failed jobs again instead, says so, and the pilot's intervention is not spent on nothing.
3. `/agent resume #N` and the Desk's resume on an issue held for red CI start something that can turn it green (a rebase when the MR is behind, else a retry of the failed jobs).
4. When a milestone is paused as stuck and the pilot has no interventions left for any held issue, the owners hear about it within `pilot.escalateAfter` (default 2 h): one comment on the tracking issue and a Desk notification.

## Background

A milestone stopped for three days (2026-11-28 to 2026-12-01) and held the next ones behind it. An issue was held `ciRed` on one flaky job; the CI loop's one retry was used up. The pilot proposed `rebase` twice, but the MR was already on the default branch, so GitLab did nothing, the gate found the same red pipeline and both interventions were spent. Four presses of "go on" lifted the hold and the gate set it again a second later. The milestone paused `stuck` and nobody was told. A manual rebase after `main` moved gave a new pipeline.

## Decisions

1. New pilot tool `retryJobs, issue N`, not a wider `retryPipeline`. It retries the failed jobs of the head pipeline of the issue's MR, only when that pipeline is red and on the pushed head. It is an exit of `ciRed` holds and pauses and counts as an intervention.
2. A rebase that cannot move the MR becomes a retry when the item is held or paused `ciRed` with a red head pipeline, and says so on the tracking issue. Otherwise it is refused with that reason and not counted.
3. Resume on a `ciRed` hold runs the same remedy: a rebase when the MR is behind, else a retry. At most one remedy per issue and head; a second resume on the same head does nothing more.
4. Escalation once per stuck pause, after `pilot.escalateAfter` (`2h`, `0` off): one comment mentioning the owners and a Desk notification. A new pause, a new head or a resume re-arms it. Rejected: raising the intervention cap.
5. The CI loop's own retry (`ci.retryFailedJobs`) does not change.

## Requirements

- **R1** `retryJobs` (Decision 1): pilot tool and `/agent retryJobs #N`.
- **R2** A rebase on an up-to-date MR becomes a retry (Decision 2).
- **R3** Resume on a `ciRed` hold acts (Decision 3).
- **R4** `pilot.escalateAfter` and the escalation comment (Decision 4).
- **R5** The Desk notification "Milestone stuck · <milestone>" opens the event; the resume button reads "Retry failed jobs" or "Rebase".
- **R6** Docs: the pages named above, the commands reference, the design page and this spec.

## Steering log

One line per change of plan or narrowed requirement: `- YYYY-MM-DD, Rn (#issue): what changed and why; follow-up #n`.

- 2026-12-02, R1: `retryJobs` added as planned: pilot tool and `/agent retryJobs #N`, an exit of `ciRed`, counted as an intervention. No narrowing.
- 2026-12-02, R2: a rebase on an MR already on the default branch retries the failed jobs when held or paused `ciRed` with a red head pipeline, else is refused and not counted. No narrowing.
- 2026-12-02, R3: resume, a stuck or `ciRed` `/agent resume` and the Desk's resume run one remedy per `ciRed` issue and head. No narrowing.
- 2026-12-02, R4: `pilot.escalateAfter` and the once-per-pause comment as planned. No narrowing.
- 2026-12-02, R5: the "Milestone stuck" notification and the two button labels as planned. No narrowing.
- 2026-12-02, R6 (#937): docs as planned, plus `retryJobs #N` in the commands reference. No narrowing.
