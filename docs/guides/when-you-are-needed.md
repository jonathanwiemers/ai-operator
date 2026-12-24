# When you are needed

Most problems on an [autopilot](../concepts/glossary.md#autopilot) milestone
end without you. This page shows what the
[pilot](../concepts/glossary.md#pilot) solves alone, when it stops trying and
asks, which answers the operator takes when you don't, what always waits for
you, what is kept of your hints, and how to turn each part off.

## An example

CI of #12 is red after its fix rounds, so #12 is
[held](../concepts/glossary.md#hold). The pilot rebases it. CI is red again,
so the pilot looks again and runs something else. When it has no tries left,
the [owners](../concepts/glossary.md#owner) get one
[prompt](../concepts/glossary.md#prompt). It starts with what was done:

```text
**Already tried** by the pilot, which has no tries left:

- rebase: did not help
- instruct ci-fix (hint: the lint job needs the generated client): did not help
- retryJobs: did not help
```

You answer once. If you solve it with a hint, the pilot sees your hint the
next time a similar problem comes up.

## What the pilot solves alone

A pilot that manages runs these actions without asking:

- run the issue again, also with a hint;
- ask for another review;
- rebase, or have the agent merge the default branch into the merge request;
- run failed jobs again, on the merge request or on the default branch;
- restart a run that hangs;
- hand a flaky test's issue to the agent, or open a new issue;
- resume a `stuck` milestone, or one held issue of it, once a held issue has
  a new push, run or answer;
- run a failed final release again, once.

It never resumes any other [pause](../concepts/glossary.md#pause), nor
anything on the
[loose issues queue](../concepts/glossary.md#loose-issues-queue). Each action
gets a comment on the
[tracking issue](../concepts/glossary.md#tracking-issue) that pings nobody.
The conditions of each action are in
[The pilot](pilot.md#when-it-acts-on-its-own).

The pilot manages on autopilot milestones and on the loose issues queue,
unless you [turn that off](#turn-it-off). Elsewhere it only proposes.

## Holds that end by themselves

You don't have to resume after you fixed the cause. The operator checks it on
every poll, without a model call, and the tracking issue says "#12 goes on"
or "Autopilot continues". For example, a hold or pause ends once:

- the merge request has its approval, its discussions or conflicts are
  resolved, or it is ready or open again (`mergeRequest`);
- the setup is fixed, such as a missing workflow label or reviewer
  (`config`);
- a later run passed the [merge gate](../concepts/glossary.md#merge-gate);
- the default branch is green again, or the budget is raised.

Some causes the operator cannot see, such as a merge that GitLab refused.
Then you resume. [When autopilot pauses](pauses.md#the-kinds) says for each
kind what ends it.

## Tries per problem

A problem is one issue, or the milestone itself, with one kind of trouble:
the kind of its hold or pause, a block, or a run that hangs. The pilot has a
limited number of tries for each,
[`pilot.maxTriesPerProblem`](../reference/agentproject.md#specpilot).

- **It looks again after each try.** When the run and its pipeline have ended
  and the problem is still there, the pilot assesses it again.
- **It never repeats itself.** The same action with the same hint runs once
  per problem. A rebase or a retry has no hint, so it runs once.
- **A new push does not start the count again.** The tries go on counting
  when the agent pushes.
- **What starts it again:** the issue is merged, you act on the problem, or
  the problem stays away for 24 hours. A pilot's prompt you answer with "Do nothing"
  or in your own words does not.
- **What does not count:** an action you asked for or accepted, and one the
  operator refused before it ran.

After the last try, the pilot looks one last time and asks the owners with
"Already tried". Each line has the action, its hint and how it ended. You get
that prompt once, not again in a second message.

## Answers taken without you

A prompt with a recommended answer does not wait forever. When no owner
answers for [`pilot.answerAfter`](../reference/agentproject.md#specpilot), the
operator takes the recommended answer. The prompt says so from the start. In
the Desk, in your time zone:

```text
If nobody answers, Retry with the hint is taken at 17:30.
```

And in its GitLab comment:

```text
⏳ Unless an owner answers first, the operator takes **A** at 2026-12-23 16:30 UTC.
```

Afterwards the prompt, the Inbox under *Handled* and the text the agent gets
say "taken by the operator, no owner answered within 2 h". A prompt without
such a line waits for you.

| Prompt | When its answer is taken |
|--------|--------------------------|
| An agent's questions | All open questions of the run together, and only when each has a recommended answer. The run then starts. This also works without autopilot and without a pilot. |
| The pilot's assessments and proposals, and a red or flaky default branch | Only when the pilot manages and may run every action of the answer alone. The operator checks each action again first. When one no longer applies, the prompt stays open. |

An action taken this way counts as one of the pilot's tries.

**Never taken this way:**

- a prompt that says "Already tried";
- a proposal from your chat with the pilot in the Desk;
- a prompt you answered in your own words;
- a prompt about a budget, a [revisit](../concepts/glossary.md#revisit) or a
  companion the cluster refuses;
- an answer that skips, unskips, starts anyway, marks done or pauses.

You disagree with an answer that was taken? Comment
`/agent <what you want instead>` on the issue, and a new run starts with it.

## What always waits for you

- Skip or unskip an issue, start one anyway, or mark one done.
- Pause a milestone, and resume your own pause.
- Merge without a full review (`/agent merge #N <sha>`).
- Raise a budget or an issue's [tier](../concepts/glossary.md#tier).
- Standing rules, [decisions](../concepts/glossary.md#decision) and changes
  to the [spec](../concepts/glossary.md#spec).
- Accept a [lesson](lessons.md).

## What is kept, and how it is used

With the [research database](../../charts/ai-operator/README.md#research),
the operator records each problem and each agent question as a
[case](../concepts/glossary.md#case): the cause, what was done about it and
by whom, the hint, and whether it worked. A hint is what you write to the
agent or the pilot about the problem, or your answer in your own words.

- **The pilot** gets up to 5 similar cases of the last 90 days with a new
  problem, from the same project only. It prefers what worked and may use
  your hint again. It does not see your name.
- **[Lessons](lessons.md)** cite cases as evidence. A cause you solve again
  and again with the same hint becomes a proposal.
- **The Metrics page** counts them under
  [*Needed you*](budgets-and-spend.md#the-metrics-page).

A hint is cut to 2000 characters and kept as long as the rest of the history
(`research.historyRetention` in the chart). The comment or Desk message it came
from is kept in full for as long. Don't write secrets into either; see
[What is kept of your hints](../concepts/security.md#what-is-kept-of-your-hints).
Cases from before the release that added them are not filled in.

## Turn it off

**For one milestone,** comment on its tracking issue:

```text
/pilot stop
```

The pilot then proposes every action and no answer is taken for you, until
`/pilot go`. It still answers and assesses, and autopilot still merges.

**For a project,** set the fields of `spec.pilot`. This project asks before
every pilot action and waits for every answer:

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
  pilot:
    autonomy: propose
    answerAfter: "0"
```

| To turn off | Set |
|-------------|-----|
| The pilot's own actions, and every answer taken for you | `autonomy: propose` |
| Only the answers taken for you | `answerAfter: "0"` |
| Most repeated tries | `maxTriesPerProblem: 1`, the lowest value: one try per problem, then it asks. |
| The recorded cases | Nothing of their own: they are kept while the operator has a research database. |

Leaving `autonomy` out is not the same as `propose`: on a milestone without
autopilot the pilot then only proposes, but an agent's questions are still
answered after `answerAfter`.

Holds whose cause is gone still end by themselves. The defaults are in
[`spec.pilot`](../reference/agentproject.md#specpilot).

## Next

- [The pilot](pilot.md): talk to it, and what each action needs.
- [When autopilot pauses](pauses.md): every kind of pause and its ways out.
- [Answer and hand over](answer-and-hand-over.md): answer an agent's
  questions.
- [Lessons](lessons.md): proposals from what keeps coming back.
