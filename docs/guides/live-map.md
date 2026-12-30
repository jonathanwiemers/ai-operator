# The live map

The live map shows everything that runs right now, across all your projects,
on one page. You zoom in to see more. Open *Map* in the rail, or go to `/map`.

The map shows and links. To answer, chat or pause, open the page behind a
card with *Open page*; see [Steer from the Desk](steer-from-the-desk.md).

![The live map: a project, its running milestone with its issues, and an agent, a merge request and a pipeline beside it](../assets/screenshots/map.webp)

## Read the map

The [milestones](../concepts/glossary.md#milestone) that run are the big
cards, with their issues and releases in them. Their project stands above
them. Projects without work are small.

- **A circle runs now**: an agent or a pipeline. It goes when it ends.
- **A rectangle stays**: a project, a milestone, an issue, a release, a merge
  request or a plan. A plan that is no milestone yet has a dashed edge.

The colour is the state. Each state is also a word or an icon.

| Colour | Meaning |
|---|---|
| Purple | runs |
| Green | done |
| Red | failed, slow or overdue |
| Grey or white | waits, or has nothing to do |
| Orange | needs you |

A small orange dot marks a card with something in it that needs you.

The lines say how cards belong together:

| Line | Meaning |
|---|---|
| Thick | the project owns the milestone; dashed: the plan |
| Dotted, purple | the agent works on it, or the pipeline tests it |
| Solid | the merge request belongs to the issue |
| Thin, with a tip | waits for that issue, comes after that milestone, or belongs to a change across projects |

Thin lines show inside a milestone you zoomed into, and for the card you point
at.

## Move around

| To | With a mouse or trackpad | With the keyboard | On a phone |
|---|---|---|---|
| Zoom | scroll, or pinch | `+` and `-` | pinch |
| Move | drag, or scroll sideways | arrow keys go to the next card | drag |
| Go into a card | click it | `Enter` | tap it |
| Go one level out | click beside it | `Esc` | tap beside it |
| See everything | *Whole map* | `0` | *Whole map* |

The closer you get, the more a card shows: its icon, its title, its state, its
facts, and at full size its links, its cost and the cards it is connected to.

The address names the card in view. Copy it to send someone to the same card.
When that card is gone, the link opens the card around it.

Cards keep their places, also when you come back in the same browser. New
cards take a free place. The card you look at stays in the window, even when
its place on the map changes. When it goes and nothing else is in the window,
the map moves to the card it belonged to.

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
