# The live map's design system

How the map at `/map` shows each type of data. Read it before you add a kind of
card, a state, a line or a value. How the map is built is in
[Web UI development](web-ui.md#live-map), what it is for in
[its spec](../specs/desk-live-map.spec.md), and what a user reads about it in
[The live map](../guides/live-map.md).

## One job for each sign

Every question one has about a card has one sign, and every sign answers one
question.

| Question | Sign | Where |
| --- | --- | --- |
| What is it? | its outline | [Seals](#seals) |
| How does it stand? | its colour, always with a mark or a word | [States](#states) |
| Does it run now? | it is round, or a ring goes out from its sign | agents and pipelines, issues at work |
| How far is it? | its steps, from left to right | [The large card](#the-large-card) |
| Has it begun? | its edge is dashed if not | plans, their drafts and requirements, and issues that wait |
| What did the last change do to it? | a plus with *New*, a pencil with *Changed* | [Drafts](#drafts) |
| How do two belong together? | the end of the line between them | [Lines](#lines) |
| Can I copy it? | it is in the monospace font | [Values](#values) |
| How much can I read? | its width on the screen | [Depth](#depth) |

When two cards differ in something and none of these says so, a sign is missing.
When a sign says two things, it is wrong.

## Seals

A seal is the smallest picture of a card: its outline is the kind, its colour and
mark are the state. `MapSeal.vue` draws it.

![The nine outlines in six states: a folder, a pennant, a square, a diamond, an arrow plate, a disc, a ring, a dashed page and two squares](../assets/live-map-seals.svg)

| Kind | Outline | Why |
| --- | --- | --- |
| Project | folder | it holds everything else |
| Milestone | pennant | the flag it has in GitLab |
| Issue | square | the most common card is the plainest |
| Release | diamond | it was one before |
| Merge request | arrow plate | it goes into the default branch |
| Agent | disc | it runs now and does the work |
| Pipeline | ring | it runs now and checks the work |
| Plan | dashed page | it is not there yet |
| Loose issues | two squares | a pile without an end |
| Month | calendar page | it holds what was done in it |

Where it stands:

- A card too small for text is its seal alone. An agent and a pipeline are round
  cards, so they are their own seal.
- A tile of a project has the folder's tab, and one of a release or a merge
  request has the seal at its left. An issue's tile is the plain one, and its large
  card has the mark of its state in the header.
- A milestone has it before its title, on a phone before its number below the title,
  and a card close up at its top left.
- A finished milestone keeps the pennant, green with a check. On its line only the check
  shows, since every line there is a milestone.
- It stands before a card's name in the buttons that lead to a card, in *Find*,
  in the list and in the panel, at 16 px. The outline has to be enough there.

A new kind gets an outline of its own only when none of these fits. Round is for
what runs now, dashed for what has not begun. So a draft of a plan is the pennant of
a milestone with a dashed edge, and a requirement the square of an issue with one.
Both get a solid edge once the draft's milestone is created.

### The ring

Stored CI jobs are a ring with a part per job (`MapRing.vue`). It is the sign of an
issue in CI on its large card, a pipeline's own edge at every size, and a release has
it close up.

- **It fills like progress**: clockwise from the top passed, may fail, failed,
  running, waiting, did not run. The list of the jobs has the failed ones first.
- **At most 30 parts.** More jobs share these out by state, and each state that
  occurs has at least one. The counts in words are those of all jobs.
- **The ground stands between two parts.** Green, purple, red and grey cannot all
  have 3:1 against each other, so each part has it against the paper or the
  canvas, and a gap tells it from the next one.
- **Shape tells the greys apart**: a job that failed and may is solid, one that waits
  an outline, one that did not run a thin line.
- *9 of 12* stands inside where it fits whole. The name of the card and its row in
  the list say every state in words.

## States

Colour means state and nothing else. In the order of urgency:

| Mark | Words | Tile | When |
| --- | --- | --- | --- |
| hand | Needs you | solid orange | an item in the Inbox is about it |
| exclamation mark | Failed, Overdue | solid red | nothing goes on until somebody looks |
| dot | Working, Running | solid purple | a run or a pipeline is in progress |
| hourglass | Slow | solid purple | one command for more than 10 minutes |
| ring | Waiting, Planned | grey, an issue as paper with a dashed edge | it comes after something, waits for its turn, or is a draft that is no milestone yet |
| bars | Paused, Held | as waiting | somebody or something stopped it |
| check | Merged, Released, Done, Created | pale green | it is finished |
| cross | Closed, Skipped, Not needed | grey | it is finished without a result; a CI job that failed and *may fail* |
| dash | Idle | outline only | nothing to do; a CI job that *did not run* |

- **Solid means live**: it runs, is stuck or waits for you. What is pale can be
  left alone.
- **A colour never stands alone.** Without room for the word the mark stays. Two
  forms say it themselves: an idle project in a single row is an outline without a
  fill, and an agent at work is a purple disc with a robot or its role. In any
  other state both have the mark.
- **A solid colour fills tiles, not what one reads.** Milestones, merge requests
  and plans are paper at every size, and so is every card close up. Paper has an
  edge in the colour of its state and a light tint of it, so no card is white. A
  large card is paper too, with that colour in its header and in the sign of its
  step.
- **One orange.** As a word on paper it is `--map-needs-fg`, which has the
  contrast text needs. The amber badge of the other pages is not used on a card.
- **Red is for what stops the pipeline.** A CI job that may fail and did is grey, and
  is never counted as failed.
- **The words are those of the other pages** (`workState.ts`): projects, issues
  and agents are *Working*, milestones and releases *Running*. A pipeline is
  *CI* everywhere, and its result on a merge request a short sentence: *CI runs*,
  *CI passed*, *CI failed*.

`stateLook` in `web/src/map/face.ts` gives each mark five colours, and
everything that is drawn takes them from there:

| Variable | What for |
| --- | --- |
| `--fill` | the area of a tile and of a seal |
| `--ink` | text and marks on that area |
| `--edge` | the edge of paper |
| `--word` | the state's word and mark on paper |
| `--paper` | the tint of paper |

Text has 4.5:1 and marks, seals and lines 3:1 on the canvas, on paper and on a
button at rest, in light and dark. `web/test/contrast.test.mjs` reads the table
and checks these pairs. A seal is hidden from screen readers, so the button or the
row it stands in says the state in words (`stateName`).

## Lines

The end of a line says how two cards belong together, so it reads without the
colour.

| Line | Says | Between |
| --- | --- | --- |
| thin, with an arrow head | then | an issue, a release or a milestone and the one after it; green once the one at the tip is done |
| dashed, purple, moving, with an arrow head | then, and it began | what comes before and an issue that began while its milestone keeps its places. Once it has its large card there is no such line |
| thin, purple, with an arrow head | then, and it is on its way | an issue and the release that runs after it |
| dotted, purple, with an arrow head | works on this now | an agent and the milestone or the issue it works on, when that is no large card |
| dotted, purple | checks this now | a merge request and its pipeline |
| thin, with a dot at its end | belongs to | an issue, or the agent at work on it, and its merge request |
| thin, with a dot at both ends | together with | merge requests in two projects |
| thick | owns | a project and its milestone at work |
| thin, without an end | owns | a project and a milestone that waits |
| dashed | will own | a project and a plan; orange when it needs you |

- An arrow head on a line that stands still always means order. The one of an
  agent points at what it works on.
- An issue that waits has an arrow from each waiting one right before it, and from a
  large card when that is the only open issue it waits for. Merged lines have none. What is not drawn is said
  in words, as *After #281*.
- A line takes the gaps between the cards and never runs behind one it does not
  belong to.

## Movement

What runs now moves, and nothing else: not what is stuck, waits or needs its owner.
CSS alone moves it, on the map by a transform, the opacity or the offset of the dashes
and on a page by a shadow. With reduced motion nothing moves.

| What | How |
| --- | --- |
| The sign of an issue at work | a ring goes out from it |
| The same in CI | the parts of the jobs that run go in and out a little, which keeps their colour and their gaps |
| The part of a milestone's bar that runs | gets paler and back |
| The dashed line into an issue that just began | its dashes go on |
| On a page, the ring of the step at work | gets wider and back |

An agent, a pipeline's ring and the dotted lines stand still: far away the bar and the
signs already say that something runs, and more would only flicker.

## Values

- **The monospace font is for what one copies**: numbers of issues, milestones
  and merge requests, versions, commands, paths and job names. What one reads is
  in the page's font: times, counts, costs.
- All figures have the same width, so a time that counts does not move the text
  beside it.
- A number has its noun: *5 of 9 merged*, *4 open*, *9 of 12 jobs passed*. Only
  inside a ring it has none.
- Labels are grey and values are ink. Only a state has a colour.

## Depth

The width of a card on the screen decides what it says (`stepOf` in
`camera.ts`). What came in stays at every closer step:

1. what it is and how it stands: the seal,
2. which one: its number,
3. its name, then what happens now or what it waits for,
4. how long, and what happened before,
5. facts, and ways to other cards,
6. a page over the map (`MapPage.vue`), with all of it.

Text is not scaled with the zoom. In a tile the name takes the largest of the
map's sizes at which all of it fits, and the note the lines still free
(`tileText` in `face.ts`). Beyond that, more room means that a card says more.
A card stops growing at the size one flies to, since it has no more to say there.

## The large card

An issue at work is one card with all that works on it (`MapWork.vue`, its words in
`workCard.ts`): its agent, its merge request and its pipeline are no cards then.

- **The same five steps** in the same order on every card: a green ring with a check is
  behind it, the filled one is where it is, an empty one is still to come. *?* stands
  for one nobody knows anything about. A step that is known not to come is left out.
- **One sentence** says what happens now and for how long, beside the sign of the step.
- **Below it at most a few facts**, those of the step it is at. In a card from 44 lines
  of text wide the goal and the acceptance points stand beside them.
- **The card one reads has the last four lines of its agent's transcript**, for who may
  see it, below a line that says what they are. Each is cut to one row, and their room is the
  same with fewer lines, so no card moves or grows when one comes. They are plain text
  and no live region.
- **It gives up in one order** when it gets smaller: the acceptance points, the goal,
  the lines of the transcript, the facts, the names of the steps, the sentence. Its number, its state and its steps
  stay (`workShows`).
- **Below 12.5 lines wide or 4.7 high it is no card any more.** The milestone then names up to
  three issues at work, those that need their owner first, and how many more there are
  (`namedOf`).
- **It acts nowhere.** Its orange buttons open the panel.

In a milestone the merged issues are lines above the large cards, one line for all from 7 on,
and those that wait are tiles below. So a milestone gets lower as its issues are done.

## Drafts

A plan is a dashed sheet with its drafts in it, side by side in the order in which their
milestones are created (`MapDraft.vue`). The plan's own text stands above them. Where that
is one row, as on a phone, the row has the seal, the name and the buttons. The buttons are
left out where they do not fit whole (`bandHolds`): the drafts would cover the rest.

- **A requirement is a row on its draft**, with its seal, its number and its first
  sentence. A card of its own would be too small to read next to fifty others, and has
  nothing to add. It still has an address, which leads to its draft.
- **Rows that do not fit are counted**: *and 3 more*.
- **What changed has a sign and a word, never a colour** (`MapChange.vue`): the colours are
  for states. A narrow card shows the change in place of its state, which its dashed edge
  says too. What left the draft is named in one line, *Removed: R4 …*.
- **After an undo there are no marks**: nothing is new then.
- **It acts nowhere.** *Keep*, *Undo*, *Redo*, *Remove* and *Create* stand on the page of
  the plan, the first four in the panel too.

## The shelf

What a project has finished stands on its own map, below what runs (`MapMonth.vue`,
`MapPast.vue`). It is a list one reads, so it is quieter than any card that runs.

- **A month is a line of paper** with its name and a count, *November 2026 · 14 done*. An
  older one has the arrow of a fold. All in it is done, so its paper has the light tint of
  done, and the count says the word.
- **A finished milestone is a line like a merged issue**, filled with the green of done, with a
  check.
- **It gives up in one order**: its version, its merged issues, when it was done. Its number
  and its title stay, and a title too long ends in an ellipsis.
- **The lines do not grow.** They have the height of their text, and more of them show in a
  higher window.
- **The whole map has only the number**, *118 done*, in the colour of the text beside it: it is a
  count and no state. It goes before the project's state or what needs its owner does.

## Pages

- The band on top is filled with the colour of the state, and stays while one
  scrolls. The page below it is paper.
- What one reads is at most 800 px wide. Facts stand beside it from 1060 px of
  free width, else below.
- An issue is one track of its five steps, as on its large card: a green circle with
  a check is behind it,
  the filled one is where it is, a dashed one is still to come.
- The transcript of a run stands in the step the issue is at, in the page's own scroller,
  the newest line last. When the run ends it stays in that step and says so.
- In a milestone what is at work is filled, what comes next is dashed, what is
  done is a plain card. A finished milestone's page has plain cards only.
- A fact that is not stored is left out. Only a step says *Not known*, since its
  place in the track would else say that nothing happened.

## Shape and space

- Tiles have corners of 6 px, milestones, plans, large cards and cards close up 8 px.
  Only what runs now is round.
- There are no shadows.
- What takes a click is at least 24 px wide and high.
- Marks are Lucide icons, as on the rest of the Desk. The outlines are drawn on
  the same grid of 24 units.

## Next

- [Web UI development](web-ui.md#live-map): the components and their checks.
- [The spec](../specs/desk-live-map.spec.md#the-design-system): what was decided
  and why.
