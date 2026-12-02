# Marking a merge request ready starts CI

Status: implemented. Single merge request, no milestone.

## Problem

The jo.wiemers projects run no merge request pipeline for a draft (the
`devops/ci` workflow component from v0.6.0). GitLab starts no pipeline when a
merge request is only marked ready: the head that was a draft has no
pipeline until someone pushes or clicks *Run pipeline*. A human who marks a
merge request ready expects CI to run.

## Goals

1. When a merge request in a project the operator serves goes from draft to
   ready, and its head has no pipeline yet, the operator starts a merge
   request pipeline for it. This covers every merge request of the project,
   human or operator made.
2. At most one pipeline per head: no duplicate when the runner or the
   autopilot gate starts one for the same head.
3. A per-project switch, `spec.ci.pipelineOnReady`, on by default.

## Non-goals

- Pipelines for companion projects that have no AgentProject.
- Ready changes while no webhook delivers them: the poll does not look for
  them.
- Changing when the operator itself marks a merge request ready.

## Decisions

1. **The receiver records, the AgentProject reconcile acts.** The receiver
   stays a wake-up call: it reads only the merge request's IID and the user
   who changed it from a `Merge Request Hook` whose `changes.draft` goes
   `true` → `false` (`action: update`, `state: opened`), records them in the
   in-memory delivery store (`Deliveries.RecordReady`, at most 100 per
   project) and wakes the project. The next full sync takes them after the
   issue phases and before the autopilot phase. Reconciles of one project never overlap, so the ready
   step and the autopilot gate cannot race. Rejected: calling GitLab from
   the HTTP handler (no client there, and it would race the gate).
2. **The bot's own ready changes are skipped.** The runner (`startPipeline`)
   and the autopilot gate (`readyForCI`) start the pipeline for the merge
   requests they mark ready. The runner runs in another pod, so a second
   start there could race; skipping the bot's user ID avoids that.
3. **Checked right before the start.** The step re-reads the merge request
   (still open, not a draft) and lists the pipelines of its head. Any
   pipeline but a `skipped` one counts, as in the runner. Only then does it
   start a merge request pipeline. A 4xx (no merge request pipelines in the
   project) is logged, not retried.
4. **Checkpoint heads stay without CI.** A head that an implement task
   records as its run's checkpoint is left alone, whoever marked it ready.
5. **`readyForCI` checks for a pipeline too.** It no longer starts a second
   one when the head already has one, for example the one this step started
   for a human; it still hands the issue back to the CI loop.
6. **Off with `ci.disabled`.** A project without the CI loop gets no
   pipelines from the operator.
7. **Metric** `ai_operator_ready_pipelines_total{namespace,project,result}`
   with `started`, `exists`, `bot`, `checkpoint`, `not_ready`, `off`,
   `refused` and `failed`; one log line per started pipeline.

## Risks

- After an operator restart, ready changes recorded but not yet handled are
  lost (the store is in memory). Pushing or *Run pipeline* still works.
- A push right after the ready change can race the push's own pipeline; the
  re-check makes that window a few hundred milliseconds.

## Test plan

- Receiver: a draft → ready delivery is recorded with IID and user; other
  merge request updates, closed merge requests and other events are not.
- Delivery store: take returns and clears, dedupes by IID, keeps at most 100.
- Controller: a human's ready change starts one pipeline; none when the head
  has a pipeline, when the bot made the change, for a checkpoint head, for a
  draft again, with `pipelineOnReady: false`; a `skipped` pipeline does not
  count; `readyForCI` starts none when the head has a pipeline.

## Delivery

One merge request (`feat/ready-starts-ci`), about 200 production lines.
