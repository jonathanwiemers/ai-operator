# AgentPlan

An `AgentPlan` is a [plan](../concepts/glossary.md#plan-draft) of the Desk. The
Desk creates it when you start one, and you change it there or through the
[Plans API](plans-api.md), not by hand. This page is for scripts and people with
`kubectl` who read its status: the drafts, their earlier versions and milestones,
and whose message the agent answered last.

## Example

`kubectl get agentplans -n agents` lists each plan with its project, phase and
first milestone. This plan has two drafts. The agent changed the first, and the
second has its milestone:

```yaml
status:
  phase: Ready
  answeredFor: jo
  draftSeq: 2
  createdMilestoneIID: 41
  drafts:
    - key: 2
      title: Payments API
      draft: "…"
      revision: 3
      by: owner
      createdAt: "2027-01-04T09:12:00Z"
      createdMilestoneIID: 41
      createdMilestoneURL: https://gitlab.example.com/acme/shop/-/milestones/41
      createdMilestoneAt: "2027-01-04T10:03:00Z"
    - key: 1
      title: Payments page
      draft: "…"
      revision: 2
      by: agent
      createdAt: "2027-01-04T09:02:00Z"
      previous:
        title: Payments page with export
        draft: "…"
        by: agent
```

## `status.drafts`

Up to 5 drafts, in the order their milestones are created.

| Field | Meaning |
|-------|---------|
| `key` | The draft's number in the plan. A removed draft's number is not given again. |
| `title`, `draft` | The title and the text of the milestone. |
| `revision` | Counts the versions of the draft. |
| `by` | Who wrote this version: `agent` or `owner`. After an undo it is `owner`. |
| `sha` | The commit of the default branch the agent read for it. |
| `companions` | The [companion repositories](../concepts/glossary.md#companion-repository) the draft changes. |
| `createdAt` | When the draft was added. Empty on drafts from before the field existed. |
| `previous` | The version before the last change, with `title`, `draft`, `companions` and `by`. `undone: true` says that an undo took this version back. Empty on a draft that never changed, and once its milestone exists. |
| `createdMilestoneIID`, `createdMilestoneURL` | The milestone. The number is `-1` while it is being created. |
| `createdMilestoneAt` | When the milestone was created. |
| `pendingRefs` | The later drafts the milestone names by their title until they have a number. |

A change of the text, the title or the companions fills `previous`. Saving
a draft without a change leaves it as it is. See
[Undo a change](plans-api.md#undo-a-change) for how to swap the two.

A plan from before these fields works as before: its next change fills
`previous`. When you go back to an older version of the operator, that version
drops the fields from the plans it writes. You may lose an undo then, never a
draft.

## Who the last turn answered

After each finished turn of the plan's agent, the operator records whose message
it answered:

| Field | Meaning |
|-------|---------|
| `status.answeredFor` | The Desk username whose message the last finished turn answered, also when the turn failed or was interrupted. An interrupted turn keeps the author of the message it was working on. Empty on plans whose last turn finished before the field existed. |

Only this user gets the plan's [Plans ready](notifications.md#ready-plans)
Inbox item and notification. An empty field raises neither.

## Next

- [Plans API](plans-api.md): start a plan, edit and undo its drafts, create its milestones.
- [Write a milestone](../guides/write-a-milestone.md#draft-it-in-the-desk): plan in the Desk.
- [Status and history](status-and-history.md): the status fields of tasks and projects.
