// Browser checks of the Desk (docs/contributing/web-ui.md, "Checks"): route tabs, the project and
// milestone tabs and headers, toolbars, inputs and the project board.
// Shared routes and helpers are in e2e/desk.ts.
import { join } from 'node:path'
import { expect, test, type Page } from '@playwright/test'
import { now } from './fixtures'
import { paymentsMilestone, shopDetail } from './fixtures/stream'
import { shopURL } from './fixtures/task'
import { widths, projectMilestonesReady, projectCockpitReady, routes, pilotRoute, type Problems, mockAPI, watch } from './desk'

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

// The Loose issues tab's badge (R7 of "Desk: the Loose issues tab shows
// what is worked on and where it is stuck"): the project's looseNeedsYou,
// nothing while the operator works on the problems, then 1 once the
// problem is handed over, without a reload of the page.
test('a project page with looseIssues shows no Loose issues badge, then 1 after a live event@1280', async ({ page, baseURL }) => {
  const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
  let detail = { ...shopDetail, looseIssues: true }
  await page.setViewportSize({ width: 1280, height: 900 })
  await page.clock.setFixedTime(now)
  await watch(page, new URL(baseURL ?? '').origin, problems)
  // A scripted event stream; __change sends a project change, which reloads
  // the project detail (Stream.vue).
  await page.addInitScript(() => {
    const w = window as unknown as { __change: (kind?: string) => void; EventSource: unknown }
    class FakeEventSource extends EventTarget {
      readyState = 0
      constructor() {
        super()
        w.__change = (kind = 'project') => this.dispatchEvent(new MessageEvent('change', { data: JSON.stringify({ kind }) }))
        setTimeout(() => {
          this.readyState = 1
          this.dispatchEvent(new Event('open'))
        }, 50)
      }
      close() {
        this.readyState = 2
      }
    }
    w.EventSource = FakeEventSource
  })
  await mockAPI(page, { name: 'tabs', path: '/projects/team-a/shop', ready: async () => {} }, problems)
  await page.route((url) => url.pathname === '/api/v1/projects/team-a/shop', async (r) => {
    if (r.request().method() !== 'GET') return r.fallback()
    return r.fulfill({ status: 200, json: detail })
  })
  await page.goto('/projects/team-a/shop')
  await projectMilestonesReady(page)

  const loose = page.locator('main').getByRole('navigation', { name: 'View' }).getByRole('link', { name: /^Loose issues/ })
  await expect(loose).toBeVisible()
  await expect(loose.locator('[data-slot="linkTrailingBadge"]')).toHaveCount(0)
  await page.evaluate(() => {
    ;(window as unknown as { __kept: boolean }).__kept = true
  })

  detail = { ...detail, looseNeedsYou: 1 }
  await page.evaluate(() => (window as unknown as { __change: (kind?: string) => void }).__change('project'))
  await expect(loose.locator('[data-slot="linkTrailingBadge"]')).toHaveText('1')
  expect(await page.evaluate(() => (window as unknown as { __kept?: boolean }).__kept), 'the page did not reload').toBe(true)
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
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
// milestone with what holds it, the issue being worked on linking to GitLab
// and its companion, above the done milestones and inside the pane.
// Follow-ups no longer hold a milestone (D8 of "Finished milestones close by
// themselves"), so there is no follow-ups line.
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
  await expect(section.getByRole('link', { name: /Being worked on: #42 Search results flicker/ })).toHaveAttribute('href', 'https://gitlab.example.com/team-a/shop/-/issues/42')
  await expect(section.getByText(/Follow-ups/)).toHaveCount(0)
  await expect(section.getByText('Companions not landed:')).toBeVisible()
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
        const stages = /^(Pending|Working|Waiting|Needs input|In CI|Review|Planned|Failed|Blocked)$/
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
