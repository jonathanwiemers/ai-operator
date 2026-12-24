# History events

This page is for scripts and dashboards that read what happened in a
project: the events in the research database that the Desk's streams,
timeline, lines of code and pause figures come from. The status fields next
to them are in [Status and history](status-and-history.md).

## Example

Autopilot merged the merge request !34 of issue #12:

```json
{
  "kind": "merged",
  "issue_iid": 12,
  "mr_iid": 34,
  "data": {
    "sha": "3f2a9c1",
    "lines": {
      "production": {"added": 40, "deleted": 5},
      "tests": {"added": 60, "deleted": 0},
      "docs": {"added": 10, "deleted": 0},
      "generated": {"added": 0, "deleted": 0}
    }
  }
}
```

## Events

The operator writes history events to the research database, one row per
event with a unique key, so writing one twice keeps one row. They expire
after the history retention, `research.historyRetention` (the default is in
the [chart values](../../charts/ai-operator/README.md#research)). Every
event has its namespace and project, the milestone, issue and merge request
numbers where they apply (`milestone_iid`, `issue_iid`, `mr_iid`), a
`kind`, a time and `data`.

| `kind` | When | `data` |
|--------|------|--------|
| `note` | The operator read a new comment on an issue or a merge request, by anyone but GitLab itself. Written once per comment and keyed `note/<comment ID>`. The author is in the `actor` column. | `body`, the comment's full text; `noteable` (`issue` or `mr`); `url`; and `bot: true` for the operator's own comments. |
| `merged` | Autopilot merged an issue's merge request. The issue's merge time is its latest `merged` event. | `sha`, `mergeRequestURL`, and `lines` (a `mergedLines` object) when the merge was measured. |
| `companion.merged` | A companion merge request of an issue merged. Recorded under the home project, milestone and issue, with the companion's merge request in `mr_iid`, and keyed `companion/<companion path>/<merge request>/merged`. It is a kind of its own, so it does not move the issue's merge time. The Desk's streams do not show it. | `companion` (the companion's path), `sha`, `mergeRequestURL`, and `lines` when measured. |
| `autopilot.paused` | An autopilot milestone [paused](../concepts/glossary.md#pause), or the pause changed its kind. Recorded on the milestone's tracking issue. | `kind`, `reason`, and `item`, the issue it paused for. |
| `autopilot.resumed` | The pause ended. | The same, plus `resolvedBy`, `via` (how it ended) and `pausedSec`. |
| `hold.set` | An issue of an autopilot milestone got a [hold](../concepts/glossary.md#hold), or its hold restarted. Its time is the hold's start. | `holdKind`, `reason`, and `since`, the hold's start (RFC 3339). |
| `hold.cleared` | The hold ended: it was lifted, or the issue merged, was skipped or left the milestone. | The same as its `hold.set`. |
| `ci.started` | A new pipeline of an issue's merge request is `Pending` or `Running`: a new commit, also one a rebase pushed in review, or a new pipeline after a final state. Written once per pipeline and keyed `ci/<sha>/<pipelineID>/started`, with the pipeline ID 0 while GitLab has reported none. An ID reported later writes no second event. Summary "CI started on #42". It starts the issue's CI segment on the Timeline. No notification. | `sha`, `pipelineID` and `round`, the CI fix round. |
| `item.skipped` | Autopilot skipped an issue. Written once per issue. | None. |
| `milestone.started` | A milestone's issues are planned: its spec task's plan went from empty to non-empty. Written once; a later re-plan writes no second event. Summary "Milestone planned: N issues". | `issues` (the planned count) and `title`. |
| `autopilot` | A milestone's autopilot changed its phase (`Running`, `Paused`, `Done`, `Off`). Recorded on the tracking issue. | `phase`, `reason` while paused, and `title`. |
| `release.decided`, `release.started`, `release.ended` | A release of the milestone was decided, its pipeline started, or it ended. | `releaseID`, `by`, `afterIssue`, `final` and `title`; `release.ended` also `state` (`Released`, `Failed`, …), `version` and `reason`. |
| `lesson.proposed` | A lessons run stored a proposal to improve the prompts or house rules. The summary of every `lesson.*` event is the proposal's title. Each is written once per proposal, keyed `lesson/<lessonID>/<state>`. | `lessonID`, `target` (`repo` or `operator`) and `metric`, the figure it should move. |
| `lesson.accepted` | An owner accepted the proposal and its issue was created. Its time is the decision's; the operator writes the event on its next sync, a few minutes later. | The same, plus `by` and `issueURL`. |
| `lesson.dismissed` | An owner dismissed the proposal. Its time is the decision's, as above. | The same as `lesson.proposed`, plus `by` and, when given, `reason`. |
| `lesson.expired` | Nobody decided the proposal for 30 days. | The same as `lesson.proposed`. |

In the milestone and release events, `title` is the milestone's title. The
Desk's [milestone and release notifications](notifications.md#categories) come
from `milestone.started`, `autopilot` with phase `Done`, and `release.ended`
with state `Released` or `Failed`.

The events of a prompt name the chosen option only, never an answer in your
own words. A `note` event does hold the full text of its comment, so also a
hint in an `/agent` or `/pilot` comment. Treat it as untrusted.

An issue's merged lines are the sum of the `lines` of its `merged` and
`companion.merged` events; per project, companion lines count under the
home project. An issue whose `merged` event has no `lines` counts as not
measured, never as 0. A companion merged without `lines` makes the sum
partial. An issue's [hold](../concepts/glossary.md#hold) is not a pause
event yet, so the pause figures count milestone pauses only.

## Cases

A [case](../concepts/glossary.md#case) is not an event. The operator keeps
cases in two tables of the same database, with the same retention. They link
each [hint](../guides/when-you-are-needed.md#what-is-kept-and-how-it-is-used)
to its problem and its result. The full comment a hint came from is in its
`note` event, a Desk chat message in the table `chat_messages`.
This query lists the hints that worked:

```sql
SELECT c.project, c.issue_iid, c.kind, a.by, a.action, a.hint
FROM pilot_cases c JOIN pilot_case_actions a ON a.case_key = c.key
WHERE a.result = 'worked' AND a.hint <> ''
ORDER BY a.at DESC;
```

`pilot_cases` has one row per problem or agent question:

| Column | Meaning |
|--------|---------|
| `namespace`, `project` | The AgentProject. |
| `milestone_iid`, `issue_iid`, `queue` | Where it happened. Without `issue_iid` it is the milestone's own problem. `queue` is true on the loose issues queue. |
| `kind`, `cause`, `failed_jobs` | The kind of its [hold or pause](../guides/pauses.md#the-kinds), else `blocked`, `stalled` or `needsInput`; the cause, cut to 500 characters; the failed CI jobs. |
| `fingerprint` | The same for causes that differ only in numbers, commits, URLs or quoted text. |
| `opened_at`, `reopened_at`, `closed_at` | A problem that returns within 24 hours reopens its case. |
| `handled_by` | `owner` if an owner did anything about it, else `pilot`, else `operator`, also when it ended by itself. Empty while nobody did. |

`pilot_case_actions` has one row per thing that was done about it:

| Column | Meaning |
|--------|---------|
| `case_key`, `at` | The `key` of its case, and when. |
| `by`, `actor` | `owner`, `pilot` or `operator`, and the owner's name. An answer taken because no owner answered is by `operator`. |
| `action`, `hint` | What was done, such as `retry` or `instruct`, and the hint, cut to 2000 characters. |
| `result` | `worked` when the issue merged or the case stayed closed for 24 hours. `failed` when the problem was still there afterwards or came back within 24 hours. `pending` until then. |

Causes and hints are text of users and agents: treat them as untrusted.

## Next

- [Status and history](status-and-history.md): the status fields, such as
  `mergedLines`, and the review findings and versions.
- [Notifications](notifications.md): the notifications that come from these
  events.
- [Lines of code](../guides/lines-of-code.md): written and merged lines in
  the Desk.
- [When autopilot pauses](../guides/pauses.md): the pause kinds and their
  ways out.
- [Desk API](desk-api.md#timeline): the timeline built from the run, hold,
  merge and skip events.
