// The Overview's Projects tab: / opens on one card per project that says
// what it builds now, what comes next and whether it needs you; cards and
// the Idle: line follow compareProjects (running first, then by
// lastActivityAt); Recently done sits below. Fixtures in
// e2e/fixtures/projectCards.ts. Run with npm run e2e (built UI, Chromium).
import AxeBuilder from '@axe-core/playwright'
import { expect, test, type Page } from '@playwright/test'
import { journeyAt } from './journey'
import { answer, now } from './fixtures'
import { ago } from './fixtures/clock'
import { cardInbox, cardMilestones, cardOverview, cardProjects, shopNeeds } from './fixtures/projectCards'
import { projectStates, stateProjects } from './fixtures/projectStates'
import { shopDetail } from './fixtures/stream'

// open loads path at width with the fixtures; projects replaces the
// answer of GET /projects (status and body).
async function open(
  page: Page,
  baseURL: string | undefined,
  path: string,
  width: number,
  projects: { status: number; json: unknown } = { status: 200, json: cardProjects },
): Promise<string[]> {
  const origin = new URL(baseURL ?? '').origin
  const problems: string[] = []
  await page.setViewportSize({ width, height: 900 })
  await page.clock.install({ time: now })
  page.on('pageerror', (err) => problems.push(err.message))
  await page.route((url) => url.protocol !== 'data:' && url.protocol !== 'blob:' && url.origin !== origin, (r) => r.abort('blockedbyclient'))
  await page.route('**/api/v1/**', async (r) => {
    const req = r.request()
    const url = new URL(req.url())
    const p = url.pathname.slice('/api/v1'.length)
    if (p === '/events') return r.fulfill({ status: 200, contentType: 'text/event-stream', body: 'retry: 3600000\n\n' })
    if (req.method() !== 'GET') {
      problems.push(`${req.method()} ${url.pathname}`)
      return r.fulfill({ status: 404, json: { error: 'no fixture' } })
    }
    if (p === '/projects') return r.fulfill(projects)
    let body: unknown
    if (p === '/milestones' && url.searchParams.get('state') === 'open') body = cardMilestones
    else if (p === '/overview') body = cardOverview
    else if (p === '/inbox') body = cardInbox
    else if (p === '/projects/team-a/shop') body = { ...shopDetail, looseIssues: true }
    else body = answer(p, url.searchParams)
    if (body === undefined) {
      problems.push(`GET ${url.pathname}`)
      return r.fulfill({ status: 404, json: { error: 'no fixture' } })
    }
    if (typeof body === 'string') return r.fulfill({ status: 200, contentType: 'text/plain; charset=utf-8', body })
    return r.fulfill({ status: 200, json: body })
  })
  await page.goto(path)
  return problems
}

// One project in each state: the counts, their filter in the URL, and the
// lines, which count up and turn slow without a request.
for (const width of [1280, 375]) {
  for (const colorScheme of ['light', 'dark'] as const) {
    test(`the states of the projects, counted and filtered in ${colorScheme}@${width}`, async ({ page, baseURL }) => {
      await page.emulateMedia({ colorScheme })
      const problems = await open(page, baseURL, '/', width, { status: 200, json: stateProjects })
      const counts = page.locator('main [data-state-count]')
      const of = (state: string) => page.locator(`main [data-state-count="${state}"]`)
      await expect(counts).toHaveText(['Needs you 1', 'Overdue 1', 'Slow 1', 'Working 1', 'Waiting 1', 'Idle 1'])
      await expect(cards(page)).toHaveCount(5)
      for (const p of projectStates.filter((s) => s.name !== 'rests')) {
        await expect(page.locator(`main [data-project-card="team-a/${p.name}"] [data-state-line]`)).toHaveText(p.line)
      }
      await expect(page.locator('main [data-projects-idle]')).toHaveText(/^Idle:\s*rests$/)
      await fitPage(page, width)
      expect(await axe(page)).toEqual([])

      await of('slow').click()
      await expect(page).toHaveURL(/\?state=slow$/)
      await expect(of('slow')).toHaveAttribute('aria-pressed', 'true')
      await expect(cards(page)).toHaveCount(1)
      await expect(cards(page)).toHaveAttribute('data-project-card', 'team-a/crawls')
      await page.reload()
      await expect(cards(page)).toHaveCount(1)
      await of('slow').click()
      await expect(page).toHaveURL(/:\d+\/$/)
      await expect(cards(page)).toHaveCount(5)
      expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBe(0)
      expect(problems).toEqual([])
    })
  }
}

test('a command turns its project slow by time alone@1280', async ({ page, baseURL }) => {
  const run = { state: 'working', issueIID: 34, milestoneIID: 12, task: 't', since: ago(60) }
  const state = { state: 'working', runs: 1, run, nextSlow: { ...run, state: 'slow', since: ago(9.5), command: true } }
  await open(page, baseURL, '/', 1280, { status: 200, json: [{ ...stateProjects[3]!, state }] })
  const line = page.locator('main [data-state-line]')
  await expect(line).toHaveText('Working on #34 for 1h')
  await page.clock.runFor(46_000)
  await expect(line).toHaveText('Slow: one command for 10m on #34')
  await expect(page.locator('main [data-state-count]')).toHaveText(['Slow 1'])
})

const tabs = (page: Page) => page.locator('main').getByRole('navigation', { name: 'View' }).getByRole('link')
const cards = (page: Page) => page.locator('main [data-project-card]')
const shop = (page: Page) => page.locator('main [data-project-card="team-a/shop"]')

// axe (WCAG 2.2 AA) on the tab; color-contrast is left out as on the other
// Overview tabs (overview-cockpit.spec.ts): the Desk-wide rule of #641.
async function axe(page: Page) {
  const results = await new AxeBuilder({ page })
    .include('main')
    .withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa'])
    .disableRules(['color-contrast'])
    .analyze()
  return results.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`)
}

// fitPage makes the viewport as tall as the page, scrolled to the top: nothing
// is under the sticky bars for axe's target checks.
async function fitPage(page: Page, width: number) {
  const height = await page.evaluate(() => document.documentElement.scrollHeight)
  await page.setViewportSize({ width, height: Math.max(900, height) })
  await page.evaluate(() => window.scrollTo(0, 0))
}

for (const width of [1280, 390]) {
  test(`the Overview opens on Projects: what each project builds, what comes next, who needs you@${width}`, journeyAt(width), async ({ page, baseURL }) => {
    const problems = await open(page, baseURL, '/', width)
    await expect(tabs(page)).toHaveText(['Projects', 'Timeline', 'Cockpit'])
    await expect(tabs(page).first()).toHaveAttribute('aria-current', 'page')
    await expect(page).toHaveURL(/:\d+\/$/)

    // Running (shop) first, then by lastActivityAt (api); idle ones fold into a line.
    await expect(cards(page)).toHaveCount(2)
    await expect(cards(page).nth(0)).toHaveAttribute('data-project-card', 'team-a/shop')
    await expect(cards(page).nth(1)).toHaveAttribute('data-project-card', 'team-b/api')
    await expect(cards(page).nth(1).getByText('Suspended', { exact: true })).toBeVisible()
    await expect(cards(page).nth(1).locator('[data-state-line]')).toHaveText('Waiting: project suspended')
    await expect(cards(page).nth(1).locator('[data-card-building]')).toContainText('Nothing running')

    // Header: the project's Milestones, and its needs-you count into its Cockpit.
    const card = shop(page)
    await expect(card.locator('[data-card-project]')).toHaveText('shop')
    await expect(card.locator('[data-card-project]')).toHaveAttribute('href', '/projects/team-a/shop')
    await expect(card.locator('[data-state-line]')).toHaveText(`Needs you: ${shopNeeds} · working on #277 for 12m`)
    await expect(card.locator('[data-state-milestone]')).toHaveText('4 of 9 merged · 3 next')
    const needs = card.locator('[data-card-needs-you]')
    await expect(needs).toHaveText(`${shopNeeds} need${shopNeeds === 1 ? 's' : ''} you`)
    await expect(needs).toHaveAttribute('href', '/projects/team-a/shop?tab=cockpit')

    // Building now: %12 running, 3 of 7 merged, and both running issues.
    const building = card.locator('[data-card-milestone="12"]')
    await expect(building.getByRole('link', { name: 'Checkout without account' })).toHaveAttribute('href', '/projects/team-a/shop/milestones/12')
    await expect(building.getByText('Running', { exact: true })).toBeVisible()
    await expect(building.getByRole('progressbar', { name: '3 of 7 merged' })).toBeVisible()
    const issues = building.locator('[data-card-issue]')
    await expect(issues).toHaveCount(2)
    await expect(issues.nth(0)).toHaveText(/^#277 Guest checkout: keep the cart after the address step · Working for 20m · implementing · active 2\ds ago$/)
    await expect(issues.nth(0)).toHaveAttribute('href', '/projects/team-a/shop/milestones/12?tab=cockpit#issue-277')
    await expect(issues.nth(1)).toHaveText(/^#283 Guest checkout: confirmation mail · Slow: one command for 12m$/)
    await expect(issues.nth(1)).toHaveAttribute('href', '/projects/team-a/shop/milestones/12?tab=cockpit#issue-283')

    // Running loose issues: the group's title opens the Loose issues tab (R7).
    const loose = card.getByRole('link', { name: 'Loose issues' })
    await expect(loose).toHaveAttribute('href', '/projects/team-a/shop?tab=loose')
    await expect(card.locator('[data-card-issue="301"]')).toHaveAttribute('href', '/projects/team-a/shop?tab=loose')

    // Up next: three in queue order, each with its place in a muted column.
    const next = card.locator('[data-card-next] li')
    await expect(card.locator('[data-card-next] [data-card-position]')).toHaveText(['2', '3', '4'])
    await expect(card.locator('[data-card-next] li a')).toHaveText(['Wish lists', 'Coupons', 'Order history export'])
    await expect(next.first().getByRole('link')).toHaveAttribute('href', '/projects/team-a/shop/milestones/15')
    for (const li of await next.all()) await expect(li).toHaveCSS('list-style-type', 'none')
    const edges = await Promise.all([card.locator('[data-card-next] [data-card-position]').first().boundingBox(), card.locator('[data-card-next] h4').boundingBox()])
    expect(Math.abs(edges[0]!.x - edges[1]!.x), 'positions start at the heading edge').toBeLessThanOrEqual(1)
    await expect(card.locator('[data-card-more]')).toHaveText('1 more')
    await expect(card.locator('[data-card-more]')).toHaveAttribute('href', '/projects/team-a/shop')

    // Footer: the planned count into the Milestones tab; no finishing count
    // (settling is retired, D8 of "Finished milestones close by themselves").
    const footer = card.locator('[data-card-footer]').getByRole('link')
    await expect(footer).toHaveText(['1 planned without autopilot'])
    await expect(footer.nth(0)).toHaveCSS('font-size', '13px')
    await expect(card.getByRole('link', { name: /finishing/ })).toHaveCount(0)

    // The title: the name as written, 16 px (text-base) semibold.
    const title = card.locator('[data-card-project]')
    await expect(title).toHaveCSS('text-transform', 'none')
    await expect(title).toHaveCSS('font-size', '16px')
    expect(Number(await title.evaluate((e) => getComputedStyle(e).fontWeight))).toBeGreaterThanOrEqual(600)

    // The counts per state start 16 px under the tab strip, the cards below them.
    const [strip, first] = await Promise.all([page.locator('main').getByRole('navigation', { name: 'View' }).boundingBox(), page.locator('main [data-state-counts]').boundingBox()])
    const gap = first!.y - (strip!.y + strip!.height)
    expect(gap, 'gap under the tabs').toBeGreaterThanOrEqual(14)
    expect(gap, 'gap under the tabs').toBeLessThanOrEqual(18)

    if (width === 1280) {
      const [a, b] = await Promise.all([cards(page).nth(0).boundingBox(), cards(page).nth(1).boundingBox()])
      expect(a!.y, 'one row').toBe(b!.y)
      expect(Math.abs(a!.y + a!.height - (b!.y + b!.height))).toBeLessThanOrEqual(1)
      const [fa, fb] = await Promise.all([cards(page).nth(0), cards(page).nth(1)].map((c) => c.locator('[data-card-footer]').boundingBox()))
      expect(Math.abs(fa!.y + fa!.height - (fb!.y + fb!.height))).toBeLessThanOrEqual(1)
    }
    await expect(footer.nth(0)).toHaveAttribute('href', '/projects/team-a/shop')

    // Idle: newest activity first (docs an hour ago, blog yesterday), each a link.
    const idle = page.locator('main [data-projects-idle]')
    await expect(idle).toHaveText(/^Idle:\s*docs,\s*blog$/)
    await expect(idle.getByRole('link', { name: 'docs' })).toHaveAttribute('href', '/projects/team-a/docs')
    await expect(idle.getByRole('link', { name: 'blog' })).toHaveAttribute('href', '/projects/team-c/blog')

    // Recently done across projects, below the cards; In progress is not here.
    await expect(page.locator('main ul[aria-label="Recently done"]')).toContainText('Search')
    await expect(page.locator('main').getByRole('heading', { name: 'In progress' })).toHaveCount(0)
    const below = await Promise.all([idle, page.locator('main ul[aria-label="Recently done"]')].map(async (l) => (await l.boundingBox())!.y))
    expect(below[1], 'Recently done below the idle line').toBeGreaterThan(below[0]!)

    await fitPage(page, width)
    expect(await axe(page)).toEqual([])
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
    expect(overflow, 'no sideways scrolling').toBe(0)
    expect(problems).toEqual([])
  })
}

test('on a phone the cards are one column and every link is at least 44 px high@390', async ({ page, baseURL }) => {
  const problems = await open(page, baseURL, '/', 390)
  await expect(cards(page)).toHaveCount(2)
  const [a, b] = await Promise.all([cards(page).nth(0).boundingBox(), cards(page).nth(1).boundingBox()])
  expect(Math.round(a!.x), 'one column').toBe(Math.round(b!.x))
  expect(b!.y).toBeGreaterThan(a!.y)
  const small = await page.evaluate(() =>
    [...document.querySelectorAll<HTMLElement>('main [data-project-cards] a, main [data-projects-idle] a')]
      .filter((e) => e.getBoundingClientRect().height < 44)
      .map((e) => `${e.textContent?.trim()} ${Math.round(e.getBoundingClientRect().height)}px`),
  )
  expect(small).toEqual([])
  expect(problems).toEqual([])
})

test('the issue link opens its thread in the milestone Cockpit@1280', async ({ page, baseURL }) => {
  const problems = await open(page, baseURL, '/', 1280)
  await shop(page).locator('[data-card-issue="277"]').click()
  await expect(page).toHaveURL(/\/projects\/team-a\/shop\/milestones\/12\?tab=cockpit#issue-277$/)
  await expect(page.getByRole('navigation', { name: 'View' }).getByRole('link', { name: /^Cockpit/ })).toHaveAttribute('aria-current', 'page')
  expect(problems).toEqual([])
})

test('the Loose issues group title opens the project\'s Loose issues tab@1280', async ({ page, baseURL }) => {
  const problems = await open(page, baseURL, '/', 1280)
  await shop(page).getByRole('link', { name: 'Loose issues' }).click()
  await expect(page).toHaveURL(/\/projects\/team-a\/shop\?tab=loose$/)
  await expect(page.getByRole('navigation', { name: 'View' }).getByRole('link', { name: /^Loose issues/ })).toHaveAttribute('aria-current', 'page')
  expect(problems).toEqual([])
})

test('the project name opens its Milestones tab@1280', async ({ page, baseURL }) => {
  const problems = await open(page, baseURL, '/', 1280)
  await shop(page).locator('[data-card-project]').click()
  await expect(page).toHaveURL(/\/projects\/team-a\/shop$/)
  await expect(page.getByRole('navigation', { name: 'View' }).getByRole('link', { name: 'Milestones' })).toHaveAttribute('aria-current', 'page')
  expect(problems).toEqual([])
})

test('without any project the tab says so@1280', async ({ page, baseURL }) => {
  const problems = await open(page, baseURL, '/', 1280, { status: 200, json: [] })
  await expect(page.locator('main').getByText('No project yet.')).toBeVisible()
  await expect(cards(page)).toHaveCount(0)
  expect(problems).toEqual([])
})

test('a load error shows in the tab@1280', async ({ page, baseURL }) => {
  const problems = await open(page, baseURL, '/', 1280, { status: 500, json: { error: 'database is down' } })
  await expect(page.locator('main [data-project-cards-error]')).toContainText('The server answered 500.')
  await expect(cards(page)).toHaveCount(0)
  expect(problems).toEqual([])
})
