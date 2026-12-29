// Browser checks of the Desk (docs/contributing/web-ui.md, "Checks"): costs, Metrics and Spend:
// filters, charts, legends and tables.
// Shared routes and helpers are in e2e/desk.ts.
import { join } from 'node:path'
import AxeBuilder from '@axe-core/playwright'
import { expect, test, type Locator, type Page } from '@playwright/test'
import { answer, now } from './fixtures'
import { costs } from './fixtures/costs'
import { widths, routes, type Problems, metricsReady, mockAPI, watch } from './desk'
import { journeyAt } from './journey'

// sidewaysIn is how far the tables of a section scroll sideways, in px.
const sidewaysIn = (section: Locator): Promise<number> =>
  section.locator('.overflow-x-auto').evaluateAll((es) => Math.max(0, ...es.map((e) => e.scrollWidth - e.clientWidth)))

// The Costs page (views/Metrics.vue, R7): the rail links to it, the filters
// come from the URL, and a changed filter replaces the query and refetches
// in the browser's time zone, without a reload.
test('costs filters live in the URL, no reload@1280', async ({ page, baseURL }) => {
  const route = routes.find((r) => r.name === 'metrics-cost')!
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
  await expect(page).toHaveURL(/\/metrics\?group=kind&project=team-a(%2F|\/)shop&tab=cost$/)
  await expect.poll(() => requests.at(-1)?.get('group')).toBe('kind')
  expect(await page.evaluate(() => (window as unknown as { kept?: boolean }).kept), 'no reload').toBe(true)
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
})

// The Metrics filters (decision 8, #630): below 760 px the grouping and the
// value filters sit in a sheet from the bottom behind "Filters (n)"; a pick
// replaces the query, and Back closes the sheet. From 760 px they are inline.
test('metrics filters in a sheet on a phone@375', async ({ page, baseURL }, testInfo) => {
  const route = routes.find((r) => r.name === 'metrics-cost')!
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
  await page.goto('/metrics?range=30d&tab=cost')
  await route.ready(page)

  // The project and the range stay beside the header actions; the grouping
  // and the value filters are hidden.
  for (const f of ['project', 'range']) await expect(page.locator(`[data-filter=${f}]`)).toBeVisible()
  for (const f of ['group', 'kind', 'engine']) await expect(page.locator(`[data-filter=${f}]`)).toHaveCount(0)
  const open = page.locator('[data-filters-open]')
  await expect(open).toHaveText('Filters')

  await open.click()
  const sheet = page.getByRole('dialog', { name: 'Filters' })
  await expect(sheet).toBeVisible()
  await sheet.evaluate((e) => Promise.all(e.getAnimations().map((a) => a.finished)))
  await sheet.locator('[data-filter=kind]').click()
  await page.getByRole('option', { name: 'review', exact: true }).click()
  await expect(page).toHaveURL(/\/metrics\?kind=review&tab=cost$/)
  await expect.poll(() => requests.at(-1)?.get('kind')).toBe('review')
  await expect(sheet.locator('[data-filter=kind]')).toContainText('review')
  const shot = join(testInfo.project.outputDir, '..', 'screenshots', 'metrics-filters-sheet@375.png')
  await page.screenshot({ path: shot })
  await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })

  // Back closes the sheet and keeps the filter.
  await page.goBack()
  await expect(sheet).toBeHidden()
  await expect(page).toHaveURL(/\/metrics\?kind=review&tab=cost$/)
  await expect(open).toHaveText('Filters (1)')
  // They apply to Cost only: the other tabs keep them, without the button.
  await page.getByRole('navigation', { name: 'Metrics' }).getByRole('link', { name: 'Speed' }).click()
  await expect(page).toHaveURL(/\/metrics\?kind=review&tab=speed$/)
  await expect(open).toHaveCount(0)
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
  for (const f of ['group', 'kind', 'engine']) {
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

// The project filter reads the rail's list, and the first opening of the event
// stream does not load it again; a change event does. A scripted EventSource
// opens and stays open: mockAPI's stream ends at once and would reconnect.
test('metrics loads the project list once@1280', async ({ page, baseURL }) => {
  const route = routes.find((r) => r.name === 'metrics')!
  const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
  let lists = 0
  page.on('request', (req) => {
    if (new URL(req.url()).pathname === '/api/v1/projects') lists++
  })
  await page.setViewportSize(widths[2]!)
  await page.clock.setFixedTime(now)
  await watch(page, new URL(baseURL ?? '').origin, problems)
  await page.addInitScript(() => {
    const w = window as unknown as { __change: () => void; __opened: boolean; EventSource: unknown }
    w.EventSource = class extends EventTarget {
      readyState = 0
      constructor() {
        super()
        w.__change = () => this.dispatchEvent(new MessageEvent('change', { data: '{"kind":"project"}' }))
        setTimeout(() => {
          this.readyState = 1
          this.dispatchEvent(new Event('open'))
          w.__opened = true
        }, 50)
      }
      close() {}
    }
  })
  await mockAPI(page, route, problems)
  await page.goto('/metrics')
  await route.ready(page)
  await page.waitForFunction(() => (window as unknown as { __opened?: boolean }).__opened)
  // Longer than the 400 ms that join a burst of events (live.ts).
  await page.waitForTimeout(800)
  expect(lists).toBe(1)
  await page.locator('[data-filter=project]').click()
  await expect(page.getByRole('option', { name: 'team-a/shop', exact: true })).toBeVisible()

  await page.evaluate(() => (window as unknown as { __change: () => void }).__change())
  await expect.poll(() => lists).toBe(2)
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
})

// The parts of a tab load on their own (metricsParts.ts, R4 of "Desk: the
// Metrics page shows its figures within two seconds"). partAnswers answers
// the requests with one figure per range in every part, and hold keeps
// answers back until they are released.
const figures: Record<string, number> = { '30d': 303, '7d': 707, '90d': 909 }
const marks: Record<string, (v: any, n: number) => void> = {
  '/costs': (v, n) => (v.totals.calls = n),
  '/costs/top': (v, n) => (v.milestones[0].label = `Milestone ${n}`),
  '/costs/metrics': (v, n) => (v.byModel[0].key = `model-${n}`),
  '/metrics/pace': (v, n) => (v.totals.milestones = n),
  '/metrics/code': (v, n) => (v.totals.written.added = n),
  '/metrics/flow': (v, n) => (v.totals.reviewCallsPerIssue = n),
  '/metrics/pauses': (v, n) => (v.totals.count = n),
}
const partFigures: Record<'cost' | 'speed', [path: string, selector: string][]> = {
  cost: [
    ['/costs', '[data-kpi=calls]'],
    ['/costs/top', '[data-top=milestone]'],
    ['/costs/metrics', '[data-costs-metrics]'],
  ],
  speed: [
    ['/metrics/pace', '[data-tile=finished]'],
    ['/metrics/flow', '[data-metrics-flow] [data-tile=review]'],
    ['/metrics/code', '[data-metrics-code] [data-tile=written]'],
    ['/metrics/pauses', '[data-metrics-pauses] [data-tile=count]'],
  ],
}

async function partAnswers(page: Page) {
  const gates = new Map<string, { open: Promise<void>; release: () => void }>()
  await page.route(
    (url) => url.pathname.slice('/api/v1'.length) in marks,
    async (r) => {
      const url = new URL(r.request().url())
      const path = url.pathname.slice('/api/v1'.length)
      const range = url.searchParams.get('range') ?? ''
      const view = structuredClone(answer(path, url.searchParams))
      marks[path]!(view, figures[range]!)
      await gates.get(`${range} ${path}`)?.open
      await r.fulfill({ json: view })
    },
  )
  const each = (range: string, paths: string[], f: (key: string) => void) => paths.forEach((p) => f(`${range} ${p}`))
  return {
    hold: (range: string, ...paths: string[]) =>
      each(range, paths, (key) => {
        let release = () => {}
        const open = new Promise<void>((resolve) => (release = resolve))
        gates.set(key, { open, release })
      }),
    release: (range: string, ...paths: string[]) => each(range, paths, (key) => gates.get(key)!.release()),
  }
}

// axeBoth runs axe (WCAG 2.2 AA) on the page in light and then in dark. The
// active pill of a section's switch fails color-contrast in dark on every page with
// pills (--ui-text-inverted on --primary, about 3.2:1): one of the findings
// known-a11y.ts leaves to #641. Only those pills are let through.
async function axeBoth(page: Page, what: string) {
  for (const colorScheme of ['light', 'dark'] as const) {
    // Reduced motion: no colour transition (style.css), which axe would see halfway.
    await page.emulateMedia({ colorScheme, reducedMotion: 'reduce' })
    if (colorScheme === 'dark') await expect(page.locator('html')).toHaveClass(/\bdark\b/)
    else await expect(page.locator('html')).not.toHaveClass(/\bdark\b/)
    const axe = await new AxeBuilder({ page }).include('main').withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze()
    const known = (id: string, target: string) => colorScheme === 'dark' && id === 'color-contrast' && /-trigger-(project|per100|milestone|model)\b/.test(target)
    const found = axe.violations.flatMap((v) => v.nodes.map((n) => `${v.id}: ${n.target.join(' ')}`).filter((_, i) => !known(v.id, v.nodes[i]!.target.join(' '))))
    expect(found, `${what}, ${colorScheme}`).toEqual([])
  }
  await page.emulateMedia({ colorScheme: 'light' })
}

for (const { width, height } of [widths[0]!, widths[2]!]) {
  for (const [tab, path, name, loaded] of [
    ['cost', '/costs/top', 'Most expensive', '[data-costs-top]'],
    ['speed', '/metrics/pace', 'Time to finish', '[data-metrics-milestones]'],
  ] as const) {
    test(`metrics part held back keeps its place, ${tab}@${width}`, async ({ page, baseURL }) => {
      const route = routes.find((r) => r.name === `metrics-${tab}`)!
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize({ width, height })
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, route, problems)
      const parts = await partAnswers(page)
      parts.hold('30d', path)
      await page.goto(route.path)

      const main = page.locator('main')
      for (const [p, selector] of partFigures[tab]) if (p !== path) await expect(main.locator(selector)).toContainText('303')
      const part = main.getByRole('region', { name, exact: true })
      const heading = part.getByRole('heading', { level: 2, name, exact: true })
      await expect(heading).toBeVisible()
      await expect(part).toHaveAttribute('aria-busy', 'true')
      await expect(main.locator('[data-costs-csv]')).toHaveCount(tab === 'cost' ? 1 : 0)
      await expect(main.getByText(/ · Loading…$/)).toBeVisible()
      await axeBoth(page, 'placeholders')

      const top = async () => Math.round((await heading.boundingBox())!.y)
      const before = await top()
      parts.release('30d', path)
      await expect(main.locator(loaded)).toBeVisible()
      // The tiles above Time to finish are of the same answer; their
      // placeholders are about as high.
      expect(Math.abs((await top()) - before), 'nothing above moved').toBeLessThanOrEqual(tab === 'cost' ? 0 : 12)
      await expect(main.locator('[data-metrics-loading]')).toHaveCount(0)
      await expect(main.getByText('Loading…')).toHaveCount(0)
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }

  test(`metrics two quick range changes end with the second@${width}`, async ({ page, baseURL }) => {
    const route = routes.find((r) => r.name === 'metrics-speed')!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width, height })
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    const parts = await partAnswers(page)
    let late = 0
    page.on('requestfinished', (r) => {
      if (new URL(r.url()).searchParams.get('range') === '7d') late++
    })
    await page.goto(route.path)
    const main = page.locator('main')
    for (const [, selector] of partFigures.speed) await expect(main.locator(selector)).toContainText('303')

    const paths = partFigures.speed.map(([path]) => path)
    parts.hold('7d', ...paths)
    parts.hold('90d', '/metrics/code')
    for (const name of ['Last 7 days', 'Last 90 days']) {
      await page.getByRole('combobox', { name: 'Range' }).click()
      await page.getByRole('option', { name, exact: true }).click()
    }
    // Code still has the first range's figure: dimmed, busy, and Loading….
    await expect(main.locator('[data-tile=finished]')).toContainText('909')
    const old = main.locator('div[aria-busy=true]')
    await expect(old).toHaveCount(1)
    await expect(old.locator('[data-tile=written]')).toContainText('303')
    await expect(main.getByText(/ · Loading…$/)).toBeVisible()
    // Every text colour is the muted one, Nuxt UI's too.
    const bright = await old.evaluate((e) => {
      const value = (name: string) => getComputedStyle(e).getPropertyValue(name).trim()
      return ['--text', '--text-2', '--link', '--ui-text', '--ui-text-highlighted', '--ui-text-muted', '--ui-text-toned'].filter((n) => value(n) !== value('--text-3'))
    })
    expect(bright, 'text colours that are not dimmed').toEqual([])
    await axeBoth(page, 'dimmed')

    parts.release('90d', '/metrics/code')
    for (const [, selector] of partFigures.speed) await expect(main.locator(selector)).toContainText('909')
    await expect(old).toHaveCount(0)
    await expect(main.getByText('Loading…')).toHaveCount(0)
    // The first range's answers come last and change nothing.
    parts.release('7d', ...paths)
    await expect.poll(() => late).toBe(paths.length)
    await page.waitForTimeout(200)
    for (const [, selector] of partFigures.speed) await expect(main.locator(selector)).toContainText('909')
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })
}

// The header's line loses "· Loading…" with the last answer. It keeps its
// height, however long the zone's name is and wherever the line wraps.
for (const { width, height } of [widths[0]!, widths[2]!]) {
  test(`metrics header keeps its height when loading ends@${width}`, async ({ page, baseURL }) => {
    const route = routes.find((r) => r.name === 'metrics')!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width, height })
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    const parts = await partAnswers(page)
    let tz = ''
    await page.route(/\/api\/v1\/costs\?/, (r) => r.fulfill({ json: { ...costs, tz } }))
    const main = page.locator('main')
    const top = async () => (await main.locator('[data-section-links]').boundingBox())!.y
    for (tz of ['UTC', 'Europe/Berlin', 'America/Argentina/ComodRivadavia']) {
      parts.hold('30d', '/metrics/flow')
      await page.goto(route.path)
      await expect(main.getByText(`${tz} · Loading…`)).toBeVisible()
      const loading = await top()
      parts.release('30d', '/metrics/flow')
      await expect(main.getByText('Loading…')).toHaveCount(0)
      expect(await top(), tz).toBe(loading)
    }
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })
}

// /costs decides the Overview: other parts may come first, then No calls or the
// page's error replaces them.
for (const outcome of ['no calls', 'error'] as const) {
  test(`metrics ${outcome} replaces parts that came first@375`, async ({ page, baseURL }) => {
    const route = routes.find((r) => r.name === 'metrics')!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width: 375, height: 812 })
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    let release = () => {}
    const open = new Promise<void>((resolve) => (release = resolve))
    await page.route(/\/api\/v1\/costs\?/, async (r) => {
      await open
      if (outcome === 'error') return r.fulfill({ status: 503, json: { error: 'no database' } })
      return r.fulfill({ json: { ...costs, totals: { ...costs.totals, calls: 0 } } })
    })
    await page.goto(route.path)
    const main = page.locator('main')
    await expect(main.locator('[data-tile=issues]')).toBeVisible()
    await expect(main.getByRole('region', { name: 'Spend', exact: true })).toHaveAttribute('aria-busy', 'true')
    await expect(main.locator('[data-costs-csv]')).toHaveCount(0)
    release()
    if (outcome === 'error') await expect(main.locator('[data-costs-error]')).toHaveText('The history database is not connected yet.')
    else await expect(main.locator('[data-costs-empty]')).toBeVisible()
    await expect(main.locator('[data-stat-tile]')).toHaveCount(0)
    await expect(main.locator('[data-metrics-loading]')).toHaveCount(0)
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })
}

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

// Spend over time (views/Metrics.vue, R9; e2e/fixtures/costs.ts): the canvas's
// summary, the legend's totals and the table view's figures agree, and the
// bars take the token colours of the scheme, re-read when it changes.
for (const { width, height } of [widths[0]!, widths[2]!]) {
  test(`costs Spend over time legend, table and colours@${width}`, async ({ page, baseURL }) => {
    const route = routes.find((r) => r.name === 'metrics-cost')!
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
    const route = routes.find((r) => r.name === 'metrics-cost')!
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
    // Open, the table shows 20 days and Show more for the rest.
    await expect(table.getByRole('row')).toHaveCount(21)
    await chart.getByRole('button', { name: 'Show more' }).click()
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
    const route = routes.find((r) => r.name === 'metrics-cost')!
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
    await expect(legend.first().getByRole('link')).toHaveAttribute('href', /^\/metrics\?project=team-a(%2F|\/)shop&tab=cost$/)

    await chart.locator('[data-where-dimension]').getByRole('tab', { name: 'model', exact: true }).click()
    await expect(chart.locator('[data-chart-legend] li')).toHaveCount(2)
    await expect(chart.locator('[data-chart-legend] a')).toHaveCount(0)

    await chart.locator('[data-where-dimension]').getByRole('tab', { name: 'engine', exact: true }).click()
    await chart.locator('[data-chart-legend] a', { hasText: 'cursor' }).click()
    await expect(page).toHaveURL(/\/metrics\?.*engine=cursor&tab=cost$/)
    // On a phone the filters sit behind Filters (n).
    if (width < 760) await expect(page.locator('[data-filters-open]')).toHaveText('Filters (1)')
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
    const route = routes.find((r) => r.name === 'metrics-cost')!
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
// a longest-pause row opens the milestone's Pilot tab. With range 90d the
// section names the truncation.
for (const { width, height } of [widths[0]!, widths[2]!]) {
  test(`metrics Pauses tiles, tables and longest@${width}`, async ({ page, baseURL }) => {
    const route = routes.find((r) => r.name === 'metrics-speed')!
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
    await expect(section.locator('[data-pauses-truncated]')).toHaveCount(0)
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

test('metrics Pauses truncated and per project without a project filter@375', async ({ page, baseURL }) => {
  const route = routes.find((r) => r.name === 'metrics-speed')!
  const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
  await page.setViewportSize({ width: 375, height: 812 })
  await page.clock.setFixedTime(now)
  await watch(page, new URL(baseURL ?? '').origin, problems)
  await mockAPI(page, route, problems)
  await page.goto('/metrics?range=90d&tab=speed')
  await route.ready(page)

  const section = page.locator('[data-metrics-pauses]')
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
    const route = routes.find((r) => r.name === 'metrics-speed')!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width, height })
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    await page.goto(route.path)
    await route.ready(page)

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

    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0)
    problems.csp.push(...(await page.evaluate(() => (window as unknown as { __cspViolations: string[] }).__cspViolations)))
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })
}

// Without a project filter the Code table lists each project; the partial
// count reads ≥ on the merged lines and ≤ on the cost per 100.
test('metrics Code per project@375', async ({ page, baseURL }) => {
  const route = routes.find((r) => r.name === 'metrics-speed')!
  const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
  await page.setViewportSize({ width: 375, height: 812 })
  await page.clock.setFixedTime(now)
  await watch(page, new URL(baseURL ?? '').origin, problems)
  await mockAPI(page, route, problems)
  await page.goto('/metrics?range=30d&tab=speed')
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
  await expect(page.locator('[data-metrics-flow] [data-tile=fix] dd')).toHaveText('0.7')
  expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0)

  problems.csp.push(...(await page.evaluate(() => (window as unknown as { __cspViolations: string[] }).__cspViolations)))
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
})

// Prompt versions and Review findings (components/MetricsVersions.vue and
// MetricsFindings.vue): prompt and guide versions newest first, 5 rows and
// Show all; the findings' counts and titles, the long one wrapped; no
// sideways scrolling on a phone.
for (const { width, height } of [widths[0]!, widths[2]!]) {
  test(`metrics Prompt versions and Review findings@${width}`, journeyAt(width), async ({ page, baseURL }) => {
    const route = routes.find((r) => r.name === 'metrics-quality')!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width, height })
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    await page.goto(route.path)
    await route.ready(page)

    const versions = page.getByRole('region', { name: 'Prompt versions' })
    const prompts = versions.locator('[data-versions-table=prompts]')
    const guides = versions.locator('[data-versions-table=guides]')
    const rows = prompts.locator('tbody tr')
    await expect(rows).toHaveCount(5)
    await expect(guides.locator('tbody tr')).toHaveCount(2)
    // The project filter is set: no project column.
    await expect(versions).not.toContainText('team-a/shop')
    // Without issues every figure is missing; a low row is greyed out.
    await expect(rows.first()).toContainText('0 · 0 merged')
    await expect(rows.first().getByText('—', { exact: true })).toHaveCount(4)
    await expect(prompts.locator('[data-low]')).toHaveCount(2)
    await expect(rows.nth(1)).toContainText('fewer than 5 merged issues: too few to compare')
    await expect(rows.nth(2)).toContainText('8 · 6 merged')
    await expect(rows.nth(2)).toContainText('$4.21')
    // Labelled figures in the phone's cards, a table from the tablet up.
    if (width < 760) await expect(rows.first().locator('[data-label]').first()).toBeVisible()
    else await expect(rows.first().locator('[data-label]').first()).toBeHidden()

    await expect(guides.locator('[data-list-all]')).toHaveCount(0)
    await prompts.getByRole('button', { name: 'Show all 23' }).click()
    await expect(rows).toHaveCount(23)
    await expect(prompts.locator('[data-list-all]')).toHaveCount(0)

    const findings = page.getByRole('region', { name: 'Review findings' })
    const counts = findings.locator('[data-findings-table=counts] tbody tr')
    await expect(counts).toHaveCount(4)
    await expect(counts.nth(1)).toContainText('bugbot')
    await expect(counts.nth(1)).toContainText('major')
    await expect(findings).not.toContainText('team-a/shop')
    const titles = findings.locator('[data-findings-table=titles] tbody tr')
    await expect(titles).toHaveCount(3)
    await expect(titles.first()).toContainText('Error is dropped without a log line')
    await expect(titles.nth(2)).toContainText('<b>Unescaped</b> title')

    for (const s of [versions, findings]) expect(await sidewaysIn(s), 'the tables fit').toBe(0)
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0)
    problems.csp.push(...(await page.evaluate(() => (window as unknown as { __cspViolations: string[] }).__cspViolations)))
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })
}

// Without data both sections show an empty state; a failed request says so in
// its section only.
test('metrics Prompt versions and Review findings empty or failed@375', async ({ page, baseURL }) => {
  const route = routes.find((r) => r.name === 'metrics-quality')!
  const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
  await page.setViewportSize({ width: 375, height: 812 })
  await page.clock.setFixedTime(now)
  await watch(page, new URL(baseURL ?? '').origin, problems)
  await mockAPI(page, route, problems)
  await page.route(/\/api\/v1\/metrics\/versions\?/, (r) => r.fulfill({ json: { prompts: [], guides: [] } }))
  await page.route(/\/api\/v1\/metrics\/findings\?/, (r) => r.fulfill({ json: { total: 0, counts: [], titles: [] } }))
  await page.goto(route.path)
  await expect(page.locator('[data-versions-empty]')).toBeVisible()
  await expect(page.locator('[data-findings-empty]')).toBeVisible()

  await page.route(/\/api\/v1\/metrics\/versions\?/, (r) => r.fulfill({ status: 500, json: { error: 'boom' } }))
  await page.reload()
  await expect(page.locator('[data-findings-empty]')).toBeVisible()
  await expect(page.locator('[data-metrics-cases]')).toBeVisible()
  await expect(page.getByRole('region', { name: 'Prompt versions' })).toContainText('could not be loaded')
  await expect(page.locator('[data-metrics-versions]')).toHaveCount(0)
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
})

// Needed you (components/MetricsCases.vue): the fixture's figures, the chart
// with its table view, the kinds with the pilot's share and the causes as
// text; no sideways scrolling on a phone, and axe (WCAG 2.2 AA) on the section.
for (const { width, height } of [widths[0]!, widths[2]!]) {
  test(`metrics Needed you@${width}`, journeyAt(width), async ({ page, baseURL }) => {
    const route = routes.find((r) => r.name === 'metrics-quality')!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width, height })
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    await page.goto(route.path)
    await route.ready(page)

    const section = page.getByRole('region', { name: 'Needed you' })
    await section.scrollIntoViewIfNeeded()
    await expect(page.locator('[data-tile=owner] dd').first()).toHaveText('5 cases')
    await expect(page.locator('[data-tile=perMilestone] dd').first()).toHaveText('2.0')
    await expect(page.locator('[data-tile=perMilestone]')).toContainText('4 cases in 2 milestones with a merge')

    const chart = section.locator('[data-chart=cases]')
    await expect(chart.locator('canvas[role=img]')).toBeVisible()
    await expect(chart.locator('[data-chart-legend] li')).toHaveText([/Owner\s*5/, /Pilot\s*4/, /Operator\s*1/])
    await chart.getByRole('button', { name: 'Show as table' }).click()
    await expect(chart.getByRole('table')).toBeVisible()

    const kinds = section.locator('[data-cases-table=kind] tbody tr')
    await expect(kinds).toHaveCount(3)
    await expect(kinds.first()).toContainText('CI is red')
    await expect(kinds.first()).toContainText('66.7%')
    await expect(kinds.nth(2)).toContainText('The run is stalled')
    const causes = section.locator('[data-cases-table=cause] tbody tr')
    await expect(causes).toHaveCount(3)
    await expect(causes.first()).toContainText('CI of !735 is red: lint')
    await expect(causes.nth(2)).toContainText('<b>Unescaped</b> cause')

    expect(await sidewaysIn(section.locator('[data-cases-table]')), 'the tables fit').toBe(0)
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0)
    const axe = await new AxeBuilder({ page }).include('[data-metrics-cases]').withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze()
    expect(axe.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`)).toEqual([])
    problems.csp.push(...(await page.evaluate(() => (window as unknown as { __cspViolations: string[] }).__cspViolations)))
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })
}

// Without cases the section shows an empty state; a failed request says so
// in this section and its tiles only.
test('metrics Needed you empty or failed@375', async ({ page, baseURL }) => {
  const route = routes.find((r) => r.name === 'metrics-quality')!
  const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
  await page.setViewportSize({ width: 375, height: 812 })
  await page.clock.setFixedTime(now)
  await watch(page, new URL(baseURL ?? '').origin, problems)
  await mockAPI(page, route, problems)
  const none = { range: '30d', from: '2026-10-12', to: '2026-11-10', bucket: 'day', tz: 'UTC', owner: 0, ownerInMilestones: 0, mergedMilestones: 0, previous: { owner: 0, ownerInMilestones: 0, mergedMilestones: 0 }, buckets: [], kinds: [], causes: [] }
  await page.route(/\/api\/v1\/metrics\/cases\?/, (r) => r.fulfill({ json: none }))
  await page.goto(route.path)
  await expect(page.locator('[data-cases-empty]')).toBeVisible()

  await page.route(/\/api\/v1\/metrics\/cases\?/, (r) => r.fulfill({ status: 500, json: { error: 'boom' } }))
  await page.reload()
  await expect(page.locator('[data-metrics-findings]')).toBeVisible()
  await expect(page.locator('[data-metrics-versions]')).toBeVisible()
  await expect(page.getByRole('region', { name: 'Needed you' })).toContainText('could not be loaded')
  await expect(page.locator('[data-tile=owner]')).toContainText('Could not be loaded')
  await expect(page.locator('[data-metrics-cases]')).toHaveCount(0)
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
})

// Most expensive (views/Metrics.vue, R13): one of three lists at a time, whose
// rows open the Spend drill-down; a row with only unknown calls is marked, not $0.00.
for (const { width, height } of [widths[0]!, widths[2]!]) {
  test(`costs Most expensive rows open the drill-down@${width}`, async ({ page, baseURL }) => {
    const route = routes.find((r) => r.name === 'metrics-cost')!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width, height })
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    await page.goto(route.path)
    await route.ready(page)

    const top = page.locator('[data-costs-top]')
    await expect(top.locator('[data-top=milestone]').getByRole('link').first()).toHaveAttribute('href', /\/projects\/team-a\/shop\/milestones\/14\?tab=metrics$/)
    const show = (name: string) => top.locator('[data-top-level]').getByRole('tab', { name, exact: true }).click()
    await expect(top.locator('[data-top-unknown]').first()).toContainText('calls without cost')
    await show('Runs')
    await expect(top.locator('[data-top=run]').getByRole('link').nth(1)).toHaveAttribute('href', /\/projects\/team-a\/shop\?.*spendTask=research\/payments-news&spendRun=1/)
    await show('Issues')
    await expect(top.locator('[data-top]')).toHaveCount(1)
    await expect(top.locator('[data-top=issue]').getByRole('link').first()).toHaveAttribute('href', /\/milestones\/14\?.*spendIssue=281/)
    await expect(top.locator('[data-top=issue]')).toContainText('not metered')
    await expect(top.locator('[data-top=issue]')).not.toContainText('$0.00')

    problems.csp.push(...(await page.evaluate(() => (window as unknown as { __cspViolations: string[] }).__cspViolations)))
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })
}

// Cost per 100 written lines and Context (#539): by model, effort, step
// session or arm, an arm table per project, titled with the experiment it
// still runs; rows below 5 merged issues are greyed out with the hint. On a
// phone the rows are cards with labelled figures.
for (const { width, height } of [widths[0]!, widths[2]!]) {
  test(`costs metrics and context@${width}`, async ({ page, baseURL }) => {
    const route = routes.find((r) => r.name === 'metrics-cost')!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width, height })
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    await page.goto(route.path)
    await route.ready(page)

    const tables = page.locator('[data-costs-metrics] [data-metrics-table]')
    await expect(tables.locator('h3')).toHaveText(['By model'])
    const by = (name: string) => page.locator('[data-metrics-by]').getByRole('tab', { name, exact: true }).click()
    await by('Effort')
    await expect(tables.locator('h3')).toHaveText(['By effort'])
    await by('Step session')
    await expect(tables.locator('h3')).toHaveText(['By step session'])
    await by('Arm')
    await expect(tables.locator('h3')).toHaveText(['Arms: team-b/a-project-with-a-rather-long-name.example', 'Arms of cost-levers: team-a/shop'])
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

    // Context shows one project; without the page's filter it is picked here.
    await page.goto('/metrics?range=30d&tab=quality')
    const ctx = page.locator('[data-costs-context] [data-context-project]')
    await expect(ctx.first().locator('[data-context-base] tbody tr')).toHaveCount(2)
    await expect(ctx.first().locator('[data-context-tools] tbody tr')).toHaveCount(5)
    await expect(ctx.first().locator('[data-context-tools] tbody tr').first()).toContainText('~2M')
    await page.locator('[data-costs-context] [data-section-project]').click()
    await page.getByRole('option', { name: /^team-b\// }).click()
    await expect(ctx).toHaveCount(1)
    await expect(ctx).toContainText('No tool results in this range.')

    problems.csp.push(...(await page.evaluate(() => (window as unknown as { __cspViolations: string[] }).__cspViolations)))
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })
}

// Time to finish (components/MetricsPace.vue; e2e/fixtures/metrics.ts's pace):
// per 100 merged lines first, then per milestone; an empty week has no
// point, the milestones left out are named, and each milestone opens.
for (const { width, height } of [widths[0]!, widths[2]!]) {
  test(`metrics Time to finish and Latest milestones@${width}`, journeyAt(width), async ({ page, baseURL }) => {
    const route = routes.find((r) => r.name === 'metrics-speed')!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width, height })
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    await page.goto(route.path)
    await route.ready(page)

    await expect(page.locator('main h2')).toHaveText(['Time to finish', 'Latest milestones', 'Merged issues', 'Code', 'Pauses'])
    await expect(page.locator('[data-tile=per100]').first()).toContainText('17 min')
    await expect(page.locator('[data-tile=per100]').first()).toContainText('24 min in the 30 days before')
    await expect(page.locator('[data-tile=milestone]')).toContainText('3.5 h')

    const chart = page.locator('[data-chart=pace]')
    const legend = chart.locator('[data-chart-legend] li')
    await expect(legend).toHaveText([/Elapsed.*17 min/, /Agents working.*6\.9 min/])
    await expect(chart.locator('canvas')).toHaveAttribute('aria-label', /^Time per 100 merged lines, by week: 17 min elapsed/)
    await expect(chart.locator('[data-pace-notes]')).toHaveText('The last week is not complete. 1 finished milestone without measured production lines is not in these figures.')
    await chart.getByRole('button', { name: 'Show as table' }).click()
    const rows = chart.getByRole('table').getByRole('row')
    await expect(rows).toHaveCount(6)
    for (const text of ['31 min', '9.4 min', '2 finished milestones']) await expect(rows.nth(1)).toContainText(text)
    await expect(rows.nth(2)).not.toContainText('min')

    await chart.locator('[data-pace-mode]').getByRole('tab', { name: 'Per milestone' }).click()
    await expect(legend.first()).toHaveText(/Elapsed.*3\.5 h/)
    await expect(chart.locator('canvas')).toHaveAttribute('aria-label', /^Median time per milestone, by week/)

    const list = page.locator('[data-metrics-milestones]')
    await expect(list.locator('tbody tr')).toHaveCount(5)
    await list.getByRole('button', { name: 'Show all 7' }).press('Enter')
    await expect(list.locator('tbody tr')).toHaveCount(7)
    await expect(list.locator('tbody tr').nth(5), 'the focus is on the first new row').toBeFocused()
    expect(await sidewaysIn(list), 'the table fits').toBe(0)
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0)
    await list.getByRole('link', { name: '%12 Guest checkout' }).click()
    await expect(page).toHaveURL(/\/projects\/team-a\/shop\/milestones\/12$/)
    problems.csp.push(...(await page.evaluate(() => (window as unknown as { __cspViolations: string[] }).__cspViolations)))
    expect(problems.csp).toEqual([])
  })
}

// The tabs (metricsTabs.ts): each asks for its own figures only, what another
// tab has already is not asked for again, and Cost's filters are not sent
// for the others.
test('metrics tabs ask for their own figures@1280', async ({ page, baseURL }) => {
  const route = routes.find((r) => r.name === 'metrics-cost')!
  const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
  let asked: string[] = []
  let kinds: (string | null)[] = []
  page.on('request', (r) => {
    const u = new URL(r.url())
    if (!/^\/api\/v1\/(costs|metrics)/.test(u.pathname)) return
    asked.push(u.pathname.slice('/api/v1'.length))
    kinds.push(u.searchParams.get('kind'))
  })
  await page.setViewportSize(widths[2]!)
  await page.clock.setFixedTime(now)
  await watch(page, new URL(baseURL ?? '').origin, problems)
  await mockAPI(page, route, problems)
  const took = () => {
    const [paths, sent] = [asked.sort(), [...new Set(kinds)]]
    asked = []
    kinds = []
    return [paths, sent]
  }
  const tab = async (name: string) => {
    await page.getByRole('navigation', { name: 'Metrics' }).getByRole('link', { name }).click()
    await metricsReady[name.toLowerCase() as keyof typeof metricsReady](page)
  }
  // An old link with a kind opens Cost.
  await page.goto('/metrics?kind=review')
  await metricsReady.cost(page)
  expect(took()).toEqual([['/costs', '/costs/metrics', '/costs/top'], ['review']])
  await tab('Speed')
  await expect(page).toHaveURL(/\?kind=review&tab=speed$/)
  expect(took()).toEqual([['/metrics/code', '/metrics/flow', '/metrics/pace', '/metrics/pauses'], [null]])
  await tab('Quality')
  expect(took()).toEqual([['/costs/metrics', '/metrics/cases', '/metrics/findings', '/metrics/versions'], [null]])
  await tab('Overview')
  expect(took()).toEqual([['/costs'], [null]])
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
})

// A section is found by its links under the tabs, by a link with its anchor,
// which opens its tab, and by a word in ⌘K; it ends at the top of the view
// although the parts above it load later.
for (const { width, height } of [widths[0]!, widths[2]!]) {
  test(`metrics sections are found by link and search@${width}`, async ({ page, baseURL }) => {
    const route = routes.find((r) => r.name === 'metrics-speed')!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width, height })
    // No fixed clock: Vue skips the ⌘K handler then (desk-rail.spec.ts).
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    const inView = (name: string) => expect(page.getByRole('heading', { level: 2, name, exact: true })).toBeInViewport()

    const parts = await partAnswers(page)
    parts.hold('30d', '/metrics/pace')
    await page.goto('/metrics#metrics-code')
    await inView('Code')
    parts.release('30d', '/metrics/pace')
    await route.ready(page)
    await inView('Code')
    await expect(page.locator('#metrics-code')).toBeFocused()

    await page.locator('main').hover()
    await page.mouse.wheel(0, -20000)
    const links = page.getByRole('navigation', { name: 'On this tab' }).getByRole('link')
    await expect(links).toHaveText(['Time to finish', 'Latest milestones', 'Merged issues', 'Code', 'Pauses'])
    await links.last().click()
    await expect(page).toHaveURL(/tab=speed#metrics-pauses$/)
    await inView('Pauses')
    // Again after scrolling away: the same link still works.
    await page.mouse.wheel(0, -20000)
    await expect(page.getByRole('heading', { level: 2, name: 'Pauses', exact: true })).not.toBeInViewport()
    await links.last().click()
    await inView('Pauses')

    await page.keyboard.press('ControlOrMeta+k')
    await page.getByPlaceholder('Search projects, milestones, issues, !MR').fill('stuck')
    await page.getByRole('option', { name: /Needed you/ }).click()
    await expect(page).toHaveURL(/tab=quality#metrics-cases$/)
    await inView('Needed you')
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })
}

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
