# Plans API

A [plan](../concepts/glossary.md#plan-draft) is one or more milestones you draft
with an agent in the Desk before they exist in GitLab. This page is for scripts
that start plans, edit their drafts, undo a change, create the milestones or
answer the agent's decisions. It is a part of the [Desk API](desk-api.md):
[log in](desk-api.md#example) as described there; the same [rules](desk-api.md#how-it-works) for
grants and errors apply.

## Example

```sh
curl -sS -X POST -b "$COOKIE" -H 'Content-Type: application/json' \
  "$DESK/api/v1/projects/agents/tools-foo/plans" \
  -d '{"message":"Add a CSV export to the Metrics page"}'
```

## Plans

| Method and path | Purpose | Needs |
|-----------------|---------|-------|
| `GET /api/v1/plans` | The plans of every project you may see, last active first, and those projects, plus the dormant projects of your sets, with whether you may start plans in them. `?project=namespace/name` narrows both to one project. | see, Desk chat |
| `GET /api/v1/projects/{namespace}/{name}/plans/{plan}` | One plan with its drafts. | see, Desk chat |
| `POST /api/v1/projects/{namespace}/{name}/plans` | Start a plan with `{"message": "…", "title": "…", "source": {…}, "area": {…}, "clientKey": "…"}`. `message` is required and becomes the plan's first chat message; the others are optional. See [Start a plan once](#start-a-plan-once). | `steer`, Desk chat |
| `GET /api/v1/projects/{namespace}/{name}/plans/areas` | The areas the project offers in its [areas file](areas-file.md): `{areas, file, found, problems, warning?}`. It reads the file with your own GitLab token each time. `found` is false without the file. `problems` lists every broken rule as `{entry, name?, message, effect?}`: `entry` counts from 1 and is 0 for the whole file, `effect` is `shortened` or `leftOut`. `warning` says why nobody can read the file, and `areas` is then empty. `403` when GitLab does not show the project to your account. | `steer`, Desk chat, GitLab connected |
| `DELETE /api/v1/projects/{namespace}/{name}/plans/{plan}` | Delete a plan. | `steer`, Desk chat |
| `PUT /api/v1/projects/{namespace}/{name}/plans/{plan}/draft` | Save your edit of the draft `key`, or [undo its last change](#undo-a-change). | `steer`, Desk chat |
| `DELETE /api/v1/projects/{namespace}/{name}/plans/{plan}/drafts/{key}` | Remove a draft that has no milestone. | `steer`, Desk chat |
| `PUT /api/v1/projects/{namespace}/{name}/plans/{plan}/drafts/order` | Reorder the drafts. | `steer`, Desk chat |
| `POST /api/v1/projects/{namespace}/{name}/plans/{plan}/budget` | Raise the plan's budget, up to its limit. | `steer`, Desk chat |
| `POST /api/v1/projects/{namespace}/{name}/plans/{plan}/milestone` | Create the milestone of the draft `key` in GitLab. | `steer`, Desk chat, GitLab connected |
| `GET /api/v1/projects/{namespace}/{name}/plans/{plan}/chat` | The plan's chat. | see, Desk chat |
| `GET /api/v1/projects/{namespace}/{name}/plans/{plan}/decisions` | The history of the plan's decisions: each decision's versions and sign-offs, newest first. | see, Desk chat |
| `POST /api/v1/projects/{namespace}/{name}/plans/{plan}/chat` | Send the planner a message. | `steer`, Desk chat |
| `POST /api/v1/projects/{namespace}/{name}/plans/uploads` | Upload one file to the project's GitLab uploads for a plan message. See [Plan attachments](plan-attachments.md). | `steer`, Desk chat, GitLab connected |
| `GET /api/v1/projects/{namespace}/{name}/plans/uploads/{secret}/{filename}` | Read an uploaded file with your GitLab token. | see, Desk chat, GitLab connected |

On plans, `steer` also needs you to be an owner subject of the project's milestones, when any of them names owner subjects.

Without `message` the answer is `400` with `field: message`. The projects
of `GET /api/v1/plans` have `namespace`, `name`, `path` (the GitLab path),
`set` (the [project set](../concepts/glossary.md#project-set), empty for an AgentProject of its own), `dormant` and `steer`. A dormant entry
(`dormant: true`) has no AgentProject yet: address it by the name its child
will get, and the plan endpoints work as for any project. A plan has
`message`, its status message, such as "Waiting for the project set to
create the project". Until the set creates the project, only `GET` plan,
`GET` and `POST` chat, `DELETE` plan and `POST …/plans` work; every other
plan endpoint answers `409` with "waiting for the project set to create the project".

`area: {"name": "…", "description": "…", "paths": […]}` starts a plan in one [area](../concepts/glossary.md#area). The plan keeps a copy that never changes. A missing or `null` area means General. An area that breaks the limits of the [areas file](areas-file.md) answers `400` with `field: area`.

`source: {"dependencyUpdate": {"mr": 750}}` starts a plan from a Renovate merge request: the plan keeps `mr`, `sourceBranch` and `assessedSHA`, and the link never changes. The merge request must be an assessed entry of the project's Dependencies page without a queue fix, or the answer is `400` with `field: source`. While another live plan links it, the answer is `409` naming that plan. A plan then has `source.dependencyUpdate` with `mr`, plus `title` and `url` in `GET …/plans/{plan}`. On `GET /api/v1/dependencies`, each project has `canPlan`: whether you may start plans in it, whatever its `agents.chat` says, and `chatOff`: you could otherwise check now and act on its rows, but the project has `agents.chat: false`.

`GET /api/v1/projects/{namespace}/{name}/dependencies/{mr}` returns one merge request as `row` (the entry, with `namespace`, `project` and `projectPath`) and `project` (`checkNow`, `canAct`, `canPlan`, `needsQueue`, `chatOff`, the same values the list gives you). It also returns a left entry that the list hides. It makes no GitLab call. It answers `404` for an unknown or invisible project, a project without `dependencyUpdates.enabled`, a project without its Dependencies task, an `{mr}` that is not a positive integer, and a merge request without an entry.

A plan has `webSources`, the web pages its chat turns used, most helpful first, at most 50: `url`, `title`, `host`, `score` (the sum of its ratings), `turns`, `best` (the highest rating, 0 to 3), `lastAt` and `usedFor` (the latest note). A planner message of the chat may have `web`, with `searches` and `sources`; each source has `url`, `title`, `host`, `helpful` (3 decisive, 2 useful, 1 checked, 0 not used), `usedFor`, `opened` and `by` (`web` or `planner`, empty when not opened).
Titles, notes and searches come from web pages: show them as plain text. See [Web research](../guides/web-research.md#see-what-the-planner-read).

### Start a plan once

Send a `clientKey` of 1 to 128 characters, and you can repeat the request
when no answer came. The same key of the same user in the same project gives
one plan with one first message, also when two requests arrive at once:

| Answer | When |
|--------|------|
| `201` | The request started the plan. |
| `200` | The plan is there already: you get it as it is now. Its first message is added if it is missing. A repeat does not count toward the hourly limit of new plans. |
| `409` | The plan is being deleted. Once it is gone, the same key starts a new plan. |

Another user who sends the same key gets a plan of their own. Without a
`clientKey`, each request starts a plan.

## Plan drafts

A plan holds up to 5 [plan drafts](../concepts/glossary.md#plan-draft). This example saves an edit of draft 2, puts draft 2 first and creates its milestone:

```sh
P="$DESK/api/v1/projects/$NS/$PROJECT/plans/$PLAN"
curl -sS -X PUT -b "$COOKIE" -H 'Content-Type: application/json' \
  "$P/draft" -d '{"key":2,"baseRevision":3,"draft":"# Page\n…"}'
curl -sS -X PUT -b "$COOKIE" -H 'Content-Type: application/json' \
  "$P/drafts/order" -d '{"keys":[2,1,3]}'
curl -sS -X POST -b "$COOKIE" -H 'Content-Type: application/json' \
  "$P/milestone" -d '{"key":2,"title":"Page","description":"…",
                      "spec":true,"autopilot":true,
                      "repos":[{"project":"acme/infra","merge":true}]}'
```

`GET …/plans/{plan}` has `drafts`, in the order their milestones are created, never `null`. Each draft has `key`, `title`, `draft`, `revision`, `by` (`agent` or `owner`), `sha`, `createdMilestoneIID` and `createdMilestoneURL` once created, `creating: true` while its milestone is being created, and `companions`, the [companion repositories](../concepts/glossary.md#companion-repository) the draft changes (never `null`). The plan has `companionProjects`, the project's `status.companionProjects`: the projects an issue may change (never `null`). A key is given once per plan and never reused.

The plan and the plan list have `draftsTotal`, `draftsCreated` and `createdMilestones`, a list of `iid` and `url` in draft order.

A draft also says what it asks for and what its last change did:

| Field | Meaning |
|-------|---------|
| `requirements` | The numbered requirements in the order of the text (never `null`): `number` (`"12"` for R12), `title` (the first sentence, at most 120 characters), and `change`, `new` or `changed`, when the last change did that. |
| `removed` | The requirements the last change took out, with `number` and `title` (never `null`). |
| `change` | `new` for a draft added to older ones, `changed` for one whose text, title or companions differ from the version before by more than spaces. Left out on the drafts of the agent's first answer, after an undo, and once the milestone exists or is being created. |
| `canUndo` | The draft has a version before this one. |
| `undone` | That version was taken back by an undo, so the next undo is a redo. |

The rules:

- `PUT …/draft` takes `key`, `baseRevision` (the `revision` your edit started from), `draft` and an optional `title`. Without `key` (or with 0), it edits the first draft without a milestone. When the draft's revision is no longer `baseRevision`, the answer is `409` with the current plan: show the newer draft.
- `PUT …/drafts/order` takes `keys`, every draft's key once (`422` otherwise).
- `POST …/milestone` takes `key`, `title`, `description`, `spec` and `autopilot`, with the same default for `key` as `PUT …/draft`. It answers `201` with the milestone's `iid`, `webURL` and `filledIn`.
- `repos` (optional, at most 10) adds one `/agent repo <project>` line per entry (`merge` is accepted and ignored; the Desk dialogs no longer send `repos`), after the owners lines and in request order. A repo line of the description for the same project is replaced; others stay. A project that is not in `companionProjects`, or is named twice, answers `422` with `field: repos`.
- Only the first draft without a milestone can be created: any other answers `409` with "create draft 1 first", naming the draft to create. Each `%draft-N` of a created draft becomes `%IID`. In the description, one of a later draft becomes its title in quotes, kept in the draft's `pendingRefs` (`key`, `text`, at most 5). Any other answers `422` naming it, with `field` `title` or `description`.
- `filledIn` lists the earlier milestones that named this draft by its title: `key` and `iid` are the earlier draft and its milestone, `state` is `filled` (now `%IID`) or `skipped` with a `reason` (`already planning`, `text changed in GitLab` or GitLab's error), as in `{"key": 1, "iid": 41, "state": "filled"}`. A skip never fails the create.
- A created draft is read-only: editing, removing or moving it answers `409`. Removing an uncreated draft drops the `pendingRefs` to it.
- When GitLab refuses the milestone, the draft stays uncreated and the plan stays open.
- `…/estimate?plan=` counts the draft `&draft=` names. Without it, it counts the first draft without a milestone, else the last draft.

Only the agent adds drafts. The plan's phase becomes `Created` once every draft has its milestone; until then the plan takes chat messages.

### Undo a change

The plan keeps one earlier version of each draft: its text, title and
companions. Send `undo` with the `revision` you see, and the two change
places:

```sh
curl -sS -X PUT -b "$COOKIE" -H 'Content-Type: application/json' \
  "$P/draft" -d '{"key":2,"baseRevision":4,"undo":true}'
```

The answer is the plan, with the draft at its next `revision` and `by: owner`.
The agent is told on its next turn, as after any edit of yours. A second undo
is a redo. It works for a change of the agent and for your own.

| Status | When |
|--------|------|
| `400` | The request has `undo` together with `draft` or `title`. |
| `404` | The plan has no draft with this `key`. |
| `409` with the plan | The draft's `revision` is no longer `baseRevision`, or its milestone exists or is being created. Nothing changed. |
| `409` with an `error` | The draft has no earlier version, or the plan failed. Nothing changed. |

A draft loses its earlier version when its milestone is created.

## Plan decisions

A plan's current decisions are in `GET …/plans/{plan}`: `decisions` is the
list (never `null`) and `decisionsPending` counts the ones that are open or
whose current version is not signed off. Each entry has `id`, `title`,
`question`, `options`, `recommended` (an index), `why`, `state` (`open` or
`locked`), `version`, `decidedBy`, `decidedByName`, `decidedAt`,
`signedOffBy`, `signedOffByName` and `signedOffAt`. `decidedBy` is `agent`
or the owner.

To answer them, post to the plan's chat with a `decisions` list. Each answer
names the decision and the `version` you saw, and one of `keep`, `option`
(an index) or `other` (your own text). The `body` is the extra text and may
be empty when answers are present:

```sh
curl -sS -X POST -H "Cookie: $COOKIE" -H 'Content-Type: application/json' \
  "$DESK/api/v1/projects/$NS/$PROJECT/plans/$PLAN/chat" \
  -d '{"kind":"message","body":"","decisions":[
        {"id":"D1","version":2,"keep":true},
        {"id":"D2","version":1,"option":0},
        {"id":"D6","version":3,"other":"Use the existing queue."}]}'
```

Each answer sets exactly one of the three, and each ID appears once; if not,
the answer is `400`. Answers go with `"kind": "message"` only.

If an ID is not in the plan's current list, or its version is not the
current one, the answer is `409` with "the decisions changed": read the plan
again and send against the new versions.

`GET …/plans/{plan}/decisions` returns `{"available": true, "decisions":
[…]}`. Each decision has its `id` and `versions`, newest first. A version
has the fields above up to `decidedAt`, and `signOffs`: a list of `by`,
`byName` and `at`, one per owner's sign-off. The history includes decisions
the agent dropped. `available` is `false` without the history database.

## Next

- [Desk API](desk-api.md): every other endpoint, and the [limits](desk-api.md#limits) of plans and messages.
- [Plan attachments](plan-attachments.md): files in a plan message.
- [AgentPlan](agentplan.md): what the plan's status in the cluster holds.
- [Plan on the live map](../guides/plan-on-the-live-map.md) and [Write a milestone](../guides/write-a-milestone.md#draft-it-in-the-desk): the same in the Desk.
