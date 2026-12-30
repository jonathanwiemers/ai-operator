# The live map

The live map shows everything that runs right now, across all your projects,
on one page. You zoom in to see more. Open *Map* in the rail, or go to `/map`.

The map shows and links. To answer, chat or pause, open the page behind a
card with *Open page*; see [Steer from the Desk](steer-from-the-desk.md).

![The live map: a project, its running milestone with its issues, and an agent, a merge request and a pipeline beside it](../assets/screenshots/map.webp)

## Read the map

The [milestones](../concepts/glossary.md#milestone) that run are the big
sheets. Their project stands above them, what runs on them stands beside them,
on a phone below them. Projects without work are small and stand at the bottom.

Each kind of card has its own form:

| Form | What it is |
|---|---|
| Small pill | a project |
| Sheet with a bar | a milestone; the bar has a piece for each issue, in the colour of its state |
| Card with a coloured edge | an issue in work: its stage, what happens now, and for how long |
| Small ticket | an issue that waits |
| Line with a check | a merged issue and its merge request |
| Diamond on a track | a release: green once it is out; a purple outline for the next one, a grey one for those after it. With room it says its version, or the issue it comes after |
| Small tile | a merge request and its pipeline |
| Circle with two arcs that turn | an agent at work |
| Small circle | a pipeline |
| Dashed sheet | a plan that is no milestone yet |

A circle goes when its run ends. The arcs only say that the agent works: nobody
knows how long it will take.

In a milestone the issues in work are on the left, the merged ones below them,
and those that wait on the right. The releases are at the bottom. When nothing
is in work, the next issue takes the large place.

The colour is the state, and each state is also a word or an icon. Both are
the same as [everywhere on the Desk](desk.md#what-each-project-is-doing).

| Colour | Meaning |
|---|---|
| Purple | works or runs, also when it is *Slow* |
| Green | done |
| Red | failed or overdue |
| Grey or white | waits, is paused, held, skipped or not started, or has nothing to do |
| Orange | needs you: the card with the question, and its project |

A small orange dot at the corner of a milestone marks something in it that
needs you.

The lines say how cards belong together:

| Line | Meaning |
|---|---|
| Thick | the project owns the milestone; dashed: the plan |
| Dotted, purple | the agent works on it, or the pipeline tests it |
| Solid | the merge request belongs to the issue |
| Thin, with a tip | waits for that issue, comes after that milestone, or belongs to a change across projects |

A line starts at a small dot. Lines with a tip show inside a milestone you
zoomed into, and for the card you point at. The lines of that card are
darker.

## Move around

| To | With a mouse or trackpad | With the keyboard | On a phone |
|---|---|---|---|
| Zoom | scroll, or pinch | `+` and `-` | pinch |
| Move | drag, or scroll sideways | arrow keys go to the next card | drag |
| Go into a card | click it | `Enter` | tap it |
| Go one level out | click beside it | `Esc` | tap beside it |
| See everything | *Whole map* | `0` | *Whole map* |

The closer you get, the more a card shows: its icon, its title, its state, its
facts, for an agent also its last sign of progress, and at full size its links,
its cost and the cards it is connected to. The letters keep their size, so
zooming in gives you more to read, not bigger text. Far away a card is only a
soft colour.

What is too small to hit is not a button: a click there opens the milestone
around it. Open the milestone, and you can click its merged issues too. A
milestone with much in it can be higher than the window, on a phone most are:
drag to see the rest. *Find* and the list reach every card at any time.

The address names the card in view. Copy it to send someone to the same card.
When that card is gone, the link opens the card around it.

Cards keep their places where they can, also when you come back in the same
browser. New cards take a free place. An issue that starts, or is merged, slides
to its new place in the milestone. Two things can shift other cards:

- A milestone that gets higher or lower, for example after a merge, moves what
  is below it.
- When you open the page, the map closes gaps and chooses anew how many
  milestones stand side by side, so that it fills the window.

While you look at one issue, everything in its milestone stays where it is and
only words and colours change. The new places come when you leave it. A
milestone that grows while you look at it gets longer, and the map does not
move: drag to see the rest, or click the milestone again to fit it. When the
card you look at goes and nothing else is in the window, the map moves to the
card it belonged to. While you look at no card, a map that grows is fitted to
the window again.

## Use the bar on top

- **Health** says *Healthy*, or the first thing that is wrong: no sign of the
  operator, a project that does not sync, or a limit of GitLab or an
  [engine](../concepts/glossary.md#engine). Click it for the reasons, the
  version, the newest release and each engine's usage.
- **N need you** takes you to the cards that wait for you, one after another.
- **Find** (`/`) searches the cards by title and number.
- **List** shows the same cards as a nested list, for a screen reader or when
  you like lists better.

## What is not on it

You see only the projects you may see. The command an agent runs shows only if
you may read [transcripts](desk.md#who-sees-what).

Finished milestones, research and costs have their own pages. A pipeline is
one circle; its single jobs are on GitLab.

## Next

- [The Desk](desk.md): every other page.
- [Steer from the Desk](steer-from-the-desk.md): answer, chat and pause.
- [When you are needed](when-you-are-needed.md): what makes a card orange.
