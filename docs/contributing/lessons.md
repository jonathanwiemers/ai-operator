# Lessons internals

How the weekly lessons run collects its evidence, asks an agent, checks and
stores the proposals, and what an accept does. For users, see the
[guide](../guides/lessons.md) and the
[fields](../reference/agentproject.md#speclessons). This page may name source
files and functions.

A run in short: the controller builds the digest from the database and puts
it into the task, the runner makes one agent call and checks the answer, the
controller stores the proposals, and an owner decides them on the Desk. From
then on the operator counts whether the problem came back.

## The Lessons task

Each AgentProject with lessons on has one AgentTask of type `Lessons`
(`naming.LessonsTask`), like the
[Dependencies task](dependency-updates.md#the-dependencies-task). It has no
milestone. `spec.lessons` (`LessonsRequest`) is what the operator hands a
run, as agent pods have no database access: `digest`, `pastTitles`, `live`,
`operatorTarget` and `requestedAt`. `live` are the lessons whose problem the
run looks for (`LiveLessons`): the newest 20 that are live, name no CI jobs and
are not final, each with its `id`, `title` and `problem`, or its why when it
has no problem. `status.lessons` (`LessonsResult`) is the
answer: `request`, `proposals`, `recurrences` and `dropped`. In a project set, an idle
Lessons task does not keep its project active.

## Schedule

`lessonsPhase` (`internal/controller/lessons.go`) runs in every full sync
before the cleanup. Its errors go to the sync's errors and hold up nothing
else; its database calls share 30 seconds (`lessonsDBTimeout`). In order:

1. **Settle.** `SettleLessons` expires proposals and writes the missing
   `lesson.*` events, also while lessons are off.
2. **Check.** The hourly check of the [results](#the-results), also while
   lessons are off. Its error goes to the sync's errors and stops no run.
3. **Off.** With `enabled: false` it clears `nextRun` and does not keep the
   task, so the cleanup deletes it. Without a ready database it only keeps an
   existing task.
4. **Task.** One `Lessons` task with the subjects of `LessonsOwners`.
5. **Record.** Once the run ended, it resolves the proposals' refs against the
   digest and stores them with `InsertLessons`, and stores the marks
   (`SaveLessonMarks`) for every lesson in `live` and what the run has seen for
   its new proposals without job names. Then it checks these lessons again and
   clears the digest, the past titles and `live`. A failed run stores nothing.
6. **Schedule.** The first run is within 24 hours, at a hash of namespace and
   name; each start, also a Run now or one with too little evidence, puts
   `nextRun` 7 days later. A failed run waits for it too. A due run starts
   when none is going and the usage cap does not hold.

A digest in `spec.lessons` means the run is not recorded yet. It is cleared
last, and a proposal is stored once per run (`<task UID>/<request>`) and
title, so each step can repeat. The project's status is written after the
phase: when that write is lost, `lastRun` and `nextRun` come from
`requestedAt` and the outcome from the task. Writes to the task use an
optimistic lock; on a conflict the next sync starts again.

**Run now.** The Desk command `lessons` (`lessons_commands.go`) sets
`nextRun` to now. The answer goes in the same write as the run request. While
the cap holds, it names the end of the cap, and the run starts after it.

`lessonsDue` turns a light poll into a full sync for a missing task, a
waiting command, an ended run and a due one the cap does not hold.

## The digest

`internal/lessons` builds the evidence of a project's lessons run in Go, so
no agent picks it. `Build` reads the last 90 days (`Window`) behind the
small `Source` interface: `Store.LessonEvidence`
(`internal/research/store/lesson_evidence.go`, one batch),
`Store.LessonCases` (`lesson_cases.go`) and `Store.VersionMetrics`. The items
are of seven kinds:

| Kind | From | One item per |
|---|---|---|
| `finding` | `review_findings` | title |
| `question` | `history_events`, `prompt.posted` of kind `needsInput` | question |
| `revisit` | the same, of kind `revisit` | prompt |
| `problem` | `desk_problems` | cause |
| `case` | `pilot_cases` and `pilot_case_actions` | kind and fingerprint |
| `ciJob` | `history_events`, `ci` in state `Failed` or `Fixing` | job name |
| `followUp` | `desk_follow_ups`, at the time of the retrospective | follow-up |

An item has its count, the milestones and issues it comes from and its
latest time. Its text is one line, shortened, followed by what the operator
knows: the blocking count, the answer or the state. A free-text answer shows
as `free text`, as the history does not keep it. A prompt finds its answer
by the event key, which all events of one prompt share up to the state.

A `case` item says how many of the cases an owner handled, the 5 most used
hints with how often each was given and worked, and the actions that worked
without a hint. Its text has up to 1000 bytes instead of 400, and each hint up
to 200; when that is too much, all hints are cut alike. Hints are untrusted. A
cited one is copied with its item into the proposal and the issue. Cases of the
loose issues queue have no milestone, so they do not count towards the 3.
`problem` items stay next to the cases, as they reach back before the first
case.

Items are ordered newest first and numbered `E1` to `En`. The JSON has at
most 60 KB (`MaxBytes`); above it, the oldest items are left out
and `cut` is true. The
figures per prompt and guide version, the newest 20 of each, have no ref:
they belong to no milestone. Items in fewer than 3 milestones
(`MinMilestones`) after the cut give `ErrNotEnoughEvidence`.

## The agent call

`runLessons` (`internal/runner/lessons.go`) turns the digest in
`spec.lessons` into `status.lessons`. It checks out the default branch with
no push policy and makes one read-only call of kind `lessons` on the role
`spec.lessons.agent`. The call may spend `spec.lessons.maxUSD`, or the
role's `maxBudgetUSD` when that is lower. Afterwards it resets the checkout.
It posts nothing to GitLab.

The prompt (`lessons_prompt.go`) holds the repository's `CLAUDE.md`, the
roles' instructions, the past titles, the lessons in `live` and the digest, each
between tags its text cannot close. The built-in spec, implement and review prompts are in it
only with `operatorTarget`.

A usage limit defers the run like any other. A call that fails, stops at its
budget or answers without JSON fails the run and leaves `status.lessons` as
it was, so `request` tells which run a result belongs to. A run that starts
again after it wrote its result does not call again.

## The check of proposals

`lessons.Check` (`internal/lessons/check.go`) decides what is kept, as
the answer is untrusted. A dropped proposal leaves one reason in
`status.lessons.dropped` and in the run's summary. It checks the lengths, that the proposal
names its `problem`, that its `jobs` are cited `ciJob` items, that the evidence is in the digest and spans 3 milestones, that
the title is new, and that the place is allowed: Markdown guidance or a
role's `instructions` for `repo`, `prompt:<role>` for `operator`. Settings,
hooks and other files that can run code are no such place, because an
accepted proposal can merge without a second approval.

Titles are compared without case, spaces and punctuation, with those of the
answer itself and with `pastTitles`: the titles of the last 90 days in every
state (`PastLessonTitles`). Proposals after the fifth are dropped too, and
`dropped` keeps at most 20 reasons.

## The check of marks

The same call answers `recurrences`: for each lesson in `live`, the refs of the
evidence that shows the same problem, from before the lesson as well as after.
`lessons.CheckRecurrences` (`internal/lessons/recurrences.go`) joins the
entries of one lesson and drops lessons that are not in `live`, refs that are not
in the digest and entries without refs. An answer without the list has no marks
and keeps its proposals. A mark never accepts, undoes or opens anything.

The reasons go to `dropped` after those of the proposals, within the same 20.
They start with `mark`, by which `lessons.Summary` counts them apart.

## Storage

`lesson_proposals` holds the proposals (`store/lessons.go`), one row each,
until the history retention ends.

| State | Set by |
|---|---|
| `open` | The operator, `InsertLessons`; `ReopenLesson` after a failed accept. |
| `accepted` | The UI, `AcceptLesson`. Without `issue_url` it is only a claim. |
| `dismissed` | The UI, `DismissLesson`, with an optional `reason`. |
| `expired` | The operator, `SettleLessons`, after 30 days open. |

**Grants.** The operator writes as the owner. The UI's reader login may read
the table and update only `lessonDecisionColumns` (`store/migrate.go`): the
state, who decided and when, the reason, the issue and the undo issue. A
database from before the metric went also has the right to write `baseline`. So
it cannot change what was proposed, nor the verdict and its counts. Each
decision is one conditional `UPDATE`, so of two accepts one wins. Research
writers have no right on the table.

**Unused columns.** `metric` and `baseline` are from before a proposal named
its problem. Nothing reads or writes them, and they stay: the Desk of the
release before writes `baseline` while a rollout runs.

**Undo.** An accepted lesson whose verdict is `gotWorse` can get one undo
issue. `ClaimLessonUndo` claims it, then `SetLessonUndo` stores the issue or
`ReleaseLessonUndo` gives the claim back. `undo_at` without `undo_url` is only a
claim, which another undo can take over after a minute. When the undo issue
lands, the count stops at that time and the result is final.

**Events.** `InsertLessons` writes `lesson.proposed` with the row. The UI may
not write history, so `SettleLessons` adds `lesson.accepted`,
`lesson.dismissed` and `lesson.expired` on the next full sync, keyed
`lesson/<id>/<state>`. An accepted one gets its event once it has its issue.
The fields are in [History events](../reference/history-events.md).

**Marks.** `lesson_milestones` (`store/lesson_marks.go`) has a row per lesson
and milestone. `evidence` holds the items the runs marked in it, each once by
kind and text without case. `seen_at` is when the first run saw all of the
milestone's evidence: the milestone was done before the run was requested, and
started within the time the digest covers, which begins at its oldest item when
it was cut. Only seen milestones count, so a mark in a running milestone waits
for a later run. The migration counts the milestones the proposing run looked
back on as seen. The UI only reads the table.

## The accept

`acceptLesson` (`internal/ui/lesson_accept.go`) works in this order:

1. **Check** the `steer` grant and `LessonsOwners`, and find the landing
   project: the proposal's own, or for `operator` the AgentProject of
   `--lessons-operator-project`.
2. **Claim** the proposal (`AcceptLesson`).
3. **Create the issue** with the owner's GitLab token.
4. **Store the issue** (`SetLessonIssue`), or give the claim back when GitLab
   created none (`ReopenLesson`).
5. **Hand it over.** When the landing project's loose issues queue takes issues
   from this owner, post the `take` command. Otherwise the issue already got
   the ready label when it was created.

From step 3 on it is detached from the browser's request, and it ends within
a minute. Another accept may take over a claim that has no issue after that
minute (`lessonClaimFor`), as the UI died or a write failed. When the issue
exists but step 4 could not store it, the answer names the issue and asks not
to accept again: a second accept would open a second issue.

The proposal's texts are untrusted (`lesson_issue.go`): the change stands in a
fence longer than its backticks, the operator's markers are broken inside code
too, as their readers ignore fences, and the other texts lose mentions, HTML
and entities.

## The results

`checkLessons` (`internal/controller/lesson_results.go`) writes a lesson's
landing, live time, verdict and counts to its row. It takes the accepted
lessons with an issue whose result is not final, and the open proposals with
job names, when their last check is an hour or more ago (`DueLessons`). There
is no timer: the next full sync does it, within half of the phase's 30
seconds.

- **Landed:** when the lesson's issue merged (`LessonLanded`), in the project
  the issue is in.
- **Live:** at the landing for `repo`. For `operator`, at the first change of
  one of the named prompts after the landing. `builtin_prompts` logs these
  changes: at its first check after a start, the operator adds a row for each
  role whose built-in prompts (`runner.BuiltInPrompts`, without role
  instructions) differ from the newest row. The first rows are from the first
  start with this table, so a lesson that landed earlier is live from then on.
- **Counts:** for a lesson with job names, `lessons.Count` over the merged
  issues of the lesson's own project (`LessonIssues`). An open proposal gets
  the count before now and no verdict. An accepted lesson without job names
  counts the milestones a run has seen for it (`LessonMilestones`), with 90 days
  before the landing and without weeks. A milestone is a case when it has
  marked evidence or the lesson cites it. An open proposal without job names
  gets no count.
- **Final:** the first check 90 days or more after the live time counts up to
  that day and sets `final_at` to it. From then on `SaveLessonResult` changes
  nothing, so the result outlives its evidence.

A landing or live time, once stored, is not looked up again.

### The verdict

`lessons.Judge` (`internal/lessons/verdict.go`) turns the four counts into a
verdict. *Expected* is the share before times the number after, *needed* how
many more issues or milestones it takes until 3 cases are expected.

| Verdict | When |
|---|---|
| `gotWorse` | at least 3 cases after, a higher share than before, and chance explains it in under 1% |
| `tooEarly` | fewer than 3 cases expected so far |
| `helped` | a lower share than before, and chance explains it in under 1% |
| `noChange` | everything else |

Chance is the one-sided Fisher exact test on the four counts. It is exact, so
it holds for the few cases there are, where an approximation does not.

The limit is 1%, not the usual 5%, because the counts are checked again and
again, and each check is another chance to be wrong. A simulation of a problem
in 8% of issues, with 300 issues before and 600 after, and a check after every
25:

| A verdict needs a chance below | Useless lesson shows a verdict at some time | It still does at the end | A lesson that halves the problem ends as *Helped* |
|---|---|---|---|
| 5% | 25% | 8% | 75% |
| 1% | 7% | 1% | 49% |

The price is that half of the lessons that halve their problem end as *No clear
change*. A wrong *Helped* or *Got worse* would cost more: owners act on it.

## The Desk

`GET /api/v1/lessons` (`internal/ui/lessons.go`) lists the proposals, and
`lesson_inbox.go` puts the open ones into the Inbox. The routes are in the
[Desk API](../reference/desk-api.md#activity-and-spend), the page in
[Web UI development](web-ui.md#lessons).

- **Order.** The view `results` sorts by verdict (`lessonRank` in
  `store/lesson_pages.go`), then newest first. Its cursor is
  `<rank>-<id>`. A verdict that changes between two pages moves its lesson,
  so a reader can then miss it or see it twice until the next reload.
- **What else changed.** `LessonChanges` (`store/lesson_changes.go`) reads
  it on each request, in one query per page. A model starts with the first
  call of a role with it in the project. The first row of a role in
  `builtin_prompts` is no change, and neither is the lesson's own prompt at
  the time the lesson was live.
- **Cost.** `LessonRunCosts` sums the calls of kind `lessons` since
  `status.lessons.lastRun` of the project.

## Next

- [Lessons](../guides/lessons.md): the user's view.
- [Dependency updates internals](dependency-updates.md): the other
  project-level task.
- [Design](design.md): the other task types and the research database.
