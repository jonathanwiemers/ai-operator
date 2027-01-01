# A project's own map

Every project on the [live map](live-map.md) opens into a map of its own: what
runs in it at the top, and all its finished
[milestones](../concepts/glossary.md#milestone) below, by month. This page shows
how to get there and back, and how to read what was done.

## For example, what was done in October

1. Open *Map*. The card of *shop* says *118 done*: it has finished 118
   milestones.
2. Click the card, then click it again. The map of *shop* opens. At the top is
   what runs, below it the newest month, *November 2026 · 14 done*, with a line for
   each milestone.
3. Click *October 2026 · 9 done*. Its nine lines show.
4. Click one of them. Its page opens, with what was merged and what was learned.
5. Press `Esc` to get back to the line, and go on pressing it to get back to the
   whole map.

## Get in and out

| To | With a mouse or trackpad | With the keyboard | On a phone |
|---|---|---|---|
| Open a project's map | zoom in until its card stops growing, then scroll or pinch once more; or click the card in view; or *Open* on it | `+` or `Enter` on the card in view | pinch once more, or tap the card in view |
| See all of it from the top | *Whole map* | `0` | *Whole map* |
| Go back to the whole map | zoom out until it stops, then once more; or *Back to the map* | `Esc` with all of the project's map in view | pinch until it stops, then once more; or the arrow in the bar |

One quick zoom from far away does not open it: it ends at the project's card. Your
browser's Back leads out too. You come back to the whole map as you left it.

The address is `/map?in=`, then the project, such as `/map?in=team-a/shop`. Copy it to
send someone there. If you may not see the project, or there is none of that name, the
whole map opens.

## What is on it

At the top are the same cards as on the whole map, with the same
[forms, colours and lines](live-map.md#read-the-map), and they stay live. When
nothing runs, a line says so and the finished milestones come first.

The bar on top works as on the whole map. *N need you* still counts all your
projects, and leads to the whole map when the next card is in another one.

This map keeps its places apart from those of the whole map. What you open here
moves nothing there.

## Read the finished milestones

Each month is one line, the newest first. A milestone counts for the month in which
it was done, in your browser's time zone. Those without a known date come last, under
*Without a date*.

- The newest month is open. Click an older one, or press `Enter` on it, and it opens in
  place. The older month you had open closes.
- Click it again, or press `Esc` on it, and it closes.
- The line you clicked stays where it is on the screen.

The line of a milestone has its number, its title, how many issues were merged, its
last version and when it was done. In a narrow window the version goes first, then the
issues, then the time. In a wide window two lines stand side by side.

A milestone that ends while you look gets a line above the newest month, and nothing
in view moves. If nothing else is in the window, the map goes to the project's card, but
not while you write. When you come back later, the milestone stands in its month. Only when more than
four end meanwhile are all of them put in their month at once.

*Find* (`/`) searches the finished milestones of this project too, by number and title,
and opens the month of the one you pick. *List* has the months and their milestones
below what runs.

A link to a milestone stays good after it is finished: it then opens on its
project's map.

## Read a finished milestone

Click a line to open its page over the map. It has

- **Merged issues** with their merge request, version, when they were merged and their
  cost, the newest first. Click *Show older* for more than 10. An issue leads to
  its page on the Desk.
- **Not merged**: issues that were skipped or closed, if there are any.
- **Retrospective** and **Leftovers**, the
  [follow-ups](../concepts/glossary.md#retrospective) with what came of each.
- beside them, when it was done, how long it took, its cost and its releases.

What nobody recorded is left out. Nothing can be changed here. To make a milestone out of
the leftovers, click *The page of the milestone* and see
[Retrospective](desk.md#retrospective).

With a month or a finished milestone in view, the
[panel](live-map.md#act-on-the-map) writes to a new plan in the project.

## When some are missing

| The map says | Why |
|---|---|
| *Nothing is here yet.* | Nothing runs, and no milestone is finished. |
| *The past did not load.* | The request failed, or the research database stopped answering while you looked. What was there stays. Click *Try again*. A link to a finished milestone then leads to it, unless you have gone on. |
| *Older finished milestones are missing: they need the history database.* | The [research database](../../charts/ai-operator/README.md#research) is off or does not answer. Only milestones whose tasks still exist show. |
| *Even older ones are only on the Desk.* | The map has the newest 2000. *All finished milestones* leads to the project's [History](desk.md#a-project) tab, which has up to 200. |

## Next

- [The live map](live-map.md): the cards, the colours and how to move around.
- [Plan on the live map](plan-on-the-live-map.md): what comes after the last
  milestone.
- [The Desk](desk.md#done-milestones): finished milestones on the other pages.
