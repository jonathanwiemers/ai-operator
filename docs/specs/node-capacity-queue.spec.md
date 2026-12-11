# Agent runs queue until their node has room for them

Milestone: Agent runs queue until their node has room for them. Ran on autopilot.

## Goal

1. An agent pod is created only when its CPU and memory requests fit on a node
   it may run on. Until then its task stays `Queued` with a message that names
   the node, e.g. `waiting for room on mbp (needs 3Gi memory, 1.2Gi free)`.
2. The fit check uses the scheduler's rules: the node's allocatable resources
   minus the requests of every unfinished pod on it, CI pods and warm pods
   included. No new cap setting.
3. When room frees up, queued tasks from all projects compete in one order:
   the urgent lane, then review-only runs, then the task that has waited
   longest.
4. netcup01 sets realistic agent memory requests (3Gi), so the cap matches
   real use (companion change in `jo.wiemers/infra/cluster`).

## Background

On 2026-12-09/10, `mbp` raised "Node OOM kill" eight times in one night. Each
was an agent pod killed at its 4Gi limit while it ran `make deadcode` or
`make vulncheck`. Up to 9 agent pods ran on `mbp` at once across all projects,
and the node peaked at 13.9 of 15 GiB. Agent pods requested 1Gi each, so the
project caps, which count per project only, did not see the node fill up.
Pods that use leader election on `mbp` also lost their leases.

## Locked decisions

1. **The node decides, not a counter.** The effective request is the larger of
   the sum of the containers and the largest init container. A node fits when
   it matches `nodeSelector`, its taints are tolerated, it is Ready and not
   cordoned, and free room covers the request. A bound workspace limits the
   check to its node (the PVC's `volume.kubernetes.io/selected-node`).
2. **The project cap stays** and applies first.
3. **One order across projects:** urgent lane, review-only, earliest
   `status.queuedAt`, name. Within a project `QueueLess` picks the candidates.
   A task does not start while a better-ranked task waits for the same node and
   the rest would not fit both.
4. **Warm pods count.** Reclaiming them is a non-goal.
5. **Cheap reads.** Nodes and pods come from the cache; pods through a field
   index on `spec.nodeName`.
6. **Races are tolerated.** The scheduler leaves one pod `Pending`; it counts as
   used room for later tasks.

## Requirements

- **R1 Fit calculation:** the pure function `nodeFit`, the field index and the
  nodes RBAC.
- **R2 Admission and order:** the fit check after the project cap, the
  `Queued` message, `status.queuedAt`, and the cross-project order.
- **R3 Metrics:** `ai_operator_queued_for_room{node}` (gauge) and
  `ai_operator_fit_refusals_total{node}` (counter).
- **R4 Realistic requests:** netcup01's agents request `3Gi` memory (limit
  `4Gi`) and ai-operator's `maxConcurrentRuns` goes back to 4. Companion issue.
- **R5 Docs:** [Node room](../guides/autopilot.md#node-room),
  [queue status](../reference/status-and-history.md#agenttask-queue-status), the
  metrics, the chart README and the design page.

## Non-goals

- Evicting or shrinking warm pods.
- Fit checks for resources other than CPU and memory.
- A per-node or operator-wide run counter.
- Moving agents to other nodes, or arm64 agent images.
- Plan, research and pilot pods.

## Acceptance

- With `mbp` full, a new task is `Queued` with "waiting for room on mbp …" and
  has no pod. It starts within one retry (30s) after room frees up.
- A CI job that takes 4Gi on `mbp` delays the next agent start until it ends.
- With room for one pod, a bloop task queued at 10:00 starts before an
  ai-operator task queued at 10:05.
- After R4, netcup01 agent pods request 3Gi and a night of autopilot raises no
  "Node OOM kill" alert.

## Steering log

- **R1 and R2's admission in one merge request.** A `nodeFit` without a caller
  would fail `make deadcode`, so the function, the index and the admission
  check shipped together.
- **Order and metrics in a second merge request.** The cross-project order
  (`status.queuedAt`, the `, behind <project> #<issue>` suffix) and the two
  metrics came after the admission.
- **R4 is the companion of the first merge request.** It lands once the release
  with the admission is live.
- **No nodes permission, no check.** The operator probes with a
  SelfSubjectAccessReview at start. Without `list` and `watch` on nodes it keeps
  the project caps only and logs once.
- **Unbound agent pods count by owner.** A pod without a node counts only if an
  existing AgentTask controls it and it could run on the node, so a copied label
  cannot take room.
- **Docs (R5)** were written after both code merge requests, so they describe
  the merged messages and metric names.
