# Desk: a live map you zoom into

Status: release 1 approved by the owner on 2026-12-30.

Two releases. This spec settles release 1, the read-only map. Release 2, the
map you can act on, is outlined at the end and gets its details here before
it is built.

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
  their pages, which suit long lists better.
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
   free place; a card that goes leaves a gap until something needs it. Two
   things do move cards: a milestone that starts gets a big place, and issues
   get smaller when their milestone needs another row or column. The camera
   then follows the card in view, which stays where it is in the window. The
   map moves by itself only when the card in view is gone and nothing else is
   in the window: then it goes to the card that one belonged to.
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
| 1. The read-only map | [!1255](https://gitlab.com/jo.wiemers/ai-operator/-/merge_requests/1255) | reviewed, merging |
| 2. The map you can act on | planned after release 1 is in use | outline |

Release 1 is one merge request: the stream is no use without the page.
After the merge the operator is released, and the Desk is updated by Flux.

## Release 2: the map you can act on

An outline, to be settled here after some days with release 1.

1. **Answer in place.** Questions, proposals, pauses and holds get the buttons
   they have today, on their card, with the same endpoints and grants.
2. **Talk to what is in view.** One text box. The card in view decides who
   reads it: the pilot on a milestone, the planner on a plan, and on a running
   agent the agent itself, through GitLab as now. Above the box stands who will
   read it.
3. **Plan on the map.** A new plan is a dashed card. Its milestones and issues
   take shape as cards while you talk, a change is marked and can be undone,
   and *Create* turns the dashes into solid lines.
4. **Live transcript** of an agent when you zoom into its circle.
5. **CI jobs as circles**, with their runner. The operator must record the
   running jobs of a pipeline for that. The web hook for jobs can deliver them
   without extra calls to GitLab.
6. **The map becomes the start page**, and the Overview's cards go. The
   timeline and the Cockpit keep a page.

Items 1 to 4 need no new permission. Item 5 changes the operator and may
become a release of its own.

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
