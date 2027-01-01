# Web UI development

For people who work on the Desk itself: how to run the web UI locally, the
checks `make ui` and CI run, the bundle budget, the UI kit and the
conventions its components follow, and what is planned next. The design
behind it (the API, access rules, styles) is in [design.md](design.md). For
using the Desk, see [The Desk](../guides/desk.md) and
[Steer from the Desk](../guides/steer-from-the-desk.md); what each view
does under the hood is in [Desk behaviour in detail](#desk-behaviour-in-detail).

## Development

```sh
make ts-types  # web/src/generated/*.ts from the Go views (tygo.yaml)
make ui        # ts-types (with Go) + npm ci + tests + type-check + build into web/dist/app (embedded by go build) + bundle budget
make ui-e2e    # make ui, then the browser checks (see Checks)
make ui-e2e-journey  # make ui, then only the journey set (see Checks)
make run-ui    # UI without login on http://127.0.0.1:9080, against your kubeconfig
cd web && npm run dev   # live reload on http://localhost:5173, API proxied to :9080
```

The Go server is in `internal/ui` (`cmd/ui` wires it), the app in `web/src`.
Without `make ui` the binary serves only the API.
`make ui` also runs `npm test` (`node --test` in `web/test`, e.g. the markdown
renderer). `web/src` uses no `v-html` and no `innerHTML`: keep it that way.

**View types.** The TypeScript types of the API's views are generated from
the Go structs with [tygo](https://github.com/gzuidhof/tygo) (`go tool
tygo`, pinned in `go.mod`): `internal/ui` into `web/src/generated/views.ts`,
the CRD types the views embed (`api/v1alpha1`) into
`web/src/generated/api.ts`, and the store types the views carry or embed
(`internal/research/store`: `SpendTotals`, `PauseHistory`, `ChatMessage`,
and from `milestone_rows.go` `MilestoneRow`, `IssueFigures` and
`FollowUpRow`) into `web/src/generated/store.ts`. A view struct exists only
when it differs from the store type by composition or by what it hides,
and then it embeds the store type (`tstype:",extends"`) instead of copying
its fields: `ChatMessageView` is the store's message plus `redacted`,
`FollowUpView` the follow-up plus its target's link, `IssueFiguresView`
the figures plus the agent time in seconds and the cost chip, and the
milestone list's `MilestoneRow` the snapshot's row plus the live state,
progress and cost (a live row fills only the snapshot fields it has). A
store type the web gets has JSON tags, `json:"-"` on what the web never
gets or gets in the view's shape (a chat message's client key and expiry,
a milestone's spend). tygo has no per-type exclusion, so such types live
in files of their own that `tygo.yaml` lists. The store keeps enums as plain strings,
without importing `api/v1alpha1`: a `tstype` tag names the union
(`aiv1.PauseKind | 'unknown'`). A cost that may be unknown is a `store.Money`: the
amount with 2 decimals in the JSON, `""` when unknown, never `"0.00"`
(`Money` in TypeScript is a string). All three files are committed. After
changing a view struct, run `make ts-types`; the drift step of the CI `check` job runs it and fails when the
files change. `tygo.yaml` lists the files with views (server-only types such
as the GitLab cookie and the log source live in other files) and the type
mappings; a Go type without a mapping becomes `Unmapped`, which fails the
type-check. String fields with a closed set of values and the open shapes
(`map[string]any`, `[]any`) get a `tstype` tag that names a union or type in
`web/src/types.ts`, which holds only such web-only types and re-exports the
generated ones; it declares no response. Every success
response is a named struct (`ChatPage`, `ResearchResponse`, `InboxResponse`,
…) in the file of its handler, so it is generated too; a nullable field is a
pointer with a `tstype:"T | null,required"` tag, so it stays `null` in the
JSON and in TypeScript. Every error is an `ErrorResponse`
(`error`, plus `field`, `login`, `unknown` or `taken` where set), written
with `writeError` or `writeErrorResponse`, never as a map. Enum types whose constants are not
named after the type (e.g. `PauseKind`, `PauseOwner`) come out as `string`.

**Client.** The app calls the API only through `web/src/client.ts`: one
function per route, named verb + resource (`getMe`, `getFeatures`,
`getInbox`, `logout`, …), with path parameters as arguments that the
function encodes, and a return type from `generated/views.ts`. A function
unwraps an envelope only where every caller wants the inner list, and its
comment says so (`getFeatures` returns `Feature[]`; `getInbox` keeps
`InboxResponse`). The fetch helpers (`get`, `post`, `del`) and their errors
(`NotFoundError`, `LoginRequiredError` on 401, which signs in again by
itself through `signInAgain.ts` or else sets `session.loginRequired`, and `ApiError` with the server's message) live
there too: the helpers are private to the file, the errors are imported
from it. A request body that is not a view gets its type next to the
function (`ResearchCreate`). The two server-sent event
streams are not fetches: `eventsURL()` and `transcriptURL(namespace, name,
task)` give the URL for the `EventSource`, so their paths live in the
client as well. `getStream` takes the caller's `URLSearchParams` (project,
milestone, issue, kinds, cursors), since the stream's filters are the
views'.

`useResource(key, load, kinds?)` (`live.ts`) loads by a key: a getter
that returns what the load reads, and `load` gets that key. Three forms
cover the callers:

- a constant key: `useResource(() => 'inbox', () => getInbox(), kinds)`;
- props: `useResource(() => [props.namespace, props.name, props.task],
  ([ns, n, t]) => getTask(ns, n, t))`;
- `null` for nothing to load: `useResource(() => (onProjects.value ?
  'projects' : null), () => getProjects(), kinds)`.

Keys are compared by value (`sameKey` in `resourceKey.ts`). A key that
changes clears the data and shows loading. A getter that runs again with
an equal key loads nothing. A live event of the kinds reloads and keeps
the data until the answer arrives. A key holds only strings, numbers and
booleans, or a flat array of them; the type check rejects objects and
closures. The old form took a closure, and a rebuilt object read in it
(a prop the parent rebuilds on each live update) cleared the data on
every update, so the list blinked "Loading…".

**The event stream's openings.** `live.ts` joins the stream's events within
400 ms into one burst (`joinBurst` in `reconnect.ts`): `live.kinds` says what
the views reload, `live.rail` whether `App.vue` loads the rail's lists again.
The first opening comes right after the rail's first load, so it reloads the
views but not the rail. An opening after an error is a reconnect, also when
the stream never opened before: changes may have been missed, so both
reload. A change event of a kind the rail shows (`project`, `task`,
`research`, `plan`) reloads the rail also when it is in the burst of the
first opening.

An update that changes only `status.run.activity` comes as kind `activity`,
about once a minute per run. It counts in `live.activity`, not in
`live.version`, and only a `useResource` with the `activity` argument `true`
reloads on each: the Task page and the issue page. The views that show the
[project state](#project-state) follow at most every 30 seconds
(`activityReloadMs`, `throttled` in `reconnect.ts`): `live.lists` counts these
reloads, for `useResource` with `'lists'`, the rail's projects in `App.vue` and
the headers in `Stream.vue`. A task or project event reloads the lists anyway
and starts the 30 seconds again.

An update that changes only the jobs of pipelines (`jobs` in `status.ci`, in
its companions and in `status.autopilot.releases`) is of kind `ci`, every few
seconds while a pipeline runs. `GET /api/v1/events` does not send it, so no
view loads again for it: only the live map's own stream takes it.

`api.ts` keeps the session state and helpers around it (`loginURL`,
`chatPostError`), no fetches. `session.projects` is the rail's project list,
which `App.vue` loads; the Metrics page takes the names of its project filter
from it.

**Research pages with seeded data.** The research pages need a research
database and `AgentResearch` objects. For development, a local Postgres
with seeded results stands in for real runs:

```sh
make test-db          # Postgres 17 in docker on 127.0.0.1:55432
make research-seed    # database ai_operator_dev: migrated as research_owner
                      # (granting research_reader), seeded from hack/research-seed.sql
kubectl apply -f hack/research-dev.yaml   # the matching AgentResearches (CRDs: make install)
export AI_OPERATOR_UI_RESEARCH_DB_USER=research_reader AI_OPERATOR_UI_RESEARCH_DB_PASSWORD=reader
# uncomment the research section of hack/ui-dev.yaml, then
make run-ui
```

The seed (namespace `research-dev`) has:

* `morning-news`: two news flash runs that share two URLs, so the latest
  marks only its other items *new*;
* `heat-pumps`: a deep report with every block type;
* `hostile`: a stored result with raw HTML and `javascript:` links, as if
  written behind the validator's back. Its page must show *Result withheld*.
* agent calls of project `dev` for the [Metrics](web-ui.md#metrics-tab-in-detail) tab: milestone 4
  with its spec, pilot and retro calls, #77 over two runs (an opus step with
  a haiku subagent and a context series, a resumed step, a cursor review
  with an estimated cost, a cursor fix without a cost), #78 with a run from
  before token tracking, and a chat turn without a milestone. The tab is on
  the stream of an AgentProject `dev` in `research-dev`
  (`…/projects/research-dev/dev?tab=metrics`).
* Desk milestones for the dashboard and the milestone pages (snapshot rows
  in `desk_milestones`): in project `dev` two done ones (`%3`, old and
  without agent calls, so it shows no spend, and `%4` with a retrospective
  and three follow-ups: open, opened as an issue, dismissed) and `%5`
  (running, no active issue); in project `web` `%2` running (5 issues, 2
  merged) and `%3` paused for #41, with run, merge and pause events and
  agent calls, so wall, agent and paused time and cost show. The lists
  need AgentProjects `dev` and `web` in `research-dev` (the operator need
  not run). A milestone's state in work comes from its live tasks, and the
  seed has none: *Recently done* lists `%3` and `%4`, while the open ones
  stay out of *In progress* (a snapshot row without tasks is in no work)
  and open by URL from the snapshot as `planned`
  (`…/projects/research-dev/web/milestones/2`). Running, paused and
  waiting rows, the strip's counts and *Working now* need spec tasks with
  autopilot status, e.g. an operator on a kind cluster.
* lessons proposals (`lesson_proposals`): an open one in `dev` with its
  count so far, and in `web` a dismissed one and an accepted one of each
  verdict with its counts.

The data is dated to the latest 08:00 UTC, so the pages look fresh, and
`make research-seed` replaces it when run again. Apply
`hack/research-dev.yaml` only where the operator does not run, since it
would start runs for these researches. The UI logs in as the reader, so the
pages go through the same SELECT-only grants as in the cluster. The
passwords are fixed (`owner`, `reader`, `chat`) and meant for this loopback
database only.

**Desk chat.** `make research-seed` also creates the chat writer
`research_chat_writer`. With the research section uncommented,
`export AI_OPERATOR_UI_CHAT_DB_USER=research_chat_writer
AI_OPERATOR_UI_CHAT_DB_PASSWORD=chat` turns on the chat section of task
pages; posts go through the same row-level security as in the cluster. No
operator reads this database, so posted messages stay *waiting*: insert
agent rows (`role = 'agent'`, `reply_to` the user row) as `postgres` to
see replies.

**A one-off's live states without an operator.** Start a one-off from the
form (uncomment `namespace` and `allowCreate` in `hack/ui-dev.yaml`; the
form needs an AgentProject with `spec.research.writerSecret` in
`research-dev`), then
patch its status by hand to walk through the phases:

```sh
kubectl -n research-dev patch agentresearch q-… --subresource=status --type=merge \
  -p '{"status":{"phase":"Waiting","waiting":{"engine":"claude","until":"2026-10-29T14:00:00Z"}}}'
kubectl -n research-dev patch agentresearch q-… --subresource=status --type=merge \
  -p '{"status":{"phase":"Running","waiting":null,"run":{"startedAt":"2026-10-29T14:00:00Z","engine":"claude","model":"opus","reason":"chosen: claude/opus"}}}'
```

## Checks

The `raw-scroll` check of `npm test` is described in
[Scrolling and order](#scrolling-and-order).

Playwright checks the built Desk in Chromium (`web/e2e`). It runs every
route at 375×812, 768×1024 and 1280×800 px.

The checks come in two sets:

- **Journey set**: the critical user journeys at 1280 px, about 25 checks
  tagged `@journey` with `journeyAt(width)` from `web/e2e/journey.ts`, then
  the checks whose lines changed in `web/e2e/*.spec.ts`, at every width
  (`npm run e2e:changed`, `web/scripts/e2e-changed.mjs`). The CI `web:check` job
  runs it on merge requests that change the web UI. A check joins the
  journeys when its failure would block the owner's daily loop, not for
  coverage. A changed line selects the test or `describe` declared closest
  above it; a line above a file's first test selects the whole file. Changes
  to fixtures and helper files outside the specs select nothing: the nightly
  full set covers them.
- **Full set**: every check at every width. CI runs it when a merge request
  changes `web/playwright.config.ts` or `.gitlab-ci.yml`, in the nightly `main`
  pipeline (schedule `nightly-full`), on pipelines started by hand, and with
  `FORCE_CI_ALL=true` or `[ci-all]` in the commit message. A push to `main`
  runs no browser checks: its tree is the one the merge request tested.

```sh
make ui-e2e                  # make ui, install Chromium, npm run e2e
make ui-e2e-journey          # make ui, install Chromium, npm run e2e:journey
cd web && npm run e2e        # against the current web/dist/app
cd web && npm run e2e:journey   # the journey set only
cd web && npm run e2e:changed   # the tests changed since origin/main
cd web && npx playwright test -g inbox   # one route
```

Checks of two worktrees at the same time need a port each, or both test the
build that was served first: set `E2E_PORT` (4173 by default) for one of them.

In agent pods, ai-operator's agents run the `agent-web` image: the agent
image plus Chromium, its system libraries and fonts, and `cwebp`. So
`make ui-e2e`, `make ui-e2e-journey` and `make docs-screenshots` run there,
and `npx playwright install chromium` downloads nothing
(`PLAYWRIGHT_BROWSERS_PATH=/opt/ms-playwright`). `PLAYWRIGHT_VERSION` in
`Dockerfile.agent-web` is bumped together with `@playwright/test`: `npm test`
fails when they differ, and Renovate bumps both in one merge request. See
[Releasing](releasing.md) for how the image is built.

The last build step of `Dockerfile.agent-web` opens a page with text in the
installed Chromium, headless and as uid 1000. A missing library, font or
browser fails the build, so such an image is not published. No merge request
builds the image; `npm test` only checks that the step is there, comes last
and does not swallow a failure.

When Chromium does not start in an agent pod, first see which image the pod
runs. From inside the agent container:

```sh
echo "$PLAYWRIGHT_BROWSERS_PATH"   # /opt/ms-playwright
ls /opt/ms-playwright              # chromium-<revision>, chromium_headless_shell-<revision>, …
```

An empty variable and a missing directory mean the plain agent image: the
project's `spec.agents.image` does not name `agent-web`. With access to the
cluster, compare the image the pod asks for with the digest it runs:

```sh
kubectl -n <namespace> get pod <pod> -o jsonpath='{range .spec.containers[*]}{.name}{"\t"}{.image}{"\t"}{.imagePullPolicy}{"\n"}{end}'
kubectl -n <namespace> get pod <pod> -o jsonpath='{range .status.containerStatuses[*]}{.name}{"\t"}{.image}{"\t"}{.imageID}{"\n"}{end}'
```

An agent reports it on an issue, with the error message and these facts.

On a local machine, Chromium needs system libraries and fonts. Install them
once with `npx playwright install-deps chromium` (as root). Without fonts,
text has no width and every check fails as "hidden". `npm run e2e`
type-checks `web/e2e` with `web/e2e/tsconfig.json` first.

How it works:

- **Server.** `web/e2e/serve.mjs` is a static server with no dependencies.
  It serves `web/dist/app` like the Go server does: files as they are, any
  other path as `index.html`. It sends the same security headers. The CSP
  comes from `web/e2e/csp.txt`, and the Go test
  `TestCSPMatchesBrowserChecks` fails when that file and
  `contentSecurityPolicy` differ. Change both together.
- **Fixtures.** The browser never reaches an API. `page.route` answers
  `/api/v1/*` from `web/e2e/fixtures`, TypeScript values typed with
  `web/src/types.ts` and the generated views, so a changed view breaks the
  type-check. There is one module per API area (`overview.ts`, `rail.ts`,
  `session.ts`, `stream.ts` for the project, milestone and issue pages,
  `task.ts`, `spend.ts`, `research.ts`); `fixtures/index.ts` maps each path
  to its answer, or to a function of the query. They describe one project,
  `team-a/shop`: milestone %14 is paused on #281's question (release rows,
  prompts, companions, pauses, a retrospective), %12 is running, and
  `shop-281-implement` is the task page's case. Text written by agents and
  people carries markdown (bold, lists, links). A path without a fixture answers 404 and fails the
  check, naming the path. `/api/v1/events` answers an empty event stream, `/api/v1/map/events` the map of `e2e/fixtures/map.ts`.
  The browser's clock is fixed at 2026-11-10 12:00 UTC.
- **Checks.** For each route and width (`web/e2e/desk-routes.spec.ts`; the
  shared routes and helpers are in `web/e2e/desk.ts`, and each other
  `desk-*.spec.ts` file checks one area):
  - the page and the content pane (`main` in `App.vue`) do not scroll
    sideways (`scrollWidth` equals `clientWidth`)
  - no CSP violation (`securitypolicyviolation` events and CSP console
    errors)
  - no request to another origin (such requests are also aborted)
  - no uncaught error

  Every named route has a case; routes with tabs have one
  per tab (`stream-milestone-pilot`), and the research page one per view
  (`research`, `research-report`), and the task and issue pages one per
  task tab (`task-details`, `issue-chat`). To check a new route, add it to `routes` with a `ready` condition and add
  the fixtures its requests need. The checks run with the system in light
  mode; `overview-dark` sets `colorScheme: 'dark'` for dark screenshots, and
  one more check switches the scheme on an open page and expects the dark
  tokens and back ([design.md](design.md#desk-styles)).

  The phone shell ([design.md](design.md#desk-styles), *Phones*) has
  checks of its own at 375 px: the mobile bar stays under 70 px high on Not
  found and on an empty research list, and the inputs of the task's Chat
  tab (the chat composer's among them) and the stream search compute to at
  least 16 px, while the composer and the search stay under 16 px at
  1280 px. On the overview, the Inbox and the task page's Overview and Chat
  tabs no visible
  `button`, `[role=button]` or `input` is under 44 px high
  (exceptions in the check's `hitAllowlist`, with a reason), and at
  1280 px a plain `button` stays under 44 px. The `bottom bar …` cases check the
  [bottom bar](#navigation): the count, each item's 44 px, that each link
  navigates and gets `aria-current` and *Projects* opens the sheet; no
  *Research* with a features answer without it; that the issue page's end
  is above the bar once scrolled down; and that the bar hides while the
  task composer has the focus (`bottom-bar@375.png`,
  `bottom-bar-end@375.png`, `bottom-bar-typing@375.png`). `rail sheet stays
  the aside` checks there is no bar at 768 and 1280 px.

  The `task tabs …` cases open the task and the issue page at 375 and
  1280 px: the header's eyebrow is the phase, once, with no health line;
  its meta line comes before the tabs, shows step,
  result and activity and is no wider than its box (at 375 px the long
  step is clamped and opens on tap), *Overview* is current with the open
  questions' count and the
  run summary as its first section, each other tab is one tap away and
  sets `?tab=`, and `#live-transcript` without `?tab=` opens *Live*
  (`task-tabs-task@375.png`, `task-tabs-issue@1280.png`).
- **Known overflow.** `web/e2e/known-overflow.ts` lists the
  `route@width` cases that scroll sideways today, with the issue that fixes
  them and the measured px.
  They run as expected failures (`test.fail()`). A slice that fixes one
  removes its entry: Playwright fails a listed case that passes, and an
  unlisted case that overflows.
- **Accessibility.** Each route's check at 375 px and at its widest size
  (1280 px, or 1180 px for the edge routes) also runs axe-core
  (`@axe-core/playwright`) with the WCAG 2.2 A and AA tags (`wcag2a`,
  `wcag2aa`, `wcag21aa`, `wcag22aa`); no other rule is gated and none is
  turned off. Routes without a `colorScheme` of their own get one more check
  at the widest size in dark, `<route>@1280-dark`. A violation fails with
  `rule id: target selectors`. `web/e2e/known-a11y.ts` lists the checks
  that fail today, `"<route>@<width>[-dark]"` → the issue that fixes them,
  the requirement and the rule ids (`… R6: color-contrast`). A listed check
  must find exactly those rules, and then runs as an expected failure
  (`test.fail()`), after the overflow and CSP checks of the same case have
  passed. A slice that fixes a rule removes it there. Both known lists use the
  key and issue-link checks of `web/e2e/knownKeys.ts`
  (`web/test/knownKeys.test.mjs`). The milestone behind it is
  [Desk: works by keyboard and screen reader](../specs/desk-accessible.spec.md).
- **Screenshots.** Each check takes a full-page screenshot to
  `web/e2e-results/screenshots/<route>@<width>.png`, even when it fails.
  The HTML report is in `web/e2e-results/report`, and traces of failed
  checks are in `web/e2e-results/output`.

  In CI the `web:check` job keeps `web/e2e-results/` for two weeks, also when
  it fails ("Desk screenshots" on the merge request). UI merge requests
  link the 375 px and 1280 px screenshots; the journey set takes 1280 px
  only, so take the 375 px ones with `make ui-e2e` or a `[ci-all]` push.

### Docs screenshots

The screenshots in these docs and the README
(`docs/assets/screenshots/*.webp`) come from the same fixtures:

```sh
make docs-screenshots        # make ui, then render and convert (needs cwebp)
```

`web/e2e/docs.shots.ts` (config `web/playwright.docs.config.ts`, not part of
`npm run e2e`) opens each page at 1440×900 px with device scale 2 and the
clock fixed at the fixtures' `now`, saves PNGs to `web/e2e-results/docs`,
and `cwebp` turns them into 1920 px wide WebP. It answers the API like the
checks do and renames the fixtures' user and long test project to `sam`
and `storefront`, so the docs show plausible names. Everything is invented:
no real projects, users or tokens. Re-run it after a visible Desk change and
commit the WebP files that changed. `cwebp` is present in agent pods.

## Scrolling and order

Every Desk page has **one vertical scroller, the page body**. The page header
and the tab row may stay above it. Nothing inside the page body gets its own
vertical scroll: no card, pane, chat or log with `overflow-y-auto`,
`overflow-auto` or a height cap. Long content is cut with *Show more* or
*Show older*, never put in a box. Sideways scroll (`overflow-x-auto`) of wide
tables and the Timeline is fine. Chats and growing lists read from the top:
the text box first and not pinned, newest first, 20 entries, *Show older* at
the bottom; logs stay oldest first (see
[desk-chat-feed.spec.md](../specs/desk-chat-feed.spec.md)).

The allow-list is by element. Put `data-scroll="<kind>"` on the tag that
scrolls, or select it in scoped CSS with `[data-scroll=…]`:

| Kind | What it is |
|---|---|
| `page` | The page scrollers: `App.vue`'s `<main>`, the Overview tab bodies, the Stream tab bodies |
| `menu` | A dropdown or context menu |
| `listbox` | A list box, such as the Composer's reference list |
| `palette` | The search palette |
| `rail` | The app's nav rail |
| `sheet` | A slide-over sheet |
| `dialog` | A dialog |
| `panel` | The page's context column (*Now & next*, the live map's panel), a sheet below 1180 px |
| `textbox` | A text box growing with its text |

The `raw-scroll` check of `npm test` lists every other vertical scroll
(`overflow-y-auto`, `overflow-y-scroll`, `overflow-auto`, `overflow-scroll`,
with variants, and the same CSS declarations). It is **enforced**: each hit
prints as `file:line raw-scroll (see docs/contributing/web-ui.md#scrolling-and-order)`
and fails the test. The browser check `innerScrollers(page)` (`web/e2e/desk.ts`)
lists the elements that scroll on their own on a rendered page;
`desk-one-scroll.spec.ts` asserts it is empty on the plan, issue, problem and
task pages.

**The one exception is the [live map](#live-map)** (`/map`). It does not
scroll at all: the wheel and two fingers zoom, dragging moves. Nothing in a
card scrolls either; long text is cut and links to its page. The panel beside
the map scrolls like every context column.

## Bundle budget

The initial JS plus CSS of the Desk is at most 250 kB gzipped (zlib level 9).
Initial is what a cold load fetches before the first route renders: the entry
`<script type=module>`, its `modulepreload`s and the stylesheets linked from
`web/dist/app/index.html`. Every routed view is lazy-loaded
(`() => import('./views/X.vue')` in `web/src/main.ts`) and is its own chunk
in `web/dist/app/assets`. Only `App.vue` (the shell) and `SignIn.vue` are in
the initial bundle, with what they import.

`make ui` runs `npm run budget` (`web/scripts/bundle-budget.mjs`) after the
build, so the CI `web:check` job enforces it. It prints
`initial: X kB (JS a, CSS b), cap: C kB` and fails above `capKB` in
`web/bundle-budget.json`.

- 2026-11-11, before Nuxt UI: 51.9 kB (JS 48.7, CSS 3.2).
- 2026-11-11, with Nuxt UI and Tailwind (`measuredKB`): 101.8 kB (JS 89.6,
  CSS 12.2). The biggest parts are the Vue runtime, `<UApp>`'s providers
  (Reka UI, tailwind-variants) and the bundled icons; the cap is
  min(250, 101.8 × 1.3) = 132.3 kB.
- 2026-11-11, with the rail sheet (#312): 120.5 kB (JS 106.0, CSS 14.5).
  `USlideover` is loaded on phones only (`defineAsyncComponent` in
  `App.vue`); imported statically it made 136.8 kB. Even lazy, the parts
  of the Vue runtime and `@vueuse/core` it uses (Teleport, Transition)
  land in the shared initial chunks, since a module is not split across
  chunks. Later sheets and `UModal` reuse them.
- 2026-11-13, with the version line, the Costs tab and the ⌘K shell wiring
  (Desk polish R3 to R7): 132.3 kB (JS 113.0, CSS 19.2), up from 129.3 kB.
  The palette itself (`SearchPalette.vue`, `UCommandPalette`) is lazy and not
  in it; the cap stays at 132.3 kB.
- 2026-11-20, the shell on `UDashboardGroup`, `UDashboardSidebar` and
  `UDashboardPanel` (#624): 134.7 kB (JS 114.9, CSS 19.8), up from 131.9 kB.
  Only the group is static; the panel, the sidebar, `UButton`, `UTooltip`
  and the bottom bar are lazy. Even so, the sidebar's `localStorage` state
  (`useStorage`) and the dashboard context land in the shared initial
  chunks. The cap rose to 134.8 kB, logged in the steering log of
  `docs/specs/desk-one-look.spec.md`.
- 2026-11-20, the rail on `UNavigationMenu` (#625): 135.9 kB (JS 115.1,
  CSS 20.8). `RailNav.vue` stays lazy; the stylesheet gains the theme
  classes of `UNavigationMenu`, `UChip` and `UProgress`, and the icon set
  gains the rail's icons. The cap rose to 136.0 kB, logged there too.
- 2026-11-23, the New plan route (#757): 141.8 kB (JS 117.9, CSS 23.9), up
  from 141.7 kB at the cap. The view is lazy; its route record, route name
  and breadcrumb are in the initial chunk. The cap rose to 141.9 kB and the
  raise was reported on its merge request.
- 2026-11-24, local times in plain server text (#774, R4 and R5 of the
  local-times milestone): 141.91 kB, up from 141.79 kB. `LocalText.vue` is
  a lazy chunk, but its name is in the preload lists of the routes that
  use it, and `absTime` in `format.ts` gained seconds and the zone name. The
  cap rose to 142.0 kB and the raise was reported on its merge request.
- 2026-11-25, the Overview Cockpit (#791, R16 of the Cockpit milestone):
  142.1 kB, up from 141.9 kB. The views stay lazy. `Cockpit.vue`, which was
  only in the project page's chunk, is now shared with the Overview, so it
  and the Reka UI parts it uses become chunks of their own, and their names
  go into the preload lists in the entry chunk. The cap rose to 142.2 kB and
  the raise was reported on its merge request.
- 2026-11-25, the notification settings and the Notifications dialog
  (#797, R4 and R5 of the Desk notifications milestone): 142.8 kB, up from
  142.2 kB at the cap. The dialog (`NotifySettings.vue`, `UModal`,
  `USwitch`) and its category labels are lazy and load on first open. The
  settings (`notify.ts`, about 0.2 kB) are in the entry chunk, since the
  shell filters notifications by category. The new lazy entry also makes
  the bundler regroup shared Reka UI modules: `CollectionSlot` moves into
  the entry chunk and `usePrimitiveElement` becomes an initial chunk of its
  own (about 0.4 kB). Loading `UModal` or `USwitch` lazily inside the
  dialog did not avoid it. The cap rose to 142.9 kB and the raise was
  reported on its merge request.
- 2026-11-25, subscribing to Web Push (#809, R5 of the Desk push
  milestone): 143.0 kB, up from 142.87 kB. `push.ts` is lazy and comes
  with `deskWorker.ts` and the Notifications dialog; the push routes
  (`pushRoutes` in `client.ts`) and the shell's push start and in-tab
  guards are in the initial chunks.
  `push.ts` takes the routes as an argument: importing `client.ts` there
  split Vue's reactivity into an initial chunk of its own (+1.1 kB). The
  cap rose to 143.1 kB and the raise was reported on its merge request.
- 2026-11-26, attachments in the plan chat (#835, R6 of the plan
  attachments milestone): 143.13 kB, up from 143.07 kB. The picker, the
  upload call (`planUpload.ts`) and the checks are lazy with the plan chat;
  the `i-lucide-paperclip` icon is in the bundled icon set of the entry
  chunk (about 0.06 kB), and `post` sends a `FormData` body as multipart.
  Dropping `useFileUpload` for an input made off the page, the chip icons
  and new utility classes saved 0.1 kB. The cap rose to 143.2 kB and the
  raise was reported on its merge request.
- 2026-11-26, attachments on the New plan page (#837, R8): about 143.2 kB,
  0.0 kB over the cap. The page only imports the lazy picker and
  `planNewSubmit.ts`; the overshoot is chunk regrouping in the shared
  initial chunks. The cap rose to 143.3 kB and the raise was reported on its
  merge request.
- 2026-11-26, the Loose issues tab (#852, R8 of the loose issues
  milestone): 143.8 kB, 0.5 kB over the cap. The tab and its two `UTable`s
  load lazily with the project page, but the theme classes of `UTable`
  (row selection, hover and the loading bar) go into the global stylesheet
  (about 0.3 kB). The milestone requires `UTable` for both tables. The cap
  rose to 143.9 kB and the raise was reported on its merge request.
- 2026-11-26, the tier badge on the Issues table and the issue page (#868,
  R4 of the four tiers milestone): 143.907 kB, 7 bytes over the cap (main
  measured 143.898). The badge and its label load lazily with those routes
  and add no chunk; the overshoot is the entry's preload map, whose chunk
  hashes changed and compress 9 bytes worse. The cap rose to 144.0 kB and
  the raise was reported on its merge request.
- 2026-11-27, the Overview's Projects tab (#899, R5 of the milestone
  "Desk: Milestones and Issues first, a Timeline tab, and what each
  project builds"): 144.007 kB, 7 bytes over the cap (main measured
  143.991). `ProjectCards` loads lazily in the Dashboard chunk. The
  overshoot is the entry's preload map: the Dashboard chunk gains four
  dependencies (`Badge`, `Progress`, `RelTime`, `milestoneRows`) and new
  hashes. The cap rose to 144.1 kB and the raise was reported on its merge
  request.
- 2026-11-28, the new-version offer (R2 of the milestone "Desk: a reload
  offer when a new version is running"): 144.443 kB, the cap rose to 144.5
  kB. The offer is lazy; the cost is the `UBanner` theme classes in the
  global stylesheet and the preload map. That is 0.2 kB more than the
  milestone's decision 6 allows (0.3 kB); see
  [the spec](../specs/desk-reload-new-version.spec.md).
- 2026-12-01, the dialog header rule (#918, R5 of the milestone "Desk:
  on/off switches and pill switches that look right on phones"): main
  measured 144.496 kB, 4 bytes under its cap, and the one phone rule in
  the global stylesheet makes it 144.528 kB. Nothing else in the global
  stylesheet could be cut without changing a phone rule, so the raise is
  reported here for the owner to review. The cap rose to 144.6 kB.
- 2026-12-02, the stuck milestone's notification (#936, R5 of the milestone "A
  flaky red MR gets its jobs run again"): main measured 144.586 kB, 14
  bytes under its cap, and the new Inbox kind's notification text and
  route (`inboxNotify.ts`, `inboxRoute.ts`, both in the shell) make it
  144.607 kB; the pause card's `retryJobs` button (`pauseCard.ts`) then
  144.659 kB. The text already shares the problem case. The raise is
  reported here for the owner to review. The cap rose to 144.7 kB.
- 2026-12-03, the Dependencies rail badge (#970, R8 of the milestone
  "Renovate merge requests that are harmless or need a small fix get
  merged"): main measured 144.663 kB. The row menu's chunks in the route
  map make it 144.695 kB, and the waiting count passed from the Inbox
  load to the rail (`App.vue`, `RailNav.vue`, `railItems.ts`, all in the
  shell) 144.744 kB. The Inbox and Dependencies badges share one helper,
  and the menu posts through the existing `checkDependencies`. The raise is
  reported here for the owner to review. The cap rose to 144.8 kB.
- The cap only drops. A change that breaks it is reported, not answered by
  raising it.

**Route chunks.** A route listed under `routes` in `bundle-budget.json` is
checked on its own: the JS and CSS its view loads beyond the initial set.
`vite.config.ts` writes Vite's build manifest
(`web/dist/app/.vite/manifest.json`), and the script follows the view's
entry (`entry`, e.g. `src/views/Costs.vue`) through its static and dynamic
imports, transitively, stopping at chunks of the initial set, and adds their
CSS. It prints `route <name>: X kB (JS a, CSS b), cap: C kB` and fails above
the route's `capKB`. The manifest is the build's own record of the chunk
graph, so hashed names and chunks Vite splits off for sharing count without
a glob; a chunk shared with another lazy view counts for both. The manifest
is embedded and served like any built file; it names only chunks the app
loads anyway.

- `costs` (`/costs`): cap 120 kB (decision 15 of
  [the Costs page spec](../specs/costs-page.spec.md)). 2026-11-12, before
  Chart.js (#363): 43.7 kB (JS 43.7, CSS 0.0), mostly `USelect` (22.8) and
  the kit's helpers. 2026-11-12, with Chart.js 4 and *Spend over time*
  (#364, `measuredKB`): 104.7 kB (JS 104.7, CSS 0.0); the 61 kB added are
  mostly Chart.js (bar controller, category and linear scales, tooltip),
  then `vue-chartjs`, the wrappers and `DataList`. The cap stays at min(120, 104.7 × 1.3) = 120 kB. The initial
  bundle did not grow (129.4 kB before, 129.3 kB after): Chart.js and the
  wrappers are imported by `Costs.vue` only. 2026-11-12, with *This month*
  (#365): 110.7 kB (JS 110.7, CSS 0.0), 6.0 kB more for the line
  controller, line and point elements, `LineCompare.vue` and the month
  shaping; the initial bundle stays at 129.3 kB. `measuredKB` keeps the
  first chart slice's figure, the one the cap was set from. With *Where it goes*
  (#366): 112.0 kB, 1.3 kB more for `HorizontalBars.vue` and the breakdown
  shaping (it uses the bar controller already registered). With *Tokens*
  (#367): 113.0 kB, 1.0 kB more for the mixed bar and line chart and the
  token shaping. Final (#372, R17): 117.1 kB (JS 117.1, CSS 0.0), the initial
  bundle 129.1 kB; the cap stays 120.
  2026-11-19, `/metrics` (`src/views/Metrics.vue`) at 120.0 kB on main;
  with the *Pauses* section (#606, `MetricsPauses.vue`, `metricsPauses.ts`,
  `pauses.ts`): 123.3 kB. The section is required by
  the Metrics page milestone (R15) and cannot fit under
  120, so the cap was raised to 124 kB and the raise reported on its merge
  request. With the *Code* and *Flow* sections (#608, R14, `MetricsCode.vue`,
  `MetricsFlow.vue`, `metricsCode.ts`, `metricsFlow.ts`): 125.0 kB, the cap
  raised to 126 kB on the same grounds and reported on its merge request.
  2026-11-20, with the theme switch in the rail (#623, `UTabs`): 126.6 kB.
  `UTabs` shares `UAvatar`, `useId` and `useDirection` with `USelect`, and
  Vite splits them into chunks of their own, which compress worse. The cap was
  raised to 127 kB, logged in the
  [Desk one-look spec](../specs/desk-one-look.spec.md#steering-log).
  2026-11-21, with the account menu in the rail (#670, `UDropdownMenu` in
  `RailNav.vue`): 176.9 kB, up from 176.4. Leaving out `UAvatar` changes
  nothing; the menu regroups shared Reka UI chunks the route loads. The cap
  was raised from 176.7 to 177.0 kB and the raise reported on its merge
  request. With the tab toolbar on *Where it goes* (#672, R2 of the header
  and tabs milestone, `UDashboardToolbar`): 177.5 kB. The toolbar is
  required there, so the cap was raised to 177.6 kB and the raise reported
  on its merge request.
  2026-11-23, with the New plan page (#757, R6 of the plan-anywhere
  milestone): 178.4 kB. Its project picker is a `USelectMenu`, which the
  milestone requires. Shared with `PlanNew.vue`, the menu and its Reka UI
  combobox move out of the Metrics chunk into chunks of their own, which
  compress worse. The cap was raised to 178.5 kB and the raise reported on
  its merge request.
  2026-11-25, with the Overview Cockpit (#791, R16 of the Cockpit
  milestone): 178.9 kB. The Overview's Cockpit (`USwitch`, `UInput`,
  `UCollapsible`) and its panel (`StatTile`, `EngineUsage`) share chunks with
  the Metrics page, and Vite splits `Label`, `useTypeahead` and the line
  formatters into chunks of their own, which compress worse. The milestone
  requires the Cockpit there, so the cap was raised to 179.0 kB and the raise
  reported on its merge request.
  2026-12-23, with the *Prompt versions* and *Review findings* sections
  (#1161, R4 and R5 of the milestone "Record review findings and prompt
  versions to measure prompt changes", `MetricsVersions.vue`,
  `MetricsFindings.vue` and their helpers): 179.7 kB, up from 177.8. Both
  reuse components the route already loads. The milestone requires them
  there, so the cap was raised to 179.8 kB and the raise reported on its
  merge request.
  2026-12-23, with chart.js 4.6.3: the Metrics route needs 181.7 kB, up from
  179.2 kB with 4.6.2 and the same other packages. The growth is the
  library's own code, mostly bug fixes. The owner approved raising the
  route's cap to 182 kB.
  2026-12-23, with the *Needed you* section (#1184, R9 of the milestone
  "Learn from every case that needs the owner and handle simple ones
  alone", `MetricsCases.vue`, `metricsCases.ts`): 182.7 kB, up from 181.8.
  It reuses components the route already loads. The milestone requires it
  there, so the cap was raised to 182.8 kB and the raise reported on its
  merge request.
  2026-12-29, with the parts that load on their own (#1263): 177.4 kB, down
  from 182.1, the cap unchanged. The parts alone needed 183.3 kB. The bundler
  had kept four Chart.js scales the Desk does not register, since their
  classes read a property when they are created. `shakeChartScales` in
  `web/vite.config.ts` marks these reads pure. If the route grows by about
  6 kB with a new Chart.js, check that its patterns still match. Merging
  repeated code hardly helps here, as gzip already folds it.
  2026-12-29, the Metrics page in four tabs ([its
  spec](../specs/metrics-tabs.spec.md)): 213.8 kB, up from 177.3. Most of
  it is no new download: `RouteTabs`' `UNavigationMenu` and `UTooltip`, about
  21 kB with what they share, are loaded by the shell on every page already,
  but not in the initial set. The rest is `SwipeTabs`, the time figures and
  the tiles. The figure counts all four tabs; *Cost*, *Speed* and *Quality*
  are chunks that load when they open. The tabs need this, so the cap was
  raised to 214 kB and the raise reported on the merge request.
  2026-12-30, with the [live map](#live-map): 215.5 kB, up from 214.0. The
  Metrics page loads nothing new. The map shares `UPopover`, `Badge` and the
  engine meters with the shell and Metrics, so Vite splits them into chunks of
  their own, which compress worse. The cap was raised to 215.7 kB and the
  raise reported on the merge request. The initial set measured 133.9 kB, up
  from 132.8. With the map's panel both stay under their caps: 134.4 kB and
  215.5 kB. A new lazy chunk that uses `UCollapsible` but not
  `UNavigationMenu` splits a chunk of the shell in two and costs the Metrics
  figure 0.8 kB, which is why the panel loads as one chunk.

The quiet-look series ([its spec](../specs/desk-quiet-look.spec.md#steering-log),
four milestones, 2026-12) raised no cap. Across its merge requests the
initial set measured 131.0 to 131.3 kB against the 144.8 kB cap, and
`costs` 177.9 kB against 179.0 kB, so `web/bundle-budget.json` has no
note from it.

## UI kit

The Desk's controls are [Nuxt UI](https://ui.nuxt.com) 4 components with
[Tailwind](https://tailwindcss.com) 4 utilities, in the plain Vite app (not
the Nuxt framework). The packages are pinned in `web/package.json`; the
Vite plugin is `ui()` from `@nuxt/ui/vite` in `web/vite.config.ts`, and
`App.vue` wraps the app in `<UApp>`. Views moved to the kit use components
and utilities and drop their scoped CSS, except what utilities cannot
express.

**The rule: Nuxt UI first.** Use a Nuxt UI component whenever one fits, even
if the look is a small compromise. Write a custom component only when
nothing in Nuxt UI fits, and list it below with the reason. `web/src/ui/`
holds what Nuxt UI lacks. The `raw-control` rule of the
[conventions check](#conventions-check) (`npm test`) fails on a raw
`<button>`, `<select>`, `<textarea>`, `<progress>` and
`<input type="checkbox|radio|range">` in a `.vue` file; its `skip` list is
the files of the custom components that must render one. Every page and
control also follows the [accessibility rules](accessibility.md) (landmarks,
headings, focus, the announcer) and keeps the axe check green.

### Custom components

| Component | File | Why Nuxt UI does not cover it |
| --- | --- | --- |
| [DataList](#datalist) | `web/src/ui/DataList.vue` | Shows cards below 760 px; `UTable` has no card layout. |
| [RouteTabs](#routetabs) | `web/src/ui/RouteTabs.vue` | Wraps `UNavigationMenu` for `?tab=` links: explicit active tab, in-strip scroll and reveal of the active tab. |
| [SwipeTabs](#swipetabs) | `web/src/ui/SwipeTabs.vue` | Nuxt UI has no swipe or pager component; switches a RouteTabs row's tabs by touch swipe. |
| [Truncated](#truncated) | `web/src/ui/Truncated.vue` | Cuts long text and shows the whole of it on demand; no Nuxt UI component does both. |
| `useBackClose` | `web/src/ui/useBackClose.ts` | Lets the Back button close a [sheet](#sheets); Nuxt UI overlays do not touch history. `sheetOpen` tells whether one is open. |
| `useKeyboardInset` | `web/src/ui/useKeyboardInset.ts` | Lifts the [composer](#composer) above the phone keyboard; Nuxt UI has no such helper. |
| Charts | `web/src/ui/charts/` | [Charts](#charts) draw with Chart.js; Nuxt UI has no chart component. |
| BottomTabBar | `web/src/ui/BottomTabBar.vue` | The phone's [bottom bar](#navigation); Nuxt UI has no bottom tab bar. |
| [DeskChat](#deskchat) | `web/src/ui/DeskChat.vue` | Renders `UChatMessage` and `UChatPrompt`; Nuxt UI has no newest-first chat with a state line, *Show older* and a kept page position. |
| [Timeline](#timeline) | `web/src/ui/Timeline.vue` | Draws issue bars on a time axis with sticky row labels and a now line. Nothing in Nuxt UI draws a time axis, and Chart.js draws on a canvas that keyboard users cannot reach. Every bar is a link named with its state. |
| [MapCanvas](#live-map) | `web/src/ui/MapCanvas.vue` | The [live map](#live-map)'s camera: zoom, move and fly between cards that are links. Nothing in Nuxt UI zooms. |
| [The map's cards](#live-map) | `web/src/map/MapCardView.vue` and the `Map*.vue` beside it | Folders, sheets, slips, diamonds and circles that say more the more room they have, `MapSeal.vue`, their outlines, which an icon of one colour cannot show with a state in them, and `MapRing.vue`, a ring with a part per CI job: `UProgress` is a bar with one value and one colour. `MapWork.vue` is the large card of an issue at work, laid out for a room in pixels that decides what it says, and `MapSteps.vue` its five steps: `UStepper` is a control with buttons and panels and needs more room. `UCard` has one form and one size. Buttons and icons in them are Nuxt UI's. |
| [`LessonWeeks`](#lessons) | `web/src/components/LessonWeeks.vue` | A small SVG with a bar per week and a line where a lesson went live. Nothing in Nuxt UI draws a chart, and a dozen bars and one line do not need Chart.js in this route. |
| `LocalText` | `web/src/components/LocalText.vue` | Prints server text with each UTC time as a local `<time>`; no Nuxt UI component renders `<time>` parts inside text. |

### Adding a custom component

1. Check Nuxt UI first, including its dashboard, page and navigation components.
2. Put the component in `web/src/ui/`.
3. Add a row to the table above with the reason Nuxt UI does not fit.
4. Add its file to the `skip` list of `raw-control` in
   `web/test/conventions.test.mjs` only if it must render a raw control.

The `skip` list is empty today: every component above renders Nuxt UI
controls or none. `conventions: skip entries exist` fails on an entry whose
file is gone, and `raw-control is enforced on views` on a skipped view.

### Page skeleton

Every page has the same frame, from the outside in (decisions 3 to 6 of
[the one-look spec](../specs/desk-one-look.spec.md)):

1. **Shell** (`App.vue`). `UDashboardGroup` holds the `UDashboardSidebar`
   with the rail (`components/RailNav.vue`, a vertical `UNavigationMenu`)
   and the `UDashboardPanel` with the routed view. From 760 px the sidebar
   is a collapsible column; below, it is the rail [sheet](#sheets), the
   page has the mobile bar on top and the custom
   [bottom bar](#navigation) at the bottom. Details in
   [Navigation](#navigation).
2. **Breadcrumb.** `UBreadcrumb`, at the top of the panel, only below the
   top level (`topLevelRoutes` in `src/crumbs.ts`): project, milestone,
   issue, task, plan, research run. Overview, Inbox, Metrics, Plans and
   Research show none.
3. **Page header.** The view's own `UPageHeader` with the shared `:ui`
   (`pageHeaderUi` in `src/pageHeader.ts`), never a wrapper component:

   ```vue
   <UPageHeader :ui="pageHeaderUi" :headline="status" :title="title">
     <template #description><CostChip :cost="cost" /> · started 3 days ago</template>
     <template #links><HeaderActions :actions="actions" /></template>
   </UPageHeader>
   ```

   - `headline`, the eyebrow: the page's status, once, coloured by its
     tone (`toneText` of `src/badgeTone.ts`), `text-xs`. No badge row or
     second "Running" line repeats it.
   - `title`, `text-xl` (20 px) at weight 600; then one meta line as
     `description` (cost chip, dates, step), `text-meta` (13 px).
   - `links`: one primary action (a task's merge request) and the rest in ⋯;
     `components/HeaderActions.vue` shows the first `shown` (2) of its
     `actions` as buttons and puts the rest in a ⋯ `UDropdownMenu`.
     A top-level page with only its own controls (Metrics' range, Inbox's
     *Notify me*) puts them there directly. Metrics' *Download CSV* stays a
     `<details>` menu there: `UDropdownMenu` would add 16 kB to its route
     (steering log of the spec).
4. **Tabs.** One row of [RouteTabs](#routetabs) directly under the header,
   also the dashboard's *Projects | Timeline | Cockpit*; never a second row: a tab's
   switches and filters sit in its [toolbar](#filters). A tab whose content
   is empty by definition is hidden (the milestone's *Retrospective* until
   one exists), and its `?tab=` falls back
   to the default ([Routes and tabs](#routes-and-tabs)). The page's alerts
   (paused, failed, usage limit) sit below the tabs, not between header and
   tabs.
5. **Content**, and on a page with a context panel the shared
   `components/ContextLayout.vue` around it (see
   [Context panel](#context-panel-and-pause-history)).

`test/pageHeader.test.mjs` fails when a routed view has an `<h1>` or no
`<UPageHeader`; the e2e checks that top-level routes have no breadcrumb and
nested ones do.

**Headings** (decision 5 of [the accessible spec](../specs/desk-accessible.spec.md)):
the header's title is the page's only `h1`. A page section is an `h2`, a
card inside it an `h3`, and no level is skipped. A card title that heads no
section is styled text, not a heading. Where a component's sections sit at
different depths (`TaskBody` on the Task page and inside the issue page's
*Task* section), it picks the element by level and keeps the look with the
`.h3` class of `style.css`. Markdown headings render as bold paragraphs;
only research reports pass a `headingLevel` (`h3`, clamped at `h6`). The
route loop in `desk-routes.spec.ts` reads the outline from the accessibility tree:
one `h1`, and no heading more than one level below the one before it.

### Building blocks

- **Stat tiles.** Key figures (the Overview strip, the Metrics tiles, the
  Spend tab, the issue, task and research run figures, a research stats
  block) are `components/StatTile.vue`, one `UCard` with a label, the value
  and an optional delta (tone up, down or neutral), sub line or link (`to`,
  the whole tile). A row of tiles is a `stat-tiles` grid (`style.css`):
  columns of at least 9rem, so a row wraps to two tiles at 375 px. The
  tile is flat: a `soft` `UCard` (no ring, which would be a box-shadow) with
  a 1 px `--border`, no shadow, `--radius` (6 px) corners, `px-3 py-2.5`, a
  `text-xs` label and a `text-xl` value at weight 600. A linked tile turns
  `--surface-2` on hover, with no lift.
- **Tables.** Dense: `DataList` cells are `px-3 py-1.5`, so a one-line row
  is at most 34 px high at 1280 px. The head is quiet, `text-xs`
  `--text-3` on the surface with no band, over a 1 px `--border`. Rows are
  separated by 1 px `--border` dividers, and no card is drawn around a
  table. Badges and cost chips are 20 px high with `--radius-sm` (4 px)
  corners and `text-xs`.
- **Cards.** A border-and-surface card stays only around an object that
  stands alone (decision 10 of the
  [quiet look spec](../specs/desk-quiet-look.spec.md)): a stat tile; a
  pause, prompt or decision card; a project card; an event in the Cockpit;
  a chart; a dialog or sheet. A list or table sits on the page.
- **Progress.** `UProgress`, with an `aria-label` such as "3 of 5 merged"
  (`getValueLabel`). `web/test/buildingBlocks.test.mjs` fails on a
  `ProgressBar` in `web/src`.
- **Empty states.** `UEmpty` with a Lucide icon, the text as its title and
  an optional description. A page-level empty list uses the default outline
  variant; inside a card, tab or thread it is `variant="naked"` with
  `size="sm"` (`xs` in a context panel or a fold). Loading, waiting and
  error notes are not empty states and keep their text.
  `buildingBlocks.test.mjs` fails on a "No … yet" or "Nothing …" text in a
  plain element.
- **Banners.** Paused, problem, error and info notes are `UAlert` with
  `variant="subtle"` and `:color="alertColor(tone)"` (`badgeTone.ts`), so a
  banner and a badge of the same tone agree: `warning` for paused,
  `danger` (the kit's `error`) for a problem or failure, `info`, `success`.
  A bold lead line is the `title`; links, lists and code go in the
  `#description` slot, buttons in `#actions`. Pause and problem *cards*
  with options or a chat stay cards; only their strips (a run working
  now, the merge confirmation, the compact pause card) are alerts.
  `buildingBlocks.test.mjs` fails on the old `.banner` class and on a
  `UAlert` without both props. The sign-in page writes `color="error"`
  and loads `UAlert` lazily: it is in the initial bundle.
- **Hints.** A hint on a button or link is a `UTooltip :text` around it,
  never `title`, so it shows on focus as well as on hover. A control
  without visible text keeps its `aria-label`. Lists do not get one
  tooltip per row name; a dense control such as the stream's activity
  heatmap has one shared tooltip anchored to the cell under the pointer or
  focus (`reference`). `title` on non-interactive elements (`Truncated`,
  `<time>`, `<abbr>`) stays. `buildingBlocks.test.mjs` fails on `title=`
  or `:title=` in the opening tag of `UButton`, `button`, `a`,
  `RouterLink`, `ULink` or `ExtLink`.

**Imports are explicit.** Auto-imports and component resolution are off
(`autoImport: false`, `components: false`): `npm run build` runs `vue-tsc`
before Vite, so the declaration files they generate would not exist yet.
Each component is imported from its file, named with the `U` prefix:

```ts
import UButton from '@nuxt/ui/components/Button.vue'
import UApp from '@nuxt/ui/components/App.vue'
```

Composables come from `@nuxt/ui/composables` (e.g. `useToast`). The
variant props (`color`, `variant`, `size`) are typed from the theme Vite
generates, so `vue-tsc` does not check their values: copy them from the
Nuxt UI docs.

**Icons** are [lucide](https://lucide.dev) from the installed
`@iconify-json/lucide`, written `i-lucide-<name>` (e.g. `icon="i-lucide-house"`).
They are bundled at build time (`icon.clientBundle`): the plugin scans
`web/src` for literal names, and names built at runtime must be listed in
`clientBundle.icons` in `vite.config.ts`. An icon missing from the bundle
would be fetched from the Iconify API, which the CSP blocks; the browser
checks fail on that as a CSP violation and a request to another origin.

**CSP.** The kit runs under the unchanged policy (see [Security](#security)):
no inline style, script or other origin. Nuxt UI's colour plugin sets its
colours through an inline `<style>` (`useHead`), so it is left out:
`main.ts` installs only Nuxt UI's icons plugin, not the whole
`@nuxt/ui/vue-plugin` (which would also add the colour plugin and an unhead
instance), and `style.css` defines the colour variables
([design.md](design.md#desk-styles)). Colour mode is off (`colorMode: false`,
`colorScheme.ts` sets `.dark`), fonts are the system's (the plugin's font
handling is off), and components that use `useHead` (`UBanner`, `UKbd`, and
the ones that show shortcuts with `UKbd`) are not used. Tailwind's
preflight is not imported, so a view's own elements
keep the browser's defaults; elements Nuxt UI renders (they carry
`data-slot`) get a small reset in `style.css`, and so does every
`fieldset` (no border, margin or padding).

**Class names.** Tailwind generates a utility for every word in `web/src`
(and in Nuxt UI's sources) that names one. A view's own class with a
utility's name gets the utility too: `class="table"` becomes
`display: table`, `class="hidden"` `display: none`, and scoped CSS overrides
only the properties it sets. Do not give own classes utility names (`table`,
`hidden`, `block`, `flex`, `grid`, `static`, `fixed`, `border`, `shadow`,
`truncate`, …). The markdown table wrapper is
`table-scroll`, the milestone's issue list `issue-table`, the chat's
withheld message `withheld`. `block` (milestone, retrospective), `static`
(prompt options) and `grid` (an SVG group in the context chart) remain, as
their utilities change nothing there.

**Chart colours.** Chart series take `--chart-1` to `--chart-6`, and *Other*
`--chart-other` (a grey), from `style.css`, light and dark; no chart names a
colour of its own. `colorSlots` in `web/src/chartData.ts` gives each key its
slot: the FNV-1a hash of the key mod 6, probing to the next free slot in
sorted key order. A key keeps its colour across reloads, ranges and key
orders without storage, and adding a key rarely moves another. Since any
two slots can meet, the palette was checked for every pair, not only
neighbours (OKLab ΔE ×100, the dataviz validator): on the light card
(`--surface`, white) every pair is at least 12.1 apart for red-green colour
blindness and 22.7 for normal vision, on the dark card (`#1c1a25`) 10.3 and
19.0. No series is orange or red: each keeps an OKLab distance of at least
0.1 from `--primary` and from the danger tone of its mode, so a series never
reads as a button or an error. `web/test/contrast.test.mjs` checks that
distance and 3:1 contrast on `--surface` for every series and Other, light
and dark. Colour is never alone (legend with values, table view, decision 8
of the Costs page spec). `chartData.ts` also shapes the
data, without Vue or Chart.js: `topKeys` (six keys by known cost),
`seriesFromPoints` (a series per key over every bucket, the rest and the
server's folded points as *Other*, unknown and unmetered calls per bucket),
`bucketLabel` (`3 Nov`, `3–9 Nov`, `Nov 2026`, formatted in UTC, as the
bucket is a local date already) and `formatUSD`/`formatTokens`, and for the
wrappers `stackedChart` (labels, series with token and range total, unknown
calls per bucket), `chartSummary` (the canvas's text) and `readChartColors`.

### Filters

There are two filter kinds (decision 8 of
[the one-look spec](../specs/desk-one-look.spec.md)):

- **Switches** between a few views of one list or chart are `UTabs` with
  `variant="pill"`, `size="sm"` and `:content="false"`, bound to the
  same state as before: the Inbox's *Open | Handled* (`?view=`), the
  decisions' *All / Active / Superseded* (`?state=`), the Spend tab's
  *tokens | USD* (`?spendUnit=`) and *Where it goes*'s dimension (local).
  Page sections stay [RouteTabs](#routetabs). Chips and `UButtonGroup`
  toggles are not used. Every switch passes `:ui="pillTabsUi"` (from
  `src/pageHeader.ts`): on phones a 44 px row with whole labels that
  scrolls inside its toolbar, see *Hit areas* in
  [design.md](design.md#desk-styles), *Phones*.
- **Toolbar.** Switches never form a second tab row: each sits in a
  `UDashboardToolbar` at the top of its tab's content (decision 3 of the
  header and tabs milestone), with the shared `toolbarUi` of
  `src/pageHeader.ts` and a `data-tab-toolbar` hook. Switches and filters
  go in `#left`, search or secondary items in `#right`. With a search,
  `searchToolbarUi` puts the right side on a full-width row of its own
  below 760 px, last. Used on the Cockpit, the Metrics and Logs tabs,
  the Inbox and *Where it goes*. The e2e case `<route> tab toolbar` checks
  at 375 and 1280 px that each toolbar sits below the tab row and does not
  overflow.
- **Value filters** (project, kind, engine) are `USelectMenu`, single-select
  with an *All* item and a search field. On the Metrics page the project is in
  the header beside the range; kind and engine are on its *Cost* tab, in one
  wrapping row from 760 px; below, a *Filters (n)* button opens them in a
  `USlideover` from the bottom, `n` counting the filters not set to *All*
  (`activeFilters` in `metrics.ts`, plain *Filters* at 0). The range stays a
  `USelect` beside the header actions.

`USelectMenu` brings Reka UI's combobox and virtualizer: about 28 kB gzipped
on the Metrics route (see [Bundle budget](#bundle-budget)).

### Views, badges and details

When a tab grows, ask what the new part is:

- **A different job is a view**, in the switch of the tab's toolbar and in
  `?view=`. Example: handing over issues (*Add issues*) and looking up finished
  ones (*Done*) are views of their own beside *Queue*.
- **A different state of the same thing is a badge**, in one list sorted by
  state. Example: *Needs you*, *Operator on it* and *Working* are badges in
  *Queue*, not sections with a heading each.
- **More about one thing is a detail**, which opens in its row. Example: an
  issue's cause, fixes and *History and chat* open under its title, not in a
  pane or a view.

So far this applies to the [Loose issues tab](#loose-issues-tab) (Decision 10
of [its spec](../specs/desk-loose-issues-views.spec.md)) and the
[Lessons page](#lessons). Other pages keep their layout until a milestone
changes them.

### Theme

*Light*, *Dark* or *Auto* (decision 10 of
[the one-look spec](../specs/desk-one-look.spec.md)):

- **Switch.** The *Appearance* group of the account menu at the bottom of
  the rail (`components/RailNav.vue`, items from `src/accountMenu.ts`):
  Light, Dark and Auto as `UDropdownMenu` checkbox items with sun, moon and
  monitor icons (`data-theme` on each label). The checked item is the
  stored choice, and the menu stays open after a choice. On phones the
  account button comes with the rail into the [sheet](#sheets).
- **State.** `themeController` in `src/colorScheme.ts`, created in
  `main.ts` before the app mounts and provided as `themeInjectionKey`. It
  keeps the choice in `localStorage` under `desk.theme` (`light`, `dark`,
  `auto`; missing, unknown or unreadable is `auto`; every read and write in
  try/catch, a failing write keeps the choice for this page), and sets only
  the `dark` class on `<html>`. In *Auto* one `prefers-color-scheme`
  listener follows the system live; *Light* and *Dark* ignore it.
- **Why not Nuxt UI's `colorMode`.** The CSP (`script-src 'self'`,
  `style-src 'self'`) allows no inline script or `<style>`. A colour mode
  that sets the class before the first paint needs an inline script in the
  page head, and Nuxt UI's colour handling writes its variables through
  `useHead` (see [CSP](#ui-kit) above). So `colorMode: false` stays in
  `vite.config.ts`, the class is set from the app's own module before
  mount, and the tokens on `:root` and `.dark` in `style.css` do the work
  ([design.md](design.md#desk-styles)). Charts follow through
  `useChartColors.ts`, which watches the class.

Tests: `test/colorScheme.test.mjs` (light, dark, auto, storage that
throws, system changes ignored when fixed, with fakes),
`test/accountMenu.test.mjs` (the checked item, the handlers), and the e2e
`theme: auto follows the system, a choice holds over a reload@1280` and
`theme in the rail sheet@375` (the menu fits the screen, its items are
44 px high, a choice there holds over a reload;
`account-menu-sheet@375.png`).

### Charts

The Metrics page draws its charts with [Chart.js](https://www.chartjs.org) 4
(MIT) and `vue-chartjs`, pinned in `web/package.json`. Chart.js draws on a
canvas and injects no `<style>` element; it sizes the canvas through the
CSSOM (`element.style`), which `style-src 'self'` allows, so the CSP stays as
it is. Libraries that inject styles (ApexCharts, unovis) are refused by that
CSP, and ECharts is too large for the route budget (decision 7 of the Costs
page spec). The chart SVGs elsewhere (context chart, sparkline, `ModelBar`, `LessonWeeks`)
stay hand-drawn, and so is `SparkLine.vue`, the small line in the Metrics
page's tiles (`sparkPoints` in `chartData.ts`): it has no axes and is hidden
from screen readers, as the tile's text has the figures.

The wrappers are in `web/src/ui/charts/`, one per chart type, so the
Chart.js options live in one place; a view passes them data shaped by
`chartData.ts`:

- `register.ts` registers only what is drawn (`BarController`,
  `BarElement`, `LineController`, `LineElement`, `PointElement`,
  `CategoryScale`, `LinearScale`, `Tooltip`); the rest is
  tree-shaken. No Chart.js legend. Only the wrappers import it, so Chart.js
  is in the chunks of the views with charts, never the initial bundle.
- `useChartColors.ts` reads `--chart-*`, `--text`, `--text-2`, `--border`
  and `--surface` from `<html>` with `getComputedStyle`, and again when
  `<html>`'s class changes (a MutationObserver; `colorScheme.ts` toggles
  `dark` with the system scheme), so a drawn chart follows light and dark.
- `StackedBars.vue`: stacked x and y, no animation, the height fixed by its
  container (`h-60`, `h-72` from the tablet width) and the width following
  it, fewer ticks below 760 px, a tooltip per bucket on hover and tap
  (`mode: 'index'`, `intersect: false`), USD with two decimals or tokens in
  k/M. The canvas is `role="img"` with `chartSummary` as `aria-label`.
- `LineCompare.vue`: a solid line (series 0) against a dashed comparison
  (series 1, `borderDash`, the muted `--chart-other`), no points but on
  hover, the same options policy as `StackedBars.vue` (no animation, the
  tooltip per x value on hover and tap, fewer ticks below 760 px). A value
  `null` is no point. Used by *This month* with `cumulativeMonth` and
  `monthSummary`. With `points` every value has a point and the line goes on
  over buckets without one: *Time to finish*, with `unit` minutes or hours.
- `HorizontalBars.vue`: a `Bar` with `indexAxis: 'y'`, one value per row in
  its token colour, USD labels, the same options policy; a click on a bar
  with a link emits `select`. Used by *Where it goes* with `breakdownRows`.
- `StackedBars.vue` takes an optional `line` (a percentage line on a second
  y axis, 0 to 100 %, tooltip as a percentage), used by *Tokens* with
  `tokensChart`.
- `ChartLegend.vue`: below the chart, a swatch (a utility class per token,
  no inline style; a dashed line for a dashed series), the label, the total
  per series (*n/a* when only calls of unknown cost) and an optional note;
  it wraps on phones. It and the table read `chartData.ts`'s `ChartView`.
- `ChartTable.vue`: the table view (a scrolling `DataList`): a row per
  bucket, a column per series, the total (left out with `sum` false, for
  cumulative lines) and the unknown calls (or the chart's own per-row
  `notes`). A *Show as table*
  button (`aria-pressed`, *Hide table* when open), the next Tab stop after
  the chart, shows it; hidden, it is `sr-only`, so screen
  readers always reach the values a canvas cannot give them.

Rules for every chart (decision 8): at most six series plus *Other*, colours
from the tokens only, never colour alone (legend with values and the table
view), readable at 375 px, no animation, costs in USD with two decimals and
tokens in k/M. Unknown cost is never drawn as $0: it is marked per bucket.
The summary and table rules for screen readers are in
[Accessibility](accessibility.md#charts).

### DataList

`web/src/ui/DataList.vue` is the one table component Nuxt UI lacks: below
760 px (the `tablet:` variant, `--breakpoint-tablet` in `style.css`; the
other is `desktop:`, 1180 px) each row is a card and each cell a two-column grid of
a label and the value; from 760 px up it is a plain table with a header row.
It renders one `<table>`, restyled by utilities, so there is one DOM for
screen readers and find-in-page. The label is a real `<span data-label
aria-hidden>` hidden from the tablet width up (never `content: attr()`), so it
stays selectable. Head and body cells are `px-3 py-1.5`; the head is
`text-xs` `--text-3` without a background, and rows are split by 1 px
`--border` lines (see [Building blocks](#building-blocks)).

```vue
<DataList :columns="[{ key: 'status', label: 'Status' }]" :rows="runs" :row-key="(r) => r.id">
  <template #cell-status="{ row }"><Badge>{{ row.status }}</Badge></template>
</DataList>
```

A table with many columns sets `wide`: its rows stay cards up to the
`desktop` width (1180 px), so it never scrolls sideways on a tablet.

`top` shows only that many rows and a *Show all N* button (`data-list-all`) for
the rest; the focus then moves to the first new row. It is for lists of a known, small size; a growing list uses
[*Show older*](#scrolling-and-order).

- `columns`: `{ key, label, class?, numeric? }`; `class` goes on the column's
  cells, `numeric` right-aligns header and cells from the tablet width up,
  with tabular figures.
- `rows`, `rowKey`: the data and a unique key per row.
- Slot `cell-<key>` with `{ row }`; without it the cell shows `row[key]`.
- `expanded` and slot `detail`: rows for which `expanded(row)` is true get a
  full-width row below them with the `detail` slot (`{ row }`), e.g. a run's
  calls. Its content never widens the table: a wide table inside scrolls in
  its own container. The toggle is the caller's, usually a button in a cell
  with `after:absolute after:inset-0` and `aria-expanded`.

- `scroll`: the table keeps its columns at every width and scrolls inside its
  own `overflow-x-auto` container, for comparison tables (Spend's tables are
  the first). The page never scrolls sideways. The container takes the
  keyboard focus (`tabindex="0"`), so a keyboard user scrolls it too (axe
  `scrollable-region-focusable`). `:tabbable="false"` drops that stop for
  a copy only screen readers see (the closed `ChartTable`).

A row is `relative`, so a link in a cell can cover the row with
`after:absolute after:inset-0`. The research runs table is the first user;
the task page's plan and conditions and its agent calls use it too.

### RouteTabs

`web/src/ui/RouteTabs.vue` is the row of underline tabs that switch pages
(level 1). Nuxt UI's `UTabs` switches local state with buttons; the Desk's
tabs live in `?tab=` (`web/src/streamTabs.ts`), so they can be shared,
reloaded and opened in a new tab. RouteTabs renders `UNavigationMenu`
horizontal with `highlight` and `color="neutral"`: each tab is a link, the
active one underlined and with `aria-current="page"`, in a `<nav>` with a
border line under the row. The `<ul data-slot="list">` gets no markers from
the base reset in `style.css`, which applies to every Nuxt UI list. Switches inside a tab (pills, filters) are level
2 and never look like this row.

All tabs link to the same path and differ only in `?tab=`, and vue-router's
active match ignores the query, so it would mark every tab. Each item sets
`active` from the `active` prop instead: exactly one link has
`aria-current="page"`. No item has children, so the menu opens no viewport
or popover; its empty viewport wrapper is hidden.

```vue
<RouteTabs :tabs="milestoneTabs" :active="tab" :to="(id) => ({ query: tabQuery(route.query, id, milestoneTabs) })" />
```

- `tabs`: `Tab<T>[]` from `streamTabs.ts`; `active`: the shown tab's id.
- `to`: the link of a tab, usually `tabQuery` on the current query.
- `badges`: optional counts per tab id, shown after the label when above 0,
  as the item's badge in the warning tone (`badgeLook.warning`).
- `label`: the `<nav>`'s `aria-label`, `View` by default.

The strip never widens the page: the nav is `min-w-0 max-w-full` and the
menu's list (`[data-slot=list]`) scrolls sideways inside it
(`overflow-x-auto`, snapping to tab starts). On mount, when `active` or
`tabs` change and when the list is resized, RouteTabs scrolls the list, not
the page, so the active tab (`a[aria-current="page"]`) is fully in view.
Below 760 px each tab is at least 44 px high. The focus outline sits on the
link's inset `::before`, inside the list's clip. A parent that is a flex row lets the strip wrap
to a line of its own (`flex-wrap`), so it gets the full width before it
scrolls. Users: the project and milestone page (`Stream.vue`, the milestone's
*Cockpit* tab with the count of open needs as its badge), the dashboard, and the task page (`TaskBody.vue`) shows its tabs with `label="Task"` and the
open questions' count as Overview's badge.

### SwipeTabs

`web/src/ui/SwipeTabs.vue` wraps the content of a [RouteTabs](#routetabs)
row's tabs. On a touch screen, at any width, you can swipe the content
sideways to reach the next or previous tab. The content follows the finger,
like a native pager. It takes the same `tabs`, `active` and `to` as its
row:

```vue
<RouteTabs :tabs="tabs" :active="tab" :to="tabTo" />
<SwipeTabs :tabs="tabs" :active="tab" :to="tabTo">
  <div v-if="tab === 'cockpit'" class="scroll board">…</div>
  <div v-else-if="tab === 'issues'" class="scroll board">…</div>
</SwipeTabs>
```

- `tabs`, `active`, `to`: as on RouteTabs.
- `disabled`: optional. When it is set, the surface ignores every pointer
  and drops `touch-action`. It still wraps its slot, so the slot's content
  is not remounted when `disabled` changes, for a row that is shown only at
  some widths.

Users:

- the project and milestone page (`Stream.vue`), around its `v-if` chain
  of `div.scroll.board`;
- the Overview (`Dashboard.vue`), around the *Projects*, *Timeline* and *Cockpit*
  branches, each still its own `overflow-y-auto` scroller. The Timeline
  scrolls sideways, so a swipe that starts on it does nothing;
- `TaskBody.vue`, around the *Overview*, *Live*, *Logs* and *Calls*
  branches, on the task page and in the issue page's Task section. There
  the root is a flex column inside a block scroller, where `flex: 1` has no
  effect and the `.section` spacing stays the same;
- the plan page (`Plan.vue`), with two surfaces switched by `disabled` from
  a `matchMedia('(min-width: 760px)')` ref. Below 760 px one wraps the whole
  grid with `planTabs`. From 760 px the other wraps the right pane's
  `PlanDraft`, `PlanDecisions` and `PlanSources` with `planPaneTabs`, and the chat column
  does not swipe. Only the enabled surface acts; the disabled one ignores
  pointers, so a touch on the nested one goes to the outer one below 760 px.

**Input.** Only `pointerType === 'touch'` with the primary pointer counts.
Mouse, pen and trackpad never switch tabs. The root has
`touch-action: pan-y`, so vertical scrolling stays native. So do the
vertical scrollers in the slot: every `.scroll` and every element with an
`overflow-y-auto` utility class (the Cockpit's pinned column from
1024 px, chat logs). They need it too, because the browser lets a scroll
container pan both ways whatever its ancestors' `touch-action` says. It
would then take the sideways move and send `pointercancel`. A vertical
scroller inside a surface uses `.scroll` or `overflow-y-auto`, or swipes
that start on it do nothing. Sideways scrollers keep their own panning.

**Zoom.** Every element has `touch-action: manipulation` (the base layer
of the Desk stylesheet). That turns off double-tap zoom on iOS and in the
installed Desk. It is on every element because nested scroll containers
ignore their ancestors' `touch-action`. Pinch zoom stays. A component that
sets its own `touch-action` keeps double-tap zoom off: `pan-y`, `pan-x` or
`none`, never `auto`. The viewport tag never gets `user-scalable` or
`maximum-scale`: iOS ignores them, they would block pinch zoom, and axe's
`meta-viewport` rule fails on them. `npm test` and the `desk-touch` browser
check enforce this.

**Ignored touches.** A touch is not a swipe when it starts:

- in an element, between the target and the root, with
  `scrollWidth > clientWidth` and `overflow-x` `auto` or `scroll` (tables,
  the Timeline, code blocks), unless it is `touch-action: pan-y` as the
  tab's own scroller, which does not pan sideways by touch;
- in `input`, `textarea`, `select` or `[contenteditable]` (not `"false"`),
  for example the composer;
- on a RouteTabs strip inside the surface (`[data-route-tabs]`);
- within 24 px of the viewport's left or right edge, where iOS has its own
  back gesture;
- while text is selected (`getSelection()`).

A touch that locks sideways holds the page's text selection through
`holdSelection` (`web/src/ui/holdSelection.ts`), the same way as the queue
drag: it clears any selection and blocks selection and the touch callout
until `reset()`. A vertical scroll and a mouse hold nothing.

An open sheet or dialog is teleported over the page and takes the touch
itself.

**Thresholds.** The numbers live in `web/src/tabSwipe.ts`, a pure module
with unit tests (`web/test/tabSwipe.test.mjs`); SwipeTabs does not repeat
them:

- the direction locks after 10 px (`lockAxis`), sideways when
  `|dx| >= 2·|dy|`; otherwise the rest of the touch is a normal scroll;
- past the first or last tab the content moves at a third of the finger
  (`dragOffset`), and there is no wrap-around;
- on release (`settle`), the swipe switches when it travelled 60 px or more,
  and either a third of the surface's width or at least 0.4 px/ms
  (`releaseSpeed`, over the last 100 ms).

Once the axis locks sideways, the surface captures the pointer, and the
inner track moves with `transform: translateX` once per animation frame,
with no layout reads per frame. The width is read once, at the start.

**Placeholder.** While you drag toward an existing neighbour, a panel
beside the track shows that tab's `label` over four `USkeleton` lines. It is
`aria-hidden`, and the neighbour's content is not mounted: it loads when
the swipe commits, as on a tap.

**Release.** A switch finishes the slide in 200 ms, then calls
`router.push(to(neighbour))`, the same as a tap on that tab, so Back
returns to the previous tab. Once `active` changes, the track is reset
without a transition (a `watch` with `flush: 'post'`). If the navigation
does not happen, the content springs back. A shorter swipe springs back in
200 ms, and so does `pointercancel`. If `active` changes during a drag (a
tap or Back), the drag is dropped. At rest the track has no transform at
all, so it is never the containing block of a fixed descendant.

**Listeners.** The surface adds its pointer and click listeners with
`addEventListener`, not with Vue's `@` bindings. Vue's event invoker
stamps an event with `Date.now()` and skips handlers attached at or after
that time. As the first Vue invoker on a click's path (in the capture
phase), the surface would stamp every click in the tab. Under a frozen
clock (the browser checks' `clock.setFixedTime`) the content's own
handlers, attached at that same instant, would then never run.

**Click.** After a sideways drag, the next `click` is swallowed in the
capture phase on the root, so a link or card under the finger does not
open. The flag clears on the next `pointerdown`, 400 ms after the
release, or 1 s after the drag started, so a drag that ends in
`pointercancel` swallows no later click.

**Reduced motion.** With `prefers-reduced-motion: reduce`, the content
still follows the finger, but the finishing slide and the spring-back are
instant.

**Layout.** The root and the track are `flex` columns with `flex: 1` and
`min-height: 0`, so they keep the layout of what they wrap, and the inner
`.scroll` scrollers work as before. Only while a sideways drag or its
slide runs (the `moving` class) is the track `relative`, holding the
panel, and the root clips it with `overflow-x: clip`. At rest the surface
adds no positioning, clip or transform. `overflow: hidden` would make the root a scroll
container and break the inner scrollers and sticky headers. Its styles
are scoped CSS, not utilities, so they ship in the lazy route's chunk and
not in the initial bundle ([Bundle budget](#bundle-budget)). The checks
are in `web/e2e/tab-swipe.spec.ts`. They drive CDP
`Input.dispatchTouchEvent` through its `swipe` and `hold` helpers.

### Truncated

`web/src/ui/Truncated.vue` clamps text and opens it on tap, for what
`title` cannot serve on touch.

```vue
<Truncated :text="run.branch" />
<Truncated :lines="3"><Markdown :text="summary" /></Truncated>
```

- `text`: the text; the default slot takes rich content instead.
- `lines`: lines to show, 1 by default (`truncate`; 2 to 6 use `line-clamp-N`).

The clamp is measured (`scrollWidth`/`scrollHeight` against the client size,
re-measured by a `ResizeObserver`). Only text that is really clipped becomes
`role="button"` with `tabindex="0"` and `aria-expanded`; a tap, Enter or
Space toggles the clamp in place, with no overlay to dismiss. Text that fits
stays plain. It sets no `title`: use `title` only for what is readable
elsewhere. It sets no colour or weight, the parent's classes do; do not give
it a parent with `nowrap`. The task page's branch tile
at the top of its Overview tab and the current step in its status line use it.

### Search palette

`components/SearchPalette.vue` is a `UCommandPalette` in a `UModal`
(fullscreen on phones, `max-w-xl` from 760 px). `App.vue` loads it with
`defineAsyncComponent` on the first open, so it is outside the initial
bundle; `src/searchPalette.ts` (the open state, the shortcut) stays in it.
Groups, built by `src/searchItems.ts`:

* **Projects** from the rail's list and **Milestones** (`%iid title`, with
  the project) from one `GET /api/v1/milestones?state=all` on first open,
  both filtered by the palette as you type.
* **Issues & MRs** from `GET /api/v1/search?q=`, 200 ms after the last
  keystroke and only from 2 characters; older answers are dropped, an error
  leaves the group empty. `#12` finds issue 12, `!34` merge request 34. A hit
  opens the task page.
* **Pages**: Inbox, Overview, Metrics (feature `history`), Research (feature
  `research`), *Plans* (feature `plans`) to `/plans`, and *Plan milestone*
  (feature `plans`, when a project is open) to that project's Plans tab
  (`?tab=plans`); both reuse the flag icon for the bundle budget. See
  [Planner](#planner).

Keyboard: ⌘K / Ctrl+K opens, arrows move, Enter opens the item and closes
the palette, Escape closes it. The palette joins the browser history like a
sheet, so *Back* closes it.

### Sheets

A sheet is a `USlideover` (dialogs are `UModal`; `UDrawer` is not used,
its `vaul-vue` is unmaintained). Every sheet closes by its scrim, its close
button, Escape and the browser's back button. There are no swipe gestures.
The rail on phones is the first sheet: the bottom bar's *Projects* opens it from the
left with the rail's content (`components/RailNav.vue`, which the sidebar
renders on tablet and desktop). It is the `UDashboardSidebar`'s own slideover
(see [Navigation](#navigation)). A project row reads the [state line](#project-state) and
the running milestone's progress (left out without one). Below 1180 px the Now
strip under the stream header opens the page's Now & next sidebar from the
right, the side it has on desktop: the project's (`components/ProjectPanel.vue`)
or the milestone's (`components/MilestonePanel.vue`); widening the window to 1180 px
closes the sheet. Dialogs (`UModal`) close the same ways, for example the
Retrospective tab's dismiss confirmation.

`web/src/ui/useBackClose.ts` gives a sheet the back button:

```ts
const open = ref(false)
useBackClose(open) // <USlideover v-model:open="open">
```

- Opening pushes a history entry for the same URL (`history.state.__sheet`).
  Back pops it and closes the sheet: the URL and the route stay as they
  were, and the view does not load its data again.
- Closing by scrim, button or Escape pops the entry (`history.back()`, only
  while the entry is on top), so no entry is left behind.
- A navigation while the sheet is open, a link inside it or any other, is
  held until the entry is popped, then goes on: back from the new page
  returns to the page the sheet was opened on. Forward to the popped entry
  opens the sheet again.
- `useBackClose(open, { keepOnQuery: true })` (the Metrics filter sheet)
  lets a `router.replace` that changes only the query through while the
  sheet is open. The entry gets the new address and is marked again; back
  carries the address down to the entry below and closes the sheet, so the
  filters stay. The live map's panel goes to another card that way.
- vue-router never sees the entry. The pops within the page are stopped
  before vue-router's `popstate` listener, which is why `main.ts` calls
  `listenForSheets()` before `createWebHistory()`: listeners on `window`
  run in the order they were added, whatever their capture flag.
  `useBackClose` throws without it.
- Focus: closing a sheet or dialog returns the focus to the element that had
  it when the layer opened. Reka does that for every `v-model` overlay: its
  dialog content takes the focused element as its trigger when it mounts.
  A navigation from the layer (a palette pick, a link in the rail sheet)
  ends on the new page's `h1` instead (`useRouteFocus`). Escape closes the
  topmost layer only (Reka's dismissable layers).

A sheet sets `z-40` on its `overlay` and `content` (`ui` prop): Nuxt UI
sets no z-index, and the sticky mobile bar and the fixed bottom bar have 10.
The Notifications dialog has `z-50`: on phones it opens from the account
menu inside the rail sheet, which stays open under it. Teleported layers of
equal z-index stack in the order they first mounted, so with `z-40` the rail
sheet's overlay covered the dialog whenever it had opened before the sheet
(from the Inbox, or before the window narrowed). `toggles.spec.ts` opens it
in that order and taps its switches' labels. The e2e cases
`rail sheet …` cover each way to close, that the router did not navigate
and the API was not asked again, and a link inside the sheet followed by
back; `rail-sheet@375.png` shows the open sheet. The cases `context sheet …`
open the project's Now & next sheet from the Now strip at 375 and
768 px, check its parts (Running, Up next, Milestones, and in the opened
History the companions and the last 30 days), that it fits the width, and
that back, scrim, close button and Escape close it, the last three with
the focus back on the strip (the rail sheet: every way, on *Projects*);
`context-sheet-<page>@<width>.png` show it open. At 1280 px the project
page keeps the sidebar at its side and has no strip.

### DeskChat

Every conversation of the Desk has one layout, read from the top: the text
box first and not pinned, then the newest entry, older ones going down,
and *Show older* at the bottom. It has no scroll of its own: the page
scrolls. `web/src/ui/DeskChat.vue` renders `UChatPrompt` and one
`UChatMessage` per message; the pure part is `web/src/chatView.ts`
(tested in `web/test/chatView.test.mjs`).

- **Messages.** `DeskChatMessage` is Nuxt UI's message shape (a local type,
  no `ai` package): `user` is an owner (right), `assistant` the pilot or an
  agent (left, outlined), `system` an operator event (a compact line).
  `eventMessages` turns a stream page (newest first) into messages oldest
  first; a chat body loses its composer prefix (`stripPrefix`, e.g.
  `problem: #42`). `chatMessages` turns a plan chat (`ChatMessage`, oldest
  first) into messages that keep the original in `metadata.chat`.
  Callers pass messages oldest first.
- **Entries.** `chatEntries` builds one entry per message, newest first;
  of the same time the later message comes first. An answer is not nested
  or indented: it is a normal assistant message above the message it
  answers. An owner message has an `answered` flag, set by an answer's
  `replyTo` or, without one, by the nearest later answer (adjacency). Under
  every owner message, `stateLine` reads that flag and says `Sending…`,
  `Not sent: …`, `Sent · m:ss`, `<replier> picked it up · m:ss` or
  `Answered`; the time ticks each second while it waits. An answer whose
  `replyTo` names a loaded owner message that is not the entry directly
  below it shows a dimmed line, `Answer to: <first sentence, max 80
  characters>`, with no link. `DeskChat` renders it outside the `content`
  slot, above the text; an answer paired by adjacency never has one. The
  typing indicator (`UChatShimmer`, `data-chat-typing`) sits at the top of
  the log, under the text box and above the newest entry. An entry's
  version is its key, as entries no longer grow, so a new answer counts as
  1 in "N new". *Show older* counts messages (20 per page). The Cockpit
  does not use `chatEntries`; its message step still holds its answers.
- **Cards.** `streamMessages` turns the stream's items (`groupThreads`,
  newest first) into full-width `card` messages oldest first, with
  `metadata.day` on a day's first card; the caller renders the
  `EventCard` in the `content` slot. The issue stream
  (`IssueStream.vue`) reads this way.
- **Paging and new entries.** It shows the newest 20 entries
  (`web/src/listWindow.ts`, `PAGE_SIZE`, `windowed`); *Show older* shows
  20 more of what is loaded, then emits `older` when the `older` prop says
  the server has more. New entries go in on top. When the reader has
  scrolled below the first entry, `web/src/ui/useNewOnTop.ts` scrolls the
  page by as much as the entry they read moved (`keepOffset`), so the page
  stays put, and an "N new" button scrolls back to the text box.
- **Sending.** The caller owns the draft (`v-model`), the API call and the
  messages. `localMessage` shows the owner's message at once with
  *sending*; the caller sets `sent` or `failed` from the answer and drops it
  when the recorded message arrives.
- **Announcements.** The log is `role="log"` with `aria-live="off"`: it is
  not a live region, so a streamed reply is not read word by word. A
  complete reply is said once through the announcer ("Pilot replied: …"),
  and a send error assertively ([Accessibility](accessibility.md#the-announcer)).
- **Slots.** `content` replaces a message's body (an event card, or
  `ChatTurn.vue` for a plan chat message: author, time, state
  badge and reason, a command's label, the plan's answers), `bar` holds
  controls under the text box (a prompt's options, the pause cards),
  `prompt` replaces the text box (the [composer](#composer) with targets
  and commands). `noPrompt` leaves it out.
- **Where.** The problem thread, the plan chat (`PlanChat.vue`), the issue
  stream and the task's Conversation, all in the normal page flow, none in
  a sticky pane or a box with a height. The Cockpit has its own feed
  ([Cockpit](#cockpit)) and uses no `DeskChat`, but the same order and
  state line. Logs (`TaskLogs`, `LiveTranscript`) are no chats: they stay
  oldest first, show the last 200 lines and *Show earlier lines* above
  them.

### Timeline

`web/src/ui/Timeline.vue` draws rows of bars on a time axis in HTML and
Tailwind utilities, from the pure layout module `web/src/timeline.ts`
(node tests in `web/test/timeline.test.mjs`). Its data is
`GET /api/v1/timeline` (`TimelineView` in `web/src/generated/`).

- **Layout.** `barLayout` maps a row's segments and its merge or skip to
  percent of the window and cuts them at its edges; `milestoneLayout` groups
  issue rows by wave (headings W1, W2… as `waveChip`); `overviewLayout`
  gives one row per project, `pack` puts overlapping bars on extra lines,
  and milestones get `--chart-1` … `--chart-6`, then `--chart-other`.
  `nowPct` places the now line (null outside the window); `ticks` labels
  whole hours (`HH:00`) up to 36 h and local midnights beyond.
- **Look.** The key, row labels, wave heads and axis are `text-xs` in
  sentence case. Segment colours, hatching and bar heights stay. Segments
  are absolutely placed spans with `data-segment` of five kinds
  (`segmentKey`, in key order): running, review, CI, waiting and held. The
  fill is the kind's tone bg on the Issues tab (`progress`, `info`,
  `neutral`, `muted`, `warning`), and on the Overview the milestone's chart
  colour mixed into `--surface` (40 % running, review and CI, 12 % waiting,
  25 % held). On both, the 3 px bottom stripe is the kind's token,
  `--segment-running|review|ci|waiting|held` in `style.css`: aliases of
  those tones' fgs, each at 3:1 on `--surface` in light and dark
  (`web/test/contrast.test.mjs`). Waiting also gets a 45° hatch, a
  `repeating-linear-gradient` in `--segment-waiting` at 30 % over its fill,
  set inline so it adds nothing to the global stylesheet. A diamond marks
  the merge (`tone-success-fg`) or the skip (`tone-muted-fg`). The key lists
  the milestones first on the Overview (`legendTitle`: `%5 Parser`), then
  the five kinds with their stripe (and the hatch), then *Merged* and
  *Skipped*.
- **Phones.** The label column is `sticky left-0` (112 px, 224 px from
  tablet), and the track has `min-w-[40rem]` inside an `overflow-x-auto`
  box, so at 375 px the axis scrolls sideways under fixed labels.
- **Accessibility.** A bar is a `RouterLink` to `deskURL`, its `aria-label`
  and `title` from `barName`: each kind's time above zero in key order,
  then the end ("#42 Add parser, running 12 min, review 4 min, CI 18 min,
  waiting 6 min, merged 14:05", or "in CI since 14:05" while open; the
  Overview adds ", in %5"). A bar without a link is a `span`
  with `role="img"`. Each line is a labelled `<ul>`.
- **Live.** The hosts (`MilestoneTimeline.vue`, `OverviewTimeline.vue`,
  each a lazy `defineAsyncComponent`) reload with `useResource` on `task`
  and `project` events. The now line and an open bar's end move with
  `useNow`, the 15-second clock of `live.ts`, without a fetch.

The e2e cases in `web/e2e/timeline.spec.ts` and
`web/e2e/overview-timeline.spec.ts` cover the switch, the bars and their
links, the five kinds with their stripe tokens and the hatch, the key,
packing, the windows, the no-history case and the axe check.

### Composer

`web/src/components/Composer.vue` is the one text box of the Desk: the
plan chat (`PlanChat.vue`), the live map's panel (`map/MapTalk.vue`) and the two modes at the
bottom of a milestone's Cockpit (`CockpitComposer.vue`, see [Cockpit](#cockpit)):
`mode="chat"` to the pilot and `mode="note"` for a `/pilot` comment.
A chat composer sends with `useChatSend`
(`web/src/chatSend.ts`): the draft and its `clientKey` stay in
sessionStorage until a 2xx, and the text survives a sign-in.

```vue
<Composer v-model="body" mode="chat" placeholder="Message the pilot…" hint="Enter+Ctrl/Cmd to send"
  :busy="sending" :disabled="sending" :error="sendError" :can-interrupt="canInterrupt" @send="onSend">
  <template #controls><!-- the chat's command buttons --></template>
</Composer>
```

- It holds a `UTextarea` that grows with its text (`autoresize`, up to 12
  rows; 16 px on phones, 14 px from tablet up), Send (a `UButton`, 44 px on
  phones like every button), Interrupt (`canInterrupt`), the error line and
  Ctrl/Cmd+Enter. Send and Ctrl/Cmd+Enter do nothing while `busy` or
  `disabled` or with blank text; Interrupt sends blank text as well. `off`
  turns only sending off and leaves the text open.
- It emits `send` with `{ kind: 'message' | 'interrupt', body, target }`.
  The caller owns the text (`v-model`), `busy`, `error`, the drafts and
  the API call, and clears the text once the post succeeded.
- `mode="note"` adds the target pill and its *Send to* menu
  (`targets`, `v-model:target`), the commands menu that opens on `/` or
  `yes P` (`suggestions`), and `blocked`: the reason the box gives way to a
  card, with *Connect GitLab* when `connectUrl` is set. A `connectUrl` without
  `blocked` puts *Connect GitLab* in the place of Send. The state of a note
  composer is `useStreamNote` (`src/streamNote.ts`): the GitLab status
  (loaded the first time the composer is shown), the targets
  (`noteTargets` in `src/stream.ts`) and the post.
- `references` (the plan chat only, `PlanChat.vue`) adds the `%` menu:
  typing `%` at the start, after a space or after `(` lists the project's
  milestones and the plan's uncreated drafts (`refQuery`, `refItems` and
  `refPick` in `src/refMenu.ts`). The text becomes its combobox
  (`aria-expanded`, `aria-activedescendant`) and the menu a listbox, which
  opens upwards. ArrowUp and ArrowDown move, Enter picks instead of a new
  line, Escape or a click outside closes it, and the number of options is
  announced. `PlanChat` loads the milestones (`state=all`) the first time
  the composer gets the focus.
- `v-model:attachments` (a `File[]`, the plan chat only) adds files to a
  message. Unbound, nothing renders and paste, drop and Send are as
  before. Bound, `AttachmentPicker.vue` shows next to Send: the paperclip
  (`aria-label="Attach files"`), a chip per file with its name, size and
  a *Remove <name>* button, and the refusals of `checkFiles`
  (`src/attachments.ts`: the types, 10 MiB and 5 files, copied from Go's
  `internal/attachments` and checked by its `web_test.go`). Pasted files
  (`clipboardData.files`; a text paste is left alone) and files dropped on
  the box (a dashed drop state) go to the picker's `add`, and screenshots
  without a name become `pasted-<n>.png`. Added, removed and refused files
  are announced. Send works with files and blank text, and `send` carries
  `files`. The file dialog's `<input type="file">` is made in script and
  never put in the markup, as Nuxt UI's `useFileUpload` does without an
  input ref, so it is no raw control. The caller uploads on Send
  (`uploadAll`, then `withAttachments`; `PlanChat` through
  `src/planUpload.ts`), posts nothing when an upload fails, keeps the
  chips and the text, and offers *Connect GitLab* on a 409. The picker is
  used by the New plan page for its first message too (`PlanNew.vue`,
  `src/planNewSubmit.ts`: upload, then post). It adds no UI kit entry: it
  is built from `UButton` and a script-made file input. Behaviour is in the
  [guide](../guides/attach-files-to-a-plan.md).
- The chat's draft helpers (`chatDraftKey`, `readChatDraft`,
  `writeChatDraft`) are in `src/chatState.ts`; `useChatSend` keeps the
  draft and its `clientKey` in session storage until a 2xx. The server drops a
  second message with a known key, so only the same text and files take it
  again (`repeatsDraft`). A failed text one deletes is gone (`forgetDeleted`).

Where it sits: on top of its `DeskChat`, above the newest message, or at
the top of the Cockpit; neither is pinned, both scroll with the page.
Chrome on Android resizes the page for the keyboard
(`interactive-widget=resizes-content`); iOS Safari does not, so
`web/src/ui/useKeyboardInset.ts` sets `--keyboard-inset` on `<html>` from
`visualViewport` (the height the keyboard covers, 0 without one) while a
composer is mounted. Send and Interrupt keep the focus in the text on a
press (`mousedown.prevent`), so the keyboard stays up and the bottom bar
does not come back and move the composer under the finger.

The e2e cases `composer …` type and send on the task's *Chat* tab and on
the project stream at 375 and 1280 px and check the POST body through the
route mock (Send and Ctrl+Enter, a new `clientKey` per message, the
target menu and the `/` commands), the 16 px text and 44 px Send on a
phone, that a failed send keeps the text and shows the error and a reload
retries with the same key, and at 375 px that the Cockpit's chat composer
is its first part and not sticky
(`composer-chat@<width>.png`, `composer-note@<width>.png`,
`composer-top@375.png`).

### Prompt card

`web/src/components/PromptCard.vue` is the one prompt card (see *Prompt
card* above for what it shows and sends): full on the Task page, the
milestone's Cockpit (pinned) and the full pause card, `compact` in the compact
pause card. Stream rows never show it (below).

```vue
<PromptCard :namespace="ns" :name="project" :prompt="p" />
<PromptCard compact :namespace="ns" :name="project" :prompt="p" :to="cardRoute" />
```

- Full: block markdown for the question, the context, the options' detail,
  the answer and its outcome. Options are `UButton`s (the recommended one
  solid and first), the free text a `UTextarea` (16 px on phones) with Send.
  It carries the anchor `#prompt-<id>` and scrolls to it when the URL has
  that hash.
- An option with `steps` is a fix by hand: its label as text, the badge *By
  hand*, the steps, and the neutral button *I'll do this myself*, never the
  primary one. Chosen, the card is a to-do (`toDo`): the steps with *Done,
  check again* and *Choose another answer* (`PromptToDo.vue`, the commands
  `done` and `reopen`). It still waits for an answer (`promptWaits`).
- An option with `changes` shows the diff of an issue's description under
  *What changes in the text*, open up to 25 lines, folded above.
- Compact: the id and the question in one line (inline markdown, clamped by
  `Truncated`, so a tap opens it on a phone), the recommended option as a
  button, a link to the full card when its owner must read it first
  (`readFirst`: steps or changes), or the status or read-only line, and *more…* to `to`.
- Both answer through `usePromptAnswer` (`src/promptAnswer.ts`); the order,
  status and command logic is `src/promptCard.ts`. Buttons are 44 px on
  phones (the global rule). Both carry `data-prompt="<id>"`.
- From the click on an option, or *Send*, every option button and the text
  box give way to "✓ <label> · sending…" ("✓ your answer" for text). A
  failed post or a failed command row brings them back with the error. A
  sent answer keeps them away ("· sent") until the status update closes the
  prompt.
- A closed full card shows only the chosen option with its "→" actions,
  the free text, the outcome and the status line. The other options fold
  under *Other options (n)*; a prompt closed without an answer folds them
  all under *Options (n)*.
- The status line and badge come from `promptStatus` and `shortStatus`.
  With the recorded `closedReason` and `closedBy`: "Answered by …"
  (success), "Handled by the pilot: <cause>" (progress), "Resolved on its
  own: <cause>", "Replaced by Q14" (a hash link to its card, without
  `?tab=`) and "Expired"
  (neutral). Prompts closed before the operator recorded a reason keep the
  texts by state.

**Where cards stay.** Full and compact keep a bordered card with
`--radius` corners and no shadow.

A `prompt.posted` stream row (`EventCard.vue`) is one line without
buttons: "Q12 asked:" linked to the card (`#prompt-Q12` without `?tab=`,
so `milestoneTabFromRoute` picks the tab that holds it), the question
(from the prompt in status, else the event summary) and, while the view
has the prompt, its state badge. `IssueStream` takes the view's `prompts`
for that badge (the issue page passes them).

The e2e cases `prompt card …` answer at 375 and 1280 px through the route
mock and check the POST body to the target task's chat: an option on the
Task page and free text in the Cockpit's pinned cards, check the milestone stream's
one-line `prompt.posted` row, with the touch sizes and no sideways scroll
(`prompt-card-task@<width>.png`, `prompt-card-pilot@<width>.png`,
`prompt-row-stream@<width>.png`). `e2e/prompt-card.spec.ts` checks the
card after a click (no button left, "sending…"), after a refused post (the
buttons and the error), closed cards with their folds and labels, and that
the Cockpit draws an open prompt once.

### Note thread

`web/src/components/NoteThread.vue` is the one renderer of a GitLab comment
thread: one note per `DeskChat` card in the task page's **Conversation**
(`noteMessages`, newest first under the comment box), `compact` in the
stream's grouped notes.

```vue
<NoteThread :notes="fromGitLabNotes(part.notes, gitlabUser)" />
<NoteThread compact :notes="fromStreamEvents(events, me)" />
```

- Both take `ThreadNote`s (`src/noteThread.ts`), mapped from a stream note
  event or a GitLab note, and show each note's author (*you* for the user's,
  *Pilot* for the bot's), its time and the body as block markdown, in a
  bubble tinted for the user's and the pilot's notes. System notes are
  smaller and in the second text colour.
- Full: every note with its author line. Compact: an avatar and the newest
  note's author and issue or MR, the last three notes and *N earlier* for
  the rest. A redacted note says whose it is with a link to open it.
- Replying stays with the caller: the conversation's form (thread tabs,
  command chips, *Post comment*), the stream's composer. Its controls are
  44 px on phones (the global rule).

**Where cards stay.** Each note bubble keeps a bordered surface with
`--radius` corners and no shadow; meta lines are `text-meta`.

The e2e cases `note thread …` at 375 and 1280 px open the task's *Chat*
tab, switch to the MR's thread and post a command through the route mock,
and fold and unfold the milestone stream's thread of #281
(`note-thread-task@<width>.png`, `note-thread-stream@<width>.png`).

### Milestone rows

`web/src/components/MilestoneList.vue` owns the one column grid of the
milestone lists on the overview (*In progress*, *Recently done*, with a
*Project* column) and on a project page (without it).

```vue
<MilestoneList :rows="inProgress" :show-project="!perProject" label="In progress" />
```

- From desktop width (1180 px) the list is a grid with the column template.
  The column heads and every `MilestoneRow.vue` are
  `grid-template-columns: subgrid` of it, so the columns are defined once.
  The edge tracks are 14 px wider than their content, because a subgrid's
  padding comes out of its edge tracks.
- Below 1180 px the heads are hidden and a row stacks: the project on top, title
  and state on one line, the figures (progress, open, cost, tokens, merged
  lines) as a wrapping line below, *open*, *tok* and *merged* labelled.
  Nothing scrolls sideways.
- *Lines* is the milestone's merged production lines (`web/src/lines.ts`),
  with "M of N measured" below while some merged issues have none.
- Both are Tailwind utilities, no scoped `<style>`. The rows' data comes
  from `src/milestoneRows.ts` as before. `milestoneColumns` there builds
  the column template, which the list sets as its `--mc` variable
  (`desktop:grid-cols-(--mc)`).
- Done lists only (`MilestoneSections`' done list: *Recently done* and
  History's *Done*) set `MilestoneList`'s `done` prop. It passes `done` to
  `milestoneColumns`, which adds an `auto` track right after *State*'s, and
  to each `MilestoneRow`, which renders `<RelTime short :time="row.doneAt">`
  there (`doneTime` in `src/format.ts`), labelled `done ` when stacked.
  *In progress* and the run-order queue have no Done column.
- `MilestoneRow`'s `work` prop is what goes on in the milestone: one line under
  the title, wrapped at every width. The badge stays the milestone's own state
  (see [Project state](#project-state)).
- Optional slots, for the project queue's rows: `MilestoneRow` has `lead`
  (a cell before the title), `state` (replaces the state badge), `trail` (a
  cell after *Lines*) and `below` (a full-width line under the row). Each
  cell is rendered only when its slot is given, so a row without slots
  keeps its DOM. `MilestoneList`'s `lead` and `trail` props add the matching
  `auto` column with an empty head. Below 1180 px `lead` sits first in the
  wrapping row, `trail` at its end and `below` on a line of its own.
- `MilestoneList`'s default slot replaces its one `ul`: the caller renders
  one or more row groups, each a `ul` with `rowGroupClass` and its own
  `aria-label`, in the same grid under the same heads.
- A project's *In progress* is `ProjectQueue`'s table (see
  [Project Queue and Finishing](#project-queue-and-finishing)), which uses
  all of the above; the overview's lists and History use none.
  With its lead and trail columns the table needs about 800 px
  (`QUEUE_TABLE_PX`), more than the content column beside the context
  panel has. Below that `ProjectQueue` measures its section (a
  `ResizeObserver`) and sets `stack` on `MilestoneList` and its rows: no
  heads, the rows stacked as on a tablet. Columns that did not fit were
  clipped by the card, and focusing a clipped menu button scrolled it
  sideways. `stack` drops the desktop classes, so it adds no CSS.

The e2e cases `milestone rows …` at 375, 768 and 1280 px check on the
overview and the project page's Queue group that each row's cells start
where the heads do, and that on a phone a row stacks inside its width
(`milestone-rows-<page>@<width>.png`).

### Page header

The header of the project and milestone pages (`web/src/views/Stream.vue`)
are Tailwind utilities and Nuxt UI; only the
history's day cells in the project sidebar keep scoped CSS (`.cells` in
`ProjectHistory.vue`).

- The `UPageHeader` comes first: the milestone's status as eyebrow
  (`milestoneStatus` of `src/milestoneRows.ts`: *Autopilot paused*, or the
  state; a pause is grey, and orange only while it waits for an owner), the title, the [header cost](#cost-chips) as meta line, and on
  the right `HeaderActions` with `shown` 0: ⋯ with the project or
  milestone in GitLab. Below 1180 px the Now strip follows on a line of
  its own (R8 of "Desk: the Cockpit newest first by issue"). Between them are
  the [state line](#project-state) and the page's running issues
  (`RunningIssues.vue`; `runningIssue.ts` adds restarts and CI to the words of `workState.ts`). A project has no *Metrics*
  button; the Metrics tab is one click away. While a milestone loads, the
  title comes from the project's milestone list (`%<iid>` without it),
  never *Loading…*.
- The [RouteTabs](#routetabs) row follows; the header block holds nothing
  else. A project's default tab is Milestones, then History, then the Cockpit (D1 of "Desk: Milestones and Issues first", R15 of the Cockpit spec):
  `Cockpit.vue` over the project's stream, `ProjectPinned.vue` pinning each
  milestone's [Where it stands](#where-it-stands-and-the-problem-page) card that has open needs (the views of the
  milestones the Inbox names and of those whose autopilot is not done);
  no composer and no live lines: what runs is in the Now & next sidebar. *Milestones* has a
  `UTabs` switch in its toolbar: *Queue* holds `ProjectQueue` (the *In
  progress* table) and `MilestoneSections` with `doneOnly`, *Issues*
  (`?view=issues`) holds `ProjectBoards`. *History* holds
  `ProjectFinishing` and the done milestones.
- Stream rows (`stream/EventCard.vue`) break long URLs, branches and SHAs
  anywhere, so a row never widens the stream.

The e2e case `stream-project header rows` at 375 and 1280 px checks the
header's title and tabs, and the Cockpit toolbar's layout; the route checks cover every project and milestone
tab at 375, 768 and 1280 px.

### Inbox

The Inbox (`web/src/views/Inbox.vue`, its open rows in
`components/InboxList.vue`, which the Overview Cockpit pins too) is
Tailwind utilities and Nuxt UI,
without scoped CSS.

- Each item is a list row whose title link covers the row (`after:absolute`),
  so a tap anywhere opens it where `inboxRoute.ts` says, as before. On
  phones a row stacks project, title, reason and time and is at least 44 px
  high; from 760 px they are four columns.
- The reason is inline markdown, clamped to two lines by
  [Truncated](#truncated): a clipped reason sits above the row's link and
  opens in place on a tap; one that fits is plain text and part of the row.
  A ready companion's merge request link also sits above the row's link.
  Titles and project names wrap instead of being cut off. No `title`
  attribute carries text of the list (`RelTime` keeps the absolute time as
  its `title`; the relative time is shown).
- *Notify me* and *Notifications on* are one `UButton` with
  `aria-haspopup="dialog"`: it opens the Notifications dialog
  (`components/NotifySettings.vue`), also in the account menu.
  The links of the paused strip are at least 44 px high on phones.
- Paused autopilots show the compact pause card
  (`components/PauseCardCompact.vue`, `flat` in the list), also on
  utilities: on phones the title and *Open* (a `UButton` link, 44 px high)
  share the first line and where it paused wraps below; the reason and the
  *Way out* line open on a tap like the Inbox's reasons.
  The Issues tab and the project's board leave it out while the fix of a held
  issue is in CI (`isStuck` in `projectState.ts`): the milestone is not stuck then.
- Ready plans (kind `plan`, category `plan`) are per principal: the
  `inbox` handler and `pushCandidates` build them, when the chat login is
  configured (`ChatEnabled()`), from the AgentPlans of the projects the
  principal can view whose `status.answeredFor` is the principal's
  `Username`, and append them after the task items of `inboxOf`. They are
  not counted in the Overview's Needs you or on milestone rows. The UI
  server's informers publish `plan` change events, which reload the Inbox
  (`App.vue`, the Inbox page and the Overview) and wake the push sender. The row reads *Plan ready ·
  <title>*, or *Plan stopped · <title>* when the turn failed (`planWord`), and links to the plan page (route `plans`); its reason, the
  start of the agent's reply, is untrusted and shown as plain text, not
  markdown. `e2e/plan-ready.spec.ts` checks the row, its link and axe.

The e2e cases `inbox rows …` at 375 and 1280 px check the rows' and
links' heights, that no `title` holds the list's text, that a clipped
reason opens in place, and that a row and *Open* navigate
(`inbox-rows@<width>.png`).

### Project state

A project, a milestone, an issue and an agent have the same words and colours
in every place. The UI server works the state out (`internal/ui/project_state.go`
for a project, `work_state.go` for `work`, that of a milestone or an issue), so
the views cannot disagree; the fields are in
[Project state](../reference/project-state.md).

| Colour | Tone, dot | Meaning |
| --- | --- | --- |
| Purple | `progress` | works or runs, also *Slow* and *In CI*: `shownState` turns `waiting` with the wait `ci` into `inCI` |
| Green | `success` | done |
| Red | `danger` | overdue or failed |
| Grey | `neutral`, `muted` | waits, is paused, held, idle, skipped or not started |
| Orange | `warning`, a dot `--accent-2` | needs you: it is in the Inbox. Nothing else about a run, an issue, a milestone, a release or a pipeline is orange |

| Place | Shows |
| --- | --- |
| The rail, the Overview's cards, the headers | the project's line: `ProjectStateLine.vue`, `railItems.ts` |
| The running issues in the headers and on the cards | `workText` |
| *In progress* table | the milestone's line under its title: `MilestoneRow.vue`; `rowWork` says when |
| Issues table, lanes, Board, loose issues queue, issue page | `WorkBadge.vue` and `WorkLine.vue` |
| *Now & next* and the Cockpit's issue filter | `StateDot.vue` and `workText` |
| The map and its list | `src/map/describe.ts` |

- **The order.** An Inbox item comes first (`needsYou`), then a run, then what is in
  the way (`wait`). A held issue whose fix is in CI (`onItsWay` in
  `internal/ui/on_its_way.go`, from `ItemHold.onItsWaySince`) has no Inbox item: it waits
  for `ci` and has `held`. A milestone or queue that is `stuck` only because every
  running issue is held takes that wait before its pause (`fixWait`), with `nextIID`. An
  owner's pause and one for a budget come before it. With another issue in the Inbox the
  scope is `needsYou` and has the wait beside it. The stored state stays `paused`;
  `pausedInCI` says *In CI* for it.
- `fixedLine`, `mergesItself` and `wasHeld` are the words of `held`. An issue in CI
  shows no reason of its hold elsewhere.
- `workState.ts` holds the words (`stateWord`), the colours (`stateColor`,
  `stateDot`) and the line of an issue: `workLine` next to a badge, `workText`
  with the word first. A new state or wait reason gets its words there. A dot
  always has its word beside it.
- Without `work` (finished, not started) a row keeps its own state and has no
  line. A line that would repeat its row is left out.

- `projectState.ts` builds the line of a project or a milestone, which names the
  issue it is about: `stateLine`, `milestoneLine`. A new wait reason gets its
  words there too.
- `shownState` turns *Working* into *Slow* at 10 minutes without a request:
  the server sends the next run to become slow as `nextSlow`.
- `stateRoute.ts` picks the page a line links to: `stateRoute` for a project,
  `workRoute` for an issue (its task, or where you answer).
- The times count up with `useNow`. The line is no live region, so a screen
  reader does not hear every tick. It never names a command: those need the
  `transcript` permission.

Unit: `workState.test.mjs`, `projectState.test.mjs`, `runningIssue.test.mjs`; e2e:
`desk-one-state.spec.ts` (each state in each table and list),
`project-state.spec.ts` (one run through all places), `desk-rail.spec.ts` and
`overview-projects.spec.ts` (one project per state).

### Dashboard

The dashboard (`web/src/views/Dashboard.vue`, R16 of the Cockpit spec) is
Tailwind utilities and Nuxt UI, without scoped CSS. It is a
[ContextLayout](#context-panel-and-pause-history) with the panel
`components/OverviewPanel.vue`.

- *Projects* (default), *Timeline* (`?tab=timeline`) and *Cockpit* are a
  [RouteTabs](#routetabs) strip under the heading; on a phone the strip's
  links are 44 px high. `dashboardAlias` (`streamTabs.ts`) rewrites the old
  `?tab=activity` and `stream` to the Cockpit on load, `overview` to Projects.
- *Projects* is `components/ProjectCards.vue` over `projectCards.ts`, a pure
  module (no DOM, no fetches) that builds one card per project from the
  projects, the open milestone rows and the Overview's `working`: `state`,
  `needsYou` (`state.needs`), `building` (running or
  paused milestones), `runningIssues` grouped under their milestone or
  *Loose issues*, `upNext` (waiting milestones by `queuePosition`, three, then
  `moreQueued`), `planned`, `finishing` and `suspended`. Cards and the `idle`
  list for the "Idle:" line follow `compareProjects` in `projectOrder.ts`
  (running first, then by `lastActivityAt`); which projects go idle is
  unchanged. `stateCounts` is the row above the cards, a count per state that
  occurs; a click filters by one state (`?state=`). `ProjectCards` is built from `UCard` (not `UPageCard`), `UBadge`
  and `UButton` links; titles render as text. The card title is the name in
  normal case, `text-base` semibold in `--text`, overriding the global `h3`
  look with utilities. *Up next* is an `ol` with no browser markers: a muted,
  right-aligned `tabular-nums` position column (`data-card-position`), then
  the link. The card is a full-height column with its footer on the bottom
  edge, and the footer links are `text-meta`. The cards start 16 px under the
  tabs because the section loses its top margin on this tab (`!mt-0`).
  (`MilestoneSections`, which leaves *In progress* out here) sits below the
  cards. e2e: `overview-projects.spec.ts`; unit: `test/projectCards.test.mjs`.
- *Cockpit* is `Cockpit.vue` with an empty scope, so `cockpitFeed`
  runs with scope `all`: one feed of steps, newest on top, where
  merges, closes, milestone state and releases are steps and the rest
  folds per project. The pinned slot is `InboxList.vue`, the
  Inbox's open rows, each a link through `inboxRoute` to its card in the
  milestone Cockpit; nothing is answered here. No live lines and no
  composer.
- The sidebar (`OverviewPanel.vue`, R10 of "Desk: the Cockpit newest first
  by issue") is Now & next per project, then the summary tiles (`StatTile`,
  two per row), then *Engine usage*. `overviewNowAndNext` (`nowAndNext.ts`)
  turns `overview.working` into one entry per project:
  - Running and Waiting are grouped by milestone. A group's key is the
    milestone IID, and its rows link to that Cockpit at `#issue-<iid>`
    (without a milestone, to the task).
  - Running is the step in words (`stepWords`) with the step's minutes.
  - Waiting is a running task without a step whose pipeline runs, the
    project's `ciWaits`, and its `held` items.
  - Up next is the project's `next`, and Milestones its two `milestones`.
  - The counts are across projects.

  Each project is a card with its name, *N finishing* (`overview.ts`) and
  a `NowNext` whose heading ids carry the project (`idPrefix`).
  - The needs-you tile links to the Inbox. The *today* and *last 7 days*
    tiles link to the [Metrics page](#metrics-page)'s last 7 days. These
    links are at least 44 px high on phones.
  - *Engine usage* has one card per project with active limits or an
    `EngineUsage` meter.

  As on a milestone, the sidebar is a column from 1180 px that collapses to
  the rail (`NowRail`). Below 1180 px the Now strip under the header opens
  it as a slide-over, which Escape closes, with focus back on the strip.
- *Timeline* is `OverviewTimeline.vue` with the [Timeline](#timeline), a
  `UTabs` pill switch *6 h / 24 h / 7 d* in a `UDashboardToolbar`
  (`?window=6h|24h|7d`, `overviewWindow` falls back to `24h`) and the
  milestone legend; the milestone lists are on Projects (`MilestoneSections.vue`,
  the shared milestone row grid of `MilestoneList.vue`; *Show all* is a
  `UButton`). Without `overview.history` it shows the same info `UAlert` as
  the milestone lists; over 500 issues (`truncated`) a note says the
  timeline is cut.

`e2e/overview-cockpit.spec.ts` checks the pinned items of two projects, the
folded groups, the live line, the panel as a column at 1280 px and as a
sheet at 390 px, a pinned item opening its card, the old links and axe. The
e2e cases `overview cards › working now in the panel@<width>` at 375, 768
and 1280 px check the panel's one column and the Inbox tile's height
(`overview-cards@<width>.png`); the route checks cover `overview`,
`overview-dark` and `overview-timeline` at the three widths.

**Where cards stay.** The project cards and the stat tiles keep their card:
a thin `--border`, `--radius` corners and no shadow. Nothing else on the
Overview is a card in a card. Now & next's parts (Running, Up next and
Milestones) are flat lists, and the panel's per-project blocks and the
*Engine usage* blocks are flat sections separated by `border-t` dividers.
Heads are sentence case in the five text sizes
([conventions check](#conventions-check)).

### Project Queue and Finishing

On a project's *Milestones* tab, Queue view (`web/src/views/Stream.vue`),
`ProjectQueue.vue` is the *In progress* table above `MilestoneSections`
(*Recently done* only). It reads `project.queue` / `queueCommands` and the
project's open milestones, which `Stream.vue` loads once (`useResource`
on `project` and `task`). `queueTable` (`web/src/queueTable.ts`) joins
them by iid, after a move's pending order: the queued rows, then the open
rows without a queue place in `sortInProgress` order. A queue entry
without an open row gets a placeholder row (title, state, done of total,
cost and tokens; no lines). What goes on in a milestone comes from its queue
entry, or from `project.milestones` for a row without a queue place
(`rowWork`). One `MilestoneList` with a `lead` (and, with
`queueCommands`, a `trail`) column holds two row groups: `Queue`, each
row with the handle and number (`lead`), the queue badge and *Moving…*
(`state`), *Pause* / *Resume* and the menu (`trail`) and a paused row's
reason (`below`); and `Not queued`, without any of them. With neither,
a `UEmpty` says *No milestone is in work.* `ProjectFinishing.vue` (on
History) reads `project.finishing` (see
[Queue and Finishing](#queue-and-finishing)). Labels and button commands
live in `projectQueue.ts` and `finishing.ts`; *Close issue* calls
`closeHoldingIssue`. Tailwind utilities and Nuxt UI, without scoped CSS; light and dark, readable at 375 px.

**Where cards stay.** The Milestones, Queue, Finishing and Inbox lists
(`MilestoneList`, `QueueList`, `ProjectFinishing`, `InboxList`) are flat:
no card around them, rows separated by `divide-y` or `border-t` dividers,
and dense rows (`px-3 py-1.5`, at most 34 px high at 1280 px). Lane heads
are `text-xs` in sentence case. The *Done* column of *Recently done* stays.

**Drag and menu.** With `queueCommands` each row has a drag handle
(`i-lucide-grip-vertical`, `data-queue-handle`) and, with more than one
row, a `UDropdownMenu` (trigger named *Move %N*) with *Move to top*, *Move
up* and *Move down* (`menuMoves`). The handle is pointer only and
`aria-hidden`; the menu is the way for keyboard, screen readers and
phones. Both end in `request(from, to)`, and `moveCommand` turns the new
index into the command: index 0 `{"cmd":"move","to":"top"}`, the last
`{"to":"bottom"}`, up `{"before": <iid at the new index>}`, down
`{"after": …}`. The drag binds to the `Queue` group's `ul` only, so its
indexes are queue indexes and a drop never lands among the `Not queued`
rows. Below 760 px the handle, the buttons and the menu trigger are 44 px
tap targets. A drag holds the page's text selection through `holdSelection`
(`web/src/ui/holdSelection.ts`): it clears any selection and sets
`user-select: none` and no touch callout on the document until the drag
ends (`onEnd`, or `stopDrag`), and the handle itself is `select-none`. The
composer and new-plan file drop zones need no such hold: a file drag starts
outside the page, and the browser selects no page text during it.

- **Pending and rollback.** A sent move sets `pending` (the new iid
  order): the rows show it with a *Moving…* badge and the menu is locked
  until `project.queue` reports that order, or the milestone leaves the
  queue. A failed post, a failed answer, or an answer that does not start
  with "Moved" (a refusal) clears `pending`, so the row goes back, and
  shows the reason in a `role="alert"` line.
- **Confirmation.** A move that passes a `running` entry (`passedRunning`)
  first opens a `UModal` *Move above the running milestone?* with
  `confirmText` and *Cancel* / *Move*. Cancel, Escape or Back sends
  nothing. If the queue changed while it was open, *Move* sends nothing
  and says so.
- **The dependency.** Dragging uses `vue-draggable-plus` (SortableJS,
  pinned in `web/package.json`), the one library added for it: Nuxt UI has
  no sortable list. `forceFallback` keeps touch and mouse the same, and
  `animation` is 0 under `prefers-reduced-motion`. Only `ProjectQueue.vue`
  imports it, and `Stream.vue` loads that component with
  `defineAsyncComponent`, so the library is in the project page's chunks
  and never in the initial bundle or other routes
  ([Bundle budget](#bundle-budget)).

The e2e cases in `web/e2e/project-queue.spec.ts` drag and use the menu on
a three-milestone fixture, cancel and confirm a move above the running
milestone, check the table's order (numbered queued rows, then the
unnumbered planned one), a queued row's figures and that a `Not queued`
row takes no drop, at 390 and 1280 px, and run the axe check.

### Plans

The plan lists and the plan page (`web/src/views/Plan.vue`, route `plans`
at `/projects/:namespace/:name/plans/:plan`) are Tailwind utilities and
Nuxt UI, without scoped CSS. There is one list, `PlanList.vue`, with two
thin hosts: `AllPlans.vue` (route `all-plans` at `/plans`, its own chunk,
heading *Plans*) and the project's Plans tab (`Stream.vue`, `?tab=plans`
on `stream-project`; `projectTabsFor(hasFeature('plans'))` in
`streamTabs.ts` appends it, `milestoneTabs` spreads `streamBaseTabs`
without it). The old list URL `/projects/:namespace/:name/plans` is a
redirect record (`plans-list`) to that tab. `PlanList.vue` loads `GET
/api/v1/plans` (`?project=` when given a project) on mount and on a
project change, not live, and shows *Drafting* (every phase but Created)
and *Milestones created*, each last active first and hidden when empty; a
404 shows an empty list (`AllPlans.vue` shows *Not found*). Each plan is
a `PlanRow.vue` (project only across projects, title, phase, spend, last
activity, and the milestone with its state and a `UProgress` of merged
issues next to its "3/5", or *Not planned* with the GitLab link). On the
project page the milestone shows by title with its `%N` muted beside it
(`milestoneName.ts`, from the project's milestones); `/plans` has no
titles and shows `%N`. The
bar's value, max and accessible name come from `progressBar` in
`milestoneRows.ts`, shared with `MilestoneRow.vue`. *New plan* in
`PlanList.vue` is a link, put into the host's header actions, shown when
`planStartProjects` (`planStart.ts`: the `steer` projects, sorted) is not
empty, also on an empty list. It goes to `planNewTo(project)`: `plan-new`,
with `?project=namespace/name` on a project's Plans tab. Entry points:
*New plan* at the top of the rail, *Plans* in `RailNav.vue` (below
*Metrics*), the project's Plans tab, and *Plans* / *Plan milestone* in the
⌘K Pages group (`searchItems.ts`). The plan page shows the plan's
`message` (`PlanListItem.message`) below the header while the phase is
`Starting` or `Failed`, such as the wait for a project set.

The New plan page (`views/PlanNew.vue`, route `plan-new` at `/plans/new`,
its own chunk, header *New plan*) loads `GET /api/v1/plans` and offers a
`USelectMenu` built by `planStartGroups` and `planStartMenuItems` in
`planStart.ts` (node tests in `test/planStart.test.mjs`): *Projects* first
(the `steer` AgentProjects), then one group per set by name with its
`dormant` entries by `path`, described *dormant, starts with the plan*;
empty groups are left out and a project shows once. `?project=` preselects
an offered project and is ignored otherwise. A text written on the live map comes along
(`planHandover.ts`). The message is a `UTextarea`
(required, capped at 16384 characters with a counter), the title a
`UInput`. *Area* is a `USelectMenu` of *General* and the areas of the
picked project (`GET …/plans/areas`, loaded on every pick; only the answer
for the project still picked counts). A missing areas file shows a hint in
the field's help; a `UAlert` in the `warning` tone below the field
(`data-plan-area-alert`) says which entries break a rule, why the file could
not be read, or why the request failed. `planAreas.ts` builds its lines, at
most 10 and then *and N more*, as plain text (node tests in
`test/planAreas.test.mjs`, browser checks in `e2e/desk-plan-area.spec.ts`).
It never blocks *Start plan*. *Start plan* calls `createPlan(namespace, name, {title,
message})` and pushes the `plans` route of the new plan; a 400 shows on
its field, other errors in a `UAlert`. With nothing offered, a `UEmpty`
says you may not start plans in any project. *Delete* on
the plan page returns to the project's Plans tab. Chat is `PlanChat.vue` (Desk chat parts),
with `PlanFailedTurn.vue` in its bar while the newest message's turn failed (`failedTurn` in
`planFailed.ts`): the reason, the answers that were not applied, and *Send again*, which raises a
used budget first and hands the picks back to the decision window when the decisions changed;
the draft is `PlanDraft.vue` with Edit / Preview, Save, the newer-draft
diff (`planDraft.ts`) and `PlanCreateDialog.vue` (Spec / Autopilot, estimate
from `estimate.ts`). List helpers live in `planRows.ts` (`plansPath` in
its own `plansPath.ts`, so `client.ts` keeps the initial chunk small). See
[Planner](#planner).

The window that reviews a plan's decisions is `PlanDecisionWizard.vue`, a
`UModal` on the plan page and in the live map's panel
([spec](../specs/plan-decision-buttons.spec.md)):

- **Buttons.** *Back* and *Next* (*Send* on the summary) are a full-width row
  in the header's `actions` slot, under the title. The header does not
  scroll, so the row is always visible; `shrink-0` keeps a long question from
  squeezing it. The `#header` slot would replace the title, the X and the
  dialog's accessible name.
- **Fixed top edge.** From 760 px the window is 2rem below the top of the
  screen (`tablet:top-8 tablet:translate-y-0`) and only grows downwards.
  Nuxt UI centres a modal vertically, which would move the buttons with every
  step's height. Below 760 px it fills the screen.
- **Maximum height.** `100dvh - 4rem` is set on the window itself: the
  theme sets it with `sm:`, a breakpoint `style.css` removes.
- **Scrolling.** The modal's body scrolls. A new step starts at its top; an
  error on the same step is scrolled into view. Picking, typing and a poll
  keep the position.
- **No accidental send.** *Send* is off for 500 ms after *Next* opened the
  summary, by a timer (the browser checks freeze the clock). The step button
  *Summary* has no such wait.

Its browser checks are in `e2e/plan-decision-wizard.spec.ts`, and
`e2e/map-panel.spec.ts` opens it on the map.

### Milestone Issues

The milestone's Issues tab (`web/src/components/MilestoneIssues.vue`) is
Tailwind utilities and Nuxt UI tokens, without scoped CSS.

- The table is one grid. From desktop width the column heads and every
  issue row are subgrids of it, so the cells line up with the heads as
  before; a release row spans all columns.
- On phones and tablets the heads are hidden (beside the rail a tablet has
  about 460 px, too little for eleven columns). An issue row shows its number and title
  (and the version it shipped in) on the first line, then its state, merge
  request, done time and labelled figures as a wrapping line. Issue numbers never
  wrap.
- *Written* and *Merged* (`web/src/lines.ts`) show `+added/−deleted`:
  the issue's written lines, and its merged production lines with the
  categories and each companion's share in the tooltip. A partial count
  shows `≥`, an unmeasured one `—`.
- *Done*, after *MR* in a fixed 96 px track, is when the issue merged
  (`mergedAt`): `<RelTime short>`, so `doneTime` in `src/format.ts` writes
  it ("10m ago", "3h ago", then "8 Dec"), with `absTime` in the tooltip and
  `—` for an issue that has not merged. On phones and tablets it is
  labelled `done `.
- An issue with `work` has its badge in the *State* column and its line under
  the title (see [Project state](#project-state)); the others keep their state
  and have one line.
- Release rows (`releaseRows.ts`) sit between the issues in the same order
  and with the same content at every width.
- Links in rows (issue title, merge request, release, pipeline) are at
  least 44 px high on phones.
- Under the table, with the `history` feature, a `UTabs` pill switch
  *Lanes / Board* (`?view=lanes|board`, `issuesView`; Lanes by default)
  picks the `QueueList grouped` lanes or the board. A milestone's *Timeline*
  is its own tab (D2): `milestoneTabsFor(m, history)` lists it only with the
  `history` feature, and `Stream.vue` renders `MilestoneTimeline.vue` (the
  [Timeline](#timeline) from `GET /api/v1/timeline?project=&milestone=`, lazy)
  there. `panelColumn` makes the context panel a slide-over on it, as on
  Issues, so the time axis has the full width. `?view=timeline` becomes
  `?tab=timeline` in `milestoneAlias`; without history the page shows Issues.

**Where cards stay.** The Issues table is a flat grid: no outer card,
`px-3 py-1.5` cells, a quiet `text-xs` head with a bottom border (no band).
Its columns and the **Done** column stay. One-line rows are at most 34 px
high at 1280 px when their cells stay on one line.

The e2e cases `milestone issues › issues and releases@<width>` at 375, 768
and 1280 px check the order of issues and releases, that numbers stay on
one line, the column alignment from desktop width, the stacking below it and
the link heights on a phone (`milestone-issues@<width>.png`); the route checks cover
`stream-milestone-issues` at the three widths. `done times › issues and done
milestones show when they were done@<width>` (375 and 1280 px, journey) reads
the Done cells on the Issues tab and History and finds none in the queue.

### Milestone Decisions

The *Decisions* tab of project and milestone pages (`?tab=decisions`, R6
of the spec "Desk: the Cockpit newest first by issue", D817-P1..P3; the
panels' Decisions views went) is Tailwind utilities and Nuxt UI (a card
keeps a little scoped CSS, `DecisionCard.vue`). On a milestone it is fixed
to the milestone; on a project `ProjectDecisions.vue` adds the milestone
select (`?milestone=` narrows it to one milestone, also a stored one). An
old `?panel=decisions` link is replaced by `?tab=decisions` with its hash
and other parameters (`panelAliasQuery` in `streamTabs.ts`, through
`milestoneAlias` and `projectAlias`). It reads `GET …/decisions` from the
history database only, never GitLab.

- `MilestoneDecisions.vue` is the tab: `milestone` is the IID, 0 for the
  whole project. The search (`?q=`, written 300 ms after the last key) and
  the *All / Active / Superseded* pills (`?state=`) live in the URL; the
  server filters. It groups the cards by issue in the server's order
  (`groupByIssue`); with milestone 0 each group header names its milestone
  (`milestoneLabel` over the `milestones` prop) and links to its tab. The
  `controls` slot takes more filters: `ProjectDecisions.vue` puts the project's
  milestone select there (*All milestones* or one, `?milestone=<iid>`,
  `milestoneFromQuery`; one missing from the project's list shows as
  `%<iid>`). A `#<id>` hash scrolls to its card once the data is there,
  focuses it (the card has `tabindex="-1"`) and highlights it for two
  seconds, also on a later hash change. *All*, the default, lists the
  superseded cards too, so no group needs opening; under *Active* a link
  to a card it hides switches to *All*. Without the
  database (`available: false`) it says "Decisions need the history
  database." and shows no controls.
- `DecisionCard.vue` is one decision with the anchor `#<id>`: title, ID,
  the *Plan* or *Implementation* chip (`kindLabel`), the question, the
  options with *Chosen* first (`optionsOf`), why, the run and the time,
  and *on GitLab*. Agent text goes through the markdown component without
  HTML. A superseded card is muted and links to its successor's card. On a
  phone it stacks without sideways scroll.
- `DecisionChain.vue` renders `chainOf`: per request the requester, the
  instruction, the comment or follow-up (`followUpLabel`) with its state,
  then the decision that replaced it, through the successors.
- `DecisionRevisit.vue` shows the server's `revisit.text` and the action
  `revisitAction` picks for `revisit.mode`: *Revisit* (the pilot command,
  as the queue sends it), a text box with *Comment* (`commentBody`, posted
  to the implement task's notes in the user's name), the command to copy,
  or nothing.
- `decisions.ts` holds the pure parts: the URL state (`stateFromQuery`,
  `searchFromQuery`, `milestoneFromQuery`, `decisionsQuery`), the API
  query (`decisionsSearch`), the grouping, the card's options and the chain.

**Where cards stay.** A decision card keeps a bordered card with `--radius`
corners and no shadow. Heads and labels are sentence case in the five text
sizes ([conventions check](#conventions-check)).

The queue's decision IDs (`QueueList.vue` on the Issues tab) link through
`decisionHref` (`milestoneQueue.ts`): with the `history` feature to the
milestone page's `?tab=decisions#<id>` as a RouterLink, else to the GitLab
comment. The Revisit button stays.

The e2e cases `milestone decisions › …` (fixture
`e2e/fixtures/decisions.ts`) cover the cards, search and chips, the
`#<id>` highlight, the chain, each revisit mode, the empty and
no-database states, a queue ID opening the highlighted card (and linking to
GitLab without the feature) and the project tab's milestone select; the
route checks cover `stream-milestone-decisions` and
`stream-project-decisions` at the three widths.

### Milestone Pilot

The milestone's pilot line (in `CockpitComposer.vue`, see [Cockpit](#cockpit))
and the autopilot queue (`web/src/components/QueueList.vue`, on the Issues
tab and in the context sheet) are Tailwind utilities and Nuxt UI tokens.

- The pilot line: autonomy, cost and *Pilot task*, as the header of the
  Cockpit's composer. On phones the *Pilot task* link is 44 px high. The
  pilot drawer and its *Ask pilot* button are gone (R12 of "Desk: the
  Cockpit"); `milestoneAlias` (`src/streamTabs.ts`) turns an old `?pilot=` and
  `?tab=pilot` into `?tab=cockpit` on load.

- A queue item shows its position, its number (never wrapped), its title
  (two lines, the rest opens on tap) and its state, which wrap onto lines of
  their own where the column is narrow; below come what a waiting item
  waits for (`after #1, #2`, or `for a free slot`), the merge request,
  companion, task and decisions, and for a held item the hold's reason (as
  text) with *Resume*. Links and *Resume* are 44 px high on phones,
  *Revisit* and *Resume* are `UButton`s. The order is `queueRows`
  (`milestoneQueue.ts`).
- An item with `work` shows its badge and line (see
  [Project state](#project-state)). In the *Waiting* lane `waitingRow` leaves
  the line out where the row says the same (`after #1`, `for a free slot`), and
  `for a free slot` where a limit holds the issue.
- On the Issues tab the queue is grouped by lane (`laneGroups`):
  *Running (n of N)* (the view's `running` of `maxParallel`, shown also when
  empty), *Landing*, *Ready to land* (by `readyAt`), *Waiting*, *Held* and
  *Done*; empty lanes are left out, items keep their queue position and
  order. The context sheet keeps the plain list.
- Waves (display only, the layers of the plan graph): every planned item
  shows a chip `W1`, `W2`, … after its number (the view's `wave`; none for
  wave 0, outside the plan), and above the lanes a line says `N waves` when
  the plan has more than one (`waveChip`, `wavesLabel`).
- Owners (the `parallel` grant) get a stepper in the Running heading:
  *Running n of* − N +, the buttons labelled *Fewer at a time* and *More at
  a time* (44 px on phones). A click sends `{"cmd":"parallel","parallel":N}`
  to the spec task, the same as `/agent parallel N`; − is disabled at 1, +
  at 10 (`parallelCommand`). The new limit shows muted as pending until the
  view's `maxParallel` reports it; a failed post or answer drops it. The
  list's status line says *Setting the limit to N…*, then the operator's
  answer. Everyone else sees *Running (n of N)*.
- *Resume* (viewers with the `chat` grant, as on the pause card) sends
  `{"cmd":"resume","issue":N}` to the spec task, the same as
  `/agent resume #N`: it lifts that issue's hold only. The list shows
  *Resuming #N…*, then the operator's answer.

The e2e cases `milestone pilot › pilot composer and prompt link@<width>` and
`milestone pilot › queue lanes, order and numbers@<width>` at 375, 768 and
1280 px check the sideways scroll, the touch heights on a phone, the
prompt link to a closed card, the queue's lanes, order, positions,
one-line numbers, waiting and hold lines, wave chips and count, the Resume
payload and the stepper's payload and pending limit
(`milestone-pilot@<width>.png`,
`milestone-queue@<width>.png`, `milestone-queue-dark@<width>.png`); `stream-milestone-pilot`
is the Cockpit with its composer.

### Cockpit

A milestone page has the Cockpit as its second tab, after Issues and Timeline (D1 of
"Desk: Milestones and Issues first"; spec "Desk: the Cockpit", R9 and
R10; the feed from R7 of "Desk: one scroll, newest first"),
`web/src/components/cockpit/Cockpit.vue`, built from Nuxt UI
components only. Top to bottom: the composer, the pinned cards, the
toolbar, the issue filter's chip, "N new", the steps newest first, and
*Show older* last.

- **Pinned.** The `pinned` slot directly under the composer. It is not
  sticky: it scrolls with the page. On a milestone it holds the
  [Where it stands](#where-it-stands-and-the-problem-page) card, and on the
  `problem` route that problem's thread under it. The
  `#problem-`/`#prompt-` links open that route.
- **Where cards stay.** A pinned card and an event (`EventCard.vue`) keep
  a bordered card with `--radius` corners and no shadow. Folded groups and
  live lines are flat rows, separated by dividers.
- **Toolbar.** An *Expand all* `USwitch` on the left, the search
  (`UInput`, run on Enter as `q`) on the right.
- **Stream.** `useCockpitStream` (`web/src/useCockpitStream.ts`) loads
  `GET /api/v1/stream` for a scope (`{ namespace?, name?, milestoneIID? }`)
  with all of its kinds, the chat kinds only with the feature `chat`
  (`cockpitStreamQuery` in `web/src/stream.ts`). It pages back with
  `loadOlder`, takes newer events on each live change, and exposes `feed`,
  the loaded events as `cockpitFeed(events, { scope, issue, me })` (`me`
  is `session.me?.username`)
  ([Cockpit feed](#cockpit-feed)), and the `issue` filter.
- **Steps.** `CockpitStep.vue` is one step: one line, closed by default,
  a `UButton` toggle with the actor's icon and name (`actorLook` in
  `cockpitStep.ts`: You `i-lucide-user`, Pilot `compass`, Operator `cog`,
  Agent `bot`, CI `circle-check`, a person `user-round`; `stepActorLabel`
  shows a person as `@<author>`) and the clipped summary (`stepSummary`),
  then the issue chip, the state badges (`stepBadges`), and the clock time.
  Every `StreamKind` has a badge in `kindBadge`, the badge table of
  `cockpitStep.ts`: a `Record` over `StreamKind`, so a new kind fails the
  type check until it has a row. A group shows one badge each for its
  newest run, CI and review. Opened
  (`UCollapsible`), it shows today's [event cards](#which-events-show-where):
  the event's, a group's events', a note thread's, the owner's message.
  A message step always shows the state line (`stateLine`: *Sent · 0:05*,
  *Pilot picked it up*, *Answered*, ticking each second while it waits)
  and the pilot's answers under it. *Expand all* opens every step; a step
  opened or closed by hand keeps that until the switch changes.
- **Page size.** `windowed` shows the newest `PAGE_SIZE` (20) steps;
  *Show older* shows 20 more and calls `loadOlder` once fewer than a page
  of loaded steps is left. Steps that come in on top (`stepVersion`
  changes when a step grows) widen the window, and `useNewOnTop` keeps the
  reader's place below the first step with an "N new" button.
- **Issue filter.** The URL hash `#issue-<iid>` is the filter (D944-P1):
  a chip click pushes it, the chip *#919 ×* above the steps clears it, and
  an old `#issue-<iid>` link applies it and scrolls the feed into view.
  With the milestone's `transcript` grant a filtered running issue
  (`liveLines` of the `liveTasks` prop) shows its line and offers its `LiveTranscript` in a
  `UCollapsible`, opened by `?live=1`. The Overview has no filter: issue
  numbers repeat across projects, so its issue shows as plain text.
- **Where it happened.** On a project Cockpit a step also shows a `%iid`
  milestone chip, on the Overview a project chip too (`scopeKind` of
  `CockpitStep.vue`); both are links, not filters.
- **Event links.** `#event-<id>` opens the step that holds the event
  (`holdsEvent`), within the window, and `cockpitEventLink.ts` scrolls,
  focuses and highlights its card.
- **Decisions.** `Cockpit.vue` loads the milestone's decisions
  once (`getDecisions` with `state: 'all'`, reloaded on `task` updates) and
  provides them as `cockpitDecisionsKey` (`cockpitDecision.ts`).
  `CockpitDecision.vue` renders a `decision.recorded` event: the ID linked
  through `decisionHref`, the title, the choice, "Superseded by D…" and the
  loaded decision's `DecisionRevisit`, the same component as the Decisions
  tab. Without the loaded decision it shows the event's data only.
- **Composer** (R12). The `composer` slot comes first; on a milestone it is
  `web/src/components/cockpit/CockpitComposer.vue`, none on a stored
  milestone. Its header is the pilot line ([Milestone Pilot](#milestone-pilot));
  its body the chat `Composer` to the pilot task with the `chat` grant
  (`useChatSend`, no Interrupt), else a `/pilot` note (`useStreamNote`)
  with `steer`, else a read-only line; without a pilot, *No pilot for this
  milestone*. It shows no transcript: the messages and answers are
  message steps of the feed. After a chat send the
  slot's `sent(id)` (`expectAnswer`) reloads the stream, then refetches its
  newest page every 5 s, replacing loaded copies, until the complete answer
  to that message (`chat.agent` with `replyTo` = id, `chatAnswer`) arrives,
  at most 5 minutes, and says "Pilot replied: <first sentence>" once. A
  `/pilot` note's reply is a GitLab comment, so after a note the slot's
  `reload` only reloads the stream. The composer is not sticky: it
  scrolls with the page, on phones too.

#### Cockpit feed

`cockpitFeed(events, { scope, issue })` in `web/src/stream.ts` is a pure
function: one list of steps, newest first, ties in stream order. An owner
message (`chat.user`) and the pilot's answers to it (`replyTo`) are one
step that sorts by its newest part. Every other event is a step of its
own, except the folded kinds, which group per key. Every `StreamKind` has
one class in `cockpitClass` and one actor in `streamActor`, and the type
check fails on a new kind without them:

| Class | Kinds |
|-------|-------|
| `pinned` | `prompt.posted`, `proposal`, `problem.opened`, `needs` |
| `shown` | `pilot.acted`, `pilot.writeFailed`, `chat.user`, `chat.agent`, `note`, `merged`, `closed`, `autopilot`, `autopilot.paused`, `autopilot.resumed`, `release.*`, `retrospective`, `problem.resolved`, `prompt.answered`, `prompt.closed`, `hold.set`, `hold.cleared`, `item.skipped`, `lesson.*` |
| `folded` | `run.started`, `run.finished`, `push`, `ci`, `review`, `checkpoint` |

The function only tells folded from the rest: a `pinned` event is a step
too. The pinned cards on top come from the page's own component
(`WhereItStands`, `ProjectPinned`, the Inbox), not from this map.

- **Groups.** Folded events of one key join one group step until a shown
  event or note thread of the same key breaks it; steps of other keys in
  between do not. Its line is `groupSummary`: "#712 · 3 runs, 2 CI rounds,
  review clean" (parts: runs, counted by `run.started` or, without any, by
  `run.finished`; pushes, CI rounds, `review clean` /
  `review: N findings` / `review with errors`, checkpoints; else
  `N events`). A group with CI or review events is CI's, else the Agent's.
- **Comment threads.** A note thread is a `notes` step. Its actor is the
  newest note's author: `pilot` when `data.bot` is set, `you` when it is
  `me`, else `person` with `author`. Its summary is the newest note's body
  through `commentLine` (the first non-empty line as plain text, cut at 120
  characters), plus "· N comments"; the body is untrusted and shown as text.
- **Scopes.** `milestone` (the default) and `project` key a group by
  project, milestone and issue. `all` (the Overview) keys it by project,
  shows only merges, `closed`, the `autopilot*` and `release.*` kinds,
  retrospectives (`allScopeShown`) and chat, and folds note threads too.
  The summary starts with the project there.
- **Filter.** `issue` keeps the steps of that issue.

- **Stories.** With scopes `milestone` and `project`, `cockpitFeed` builds
  `story` steps: `{ type: 'story', story: 'round' | 'release' | 'pause' |
  'prompt' | 'finish', parts, round? }`. `parts` are oldest first. The key
  comes from the first part (`story:<story>:<event key>`), so it does not
  change while the step grows; the step sorts by its newest part, and
  `stepVersion` counts the parts. Scope `all` builds none.
- **Precedence.** `storyBuckets` takes events first: the finish (the
  `autopilot` event with phase `Done`, the final release, the
  retrospective and the bot's notes on the tracking issue after it), then
  the pairs (`release.*` by `releaseID`, a pause from `autopilot.paused`
  through the next `autopilot.resumed`, `prompt.*` without an issue by
  `promptID`), then the rounds. A part is in one step only. The tracking
  issue is the `issueIID` of the milestone's `autopilot` events; it never
  forms rounds.
- **Rounds.** A round is one issue's events from a `run.started` up to the
  next one; events before the first loaded run form a round of their own.
  The kinds a round holds are listed in `roundKind` in
  `web/src/stream.ts`, a `Record<StreamKind, boolean>`, so a new kind
  fails the type check: the run, push, checkpoint, CI, review, hold,
  pilot, problem, `needs`, prompt, decision, proposal, `merged`, `closed`
  and `item.skipped` kinds. Owner messages, comment threads and
  runtime events without an issue stay as they were.
- **Round number.** `numberRounds` takes it from `runCount` of the round's
  `run.finished`. A running round gets the previous round's number + 1
  when that is loaded; else it has none ("#919 · running: 1 push"), and so
  does a round before the first run. Loaded runs are never counted, so
  *Show older* changes no number.
- **Lines.** `stepSummary` writes a round's line: `#919 · round 2: 1 push,
  2 CI rounds, review clean, held, lifted, merged` (counts first, then
  the badge words of the other kinds in time order, a repeated word once).
  `stepBadges` puts *needs you* first (an open problem, an open prompt, an
  open proposal), then the run, CI and review badges, then the ending
  (*merged*, *closed*, *skipped*, or *held* when the last hold was not
  lifted). `partLine(event, ctx)` is one part's line in an opened step:
  actor, first line of the summary, `kindBadge` and time. `CockpitStep.vue`
  renders each as a `UCollapsible` that opens the part's `EventCard`;
  `holdsEvent` looks into parts, so an `#event-<id>` link opens the step
  and the part. *Expand all* opens the steps, not the parts.

`web/test/cockpitFeed.test.mjs` covers the order, the pairing, the
folding, the actors, the filter and the scopes;
`web/test/cockpitStep.test.mjs` the step line, badge, version and
`holdsEvent`.

#### Live lines

No Cockpit has live lines in its stream: what runs now is in the Now &
next sidebar, whose Running rows
take their text from `liveLines` (`web/src/cockpitLive.ts`), in the words of
[Project state](#project-state): "#712 Working for 4m · implementing · active
20s ago".

#### Project and Overview Cockpits

Both reuse `Cockpit.vue` and `useCockpitStream` with a wider scope, and
have no composer (D9):

- **Project** (R15, `Stream.vue`): scope `{ namespace, name }`. The
  `pinned` slot is `components/cockpit/ProjectPinned.vue`: per milestone
  with open needs (`needsOpen`), its `WhereItStands` card under the milestone's
  name and *Talk to the pilot* to that milestone's Cockpit. The sidebar is
  `ProjectPanel` ([Context panel](#context-panel-and-pause-history)).
- **Overview** (R16, `views/Dashboard.vue`): scope `{}` (all projects).
  The `pinned` slot lists the Inbox's open items as compact cards that link
  to their card in the milestone's Cockpit; nothing is answered there (D6).
  The sidebar is `components/OverviewPanel.vue`: Now & next per project,
  then the summary tiles and the engines' usage meters and limits
  ([Dashboard](#dashboard)). It has the rail and the strip.

No Cockpit part is a custom component: all are Nuxt UI components and
existing Desk components, so the [UI kit](#ui-kit) has no row for them.

#### Cockpit checks

The e2e cases in `web/e2e/cockpit.spec.ts` at 375 and 1280 px check the
steps newest first, one closed line each, the keyboard, the issue chip and
`#issue-<iid>`, 20 steps and *Show older*, `#event-<id>`, *Expand all*, the search, the
problem links, the Live transcript of a filtered issue, no inner scroll (`innerScrollers`) and axe; color-contrast is left to R6 (#641),
as on the cards it reuses. `web/e2e/cockpit-composer.spec.ts` checks the
order from the composer to *Show older*, a sent message on top going from
*Sent* to *Pilot picked it up* to its answer under it, the composer per grant, no pilot, a stored milestone,
the old pilot links, the phone placement and axe; `desk-screen-reader.spec.ts` flow 3 sends a message and hears
the answer. `project-cockpit.spec.ts` and `overview-cockpit.spec.ts` check
the two wider Cockpits, `milestone-panel.spec.ts` the panel and
`inbox-handled.spec.ts` an Inbox link to its card.

### Where it stands and the problem page

*Where it stands* (`web/src/components/WhereItStands.vue`, a `UCard`;
R8 of `desk-chat-feed`, Decision 8) replaced the former *Needs you* column
and its detail pane. It sits under the composer, in the `pinned` slot, and
scrolls with the page.

- **The line.** `whereItStands(milestone, now)` in
  `web/src/whereItStands.ts` (pure) returns `{ line, top, rest }`. The
  line is the phase (*Running*, *In CI*, *Paused*, *Waiting*, *Done*, *Off*), the
  merged issues of the queue (skipped count as done), then the top need
  (`#919 needs you: CI is red on web`: the Inbox item's question, else the pause or
  hold reason, or a proposal) or, when nothing needs you, the Now & next text
  of the most advanced item (landing, ready, running, held, waiting).
  Times in it go through `LocalText`.
- **Needs.** From `needsOpen`: the pause first, then holds, questions and
  proposals. Whether a problem needs an owner is the server's answer: the milestone's
  Inbox items (`MilestoneView.inbox`), never its prompts. The rest the operator works
  on comes last; an issue whose fix is in CI is not listed. `WhereItStandsNeed.vue`
  shows one with its remedies: what it blocks and how long it waits (`needText.ts`),
  questions through `PromptCard`, the pause or hold through `PauseCard`, a
  proposal with *Accept* and *Reject* (the same chat command to the pilot
  task as before). These copies are `unanchored`: the `#prompt-` anchor
  belongs to the thread's card. The top need is open; the others are
  `UCollapsible` rows. Each problem need links to its problem page
  (`issue-<iid>`). The pause totals close the card. The count of
  `needsOpen` is the [RouteTabs](#routetabs) badge of the *Cockpit* tab
  (D674-P2); `?tab=needs` opens the Cockpit (`milestoneAlias`).
- **Problem page.** `/projects/:namespace/:name/milestones/:iid/problems/:problem`
  (name `problem`, `:problem` a row id or `issue-<iid>`, `problemParam`
  in `web/src/problemThread.ts`) is the Cockpit with the card, then the
  problem's thread in the page flow (`data-problem-page`) with *Back to the
  Cockpit*, then the feed (D945-P1). It scrolls into view once.
- **Thread.** `web/src/components/ProblemThread.vue`: the heading (a link
  to the issue) with the status, the cause, `ProblemFacts`, then a
  [DeskChat](#deskchat) of `GET …/problems/{problem}` (`getProblem`, *Show
  older* through its `older` cursor). The `bar` holds one thing: the
  newest open question's `PromptCard`, else the `PauseCard` of the pause
  or hold that belongs to the problem (`needsOpen`), never both. The text
  box writes to the pilot task with `problem: #N` (`problemChatRef`,
  `chatWithPrefix`). A mounted thread wakes the pilot once (`warmTask`,
  `POST …/warm`).
- **Answers.** `PromptCard` and `PauseCard` emit `answer`
  (`AnswerEvent`); the thread shows the owner's message at once
  (`withAnswer`, `localMessages`) until an event at or after it arrives,
  and after 60 s without one adds *No reaction from the operator yet.*
  with the task's logs (Decision 8).
- **Without history.** The thread is the closed questions
  (`promptMessage`) and says that history is off.
- **Old links.** `Stream.vue` replaces `#problem-<iid>` and
  `#prompt-Q<n>` (`problemFromHash`) with their problem page.

**Where cards stay.** Pause and prompt cards in the bar keep a bordered
card with `--radius` corners and no shadow. The other needs are flat
`UCollapsible` rows.

The unit tests are in `web/test/whereItStands.test.mjs`. The e2e cases in
`web/e2e/needs-you.spec.ts` at 375 and 1280 px check the card's line and
a remedy on a milestone paused on red CI, the other needs as rows, the
problem page (card above the thread, no inner scroll), the thread with its
bar and its pilot box, the answer that shows at once, and old links.

### Pause cards

The full pause card (`web/src/components/PauseCard.vue`, in a problem
thread's bar in the Cockpit's pinned cards) and the compact card (`web/src/components/PauseCardCompact.vue`, Inbox, board,
stream) are Tailwind utilities and Nuxt UI tokens, without scoped CSS.

- The full card's reason is block markdown. Its actions, the Way out's
  buttons, *Confirm* and *Cancel* are `UButton`s, at least 44 px high on
  phones, where the action row and each remedy stack into a column and the
  skip select is 16 px. Commands post to the task's chat route as before
  (`pauseCard.ts`).
- `ProblemProgress.vue` shows `report.progress`, which the API sets while no
  owner has to act: what runs now, since when, and the tries used. The card's
  actions then sit in a closed `<details>`, *Step in yourself*. A problem with
  progress has no Inbox item, so it does not count in the Cockpit's badge.
- `ProblemSummary.vue` shows each try with its steps and result (`running`,
  `failed`, `done`). `ProblemFixes.vue` lists the fixes, on the pause card in
  one list with the remedies.
- `PromptCard.vue` says below the options what happens after the answer
  (`thenText`), when an option starts a run or a pipeline.
- The compact card's reason is inline markdown clamped in `Truncated`
  (two lines): a tap opens the rest in place. No `title` holds their text.

**Where cards stay.** Full and compact keep a bordered card with
`--radius` corners and no shadow.

The e2e case `milestone pilot › pause cards: reason opens on tap, Skip
posts@<width>` at 375 and 1280 px opens a clipped history reason on a
phone, checks the button height and the sideways scroll, and asserts the
`skip` command posted by *Skip* (`pause-cards@<width>.png`).

### Board

The Board of a project (`web/src/components/ProjectBoards.vue`, the *Issues* view of the Milestones tab, `?tab=milestones&view=issues`; the old `?view=board` is an alias) and of
a milestone (`web/src/components/Board.vue`, the *Board* view of the
Issues tab, `?tab=issues&view=board`, since R14 of the Cockpit spec), and its cards
(`web/src/components/TaskCard.vue`), are Tailwind utilities and Nuxt UI
tokens, without scoped CSS.

- The four columns (*In progress*, *Needs you*, *CI*, *Review*) sit side
  by side on desktop, two per row on a tablet and stacked on a phone. Every
  column keeps its heading and count; on a phone an empty column is only
  its heading (count 0), without the placeholder.
- `boardColumn` (`web/src/board.ts`) picks the column. *Needs you* holds the
  tasks with an item in the Inbox, whatever their stage; a failed or blocked
  task without one is in *In progress*. The top edges are purple, orange, purple
  for *CI* and grey for *Review*. A card shows the badge and line of its `work`,
  without it its stage.
- A card's title wraps, its badges (`Badge` on `UBadge`) wrap onto further
  lines and the whole card is the link, at least 44 px high.
- On the project's board a milestone's heading wraps; on phones its links
  (the milestone, and the link to the milestone page, which
  `ProjectBoards.vue` still labels *Stream*; it opens the milestone's Issues tab) and the *Plan* card are 44 px high.

**Where cards stay.** Lane heads are `text-xs` sentence case (*In progress*,
*Needs you*), never uppercase. A task card and a milestone link on the
project's board keep a `--border` and `--radius` and have no shadow.

The e2e cases `board › stream-project-board columns and cards@<width>` and
`board › stream-milestone-board columns and cards@<width>` at 375, 768 and
1280 px check the columns per row, the headings and counts, the cards
inside their column with wrapping titles and their heights, the link
heights on a phone and the sideways scroll (`board-project@<width>.png`,
`board-milestone@<width>.png`); the route checks cover
`stream-project-board` and `stream-milestone-board` at the three widths.

### Milestone Retrospective

The milestone's Retrospective tab (`web/src/components/MilestoneRetro.vue`)
is Tailwind utilities and Nuxt UI tokens, without scoped CSS. The tab
shows only once the milestone has a retrospective (`milestoneTabsFor` in
`streamTabs.ts`); a `?tab=retrospective` link without one opens Issues.

- When it was posted and the link to its comment wrap as one line of
  facts; the link is 44 px high on phones. The text, and each leftover's
  body under *Details*, stay block markdown (`Markdown`).
- The cost drivers are a `DataList`: a table from the tablet width, a card
  per driver with labelled cost, tokens and share on phones.
- A leftover's number, title and state wrap onto further lines where the
  column is narrow. On phones its checkbox's label, the state link and the
  *Details* fold are 44 px high (the checkbox keeps its size, the label
  around it takes the tap).
- The follow-up actions (*Draft follow-up milestone*, *Edit the pilot's
  draft*, *Stop waiting*, *Dismiss remaining*, *Create milestone and start
  autopilot*, *Discard*) are `UButton`s, 44 px high on phones, where each
  action row and its hint stack. The editor's title (`UInput`) and
  description (`UTextarea`) are 16 px on phones, and its preview moves
  below the fields. *Create…* and *Discard* keep the focus in the field on
  a press, as the composer's *Send* does: the bottom bar, hidden while a
  field has the focus, would otherwise come back and move them between
  press and release.
- *Dismiss remaining* asks in a `UModal`, like the Desk's other dialogs: it closes
  by its scrim, its button, Escape and the browser's back button
  (`useBackClose`, as the sheets), except while the reply is being sent.
  *Dismiss them* posts as before.

**Where cards stay.** The tab's sections are flat lists (posted facts,
leftovers, cost drivers as a `DataList`); no card wraps the sections.

The e2e case `milestone retrospective › follow-ups: create and dismiss@<width>`
at 375, 768 and 1280 px checks the sideways scroll, the stacked cost
drivers and the hit areas on a phone and the editor's font sizes; it ticks
a leftover, drafts, creates (asserting the `POST …/followup` body), closes
the dialog by back without a post, then dismisses (asserting `POST
…/followups/dismiss`) (`milestone-retro@<width>.png`,
`milestone-retro-editor@<width>.png`, `milestone-retro-dismiss@<width>.png`).
The tab is also among the hit-area routes, and the route checks cover
`stream-milestone-retrospective` at the three widths.

### Metrics tab

The project's and the milestone's Metrics tab, once named Spend (`web/src/components/SpendPanel.vue`,
with `ModelBar.vue`) is Tailwind utilities and tokens, without scoped CSS.

- The totals are [stat tiles](#building-blocks) (`StatTile` in a
  `stat-tiles` grid), the lines a second grid below them.
- Every table is a comparison (the drill-down's milestones, issues, runs or
  calls, by kind, role and model, by kind and model, conflict calls, and
  the tuning tables) and a `DataList` with `scroll`: it keeps its columns
  at every width and scrolls sideways inside its own card on a phone, never
  the page. A long milestone or issue title wraps within 16rem, so it does
  not make the table as wide as the title.
- The drill-down links (crumbs, the bar unit *tokens*/*USD* and a row's
  milestone, issue or run) are 44 px high on phones.
- What the column heads *$ per 1M tokens*, *Subagent share* and *Gate
  blocks per call* and the step-commit line mean, and what a *repeat*
  conflict call is, stand below their table instead of in a hover title.
- A milestone's *old basis* or *mixed basis* mark is in the warning tone.

The e2e cases `spend › stream-project-metrics tables scroll in their
container@<width>`, `spend › stream-milestone-metrics tables scroll in their
container@<width>` and `spend › stream-milestone-metrics calls of a
run@<width>` at 375, 768 and 1280 px check the figures against the
fixture, that neither the page nor the content pane scrolls sideways, and
at 375 px that the comparison tables' containers do (`scrollWidth >
clientWidth`) and the drill-down links are 44 px high
(`stream-project-metrics@<width>.png`, `stream-milestone-metrics@<width>.png`,
`stream-milestone-metrics-calls@<width>.png`). The milestone's Metrics tab is
also among the hit-area routes.

### Metrics tab in detail

What the Metrics tab (once named Spend) shows, field by field; the user side is
[The Metrics tab](../guides/budgets-and-spend.md#the-metrics-tab). It reads
`GET /api/v1/spend` (without the research database the tab says it needs
the database).

* **Totals:** the cost in USD (*n/a* when no call reports or estimates
  one, never $0; *+N calls without cost* when some calls have none, they
  are not in the sum; *N calls not metered* for the calls that report
  neither a cost nor tokens, such as cursor with model `auto`, whose ACP
  session reports no usage; *N of M calls on the old token basis*, or
  *old token basis*, for calls recorded before the token basis was stored,
  see below), input, output, cache read and cache write tokens,
  calls (and subagent calls), checkpoints, duration and the cache-read
  share (cache reads of all input tokens). *Checkpoints* counts the
  checkpoint commits of the scope: those of calls that were cut off and
  those saved without a call (budget stop, lost pod, OOM kill), which add
  no call; the tooltip lists them by reason. Runs recorded before agent calls add their
  cost without tokens: *includes $X from runs before token tracking*.
  A call's tokens include its subagents (the sum of its models), so the
  totals, the drill-down and the breakdowns add up to the same tokens.
  Calls recorded before that count the main thread only. A Desk chat turn
  counts only that turn's tokens, models and cost; turns recorded before
  that counted all earlier turns of their chat session again. A resumed
  call (implementer step, fix round) counts only itself too; a call
  recorded before whose models do not add up to its tokens counts whole
  on its main model, unsplit
  ([What the spend counts](design.md#what-the-spend-counts)).
* **Lines** (`data-spend-lines`, `web/src/lines.ts`): *Written* (the
  scope's `linesAdded`/`linesDeleted`), and at project, milestone and issue
  scope *Merged production* with "M of N measured" and *Cost per 100
  merged production lines* (`mergedLines` of the API, `per100Label`), with
  the cost's basis and unmetered notes. Task and run scopes have written
  lines only ([Merged lines](design.md#merged-lines)).
* **Tab id:** `metrics`; `?tab=spend` is an alias (`tabAlias` in
  `streamTabs.ts`), so old links open the tab, and new links use
  `?tab=metrics`.
* **Token basis:** calls recorded before the token basis was stored count
  tokens differently (subagents and Desk chats). A scope that mixes them
  says *N of M calls on the old token basis* next to its totals (*old
  token basis* when all are old). At project scope each milestone row
  carries a *mixed basis* or *old basis* mark. Only milestones without a
  mark compare on tokens; old rows are not backfilled.
* **Drill-down:** a table one level down, with calls, tokens, cost and a
  share bar per row: a project's milestones, a milestone's issues (and
  its own spec, pilot and retro calls), an issue's runs, a run's calls.
  Clicking a row goes one level down; a project's milestone opens the
  milestone stream's Metrics tab. The position is kept in the query
  (`?tab=metrics&spendIssue=77&spendTask=…&spendRun=2`), so it can be
  linked to and back goes up again; breadcrumbs lead back to the project.
  Calls of no milestone and a milestone's own calls are not split further.
  An issue with a companion repository has a *companion* marker on its row
  (the tooltip names the project): its calls edit both trees and count to
  the home issue.
* **Calls** (a run's): seq, time, kind, role, engine and model (with the
  effort), whether the session was resumed, the engine it fell back from,
  tokens, cost and its source: *reported* by the engine, *estimated*
  from tokens and the `pricing:` table (shown as `~$0.42`), or *n/a*
  (cursor without pricing). A cursor call is *reported* when its ACP
  `usage_update` carries a cost in USD, *estimated* when it has tokens and
  a price, *n/a* otherwise, never $0; the cursor-agent in the agent image
  sends no usage yet. Calls recorded earlier are not re-priced. A call
  with neither a cost nor tokens shows *not metered* as its cost and *—*
  as its tokens.
* **Model bars:** every row of the drill-down (milestones, issues, runs
  and calls) has a stacked bar split by model: the main model first (in
  the progress color), the subagent models after it, each in its own color
  (named in the legend above the table, a model keeps its color in every
  row). Hovering a segment shows the model, its tokens and its cost. The
  bars of a table share one scale, the largest row full width, so rows can
  be compared (e.g. rising step costs). The *tokens | USD* pills above the
  table switch the unit, kept in the query (`?spendUnit=usd`, tokens by
  default) while drilling down. In USD, a row without a known cost draws
  a faint token bar labelled *n/a* (never a $0 bar, on the scale of the
  other token bars), a model without a known cost is left out of the bar
  (named in its tooltip), and an estimated cost is marked `~`. Rows from
  before token tracking have no bar.
* **Breakdowns** by kind, role and model (subagent models as their own),
  highest cost first, each row with its share bar. *By kind* has a *Lines*
  column with the written lines of the implementer kinds (`kindLines`). A row whose calls all
  report neither a cost nor tokens stays a row and shows *not metered*
  instead of *n/a* and 0 tokens; in the drill-down's model list such a
  model is marked *(not metered)*. Cursor's model `auto` reads *cursor
  auto (unmetered)* in both: cursor reports neither the model it picked
  nor the usage.
* **By kind and model:** the calls crossed by kind and model (subagent
  models as their own rows), highest cost first: kind, model, calls,
  output tokens, cache write tokens, cost and cost per 1M tokens, so
  "Opus with large outputs" can be read off. At milestone and issue scope
  *Conflict calls per run* lists the conflict calls of each run (the 20
  most expensive, `conflictRuns` of the API, key `<issue>/<task>/<run>`);
  more than one call marks a repeat. The same questions per issue can be
  asked of the database with [`hack/spend-report.sql`](design.md#spend-report-script).
* **Tuning tables**, each with the average cost per call (of the calls
  with a known cost; *n/a* when none has one), to set the levers in
  [Agents and models](../reference/agents-and-models.md#roles) by:
  * *Review rounds:* the review calls by round. Within a run, round 1 is
    the reviews before the first fix call, round 2 those before the next,
    and so on; the rounds are summed across the scope's runs. A high
    round-1 cost on big changes points at the reviewers'
    `maxInlineDiff`; many rounds at the fixes, not the cap.
  * *Implementer steps: resumed vs fresh:* implement calls by whether
    their session was resumed, with tokens and cost per call
    (`implement.stepSession`).
    * *Step commits* (below the table): the scope's implement calls that
      left lines (their count) and their lines, added plus deleted:
      median, p90 and max, so you can see whether `implement.maxStepLines`
      keeps the steps small, and the step-size gate's nudges in the
      scope (`stepLines` of the API). Hidden without step data (no
      implement call left lines and the gate never nudged).
  * *With vs without subagents:* per role where a subagent ran, the calls
    that ran one (`subagentCalls` above 0) against those that did not,
    with tokens and cost per call and the subagent models' share of the
    tokens (`subagents`). Roles where no subagent ran are left out.
    * *Gate blocks per call* (same table): the read gate's denials
      (`readGateBlocks`) divided by the role's calls, one decimal; empty
      without a block, so projects without a `readGate` see an empty
      column. Many blocks mean the role keeps trying to read whole
      files: tighten the scout's prompt or raise `minLines` if the gate
      blocks reads that are fine.

Shares are of the rows' known cost; a row without a known cost shows
*n/a* there. When no row has a known cost they are shares of the tokens.
The Metrics tab loads when it opens or the drill-down moves; it does not
follow live changes. *Metrics across projects* above its drill-down opens
the [Metrics page](#metrics-page) filtered to the project.
### Metrics page

The user side is [The Metrics page](../guides/metrics-page.md),
[Lines of code](../guides/lines-of-code.md) and
[Measure a prompt change](../guides/prompt-versions.md).

*Metrics* (`/metrics`, `web/src/views/Metrics.vue`; it was the Costs page at
`/costs`) shows what agents cost across every project you may see, and
research when you may read it, how fast the work got done, and how often it
needed someone. `/costs` redirects to `/metrics`
with the same query and hash (`costsRedirect.ts`, a route without a name),
so old links keep their filters. It is in the rail after *Overview*, and so in the phone's
Projects sheet and the bottom bar. The entry shows with the research
database (the `history` feature). The dashboard's *today* and *last 7 days*
chips open it for the last 7 days. Without `?project=` it is the general
view; a project stream's *Metrics* button (`data-project-metrics`) opens it
with `?project=<namespace>/<name>`.

**Tabs and sections** ([spec](../specs/metrics-tabs.spec.md)). `metricsTabs.ts`
lists the four tabs and every section with its tab, its heading's `id` (the
anchor), its title and more words to find it by. The page's *On this tab*
links, the ⌘K entries (`searchItems.ts`) and the headings of the
placeholders come from this list, so a new section starts with an entry
there. A tab is a component (`MetricsOverviewTab.vue`, `MetricsCostTab.vue`,
`MetricsSpeedTab.vue`, `MetricsQualityTab.vue`); all but *Overview* are
chunks of their own.

| Tab | Sections | Requests |
| --- | --- | --- |
| *Overview* | four tiles, *Time per 100 merged lines*, *Spend*, *Plan usage*, *Budgets* | `/costs`, `/metrics/pace`, `/metrics/flow`, `/metrics/cases` |
| *Cost* | the KPI row, *Spend over time*, *Where it goes*, *This month*, *Most expensive*, *Tokens*, *Cost per 100 written lines* | `/costs`, `/costs/top`, `/costs/metrics` |
| *Speed* | four tiles, *Time to finish*, *Latest milestones*, *Merged issues*, *Code*, *Pauses* | `/metrics/pace`, `/metrics/flow`, `/metrics/code`, `/metrics/pauses` |
| *Quality* | five tiles, *Needed you*, *Review findings*, *Prompt versions*, *Context* | `/metrics/cases`, `/metrics/findings`, `/metrics/flow`, `/metrics/versions`, `/costs/metrics` |

`?tab=` names the tab. Without it a section's anchor opens its tab,
`group`, `kind` or `engine` open *Cost* (links from before the tabs), and
anything else *Overview* (`metricsTab`). `useSectionLink.ts` scrolls to the
section the hash names. It follows the section while parts above it still
load, until you scroll yourself.

The filters live in the URL, so a shared link shows the same page:
`?range=` (`30d`, the default, `7d`, `90d`, `month`, `lastMonth`, `12m`) or
`?from=&to=` (a custom range, `YYYY-MM-DD`, both), `?project=<namespace>/<name>`,
and for *Cost* `?group=` (`project`, the default, `kind`, `model`, `engine`),
`?kind=` and `?engine=`. An unknown value counts as its default or no
filter (`web/src/costs.ts`). Changing a filter replaces the query and
reloads the figures, not the page. The project and the range are selects in
the header; the grouping, kind and engine are a row on *Cost* from 760 px and
a sheet behind *Filters (n)* below (see [Filters](#filters)). The other tabs
keep them in the URL but do not send them (`tabFilters`). Days are the
browser's time zone, which
is not in the URL: a shared link shows the same range in your own days.
The project names come from the rail's list (`session.projects`), so the page
does not load it. Until it is there, or when it fails, the filter shows *All
projects* and the project of the URL.

**How the parts load.** A tab sends its requests at once. Each is a
*part* (`metricsParts.ts`) with its state, its data and the filters the data
was loaded with. `MetricsPart.vue` (sections) and `MetricsTile.vue` (one
tile) show it as soon as its answer is there:

- *Another tab.* A part that another tab loaded, or is loading, for the
  same filters is not asked for again. A failed one is. Figures of other
  filters are dropped when a tab opens (`dropOld`), as the tab may not even
  show these filters.
- *First load.* A part that is still loading holds its place: the section's
  heading, "Loading…" and a `USkeleton` of about its later height, hidden
  from screen readers. A new section needs its height there too.
- *Errors.* On *Overview* and *Cost*, `/costs` decides: *No calls* and the
  page's error replace every part, also those that came first. On *Speed*
  and *Quality* the page's error shows once every part has failed. Any other
  part that fails says so under its headings.
  *Download CSV* belongs to `/costs`, the date line in the header to the
  first part that has its answer.
- *Another range or filter.* The old figures stay, and the header says
  "Loading…" until every part has its answer or has failed. The line keeps
  room for the text that is not shown (`data-reserve`, an invisible
  `::after`), so it never changes its height at the end. A part whose new
  request fails loses its old figures. An answer to older filters is dropped.
- *Old and new together.* While figures of different filters are on the tab,
  the old ones are dimmed and have `aria-busy="true"` (`isOld`). Their text
  and links, Nuxt UI's too, take `--text-3`, which keeps its contrast, and
  only the charts fade; an opacity on the text would fail the axe check. A part's notes and
  links use the filters its data was loaded with, not those in the URL.

**Short lists.** `DataList` with `top` shows its first five rows and a
*Show all N* button. `MetricsSwitch.vue` is the pill switch of a section, and
`MetricsProjectPicker.vue` picks the one project *Prompt versions* and
*Context* show while the page has no project filter. Neither is in the URL.

**The tiles** (`metricsTiles.ts`) compare with the period of equal length
before the range. Green means better and red worse: less cost, less time,
fewer cases. Without history for that period (12 months, with a year's
retention) they compare with nothing. A time within 5 % of the one before has no colour, and neither do
more cost and more merged issues.

*Time to finish* (`MetricsPace.vue`, `metricsPace.ts`, `getMetricsPace`):
the elapsed time as a solid line and the time agents worked dashed, per 100
merged production lines or as the median per milestone. A bucket without a
finished milestone has no point; the table view has the milestones per
bucket. Notes name a last week or month that still runs, and the finished
milestones without a measurement. Agents that run at the same time are added
up, so no text may call the gap between the lines waiting time. *Latest
milestones* (`MetricsMilestones.vue`) lists the milestones of these figures.

*Cost* starts with the KPI row (two columns on phones, three on tablets, six on desktop):

- *Known cost* of the range, with the change against the period of equal
  length before it; no change when that period has no known cost or this
  one only calls of unknown cost. Unknown is never $0: such a total shows
  *n/a* (or *not metered*).
- *Month to date* against the same days of last month (the 1st to today's
  day), independent of the range.
- *Calls*, with the subagent calls.
- *Metered tokens* (input, output and cache), in k/M.
- *Cache-read share* and the previous period's.
- *Unknown cost*: the calls without a reported or estimated cost, and the
  calls not metered at all (cursor's model auto).

Below it, once, the token basis note when the range mixes old and new
token bases, and *Research counted since <date>* when research calls are
counted (research cost before that date is only on the research page).
The page says when the history database is not configured (404) or not
connected yet (503), and when a range has no calls. The charts below follow
the [chart rules](#charts).
([Costs page spec](../specs/costs-page.spec.md)).

*Spend over time*: stacked bars of the known cost per bucket (day up to 90
days, week up to 180, month above), a segment per key of the *Group by*
filter: the six keys with the highest known cost in the range, the rest as
*Other*. Calls of unknown cost are not in the bars; a bucket with some says
*+ N unknown calls* in its tooltip and its table row, and a bucket with only
those says *No known cost*. The legend sums each series over the range;
the table view lists every bucket with each series, the total and the
unknown calls. Switching the group refetches and redraws, the page does not
reload.

*This month*: the cumulative known cost of this calendar month up to today
(a solid line, no point after today) against last month's (a dashed, muted
line over all its days), aligned by day of month, so the x axis runs to the
longer month's length and February's line ends at day 28. It does not
follow the range, only the project, kind and engine filters. The legend
gives month to date and the same days of last month, days 1 to today (to
last month's length when today is later), with the change, and names the
dashed line as last month; so does the table view, a row per day with both
cumulative sums (*–* where a line has no point) and the day's calls of
unknown cost in either month. Calls of unknown cost are not in the lines;
the legend counts them per month, up to today and over the same days.

*Where it goes*: horizontal bars of the known cost by project, kind, model
or engine, chosen with `UTabs` pills (it starts on project and is not
the `group` filter). The top six rows by known cost, then *Other*, which sums
the rest, so the bars equal the breakdown's totals. A row whose calls all
have an unknown cost shows *n/a*, never $0, and every row names its calls of
unknown cost. Each project, kind and engine row, in the legend and the table
view, is a link to the page with that filter set (`breakdownLink` in
`costs.ts`: the other filters stay), and a click on its bar does the same.
Model rows have no filter, and neither do *Other* and the legacy "before
calls" row: they are not links.

*Tokens*: metered tokens per bucket stacked by type (input, output, cache
read, cache write) in k/M, with the cache-read share as a line on a second
axis (0 to 100 %, right; the tooltip shows it as a percentage). The share is
cache read of input, cache read and cache write, the Metrics tab's formula, and
has no point for a bucket without tokens; with one bucket it equals the KPI's
share. The legend has the range's totals and the share, the table view a row
per bucket with the calls not metered. Calls that report neither cost nor
tokens are named (*N calls not metered*), never drawn as 0-token bars. A range
that mixes token bases shows the basis note once, in this section.

*Most expensive*: three lists (milestones, issues, runs), up to ten rows each,
ranked by known cost in the range with the page's filters (`getCostsTop`), one at a time with a switch.
A row shows
its label, project, the kind for runs, and the known cost with *+N calls
without cost* when some calls are unknown. A row with only unknown calls shows
*n/a* or *not metered*, never $0.00. The label links into the Metrics drill-down
(`topRowLocation` in `costs.ts`, through `spendLocation`): a milestone row to
the milestone tab, an issue row to its issue, a run row to its task and run;
a run without a milestone (research `research/<name>`, chat) opens the project
tab with the scope query.

*Cost per 100 written lines* (`MetricsBreakdown.vue`) and, on *Quality*, *Context*
(`MetricsContext.vue`): both from `getCostsMetrics`. The tables, one kind at
a time with a switch
(`metricsTables` in `metrics.ts`): one arm table per project with arms,
titled with the project's experiment when it still has the arm, then by
model, effort and step session. A `low` row is greyed out with the hint
*fewer than 5 merged issues: too few to compare*; the cost per 100 lines
carries the merged-issue count. The Context panel shows, for one project, the
median base context per role and the top five tools by result tokens, as
`DataList` tables, so both stack into cards on phones. The kind and engine
filters do not apply, which the section's subtitle says when one is set.

*Prompt versions* (`MetricsVersions.vue`, `metricsVersions.ts`,
`getMetricsVersions`) has two `DataList` tables for one project: prompt
versions by role, and guide versions, newest first by first seen as the
server sends them. The tables are `wide`, so they stay cards below 1180 px.
Per-issue figures are
`—` without issues, the cost per 100 without lines; a `low` row is greyed
out with `lowHint`. The section links the guide on the GitHub mirror.

*Plan usage*: one card per engine with `EngineUsage.vue` (5 h and 7 day
windows), the project the reading came from and its age (`RelTime`). It is
live state (`status.engineUsage`, the freshest reading per engine among the
viewer's projects), not bound to the range or the filters. No chart; an empty
state when no engine has reported.

*Budgets*: the budgets of milestones whose autopilot is not done, the
milestone's own and its issues' (`CostsView.budgets`), sorted by share used.
A row has the title (linking to the milestone or issue page), the project,
spent / limit and a share bar; at 80 % or more the bar uses the warning tone.
Unknown spend reads "unknown" with no bar, never $0. The first 10 show, *Show
all* the rest; an empty state without budgets. Shown only: the page sets and
enforces none. Live state, not bound to the range or the filters.

*Merged issues* (`MetricsFlow.vue`, `metricsFlow.ts`, `getMetricsFlow`) and
*Code* (`MetricsCode.vue`, `metricsCode.ts`, `getMetricsCode`) are side by
side on a desktop. Code draws the written
lines and the merged production lines (added plus deleted) per bucket side
by side (`StackedBars` with `grouped`), tiles for written, merged by
category and the cost per 100 merged production lines, and without a
project filter a per-project table. Merged figures of a partial count read
`≥`, the cost per 100 `≤`; it is `—` when the cost is unknown or there are no
production lines, and its tile notes the measured issues ("2 of 3
measured") and the cost's basis and unmetered notes. *Merged issues* draws the merged
issues per bucket and tiles for the median wall and agent times
(`durationShort`) and the review and fix calls per merged issue. The per-arm table on
*Cost* is of written lines: its `mergedLines` are the implement
calls' lines of merged issues, not the merged lines of Code.

*Review findings* (`MetricsFindings.vue`, `metricsFindings.ts`,
`getMetricsFindings`): a table of counts by project (without a project filter), reviewer and
severity, and one of the 10 most frequent titles with their count
and milestones. Titles are untrusted agent text: rendered as text, and long
ones wrap.

*Needed you* (`MetricsCases.vue`, `metricsCases.ts`, `getMetricsCases`)
and the tab's first tiles. The tiles
show the cases an owner handled and that number per milestone with a merged
issue (one decimal, `—` without one). The loose issues queue counts in the
first only, so the second names the two figures it divides. A stacked chart
shows the cases per bucket by owner, pilot and operator, always all three.
The table by kind counts closed cases, with the pilot's share; its labels
are the pause card's, plus *blocked* and *stalled*. The last table has the 10
most frequent causes an owner handled: untrusted text, rendered as text,
long ones wrap.

*Pauses* (`MetricsPauses.vue`, `metricsPauses.ts`, `getMetricsPauses`)
draws the pauses per
bucket stacked by kind and the paused hours per bucket, tiles for the
pauses, paused time, mean time to resume and open now, tables by kind,
resolver and via with the labels of the milestone's pause card
(`pauseCard.ts`, `pauses.ts`), a per-project table without a project filter, and the ten
longest pauses, each row linking to the milestone (`deskURL` of the
API, `?tab=pilot`, which the Desk opens as the Cockpit). `pausesTruncatedNote` shows when the answer says `truncated`. The figures come from the
`autopilot.paused` and `autopilot.resumed` events
([History](design.md#history)).

*Download CSV* (a menu next to the title, shown when the range has calls):
*Series* saves `costs-series-<from>-<to>.csv`, one row per bucket and key
of the current series (columns bucket, group, key, other, known cost USD,
unknown calls, unmetered calls, input, output, cache read and cache write
tokens, calls, duration ms; the *Other* point has an empty key and `other`
true), *Breakdowns* saves `costs-breakdowns-<from>-<to>.csv` (dimension
project, kind, model or engine, key and the same totals). The files are
built in the browser from the figures on the page, for the current filters
(`web/src/costs.ts`): a `Blob` and an `<a download>` through an object
URL that is revoked after the click, so there is no request and the CSP is
unchanged. RFC 4180 quoting; a cell starting with `=`, `+`, `-`, `@`, a tab or
a carriage return gets a leading `'` (project and model names are
user-controlled, a spreadsheet would run them as formulas). An unknown cost
is an empty cell, never 0; the runs from before agent calls are the key
*before calls*. A byte order mark makes spreadsheets read UTF-8.

**Limits of the figures.** They are what the recorded agent calls say, and
nothing else (`agent_calls`; only *Plan usage* and *Budgets* read live state):

- *API-equivalent cost.* Claude's cost is what the CLI reports, cursor's is
  estimated from tokens and the `pricing:` table. It is not an invoice and
  not the subscription's real spend.
- *Unknown is never $0.* Calls without a cost are not in any cost figure or
  bar; they are counted next to it (*+N unknown calls*), and a figure made
  only of them reads *n/a*. Calls that report neither cost nor tokens
  (cursor's model auto) are *unmetered*, counted separately and never drawn
  as 0-token bars.
- *Mixed token bases.* Calls recorded before the token basis was stored do
  not compare with newer ones; a range that mixes them says so once, under
  the KPI row (and in *Tokens*).
- *Research* is counted since its first stored call (*Research counted since
  <date>*; no backfill, older research cost is only on the research page),
  and only for viewers who may read research: for others the calls of kind
  `research` are not in any figure, and the date is not shown.
- *Buckets* follow the span: day up to 90 days (for the time figures 14),
  week (from Monday) up to 180, month above, in the viewer's time zone (`tz`, sent by the browser, so
  a day edge is local midnight, also across a DST change).
- *Retention.* Calls expire with `research.historyRetention` (a year by
  default); a range starts no earlier than today minus the retention (a named
  range is cut there, a custom `from` before it is refused).
- *Chunk budget.* See [Bundle budget](#bundle-budget).

The e2e route cases `metrics` (*Overview*), `metrics-cost`, `metrics-speed`,
`metrics-quality`, `metrics-dark`, `metrics-speed-dark` and `metrics-filtered`
(`?range=90d&group=model&kind=implement`, an old link that opens *Cost*) run
at every width with the overflow, CSP and axe checks. `e2e/desk-metrics.spec.ts` has the page's own checks, among
them:

- `metrics tabs ask for their own figures`: which requests each tab sends;
- `metrics sections are found by link and search`: an anchor, the links under
  the tabs and ⌘K;
- `metrics Time to finish and Latest milestones`;
- `metrics part held back keeps its place`, `metrics two quick range changes
  end with the second`, and `metrics no calls` and `metrics error replaces
  parts that came first`: how the parts load, with axe in light and dark;
- `metrics filters in a sheet on a phone` and `metrics filters inline from
  760 px`;
- one per section for its figures, legend, table view and colours.

### Research page

A research's page and a run's page (`web/src/views/Research.vue`,
`ResearchRun.vue`), the result they share (`components/ResearchResult.vue`)
and its blocks (`components/blocks/*`) are Tailwind utilities and tokens,
without scoped CSS.

- The header's rows stack on phones: the name, the view and depth badges,
  *Delete* (a `UButton`), the prompt (block markdown, three lines until
  *Show the whole prompt*), then the schedule, agent, last and next run and
  *Run history* one per line, and the feeds. *Delete*, *Show the whole
  prompt*, *Run history*, the feed links and the result's run line are
  44 px high on phones.
- A run's facts (agent, start, duration, spend, retention) and a stats
  block's figures sit two to a row on phones and wrap instead of being cut
  short, so no hover title is needed.
- A table block keeps its columns at every width, each at least 8rem wide;
  on a phone it scrolls sideways inside its own card, never the page. Long
  cells wrap.
- Items and links stack: an item's title wraps and its badges follow it;
  a link's host goes below it on phones. Item titles and links are 44 px
  high there. Markdown blocks and item summaries stay block markdown.

The e2e cases `research pages › research-report blocks@<width>`,
`research pages › research-run blocks@<width>` and `research pages ›
research news flash@<width>` at 375, 768 and 1280 px render a report with
every block type and the news flash, check that neither the page nor the
content pane scrolls sideways, at 375 px that the table's card does, the
figures stack and the header's and the blocks' links and buttons are 44 px
high, and at 1280 px that the table fits and the figures are one row
(`research-report@<width>.png`, `research-run@<width>.png`,
`research-news@<width>.png`). The three pages are also among the hit-area
routes.

### Research list and form

The research list and the one-off form (`web/src/views/Researches.vue`,
`ResearchNew.vue`) are Tailwind utilities and Nuxt UI, without scoped CSS.

- The list is flat, one row per research at every width, split by 1 px
  `--border` dividers with a `--surface-2` hover. The name's link covers
  the row; its lines wrap on phones (the badges go below the name). The
  last run's reason, a hover title before, is a line of its own.
- The form's fields are `UFormField` with `UTextarea`, `UInput` and
  `USelect`; *Depth* is a `URadioGroup` whose items are 44 px high on
  phones. Inputs are 16 px and controls 44 px high on phones, 14 px from a
  tablet on; the selects are as wide as the form on phones. The question's
  counter sits beside its label. *Effort* (Claude models only) is a field
  of its own next to *Agent*. A 400 with a `field` the form knows
  (`prompt`, `depth`, `view`, `topics`, `project`, `agent`) shows on that
  field and marks its control invalid; any other error shows beside
  *Start research*.

The e2e cases `research list and form › research list@<width>`, `… ›
research form submits@<width>` and `… › research form field error@<width>`
at 375, 768 and 1280 px check that neither page scrolls sideways, that a
tap on a card opens its research, that the form posts every choice (depth,
view, topics, agent and effort) and opens the new research, and that a 400
`{error, field: "topics"}` shows on the Topics field only; at 375 px that
*New research* and the form's controls are 44 px high and its inputs 16 px
(`research-list@<width>.png`, `research-new@<width>.png`,
`research-new-error@<width>.png`). Both pages are also among the hit-area
routes (the Depth radios are allowlisted: their items are the hit area),
and the form's known overflow at 375 px is gone.

## Desk behaviour in detail

What the Desk does under the hood, for each view the user guides
[The Desk](../guides/desk.md) and [Steer from the Desk](../guides/steer-from-the-desk.md)
describe in plain words. The endpoints are in [design.md](design.md#desk-api).

### Routes and tabs

The tab lists, defaults and aliases are in `web/src/streamTabs.ts`
(unit-tested in `test/streamTabs.test.mjs`); a tab is always `?tab=`, never
a path (decision 13 of the header and tabs milestone).

- **Dashboard** (`/`): *Projects* (default), *Timeline* (`/?tab=timeline`) and *Cockpit*;
  the old `?tab=activity` and `stream` open the Cockpit, `overview` Projects.
  The summary strip's spend is the UTC day and the last 7 days. *Recently
  done* shows the newest 10, *Show all* loads up to 200. A milestone row's
  cost is a dash when unknown, never $0. A user with research alone starts
  at `/research`.
- **Map** (`/map`): the [live map](#live-map). `?at=<card id>` is the card in
  view, `?view=list` the list. Going to a card adds an entry for Back, zooming
  replaces it. `?talk=1` opens the panel once and is then dropped.
- **Project** (`/projects/<namespace>/<name>`, `projectTabsFor`):
  *Milestones* (default) *| History | Cockpit* (the [project Cockpit](#cockpit))
  *| Decisions | Metrics*, plus [*Loose issues*](#loose-issues-tab) and *Plans* with their
  features (`?tab=plans` without it opens *Milestones*). *Milestones* has a
  *Queue | Issues* view switch (`?view=issues`, `ProjectBoards.vue`; Queue
  has no `?view=`). *Loose issues* has the views *Queue | Add issues | Done |
  Pilot* (`?view=add`, `done`, `pilot`; none for Queue). A tab keeps only its
  own `?view=`: a link to another tab drops it (`projectTabQuery`).
  *History* (`?tab=history`) holds `ProjectFinishing`,
  then the done milestones, up to 200. The removed tabs
  (`projectTabAliases`): `activity` and `stream` → *Cockpit*;
  `board` → `{ tab: 'milestones', view: 'issues' }`; `projectAlias` also
  rewrites `?view=board` to `?view=issues`, keeping the other parameters
  and the hash. A milestone's `?view=board` keeps its meaning. An old `?panel=decisions` →
  `?tab=decisions` (`panelAliasQuery`).
- **Milestone** (`…/milestones/<iid>`, `milestoneTabsFor`): *Cockpit*
  (default, see [Cockpit](#cockpit)) *| Issues | Decisions | Metrics*, then
  *Retrospective* once one exists; no *Plans*. While the milestone loads,
  `?tab=` is read against all its tabs, so a `?tab=retrospective` link
  waits; once loaded, a hidden tab falls back to *Cockpit*. The `problem`
  route and a `#prompt-Q<n>` or `#problem-<iid>` link open *Cockpit*, where
  the card and the thread show ([Where it stands](#where-it-stands-and-the-problem-page)). The pilot's
  composer is at the top of the Cockpit ([Cockpit](#cockpit)).
- **Milestone aliases** (`milestoneAlias`, R14 of the Cockpit spec,
  D789-P1/P2): the removed tabs open where their content moved, and
  Stream.vue replaces the URL on load: `activity`, `stream`, `needs` and
  `pilot` → *Cockpit*; `?panel=decisions` → `?tab=decisions`, the hash
  kept (`panelAliasQuery`); `board` → `?tab=issues&view=board`, the Board view of the Issues tab
  (`issuesView`). `?pilot=` goes too. Until the URL is replaced,
  `milestoneTabFromRoute` reads the old id as its new tab.
- **Aliases** (`tabAlias`), so old links keep working: `spend` →
  `metrics`, `details` → `overview` (task). The global `stream` →
  `activity` entry is a leftover: every page that had *Activity* maps
  `stream` itself. The dashboard's `activity`, `stream` and `overview` open
  *Cockpit*, and a task's `chat` opens *Overview* (`taskTabAliases`, R18;
  `chat` stays out of `tabAliases` because it is a plan tab). Unknown,
  empty or repeated values fall back to the first known one, else the
  default (`tabFromQuery`).
- The view tabs are one [RouteTabs](#routetabs) strip; the default tab
  drops `?tab=` (`tabQuery`). Project: Milestones first, the Cockpit second; milestone: Issues, Timeline, the Cockpit. An alias without a tab (`overview` on the dashboard) means the list's first tab.
- **Links into the Cockpit (D6).** The Desk's own links to a Cockpit card or
  thread carry `?tab=cockpit` (`inboxRoute.ts`, the Now & next rows,
  `EventCard.vue`, `DecisionRevisit.vue`). A link without `?tab=` from outside
  (a GitLab comment, an old notification, a bookmark) opens the Cockpit when its hash
  starts with `#prompt-`, `#issue-` or `#problem-`, or is `#pinned`, or it has
  `?live=1`: `cockpitQuery(query, hash)` in `streamTabs.ts`, which
  `milestoneAlias` and `projectAlias` call with the hash, returns the query
  with `tab: 'cockpit'`, and `Stream.vue` replaces the URL, keeping the hash.
  A link with another `?tab=` keeps it; `liveless` drops `?live=` from links to other tabs. Scope tabs keep a chosen view tab where the
  target has it and open its default otherwise.
- **Issue page** (`…/milestones/<iid>/issues/<issue>`): the *Task* section
  holds the task page's tabs by `?tab=`; its stream is `GET /api/v1/stream`
  with `issue=`. It reads the snapshot and history, so a closed milestone's
  issue opens after its tasks are gone.
- **Task page** (`taskTabs`): *Overview | Live | Logs | Calls*, each
  shown when it has content, Overview always. Overview starts with the stat
  tiles (runs, spend, branch, last push), holds the GitLab *Conversation*
  that was on the removed *Chat* tab, and ends with the pod and its
  conditions (D673-P1); there is no *Details* tab and no task chat (the
  pilot is the only Desk chat, R18). An old `#live-transcript`
  link without `?tab=` opens *Live* (`taskTabFromRoute`). Only the open tab
  is loaded.
- The Desk has no projects list or separate board and milestone pages; the
  old paths show Not found. Task and research pages keep their URLs.
- **Stored milestones.** With the research database a closed milestone whose
  tasks are gone answers from the snapshot (`stored`): no *Board* view, no
  composer; the Cockpit shows the events. Milestones
  closed before the snapshot existed are filled in once by the operator's
  backfill (see [Research internals](research.md#database)): issues with states
  and merge requests and the retrospective's text, but no leftovers and only
  the spend `agent_calls` still holds.

### Which events show where

Every event kind belongs to one of two lists, the pilot's kinds or the
runtime kinds, never both (`pilotKinds` and `runtimeKinds` in
`internal/ui/stream.go`, mirrored as `pilotStreamKinds` and
`runtimeStreamKinds` in `web/src/stream.ts`); the names date from the
removed pilot drawer and Activity tab. Every Cockpit asks for both, and
the [Cockpit feed](#cockpit-feed) sorts them:

- *Pilot*: `prompt.posted`, `prompt.answered`, `prompt.closed`, `needs`,
  `autopilot`, `autopilot.paused`, `autopilot.resumed`, `proposal`,
  `pilot.writeFailed`, `note`, `chat.user`, `chat.agent`,
  `release.decided`, `release.started`, `release.ended` and
  `retrospective`.
- *Runtime*: `run.started`, `run.finished`, `push`, `checkpoint` (a budget
  stop, a lost pod or an OOM kill), `ci`, `review`, `merged` and `closed`.

`companion.merged` is in neither list: it only feeds the merged lines
([Merged lines](design.md#merged-lines)) and is not shown in any stream.

The project's and the Overview's *Cockpit* show all kinds, and every kind
can be asked for with `kinds=`. A `prompt.posted` event is one line,
"Q12 asked: …", with the prompt's state badge while the milestone view
still has it, and a link to its card; no stream row has answer buttons. The bot's mirror comments
(`ai-operator:prompt` and its answer reply) are hidden from the note
threads, so a prompt shows once.

### Context panel and pause history

The project's sidebar (`ProjectPanel.vue`, R9 of "Desk: the Cockpit newest
first by issue") is Now & next across the project, the same `NowNext` as
a milestone's ([Milestone panel](#milestone-panel)), fed by
`projectNowAndNext` (`nowAndNext.ts`) from the project detail and the
loaded milestone view:

- **Running** and **Waiting** of every milestone, grouped under its title
  (`NowGroup`, keyed by the milestone's IID). The project detail has each
  milestone's tasks and spec task, not its queue lanes (D822-P1), so
  `projectItems` makes queue items of them (lane held for an Active spec
  item with a hold; lane running for a task in phase Running or Queued, or
  with its pipeline still running) and the milestone's rules (`laneRows`)
  sort them. A row links to its milestone's Cockpit filtered to the issue
  (`#issue-<iid>`), with `?live=1` for a live run under the transcript
  grant, which is the project's (the loaded milestone view's
  `permissions.transcript`).
- **Up next** of the milestone that runs first: the project page loads the
  view of the first queue entry in state `running`, and its items give Up
  next with the same cap; *+N more* opens its Issues tab. While no
  milestone runs, Up next is empty.
- **Milestones**: the whole project queue, "running · 3 of 9 merged".
- **History** (`ProjectHistory.vue`), a `UCollapsible` at the bottom,
  closed by default and not remembered (D822-P2), open while a day is
  picked: the loaded milestone's companions and the last 30 days, the day
  cells, a grid of 24 px targets (WCAG 2.5.8) with one shared tooltip, then
  runs and spend and the four totals against the previous 30 days. A day
  pages the project's Cockpit back to its end (`dayEndCursor`, the scope's
  `before` in `useCockpitStream`; live events do not add to it), *Back to
  now* returns.

It has the rail and the strip of the milestone's sidebar. `projectAlias`
drops the old `?panel=queue`, and `Stream.vue` opens the sheet for it below
1180 px. The old Queue view's queue list is not kept: Up next, Milestones
and the Milestones tab cover it (D822-P3). Decisions are a tab.

What needs you is the Cockpit's pinned cards (`ProjectPinned`), and the
Inbox across projects; a milestone page has `MilestonePanel`.

Every page with a panel uses one layout, `components/ContextLayout.vue`
(decision 6 of [the one-look spec](../specs/desk-one-look.spec.md)): from
1180 px its `panel` slot is a 320 px column beside the content; below, the
content has the full width and the panel is a `USlideover` from the right,
closed by default and loaded only there. The page binds `v-model:open` to
the Now strip and shows it only while the default slot's `sheet` is true;
an old `?panel=` link opens the sheet. Back and
Escape close the sheet (`useBackClose` with `keepOnQuery`, so a query change
inside it keeps it open; a link inside it closes it), focus returns to
`opener`, the strip that opened it, and widening past 1180 px closes it.
`column: false` keeps the panel a sheet at every width, for content that
needs the full width: a milestone's Issues tab (the table's fixed columns).
The e2e `context sheet …` cases check the project's closed sheet below
1180 px (each way to close it, its fit), the column at 1180 px and that the
Cockpit, Milestones and Issues beside it do not scroll sideways;
`project-cockpit.spec.ts` checks the sidebar's groups and links, History's
day jump, the rail, the strip and the old links.

### Milestone panel

A milestone page's panel is the **Now & next** sidebar (R7 of "Desk: the
Cockpit newest first by issue"): `components/MilestonePanel.vue` is its
frame (the `Now & next` landmark and title) and feeds
`components/NowNext.vue` from `nowAndNext` (`nowAndNext.ts`) with the
milestone's queue items and tasks, the project's queue and `useNow()`:

- **Running** and **Waiting**: each row is a router link to the Cockpit
  tab filtered to the issue (`#issue-<iid>`, the other query parameters
  kept, `?tab=` dropped). With the transcript grant a running row with a
  live run adds `?live=1`, which opens the issue's Live transcript under the filter.
- **Up next**: at most 5, then *+N more* to the Issues tab.
- **Milestones**: this one ("3 of 9 merged", `aria-current="page"`), then
  the next 3 of the project queue, each a link to its Cockpit.

`NowNext` takes Running and Waiting as rows grouped under headings
(`NowGroup`), so the project and the Overview can group them by milestone
or project (D820-P3). With nothing running, waiting or next it shows
"Nothing running" (`UEmpty`).

There is one view, so no `?panel=`: `milestoneAlias` drops the old
`?panel=issues` and `?panel=queue`, and `Stream.vue` opens the sheet for
them below 1180 px (D820-P2). A followed link closes the sheet without
returning focus to its opener (`opener` false), and the router does not
jump to the top for a `#issue-` link on the same page, so the thread stays
in view on phones.

**The rail and the strip** (R8, #821):

- **The rail.** `Stream.vue` passes `collapsible` to `ContextLayout`. The
  column then has a *Collapse Now & next* button in its top corner, and
  collapsed it is a 52 px rail with *Expand Now & next* and the `rail`
  slot: `components/NowRail.vue`, the running, waiting and next counts of
  `nowAndNext(...).counts`, each an icon and a number with a
  screen-reader label ("2 running"). After a toggle, focus moves to the
  other button. Sheets have no rail.
- **The rail state** is the browser's, the same on every page (D821-P1):
  `useSidebarCollapsed()` (`sidebarRail.ts`) is one shared ref, backed by
  `localStorage` under `desk.sidebar` (`rail` or `column`), guarded like
  the theme (a missing, unknown or unreadable value is the column), and
  updated from the `storage` event when another tab changes it.
- **The strip.** Where the sidebar is a sheet (below 1180 px, and on the
  Issues tab) one full-width `UButton` above the tab row opens it, part of
  the header block, not a second row of tabs: `nowStripText(counts)`,
  such as "1 running · 2 waiting · next #283", or "Nothing running". Its
  name is "Now & next: …", with `aria-haspopup="dialog"` and
  `aria-expanded`; it is the `opener` that Escape returns focus to.

The panel, rail and strip styles are scoped, not Tailwind utilities, and
they use icons the initial bundle already has: the initial budget is at
its cap (see [Bundle budget](#bundle-budget)). `e2e/milestone-panel.spec.ts`
checks the four sections at 1280 px and 390 px, the row links, the old
links, collapse, reload and expand at 1280 px, the strip at 390 px,
Escape, focus return and axe.

The milestone API carries the **pause history** (`pauses`, from the
`autopilot.paused`/`autopilot.resumed` events within the history
retention): the newest 20 pauses with kind, reason, start, end, who resolved
each and how (`via`), an open one counting up to now, plus totals (time
paused, per kind, mean time to resume, per resolver and per way it ended).
It is absent without the history database.

### Live map

`/map` ([its spec](../specs/desk-live-map.spec.md), the user page is
[The live map](../guides/live-map.md)). `views/Map.vue` is the page,
`ui/MapCanvas.vue` the camera and input. What needs no DOM is in `src/map/`
and tested in `test/map*.test.mjs`:

- `camera.ts`: where the window looks, zooming at a point, the flight between
  two places, and `stepOf`, what a card shows at a width in pixels. The zoom
  number itself is never used, so a phone and a wide screen agree.
- `places.ts`: where each card stands, and its form, which follows from the
  place. The issues of a milestone stand in the order in which they are built
  (`orderOf`: what waits for another one comes after it, and where that leaves a
  choice, `position` in the snapshot, the place in the milestone's order, decides),
  in three parts from the top (`seats`). The merged ones are lines, folded into one
  when there are more than 6 (`few`); `Map.vue` keeps which milestones are unfolded, as
  long as the page is open. Those at work are large cards, one below the other, and two
  side by side from 1100 px of page width (`bandOf`). Those that wait are tiles in
  up to four columns, two on a phone, as wide as the columns that are filled leave
  them. `order.ts` chooses their cells. They stay while the issues that have one
  keep their order and what is new comes after them; else, and each time the page
  opens, all are chosen anew. With more than 12 waiting issues (`many`) only the next
  ones are tiles, `soon` says how many, and the others lines. A release stands at its
  issue: at the end of a merged line, else below or beside it, and with that many
  waiting issues on a phone on a track at the bottom. `Stand` is what a milestone needs to draw what stands for its issues.
  A window that is higher than wide has cells of its own shape. A cell
  is as high as its milestone, a milestone only as high as what is in it, and `gridOf` picks the columns that show the map
  largest, for the window as it is when the page opens. They then stay, so the
  bars of a phone's browser move no card. What is quiet stands below the cells.
  The places are kept in `localStorage` (`desk-map-wide`, `desk-map-tall`, and for the map
  of a project `desk-map-in-wide:<project>` and `desk-map-in-tall:<project>`), but
  a card can still shift: a milestone that gets higher or lower, for example
  after a merge, moves what is below it, and opening the page closes the gaps
  between the cells and picks the columns anew. The memory has a version (`v`):
  raise it when the rows of places change, and `memoryFrom` lays the map out
  anew.
  A plan has its drafts in it (`drafts`): columns beside each other, at least two, so that a
  second draft does not move the first (`draftBoxes`). A plan much wider than high
  (`planFlat`) has no room for them and is a card like the others. Requirements get no
  place: `Layout.requirements` has those of each draft, which draws them as rows. Their
  address, as in a hit of *Find*, leads to the draft (`nearest`).
- `lines.ts`: which lines show, and how each one is drawn. The layout gives the
  arrows between issues (`Layout.arrows`): one per known dependency between two
  tiles, but none where a way over others says it already, and one from a large card to
  a tile whose only open blocker it is. None starts or ends at a merged line. Releases that come one
  after another at the same issue are the exception: each has its arrow from the
  one before. On the track of a phone the next one side by side has none, since
  the track leads there, and one farther along has its arrow from the issue. An
  arrow is green when the card at its tip is done, and purple when
  that one is at work. What its ends look like (`tip`) says how the two belong
  together ([Lines](live-map-design.md#lines)).
- `ways.ts`: how the lines run through the gaps between the cards. Those of a
  milestone are found together, once until something in it moves (`groundOf`). A
  line keeps at least 8 px from an arrow head and from another line beside it,
  once the milestone is in view (`measures`); with about six or more agents at
  work in it, it may come closer. Two may cross. Arrows from the same issue are
  one line that forks, and arrows into the same one join. All heads have one
  size, and at the track they stand at the diamond. The search takes at most
  `most` steps for a milestone, counted and not timed, so the same map has the
  same lines everywhere; the best ways found by then count. With steps left, the
  ways with the longest detours look for a shorter one with fewer crossings. The
  row between two rows of tiles is always a lane. An arrow without a way is left
  out (`Plan.lost`), and the name of the card's link says *After #281* in every
  state (`comesAfter`). A merge request without an agent has no line on a phone,
  and none elsewhere when it finds no way (`Plan.quiet`): the card says *of
  #283*, and the line shows only while one of its two ends is in view or has the
  pointer or the focus. Tests check that no line runs behind a card it does not
  belong to, with 1 to 40 issues in every mix of states, chains and branches.
  Merge requests of a milestone stand in the order of their issues, below it in
  the order of the tiles from left to right.
- `atWork.ts`: which issue is a large card (`isLarge`), and `fold`, which takes its
  agent, its merge requests and their pipelines out of what is drawn. The stream still
  has all of them, since old addresses (`leadsTo`), Find, the panel and the pages need each
  one. `Map.vue` folds once, and the canvas and the list get the same cards.
- `workCard.ts`: what a large card says (`saidOf`), also as one line for the list and as
  the name of its link, and how much of it shows in a room (`workShows`). `workHeight`
  is how high it has to be to say all. Both keep room for a fixed number of lines of the
  transcript, whatever number there is.
- `useIssueRun.ts`: the run whose [live transcript](#live-transcript) the page, the large
  card and the panel read. The stream of the map names it (`issueInfo.transcript`) only while
  it is in progress and for who may read it. One that ends while one reads is kept.
  `transcriptLines.ts` makes one row of text of each entry, which `MapLines.vue` draws on
  the card and in the panel.
- `describe.ts`: a card's words, tone, mark, facts and page. What goes on has the
  words and colours of the other pages ([Project state](#project-state)). A card
  that needs you says so; a project does when anything in it does, and has no dot.
- `kept.ts`: which changes of a draft one has pressed *Keep* on, by the draft and its
  revision, in `localStorage` (`desk-map-kept`, the newest 200). `withoutKept` takes the
  marks off the cards before anything draws them.
- `created.ts`: a draft that became a milestone. `useCreated` gives the card an address of
  the draft leads to (`lead`): at once when its card goes while one looks at it, but not
  while one writes, and for an old address after asking the plan. Until the answer is there
  (`asking`) `Map.vue` does not rewrite the address.
- `mapStore.ts`: applies a `change` and finds cards.
- `address.ts`: builds every address of the map. One that is built by hand loses `in`, and
  with it the map one is on.
- `usePlaces.ts`: a layout and its memory. `Map.vue` has two, the whole map's and that of
  the project one is in.
- `past.ts` and `usePast.ts`: the finished milestones on [a project's own map](#a-projects-own-map).

**The look** follows [the live map's design system](live-map-design.md): one sign
for each question about a card. Read it before you add a kind of card, a state, a
line or a value.

**The faces.** `MapCardView.vue` is a card's link, edge and colour. What a card
says is in a component per kind: `MapProject`, `MapMilestone`, `MapWork` (an issue at
work, with `MapSteps`), `MapIssue` (tile, line), `MapRelease` (tile, diamond, track), `MapMerge`, `MapAgent`, `MapPipeline`
`MapPlan`, `MapDraft` (a milestone to be, with its requirements as rows), and on a project's
own map `MapMonth` and `MapPast`. They share the props of `face.ts` and these parts:

- `MapPaper`: a header, a body and a footer, as high as their text. A line that
  does not fit whole is left out, and a button in it is `inert` (`hideCut`).
  What needs the owner (`MapCardNeeds`) therefore stands right below the
  header. What it blocks and how long it waits stand below its button only in the room of
  one more button (`spare`); `needName` has all of it for the name of the card and the
  button. The card in view is cut nowhere (`Room.whole`).
- `MapSeal`: the outline of a kind of card in the colour of its state, with the
  mark in it. The parent gives its height.
- `MapRing`: CI jobs as a ring, for `MapWork`, for `MapPipeline` and close up for
  `MapRelease`. It takes the stored jobs and its size, and knows nothing of the
  card around it. It is hidden from screen readers; `CardText.jobs` says the same in
  the card's name.
- `MapHead` (seal, number, state, links), `MapCardNeeds`, `MapFacts`, `MapLinks`
  (*Open*, or *Open page* for a card without a page here, *GitLab*, and *Talk* where the card is wide enough), and
  `MapMark`, the sign of a state. A state word that does not fit whole is left
  out and its sign stays. Where a shorter word says the same, `fitting` in
  `face.ts` picks the longest one that fits.
  A card too low for text is its seal: a coloured block without a word or a sign
  says nothing.
- `MapChange`: *New* or *Changed*, a sign and a word without a colour of a state. On a draft too
  narrow for both it stands in place of `MapHead`.
- `MapMerged`: what stands in a milestone in place of its merged issues while
  their lines are too low or too narrow to read (`rowReads` in `camera.ts`): how
  many were merged, closed or skipped, and their numbers if all of them fit. The
  merged ones come and go together, and `Placed.reads` is the place that decides it. On
  a phone they can be read before the large cards can, so it does not show there. The
  note takes the area of the merged rows (`Stand.area`), as shares of the milestone,
  so it keeps to it during a zoom. It is no target and is hidden from screen
  readers: a click there goes to the milestone. The place of a single line, which is one
  merged issue or all the folded ones, has no room for the note: there only the count
  beside the milestone's name says how many are merged.

The line of folded merged issues is a `UButton` in `MapCanvas` (`data-map-fold`), not a
card: it belongs to no issue and has no address.

**Colours.** `stateLook` in `face.ts` is the one table of colours, by the mark
of a state (`CardText.mark`): `--fill`, `--ink`, `--edge`, `--word` and `--paper`.
An element with one of its classes, and what is in it, takes its colours from these
five. A tile is one up to `closeUp`, which is the closest step or the card in
view, and then a card on a light tint with the colour at its edge and in its seal, so
purple never fills what one reads. A tile says in its last line what happens,
what it needs (`asksFor`: the question, else what is wrong in one sentence),
what it waits for or why it is held (`waitsFor`). The name of its link has the
last two at every size. Milestones, plans and merge requests are paper at every
size. On a tile `--word` is the tile's own text colour, and on orange `--text-2`
too, so coloured and grey texts of shared parts are readable there without a
prop. `test/contrast.test.mjs` reads the table and checks its pairs, and an axe
check walks over every kind of card in orange, purple and green at the small
steps, light and dark.

**The pages.** `?at=<card>&page=1` lays the page of a card over the map.
`pages.ts` says which card has which page, what is a new push of the wheel, and
which issues a milestone's page lists where. `steps.ts` is the five steps of an
issue and what each says, for its page from the task (`ofTask`) and for its large card from
the stream (`ofCard`). `MapPage.vue` is the band on top and loads with the
first zoom; `MapPageMilestone`, `MapPageIssue`, `MapPagePlan` and `MapPagePast` (a finished
milestone) are what is in it, and load the milestone, the task or the plan. States, titles and the command
come from the map, so they are live; the command and the run with a transcript are only
in it for who may read transcripts. `LiveTranscript` loads with the first page that shows one,
and the page itself is a reader too, so the lines go to the next step without a new stream.

- **A plan's page acts.** `MapDraftChange` has *Keep*, *Undo*, *Redo* and *Remove* for one draft,
  and is in the panel too (`MapPanelDrafts`). A click sends one request, also a double one, and
  a `409` shows the version the server sent. *Create* stands on the next draft
  (`nextToCreate`) and opens the plan page's `PlanCreateDialog`, which loads with the click.
  It is off while this browser has an unsaved edit of that draft.
- The page lies in the flow of the Desk's page, which scrolls it. The map stays
  mounted behind it, `inert`, invisible once the page has grown, and with the size
  it had, so its camera does not move. `Map.vue` keeps the card it is on in
  `mapAsked`.
- `MapCanvas` stops at the size one flies to (`bounded`). `ended` says that the
  window is there, and then a new push, a pinch, `+` or a click emits `enter`. Where a
  card gets no larger than it is in its milestone, a new push or `+` goes on to it first
  (`onwardTo`), so each leads one level in. The
  rest of a push that opened or closed a page is spent (`spend`). A second press on the
  same spot during a flight belongs to the first one (`pressed`): the camera flies on.
- `history.state.mapPage` says whether a page was opened from the map or from
  another page. Without it, as in a link, *Back to the map* replaces the address.
- The page grows out of its card by a `clip-path` that the Web Animations API
  runs, which the CSP allows, and not at all with reduced motion.

**CI jobs.** Open issues and releases have `pipelines` on their card, from
what the operator stores ([job events](design.md#gitlab-webhooks)). The stream sends
them once, and `withJobs` in `atWork.ts` gives the card of a pipeline its own.
`src/map/jobs.ts` turns them into words, rows, links and the parts of the ring, so
that a card, a page and the list say the same. Without jobs it returns nothing, and
its callers say what they said before there were any.

- `MapJobs.vue` is the list in the CI and Release steps. The page takes the jobs from
  the card, which the stream keeps current, else from the task's `status.ci`
  (`pipelinesOf`). A write of jobs does not load the task again.
- Its rows are keyed by the ID of the job. A row that moves loses the focus in the
  browser, so the list gives it back.
- The link to a log is built from the pipeline's URL, which comes from GitLab's API.
  A job event cannot place a link.

**The bar of a milestone.** Its merged, running, stuck and *needs you* parts
have 3:1 on the paper (`test/contrast.test.mjs`). The part that waits is the
empty track and has less, since it is what the others stand out from. So the
bar is never the only sign: *2 of 8 merged* stays as text beside it.

The link lies below the face, and the face lets clicks through
(`pointer-events-none`). A button in a face needs `pointer-events-auto` and at
least 24 px. One that leads to another card also calls `flyKey`'s function, so
that a second press while the camera moves does not stop it.

**Type.** The map has its own sizes in `style.css`: `text-map-note` (11 px),
`text-map` (12), `text-map-title` (14) and `text-map-lead` (15), each one pixel
more on a phone, and `text-map-sheet` (17, on a phone 16) for the title of a
milestone. They do not follow the zoom: the room of a card, not the zoom,
decides how much it says. In a tile it also picks the size of the name
(`tileText` in `face.ts`): the largest of `text-map-sheet`, `text-map-lead`,
`text-map-title` and `text-meta` (13) at which the name fits whole on three lines
and leaves the note one, or up to two when the issue needs its owner. A name too
long for that has the smallest one and is cut where the tile ends, after two
lines while the note has none. The note takes
all lines still free. The padding grows with the tile, so a name never gets
smaller while one zooms in. The widths come from a canvas in the page's font, so
nothing is laid out for it. `MapPaper` hides what does not fit whole, so a new
size or padding there has to be in `tileText` too. Nuxt UI components get `size="xs"` instead, since
their class merge takes `text-map` for a colour.

**Data.** `useMap` opens `GET /api/v1/map/events` while the page is open. Both
event streams reconnect through `src/eventStream.ts`. The server
(`internal/ui/map.go`, `map_events.go`) builds the whole map from the cache for
what the user may see, compares it with what it sent last and sends the
difference. A new kind of card or line starts there; `describe.ts` and the
line classes in `MapCanvas.vue` then need its words and look, which
`make ts-types` and the type check point out.

**Drawing.** While the camera moves, only the `style` of the card elements
changes. Cards outside the window, and issues in a milestone narrower than
`openFrom`, without room for its name above them (`opens`) or with large cards too
small to read (`largeReads`), are not in the
page. Such a milestone gives its text all of its place (`alone`), and names up to three
of its issues at work (`namedOf`). It always says
its name before it shows its bar. A face is laid out for a `Room`, which changes
at a step and when the zoom rests, not on the way. What is drawn and not
read keeps to its card on every frame: a milestone's bar and links. A circle and a card of a single row keep their words in the middle, and
a card that fills its place grows with it. The dot grid is one layer
that only moves and scales. A check zooms over 400 cards and fails when the
median frame takes 34 ms or more, two frames at 60 Hz, since a busy CI runner
drops some. Another does the same on a project's map with 2000 finished milestones, the
newest and one older month open. The goal on a laptop is 20 ms. That one is measured by hand: the
combined look has medians of 16.7 ms with 400 cards, also with 27 issues at work
and with the CPU slowed down four times, as the look before it.

**What moves.** Only what runs now, by CSS alone, by a transform, the opacity or a dash
offset, so nothing is laid out: the sign on a large card (`map-pulse`, in CI the
parts of the jobs that run, `map-ring`), the part of a milestone's bar that runs (`map-glow`),
and the dashes into an issue at work that has no large card yet (`map-dashes`). That
one began while a card of its milestone is in view, which holds all places. The dotted
lines stand still. With reduced motion all of it does and keeps its form and colour. On
the page of an issue at work the ring of its step breathes (`map-breathe`). Nothing else
runs by itself. A unit test reads the keyframes.

**A card is as high as its paper.** `places.ts` gives a card a box,
`MapPaper` measures itself, and `MapCanvas` draws the card at the lower of the
two. Edge, click area, focus ring and lines follow the drawn paper. A card that
holds no others is not made wider than `readingWidth`. The one in view may
need more height than its box has; then it lies over its neighbours, and those
are no targets until one leaves it.

**What stays put.** While the window is on a card in a milestone, `Map.vue`
passes that milestone to `place()` as `held`, also while one writes about the
milestone itself: every place in it stays, a new
card has no place yet, and one that is gone is left out. A tile whose issue begins
stays a tile, and a large card that is merged stays large. The next layout without
`held` applies all of it. The cards slide to their new places in 300 ms (`startSlide`), or
are there at once with reduced motion. The camera does not move by itself while a card is in
view: a milestone that grows keeps its top and its scale (`follow`) and is
fitted when one chooses it again. Only the whole map is fitted again when it
grows with no card in view. A zoom brings the card at its point into view, a drag
the one in the middle (`notice`). The middle does not depend on the card in view
(`covered.most`): on a phone the bar gets higher with an issue, and a middle that
moved with it would lose that issue again.

**Targets.** What is drawn lower or narrower than 24 px, and has a milestone
that stands for it, gets no link, is `inert` and hands its focus to that
milestone. The same goes for what a bar, the column or the edge of the window
leaves less than 24 px of (`scant`). In the milestone in view such a card keeps
its link for `Tab`, but out of the window: the focus moves the map to the card.
Zooming out ends before the tiles of the projects get so close that their
targets overlap (`bounded`). A test checks that every issue shows and can be hit
once its milestone is in view, with 1 to 60 merged ones, unfolded where they are
folded, on laptops and on phones with their bars, upright and sideways. The arrow keys reach every target in the milestone in
view, also one that is only a sign.

**A milestone in view.** `fitSheet` shows it whole in a wide window, but never so
small that its lowest row is under 24 px or a large card is too small to read
(`leastOf`). It gets no wider than the window, so
in a narrow one, such as a phone held sideways or a tablet with large text,
`lowest` makes the rows higher instead, in windows of both shapes. In a window
that is higher than wide it takes the width and starts at the top. So a
milestone can be higher than the window, and one drags to the rest: the window
stays on it while half of it, or half a window of it, shows. All its issues are
in the page then, so `Tab` reaches those below. Going out from an issue keeps
that issue in the window. On a phone the sheet at the bottom has only links for
a milestone, a queue, a plan and an issue at work, which say the rest themselves. The milestone's card has its title on up to two
lines, and a longer one ends in an ellipsis: the whole title is on its page and
in the name a screen reader hears. With large text the title gets one line, with
the links beside it, and then the row above it goes (`fits` in `MapMilestone`),
so the title and the bar always show. In a wide window a milestone in view is at
least 584 px wide, however many issues it has, and shows its links from 560 px,
except with text so large that they do not fit in its head. Where that head is
low, the buttons for what needs you take the row of its state, and the links
stand beside the title.

**The panel.** `MapPanel.vue` is the frame: a 400 px column from 1180 px, a
sheet below. `MapPanelBody.vue` is what is in it: the card it shows, who reads
the box, and the pages it loads for the buttons. `views/Map.vue` opens it with
`act(card, focus)` once the address names the card, so the sheet's own entry
for Back lies on top. Until `/me` has answered, the frame shows
`MapPanelLoading.vue`: the texts are kept by user.

A card's buttons for its needs and *Talk* know nothing of the panel: `MapCanvas`
hears a click on `data-map-need-button` or `data-map-card-talk` and emits `act`.
They are `<button>`s of 24 px, also on a phone, where `style.css` makes the
others 44 px high. What a bar or the column covers has no buttons.

The column lies over the map and lays nothing out anew: the columns and the
shape follow the whole page. `MapCanvas` gets it as `covered.right` and brings
the card in view into the free part. Only the height of the rows in a milestone
follows the free width (`lowest`), so that one can still hit them. `still` is
set while one writes: then the camera stays also when the card goes or the whole
map grows.

In a window up to 360 px high, a phone held sideways or with its keyboard up,
the whole panel scrolls, its title too. The box that gets the focus comes into
view, with its *Send* where both fit: `showBox` measures both and scrolls what
really scrolls there, on opening, when the window gets lower and while the box
grows. The panel has
the map's type sizes, also in the cards of other pages. Its first row has the
seal, the word and the colour of the card (`describe`, `stateLook`), and the list
the same.

The last lines of the agent one writes to stand above the box at a fixed height. They do
not appear while the focus is in the box, so it stays where it is while one types. When
the run ends they stay until the panel leaves the issue, though the pilot reads the box then.

The button of a need passes the key of its Inbox item (`Opened.need`). Once the
blocks above have loaded, the panel scrolls to the block that answers it, and
from the keyboard the focus goes there too; at the first one it stays on the
title, right before it.

**The bar.** It scrolls where its buttons do not fit: a shade at an end says
that there are more, and the focus brings a button into view. Where the bar has
less than 21 rem, the page's name goes first.

- `readers.ts` says who can read a message about a card, how it gets there and
  what the line under the box says; a new kind of card needs a case there.
  `nextReader` and `follow` keep the reader and the card while one writes: a
  box has text or the focus. The camera also keeps still for the focus on a
  button of the panel.
- A project and the whole map have readers of kind `new`, one per project one may start a plan
  in and, with several, one that says to pick a project. *Send* calls `createPlan` with the
  box's `clientKey`, so sending again after a lost answer finds the same plan. The camera goes
  to the card once the stream has it (`coming` in `Map.vue`), unless one writes or went on.
  `planHandover.ts` takes the text to the New plan page through `sessionStorage`: a link
  clicked in the phone's sheet loses `history.state`. The box on the map keeps its copy until
  that page has started the plan.
- `panelState.ts` is what the panel is about. `views/Map.vue` holds it, since
  the body goes away when the window crosses 1180 px. The focus then returns to
  the box it was in; `T` prefers the answer to a question to the text box.
- `drafts.ts` keeps the texts, one per reader, in `sessionStorage`
  (`desk-map-draft:<user>:<reader>`). A box outlives the panel, so an answer
  that comes late empties the box it was sent from. A comment without an answer
  is `unsure`; a chat message is sent again with its own key. So is a new plan, whose
  box is `lost` then: the *New plan* page does not know the key.
- `needs.ts` turns the card's Inbox items into blocks, and `MapNeeds.vue` draws
  each with the component of the other pages (`WhereItStandsNeed`,
  `PromptCard`, `LooseProposal`, `LooseProblemDetails`, `DependencyDismiss`).
  Each row of the queue sends for itself (`MapQueueRow.vue`). What has no
  buttons is a link.
- Those cards go away under the owner's hands here, so the panel provides an
  `AnswerHost` (`src/answerHost.ts`): it keeps the text of an answer and what
  was sent until the operator took it (`useSendState`), and says why nobody can
  answer. What was sent lasts as long as the page, so its key also says when the
  hold, pause, question, proposal or problem began: the server stores a
  `clientKey` once and would drop the Resume of a later hold. The cards tell it
  whether they have a question one can answer; the text box then waits behind a
  button. Other pages have no host.
- The conversations are shared: `useTaskChat` (`src/taskChat.ts`) with the
  *Loose issues* tab, `useGitLabThread` (`src/gitlabThread.ts`) with the task
  page, and `PlanChat` with the plan page.

The checks are in `web/e2e/map.spec.ts`, `web/e2e/map-look.spec.ts` (colours,
movement, arrows, releases and project tiles), `web/e2e/map-work.spec.ts` (the large
card), `web/e2e/map-page.spec.ts`, `web/e2e/map-panel.spec.ts`,
`web/e2e/map-plan.spec.ts` (a plan from its first message to its milestone) and
`web/e2e/map-transcript.spec.ts` (the lines of an agent). Their
helpers (`web/e2e/live-map.ts`) send changes and transcript lines through a fake `EventSource` and
set the fixtures' time with a clock that runs: with a fixed one Vue leaves out a
click inside the canvas, and the card's link loads the page.

#### A project's own map

`?in=<project>` opens it ([the user page](../guides/project-map.md)). It is a second
`MapCanvas` over the whole map's, filled from the same stream. The whole map stays mounted
behind it, `inert` and with its layout as it was, so its camera and places do not change.
So there are two `[data-map-canvas]`, and a browser check takes the one without `inert`.

- **In and out.** `endKey` in `face.ts` says what the end of the zoom opens: a page, the map
  of a project or a month. All three take the same new push (`ended`). `out` goes one level
  up, and `wide` says that all of the project's map is in view, from where a push outwards
  leaves. `toWhole` steps back in the history to where the whole map was, or replaces the
  address for one who came by a link.
- **Addresses.** An address in a finished milestone leads to its project's map (`finished`),
  but only on arrival: when one ends while one looks, the map stays the one it is. `leadsIn`
  finds the card, and says `wait` until the past has come. `Map.vue` rewrites no address
  before that. When the past does not load (`lost`), the map goes on without the card, and
  the address keeps it until another card is in view, for *Try again*. An address that led to a card of the stream is not resolved again when that
  card goes (`stood`): else the camera would fly off while one looks or writes.
- **The past.** `usePast.ts` loads `GET …/milestones/past` when the map opens and when
  `projectInfo.done` changes. An answer without the history database (`history: false`) after
  one with it is a failed load: what is known stays, with the live ones added (`keptFrom`).
  Months and past milestones are cards of kinds that only the browser knows (`AnyCard`); a
  past milestone keeps the ID it had while it ran.
- **The shelf.** `withShelf` puts it below the layout of `place()`. It takes the free width
  of the window, so a line is at least 30 px high. `lineShows` picks what of a line fits.
  Only the lines near the window are in the page, and two cards more on each side for the
  Tab key.
- **Nothing in view moves.** One free row stays between what runs and the newest month. A
  milestone that ends gets its line there, and its old place stays empty (`laid`), until one
  leaves. With more than four of them the shelf is laid out anew.
- **All of it in view** is its width, from the top: years of months do not fit in a window.

`test/mapPast.test.mjs` checks months, lines, IDs, addresses and places, and
`e2e/map-project.spec.ts` the rest. How long a frame takes on a laptop is not measured by
hand yet.

### Cost chips

`$12.34 · 1.2M tok` on the project and milestone header, each milestone
scope tab and the Task page header. The tooltip splits input, output and cache tokens, calls,
calls without a known cost and the part from runs recorded before agent
calls. With the research database they sum the recorded agent calls and
older runs, so deleted tasks still count; a cost no call reports (cursor
without pricing) shows *n/a*. Without the database they sum the cost of the
current tasks, without tokens.

The project and milestone header shows one cost per page, the same on
every tab (decision 5 of the header and tabs milestone, `src/headerCost.ts`,
`test/headerCost.test.mjs`). Two requests carry it: the project or
milestone view, reloaded on live events, and the Metrics tab's totals of the
same scope. Both are summed from `agent_calls`, but the server records calls
up to a second after the task event that reloads the project, and plan
calls send no event, so the view's copy lagged behind the Metrics tile: the
header showed two numbers on two tabs. `keepCost` keeps the larger of two
sums from calls (by tokens, then cost) and never lets a tasks-based sum
replace one from calls; on a milestone page the project list's copy serves
while the milestone loads. The e2e case checks the same header cost on
Cockpit and Metrics.

### Navigation

Breadcrumbs are built from the URL (`src/crumbs.ts`) and drawn by
`UBreadcrumb` in the shell: *Overview* › project › milestone › issue,
*Plans* › project › plan, *Dependencies* › project › `!N`, *Research* › research › *Runs* ›
run. A task page sits under its issue page; a task without an issue under
the project. The `dependency` route
(`/projects/:namespace/:name/dependencies/:mr`, `views/Dependency.vue`,
lazy-loaded) is one Renovate merge request of the project's Dependencies
task; like the `dependencies` page it is *Not found* without the
`dependencies` feature. The top-level routes (`topLevelRoutes`: Overview, Inbox,
Metrics, Plans at `/plans`, Dependencies, Jobs, Lessons, the research list and *Not found*) show no
breadcrumb, since their page header already names them. Every crumb but the
last links to that level's default tab, but the project crumb of a plan or
a merge request, which opens the project's tab of that name; the
last is the current page. Crumbs show
`%<iid>`, `#<iid>` or the task's name until the view has loaded titles;
the plan crumb shows the plan's title once loaded, else its name.
They cost no extra request. On phones a plan shows *Plans › plan* and a merge
request *Dependencies › !N*. The trail stays on one line: below 760 px only the first and the last
crumb show, and each label is cut at 28 characters. The Metrics tab keeps its own drill-down
crumbs.

Every routed view opens with `UPageHeader`, with the shared `:ui` of
`src/pageHeader.ts` (`pageHeaderUi`) and no wrapper component (decision 4):
the status as `headline` (eyebrow, coloured by `toneText` of
`src/badgeTone.ts`), the title, one meta line as `description`, and the
actions in the `links` slot. `components/HeaderActions.vue` shows at most
one primary and one secondary action as buttons and puts the rest in a ⋯
`UDropdownMenu`; a link out opens a new tab. `RouteTabs` follow the header
directly. A page states its status once, there: the milestone page's
Issues tab has no state badge, a problem card's pause card drops its bare
*Autopilot paused* heading, and the task page shows its phase (or
*Suspended*) once, with step, step age, last result, activity and
restarts (only when there were any, `src/taskHealth.ts`) in the meta line.
The task page and the issue page with a live task render the header in
`components/TaskBody.vue` (the issue page without its title). The node
test `test/pageHeader.test.mjs` reads the routes of `src/main.ts` and fails
when a routed view, or the component in `components/` it imports for its
header, has an `<h1>` or no `<UPageHeader`.

The rail (`components/RailNav.vue`) is a vertical `UNavigationMenu` in
three groups, built by `src/railItems.ts` (unit-tested in
`test/railItems.test.mjs`). Above the menu sits *New plan*
(`railNewPlan`, `null` without the `plans` feature): a `UButton` to
`/plans/new` with the plus icon, the label when open, and the icon in a
`UTooltip` with an `aria-label` when collapsed; it emits `navigate` like
the links, so it closes the phone sheet. It takes `primaryButton`
(`src/badgeTone.ts`), as it is on every page: Nuxt UI's label is under 4.5:1
in dark. The groups: the pages (Inbox with its count as a badge in
the danger tone, none at 0; Overview; Metrics; Plans), *Projects* and
*Research*. Every link's active state comes from the route's path: a
project or research stays lit on the pages below it. A project shows its
state as a chip on its icon, its needs-you count as a badge and its state
line under the name; a research shows its schedule in words (`cronText`
in `cron.ts`, "daily at 07:15 Europe/Berlin", the raw cron as tooltip;
raw for forms it does not read), *running* or *one-off*. Selecting a
link emits `navigate`, which closes the [sheet](#sheets). Below the menu
come the engine meters (`UProgress`, each with "resets 14:05" from
`resetLabel` in `format.ts`, "reset" in `--text-3` once past; hidden when
collapsed), then, at the very bottom and also when collapsed, the account
button: `UAvatar` initials, the name and the live dot (collapsed: avatar
and dot). It opens a `UDropdownMenu` (items from `src/accountMenu.ts`)
with the login, roles and how long it lasts, Appearance (see
[Theme](#theme)), the about line and *Sign out* (OIDC only); with auth
off it reads "No login (auth off)".

The *Projects* group lists the explicit projects first, then each
AgentProjectSet (`GET /api/v1/projectsets`, loaded with the projects) as
an expandable item with its counts (active always, dormant, excluded and
explicit when not zero) and last discovery under its name, its children
inside it (`src/projectSets.ts`). Standalone projects, set children and
the sets themselves are ordered by `compareProjects` in `projectOrder.ts`:
running first (`state.runs` above zero), then newer `lastActivityAt` (set in
`summarize` from the tasks' `status.run.lastActivityTime`); projects
without activity last by name. `GET /api/v1/projects` keeps its namespace
and name order for other callers. A set is closed but on the pages of its
children, where it opens by itself, also when the projects arrive after
the menu (`openSets`); one the owner opened stays open. The set's header
is a button (a `UNavigationMenu` trigger), and buttons centre their text
by default, so the `#set-label` slot carries `text-start`: the name and
the sub-line start on the left, right after the icon, like the project
rows. The header's sub-line wraps, while the project rows' sub-lines
truncate. The set takes the
warning tone, with the reason as tooltip, while its `Ready` or
`Discovered` condition is False. A child whose set is not loaded stays in
the flat list; when the request fails, the rail shows the flat list.

The shell (`App.vue`) is Nuxt UI's dashboard layout: `UDashboardGroup`
(`storage="local"`, `storage-key="desk"`) holds the `UDashboardSidebar`
with the rail and the `UDashboardPanel` with the crumb bar and the routed
view. From 760 px the sidebar is a 248 px column (its `ui` classes move
Nuxt UI's `lg` switch to `tablet:`); its header holds the brand, the
search button and the collapse button. Collapsed it is 64 px wide and the
rail shows Inbox, Overview, Metrics and Plans as icons, their names as
tooltips and the Inbox count as a chip on its icon; projects, research and
the engine meters return when it is expanded; the account button stays
(avatar initials and live dot) and opens the same menu. The collapsed state
is kept in `localStorage` under `desk-sidebar-rail`, never in a cookie: the e2e
cases `rail sheet collapse survives a reload@…` collapse it, reload and check
that no cookie holds it.
Below 760 px the sidebar is the rail [sheet](#sheets); the page scrolls,
with the mobile bar on top.

The phone's bottom bar (`ui/BottomTabBar.vue`, under 760 px) is 56 px high; the item
of the section shown has `aria-current="page"`. It keeps clear of the
bottom safe-area inset, and the content pane has as much bottom padding.
While a text field has the focus (`src/textEntry.ts`) the bar and the
padding go. ⌘K or Ctrl+K opens the [palette](#search-palette) from
anywhere, also inside a text field.

The **about line** comes from `GET /api/v1/about`, loaded with the features
and refreshed every 5 minutes while the tab is visible; an error keeps the
last answer. It links the running version's GitLab release (the releases
page for a `dev` build, no link without `--self-project`). A newer self
release that is *Waiting* or *Running* adds *Update to X rolling out*; a
*Released* one *X is out — reload*. A `dev` build shows no note.

### Queue and Finishing

The project detail (`GET /api/v1/projects/{namespace}/{name}`) carries
`project.queue` and `project.finishing`, from the same ranking and close-out
fields the operator uses (`internal/milestoneorder` over the project's
`status.milestoneOrder`, autopilot status), so
the Desk and `pick` cannot disagree. Queue states: `running`, `holding`
(*Holding for %N*), `waiting`, `paused`, `budget`. With Desk chat and the
`chat` grant (`project.queueCommands`) the rows post `kind: "command"` to
the moved milestone's Spec task: a drag or a menu pick sends `{"cmd":"move"}`
with `to`, `before` or `after` (owner subjects only, checked by the
operator, like `/agent move`; see
[Project Queue and Finishing](#project-queue-and-finishing)), and *Pause* /
*Resume* send `{"cmd":"pause"}` / `{"cmd":"resume"}`. *Run next* and
*Clear mark* are gone with the run-next marks.

On the Desk the queue is the *In progress* table of a project's
*Milestones* tab (Queue view), and Finishing is on its *History* tab. The
Queue view's summary line comes from `milestonesSummary`
(`web/src/milestoneRows.ts`): running, queued (the other queue entries),
finishing and planned counts, zeros left out.

Finishing lists done autopilot milestones whose Spec task still exists,
oldest first, with what holds the close (`closeMilestone`): *Re-planning*,
*Retrospective being written*, "Being worked on: #n" for each issue of
`CloseWaitsFor` (an issue with the working label; the others are closed
as stale when the milestone closes) and *Companions not landed*. The
follow-ups do not hold the close, so there is no follow-ups line. *Close issue* (`steer` grant,
an owner subject, GitLab connected) posts `POST
…/milestones/{iid}/issues/{issue}/close` with the user's token: a note
"Closed from the Desk by @\<you\> to finish %\<iid\>." then the close.

### Planner

Plans are `AgentPlan` resources (feature `plans`, needs
`ui.chat.writerSecret`). Writes (create, chat, edit, raise, create the
milestone, delete) need the `steer` grant and the caller among the owner
subjects of the project's live Spec tasks (the grant alone when none has
any). Anyone who may see the project may list and read plans; bodies need
`conversation`. The plan page polls every 5 s while visible. Chat is
`GET`/`POST …/plans/{plan}/chat`, messages live in Postgres
(`chat_messages.plan`). An owner edit is `PUT …/draft` with the draft's
`key` (a new revision, `by: owner`); the next turn lists the drafts the
owner edited since the agent saw them. Calls are kind `plan`. Raising the
cap is `POST …/budget` up to `plan.maxBudgetUSDLimit`. *Create milestone*
uses the estimate of `GET …/estimate?plan=&draft=` (*not enough history*
below three finished milestones) and `POST …/milestone` with the draft's
`key` and the owner's GitLab token; the draft records the IID and becomes
read-only, and the pod stops once every draft is created; audit line
`plan.milestone`. The drafts, the milestone files and the create order are
in [Desk plans](design.md#desk-plans). The plan's title is `status.title`, else
`spec.title`. The plan pod may only patch the status, so the agent's title
goes there: while both are empty, each turn's prompt has a `## Title`
section and the turn schema's `title` (first line, trimmed, at most 255
runes) is written once; an interrupted turn writes none. *Create milestone*
then sets `status.title` to the milestone's title in the patch that records
the IID; a GitLab failure leaves it. So a `spec.title` given on create
wins until the milestone settles the title, and *Plan milestone* sends
none. The plan lists (`GET /api/v1/plans`, see [Plans](#plans)) link a
created milestone to its Desk page with the dashboard's state and
progress, or, while the Desk has no row for it, to GitLab with *Not
planned*. After `plan.idleTimeout` the pod ends (phase
*Idle*); the workspace stays and the next message resumes the engine
session. Values: [chart README](../../charts/ai-operator/README.md#plan).

### Loose issues tab

`?tab=loose` of a project page is `components/LooseIssues.vue`, the frame: the
view switch, the status line (`headLine`), who may act, and one view at a time.
It loads the queue and sends the commands. Why it has views and badges:
[Views, badges and details](#views-badges-and-details).

| View | `?view=` | Component |
| --- | --- | --- |
| *Queue* | none | `LooseQueue.vue`: a `<ul>`, a row per unfinished issue |
| *Add issues* | `add` | `LooseOpenIssues.vue`, on [DataList](#datalist); helpers in `looseAdd.ts` |
| *Done* | `done` | `LooseDone.vue`, on DataList |
| *Pilot* | `pilot` | `LoosePilotChat.vue`: the round and the conversation |

An open row of *Queue* shows `LooseProblemDetails.vue` (summary, fixes, facts,
questions, *History and chat*), or `LooseProposal.vue` for a proposal.
`LooseItemMenu.vue` is the ⋯ menu. The texts and the rows are in
`src/looseIssues.ts`, the views in `src/looseViews.ts`, both pure modules with
unit tests.

- **Which view.** `looseView` reads `?view=`; an unknown value, and `pilot`
  without a pilot, are *Queue*. Switching replaces the URL and drops the hash.
- **A hash finds its view.** Links from the Inbox and from notifications name no
  view. `hashView` picks it once per navigation, when the queue is loaded:
  *Done* for a finished issue, else *Queue*. A live update never changes the
  view. For *Done* the URL is replaced, so Back leads to the page before the link.
- **Links to a row.** `looseAnchor` names the element: `#loose-<iid>`,
  `#loose-0` for the queue itself, `#loose-P<n>` for a proposal; a question
  has `#prompt-Q<n>`. `useLooseLink.ts` calls the view's `reveal`, then scrolls,
  once per navigation. *Queue* opens the row of a linked question, *Done* shows
  enough rows. A link to an issue scrolls to its row and does not open it.
- **A view stays mounted.** It is mounted when it is first opened and hidden with
  `v-show` from then on. So *Add issues* reads GitLab only when someone looks at
  it, and ticks, open rows and half-written answers survive a look at another view.
- **States come from the server**, in one place: `looseState.section` in
  `internal/ui/loose_state.go`. The web turns `section` into a badge
  (`queueBadge`) and only sets *Left by an owner* apart. A row at work takes the
  badge and line of its issue's `work` instead. Never work out there
  whether a problem is handed over.
- **Order** (`queueRows`). First the queue's own rows (`ownRows`): the pause or
  the queue's problem, then the proposals, oldest first. Then *Needs you*, longest
  waiting first; questions of finished issues; *Left by an owner*; *Operator on
  it*, next hand-over first and those without a time last; *Working*; *Next*.
  Ties keep the queue's order.
- **Open rows.** Only a row with a problem, a question or a proposal opens
  (`opens`). Rows that need you when the view is first shown start open; a later
  one does not open by itself. `keepRows` (`keepInView.ts`) keeps the page and
  the focus in place while rows move.
- **Two requests.** `getLooseIssues` reads the queue without GitLab and reloads
  on every `task` event, and for what a run does at most every 30 seconds
  (`'lists'` of `useResource`). `getLooseOpenIssues` reads up to 5 pages from GitLab, so
  it reloads only when the queue's unfinished issues change, after a command's
  answer, and when the event stream reconnects. `markQueued` hides an issue
  that was just taken before GitLab is read again. When this request fails, only
  *Add issues* says so, with *Connect GitLab* (`connectGitLab.ts`) on a 409.
- **Which issues can be taken.** `command.LooseRefusal` decides it for the list
  and for a take: not the operator's tracking issues, the main-red issue or its
  fix issue.
- **The tab's badge.** `projectBadges` (`streamTabs.ts`) shows
  `ProjectDetail.looseNeedsYou`. The server counts it with the same states
  (`needsYou` in `loose_state.go`): handed-over problems no owner left, issues
  with a question, and proposals.

e2e: `loose-issues.spec.ts` (URLs, links and *Queue*), `loose-add.spec.ts`
(*Add issues*), `loose-views.spec.ts` (*Done* and *Pilot*), with shared data in
`loose.ts`; `desk-tabs.spec.ts` for the badge.

### Agent calls

The *Calls* tab reads the spend endpoint with `task=`, a run's calls with
`run=`. *Lines* (`+A/−D`, implementer kinds implement, fix, ci and
conflict) is the uncommitted diff the call left (`git diff --numstat HEAD`
plus untracked text files). `· N gate blocks` counts read-gate blocks,
`· N step-gate nudges` the nudges of `implement.maxStepLines`. A 💾 badge
marks a call whose end saved a checkpoint commit; the totals also count the
checkpoints saved without a call (`budget-stop`, `pod-lost`, `oom-kill`).
Without the research database (404 or 503) the section is left out.

**Where cards stay.** Runs and calls are dense flat `DataList` rows
(`px-3 py-1.5`, at most 34 px high at 1280 px when one line); no outer
card wraps the lists.

The **context-growth chart** above an expanded run's calls plots the
context tokens (input + cache) of each main-thread turn, one line per
implementer step on one shared scale, fainter for older steps; an orange
dot marks a turn after which a subagent ran. A series is at most 500
points, spread over the call's real turn count. Cursor calls plot their ACP
`usage_update` context sizes; calls without them and runs recorded before
the series was tracked show no chart.

### Lessons

`/lessons` (`views/Lessons.vue`) is the frame of three views, by the rule
[Views, badges and details](#views-badges-and-details). It is *Not found*
without the `lessons` feature. The server filters (`?project=`), sorts and
pages.

| View | `?view=` | Component | Texts |
| --- | --- | --- | --- |
| *To decide* | `decide` | `LessonDecide.vue` | `src/lessonDecide.ts` |
| *Results* | `results` | `LessonResults.vue`, an open row is `LessonResult.vue` | `src/lessonResults.ts` |
| *Runs* | `runs` | `LessonRunList.vue`, on [DataList](#datalist) | `src/lessonRuns.ts` |

`LessonItem.vue` is the row of the first two. The texts are pure modules with
unit tests; `src/lessons.ts` has what they share.

- **Which view.** `lessonView` reads `?view=`. Without a known one the page
  opens *To decide* when a proposal is open, else *Results*. It decides once per
  visit, so accepting the last proposal does not switch the view.
- **A hash finds its view.** `#lesson-<id>` is the link of the issue and of the
  Inbox entry. It beats `?view=`: *To decide* for an open proposal, else
  *Results*, which asks the server for pages up to that lesson (`?lesson=`).
  `useLessonLink` opens the row and scrolls to it, once per link.
- **What is open.** *To decide* starts with its first row open. After a decision
  the new first row opens, unless another one is open. *Results* starts closed.
  A live reload opens and closes nothing.
- **Paging.** A reload of *Results* reads every page shown again
  (`loadLessons`), as a new verdict moves a lesson between pages.
- **The result.** The operator judges; the page computes no verdict and no
  chance. It says "came back" and "expected", never "significant" or "p-value".
- **The weeks.** `LessonWeeks.vue` shows lessons counted in issues. Bars before
  the lesson are outlined, bars after it solid. A week without finished issues
  has a dash and no bar, as 0% would read as a week without the problem. Every
  week is also there as text for a screen reader.
- **The undo.** `LessonUndo.vue` stays mounted for every accepted lesson, so a
  live reload does not close its dialog. It shares the texts and the toast of
  the accept (`issueEffect`, `issueToast`).
- **Text.** An owner approves the exact change, so it is preformatted plain
  text with wrapped lines. No text of a proposal is rendered as Markdown.
  Invisible characters (bidi, zero width, tags) could hide instructions:
  `visible` writes them as `\u{…}`, and the open row warns above the change.
- **Who may act.** `LessonProject` has no owner names and no queue state.
  The page reads them from `GET …/loose-issues`: `take` for the dialogs and
  the line next to *Accept*, `ownerSubjects` for the line others see, without names while the
  queue is off. For target `operator` the dialog names no project, and the
  toast says what happened.
- **Reload.** A decision is only in the database and sends no live event:
  `reloadViews` (`src/live.ts`) reloads the rail's Inbox count. A live reload
  during *Accept* may show the claim already, so the actions of a proposal
  whose dialog was opened stay mounted (`acted`).
- **Contrast.** Solid primary buttons take `primaryButton`
  (`src/badgeTone.ts`): Nuxt UI's label is under 4.5:1 in dark and on hover.

### Jobs

`/jobs` (`views/Jobs.vue`) lists the agent jobs that other apps started. It is
*Not found* without the `jobs` feature. The words are in `src/jobs.ts`
(unit-tested), a row is `JobItem.vue`, its details are `JobDetails.vue`, and the
apps are `StatTile`s in `JobApps.vue`.

- **The URL has everything:** `?state=`, `?client=` and the open row, `?job=<uid>`.
  One row is open at a time, and another filter closes it. A linked job that the
  list does not show stands above it, from the request for its details.
- **Paging.** A live reload reads again all pages shown (`loadJobs`): a job that
  ends moves from the cluster to the history, but stays one row.
- **Unknown is not zero.** A job of unknown cost says *Cost unknown*, and an
  app's sum names how many it lacks.
- **Text.** Title, message and instructions come from another app or its agent:
  plain text with `visible` of `src/lessons.ts`. For who is no owner the server
  leaves them out, and the row is named after the app and the job's UID.
- **Bundle.** The page uses neither `UCard` nor `UCollapsible` directly: that
  splits chunks the Metrics route shares, which put it over its
  [budget](#bundle-budget).

### Notifications

The server owns an Inbox item's identity and category: `InboxItem.key`
(`inboxKey` in `internal/ui`, stable across loads) and `InboxItem.notify`
(`notifyCategory`, empty for none). The web computes neither. A problem is
keyed by milestone, issue and pause kind (`open` without one), never by its
reason text. `pilotError` and `lesson` have no category and never notify. The `lesson`
items come from the database, so only `GET /api/v1/inbox` has them, not the
overview's count. The
categories and their defaults are in
[Notifications](../reference/notifications.md#categories).

- **Settings.** `notify.ts` keeps `{on, categories}` in `localStorage`
  (`desk-notify`), with only the categories that differ from their default.
  The old value `on` reads as on with the defaults; a broken value or a
  storage that throws is off. `wants(category)` is false while the switch
  is off or the permission is missing. The dialog
  (`components/NotifySettings.vue`, labels in `notifyCategories.ts`) is
  lazy and opened through `notifyDialog` from the account menu and the
  Inbox button.
- **Inbox items.** `onInbox` in `App.vue` seeds the seen keys on the first
  load. On each later load `newNotifications` (`inboxNotify.ts`) returns
  the wanted items whose key is new, each key once, and `seenKeys` keeps
  exactly the keys of the load: a key that left the Inbox is forgotten, so
  its item notifies again when it comes back. `notificationText` gives the
  title and body; bodies go through `localTimesText`.
- **Events.** While `milestoneStarted`, `milestoneDone` or `release` is
  wanted, `pollEvents` (`deskWorker.ts`) fetches `GET /stream` with
  `kinds=autopilot,milestone.started,release.ended` and `after=<newest>`, on
  every `task` change event and every 60 s. `eventPoller`
  (`eventNotify.ts`) seeds while its cursor is empty, so neither events
  from before the tab opened nor the first event of an empty stream
  notify. `eventCategory` narrows `autopilot` to phase `Done` and
  `release.ended` to `Released` and `Failed`. The tag is `event/<id>`.
  Without the history database (`StreamPage.history` false) the poller
  stops and the dialog disables the three switches.

A click leads
where the Inbox row does (one mapping, `inboxRoute.ts`): a milestone's
entry opens its Cockpit at its card (R17 of the Cockpit spec), problems
and pauses through the `problem` route, prompts at `#prompt-Q<n>`,
proposals at their prompt's hash or `#pinned` (`pinnedAnchor`, the pinned
section's id, scrolled to by the router). Notifications show through the
service worker (next section); push is described there too, there is no e-mail. The
choice is kept per browser.

### Service worker

The Desk has one service worker, `/sw.js` with scope `/`. It exists so
notifications show where the browser allows them only through a service
worker (Chrome on Android), and so a click opens its item in the open Desk
window, and it shows the Web Push notifications the server sends and
subscribes again after `pushsubscriptionchange`. It has no `fetch`
handler and caches nothing: no offline use.

- **Build.** `src/sw.ts` is built by a second Vite build after the app's
  (`vite.sw.config.ts`, library mode, `iife`) into `dist/app/sw.js`: one
  file without imports, not hashed. The server sends it with
  `Cache-Control: no-cache`, and the CSP allows `worker-src 'self'`.
  `tsconfig.sw.json` type-checks it with the `WebWorker` and `DOM`
  libs (the shared text helpers import types from DOM modules), so
  `tsconfig.json` leaves it out. `npm run
  typecheck` and `npm run build` run both.
- **Shared code.** `notifyOpen.ts` is imported by the worker and the app:
  `NotifyOpen` (what a click opens, `{ item }` or `{ event }`; an event
  opens its milestone through `milestoneRoute()`), `openURL`, `parseOpen` and
  `clickTarget`. Keep it free of DOM and Vue. The worker has no route
  logic; the app routes with `inboxRoute()`.
- **Push.** `pushNotify.ts` (pure) turns a payload `{ item }` or
  `{ event }` into a notification with the in-tab texts, the key as `tag`
  and `data: { open }`, so a tap uses the click path below. An unreadable
  payload shows "Something new in the Desk": browsers may drop a
  subscription whose pushes show nothing. `pushsubscriptionchange` fetches
  `GET /api/v1/push`, subscribes and sends `PUT` without categories (the
  server keeps the stored ones); errors are dropped, the next Desk start
  refreshes it.
- **Push page side.** `pushSubscribe.ts` is pure (no DOM, Vue or `client.ts`,
  so the worker uses it too): `pushState` picks the dialog's state
  (`push`, `iosHint`, `unavailable`, `inTab`), `sameKey` compares a
  subscription's `applicationServerKey` with the server's `publicKey`, and
  `subscriptionBody` builds the `PUT` body. `push.ts` is the browser side,
  loaded lazily like `deskWorker.ts`: it subscribes with
  `userVisibleOnly: true`, sends `PUT` on every start while signed in and
  subscribed (`App.vue` calls `startPush`), subscribes again when the key
  changed, and unsubscribes with `DELETE` on turning off and on sign-out.
- **No duplicates.** While `notify.push` is set, `App.vue` shows no in-tab
  Inbox or event notifications and stops the event poller: the push shows
  each one.
- **Sender.** The UI server runs `RunPushSender` next to its informers. It
  wakes on `project` and `task` events debounced by 2 s, and every 60 s. A
  cycle runs only after the cache synced and while it holds the store's
  Postgres advisory lock, taken per cycle with `TryPushLock` and released at
  its end, so one replica sends at a time and another takes over when it
  dies. A cycle deletes expired subscriptions and ledger rows, then for each
  subscription computes `inboxOf` for its stored principal, adds the
  `autopilot` (`Done`), `milestone.started` and `release.ended` (`Released`,
  `Failed`) events of the last 15 minutes, keeps the picked categories and
  sends the keys not yet in the ledger. The payload is the item or event,
  cut to 3000 bytes; TTL is 24 h; `Urgency` is `high` for `problem` and
  `question`.
- **Ledger.** `push_sent` holds `(subscription, key)`. The sender *claims*
  a key (`ClaimPush`, an insert that reports what was new) right before
  sending it, and *unclaims* it when the send fails, so the next cycle
  retries; a payload too big stays claimed. Each cycle *forgets* the rows
  of Inbox keys that left the Inbox (`ForgetPush`), so an item that comes
  back pushes again; event keys stay for 30 days. The first `PUT` of an
  endpoint *seeds* the ledger with every current candidate in all
  categories; when seeding fails the subscription is deleted again. A 404
  or 410 deletes the subscription, 10 failures in a row too
  (`PushFailed`).
- **Lifecycle.** `skipWaiting` on install and `clients.claim` on activate:
  with no cache, a new version breaks nothing mid-session, and the open
  tab gets click messages at once.
- **Page side.** `deskWorker.ts`, loaded by `App.vue` after the shell to
  keep the initial bundle in its budget, registers the worker in a secure
  context and shows every notification with
  `registration.showNotification(title, { body, tag, data: { open } })`.
  Without an active worker it falls back to `new Notification`.
- **Click.** The worker closes the notification and runs `clickOpen`
  (`notifyOpen.ts`, pure and free of DOM). It picks a window with
  `clickTarget`: a focused Desk window first, then a visible one, then any
  of its origin. It focuses that window and posts `{ open }` with a
  `MessageChannel` reply port, inside `e.waitUntil`, and waits up to
  `clickReplyMs` (1000 ms) for `{ opened: true }`. The page answers once
  `router.push(openRoute(open))` has routed; a duplicated navigation (the
  window already is there) counts as opened, a failed one does not. A
  message without a port routes and answers nothing. Without an answer
  (the window is frozen or discarded, or the lazy listener is not loaded)
  the worker navigates the window to `openURL(open)`; if navigate rejects
  or returns null (an uncontrolled window), it opens a new window there.
  Without a window it opens `/?open=<JSON>`, which the app reads once and
  replaces with the route, so the query goes. A notification without `open`
  only focuses. `openURL`, `parseOpen` and the `?open=` format did not
  change, so notifications already in the tray keep working. An item opens
  `inboxRoute(item)`; an event opens `eventRoute(event)`: the milestone's
  Cockpit (`?tab=cockpit`) or, without a milestone, the project's, with
  `#event-<id>`. `EventCard.vue` has `id="event-<id>"` and `tabindex="-1"`.
  `Cockpit.vue` follows the hash once per change: `holdsEvent` finds
  the step, which opens, within the shown window, then `cockpitEventLink.ts` scrolls,
  focuses and highlights the card (`event-highlight`, about 2 s, a static
  ring with reduced motion). An id not on the loaded page leaves the
  Cockpit at its top. `cockpitQuery` and `scrollBehavior` know `#event-`.
- **Install.** `public/manifest.webmanifest` (`display: standalone`, start
  and scope `/`) and the `apple-touch-icon` and `theme-color` tags in
  `index.html` make the Desk installable. The server sends the manifest as
  `application/manifest+json`, and the CSP allows `manifest-src 'self'`.
  The PNG icons in `public/icons/` (180, 192, 512 and 512 maskable) are
  committed. `scripts/icons.mjs` renders them from `public/logo.svg` with
  Playwright's Chromium; run `node scripts/icons.mjs` by hand after the
  logo or the light theme's `--surface` changes. It is not part of the
  build.
- **Checks.** `test/notifyOpen.test.mjs` covers the click target, the
  `clickOpen` cases (answered, silent, navigate rejected or null, no
  window, no `open`) and the `?open=` round trip; `test/inboxRoute.test.mjs`
  `eventRoute`, `test/cockpitStep.test.mjs` `holdsEvent` and
  `test/signInAgain.test.mjs` `returnPath`. `e2e/service-worker.spec.ts`
  covers the registration, the `?open=` landing and a click message with a
  reply port; `e2e/cockpit.spec.ts` an event card in its closed step, an
  absent `#event-<id>` and a release without a milestone;
  `e2e/installable.spec.ts` the manifest and its icons.

### History

The operator appends the factory's events to the research database: task
status changes (a run started or finished with result, spend and duration,
a push, a final CI result or fix round, a review with its blocking
findings, a question, failure or block, a merge, autopilot phase changes,
the pilot's proposals, a task closed) and every comment it reads on issues
and merge requests, its own included. Each event is written once and kept
for `research.historyRetention` (a year by default). What happened while
the operator was down is not recorded (comments are caught up when read
again), and an edited comment keeps its first version.

### Chat commands

Desk chat posts `kind: "command"` with a JSON body; the thread renders a
short label and shows the operator's answer as a message of its own. Each command goes to
the task that owns it:

| Task | Commands |
|------|----------|
| Implement | `retry`, `review`, `use`, `effort`, `answer` (to `needsInput` prompts, owners), `restart` (owners) |
| autopilot Spec | `pause`, `resume` (`"issue":N` lifts one hold), `skip` and `retryjobs` (`"issue":N`, the pause card's *Retry failed jobs*) (chat grant); `merge`, `parallel`, `start`, `unstart`, `endmilestone` and `restart` (also the milestone's `owner-subjects`) |
| Coordinate (pilot) | `accept`, `reject`, `answer`, `revisit`, `draft` and `restart`, all only for the milestone's `owner-subjects`; plain messages need the chat grant only |
| Queue (loose issues) | `take` (`"issues":[N,…]`, up to 20), `drop`, `resume` (`"issue":N` lifts one hold), `pause`, `merge`, `rebase`, `mergebase` and `retryjobs`, only for the queue's `ownerSubjects`; the Loose issues tab sends them |

| Command | Effect |
|---------|--------|
| `{"cmd":"answer","prompt":"Q5","option":"B"}` | Choose option B of prompt Q5: its actions run (checked again by the operator). |
| `{"cmd":"answer","prompt":"Q5","text":"…"}` | Your own words (at most 4000 bytes). On an action prompt the pilot adds the option "From your answer: …" to confirm; on an agent's question the text is the answer. |
| `{"cmd":"revisit","decision":"D42-3","text":"…"}` | Revisit a decision with that instruction. Without `text`: opens the `revisit` prompt. |
| `{"cmd":"draft","followUps":[1,3]}` | Ask the pilot of a done milestone for a draft of a follow-up milestone from those leftovers (1 to 9); it lands in `retrospective.draft`, untrusted until an owner confirms it. |

An explicit prompt id is always required, and a prompt takes one answer.
Sends are retry-safe (`clientKey` in session storage until a 2xx). Chat
events appear in the stream when the `chat` feature is on (keyed apart from
history events). On an AgentProject with `agents.chat: false` the API
answers 409 and stores nothing; the project view and `DependencyProject`
carry `chatOff` (the caller could chat otherwise), and the project's
Milestones tab and Dependencies tab show `chatOffNotice`
(`src/dependencies.ts`) in a warning `UAlert`. Plan chat never needs
`agents.chat`.

### Pause card actions

*What you can do* and *What ends it by itself* list the `exits` of the milestone API (the
operator's `PauseExits` table). Automatic exits come last with a status
chip: *lifts on the next poll*, *in progress*, *waiting* or *not known*.
A remedy the API marks `allowed` for the viewer (`resume`, `skip`, `retry`,
`review` with the chat grant, `merge` with `permissions.merge`) is a button
sending the same chat command; other commands (`rebase`, `mergeBase`,
`unskip`, `startAnyway`, `endMilestone`, `restart`, or any without the
grant) show as the command text. With the section the card drops its
*Continues by itself* line and its action row keeps only links.

Against an operator that sends no exits, the actions depend on the kind:

| Kind | Actions |
|------|---------|
| `reviewErrors`, `notReviewed` | Review again, Merge anyway, Skip |
| `findings`, `runFailed`, `needsInput` | Retry, Open #N chat, Skip |
| `ciRed`, `ciCanceled` | Retry, Open pipeline, Skip |
| `mergeRequest` | Open MR, Resume, Skip |
| `companion` | Open companion MR, Resume, Skip |
| `cycle`, `stuck` | Open plan, Skip |
| `owner`, `mainRed`, `config`, no kind | Resume |
| `budget`, `emptyPlan` | none |
| `release` | Open pipeline, Resume |
| `stalled` | Skip |

Retry and Review again go to the paused issue's Implement task; Resume,
Skip and Merge anyway to the Spec task. *Merge anyway* names the head the
card shows, so the operator refuses it after a newer push. A hold card is
the same component with a `hold` and always offers *Resume*
(`{"cmd":"resume","issue":N}`), even for kinds whose pause card has none.

### Live transcript

The UI reads the pod's logs through the Kubernetes API and passes on only
known kinds of lines of the current run, with a fixed set of fields, never
a raw log line. A restarted container's log is followed again. Each new run
opens a new stream. The lines are what the containers logged, not signed,
and are shown as text only. The chart lets the UI's service account read
`pods` and `pods/log` in each namespace of `agent.namespaces` (Roles,
nothing cluster-wide); a project elsewhere gets "pod not available".
Prompts (`spec.agents.logPrompts`) are cut at 64 KiB each.

**One stream per run.** A user may have 20 streams, and each replays the run from its
start. So `useTranscript.ts` shares one `EventSource` among all who read the same task,
pod and run. `transcriptStreams.ts` holds them, without DOM: the first reader opens
a stream, and the last one closes it after 250 ms, so the next view can take it over
with its lines. With a delay a stream that is not open yet opens only after it, and not at
all for who leaves before. *Reconnect* and the renewal at the session's expiry open it
anew for all its readers. A pod has its name before its logs can be read, and the stream
then ends with *pod not available*. The live map opens it again after 2 seconds, then
after twice as long each time up to 30, as long as it names the run. The task page and the
Cockpit leave that to *Reconnect*, which the page of an issue hides once the run has
ended: a pod that is gone has no lines to bring back.

**Where cards stay.** The transcript is a flat `divide-y` list in
`text-meta` (code lines stay mono); no card wraps it.

### GitLab steering

- **Thread:** read with the user's token, so GitLab decides what they see;
  read again every 30 seconds and after every change of the task.
- **Comments:** at most 10 000 characters and 10 per minute per UI replica.
  The UI logs user, GitLab user, project, target and note id, never the
  text. A comment goes to an MR only if its source branch is the task
  issue's work branch, and to a tracking issue only if it is the
  operator's tracking issue of the task's milestone.
- **Pilot prefix:** the UI puts `workflow.pilotPrefix` (`/pilot`) in front
  unless the message starts with it, so `/agent pause` arrives as `/pilot
  /agent pause`.
- **Follow-up milestone:** title (one line, at most 255 characters) and
  description (at most 64 KiB), then the project's markers and the
  source's `owners`, `owner-subjects` and `followup-of` lines (dropped from
  the user's text). The operator marks the leftovers taken; the UI writes
  nothing to the database. The fixed token needs the project's Planner or
  Reporter role to create milestones.
- **Tokens:** access and refresh token in an encrypted, `HttpOnly` cookie
  bound to the UI user, refreshed when the access token runs out, never
  readable by JavaScript; the connection ends 30 days after it was made.
- The `gitlab-client-secret` key must exist in the Secret, or the UI pod
  does not start. Projects on another host than `ui.gitlab.url` get no
  thread and no box.

### One-off researches

- **Namespace.** Created in `ui.research.namespace` only; the request has
  no namespace field. The chart grants the UI `create`, `delete` and `get`
  on AgentResearches there only. Without `allowCreate` the chart renders no
  write Role and the endpoints answer 404.
- **Names:** `q-<yyyymmdd>-<6 random characters>`.
- **Creator:** stamped as `ai.wiemers.me/created-by: <user name>`; only
  that user may delete it.
- **Projects:** runs with an AgentProject of that namespace that has
  `spec.research.writerSecret`.
- **Limits:** at most 32 KiB per request, a question of 1 to 16384
  characters, at most 20 topics of up to 100 characters, 10 researches per
  user and hour (then 429 with `Retry-After`).
- **Audit:** `"msg"="audit" "action"="research.create"` (or
  `research.delete`) with user, namespace, name, depth and agent, never the
  question.

### Research results and markdown

Each block type has its own component; unknown types are skipped. Agent
text is rendered by the Desk's own subset renderer (`web/src/markdown.ts`,
component `Markdown.vue`) straight into page elements, never through HTML:
paragraphs, headings, lists and task lists, blockquotes, tables, rules,
`<details>`/`<summary>`, emphasis, strikethrough, code, entities, the
attribute-free inline tags `code`, `kbd`, `sub`, `sup`, `b`, `strong`, `i`,
`em`, `s`, `del` and `br`, and links (`http(s)` only, new tab,
`rel="noopener noreferrer nofollow"`). Other HTML shows as typed, HTML
comments are dropped, images are never loaded. `mode="block"` renders run
summaries, notes, research summaries, prompt text, pause and release
reasons, transcript lines and research prompts; `mode="inline"` renders one
line for rows that are links already. Machine strings (condition messages,
exit reasons, API errors, thinking lines) stay plain text.

### Times

Every time the Desk shows is in the browser's time zone. The server keeps UTC
and the Desk converts it.

- **Server text.** A reason, message or comment that names a clock time
  writes it with `timefmt.UTCMinute` (`internal/timefmt`), the one form
  "2006-01-02 15:04 UTC". The scan test in `internal/timefmt` fails on any
  other string literal with the layout `15:04` in a non-test file under
  `internal/` or `cmd/`. Its allow-list names each exception with a reason:
  the research prompt's date and feed entries, which are in the request's
  zone and go to the agent only.
- **Markdown.** `localTimes` in `web/src/localTime.ts` and `localTimeNodes`
  in `web/src/localTimeNodes.ts` find "YYYY-MM-DD HH:MM UTC" and
  "YYYY-MM-DD HH:MM:SS UTC" and render a `<time datetime title>` with a
  local label ("15:05", "Tue 15:05", "13 Nov, 15:05"). The title is the full
  local time with its zone and "· 2026-11-21 14:05 UTC as written".
  `renderMarkdown` and `renderInline` call them. `localTimesText` is the
  plain-string version for attributes, titles and notification bodies.
  `localTime.ts` imports no Vue: the lazy `deskWorker.ts` uses it, and Vue
  reached from there would regroup the shared chunks over the bundle budget.
- **Plain text.** `LocalText.vue` does the same for server text printed
  without Markdown (reasons, messages, summaries). It renders no wrapper.
- **Absolute-time tooltips.** `absTime` in `web/src/format.ts` includes the
  seconds and the zone name.
- **Research next run.** `localMinute` shows `nextRun` as a local time; the
  schedule words keep the schedule's own zone.
- **Overview.** `getOverview()` sends `tz`, so "Spend today" and "Spend 7
  days" count from the browser's midnight.

Not converted: code spans and fenced code, times without a date, other zone
names, ISO text such as `2026-11-21T14:05:00Z`, cron schedule words and
chart buckets (they are in UTC on purpose).

### New version

The server writes its version into `index.html` as it serves it
(`withDeskVersion` in `internal/ui/server.go`, once, HTML-escaped), in
`<meta name="desk-version" content="">`; a build without a version serves
the meta empty. `deskVersion.ts` reads it once (`loadedVersion`) and
`versionOffer(loaded, about, dismissed)` returns the server's version when
both are set and differ, newer or older, and the user did not close that
one (localStorage `desk-version-dismissed`). Page and meta come from the
same pod, so a rolling update gives no false offer.

`NewVersionBanner.vue` holds the whole offer and is lazy: it compares the
meta with `session.about` (the 5 minute poll in `App.vue`), asks `/about`
again when the tab turns visible (at most every 30 s), announces once and
shows a `UBanner` at the top of `main`: right of the rail from 760 px,
below the mobile bar on phones. **Reload** and the account menu's
**Reload Desk** call `reloadDesk()` (`signInAgain.ts`): it runs the
`onBeforeSignIn` hooks, so `keepThroughSignIn` composers keep their text,
then `location.reload()`. The Desk never reloads by itself.

### Security

- **Identity.** The UI's service account may `get`, `list` and `watch`
  AgentProjects, AgentTasks and AgentResearches and read pods and their
  logs in the agent namespaces. No Secrets, no GitLab token; the research
  database only with the reader login (reads, push tables, lesson decisions). The API returns views
  without the operator's bookkeeping and secret references. Its only write
  access, with `ui.research.allowCreate`, is `create`/`delete` on
  AgentResearches in `ui.research.namespace`.
- **Login.** Authorization code flow with PKCE, `state` and `nonce`; the ID
  token's signature, issuer, audience and expiry are verified. The session
  cookie holds only the user name, the roles and the expiry; the refresh
  token is only in the sealed refresh cookie, never logged or shown to the
  web app, and revoked at logout. See [Desk session model](design.md#desk-session-model).
- **Sessions** are AES-GCM encrypted cookies (`__Host-` prefix, `HttpOnly`,
  `Secure`, `SameSite=Lax`). A copied cookie stays valid until it expires;
  changing the session key ends all sessions. Logout ends the session at
  the provider if it supports RP-initiated logout.
- **Redirects.** After the login the browser only goes back to a path on
  the UI's own host; login errors reach the sign-in page as codes.
  `safeReturn` keeps an escaped fragment on an allowed path, after all its
  checks, so `#prompt-Q5` and `#event-<id>` survive the login.
- **Signing in again.** On a 401 the Desk goes to
  `/oauth2/login?return=<current route with its hash>` once (`signInAgain.ts`): a
  `sessionStorage` marker stops another attempt for 60 seconds, and a
  `login_error` or a browser without `sessionStorage` stops it too. Unsent
  composer text is kept in `sessionStorage`
  (`desk-sign-in-draft:<route>:<composer>`) and put back when the login
  returns.
- **Browser protections.** A strict Content Security Policy (only the UI's
  own scripts, styles and API, no framing), HSTS, `nosniff`, and Go's
  cross-origin protection for requests that change state. Links to GitLab
  must be `http(s)` URLs.
- **Research results** are validated against the block schema again before
  they are sent.
- **https only.** `externalURL` must use https (http only for `localhost`);
  TLS ends at the Gateway.
- **Writing only as the user**, with their OAuth token (scope `api`) or
  fixed fine-grained token, never a shared or the bot's token. A stolen
  pair of cookies could post as that user until the GitLab connection
  expires or is revoked.
- **Without login** (`auth.mode: none`) the UI listens on localhost inside
  its pod only and answers only requests for a localhost host name (421
  otherwise), so a web page that points a DNS name at 127.0.0.1 (DNS
  rebinding) cannot use it.

## Roadmap

1. **Into a running step.** Messages that reach a running claude step at once
   (`--input-format stream-json`), not only at its next step.
2. **Actions** for an `operator` access level, limited to what GitLab
   commands and the Desk's buttons cannot do today (e.g. clear a usage
   limit, hibernate a task). *Restart run* has shipped.
3. **MCP** at `/mcp` on the same host, with tools on top of the same API and
   access rules. MCP clients authenticate with bearer tokens issued by the
   same provider (the UI then acts as an OAuth resource server and publishes
   `/.well-known/oauth-protected-resource`); the roles in those tokens go
   through the same claim mapping and rules.

### Conventions check

`web/test/conventions.test.mjs` (part of `npm test`, so `make ui`) walks
`web/src` (not `generated/`) and checks the rules listed in the `RULES`
table at its top; the matchers are in `web/test/conventions.mjs`:

- `html-injection`: `v-html`, `innerHTML`, `outerHTML`, `insertAdjacentHTML`.
  **Enforced**: any hit fails the test.
- `raw-colour`: `#rgb`, `#rrggbb`, `#rrggbbaa`, `rgb(`, `rgba(`, `hsl(`,
  `hsla(`, `oklch(` outside `src/style.css`. **Enforced.** Use a token
  (`--on-accent` for text on the accent colour).
- `api-call-outside-client`: `get<`/`post<` and calls of the `get`/`post`
  helpers imported from `api.ts`, outside `src/client.ts`. **Enforced.**
- `breakpoint`: `@media` widths other than the three widths of
  [design.md](design.md#desk-styles): `min-width` 760 or 1180 px,
  `max-width` 759.98 or 1179.98 px, nothing else in px. **Enforced.**
- `raw-control`: a raw `<button>`, `<select>`, `<textarea>`, `<progress>` or
  `<input type="checkbox|radio|range">` in a `.vue` file (strings in
  `<script>` and comments are ignored). **Enforced.** Its `skip` list holds
  only files of the custom components in the [UI kit](#ui-kit) table, and a
  test checks that each entry exists; today it is empty.
- `silent-dot`: a `<Badge>` with `dot` (or `:dot`) and neither slot text nor
  a `label` (Decision 8 of
  [desk-accessible.spec.md](../specs/desk-accessible.spec.md): no status by
  colour alone). **Enforced.** Give the badge visible text, or a `label`,
  which Badge renders visually hidden next to the dot.

- `raw-scroll`: a vertical scroll outside the allow-list of
  [Scrolling and order](#scrolling-and-order). **Enforced.** Fix the scroll,
  or mark an allow-listed element with its `data-scroll` kind.
- The four rules of the quiet look (Decision 12 of
  [desk-quiet-look.spec.md](../specs/desk-quiet-look.spec.md)) scan `.vue`,
  `.ts` and `.css` files. **Enforced**, with a skip list of `style.css` only, where the tokens,
  the type scale and the element rules (Markdown's too) live:
  - `raw-font-size`: `text-[…]` with a size (a number with `px`, `rem`, `em`
    or `%`, a bare number, or `length:…`, also after a variant such as
    `tablet:`) and `font-size:`. Use `text-xs`, `text-meta`, `text-sm`,
    `text-base` or `text-xl`. `text-[var(--x)]` is a colour and passes.
  - `raw-radius`: `border-radius:`, `rounded-[…]` (and the side forms),
    `rounded-xl`, `rounded-2xl` and `rounded-3xl`. Use the card or badge
    radius from `style.css`.
  - `raw-shadow`: `box-shadow:`, `shadow-sm|md|lg|xl|2xl` and `shadow-[…]`.
    `shadow-none` passes.
  - `uppercase`: the class `uppercase` and `text-transform: uppercase`. A
    script's `toUpperCase()` passes.

  The other skip lists exist for a few custom components. The quiet-look
  series emptied these four of every other file, and the test
  `conventions: the look rules skip nothing` keeps them at `style.css`. A new size,
  corner, shadow or uppercase goes on the scale or into `style.css`, never
  on a skip list.

An enforced rule fails `npm test` on any hit. A rule with
`enforce: false` in its `RULES` entry prints each hit as `file:line rule` (a
test diagnostic and a `console.warn`) with a count, and passes. Comments are
ignored.
