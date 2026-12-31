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
| Does it run now? | it is round | agents and pipelines |
| Is it there yet? | its edge is dashed if not | plans |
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

Where it stands:

- A card too small for text is its seal alone. An agent and a pipeline are round
  cards, so they are their own seal.
- A tile of a project has the folder's tab, and one of a release or a merge
  request has the seal at its left. An issue's tile is the plain one.
- A milestone has it before its title, on a phone before its number below the title,
  and a card close up at its top left.
- It stands before a card's name in the buttons that lead to a card, in *Find*,
  in the list and in the panel, at 16 px. The outline has to be enough there.

A new kind gets an outline of its own only when none of these fits. Round is for
what runs now, dashed for what does not exist yet. Planned: a draft of a plan is
a dashed pennant, a requirement a dashed square.

### The ring

A pipeline whose jobs are stored is a ring with a part per job, at every size
(`MapRing.vue`). It is a pipeline's own edge then, and a release has it close up.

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
| ring | Waiting, Planned | grey | it comes after something, or waits for its turn |
| bars | Paused, Held | grey | somebody or something stopped it |
| check | Merged, Released, Done | pale green | it is finished |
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
  edge in the colour of its state and a light tint of it, so no card is white.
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
| dashed, purple, moving, with an arrow head | then, and it began | what comes before and the issue at work |
| thin, purple, with an arrow head | then, and it is on its way | an issue and the release that runs after it |
| dotted, purple, moving, with an arrow head | works on this now | an agent and its issue |
| dotted, purple | checks this now | a merge request and its pipeline |
| thin, with a dot at its end | belongs to | an issue, or the agent at work on it, and its merge request |
| thin, with a dot at both ends | together with | merge requests in two projects |
| thick | owns | a project and its milestone at work |
| thin, without an end | owns | a project and a milestone that waits |
| dashed | will own | a project and a plan; orange when it needs you |

- An arrow head on a line that stands still always means order. The one of an
  agent points at what it works on.
- Two lines move, and no others. In a ring the parts of the jobs that run go in and
  out a little, which keeps their colour and their gaps. On a page the ring of the
  step at work moves too.
- A line takes the gaps between the cards and never runs behind one it does not
  belong to.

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

## Pages

- The band on top is filled with the colour of the state, and stays while one
  scrolls. The page below it is paper.
- What one reads is at most 800 px wide. Facts stand beside it from 1060 px of
  free width, else below.
- An issue is one track of five steps: a green circle with a check is behind it,
  the filled one is where it is, a dashed one is still to come.
- In a milestone what is at work is filled, what comes next is dashed, what is
  done is a plain card.
- A fact that is not stored is left out. Only a step says *Not known*, since its
  place in the track would else say that nothing happened.

## Shape and space

- Tiles have corners of 6 px, milestones, plans and cards close up 8 px. Only
  what runs now is round.
- There are no shadows.
- What takes a click is at least 24 px wide and high.
- Marks are Lucide icons, as on the rest of the Desk. The outlines are drawn on
  the same grid of 24 units.

## Next

- [Web UI development](web-ui.md#live-map): the components and their checks.
- [The spec](../specs/desk-live-map.spec.md#the-design-system): what was decided
  and why.
