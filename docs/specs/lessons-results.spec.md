# Desk: the Lessons page has one view per job, and every accepted lesson shows whether its problem came back

Milestone: Desk: the Lessons page has one view per job, and every accepted
lesson shows whether its problem came back. Ran on autopilot. What was narrowed
or decided on the way is in the [Steering log](#steering-log).

## Goal

1. The page opens on what waits for a decision, else on how the accepted lessons
   do.
2. Every accepted lesson says in one row whether the problem it was written for
   came back since it is live, and how sure that is.
3. No lesson is called helpful or harmful on thin data. The row says how much is
   still missing.
4. Before accepting, an owner reads how the effect will be measured.
5. A lesson that made things worse can be undone from its row.
6. Links to a lesson keep working, whatever view it is in by now.

Before, the page stacked the runs and every proposal as a full card. An
accepted lesson showed a general figure, such as fix calls per issue, before the
accept and since the merge. That could not tell whether it helped: some
baselines were 0 or from before the figure was recorded, and three lessons about
different problems shared one figure.

## Decisions

1. **Three views:** *To decide*, *Results*, *Runs*, in `?view=`. The default is
   decided once per visit.
2. **A lesson is judged by its own problem.** The metric goes everywhere.
   Rejected: repairing the baselines, which leaves lessons sharing a figure.
3. **Two ways to count.** By CI job in issues, when the proposal names cited
   jobs. By the weekly run in milestones for all others: it marks evidence that
   shows the same problem again.
4. **Before and after, finished work only.** *Before* is 30 days for issues, 90
   with fewer than 3 cases, and 90 for milestones. *After* starts when the lesson
   is live. What started in between counts in neither.
5. **Five verdicts:** *Not live yet*, *Too early*, *Helped*, *Got worse*, *No
   clear change*. *Helped* needs 3 expected cases and *Got worse* 3 real ones, and
   both a chance below 1% in the one-sided Fisher exact test. Rejected:
   5%, which gives one in four useless lessons a verdict at some time. See [The verdict](../contributing/lessons.md#the-verdict).
6. **Final after 90 days,** and stored, so it outlives its evidence.
7. **The operator computes, the Desk shows.** The Desk's login cannot change a
   verdict.
8. **The page shows what else changed.** A figure shows that a problem became
   rarer, not why.
9. **Undo is an issue, never automatic,** with the owners, dialog and queue of an
   accept.
10. **Dismissed and expired proposals stay in *Results*,** at its end.

## Requirements

- **R1:** a proposal names its `problem` and the CI `jobs` it should keep green.
- **R2:** the count by CI job, when a lesson is live, and the verdict.
- **R3:** the count by the weekly run, from marks stored per milestone.
- **R4:** the undo.
- **R5:** the API with both views, and the removal of the old metric.
- **R6:** the frame with the views, and *Results* with its rows and details.
- **R7:** *To decide* and *Runs*.
- **R8:** docs and this spec.

Not part of it: proving that a lesson caused a change, measuring a prompt lesson
in other projects, a notification when a lesson gets worse, an undo without an
owner, cost or time saved per lesson, and editing a proposal.

## Steering log

Read from the merged code. All of R1 to R8 are built, and there is no follow-up
issue.

- **R1, built as written.** Lessons from before have no problem. The weekly run
  and the page use their title, and the run their why too.
- **A prompt lesson is live at the first change of its prompt (R2).** The spec
  stored a hash of the prompt when the operator first saw the landing. As built,
  the table `builtin_prompts` logs each change of a built-in prompt, at the
  operator's first check after a start. The lesson is live at the first change of
  a prompt it names after its landing. A release that changes this prompt for
  another reason alone counts too. The log also feeds *Also changed around then*.
- **Milestones wait to be seen (R3).** A milestone counts once a run saw all of
  its evidence, also without a mark. A mark in a running milestone waits for a
  later run.
- **R4, built as written.** The undo and the accept share their code on the
  server and their texts in the Desk. Who may not undo a lesson reads who may.
- **Two database columns stay (R5, D1257-P7, D1257-P8).** `metric` and `baseline`
  are unused, but the old Desk writes `baseline` while a rollout runs. Existing
  databases also keep that right of the Desk's login.
- **A request without `view` answers like `results` (R5, D1257-P9).** The old list
  and its cursor are gone.
- **The weeks are an SVG (R6, D1257-P2).** `LessonWeeks.vue` draws them, not
  Chart.js. A week without finished issues has a dash, not 0% (D1257-P3). With
  more than 12 weeks only the highest bar has its number.
- **A link beats `?view=` (R6, D1255-P2).** `#lesson-<id>` opens the view the
  lesson is in by now.
- **The next proposal opens (R7, D1257-P5).** After a decision the new first row
  opens, unless another one is open. A live reload opens and closes nothing.
- **The merge line stands next to *Accept* (R7, D1257-P6).** It is left out for the
  operator's project, whose queue the API does not name.
- **The docs came with the last issue (R8, D1257-P1).** The simulation behind the
  1% is in the internals page, not in the guide (D1257-P10).
- **The last four issues became one.** The planner's line limit was dropped
  midway ([one merge request per release](release-sized-issues.spec.md)), so the
  open rows, *To decide*, the removal of the metric and the docs are one merge
  request.
- **Checked after the release.** The ten lessons' verdicts, a prompt lesson that
  waits for its release, a mark by a real run, an old Inbox link, a real phone, a
  real undo and a final verdict need a live install. They are owner checks on the
  last merge request.
