# The live map

The live map shows everything that runs right now, across all your projects,
on one page. You zoom in to see more, until a card
[opens as a page](#read-a-card-as-a-page). Open *Map* in the rail, or go to `/map`.

You also [act on it](#act-on-the-map): answer what needs you, and write to the
[pilot](../concepts/glossary.md#pilot) or agent that works on a card. For
everything else a card's page links to the page of the milestone, issue or plan
on the Desk.

![The live map: a project, its running milestone with its issues, and an agent, a merge request and a pipeline beside it](../assets/screenshots/map.webp)

## Read the map

The [milestones](../concepts/glossary.md#milestone) that run are the big
sheets. Their project stands above them, what runs on them stands beside them,
on a phone below them. Projects without work are small tiles at the bottom.

Each kind of card has its own form, and an outline that you see again wherever
the card is named: in the buttons of other cards, in *Find*, in the list and in
the panel. A card too small for text is only its outline.

![The outlines of a project, a milestone, an issue, a release, a merge request, an agent, a pipeline, a plan and the loose issues, in the colours of their states](../assets/live-map-seals.svg)

| Form | What it is |
|---|---|
| Folder | a project; one with nothing to do is only an outline |
| Sheet with a bar | a milestone; the bar has a piece for each merged, running or stuck issue, in the colour of its state, and the empty part is what still waits |
| Tile with a number and a title | an issue |
| Low tile of one line | an issue among many: a merged one, or one for later |
| Tile with a diamond | a release, at the issue it comes after: its version or its number, and its state. While that does not fit, it is only the diamond, on the same spot |
| Small light card with a plate | a merge request; its plate and its edge have the colour of its pipeline |
| Circle with a robot | an agent at work |
| Small ring | a pipeline, called *CI*, with a part for [each of its jobs](#the-jobs-of-a-pipeline) |
| Dashed sheet | a plan that is no milestone yet |

A circle goes when its run ends.

### The issues of a milestone

The issues stand in the order in which they are built, row by row: up to four
beside each other, on a phone two. An arrow leads from an issue to the ones that
wait for it, and forks when there are several. A way that other arrows show
already has none of its own. A tile that waits for other issues says *After #281,
#282* where it has room, and one that is held says *Held* with the reason.

In a milestone with more than 12 issues only those at work, those that need you
and the next ones are tiles. The others are a line each: you can still click
them. On a phone such a milestone has its releases on a track at the bottom. While
the merged issues are too small to read, one note stands for all of them, such
as *7 merged*, with their numbers if they fit.

Where there is room, *Now* says what happens in the issue at work, and for how
long. Click it to go there.

### The jobs of a pipeline

While a pipeline runs, its circle is a ring with a part for each job, and says
how many passed, such as *9 of 12*, where that fits. Clockwise from the top:

| Part | The job |
|---|---|
| Green | passed |
| Grey | failed, but it may: it does not stop the pipeline |
| Red | failed |
| Purple, moving | runs |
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
you turn it off, and in a hook you made by hand you tick *Job events*. Without them a
pipeline is a plain circle, and the page has only the names of failed jobs.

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

The name in a tile gets larger as you zoom in, and what it needs or waits for
takes the lines below it. A tile is filled with its colour. A card with more to
read has a light tint of that colour, and the colour itself at its edge and in
its outline at the top left. Milestones, plans and merge requests are light at
every size.

A small orange dot at the corner of a milestone marks something in it that
needs you.

The lines say how cards belong together:

| Line | Meaning |
|---|---|
| Thick | the project owns the milestone; thin for one that waits |
| Dashed | the plan belongs to the project; orange when it needs you |
| Dotted, purple, moving | the agent works on this issue |
| Dotted, purple | the pipeline tests the merge request |
| Dashed, purple, moving | leads into the issue that is worked on now |
| Thin, with a dot | the merge request belongs to the issue, or to the agent at work on it |
| Thin, with a tip | the issue or release at the tip comes after the other; green when the one at the tip is merged or released |

Only the two purple lines with a tip move, the jobs that run in a ring, and on the
page of an issue at work the ring of its current step. When your system asks for less motion they stand
still.

For the card you point at, more lines show: the milestone it comes after, and a
change across projects. The lines of that card are darker.

On a phone a merge request without an agent says in words whose it is, such as
*of #281*. Its line shows when you open it or its issue.

## Move around

| To | With a mouse or trackpad | With the keyboard | On a phone |
|---|---|---|---|
| Zoom | scroll, or pinch | `+` and `-` | pinch |
| Move | drag, or scroll sideways | arrow keys go to the next card | drag |
| Go into a card | click it | `Enter` | tap it |
| Open its page | click it again, or *Open* | `+` or `Enter` again | tap it again, or *Open* |
| Go one level out | click beside it | `Esc` | tap beside it |
| See everything | *Whole map* | `0` | *Whole map* |

The closer you get, the more a card shows: its outline, its title, its state, its
facts, for an agent also its last sign of progress, and at full size its links,
its cost and the cards it is connected to. The letters keep their size, so
zooming in gives you more to read, not bigger text. A state without room for
its whole word is only its sign. A tile keeps its number or its name as long as
it shows.

What is too small to hit is not a button: a click there opens the milestone
around it. Open the milestone, and you can click its merged issues too. A
milestone with much in it can be higher than the window, on a phone most are:
drag to see the rest. *Find* and the list reach every card at any time.

The address names the card in view. Copy it to send someone to the same card.
When that card is gone, the link opens the card around it.

Cards keep their places where they can, also when you come back in the same
browser. New cards take a free place. An issue that starts, or is merged, stays
where it is and changes its colour. Four things can shift cards:

- In a milestone with more than 12 issues a merged one becomes a line, and the
  next one a tile.
- An issue that is added or gets another place in the order moves the others,
  and they slide there.
- A milestone that gets higher or lower, for example with a new issue, moves what
  is below it.
- When you open the page, the map closes gaps, puts the issues in the order of
  the plan and chooses anew how many milestones stand side by side, so that it
  fills the window.

While you look at one issue, or write in the panel, everything in its milestone stays where it is and
only words and colours change. The new places come when you leave it. A
milestone that grows while you look at it gets longer, and the map does not
move: drag to see the rest, or click the milestone again to fit it. A click also
brings back a card you dragged away, before the next one opens its page. When the
card you look at goes and nothing else is in the window, the map moves to the
card it belonged to. While you look at no card, a map that grows is fitted to
the window again.

## Read a card as a page

A card grows until it fills the window, or is as wide as one reads. There it
stops. Scroll or pinch once more, click it, or click *Open*, and it opens as a
page over the map. One quick zoom from far away does not open a page.

*Back to the map*, `Esc`, your browser's Back and a pinch bring you back to
where you were on the map. From one page you can go on to another, and then each
of them takes you back one page.

| Card | Its page |
|---|---|
| Milestone | *At work now*, *Comes after that* and *Already done*, with what each issue is for or what it changed, its version and its cost |
| Loose issues | *At work now* and *Comes after that* |
| Issue | its five steps: Write, Review, CI, Merge and Release |
| Agent, merge request or pipeline of an issue | the page of that issue |
| Release | the page of its milestone |
| Plan | its open questions and its drafts |

A project and the other agents have no page here.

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

## Act on the map

The panel is where you act. On a wide window it stands on the right, and the
card in view moves into the room beside it. The other cards keep their places
around it. On a narrower window the panel slides over the map, and on a phone it
fills the screen.

It opens when you

- click a card that needs you or the orange button in it, or press `Enter` on
  either; each button opens the panel at its own question. On the card in view a
  click opens its page, which has the same buttons,
- click *N need you* in the bar,
- press `T` or click *Talk*, the speech bubble in the bar, for the card in view,
- click the speech bubble on a card, or *Talk* on a row of the list.

A card shows its own speech bubble once it has room for it. On a phone a
milestone has none: use the one in the bar.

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
| A plan, or its planner | the planner |
| A project, the whole map, any other agent | nobody |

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
- **Find** (`/`) searches the cards by title and number.
- **List** shows the same cards as a nested list, for a screen reader or when
  you like lists better. The panel opens there too.

With large text the bar may be wider than its place. A shade at its end shows
that there are more buttons: scroll it sideways, or press `Tab`.

## What is not on it

You see only the projects you may see. The command an agent runs shows only if
you may read [transcripts](desk.md#who-sees-what).

Finished milestones, research and costs have their own pages. The logs of CI jobs
are on GitLab. Pipelines that belong to no
issue and no release of a milestone are not on the map.

## Next

- [The Desk](desk.md): every other page.
- [Steer from the Desk](steer-from-the-desk.md): the same on the pages, and more.
- [When you are needed](when-you-are-needed.md): what makes a card orange.
