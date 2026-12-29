# Problem status

This page is for scripts and dashboards that read what the operator records
about a problem: whether the owners know, what is wrong and why, what the
[pilot](../concepts/glossary.md#pilot) tried, and which answers are taken
without an owner. When a problem goes to the owners is in
[When you are needed](../guides/when-you-are-needed.md). The other status
fields are in [Status and history](status-and-history.md).

## Example

`status.problems` is on the AgentTask of an
[autopilot](../concepts/glossary.md#autopilot) milestone and on the
[loose issues queue](../concepts/glossary.md#loose-issues-queue)'s:

```yaml
status:
  problems:
    - issueIID: 12
      kind: ciRed
      openedAt: "2026-12-28T09:10:00Z"
      lastProgressAt: "2026-12-28T10:42:00Z"
      handedOverAt: "2026-12-28T10:50:00Z"
      handedOverFor: triesUsed
      noteURL: https://gitlab.com/acme/shop/-/issues/9#note_123
      summary:
        what: "#12 cannot be merged: the job lint fails because the generated client is out of date."
        why: The generator needs a login that the agent does not have.
        confidence: likely
        evidence:
          - {text: "lint: the client is out of date", url: "https://gitlab.com/acme/shop/-/jobs/881"}
        fixes:
          - {text: Generate the client yourself, promptID: Q3, optionID: A}
          - {text: "Skip #12", promptID: Q3, optionID: B}
        by: pilot
        at: "2026-12-28T10:55:00Z"
```

To list what waits for an owner now:

```sh
kubectl -n agents get agenttasks -o json | jq -r '.items[] | .metadata.name as $t
  | .status.problems[]? | select(.handedOverAt and (.leftByOwner | not))
  | "\($t) #\(.issueIID) \(.handedOverFor): \(.summary.what)"'
```

## `status.problems`

One entry per open problem. It goes when the problem ends. Another kind of
trouble on the same issue keeps the entry and its times.

| Field | Meaning |
|-------|---------|
| `issueIID` | The issue, `0` for the milestone or the queue itself. |
| `kind` | The kind of [pause or hold](../guides/pauses.md#the-kinds), or `blocked`. |
| `openedAt` | When the operator first saw it. |
| `lastProgressAt` | When something last moved: a push, run, CI state, try, answer or owner's action. A run that works and a running pipeline move it on every poll. |
| `handedOverAt` | When it was [handed over](../concepts/glossary.md#hand-over) to the owners. Absent while the operator or its pilot works on it. |
| `handedOverFor` | Why: `triesUsed`, `ownersChoice`, `pilotUnavailable` or `noProgress`. See [When you hear](../guides/when-you-are-needed.md#when-you-hear). |
| `noteURL` | The comment that told the owners. |
| `leftByOwner` | An owner answered "Do nothing". It goes with a new push, run or kind. |
| `ownerActedAt` | When an owner last acted on it. That takes back the hand-over. |
| `summary` | The newest explanation, see below. |
| `progressHash`, `noteHash` | The operator's own bookkeeping. |

There is no entry for an owner's own pause, for a wait that ends by itself,
or for a milestone that is `stuck` only because its running issues are held:
each of those has its own.

## `summary`

The texts are untrusted: the pilot writes them, or they quote errors.

| Field | Meaning |
|-------|---------|
| `what` | What is wrong, in one sentence of at most 300 characters. |
| `why` | Why, at most 1500 characters. |
| `confidence` | How sure `why` is: `known`, `likely` or `unknown`. |
| `evidence` | Up to 5 facts, each with `text` and an optional `url` on the project's GitLab or the Desk. |
| `fixes` | Up to 6 ways to fix it, the best first: `text` with a `command` to comment, or with the `promptID` and `optionID` to answer. With neither, you do it outside the operator. |
| `by` | `pilot`, or `operator` for one made of its facts, without a model call. |
| `at` | When it was written. |
| `limits` | Why there is no deeper analysis, for example that the pilot's budget is used up. |

`status.pilot.summaries` on the pilot's `Coordinate` task holds what its
assessments wrote until the operator moves it into the entry: `issueIID`,
`eventKey`, `at` and the `summary` without fixes. It is usually empty.

## Tries and timed answers

What the pilot tried on each [problem](../guides/when-you-are-needed.md#tries-per-problem) is on its `Coordinate` task. When a prompt is [answered without an owner](../guides/when-you-are-needed.md#answers-taken-without-you) is on the task that holds the prompt: the milestone's, the queue's or the issue's.

```yaml
status:
  pilot:
    tries:
      12/ciRed:
        count: 1
        lastAt: "2026-12-23T14:10:00Z"
        seq: 1
        actions:
          - {tool: instruct, kind: ci-fix, hint: generate the client first, hintHash: 5d1c0a9e27b4f316, at: "2026-12-23T14:10:00Z"}
```

| Field | Meaning |
|-------|---------|
| `status.pilot.tries` | By `<issue>/<kind>`; issue 0 is the milestone. `count` is the tries used, `tierRaised` that the pilot moved the issue to a stronger tier, `lastAt` the last one, `goneAt` since when the problem is over. `seq` moves on with each try and each owner's action. `actions` are the last 20, with the hint cut to 300 characters. |
| `status.prompts[].answerAt` | When the operator takes the recommended option. Absent: the prompt waits for an owner. |
| `status.prompts[].answer` | `via` is `desk`, `gitlab` or `timeout`. With `timeout`, `by` is empty and `after` is how long no owner answered. |
| `status.prompts[].triesUsed` | The pilot had no tries left. Its `context` starts with what was tried. |

The research database keeps what was done about each problem as [cases](history-events.md#cases).

## Next

- [When you are needed](../guides/when-you-are-needed.md): what the owners
  get, and when.
- [Status and history](status-and-history.md): the other status fields.
- [Desk API](desk-api.md): the same facts for a client of the Desk.
