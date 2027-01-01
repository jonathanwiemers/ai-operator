# The live map

The live map shows everything that runs right now, across all your projects,
on one page. You zoom in to see more, until a card
[opens as a page](#read-a-card-as-a-page). Open *Map* in the rail, or go to `/map`.

You also [act on it](#act-on-the-map): answer what needs you, write to the
[pilot](../concepts/glossary.md#pilot) or agent that works on a card, or
[plan a milestone](plan-on-the-live-map.md). For the rest a card's page links to the Desk.

## Read the map

The [milestones](../concepts/glossary.md#milestone) that run are the big
sheets. In each one an issue at work is [a large card](#an-issue-at-work), with its
agent, its merge request and its pipeline in it. Their project stands above them.
What runs for no issue at work, such as the milestone's pilot, stands beside them,
on a phone below them. Projects without work are small tiles at the bottom. Where it
has room, a project says how many milestones it has finished, such as *118 done*.

Each kind of card has its own form, and an outline that you see again wherever
the card is named: in the buttons of other cards, in *Find*, in the list and in
the panel. A card too small for text is only its outline.

![The outlines of a project, a milestone, an issue, a release, a merge request, an agent, a pipeline, a plan and the loose issues, in the colours of their states](../assets/live-map-seals.svg)

| Form | What it is |
|---|---|
| Folder | a project; one with nothing to do is only an outline |
| Sheet with a bar | a milestone; the bar has a piece for each merged, running or stuck issue, in the colour of its state, and the empty part is what still waits |
| Large card with a coloured header | [an issue at work](#an-issue-at-work) |
| Dashed tile with a number and a title | an issue that waits |
| Low tile of one line | a merged issue, or one for later |
| Tile with a diamond | a release, at the issue it comes after: its version or its number, and its state. While that does not fit, it is only the diamond, on the same spot |
| Small light card with a plate | a merge request whose issue is not at work; its plate and its edge have the colour of its pipeline |
| Circle with a robot | an agent whose issue is not at work, or that has none, such as a pilot |
| Small ring | the pipeline of such a merge request, called *CI*, with a part for [each of its jobs](#the-jobs-of-a-pipeline) |
| Dashed sheet | [a plan](plan-on-the-live-map.md); in it a dashed card for each draft, a milestone to be, with its requirements |

A circle goes when its run ends.

### An issue at work

An issue is a large card from its first run until it is merged. So is one that needs
you or failed. The card says, from the top:

- its number, its title and its state, in a header in the colour of that state,
- its five steps from left to right: Write, Review, CI, Merge and Release. A check is
  behind it, the filled one is where it is, an empty one is still to come. A step
  that will not come is left out, for example the release of a milestone's issue when none
  is planned,
- a large sign of the step it is at, with what happens there now and for how long,
  such as *The agent is reviewing 4m*, or *Fixed, 9 of 12 jobs done* for a held issue whose fix is in CI. In CI the sign is
  [the ring of its jobs](#the-jobs-of-a-pipeline),
- what that step says: the last review round, the jobs, the merge request or the
  release, and what the issue changes,
- on the card you read, the last four [lines of its agent](#read-what-an-agent-does),
  if you may see them,
- in a wide card, the goal and when the issue counts as done.

What does not fit is left out, first what the issue is for, then the lines of its agent,
then what the step says.
The number, the state and the step stay.
An issue that needs you has an orange button with the question, or with what is wrong in one sentence. When several things
wait, the card says how many, and [the panel](#act-on-the-map) shows all of them, with the issues each one blocks and how long it waits for you.

For example, #282 with the text *The pipeline runs 6m* and *9 of 12 jobs passed*:
Write and Review have a check, CI is filled, and nothing asks for you.

An address of its agent, its merge request or its pipeline opens the issue.

### The issues of a milestone

From the top:

1. **Merged issues**, a line each. More than 6 are one line, such as *12 merged*:
   click it to see them all.
2. **Issues at work**, one below the other, in a wide window two side by side.
3. **Issues that wait**, as dashed tiles in the order in which they are built: up to
   four beside each other, on a phone two. When more than 12 wait, the next 12 are
   tiles, on a phone 4, and the others a line each.

An issue that is merged and waits for its release is a line. The release shows that
it is built.

A tile that waits for other issues says *After #281, #282* where it has room, and
one that is held says *Held* with the reason. Arrows lead from one waiting issue to
the next, and from a large card to the tiles that wait for that issue alone. A way
that other arrows show already has none of its own. On a phone a milestone with more
than 12 waiting issues has their releases on a track at the bottom.

From far away the cards are too small to read. Then the milestone itself names its
issues at work, up to three with those that need you first, and says how many more there are.

### The jobs of a pipeline

In CI, the sign of an issue at work is a ring with a part for each job. So is the
circle of a pipeline beside a milestone, which also says how many passed, such as
*9 of 12*, where that fits. Clockwise from the top:

| Part | The job |
|---|---|
| Green | passed |
| Grey | failed, but it may: it does not stop the pipeline |
| Red | failed |
| Purple | runs; it moves in the sign of an issue |
| Only an outline | waits |
| A thin line | did not run |

With more than 30 jobs the ring has 30 parts, shared out by state. The numbers are
always those of all jobs.

The issue says the same in words: *9 of 12 jobs passed*, or what failed. When it
changes other projects too, it counts the jobs of all its pipelines. A release
does so while it is built and when that failed, and has the ring once you are
close. The [page of the issue](#read-a-card-as-a-page) lists the jobs.

The map follows GitLab within seconds. It needs GitLab's job events:
[`spec.webhook.jobEvents`](../reference/agentproject.md#specwebhook) is on unless
you turn it off, and in a hook you made by hand you tick *Job events*. Without them
there is no ring, and the card and the page have only the names of failed jobs.

### Colours

The colour is the state, and each state is also a word or an icon. Both are
the same as [everywhere on the Desk](desk.md#what-each-project-is-doing).

| Colour | Meaning |
|---|---|
| Purple | works or runs, also when it is *Slow*, which has an hourglass |
| Green | done |
| Red | failed or overdue |
| Grey | waits, is paused, held, skipped or not started |
| Only an outline | has nothing to do |
| Orange | needs you: the card with the question, and its project |

The name in a tile gets larger as you zoom in, and what it waits for takes the lines
below it. A tile is filled with its colour, but that of a waiting issue is light with
a dashed edge. A card with more to read has a light tint of its colour, and the colour
itself at its edge and in its outline at the top left, or in the header of a large
card. Milestones, plans and merge requests are light at every size.

A small orange dot at the corner of a milestone marks something in it that
needs you.

The lines say how cards belong together:

| Line | Meaning |
|---|---|
| Thick | the project owns the milestone; thin for one that waits |
| Dashed | the plan belongs to the project; orange when it needs you |
| Dotted, purple, with a tip | the agent works on this |
| Dotted, purple | the pipeline tests the merge request |
| Dashed, purple, moving | leads into an issue that began while you look at its milestone's issues |
| Thin, with a dot | the merge request belongs to the issue, or to the agent at work on it |
| Thin, with a tip | the issue or release at the tip comes after the other; green when the one at the tip is merged or released |

Only what runs now moves: the sign on a large card, the running part of a
milestone's bar, the dashed line above, and on the page of an issue at work the
ring of its current step. What is stuck, waits or needs you stands still. When your
system asks for less motion, nothing moves.

For the card you point at, more lines show: the milestone it comes after, and a
change across projects. The lines of that card are darker.

On a phone a merge request without an agent says in words whose it is, such as
*of #283*. Its line shows when you open it or its issue.

## Move around

| To | With a mouse or trackpad | With the keyboard | On a phone |
|---|---|---|---|
| Zoom | scroll, or pinch | `+` and `-` | pinch |
| Move | drag, or scroll sideways | arrow keys go to the next card | drag |
| Go into a card | click it | `Enter` | tap it |
| Open its page, or a project's map | click it again, or *Open* | `+` or `Enter` again | tap it again, or *Open* |
| Go one level out | click beside it | `Esc` | tap beside it |
| See everything | *Whole map* | `0` | *Whole map* |

Once a milestone is as large as it gets, `+` goes on to the card in the middle of the
window.

The closer you get, the more a card shows: its outline, its title, its state, its
facts, for an agent also its last sign of progress, and at full size its links,
its cost and the cards it is connected to. The letters keep their size, so
zooming in gives you more to read, not bigger text. A state without room for
its whole word is only its sign. A tile keeps its number or its name as long as
it shows.

What is too small to hit is not a button: a click there opens the milestone
around it. Open the milestone, and you can click its merged issues too. One with
much in it can be higher than the window, on a phone most are: drag to see the
rest. *Find* and the list reach every card at any time.

The address names the card in view. Copy it to send someone to the same card. When it
is gone, the link opens the card around it, and a finished milestone on its project's map.

Cards keep their places where they can, also when you come back in the same
browser. New cards take a free place. Four things can shift cards, and they slide:

- An issue that starts becomes a large card, and one that is merged a line at the
  top. The others in its milestone make room or move up.
- An issue that is added or gets another place in the order moves the others.
- A milestone that gets higher or lower, for example when an issue starts or is
  merged, moves what is below it.
- When you open the page, the map closes gaps, puts the issues in the order of
  the plan and chooses anew how many milestones stand side by side, so that it
  fills the window.

An issue at work that goes on to its next step moves nothing. While you look at one
issue, or write in the panel, everything in its milestone stays where it is and only
words, steps and colours change. The new places come when you leave it. A
milestone that grows while you look at it gets longer, and the map does not
move: drag to see the rest, or click the milestone again to fit it. A click also
brings back a card you dragged away, before the next one opens its page. When the
card you look at goes and nothing else is in the window, the map moves to the
card it belonged to. While you look at no card, a map that grows is fitted to
the window again.

## Open a project's own map

A project opens into [a map of its own](project-map.md), with all its finished milestones
by month below what runs. Zoom in until its card stops growing, then push once more, or
click it again. `Esc` leads back, and so does one more push outwards.

## Read a card as a page

A card grows until it fills the window, or is as wide as one reads. There it
stops. Scroll or pinch once more, click it, or click *Open*, and it opens as a
page over the map. One quick zoom from far away does not open a page: it ends at the
milestone or at the card. A large card may be about as large in its milestone as on its own.
Then one push of the wheel goes on to the card, and the next one opens its page.

*Back to the map*, `Esc`, your browser's Back and a pinch bring you back to
where you were on the map. From one page you can go on to another, and then each
of them takes you back one page.

| Card | Its page |
|---|---|
| Project | no page, but [its own map](project-map.md) |
| Milestone | *At work now*, *Comes after that* and *Already done*, with what each issue is for or what it changed, its version and its cost |
| Loose issues | *At work now* and *Comes after that* |
| Issue | its five steps: Write, Review, CI, Merge and Release |
| Agent, merge request or pipeline of an issue | the page of that issue, also while they are part of its large card |
| Release | the page of its milestone |
| Plan, or one of its drafts | its open questions and its drafts, with *Undo* and *Create*: see [Plan on the live map](plan-on-the-live-map.md) |

The other agents have no page here. For a finished milestone see
[its page](project-map.md#read-a-finished-milestone).

On the page of an issue the step it is at is open. Click *More* to read
another one:

- **Write**: what the issue changes and why. Until the merge that is what the
  agent wrote about its own work.
- **Review**: each round and what the reviewers found. *Not reported again* means
  that the last full round did not name it any more, not that it is fixed.
- **CI**: the pipeline and its jobs, the failed ones first, then those that run,
  wait, may fail, passed and did not run. Each has its stage and how long it took,
  and its name leads to its log on GitLab. Another project the issue changes has a
  list of its own. The list has at most 30 jobs and says how many more there are.
- **Merge**: the merge request, and those in other projects.
- **Release**: the version it is in, or the release it waits for, with the jobs of
  that release's pipeline while it is built and when it failed.

Beside the steps stand the goal, when the issue counts as done, what it waits for
and its cost. *Not known* says that nothing was stored about a step, for example
for an issue that ran before your Desk kept its reviews. What an issue does not
have is left out. The command an agent runs shows only if you may read
[transcripts](desk.md#who-sees-what).

You answer and write in [the panel](#act-on-the-map), which opens beside the page.
A page has its own address: copy it to send someone there. When the card goes
while you read, the page stays until you leave it.

### Read what an agent does

If you may read [transcripts](desk.md#who-sees-what), you can follow an agent while it
works on an issue:

- **On the page of the issue** its lines are in the step it is at, the newest last.
  When not all of them show, *Show earlier lines* brings the older ones.
- **On its large card**, once it is as large as one reads, stand the last four, one row each.
- **In the panel** stand the last three above the text box, while that agent reads it.

They start half a second after you get there. When the run ends while you read, the lines
stay until you leave, and you read that it has ended. The planner of a plan has no
transcript here, and its card says so. Without the right you see nothing of this.

## Act on the map

The panel is where you act. On a wide window it stands on the right, and the
card in view moves into the room beside it. The other cards keep their places
around it. On a narrower window the panel slides over the map, and on a phone it
fills the screen.

It opens when you

- click a card that needs you or an orange button in it, or press `Enter` on
  either; each button opens the panel at its own question. On the card in view a
  click opens its page, which has the same buttons,
- click *N need you* in the bar,
- press `T` or click *Talk*, the speech bubble in the bar, for the card in view,
- click the speech bubble on a card, or *Talk* on a row of the list.

A card shows its own speech bubble once it has room for it. On a phone a
milestone and an issue at work have none: use the one in the bar.

Zooming never opens it. `Esc` closes the panel and brings you back to the card;
the next `Esc` goes one level out.

### Answer what needs you

The panel shows what the card needs from you, the oldest first, with the same
buttons as its page: pick an option, accept or reject a proposal, resume a held
issue, or dismiss a dependency update. *Answer N questions* opens the questions
of a plan. A lesson, a failed run or a budget is a link to its page.

Your answer stays there until the operator has taken it, also when you close the
panel and open it again. If it is refused, you read why and the buttons come
back. When nothing is left, *Next: N need you* leads to the next card.

While a question is open, `T` goes to the box for its answer, also when you
have a text for the pilot. To write to the agent or the pilot meanwhile, click
*Write to the agent instead* or *Write to the pilot instead*. Both texts stay.

Without the right to answer, you see the question or proposal and why you
cannot; see [Who sees what](desk.md#who-sees-what).

### Write to a pilot or an agent

*To:* above the text box says who reads your message:

| Card | Who reads it |
|---|---|
| A milestone, a release, a milestone's pilot | the milestone's pilot |
| An issue, its merge request or pipeline, with an agent at work | that agent |
| The same without an agent | the milestone's pilot; your message starts with the issue's number |
| An [implementer](../concepts/glossary.md#implementer) | that agent |
| The [loose issues](loose-issues.md), and each of them without an agent | the pilot of the loose issues |
| A plan, one of its drafts, or its planner | the planner |
| A project, a finished milestone, the whole map | the planner of [a new plan](plan-on-the-live-map.md#start-a-plan), which your text starts |
| Any other agent | nobody |

When both an agent and a pilot can read it, *To:* is a menu. The line under the
box says what *Send* does, for example *Posts a comment on #282 in your name*.
A message to a pilot is a chat message. An agent reads a comment on its issue in
GitLab, so [connect GitLab](steer-from-the-desk.md#gitlab-comments-from-the-desk)
once; you come back to the same card and your text.

For example, zoom to #283, press `T` and write *Do it after #284*. The pilot
gets *#283: Do it after #284*. Click *About #283* to leave the
number out of this message.

Under the box is the conversation, the newest message first.

### Your text stays

- Each reader has its own text. It stays when you close the panel, zoom, reload
  or sign in again, and goes when it was sent.
- While you write, the map does not move, also when the card goes, and the
  reader stays the same. When you go to another card, the panel offers to switch. With an empty
  box it follows you.
- When the agent ends, *Send* is off until you pick another reader in *To:*.
- When no answer comes to a comment, look in the conversation whether it is
  there before you send it again.

## Use the bar on top

- **Health** says *Healthy*, or the first thing that is wrong: no sign of the
  operator, a project that does not sync, or a limit of GitLab or an
  [engine](../concepts/glossary.md#engine). Click it for the reasons, the
  version, the newest release and each engine's usage.
- **N need you** takes you to the cards that wait for you, one after another,
  and opens the panel.
- **Talk** (`T`) opens the panel on the card in view.
- **Find** (`/`) searches the cards by title and number. The number of a merge
  request, such as `!1735`, leads to its issue while that is at work.
- **List** shows the same cards as a nested list, for a screen reader or when
  you like lists better. An issue at work is one row, which says its step and what
  happens. The panel opens there too.

With large text the bar may be wider than its place. A shade at its end shows
that there are more buttons: scroll it sideways, or press `Tab`.

## What is not on it

You see only the projects you may see. The command an agent runs and
[its lines](#read-what-an-agent-does) show only if you may read
[transcripts](desk.md#who-sees-what).

Finished milestones are on [their project's map](project-map.md) only. Research and costs have their own pages, and the logs of CI jobs are on GitLab.
Pipelines that belong to no issue and no release of a milestone are not on the map.

## Next

- [A project's own map](project-map.md): what runs in it, and all it has finished.
- [Plan on the live map](plan-on-the-live-map.md): from a sentence to a milestone.
- [The Desk](desk.md): every other page.
- [Steer from the Desk](steer-from-the-desk.md): the same on the pages, and more.
- [When you are needed](when-you-are-needed.md): what makes a card orange.
