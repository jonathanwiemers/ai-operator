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

An issue's merged lines are the sum of the `lines` of its `merged` and
`companion.merged` events; per project, companion lines count under the
home project. An issue whose `merged` event has no `lines` counts as not
measured, never as 0. A companion merged without `lines` makes the sum
partial. An issue's [hold](../concepts/glossary.md#hold) is not a pause
event yet, so the pause figures count milestone pauses only.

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
