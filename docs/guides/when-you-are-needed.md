# When you are needed

Most problems on an [autopilot](../concepts/glossary.md#autopilot) milestone
or in the [loose issues queue](../concepts/glossary.md#loose-issues-queue)
end without you. While the operator or its
[pilot](../concepts/glossary.md#pilot) works on one, nobody is notified. You
hear once, when they cannot get further: the problem is **handed over** to
the [owners](../concepts/glossary.md#owner). This page shows what that
message contains, when it comes, what stays quiet, what the pilot solves
alone, and how to turn each part off.

## An example

CI of #12 is red after its fix rounds, so #12 is
[held](../concepts/glossary.md#hold). The pilot rebases it, runs it again
with a hint, and runs the failed jobs again. CI stays red. The pilot has no
tries left, looks one last time, and you get one comment on the
[tracking issue](../concepts/glossary.md#tracking-issue):

```text
cc @alice

🤖 🙋 #12 needs an owner. #12 cannot be merged: the job lint fails because
the generated client is out of date.

Why:
> The merge request changes the API description, but not the client made
> from it. The generator needs a login that the agent does not have.

This is the likely cause. It is not certain.

Evidence:
- lint: "the generated client is out of date" (https://gitlab.com/acme/shop/-/jobs/881)

Why you are asked: The pilot has no tries left.

Already tried by the pilot:
- rebase: did not help
- instruct ci-fix (hint: run the client generator): did not help
- retryJobs: did not help

Ways to fix it (comment a command here, unless its line names another place):
- Generate the client yourself: answer Q3 with A
  By hand: check out the branch of !34, run "make client" and push.
- Skip #12: answer Q3 with B

See it in the Desk · Answer Q3
```

The [Desk](../concepts/glossary.md#desk) shows the same on the problem's
card, with a button for each fix it can do and what happens after your choice. Your
[Inbox](desk.md#inbox) gets one item, and your browser or phone one
[notification](notifications.md) with the first sentence. On the
[live map](live-map.md#act-on-the-map) the card turns orange, and you can answer
beside it.

## What the message says

- **What is wrong,** in one sentence. When nothing can start, it names the
  issues: "#14 and #15 wait for #12, which was skipped."
- **Why,** with evidence, and whether the cause is certain.
- **Why you are asked,** and why there is no deeper analysis if the pilot
  could not look into it.
- **What was tried,** each try with its hint and how it ended.
- **Ways to fix it:** a command, an answer to a
  [prompt](../concepts/glossary.md#prompt), or
  [steps you do by hand](#a-fix-you-do-by-hand).

The pilot writes this after [looking for the cause](pilot.md#how-it-looks-for-the-cause).
If its text is not there 15 minutes after the hand-over, you get the
operator's own facts instead. A better text that comes later replaces the
comment without a second notification.

## A fix you do by hand

Some fixes need you, such as a setting outside the project. In a prompt such
an option has the badge *By hand*, its steps, and the button *I'll do this
myself*. It runs nothing.

Once you choose it, the prompt stays in *Needs you* as your to-do, with the
steps. The pilot does not ask about the same problem again meanwhile. A new
problem of the issue, such as another failure, is still handed over. The to-do
ends in one of three ways:

- **Done, check again**: if the problem is still there, the pilot looks at it
  again at once. It goes on, or says what is still missing.
- **Choose another answer**: the question is open again.
- The problem [ends by itself](#holds-that-end-by-themselves), for example
  because you merged the merge request.

The pilot is told to recommend such an option only when none of its own actions
solves the problem.

## When you hear

A problem is handed over as soon as one of these is true:

| Reason | For example |
|--------|-------------|
| The pilot has no [tries](#tries-per-problem) left | CI stays red after the last try, and the pilot has looked once more. |
| Only an owner may choose | A budget is used up, a plan has no issues, a [companion](../concepts/glossary.md#companion-repository) is refused, or a prompt [waits for you](#what-always-waits-for-you). |
| The pilot cannot work on it | There is no pilot, its budget is used up, or its assessment failed. |
| Nothing moves | No push, run, CI result, try or answer for [`pilot.escalateAfter`](../reference/agentproject.md#specpilot). A run that still works and a running pipeline count as movement; a pipeline that does not start does not. |

**What you do takes it back.** A command, a button or an answer about the
problem ends the hand-over, and the operator works on it again. If it gets
stuck once more, you get a new message.

**A fix on its way takes it back too.** Once the cause is fixed and a held
issue lacks only the end of its pipeline, it leaves *Needs you* without a
comment. The pilot's open assessments of it close, and *Handled* says "the
cause was fixed". If the pipeline then fails, the problem goes the normal way
again, and you hear when nobody gets further.

**"Do nothing"** leaves the problem open and quiet. The Desk marks it *Left
by an owner*. You hear again only after a new push, a new run or another
kind of trouble.

## What stays quiet

- A hold, a pause or a blocked issue the operator works on. Its comment on
  the tracking issue mentions nobody and ends with "The operator works on it
  and asks you if it gets stuck."
- A held issue whose [fix is in CI](pauses.md#pause-or-hold). It merges by
  itself when the pipeline is green.
- A question whose [recommended answer](#answers-taken-without-you) is taken
  when nobody answers.
- A question of the pilot that recommends "Do nothing". You can answer it
  under *The operator is on it*. If nothing moves for
  [`pilot.escalateAfter`](../reference/agentproject.md#specpilot), you are asked after
  all; with `escalateAfter: "0"` at once.
- Your own `/agent pause`.
- A wait with a known end: a usage limit, a GitLab limit or a retry the
  operator has scheduled.
- A flaky job while the default branch is green.

You can still follow the holds and the questions: the Inbox lists them under *The operator
is on it*, with what is tried. The problem's card shows what runs now and how
many tries are used; what you could do yourself is under *Step in yourself*. That list counts nowhere and sends no
notification.

Milestones without autopilot, and loose issues outside the queue, keep
[all their mentions](owners-and-pings.md#when-the-owners-get-pinged).

## What the pilot solves alone

A pilot that manages runs these actions without asking:

- run the issue again, also with a hint;
- ask for another review;
- rebase, or have the agent merge the default branch into the merge request;
- run failed jobs again, on the merge request or on the default branch;
- restart a run that hangs;
- hand a flaky test's issue to the agent, or open a new issue;
- move an issue to a [stronger tier](pilot.md#raise-an-issues-tier), once;
- resume a held issue once it has a new push, run or answer, or a `stuck`
  milestone with such an issue;
- run a failed final release again, once.

It never resumes any other [pause](../concepts/glossary.md#pause). Each action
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
- **A hint runs once.** The same instruction with the same hint does not run
  twice, unless the issue moved to a stronger tier since. A retry, a review, a
  rebase, failed jobs and the restart of an
  [overdue command](pauses.md#stalled) may run again while tries are left.
- **A stronger tier gets a try.** After the raise at least one try is left,
  so the stronger model works on the problem before you are asked.
- **A new push does not start the count again.** The tries go on counting
  when the agent pushes.
- **What starts it again:** the issue is merged, you act on the problem, or
  the problem stays away for 24 hours. A pilot's prompt you answer with "Do nothing"
  or in your own words does not.
- **What does not count:** an action you asked for or accepted, one the
  operator refused before it ran, a new issue the pilot opens, and the raise of
  the tier.

After the last try, the pilot looks one last time. Then the problem is
[handed over](#when-you-hear) to you, with what was already tried.

## Answers taken without you

A prompt with a recommended answer does not wait forever, except while you have
paused the milestone or queue: the time starts again when you resume. When no owner
answers for [`pilot.answerAfter`](../reference/agentproject.md#specpilot), the
operator takes the recommended answer. Such a prompt notifies nobody. It says
so from the start, and you can answer it earlier. In the Desk, in your time
zone:

```text
If nobody answers, Retry with the hint is taken at 17:30.
```

And in its GitLab comment:

```text
⏳ Unless an owner answers first, the operator takes **A** at 2026-12-23 16:30 UTC.
```

Afterwards the prompt, the Inbox under *Handled* and the text the agent gets
say "taken by the operator, no owner answered within 2 h". A prompt without
such a line waits for you. If the time passes and the answer no longer
applies, the problem is handed over to you at once.

| Prompt | When its answer is taken |
|--------|--------------------------|
| An agent's questions | All open questions of the run together, and only when each has a recommended answer. The run then starts. This also works without autopilot and without a pilot. |
| The pilot's assessments and proposals, and a red or flaky default branch | Only when the pilot manages and may run every action of the answer alone. The operator checks each action again first. When one no longer applies, the prompt stays open and waits for you. |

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

- Skip or unskip an issue, start one anyway, mark one done, or make one wait
  for another.
- A new [description](pilot.md#an-issues-text-and-what-it-waits-for) for an
  issue.
- Pause a milestone, and resume your own pause.
- Merge without a full review (`/agent merge #N <sha>`).
- Raise a budget, or an issue's [tier](../concepts/glossary.md#tier) for the
  second time.
- A contradiction in the spec, and work only you can do by hand.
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
  [*Needed you*](metrics-page.md).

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
`/pilot go`. Each proposal then waits for you, so you hear of it at once. The
pilot still answers and assesses, and autopilot still merges.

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
| The message when nothing moves | `escalateAfter: "0"`. The other three reasons stay. |
| The mention in GitLab | Leave `autopilotPaused` out of [`notify.events`](../reference/agentproject.md#specnotify). The comment and the Desk notification still come. |
| The pilot's view of the cluster | A chart value, see [What the pilot can read](../concepts/security.md#what-the-pilot-can-read). |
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
