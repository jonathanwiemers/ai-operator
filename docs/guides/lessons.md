# Lessons

Once a week, the operator looks back over each project and proposes changes
to the texts its agents work from. This page shows what a proposal looks
like, when runs happen, how you read the evidence, who may accept or dismiss,
what happens after you accept, how you see whether the problem came back, how
to undo a lesson, and how to turn lessons off.

A [lesson](../concepts/glossary.md#lesson) is one small change to a prompt or
a house rule, proposed because the same trouble came back in several
[milestones](../concepts/glossary.md#milestone). Nothing changes until an
owner accepts it.

**An accepted lesson can merge without a second approval.** Where the
[loose issues queue](loose-issues.md) is on, *Accept* is the last human
decision before the merge. Read the exact text before you click.

## An example

An open proposal on the Desk's *Lessons* page, in the rail:

> **Project guide** · **Run the migration check before finishing** · 27 days left
>
> shop · The migration check fails because the schema dump is old.
>
> **The change:** `CLAUDE.md`
>
> ```text
> If you changed a file in `db/migrations/`, run `mise run migrations:check`.
> ```
>
> **Why:** The check went red on 9 issues, each time because the dump was old.
> The guide names the migration command, but not the check.
>
> **Evidence**
>
> - E2 · Failing CI job: migrations:check %12 %14 %15 #230 #241 #255
> - E9 · Agent question: Should I commit the dump? → answer: Yes %14 #243
>
> **How you will know:** 9 of 140 issues had the problem in the last 30 days
> (6.4%). It is counted by its CI job. A verdict takes about 47 issues.

The page has three views, each with its own link:

| View | What it is for |
|------|----------------|
| *To decide* | The open proposals, newest first. The first one is open, with all you need to [accept or dismiss](#accept-or-dismiss) it. |
| *Results* | Every accepted lesson with its [verdict](#what-a-verdict-means), those that got worse on top. Dismissed and expired proposals are at the end. |
| *Runs* | Each project's last run, its outcome and cost, and its next run. |

Without a link to a view, the page opens *To decide* when a proposal waits,
else *Results*.

A proposal changes one of two things:

- **The project's own guidance** (*Project guide*): `CLAUDE.md`, `AGENTS.md`, skills and docs
  in the repository, or the `instructions` of one
  [role](../reference/agents-and-models.md#roles) in the AgentProject.
- **The operator's built-in prompts** (*Operator prompt*), which all projects
  share. You get these only when the operator's Helm value `lessons.operatorProject` names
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

A run reads the last 90 days and proposes at most 5 changes. *Runs* shows how
each project's last run ended:

| Outcome | What it means |
|---------|---------------|
| `3 proposals` | They are in *To decide* and in your [Inbox](desk.md#inbox), which sends no notification for them. |
| `0 proposals` | The agent found nothing worth a change. |
| `1 proposal, 1 dropped: …` | The operator checked the answer and dropped a proposal, for example because "its evidence spans 2 milestones, at least 3 are needed". Click the outcome to read the reasons. |
| `…; 1 mark dropped: …` | The run also marks evidence that shows the problem of an earlier lesson again. The operator dropped such a mark, for example because its evidence does not exist. Your proposals are not affected. |
| `not enough evidence` | Fewer than 3 milestones of the last 90 days left any evidence. No agent ran, so it cost nothing. |
| `failed: …` | The run ended early, for example at its budget. |

**Run now.** Click *Run now* in the project's row of *Runs*. It needs the same
evidence as a weekly run. The next weekly run is then 7 days later.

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

- **Accept** asks first. A line next to it says whether the change merges by
  itself, when the Desk knows. The dialog says where the issue opens and whether it
  merges by itself. *Accept and open the issue* opens it with your GitLab
  account, so [connect GitLab](steer-from-the-desk.md#gitlab-comments-from-the-desk) once.
- **Dismiss** takes an optional reason.
- **Do nothing,** and the proposal expires after 30 days.

You cannot take a decision back, but you can [undo a lesson](#undo-a-lesson)
that got worse. The next runs do not repeat the title of a
proposal from the last 90 days, whatever became of it.

## What happens after you accept

The Desk opens an issue "Lesson: ‹title›" with the exact change,
the why, how its effect is measured, and the evidence. It asks the reviewers to check that the
merge request makes this change and nothing else. The issue goes to the
project, or for the built-in prompts to the operator's project. The lesson is
in *Results* from then on and links the issue.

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

## See whether the problem came back

*Results* counts how often the problem of each lesson came up before it and
since. An example:

> **No clear change** · **Before finishing, run what CI runs** · 7.8% → 4.1%
>
> bloop · came back in 2 of 49 issues, about 4 expected

Open the row for the counts, how sure they are, a chart by week, and what else
changed in the project around that time.

### When a lesson counts

A lesson counts from the day it is live:

- **For the project's own guidance,** that is when its issue merged.
- **For the operator's prompts,** that is when your cluster runs an operator
  release with the changed prompt. Until then the row says *Not live yet*.

*Before* is what started in the 30 days before the merge. When the problem came
up fewer than 3 times in them, it is 90 days. *After* is what started once the
lesson was live. Only finished work counts: an issue once it merged, a
milestone once it is done.

### How the problem is counted

- **By CI job, in issues,** when the proposal names CI jobs. An issue counts as
  a case when one of these jobs failed in it, also when it failed for another
  reason.
- **By the weekly run, in milestones,** for every other lesson. The run marks
  the evidence that shows the same problem again, and a milestone counts as a
  case when it has some. *Before* covers 90 days here, and there is no chart.
  Check the marked evidence in the row: an agent judged that it is the same
  problem. While lessons are off, nothing new is marked.

The operator updates the counts about once an hour.

### What a verdict means

*Expected* is how often the problem would have come up since if nothing had
changed.

| Verdict | What it means | What it does not mean |
|---------|---------------|-----------------------|
| *Not live yet* | The issue has not merged, or the operator release is missing. | |
| *Too early* | Fewer than 3 cases would be expected so far. The row says how many more issues or milestones it takes. | That the lesson does nothing. |
| *Helped* | The problem came up less often than before, and that is very unlikely to be chance. | That the lesson is the reason. |
| *Got worse* | The problem came up at least 3 times and more often than before, and that is very unlikely to be chance. | That the lesson is the reason. |
| *No clear change* | The difference can still be chance. | That there is no effect: a small one may never show. |

A count shows that a problem became rarer or more frequent, not why. *Also
changed around then* in the row names the other lessons, built-in prompts and
models that started from 7 days before the lesson was live. Look there before
you credit or blame it.

When the problem did not come up before the lesson, only *Got worse* can show.

**After 90 days the verdict is final.** It can change until then, and stays as
it is afterwards, also when the evidence behind it expires.

To compare prompt versions side by side, see
[Measure a prompt change](prompt-versions.md).

## Undo a lesson

A lesson that *Got worse* has the button *Open an issue to undo it*. The same
owners as for *Accept* see it.

1. Open the row, and read what else changed around then.
2. Click *Open an issue to undo it*. The dialog says where the issue opens and
   whether it merges by itself.
3. Click *Open the issue*. It opens with your GitLab account and asks to take
   exactly this change back.

The row then links the undo issue. A lesson has at most one. The issue goes
the [same way](#what-happens-after-you-accept) as that of an accepted
proposal. Once it merges, the count stops and the verdict is final.

To take back a lesson with another verdict, change the text yourself.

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
