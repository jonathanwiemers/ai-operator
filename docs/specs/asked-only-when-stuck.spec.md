# You are asked only when the operator is stuck, with the cause and ways to fix it

Milestone: You are asked only when the operator is stuck, with the cause and
ways to fix it. Ran on autopilot. What was narrowed or decided on the way is
in the [Steering log](#steering-log).

## Goal

1. While the operator or its pilot still works on a problem, no owner is
   notified: no GitLab mention, no browser or push notification, no *Needs
   you* entry. This holds for autopilot milestones and the loose issues queue.
2. An owner is notified once when the operator cannot get further.
3. That one message says what is wrong, why, what was tried, and which ways
   there are to fix it. A bare "No issue can start" no longer appears.
4. The pilot can look for the cause itself: it reads GitLab and the cluster,
   read-only, without ever holding a token.
5. Problems the operator is working on stay visible in the Desk, without a
   notification.

Before, a hold or a pause mentioned the owners at once, before the pilot had
started. The Desk made an Inbox item of every open problem. The reason was one
long operator sentence, or only the name of the pause kind.

## Decisions

- **D1, two milestones.** This one makes problems quiet and explains them. The
  next one rebuilds the Loose issues tab.
- **D2, scope.** Loose issues and autopilot milestones follow the same rule.
- **D3, when a problem is handed over.** The first of: `triesUsed`,
  `ownersChoice`, `pilotUnavailable`, `noProgress` (nothing moved for
  `spec.pilot.escalateAfter`).
- **D4, timed answers are quiet.** If the announced time passes and the answer
  cannot be taken, the problem is handed over at once.
- **D5, read access** through the runner: this project and the companions the
  cluster allows in GitLab; pods, logs, events and the operator's resources in
  the agent namespaces and the operator's, plus node status. Never Secrets.
  Rejected: the whole cluster, because logs of unrelated apps could end up in a
  GitLab comment.
- **D7, how the pilot reads.** A small MCP server of the runner on `127.0.0.1`
  with a fixed list of read operations. Rejected: giving the model a token,
  and free API paths.
- **D8, what must not leak.** Every project member can read the summary. So
  only this project's logs and the operator's are readable, lines naming
  another project are left out, and every result is redacted.
- **D9, one setting for the safety net.** `escalateAfter` keeps its name and
  default and covers every problem without progress. Rejected: a second,
  nearly equal field.
- **D10, never wait for the summary.** After 15 minutes the owners get the
  operator's facts. A later summary replaces them without a notification.
- **D11, one mention per hand-over,** in the comment on the tracking issue.
- **D12, cluster reading is on by default,** with a chart value to turn it
  off, through a service account of the pilot's pods only.
- **D13, what is no problem for an owner:** their own pause, a wait with a
  known end, a flaky job on a green default branch.

The milestone has no D6.

## Requirements

- **R1:** one entry per open problem in `status.problems`.
- **R2:** one function decides the hand-over. An owner's action takes it back,
  "Do nothing" leaves the problem open and quiet. It replaces the escalation
  of a stuck pause.
- **R3:** holds, pauses, failed runs and prompts about a problem mention
  nobody. The hand-over comment does, once.
- **R4:** the chart value `agent.pilotClusterRead.enabled` and the service
  account `<agent.serviceAccountName>-pilot`.
- **R5:** the read server: 40 reads per call, 40,000 characters and 30 seconds
  per read, a random port and token per call, redacted results.
- **R6:** the GitLab operations: issues, merge requests, pipelines and job
  logs, commits and files. Confidential issues say only that they are.
- **R7:** the cluster operations: pods, pod logs, events, nodes, AgentTasks
  and this AgentProject, without environment values.
- **R8:** an assessment may read, and writes a `summary`; an option may be a
  fix by hand. At most $2 per assessment.
- **R9:** the operator's own explanation for every kind of problem, without a
  model call.
- **R10:** an Inbox item only once a problem is handed over; the others under
  *The operator is on it*.
- **R11:** the problem, pause and Loose issues cards show the explanation.
- **R12, R13:** docs, this spec and the areas file.

## Steering log

- **The operator's own log is not readable yet (R7, #1219).** Lines about
  other projects can only be told with the names of all AgentProjects, and the
  agent role does not let the pilot list them. The filter is built and tested,
  but in a cluster the log is withheld with that reason. The owners accepted
  this as a limit under R4 (milestone rule R1) and left the rest to a follow-up
  issue.
- **Redaction knows the values of the pod's start (R7).** Values that
  `spec.agents.env` takes from a Secret or ConfigMap are redacted as they were
  when the pilot's pod started. A log written with another value can show it,
  and very short values are not redacted. The security page says so.
- **More is hidden than asked for (R6).** Internal comments are not shown, and
  titles of confidential issues are replaced wherever they appear. A project
  with 2000 or more confidential issues is not readable.
- **A red default branch with the time limit off (R3).** With
  `escalateAfter: 0` nothing would hand over a branch that does not move, so
  its issue mentions the owners at once, as without a managing pilot.
- **An agent's question that waits for an owner mentions them itself (R3).**
  The hand-over comment about the same problem then carries no second mention.
- **A new question is quiet for 10 minutes in the Inbox (R10),** until its
  problem is recorded. After that it is an item, so that it never stays unseen.
- **The removed field left last (D1229-P1).** `status.autopilot.escalation`
  went in the last merge request, since the operator and the Desk stopped using
  it in two that ran at the same time.
- **A page of its own for the problem status (R12).** The status reference was
  at its page cap, so `status.problems`, the summaries, the tries and the
  timed answers are on [Problem status](../reference/problem-status.md).
- **Checked after the release.** The rights of the service account, one mention
  and one push on a real device, a run killed for memory and the pilot without
  cluster reading need a live install. They are owner checks on the last merge
  request.
