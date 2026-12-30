# The live map

The live map shows everything that runs right now, across all your projects,
on one page. You zoom in to see more. Open *Map* in the rail, or go to `/map`.

You also [act on it](#act-on-the-map): answer what needs you, and write to the
[pilot](../concepts/glossary.md#pilot) or agent that works on a card. For
everything else a card leads to its page with *Open page*.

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
| Line with a check | a merged issue and its merge request. While the lines are too small to read, one note stands for all of them, such as *7 merged*, with their numbers if they fit |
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
zooming in gives you more to read, not bigger text. A state without room for
its whole word is only its sign. Far away a card is only a soft colour and a
sign.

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

## Act on the map

The panel is where you act. On a wide window it stands on the right, and the
card in view moves into the room beside it. The other cards keep their places
around it. On a narrower window the panel slides over the map, and on a phone it
fills the screen.

It opens when you

- click a card that needs you or the orange button in it, or press `Enter` on
  either; each button opens the panel at its own question,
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

Finished milestones, research and costs have their own pages. A pipeline is
one circle; its single jobs are on GitLab.

## Next

- [The Desk](desk.md): every other page.
- [Steer from the Desk](steer-from-the-desk.md): the same on the pages, and more.
- [When you are needed](when-you-are-needed.md): what makes a card orange.
