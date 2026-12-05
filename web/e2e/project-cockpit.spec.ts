// The project Cockpit (R15 of "Desk: the Cockpit", #790; R9 of "Desk: the
// Cockpit newest first by issue", #822): the project page opens on a
// Cockpit across its milestones. On top the pinned cards of every milestone
// with open needs, each under its milestone's name with a link to that
// milestone's Cockpit; below them one feed of steps,
// newest on top; no composer and no live lines. The sidebar is Now & next
// across the project (a column at 1280 px, a slide-over from the Now strip
// at 390 px): Running and Waiting grouped by milestone, each row a link to
// the issue's thread in its milestone's Cockpit, Up next of the milestone
// that runs first, the project queue, and a History section, closed by
// default, whose day pages the Cockpit back. The old project links
// (?tab=activity, decisions, board; ?panel=queue, decisions) open where
// their content moved. axe on both widths. The fixture project team-a/shop
// has %14 (paused, its problems) and %12 (running, one open proposal:
// fixtures/projectCockpit.ts); withRunning (below) makes #282 of %14 run its
// implementer and holds #281. Run with npm run e2e (built UI, Chromium).
import AxeBuilder from '@axe-core/playwright'
import { expect, test, type Page } from '@playwright/test'
import { journeyAt } from './journey'
import { answer, now } from './fixtures'
import { checkoutWithProposal } from './fixtures/projectCockpit'
import { captures, checkout as checkoutMilestone, payments as paymentsMilestone } from './fixtures/task'
import type { ProjectDetail } from '../src/generated/views'

// withRunning: #282 of %14 runs its implementer (captures, 4 min) and the
// autopilot holds #281, so Running has a group per milestone (#277 of %12
// runs too) and Waiting one.
function withRunning(p: ProjectDetail): ProjectDetail {
  const hold = { kind: 'ciRed', reason: 'CI failed 3 times', since: now.toISOString() }
  return {
    ...p,
    milestones: p.milestones.map((m) => {
      if (m.iid !== 14) return m
      const spec = m.spec!
      const items = [{ iid: 281, state: 'Active' as const, hold }, { iid: 282, state: 'Active' as const }]
      return {
        ...m,
        tasks: m.tasks.map((t) => (t.issue?.iid === 282 ? captures : t)),
        spec: { ...spec, status: { ...spec.status, autopilot: { ...spec.status.autopilot!, items } } },
      }
    }),
  }
}

const projectPath = '/projects/team-a/shop'
// The Cockpit is a project's second tab, after Milestones (D1 of "Desk:
// Milestones and Issues first").
const cockpitPath = `${projectPath}?tab=cockpit`

async function open(page: Page, baseURL: string | undefined, path: string, width: number): Promise<string[]> {
  const origin = new URL(baseURL ?? '').origin
  const problems: string[] = []
  await page.setViewportSize({ width, height: 800 })
  await page.clock.install({ time: now })
  page.on('pageerror', (err) => problems.push(err.message))
  await page.route((url) => url.protocol !== 'data:' && url.protocol !== 'blob:' && url.origin !== origin, (r) => r.abort('blockedbyclient'))
  await page.route('**/api/v1/**', async (r) => {
    const req = r.request()
    const url = new URL(req.url())
    const p = url.pathname.slice('/api/v1'.length)
    if (p === '/events') return r.fulfill({ status: 200, contentType: 'text/event-stream', body: 'retry: 3600000\n\n' })
    if (req.method() !== 'GET') {
      if (p.endsWith('/warm')) return r.fulfill({ status: 204 })
      problems.push(`${req.method()} ${url.pathname}`)
      return r.fulfill({ status: 404, json: { error: 'no fixture' } })
    }
    let body = p === `${projectPath}/milestones/12` ? checkoutWithProposal : answer(p, url.searchParams)
    if (p === projectPath) body = withRunning(body as ProjectDetail)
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

const tabs = (page: Page) => page.locator('main [data-stream-head]').getByRole('navigation', { name: 'View' }).getByRole('link')
const pinnedMilestone = (page: Page, iid: number) => page.locator(`main [data-pinned-milestone="${iid}"]`)
const rounds = (page: Page) => page.locator('main [data-cockpit-stream] [data-cockpit-step][data-story="round"]')
const panel = (page: Page) => page.getByRole('complementary', { name: 'Now & next' })
// The Now strip by its data attribute: while the modal slide-over is open,
// the page behind it is hidden from role queries.
const strip = (page: Page) => page.locator('main [data-stream-head] [data-now-strip]')

// axe (WCAG 2.2 AA); color-contrast is left out as on the milestone Cockpit
// (cockpit.spec.ts): the Desk-wide rule of #641. No known-a11y entry.
async function axe(page: Page, include: string) {
  const results = await new AxeBuilder({ page })
    .include(include)
    .withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa'])
    .disableRules(['color-contrast'])
    .analyze()
  return results.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`)
}

async function expectCockpit(page: Page) {
  // Milestones · History · Cockpit · Decisions · Metrics (Plans follows with the plans feature).
  for (const [n, label] of ['Milestones', 'History', 'Cockpit', 'Decisions', 'Metrics'].entries()) await expect(tabs(page).nth(n)).toHaveText(label)
  await expect(tabs(page).nth(2)).toHaveAttribute('aria-current', 'page')

  // Both milestones' pinned cards, each under its milestone's name, in the
  // project's order, with a link to its Cockpit.
  await expect(page.locator('main [data-pinned-milestone]')).toHaveCount(2)
  const payments = pinnedMilestone(page, 14)
  const checkout = pinnedMilestone(page, 12)
  await expect(payments.getByRole('heading', { level: 2 }).first()).toHaveText(/^Payment providers/)
  await expect(checkout.getByRole('heading', { level: 2 }).first()).toHaveText('Checkout without account')
  await expect(payments.locator('[data-where-it-stands] [data-where-line]')).toContainText('needs you')
  await expect(checkout.locator('[data-where-it-stands]')).toContainText('Split #278')
  await expect(checkout.locator('[data-pinned-cockpit]')).toHaveAttribute('href', `${projectPath}/milestones/12?tab=cockpit`)
  await expect(payments.locator('[data-pinned-cockpit]')).toHaveAttribute('href', `${projectPath}/milestones/14?tab=cockpit`)

  // One feed of steps, the newest on top: #277's round of %12 (3 min ago),
  // then #281's of %14 and #276's of %12 further down ("Desk: Cockpit steps
  // group what belongs together"); each round one closed line. The
  // milestone chips come with R9 of "Desk: one scroll, newest first".
  await expect(rounds(page)).toHaveCount(3)
  await expect(rounds(page).nth(0).locator('[data-cockpit-step-toggle]')).toContainText('#277 · round 3: 1 CI round, review: 2 findings')
  await expect(rounds(page).nth(1).locator('[data-cockpit-step-toggle]')).toContainText('#281 · round 2: 1 CI round, question')
  await expect(rounds(page).nth(2).locator('[data-cockpit-step-toggle]')).toContainText('#276: merged')
  await expect(rounds(page).nth(1).locator('[data-cockpit-chip]')).toHaveText('#281')
  // Milestone chips (R9): each round links to its milestone's Cockpit.
  const chips = rounds(page).locator('[data-cockpit-milestone-chip]')
  await expect(chips).toHaveText(['%12', '%14', '%12'])
  for (const [n, iid] of [[0, 12], [1, 14], [2, 12]] as const) await expect(chips.nth(n)).toHaveAttribute('href', `${projectPath}/milestones/${iid}?tab=cockpit`)
  for (const n of [0, 1, 2]) await expect(rounds(page).nth(n).locator('[data-cockpit-step-toggle]')).toHaveAttribute('aria-expanded', 'false')

  // No composer (D9).
  await expect(page.locator('main [data-cockpit-composer]')).toHaveCount(0)
}

for (const width of [1280, 390]) {
  test(`a project's Cockpit shows both milestones' cards and rounds, no composer@${width}`, journeyAt(width), async ({ page, baseURL }) => {
    const problems = await open(page, baseURL, cockpitPath, width)
    await expectCockpit(page)

    // A round opens by keyboard to its part lines, and a part to its card.
    const trigger = rounds(page).nth(0).locator('[data-cockpit-step-toggle]')
    await trigger.focus()
    await page.keyboard.press('Enter')
    await expect(trigger).toHaveAttribute('aria-expanded', 'true')
    const part = rounds(page).nth(0).locator('[data-cockpit-part-toggle]').first()
    await expect(part).toBeVisible()
    await part.focus()
    await page.keyboard.press('Enter')
    await expect(part).toHaveAttribute('aria-expanded', 'true')
    await expect(rounds(page).nth(0).locator('[data-cockpit-part-body]')).toBeVisible()
    await rounds(page)
      .nth(0)
      .evaluate((e) => Promise.all(e.getAnimations({ subtree: true }).map((a) => a.finished)))

    // On a phone the fixed bottom bar covers what scrolled under it, which
    // axe's target-size counts as obscured: the viewport takes the whole
    // page, so nothing lies under the bar.
    if (width < 760) {
      const height = await page.evaluate(() => document.documentElement.scrollHeight)
      await page.setViewportSize({ width, height: height + 200 })
    }
    expect(await axe(page, 'main')).toEqual([])
    const fit = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
    expect(fit, 'the page does not scroll sideways').toBe(0)
    expect(problems).toEqual([])
  })
}

// What the sidebar shows with withRunning, wide or in the slide-over.
async function expectNowNext(scope: ReturnType<Page['locator']>) {
  // Running grouped by milestone, in the project's order; each row opens
  // the issue's thread in its milestone's Cockpit, a live run with its
  // transcript (the transcript grant); #277 has no run request to show.
  const running = scope.locator('[data-now-section="running"]')
  await expect(running.locator('h4')).toHaveText([paymentsMilestone.title, checkoutMilestone.title])
  await expect(running.locator('[data-now-row="282"]')).toContainText('#282 implementing · 4 min')
  await expect(running.locator('[data-now-row="282"]')).toHaveAttribute('href', `${projectPath}/milestones/14?tab=cockpit&live=1#issue-282`)
  await expect(running.locator('[data-now-row="277"]')).toHaveAttribute('href', `${projectPath}/milestones/12?tab=cockpit#issue-277`)
  const waiting = scope.locator('[data-now-section="waiting"]')
  await expect(waiting.locator('h4')).toHaveText([paymentsMilestone.title])
  await expect(waiting.locator('[data-now-row="281"]')).toContainText('#281 held: CI failed 3 times')
  // Up next of %12, the milestone that runs first; Milestones is the queue.
  await expect(scope.locator('[data-now-section="next"] [data-now-row]')).toHaveText([/^#278 waiting for a free slot/])
  await expect(scope.locator('[data-now-milestone]')).toHaveCount(3)
  await expect(scope.locator('[data-now-milestone]').first()).toContainText('running')
  await expect(scope.locator('[data-now-milestone="12"] a')).toHaveAttribute('href', `${projectPath}/milestones/12`)
}

test('the sidebar is Now & next across the milestones, History pages the Cockpit, it collapses to a rail@1280', journeyAt(1280), async ({ page, baseURL }) => {
  const problems = await open(page, baseURL, cockpitPath, 1280)
  await expect(panel(page)).toBeVisible()
  await expect(page.locator('main [data-panel-open]'), 'no strip beside the column').toHaveCount(0)
  await expectNowNext(panel(page))

  // History is closed by default; opened, a day pages the Cockpit back and
  // Back to now returns.
  const toggle = panel(page).locator('[data-project-history-toggle]')
  await expect(toggle).toHaveAttribute('aria-expanded', 'false')
  await expect(panel(page).locator('[data-heat-day]')).toHaveCount(0)
  await toggle.click()
  await expect(panel(page).getByText('Last 30 days')).toBeVisible()
  await expect(panel(page).locator('[data-heat-day]')).toHaveCount(30)
  expect(await axe(page, '[data-project-panel]')).toEqual([])
  await panel(page).locator('[data-heat-day]').nth(20).click()
  await expect(page.locator('main [data-cockpit-jumped]')).toContainText('Events up to the end of')
  await expect(panel(page).locator('[data-heat-day]').nth(20)).toHaveAttribute('aria-pressed', 'true')
  await page.locator('main [data-cockpit-jumped]').getByRole('button', { name: 'Back to now' }).click()
  await expect(page.locator('main [data-cockpit-jumped]')).toHaveCount(0)

  // The rail with the counts, as on a milestone.
  await page.locator('[data-rail-collapse]').click()
  await expect(page.locator('[data-now-rail] [data-now-count="running"]')).toContainText('2 running')
  await expect(page.locator('[data-now-rail] [data-now-count="waiting"]')).toContainText('1 waiting')
  expect(await axe(page, '[data-sidebar-rail]')).toEqual([])
  await page.locator('[data-rail-expand]').click()
  await expect(panel(page)).toBeVisible()
  expect(problems).toEqual([])
})

test('the Now strip opens the sidebar as a slide-over, Escape closes it and focus returns@390', journeyAt(390), async ({ page, baseURL }) => {
  const problems = await open(page, baseURL, cockpitPath, 390)
  await expect(panel(page), 'no column on a phone').toHaveCount(0)
  await expect(strip(page)).toHaveText('2 running · 1 waiting · next #278')
  await expect(strip(page)).toHaveAttribute('aria-expanded', 'false')
  await strip(page).click()
  const sheet = page.getByRole('dialog', { name: 'Now & next' })
  await expect(sheet).toBeVisible()
  await sheet.evaluate((e) => Promise.all(e.getAnimations().map((a) => a.finished)))
  await expectNowNext(sheet)
  await sheet.locator('[data-project-history-toggle]').click()
  await expect(sheet.getByText('Last 30 days', { exact: true })).toBeVisible()
  expect(await axe(page, '[role="dialog"]')).toEqual([])

  await page.keyboard.press('Escape')
  await expect(sheet).toBeHidden()
  await expect(strip(page)).toBeFocused()
  expect(problems).toEqual([])
})

// The old link to the panel's Queue view opens the sidebar (as on a
// milestone page): a slide-over on a phone.
test('?panel=queue opens the sidebar@390', async ({ page, baseURL }) => {
  const problems = await open(page, baseURL, `${projectPath}?panel=queue`, 390)
  await expect(page).toHaveURL(new RegExp(`${projectPath}$`))
  await expect(page.getByRole('dialog', { name: 'Now & next' })).toBeVisible()
  expect(problems).toEqual([])
})

// The old project tabs load where their content moved, one link each.
for (const old of ['activity', 'stream']) {
  test(`?tab=${old} opens the Cockpit@1280`, async ({ page, baseURL }) => {
    const problems = await open(page, baseURL, `${projectPath}?tab=${old}`, 1280)
    await expect(page).toHaveURL(new RegExp(`${projectPath}\\?tab=cockpit$`))
    await expect(tabs(page).nth(2)).toHaveAttribute('aria-current', 'page')
    await expect(page.locator('main [data-cockpit]')).toBeVisible()
    expect(problems).toEqual([])
  })
}

// The old link to the panel's Decisions view opens the Decisions tab (R6 of
// "Desk: the Cockpit newest first by issue"), keeping ?milestone=; the
// tab's milestone select is in desk-decisions.spec.ts ("milestone decisions").
test('?panel=decisions opens the Decisions tab, keeping the milestone@1280', async ({ page, baseURL }) => {
  const problems = await open(page, baseURL, `${projectPath}?milestone=14&panel=decisions`, 1280)
  await expect(page).toHaveURL(new RegExp(`${projectPath}\\?milestone=14&tab=decisions$`))
  await expect(tabs(page).filter({ hasText: 'Decisions' })).toHaveAttribute('aria-current', 'page')
  await expect(page.locator('main [data-decisions-milestone]')).toContainText('Payment providers')
  expect(problems).toEqual([])
})

// The Milestones tab's Issues view, the Board (D2, D5 of "Desk: a
// project's Milestones tab"): the old ?tab=board and ?view=board links end
// at ?view=issues with the hash kept; the switch goes back to the Queue.
for (const [old, ends] of [
  ['?tab=board#x', '\\?tab=milestones&view=issues#x$'],
  ['?view=board', '\\?view=issues$'],
] as const) {
  test(`${old} opens the Issues view of Milestones@1280`, async ({ page, baseURL }) => {
    const problems = await open(page, baseURL, `${projectPath}${old}`, 1280)
    await expect(page).toHaveURL(new RegExp(`${projectPath}${ends}`))
    const views = page.locator('main [data-milestones-view-switch]')
    await expect(views.getByRole('tab')).toHaveText(['Queue', 'Issues'])
    await expect(views.getByRole('tab', { name: 'Issues', exact: true })).toHaveAttribute('aria-selected', 'true')
    // One board per milestone (%14, %12) and one for the issues without a milestone.
    await expect(page.locator('main [data-board-milestone]')).toHaveCount(3)
    // ?view= belongs to Milestones: the other tabs' links drop it.
    await expect(tabs(page).filter({ hasText: 'History' })).toHaveAttribute('href', `${projectPath}?tab=history`)
    await views.getByRole('tab', { name: 'Queue', exact: true }).click()
    await expect(page).toHaveURL(new RegExp(`${projectPath}(\\?tab=milestones)?(#x)?$`))
    await expect(views.getByRole('tab', { name: 'Queue', exact: true })).toHaveAttribute('aria-selected', 'true')
    await expect(page.locator('main [data-board-milestone]')).toHaveCount(0)
    expect(problems).toEqual([])
  })
}

// D1 of "Desk: Milestones and Issues first": a project opens on Milestones
// without ?tab=; the Cockpit says ?tab=cockpit, the third tab since History
// (D4 of "Desk: a project's Milestones tab").
test('a project opens on Milestones, its Cockpit is the third tab@1280', async ({ page, baseURL }) => {
  const problems = await open(page, baseURL, projectPath, 1280)
  await expect(page).toHaveURL(new RegExp(`${projectPath}$`))
  await expect(tabs(page).first()).toHaveText('Milestones')
  await expect(tabs(page).first()).toHaveAttribute('aria-current', 'page')
  await expect(page.locator('main [data-cockpit]')).toHaveCount(0)
  await tabs(page).nth(2).click()
  await expect(page).toHaveURL(new RegExp(`${projectPath}\\?tab=cockpit$`))
  await expect(page.locator('main [data-cockpit]')).toBeVisible()
  await tabs(page).first().click()
  await expect(page).toHaveURL(new RegExp(`${projectPath}$`))
  expect(problems).toEqual([])
})
