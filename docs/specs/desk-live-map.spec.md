# Desk: a live map you zoom into

Status: release 1, the read-only map, is released (2026.12.96). Release 2, the
map you can act on, was approved by the owner on 2026-12-30, parts A to C, and
so was the [new look](#the-look), a release of its own before part A. The look
is released (2026.12.99). The [combined look](#the-combined-look), approved the
same day, follows part A. Of the [living map](#the-living-map) the steps L1 to L4
are merged, and [a project's own map](#l5-a-projects-own-map) (L5) is in review.
Where all of it leads is in [The map of everything](#the-map-of-everything).

## Problem

- What runs right now is spread over many pages. The Overview has a card per
  project, the milestone page has its issues, the task page has the run, and
  the merge request and its pipeline are on GitLab. To follow one milestone
  you change pages all day.
- No page shows how things hang together: which run works on which issue,
  which merge request belongs to it, what waits for what, and which plan is
  about to become a milestone.
- The Overview starts from projects. Most of them are idle. The interesting
  thing is the milestone that is being built.

A clickable prototype with made-up timing was tried on 2026-12-30 and
approved as the direction.

## Goals

1. One page shows everything that runs, across all projects, and it moves by
   itself: an agent that starts appears, one that ends goes.
2. Zooming in is the navigation. A card shows more the bigger it gets, from a
   coloured block to its full facts.
3. The lines between cards say how they belong together.
4. What needs an owner stands out at every zoom level and is one click away.
5. The operator's version and health are always in sight.

## Non-goals of release 1

- Acting on the map: answering, chatting, steering, planning, pausing,
  retrying. Every card links to the page where that works today.
- Replacing the Overview. It stays at `/` until release 2.
- Single CI jobs and their runners. The map shows a pipeline as one circle,
  since the operator stores no jobs. See [Release 2](#release-2-the-map-you-can-act-on).
- Cluster nodes and the operator's own pod. The Desk may not read them.
- Finished milestones, research, jobs, lessons, metrics and costs. They keep
  their pages, which suit long lists better. Since [L5](#l5-a-projects-own-map)
  finished milestones are on their project's own map, and still not on the whole one.
- A layout each user can arrange.

## Decisions

1. **Running milestones are the first screen.** Milestones that run, are
   paused or wait for their turn are the big cards in the middle. Projects are
   smaller cards around them. A project without work is small and grey.
2. **Two shapes.** A circle is something that runs now, an agent or a
   pipeline, and it goes when it ends. A rectangle is something that stays: a
   project, a milestone, an issue, a release, a merge request, a plan. A plan
   that is not a milestone yet has a dashed edge.
3. **Four kinds of line.**

   | Line | Meaning |
   |---|---|
   | Thick | the project owns the milestone (dashed: owns the plan) |
   | Dotted, purple | the circle works on it or tests it now |
   | Solid | the merge request belongs to the issue |
   | Thin, dimmed | everything else: waits for, next in the queue, companion |

   Thin lines show only for the card under the pointer or with the focus, and
   inside a milestone you have zoomed into. On the first screen they would
   cover the rest. 
   No line runs behind a card it has nothing to do with, or over a text: lines
   take the gaps between the cards.
4. **Colour means state, and nothing else.** Purple runs, green is done, red
   failed or is stuck, grey waits, and orange is used only for what needs an
   owner. The words come from the same place as today
   (`projectState.ts`), so the map and the other pages cannot disagree. State
   is always also a word or an icon, never colour alone.
5. **The size on the screen picks the face.** Five steps: a block, a title, a
   title with its state, the facts, all details. The zoom number itself is
   never used, so a phone and a wide screen behave the same.
6. **Cards stay where they are.** A card keeps its place while the page is
   open and across reloads in the same browser. A new card takes the first
   free place; a card that goes leaves a gap until something needs it. Four
   things do move cards: a milestone that starts gets a big place; issues get
   smaller when their milestone needs another row or column; a milestone that
   gets higher or lower, for example after a merge, shifts what is below it;
   and opening the page closes gaps and chooses the number of columns anew, so
   that the map fills the window. The last two came with the look. The camera
   then follows the card in view, which stays where it is in the window. The
   map moves by itself in two cases only (opening or closing the panel is a third
   move, which the owner asks for): when the card in view is gone and
   nothing else is in the window, it goes to the card that one belonged to; and
   when no card is in view and the whole map changes its size, it is fitted
   again. A
   milestone that grows while in view gets longer, and the camera stays.
7. **The server sends the map, then only what changed** (server-sent events).
   The messages are plain, typed objects. Moving to another transport later,
   for example Connect, then changes how they travel and not what they say.
   Rejected for now: gRPC-Web or Connect, which add a code generator and a
   second API style for one page.
8. **A page of its own at `/map`**, *Map* in the rail above *Overview*, so the
   Desk is not at risk while the map is new.
9. **The map is an exception to one Desk rule**, *one vertical scroller*, and
   only the map. It does not scroll at all: the wheel and two fingers zoom,
   dragging moves. Nothing in a card scrolls either. Long text is cut and
   links to its page. The rule against shadows holds here too: a far card is a
   flat colour and a near one is paper with an edge, which is enough.
10. **A list for everyone the map does not suit.** *List* in the top bar shows
    the same cards as a nested list. It is also what a screen reader gets.

## What is on the map

Everything comes from what the Desk already watches in the cluster. Release 1
adds no GitLab call, no database table, no custom resource field and no
permission.

| Card | Shape | Source | Links to |
|---|---|---|---|
| Project | rectangle | the project and its [state](../reference/project-state.md) | project page |
| Milestone | rectangle | live milestones: running, paused, waiting | milestone page |
| Issue | rectangle in its milestone | the milestone's issues, with what they wait for | issue page |
| Release | rectangle in its milestone | release decisions | GitLab release |
| Merge request | rectangle | the issue's merge request, companions too | GitLab |
| Agent | circle | a task with a run in progress, of any kind | task page |
| Pipeline | circle | a pushed head whose pipeline is pending or running | GitLab |
| Plan | dashed rectangle | plans with a draft that is no milestone yet | plan page |
| Loose issues | rectangle in its project | the queue, when it has open issues | *Loose issues* tab |

- **Agent.** Its kind (implementer, planner, pilot, …), its step, since when,
  and *Slow* or *Overdue* as on the other pages. The running command shows
  only with the `transcript` grant.
- **Pipeline.** Green and red are no circles: they colour the merge request.
- **Needs you.** Each Inbox item marks its card orange, and the cards around
  it with a dot, so it can be found from far away. An item without a card on
  the map marks its project.
- **Closest view.** All facts of the card, its links, and the cards it is
  connected to, each a way to fly there. The cost of an issue's or an agent's
  task is loaded from the existing endpoint when the card gets that big. It is
  not in the stream.

**Top bar**, always there: version and newest release, health, *N need you*,
*Find*, *List*, and *Whole map*.

- **Health** is one word with its reasons on click: *Healthy*, or the first of
  *No sign of the operator* (every project's sync is 5 minutes late, so 15 minutes by default), *A project
  does not sync* (`Synced` is false), *GitLab limit reached*, *Usage limit
  reached* with the time it ends. The usage of each engine is there too.
- **N need you** flies to them one after another.
- **Find** (`/`) searches the cards by title and number and flies to the hit.
  ⌘K stays the search over the whole Desk and gets a *Map* entry.

## Moving around

- Scrolling up and down zooms at the pointer, with a wheel and with two
  fingers on a trackpad alike, and so does pinching. Dragging or scrolling
  sideways moves.
- A click on a card flies to it. `Esc` or a click beside it goes one level
  out. *Open page* on the card leaves the map.
- The URL holds the card in view (`/map?at=…`), so a link, a reload and the
  Back button bring you to the same card. A card that is gone opens its
  nearest parent that is still there.
- Keyboard: `Tab` goes through the visible cards in reading order, `Enter`
  goes in, `Esc` out, arrow keys to the neighbour, `+`, `-` and `0` zoom.
- With *reduce motion* the camera jumps instead of flying.
- Phone: the same map with two fingers, and the card in view in a sheet at the
  bottom, with *Open page* and the cards connected to it. The page's own zoom setting stays untouched.

## Approach

### Server

- `GET /api/v1/map/events` is an event stream with the login, limits,
  heartbeat and expiry of `GET /api/v1/events`. Both count towards the
  20 streams per user.
- First message, `map`: every card, every line and the top bar's facts. After
  that, `change`: cards and lines that are new or different, the ids of those
  that are gone, and the top bar's facts when they changed. A changed card is
  sent whole, never as a patch.
- Nothing is numbered or replayed. After a lost connection the browser gets a
  fresh `map`, and compares it with what it shows, so the page does not blink.
- `internal/ui/map.go` builds the map as a pure function of the projects,
  tasks and plans a user may see, at a given time. It reuses the functions
  behind the other pages, such as `issueRows`, `liveReleases` and `inboxOf`.
- The stream rebuilds the map from the informer cache, which is in memory,
  when the event hub reports a change the user may see. It waits 300 ms to
  join a burst, and rebuilds at most once a second. It also rebuilds with each
  heartbeat (25 seconds), for states that only time changes. It then sends the
  difference to what it sent last.
- The hub drops an event when a reader is slow. The heartbeat rebuild repairs
  that too.

```go
type MapCard struct {
	ID     string      `json:"id"`   // "team-a/shop/m12/i77", stable
	Kind   MapKind     `json:"kind"` // project, milestone, issue, …
	Parent string      `json:"parent,omitempty"`
	IID    int64       `json:"iid,omitempty"`
	Title  string      `json:"title"`
	State  MapState    `json:"state"` // running, slow, overdue, waiting, paused, failed, done, idle
	URL    string      `json:"url,omitempty"`
	Needs  []InboxItem `json:"needs,omitempty"`
	// at most one of these, by kind
	ProjectInfo *MapProjectInfo `json:"projectInfo,omitempty"`
	// MilestoneInfo, IssueInfo, ReleaseInfo, MergeInfo, AgentInfo, PlanInfo
}
type MapLink struct {
	From string      `json:"from"`
	To   string      `json:"to"`
	Kind MapLinkKind `json:"kind"` // owns, on, belongs, waitsFor, next, companion
}
```

**Access.** A card is built only for projects the user may see (`CanView`).
Plans follow the rules of the *Plans* page. The command of an agent needs
`transcript`. A line to a card the user may not see is left out. A companion
merge request in another project names that project, as the task page does.

### Web

- `views/Map.vue` is a lazy route. Under `web/src/map/`: the camera and the
  choice of a face (`camera.ts`), the places (`places.ts`), the lines
  (`lines.ts`), the words of a card (`describe.ts`) and the client's copy of
  the map (`mapStore.ts`). These are plain TypeScript without the DOM, so node
  tests cover them. One component draws every kind of card from its words, so
  the kinds look alike.
- The prototype is not taken over. It builds HTML from strings, which the Desk
  does not allow. Cards are Vue components with Nuxt UI controls, and the
  camera sets positions through the style object, which the Content Security
  Policy allows. The policy stays as it is.
- A card is drawn again only when its data or its step changes. While the
  camera moves, only positions change. Cards outside the screen are not drawn.
- `MapCanvas` is a new custom component: Nuxt UI has nothing that zooms. It
  gets its line in the [UI kit table](../contributing/web-ui.md#custom-components).
- View types come from Go through `make ts-types`.

### Files

| Area | Files |
|---|---|
| Server | new `internal/ui/map.go`, `map_events.go`; `server.go` (route), `api.go` (shared stream loop), `tygo.yaml` |
| Web | new `web/src/views/Map.vue`, `web/src/map/*`; `web/src/ui/MapCanvas.vue`, `web/src/eventStream.ts` (reconnecting, out of `live.ts`); `live.ts`, `main.ts`, `routeNames.ts`, `crumbs.ts`, `railItems.ts`, `searchItems.ts`, `client.ts`, `style.css`, `bundle-budget.json` |
| Docs | new `docs/guides/live-map.md`; `docs/guides/desk.md`, `docs/reference/desk-api.md`, `docs/contributing/web-ui.md`, `docs/contributing/design.md`, the indexes |

The chart and the cluster repository do not change.

## Risks

- **Too much to draw.** With many issues the page could stutter. The browser
  check uses a map of 400 cards, and the frame time is measured by hand on a
  laptop and a phone before the release. If it stutters, far milestones draw
  their issues as one strip.
- **Work per open tab.** Each stream rebuilds the map on its own. The build is
  measured with a benchmark (`BenchmarkMap`): 13 ms with 40 projects and
  2,400 tasks, far more than a real installation has. Should it pass 20 ms,
  the unfiltered part is built once and shared.
- **Two ways to see the same thing.** The map and the Overview overlap until
  release 2. That is the price for trying it without risk.
- **Bundle.** The route and the rail entry go into the shell: 133.9 kB, up
  from 132.8, with a cap of 144.8. The Metrics route's cap rises from 214 to
  215.7 kB, since what it shares with the map is now split into chunks of its
  own; this is reported on the merge request.
- **Zoom is not for everyone.** The list and the keyboard are part of release
  1, not a later addition.
- **Proxy buffering and expiry** are solved for the existing stream; the new
  one uses the same code.

## Test plan

- **Map build** (Go, table tests): each kind of card and line; a task of each
  type; pending, running and red pipelines; a companion merge request; a plan
  before, during and after its milestones; an Inbox item with and without a
  card; every reason of *Health*.
- **Access** (Go): a user sees only their projects, no line leaks a hidden
  one, the command needs `transcript`, plans need their grant.
- **Stream** (Go): first the whole map, then only what changed, a card that
  goes, nothing when nothing changed, a time-only change, the end at the
  session's expiry, the stream limit.
- **Web units** (node): the face for a size, zooming at the pointer, places
  that stay when cards come, go and return, lines that hide, applying changes,
  and a fresh map after a lost connection.
- **Browser** at 375, 768 and 1280 px: the route checks with axe in light and
  dark, no Content Security Policy violation, fly to a card by click and by
  keyboard, a card that appears and one that goes, a link to a card that is
  gone, the list, *N need you*. One of them joins the journey set.
- **By hand** against the live cluster before the release: a milestone from
  its plan to its release, on a laptop with a trackpad and on a phone.

## Delivery

| Release | Merge request | Status |
|---|---|---|
| 1. The read-only map | [!1255](https://gitlab.com/jo.wiemers/ai-operator/-/merge_requests/1255) | released, 2026.12.96 |
| Buttons in cards take clicks | [!1258](https://gitlab.com/jo.wiemers/ai-operator/-/merge_requests/1258) | released, 2026.12.98 |
| 2.0 The look | [!1260](https://gitlab.com/jo.wiemers/ai-operator/-/merge_requests/1260) | released, 2026.12.99 |
| Rings and cards keep their size in a zoom | [!1261](https://gitlab.com/jo.wiemers/ai-operator/-/merge_requests/1261) | released, 2026.12.101 |
| 2A. Act on the map | [!1262](https://gitlab.com/jo.wiemers/ai-operator/-/merge_requests/1262) | released, 2026.12.102 |
| 2A1. The combined look | [!1263](https://gitlab.com/jo.wiemers/ai-operator/-/merge_requests/1263) | released, 2026.12.103 |
| 2A1b. Text that uses the tile's room | [!1264](https://gitlab.com/jo.wiemers/ai-operator/-/merge_requests/1264) | released, 2026.12.105 |
| 2A1c. The design system | [!1270](https://gitlab.com/jo.wiemers/ai-operator/-/merge_requests/1270) | released, 2026.12.106 |
| 2A2a. The stored facts for the cards | [!1273](https://gitlab.com/jo.wiemers/ai-operator/-/merge_requests/1273) | released, 2026.12.107 |
| L1. [Pages at the end of the zoom](#l1-pages-at-the-end-of-the-zoom), with what 2A2b was to show | [!1274](https://gitlab.com/jo.wiemers/ai-operator/-/merge_requests/1274) | merged |
| L3. [CI jobs](#l3-ci-jobs), in place of 2C | milestone "Desk: the live map shows every CI job": the operator records them ([#1285](https://gitlab.com/jo.wiemers/ai-operator/-/issues/1285)), the map shows them ([!1276](https://gitlab.com/jo.wiemers/ai-operator/-/merge_requests/1276)) | merged |
| L2. [The large card](#l2-the-large-card) | milestone "Desk: an issue at work is one large card on the live map" ([#1287](https://gitlab.com/jo.wiemers/ai-operator/-/issues/1287), [!1277](https://gitlab.com/jo.wiemers/ai-operator/-/merge_requests/1277)) | merged |
| L4. Plan on the map, live transcript, in place of 2B | milestone "Desk: plan on the live map and watch an agent work": the live transcript ([#1289](https://gitlab.com/jo.wiemers/ai-operator/-/issues/1289), [!1278](https://gitlab.com/jo.wiemers/ai-operator/-/merge_requests/1278)), then plans ([#1290](https://gitlab.com/jo.wiemers/ai-operator/-/issues/1290), [!1279](https://gitlab.com/jo.wiemers/ai-operator/-/merge_requests/1279)) | merged |
| L5. [A project's own map](#l5-a-projects-own-map) | milestone "Desk: every project has its own map with all its past milestones" ([#1292](https://gitlab.com/jo.wiemers/ai-operator/-/issues/1292), [!1281](https://gitlab.com/jo.wiemers/ai-operator/-/merge_requests/1281)) | in review |
| 2D. The map is the start page | only after the owner's yes | outline |

Release 1 is one merge request: the stream is no use without the page.
After the merge the operator is released, and the Desk is updated by Flux.
Release 2 is split because each part is useful alone, B changes the plan's
resource and C the operator. Each is released before the next is merged.

## Release 2: the map you can act on

Three releases, A to C, and a fourth, D, that waits for the owner's word.
Each is one merge request and useful alone.

### What the code says

Reading the code changed four points of the outline.

- **A draft has no issues.** A plan's draft is one markdown text per milestone,
  with numbered requirements (`R1`, `R2`, …). Issues exist only after *Create*,
  when the milestone's planner splits it. The prototype showed requirements too.
- **Only the current version of a draft is stored**, so there is nothing to
  undo to.
- **The planner's draft arrives whole at the end of its answer**, not word by
  word.
- **A card on the canvas is a bad place for a form.** It leaves the page when
  it leaves the window, is drawn anew at each zoom step, is cut at its edge,
  and the canvas takes the wheel, the drag and the arrow keys.

### The look

The owner used release 1 and asked for a map that is more tasteful, with smaller
fonts and more designed elements. It is a release of its own before part A, so
that the panel is built in this style once. It changes the map only, not the
rest of the Desk (assumed, the owner has not said otherwise).

What is wrong today: text grows with the zoom (`--k` in `MapCardView.vue`), so
zooming in gives bigger letters instead of more information. Nearly every title
is semibold. Solid purple, orange and green blocks compete. Projects, issues,
releases and merge requests are the same white rectangle.

1. **Fixed type.** Details 11 px, text 12 px, titles 14 px, and 15 px at the
   closest step; one size up on a phone. Titles are medium, not semibold.
   Numbers and versions (#283, !91, 2026.12.96) are monospace. The sizes are
   new type tokens in `rem`, for the map and its panel only. `--k` goes. A
   card's room, width and height, decides how much it says. **A card is only as
   tall as its content.** One that holds no other cards opens at a reading width
   of up to 640 px instead of filling the window. The browser measures the paper,
   and lines, focus ring and click area follow it.
2. **Text is laid out at rest.** While the zoom changes, a face keeps the width
   it was laid out at and is clipped; it is laid out again at the next step or
   when the zoom rests. So a zoom stays smooth with 400 cards.
3. **Colour is an accent.** Close by, state is an edge, a dot or an icon with
   its word. Solid orange is the one solid colour, for what needs the owner.
   From far away a card has its state's soft fill; running is no longer solid
   purple.
4. **A form for each kind.**

   | Kind | Form |
   |---|---|
   | Project | a small pill |
   | Milestone | a sheet with a thin bar, one segment per issue in its state's colour; above 40 issues one segment per state |
   | Running or stuck issue | the largest card, with a coloured edge and what happens now |
   | Waiting issue | a small ticket |
   | Merged issue | one line with a check |
   | Release | a diamond on a track, filled once it is released, labelled with its version or with the issue it comes after |
   | Merge request | a small tile |
   | Agent | a circle with a ring of two short arcs that turns slowly; it is no progress bar, since a run has no known end. It stands still with reduced motion |
   | Pipeline | a smaller circle without a ring |
   | Plan | a dashed sheet, as before |

   The diamond is the one exception to decision 2, two shapes.
5. **Places in a milestone.** The left column has the issues in work and below
   them the merged ones, the right column the waiting ones, the bottom the
   release track. With nothing in work the next waiting issue takes the large
   place. Within its column an issue keeps its place.
6. **What you look at stays put.** While a card inside a milestone is in view,
   that milestone keeps all its places and sizes, and only words and colours
   change. The new places apply when you leave it. Seen from the milestone, an
   issue that changes state slides to its new place in 300 ms and the milestone
   itself does not move; with reduced motion it is there at once.
7. **Small things are no targets.** A line, ticket or diamond that would be
   lower than 24 px on the screen is drawn but takes no click and no focus; its
   milestone stands for it. It stays reachable by zooming, search and the list.
   **Merged issues are clickable once their milestone fills the window**, on a
   desktop and on a phone: each has a target of at least 24 by 24 px that does
   not overlap its neighbours. A milestone with many merged issues sets them in
   more columns and shows only the check and the number. In a window that is
   higher than wide a milestone is higher than wide too, takes the width and
   starts at the top; one drags to the rest. The rule wins over showing a
   milestone whole: with very many issues it is higher than the window.
8. **Lines** are 1 to 1.5 px and start at a small dot on the card's edge. Their
   kinds and the rule that none runs behind a card it does not belong to stay.
   A faint dot grid lies behind the map and moves with it.

No Go change, no new data. Kept as they are: the steps, addresses, keyboard, the
list view, dashed plans, dark mode.

Risks: columns make lines between issues longer, so the check that no line
crosses a foreign card runs over milestones with 1 to 40 issues in every mix of
states. Small type can be hard to read, so contrast is checked at 4.5 to 1 and
the browser's text zoom works. The places kept in the browser change shape and
are laid out anew once.

Tests: node tests for places (mixes of states, a change of state seen from the
milestone and from an issue, stable places over a reload) and lines; browser
checks for a click and a key press on a merged issue with its milestone filling
the window, at 1440 and 375 px, with 3 and with 40 merged issues; for type
sizes at two zooms, reduced motion, targets of 24 px, axe in
light and dark, and 400 cards with today's limit for a frame. Screenshots at
1440 and 375 px against live data, light and dark, before and after.

Files: `web/src/map/MapCardView.vue` (split per kind), `places.ts`, `lines.ts`,
`camera.ts`, `web/src/ui/MapCanvas.vue`, `web/src/style.css` for the tokens,
their tests, `docs/guides/live-map.md`, "Live map" in
`docs/contributing/web-ui.md`.

### The combined look

After 2026.12.99 the owner disliked the overview: "zooming out, there's just a
green block, which looks bad". They also missed parts of the first prototype,
"arrows and animated lines etc. and colors, sizing etc. is nice", and approved a
drawing that joins both. It is a release of its own after part A. It changes
points 1, 3 to 5 and 8 of [the look](#the-look) and its pills for projects; the
rest of it stays.

Decided by the owner:

1. **Issues stand in the order they are built**, with arrows for what comes
   after what.
2. **Two lines move**: the one into the running issue and the one from its
   agent. All others stand still. With reduced motion the two keep their dashes
   and colour and stand still too.
3. **Colours of a tile.** Running is solid purple, and so is the agent's circle.
   Merged is green with green text, waiting is grey, needs you is orange. A
   running milestone has a purple edge and no purple area.
4. **Purple fills a card only while it is a small tile.** Zoomed in, with text
   to read, it is a calm card with a purple edge.
5. **Bigger tiles with bolder names**, and a thick line from a project to its
   milestone.
6. **A phone** has two columns at most, with arrows mostly downwards. In a
   milestone with more than about 12 issues only what runs and what comes next
   are tiles; merged issues stay single clickable lines.
7. **A coloured tile always has at least its number or its name.** If neither
   fits, only the count shows, such as *7 merged*.
8. **Releases are easy to see again**, as in release 1 of the map, where each
   had a card of its own.
9. **Projects are small square tiles**, not pills. They stay compact and hold no
   tiles of their milestones.

Kept from the look: the progress bar, small monospace numbers, calm cards for
details, and lines through the gaps. A card is only as tall as its content,
merged issues are clickable, and a target is at least 24 px.

Assumed, not decided by the owner:

- A tile has the issue's real title, on two lines at most, on three since 2A1b.
  Nobody stores or invents a short name.
- A release is a tile in the build order, right after the issue it comes after,
  with an arrow between them. It has the diamond as its sign, its version or its
  name, and its state in a word. Where the tile is too small for text it is the
  diamond alone. The track of diamonds stays only on a phone in a milestone with
  more than 12 issues.
- Arrows stand only for known dependencies (`waitsFor`). Without any, the issues
  stand in their order without arrows. The exception: several releases after the
  same issue follow one another with arrows, except side by side on the track.

Settled while building, from the checks and from live data:

- **One new field.** A card's `position` in the snapshot is its issue's place in
  the plan or the queue. It is not stored and needs no GitLab call.
- **The order follows the plan.** Places are chosen anew when the page opens and
  when the plan's order changes. While a card of a milestone is in view, or
  someone writes, nothing in that milestone moves.
- **Sizes.** A milestone's title is 17 px, 16 px on a phone, and a small
  tile's name 13 px. Lines are 1.8 px, the agent's dotted one 2.6 px, the line
  to a milestone 2 to 5 px. A tile keeps its colour until it is the card in
  view or 620 px wide, since three wide columns would lose their colours at
  once.
- **The text of a tile uses its room (2A1b).** The name takes the largest of the
  map's sizes (13, 14, 15 or 17 px, on a phone 13, 15 or 16) at which all of it
  fits on three lines and leaves the note a line, two for what the owner has to
  do. The note then takes the lines still free. So no new size, and no name
  larger than its milestone's. The room at the edge and between the texts grows
  with the tile, so a name never gets smaller while one zooms in. A
  short text still leaves a part of a high tile free: new facts fill it with
  2A2.
- **Not every arrow is drawn.** One is left out where a way over other issues
  says the same, where it would lead to a merged issue's line, or where it finds
  no way that keeps clear of cards. A waiting issue says "After #1364" in words
  either way, and the link's name says it for every other state. The search for
  the lines stops after a fixed number of steps, so a milestone with a dozen
  agents at work shows fewer arrows instead of holding up the page.
- **The lines of a milestone are found together.** With the milestone in view
  they keep 8 px from arrow heads and from each other; with about six or more
  agents at work in it they may come closer. None runs behind a card
  it does not belong to; where there is no other way, one may come close to it.
- **Phone: an issue's merge request without an agent has no permanent line.** The
  card says "of #1373" where it has room for text, and the line shows while one
  of the two is in view or has the focus. With live data these lines crossed and
  ran on one another. On a wide window this holds only where a line finds no way.
- **Phone: one may have to drag** to see a milestone with two columns whole.
  Zooming out has a lower limit, so that tiles keep a number or a name.
- **A zoom brings the card under the pointer into view**, or under the two
  fingers. After a drag it is the card in the middle. Before, the middle counted
  for both, and on a phone it moved with the height of the bar at the bottom, so
  a tile flickered between open and closed.
- **Contrast of the bar.** Its merged, running and needs-you parts have 3 to 1
  against the card. The waiting part is the empty track and stays light; the
  count beside it says the same in text.

The owner sees it with live data, on a desktop and a phone, before the merge.

### The design system

The owner asked on 2026-12-31 for a design system for the types of data on the
map, saw a drawing of it, and approved it: "this is great, can we store it in the
repo? and implement it?" It is a release of its own (2A1c), before the new content
of the cards (2A2), so that this content is built once in its final form. The
rules are in [The live map's design system](../contributing/live-map-design.md).

**Problem.** Colour says well how a card stands. What a card is has no sign of
its own: a project, an issue and a release are the same rectangle. Some signs say
two things: an arrow head means order, but also that a merge request belongs to
an issue. And some things have two looks: what needs you is orange in a tile and
amber on white.

**Goal.** One sign for each question, and one question for each sign.

| Before | Now | Why |
|---|---|---|
| Projects, issues and releases are the same rectangle | A project has a folder's tab, a release its diamond at every size | One can tell them apart without reading |
| Close up the state is a coloured bar at the left edge | A seal: the outline of the kind in the colour of the state | The bar says how it stands, the seal also what it is |
| Buttons to other cards, *Find* and the panel have a grey icon or none | They have the seal | One sees how that card stands before going there |
| A merge request says its pipeline in small text only | It has a plate and an edge in the colour of its pipeline | A red one shows from far away |
| Every thin line has an arrow head | Only an order has one, and what belongs together ends in a dot | Agent, merge request and pipeline do not follow one another |
| Failed is pale red | Solid red | It is more urgent than what works, which is solid |
| Slow has the mark of any run | An hourglass | One can find it |
| Idle projects are grey, as waiting issues are | Outlines | Many idle ones stop drawing the eye |
| *Needs you* is amber on white | Orange | It is one state |
| Times and counts are monospace in some places | Only what one copies is | One rule |
| *Pipeline* and *CI* | *CI* | One name |
| A pipeline has a grey edge, a plan or merge request that needs you is filled | An edge in the colour of the state, on paper | They are read, not only seen |

Kept, as decided before: circles for what runs, rectangles for what stays, dashed
for a plan; solid purple, pale green, grey and orange tiles; white milestones and
cards close up; arrows in the order of the build, two moving lines, the release
diamond, small square project tiles; the steps, the type sizes and 24 px targets.

Not taken over from the drawing: it called a milestone at work *Working*.
[One state everywhere](desk-one-state.spec.md) decided *Running* for milestones,
releases and pipelines (D5), so that stays. A release does not say for how long
it runs, since the map does not get its start.

Non-goals: new data, layout, camera, panel, and how lines find their way. New
kinds of values and cards come with 2A2, 2B and 2C.

Files: `web/src/map/MapSeal.vue` (new), `describe.ts`, `face.ts`, `lines.ts`,
`MapMark.vue`, `MapCardView.vue` and the faces, `MapFind.vue`, `MapList.vue`,
`MapPanelBody.vue`, `web/src/views/Map.vue`, `web/src/ui/MapCanvas.vue`, three
tokens in `web/src/style.css`. No Go, no change to the stream.

Risks: a seal takes room from words in narrow cards, so words that do not fit
whole are left out as before and the mark stays. Solid red and solid purple are
equally dark, so the mark tells them apart for who cannot see the difference.

Tests: node tests for the mark of every state, the ends of every kind of line and
the contrast of every pair of colours; browser checks for the seal of a card far
away, close up and in the buttons, the tab of a project and the plate of a merge
request; the checks of the combined look stay. Screenshots before and after at
1440 and 390 px, light and dark.

### The content of the cards (2A2)

The merge request, issue and agent cards say what one would otherwise open
GitLab for. Pipeline, release and project cards follow later. A card is only as
tall as its content, and what is not known is left out.

**What the operator stores.** Three facts exist only in GitLab or nowhere. The
owner allowed storing them. All are untrusted text with fixed limits, and none
needs a GitLab call, a permission or a new agent call.

| Fact | Where | Written by |
|---|---|---|
| What a merge request changes: `why`, `what` | `status.run.change` of the implement task | the runner, from the describer's answer, once the description is on GitLab |
| Goal and acceptance points of an issue | `status.plan[].brief` of the milestone's spec task; `status.run.brief` of an implement task | the runner, read from the description the planner wrote or the run loaded |
| Every review round, clean ones too | `status.run.reviewRounds` of the implement task | the runner, after each round |

- `change` is the text last written for the task's merge request. It stays when a
  later run does not describe again: a failed describer never empties it, and a
  new merge request with the same diff keeps it. It is the home merge request's;
  companions have none.
- `brief` is parsed from the description, so no schema changes. The goal is what
  stands first under the heading "Goal": a paragraph, or a list. Without that
  heading it is the first paragraph before any heading that says more than the
  issue's place in the plan ("Implements R1 to R5", "Part 1 of 2", "Release 2")
  and is no note with a bold label ("**Hard rule:** …"). Only when nothing stands
  before the first heading, as people write, it is the first paragraph below it.
  Else there is no goal: empty beats useless.
- The planner's prompt gets one rule: begin each description with the heading
  "Goal" and one to three sentences on what is different for users or callers
  afterwards, without requirement IDs. The reason is 40 real issues: all 23
  planned ones opened with their place in the plan, and only three had such a
  heading.
- The points are the list items under a heading that names acceptance: the first
  12, and the number of those left out. The run's copy wins, since it is what the
  agent worked on; before the first run, and for an issue that has not started,
  it is the plan's.
- A round has its run, number, time, the count of blocking and of other
  findings, and how many reviewers failed. The number is the one of
  `reviewFindings`, so the two can be matched. A round in which every reviewer
  failed is not a clean one.
- Existing tasks get the brief with their next run or plan and the rounds with
  their next review. They get `change` only with their next changed diff, since a
  diff that is described already is not described again. Nothing is filled in
  afterwards.
- The storage ships first, as a release of its own (reason: facts fill only with
  an issue's next run or plan, and the visible part waits for the owner's
  decision on a new design). The visible part is built by the design system's
  session.

**What the cards say.**

| Card | Content |
|---|---|
| Merge request | why and what it changes; its way: written, reviewed, pipeline, merged; the review rounds and what the last one found; runs; cost |
| Issue | goal, acceptance points, what it waits for (open issues only), its merge request |
| Agent | step and since when, the command for those who may see it, the calls of this run so far, time, cost |

- Nothing matches findings between rounds, so a card says "not reported again",
  never "fixed".
- Lines before the merge are "written by the agent", not the size of the change.
- The texts are loaded when a card is close enough to read, from the task and
  issue endpoints that exist. The stream carries none of them, since it sends a
  changed card whole.
- A merged issue's tile is half empty. What it says there is shown to the owner
  as a picture before it is built.

### The living map

With the design system released, the owner looked at the live map again
(2026-12-31): it was "still a bit unclear", "too white" when one zooms in, and
running work should show "some movement" and "also ci etc.". A complete example,
[Living map example](https://claude.ai/artifact/6HnB9GDjrdcb2J4gvWGddH) (private
to the owner), was built and changed until the owner said: "oh that's nice. lets
incorporate also the data from the other session and implement it". The example
is the picture this section describes. It changes the look, not what the map is
for: the steps, the lines, the panel, the list and the keyboard stay.

**Problem.**

- A card one zooms into gets larger, but its text does not. So it turns into a
  white sheet with a few lines, and there is nowhere to go from there but the
  other pages of the Desk.
- An issue at work is spread over four cards: the issue, its agent, its merge
  request and its pipeline. None says how far it is.
- CI is one circle. Which job runs, and what is still to come, is on GitLab.
- An issue whose pipeline runs is grey and *Waiting*, though it moves.

**Goal.** Far away one sees what moves and what is stuck. Close by one sees how
far an issue is. At the end of the zoom stands a page one can read, on the map.

**Decisions.** The first four change earlier ones. They were named to the owner
one by one before the go-ahead.

16. **Finished jobs show too**, and the jobs of a release's own build. Part C had
    only running ones.
17. **An issue whose pipeline runs is *running*, not *waiting*.** It is purple on
    the whole Desk, with the word *In CI*. This changes Decision 2 of
    [One state everywhere](desk-one-state.spec.md). A pause, a hold, a limit and
    a missing slot stay grey.
18. **An issue at work is one large card with five steps**: Write, Review, CI,
    Merge, Release. It takes in its agent, its merge request and its pipeline,
    which are no cards of their own then. An address of one of them leads to the
    issue.
19. **The zoom ends in a page.** A card grows until it fills the window, and stops.
    One more push opens it as a page over the map. The page takes the place of
    *Open page* on the map only. The Desk's other pages stay as they are, and
    the page links to them.
20. **What runs moves, what is stuck stands still.** Movement was two lines. Now
    everything that runs now may move, by CSS alone: a line, the ring of an
    agent, the stripes of a running part. Nothing else does, and with reduced
    motion nothing at all.
21. **No card is white close up.** Paper has a light tint of its state's colour.
    A tile's solid colour stays for what is far away.
22. **The panel stays the one place that acts** (decision 11). In the example one
    answers and writes on the page itself. Here the page has the buttons, and
    they open the panel beside it, so nothing can be answered twice and a draft
    is kept as before.

**Releases.** Each is finished before the next one is merged.

| | Release | Why it stands alone |
|---|---|---|
| L1 | [Pages at the end of the zoom](#l1-pages-at-the-end-of-the-zoom), the tint, and *In CI* | Uses what is stored already, with the facts of 2A2a. Changes no place of a card |
| L2 | [The large card of an issue at work](#l2-the-large-card) | Changes where cards stand |
| L3 | [CI jobs](#l3-ci-jobs) | Takes the place of part C. New webhook events, new stored data, a review of its own |
| L4 | Plans and the live transcript, as in [part B](#b-plan-on-the-map), on the page of a plan and of an issue | Writes to a plan |
| L5 | [A project's own map](#l5-a-projects-own-map) with all its finished milestones | The whole map stays as it is, apart from a number |

L1 comes first since it answers what bothered the owner, and since the facts of
2A2a have room there. The visible part of 2A2 is L1 and L2.

L1 is built by hand. L3, L2 and L4 become milestones that ai-operator builds, one
each and in this order, created once L1 is released (owner, 2026-12-31). L3 comes
before L2, so that the large card has the ring of the jobs from its first day. This
section is what they start from. L5 came later, as a milestone of its own.

#### L1. Pages at the end of the zoom

**The stop.** A card stops growing when it is as large as one flies to it. For a
milestone that is the size at which it fits the window; over one of its cards the
zoom goes on to that card. After a drag, or when the card grew out of the window,
a click fits it first.

**Into a page.** With the card at its stop, a page opens by:

- a new push of the wheel or the trackpad. A push is new after 160 ms without
  one, so the end of a fast zoom never opens a page,
- a new pinch,
- `+`, or `Enter` on the card,
- a click on the card one looks at,
- the button *Open* on the card, which always works.

The page grows out of the card in 420 ms, without motion at once.

**Out of it.** `Esc`, *Back to the map*, the browser's Back, a pinch out. One goes
back to the same view of the map, and the focus to the card. One pinch closes one
page. On a page the wheel scrolls.

**Address.** `?at=<card>&page=1`. It opens the page directly, and Back works. A
card that is gone leads to the closest one around it, as on the map, without a
page. A page whose card goes while one reads stays until one leaves it.

**Which cards have one.**

| Card | Its page |
|---|---|
| Milestone, loose issues | what is at work, what comes next, what is done |
| Issue | its five steps |
| Agent, merge request, pipeline of an issue | the page of that issue |
| Release | the page of its milestone |
| Plan | its open questions and its drafts |
| Project, other agents | none: they stop, and their links stay |

**A milestone's page.** At the top its name, its state and its bar. Then:

1. *At work now*: each issue with its state and its line. What needs the owner or
   failed comes first.
2. *Comes after that*, in the order of the build, dashed, with what each waits
   for.
3. *Already done*, newest first: the title, what changed (`change.what`, else the
   goal), its merge request, its version, its cost. 10 of them, *Show older*.
4. Beside it: the project, progress, cost, releases, and why it is paused.

**An issue's page.** The five steps, one below the other. The current one is
open, the others say one line and open with *More*.

| Step | Its line | Opened |
|---|---|---|
| Write | who writes and for how long, or how many runs it took | what it changes and why, "written by the agent" before the merge; the step it is at; the command, only with the `transcript` grant |
| Review | the last round and what it found | every round with its findings. One that a later round does not have says *not reported again* |
| CI | what CI says | the failed jobs, the pipeline on GitLab |
| Merge | open, ready or when it was merged | the merge request, and those in other projects |
| Release | the version, or which release it waits for | why the release is there |

Beside them: the goal, *Done when* with the acceptance points and how many more
there are, what it waits for (open issues only), cost, and its milestone.

- The step that is current comes from what is stored, in this order: released,
  merged, CI, review, write. A failed or held issue stops at the step it was at,
  in the colour of its state.
- The review step is *not known* for an issue that ran before 2A2a. It never says
  *clean* without a round that found nothing with no reviewer failed.
- Every fact may be missing, and then its row is left out. Without a goal the page
  starts with the steps.
- A finding belongs to a round by run and number.

**A plan's page.** Its open questions with *Answer*, which opens the panel, and
each draft with its text. Since L4 also what changed, *Undo* and *Create*.

**The data** loads when the page opens: the task for an issue, the milestone for
goals, versions and costs, the plan. The stream carries none of it.

**One scroller.** The page lies in the flow of the Desk's page, and the map stays
behind it, fixed and `inert`. So nothing scrolls inside something else.

**Layout.** Text is at most 800 px wide, with a column of 270 px beside it from
1060 px of free width, else below. On a phone the page starts under the top bar.

**In CI.** `WorkState` keeps its shape: `waiting` with the wait `ci`. The word and
the colour come from `workState.ts`, so every page has them. The map's card is
`running` then.

**The tint.** Each state has a fifth colour, `--paper`: the edge's hue, pale. Text
on it keeps 4.5:1. Milestones, plans, merge requests and every card close up use
it.

Tests, L1:

- Node: which step is current for every state, with every fact missing; what a
  round says, an older run's findings included; which card has which page; the
  contrast of every tint.
- Go: the state of an issue and a milestone in CI on the map.
- Browser at 375, 768 and 1280 px: every way in and out; a fast zoom that does not
  open a page; the address, Back and a reload; the focus after closing; the
  camera unchanged; reduced motion; an issue without any of the new facts; a
  command that shows only with the grant; a card that goes while its page is
  open; the panel beside a page with a draft; axe in light and dark.
- Live data at 1440 and 375 px, without triggering anything.

Files: new `web/src/map/MapPage.vue` with `MapPageLayout`, `MapPageRow` and a part
per kind (`MapPageMilestone`, `MapPageIssue`, `MapPagePlan`), `MapControls.vue`,
`steps.ts`, `pages.ts`; `MapCanvas.vue`, `Map.vue`, `face.ts`, `describe.ts`,
`style.css`, `workState.ts`; `internal/ui/map.go`; the guide, the design system,
[One state everywhere](desk-one-state.spec.md).

Risks:

- **A page opens by accident.** Only a new push at the stop counts, and leaving it
  takes one key. If it still happens with a real trackpad, the wheel stops opening
  pages and the click stays.
- **Two pages for one issue.** The map's page shows what matters while it is built;
  runs, logs and costs in detail stay on the issue's page, which it links to.

#### L2. The large card

- An issue at work, one that needs the owner and a failed one stand first in
  their milestone, each as wide as the milestone, or side by side from two in a
  wide window. The card has a header in its state's colour, the five steps, one
  sentence on what happens now, and what the current step says.
- Its agent, merge request and pipeline are drawn in it. Beside a milestone stands
  only what belongs to none of its issues, such as its pilot.
- Merged issues are single lines above it, waiting ones dashed tiles below it.
- A milestone gets lower as its issues are done.
- Far away a project shows its issues at work as rows in their colour, idle
  projects are small outlines.

That was the plan. As built, with what L1 taught:

**Which issues.** One that runs, is in CI, is being merged, is slow or overdue, needs its
owner or failed, and one the autopilot has begun, between two runs too: else a card would
shrink and grow at every limit. A first run counts from its start, also while it waits
for a limit, the budget or a new pod. An issue that is merged and waits for its release is a
line, and the release shows that it is built.

**What it takes in.** The agent, the merge request with those of its companions, and
their pipelines are no cards then, here, in *Find* and in the list. An address of one
of them leads to the issue. What belongs to no such issue stays a card beside its
milestone: the pilot, or the merge request of an issue that waits. The stream still has
all cards, so the panel and the pages know who reads what.

**What it says.** The header with number, title and state in its colour, always the same
five steps, the sign of the one it is at with one sentence and since when, then what
that step says. In CI the sign is the ring of the jobs. A wide card also has the goal and
*Done when*. A step is left out only when it is known not to come. What is not known is
left out, or says *Not known*. When it gets smaller, the parts go in a fixed order, and the
number, the state and the step stay. It acts nowhere: its orange buttons, at most two
and on a phone one, open the panel, and with more it says how many things wait.

**The order in a milestone.** Merged issues are lines on top, more than 6 of them one line
that unfolds. Then the large cards, one below the other, or two side by side from 1100 px
of page width. Then the dashed tiles of those that wait, and with more than 12 of them the
later ones as lines. An arrow leads to a waiting issue from the waiting ones right before
it, and from a large card that alone holds it up.

**Far away.** Where the large cards are too small to read, the milestone is one card and
names up to three issues at work, those that need the owner first, and how many more. These
rows stand on the milestone and not on the project, since the milestone is what is at work.

**What stays put.** The next step of an issue moves nothing. An issue that begins or is
merged changes the places in its milestone, but only once no card of it is in view and nobody
writes; the cards then slide in 300 ms. This narrows decision 6: such an issue no longer keeps
its place. The memory of places has version 4, so a map kept by an older Desk is laid
out anew.

**What moves.** Decision 20 allowed the ring of an agent and more. Built are three things
that say that something runs: the sign of an issue at work (in CI the jobs in it), the
running part of a milestone's bar, and the dashes into an issue that began while its
milestone holds its places. The dots of an agent's line stand still now.

**The stream.** An issue that has begun has `facts`: its runs, the last review round, its
merge request, the CI state, its release, and while it is open its goal, three acceptance
points and its change, each text at most 200 characters. The command stays the
agent's and needs the `transcript` grant. The jobs are sent once, on the issue. Measured
with 40 issues at work: 218 KiB with 12 jobs each, 324 KiB with 30 jobs each.

Files: new `web/src/map/MapWork.vue`, `MapSteps.vue`, `atWork.ts`, `workCard.ts` and
`internal/ui/map_facts.go`; `places.ts`, `order.ts`, `lines.ts`, `camera.ts`, `steps.ts`,
`MapCanvas.vue`, `Map.vue`, `MapMilestone.vue`, `MapFind.vue`, `MapList.vue`,
`internal/ui/map.go`; `MapNow.vue` is gone. No new right, no command and no change to the
operator.

Tests: `mapWork.test.mjs` for what is taken in, every step and state, and what goes first;
`map.test.mjs` for places, arrows and targets; `mapReaders.test.mjs` for who reads;
`map-work.spec.ts` in the browser.

#### L3. CI jobs

Part C as approved, with these changes: finished and waiting jobs show too, with
how long they took; so do the jobs of a release's build; a job that may fail and
did is grey. The ring of the CI step has a part per job, and the page of an issue
a bar per job.

The number of stored jobs, 30 a task, and the load of the webhook, measured with
3 to 7 jobs a pipeline, are measured again first.

As built:

- The jobs are part of the cards of an open issue, and of a release that
  runs or failed. The browser gives them to the issue's pipelines. The pipeline's circle is the ring, with *9 of 12* in it. A release has
  it close up. The CI step of the page keeps its own circle and says the count in
  words; the large card (L2) has the ring as its sign in CI.
- The page lists the jobs in the CI and the Release step, a row each with its
  state, stage, time and the link to its log, in place of a bar per job. Companions
  have a list of their own.
- The parts of the ring stand by state, with a gap between them. How it looks is in
  [the design system](../contributing/live-map-design.md#the-ring).

#### L5. A project's own map

A finished milestone left the map, and a link to it led to its project. Now a project
opens into a map of its own, with what runs in it and its whole past.

**The whole map stays about now.** No finished milestone is a card there. A project says how
many it has, such as *118 done*, and nothing at 0. The number has no colour of its own, and
goes before the state or a need would.

**The end of the zoom on a project is its map.** It opens by the rules of
[L1](#l1-pages-at-the-end-of-the-zoom): a new push or pinch, `+`, `Enter`, a click on the
card in view, or *Open*. The address is `/map?in=<namespace>/<project>`, with `at`, `page`
and `view` as before. One leaves by `Esc` or a new push outwards with all of it in view, by
*Back to the map*, or by the browser's Back, and finds the whole map as it was. An unknown
project leads to the whole map. The change takes 420 ms like a page, and no time with reduced
motion.

**At the top the cards that run, below them a shelf.** The cards are those of the one stream.
All of it in view is its width, from the top, since years of months do not fit in a window.
The places are kept apart from those of the whole map, for each project.

**The shelf has a line for each month**, the newest first, by the day a milestone was done in
the browser's time zone, and last those *Without a date*. The newest month is open, and one
older one at a time. A milestone is a line like a merged issue. What does not fit goes in this
order: version, issues, time.

**Nothing in view moves while one looks.** One free row between what runs and the newest
month takes a milestone that ends meanwhile. It goes to its month once one has left, or when
more than four have ended. When the one in view ends and leaves the window empty, the map goes
to the project's card, as the whole map does, but not while one writes.

**The past is loaded when the map opens** and when the number changes, and is not in the
stream: `GET …/milestones/past`, one query without spend, at most 2000 rows. When it fails,
when there is no history database and when older ones were cut, the shelf says so.

**A finished milestone has a page** with its merged issues, versions, time, cost,
retrospective and leftovers. What is not stored is left out. Nothing is changed there: a
follow-up milestone is created on the milestone's page on the Desk. In the panel a finished
milestone and a month stand for their project.

***Find*, the list and old links reach the past.** *Find* and the list have it on the
project's map only. A link to a finished milestone, or to something in it, opens it on its
project's map, when one comes by it and not when the milestone ends while one looks.

Files: new `internal/ui/map_past.go`, `web/src/map/past.ts`, `usePast.ts`, `usePlaces.ts`,
`address.ts`, `MapMonth.vue`, `MapPast.vue`, `MapNote.vue` and `MapPagePast.vue`; changes to
`internal/research/store/milestones.go`, `internal/ui/map.go`, `map_events.go`,
`milestone.go`, `Map.vue`, `MapCanvas.vue` and the parts that build addresses. No new right,
no new request to GitLab and nothing new stored.

Tests: `map_past_test.go`, `mapPast.test.mjs`, and `map-project.spec.ts` in the browser.

**A zoom with 2000 finished milestones takes 16.7 ms a frame** (median, 2027-01-01), a frame at
60 Hz. Of 948 frames 95 % took 33.3 ms or less, 7 took longer than 34 ms, and the slowest took
66.6 ms. The median was the same in each of the 12 runs, and the slowest frame of a run took 33.4
to 66.6 ms. Measured with the map and the 80 wheel events of the check
`2000 finished milestones: a zoom stays smooth`, in headless Chromium without a graphics card at
1280×800 px, in an agent pod with nothing else running in it. It is the number of a pod, not of a laptop or
a phone. The check keeps its limit of 34 ms for the median.

### The map of everything

In the long run the map replaces the other pages of the Desk (owner, 2026-12-31). L5 is the
pattern for it, and removes no page.

- **A card opens into a map of its own.** The past of a thing is on that map, not on the whole
  one, which stays about now.
- **What is best read as a page stays a page** that one reaches by zooming: metrics, forms and
  long texts.
- **A page goes only in a milestone of its own**, once the map does all that the page does,
  also by keyboard, on a phone and in the list.
- **The start page** still needs the owner's explicit yes ([D](#d-the-start-page)).

### Decisions for A to C

11. **One panel acts, beside the map.** It belongs to the card in view and has,
    from the top: the card's name and state, what needs you with its buttons,
    the text box, and the conversation. The card on the map shows that it needs
    you and opens the panel. The buttons are in one place only, so nothing can
    be answered twice from two places.
12. **The panel is the same everywhere.** From 1180 px it is a column of 400 px
    on the right. Below that it is a sheet, like the other context panels. The
    list view opens it too, from a button on each row.
13. **The reader never changes under your hands.** The card in view picks who
    reads the box, but only while the box is empty and without the focus.
    Otherwise the panel stays with its card and offers *Switch to #283*.
14. **The camera keeps still while the panel has the focus or a draft.** Not
    even a card that goes away moves it then. Opening the panel may fly the
    card into the free part of the window, since a click asked for it.
15. **What you typed is kept as you type**, per reader, in this browser's
    session. It survives zooming, updates, a reload, a sign-in, connecting
    GitLab, and a card that goes away. It is deleted when it was sent.
16. **No new grant.** The panel loads the milestone, task, queue or plan when
    it opens. These answers already say what the user may do. The stream
    carries no permissions.

### A. Act on the map

**Opening the panel.** A click on a card that needs you, *N need you*, `T`, the
*Talk* button in the top bar, or the button on a list row. Zooming never opens
it. `Esc` closes it and gives the focus back to the card. The next `Esc` goes
one level out, as before.

**What needs you.** The panel shows the same components as the other pages,
with the same endpoints:

| Item | In the panel |
|---|---|
| Question, also an agent's | `PromptCard`: the options and your own words |
| Proposal of the pilot | *Accept*, *Reject* |
| Pause | `PauseCard`: *Resume*, *Retry*, *Review again*, *Skip*, *Merge anyway* (asks again) |
| Hold of an issue | `PauseCard` with the hold |
| The same in the loose issues | the queue's cards |
| Dependency update | *Dismiss*, and the link |
| Open decisions of a plan | *Answer N questions*, which opens the wizard of the plan page |
| Lesson, failed run, budget, companion | the link to its page, as today |

- Several items show one below the other, the oldest first.
- A sent answer says *sent* until the operator has taken it. If the operator
  refuses, its reason shows and the buttons come back.
- When nothing is left, the panel says so and offers *Next: N need you*. It
  does not close or move by itself.
- Without the grant the options show as text with the reason. With Desk chat
  off, the panel says that, and not that only owners may answer.

**Who reads the text box.** *To:* stands above it, always.

| Card in view | Reader | How |
|---|---|---|
| Milestone, release | its pilot | Desk chat; without the `chat` grant a `/pilot` comment on the tracking issue, as in the Cockpit |
| Issue, merge request or pipeline whose agent runs | that agent | your comment on the issue in GitLab; the agent reads it at its next step |
| Issue, merge request or pipeline without a running agent | the milestone's pilot | Desk chat, starting with the issue's number |
| Agent: implementer | that agent | as above |
| Agent: pilot, planner of a plan | the pilot, the planner | as on their cards |
| Loose issues and their issues | the queue's pilot | Desk chat, for the queue's owners |
| Plan, its drafts and requirements | its planner | the plan's chat |
| Project, whole map | nobody in A, a new plan since B | in A the box is not there |
| Other agents | nobody | the box is not there |

- When both an agent and a pilot can read it, *To:* is a menu with both.
- The line under the box says what will happen, for example *Posts a comment on
  #282 in your name*.
- **An agent that ends while you type.** The draft stays. The panel says that
  the run has ended and *Send* is off until you pick another reader.
- **No pilot**: the same text as in the Cockpit.
- **GitLab not connected**: *Connect GitLab* stands in place of *Send*. You
  come back to the same card with the panel open and the draft in it. A failed
  connection says why.
- **Comments can post twice**, since GitLab has no key against it. After an
  answer that never came, the panel loads the thread again and asks you to look
  before you send again. Chat messages have a key and are safe to repeat.

**The conversation** below the box is the reader's: the chat with the pilot or
planner, or the issue's comments. Newest first, 20 entries, *Show older*.

**Also in A**: Back from the list to the address of a card that is gone now
corrects the address.

**What came out while building**

- What needs you in a card is a button that opens the panel at that item. It was
  a link before. *Talk* stands in a card too, from 19 rem width, in a milestone
  from 36 rem. Projects, pipelines, agents nobody can write to and a phone's
  milestones have none; the bar on top has one for every card.
- With an open question the panel has only the box for its answer. *Write to the
  agent instead* or *Write to the pilot instead* below it opens the other one.
- Another reader takes the text along when that reader's own box is empty.
- A sent answer says *sending…* until the operator has taken it.
- *N need you* in the list stays in the list. Rows of the list replace the
  address, so Back leaves the list.
- Opening or closing the column moves the card in view into the free part. While
  one writes, the map's own moves wait. Where the column or a bar covers a card,
  it has no buttons, and it is no target when less than 24 px are left.
- The breadcrumb hides while the column is open, for lack of room.
- The panel, the card and the list say a state with the same word and colour,
  from `describe`, as the other pages do since !1259.
- The pilot of a milestone that is done reads no more messages, and the panel
  says that.

### B. Plan on the map

**A new plan.** With a project in view, or the whole map, *To:* says *A new plan
in shop*. On the whole map you pick the project. *Send* creates the plan with
your words as its first message, and the camera flies to its dashed card. A
link leads to the *New plan* page for an area or files, and takes the text
along. Sending again after a lost answer finds the first plan: the request gets
a `clientKey`, as chat messages have.

**A plan takes shape.**

- A plan's card holds a dashed card per draft, each a milestone to be, in the
  order they will be created. In a draft are its requirements, `R1`, `R2`, …, a
  row each. They are cards in the stream, with an address that leads to the draft.
- They change once per answer of the planner. While it works, its circle runs.
- The requirements are read from the draft by the rule that already counts them
  for the estimate. A draft without numbered requirements shows its title and
  says so.
- The stream carries their numbers and titles, at most 50 per draft. The panel and the
  page of the plan show the full text of a draft behind *Read it*.

**Changes are marked.** After an answer, a new or changed requirement has a
mark and the word *New* or *Changed*. The draft names the removed ones. The
marks go with the next change, or when you press *Keep*, which only this browser
remembers. The drafts of the first answer have none.

**Undo** stands on the page of the plan, and in the panel. It brings back the version
before the last change, with its title and companions, and then says *Redo*. The
planner is told, as after any edit of yours. It is one step per draft. For that,
a draft keeps its previous version in the plan's status. A new draft is undone
with *Remove*, which asks first. If the draft changed meanwhile, nothing is
undone and the new version shows.

**Create** uses the dialog of the plan page: your GitLab account, *Spec*,
*Autopilot*, the estimate. Nothing is created without it. Afterwards the draft's
edge is solid and it says *Created as %118*, until the milestone's own card is
there, for at most an hour: a milestone without *Spec* never gets one. Then the camera
goes to that card, if you are still looking at the draft
and are not typing. An old address of the draft leads there too. The issues appear in it once the milestone's planner has
split it. A queued milestone may wait days for that, and says so.

**Live transcript.**

- The page of an issue at work shows its agent's transcript in the step it is at, in
  the page's own scroller, the newest line last. Its large card shows the last four
  lines at full size, and the panel the last three above the text box, as text.
- The card and the panel keep a fixed room for them, so nothing moves when a line comes.
- It needs the `transcript` grant. Without it nothing hints at it.
- It opens after half a second and closes when you leave. Page, card and
  panel share one stream, so the map uses one of the user's 20 streams for it.
- When the run ends while you read, its lines stay and it says so.
- Only the run that implements an issue has one here. The planner of a plan has no
  transcript in the Desk. Its card says so, to who has the grant.

**Server.** `AgentPlan.status.drafts[]` gets three optional fields: `previous`
(text, title, companions, author, and whether an undo took it back), `createdAt` and
`createdMilestoneAt`. `PUT …/plans/{plan}/draft`
takes `undo`. New card kinds `draft` and `requirement`. The card of an issue at work has
the task, pod and run of its transcript, only for users who may read it. Existing plans
stay as they are. They can be undone from their next change on.

### C. CI jobs as circles

- A running job is a small circle inside its pipeline's circle, with its name,
  stage, runner and time. From far away the pipeline says *3 jobs run*. The
  list shows them under their pipeline.
- A job that fails turns the merge request red, as today. Jobs that wait are
  not shown.
- Only pipelines the map already shows have jobs: those of merge requests, and
  of companions in a project the operator also manages.

**Recording.**

1. The operator adds *Job events* to the project hooks it manages. It does so
   by itself at the next full sync. For a hook made by hand, the guide says
   which box to tick.
2. A job event does not wake the project. Every other event starts a sync with
   GitLab, and job events would start far too many. A job event also never
   counts as the hook's test delivery.
3. The operator keeps the running jobs in memory, by project and pipeline, and
   writes them to `AgentTask.status.ci.jobs` at most every 5 seconds per task:
   at most 30, with cut names. The newest time per job wins, so late and double
   events do no harm. Events that come before the pipeline is known wait for it.
4. Jobs go when their pipeline ends or changes, and after 3 hours without an
   event. After a restart the operator starts with what the status has.
5. The Desk treats such a write like a run's activity: only the map reads it.

**Trust.** So far the operator used no content of a delivery as data. Job events
are the first exception. They come with the hook's secret, they are shown as
text, and nothing decides by them.

**Load.** GitLab stops all hooks of a namespace for the rest of a minute after
500 calls. On 2026-12-30 Bloop's pipelines had 3 to 7 jobs, and at most 3
started in the same minute, so well under 100 calls. `spec.webhook.jobEvents:
false` turns them off.

### D. The start page

Waits for the owner's explicit yes and gets its details here first. The map
moves to `/`, and the Overview's cards go. The timeline and the Cockpit keep a
page.

### Files of A to C

| | Files |
|---|---|
| A | new `web/src/map/MapPanel.vue`, `readers.ts`, `drafts.ts` and the conversation part; `Map.vue`, `MapCanvas.vue`, `MapCardView.vue`, `MapList.vue`; small changes to reused components. No Go. |
| B | `api/v1alpha1/agentplan_types.go`, `internal/rules`, `internal/runner/plan_drafts.go`, `internal/ui` (`map.go`, `plans.go`, `plan_milestone.go`); `places.ts`, `describe.ts`, the panel, a transcript composable out of `LiveTranscript.vue` |
| C | `internal/webhook`, `internal/gitlab/options.go`, a recorder in `internal/controller`, `api/v1alpha1/agenttask_ci_types.go` and the hook's settings, `internal/ui` (`map.go`, `events.go`); `places.ts`, `describe.ts` |

Each also changes the guide [The live map](../guides/live-map.md) and
[Web UI development](../contributing/web-ui.md#live-map). B and C change the
[Desk API](../reference/desk-api.md). C also changes the hook's setup, its
fields, and [Security](../concepts/security.md).

### Risks of A to C

- **The wrong reader.** The worst mistake here. Decision 13 prevents it, and
  its rules are a pure function with a test per row of the table.
- **Double actions.** One place for buttons, keys on chat messages, and buttons
  that go at the click.
- **Larger plans in the cluster.** `previous` at most doubles the drafts:
  640 KiB for five of the largest size. The limit of an object is 1.5 MiB.
- **A replayed transcript.** The stream starts at the run's beginning each time.
  The half second keeps passing by cheap. If it is still slow, the server gets
  a limit.
- **Lost job events** leave a circle too long, at most until the pipeline ends.

### Test plan of A to C

- **A, units**: the reader for every kind of card, role and grant; it stays
  while there is text or focus; drafts per reader; which component an item gets.
- **A, browser** at 375, 768 and 1280 px, with fake answers: answer a question,
  accept a proposal, lift a hold, each with exactly one request, also on a
  double click; a refused answer; a draft that survives zooming, a change of the
  map, its card going away and a reload; an agent that ends while one types; no
  grant; chat off; GitLab not connected; all of it by keyboard and from the
  list; axe in light and dark; Back to a card that is gone.
- **B, Go**: requirements out of a draft; what is new, changed and removed; undo
  and redo, also against a newer version, a created draft and a missing grant;
  a repeated create; a created draft until its milestone is there; no pod
  without the grant.
- **B, browser**: a new plan, a change with its marks, undo, *Create* up to its
  dialog and its answer, the transcript opening once and closing.
- **C, Go**: a real delivery as the example; late, double and early events; no
  sync and no test delivery from a job event; the cap; an ended pipeline; a
  restart; no write without a change; a wrong secret.
- **Each release** is looked at with the cluster's live data at 1440 and 375 px,
  without triggering anything.

## Steering log

- 2026-12-30: The owner asked for a floating page that shows more the closer
  you get, with lines between cards, and approved the prototype.
- 2026-12-30: Running milestones instead of projects in the middle, circles
  for what runs now, and a line type of its own for "owned by" (owner).
- 2026-12-30: Version and health in the top bar next to *N need you* and
  *Find* (owner).
- 2026-12-30: Server-sent events first, another transport perhaps later
  (owner).
- 2026-12-30: Read-only first and released, then the full version with
  interaction (owner).
- 2026-12-30: Release 1 approved: build and release (owner).
- 2026-12-30: While building: scrolling zooms on every device, as in the
  prototype the owner liked, instead of moving on a trackpad, since a browser
  cannot tell the two apart. No shadows. A card at full size links to the
  cards around it, which puts its room to use.
- 2026-12-30: Lines take the gaps between cards, after one was hidden behind
  an unrelated card (owner).
- 2026-12-30: From the review: the camera follows a card whose place changes,
  the address waits while a dialog is open, Escape and `0` are steps for Back,
  and merge requests outside autopilot show too.
- 2026-12-30: Release 2 in four parts, one merge request and release each: act,
  plan, CI jobs, start page. The last one only after an explicit yes (owner).
- 2026-12-30: While writing release 2: a panel beside the map instead of forms
  in the cards, and requirements instead of issues before *Create*.
- 2026-12-30: Parts A to C approved as written, with the panel, the
  requirements, the stored previous version of a draft, and job events in the
  managed hooks (owner).
- 2026-12-30: The owner asked for a more tasteful map with smaller fonts and more
  designed elements. The look becomes a release of its own before part A. Part A
  had already been started; it is finished on its branch and merged after the
  look, in its style.
- 2026-12-30: The look approved: "yes, build the look, merged issues should be
  clickable" (owner). So a merged issue's line is a target once its milestone
  fills the window, also with many of them and on a phone.
- 2026-12-30: A card is only as tall as its content (owner). New content for the
  merge request, issue and agent cards was approved too, and the operator may
  store what it needs: what a merge request changes, an issue's goal and
  acceptance points, and every review round. It is a release of its own after
  part A, since the look already takes away the white space and part A is built.
- 2026-12-30: The first review found that on a phone with the browser's own bars
  no merged issue could be tapped, since the milestone was fitted by height. Now
  it takes the width. The checks run at 375x812, 390x664 and 360x640.
- 2026-12-30: With live data the whole map stood in one narrow column. Columns
  now follow what the cells really take, and are chosen when the page opens.
- 2026-12-30: The buttons in cards took no clicks in release 1. Fixed on its own
  in 2026.12.98 (!1258).
- 2026-12-30: Cards may shift a little after a merge and be arranged anew when
  the page opens (owner). Decision 6 had allowed neither. Cards as tall as their
  content need the first, a map that fills the window the second. Measured at
  1440 px, a merge shifted cards by up to 71 px. The card in view stays put.
- 2026-12-30: Rings and bars kept their old size during a zoom and jumped at its
  end (owner). Fixed on its own in !1261, before part A.
- 2026-12-30: "Zooming out, there's just a green block, which looks bad", and
  parts of the prototype are to come back (owner). The [combined
  look](#the-combined-look) was drawn and approved: "Yes, build it". It comes
  after part A, which was already in its last review, and before the cards' new
  content, which is then built in its form.
- 2026-12-30: "I loved that I was able to see the releases in the version
  before, can we combine it?" (owner). In release 1 a release had a card as large
  as an issue's. It comes back as a tile in the build order.
- 2026-12-30: "Why are the other projects just pills and not square?" They
  become "small square tiles" (owner). Without the milestone tiles inside, which
  would have doubled their size.
- 2026-12-31: With live data (Bloop, paused, six issues, two needing the owner)
  the milestone had an empty right quarter and lines ran through arrow heads and
  on one another. The tiles now take the full width and a milestone's lines are
  found together.
- 2026-12-31: The review found that the map kept an old order after the plan
  changed, that waiting and held tiles no longer said so, and that large text
  cut the milestone's buttons. Fixed, with checks.
- 2026-12-31: "Release now and fix the text afterwards" (owner). The combined
  look went out as 2026.12.103. Close up on a desktop its names stayed small in
  large tiles, and a note was cut after one line with half the tile free. That
  is 2A1b, a small release of its own before the cards' new content.
- 2026-12-31: The owner approved a [design system](#the-design-system) for the
  types of data on the map and wants it in the repository and built. It goes
  before the new content of the cards.
- 2026-12-31: The owner saw a full example of the [living map](#the-living-map)
  and wants it built, with the facts of 2A2a: "lets incorporate also the data from
  the other session and implement it". Four changes to earlier decisions were named
  before that (decisions 16 to 19).
- 2026-12-31: While writing it: pages before the large card, since they answer
  "too white" and move no card. Answers and messages stay in the panel, which
  opens beside a page.
- 2026-12-31: "ok implement and release it. then go ahead and create the
  ai-operator milestones" (owner): L1 by hand, the rest as milestones.
- 2026-12-31: The review of L1 found 12 points, two of them on a phone: a pinch over
  an issue opened its milestone's page, and a page opened from the list was as high
  as the list. All fixed.
- 2026-12-31: L3 in two releases: the operator records the jobs first
  ([#1285](https://gitlab.com/jo.wiemers/ai-operator/-/issues/1285)), the map
  shows them after it. Decided or narrowed on the way: counts of all jobs beside
  at most 30 named ones; a sixth state, *not run*, for manual, skipped and
  canceled jobs, which show as waiting while the pipeline runs, since GitLab
  sends no event for them; a job that may fail and did comes after the waiting
  ones; an event counts only in the namespace whose secret signed it, so a
  companion managed in another one gets no jobs; releases outside milestones get
  none, and a successful release drops its own; the runner is read and not
  stored; the event kind that keeps other pages quiet moved into the first
  release.
- 2026-12-31: The example of a job event in the tests is built by hand from
  GitLab's documented fields. No recorded delivery was at hand. The owner's
  check of the second release compares it with a live one.
- 2026-12-31: The map shows the jobs
  ([#1286](https://gitlab.com/jo.wiemers/ai-operator/-/issues/1286)). Decided on
  the way: an issue with companions counts the jobs of all its pipelines in its
  line; while other jobs still run, the line says what failed and not how many
  passed; the ring is the pipeline's edge and has no second one around it; a
  job that did not run is a thin line; companions whose merge request is merged
  or closed have no list on the map. The browser checks were written without a browser
  at hand, so CI is the first to run them.
- 2026-12-31: CI ran the map's checks in full and found an older fault: since the
  design system a milestone's seal took so much of its first row on a phone that a
  long title no longer fit on two lines. The seal stands below the title there now.
- 2026-12-31: The large card is built
  ([#1287](https://gitlab.com/jo.wiemers/ai-operator/-/issues/1287)). Decided on the way: an
  issue the autopilot has begun stays large between two runs; a milestone names its issues
  at work from far away, and not the project; more than 6 merged issues are one line; the
  dots of an agent stand still, since the sign on the card moves; two large cards stand side
  by side from 1100 px. The browser checks were again written without a browser at hand, and
  the picture in the guide has to be rendered again.
- 2027-01-01: The live transcript is built
  ([#1289](https://gitlab.com/jo.wiemers/ai-operator/-/issues/1289)), as the first release of
  L4. Decided on the way: it shows on the page, the large card and in the panel of an issue,
  not in an agent's circle; the panel has three lines, since the whole transcript would push
  the conversation away; the last reader's stream stays open for 250 ms, so that the page can
  take it over from the card; a page reads as long as it is open, also with the step folded; only
  who has the grant is told that the planner has no transcript. Nothing was narrowed. The
  browser checks were again written without a browser at hand.
- 2027-01-01: Plans on the map are built
  ([#1290](https://gitlab.com/jo.wiemers/ai-operator/-/issues/1290)), the second release of L4.
  Three things differ from the design above, which now says what was built: a requirement is a
  row on its draft and not a card of its own, since fifty cards in a draft could not be read; the
  text of a draft stays behind *Read it* on the page and in the panel, since it is a whole
  milestone description; *Undo* stands on the page of the plan and in the panel, not on the
  draft's card, since a large card acts nowhere either. All of it is still on the map, so no
  follow-up issue was opened. Decided on the way: *Keep* counts in one browser and leaves *Undo*;
  the first answer has no marks; after an undo nothing is marked; a dormant project has no card
  yet, so its plan starts on the *New plan* page. Five drafts of the largest size with their
  previous versions take 1,036,817 bytes in the cluster. The browser checks were again written
  without a browser at hand; the built page was tried in a simulated one, which found two faults
  (no mark on a narrow draft, an old address rewritten before the server had answered).
- 2026-12-31: In the long run the map is to replace the other pages of the Desk (owner). The
  past of a project goes on a map of its own, by month, and not on the whole one.
- 2027-01-01: A project's own map is built
  ([#1292](https://gitlab.com/jo.wiemers/ai-operator/-/issues/1292)). Decided on the way: the
  number counts a milestone once, stored or live; one without a stored end takes its latest
  merge or release; *N need you* still counts all projects, and leads to the whole map for a
  card of another one; the details have a guide page of their own; on a narrow card *Open page*
  gives way to *Open*. One thing is narrowed: the time of a frame with 2000 finished milestones
  was not measured by hand, since no browser was at hand. A browser check has the limit of
  34 ms. The browser checks were again written without running them; the built page was tried in
  a simulated one, where the keyboard reached all of 450 finished milestones.
- 2027-01-01: The browser checks of the map have run in full, at every width they have, in an agent
  pod ([#1298](https://gitlab.com/jo.wiemers/ai-operator/-/issues/1298)): 654 checks in nine spec files,
  `project-state.spec.ts` included. They found one fault: on a phone the title of a row in the list
  was a link 21 px high, less than the 24 px one needs to tap it. It has 24 px now. One check was
  wrong and was corrected: it looked for a button named by its question alone, but since the
  *Needs you* change of the same day the name also says how long it waits. *A slow zoom into #1403
  opens it once* failed once at 1440 px while two runs shared the pod, and passed in every later
  run. The time of a frame with 2000 finished milestones is measured and stands in
  [L5](#l5-a-projects-own-map). `map.webp` is rendered again.
