# Lessons

Once a week, the operator looks back over each project and proposes changes
to the texts its agents work from. This page shows what a proposal looks
like, when runs happen, how you read the evidence, who may accept or dismiss,
what happens after you accept, how you see whether a change helped, and how
to turn lessons off.

A [lesson](../concepts/glossary.md#lesson) is one small change to a prompt or
a house rule, proposed because the same trouble came back in several
[milestones](../concepts/glossary.md#milestone). Nothing changes until an
owner accepts it.

**An accepted lesson can merge without a second approval.** Where the
[loose issues queue](loose-issues.md) is on, *Accept* is the last human
decision before the merge. Read the exact text before you click.

## An example

A proposal on the Desk's *Lessons* page, in the rail:

> **Ask for a test of every error path** · Open
>
> shop · The project's own guidance · proposed 2 h ago
>
> **Changes:** `CLAUDE.md`
>
> ```text
> Add under "Tests": Every error path you touch gets a test that fails
> without your change.
> ```
>
> **Why:** Reviewers blocked on untested error paths in three milestones. The
> current rule only asks for "tests".
>
> **Evidence**
>
> - E2 · Review finding: Error path has no test (6 of 7 blocking) %12 %14 %15 #230 #241 #255
> - E9 · Agent question: Should failed uploads be tested? → answer: Yes %14 #243
>
> **Should improve** Blocking review findings per issue

A proposal changes one of two things:

- **The project's own guidance:** `CLAUDE.md`, `AGENTS.md`, skills and docs
  in the repository, or the `instructions` of one
  [role](../reference/agents-and-models.md#roles) in the AgentProject.
- **The operator's built-in prompts,** which all projects share. You get
  these only when the operator's Helm value `lessons.operatorProject` names
  the project that takes them, see the
  [chart values](../../charts/ai-operator/README.md#values).

## When runs happen

Lessons need the [research database](../../charts/ai-operator/README.md#research).
Without it there are no runs and no *Lessons* page.

- **The first run** comes within 24 hours after lessons are on.
- **The next one** comes 7 days after the start of the last, also when that
  one failed or found too little.
- **While the [usage cap](../concepts/glossary.md#usage-cap) holds,** no run
  starts. A due run starts after it.

A run reads the last 90 days and proposes at most 5 changes. *Weekly runs* on
top of the page shows each project's last run with its outcome, and its next:

| Outcome | What it means |
|---------|---------------|
| `3 proposals` | They are in the list and in your [Inbox](desk.md#inbox), which sends no notification for them. |
| `0 proposals` | The agent found nothing worth a change. |
| `1 proposal, 1 dropped: …` | The operator checked the answer and dropped a proposal, for example because "its evidence spans 2 milestones, at least 3 are needed". |
| `…; 1 mark dropped: …` | The run also marks evidence that shows the problem of an earlier lesson again. The operator dropped such a mark, for example because its evidence does not exist. Your proposals are not affected. |
| `not enough evidence` | Fewer than 3 milestones of the last 90 days left any evidence. No agent ran, so it cost nothing. |
| `failed: …` | The run ended early, for example at its budget. |

**Run now.** Pick one project in the filter and click *Run now*. It needs the
same evidence as a weekly run. The next weekly run is then 7 days later.

## Read the evidence

The operator collects the evidence from its records; the agent only cites it.
Each line has a ref such as `E2`, its kind, the text, and links to the
milestones (`%12`) and issues (`#230`) it comes from. Each proposal rests on
evidence from at least 3 milestones.

| Kind | What it is |
|------|------------|
| Review finding | A title that reviewers reported, and how many of the findings blocked. |
| Agent question | What an agent had to ask, and the option you chose. "free text" stands for an answer in your own words. |
| Revisited decision | A [decision](../concepts/glossary.md#decision) an owner changed. |
| Problem | A cause that held an issue or paused a milestone. |
| Case | A problem or question that stopped the work: how often an owner handled it, the hints that were given, and what worked. Cases on loose issues do not count towards the 3 milestones. |
| Failing CI job | A job that failed on the agents' merge requests. |
| Follow-up | A follow-up of a [retrospective](../concepts/glossary.md#retrospective), and what became of it. |

Open a few of the links before you decide: do they show the same problem, and
would the new text have prevented it? The texts come from agents, issues,
comments and hints; [When you are needed](when-you-are-needed.md#what-is-kept-and-how-it-is-used)
says which hints are kept. A hint that a proposal cites also shows in the issue that
opens when you accept. When a proposal holds invisible characters, the page writes them
out and warns you, as they can hide instructions.

## Accept or dismiss

Only the project's lessons owners see the two buttons; others read who may
act. The owners are the `ownerSubjects` of the project's
[loose issues queue](../reference/agentproject.md#speclooseissues). When it
names none, they are the Desk logins of the project's milestones
(`/agent owner-subjects`). You also need the `steer` grant, and for *Run now*
the `chat` grant, see [Who sees what](desk.md#who-sees-what).

- **Accept** asks first. The dialog says where the issue opens and whether it
  merges by itself. *Accept and open the issue* opens it with your GitLab
  account, so [connect GitLab](steer-from-the-desk.md#gitlab-comments-from-the-desk) once.
- **Dismiss** takes an optional reason.
- **Do nothing,** and the proposal expires after 30 days.

You cannot take a decision back. The next runs do not repeat the title of a
proposal from the last 90 days, whatever became of it.

## What happens after you accept

The Desk opens an issue "Lesson: ‹title›" with the exact change,
the why, the metric and the evidence. It asks the reviewers to check that the
merge request makes this change and nothing else. The issue goes to the
project, or for the built-in prompts to the operator's project. The proposal
links it.

**With the loose issues queue on,** the queue takes the issue. An agent
implements it, and it merges as soon as its pipeline is green and its review
is clean. Nobody approves it a second time. To stop it, drop the issue on the
[Loose issues tab](loose-issues.md#take-issues-in-the-desk) before it merges.

**Without the queue,** an agent implements the issue too, but it stops in
`agent::review` and a human merges it. The same happens when the queue is on
but does not take issues from you: you are not one of its `ownerSubjects`, or
you cannot use the Desk chat in that project. The message after the accept
says which.

**A change to a role's `instructions`** is a field of the AgentProject, not a
file. When its manifest is not in the repository, the agent changes nothing
and asks you to set the field yourself. The issue has the text to paste.

## Read before and after

An accepted proposal shows its metric twice:

> Before: 1.8 over 12 issues, in the 30 days before
>
> After: 0.9 over 7 issues, since the merge

*Before* covers the issues merged in the 30 days before you accepted. *After*
covers those merged since the lesson's own issue merged. Lower is better for
every metric:

| Metric | What it counts |
|--------|----------------|
| Blocking review findings per issue | Findings the implementer had to fix. |
| Review calls per issue | Calls of the reviewers. |
| Fix calls per issue | Calls that fixed review findings. |
| Agent questions per milestone | Questions agents had to ask, on issues with a milestone. |
| Cases that needed an owner per milestone | Problems and questions an owner handled, on issues with a milestone and on the milestones themselves. |
| Cost per merged line | What the merged issues' calls cost, for each line the implementer wrote for them. |

- **"waiting for the merge"**: the issue has not merged yet.
- **"too early"**: fewer than 5 issues have merged since.
- **"no data"**: there was nothing to count, for example no milestone.

The operator records cases only since the release that added them. *Cases that
needed an owner per milestone* leaves out issues that merged before you
upgraded to it.

**A change to the operator's prompts takes effect only with its next
release,** once your cluster runs it. *After* still counts from the merge, so
the issues merged in between ran with the old prompt. Wait until enough
issues have merged under the new release before you judge it.

Other things move the figures too, such as a new model or harder issues. To
compare versions side by side, see [Measure a prompt change](prompt-versions.md).

## Turn it off

Set `spec.lessons.enabled: false` on the project:

```yaml
apiVersion: ai.wiemers.me/v1alpha1
kind: AgentProject
metadata:
  name: shop
  namespace: agents
spec:
  gitlab:
    url: https://gitlab.com
    project: acme/shop
    tokenSecretRef: {name: gitlab, key: token}
  agents:
    credentialsSecretName: agent-credentials
  lessons:
    enabled: false
```

No new run starts, and a run that is going is stopped. The proposals stay:
you can still decide the open ones, and they still expire. When you turn
lessons on again, the next run comes no sooner than 7 days after the last.

To keep lessons but spend less, set `maxUSD` or a cheaper `agent` instead.
The fields and their defaults are in
[`spec.lessons`](../reference/agentproject.md#speclessons).

## Next

- [`spec.lessons`](../reference/agentproject.md#speclessons): the fields and
  their defaults.
- [Loose issues](loose-issues.md): the queue that merges accepted lessons.
- [Measure a prompt change](prompt-versions.md): compare prompt versions on
  the Metrics page.
- [The retrospective](pilot.md#the-retrospective): the look back over one
  milestone.
