// Shared parts of the Desk's browser checks (docs/contributing/web-ui.md,
// "Checks"): the routes, the widths, the mocked API, and the overflow, axe
// and outline helpers. The checks are in e2e/desk-*.spec.ts; each route at
// a phone, a tablet and a desktop width, served by e2e/serve.mjs with the
// server's CSP and the API answered from e2e/fixtures.
import AxeBuilder from '@axe-core/playwright'
import { expect, test, type Page } from '@playwright/test'
import { answer, now } from './fixtures'
import { mapStream } from './fixtures/map'
import { features } from './fixtures/session'
import { taskTabs, type TaskTab } from '../src/streamTabs'
import type { Feature } from '../src/types'
import { knownA11y } from './known-a11y'
import { knownRules } from './knownKeys'

export const widths = [
  { width: 375, height: 812 },
  { width: 768, height: 1024 },
  { width: 1280, height: 800 },
]

// Route checks in the journey set (./journey.ts): the Desk's two daily pages.
export const journeyRoutes = new Set(['overview@1180', 'inbox@1280'])

// The overflow check of the dashboard, project, milestone, task and issue
// routes runs at each width's lower edge (phone, tablet from 760 px, desktop
// from 1180 px), where columns are narrowest, with the long data of
// e2e/fixtures/long.ts (#622).
export const edgeWidths = [
  { width: 375, height: 812 },
  { width: 760, height: 1024 },
  { width: 1180, height: 800 },
]

export interface Route {
  // name is the check's name, "<route name>" or "<route name>-<variant>".
  name: string
  path: string
  // signedOut: every API request answers 401 just after an automatic
  // sign-in (freshSignInMarker), so the app shows the sign-in.
  signedOut?: boolean
  // colorScheme is the system's scheme the page sees, light when unset
  // (playwright.config.ts).
  colorScheme?: 'light' | 'dark'
  // features answers GET /api/v1/features instead of the fixture's.
  features?: Feature[]
  // ready waits until the page shows its data.
  ready: (page: Page) => Promise<void>
}

// What the project and milestone tabs show once loaded (e2e/fixtures/stream.ts).
export const projectReady = {
  decisions: 'Refund in the order currency',
  board: 'Guest checkout: confirmation mail',
  metrics: 'Cache-read share',
}
// projectMilestonesReady: the project's Milestones tab has loaded its queue.
export const projectMilestonesReady = (page: Page) => expect(page.locator('main [data-queue-entry]').first()).toBeVisible()
// projectHistoryReady: the project's History tab (?tab=history) has loaded
// Finishing.
export const projectHistoryReady = (page: Page) => expect(page.locator('main [data-finishing-entry]').first()).toBeVisible()
// projectCockpitReady: the project's Cockpit tab (?tab=cockpit) has its
// pinned cards (%14's) and its feed's steps.
export async function projectCockpitReady(page: Page) {
  await expect(page.locator('main [data-pinned-milestone="14"] [data-where-it-stands]').first()).toBeVisible()
  await expect(page.locator('main [data-cockpit-stream] [data-cockpit-step]').first()).toBeVisible()
}
export const milestoneReady = {
  cockpit: 'Split across captures',
  issues: 'Document the refund flow for support',
  retrospective: 'Retry the registry push in the release job',
  board: 'Partial captures for split shipments',
  metrics: 'Cache-read share',
}

// What the task tabs show once loaded (e2e/fixtures/task.ts).
export const taskPagePaths = {
  issue: '/projects/team-a/shop/milestones/14/issues/281',
  task: '/projects/team-a/shop/tasks/shop-281-implement',
}
export const taskReady: Record<TaskTab, string> = {
  overview: 'Summary of the last run',
  live: 'The pod is not available',
  logs: 'step started',
  calls: 'Agent calls',
}

// metricsReady waits until a tab of the Metrics page shows all its figures.
export const metricsReady = {
  async overview(page: Page) {
    await expect(page.locator('[data-metrics-tiles] [data-stat-tile]')).toHaveCount(4)
    await expect(page.locator('[data-chart=pace] canvas[role=img]')).toBeVisible()
    await expect(page.locator('[data-chart=spend] canvas[role=img]')).toBeVisible()
    await expect(page.locator('[data-costs-plan] [data-plan]')).toHaveCount(2)
    await expect(page.locator('[data-costs-budgets] [data-budget]')).toHaveCount(3)
  },
  async cost(page: Page) {
    await expect(page.locator('main').getByText('Research counted since').first()).toBeVisible()
    for (const chart of ['spend', 'month', 'where', 'tokens']) await expect(page.locator(`[data-chart=${chart}] canvas[role=img]`)).toBeVisible()
    await expect(page.locator('[data-costs-top] [data-top]')).toHaveCount(1)
    await expect(page.locator('[data-costs-metrics] [data-metrics-table]')).toHaveCount(1)
  },
  async speed(page: Page) {
    await expect(page.locator('[data-metrics-tiles] [data-stat-tile]')).toHaveCount(4)
    for (const chart of ['pace', 'flow', 'code', 'pauses']) await expect(page.locator(`[data-chart=${chart}] canvas[role=img]`).first()).toBeVisible()
    await expect(page.locator('[data-metrics-milestones] table')).toBeVisible()
  },
  async quality(page: Page) {
    await expect(page.locator('[data-metrics-tiles] [data-stat-tile]')).toHaveCount(5)
    await expect(page.locator('[data-chart=cases] canvas[role=img]')).toBeVisible()
    await expect(page.locator('[data-metrics-findings] [data-findings-table]')).toHaveCount(2)
    await expect(page.locator('[data-metrics-versions] [data-versions-table]')).toHaveCount(2)
    await expect(page.locator('[data-costs-context] [data-context-project]')).toHaveCount(1)
  },
}

// Every named route has a case here, with a variant per tab.
export const routes: Route[] = [
  // The Overview opens on its Projects tab (R5 of "Desk: Milestones and
  // Issues first"): one card per project, Recently done below, Now & next in
  // the panel.
  {
    name: 'overview',
    path: '/',
    ready: (page) => expect(page.locator('main [data-project-card]').first()).toBeVisible(),
  },
  // The dark tokens (.dark in style.css), for the screenshots.
  {
    name: 'overview-dark',
    path: '/',
    colorScheme: 'dark',
    ready: (page) => expect(page.locator('main [data-project-card]').first()).toBeVisible(),
  },
  // The Timeline tab: only the Timeline across projects.
  {
    name: 'overview-timeline',
    path: '/?tab=timeline',
    ready: (page) => expect(page.locator('main [data-overview-timeline]')).toBeVisible(),
  },
  // The Cockpit tab (R16 of "Desk: the Cockpit"): the Inbox's items pinned.
  {
    name: 'overview-cockpit',
    path: '/?tab=cockpit',
    ready: (page) => expect(page.getByText('Support refunds through the payment provider').first()).toBeVisible(),
  },
  {
    name: 'inbox',
    path: '/inbox',
    ready: (page) => expect(page.getByText('Support refunds through the payment provider').first()).toBeVisible(),
  },
  // The live map: all of it, an issue close up, and the same cards as a list.
  // Their checks are in e2e/map.spec.ts.
  {
    name: 'map',
    path: '/map',
    ready: (page) => expect(page.locator('main [data-map-card="team-a/shop/m14"]')).toBeVisible(),
  },
  {
    name: 'map-issue',
    path: '/map?at=team-a/shop/m14/i281',
    // The button to its page: in the card, on a phone in the bar below.
    ready: (page) => expect(page.getByRole('link', { name: 'Open Support refunds through the payment provider' }).first()).toBeVisible(),
  },
  {
    name: 'map-list',
    path: '/map?view=list',
    ready: (page) => expect(page.locator('main [data-map-row="team-a/shop/m14/i281"]')).toBeVisible(),
  },
  // The Metrics page: Overview, and Speed for the chart in the dark tokens.
  {
    name: 'metrics',
    path: '/metrics?range=30d&project=team-a/shop',
    ready: metricsReady.overview,
  },
  ...(['cost', 'speed', 'quality'] as const).map(
    (tab): Route => ({
      name: `metrics-${tab}`,
      path: `/metrics?range=30d&project=team-a/shop&tab=${tab}`,
      ready: metricsReady[tab],
    }),
  ),
  ...(['overview', 'speed'] as const).map(
    (tab): Route => ({
      name: tab === 'overview' ? 'metrics-dark' : 'metrics-speed-dark',
      path: `/metrics?range=30d&project=team-a/shop&tab=${tab}`,
      colorScheme: 'dark',
      ready: metricsReady[tab],
    }),
  ),
  // Filters from the URL (R17), a link from before the tabs: it opens Cost.
  // The fixture answers the same for any filter.
  {
    name: 'metrics-filtered',
    path: '/metrics?range=90d&group=model&kind=implement',
    ready: metricsReady.cost,
  },
  // The project page's Cockpit tab (R15 of "Desk: the Cockpit", the second
  // tab since "Desk: Milestones and Issues first"): %14's pinned cards and
  // the stream across the milestones. The old ?panel=decisions link is
  // checked in project-cockpit.spec.ts.
  {
    name: 'stream-project-cockpit',
    path: '/projects/team-a/shop?tab=cockpit',
    ready: projectCockpitReady,
  },
  // The Milestones tab's Issues view, the Board (the old Board tab and
  // ?view=board, D5 of "Desk: a project's Milestones tab").
  {
    name: 'stream-project-board',
    path: '/projects/team-a/shop?view=issues',
    ready: (page) => expect(page.locator('main').getByText(projectReady.board).first()).toBeVisible(),
  },
  {
    name: 'stream-project-metrics',
    path: '/projects/team-a/shop?tab=metrics',
    ready: (page) => expect(page.locator('main').getByText(projectReady.metrics).first()).toBeVisible(),
  },
  // The project's History tab: Finishing, then the done milestones (D4).
  {
    name: 'stream-project-history',
    path: '/projects/team-a/shop?tab=history',
    ready: projectHistoryReady,
  },
  // The project page's Milestones tab (its Queue view), in the dark tokens.
  {
    name: 'stream-project-dark',
    path: '/projects/team-a/shop?tab=milestones',
    colorScheme: 'dark',
    ready: projectMilestonesReady,
  },
  // The milestone's Cockpit tab: its pinned cards (once the Needs you tab)
  // and its stream (once Activity), R14 of "Desk: the Cockpit".
  {
    name: 'stream-milestone-cockpit',
    path: '/projects/team-a/shop/milestones/14?tab=cockpit',
    ready: (page) => expect(page.locator('main').getByText(milestoneReady.cockpit).first()).toBeVisible(),
  },
  ...(['issues', 'metrics', 'retrospective'] as const).map(
    (tab): Route => ({
      name: `stream-milestone-${tab}`,
      path: `/projects/team-a/shop/milestones/14?tab=${tab}`,
      ready: (page) => expect(page.locator('main').getByText(milestoneReady[tab]).first()).toBeVisible(),
    }),
  ),
  // The Issues tab's Lanes, its default view; the Timeline is a tab of its own.
  {
    name: 'stream-milestone-lanes',
    path: '/projects/team-a/shop/milestones/14?tab=issues&view=lanes',
    ready: (page) => expect(page.locator('main [data-queue]')).toBeVisible(),
  },
  // The Board, a view of the Issues tab since R14 of "Desk: the Cockpit".
  {
    name: 'stream-milestone-board',
    path: '/projects/team-a/shop/milestones/14?tab=issues&view=board',
    ready: (page) => expect(page.locator('main').getByText(milestoneReady.board).first()).toBeVisible(),
  },
  // The task page and the issue page with a live task: Overview by default,
  // a variant per other tab (TaskBody.vue, R10).
  ...(['issue', 'task'] as const).flatMap((name): Route[] =>
    taskTabs.map((t) => ({
      name: t.id === 'overview' ? name : `${name}-${t.id}`,
      path: `${taskPagePaths[name]}${t.id === 'overview' ? '' : `?tab=${t.id}`}`,
      ready: (page) => expect(page.locator('main').getByText(taskReady[t.id]).first()).toBeVisible(),
    })),
  ),
  // The plan list (PlanList.vue): Drafting and Milestones created, on the
  // project's Plans tab (an old /plans link redirects there) and on /plans.
  // Only these routes have the plans feature, so the other pages keep theirs.
  ...(
    [
      ['stream-project-plans', '/projects/team-a/shop/plans'],
      ['all-plans', '/plans'],
    ] as const
  ).map(
    ([name, path]): Route => ({
      name,
      path,
      features: [...features.features, { name: 'plans' }],
      ready: async (page) => {
        // Exact: the sidebar's Milestones rows say "not planned yet".
        await expect(page.locator('main').getByText('Not planned', { exact: true })).toBeVisible()
        const bar = page.locator('main').getByRole('progressbar')
        await expect(bar).toHaveAttribute('aria-valuenow', '2')
        await expect(bar).toHaveAttribute('aria-valuemax', '4')
        await expect(bar).toHaveAttribute('aria-label', /: 2 of 4 merged$/)
        // New plan links to the New plan page, on the tab with its project.
        const href = name === 'all-plans' ? '/plans/new' : '/plans/new?project=team-a/shop'
        await expect(page.locator('main').getByRole('link', { name: 'New plan' })).toHaveAttribute('href', href)
        await expect(page.locator('main [data-plan-picker]')).toHaveCount(0)
      },
    }),
  ),
  // The New plan page (PlanNew.vue), empty and with ?project= preselected,
  // light and dark.
  ...(
    [
      ['plan-new', '/plans/new', undefined],
      ['plan-new-dark', '/plans/new?project=team-a/tools-foo', 'dark'],
    ] as const
  ).map(
    ([name, path, colorScheme]): Route => ({
      name,
      path,
      colorScheme,
      features: [...features.features, { name: 'plans' }],
      ready: async (page) => {
        await expect(page.locator('main [data-plan-new-form]')).toBeVisible()
        await expect(page.locator('main').getByRole('button', { name: 'Start plan' })).toBeVisible()
        if (colorScheme) await expect(page.locator('main [data-plan-project]')).toContainText('team-a/tools/foo')
      },
    }),
  ),
  // A plan waiting for its set project (Plan.vue): its status message below
  // the header.
  {
    name: 'plan-waiting',
    path: '/projects/team-a/tools-foo/plans/plan-wait',
    features: [...features.features, { name: 'plans' }],
    ready: async (page) => {
      await expect(page.locator('main [data-plan-phase]')).toHaveText('Starting')
      await expect(page.locator('main [data-plan-message]')).toContainText('Waiting for the project set to create the project')
    },
  },
  {
    name: 'researches',
    path: '/research',
    ready: (page) => expect(page.locator('main').getByText('checkout-ux-study').first()).toBeVisible(),
  },
  {
    name: 'research-new',
    path: '/research/new',
    ready: (page) => expect(page.locator('main').getByText('claude/opus').first()).toBeAttached(),
  },
  {
    name: 'research',
    path: '/research/research/payments-news',
    ready: (page) => expect(page.locator('main').getByText('Card payments failed in the EU region').first()).toBeVisible(),
  },
  {
    name: 'research-report',
    path: '/research/research/checkout-ux-study',
    ready: (page) => expect(page.locator('main').getByText('Guest checkout in five large shops').first()).toBeVisible(),
  },
  {
    name: 'research-runs',
    path: '/research/research/payments-news/runs',
    ready: (page) => expect(page.locator('main').getByText('cursor/auto').first()).toBeVisible(),
  },
  {
    name: 'research-run',
    path: '/research/research/checkout-ux-study/runs/run-0007',
    ready: (page) => expect(page.locator('main').getByText('a-shop-with-a-rather-long-domain-name.example').first()).toBeVisible(),
  },
  {
    name: 'not-found',
    path: '/no/such/page',
    // Built with Nuxt UI (#305): its button and the bundled lucide icon,
    // drawn as an inline svg, not fetched.
    ready: async (page) => {
      await expect(page.getByRole('heading', { name: 'Not found' })).toBeVisible()
      const back = page.getByRole('link', { name: 'Back to Overview' })
      await expect(back).toBeVisible()
      await expect(back.locator('svg path, svg g').first()).toBeAttached()
    },
  },
  {
    name: 'sign-in',
    path: '/',
    signedOut: true,
    ready: (page) => expect(page.getByRole('link', { name: 'Sign in with SSO' })).toBeVisible(),
  },
]

// The milestone's Cockpit with the composer to the pilot at its bottom
// (R12 of "Desk: the Cockpit"); its own checks are in
// e2e/cockpit.spec.ts and e2e/cockpit-composer.spec.ts.
export const pilotRoute: Route = {
  name: 'stream-milestone-pilot',
  path: '/projects/team-a/shop/milestones/14?tab=cockpit',
  ready: (page) => expect(page.locator('main [data-cockpit-composer]').getByRole('textbox', { name: 'Message' })).toBeVisible(),
}

// What a check saw go wrong besides overflow.
export interface Problems {
  unknownAPI: string[]
  otherOrigin: string[]
  csp: string[]
  pageErrors: string[]
}

// mockAPI answers /api/v1 from the fixtures, an empty event stream for
// /api/v1/events, and 404 for paths without a fixture (recorded).
export async function mockAPI(page: Page, route: Route, problems: Problems): Promise<void> {
  await page.route('**/api/v1/**', async (r) => {
    const req = r.request()
    const url = new URL(req.url())
    const path = url.pathname.slice('/api/v1'.length)
    if (route.signedOut) {
      return r.fulfill({ status: 401, json: { error: 'login required' } })
    }
    if (path === '/events' && req.method() === 'GET') {
      // The stream ends at once; the retry keeps EventSource from
      // reconnecting during the check.
      return r.fulfill({ status: 200, contentType: 'text/event-stream', body: 'retry: 3600000\n\n' })
    }
    if (path === '/map/events') return r.fulfill({ status: 200, contentType: 'text/event-stream', body: mapStream })
    // A problem card wakes the pilot (#586).
    if (req.method() === 'POST' && path.endsWith('/warm')) return r.fulfill({ status: 204 })
    const body = req.method() === 'GET' ? answer(path, url.searchParams) : undefined
    if (body === undefined) {
      problems.unknownAPI.push(`${req.method()} ${url.pathname}${url.search}`)
      return r.fulfill({ status: 404, json: { error: 'no fixture' } })
    }
    if (typeof body === 'string') return r.fulfill({ status: 200, contentType: 'text/plain; charset=utf-8', body })
    return r.fulfill({ status: 200, json: body })
  })
}

// watch records CSP violations, page errors and requests to other origins.
// Requests to other origins are aborted, so a check never leaves the machine.
export async function watch(page: Page, origin: string, problems: Problems): Promise<void> {
  await page.addInitScript(() => {
    const seen: string[] = []
    ;(window as unknown as { __cspViolations: string[] }).__cspViolations = seen
    document.addEventListener('securitypolicyviolation', (e) => {
      seen.push(`${e.effectiveDirective} blocked ${e.blockedURI || '(inline)'}`)
    })
  })
  page.on('console', (msg) => {
    if (msg.type() === 'error' && /Content[- ]Security[- ]Policy/i.test(msg.text())) problems.csp.push(msg.text())
  })
  page.on('pageerror', (err) => problems.pageErrors.push(err.message))
  page.on('request', (req) => {
    const url = new URL(req.url())
    if (url.protocol === 'data:' || url.protocol === 'blob:') return
    if (url.origin !== origin) problems.otherOrigin.push(req.url())
  })
  await page.route(
    (url) => url.protocol !== 'data:' && url.protocol !== 'blob:' && url.origin !== origin,
    (r) => r.abort('blockedbyclient'),
  )
}

// toneOf is the colour of a tone's text (--tone-<tone>-fg) on this page.
export const toneOf = (page: Page, tone: string) =>
  page.evaluate((t) => {
    const el = document.body.appendChild(document.createElement('span'))
    el.style.color = `var(--tone-${t}-fg)`
    const c = getComputedStyle(el).color
    el.remove()
    return c
  }, tone)

export const atEdges = (name: string) => /^(overview|stream-project|stream-milestone|task|issue)(-|$)/.test(name)

// openRoute loads the route at a size, in a colour scheme (the route's own
// when unset), with the API from the fixtures and the problems recorded.
export async function openRoute(
  page: Page,
  baseURL: string | undefined,
  route: Route,
  size: { width: number; height: number },
  colorScheme = route.colorScheme,
): Promise<Problems> {
  const origin = new URL(baseURL ?? '').origin
  const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
  await page.setViewportSize(size)
  if (colorScheme) await page.emulateMedia({ colorScheme })
  await page.clock.setFixedTime(now)
  if (route.signedOut) await freshSignInMarker(page)
  await watch(page, origin, problems)
  await mockAPI(page, route, problems)
  // Registered last, so it answers before the fixtures.
  if (route.features) await page.route('**/api/v1/features', (r) => r.fulfill({ status: 200, json: { features: route.features } }))
  await page.goto(route.path)
  return problems
}

// The accessibility check (docs/contributing/web-ui.md, "Checks"): axe-core
// with the WCAG 2.2 level A and AA rules, no other rule gated.
export const a11yTags = ['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']

// fadedIn waits for the animations and transitions that end: a colour half way
// is no finding of axe. A spinner never ends and is not waited for.
export async function fadedIn(page: Page): Promise<void> {
  await page.evaluate(async () => {
    const ending = document.getAnimations().filter((a) => a.effect?.getComputedTiming().endTime !== Infinity)
    await Promise.allSettled(ending.map((a) => a.finished))
  })
}

// a11yViolations runs axe on the page once it is still and lists each violated rule
// as "<rule id>: <target selector>, ..."; parts limits it to these selectors,
// for a page that known-a11y.ts lists. known is one rule that is broken today on
// the elements of a selector: exactly that is left out, and it has to be there,
// so whoever fixes it takes it away here.
export async function a11yViolations(page: Page, parts: string[] = [], known?: { rule: string; on: string }): Promise<string[]> {
  await fadedIn(page)
  const axe = new AxeBuilder({ page }).withTags(a11yTags)
  for (const p of parts) axe.include(p)
  const { violations } = await axe.analyze()
  if (known) {
    const found = violations.find((v) => v.id === known.rule)
    const isKnown = await Promise.all((found?.nodes ?? []).map((n) => page.locator(n.target.join(' ')).first().evaluate((e, on) => e.matches(on), known.on)))
    expect(isKnown, `${known.rule} on ${known.on}, which axe no longer finds: remove it from the check`).toContain(true)
    found!.nodes = found!.nodes.filter((_, i) => !isKnown[i])
    if (!found!.nodes.length) violations.splice(violations.indexOf(found!), 1)
  }
  return violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`)
}

// expectA11y fails on axe violations or, for a check listed in
// known-a11y.ts, expects exactly the listed rules and then the failure
// (test.fail()): Playwright fails the run when a listed check passes, so the
// slice that fixes it removes the entry. It runs last in a check, so a listed
// check still has to pass the ones before.
export async function expectA11y(page: Page, id: string): Promise<void> {
  const violations = await a11yViolations(page)
  const known = knownA11y[id]
  if (known !== undefined) {
    const listed = knownRules(known)
    const found = violations.map((v) => v.slice(0, v.indexOf(':')))
    expect(
      violations.filter((_, i) => !listed.includes(found[i]!)),
      'axe violations (WCAG 2.2 AA) as "rule: targets" that e2e/known-a11y.ts does not list for this check',
    ).toEqual([])
    expect(
      listed.filter((r) => !found.includes(r)),
      'rules e2e/known-a11y.ts lists for this check that axe no longer finds: remove them there',
    ).toEqual([])
    test.fail(true, `known a11y: ${known}`)
  }
  expect(violations, 'axe violations (WCAG 2.2 AA) as "rule: targets"; fix them or list the check in e2e/known-a11y.ts').toEqual([])
}

// headings reads the page's headings from the accessibility tree, in order,
// as "h<level> <name>".
export async function headings(page: Page): Promise<string[]> {
  const tree = await page.locator('body').ariaSnapshot()
  return [...tree.matchAll(/heading (?:"(.*)" )?\[level=(\d)\]/g)].map((m) => `h${m[2]} ${m[1] ?? ''}`)
}

// expectOutline: one h1, and no heading more than one level deeper than the
// one before it, the first being the h1 (docs/contributing/web-ui.md, "Checks").
export async function expectOutline(page: Page): Promise<void> {
  const outline = await headings(page)
  const levels = outline.map((h) => Number(h[1]))
  expect(outline.filter((h) => h.startsWith('h1 ')), 'h1 headings in the accessibility tree').toHaveLength(1)
  expect(
    outline.filter((_, i) => levels[i]! > (levels[i - 1] ?? 0) + 1),
    `headings that skip a level, in the outline ${JSON.stringify(outline)}`,
  ).toEqual([])
}


// freshSignInMarker: an automatic sign-in was tried a moment ago
// (src/signInAgain.ts), so a 401 shows the sign-in page.
export async function freshSignInMarker(page: Page): Promise<void> {
  await page.addInitScript(() => sessionStorage.setItem('desk-sign-in-again', String(Date.now())))
}

// recordAnnouncements keeps every text the announcer's live regions
// (src/ui/useAnnounce.ts) show, as "polite: …" or "assertive: …", in
// window.__said; said reads them.
export async function recordAnnouncements(page: Page): Promise<void> {
  await page.addInitScript(() => {
    const said: string[] = []
    const last: Record<string, string> = {}
    ;(window as unknown as { __said: string[] }).__said = said
    new MutationObserver(() => {
      for (const el of document.querySelectorAll<HTMLElement>('[data-announce]')) {
        const kind = el.dataset.announce!
        const text = el.textContent?.trim() ?? ''
        if (text && text !== last[kind]) said.push(`${kind}: ${text}`)
        last[kind] = text
      }
    }).observe(document, { childList: true, subtree: true, characterData: true })
  })
}

export const said = (page: Page) => page.evaluate(() => [...(window as unknown as { __said: string[] }).__said])

// innerScrollers lists the elements that scroll vertically on their own
// (docs/contributing/web-ui.md, "Scrolling and order"): overflow-y auto or
// scroll with more content than height, besides the page body, an element
// of the data-scroll allow-list (or inside one) and a text box growing with
// its text. A page with one scroller returns [].
export function innerScrollers(page: Page): Promise<string[]> {
  return page.evaluate(() => {
    const out: string[] = []
    for (const el of document.querySelectorAll<HTMLElement>('body *')) {
      // The page scroller wraps the whole page: only it is skipped, not
      // what is in it; a menu, sheet or dialog is skipped with its content.
      if (el.tagName === 'TEXTAREA' || el.dataset.scroll === 'page' || el.closest('[data-scroll]:not([data-scroll="page"])')) continue
      const y = getComputedStyle(el).overflowY
      if ((y === 'auto' || y === 'scroll') && el.scrollHeight > el.clientHeight + 1) {
        const attrs = [...el.attributes].filter((a) => a.name.startsWith('data-')).map((a) => `[${a.name}]`).join('')
        out.push(`${el.tagName.toLowerCase()}${attrs}.${[...el.classList].join('.')} (${el.scrollHeight}/${el.clientHeight})`)
      }
    }
    return out
  })
}
