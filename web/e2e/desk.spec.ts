// Browser checks of the Desk (docs/contributing/web-ui.md, "Checks"): every route at a
// phone, a tablet and a desktop width, served by e2e/serve.mjs with the
// server's CSP and the API answered from e2e/fixtures.
import { join } from 'node:path'
import AxeBuilder from '@axe-core/playwright'
import { expect, test, type Page } from '@playwright/test'
import { journeyAt } from './journey'
import { answer, now } from './fixtures'
import { inbox, withSet, withSetProjects } from './fixtures/rail'
import { features } from './fixtures/session'
import { overview } from './fixtures/overview'
import { paymentsMilestone } from './fixtures/stream'
import { shopDecisions } from './fixtures/decisions'
import { refundsPrompt, refundsResponse, shopURL } from './fixtures/task'
import { taskTabs, type TaskTab } from '../src/streamTabs'
import type { Feature } from '../src/types'
import { knownOverflow } from './known-overflow'
import { knownA11y } from './known-a11y'
import { knownRules } from './knownKeys'
import { longBranch } from './fixtures/long'
import { openAccountMenu, themeChoice } from './account'

const widths = [
  { width: 375, height: 812 },
  { width: 768, height: 1024 },
  { width: 1280, height: 800 },
]

// Route checks in the journey set (./journey.ts): the Desk's two daily pages.
const journeyRoutes = new Set(['overview@1180', 'inbox@1280'])

// The overflow check of the dashboard, project, milestone, task and issue
// routes runs at each width's lower edge (phone, tablet from 760 px, desktop
// from 1180 px), where columns are narrowest, with the long data of
// e2e/fixtures/long.ts (#622).
const edgeWidths = [
  { width: 375, height: 812 },
  { width: 760, height: 1024 },
  { width: 1180, height: 800 },
]

interface Route {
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
const projectReady = {
  decisions: 'Refund in the order currency',
  board: 'Guest checkout: confirmation mail',
  metrics: 'Cache-read share',
}
// projectMilestonesReady: the project's Milestones tab has loaded its queue.
const projectMilestonesReady = (page: Page) => expect(page.locator('main [data-queue-entry]').first()).toBeVisible()
// projectHistoryReady: the project's History tab (?tab=history) has loaded
// Finishing.
const projectHistoryReady = (page: Page) => expect(page.locator('main [data-finishing-entry]').first()).toBeVisible()
// projectCockpitReady: the project's Cockpit tab (?tab=cockpit) has its
// pinned cards (%14's) and its stream's groups.
async function projectCockpitReady(page: Page) {
  await expect(page.locator('main [data-pinned-milestone="14"] [data-problem]').first()).toBeVisible()
  await expect(page.locator('main [data-cockpit-stream] [data-cockpit-group]').first()).toBeVisible()
}
const milestoneReady = {
  cockpit: 'Split across captures',
  issues: 'Document the refund flow for support',
  retrospective: 'Retry the registry push in the release job',
  board: 'Partial captures for split shipments',
  metrics: 'Cache-read share',
}

// What the task tabs show once loaded (e2e/fixtures/task.ts).
const taskPagePaths = {
  issue: '/projects/team-a/shop/milestones/14/issues/281',
  task: '/projects/team-a/shop/tasks/shop-281-implement',
}
const taskReady: Record<TaskTab, string> = {
  overview: 'Summary of the last run',
  live: 'The pod is not available',
  logs: 'step started',
  calls: 'Agent calls',
}

// The Costs page has its figures and the Spend over time and This month canvases.
async function costsReady(page: Page): Promise<void> {
  await expect(page.locator('main').getByText('Research counted since').first()).toBeVisible()
  await expect(page.locator('[data-chart=spend] canvas[role=img]')).toBeVisible()
  await expect(page.locator('[data-chart=month] canvas[role=img]')).toBeVisible()
  await expect(page.locator('[data-chart=where] canvas[role=img]')).toBeVisible()
  await expect(page.locator('[data-chart=tokens] canvas[role=img]')).toBeVisible()
  await expect(page.locator('[data-costs-top] [data-top]')).toHaveCount(3)
  await expect(page.locator('[data-costs-plan] [data-plan]')).toHaveCount(2)
  await expect(page.locator('[data-costs-budgets] [data-budget]')).toHaveCount(3)
  await expect(page.locator('[data-costs-metrics] [data-metrics-table]')).toHaveCount(5)
  await expect(page.locator('[data-costs-context] [data-context-project]')).toHaveCount(2)
}

// Every named route has a case here, with a variant per tab.
const routes: Route[] = [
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
  // The Costs page in light and dark, ready once Spend over time is drawn.
  ...(['light', 'dark'] as const).map(
    (scheme): Route => ({
      name: scheme === 'light' ? 'metrics' : 'metrics-dark',
      path: '/metrics?range=30d&project=team-a/shop',
      colorScheme: scheme,
      ready: costsReady,
    }),
  ),
  // Filters from the URL (R17): the fixture answers the same for any filter.
  {
    name: 'metrics-filtered',
    path: '/metrics?range=90d&group=model&kind=implement',
    ready: costsReady,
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
const pilotRoute: Route = {
  name: 'stream-milestone-pilot',
  path: '/projects/team-a/shop/milestones/14?tab=cockpit',
  ready: (page) => expect(page.locator('main [data-cockpit-composer]').getByRole('textbox', { name: 'Message' })).toBeVisible(),
}

// What a check saw go wrong besides overflow.
interface Problems {
  unknownAPI: string[]
  otherOrigin: string[]
  csp: string[]
  pageErrors: string[]
}

// mockAPI answers /api/v1 from the fixtures, an empty event stream for
// /api/v1/events, and 404 for paths without a fixture (recorded).
async function mockAPI(page: Page, route: Route, problems: Problems): Promise<void> {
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
async function watch(page: Page, origin: string, problems: Problems): Promise<void> {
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

const atEdges = (name: string) => /^(overview|stream-project|stream-milestone|task|issue)(-|$)/.test(name)

// openRoute loads the route at a size, in a colour scheme (the route's own
// when unset), with the API from the fixtures and the problems recorded.
async function openRoute(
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
const a11yTags = ['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']

// a11yViolations runs axe on the page as it is and lists each violated rule
// as "<rule id>: <target selector>, ...".
async function a11yViolations(page: Page): Promise<string[]> {
  const { violations } = await new AxeBuilder({ page }).withTags(a11yTags).analyze()
  return violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`)
}

// expectA11y fails on axe violations or, for a check listed in
// known-a11y.ts, expects exactly the listed rules and then the failure
// (test.fail()): Playwright fails the run when a listed check passes, so the
// slice that fixes it removes the entry. It runs last in a check, so a listed
// check still has to pass the ones before.
async function expectA11y(page: Page, id: string): Promise<void> {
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
async function headings(page: Page): Promise<string[]> {
  const tree = await page.locator('body').ariaSnapshot()
  return [...tree.matchAll(/heading (?:"(.*)" )?\[level=(\d)\]/g)].map((m) => `h${m[2]} ${m[1] ?? ''}`)
}

// expectOutline: one h1, and no heading more than one level deeper than the
// one before it, the first being the h1 (docs/contributing/web-ui.md, "Checks").
async function expectOutline(page: Page): Promise<void> {
  const outline = await headings(page)
  const levels = outline.map((h) => Number(h[1]))
  expect(outline.filter((h) => h.startsWith('h1 ')), 'h1 headings in the accessibility tree').toHaveLength(1)
  expect(
    outline.filter((_, i) => levels[i]! > (levels[i - 1] ?? 0) + 1),
    `headings that skip a level, in the outline ${JSON.stringify(outline)}`,
  ).toEqual([])
}

for (const route of routes) {
  const sizes = atEdges(route.name) ? edgeWidths : widths
  // axe runs at the phone size and at the widest of the route's sizes.
  const desktop = sizes[sizes.length - 1]!
  for (const size of sizes) {
    const id = `${route.name}@${size.width}`
    test(id, journeyRoutes.has(id) ? { tag: ['@journey'] } : {}, async ({ page, baseURL }, testInfo) => {
      const known = knownOverflow[id]
      test.fail(known !== undefined, `known overflow: ${known}`)

      const problems = await openRoute(page, baseURL, route, size)
      // The screenshot is taken even when the page never gets ready.
      const shot = join(testInfo.project.outputDir, '..', 'screenshots', `${id}.png`)
      try {
        await route.ready(page)
        await page.waitForLoadState('networkidle')
      } finally {
        await page.screenshot({ path: shot, fullPage: true })
        await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
      }

      problems.csp.push(...(await page.evaluate(() => (window as unknown as { __cspViolations: string[] }).__cspViolations)))
      expect(problems.unknownAPI, 'API requests without a fixture (add them to e2e/fixtures)').toEqual([])
      expect(problems.csp, 'CSP violations').toEqual([])
      expect(problems.otherOrigin, 'requests to another origin').toEqual([])
      expect(problems.pageErrors, 'uncaught errors').toEqual([])

      // Overflow: how far the page and the content pane (App.vue's main)
      // scroll sideways, in px.
      const overflow = await page.evaluate(() => {
        const doc = document.scrollingElement ?? document.documentElement
        const main = document.querySelector('main')
        return {
          page: doc.scrollWidth - doc.clientWidth,
          pane: main ? main.scrollWidth - main.clientWidth : 0,
        }
      })
      expect(overflow, 'sideways scroll in px of the page and of the content pane').toEqual({ page: 0, pane: 0 })

      if (size === sizes[0] || size === desktop) {
        await expectOutline(page)
        await expectA11y(page, id)
      }
    })
  }
  // The dark pass: axe at the desktop size in the dark tokens, for the
  // routes without a scheme of their own.
  if (!route.colorScheme) {
    const id = `${route.name}@${desktop.width}-dark`
    test(id, async ({ page, baseURL }) => {
      await openRoute(page, baseURL, route, desktop, 'dark')
      await route.ready(page)
      await page.waitForLoadState('networkidle')
      await expectA11y(page, id)
    })
  }
}

// Page headers and breadcrumbs (decisions 4 and 5): a top-level page opens
// with its UPageHeader title and shows no breadcrumb; a page below the top
// level shows one UBreadcrumb, whose links lead back up.
test.describe('breadcrumb only below the top level', () => {
  const topLevel: [string, string][] = [
    ['overview', 'Overview'],
    ['inbox', 'Inbox'],
    ['metrics', 'Metrics'],
    ['all-plans', 'Plans'],
    ['researches', 'Research'],
    ['not-found', 'Not found'],
  ]
  for (const size of [widths[0]!, widths[2]!]) {
    for (const [name, title] of topLevel) {
      test(`${name} has a page header and no breadcrumb@${size.width}`, async ({ page, baseURL }) => {
        const route = routes.find((r) => r.name === name)!
        const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
        await page.setViewportSize(size)
        await page.clock.setFixedTime(now)
        await watch(page, new URL(baseURL ?? '').origin, problems)
        await mockAPI(page, route, problems)
        if (route.features) await page.route('**/api/v1/features', (r) => r.fulfill({ status: 200, json: { features: route.features } }))
        await page.goto(route.path)
        await route.ready(page)
        await expect(page.locator('main h1[data-slot=title]')).toHaveText(title)
        await expect(page.getByRole('navigation', { name: 'breadcrumb' })).toHaveCount(0)
        expect(problems.csp, 'CSP violations').toEqual([])
        expect(problems.pageErrors, 'uncaught errors').toEqual([])
      })
    }

    test(`nested pages show one breadcrumb@${size.width}`, async ({ page, baseURL }) => {
      const phone = size.width < 760
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      const milestone = routes.find((r) => r.name === 'stream-milestone-issues')!
      await page.setViewportSize(size)
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      // The plan page needs the plans feature; its plan has no fixture,
      // the breadcrumb comes from the route alone.
      await mockAPI(page, { ...milestone, features: [...features.features, { name: 'plans' }] }, problems)
      await page.route('**/api/v1/features', (r) => r.fulfill({ status: 200, json: { features: [...features.features, { name: 'plans' }] } }))
      const crumb = page.getByRole('navigation', { name: 'breadcrumb' })

      await page.goto(milestone.path)
      await milestone.ready(page)
      await expect(crumb).toHaveCount(1)
      // The milestone states its status once, as the header's eyebrow
      // (decision 4, D627-P2): no badge row on the Issues tab repeats it.
      await expect(page.locator('main [data-stream-head] [data-slot=headline]')).toHaveText('Autopilot paused')
      // The issue table's Paused column (paused time) is not a status.
      const statusText = page.locator('main').getByText(/^(autopilot )?paused$/i).and(page.locator(':not([role=columnheader])'))
      await expect(statusText).toHaveCount(1)
      await expect(page.locator('main [data-milestone-summary]')).toBeVisible()
      await expect(page.locator('main [data-milestone-summary]')).not.toContainText(/paused/i)
      // It links to the project; on a phone that middle crumb is hidden and
      // the trail is Overview › milestone, on one line.
      const projectLink = crumb.locator('a[href="/projects/team-a/shop"]')
      await expect(projectLink).toHaveText('shop')
      if (phone) await expect(projectLink).toBeHidden()
      else await expect(projectLink).toBeVisible()
      await expect(crumb.getByRole('link', { name: 'Overview' })).toBeVisible()
      await expect(crumb.locator('[aria-current=page]')).toHaveCount(1)
      await expect(crumb.locator('[aria-current=page]')).toBeVisible()
      if (phone) expect((await crumb.boundingBox())!.height, 'one line').toBeLessThan(32)

      const task = routes.find((r) => r.name === 'task')!
      await page.goto(task.path)
      await task.ready(page)
      await expect(crumb).toHaveCount(1)
      await expect(crumb.getByRole('link', { name: 'Overview' })).toHaveAttribute('href', '/')

      await page.goto('/projects/team-a/shop/plans/plan-guest')
      await expect(crumb).toHaveCount(1)
      await expect(crumb.locator('a[href="/projects/team-a/shop?tab=plans"]')).toHaveText('Plans')
      await expect(crumb.locator('[aria-current=page]')).toHaveText('plan-guest')
      expect(problems.csp, 'CSP violations').toEqual([])
    })
  }
})

// freshSignInMarker: an automatic sign-in was tried a moment ago
// (src/signInAgain.ts), so a 401 shows the sign-in page.
async function freshSignInMarker(page: Page): Promise<void> {
  await page.addInitScript(() => sessionStorage.setItem('desk-sign-in-again', String(Date.now())))
}

// A 401 signs in again by itself, once, back to the same route; a recent
// attempt or a failed login shows the sign-in page instead.
test.describe('sign in again', () => {
  const path = '/projects/team-a/shop?view=issues'

  // open loads the page with /me answering 401 and a stand-in for the
  // provider at /oauth2/login; logins counts the visits there.
  async function open(page: Page, baseURL: string | undefined, to: string) {
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    const seen = { logins: 0 }
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, { name: 'sign-in-again', path: to, ready: async () => {} }, problems)
    await page.route('**/api/v1/me', (r) => r.fulfill({ status: 401, json: { error: 'login required' } }))
    await page.route(
      (u) => u.pathname === '/oauth2/login',
      (r) => {
        seen.logins++
        return r.fulfill({ contentType: 'text/html', body: '<p>The provider</p>' })
      },
    )
    await page.goto(to)
    return { problems, seen }
  }

  test('a 401 goes to the login with the current route@1280', journeyAt(1280), async ({ page, baseURL }) => {
    const { problems, seen } = await open(page, baseURL, path)
    await page.waitForURL((u) => u.pathname === '/oauth2/login')
    expect(new URL(page.url()).searchParams.get('return')).toBe(path)
    await expect(page.getByText('The provider')).toBeVisible()
    await page.waitForLoadState('networkidle')
    expect(seen.logins, 'one automatic sign-in').toBe(1)
    expect(problems.pageErrors).toEqual([])
  })

  test('a second 401 within 60s shows the sign-in page@1280', async ({ page, baseURL }) => {
    await freshSignInMarker(page)
    const { problems, seen } = await open(page, baseURL, path)
    await expect(page.getByRole('link', { name: 'Sign in with SSO' })).toBeVisible()
    expect(new URL(page.url()).pathname).toBe('/projects/team-a/shop')
    expect(seen.logins).toBe(0)
    expect(problems.pageErrors).toEqual([])
  })

  test('a failed login shows its error, no automatic sign-in@1280', async ({ page, baseURL }) => {
    const { problems, seen } = await open(page, baseURL, '/?login_error=refused')
    await expect(page.getByText('The identity provider refused the login.')).toBeVisible()
    await expect(page.getByRole('link', { name: 'Sign in with SSO' })).toBeVisible()
    expect(new URL(page.url()).pathname).toBe('/')
    expect(seen.logins).toBe(0)
    expect(problems.pageErrors).toEqual([])
  })

  // Unsent text survives the automatic sign-in (src/signInDraft.ts): the
  // event stream waits until the login expires and then answers 401, the
  // provider's stand-in sends the browser straight back to the route.
  for (const c of [
    { route: 'stream-milestone-pilot', composer: '.composer.chat', text: 'Half a thought for the pilot' },
  ]) {
    test(`unsent text in ${c.composer} survives the sign-in@1280`, journeyAt(1280), async ({ page, baseURL }) => {
      const route = [...routes, pilotRoute].find((r) => r.name === c.route)!
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      const seen = { logins: 0, back: '' }
      let phase: 'signed-in' | 'expired' | 'back' = 'signed-in'
      let expire!: () => void
      const expired = new Promise<void>((resolve) => (expire = resolve))
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, route, problems)
      await page.route('**/api/v1/**', async (r) => {
        if (phase === 'signed-in' && new URL(r.request().url()).pathname === '/api/v1/events') await expired
        if (phase === 'expired') return r.fulfill({ status: 401, json: { error: 'login required' } })
        return r.fallback()
      })
      await page.route(
        (u) => u.pathname === '/oauth2/login',
        (r) => {
          seen.logins++
          seen.back = new URL(r.request().url()).searchParams.get('return') ?? ''
          phase = 'back'
          return r.fulfill({ status: 302, headers: { location: seen.back } })
        },
      )
      await page.goto(route.path)
      await route.ready(page)

      const text = page.locator(c.composer).locator('textarea')
      await expect(text).toBeEnabled()
      await text.fill(c.text)
      phase = 'expired'
      expire()

      await expect.poll(() => seen.logins, 'one automatic sign-in').toBe(1)
      expect(seen.back).toBe(route.path)
      await page.waitForURL((u) => u.pathname + u.search === route.path)
      await route.ready(page)
      await expect(text).toHaveValue(c.text)
      const kept = await page.evaluate(() => Object.keys(sessionStorage).filter((k) => k.startsWith('desk-sign-in-draft:')))
      expect(kept, 'the kept copy is gone').toEqual([])
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }
})

// The old redirects are gone: their paths are Not found.
for (const path of ['/everything', '/projects/acme/shop/board', '/projects/acme/shop/milestones/3/detail']) {
  test(`old path ${path} renders Not found`, async ({ page, baseURL }) => {
    const origin = new URL(baseURL ?? '').origin
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await watch(page, origin, problems)
    await mockAPI(page, { name: 'not-found', path, ready: async () => {} }, problems)
    await page.goto(path)
    await expect(page.getByRole('heading', { name: 'Not found' })).toBeVisible()
  })
}

// The theme in the account menu at the bottom of the rail
// (src/colorScheme.ts, accountMenu.ts): Auto follows the system live, Light
// and Dark hold over a reload and ignore the system, Auto follows it again;
// the checked item is the stored choice. Only .dark on <html> changes, so
// the CSP is the same.
test('theme: auto follows the system, a choice holds over a reload@1280', async ({ page, baseURL }) => {
  const route = routes.find((r) => r.name === 'overview')!
  const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
  await page.setViewportSize({ width: 1280, height: 800 })
  await page.emulateMedia({ colorScheme: 'light' })
  await page.clock.setFixedTime(now)
  await watch(page, new URL(baseURL ?? '').origin, problems)
  await mockAPI(page, route, problems)
  await page.goto(route.path)
  await route.ready(page)

  const html = page.locator('html')
  const bodyBackground = () => page.evaluate(() => getComputedStyle(document.body).backgroundColor)
  const stored = () => page.evaluate(() => localStorage.getItem('desk.theme'))
  const tab = (name: 'Light' | 'Dark' | 'Auto') => themeChoice(page, name)
  const csp = async () => problems.csp.push(...(await page.evaluate(() => (window as unknown as { __cspViolations: string[] }).__cspViolations)))

  // A fresh browser: Auto, following the system live.
  expect(await stored()).toBeNull()
  await expect(await tab('Auto')).toHaveAttribute('aria-checked', 'true')
  await expect(await tab('Dark')).toHaveAttribute('aria-checked', 'false')
  await expect(html).not.toHaveClass(/\bdark\b/)
  expect(await bodyBackground(), '--bg light').toBe('rgb(246, 246, 248)')
  await page.emulateMedia({ colorScheme: 'dark' })
  await expect(html).toHaveClass(/\bdark\b/)
  expect(await bodyBackground(), '--bg dark').toBe('rgb(19, 17, 25)')
  await page.emulateMedia({ colorScheme: 'light' })
  await expect(html).not.toHaveClass(/\bdark\b/)

  // The menu fits the viewport, labels uncut.
  const fit = await (await openAccountMenu(page)).evaluate((e) => {
    const r = e.getBoundingClientRect()
    const cut = [...e.querySelectorAll<HTMLElement>('[role=menuitemcheckbox] span')].filter((s) => s.scrollWidth > s.clientWidth).length
    return { inside: r.left >= 0 && r.top >= 0 && r.right <= innerWidth && r.bottom <= innerHeight, cut }
  })
  expect(fit).toEqual({ inside: true, cut: 0 })

  // Dark holds over a reload and ignores a light system; the menu stays
  // open with Dark checked.
  await (await tab('Dark')).click()
  await expect(html).toHaveClass(/\bdark\b/)
  await expect(await tab('Dark')).toHaveAttribute('aria-checked', 'true')
  await expect(await tab('Auto')).toHaveAttribute('aria-checked', 'false')
  expect(await stored()).toBe('dark')
  await csp()
  await page.reload()
  await route.ready(page)
  await expect(html).toHaveClass(/\bdark\b/)
  await expect(await tab('Dark')).toHaveAttribute('aria-checked', 'true')
  await page.emulateMedia({ colorScheme: 'dark' })
  await page.emulateMedia({ colorScheme: 'light' })
  await expect(html).toHaveClass(/\bdark\b/)

  // Light holds against a dark system.
  await page.emulateMedia({ colorScheme: 'dark' })
  await (await tab('Light')).click()
  await expect(html).not.toHaveClass(/\bdark\b/)
  await csp()
  await page.reload()
  await route.ready(page)
  await expect(html).not.toHaveClass(/\bdark\b/)
  expect(await bodyBackground(), '--bg light under a dark system').toBe('rgb(246, 246, 248)')

  // Auto follows the system again, at once.
  await (await tab('Auto')).click()
  await expect(html).toHaveClass(/\bdark\b/)
  expect(await stored()).toBe('auto')
  await page.emulateMedia({ colorScheme: 'light' })
  await expect(html).not.toHaveClass(/\bdark\b/)

  await csp()
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
})

// On a phone the account button is at the bottom of the rail sheet: its
// menu opens above the sheet, fits the screen, its items are 44 px high,
// and a choice there holds over a reload.
test('theme in the rail sheet@375', async ({ page, baseURL }, testInfo) => {
  const route = routes.find((r) => r.name === 'overview')!
  const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
  await page.setViewportSize({ width: 375, height: 812 })
  await page.emulateMedia({ colorScheme: 'light' })
  await page.clock.setFixedTime(now)
  await watch(page, new URL(baseURL ?? '').origin, problems)
  await mockAPI(page, route, problems)
  await page.goto(route.path)
  await route.ready(page)

  await page.getByRole('navigation', { name: 'Sections' }).getByRole('button', { name: 'Projects' }).click()
  const sheet = page.getByRole('dialog')
  await expect(sheet).toBeVisible()
  await sheet.evaluate((e) => Promise.all(e.getAnimations().map((a) => a.finished)))
  await sheet.locator('[data-account-button]').scrollIntoViewIfNeeded()
  const menu = await openAccountMenu(page)
  const fit = await menu.evaluate((e) => {
    const r = e.getBoundingClientRect()
    const items = [...e.querySelectorAll<HTMLElement>('[role=menuitemcheckbox], [role=menuitem]')]
    return {
      inside: r.left >= 0 && r.right <= innerWidth && r.top >= 0 && r.bottom <= innerHeight,
      low: items.filter((t) => t.getBoundingClientRect().height < 44).length,
      cut: [...e.querySelectorAll<HTMLElement>('[role=menuitemcheckbox] span')].filter((s) => s.scrollWidth > s.clientWidth).length,
    }
  })
  expect(fit).toEqual({ inside: true, low: 0, cut: 0 })
  const shot = join(testInfo.project.outputDir, '..', 'screenshots', 'account-menu-sheet@375.png')
  await page.screenshot({ path: shot })
  await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })

  await menu.getByRole('menuitemcheckbox', { name: 'Dark' }).click()
  await expect(page.locator('html')).toHaveClass(/\bdark\b/)
  await page.reload()
  await route.ready(page)
  await expect(page.locator('html')).toHaveClass(/\bdark\b/)

  problems.csp.push(...(await page.evaluate(() => (window as unknown as { __cspViolations: string[] }).__cspViolations)))
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
})

// recordAnnouncements keeps every text the announcer's live regions
// (src/ui/useAnnounce.ts) show, as "polite: …" or "assertive: …", in
// window.__said; said reads them.
async function recordAnnouncements(page: Page): Promise<void> {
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

const said = (page: Page) => page.evaluate(() => [...(window as unknown as { __said: string[] }).__said])

// The event stream ends at the session's expiry and reconnects at once
// (src/live.ts): a reconnect within 5s keeps Live, a longer outage shows
// Offline and announces it once, assertively. A scripted EventSource stands in for the server's stream: the
// first opens and ends, the second opens and stays (or never opens).
for (const reopens of [true, false]) {
  test(`event stream ${reopens ? 'reopens quietly' : 'down shows Offline'}@1280`, async ({ page, baseURL }) => {
    const route = routes.find((r) => r.name === 'overview')!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width: 1280, height: 800 })
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    await recordAnnouncements(page)
    await page.addInitScript((reopens) => {
      const w = window as unknown as { __streams: number; EventSource: unknown }
      w.__streams = 0
      class FakeEventSource extends EventTarget {
        static CONNECTING = 0
        static OPEN = 1
        static CLOSED = 2
        readyState = 0
        constructor() {
          super()
          const n = ++w.__streams
          if (n > 1 && !reopens) return
          setTimeout(() => {
            this.readyState = 1
            this.dispatchEvent(new Event('open'))
          }, 50)
          // The server closes with a retry hint: the browser would retry.
          if (n === 1)
            setTimeout(() => {
              this.readyState = 0
              this.dispatchEvent(new Event('error'))
            }, 1000)
        }
        close() {
          this.readyState = 2
        }
      }
      w.EventSource = FakeEventSource
    }, reopens)
    await page.goto(route.path)
    await route.ready(page)

    const indicator = page.locator('[data-account-button]:visible')
    await expect(indicator).toHaveAttribute('data-live', 'Live')
    await expect.poll(() => page.evaluate(() => (window as unknown as { __streams: number }).__streams)).toBe(2)
    if (reopens) {
      for (let i = 0; i < 28; i++) {
        expect(await indicator.getAttribute('data-live'), `Live after ${i * 250}ms`).toBe('Live')
        await page.waitForTimeout(250)
      }
    } else {
      await page.waitForTimeout(3500)
      await expect(indicator).toHaveAttribute('data-live', 'Live')
      await expect(indicator).toHaveAttribute('data-live', 'Offline', { timeout: 5000 })
      await expect.poll(() => said(page)).toEqual(['assertive: Offline'])
      await page.waitForTimeout(1000)
    }
    expect(await said(page), 'announcements').toEqual(reopens ? [] : ['assertive: Offline'])
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })
}

// DataList (src/ui/DataList.vue): on a phone each run row shows its labels,
// from the tablet width up they are hidden and the headers show instead.
for (const { width, height, labels } of [
  { width: 375, height: 812, labels: true },
  { width: 1280, height: 800, labels: false },
]) {
  test(`research-runs DataList labels ${labels ? 'visible' : 'hidden'}@${width}`, async ({ page, baseURL }) => {
    const route = routes.find((r) => r.name === 'research-runs')!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width, height })
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    await page.goto(route.path)
    await route.ready(page)

    const row = page.locator('main tbody tr').first()
    const rowLabels = row.locator('[data-label]')
    await expect(rowLabels).toHaveText(['Started', 'Duration', 'Status', 'Agent', 'Choice', 'Cost', 'Error'])
    for (const l of await rowLabels.all()) {
      if (labels) await expect(l).toBeVisible()
      else await expect(l).toBeHidden()
    }
    if (labels) await expect(page.locator('main thead')).toBeHidden()
    else await expect(page.locator('main thead')).toBeVisible()
  })
}

// RouteTabs (src/ui/RouteTabs.vue): on a phone the milestone's tabs
// (Issues · Timeline · Cockpit with its badge · Decisions · Metrics · Retrospective) are still a
// little wider than the screen. They scroll inside the strip's list, the
// page does not, and the tab of ?tab=retrospective, the last one, is
// scrolled into view on load, inside the list's visible box.
test('stream-milestone RouteTabs scroll inside the strip@375', async ({ page, baseURL }, testInfo) => {
  const route = routes.find((r) => r.name === 'stream-milestone-retrospective')!
  const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
  await page.setViewportSize({ width: 375, height: 812 })
  await page.clock.setFixedTime(now)
  await watch(page, new URL(baseURL ?? '').origin, problems)
  await mockAPI(page, route, problems)
  await page.goto(route.path)
  await route.ready(page)

  const strip = page.locator('main').getByRole('navigation', { name: 'View' })
  const active = strip.getByRole('link', { name: 'Retrospective' })
  await expect(active).toHaveAttribute('aria-current', 'page')
  await expect(active).toBeInViewport({ ratio: 1 })
  expect(
    await active.evaluate((a) => {
      const list = a.closest('[data-slot="list"]')!.getBoundingClientRect()
      const tab = a.getBoundingClientRect()
      return tab.left >= list.left - 0.5 && tab.right <= list.right + 0.5
    }),
    'the active tab is inside the list it scrolls in',
  ).toBe(true)

  const shot = join(testInfo.project.outputDir, '..', 'screenshots', 'route-tabs@375.png')
  await page.screenshot({ path: shot })
  await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })

  const widths = await strip.evaluate((nav) => {
    const list = nav.querySelector<HTMLElement>('[data-slot="list"]')!
    const doc = document.scrollingElement ?? document.documentElement
    const main = document.querySelector('main')!
    return {
      strip: list.scrollWidth > list.clientWidth,
      page: doc.scrollWidth - doc.clientWidth,
      pane: main.scrollWidth - main.clientWidth,
      wider: document.documentElement.scrollWidth > innerWidth,
    }
  })
  expect(widths, 'the strip scrolls, the page and the content pane do not').toEqual({ strip: true, page: 0, pane: 0, wider: false })
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
})

// RouteTabs mark the shown tab (D669-P1): every tab links to the same path
// and only ?tab= differs, so the router's match would mark all of them. The
// active tab alone has aria-current="page", and a tab row never sits inside
// another one.
for (const { name, label, current } of [
  { name: 'stream-project-cockpit', label: 'View', current: 'Cockpit' },
  { name: 'task', label: 'Task', current: 'Overview' },
]) {
  test(`${name} RouteTabs mark one tab current@1280`, async ({ page, baseURL }) => {
    const route = routes.find((r) => r.name === name)!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width: 1280, height: 900 })
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    await page.goto(route.path)
    await route.ready(page)

    const strip = page.locator('main').getByRole('navigation', { name: label })
    await expect(strip.getByRole('link').nth(1)).toBeVisible()
    await expect(strip.locator('[aria-current]')).toHaveCount(1)
    await expect(strip.locator('a[aria-current="page"]')).toHaveText(new RegExp(`^${current}`))
    const marks = await strip.getByRole('link').evaluateAll((as) => as.map((a) => a.getAttribute('aria-current')))
    expect(marks.filter((m) => m === 'page'), 'one current tab').toHaveLength(1)
    expect(marks.filter((m) => m !== null && m !== 'page'), 'the others carry no aria-current').toEqual([])

    const nested = await page.locator('main').evaluate((main) =>
      [...main.querySelectorAll('nav[aria-label="View"], nav[aria-label="Task"]')]
        .filter((n) => n.parentElement?.closest('nav') || n.querySelector('nav'))
        .map((n) => n.getAttribute('aria-label')),
    )
    expect(nested, 'no tab row inside another').toEqual([])
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })
}

// Project tabs (R15 of "Desk: the Cockpit", D1 of "Desk: Milestones and
// Issues first"): a project opens on Milestones, where the queue is, the
// Cockpit is its second tab, and an old ?tab=stream link opens the Cockpit
// on a project and on the dashboard (R16), whose tabs are Projects ·
// Timeline · Cockpit (R5).
test.describe('Cockpit, Milestones and Timeline tabs', () => {
  async function open(page: Page, baseURL: string | undefined, path: string): Promise<Problems> {
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width: 1280, height: 900 })
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, { name: 'tabs', path, ready: async () => {} }, problems)
    await page.goto(path)
    return problems
  }

  test('a project opens on Milestones with the queue, the Cockpit is the second tab@1280', async ({ page, baseURL }) => {
    const problems = await open(page, baseURL, '/projects/team-a/shop')
    await projectMilestonesReady(page)
    const tabs = page.locator('main').getByRole('navigation', { name: 'View' }).getByRole('link')
    await expect(tabs).toHaveText(['Milestones', 'History', 'Cockpit', 'Decisions', 'Metrics'])
    await expect(tabs.nth(0)).toHaveAttribute('aria-current', 'page')
    const views = page.locator('main [data-milestones-view-switch]').getByRole('tab')
    await expect(views).toHaveText(['Queue', 'Issues'])
    await expect(views.nth(0)).toHaveAttribute('aria-selected', 'true')
    // One In progress table holds the queue (D8): numbered queued rows, then
    // the open milestone without a queue place; no separate queue section.
    const table = page.locator('main section[aria-labelledby="project-queue"]')
    await expect(table.getByRole('heading', { name: 'In progress' })).toBeVisible()
    await expect(table.locator('ul[aria-label="Queue"] [data-queue-number]')).toHaveText(['1', '2', '3'])
    await expect(table.locator('ul[aria-label="Not queued"] li')).toHaveCount(1)
    await expect(page.locator('main').getByRole('heading', { name: 'In progress' })).toHaveCount(1)
    await expect(page.locator('main').getByRole('heading', { name: 'Queue', exact: true })).toHaveCount(0)
    await expect(page.locator('main ul[aria-label="In progress"]')).toHaveCount(0)
    // Finishing is on History now (D7).
    await expect(page.locator('main section[aria-labelledby="project-finishing"]')).toHaveCount(0)
    await expect(page.locator('main [data-cockpit]')).toHaveCount(0)
    await tabs.nth(2).click()
    await expect(page).toHaveURL(/\/projects\/team-a\/shop\?tab=cockpit$/)
    await projectCockpitReady(page)
    await expect(page.getByRole('searchbox', { name: 'Search the Cockpit' })).toBeVisible()
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  test('/projects/team-a/shop?tab=stream opens the Cockpit@1280', async ({ page, baseURL }) => {
    const problems = await open(page, baseURL, '/projects/team-a/shop?tab=stream')
    await expect(page).toHaveURL(/\/projects\/team-a\/shop\?tab=cockpit$/)
    const strip = page.locator('main').getByRole('navigation', { name: 'View' })
    await expect(strip.locator('a[aria-current="page"]')).toHaveText(/^Cockpit/)
    await expect(page.locator('main [data-cockpit]')).toBeVisible()
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  test('/?tab=stream opens the Cockpit@1280', async ({ page, baseURL }) => {
    const problems = await open(page, baseURL, '/?tab=stream')
    await expect(page).toHaveURL(/:\d+\/\?tab=cockpit$/)
    const strip = page.locator('main').getByRole('navigation', { name: 'View' })
    await expect(strip.locator('a[aria-current="page"]')).toHaveText(/^Cockpit/)
    await expect(page.locator('main [data-cockpit]')).toBeVisible()
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  test('the dashboard tabs read Projects · Timeline · Cockpit@1280', async ({ page, baseURL }) => {
    const problems = await open(page, baseURL, '/')
    const tabs = page.locator('main').getByRole('navigation', { name: 'View' }).getByRole('link')
    await expect(tabs).toHaveText(['Projects', 'Timeline', 'Cockpit'])
    await expect(tabs.nth(0)).toHaveAttribute('aria-current', 'page')
    await expect(page.locator('main [data-project-cards]')).toBeVisible()
    await tabs.nth(1).click()
    await expect(page).toHaveURL(/\/\?tab=timeline$/)
    await expect(page.locator('main [data-overview-timeline]')).toBeVisible()
    await expect(page.locator('main [data-cockpit], main [data-project-cards]')).toHaveCount(0)
    await tabs.nth(2).click()
    await expect(page).toHaveURL(/\/\?tab=cockpit$/)
    await expect(page.locator('main [data-cockpit]')).toBeVisible()
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })
})

// The project header (Stream.vue, docs/contributing/web-ui.md "Stream
// header"): the page header and the tab row only, the tabs below the title.
// The Cockpit tab's toolbar (decision 3) sits in the tab's content: Expand
// all left, the search right; on a phone the search is 16 px and takes a
// full-width row below the switch.
for (const { width, height, phone } of [
  { width: 375, height: 812, phone: true },
  { width: 1280, height: 900, phone: false },
]) {
  test(`stream-project header rows@${width}`, async ({ page, baseURL }) => {
    const route = routes.find((r) => r.name === 'stream-project-cockpit')!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width, height })
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    await page.goto(route.path)
    await route.ready(page)

    const head = page.locator('[data-stream-head]')
    const title = (await head.locator('h1[data-slot=title]').boundingBox())!
    const tabs = (await head.locator('nav[aria-label="View"]').boundingBox())!
    // The tab strip follows the page header (decision 4); no search or
    // toolbar in the header block.
    expect(tabs.y, 'the tabs sit below the title').toBeGreaterThanOrEqual(title.y + title.height)
    await expect(head.locator('[role="search"], [data-tab-toolbar]')).toHaveCount(0)
    // The header pattern (Decision 4): one <h1> in UPageHeader, the cost as
    // its meta line, ⋯ for the links out and no Metrics button; the page's
    // alerts are in the tab panels, below the tabs.
    await expect(head.locator('h1')).toHaveCount(1)
    await expect(head.locator('[data-slot=root] h1[data-slot=title]')).toHaveText('shop')
    await expect(head.locator('[data-slot=description] [data-header-cost]')).toBeVisible()
    await expect(head.locator('[data-slot=links] [data-more-actions]')).toBeVisible()
    await expect(head.locator('[data-project-metrics]')).toHaveCount(0)

    const bar = page.locator('main [data-tab-toolbar]')
    await expect(bar).toHaveCount(1)
    const input = bar.locator('[role="search"] input[type="search"]')
    await expect(input).toBeVisible()
    // The pinned cards above load their threads after ready: wait for the
    // page to settle, then measure the toolbar's parts at one moment.
    await page.waitForLoadState('networkidle')
    const { row, filter, search } = await bar.evaluate((b) => {
      const box = (e: Element) => {
        const r = e.getBoundingClientRect()
        return { x: r.x, y: r.y, width: r.width, height: r.height }
      }
      return {
        row: box(b),
        filter: box(b.querySelector('[data-cockpit-expand]')!),
        search: box(b.querySelector('[role="search"] input[type="search"]')!),
      }
    })
    // The tab row's box at the same moment as the toolbar's.
    const tabsNow = await head.locator('nav[aria-label="View"]').evaluate((e) => {
      const r = e.getBoundingClientRect()
      return { y: r.y, height: r.height }
    })
    expect(row.y, 'the toolbar sits below the tabs').toBeGreaterThanOrEqual(tabsNow.y + tabsNow.height)
    if (phone) {
      expect(search.y, 'the search sits below the switch').toBeGreaterThanOrEqual(filter.y + filter.height)
      expect(search.width, 'the search takes the full row').toBeGreaterThan(row.width - 2)
      expect(await input.evaluate((i) => getComputedStyle(i).fontSize)).toBe('16px')
    } else {
      const mid = (b: { y: number; height: number }) => b.y + b.height / 2
      expect(Math.abs(mid(search) - mid(filter)), 'the search sits beside the switch').toBeLessThan(8)
      expect(search.x + search.width, 'the search is on the right').toBeGreaterThan(row.x + row.width - 8)
    }
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  // Every pill switch sits in a toolbar inside its tab's content (decision
  // 3): not in the header block, without sideways overflow, holding the
  // switch, and the page does not scroll sideways.
  for (const [name, pills] of [
    ['stream-project-cockpit', '[data-cockpit-expand]'],
    ['stream-project-board', '[data-milestones-view-switch]'],
    ['stream-project-metrics', '[data-spend-unit]'],
    ['task-logs', '[aria-label="Container"]'],
    ['inbox', '[data-inbox-view]'],
  ] as const) {
    test(`${name} tab toolbar@${width}`, async ({ page, baseURL }) => {
      const route = routes.find((r) => r.name === name)!
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize({ width, height })
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, route, problems)
      await page.goto(route.path)
      await route.ready(page)

      const bar = page.locator('main [data-tab-toolbar]')
      await expect(bar).toHaveCount(1)
      await expect(bar.locator(pills)).toHaveCount(1)
      await expect(page.locator('[data-stream-head] [data-tab-toolbar], [data-stream-head] [role="tablist"]')).toHaveCount(0)
      const fits = await bar.evaluate((b) => ({ scroll: b.scrollWidth, client: b.clientWidth }))
      expect(fits.scroll, 'the toolbar does not overflow').toBeLessThanOrEqual(fits.client)
      const sideways = await page.evaluate(() => {
        const doc = document.scrollingElement ?? document.documentElement
        return doc.scrollWidth - doc.clientWidth
      })
      expect(sideways, 'the page does not scroll sideways').toBe(0)
      const nav = page.locator('main nav[aria-label="View"], main nav[aria-label="Task"]')
      if (await nav.count()) {
        const tabs = (await nav.first().boundingBox())!
        const row = (await bar.boundingBox())!
        expect(row.y, 'the toolbar sits below the tab row').toBeGreaterThanOrEqual(tabs.y + tabs.height)
      }
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }
}

// The project page's Finishing section (ProjectFinishing.vue, R7), on the
// History tab (D4, D11 of "Desk: a project's Milestones tab"): a done
// milestone with what holds it, the open issue linking to GitLab and the
// follow-ups as plain text, above the done milestones and inside the pane.
test('stream-project finishing holds@375', async ({ page, baseURL }, testInfo) => {
  const route = routes.find((r) => r.name === 'stream-project-history')!
  const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
  await page.setViewportSize({ width: 375, height: 812 })
  await page.clock.setFixedTime(now)
  await watch(page, new URL(baseURL ?? '').origin, problems)
  await mockAPI(page, route, problems)
  await page.goto(route.path)
  await route.ready(page)

  const section = page.locator('section[aria-labelledby="project-finishing"]')
  await expect(section.getByRole('heading', { name: 'Finishing' })).toBeVisible()
  await expect(section.getByRole('link', { name: /Open: #42 Search results flicker/ })).toHaveAttribute('href', 'https://gitlab.example.com/team-a/shop/-/issues/42')
  // Follow-ups are a hold, not a link (R10): the Retrospective tab lists them.
  await expect(section.getByText('Follow-ups to settle')).toBeVisible()
  await expect(section.getByRole('link', { name: 'Follow-ups to settle' })).toHaveCount(0)
  await expect(section.getByRole('link', { name: 'team-a/payments-sdk!44' })).toHaveAttribute('href', 'https://gitlab.example.com/team-a/payments-sdk/-/merge_requests/44')
  await expect(section.getByRole('button', { name: /Close issue/ }).first()).toBeVisible()
  const done = page.locator('main').getByRole('heading', { name: 'Done', exact: true })
  await expect(done).toBeVisible()
  await expect(page.locator('main').getByRole('heading', { name: 'Recently done' })).toHaveCount(0)
  await expect(page.locator('main').getByRole('button', { name: 'Show all' })).toHaveCount(0)
  const s = (await section.boundingBox())!
  expect((await done.boundingBox())!.y, 'Finishing sits above the done list').toBeGreaterThan(s.y + s.height - 1)
  await expect(page.locator('main [data-queue-entry]')).toHaveCount(0)
  expect(await section.evaluate((s) => s.scrollWidth <= s.clientWidth), 'no sideways scroll').toBe(true)
  await section.screenshot({ path: join(testInfo.project.outputDir, '..', 'screenshots', 'project-finishing@375.png') })
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
})

// The shell on a phone (App.vue, docs/contributing/design.md "Phones"): on a short page
// the mobile bar keeps its natural height instead of stretching with the
// grid's rows, on Not found and on an empty list.
for (const { name, empty } of [
  { name: 'not-found', empty: false },
  { name: 'researches', empty: true },
]) {
  test(`shell mobile bar keeps its height on ${empty ? 'an empty list' : name}@375`, async ({ page, baseURL }) => {
    const route = routes.find((r) => r.name === name)!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width: 375, height: 812 })
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    // Registered last, so it answers before the fixtures.
    if (empty) await page.route('**/api/v1/researches', (r) => r.fulfill({ status: 200, json: [] }))
    await page.goto(route.path)
    if (empty) await expect(page.locator('main').getByRole('heading', { name: 'No researches' })).toBeVisible()
    else await route.ready(page)

    const bar = page.locator('header.mobilebar')
    await expect(bar).toBeVisible()
    const box = (await bar.boundingBox())!
    expect(box.height, 'the bar is its natural height').toBeLessThan(70)
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })
}

// The task's Calls tab (TaskCalls.vue): a run opens its calls on tap (its
// 44 px target is in hitRoutes). On a phone each run and each call stacks as
// label and value pairs; from the tablet width up both are tables, the calls one
// scrolling inside its row. The page never scrolls sideways.
for (const { width, height } of widths) {
  test(`task-calls run opened@${width}`, async ({ page, baseURL }, testInfo) => {
    const route = routes.find((r) => r.name === 'task-calls')!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    const phone = width < 760
    await page.setViewportSize({ width, height })
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    await page.goto(route.path)
    await route.ready(page)

    const main = page.locator('main')
    const toggle = main.getByRole('button', { name: 'Run 2' })
    await expect(toggle).toHaveAttribute('aria-expanded', 'false')
    await toggle.click()
    await expect(toggle).toHaveAttribute('aria-expanded', 'true')
    await expect(main.getByText('claude-opus-5-5').first()).toBeVisible()
    await page.waitForLoadState('networkidle')

    const shot = join(testInfo.project.outputDir, '..', 'screenshots', `task-calls-open@${width}.png`)
    await page.screenshot({ path: shot, fullPage: true })
    await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })

    // Run rows carry the run's written lines (R16).
    const runRow = main.locator('table').first().locator(':scope > tbody > tr').first()
    await expect(runRow.locator(':scope > td > [data-label]')).toHaveText(['Run', 'First call', 'Calls', 'Tokens', 'Lines', 'Cost'])
    await expect(runRow).toContainText('+182/−24')

    const callLabels = main.locator('tbody tbody tr').first().locator('[data-label]')
    await expect(callLabels).toHaveText(['#', 'Time', 'Kind', 'Role', 'Engine / model', 'Resumed', 'Lines', 'In', 'Out', 'Cache read', 'Cache write', 'Duration', 'Cost'])
    if (phone) await expect(callLabels.first()).toBeVisible()
    else await expect(callLabels.first()).toBeHidden()

    const overflow = await page.evaluate(() => {
      const doc = document.scrollingElement ?? document.documentElement
      const pane = document.querySelector('main')!
      return { page: doc.scrollWidth - doc.clientWidth, pane: pane.scrollWidth - pane.clientWidth }
    })
    expect(overflow, 'sideways scroll in px of the page and of the content pane').toEqual({ page: 0, pane: 0 })

    await toggle.click()
    await expect(main.getByText('claude-opus-5-5').first()).toBeHidden()
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })
}

// iOS zooms on focus into a control under 16 px (style.css, the phone rule
// in the base layer): on a phone every visible input of the milestone
// Cockpit, the pilot composer's among them, and the stream search are 16 px; on a desktop
// the composer keeps its own size.
for (const { width, height, phone } of [
  { width: 375, height: 812, phone: true },
  { width: 1280, height: 800, phone: false },
]) {
  test(`inputs ${phone ? 'at 16 px' : 'keep their size'}@${width}`, async ({ page, baseURL }) => {
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width, height })
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    const fontSize = (l: ReturnType<Page['locator']>) => l.evaluate((e) => parseFloat(getComputedStyle(e).fontSize))

    const cockpit = pilotRoute
    await mockAPI(page, cockpit, problems)
    await page.goto(cockpit.path)
    await cockpit.ready(page)
    const composer = page.getByPlaceholder('Message the pilot…')
    await expect(composer).toBeVisible()
    if (phone) {
      expect(await fontSize(composer), 'task composer').toBeGreaterThanOrEqual(16)
      const sizes = await page.locator('main').evaluate((main) =>
        [...main.querySelectorAll<HTMLElement>('input, select, textarea')]
          .filter((e) => e.offsetParent !== null && !['checkbox', 'radio'].includes((e as HTMLInputElement).type))
          .map((e) => `${e.tagName.toLowerCase()} ${e.getAttribute('aria-label') ?? e.getAttribute('placeholder') ?? ''}: ${getComputedStyle(e).fontSize}`),
      )
      expect(sizes.length, 'inputs on the Cockpit').toBeGreaterThan(0)
      expect(sizes.filter((s) => parseFloat(s.slice(s.lastIndexOf(':') + 1)) < 16), 'inputs under 16 px').toEqual([])
    } else {
      expect(await fontSize(composer), 'task composer on a desktop').toBeLessThan(16)
    }

    const stream = routes.find((r) => r.name === 'stream-project-cockpit')!
    await page.goto(stream.path)
    await stream.ready(page)
    const search = page.getByRole('searchbox', { name: 'Search the Cockpit' })
    await expect(search).toBeVisible()
    if (phone) expect(await fontSize(search), 'Cockpit search').toBeGreaterThanOrEqual(16)
    else expect(await fontSize(search), 'Cockpit search on a desktop').toBeLessThan(16)

    problems.csp.push(...(await page.evaluate(() => (window as unknown as { __cspViolations: string[] }).__cspViolations)))
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })
}

// Truncated (src/ui/Truncated.vue): on a phone the long branch name of the
// task page's Overview is clamped, a tap opens it in place and a second tap closes it.
test.describe('touch', () => {
  test.use({ hasTouch: true })

  test('task Truncated branch fact opens on tap@375', async ({ page, baseURL }) => {
    const route = routes.find((r) => r.name === 'task')!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width: 375, height: 812 })
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    await page.goto(route.path)
    await route.ready(page)

    const branch = longBranch
    const value = page.locator('main [data-stat-tile]').filter({ hasText: 'Branch' }).getByRole('button')
    await expect(value).toHaveAttribute('aria-expanded', 'false')
    await expect(value).not.toHaveAttribute('title', /.+/)
    const before = (await value.boundingBox())!
    expect(await value.evaluate((e) => e.scrollWidth > e.clientWidth), 'clamped').toBe(true)

    await value.tap()
    await expect(value).toHaveAttribute('aria-expanded', 'true')
    await expect(value).toHaveText(branch)
    const after = (await value.boundingBox())!
    expect(after.height, 'taller once open').toBeGreaterThan(before.height)
    expect(await value.evaluate((e) => e.scrollWidth <= e.clientWidth), 'fully shown').toBe(true)

    await value.tap()
    await expect(value).toHaveAttribute('aria-expanded', 'false')
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })
})

// Hit areas on a phone (decision 13; style.css, the phone rule in the base
// layer): every visible button, button-styled link, role=button and input of
// these pages is at least 44 px high at 375 px. Not counted: what cannot be
// tapped (hidden from assistive technology, transparent, or a disabled
// checkbox of a markdown task list). A switch is measured by its row.
// Exceptions are listed in hitAllowlist; a switch never is.
const hitRoutes = ['overview', 'overview-dark', 'inbox', 'metrics', 'metrics-filtered', 'researches', 'research-new', 'task', 'task-logs', 'task-calls', 'stream-milestone-retrospective', 'stream-milestone-metrics', 'research', 'research-report', 'research-run']

// "<route> <element as reported>" → why it may stay under 44 px.
const hitAllowlist: Record<string, string> = {
  // The reported label is cut at 40 characters.
  // UCheckbox and URadioGroup render buttons with a role, reported by it.
  'stream-milestone-retrospective checkbox "Take leftover 1 into a follow-up milesto"':
    'a checkbox keeps its size; the label around it is the 44 px hit area (milestone retrospective e2e)',
  'research-new radio "quick (up to 20 min)"':
    'a radio keeps its size; its item is the 44 px hit area (research list and form e2e)',
  'research-new radio "deep (up to 2 h)"':
    'a radio keeps its size; its item is the 44 px hit area (research list and form e2e)',
}

for (const name of hitRoutes) {
  test(`${name} hit areas of at least 44 px@375`, async ({ page, baseURL }, testInfo) => {
    const route = routes.find((r) => r.name === name)!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width: 375, height: 812 })
    if (route.colorScheme) await page.emulateMedia({ colorScheme: route.colorScheme })
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    await page.goto(route.path)
    await route.ready(page)
    await page.waitForLoadState('networkidle')

    const found = await page.evaluate(() => {
      const small: string[] = []
      let counted = 0
      for (const e of document.querySelectorAll<HTMLElement>('button, [role=button], input')) {
        const input = e instanceof HTMLInputElement ? e : null
        if (input?.type === 'hidden') continue
        if (input && input.disabled && ['checkbox', 'radio'].includes(input.type)) continue
        if (e.closest('[aria-hidden="true"], [inert]')) continue
        const r = e.getBoundingClientRect()
        const style = getComputedStyle(e)
        if (r.width === 0 || r.height === 0 || style.visibility === 'hidden' || style.opacity === '0') continue
        counted++
        if (r.height >= 44) continue
        const classes = [...e.classList].map((c) => '.' + c).join('')
        const role = e.getAttribute('role')
        // A switch keeps its size: its row (USwitch's root, with the label
        // that flips it) is the hit area. No allowlist for switches.
        if (role === 'switch') {
          const row = e.closest<HTMLElement>("[data-slot='root']")
          const rowHeight = row?.getBoundingClientRect().height ?? 0
          if (rowHeight >= 44) continue
          const labelledBy = (e.getAttribute('aria-labelledby') ?? '').split(/\s+/).filter(Boolean).map((id) => document.getElementById(id)?.textContent ?? '').join(' ')
          const forLabel = e.id ? (document.querySelector(`label[for="${CSS.escape(e.id)}"]`)?.textContent ?? '') : ''
          const name = (labelledBy || forLabel || e.getAttribute('aria-label') || '').trim().replace(/\s+/g, ' ').slice(0, 40)
          small.push(`switch "${name}" row ${Math.round(rowHeight)}px`)
          continue
        }
        const boxed = role === 'checkbox' || role === 'radio'
        // A role checkbox or radio is named by its aria-label only, as its label sits beside it.
        const label = (boxed ? (e.getAttribute('aria-label') ?? '') : (e.getAttribute('aria-label') ?? e.getAttribute('placeholder') ?? e.textContent ?? '')).trim().replace(/\s+/g, ' ').slice(0, 40)
        const what = boxed ? role : `${e.tagName.toLowerCase()}${input ? `[${input.type}]` : ''}${classes}`
        small.push(`${what} "${label}" ${Math.round(r.height)}px`)
      }
      return { small, counted }
    })
    const shot = join(testInfo.project.outputDir, '..', 'screenshots', `hit-areas-${name}@375.png`)
    await page.screenshot({ path: shot, fullPage: true })
    await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })

    expect(found.counted, 'controls on the page').toBeGreaterThan(0)
    const unexplained = found.small.filter((s) => s.startsWith('switch ') || !(`${name} ${s.replace(/ \d+px$/, '')}` in hitAllowlist))
    expect(unexplained, 'controls under 44 px high (fix them, or add them to hitAllowlist with a reason)').toEqual([])
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })
}

// The Costs page (views/Metrics.vue, R7): the rail links to it, the filters
// come from the URL, and a changed filter replaces the query and refetches
// in the browser's time zone, without a reload.
test('costs filters live in the URL, no reload@1280', async ({ page, baseURL }) => {
  const route = routes.find((r) => r.name === 'metrics')!
  const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
  const requests: URLSearchParams[] = []
  page.on('request', (req) => {
    const u = new URL(req.url())
    if (u.pathname === '/api/v1/costs') requests.push(u.searchParams)
  })
  await page.setViewportSize(widths[2]!)
  await page.clock.setFixedTime(now)
  await watch(page, new URL(baseURL ?? '').origin, problems)
  await mockAPI(page, route, problems)
  await page.goto(route.path)
  await route.ready(page)
  await expect(page.locator('[data-rail-metrics]').first()).toHaveAttribute('aria-current', 'page')
  expect(Object.fromEntries(requests[0]!)).toMatchObject({ range: '30d', group: 'project', project: 'team-a/shop' })
  expect(requests[0]!.get('tz')).toBeTruthy()

  await page.evaluate(() => ((window as unknown as { kept: boolean }).kept = true))
  await page.locator('[data-filter=group]').click()
  await page.getByRole('option', { name: 'kind', exact: true }).click()
  await expect(page).toHaveURL(/\/metrics\?group=kind&project=team-a(%2F|\/)shop$/)
  await expect.poll(() => requests.at(-1)?.get('group')).toBe('kind')
  expect(await page.evaluate(() => (window as unknown as { kept?: boolean }).kept), 'no reload').toBe(true)
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
})

// The Metrics filters (decision 8, #630): below 760 px the grouping and the
// value filters sit in a sheet from the bottom behind "Filters (n)"; a pick
// replaces the query, and Back closes the sheet. From 760 px they are inline.
test('metrics filters in a sheet on a phone@375', async ({ page, baseURL }, testInfo) => {
  const route = routes.find((r) => r.name === 'metrics')!
  const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
  const requests: URLSearchParams[] = []
  page.on('request', (req) => {
    const u = new URL(req.url())
    if (u.pathname === '/api/v1/costs') requests.push(u.searchParams)
  })
  await page.setViewportSize({ width: 375, height: 812 })
  await page.clock.setFixedTime(now)
  await watch(page, new URL(baseURL ?? '').origin, problems)
  await mockAPI(page, route, problems)
  await page.goto('/metrics?range=30d')
  await route.ready(page)

  // The range stays beside the header actions; the value filters are hidden.
  await expect(page.locator('[data-filter=range]')).toBeVisible()
  for (const f of ['group', 'project', 'kind', 'engine']) await expect(page.locator(`[data-filter=${f}]`)).toHaveCount(0)
  const open = page.locator('[data-filters-open]')
  await expect(open).toHaveText('Filters')

  await open.click()
  const sheet = page.getByRole('dialog', { name: 'Filters' })
  await expect(sheet).toBeVisible()
  await sheet.evaluate((e) => Promise.all(e.getAnimations().map((a) => a.finished)))
  await sheet.locator('[data-filter=project]').click()
  await page.getByRole('option', { name: 'team-a/shop', exact: true }).click()
  await expect(page).toHaveURL(/\/metrics\?project=team-a(%2F|\/)shop$/)
  await expect.poll(() => requests.at(-1)?.get('project')).toBe('team-a/shop')
  await expect(sheet.locator('[data-filter=project]')).toContainText('team-a/shop')
  const shot = join(testInfo.project.outputDir, '..', 'screenshots', 'metrics-filters-sheet@375.png')
  await page.screenshot({ path: shot })
  await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })

  // Back closes the sheet and keeps the filter.
  await page.goBack()
  await expect(sheet).toBeHidden()
  await expect(page).toHaveURL(/\/metrics\?project=team-a(%2F|\/)shop$/)
  await expect(open).toHaveText('Filters (1)')
  problems.csp.push(...(await page.evaluate(() => (window as unknown as { __cspViolations: string[] }).__cspViolations)))
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
})

test('metrics filters inline from 760 px@1180', async ({ page, baseURL }) => {
  const route = routes.find((r) => r.name === 'metrics-filtered')!
  const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
  await page.setViewportSize({ width: 1180, height: 800 })
  await page.clock.setFixedTime(now)
  await watch(page, new URL(baseURL ?? '').origin, problems)
  await mockAPI(page, route, problems)
  await page.goto(route.path)
  await route.ready(page)

  await expect(page.locator('[data-filters-open]')).toHaveCount(0)
  const tops = new Set<number>()
  for (const f of ['group', 'project', 'kind', 'engine']) {
    const box = (await page.locator(`[data-filter=${f}]`).boundingBox())!
    tops.add(Math.round(box.y))
  }
  expect(tops.size, 'the filters sit in one row').toBe(1)
  await expect(page.locator('[data-filter=kind]')).toContainText('implement')
  // The menus search: typing narrows the engines.
  await page.locator('[data-filter=engine]').click()
  await page.getByPlaceholder('Search…').fill('curs')
  await expect(page.getByRole('option')).toHaveText(['cursor'])
  await page.getByRole('option', { name: 'cursor' }).click()
  await expect(page).toHaveURL(/engine=cursor/)
  // A custom range shows the dates, each named by its label.
  await page.getByRole('combobox', { name: 'Range' }).click()
  await page.getByRole('option', { name: 'Custom' }).click()
  await expect(page.getByRole('textbox', { name: 'From' })).toBeVisible()
  await expect(page.getByRole('textbox', { name: 'To' })).toBeVisible()
  problems.csp.push(...(await page.evaluate(() => (window as unknown as { __cspViolations: string[] }).__cspViolations)))
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
})

// The old /costs URL redirects to /metrics with the same filters, and a project
// stream links to its per-project view.
test('costs redirects to metrics with the same filters@1280', async ({ page, baseURL }) => {
  const route = routes.find((r) => r.name === 'metrics')!
  const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
  const requests: URLSearchParams[] = []
  page.on('request', (req) => {
    const u = new URL(req.url())
    if (u.pathname === '/api/v1/costs') requests.push(u.searchParams)
  })
  await page.setViewportSize(widths[2]!)
  await page.clock.setFixedTime(now)
  await watch(page, new URL(baseURL ?? '').origin, problems)
  await mockAPI(page, route, problems)
  await page.goto('/costs?range=7d&project=team-a/shop')
  await route.ready(page)
  await expect(page).toHaveURL(/\/metrics\?range=7d&project=team-a(%2F|\/)shop$/)
  expect(Object.fromEntries(requests[0]!)).toMatchObject({ range: '7d', project: 'team-a/shop' })
  await expect(page.getByRole('heading', { level: 1, name: 'Metrics' })).toBeVisible()
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
})

// The project header (Decision 4, 5): no Metrics button (the tab is one
// click away), the project in GitLab under ⋯, and one cost on every tab:
// the Metrics tab's totals and the header show the same number, before and
// after the tab switch.
test('project header: one cost on the Cockpit and Metrics, GitLab in ⋯@1280', async ({ page, baseURL }) => {
  const route = routes.find((r) => r.name === 'stream-project-cockpit')!
  const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
  await page.setViewportSize(widths[2]!)
  await page.clock.setFixedTime(now)
  await watch(page, new URL(baseURL ?? '').origin, problems)
  await mockAPI(page, route, problems)
  await page.goto(route.path)
  await route.ready(page)
  const head = page.locator('main [data-stream-head]')
  await expect(head.locator('h1')).toHaveCount(1)
  await expect(page.locator('[data-project-metrics]')).toHaveCount(0)
  await expect(head.locator('[data-slot=links]').getByRole('link', { name: 'Metrics' })).toHaveCount(0)
  const cost = head.locator('[data-header-cost]')
  await expect(cost).toHaveText(/^\$48\.20/)
  const onCockpit = await cost.textContent()

  await head.getByRole('navigation', { name: 'View' }).getByRole('link', { name: 'Metrics' }).click()
  await expect(page).toHaveURL(/[?&]tab=metrics$/)
  await expect(page.locator('main [data-spend-totals] strong').first()).toHaveText('$48.20')
  await expect(cost).toHaveText(onCockpit!)
  await head.getByRole('navigation', { name: 'View' }).getByRole('link', { name: 'Cockpit' }).click()
  await expect(cost).toHaveText(onCockpit!)

  await head.locator('[data-more-actions]').click()
  await expect(page.getByRole('menuitem', { name: 'Project in GitLab' })).toHaveAttribute('href', shopURL)
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
})

// While the milestone loads, its <h1> is the title from the project's list,
// never the project's name or "Loading…" (R3).
test('milestone header title while the milestone loads@1280', async ({ page, baseURL }) => {
  const route = routes.find((r) => r.name === 'stream-milestone-issues')!
  const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
  await page.setViewportSize(widths[2]!)
  await page.clock.setFixedTime(now)
  await watch(page, new URL(baseURL ?? '').origin, problems)
  await mockAPI(page, route, problems)
  let release!: () => void
  const held = new Promise<void>((resolve) => (release = resolve))
  await page.route('**/api/v1/projects/team-a/shop/milestones/14', async (r) => {
    await held
    await r.fallback()
  })
  await page.goto(route.path)
  const h1 = page.locator('main [data-stream-head] h1')
  await expect(h1).toHaveText(paymentsMilestone.title)
  await expect(page.locator('main [data-stream-status]')).toHaveCount(0)
  release()
  await route.ready(page)
  await expect(h1).toHaveText(paymentsMilestone.title)
  await page.locator('main [data-stream-head]').locator('[data-more-actions]').click()
  await expect(page.getByRole('menuitem', { name: 'Milestone in GitLab' })).toHaveAttribute('href', paymentsMilestone.webURL)
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
})

// Spend over time (views/Metrics.vue, R9; e2e/fixtures/costs.ts): the canvas's
// summary, the legend's totals and the table view's figures agree, and the
// bars take the token colours of the scheme, re-read when it changes.
for (const { width, height } of [widths[0]!, widths[2]!]) {
  test(`costs Spend over time legend, table and colours@${width}`, async ({ page, baseURL }) => {
    const route = routes.find((r) => r.name === 'metrics')!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width, height })
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    await page.goto(route.path)
    await route.ready(page)

    const chart = page.locator('[data-chart=spend]')
    await expect(chart.locator('canvas')).toHaveAttribute(
      'aria-label',
      /^Known cost per day by project, .+: \$114\.68 known in total\. Largest: team-a\/shop, \$105\.00\./,
    )
    const legend = chart.locator('[data-chart-legend] li')
    await expect(legend).toHaveText([/team-a\/shop\s*\$105\.00/, /rather-long-name\.example\s*\$8\.00/, /research\/payments-news\s*\$1\.68/])

    // The table is in the accessibility tree before the toggle shows it.
    const table = chart.getByRole('table')
    await expect(table).toBeAttached()
    await expect(chart.locator('[data-chart-table] > [role=group]')).toHaveClass(/\bsr-only\b/)
    await expect(table.getByRole('row')).toHaveCount(31)
    await chart.getByRole('button', { name: 'Show as table' }).click()
    await expect(table).toBeVisible()
    const first = table.getByRole('row').nth(1)
    for (const text of ['$1.50', '$0.80', '$0', '$2.30', '+ 1 unknown call']) await expect(first).toContainText(text)

    // The opaque colours drawn on the canvas.
    const drawn = () =>
      page.evaluate(() => {
        const c = document.querySelector<HTMLCanvasElement>('[data-chart=spend] canvas')!
        const d = c.getContext('2d')!.getImageData(0, 0, c.width, c.height).data
        const seen = new Set<string>()
        for (let i = 0; i < d.length; i += 4) if (d[i + 3] === 255) seen.add(`rgb(${d[i]}, ${d[i + 1]}, ${d[i + 2]})`)
        return [...seen]
      })
    const swatch = () => legend.first().locator('i').evaluate((e) => getComputedStyle(e).backgroundColor)
    const light = await swatch()
    expect(await drawn(), 'light bars').toContain(light)
    await page.emulateMedia({ colorScheme: 'dark' })
    await expect(page.locator('html')).toHaveClass(/\bdark\b/)
    const dark = await swatch()
    expect(dark).not.toBe(light)
    await expect.poll(drawn, { message: 'dark bars' }).toContain(dark)
    expect(await drawn(), 'no light bar left').not.toContain(light)

    problems.csp.push(...(await page.evaluate(() => (window as unknown as { __cspViolations: string[] }).__cspViolations)))
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })
}

// This month (views/Metrics.vue, R10; e2e/fixtures/costs.ts's month): month to
// date against the same days of last month, the dashed line named in the
// legend and the table, and both lines drawn.
for (const { width, height } of [widths[0]!, widths[2]!]) {
  test(`costs This month legend and table@${width}`, async ({ page, baseURL }) => {
    const route = routes.find((r) => r.name === 'metrics')!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width, height })
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    await page.goto(route.path)
    await route.ready(page)

    const chart = page.locator('[data-chart=month]')
    await expect(chart.locator('canvas')).toHaveAttribute(
      'aria-label',
      'This month to day 10: $42.00 known; the same days of last month, 1 to 10: $31.00 known (+35%). The dashed line is last month. The table view lists every day.',
    )
    const legend = chart.locator('[data-chart-legend] li')
    await expect(legend).toHaveText([
      /This month \(Nov 2026\)\s*\$42\.00\s*to date, day 10, \+35%/,
      /Last month \(Oct 2026\), dashed\s*\$31\.00\s*the same days, 1 to 10/,
    ])
    await expect(legend.nth(1).locator('i')).toHaveClass(/border-dashed/)

    const table = chart.getByRole('table')
    await chart.getByRole('button', { name: 'Show as table' }).click()
    await expect(table).toBeVisible()
    const head = table.getByRole('row').first()
    for (const text of ['Day', 'This month (Nov 2026)', 'Last month (Oct 2026), dashed']) await expect(head).toContainText(text)
    await expect(table.getByRole('row')).toHaveCount(32)
    const day10 = table.getByRole('row').nth(10)
    for (const text of ['10', '$42.00', '$31.00']) await expect(day10).toContainText(text)
    // After today this month has no point, last month goes on.
    const day31 = table.getByRole('row').nth(31)
    for (const text of ['31', '–', '$96.10']) await expect(day31).toContainText(text)

    // Both lines are drawn, each in its legend's colour: the solid one in
    // --chart-1, the dashed one in --chart-other (antialiased, so near).
    const solid = await legend.nth(0).locator('i').evaluate((e) => getComputedStyle(e).backgroundColor)
    const dashed = await legend.nth(1).locator('i').evaluate((e) => getComputedStyle(e).borderTopColor)
    const near = (color: string) =>
      page.evaluate((color) => {
        const want = (color.match(/\d+/g) ?? []).slice(0, 3).map(Number)
        const c = document.querySelector<HTMLCanvasElement>('[data-chart=month] canvas')!
        const d = c.getContext('2d')!.getImageData(0, 0, c.width, c.height).data
        for (let i = 0; i < d.length; i += 4) {
          if (d[i + 3]! < 250) continue
          if (want.every((v, k) => Math.abs(d[i + k]! - v) <= 12)) return true
        }
        return false
      }, color)
    expect(await near(solid), 'solid line').toBe(true)
    expect(await near(dashed), 'dashed line').toBe(true)

    problems.csp.push(...(await page.evaluate(() => (window as unknown as { __cspViolations: string[] }).__cspViolations)))
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })
}

// Where it goes (components/WhereItGoes.vue, R11): bars by project, kind,
// model or engine; project, kind and engine rows are filter links, model rows
// are not.
for (const { width, height } of [widths[0]!, widths[2]!]) {
  test(`costs Where it goes rows are filter links@${width}`, async ({ page, baseURL }) => {
    const route = routes.find((r) => r.name === 'metrics')!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width, height })
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    await page.goto(route.path)
    await route.ready(page)

    const chart = page.locator('[data-chart=where]')
    await expect(chart.locator('canvas')).toHaveAttribute('aria-label', /^Known cost by project: \$133\.85 in total/)
    const legend = chart.locator('[data-chart-legend] li')
    await expect(legend).toHaveCount(2)
    await expect(legend.first().getByRole('link')).toHaveAttribute('href', /^\/metrics\?project=team-a(%2F|\/)shop$/)

    await chart.locator('[data-where-dimension]').getByRole('tab', { name: 'model', exact: true }).click()
    await expect(chart.locator('[data-chart-legend] li')).toHaveCount(2)
    await expect(chart.locator('[data-chart-legend] a')).toHaveCount(0)

    await chart.locator('[data-where-dimension]').getByRole('tab', { name: 'engine', exact: true }).click()
    await chart.locator('[data-chart-legend] a', { hasText: 'cursor' }).click()
    await expect(page).toHaveURL(/\/metrics\?.*engine=cursor$/)
    // On a phone the filters sit behind Filters (n): project and engine.
    if (width < 760) await expect(page.locator('[data-filters-open]')).toHaveText('Filters (2)')
    else await expect(page.locator('[data-filter=engine]')).toContainText('cursor')

    problems.csp.push(...(await page.evaluate(() => (window as unknown as { __cspViolations: string[] }).__cspViolations)))
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })
}

// Tokens (views/Metrics.vue, R12): four token types and the cache-read share in
// the legend and the table; the mixed-basis note appears once and the
// unmetered calls are named.
for (const { width, height } of [widths[0]!, widths[2]!]) {
  test(`costs Tokens legend, notes and table@${width}`, async ({ page, baseURL }) => {
    const route = routes.find((r) => r.name === 'metrics')!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width, height })
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    await page.goto(route.path)
    await route.ready(page)

    const chart = page.locator('[data-chart=tokens]')
    await expect(chart.locator('canvas')).toHaveAttribute('aria-label', /^Metered tokens per bucket, .+cache-read share \d+(\.\d)?%/)
    await expect(chart.locator('[data-chart-legend] li')).toHaveText([/Input/, /Output/, /Cache read/, /Cache write/, /Cache-read share\s*\d+(\.\d)?%/])
    await expect(page.locator('[data-costs-basis]')).toHaveCount(1)
    await expect(chart.locator('[data-costs-basis]')).toContainText('on the old token basis')
    await expect(chart.locator('[data-costs-unmetered]')).toContainText('3 calls not metered')
    await chart.getByRole('button', { name: 'Show as table' }).click()
    await expect(chart.getByRole('table')).toBeVisible()

    problems.csp.push(...(await page.evaluate(() => (window as unknown as { __cspViolations: string[] }).__cspViolations)))
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })
}

// Pauses (components/MetricsPauses.vue, R15; e2e/fixtures/metrics.ts): the
// milestone's scenario on team-a/shop, with no sideways scrolling on a phone;
// a longest-pause row opens the milestone's Pilot tab. With kind and range
// 90d the section names the filter and the truncation.
for (const { width, height } of [widths[0]!, widths[2]!]) {
  test(`metrics Pauses tiles, tables and longest@${width}`, async ({ page, baseURL }) => {
    const route = routes.find((r) => r.name === 'metrics')!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width, height })
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    await page.goto(route.path)
    await route.ready(page)

    const section = page.locator('[data-metrics-pauses]')
    await section.scrollIntoViewIfNeeded()
    await expect(section.locator('[data-tile=count] dd')).toHaveText('3')
    await expect(section.locator('[data-tile=open] dd')).toHaveText('1')
    await expect(section.locator('[data-chart=pauses] canvas[role=img]')).toBeVisible()
    await expect(section.locator('[data-chart=paused-hours] canvas[role=img]')).toBeVisible()
    await expect(section.locator('[data-chart=pauses] [data-chart-legend] li').first()).toHaveText(/CI is red\s*2/)
    const kind = section.locator('[data-pauses-table=kind] tbody tr').filter({ hasText: 'CI is red' })
    await expect(kind).toContainText('2')
    await expect(kind).toContainText('2h 30m')
    // Each cell carries its column label too (DataList's phone cards).
    const resolver = section.locator('[data-pauses-table=resolver] tbody tr')
    await expect(resolver).toHaveCount(1)
    await expect(resolver).toHaveText(/owner.*2$/)
    // The project filter is set: no per-project table.
    await expect(section.locator('[data-pauses-table=project]')).toHaveCount(0)
    await expect(section.locator('[data-metrics-filter-note], [data-pauses-truncated]')).toHaveCount(0)
    await section.locator('[data-chart=pauses]').getByRole('button', { name: 'Show as table' }).click()
    await expect(section.locator('[data-chart=pauses]').getByRole('table')).toBeVisible()

    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0)

    const budget = section.locator('[data-pauses-table=longest] tbody tr').first()
    await expect(budget).toContainText('The budget is used')
    await expect(budget).toContainText('open')
    await budget.locator('[data-long-pause]').click()
    // The pause link is the server's old ?tab=pilot: the Cockpit, with the
    // composer to the pilot at its bottom.
    await expect(page).toHaveURL(/\/projects\/team-a\/shop\/milestones\/14\?tab=cockpit$/)
    await expect(page.locator('main [data-cockpit-composer]')).toBeVisible()

    problems.csp.push(...(await page.evaluate(() => (window as unknown as { __cspViolations: string[] }).__cspViolations)))
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })
}

test('metrics Pauses notes and per project without a project filter@375', async ({ page, baseURL }) => {
  const route = routes.find((r) => r.name === 'metrics-filtered')!
  const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
  await page.setViewportSize({ width: 375, height: 812 })
  await page.clock.setFixedTime(now)
  await watch(page, new URL(baseURL ?? '').origin, problems)
  await mockAPI(page, route, problems)
  await page.goto(route.path)
  await route.ready(page)

  const section = page.locator('[data-metrics-pauses]')
  await expect(section.locator('[data-metrics-filter-note]')).toHaveText('Kind and engine filter cost and tokens only')
  await expect(section.locator('[data-pauses-truncated]')).toContainText('only the newest 20000 pause events')
  await expect(section.locator('[data-tile=count] dd')).toHaveText('4')
  await expect(section.locator('[data-pauses-table=project] tbody tr')).toHaveCount(2)
  expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0)

  problems.csp.push(...(await page.evaluate(() => (window as unknown as { __cspViolations: string[] }).__cspViolations)))
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
})


// Code and Flow (components/MetricsCode.vue and MetricsFlow.vue, R14;
// e2e/fixtures/metrics.ts): one project's tiles and charts with no sideways
// scrolling on a phone, and no per-project table with the project filter.
for (const { width, height } of [widths[0]!, widths[2]!]) {
  test(`metrics Code and Flow tiles and charts@${width}`, async ({ page, baseURL }) => {
    const route = routes.find((r) => r.name === 'metrics')!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width, height })
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    await page.goto(route.path)
    await route.ready(page)

    // The sections in order: Tokens, Code, Flow, Pauses.
    await expect(page.locator('main h2')).toContainText(['Tokens', 'Code', 'Flow', 'Pauses'])
    const code = page.locator('[data-metrics-code]')
    await code.scrollIntoViewIfNeeded()
    await expect(code.locator('[data-tile=written] dd').first()).toHaveText('+1200/−300')
    await expect(code.locator('[data-tile=production] dd')).toHaveText('+240/−30')
    await expect(code.locator('[data-tile=tests] dd')).toHaveText('+360/−0')
    await expect(code.locator('[data-tile=per100] dd').first()).toHaveText('$4.32')
    await expect(code.locator('[data-chart=code] canvas[role=img]')).toBeVisible()
    await expect(code.locator('[data-code-table=project]')).toHaveCount(0)
    await code.locator('[data-chart=code]').getByRole('button', { name: 'Show as table' }).click()
    await expect(code.locator('[data-chart=code]').getByRole('table')).toBeVisible()

    const flow = page.locator('[data-metrics-flow]')
    await flow.scrollIntoViewIfNeeded()
    await expect(flow.locator('[data-tile=wall] dd')).toHaveText('3h 20m')
    await expect(flow.locator('[data-tile=agent] dd')).toHaveText('52m')
    await expect(flow.locator('[data-tile=review] dd')).toHaveText('1.5')
    await expect(flow.locator('[data-tile=fix] dd')).toHaveText('0.5')
    await expect(flow.locator('[data-chart=flow] canvas[role=img]')).toBeVisible()
    await expect(page.locator('[data-metrics-code], [data-metrics-flow]').locator('[data-metrics-filter-note]')).toHaveCount(0)

    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0)
    problems.csp.push(...(await page.evaluate(() => (window as unknown as { __cspViolations: string[] }).__cspViolations)))
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })
}

// Without a project filter the Code table lists each project; the partial
// count reads ≥ on the merged lines and ≤ on the cost per 100. Kind review
// leaves Code, Flow and Pauses with the filter note.
test('metrics Code per project and the filter note with kind=review@375', async ({ page, baseURL }) => {
  const route = routes.find((r) => r.name === 'metrics-filtered')!
  const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
  await page.setViewportSize({ width: 375, height: 812 })
  await page.clock.setFixedTime(now)
  await watch(page, new URL(baseURL ?? '').origin, problems)
  await mockAPI(page, route, problems)
  await page.goto('/metrics?range=30d&kind=review')
  await route.ready(page)

  const code = page.locator('[data-metrics-code]')
  await expect(code.locator('[data-tile=production] dd')).toHaveText('≥ +252/−33')
  await expect(code.locator('[data-tile=per100] dd').first()).toHaveText('≤ $4.61')
  await expect(code.locator('[data-tile=per100]')).toContainText('7 of 8 measured · 6 of 46 calls on the old token basis')
  const rows = code.locator('[data-code-table=project] tbody tr')
  await expect(rows).toHaveCount(2)
  await expect(rows.first()).toContainText('team-a/shop')
  await expect(rows.first()).toContainText('+240/−30')
  await expect(rows.first()).toContainText('$4.32')
  await expect(rows.nth(1)).toContainText('≥ +12/−3')
  await expect(rows.nth(1)).toContainText('≤ $9.80')
  for (const s of ['[data-metrics-code]', '[data-metrics-flow]', '[data-metrics-pauses]']) {
    await expect(page.locator(`${s} [data-metrics-filter-note]`)).toHaveText('Kind and engine filter cost and tokens only')
  }
  await expect(page.locator('[data-metrics-flow] [data-tile=fix] dd')).toHaveText('0.7')
  expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0)

  problems.csp.push(...(await page.evaluate(() => (window as unknown as { __cspViolations: string[] }).__cspViolations)))
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
})
// Most expensive (views/Metrics.vue, R13): three lists whose rows open the
// Spend drill-down; a row with only unknown calls is marked, not $0.00.
for (const { width, height } of [widths[0]!, widths[2]!]) {
  test(`costs Most expensive rows open the drill-down@${width}`, async ({ page, baseURL }) => {
    const route = routes.find((r) => r.name === 'metrics')!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width, height })
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    await page.goto(route.path)
    await route.ready(page)

    const top = page.locator('[data-costs-top]')
    await expect(top.locator('[data-top=milestone]').getByRole('link').first()).toHaveAttribute('href', /\/projects\/team-a\/shop\/milestones\/14\?tab=metrics$/)
    await expect(top.locator('[data-top=issue]').getByRole('link').first()).toHaveAttribute('href', /\/milestones\/14\?.*spendIssue=281/)
    await expect(top.locator('[data-top=run]').getByRole('link').nth(1)).toHaveAttribute('href', /\/projects\/team-a\/shop\?.*spendTask=research\/payments-news&spendRun=1/)
    await expect(top.locator('[data-top=issue]')).toContainText('not metered')
    await expect(top.locator('[data-top=issue]')).not.toContainText('$0.00')
    await expect(top.locator('[data-top-unknown]').first()).toContainText('calls without cost')

    problems.csp.push(...(await page.evaluate(() => (window as unknown as { __cspViolations: string[] }).__cspViolations)))
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })
}

// Cost per merged line and Context (views/Metrics.vue, #539): an arm table per
// project, titled with the experiment it still runs, then by model, effort and
// step session; rows below 5 merged issues are greyed out with the hint. On a
// phone the rows are cards with labelled figures.
for (const { width, height } of [widths[0]!, widths[2]!]) {
  test(`costs metrics and context@${width}`, async ({ page, baseURL }) => {
    const route = routes.find((r) => r.name === 'metrics')!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width, height })
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    await page.goto(route.path)
    await route.ready(page)

    const tables = page.locator('[data-costs-metrics] [data-metrics-table]')
    await expect(tables.locator('h3')).toHaveText([
      'Arms: team-b/a-project-with-a-rather-long-name.example',
      'Arms of cost-levers: team-a/shop',
      'By model',
      'By effort',
      'By step session',
    ])
    const shop = tables.nth(1)
    await expect(shop.locator('tbody tr')).toHaveCount(4)
    await expect(shop.locator('[data-low]')).toHaveText(['medium', 'sonnet'])
    await expect(shop.locator('tbody tr').nth(2)).toContainText('fewer than 5 merged issues: too few to compare')
    await expect(shop.locator('tbody tr').first()).toContainText('$3.37 · 7 issues')
    // No merged lines: no cost per line.
    await expect(shop.locator('tbody tr').nth(3)).toContainText('— · 3 issues')
    // Labelled figures in the phone's cards, a table from the tablet up.
    if (width < 760) await expect(shop.locator('[data-label]').first()).toBeVisible()
    else await expect(shop.locator('[data-label]').first()).toBeHidden()

    const ctx = page.locator('[data-costs-context] [data-context-project]')
    await expect(ctx.first().locator('[data-context-base] tbody tr')).toHaveCount(2)
    await expect(ctx.first().locator('[data-context-tools] tbody tr')).toHaveCount(5)
    await expect(ctx.first().locator('[data-context-tools] tbody tr').first()).toContainText('~2M')
    await expect(ctx.nth(1)).toContainText('No tool results in this range.')

    problems.csp.push(...(await page.evaluate(() => (window as unknown as { __cspViolations: string[] }).__cspViolations)))
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })
}

// The Inbox's rows (views/Inbox.vue, R12): each row is at least 44 px high
// on a phone and opens its item on a tap anywhere but a clipped reason,
// which opens in place. No title attribute holds text of the list.
test.describe('inbox rows', () => {
  for (const { width, height } of [widths[0]!, widths[2]!]) {
    test(`rows navigate, a long reason opens in place@${width}`, async ({ page, baseURL }, testInfo) => {
      const route = routes.find((r) => r.name === 'inbox')!
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize({ width, height })
      // No fixed clock: Vue skips a bubbling handler attached at the event's
      // own Date.now(), which a frozen clock makes equal.
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, route, problems)
      await page.goto(route.path)
      await route.ready(page)

      const list = page.locator('main ul').last()
      const rows = list.locator(':scope > li')
      await expect(rows).toHaveCount(inbox.items.length)
      if (width === 375) {
        for (const h of await rows.evaluateAll((els) => els.map((e) => e.getBoundingClientRect().height))) {
          expect(h, 'row height').toBeGreaterThanOrEqual(44)
        }
        // A row's title link covers its row with ::after: its hit area is
        // the row. Every other link (the paused strip, Open) is 44 px itself.
        const links = await page.locator('main').evaluate((main) =>
          [...main.querySelectorAll('a')].map((a) => {
            const covers = getComputedStyle(a, '::after').position === 'absolute'
            const box = (covers ? a.closest('li')! : a).getBoundingClientRect()
            return { text: (a.textContent ?? '').trim().slice(0, 40), height: box.height }
          }),
        )
        expect(links.length, 'links').toBeGreaterThan(0)
        for (const l of links) expect(l.height, `link ${l.text}`).toBeGreaterThanOrEqual(44)
      }
      expect(await page.locator('main [title]:not(time)').count(), 'title attributes (RelTime keeps its absolute time)').toBe(0)

      // The task row's long reason is clipped at two lines: a tap opens it
      // in place and stays on the Inbox.
      const clipped = page.locator('main [role=button][aria-expanded]', { hasText: 'blocking review findings' })
      await expect(clipped).toHaveAttribute('aria-expanded', 'false')
      await clipped.click()
      await expect(clipped).toHaveAttribute('aria-expanded', 'true')
      await expect(page).toHaveURL(/\/inbox$/)

      const shot = join(testInfo.project.outputDir, '..', 'screenshots', `inbox-rows@${width}.png`)
      await page.screenshot({ path: shot, fullPage: true })
      await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })

      // A tap on the row's time opens the item, as the whole row did.
      const prompt = list.locator('li', { hasText: 'Support refunds' })
      const box = (await prompt.boundingBox())!
      await page.mouse.click(box.x + box.width - 8, box.y + box.height - 8)
      await expect(page).toHaveURL(/\/projects\/team-a\/shop\/milestones\/14\/problems\/issue-281$/)

      // The pause row's Open leads to the milestone's Needs you tab.
      await page.goBack()
      await route.ready(page)
      await list.locator('li', { hasText: 'Payment providers' }).getByRole('link', { name: 'Open' }).click()
      await expect(page).toHaveURL(/\/projects\/team-a\/shop\/milestones\/14\/problems\/issue-0$/)
    })
  }
})

// Desktop is unchanged: the phone rule stops below 760 px, so a plain button
// on the overview at 1280 px stays under 44 px.
test('overview buttons keep their desktop height@1280', async ({ page, baseURL }) => {
  const route = routes.find((r) => r.name === 'overview')!
  const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
  await page.setViewportSize({ width: 1280, height: 800 })
  await page.clock.setFixedTime(now)
  await watch(page, new URL(baseURL ?? '').origin, problems)
  await mockAPI(page, route, problems)
  await page.goto(route.path)
  await route.ready(page)
  const heights = await page.evaluate(() => {
    const b = document.createElement('button')
    b.textContent = 'probe'
    // Out of the flow: main is a flex column that stretches its children.
    b.style.position = 'absolute'
    document.querySelector('main')!.append(b)
    const h = b.getBoundingClientRect().height
    b.remove()
    return h
  })
  expect(heights, 'button at desktop width').toBeLessThan(44)
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
})

// The rail sheet on a phone (App.vue, src/ui/useBackClose.ts, docs/contributing/web-ui.md
// "Sheets"): the menu opens the rail as a USlideover; scrim, close button,
// Escape and back each close it. Closing leaves the URL and the route as
// they were and no history entry behind, and the page does not load its data
// again: the API requests stay at their count.
test.describe('rail sheet', () => {
  const start = routes.find((r) => r.name === 'stream-project-cockpit')!

  // apiCount counts the API requests of the page but the event stream.
  function apiCount(page: Page): () => number {
    let n = 0
    page.on('request', (req) => {
      const url = new URL(req.url())
      if (url.pathname.startsWith('/api/v1/') && url.pathname !== '/api/v1/events') n++
    })
    return () => n
  }

  // keepRoute remembers vue-router's current route; sameRoute tells whether
  // it is still that object, that is the router did not navigate since (a
  // navigation to the same URL makes a new one).
  type Routed = { __vue_app__: { config: { globalProperties: { $router: { currentRoute: { value: object } } } } } }
  type Kept = { __keptRoute?: object }
  const keepRoute = (page: Page) =>
    page.evaluate(() => {
      const app = (document.querySelector('#app') as unknown as Routed).__vue_app__
      ;(window as unknown as Kept).__keptRoute = app.config.globalProperties.$router.currentRoute.value
    })
  const sameRoute = (page: Page) =>
    page.evaluate(() => {
      const app = (document.querySelector('#app') as unknown as Routed).__vue_app__
      return (window as unknown as Kept).__keptRoute === app.config.globalProperties.$router.currentRoute.value
    })

  async function openSheet(page: Page) {
    await page.getByRole('navigation', { name: 'Sections' }).getByRole('button', { name: 'Projects' }).click()
    const sheet = page.getByRole('dialog')
    await expect(sheet).toBeVisible()
    // The slide-in has ended.
    await sheet.evaluate((e) => Promise.all(e.getAnimations().map((a) => a.finished)))
    await expect(sheet.getByRole('link', { name: /^shop/ })).toBeVisible()
    await expect.poll(() => page.evaluate(() => (history.state as Record<string, unknown> | null)?.__sheet), 'the sheet pushed its entry').toBeDefined()
    return sheet
  }

  const closes: { how: string; close: (page: Page) => Promise<void> }[] = [
    { how: 'scrim', close: (page) => page.mouse.click(360, 600) },
    { how: 'close button', close: (page) => page.getByRole('dialog').getByRole('button', { name: 'Close' }).click() },
    { how: 'Escape', close: (page) => page.keyboard.press('Escape') },
    { how: 'back', close: (page) => page.evaluate(() => history.back()) },
  ]

  for (const { how, close } of closes) {
    test(`closes by ${how} and keeps the route@375`, async ({ page, baseURL }, testInfo) => {
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize({ width: 375, height: 812 })
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, start, problems)
      const requests = apiCount(page)
      await page.goto(start.path)
      await start.ready(page)
      await page.waitForLoadState('networkidle')
      const url = page.url()
      const length = await page.evaluate(() => history.length)

      const sheet = await openSheet(page)
      // The sheet covers the bars: the mobile bar's brand and the bottom
      // bar's Projects are under it or its scrim.
      for (const sel of ['header.mobilebar .brand-m', 'nav.bottombar button']) {
        const box = (await page.locator(sel).boundingBox())!
        expect(
          await page.evaluate(([x, y, s]) => !!document.elementFromPoint(Number(x), Number(y))?.closest(String(s)), [box.x + box.width / 2, box.y + box.height / 2, sel]),
          `${sel} is under the sheet`,
        ).toBe(false)
      }
      if (how === 'scrim') {
        const shot = join(testInfo.project.outputDir, '..', 'screenshots', 'rail-sheet@375.png')
        await page.screenshot({ path: shot })
        await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
      }
      const before = requests()
      await keepRoute(page)

      await close(page)
      await expect(sheet).toBeHidden()
      await expect.poll(() => page.evaluate(() => (history.state as Record<string, unknown> | null)?.__sheet), 'the entry is gone').toBeUndefined()
      expect(page.url(), 'the URL is unchanged').toBe(url)
      expect(await sameRoute(page), 'the router did not navigate').toBe(true)
      // The focus is back on the button that opened the sheet (Decision 6).
      await expect(page.getByRole('navigation', { name: 'Sections' }).getByRole('button', { name: 'Projects' })).toBeFocused()
      await projectCockpitReady(page)
      // A reload of the page's data would come within this time.
      await page.waitForTimeout(500)
      await page.waitForLoadState('networkidle')
      expect(requests(), 'API requests after closing').toBe(before)
      // The pushed entry was popped; at most it stays as a forward entry.
      expect(await page.evaluate(() => history.length)).toBe(length + 1)

      problems.csp.push(...(await page.evaluate(() => (window as unknown as { __cspViolations: string[] }).__cspViolations)))
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }

  test('a project link navigates and closes the sheet, back returns@375', async ({ page, baseURL }) => {
    const inbox = routes.find((r) => r.name === 'inbox')!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width: 375, height: 812 })
    // No fixed clock: Vue skips a bubbling handler (RailNav's click) attached
    // at the event's own Date.now(), which a frozen clock makes equal.
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, inbox, problems)
    await page.goto(inbox.path)
    await inbox.ready(page)

    // A link to the page the sheet is on closes it and stays.
    let sheet = await openSheet(page)
    await sheet.getByRole('link', { name: /^Inbox/ }).click()
    await expect(sheet).toBeHidden()
    await expect.poll(() => page.evaluate(() => (history.state as Record<string, unknown> | null)?.__sheet)).toBeUndefined()
    await expect(page).toHaveURL(/\/inbox$/)

    sheet = await openSheet(page)
    await sheet.getByRole('link', { name: /^shop/ }).click()
    // The sidebar's link has no ?tab=: the project opens on Milestones.
    await expect(page).toHaveURL(/\/projects\/team-a\/shop$/)
    await expect(sheet).toBeHidden()
    await projectMilestonesReady(page)
    expect(await page.evaluate(() => (history.state as Record<string, unknown> | null)?.__sheet)).toBeUndefined()
    // The new page's h1 has the focus, not the button that opened the sheet.
    await expect(page.locator('main h1')).toBeFocused()
    await page.waitForTimeout(500)
    await expect(page.locator('main h1')).toBeFocused()

    // One back is the Inbox: the sheet's entry is not left in between.
    await page.goBack()
    await expect(page).toHaveURL(/\/inbox$/)
    await inbox.ready(page)
    await expect(page.getByRole('dialog')).toHaveCount(0)
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  // New plan (with the plans feature) is in the sheet too, and closes it.
  test('New plan in the sheet opens the New plan page@375', async ({ page, baseURL }) => {
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    const plans = routes.find((r) => r.name === 'all-plans')!
    await page.setViewportSize({ width: 375, height: 812 })
    // No fixed clock, as above: RailNav's click must run.
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, plans, problems)
    await page.route('**/api/v1/features', (r) => r.fulfill({ status: 200, json: { features: plans.features } }))
    await page.goto(plans.path)
    await plans.ready(page)

    const sheet = await openSheet(page)
    await sheet.getByRole('link', { name: 'New plan' }).click()
    await expect(page).toHaveURL(/\/plans\/new$/)
    await expect(sheet).toBeHidden()
    await expect(page.locator('main [data-plan-new-form]')).toBeVisible()
    expect(problems.pageErrors, 'uncaught errors').toEqual([])
  })

  // Tablet and desktop keep the rail in the aside: no bottom bar, no sheet.
  for (const size of widths.filter((w) => w.width >= 760)) {
    test(`stays the aside@${size.width}`, async ({ page, baseURL }) => {
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize(size)
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, start, problems)
      await page.goto(start.path)
      await start.ready(page)
      await expect(page.locator('.rail').getByRole('link', { name: /^shop/ })).toBeVisible()
      await expect(page.locator('nav.bottombar')).toBeHidden()
      await expect(page.getByRole('dialog')).toHaveCount(0)
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }

  // The sidebar (App.vue, docs/contributing/web-ui.md "Navigation") collapses
  // to its icons and stays so over a reload: the state is in localStorage,
  // no cookie is set.
  for (const size of widths.filter((w) => w.width >= 760)) {
    test(`collapse survives a reload@${size.width}`, async ({ page, baseURL }) => {
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize(size)
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, start, problems)
      await page.goto(start.path)
      await start.ready(page)
      const rail = page.locator('.rail')
      await expect.poll(async () => (await rail.boundingBox())?.width).toBe(248)

      await rail.getByRole('button', { name: 'Collapse sidebar' }).click()
      await expect(rail).toHaveAttribute('data-collapsed', 'true')
      await expect.poll(async () => (await rail.boundingBox())?.width).toBe(64)
      await expect(rail.getByRole('link', { name: /^shop/ })).toBeHidden()
      await expect(rail.getByRole('link', { name: /^Inbox/ })).toBeVisible()
      // Icons only: the name shows as a tooltip.
      await rail.getByRole('link', { name: /^Overview/ }).hover()
      await expect(page.getByRole('tooltip')).toHaveText('Overview')

      await page.reload()
      await start.ready(page)
      await expect(rail).toHaveAttribute('data-collapsed', 'true')
      await expect.poll(async () => (await rail.boundingBox())?.width).toBe(64)
      expect(await page.evaluate(() => JSON.parse(localStorage.getItem('desk-sidebar-rail') ?? 'null')?.collapsed)).toBe(true)
      expect(await page.evaluate(() => document.cookie), 'no cookie holds the sidebar').not.toMatch(/sidebar|desk/)
      expect((await page.context().cookies()).map((c) => c.name).filter((n) => /sidebar|desk|dashboard/.test(n))).toEqual([])

      await rail.getByRole('button', { name: 'Expand sidebar' }).click()
      await expect(rail.getByRole('link', { name: /^shop/ })).toBeVisible()
      await expect.poll(async () => (await rail.boundingBox())?.width).toBe(248)
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }

  // Playwright's own back (not history.back()) closes the menu sheet and
  // stays on the page.
  test('page.goBack closes the sheet and stays@375', async ({ page, baseURL }) => {
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width: 375, height: 812 })
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, start, problems)
    await page.goto(start.path)
    await start.ready(page)
    const url = page.url()
    const sheet = await openSheet(page)
    await page.goBack()
    await expect(sheet).toBeHidden()
    expect(page.url()).toBe(url)
    await projectCockpitReady(page)
    await expect(page.getByRole('navigation', { name: 'Sections' }).getByRole('button', { name: 'Projects' })).toHaveAttribute('aria-expanded', 'false')
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })
})

// The context layout (ContextLayout.vue, docs/contributing/web-ui.md "Sheets"): below
// 1180 px the panel is closed and the content has the full width; the Now
// strip under the header opens the project's Now & next sidebar from the
// right (R9 of "Desk: the Cockpit newest first by issue"; a milestone page's
// sidebar has a spec of its own, e2e/milestone-panel.spec.ts, and the
// project's e2e/project-cockpit.spec.ts). It shows Running, Up next and the
// milestones, and its History section the companions and the last 30 days;
// it fits the width, and back (or scrim, close button, Escape) closes it
// without leaving an entry. From 1180 px the project page keeps the sidebar
// at its side without a click, the Cockpit, Milestones and Board beside it
// do not scroll sideways, and the page has no button.
test.describe('context sheet', () => {
  const pages = [
    { page: 'project', route: routes.find((r) => r.name === 'stream-project-cockpit')!, milestone: /^Checkout without account/ },
  ]
  const sections = (_m: RegExp) => [/^Running/, /^Up next/, /^Milestones/, /^Companions/, /^Last 30 days/]
  const queueButton = (page: Page) => page.locator('main [data-stream-head] [data-now-strip]')
  // History, closed by default, holds the companions and the last 30 days.
  const openHistory = (scope: ReturnType<Page['locator']>) => scope.locator('[data-project-history-toggle]').click()
  const sheetEntry = (page: Page) => page.evaluate(() => (history.state as Record<string, unknown> | null)?.__sheet)

  async function load(page: Page, baseURL: string | undefined, route: Route, size: { width: number; height: number }) {
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize(size)
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    await page.goto(route.path)
    await route.ready(page)
    await page.waitForLoadState('networkidle')
    return problems
  }

  async function openSheet(page: Page) {
    await queueButton(page).click()
    const sheet = page.getByRole('dialog', { name: 'Now & next' })
    await expect(sheet).toBeVisible()
    await sheet.evaluate((e) => Promise.all(e.getAnimations().map((a) => a.finished)))
    await expect.poll(() => sheetEntry(page), 'the sheet pushed its entry').toBeDefined()
    return sheet
  }

  for (const { page: name, route, milestone } of pages) {
    for (const size of edgeWidths.filter((w) => w.width < 1180)) {
      test(`${name} page opens it, back closes it@${size.width}`, async ({ page, baseURL }, testInfo) => {
        const problems = await load(page, baseURL, route, size)
        const url = page.url()
        await expect(page.locator('aside[data-project-panel]'), 'closed until the Now strip is clicked').toBeHidden()
        const full = await page.locator('[data-context-layout]').evaluate((l) => {
          const content = l.firstElementChild!.getBoundingClientRect()
          return Math.abs(content.width - l.getBoundingClientRect().width) < 1
        })
        expect(full, 'the content has the full width').toBe(true)
        const sheet = await openSheet(page)

        await openHistory(sheet)
        for (const heading of sections(milestone)) {
          await expect(sheet.getByRole('heading', { name: heading })).toBeVisible()
        }
        const shot = join(testInfo.project.outputDir, '..', 'screenshots', `context-sheet-${name}@${size.width}.png`)
        await page.screenshot({ path: shot })
        await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })

        // The page does not scroll sideways, the sheet lies within the
        // viewport, and nothing in it reaches past its edges. Content cut off
        // by an ancestor that clips (a truncated reason's text behind its
        // ellipsis) is not seen; the clipping ancestor itself is checked.
        // An ancestor that scrolls sideways does not count as clipping.
        const fit = await sheet.evaluate((e) => {
          const doc = document.scrollingElement ?? document.documentElement
          const r = e.getBoundingClientRect()
          const clipped = (c: Element) => {
            for (let p = c.parentElement; p && p !== e; p = p.parentElement) {
              if (['hidden', 'clip'].includes(getComputedStyle(p).overflowX)) return true
            }
            return false
          }
          const outside = [...e.querySelectorAll('*')]
            .filter((c) => {
              if (clipped(c)) return false
              const b = c.getBoundingClientRect()
              return b.width > 0 && (b.left < r.left - 0.5 || b.right > r.right + 0.5)
            })
            .map((c) => `${c.tagName.toLowerCase()}.${[...c.classList].join('.')}`)
          return { page: doc.scrollWidth - doc.clientWidth, inside: r.left >= 0 && r.right <= window.innerWidth, outside }
        })
        expect(fit, 'the page does not scroll sideways, the sheet fits the width').toEqual({ page: 0, inside: true, outside: [] })

        await page.evaluate(() => history.back())
        await expect(sheet).toBeHidden()
        await expect.poll(() => sheetEntry(page), 'the entry is gone').toBeUndefined()
        expect(page.url(), 'the URL is unchanged').toBe(url)

        problems.csp.push(...(await page.evaluate(() => (window as unknown as { __cspViolations: string[] }).__cspViolations)))
        expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
      })
    }
  }

  const closes: { how: string; close: (page: Page) => Promise<void> }[] = [
    { how: 'scrim', close: (page) => page.mouse.click(15, 400) },
    { how: 'close button', close: (page) => page.getByRole('dialog').getByRole('button', { name: 'Close' }).click() },
    { how: 'Escape', close: (page) => page.keyboard.press('Escape') },
  ]
  for (const { how, close } of closes) {
    test(`closes by ${how}@375`, async ({ page, baseURL }) => {
      const problems = await load(page, baseURL, pages[0]!.route, widths[0]!)
      const sheet = await openSheet(page)
      await close(page)
      await expect(sheet).toBeHidden()
      await expect.poll(() => sheetEntry(page), 'the entry is gone').toBeUndefined()
      // The focus is back on the Now strip (Decision 6).
      await expect(queueButton(page)).toBeFocused()
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }

  for (const size of [edgeWidths[2]!, widths[2]!]) {
    for (const { page: name, route, milestone } of pages) {
      test(`${name} page keeps the side panel and no button@${size.width}`, async ({ page, baseURL }) => {
        const problems = await load(page, baseURL, route, size)
        await expect(page.locator('main [data-panel-open]')).toHaveCount(0)
        const panel = page.locator('aside[data-project-panel]')
        await openHistory(panel)
        for (const heading of sections(milestone)) await expect(panel.getByRole('heading', { name: heading })).toBeVisible()
        expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
      })
    }
  }

  // The project's Cockpit, Milestones and Board beside the open panel: neither the
  // content column nor a scroller in it scrolls sideways, and the panel
  // itself does not either.
  for (const tab of ['milestones', 'cockpit', 'board'] as const) {
    test(`project ${tab} beside the panel does not scroll sideways@1180`, async ({ page, baseURL }, testInfo) => {
      const problems = await load(page, baseURL, routes.find((r) => r.name === (tab === 'milestones' ? 'stream-project-dark' : `stream-project-${tab}`))!, edgeWidths[2]!)
      const panel = page.locator('aside[data-project-panel]')
      await expect(panel).toBeVisible()
      if (tab === 'milestones') {
        // The paused queue entry: a short badge, the reason on a line of its own.
        const paused = page.locator('[data-queue-entry]').filter({ hasText: 'Payment providers' })
        await expect(paused.getByText('Paused', { exact: true })).toBeVisible()
        await expect(paused.locator('[data-queue-reason]')).toContainText('partial refunds')
        await expect(paused.locator('[data-queue-reason]')).not.toContainText('**')
      }
      const shot = join(testInfo.project.outputDir, '..', 'screenshots', `context-column-${tab}@1180.png`)
      await page.screenshot({ path: shot })
      await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
      const sideways = await page.locator('[data-context-layout]').evaluate((l) => {
        const over = (e: Element) => e.scrollWidth - e.clientWidth
        // What reaches past a box's content edge without a clipping box in
        // between: the innermost such elements, so a failure names them.
        const wide = (c: Element) => {
          const edge = c.getBoundingClientRect().left + c.clientLeft + c.clientWidth - parseFloat(getComputedStyle(c).paddingRight)
          const clipped = (e: Element) => {
            for (let p = e.parentElement; p && p !== c; p = p.parentElement) {
              if (getComputedStyle(p).overflowX !== 'visible') return true
            }
            return false
          }
          const hits = [...c.querySelectorAll('*')].filter((e) => !clipped(e) && e.getBoundingClientRect().right > edge + 0.5)
          return hits
            .filter((e) => !hits.some((h) => h !== e && e.contains(h)))
            .slice(0, 6)
            .map((e) => `${e.tagName.toLowerCase()}.${[...e.classList].join('.')} +${Math.round(e.getBoundingClientRect().right - edge)}px "${(e.textContent ?? '').trim().slice(0, 40)}"`)
        }
        const content = l.firstElementChild!
        const scrollers = [...content.querySelectorAll('.scroll')]
        const panel = l.querySelector('aside[data-project-panel]')!
        return {
          content: over(content),
          scrollers: scrollers.map(over).filter((d) => d > 0),
          panel: over(panel),
          wide: [content, ...scrollers, panel].filter((b) => over(b) > 0).flatMap(wide),
        }
      })
      expect(sideways, 'sideways scroll in px, and what is too wide').toEqual({ content: 0, scrollers: [], panel: 0, wide: [] })
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }
})

// The bottom bar on a phone (App.vue, docs/contributing/web-ui.md "Navigation"): Inbox with
// its count, Overview, Projects (the rail sheet) and Research with the
// feature on; aria-current on the section shown. It hides while a text field
// has the focus, and the pane's end stays above it. Tablet and desktop have
// none (`rail sheet stays the aside@…`).
test.describe('bottom bar', () => {
  const task = routes.find((r) => r.name === 'task')!
  const bar = (page: Page) => page.getByRole('navigation', { name: 'Sections' })

  async function open(page: Page, baseURL: string | undefined, route: Route, problems: Problems, features?: { features: Feature[] }) {
    await page.setViewportSize({ width: 375, height: 812 })
    // No fixed clock: Vue skips a bubbling handler attached at the event's
    // own Date.now(), which a frozen clock makes equal (rail sheet).
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    // Registered last, so it answers before the fixtures.
    if (features) await page.route('**/api/v1/features', (r) => r.fulfill({ status: 200, json: features }))
    await page.goto(route.path)
    await route.ready(page)
  }

  test('items navigate and Projects opens the rail sheet@375', async ({ page, baseURL }, testInfo) => {
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await open(page, baseURL, task, problems)
    const nav = bar(page)
    await expect(nav).toBeVisible()
    const count = String(inbox.items?.length ?? 0)
    expect(Number(count), 'the fixture has Inbox items').toBeGreaterThan(0)
    await expect(nav.getByRole('link', { name: `Inbox (${count})`, exact: true })).toBeVisible()
    // The task page is no section of the bar.
    await expect(nav.locator('[aria-current]')).toHaveCount(0)
    for (const item of await nav.locator('a, button').all()) {
      expect((await item.boundingBox())!.height, 'hit area').toBeGreaterThanOrEqual(44)
    }
    const shot = join(testInfo.project.outputDir, '..', 'screenshots', 'bottom-bar@375.png')
    await page.screenshot({ path: shot })
    await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })

    for (const { name, url, route } of [
      { name: /^Inbox/, url: /\/inbox$/, route: 'inbox' },
      { name: 'Overview', url: /:\d+\/$/, route: 'overview' },
      { name: 'Metrics', url: /\/metrics$/, route: 'metrics' },
      { name: 'Research', url: /\/research$/, route: 'researches' },
    ]) {
      const link = nav.getByRole('link', { name })
      await link.click()
      await expect(page).toHaveURL(url)
      await routes.find((r) => r.name === route)!.ready(page)
      await expect(link).toHaveAttribute('aria-current', 'page')
      await expect(nav.locator('[aria-current]')).toHaveCount(1)
    }
    // A research's own page is in the Research section too.
    await page.locator('main').getByRole('link', { name: 'payments-news' }).first().click()
    await expect(page).toHaveURL(/\/research\/research\/payments-news$/)
    await expect(nav.getByRole('link', { name: 'Research' })).toHaveAttribute('aria-current', 'page')

    const projects = nav.getByRole('button', { name: 'Projects' })
    await expect(projects).toHaveAttribute('aria-expanded', 'false')
    await projects.click()
    const sheet = page.getByRole('dialog')
    await expect(sheet.getByRole('link', { name: /^shop/ })).toBeVisible()
    await page.keyboard.press('Escape')
    await expect(sheet).toBeHidden()
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  test('Research is absent without the feature@375', async ({ page, baseURL }) => {
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    const overview = routes.find((r) => r.name === 'overview')!
    await open(page, baseURL, overview, problems, { features: features.features.filter((f) => f.name !== 'research') })
    const nav = bar(page)
    await expect(nav.getByRole('link', { name: 'Overview' })).toHaveAttribute('aria-current', 'page')
    await expect(nav.getByRole('link')).toHaveText([/Inbox/, 'Overview', 'Metrics'])
    await expect(nav.getByRole('button')).toHaveText(['Projects'])
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  test('Metrics is absent without the history feature@375', async ({ page, baseURL }) => {
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    const overview = routes.find((r) => r.name === 'overview')!
    await open(page, baseURL, overview, problems, { features: features.features.filter((f) => f.name !== 'history') })
    await expect(bar(page).getByRole('link')).toHaveText([/Inbox/, 'Overview', 'Research'])
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  test('the end of a long page stays above the bar@375', async ({ page, baseURL }, testInfo) => {
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    // The issue page: the task's Overview, then the issue's stream.
    await open(page, baseURL, routes.find((r) => r.name === 'issue')!, problems)
    await page.waitForLoadState('networkidle')
    await page.evaluate(() => window.scrollTo(0, document.scrollingElement!.scrollHeight))
    const seen = await page.evaluate(() => {
      const top = document.querySelector('nav.bottombar')!.getBoundingClientRect().top
      // The view's root, then down its last visible children to a leaf.
      const view = document.querySelector('main')!.lastElementChild!
      let last: Element = view
      for (;;) {
        const next = [...last.children].filter((c) => c.getBoundingClientRect().height > 0).at(-1)
        if (!next) break
        last = next
      }
      return {
        long: document.scrollingElement!.scrollHeight > 2 * innerHeight,
        view: view.getBoundingClientRect().bottom,
        last: last.getBoundingClientRect().bottom,
        top,
      }
    })
    const shot = join(testInfo.project.outputDir, '..', 'screenshots', 'bottom-bar-end@375.png')
    await page.screenshot({ path: shot })
    await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
    expect(seen.long, 'the page is long').toBe(true)
    expect(seen.view, 'the view ends above the bar').toBeLessThanOrEqual(seen.top + 0.5)
    expect(seen.last, 'its last element ends above the bar').toBeLessThanOrEqual(seen.top + 0.5)
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  test('the issue page shows the tier and its reason as text@375', async ({ page, baseURL }) => {
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await open(page, baseURL, routes.find((r) => r.name === 'issue')!, problems)
    const tier = page.locator('main [data-issue-tier]')
    await expect(tier.locator('[data-tier]')).toHaveText('Tier balanced · claude-sonnet-5-5 · high')
    await expect(tier).toContainText('New logic in one package with <b>some</b> edge cases.')
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  test('hides while the pilot composer has the focus@375', async ({ page, baseURL }, testInfo) => {
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await open(page, baseURL, pilotRoute, problems)
    const nav = bar(page)
    await expect(nav).toBeVisible()
    const composer = page.getByPlaceholder('Message the pilot…')
    await composer.focus()
    await expect(nav).toBeHidden()
    const shot = join(testInfo.project.outputDir, '..', 'screenshots', 'bottom-bar-typing@375.png')
    await page.screenshot({ path: shot })
    await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
    await composer.blur()
    await expect(nav).toBeVisible()
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })
})

// Landmarks, the skip link, focus on the new page's h1 and the tab title
// (R2, Decisions 3 and 4 of docs/specs/desk-accessible.spec.md).
test.describe('landmarks and route focus', () => {
  const overview = routes.find((r) => r.name === 'overview')!
  const metrics = routes.find((r) => r.name === 'metrics')!
  const project = routes.find((r) => r.name === 'stream-project-cockpit')!
  const milestone = routes.find((r) => r.name === 'stream-milestone-issues')!
  const sizes = [
    { width: 375, height: 812 },
    { width: 1280, height: 800 },
  ]

  async function load(page: Page, baseURL: string | undefined, route: Route, size: { width: number; height: number }) {
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize(size)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    await page.goto(route.path)
    await route.ready(page)
    return problems
  }

  // Two frames: whatever useRouteFocus would do after a navigation is done.
  const frames = (page: Page) =>
    page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))))

  // The h1 has focus and names the tab, after the Inbox count.
  async function landedOn(page: Page) {
    const h1 = page.locator('main h1')
    await expect(h1).toBeFocused()
    const text = await h1.evaluate((e) => e.textContent!.replace(/\s+/g, ' ').trim())
    expect(text).not.toBe('')
    await expect(page).toHaveTitle(`(${inbox.items.length}) ${text} · Desk`)
  }

  for (const size of sizes) {
    test(`the first Tab focuses Skip to content, Enter moves to main@${size.width}`, journeyAt(size.width), async ({ page, baseURL }) => {
      const problems = await load(page, baseURL, overview, size)
      const url = page.url()
      await page.keyboard.press('Tab')
      const skip = page.getByRole('link', { name: 'Skip to content' })
      await expect(skip).toBeFocused()
      expect((await skip.boundingBox())!.height, 'shown while focused').toBeGreaterThanOrEqual(44)
      await page.keyboard.press('Enter')
      await expect(page.locator('main')).toBeFocused()
      expect(page.url(), 'no hash, no navigation').toBe(url)
      await expect(page.locator('#main')).toHaveCount(1)
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })

    test(`a tab switch keeps focus on the tab@${size.width}`, async ({ page, baseURL }) => {
      const problems = await load(page, baseURL, milestone, size)
      const tab = page.locator('main').getByRole('navigation', { name: 'View' }).getByRole('link', { name: 'Metrics' })
      await tab.focus()
      await page.keyboard.press('Enter')
      await expect(page).toHaveURL(/\?tab=metrics$/)
      await expect(page.locator('main').getByText(milestoneReady.metrics).first()).toBeVisible()
      await frames(page)
      await expect(tab).toBeFocused()
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }

  test('a sidebar link lands on the new page h1@1280', async ({ page, baseURL }) => {
    const problems = await load(page, baseURL, overview, { width: 1280, height: 800 })
    await expect(page).toHaveTitle(/^\(\d+\) .+ · Desk$/)
    await page.locator('.rail').getByRole('link', { name: /^shop/ }).click()
    // No ?tab=: the project's first tab, Milestones.
    await expect(page).toHaveURL(/\/projects\/team-a\/shop$/)
    await projectMilestonesReady(page)
    await landedOn(page)
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  test('a bottom bar link lands on the new page h1@375', async ({ page, baseURL }) => {
    const problems = await load(page, baseURL, overview, { width: 375, height: 812 })
    await page.getByRole('navigation', { name: 'Sections' }).getByRole('link', { name: 'Metrics' }).click()
    await expect(page).toHaveURL(/\/metrics$/)
    await expect(page.locator('main').getByText('Research counted since').first()).toBeVisible()
    await landedOn(page)
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  for (const route of [project, milestone, metrics]) {
    test(`landmarks on ${route.name}@1280`, async ({ page, baseURL }) => {
      const problems = await load(page, baseURL, route, { width: 1280, height: 800 })
      await expect(page.getByRole('navigation', { name: 'Main', exact: true })).toBeVisible()
      await expect(page.getByRole('main')).toHaveCount(1)
      await expect(page.getByRole('banner'), 'no top bar at desktop width').toHaveCount(0)
      await expect(page.getByRole('navigation', { name: 'Sections' })).toHaveCount(0)
      // A column on the project page; the milestone route is its Issues
      // tab, whose table takes the full width, so its panel is a sheet
      // (ContextLayout; the Cockpit's column: e2e/milestone-panel.spec.ts).
      await expect(page.getByRole('complementary', { name: 'Now & next', exact: true })).toHaveCount(route === project ? 1 : 0)
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })

    test(`landmarks on ${route.name}@375`, async ({ page, baseURL }) => {
      const problems = await load(page, baseURL, route, { width: 375, height: 812 })
      await expect(page.getByRole('banner')).toHaveCount(1)
      await expect(page.getByRole('navigation', { name: 'Sections' })).toBeVisible()
      await expect(page.getByRole('main')).toHaveCount(1)
      await expect(page.getByRole('navigation', { name: 'Main', exact: true }), 'in the closed rail sheet').toHaveCount(0)
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }

  // The Now strip (#821) opens it, named "Now & next: <counts>".
  test('the milestone page panel sheet is the Now & next landmark@760', async ({ page, baseURL }) => {
    const problems = await load(page, baseURL, milestone, { width: 760, height: 1024 })
    await expect(page.getByRole('complementary', { name: 'Now & next' }), 'closed').toHaveCount(0)
    await page.locator('main').getByRole('button', { name: /^Now & next: / }).click()
    const sheet = page.getByRole('dialog', { name: 'Now & next' })
    await expect(sheet.getByRole('complementary', { name: 'Now & next' })).toBeVisible()
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  // The focus ring (Decision 6): Nuxt UI's controls draw theirs in --focus,
  // not in a tint of their own colour. Focus moved by script after a Tab
  // counts as keyboard focus, so :focus-visible matches.
  test('Nuxt UI controls show the --focus ring@1280', async ({ page, baseURL }) => {
    const problems = await load(page, baseURL, routes.find((r) => r.name === 'research-new')!, { width: 1280, height: 800 })
    const main = page.locator('main')
    const focus = await page.evaluate(() => {
      const probe = document.body.appendChild(document.createElement('span'))
      probe.style.color = 'var(--focus)'
      const c = getComputedStyle(probe).color
      probe.remove()
      return c
    })
    const controls = [
      { name: 'UButton', control: page.locator('.rail').getByRole('button', { name: /^Search/ }) },
      { name: 'UInput', control: main.getByRole('textbox', { name: 'Topics' }) },
      { name: 'UTextarea', control: main.getByRole('textbox', { name: 'Question' }) },
      { name: 'USelect', control: main.getByRole('combobox', { name: 'View' }) },
    ]
    for (const { name, control } of controls) {
      await page.keyboard.press('Tab')
      await control.focus()
      // After the colour transition: during it the colour is a mix.
      const ring = await control.evaluate(async (e) => {
        await Promise.all(e.getAnimations().map((a) => a.finished))
        const s = getComputedStyle(e)
        return { visible: e.matches(':focus-visible'), color: s.outlineColor, style: s.outlineStyle, width: parseFloat(s.outlineWidth) }
      })
      expect(ring, `${name} ring`).toEqual({ visible: true, color: focus, style: 'solid', width: expect.any(Number) })
      expect(ring.width, `${name} ring width`).toBeGreaterThanOrEqual(2)
    }
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  // A dialog opened by v-model (Restart run): Escape closes it, the focus
  // goes back to its opener, and the history entry it pushed is gone.
  for (const size of sizes) {
    test(`a dialog closed by Escape gives the focus back to its opener@${size.width}`, async ({ page, baseURL }) => {
      const problems = await load(page, baseURL, routes.find((r) => r.name === 'task')!, size)
      // By attribute: the open dialog hides the page from the accessibility tree.
      const opener = page.locator('main [data-restart-run]')
      await opener.focus()
      await page.keyboard.press('Enter')
      const dialog = page.getByRole('dialog', { name: 'Restart the run?' })
      await expect(dialog).toBeVisible()
      await expect(opener, 'the dialog has the focus').not.toBeFocused()
      await page.keyboard.press('Escape')
      await expect(dialog).toBeHidden()
      await expect(opener).toBeFocused()
      await expect.poll(() => page.evaluate(() => (history.state as Record<string, unknown> | null)?.__sheet), 'the entry is gone').toBeUndefined()
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }
})

// Reduced motion (Decision 10): with the system setting on, a sheet opens
// without a transition or a running animation, and still closes and
// unmounts (Reka's Presence waits for animationend, which a 0s animation
// fires).
test.describe('reduced motion', () => {
  test.use({ reducedMotion: 'reduce' })

  test('the context sheet opens without motion and still unmounts@375', async ({ page, baseURL }) => {
    const route = routes.find((r) => r.name === 'stream-project-cockpit')!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width: 375, height: 812 })
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    await page.goto(route.path)
    await route.ready(page)
    await page.locator('main [data-stream-head] [data-now-strip]').click()
    const sheet = page.getByRole('dialog', { name: 'Now & next' })
    await expect(sheet).toBeVisible()
    const motion = await sheet.evaluate((e) => ({
      transitions: [e, ...e.querySelectorAll('*')].flatMap((c) => getComputedStyle(c).transitionDuration.split(', ')).filter((d) => d !== '0s'),
      running: document.getAnimations().filter((a) => a.playState === 'running').length,
    }))
    expect(motion, 'transition durations other than 0s, running animations').toEqual({ transitions: [], running: 0 })
    await page.keyboard.press('Escape')
    await expect(page.getByRole('dialog')).toHaveCount(0)
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })
})

// Task tabs (R10, decision 11): the task page and the issue page open on
// Overview with the last run's summary first and the open questions' count
// on the tab; every tab is one tap away and lives in ?tab=; an old
// #live-transcript link opens Live.
test.describe('task tabs', () => {
  const openQuestions = (refundsResponse.prompts ?? []).filter((p) => p.kind === 'needsInput' && (!p.state || p.state === 'open')).length

  for (const pageName of ['task', 'issue'] as const) {
    for (const { width, height } of [widths[0]!, widths[2]!]) {
      test(`${pageName} tabs, badge and summary first@${width}`, async ({ page, baseURL }, testInfo) => {
        const route = routes.find((r) => r.name === pageName)!
        const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
        await page.setViewportSize({ width, height })
        await page.clock.setFixedTime(now)
        await watch(page, new URL(baseURL ?? '').origin, problems)
        await mockAPI(page, route, problems)
        await page.goto(route.path)
        await route.ready(page)

        // The header (decision 4, D627-P1): the phase once, as eyebrow; the
        // meta line (D319-P1) has the current step · last result · last
        // activity, above the tabs. It wraps, never wider than the page; on
        // a phone the long step is clamped and opens on tap. No other line
        // repeats the status.
        await expect(page.locator('main [data-task-status]')).toHaveText('Idle')
        await expect(page.locator('main [data-health-line]')).toHaveCount(0)
        const status = page.locator('main [data-status-line]')
        await expect(status).toBeVisible()
        await expect(status).toContainText(/Waiting for an answer on refunds.*currency.*·\s*last run NeedsInput\s*·\s*active \S/)
        await expect(status).not.toContainText('Idle')
        await expect(status).not.toContainText(/\b0 restarts/)
        expect(await status.evaluate((e) => e.scrollWidth <= e.clientWidth), 'the status line wraps').toBe(true)
        const step = status.getByRole('button')
        if (width < 760) {
          await expect(step).toHaveAttribute('aria-expanded', 'false')
          await step.click()
          await expect(step).toHaveAttribute('aria-expanded', 'true')
          await step.click()
        }
        expect(
          await page.locator('main').evaluate((main) => {
            const s = main.querySelector('[data-status-line]')!
            const nav = main.querySelector('nav[aria-label="Task"]')!
            return !!(s.compareDocumentPosition(nav) & Node.DOCUMENT_POSITION_FOLLOWING)
          }),
          'the status line comes before the tabs',
        ).toBe(true)

        const strip = page.locator('main').getByRole('navigation', { name: 'Task' })
        await expect(strip.getByRole('link')).toHaveText(taskTabs.map((t) => new RegExp(`^${t.label}`)))
        const overview = strip.getByRole('link', { name: /^Overview/ })
        await expect(overview).toHaveAttribute('aria-current', 'page')
        expect(openQuestions, 'the fixture has an open question').toBeGreaterThan(0)
        // The count is the item's badge, a separate element after the label.
        await expect(overview).toHaveText(new RegExp(`^Overview\\s*${openQuestions}$`))
        await expect(overview.locator('[data-slot="linkTrailing"]')).toHaveText(String(openQuestions))
        // The stat tiles open Overview (R6), then the summary; the task's
        // banners sit below the tabs, never between header and tabs.
        const order = await page.locator('main').evaluate((main) => {
          const nav = main.querySelector('nav[aria-label="Task"]')!
          const after = (sel: string) => [...main.querySelectorAll(sel)].every((e) => !!(nav.compareDocumentPosition(e) & Node.DOCUMENT_POSITION_FOLLOWING))
          const figures = main.querySelector('[data-task-figures]')
          let next = nav.nextElementSibling
          while (next?.matches('[data-task-alert]')) next = next.nextElementSibling
          // The tab's content sits in its swipe surface and track.
          if (next?.matches('[data-swipe-tabs]')) next = next.firstElementChild?.firstElementChild ?? null
          return { first: next === figures, alerts: after('[data-task-alert]') }
        })
        expect(order, 'tiles first on Overview, alerts below the tabs').toEqual({ first: true, alerts: true })
        await expect(page.locator(`main [data-task-figures] ~ section > ${pageName === 'task' ? 'h2' : 'h3'}`).first()).toHaveText('Summary of the last run')

        for (const t of taskTabs.slice(1)) {
          await strip.getByRole('link', { name: t.label, exact: true }).click()
          await expect(page).toHaveURL(new RegExp(`[?&]tab=${t.id}$`))
          await expect(page.locator('main').getByText(taskReady[t.id]).first()).toBeVisible()
          await expect(strip.locator('[aria-current="page"]')).toHaveText(t.label)
          await expect(page.locator('main').getByText('Summary of the last run')).toHaveCount(0)
        }
        await overview.click()
        await expect(page).not.toHaveURL(/[?&]tab=/)
        await expect(page.locator('main').getByText('Summary of the last run')).toBeVisible()

        const shot = join(testInfo.project.outputDir, '..', 'screenshots', `task-tabs-${pageName}@${width}.png`)
        await page.screenshot({ path: shot })
        await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
        expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
      })
    }

    test(`${pageName} #live-transcript opens Live@375`, async ({ page, baseURL }) => {
      const route = routes.find((r) => r.name === pageName)!
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize({ width: 375, height: 812 })
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, route, problems)
      await page.goto(`${route.path}#live-transcript`)
      const strip = page.locator('main').getByRole('navigation', { name: 'Task' })
      await expect(strip.getByRole('link', { name: 'Live', exact: true })).toHaveAttribute('aria-current', 'page')
      await expect(page.locator('#live-transcript')).toContainText(taskReady.live)
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })

    // The Details tab went into Overview (R6): an old ?tab=details link
    // opens Overview, its stat tiles first, and no tab is named Details.
    test(`${pageName} ?tab=details opens Overview@375`, async ({ page, baseURL }) => {
      const route = routes.find((r) => r.name === pageName)!
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize({ width: 375, height: 812 })
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, route, problems)
      await page.goto(`${route.path}?tab=details`)
      const strip = page.locator('main').getByRole('navigation', { name: 'Task' })
      await expect(strip.getByRole('link', { name: /^Overview/ })).toHaveAttribute('aria-current', 'page')
      await expect(strip.getByRole('link', { name: /^Details/ })).toHaveCount(0)
      await expect(page.locator('main [data-task-figures]')).toBeVisible()
      await expect(page.locator('main').getByText(taskReady.overview).first()).toBeVisible()
      await expect(page.locator('main').getByText('shop-281-implement-ws')).toBeVisible()
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })

    // The Chat tab is gone (R18 of "Desk: the Cockpit"): the pilot is the
    // only chat. An old ?tab=chat link opens Overview, which keeps the
    // GitLab conversation; the restart button still posts its command.
    test(`${pageName} has no Chat tab, ?tab=chat opens Overview@1280`, journeyAt(1280), async ({ page, baseURL }) => {
      const route = routes.find((r) => r.name === pageName)!
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize({ width: 1280, height: 800 })
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, route, problems)
      const posts: unknown[] = []
      await page.route(/\/api\/v1\/projects\/team-a\/shop\/tasks\/[^/]+\/chat$/, async (r) => {
        if (r.request().method() !== 'POST') return r.fallback()
        posts.push(r.request().postDataJSON())
        return r.fulfill({ status: 201, json: { id: 77 } })
      })
      await page.goto(`${route.path}?tab=chat`)
      const strip = page.locator('main').getByRole('navigation', { name: 'Task' })
      await expect(strip.getByRole('link', { name: /^Overview/ })).toHaveAttribute('aria-current', 'page')
      await expect(strip.getByRole('link', { name: /^Chat/ })).toHaveCount(0)
      await expect(page.locator('main').getByText(taskReady.overview).first()).toBeVisible()
      await expect(page.locator('main').getByRole('heading', { name: 'Conversation', exact: true })).toBeVisible()
      await expect(page.getByPlaceholder('Message the agent…')).toHaveCount(0)

      await page.locator('main [data-restart-run]').click()
      const dialog = page.getByRole('dialog', { name: 'Restart the run?' })
      await dialog.getByRole('button', { name: /^Restart/ }).click()
      await expect.poll(() => posts.length).toBe(1)
      expect(posts[0]).toMatchObject({ body: JSON.stringify({ cmd: 'restart' }), kind: 'command' })
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }
})

// Block markdown (R8, decision 7): the run summary and a conversation note
// render as markdown, no literal asterisks.
test.describe('block markdown', () => {
  for (const { width, height } of [widths[0]!, widths[2]!]) {
    test(`task summary and note render markdown@${width}`, async ({ page, baseURL }, testInfo) => {
      const route = routes.find((r) => r.name === 'task')!
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize({ width, height })
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, route, problems)
      await page.goto(route.path)
      await route.ready(page)

      // The summary's box follows its heading (TaskBody.vue, Overview).
      const summary = page
        .locator('main section')
        .filter({ has: page.getByRole('heading', { name: 'Summary of the last run', exact: true }) })
        .locator('.card')
        .first()
      await expect(summary.locator('strong').first()).toHaveText('full refunds')
      expect(await summary.locator('li').count(), 'a list').toBeGreaterThan(1)
      await expect(summary).not.toContainText('**')

      const note = page.locator('main .md').filter({ hasText: 'partial refunds' }).filter({ has: page.locator('strong') }).first()
      await expect(note.locator('strong').first()).toBeVisible()
      await expect(note).not.toContainText('**')

      const shot = join(testInfo.project.outputDir, '..', 'screenshots', `markdown-task@${width}.png`)
      await page.screenshot({ path: shot, fullPage: true })
      await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }
})

// Inline markdown (R9, decision 7): one-line agent and human text keeps
// strong and code, shows no literal asterisks, and nests no link in a link.
test.describe('inline markdown', () => {
  for (const { width, height } of [widths[0]!, widths[2]!]) {
    for (const name of ['inbox', 'stream-project-dark']) {
      test(`${name} shows no literal ** and no nested links@${width}`, async ({ page, baseURL }, testInfo) => {
        const route = routes.find((r) => r.name === name)!
        const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
        await page.setViewportSize({ width, height })
        await page.clock.setFixedTime(now)
        await watch(page, new URL(baseURL ?? '').origin, problems)
        await mockAPI(page, route, problems)
        await page.goto(route.path)
        await route.ready(page)

        const scope = page.locator('main')
        await expect(scope.locator('.md-inline strong').first()).toBeVisible()
        await expect(scope).not.toContainText('**')
        expect(await page.evaluate(() => document.querySelectorAll('a a').length), 'nested links').toBe(0)

        const shot = join(testInfo.project.outputDir, '..', 'screenshots', `inline-markdown-${name}@${width}.png`)
        await page.screenshot({ path: shot, fullPage: true })
        await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
        expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
      })
    }
  }
})

// The composer (Composer.vue, R11): one component for the task's chat and
// the milestone Cockpit's notes (cockpit-composer.spec.ts). Typing and Ctrl+Enter or Send post the body
// the callers built; on a phone the text is 16 px, Send at least 44 px, and
// the chat composer stays at the bottom of the screen, above the bottom bar
// or the keyboard (--keyboard-inset).
test.describe('composer', () => {
  // captured answers POSTs to paths matching re and keeps their URLs and
  // bodies; registered after mockAPI, so it answers first.
  async function capture(page: Page, re: RegExp, json: unknown) {
    const seen: { path: string; body: unknown }[] = []
    await page.route(
      (url) => re.test(url.pathname),
      async (r) => {
        if (r.request().method() !== 'POST') return r.fallback()
        seen.push({ path: new URL(r.request().url()).pathname, body: r.request().postDataJSON() })
        return r.fulfill({ status: 200, json })
      },
    )
    return seen
  }

  async function open(page: Page, baseURL: string | undefined, name: string, size: { width: number; height: number }) {
    const route = [...routes, pilotRoute].find((r) => r.name === name)!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize(size)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    return { route, problems }
  }

  async function touchSizes(box: ReturnType<Page['locator']>, phone: boolean) {
    const text = box.locator('textarea')
    const send = box.getByRole('button', { name: 'Send' })
    const font = await text.evaluate((e) => parseFloat(getComputedStyle(e).fontSize))
    const h = (await send.boundingBox())!.height
    if (phone) {
      expect(font, 'textarea font size').toBe(16)
      expect(h, 'Send height').toBeGreaterThanOrEqual(44)
    } else {
      expect(font, 'textarea font size on a desktop').toBeLessThan(16)
    }
  }

  for (const size of [widths[0]!, widths[2]!]) {
    const phone = size.width < 760

    test(`pilot chat sends a message@${size.width}`, journeyAt(size.width), async ({ page, baseURL }, testInfo) => {
      const { route, problems } = await open(page, baseURL, 'stream-milestone-pilot', size)
      const posts = await capture(page, /\/api\/v1\/projects\/team-a\/shop\/tasks\/[^/]+\/chat$/, { id: 99 })
      await page.goto(route.path)
      await route.ready(page)

      const text = page.getByPlaceholder('Message the pilot…')
      const composer = page.locator('.composer.chat')
      await touchSizes(composer, phone)
      await expect(composer.getByRole('button', { name: 'Send' })).toBeDisabled()
      await text.fill('  Keep the refund reasons short.  ')
      const shot = join(testInfo.project.outputDir, '..', 'screenshots', `composer-chat@${size.width}.png`)
      await page.screenshot({ path: shot })
      await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
      await composer.getByRole('button', { name: 'Send' }).click()

      await expect(text).toHaveValue('')
      expect(posts).toHaveLength(1)
      expect(posts[0]!.path).toBe('/api/v1/projects/team-a/shop/tasks/shop-m14-pilot/chat')
      expect(posts[0]!.body).toEqual({ body: 'Keep the refund reasons short.', clientKey: expect.any(String), kind: 'message' })

      // Ctrl+Enter sends too, with a new key.
      await text.fill('And link the issue.')
      await text.press('Control+Enter')
      await expect(text).toHaveValue('')
      expect(posts).toHaveLength(2)
      expect(posts[1]!.body).toMatchObject({ body: 'And link the issue.', kind: 'message' })
      expect((posts[1]!.body as { clientKey: string }).clientKey).not.toBe((posts[0]!.body as { clientKey: string }).clientKey)
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })

    test(`pilot chat keeps the draft and shows the error of a failed send@${size.width}`, async ({ page, baseURL }) => {
      const { route, problems } = await open(page, baseURL, 'stream-milestone-pilot', size)
      const keys: string[] = []
      await page.route(/\/api\/v1\/projects\/team-a\/shop\/tasks\/[^/]+\/chat$/, async (r) => {
        if (r.request().method() !== 'POST') return r.fallback()
        keys.push((r.request().postDataJSON() as { clientKey: string }).clientKey)
        return r.fulfill({ status: 429, json: { error: 'slow down' } })
      })
      await page.goto(route.path)
      await route.ready(page)
      const text = page.getByPlaceholder('Message the pilot…')
      await text.fill('Retry me')
      await text.press('Control+Enter')
      await expect(page.locator('main').getByText('Too many messages; try again in a minute.')).toBeVisible()
      // The failed send is announced at once, as an error (src/ui/useAnnounce.ts).
      await expect(page.locator('[data-announce=assertive]')).toHaveText('Too many messages; try again in a minute.')
      await expect(text).toHaveValue('Retry me')
      // A reload restores the draft, and the retry sends the same key.
      await page.reload()
      await route.ready(page)
      await expect(text).toHaveValue('Retry me')
      await page.locator('.composer.chat').getByRole('button', { name: 'Send' }).click()
      await expect(page.locator('main').getByText('Too many messages; try again in a minute.')).toBeVisible()
      expect(keys).toHaveLength(2)
      expect(keys[1]).toBe(keys[0])
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }

  // The Cockpit's composer is its first part and scrolls with the page,
  // on phones too ("Desk: the Cockpit newest first by issue", R3).
  test('chat composer is the top of the Cockpit and scrolls with the page@375', async ({ page, baseURL }, testInfo) => {
    const { route, problems } = await open(page, baseURL, 'stream-milestone-pilot', widths[0]!)
    await page.goto(route.path)
    await route.ready(page)
    const composer = page.locator('main [data-cockpit-composer]')
    await page.evaluate(() => window.scrollTo(0, 0))
    const cockpitTop = await page.locator('main [data-cockpit]').evaluate((e) => e.getBoundingClientRect().top)
    expect((await composer.boundingBox())!.y, 'first in the Cockpit').toBeLessThanOrEqual(cockpitTop + 0.5)
    expect(await composer.evaluate((e) => getComputedStyle(e).position), 'not sticky').toBe('static')
    const shot = join(testInfo.project.outputDir, '..', 'screenshots', 'composer-top@375.png')
    await page.screenshot({ path: shot })
    await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })
})

// The prompt card (PromptCard.vue, R11): one component, full on the task
// page and the milestone's Needs you tab, one line in the stream. An option, the
// text box and the compact card's recommended option post an answer command
// to the prompt's target task's chat; the card then waits for the reply. On
// a phone the option buttons and Send are at least 44 px and the text 16 px.
test.describe('prompt card', () => {
  const chatPath = `/api/v1/projects/team-a/shop/tasks/${refundsPrompt.target.task}/chat`

  async function open(page: Page, baseURL: string | undefined, name: string, size: { width: number; height: number }) {
    const route = routes.find((r) => r.name === name)!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize(size)
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    // Registered after mockAPI, so it answers the POSTs first.
    const posts: unknown[] = []
    await page.route(
      (url) => url.pathname === chatPath,
      async (r) => {
        if (r.request().method() !== 'POST') return r.fallback()
        posts.push(r.request().postDataJSON())
        return r.fulfill({ status: 200, json: { id: 991 } })
      },
    )
    await page.goto(route.path)
    await route.ready(page)
    return { problems, posts }
  }

  async function shoot(page: Page, testInfo: { project: { outputDir: string }; attach: (n: string, o: { path: string; contentType: string }) => Promise<void> }, name: string) {
    const shot = join(testInfo.project.outputDir, '..', 'screenshots', `${name}.png`)
    await page.screenshot({ path: shot, fullPage: true })
    await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
  }

  async function noSidewaysScroll(page: Page) {
    const overflow = await page.evaluate(() => {
      const doc = document.scrollingElement ?? document.documentElement
      const main = document.querySelector('main')!
      return { page: doc.scrollWidth - doc.clientWidth, pane: main.scrollWidth - main.clientWidth }
    })
    expect(overflow, 'sideways scroll in px').toEqual({ page: 0, pane: 0 })
  }

  const command = (cmd: Record<string, string>) => ({ body: JSON.stringify(cmd), clientKey: expect.any(String), kind: 'command' })

  for (const size of [widths[0]!, widths[2]!]) {
    const phone = size.width < 760

    test(`task page answers with an option@${size.width}`, async ({ page, baseURL }, testInfo) => {
      const { problems, posts } = await open(page, baseURL, 'task', size)
      const card = page.locator(`#prompt-${refundsPrompt.id}`)
      const option = card.getByRole('button', { name: 'Split across captures', exact: true })
      await expect(option).toBeVisible()
      if (phone) {
        expect((await option.boundingBox())!.height, 'option height').toBeGreaterThanOrEqual(44)
        expect(await card.locator('textarea').evaluate((e) => parseFloat(getComputedStyle(e).fontSize)), 'text size').toBe(16)
      }
      await expect(card.locator('.md strong').first()).toHaveText('partial refund')
      await noSidewaysScroll(page)
      await shoot(page, testInfo, `prompt-card-task@${size.width}`)

      await option.click()
      await expect(card.getByText('✓ Split across captures · sending…')).toBeVisible()
      await expect(card.getByRole('button', { name: 'Refuse above one capture', exact: true })).toHaveCount(0)
      expect(posts).toEqual([command({ cmd: 'answer', prompt: refundsPrompt.id, option: 'split' })])

      // The answered card of the same task shows who answered, read-only.
      const closed = page.locator('#prompt-p-281-0')
      await expect(closed.getByText('Answered by jo in the Desk: The order currency')).toBeVisible()
      await expect(closed.getByRole('button')).toHaveCount(0)
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })

    test(`the Cockpit answers in free text@${size.width}`, async ({ page, baseURL }, testInfo) => {
      const { problems, posts } = await open(page, baseURL, 'stream-milestone-cockpit', size)
      const card = page.locator(`#prompt-${refundsPrompt.id}`)
      const text = card.getByRole('textbox', { name: `Answer ${refundsPrompt.id} in your words` })
      const send = card.getByRole('button', { name: 'Send', exact: true })
      await expect(send).toBeDisabled()
      if (phone) expect((await send.boundingBox())!.height, 'Send height').toBeGreaterThanOrEqual(44)
      await text.fill('  Split, but never more than three captures.  ')
      await noSidewaysScroll(page)
      await shoot(page, testInfo, `prompt-card-pilot@${size.width}`)
      await send.click()

      await expect(card.getByText(/✓ .+ · (sending…|sent)/)).toBeVisible()
      await expect(text).toHaveCount(0)
      expect(posts).toEqual([command({ cmd: 'answer', prompt: refundsPrompt.id, text: 'Split, but never more than three captures.' })])
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })

    test(`stream shows a prompt as one line without buttons@${size.width}`, async ({ page, baseURL }, testInfo) => {
      const { problems, posts } = await open(page, baseURL, 'stream-milestone-cockpit', size)
      // The prompt.posted row of the Cockpit's stream (e2e/fixtures/overview.ts): the
      // question from status, its state and a link to the card (R9).
      const stream = page.locator('main [data-cockpit-stream]')
      await expect(stream.locator(`[data-prompt="${refundsPrompt.id}"]`)).toHaveCount(0)
      const row = stream.locator('.ev [data-prompt-row]')
      await expect(row).toHaveCount(1)
      await expect(row.locator('.md-inline strong')).toHaveText('partial refund')
      await expect(row.getByText('open', { exact: true })).toBeVisible()
      const link = row.getByRole('link', { name: `${refundsPrompt.id} asked:` })
      await expect(link).toHaveAttribute('href', `/projects/team-a/shop/milestones/14?tab=cockpit#prompt-${refundsPrompt.id}`)
      if (phone) expect((await link.boundingBox())!.height, 'link height').toBeGreaterThanOrEqual(44)
      await expect(row.getByRole('button')).toHaveCount(0)
      await noSidewaysScroll(page)
      await shoot(page, testInfo, `prompt-row-stream@${size.width}`)

      // The link opens the tab that holds the card.
      await link.click()
      await expect(page.locator(`#prompt-${refundsPrompt.id}`)).toBeVisible()
      expect(posts).toEqual([])
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }
})

// The note thread (NoteThread.vue, R11): one renderer for the task page's
// conversation and the stream's threads. The conversation shows every note
// of the picked issue or MR and posts a comment; the stream's thread shows
// the last three notes and "N earlier" for the rest. On a phone the tabs,
// the commands, Post and "earlier" are at least 44 px.
test.describe('note thread', () => {
  async function minHeight(loc: ReturnType<Page['locator']>) {
    let min = Infinity
    for (const b of await loc.all()) min = Math.min(min, (await b.boundingBox())!.height)
    return min
  }

  for (const size of [widths[0]!, widths[2]!]) {
    const phone = size.width < 760

    test(`conversation shows the notes and posts a comment@${size.width}`, async ({ page, baseURL }, testInfo) => {
      const route = routes.find((r) => r.name === 'task')!
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize(size)
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, route, problems)
      const posts: unknown[] = []
      const refusal = 'Commands from the Desk comment box are posted as the bot and ignored. Use the buttons or comment in GitLab as yourself.'
      await page.route(
        (url) => url.pathname.endsWith('/tasks/shop-281-implement/notes'),
        async (r) => {
          const post = r.request().postDataJSON()
          posts.push(post)
          // With the bot's token: Desk commands are sent, others refused.
          if (post.body === '/agent pause') return r.fulfill({ status: 400, json: { error: refusal } })
          return r.fulfill({ status: 200, json: { routed: ['retry'] } })
        },
      )
      await page.goto(route.path)
      await route.ready(page)

      const main = page.locator('main')
      const mine = main.locator('[data-note="51001"]')
      await expect(mine.getByText('you', { exact: true })).toBeVisible()
      await expect(mine.locator('strong').first()).toHaveText('card and wallet')
      await expect(main.locator('[data-note="51002"]')).toHaveCSS('opacity', '0.6')

      const mr = main.getByRole('button', { name: 'MR !305' })
      await mr.click()
      await expect(mr).toHaveAttribute('aria-pressed', 'true')
      const review = main.locator('[data-note="51010"]')
      await expect(review.getByText('@reviewer', { exact: true })).toBeVisible()
      await expect(review).not.toContainText('**')

      const form = main.locator('form').filter({ has: page.getByRole('button', { name: 'Post comment' }) })
      if (phone) {
        expect(await minHeight(form.getByRole('button')), 'commands and Post').toBeGreaterThanOrEqual(44)
        expect(await minHeight(main.getByRole('button', { name: /^(Issue|MR) / })), 'thread tabs').toBeGreaterThanOrEqual(44)
      }
      await form.getByRole('button', { name: '/agent retry' }).click()
      await form.getByRole('button', { name: 'Post comment' }).click()
      await expect.poll(() => posts).toEqual([{ target: 'mr', body: '/agent retry' }])
      const box = form.locator('textarea')
      await expect(box).toHaveValue('')
      await expect(form.getByRole('status')).toHaveText(/^Sent retry as a Desk command/)
      // A refused command shows under the box and keeps the text.
      await box.fill('/agent pause')
      await form.getByRole('button', { name: 'Post comment' }).click()
      await expect(form.getByRole('alert')).toHaveText(refusal)
      await expect(box).toHaveValue('/agent pause')

      const shot = join(testInfo.project.outputDir, '..', 'screenshots', `note-thread-task@${size.width}.png`)
      await page.screenshot({ path: shot, fullPage: true })
      await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })

    test(`stream thread folds earlier notes@${size.width}`, async ({ page, baseURL }, testInfo) => {
      const route = routes.find((r) => r.name === 'stream-project-cockpit')!
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize(size)
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, route, problems)
      await page.goto(route.path)
      await route.ready(page)

      const main = page.locator('main')
      const thread = main.locator('div').filter({ has: page.locator('[data-note="2005"]') }).last()
      const earlier = thread.getByRole('button', { name: '1 earlier' })
      await expect(thread.locator('[data-note]')).toHaveCount(3)
      await expect(thread.locator('[data-note="2004"]').getByText('Pilot', { exact: true })).toBeVisible()
      await expect(thread.locator('[data-note="2005"]').getByText('you', { exact: true })).toBeVisible()
      if (phone) expect((await earlier.boundingBox())!.height, '"earlier" height').toBeGreaterThanOrEqual(44)
      await earlier.click()
      await expect(thread.locator('[data-note]')).toHaveCount(4)
      await expect(earlier).toHaveCount(0)
      await expect(thread).not.toContainText('**')

      const shot = join(testInfo.project.outputDir, '..', 'screenshots', `note-thread-stream@${size.width}.png`)
      await page.screenshot({ path: shot, fullPage: true })
      await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }
})

// Milestone rows (MilestoneList.vue, R11): from desktop width each row is a
// subgrid of the list's one column grid, so its cells start where the
// column heads do, the heads do not overlap and the title's column keeps
// room beside the context panel (the long title of e2e/fixtures/long.ts).
// Below desktop width the heads are hidden and the row stacks: title and
// state on one line, the figures below.
test.describe('milestone rows', () => {
  const pages = [
    // Across projects: the Overview's Recently done, below its project cards.
    { name: 'overview', list: 'Recently done', columns: 8 },
    // A project's In progress table: the queued rows add a lead (handle and
    // number) and a trail (actions) column, so it also stacks while its
    // section is narrower than QUEUE_TABLE_PX (beside the context panel).
    { name: 'stream-project-dark', list: 'Queue', columns: 9, section: 'section[aria-labelledby="project-queue"]' },
  ]
  for (const { name, list: label, columns, section } of pages) {
    for (const size of section ? [...edgeWidths, { width: 1600, height: 900 }] : edgeWidths) {
      test(`${name} rows stack or follow the heads@${size.width}`, async ({ page, baseURL }, testInfo) => {
        const route = routes.find((r) => r.name === name)!
        const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
        await page.setViewportSize(size)
        await page.clock.setFixedTime(now)
        await watch(page, new URL(baseURL ?? '').origin, problems)
        await mockAPI(page, route, problems)
        await page.goto(route.path)
        await route.ready(page)

        const list = page.locator(`main ul[aria-label="${label}"]`)
        await expect(list.locator('li').first()).toBeVisible()
        const narrow = section ? await page.locator(`main ${section}`).evaluate((e) => e.clientWidth < 800) : false
        const stacked = size.width < 1180 || narrow
        if (section && size.width >= 1600) expect(stacked, 'the queue table has its columns on a wide screen').toBe(false)
        const heads = list.locator('xpath=preceding-sibling::*[@data-heads]')
        const layout = await list.evaluate((ul, columns) => {
          const left = (e: Element) => Math.round(e.getBoundingClientRect().left)
          // A row's cells, the figures' wrapper (display: contents from
          // tablet width) unfolded.
          // A paused queue row's reason is a full-width line under it, not a cell.
          const cells = (li: Element) =>
            [...li.children]
              .filter((c) => !c.querySelector('[data-queue-reason]'))
              .flatMap((c) => (getComputedStyle(c).display === 'contents' ? [...c.children] : [c]))
          // A stacked list renders no heads.
          const head = ul.parentElement!.querySelector(':scope > [data-heads]')
          // A head whose text is wider than its column runs into the next.
          const heads = head ? [...head.children] : []
          return {
            headsApart: heads.every((h) => h.scrollWidth <= h.clientWidth),
            // The title's head follows the project's or the lead's (8 or more columns).
            titleWidth: Math.round(heads[columns > 7 ? 1 : 0]?.getBoundingClientRect().width ?? 0),
            heads: heads.map(left),
            rows: [...ul.children].map((li) => cells(li).map(left)),
            stacked: [...ul.children].map((li) => {
              const box = (e: Element) => e.getBoundingClientRect()
              // Title, state and figures, after a lead and before a trail.
              const kids = [...li.children]
              const t = kids.findIndex((c) => c.querySelector('a.row-link'))
              const [title, state, figures] = kids.slice(t, t + 3).map(box)
              return {
                titleStateOneLine: Math.abs(title!.top + title!.height / 2 - (state!.top + state!.height / 2)) < 12,
                figuresBelow: figures!.top >= title!.bottom - 1,
                inside: li.scrollWidth <= li.clientWidth,
              }
            }),
          }
        }, columns)

        if (stacked) {
          await expect(heads).toBeHidden()
          for (const s of layout.stacked) expect(s).toEqual({ titleStateOneLine: true, figuresBelow: true, inside: true })
        } else {
          await expect(heads).toBeVisible()
          expect(layout.heads).toHaveLength(columns)
          expect(layout.headsApart, 'the column heads do not overlap').toBe(true)
          expect(layout.titleWidth, 'the milestone column keeps room for its title').toBeGreaterThanOrEqual(110)
          for (const row of layout.rows) expect(row).toEqual(layout.heads)
        }

        const shot = join(testInfo.project.outputDir, '..', 'screenshots', `milestone-rows-${name}@${size.width}.png`)
        await page.screenshot({ path: shot, fullPage: true })
        await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
        expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
      })
    }
  }
})

// The Overview's Now & next per project (OverviewPanel.vue, R10 of "Desk:
// the Cockpit newest first by issue"): in the sidebar, a column from 1180 px
// and a slide-over that the Now strip opens below, one project card under
// the other. The Inbox tile of the summary is a link of at least 44 px at
// every width.
test.describe('overview cards', () => {
  for (const size of widths) {
    test(`now and next per project in the panel@${size.width}`, async ({ page, baseURL }, testInfo) => {
      const route = routes.find((r) => r.name === 'overview')!
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize(size)
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, route, problems)
      await page.goto(route.path)
      await route.ready(page)

      if (size.width < 1180) await page.locator('main [data-now-strip]').click()
      else await expect(page.locator('main [data-now-strip]')).toHaveCount(0)
      const cards = page.locator('[data-overview-panel] [data-overview-project]')
      await expect(cards).toHaveCount(new Set(overview.working.map((w) => w.project)).size)
      // R7 Decision 6: "N finishing" on a project with held-open done milestones,
      // into its History tab, where Finishing is (D7 of "Desk: a project's Milestones tab").
      const finishing = cards.first().locator('[data-overview-finishing]')
      await expect(finishing).toHaveText('2 finishing')
      await expect(finishing).toHaveAttribute('href', '/projects/team-a/shop?tab=history')
      await expect(cards.nth(1).locator('[data-overview-finishing]')).toHaveCount(0)
      const wrap = await finishing.evaluate((e) => {
        const s = getComputedStyle(e)
        return { whiteSpace: s.whiteSpace, overflow: e.scrollWidth > e.clientWidth + 1 }
      })
      expect(wrap.whiteSpace, 'no wrap').toBe('nowrap')
      expect(wrap.overflow, 'fits at this width').toBe(false)
      const [a, b] = await cards.evaluateAll((els) =>
        els.slice(0, 2).map((e) => {
          const r = e.getBoundingClientRect()
          return { left: Math.round(r.left), top: Math.round(r.top) }
        }),
      )
      expect(b!.left, 'one column').toBe(a!.left)
      expect(b!.top, 'stacked').toBeGreaterThan(a!.top)

      const chip = page.locator('[data-overview-panel] ul[aria-label="Summary"] a[href="/inbox"]')
      const height = (await chip.boundingBox())!.height
      expect(height, 'Inbox tile: a hit area of 44 px at every width').toBeGreaterThanOrEqual(44)

      const shot = join(testInfo.project.outputDir, '..', 'screenshots', `overview-cards@${size.width}.png`)
      await page.screenshot({ path: shot, fullPage: true })
      await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }
})

// The milestone's Issues tab (MilestoneIssues.vue, R12): issue numbers stay
// on one line, release rows sit between the issues in the same order at
// every width. Below desktop width an issue's number and title come first,
// its state and figures below: on a tablet the rail leaves too little room
// for ten columns. Links are at least 44 px high on a phone. From desktop
// width every issue row's cells line up with the column heads.
test.describe('milestone issues', () => {
  for (const size of widths) {
    const phone = size.width < 760
    const stacked = size.width < 1180
    test(`issues and releases@${size.width}`, async ({ page, baseURL }, testInfo) => {
      const route = routes.find((r) => r.name === 'stream-milestone-issues')!
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize(size)
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, route, problems)
      await page.goto(route.path)
      await route.ready(page)

      const table = page.locator('main [role="table"][aria-label="Issues"]')
      // Issues and releases in the order of the fixture: each release
      // follows the issue it was decided after.
      const order = await table
        .locator('[data-issue], [data-release]')
        .evaluateAll((els) =>
          els.map((e) => (e.hasAttribute('data-release') ? 'release' : e.querySelector('[data-iid]')!.textContent!.trim())),
        )
      expect(order).toEqual(['#279', 'release', '#280', 'release', '#281', '#282', 'release', '#283', '#284'])
      await expect(table.locator('[data-issue]').first()).toContainText('2026.11.3')
      // Written and merged lines (R16): a partial count, one with a
      // companion, one unmeasured; on a phone and tablet in the card.
      const issue = (iid: number) => table.locator('[data-issue]').filter({ hasText: `#${iid}` })
      await expect(issue(279).locator('[data-merged]')).toContainText('≥ +118/−20')
      await expect(issue(280).locator('[data-merged]')).toContainText('+52/−8')
      await expect(issue(280).locator('[data-merged]')).toHaveAttribute(
        'title',
        'production +52/−8, tests +60/−0, docs +10/−0, generated +0/−0, group/infra +12/−3',
      )
      await expect(issue(280).locator('[data-written]')).toContainText('+412/−96')
      await expect(issue(281).locator('[data-merged]')).toContainText('—')
      await expect(issue(280).locator('[data-merged]')).toBeVisible()
      // The planner's tier as a badge, its reason as text in the accessible
      // name (and the tooltip), never as HTML; no badge without a tier.
      const tier = issue(281).locator('[data-tier]')
      await expect(tier).toContainText('balanced · claude-sonnet-5-5 · high')
      await expect(tier).toContainText('New logic in one package with <b>some</b> edge cases.')
      await expect(issue(280).locator('[data-tier]')).toHaveCount(0)

      const layout = await table.evaluate((t) => {
        const box = (e: Element) => e.getBoundingClientRect()
        const lineHeight = (e: Element) => parseFloat(getComputedStyle(e).lineHeight) || 20
        const head = t.querySelector('[data-heads]')!
        return {
          iidsOneLine: [...t.querySelectorAll('[data-iid]')].every((e) => box(e).height < lineHeight(e) * 1.5),
          inside: t.scrollWidth <= t.clientWidth,
          heads: [...head.children].map((c) => Math.round(box(c).left)),
          headsShown: getComputedStyle(head).display !== 'none',
          rows: [...t.querySelectorAll('[data-issue]')].map((row) => {
            const cells = [...row.querySelectorAll('[role="cell"]')]
            const [title, state] = cells.map(box)
            return {
              lefts: cells.map((c) => Math.round(box(c).left)),
              stateBelowTitle: state!.top >= title!.bottom - 1,
            }
          }),
          links: [...t.querySelectorAll('a')].map((a) => box(a).height),
        }
      })
      expect(layout.iidsOneLine, 'issue numbers on one line').toBe(true)
      expect(layout.inside, 'no sideways scroll in the table').toBe(true)
      if (phone) for (const h of layout.links) expect(h, 'link height on a phone').toBeGreaterThanOrEqual(44)
      if (stacked) {
        expect(layout.headsShown).toBe(false)
        for (const r of layout.rows) expect(r.stateBelowTitle).toBe(true)
      } else {
        expect(layout.headsShown).toBe(true)
        expect(layout.heads).toHaveLength(10)
        await expect(table.locator('[data-heads]')).toContainText('Written')
        await expect(table.locator('[data-heads]')).toContainText('Merged')
        for (const r of layout.rows) expect(r.lefts).toEqual(layout.heads)
      }

      const shot = join(testInfo.project.outputDir, '..', 'screenshots', `milestone-issues@${size.width}.png`)
      await page.screenshot({ path: shot, fullPage: true })
      await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }
})

// A milestone's decisions (MilestoneDecisions.vue, DecisionCard.vue, on the
// project's Decisions tab for ?milestone=14, R6 of "Desk: the Cockpit
// newest first by issue"; R11, R12; e2e/fixtures/decisions.ts): cards grouped by issue,
// Chosen first, agent text as markdown without HTML, a muted superseded card
// linking to its successor. The search and the state chips live in the URL
// and survive a reload; a #<id> link scrolls to its card and highlights it.
// On a phone the cards stack without sideways scroll and taps are 44 px
// high.
test.describe('milestone decisions', () => {
  const path = '/projects/team-a/shop?milestone=14&tab=decisions'
  const view = (page: Page) => page.locator('main [data-decisions]')
  // decisionsRoute: the project's Decisions tab, all milestones.
  const decisionsRoute: Route = {
    name: 'stream-project-decisions',
    path: '/projects/team-a/shop?tab=decisions',
    ready: (page) => expect(view(page).getByText(projectReady.decisions).first()).toBeVisible(),
  }

  async function open(page: Page, baseURL: string | undefined, size: { width: number; height: number }, at = path) {
    const route = decisionsRoute
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize(size)
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    await page.goto(at)
    await route.ready(page)
    return problems
  }

  async function sideways(page: Page) {
    return page.evaluate(() => {
      const doc = document.scrollingElement ?? document.documentElement
      const main = document.querySelector('main')!
      return { page: doc.scrollWidth - doc.clientWidth, pane: main.scrollWidth - main.clientWidth }
    })
  }

  for (const size of widths) {
    const phone = size.width < 760

    test(`cards, search and state chips@${size.width}`, journeyAt(size.width), async ({ page, baseURL }, testInfo) => {
      const problems = await open(page, baseURL, size)
      const main = page.locator('main')
      const cards = main.locator('[data-decisions] [data-decision]')
      const groups = main.locator('[data-decisions] [data-decision-group]')
      await expect(groups).toHaveCount(2)
      await expect(groups.nth(0).locator('h2')).toContainText('Provider SDK 4 with refund support')
      await expect(groups.nth(0).locator('h2')).toContainText('#280')
      await expect(groups.nth(0).locator('h2')).toContainText('closed')
      await expect(groups.nth(0).locator('h2 a')).toHaveAttribute('href', '/projects/team-a/shop/milestones/14/issues/280')
      await expect(groups.nth(1).locator('h2')).toContainText('open')
      expect(await cards.evaluateAll((els) => els.map((e) => e.id))).toEqual(['D280-1', 'D280-2', 'D281-P1', 'D281-2'])

      // Chosen first, then the alternatives; markdown without HTML.
      const old = main.locator('#D280-1')
      const options = old.locator('[data-options] li')
      await expect(options).toHaveCount(3)
      await expect(options.nth(0)).toHaveAttribute('data-chosen', 'true')
      await expect(options.nth(0)).toContainText('Chosen')
      await expect(options.nth(0).locator('strong')).toHaveText('settlement')
      await expect(options.nth(1)).toHaveText('The order currency')
      await expect(options.nth(2)).toHaveText('Ask the support agent per refund')
      await expect(old.locator('[data-decision-why] strong')).toHaveText('only')
      await expect(old.locator('[data-decision-why]')).toContainText('<span onclick="alert(1)">raw</span> stays text.')
      await expect(old.locator('[data-decision-why] [onclick]')).toHaveCount(0)
      await expect(old.getByRole('link', { name: 'on GitLab' })).toHaveAttribute('href', /\/issues\/280#note_9101$/)
      await expect(old).toContainText('run shop-280-implement#2')
      // Superseded: muted, linking to its successor.
      await expect(old).toHaveClass(/superseded/)
      await expect(old.locator('[data-superseded]')).toHaveText('Superseded by D281-2')
      await expect(main.locator('#D281-2')).not.toHaveClass(/superseded/)
      await expect(main.locator('#D281-P1')).toContainText('Plan')
      await expect(main.locator('#D281-2')).toContainText('Implementation')
      await expect(main.locator('#D281-P1 [data-options] li')).toHaveCount(1)

      expect(await sideways(page), 'sideways scroll in px').toEqual({ page: 0, pane: 0 })
      if (phone) {
        const taps = await main
          .locator('[data-decisions] button, [data-decision-group] h2 a, [data-decision] footer a, [data-chain] a, [data-revisit] a')
          .evaluateAll((els) => els.map((e) => e.getBoundingClientRect().height))
        for (const h of taps) expect(h, 'tap height on a phone').toBeGreaterThanOrEqual(44)
      }
      const shot = join(testInfo.project.outputDir, '..', 'screenshots', `milestone-decisions@${size.width}.png`)
      await page.screenshot({ path: shot, fullPage: true })
      await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })

      // The search, debounced into ?q=.
      const search = main.getByRole('searchbox', { name: 'Search decisions' })
      await search.fill('settlement')
      await expect(page).toHaveURL(/[?&]q=settlement(&|$)/)
      await expect(cards).toHaveCount(2)
      // A pill into ?state=.
      const superseded = main.locator('[data-decision-state]').getByRole('tab', { name: 'Superseded', exact: true })
      await superseded.click()
      await expect(page).toHaveURL(/[?&]state=superseded(&|$)/)
      await expect(superseded).toHaveAttribute('aria-selected', 'true')
      await expect(cards).toHaveCount(1)
      // Both survive a reload.
      await page.reload()
      await expect(search).toHaveValue('settlement')
      await expect(superseded).toHaveAttribute('aria-selected', 'true')
      await expect(cards).toHaveCount(1)
      await expect(cards.first()).toHaveAttribute('id', 'D280-1')
      // A filter that excludes everything does not say nothing is recorded.
      await search.fill('no such decision')
      await expect(main.getByText('No decisions match.')).toBeVisible()
      // All drops the parameter.
      await main.locator('[data-decision-state]').getByRole('tab', { name: 'All', exact: true }).click()
      await expect(page).not.toHaveURL(/state=/)
      await search.fill('')
      await expect(page).not.toHaveURL(/[?&]q=/)
      await expect(cards).toHaveCount(4)
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })

    if (size.width >= 1180) {
      test(`a #id link scrolls to and highlights its card@${size.width}`, async ({ page, baseURL }) => {
        const problems = await open(page, baseURL, size, `${path}#D280-1`)
        const old = page.locator('main #D280-1')
        await expect(old).toHaveClass(/linked/)
        await expect(old).toBeInViewport()
        // Briefly.
        await expect(old).not.toHaveClass(/linked/, { timeout: 5000 })

        // A hash change: the superseded card's link to its successor.
        const card = page.locator('main #D281-2')
        await expect(card).not.toHaveClass(/linked/)
        await old.locator('[data-superseded] a').click()
        await expect(page).toHaveURL(/tab=decisions#D281-2$/)
        await expect(card).toHaveClass(/linked/)
        await expect(card).toBeInViewport()
        expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
      })

      // R13: D280-1 was revisited twice, through its successor D281-2.
      test(`the chain of a revisited decision@${size.width}`, async ({ page, baseURL }) => {
        const problems = await open(page, baseURL, size)
        const old = page.locator('main #D280-1')
        const steps = old.locator('[data-chain-step]')
        await expect(steps).toHaveCount(2)
        // A follow-up from the Desk, applied by D281-2.
        const first = steps.nth(0)
        await expect(first.locator('[data-requested-by]')).toHaveText('Jo via the Desk')
        await expect(first).toContainText('asked to revisit D280-1')
        await expect(first.locator('[data-instruction] strong')).toHaveText('order')
        await expect(first.locator('[data-instruction]')).toContainText('<img src=x onerror="alert(1)">')
        await expect(first.locator('[data-instruction] img')).toHaveCount(0)
        await expect(first.locator('[data-follow-up]')).toHaveText('#281')
        await expect(first.locator('[data-follow-up]')).toHaveAttribute('href', '/projects/team-a/shop/milestones/14/issues/281')
        await expect(first.locator('[data-follow-up-state]')).toHaveText('open')
        await expect(first.locator('[data-replaced-by]')).toContainText('Replaced by D281-2 · Refund in the order currency')
        // A comment on D281-2, not applied yet.
        const second = steps.nth(1)
        await expect(second.locator('[data-requested-by]')).toHaveText('sam')
        await expect(second).toContainText('asked to revisit D281-2')
        await expect(second.locator('[data-comment]')).toHaveAttribute('href', /\/issues\/281#note_9200$/)
        await expect(second.locator('[data-follow-up]')).toHaveCount(0)
        await expect(second.locator('[data-replaced-by]')).toHaveCount(0)
        // The successor's card starts at its own request.
        await expect(page.locator('main #D281-2 [data-chain-step]')).toHaveCount(1)
        await expect(page.locator('main #D280-2 [data-chain]')).toHaveCount(0)

        // Superseded: the line and the successor, no action.
        const block = old.locator('[data-revisit]')
        await expect(block).toHaveAttribute('data-mode', 'none')
        await expect(block.locator('[data-revisit-text]')).toHaveText('Already replaced by D281-2.')
        await expect(block.locator('button, textarea')).toHaveCount(0)
        await block.locator('[data-revisit-link]').click()
        await expect(page).toHaveURL(/tab=decisions#D281-2$/)
        await expect(page.locator('main #D281-2')).toHaveClass(/linked/)
        expect(await sideways(page), 'sideways scroll in px').toEqual({ page: 0, pane: 0 })
        expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
      })
    }
  }

  // prompt: Revisit sends the revisit command to the pilot, as the queue
  // does, and shows the pending line, then the operator's reply with a
  // link to the prompt in Needs you.
  test('prompt: Revisit sends the command and shows the reply@1280', async ({ page, baseURL }) => {
    const problems = await open(page, baseURL, widths[2]!)
    const chatPath = '/api/v1/projects/team-a/shop/tasks/shop-m14-pilot/chat'
    const posts: unknown[] = []
    let release = () => {}
    const gate = new Promise<void>((resolve) => (release = resolve))
    await page.route(
      (url) => url.pathname === chatPath,
      async (r) => {
        if (r.request().method() === 'POST') {
          posts.push(r.request().postDataJSON())
          return r.fulfill({ status: 200, json: { id: 99 } })
        }
        await gate
        const reply = { id: 100, at: now.toISOString(), role: 'agent', kind: 'message', body: 'Q9 opened for D280-2.', replyTo: 99 }
        return r.fulfill({ status: 200, json: { messages: [reply] } })
      },
    )
    const card = page.locator('main #D280-2')
    const block = card.locator('[data-revisit]')
    await expect(block).toHaveAttribute('data-mode', 'prompt')
    await expect(block.locator('[data-revisit-text]')).toContainText('queued after the planned issues')
    await block.getByRole('button', { name: 'Revisit D280-2' }).click()
    await expect(block.getByRole('status')).toHaveText('Revisiting D280-2…')
    expect(posts).toEqual([{ body: JSON.stringify({ cmd: 'revisit', decision: 'D280-2' }), clientKey: expect.any(String), kind: 'command' }])
    release()
    await expect(block.getByRole('status')).toContainText('Q9 opened for D280-2.')
    const go = block.getByRole('link', { name: 'Go to Q9' })
    await expect(go).toHaveAttribute('href', '/projects/team-a/shop/milestones/14?tab=cockpit#prompt-Q9')
    // The other cards keep their own state.
    await expect(page.locator('main #D281-2 [role=status]')).toHaveCount(0)
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  // comment: the box comments `<prefix> revisit <id> <text>` on the open
  // issue through the task's notes, and shows the outcome.
  test('comment: Comment posts the revisit comment on the issue@375', async ({ page, baseURL }) => {
    const problems = await open(page, baseURL, widths[0]!)
    const notesPath = '/api/v1/projects/team-a/shop/tasks/shop-281-implement/notes'
    const posts: unknown[] = []
    let fail = false
    await page.route(
      (url) => url.pathname === notesPath,
      async (r) => {
        if (r.request().method() !== 'POST') return r.fallback()
        posts.push(r.request().postDataJSON())
        if (fail) return r.fulfill({ status: 502, json: { error: 'GitLab is not reachable.' } })
        return r.fulfill({ status: 200, json: { id: 1, author: 'jo', body: '', createdAt: now.toISOString() } })
      },
    )
    const block = page.locator('main #D281-2 [data-revisit]')
    await expect(block).toHaveAttribute('data-mode', 'comment')
    await expect(block.locator('[data-revisit-text]')).toHaveText(
      'Comments on #281. Its next run changes the code and posts a decision that supersedes D281-2.',
    )
    const text = block.getByRole('textbox', { name: 'What you want instead of D281-2' })
    const send = block.getByRole('button', { name: 'Comment' })
    await expect(send).toBeDisabled()
    await text.fill('   ')
    await expect(send).toBeDisabled()
    await text.fill(' Ask support per refund ')
    await send.click()
    await expect(block.getByRole('status')).toHaveText('Commented on #281.')
    await expect(text).toHaveValue('')
    expect(posts).toEqual([{ target: 'issue', body: '/agent revisit D281-2 Ask support per refund' }])

    fail = true
    await text.fill('Again')
    await send.click()
    await expect(block.getByRole('alert')).toHaveText('GitLab is not reachable.')
    await expect(text).toHaveValue('Again')
    expect(posts).toHaveLength(2)
    expect(await sideways(page), 'sideways scroll in px').toEqual({ page: 0, pane: 0 })
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  // command and a user who may not revisit: the command to copy with the
  // GitLab link; the text without an action.
  test('command: the command to copy; no action for a non-owner@375', async ({ page, baseURL, context }) => {
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    const route = decisionsRoute
    await page.setViewportSize(widths[0]!)
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    const command = { mode: 'command', text: 'Comment this command on #280 or the tracking issue.', command: '/agent revisit D280-2 ' }
    const decisions = shopDecisions.map((d) =>
      d.id === 'D280-2' ? { ...d, revisit: command } : d.id === 'D281-2' ? { ...d, revisit: { ...d.revisit, mode: '', task: undefined } } : d,
    )
    await page.route('**/api/v1/projects/team-a/shop/decisions*', (r) => r.fulfill({ status: 200, json: { available: true, decisions } }))
    await context.grantPermissions(['clipboard-read', 'clipboard-write'])
    await page.goto(path)
    await route.ready(page)

    const block = page.locator('main #D280-2 [data-revisit]')
    await expect(block.locator('[data-revisit-command]')).toHaveText('/agent revisit D280-2 <what you want instead>')
    await expect(block.getByRole('link', { name: 'Comment on GitLab' })).toHaveAttribute('href', /\/issues\/280#note_9102$/)
    await block.getByRole('button', { name: 'Copy' }).click()
    await expect(block.getByRole('button', { name: 'Copied' })).toBeVisible()
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe('/agent revisit D280-2 <what you want instead>')

    const viewer = page.locator('main #D281-2 [data-revisit]')
    await expect(viewer.locator('[data-revisit-text]')).toContainText('Comments on #281.')
    await expect(viewer.locator('button, textarea, a')).toHaveCount(0)
    expect(await sideways(page), 'sideways scroll in px').toEqual({ page: 0, pane: 0 })
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  test('empty and without the history database@1280', async ({ page, baseURL }) => {
    let body: unknown = { available: true, decisions: [] }
    const route = decisionsRoute
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize(widths[2]!)
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    // Registered after mockAPI, so it answers first.
    await page.route('**/api/v1/projects/team-a/shop/decisions*', (r) => r.fulfill({ status: 200, json: body }))
    await page.goto(path)
    await expect(page.locator('main').getByText('No decisions recorded yet.')).toBeVisible()

    body = { available: false, decisions: [] }
    await page.reload()
    await expect(page.locator('main').getByText('Decisions need the history database.')).toBeVisible()
    await expect(page.locator('main').getByRole('searchbox', { name: 'Search decisions' })).toHaveCount(0)
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  // R14: the queue's decision IDs open the Decisions tab at the card with
  // the history feature, the GitLab comment without it.
  async function openQueue(page: Page, baseURL: string | undefined, history: boolean) {
    const route = routes.find((r) => r.name === 'stream-milestone-issues')!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize(widths[2]!)
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    const status = paymentsMilestone.spec.status
    const milestone = {
      ...paymentsMilestone,
      spec: {
        ...paymentsMilestone.spec,
        status: {
          ...status,
          autopilot: {
            ...status.autopilot!,
            items: [{ iid: 280, state: 'Merged', decisions: [{ id: 'D280-2', title: 'Refund in the order currency', url: gitlabNote }] }],
          },
        },
      },
    }
    await page.route((u) => u.pathname === '/api/v1/projects/team-a/shop/milestones/14', (r) => r.fulfill({ status: 200, json: milestone }))
    if (!history) {
      const json = { features: features.features.filter((f) => f.name !== 'history') }
      await page.route('**/api/v1/features', (r) => r.fulfill({ status: 200, json }))
    }
    await page.goto('/projects/team-a/shop/milestones/14?tab=issues&view=lanes')
    await route.ready(page)
    return problems
  }
  const gitlabNote = shopDecisions.find((d) => d.id === 'D280-2')!.url ?? ''

  test('a queue decision ID opens the decision on the Decisions tab@1280', async ({ page, baseURL }) => {
    const problems = await openQueue(page, baseURL, true)
    const link = page.locator('main [data-queue-item]').getByRole('link', { name: 'D280-2' })
    await expect(link).toHaveAttribute('href', '/projects/team-a/shop/milestones/14?tab=decisions#D280-2')
    await link.click()
    await expect(page).toHaveURL(/\/milestones\/14\?tab=decisions#D280-2$/)
    const card = page.locator('main [data-decisions] #D280-2')
    await expect(card).toContainText('Refund retries')
    await expect(card).toBeInViewport()
    await expect(card).toBeFocused()
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  test('without the history feature a queue decision ID links to GitLab@1280', async ({ page, baseURL }) => {
    const problems = await openQueue(page, baseURL, false)
    const link = page.locator('main [data-queue-item]').getByRole('link', { name: 'D280-2' })
    await expect(link).toHaveAttribute('href', gitlabNote)
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  // The project's Decisions tab: all milestones, each group naming its
  // milestone; the select in the tab's toolbar narrows to one and keeps it
  // in ?milestone=.
  test('the project Decisions tab and its milestone select@1280', async ({ page, baseURL }) => {
    const route = decisionsRoute
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    const asked: string[] = []
    page.on('request', (r) => {
      const u = new URL(r.url())
      if (u.pathname === '/api/v1/projects/team-a/shop/decisions') asked.push(u.search)
    })
    await page.setViewportSize(widths[2]!)
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    await page.goto(route.path)
    await route.ready(page)

    const main = page.locator('main [data-decisions]')
    const tabs = page.getByRole('navigation', { name: 'View' }).getByRole('link')
    await expect(tabs.filter({ hasText: 'Decisions' })).toHaveAttribute('aria-current', 'page')
    await expect(main.locator('[data-tab-toolbar] [data-decisions-milestone]')).toBeVisible()
    await expect(page.locator('[data-project-panel] [data-panel-view="decisions"]')).toHaveCount(0)
    await expect(main.locator('[data-decision]')).toHaveCount(4)
    await expect(main.locator('[data-decision-milestone]').first()).toHaveText(paymentsMilestone.title)
    expect(asked.at(-1)).toBe('')

    await main.locator('[data-decisions-milestone]').click()
    await page.getByRole('option', { name: paymentsMilestone.title, exact: true }).click()
    await expect(page).toHaveURL(/[?&]milestone=14(&|$)/)
    await expect.poll(() => asked.at(-1)).toBe('?milestone=14')
    await expect(main.locator('[data-decision]')).toHaveCount(4)
    await expect(main.locator('[data-decision-milestone]')).toHaveCount(0)

    // Kept over a reload, and the search keeps the milestone.
    await page.reload()
    await expect(main.locator('[data-decisions-milestone]')).toContainText(paymentsMilestone.title)
    await main.getByRole('searchbox', { name: 'Search decisions' }).fill('currency')
    await expect(page).toHaveURL(/milestone=14.*q=currency|q=currency.*milestone=14/)

    await main.locator('[data-decisions-milestone]').click()
    await page.getByRole('option', { name: 'All milestones', exact: true }).click()
    await expect(page).not.toHaveURL(/milestone=/)
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })
})

// The milestone's pilot composer (CockpitComposer.vue) and the queue
// (QueueList.vue, R12), utilities only. A prompt link without ?tab= opens
// the Cockpit (?tab=cockpit, D6 of "Desk: Milestones and Issues first"),
// whose pinned cards open the prompt's problem, unfold Earlier questions
// for a closed prompt and scroll to its card. The queue keeps its order,
// numbers stay on one line, and on a phone the links and the fold are 44 px
// high.
test.describe('milestone pilot', () => {
  async function open(page: Page, baseURL: string | undefined, name: string, size: { width: number; height: number }, path?: string) {
    const route = [...routes, pilotRoute].find((r) => r.name === name)!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize(size)
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    await page.goto(path ?? route.path)
    await route.ready(page)
    return problems
  }

  async function shoot(page: Page, testInfo: { project: { outputDir: string }; attach: (n: string, o: { path: string; contentType: string }) => Promise<void> }, name: string) {
    const shot = join(testInfo.project.outputDir, '..', 'screenshots', `${name}.png`)
    await page.screenshot({ path: shot, fullPage: true })
    await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
  }

  async function sideways(page: Page) {
    return page.evaluate(() => {
      const doc = document.scrollingElement ?? document.documentElement
      const main = document.querySelector('main')!
      return { page: doc.scrollWidth - doc.clientWidth, pane: main.scrollWidth - main.clientWidth }
    })
  }

  for (const size of widths) {
    const phone = size.width < 760

    test(`pilot composer and prompt link@${size.width}`, async ({ page, baseURL }, testInfo) => {
      const problems = await open(page, baseURL, 'stream-milestone-pilot', size)
      expect(await sideways(page), 'sideways scroll in px').toEqual({ page: 0, pane: 0 })
      if (phone) {
        const links = await page.locator('main [data-cockpit-composer] [data-pilot] a').evaluateAll((as) => as.map((a) => a.getBoundingClientRect().height))
        expect(links.length, 'pilot links').toBeGreaterThan(0)
        for (const h of links) expect(h, 'pilot link height').toBeGreaterThanOrEqual(44)
      }
      await shoot(page, testInfo, `milestone-pilot@${size.width}`)

      // The answered Q3 is a row of the milestone's problem under Handled on
      // Needs you: its link opens that tab, unfolds the problem and the row,
      // and scrolls to the card.
      await page.goto('/projects/team-a/shop/milestones/14#prompt-Q3')
      await expect(page).toHaveURL(/\/milestones\/14\/problems\/issue-0$/)
      await expect(page.locator('main [data-problem-thread]')).toBeVisible()
      await expect(page.locator('main [data-needs-problems] [data-problem="issue-0"], main [data-needs-problems] [data-problem="2000"]')).toHaveAttribute('aria-current', 'page')
      expect(await sideways(page), 'sideways scroll in px').toEqual({ page: 0, pane: 0 })
      if (phone) {
        const rows = await page.locator('main [data-needs-problems] a[data-problem]').evaluateAll((as) =>
          as.filter((a) => a.getClientRects().length).map((a) => a.getBoundingClientRect().height),
        )
        expect(rows.length, 'problem rows').toBeGreaterThan(0)
        for (const h of rows) expect(h, 'problem row height').toBeGreaterThanOrEqual(44)
      }
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })

    test(`queue lanes, order and numbers@${size.width}`, async ({ page, baseURL }, testInfo) => {
      const problems = await open(page, baseURL, 'stream-milestone-lanes', size)
      const queue = page.locator('main [data-queue]')
      await expect(queue).toBeVisible()
      const layout = await queue.evaluate((q) => {
        const box = (e: Element) => e.getBoundingClientRect()
        const items = [...q.querySelectorAll('[data-queue-item]')]
        return {
          // A heading's text nodes joined by spaces: the stepper's limit is a
          // text node of its own between icon buttons.
          heads: [...q.querySelectorAll('[data-lane-head]')].map((h) => {
            const w = document.createTreeWalker(h, NodeFilter.SHOW_TEXT)
            const t: string[] = []
            while (w.nextNode()) t.push(w.currentNode.textContent!)
            return t.join(' ').replace(/\s+/g, ' ').trim()
          }),
          waves: q.querySelector('[data-waves]')?.textContent!.trim(),
          chips: items.map((i) => i.querySelector('[data-wave]')?.textContent!.trim() ?? ''),
          stepper: [...q.querySelectorAll('[data-stepper] button')].map((b) => box(b).height),
          order: items.map((i) => i.querySelector('[data-iid]')!.textContent!.trim()),
          positions: items.map((i) => i.querySelector('[data-position]')!.textContent!.trim()),
          waiting: [...q.querySelectorAll('[data-waiting]')].map((w) => w.textContent!.trim()),
          hold: q.querySelector('[data-hold] > span')!.textContent!.trim(),
          greenSinceHold: q.querySelector('[data-hold] [data-ci-green-since-hold]')?.textContent!.trim(),
          // One line box per number: a range over its text has one rect.
          iidsOneLine: items.every((i) => {
            const text = [...i.querySelector('[data-iid]')!.childNodes].find((c) => c.nodeType === 3 && c.textContent!.trim())!
            const range = document.createRange()
            range.selectNodeContents(text)
            return range.getClientRects().length === 1
          }),
          inside: q.scrollWidth <= q.clientWidth,
          links: [...q.querySelectorAll('a')].map((a) => box(a).height),
        }
      })
      // The fixture's viewer is an owner: Running has the limit stepper.
      expect(layout.heads).toEqual(['Running 1 of 3', 'Waiting', 'Held', 'Done'])
      expect(layout.waves).toBe('3 waves')
      expect(layout.chips).toEqual(['W2', 'W3', 'W2', 'W2', 'W1', 'W1'])
      if (phone) for (const h of layout.stepper) expect(h, 'stepper button height on a phone').toBeGreaterThanOrEqual(44)
      expect(layout.order).toEqual(['#281', '#282', '#283', '#284', '#279', '#280'])
      expect(layout.positions).toEqual(['3', '4', '5', '6', '1', '2'])
      expect(layout.waiting).toEqual(['after #281', 'for a free slot'])
      expect(layout.hold).toBe('CI failed on !306 (job docs-lint).')
      expect(layout.greenSinceHold).toBe('CI green since the hold')
      expect(layout.iidsOneLine, 'issue numbers on one line').toBe(true)
      expect(layout.inside, 'no sideways scroll in the queue').toBe(true)
      if (phone) for (const h of layout.links) expect(h, 'link height on a phone').toBeGreaterThanOrEqual(44)
      expect(await sideways(page), 'sideways scroll in px').toEqual({ page: 0, pane: 0 })
      await queue.screenshot({ path: join(testInfo.project.outputDir, '..', 'screenshots', `milestone-queue@${size.width}.png`) })

      // Resume on the held row sends resume for that issue to the spec chat.
      const posts: unknown[] = []
      await page.route(
        (url) => url.pathname === '/api/v1/projects/team-a/shop/tasks/shop-m14-spec/chat',
        async (r) => {
          if (r.request().method() === 'POST') {
            posts.push(r.request().postDataJSON())
            return r.fulfill({ status: 200, json: { id: 993 } })
          }
          return r.fulfill({ status: 200, json: { messages: [] } })
        },
      )
      const resume = queue.getByRole('button', { name: 'Resume #284' })
      if (phone) expect((await resume.boundingBox())!.height, 'Resume height').toBeGreaterThanOrEqual(44)
      await resume.click()
      await expect(queue.getByRole('status')).toHaveText('Resuming #284…')
      expect(posts).toEqual([{ body: '{"cmd":"resume","issue":284}', clientKey: expect.any(String), kind: 'command' }])

      // The stepper: + sends the limit one up, shown as pending until the
      // view reports it; − is disabled at 1, + at 10 (unit tests).
      await queue.getByRole('button', { name: 'More at a time' }).click()
      await expect(queue.getByRole('status')).toHaveText('Setting the limit to 4…')
      await expect(queue.locator('[data-limit]')).toHaveText('4')
      expect(posts.at(-1)).toEqual({ body: '{"cmd":"parallel","parallel":4}', clientKey: expect.any(String), kind: 'command' })
      await expect(queue.getByRole('button', { name: 'Fewer at a time' })).toBeEnabled()
      await page.emulateMedia({ colorScheme: 'dark' })
      await queue.screenshot({ path: join(testInfo.project.outputDir, '..', 'screenshots', `milestone-queue-dark@${size.width}.png`) })
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }

  // The pause cards (PauseCard.vue, PausesCard.vue, R12): on a phone a
  // pause history reason clipped to one line opens in full on a tap, no
  // title holds it, and the Way out's buttons and select are 44 px high.
  // Skip posts its command to the spec task's chat, as before. A held issue
  // has a card of its own, whose Resume sends resume for that issue only.
  for (const size of [widths[0]!, widths[2]!]) {
    const phone = size.width < 760

    test(`pause cards: reason opens on tap, Skip posts@${size.width}`, async ({ page, baseURL }, testInfo) => {
      const route = routes.find((r) => r.name === 'stream-milestone-cockpit')!
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize(size)
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, route, problems)
      const specChat = '/api/v1/projects/team-a/shop/tasks/shop-m14-spec/chat'
      const posts: unknown[] = []
      // Registered after mockAPI, so it answers the spec chat first: the
      // POST, then the card's look for the reply.
      await page.route(
        (url) => url.pathname === specChat,
        async (r) => {
          if (r.request().method() === 'POST') {
            posts.push(r.request().postDataJSON())
            return r.fulfill({ status: 200, json: { id: 992 } })
          }
          return r.fulfill({ status: 200, json: { messages: [] } })
        },
      )
      await page.goto(route.path)
      await route.ready(page)
      // Default open problem is #281 with its prompt in the bar; #284 is the hold.
      await expect(page.locator('main [data-prompt="p-281-1"]')).toBeVisible()
      const totals = page.locator('main [data-pauses]')
      await expect(totals).toBeVisible()
      await page.locator('main [data-needs-problems] [data-problem="1284"]').click()
      const held = page.locator('main [data-pause-card][data-hold="284"]')
      await expect(held).toBeVisible()
      expect(await sideways(page), 'sideways scroll in px').toEqual({ page: 0, pane: 0 })
      const titles = await page.locator('main').evaluate((main) =>
        [...main.querySelectorAll('[data-pause-card] [title]')]
          .filter((e) => e.tagName !== 'TIME' && !e.textContent!.includes('companion:'))
          .map((e) => e.outerHTML.slice(0, 80)),
      )
      expect(titles, 'title attributes').toEqual([])
      await shoot(page, testInfo, `pause-cards@${size.width}`)

      // #284's hold: its title, its reason, and a Resume that lifts only that hold.
      await expect(held.locator('h2')).toHaveText('#284 is held — CI is red')
      await expect(held).toContainText('CI failed on !306 (job docs-lint).')
      const resume = held.getByRole('button', { name: 'Resume', exact: true })
      if (phone) expect((await resume.boundingBox())!.height, 'Resume height').toBeGreaterThanOrEqual(44)
      await resume.click()
      await expect(held.getByRole('status')).toContainText('Resume #284: sent…')
      expect(posts[0]).toEqual({ body: JSON.stringify({ cmd: 'resume', issue: 284 }), clientKey: expect.any(String), kind: 'command' })
      expect(await sideways(page), 'sideways scroll in px').toEqual({ page: 0, pane: 0 })
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }
})

// The milestone's Retrospective tab (MilestoneRetro.vue, R12), utilities
// only: no sideways scroll, cost drivers stacked on a phone, the leftovers'
// checkboxes, links and folds 44 px high there, the editor's inputs at
// 16 px. Creating a follow-up milestone and dismissing the leftovers post
// as before; the dismiss confirmation is a dialog that back closes.
test.describe('milestone retrospective', () => {
  const base = '/api/v1/projects/team-a/shop/milestones/14'

  async function sideways(page: Page) {
    return page.evaluate(() => {
      const doc = document.scrollingElement ?? document.documentElement
      const main = document.querySelector('main')!
      return { page: doc.scrollWidth - doc.clientWidth, pane: main.scrollWidth - main.clientWidth }
    })
  }

  for (const size of widths) {
    const phone = size.width < 760
    const shot = (outputDir: string, name: string) => join(outputDir, '..', 'screenshots', `${name}@${size.width}.png`)

    // Decision 12: a milestone without a retrospective has no Retrospective
    // tab, and a ?tab=retrospective link opens the default tab, Issues.
    test(`no retrospective: no tab, the link opens Issues@${size.width}`, async ({ page, baseURL }) => {
      const route = routes.find((r) => r.name === 'stream-milestone-retrospective')!
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize(size)
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, route, problems)
      const { retrospective: _, ...withoutRetro } = paymentsMilestone
      await page.route(
        (url) => url.pathname === base,
        (r) => r.fulfill({ status: 200, json: withoutRetro }),
      )
      await page.goto(route.path)
      const main = page.locator('main')
      await expect(main.getByText(milestoneReady.issues).first()).toBeVisible()
      const tabs = main.getByRole('navigation', { name: 'View' })
      await expect(tabs.getByRole('link', { name: 'Issues' })).toHaveAttribute('aria-current', 'page')
      await expect(tabs.getByRole('link', { name: 'Retrospective' })).toHaveCount(0)
      await expect(tabs.getByRole('link', { name: /^Needs you/ })).toHaveCount(0)
      await expect(tabs.getByRole('link', { name: 'Pilot' })).toHaveCount(0)
      expect(problems.pageErrors).toEqual([])
    })

    test(`follow-ups: create and dismiss@${size.width}`, async ({ page, baseURL }, testInfo) => {
      const route = routes.find((r) => r.name === 'stream-milestone-retrospective')!
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize(size)
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, route, problems)
      const posts: { path: string; body: unknown }[] = []
      // Registered after mockAPI, so they answer first. Without draft the
      // editor starts from the leftovers' titles and bodies, no pilot.
      await page.route(
        (url) => url.pathname === base,
        (r) =>
          r.fulfill({
            status: 200,
            json: { ...paymentsMilestone, permissions: { ...paymentsMilestone.permissions, draft: false } },
          }),
      )
      await page.route(
        (url) => url.pathname === `${base}/followup` || url.pathname === `${base}/followups/dismiss`,
        async (r) => {
          const path = new URL(r.request().url()).pathname.slice(base.length)
          posts.push({ path: `${r.request().method()} ${path}`, body: r.request().postDataJSON() })
          if (path === '/followup') {
            return r.fulfill({ status: 201, json: { iid: 15, webURL: 'https://gitlab.example.com/groups/team-a/-/milestones/15' } })
          }
          return r.fulfill({ status: 202, json: { id: 7, author: 'jo', body: 'create none', createdAt: new Date(now).toISOString() } })
        },
      )
      await page.goto(route.path)
      await route.ready(page)
      const main = page.locator('main')
      await expect(main.locator('[data-drivers] tbody tr')).toHaveCount(3)
      expect(await sideways(page), 'sideways scroll in px').toEqual({ page: 0, pane: 0 })

      const layout = await main.evaluate((m) => {
        const h = (e: Element | null) => e?.getBoundingClientRect().height ?? 0
        return {
          heads: getComputedStyle(m.querySelector('[data-drivers] thead')!).display !== 'none',
          tick: h(m.querySelector('[data-followup] label')),
          stateLink: h(m.querySelector('[data-followup] a')),
          fold: h(m.querySelector('[data-followup] summary')),
          facts: [...m.querySelectorAll('[data-retro-facts] a')].map(h),
          buttons: [...m.querySelectorAll('[data-dismiss] button, [data-draft] button')].map(h),
        }
      })
      expect(layout.heads, 'cost driver heads shown').toBe(!phone)
      expect(layout.buttons).toHaveLength(2)
      if (phone) {
        for (const v of [layout.tick, layout.stateLink, layout.fold, ...layout.facts, ...layout.buttons]) {
          expect(v, 'hit area on a phone').toBeGreaterThanOrEqual(44)
        }
      }
      const tab = shot(testInfo.project.outputDir, 'milestone-retro')
      await page.screenshot({ path: tab, fullPage: true })
      await testInfo.attach('screenshot', { path: tab, contentType: 'image/png' })

      // Tick leftover 1, draft from it, edit, create.
      await main.getByRole('checkbox', { name: 'Take leftover 1 into a follow-up milestone' }).check()
      await main.getByRole('button', { name: 'Draft follow-up milestone' }).click()
      const editor = main.locator('[data-editor]')
      const title = editor.getByLabel('Title')
      await expect(title).toHaveValue('Follow-ups of Payment providers: refunds, partial captures and the provider switch')
      const fontSize = (l: ReturnType<Page['locator']>) => l.evaluate((e) => getComputedStyle(e).fontSize)
      expect(await fontSize(title), 'title font size').toBe(phone ? '16px' : '14px')
      expect(await fontSize(editor.getByLabel('Description')), 'description font size').toBe(phone ? '16px' : '13px')
      await expect(editor.locator('.md strong')).toHaveText('publish:image')
      expect(await sideways(page), 'sideways scroll in px').toEqual({ page: 0, pane: 0 })
      await editor.screenshot({ path: shot(testInfo.project.outputDir, 'milestone-retro-editor') })
      await title.fill('Registry retries')
      await editor.getByRole('button', { name: 'Create milestone and start autopilot' }).click()
      await expect(main.getByRole('status').filter({ hasText: 'Created the milestone %15' })).toBeVisible()
      expect(posts).toEqual([
        {
          path: 'POST /followup',
          body: {
            followUps: [1],
            title: 'Registry retries',
            description: expect.stringContaining('## Retry the registry push in the release job'),
          },
        },
      ])

      // Dismiss: the dialog closes by back without posting, then confirms.
      const dialog = page.getByRole('dialog')
      await main.getByRole('button', { name: 'Dismiss remaining' }).click()
      await expect(dialog).toBeVisible()
      await page.goBack()
      await expect(dialog).toBeHidden()
      await expect(page).toHaveURL(/\/milestones\/14\?tab=retrospective$/)
      expect(posts).toHaveLength(1)
      await main.getByRole('button', { name: 'Dismiss remaining' }).click()
      await expect(dialog).toContainText('create none')
      const confirm = dialog.getByRole('button', { name: 'Dismiss them' })
      // Polled: the dialog scales in, a box measured during it is smaller.
      if (phone) await expect.poll(async () => (await confirm.boundingBox())!.height, { message: 'Dismiss them height' }).toBeGreaterThanOrEqual(44)
      expect(await sideways(page), 'sideways scroll in px').toEqual({ page: 0, pane: 0 })
      await page.screenshot({ path: shot(testInfo.project.outputDir, 'milestone-retro-dismiss') })
      await confirm.click()
      await expect(dialog).toBeHidden()
      await expect(main.getByRole('status').filter({ hasText: 'Dismissing…' })).toBeVisible()
      expect(posts[1]).toEqual({ path: 'POST /followups/dismiss', body: {} })
      await expect(page).toHaveURL(/\/milestones\/14\?tab=retrospective$/)
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }
})

// The Spend tab (SpendPanel.vue, ModelBar.vue, R12), utilities only: the
// comparison tables keep their columns at every width and scroll inside
// their own container on a phone, never the page or the content pane. The
// figures are the fixture's (e2e/fixtures/spend.ts). On a phone the
// drill-down links (crumbs, the bar unit, a row's level) are 44 px high.
test.describe('spend', () => {
  async function sideways(page: Page) {
    return page.evaluate(() => {
      const doc = document.scrollingElement ?? document.documentElement
      const main = document.querySelector('main')!
      return { page: doc.scrollWidth - doc.clientWidth, pane: main.scrollWidth - main.clientWidth }
    })
  }

  // overflow: how far each comparison table's container scrolls sideways,
  // by its data-spend name.
  async function overflow(page: Page) {
    return page.locator('main [data-spend]').evaluateAll((els) =>
      Object.fromEntries(els.map((e) => [e.getAttribute('data-spend'), e.scrollWidth - e.clientWidth])),
    )
  }

  const pages = [
    {
      name: 'stream-project-metrics',
      total: '$48.20',
      // Sorted by the API, as the fixture lists them.
      costs: ['$9.85', '$21.10', '$17.30'],
      lines: { written: '+5820/−1460', merged: '+1610/−390', per100: '$2.41' },
    },
    {
      name: 'stream-milestone-metrics',
      total: '$9.85',
      costs: ['$2.30', '$4.13', '$3.42'],
      // Partial: merged lines are a lower bound, the cost per 100 an upper one.
      lines: { written: '+1240/−310', merged: '≥ +212/−38', measured: '2 of 3 measured', per100: '≤ $3.02' },
    },
  ]

  for (const size of widths) {
    const phone = size.width < 760
    const shot = (outputDir: string, name: string) => join(outputDir, '..', 'screenshots', `${name}@${size.width}.png`)

    for (const p of pages) {
      test(`${p.name} tables scroll in their container@${size.width}`, async ({ page, baseURL }, testInfo) => {
        const route = routes.find((r) => r.name === p.name)!
        const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
        await page.setViewportSize(size)
        await page.clock.setFixedTime(now)
        await watch(page, new URL(baseURL ?? '').origin, problems)
        await mockAPI(page, route, problems)
        await page.goto(route.path)
        await route.ready(page)
        const main = page.locator('main')

        // Figures unchanged.
        await expect(main.locator('[data-spend-totals] strong')).toHaveText(p.total)
        const rows = main.locator('[data-spend="children"] tbody tr')
        await expect(rows).toHaveCount(p.costs.length)
        for (const [i, c] of p.costs.entries()) await expect(rows.nth(i)).toContainText(c)
        await expect(main.locator('[data-spend="model"] tbody tr').first()).toContainText('$19.40')
        // The lines next to the cost (R17), and the written lines of the
        // implementer kinds in By kind.
        const lines = main.locator('[data-spend-lines]')
        await expect(lines.locator('[data-lines=written]')).toHaveText(p.lines.written)
        await expect(lines.locator('[data-lines=merged]')).toHaveText(p.lines.merged)
        const measured = 'measured' in p.lines ? p.lines.measured : undefined
        if (measured) await expect(lines.locator('[data-stat-tile]').filter({ has: page.locator('[data-lines=merged]') })).toContainText(measured)
        await expect(lines.locator('[data-lines=per100]')).toHaveText(p.lines.per100)
        const kinds = main.locator('[data-spend="kind"]')
        await expect(kinds.locator('thead')).toContainText('Lines')
        await expect(kinds.locator('tbody tr').filter({ hasText: 'implement' })).toContainText('+1240/−310')
        await expect(kinds.locator('tbody tr').filter({ hasText: 'review' })).toContainText('—')

        expect(await sideways(page), 'sideways scroll in px').toEqual({ page: 0, pane: 0 })
        // Tables keep their heads at every width: they do not stack.
        expect(await main.locator('[data-spend] thead').evaluateAll((hs) => hs.every((h) => getComputedStyle(h).display !== 'none'))).toBe(true)
        if (phone) {
          const scrolls = await overflow(page)
          expect(scrolls.children, 'the children table scrolls in its container').toBeGreaterThan(0)
          expect(scrolls['kind-model'], 'the kind and model table scrolls in its container').toBeGreaterThan(0)
          const heights = await main.evaluate((m) =>
            [...m.querySelectorAll('[data-spend-crumbs] a, [data-spend-unit] [role=tab], [data-spend="children"] tbody a')].map((a) => ({
              text: a.textContent!.trim().slice(0, 30),
              height: Math.round(a.getBoundingClientRect().height),
            })),
          )
          expect(heights.length).toBeGreaterThan(2)
          expect(heights.filter((h) => h.height < 44), 'drill-down links under 44 px').toEqual([])
        }
        const tab = shot(testInfo.project.outputDir, p.name)
        await page.screenshot({ path: tab, fullPage: true })
        await testInfo.attach('screenshot', { path: tab, contentType: 'image/png' })
        expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
      })
    }

    // A run's calls, the widest table (eleven columns).
    test(`stream-milestone-metrics calls of a run@${size.width}`, async ({ page, baseURL }, testInfo) => {
      const route = routes.find((r) => r.name === 'stream-milestone-metrics')!
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize(size)
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, route, problems)
      await page.goto(`${route.path}&spendIssue=281&spendTask=shop-281-implement&spendRun=2`)
      const main = page.locator('main')
      const rows = main.locator('[data-spend="children"] tbody tr')
      await expect(rows).toHaveCount(1)
      await expect(rows.first()).toContainText('claude/claude-opus-5-5')
      await expect(rows.first()).toContainText('$1.32')
      await expect(main.locator('[data-spend-totals] strong')).toHaveText('$1.32')
      expect(await sideways(page), 'sideways scroll in px').toEqual({ page: 0, pane: 0 })
      if (phone) expect((await overflow(page)).children, 'the calls table scrolls in its container').toBeGreaterThan(0)
      const tab = shot(testInfo.project.outputDir, 'stream-milestone-metrics-calls')
      await page.screenshot({ path: tab, fullPage: true })
      await testInfo.attach('screenshot', { path: tab, contentType: 'image/png' })
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })

    // ?tab=spend, the old name, opens the Metrics tab, and the drill-down
    // still walks milestone, issue, run and call, its links on ?tab=metrics.
    test(`stream-milestone ?tab=spend opens Metrics, drill-down unchanged@${size.width}`, async ({ page, baseURL }) => {
      const route = routes.find((r) => r.name === 'stream-milestone-metrics')!
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize(size)
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, route, problems)
      await page.goto('/projects/team-a/shop/milestones/14?tab=spend')
      const main = page.locator('main')
      const strip = main.getByRole('navigation', { name: 'View' })
      await expect(strip.getByRole('link', { name: 'Metrics' })).toHaveAttribute('aria-current', 'page')
      await expect(strip.getByRole('link', { name: 'Spend' })).toHaveCount(0)
      await expect(main.locator('[data-spend-totals] strong')).toHaveText('$9.85')
      await expect(main.locator('[data-spend-lines] [data-lines=per100]')).toHaveText('≤ $3.02')

      // Milestone → issue: the issue's link is on ?tab=metrics.
      const issue = main.locator('[data-spend="children"] tbody a').filter({ hasText: 'Support refunds through the payment provider' })
      await expect(issue).toHaveAttribute('href', /\/milestones\/14\?tab=metrics&spendIssue=281$/)
      await issue.click()
      await expect(page).toHaveURL(/\/milestones\/14\?tab=metrics&spendIssue=281$/)
      await expect(main.locator('[data-spend-crumbs]')).toContainText('#281')

      // A run's calls, opened from an old link, and back up by the crumbs.
      await page.goto('/projects/team-a/shop/milestones/14?tab=spend&spendIssue=281&spendTask=shop-281-implement&spendRun=2')
      await expect(main.locator('[data-spend-totals] strong')).toHaveText('$1.32')
      await expect(main.locator('[data-spend="children"] tbody tr')).toHaveCount(1)
      // A run has no merged lines, only the written ones.
      await expect(main.locator('[data-spend-lines] [data-lines=merged]')).toHaveCount(0)
      const crumbs = main.locator('[data-spend-crumbs] a')
      await crumbs.nth(1).click()
      await expect(page).toHaveURL(/\/milestones\/14\?tab=metrics$/)
      await expect(main.locator('[data-spend-totals] strong')).toHaveText('$9.85')
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }
})

// The research page and a research run (Research.vue, ResearchRun.vue,
// ResearchResult.vue and blocks/*, R12), utilities only: no sideways scroll;
// the report's fixture has every block type. Its table keeps its columns and
// scrolls inside its own container on a phone; the figures, items and links
// stack there; the header's links and buttons are 44 px high on phones.
test.describe('research pages', () => {
  async function sideways(page: Page) {
    return page.evaluate(() => {
      const doc = document.scrollingElement ?? document.documentElement
      const main = document.querySelector('main')!
      return { page: doc.scrollWidth - doc.clientWidth, pane: main.scrollWidth - main.clientWidth }
    })
  }

  for (const size of widths) {
    const phone = size.width < 760
    const shot = (outputDir: string, name: string) => join(outputDir, '..', 'screenshots', `${name}@${size.width}.png`)

    for (const name of ['research-report', 'research-run'] as const) {
      test(`${name} blocks@${size.width}`, async ({ page, baseURL }, testInfo) => {
        const route = routes.find((r) => r.name === name)!
        const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
        await page.setViewportSize(size)
        await page.clock.setFixedTime(now)
        await watch(page, new URL(baseURL ?? '').origin, problems)
        await mockAPI(page, route, problems)
        await page.goto(route.path)
        await route.ready(page)
        const main = page.locator('main')

        // Every block type renders: headings, markdown, figures, table,
        // items and links.
        await expect(main.getByRole('heading', { name: 'Findings' })).toBeVisible()
        await expect(main.getByRole('heading', { name: 'Shops in detail' })).toBeVisible()
        await expect(main.locator('.md strong').filter({ hasText: 'three steps' })).toBeVisible()
        await expect(main.locator('[data-block=stats] [data-stat-tile]')).toHaveCount(3)
        await expect(main.locator('[data-block=table] tbody tr')).toHaveCount(3)
        await expect(main.locator('[data-block=items] > li')).toHaveCount(2)
        await expect(main.locator('[data-block=items] .md strong')).toHaveText('guest')
        await expect(main.locator('[data-block=links] a')).toHaveCount(2)
        expect(await sideways(page), 'sideways scroll in px').toEqual({ page: 0, pane: 0 })

        const layout = await main.evaluate((m) => {
          const table = m.querySelector('[data-block=table]')!
          const tops = new Set([...m.querySelectorAll('[data-block=stats] [data-stat-tile]')].map((e) => Math.round(e.getBoundingClientRect().top)))
          const h = (e: Element) => e.getBoundingClientRect().height
          return {
            tableScroll: table.scrollWidth - table.clientWidth,
            heads: table.querySelectorAll('thead th').length,
            statRows: tops.size,
            links: [...m.querySelectorAll('[data-block=links] a, [data-block=items] li > div:first-child a')].map(h),
            head: [...m.querySelectorAll('[data-research-head] button, [data-research-head] a, [data-run-line] a')].map(h),
          }
        })
        expect(layout.heads, 'table columns').toBe(4)
        if (phone) {
          expect(layout.tableScroll, 'the table scrolls inside its container').toBeGreaterThan(0)
          expect(layout.statRows, 'figures stack').toBeGreaterThan(1)
          for (const v of [...layout.links, ...layout.head]) expect(v, 'hit area on a phone').toBeGreaterThanOrEqual(44)
        } else if (size.width >= 1180) {
          // On a tablet the rail takes its share: the table may scroll in
          // its container there, the page still does not (checked above).
          expect(layout.tableScroll, 'the table fits').toBe(0)
          expect(layout.statRows, 'figures in one row').toBe(1)
        }
        if (name === 'research-report') {
          // The header's controls: Delete and Run history, and the run line.
          expect(layout.head).toHaveLength(3)
          await expect(main.getByRole('button', { name: 'Delete' })).toBeVisible()
        } else {
          await expect(main.locator('[data-run-facts] [data-stat-tile]')).toHaveCount(5)
          await expect(main.locator('[data-run-facts]')).toContainText('claude/claude-opus-5-5 (high)')
        }
        const file = shot(testInfo.project.outputDir, name)
        await page.screenshot({ path: file, fullPage: true })
        await testInfo.attach('screenshot', { path: file, contentType: 'image/png' })
        expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
      })
    }

    test(`research news flash@${size.width}`, async ({ page, baseURL }, testInfo) => {
      const route = routes.find((r) => r.name === 'research')!
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize(size)
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, route, problems)
      await page.goto(route.path)
      await route.ready(page)
      const main = page.locator('main')
      // Grouped by topic; the prompt is block markdown.
      await expect(main.locator('[data-block=items]')).toHaveCount(3)
      await expect(main.locator('[data-research-head] .md li')).toHaveCount(3)
      // The schedule in words; the raw cron is its tooltip.
      await expect(main.locator('[data-research-facts] [data-schedule]')).toHaveText('daily at 07:00 Europe/Berlin')
      expect(await sideways(page), 'sideways scroll in px').toEqual({ page: 0, pane: 0 })
      if (phone) {
        const heights = await main.evaluate((m) =>
          [...m.querySelectorAll('[data-research-head] [data-slot=links] a, [data-research-feeds] a, [data-run-line] a, [data-block=items] li > div:first-child a')].map(
            (e) => e.getBoundingClientRect().height,
          ),
        )
        expect(heights).toHaveLength(1 + 2 + 1 + 3)
        for (const v of heights) expect(v, 'hit area on a phone').toBeGreaterThanOrEqual(44)
      }
      const file = shot(testInfo.project.outputDir, 'research-news')
      await page.screenshot({ path: file, fullPage: true })
      await testInfo.attach('screenshot', { path: file, contentType: 'image/png' })
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }
})

// The Board tab (Board.vue, TaskCard.vue, ProjectBoards.vue, R12),
// utilities only: four columns side by side on desktop (beside the context
// panel too, from 1280 px), two on a tablet, stacked on a phone. Every column keeps its heading and count, the cards
// stay inside their column with wrapping titles and are at least 44 px
// high, and on a phone the milestone headings' links are 44 px high.
test.describe('board', () => {
  for (const size of widths) {
    const phone = size.width < 760
    const perRow = phone ? 1 : size.width < 1180 ? 2 : 4
    for (const name of ['stream-project-board', 'stream-milestone-board']) {
      test(`${name} columns and cards@${size.width}`, async ({ page, baseURL }, testInfo) => {
        const route = routes.find((r) => r.name === name)!
        const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
        await page.setViewportSize(size)
        await page.clock.setFixedTime(now)
        await watch(page, new URL(baseURL ?? '').origin, problems)
        await mockAPI(page, route, problems)
        await page.goto(route.path)
        await route.ready(page)

        const boards = await page.locator('main [data-board]').evaluateAll((els) =>
          els.map((b) => {
            const box = (e: Element) => e.getBoundingClientRect()
            const columns = [...b.querySelectorAll('[data-column]')]
            return {
              columns: columns.map((c) => c.getAttribute('data-column')),
              counts: columns.map((c) => Number(c.querySelector('[data-count]')!.textContent!.trim())),
              cardsPerColumn: columns.map((c) => c.querySelectorAll('[data-task-card]').length),
              headingsShown: columns.every((c) => box(c.querySelector('header')!).height > 0),
              lefts: [...new Set(columns.map((c) => Math.round(box(c).left)))].length,
              cards: [...b.querySelectorAll('[data-task-card]')].map((card) => {
                const col = box(card.closest('[data-column]')!)
                const r = box(card)
                const title = card.querySelector('[data-title]')!
                return {
                  height: r.height,
                  inside: r.left >= col.left - 0.5 && r.right <= col.right + 0.5,
                  titleInside: title.scrollWidth <= title.clientWidth,
                }
              }),
              inside: b.scrollWidth <= b.clientWidth,
            }
          }),
        )
        expect(boards.length).toBeGreaterThan(0)
        for (const b of boards) {
          expect(b.columns).toEqual(['progress', 'attention', 'ci', 'review'])
          expect(b.counts).toEqual(b.cardsPerColumn)
          expect(b.headingsShown, 'every column shows its heading and count').toBe(true)
          expect(b.lefts, 'columns side by side').toBe(perRow)
          expect(b.inside, 'no sideways scroll in the board').toBe(true)
          for (const c of b.cards) {
            expect(c.height, 'card height').toBeGreaterThanOrEqual(44)
            expect(c.inside, 'card inside its column').toBe(true)
            expect(c.titleInside, 'title wraps').toBe(true)
          }
        }
        // Not by colour alone: each card's status dot comes with the stage
        // in text (stageInfo in format.ts), which a screen reader reads.
        const stages = /^(Pending|Working|Waiting|Needs input|CI|Review|Planned|Failed|Blocked)$/
        for (const card of await page.locator('main [data-task-card]').all()) {
          await expect(card.getByText(stages)).toHaveCount(1)
        }
        if (phone) {
          const links = await page
            .locator('main [data-board-milestone] > .row a')
            .evaluateAll((as) => as.map((a) => a.getBoundingClientRect().height))
          for (const h of links) expect(h, 'heading link height on a phone').toBeGreaterThanOrEqual(44)
        }
        const overflow = await page.evaluate(() => {
          const doc = document.scrollingElement ?? document.documentElement
          const main = document.querySelector('main')!
          return { page: doc.scrollWidth - doc.clientWidth, pane: main.scrollWidth - main.clientWidth }
        })
        expect(overflow, 'sideways scroll in px').toEqual({ page: 0, pane: 0 })

        const shot = join(testInfo.project.outputDir, '..', 'screenshots', `board-${name.split('-')[1]}@${size.width}.png`)
        await page.screenshot({ path: shot, fullPage: true })
        await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
        expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
      })
    }
  }
})

// The research list and the one-off form (Researches.vue, ResearchNew.vue,
// R12), utilities and Nuxt UI fields: no sideways scroll; on a phone the
// cards and the form's controls are at least 44 px high and its inputs 16 px.
// Submitting posts what was chosen and opens the new research; a 400 about a
// field shows on that field.
test.describe('research list and form', () => {
  async function sideways(page: Page) {
    return page.evaluate(() => {
      const doc = document.scrollingElement ?? document.documentElement
      const main = document.querySelector('main')!
      return { page: doc.scrollWidth - doc.clientWidth, pane: main.scrollWidth - main.clientWidth }
    })
  }

  async function open(page: Page, baseURL: string | undefined, name: string, size: { width: number; height: number }) {
    const route = routes.find((r) => r.name === name)!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize(size)
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    return { route, problems }
  }

  // posts answers POST /researches with status and json, after mockAPI so it
  // answers first, and keeps the bodies.
  async function posts(page: Page, status: number, json: unknown) {
    const seen: unknown[] = []
    await page.route('**/api/v1/researches', async (r) => {
      if (r.request().method() !== 'POST') return r.fallback()
      seen.push(r.request().postDataJSON())
      return r.fulfill({ status, json })
    })
    return seen
  }

  for (const size of widths) {
    const phone = size.width < 760
    const shot = (outputDir: string, name: string) => join(outputDir, '..', 'screenshots', `${name}@${size.width}.png`)

    test(`research list@${size.width}`, async ({ page, baseURL }, testInfo) => {
      const { route, problems } = await open(page, baseURL, 'researches', size)
      await page.goto(route.path)
      await route.ready(page)
      const main = page.locator('main')
      const cards = main.locator('[data-research]')
      expect(await cards.count()).toBeGreaterThan(1)
      expect(await sideways(page), 'sideways scroll in px').toEqual({ page: 0, pane: 0 })
      if (phone) {
        const h = (await main.getByRole('link', { name: 'New research' }).boundingBox())!.height
        expect(h, 'New research height').toBeGreaterThanOrEqual(44)
      }
      // The name's link covers the card: a tap on its lower part opens it.
      const card = cards.filter({ hasText: 'payments-news' })
      const box = (await card.boundingBox())!
      await page.mouse.click(box.x + box.width - 12, box.y + box.height - 8)
      await expect(page).toHaveURL(/\/research\/research\/payments-news$/)
      const file = shot(testInfo.project.outputDir, 'research-list')
      await page.goBack()
      await route.ready(page)
      await page.screenshot({ path: file, fullPage: true })
      await testInfo.attach('screenshot', { path: file, contentType: 'image/png' })
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })

    test(`research form submits@${size.width}`, async ({ page, baseURL }, testInfo) => {
      const { route, problems } = await open(page, baseURL, 'research-new', size)
      const seen = await posts(page, 201, { namespace: 'research', name: 'payments-news' })
      await page.goto(route.path)
      await route.ready(page)
      const form = page.locator('main [data-research-form]')
      await expect(form.getByRole('button', { name: 'Start research' })).toBeDisabled()

      await form.getByLabel('Question').fill('Which shops offer **guest** checkout?')
      await expect(form.locator('[data-counter]')).toHaveText('37 / 16384')
      await form.getByLabel(/deep/).check()
      await form.getByRole('combobox', { name: 'View' }).click()
      await page.getByRole('option', { name: 'News flash' }).click()
      await form.getByLabel('Topics').fill('checkout, payments, ')
      // The unavailable project cannot be picked.
      await form.getByRole('combobox', { name: 'Project' }).click()
      await expect(page.getByRole('option', { name: /unavailable/ })).toHaveAttribute('data-disabled', '')
      await page.keyboard.press('Escape')
      await form.getByRole('combobox', { name: 'Agent' }).click()
      await page.getByRole('option', { name: 'claude/opus' }).click()
      await form.getByRole('combobox', { name: 'Effort' }).click()
      await page.getByRole('option', { name: 'high' }).click()

      // A closing select keeps the rest of the page aria-hidden until its
      // exit animation ends; measure once it is gone.
      await expect.poll(() => form.evaluate((f) => !!f.closest('[aria-hidden="true"]'))).toBe(false)
      expect(await sideways(page), 'sideways scroll in px').toEqual({ page: 0, pane: 0 })
      const sizes = await form.evaluate((f) =>
        [...f.querySelectorAll<HTMLElement>('textarea, input:not([type=radio]), button:not([role=radio]), [data-field=depth] [data-slot=item]')]
          .filter((e) => !e.closest('[aria-hidden="true"]') && e.getBoundingClientRect().width > 0)
          .map((e) => ({
            tag: e.tagName.toLowerCase(),
            height: e.getBoundingClientRect().height,
            font: parseFloat(getComputedStyle(e).fontSize),
          })),
      )
      expect(sizes.length).toBeGreaterThan(6)
      for (const s of sizes) {
        if (phone) expect(s.height, `${s.tag} height on a phone`).toBeGreaterThanOrEqual(44)
        if (s.tag === 'textarea' || s.tag === 'input') {
          if (phone) expect(s.font, 'input font size on a phone').toBe(16)
          else expect(s.font, 'input font size').toBeLessThan(16)
        }
      }
      const file = shot(testInfo.project.outputDir, 'research-new')
      await page.screenshot({ path: file, fullPage: true })
      await testInfo.attach('screenshot', { path: file, contentType: 'image/png' })

      await form.getByRole('button', { name: 'Start research' }).click()
      await expect(page).toHaveURL(/\/research\/research\/payments-news$/)
      expect(seen).toEqual([
        {
          project: 'shop',
          prompt: 'Which shops offer **guest** checkout?',
          depth: 'deep',
          view: 'newsflash',
          topics: ['checkout', 'payments'],
          agent: { engine: 'claude', model: 'claude-opus-5-5', effort: 'high' },
        },
      ])
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })

    test(`research form field error@${size.width}`, async ({ page, baseURL }, testInfo) => {
      const { route, problems } = await open(page, baseURL, 'research-new', size)
      const seen = await posts(page, 400, { error: 'a topic must have 1 to 64 characters', field: 'topics' })
      await page.goto(route.path)
      await route.ready(page)
      const form = page.locator('main [data-research-form]')
      await form.getByLabel('Question').fill('What changed in Postgres 19?')
      await form.getByLabel('Topics').fill('postgres')
      await form.getByLabel('Question').press('Control+Enter')

      // The error sits in the Topics field, which is marked invalid; the
      // form stays, nothing else shows an error.
      const topics = form.getByLabel('Topics')
      await expect(topics).toHaveAttribute('aria-invalid', 'true')
      // The Topics field's error is the one its input is described by.
      const error = (await topics.getAttribute('aria-describedby'))?.split(' ').find((id) => id.endsWith('-error'))
      expect(error, 'Topics is described by its error').toBeTruthy()
      await expect(form.locator(`[id="${error}"]`)).toHaveText('a topic must have 1 to 64 characters')
      await expect(form.getByText('a topic must have 1 to 64 characters')).toHaveCount(1)
      await expect(form.getByLabel('Question')).not.toHaveAttribute('aria-invalid', 'true')
      await expect(page).toHaveURL(/\/research\/new$/)
      expect(seen).toHaveLength(1)
      expect(await sideways(page), 'sideways scroll in px').toEqual({ page: 0, pane: 0 })
      const file = shot(testInfo.project.outputDir, 'research-new-error')
      await page.screenshot({ path: file, fullPage: true })
      await testInfo.attach('screenshot', { path: file, contentType: 'image/png' })
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }
})

// The account menu says how long the login lasts (RailNav.vue,
// loginLasts): renewing, fixed, and nothing without idleUntil. At 375 px
// (the menu opened from the rail sheet) the line wraps on the screen, in
// both color schemes.
test.describe('login lifetime line', () => {
  const start = routes.find((r) => r.name === 'stream-project-cockpit')!
  const variants = [
    { name: 'renewing', me: { renewing: true, idleUntil: '2030-01-08T09:00:00Z' }, text: /^Signed in until .*\d.* unless you are away longer$/ },
    { name: 'fixed', me: { renewing: false, idleUntil: '2030-01-08T09:00:00Z' }, text: /^Signed in until .*\d/ },
    { name: 'none', me: { renewing: false, idleUntil: null }, text: null },
  ]
  for (const colorScheme of ['light', 'dark'] as const) {
    for (const v of variants) {
      test(`${v.name} in ${colorScheme}@375`, async ({ page, baseURL }, testInfo) => {
        const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
        await page.emulateMedia({ colorScheme })
        await page.setViewportSize({ width: 375, height: 812 })
        await page.clock.setFixedTime(now)
        await watch(page, new URL(baseURL ?? '').origin, problems)
        await mockAPI(page, start, problems)
        await page.route('**/api/v1/me', (r) => r.fulfill({ status: 200, json: { username: 'jo', roles: ['owner'], authMode: 'oidc', ...v.me } }))
        await page.goto(start.path)
        await start.ready(page)
        await page.getByRole('navigation', { name: 'Sections' }).getByRole('button', { name: 'Projects' }).click()
        const sheet = page.getByRole('dialog')
        await sheet.evaluate((e) => Promise.all(e.getAnimations().map((a) => a.finished)))
        const line = (await openAccountMenu(page)).locator('[data-login-lasts]')
        if (v.text) {
          await expect(line).toHaveText(v.text)
          await line.scrollIntoViewIfNeeded()
          const box = (await line.boundingBox())!
          expect(box.x + box.width, 'inside the viewport').toBeLessThanOrEqual(375)
          const shot = join(testInfo.project.outputDir, '..', 'screenshots', `login-lasts-${v.name}-${colorScheme}@375.png`)
          await page.screenshot({ path: shot })
          await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
        } else {
          await expect(line).toHaveCount(0)
        }
        expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0)
      })
    }
  }
})

// The account menu says which release runs and whether a newer one is on its
// way (RailNav.vue, aboutLine). At 375 px it opens from the rail sheet.
test.describe('about line', () => {
  const start = routes.find((r) => r.name === 'stream-project-cockpit')!
  for (const colorScheme of ['light', 'dark'] as const) {
    test(`version and update note in ${colorScheme}@375`, async ({ page, baseURL }) => {
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.emulateMedia({ colorScheme })
      await page.setViewportSize({ width: 375, height: 812 })
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, start, problems)
      await page.goto(start.path)
      await start.ready(page)
      await page.getByRole('navigation', { name: 'Sections' }).getByRole('button', { name: 'Projects' }).click()
      const sheet = page.getByRole('dialog')
      await sheet.evaluate((e) => Promise.all(e.getAnimations().map((a) => a.finished)))
      const menu = await openAccountMenu(page)
      await expect(menu.locator('[data-about-version]')).toHaveText('ai-operator 2026.11.3')
      const note = menu.locator('[data-about-note]')
      await expect(note).toHaveText('Update to 2026.11.4 rolling out')
      await note.scrollIntoViewIfNeeded()
      const box = (await note.boundingBox())!
      expect(box.x + box.width, 'inside the viewport').toBeLessThanOrEqual(375)
      expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0)
    })
  }
})

// The ⌘K palette (SearchPalette.vue): Ctrl+K opens it from any page, also
// inside a text field, the keyboard alone picks an item, Escape and back
// close it. Projects and milestones are filtered here, issues and merge
// requests come from GET /search.
test.describe('search palette', () => {
  const start = routes.find((r) => r.name === 'stream-project-cockpit')!
  const placeholder = 'Search projects, milestones, issues, !MR'

  // No fixed clock: Vue skips a handler attached at the event's own
  // Date.now(), which a frozen clock makes equal (see the rail sheet).
  async function open(page: Page, baseURL: string | undefined, width: number): Promise<Problems> {
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width, height: width === 375 ? 812 : 800 })
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, start, problems)
    await page.goto(start.path)
    await start.ready(page)
    await page.keyboard.press('Control+K')
    await expect(page.getByPlaceholder(placeholder)).toBeFocused()
    return problems
  }

  async function noProblems(page: Page, problems: Problems): Promise<void> {
    problems.csp.push(...(await page.evaluate(() => (window as unknown as { __cspViolations: string[] }).__cspViolations)))
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  }

  // The visible buttons: rail header on desktop, top bar on phones.
  for (const [width, name] of [[1280, /^Search \(/], [375, 'Search']] as const) {
    test(`the search button opens the palette@${width}`, journeyAt(width), async ({ page, baseURL }) => {
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize({ width, height: width === 375 ? 812 : 800 })
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, start, problems)
      await page.goto(start.path)
      await start.ready(page)
      const button = page.getByRole('button', { name })
      await button.focus()
      await page.keyboard.press('Enter')
      await expect(page.getByRole('dialog')).toBeVisible()
      await expect(page.getByPlaceholder(placeholder)).toBeFocused()
      expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0)
      // Escape closes it and the focus is back on the button (Decision 6).
      await page.keyboard.press('Escape')
      await expect(page.getByRole('dialog')).toBeHidden()
      await expect(button).toBeFocused()
      await noProblems(page, problems)
    })
  }

  // Hints are UTooltip, not title (decision 7): they show on focus too.
  test('the search button shows its hint on focus@1280', async ({ page, baseURL }) => {
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width: 1280, height: 800 })
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, start, problems)
    await page.goto(start.path)
    await start.ready(page)
    await page.getByRole('button', { name: /^Search \(/ }).focus()
    await expect(page.getByRole('tooltip')).toHaveText(/^Search \(/)
    await noProblems(page, problems)
  })

  const picks = [
    { what: 'a milestone', type: 'captures', option: /^%14 Payment providers/, url: /\/projects\/team-a\/shop\/milestones\/14$/ },
    { what: 'a merge request', type: '!298', option: /^#281 Support refunds/, url: /\/projects\/team-a\/shop\/tasks\/shop-281-implement$/ },
  ]
  for (const width of [375, 1280]) {
    for (const p of picks) {
      test(`the keyboard opens ${p.what}@${width}`, async ({ page, baseURL }) => {
        const problems = await open(page, baseURL, width)
        await page.keyboard.type(p.type)
        const options = page.getByRole('dialog').getByRole('option')
        await expect(options).toHaveCount(1)
        await expect(options.first()).toHaveText(p.option)
        await page.keyboard.press('ArrowDown')
        await page.keyboard.press('Enter')
        await expect(page).toHaveURL(p.url)
        await expect(page.getByRole('dialog')).toBeHidden()
        await expect.poll(() => page.evaluate(() => (history.state as Record<string, unknown> | null)?.__sheet), 'the entry is gone').toBeUndefined()
        // The route focus wins over the focus return (Decisions 4 and 6):
        // the h1 keeps it once the palette has gone.
        const h1 = page.locator('main h1')
        await expect(h1).toBeFocused({ timeout: 5000 })
        await page.waitForTimeout(500)
        await expect(h1).toBeFocused()
        await noProblems(page, problems)
      })
    }
  }

  const closes: { how: string; close: (page: Page) => Promise<void> }[] = [
    { how: 'Escape', close: (page) => page.keyboard.press('Escape') },
    { how: 'back', close: (page) => page.evaluate(() => history.back()) },
    { how: 'Control+K in its input', close: (page) => page.keyboard.press('Control+K') },
  ]
  for (const { how, close } of closes) {
    test(`closes by ${how} and keeps the route@1280`, async ({ page, baseURL }) => {
      const problems = await open(page, baseURL, 1280)
      const url = page.url()
      await expect.poll(() => page.evaluate(() => (history.state as Record<string, unknown> | null)?.__sheet), 'the palette pushed its entry').toBeDefined()
      await close(page)
      await expect(page.getByRole('dialog')).toBeHidden()
      await expect.poll(() => page.evaluate(() => (history.state as Record<string, unknown> | null)?.__sheet), 'the entry is gone').toBeUndefined()
      expect(page.url(), 'the URL is unchanged').toBe(url)
      await noProblems(page, problems)
    })
  }

  for (const colorScheme of ['light', 'dark'] as const) {
    test(`full screen on a phone in ${colorScheme}@375`, async ({ page, baseURL }, testInfo) => {
      await page.emulateMedia({ colorScheme })
      const problems = await open(page, baseURL, 375)
      await page.keyboard.type('shop')
      const dialog = page.getByRole('dialog')
      await expect(dialog.getByRole('option').first()).toHaveText(/^shop/)
      await dialog.evaluate((e) => Promise.all(e.getAnimations().map((a) => a.finished)))
      const box = (await dialog.boundingBox())!
      expect([box.x, box.y, box.width, box.height]).toEqual([0, 0, 375, 812])
      const shot = join(testInfo.project.outputDir, '..', 'screenshots', `search-palette-${colorScheme}@375.png`)
      await page.screenshot({ path: shot })
      await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
      expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0)
      await noProblems(page, problems)
    })
  }
})

// Set children grouped under their set in the rail (R8, src/projectSets.ts):
// explicit projects first, then the set's header with its counts and last
// discovery, then its three children. Screenshots light, dark and 375 px.
test.describe('project sets in the rail', () => {
  const start = routes.find((r) => r.name === 'overview')!
  const cases = [
    { id: 'light@1280', size: { width: 1280, height: 800 }, colorScheme: 'light' as const },
    { id: 'dark@1280', size: { width: 1280, height: 800 }, colorScheme: 'dark' as const },
    { id: 'light@375', size: { width: 375, height: 812 }, colorScheme: 'light' as const },
  ]
  for (const c of cases) {
    test(`groups the children under their set ${c.id}`, async ({ page, baseURL }, testInfo) => {
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize(c.size)
      await page.emulateMedia({ colorScheme: c.colorScheme })
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, start, problems)
      // Registered last, so they answer before the fixtures.
      await page.route((u) => u.pathname === '/api/v1/projects', (r) => r.fulfill({ status: 200, json: withSetProjects }))
      await page.route((u) => u.pathname === '/api/v1/projectsets', (r) => r.fulfill({ status: 200, json: withSet }))
      await page.goto(start.path)
      await start.ready(page)

      let rail = page.locator('.rail')
      if (c.size.width < 760) {
        await page.getByRole('navigation', { name: 'Sections' }).getByRole('button', { name: 'Projects' }).click()
        rail = page.getByRole('dialog')
        await expect(rail).toBeVisible()
        await rail.evaluate((e) => Promise.all(e.getAnimations().map((a) => a.finished)))
      }
      // The set is closed outside its children; its header opens it.
      const head = rail.locator('[data-rail-set]')
      await expect(head).toHaveCount(1)
      const trigger = rail.getByRole('button', { name: /^team-a-group/ })
      await expect(trigger).toHaveAttribute('aria-expanded', 'false')
      await expect(rail.getByRole('link', { name: /^docs/ })).toHaveCount(0)
      await trigger.click()
      await expect(trigger).toHaveAttribute('aria-expanded', 'true')
      await expect(head).toContainText('team-a-group')
      await expect(head.locator('[data-set-counts]')).toHaveText('3 active · 12 dormant · 2 excluded · 1 explicit')
      await expect(head).toContainText('discovered')

      // The order: explicit projects, the header, the children by name.
      const order = await rail
        .locator('nav')
        .locator('[data-rail-set], a[href^="/projects/"]')
        .evaluateAll((els) => els.map((e) => (e.hasAttribute('data-rail-set') ? 'set' : e.getAttribute('href'))))
      expect(order).toEqual([
        '/projects/team-a/shop',
        '/projects/team-b/a-project-with-a-rather-long-name.example',
        'set',
        '/projects/team-a/docs',
        '/projects/team-a/infra-cluster',
        '/projects/team-a/tools-pnpm',
      ])
      if (c.size.width < 760) {
        expect(await rail.evaluate((e) => e.scrollWidth - e.clientWidth)).toBeLessThanOrEqual(0)
      }

      const shot = join(testInfo.project.outputDir, '..', 'screenshots', `rail-sets-${c.id}.png`)
      await page.screenshot({ path: shot })
      await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }

  // A set opens by itself on a child's page, also after a reload, when the
  // projects arrive after the menu (src/railItems.ts, openSets). The child's
  // own page has no fixtures: only CSP and page errors count here.
  test('a set is open on the page of a child@1280', async ({ page, baseURL }) => {
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width: 1280, height: 800 })
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, start, problems)
    await page.route((u) => u.pathname === '/api/v1/projects', (r) => r.fulfill({ status: 200, json: withSetProjects }))
    await page.route((u) => u.pathname === '/api/v1/projectsets', (r) => r.fulfill({ status: 200, json: withSet }))
    await page.goto(start.path)
    await start.ready(page)

    const rail = page.locator('.rail')
    const trigger = rail.getByRole('button', { name: /^team-a-group/ })
    await trigger.click()
    await rail.getByRole('link', { name: /^docs/ }).click()
    await expect(page).toHaveURL(/\/projects\/team-a\/docs$/)
    await expect(rail.getByRole('link', { name: /^docs/ })).toHaveAttribute('aria-current', 'page')

    await page.reload()
    await expect(trigger).toHaveAttribute('aria-expanded', 'true')
    await expect(rail.getByRole('link', { name: /^docs/ })).toHaveAttribute('aria-current', 'page')
    await expect(rail.getByRole('link', { name: /^shop/ })).not.toHaveAttribute('aria-current', 'page')
    expect({ csp: problems.csp, pageErrors: problems.pageErrors, otherOrigin: problems.otherOrigin }).toEqual({ csp: [], pageErrors: [], otherOrigin: [] })
  })
})

// Charts as one sentence each (R7): every canvas on Metrics is an image with a
// label, and "Show as table" is the next Tab stop after the chart's section
// control.
test('metrics: canvases are labelled images and Show as table is one Tab away', async ({ page, baseURL }) => {
  const route = routes.find((r) => r.name === 'metrics')!
  const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
  await page.setViewportSize({ width: 1280, height: 900 })
  await page.clock.setFixedTime(now)
  await watch(page, new URL(baseURL ?? '').origin, problems)
  await mockAPI(page, route, problems)
  await page.goto(route.path)
  await route.ready(page)

  const canvases = page.locator('main canvas')
  expect(await canvases.count()).toBeGreaterThan(0)
  for (const c of await canvases.all()) {
    await expect(c).toHaveAttribute('role', 'img')
    await expect(c).toHaveAttribute('aria-label', /\S/)
  }
  // Tab from the control before the Spend chart reaches its toggle.
  const spend = page.locator('[data-chart=spend]')
  const toggle = spend.getByRole('button', { name: 'Show as table' })
  await spend.locator('[data-chart-legend]').scrollIntoViewIfNeeded()
  await toggle.focus()
  await page.keyboard.press('Shift+Tab')
  await page.keyboard.press('Tab')
  await expect(toggle).toBeFocused()
  await page.keyboard.press('Enter')
  await expect(spend.getByRole('table')).toBeVisible()
  await expect(spend.getByRole('button', { name: 'Hide table' })).toBeVisible()
})

// Heatmap cells (the History section of the project's sidebar,
// ProjectHistory.vue; R7): a label with the date and the count, and a text
// summary.
test('heatmap cells carry a date and count label@1280', async ({ page, baseURL }) => {
  const route = routes.find((r) => r.name === 'stream-project-cockpit')!
  const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
  await page.setViewportSize({ width: 1280, height: 900 })
  await page.clock.setFixedTime(now)
  await watch(page, new URL(baseURL ?? '').origin, problems)
  await mockAPI(page, route, problems)
  await page.goto(route.path)
  await route.ready(page)
  await page.locator('[data-project-panel] [data-project-history-toggle]').click()
  const cells = page.locator('[data-project-panel] [data-heat-day]')
  await expect(cells).toHaveCount(30)
  for (const c of await cells.all()) await expect(c).toHaveAttribute('aria-label', /^(\d{1,2} \p{L}+\.?|\p{L}+\.? \d{1,2}): \d+ events?$/u)
  await expect(page.locator('[data-project-panel] [data-heat-summary]')).toHaveText(/^\d+ events in 30 days; busiest day /)
})

// Screen reader flows (R9 of docs/specs/desk-accessible.spec.md, the
// checklist in docs/contributing/accessibility.md): the four VoiceOver flows,
// driven by keyboard only. Each step checks what a screen reader gets: the
// focused element's role and name, the accessibility tree of the region it
// reads, and what the announcer (src/ui/useAnnounce.ts) says.
test.describe('screen reader flows', () => {
  const sizes = [
    { width: 1280, height: 800 },
    { width: 375, height: 812 },
  ]
  const clean = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
  const chatPath = (task: string) => `/api/v1/projects/team-a/shop/tasks/${task}/chat`
  const focused = (page: Page) => page.locator(':focus')

  // load opens a route with the fixtures, the announcer recorded and an event
  // stream that stays open (so Offline is not said); __change sends a change
  // event. before registers routes that answer before the fixtures.
  async function load(
    page: Page,
    baseURL: string | undefined,
    name: string,
    size: { width: number; height: number },
    before?: () => Promise<unknown>,
  ): Promise<Problems> {
    const route = [...routes, pilotRoute].find((r) => r.name === name)!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize(size)
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    await recordAnnouncements(page)
    await page.addInitScript(() => {
      const w = window as unknown as { __change: () => void; EventSource: unknown }
      class SteadyEventSource extends EventTarget {
        static CONNECTING = 0
        static OPEN = 1
        static CLOSED = 2
        readyState = 0
        constructor() {
          super()
          w.__change = () => this.dispatchEvent(new MessageEvent('change', { data: '{"kind":"task"}' }))
          setTimeout(() => {
            this.readyState = 1
            this.dispatchEvent(new Event('open'))
          }, 50)
        }
        close() {
          this.readyState = 2
        }
      }
      w.EventSource = SteadyEventSource
    })
    await before?.()
    await page.goto(route.path)
    await route.ready(page)
    return problems
  }

  // skipToMain: the first Tab is the skip link, Enter puts the reader in main.
  async function skipToMain(page: Page) {
    await page.keyboard.press('Tab')
    await expect(focused(page)).toMatchAriaSnapshot('- link "Skip to content"')
    await page.keyboard.press('Enter')
    await expect(page.locator('main')).toBeFocused()
  }

  // tabTo presses Tab until target has focus, at most max times.
  async function tabTo(page: Page, target: ReturnType<Page['locator']>, max = 40) {
    for (let i = 0; i < max; i++) {
      await page.keyboard.press('Tab')
      if (await target.evaluate((e) => e === document.activeElement).catch(() => false)) return
    }
    throw new Error(`${max} Tabs did not reach ${target}`)
  }

  const milestoneH1 = `'heading "${paymentsMilestone.title}" [level=1]'`

  for (const size of sizes) {
    // Flow 1: answer a problem card pinned in the Cockpit (once Needs you).
    test(`flow 1: answer a problem card in the Cockpit@${size.width}`, async ({ page, baseURL }) => {
      const posts: unknown[] = []
      const problems = await load(page, baseURL, 'stream-milestone-cockpit', size, () =>
        page.route(
          (url) => url.pathname === chatPath(refundsPrompt.target.task),
          async (r) => {
            if (r.request().method() !== 'POST') return r.fallback()
            posts.push(r.request().postDataJSON())
            return r.fulfill({ status: 200, json: { id: 991 } })
          },
        ),
      )
      await skipToMain(page)
      await expect(page.locator('main')).toMatchAriaSnapshot(`
        - ${milestoneH1}
        - navigation "View":
          - list:
            - listitem:
              - link "Issues"
            - listitem:
              - link /^Cockpit\\s*3$/
        - region "Pinned":
          - heading "Problems 3" [level=2]
          - navigation "Problems"
      `)
      await expect(page.locator('main').getByRole('link', { name: /^Cockpit/ })).toHaveAttribute('aria-current', 'page')

      const card = page.locator(`#prompt-${refundsPrompt.id}`)
      const option = card.getByRole('button', { name: 'Split across captures', exact: true })
      await tabTo(page, option)
      await expect(focused(page)).toMatchAriaSnapshot('- button "Split across captures"')
      await expect(card).toMatchAriaSnapshot(`
        - code: ${refundsPrompt.id}
        - paragraph:
          - text: Should a
          - strong: partial refund
          - text: be split across captures when it exceeds the amount of a single capture?
        - list:
          - listitem:
            - button "Split across captures"
            - text: recommended
          - listitem:
            - button "Refuse above one capture"
        - textbox "Answer ${refundsPrompt.id} in your words"
      `)

      await page.keyboard.press('Enter')
      // The buttons give way to the answer line, which takes the focus.
      await expect(focused(page)).toMatchAriaSnapshot('- status: /✓ Split across captures · (sending…|sent)/')
      await expect(card.getByRole('button')).toHaveCount(0)
      expect(posts).toEqual([{ body: JSON.stringify({ cmd: 'answer', prompt: refundsPrompt.id, option: 'split' }), clientKey: expect.any(String), kind: 'command' }])
      await expect(page.locator('[data-problem-thread] [role=log]')).toMatchAriaSnapshot(`
        - article:
          - text: sent
          - paragraph: Split across captures
      `)
      // The status line is its own live region: the announcer stays quiet.
      expect(await said(page), 'announcements').toEqual([])
      expect(problems).toEqual(clean)
    })

    test(`flow 1: a refused answer is said and focus goes back to the options@${size.width}`, async ({ page, baseURL }) => {
      const problems = await load(page, baseURL, 'stream-milestone-cockpit', size, () =>
        page.route(
          (url) => url.pathname === chatPath(refundsPrompt.target.task),
          (r) => (r.request().method() === 'POST' ? r.fulfill({ status: 403, json: { error: 'forbidden' } }) : r.fallback()),
        ),
      )
      await skipToMain(page)
      const card = page.locator(`#prompt-${refundsPrompt.id}`)
      await tabTo(page, card.getByRole('button', { name: 'Refuse above one capture', exact: true }))
      await page.keyboard.press('Enter')
      await expect(card.getByText('You may not chat on this project.')).toBeVisible()
      await expect(focused(page)).toMatchAriaSnapshot('- button "Split across captures"')
      await expect.poll(() => said(page)).toContainEqual('assertive: You may not chat on this project.')
      expect((await said(page)).filter((s) => s.startsWith('polite: ')), 'polite announcements').toEqual([])
      expect(problems).toEqual(clean)
    })

    // Flow 2: read a milestone page and switch tabs. The tabs are links in a
    // "View" navigation (RouteTabs): Tab moves between them, Enter opens one.
    test(`flow 2: read a milestone page and switch tabs@${size.width}`, async ({ page, baseURL }) => {
      const problems = await load(page, baseURL, 'stream-milestone-issues', size)
      await expect(page).toHaveTitle(`(${inbox.items.length}) ${paymentsMilestone.title} · Desk`)
      await skipToMain(page)
      await expect(page.locator('main')).toMatchAriaSnapshot(`
        - ${milestoneH1}
        - navigation "View":
          - list:
            - listitem:
              - link "Issues"
            - listitem:
              - link /^Cockpit\\s*3$/
            - listitem:
              - link "Metrics"
            - listitem:
              - link "Retrospective"
      `)
      const view = page.locator('main').getByRole('navigation', { name: 'View' })
      await expect(view.getByRole('link', { name: 'Issues' })).toHaveAttribute('aria-current', 'page')

      const metrics = view.getByRole('link', { name: 'Metrics' })
      await tabTo(page, metrics)
      await expect(focused(page)).toMatchAriaSnapshot('- link "Metrics"')
      await page.keyboard.press('Enter')
      await expect(page).toHaveURL(/\?tab=metrics$/)
      await expect(page.locator('main').getByText(milestoneReady.metrics).first()).toBeVisible()
      // Focus stays on the tab, which is now the current one.
      await expect(metrics).toBeFocused()
      await expect(metrics).toHaveAttribute('aria-current', 'page')
      await expect(view.getByRole('link', { name: 'Issues' })).not.toHaveAttribute('aria-current', 'page')
      await expect(page).toHaveTitle(`(${inbox.items.length}) ${paymentsMilestone.title} · Desk`)
      // The next Tab is the next tab, in visual order.
      await page.keyboard.press('Tab')
      await expect(focused(page)).toMatchAriaSnapshot('- link "Retrospective"')
      // Same page, same title: nothing is said (focus is on the tab).
      await page.waitForTimeout(500)
      expect(await said(page), 'announcements').toEqual([])
      expect(problems).toEqual(clean)
    })

    // Flow 3: write to the pilot in the Cockpit's composer and hear the
    // reply, once, when it is complete. The message and the reply are the
    // latest exchange under the composer ("Desk: the Cockpit newest first
    // by issue", R3).
    test(`flow 3: send a message to the pilot and hear the reply@${size.width}`, async ({ page, baseURL }) => {
      const at = now.toISOString()
      const body = 'Where is the queue?'
      const ev = (id: number, kind: 'chat.user' | 'chat.agent', data: Record<string, unknown>) => ({
        id, at, namespace: 'team-a', project: 'shop', milestoneIID: 14, task: 'shop-m14-pilot', kind, actor: 'jo', summary: 'message', data,
      })
      const question = ev(521, 'chat.user', { role: 'user', kind: 'message', state: 'delivered', authorName: 'Jo', body })
      const reply = (text: string, done: boolean) => ev(522, 'chat.agent', { role: 'agent', kind: 'message', authorName: 'pilot', body: text, ...(done ? { replyTo: 521 } : {}) })
      const final = 'Two issues are in review. The third waits for CI.'
      const parts = [[], [question], [reply('Two issues', false), question], [reply(final, true), question]]
      let part = 0
      const posts: unknown[] = []
      const problems = await load(page, baseURL, 'stream-milestone-pilot', size, () =>
        Promise.all([
          page.route(
            (url) => url.pathname === chatPath('shop-m14-pilot'),
            (r) => {
              if (r.request().method() !== 'POST') return r.fallback()
              posts.push(r.request().postDataJSON())
              part = 1
              return r.fulfill({ status: 200, json: { id: 521 } })
            },
          ),
          page.route(
            (url) => url.pathname === '/api/v1/stream' && url.searchParams.get('milestone') === '14' && !url.searchParams.has('after'),
            (r) => {
              const fixture = answer('/stream', new URL(r.request().url()).searchParams) as { events: unknown[] }
              return r.fulfill({ status: 200, json: { ...fixture, events: [...parts[part]!, ...fixture.events] } })
            },
          ),
        ]),
      )
      await skipToMain(page)
      const composer = page.locator('main [data-cockpit-composer]')
      await expect(composer).toHaveAttribute('aria-label', 'Message the pilot')
      await expect(composer.getByRole('link', { name: 'Pilot task' })).toBeVisible()
      const box = composer.getByRole('textbox', { name: 'Message' })
      await tabTo(page, box)
      await expect(focused(page)).toMatchAriaSnapshot('- textbox "Message"')
      // An empty box is not an error.
      await expect(box).not.toHaveAttribute('aria-invalid', 'true')
      await page.keyboard.type(body)
      await page.keyboard.press('ControlOrMeta+Enter')
      await expect.poll(() => posts).toEqual([{ body, clientKey: expect.any(String), kind: 'message' }])
      const stream = page.locator('main [data-cockpit-conversation]')
      const latest = stream.locator('[data-cockpit-exchange]').first()
      await expect(latest.getByText(body, { exact: true })).toBeVisible()
      await expect(focused(page), 'focus stays in the box').toMatchAriaSnapshot('- textbox "Message"')

      // The Cockpit refreshes its newest events every 5 s until the reply
      // is complete; nothing is said while it is written.
      part = 2
      await expect(stream.getByText('Two issues', { exact: true })).toBeVisible({ timeout: 15_000 })
      expect(await said(page), 'nothing while the reply is written').toEqual([])
      part = 3
      await expect(latest.getByText(final, { exact: true })).toBeVisible({ timeout: 15_000 })
      // The answer joins its message: one exchange, the message first.
      const turns = latest.locator(':scope > ol > li')
      await expect(turns).toHaveCount(2)
      await expect(turns.first()).toContainText(body)
      await expect(turns.last()).toContainText(final)
      await expect.poll(() => said(page)).toEqual(['polite: Pilot replied: Two issues are in review.'])
      await expect(stream.getByText('Two issues', { exact: true })).toHaveCount(0)
      await expect(focused(page)).toMatchAriaSnapshot('- textbox "Message"')
      expect(problems).toEqual(clean)
    })

    // Flow 4: read Metrics, including a chart as a table.
    test(`flow 4: read Metrics, including a chart as a table@${size.width}`, async ({ page, baseURL }) => {
      const problems = await load(page, baseURL, 'metrics', size)
      await expect(page).toHaveTitle(`(${inbox.items.length}) Metrics · Desk`)
      await skipToMain(page)
      const spend = page.locator('[data-chart=spend]')
      await expect(page.locator('main')).toMatchAriaSnapshot(`
        - heading "Metrics" [level=1]
        - combobox "Range"
        - form "Filters"
        - term: Known cost
        - region "Spend over time":
          - heading "Spend over time" [level=2]
          - 'img /^Known cost per day by project, Oct 12 to Nov 10: \\$114\\.68 known in total\\. Largest: team-a\\/shop, \\$105\\.00\\./'
          - list "Legend"
          - button "Show as table"
      `)
      const toggle = spend.getByRole('button', { name: 'Show as table' })
      await tabTo(page, toggle, 60)
      await expect(focused(page)).toMatchAriaSnapshot('- button "Show as table"')
      await expect(toggle).toHaveAttribute('aria-pressed', 'false')
      await page.keyboard.press('Enter')
      await expect(focused(page)).toMatchAriaSnapshot('- button "Hide table" [pressed]')
      await expect(spend).toMatchAriaSnapshot(`
        - button "Hide table" [pressed]
        - group "Known cost per day by project, as a table":
          - table:
            - rowgroup:
              - row:
                - columnheader "Period"
                - columnheader "team-a/shop"
                - columnheader "Total"
                - columnheader "Unknown cost"
            - rowgroup:
              - row "Oct 12 $1.50 $0.80 $0 $2.30 + 1 unknown call"
      `)
      // The next Tab is the table's scroll box (DataList), so the arrow keys
      // scroll it.
      await page.keyboard.press('Tab')
      await expect(focused(page)).toMatchAriaSnapshot('- table')
      expect(await spend.evaluate((e) => e.contains(document.activeElement)), 'focus in the chart').toBe(true)
      // Back to the toggle, Enter hides the table again.
      await page.keyboard.press('Shift+Tab')
      await page.keyboard.press('Enter')
      await expect(focused(page)).toMatchAriaSnapshot('- button "Show as table"')
      expect(await said(page), 'announcements').toEqual([])
      expect(problems).toEqual(clean)
    })
  }
})

// The New plan picker (PlanNew.vue, planStartGroups): AgentProjects under
// Projects, the set's dormant entry under the set, each project once, none
// the caller may only view; typing finds an entry by its path. Start plan
// sends the message and opens the new plan.
test('plan-new picker finds a dormant entry and starts a plan@1280', async ({ page, baseURL }) => {
  const route = routes.find((r) => r.name === 'plan-new')!
  const problems = await openRoute(page, baseURL, route, { width: 1280, height: 800 })
  await route.ready(page)
  await page.locator('main [data-plan-project]').click()
  const list = page.getByRole('listbox')
  // shop once (its dormant duplicate dropped), the set child, the dormant entry.
  await expect(list.getByRole('option')).toHaveCount(3)
  await expect(list.getByRole('option').nth(2)).toContainText('team-a/tools/foo')
  await expect(list.getByText('team-a-group')).toBeVisible()
  await expect(list.getByText('team-b/web')).toHaveCount(0)
  await page.getByPlaceholder('Search projects…').fill('foo')
  const foo = list.getByRole('option')
  await expect(foo).toHaveCount(1)
  await expect(foo).toContainText('team-a/tools/foo')
  await expect(foo).toContainText('dormant, starts with the plan')
  await foo.click()

  let sent: unknown
  await page.route('**/api/v1/projects/team-a/tools-foo/plans', async (r) => {
    sent = r.request().postDataJSON()
    await r.fulfill({ status: 201, json: { name: 'plan-csv' } })
  })
  await page.getByLabel('What do you want to plan?').fill('Add a CSV export to the Metrics page')
  await page.getByRole('button', { name: 'Start plan' }).click()
  await expect(page).toHaveURL(/\/projects\/team-a\/tools-foo\/plans\/plan-csv$/)
  expect(sent).toEqual({ message: 'Add a CSV export to the Metrics page' })
  expect(problems.pageErrors, 'uncaught errors').toEqual([])
})

// A 400 about a field shows on that field (PlanNew.vue).
test('plan-new shows a field error on its field@1280', async ({ page, baseURL }) => {
  const route = routes.find((r) => r.name === 'plan-new-dark')!
  await openRoute(page, baseURL, route, { width: 1280, height: 800 })
  await route.ready(page)
  await page.route('**/api/v1/projects/team-a/tools-foo/plans', (r) =>
    r.fulfill({ status: 400, json: { error: 'The title is too long.', field: 'title' } }),
  )
  await page.getByLabel('What do you want to plan?').fill('Plan it')
  await page.getByRole('button', { name: 'Start plan' }).click()
  await expect(page.locator('main [data-slot=error]')).toHaveText('The title is too long.')
  await expect(page).toHaveURL(/\/plans\/new/)
})

// Files on the first message (PlanNew.vue, planNewSubmit.ts): a pasted image
// shows as a chip (axe stays green); a failed upload names the file, creates
// no plan and keeps the form; with the upload working, the plan is created
// with the link line.
test('plan-new attaches a pasted image; a failed upload keeps the form@1280', async ({ page, baseURL }) => {
  const route = routes.find((r) => r.name === 'plan-new-dark')!
  await openRoute(page, baseURL, route, { width: 1280, height: 800 })
  await route.ready(page)
  let created: unknown
  let uploadStatus = 400
  await page.route('**/api/v1/projects/team-a/tools-foo/plans', async (r) => {
    created = r.request().postDataJSON()
    await r.fulfill({ status: 201, json: { name: 'plan-csv' } })
  })
  await page.route('**/api/v1/projects/team-a/tools-foo/plans/uploads', (r) =>
    uploadStatus === 201
      ? r.fulfill({ status: 201, json: { markdown: '![pasted-1.png](/uploads/' + '1'.repeat(32) + '/pasted-1.png)' } })
      : r.fulfill({ status: uploadStatus, json: { error: 'not an image', field: 'file' } }),
  )
  await page.getByLabel('What do you want to plan?').fill('Fix the header')
  // The page has a known color-contrast finding (known-a11y.ts): the chip
  // must add no node to the ones axe finds before it is shown.
  const axeNodes = async () => {
    const { violations } = await new AxeBuilder({ page }).include('main [data-plan-new-form]').withTags(a11yTags).analyze()
    return violations.flatMap((v) => v.nodes.map((n) => `${v.id}: ${n.target.join(' ')} ${n.any[0]?.message ?? ''}`))
  }
  const before = await axeNodes()
  await page.locator('main textarea').evaluate((el) => {
    const dt = new DataTransfer()
    dt.items.add(new File([new Uint8Array(10)], 'image.png', { type: 'image/png' }))
    el.dispatchEvent(new ClipboardEvent('paste', { clipboardData: dt, bubbles: true, cancelable: true }))
  })
  const chip = page.locator('main [data-attachment-chip]')
  await expect(chip).toContainText('pasted-1.png')
  expect((await axeNodes()).filter((n) => !before.includes(n)), 'axe nodes the chip adds').toEqual([])

  await page.getByRole('button', { name: 'Start plan' }).click()
  await expect(page.locator('main [data-slot=error]')).toContainText('pasted-1.png')
  await expect(page).toHaveURL(/\/plans\/new/)
  expect(created).toBeUndefined()
  await expect(page.getByLabel('What do you want to plan?')).toHaveValue('Fix the header')
  await expect(chip).toHaveCount(1)

  uploadStatus = 201
  await page.getByRole('button', { name: 'Start plan' }).click()
  await expect(page).toHaveURL(/\/plans\/plan-csv$/)
  expect(created).toEqual({ message: 'Fix the header\n![pasted-1.png](/uploads/' + '1'.repeat(32) + '/pasted-1.png)' })
})

// New plan at the top of the rail (RailNav.vue, railNewPlan) opens the New
// plan page, expanded and collapsed (an icon with its name as tooltip).
test('rail New plan opens the New plan page, expanded and collapsed@1280', async ({ page, baseURL }) => {
  const route = routes.find((r) => r.name === 'all-plans')!
  const problems = await openRoute(page, baseURL, route, { width: 1280, height: 800 })
  await route.ready(page)
  const rail = page.locator('.rail')
  const newPlan = rail.locator('[data-rail-new-plan]')
  await expect(newPlan).toHaveText('New plan')
  await newPlan.click()
  await expect(page).toHaveURL(/\/plans\/new$/)
  await expect(page.locator('main [data-plan-new-form]')).toBeVisible()

  await page.goBack()
  await route.ready(page)
  await rail.getByRole('button', { name: 'Collapse sidebar' }).click()
  await expect(rail).toHaveAttribute('data-collapsed', 'true')
  const icon = rail.getByRole('link', { name: 'New plan' })
  await expect(icon).toHaveText('')
  await icon.hover()
  await expect(page.getByRole('tooltip')).toHaveText('New plan')
  await icon.click()
  await expect(page).toHaveURL(/\/plans\/new$/)
  expect(problems.pageErrors, 'uncaught errors').toEqual([])
})

// The Plans tab's New plan preselects its project on the New plan page.
test('Plans tab New plan opens the New plan page with its project@1280', async ({ page, baseURL }) => {
  const route = routes.find((r) => r.name === 'stream-project-plans')!
  await openRoute(page, baseURL, route, { width: 1280, height: 800 })
  await route.ready(page)
  await page.locator('main').getByRole('link', { name: 'New plan' }).click()
  await expect(page).toHaveURL(/\/plans\/new\?project=team-a(\/|%2F)shop$/)
  await expect(page.locator('main [data-plan-project]')).toContainText('team-a/shop')
})
