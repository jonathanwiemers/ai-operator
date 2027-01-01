// The Inbox's section "The operator is on it" (#1226): what the operator
// works on shows below the open items and counts nowhere, a timed question
// shows its countdown and leads to its card, and 20 rows show at first. Run
// with npm run e2e (built UI, Chromium).
import AxeBuilder from '@axe-core/playwright'
import { expect, test, type Page } from '@playwright/test'
import { a11yTags, expectOutline, innerScrollers, mockAPI, watch, widths, type Problems, type Route } from './desk'
import { now } from './fixtures'
import { ago } from './fixtures/clock'
import { inbox } from './fixtures/rail'
import { handling } from './fixtures/stream'
import { refundsPrompt, refundsTask } from './fixtures/task'
import { journeyAt } from './journey'
import type { HandlingItem, InboxItem, InboxResponse } from '../src/generated/views'

const section = (page: Page) => page.getByRole('region', { name: /^The operator is on it/ })
const rows = (page: Page) => section(page).getByRole('listitem')
const route: Route = { name: 'inbox-handling', path: '/inbox', ready: (page) => expect(section(page)).toBeVisible() }
const [question, held] = handling as [HandlingItem, HandlingItem, HandlingItem]
const openItem = inbox.items[0]!
const none: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }

// open shows the Inbox with the given lists over the fixture's.
async function open(page: Page, baseURL: string | undefined, size: { width: number; height: number }, over: Partial<InboxResponse>) {
  const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
  await page.setViewportSize(size)
  await page.clock.setFixedTime(now)
  await watch(page, new URL(baseURL ?? '').origin, problems)
  await mockAPI(page, route, problems)
  // Registered last, so it answers before the fixtures.
  await page.route('**/api/v1/inbox', (r) => r.fulfill({ status: 200, json: { ...inbox, ...over } }))
  await page.goto(route.path)
  await route.ready(page)
  return problems
}

for (const size of widths) {
  test(`both sections show, and a timed question leads to its card@${size.width}`, journeyAt(size.width), async ({ page, baseURL }) => {
    const problems = await open(page, baseURL, size, { items: [openItem], handling })
    const item = page.locator(`main [data-inbox-kind="${openItem.kind}"]`)
    await expect(item).toHaveCount(1)
    await expect(section(page).getByRole('heading', { level: 2 })).toHaveText('The operator is on it (3)')
    const [above, below] = [(await item.boundingBox())!, (await section(page).boundingBox())!]
    expect(above.y + above.height, 'the open items are above the section').toBeLessThanOrEqual(below.y)

    await expect(rows(page)).toHaveCount(3)
    await expect(rows(page).nth(0)).toContainText('shop · %14')
    await expect(rows(page).nth(0)).toContainText(`#281 ${question.title}`)
    await expect(rows(page).nth(0).locator('[data-handling-countdown]')).toHaveText('The operator answers in 1 h 59 min')
    // Untrusted text renders as text: the tags and backticks stay.
    await expect(rows(page).nth(1)).toContainText('<b>the job</b> `e2e`')
    await expect(rows(page).nth(1)).toContainText(held.trying!)
    await expect(rows(page).nth(1)).toContainText('20 minutes ago')
    await expect(rows(page).nth(2)).toContainText('Left by an owner')
    await expect(page.getByRole('link', { name: /^Answer now/ })).toHaveCount(1)

    await rows(page).nth(0).getByRole('link', { name: /^Answer now/ }).click()
    await expect(page).toHaveURL(new RegExp(`/projects/team-a/shop/tasks/${refundsTask}(\\?.*)?#prompt-${refundsPrompt.id}$`))
    await expect(page.locator(`#prompt-${refundsPrompt.id}`)).toBeVisible()
    expect(problems).toEqual(none)
  })

  test(`axe is green and only the page scrolls@${size.width}`, async ({ page, baseURL }) => {
    const problems = await open(page, baseURL, size, { handling })
    await expect(rows(page)).toHaveCount(3)
    expect(await innerScrollers(page), 'only the page body scrolls').toEqual([])
    const overflow = await page.evaluate(() => {
      const main = document.querySelector('main')!
      return Math.max(document.documentElement.scrollWidth - document.documentElement.clientWidth, main.scrollWidth - main.clientWidth)
    })
    expect(overflow, 'nothing is wider than the page').toBeLessThanOrEqual(0)
    await expectOutline(page)
    expect(problems).toEqual(none)
    // The page without the shell around it: the phone's bottom bar has a known
    // contrast fault (inbox@375 in known-a11y.ts, #641), checked by desk-routes.
    const { violations } = await new AxeBuilder({ page }).include('main').withTags(a11yTags).analyze()
    expect(violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`)).toEqual([])
  })
}

// R10 of "Desk: 'Needs you' only when an owner is needed": a row says first what
// to decide, then what waits for it and for how long.
for (const size of widths)
  for (const colorScheme of ['light', 'dark'] as const)
    test(`a problem's row says the question, what it blocks and how long it waits@${size.width}-${colorScheme}`, async ({ page, baseURL }) => {
      await page.emulateMedia({ colorScheme })
      const problem: InboxItem = {
        ...openItem, kind: 'problem', reason: 'CI is **red** on !306. The fix failed twice.', at: ago(150), promptID: undefined, blocks: [282, 283], key: 'problem-281',
      }
      const items = [{ ...problem, question: 'Merge it with the red check `web`?' }, { ...problem, issueIID: 285, title: 'Ship the labels', blocks: undefined, key: 'problem-285' }]
      const problems = await open(page, baseURL, size, { items, handling })
      const [asks, tells] = [page.locator('main [data-inbox-kind="problem"]').nth(0), page.locator('main [data-inbox-kind="problem"]').nth(1)]
      await expect(asks.getByRole('link')).toHaveText('#281 Merge it with the red check web?')
      await expect(asks).toContainText(`${openItem.title} · Blocks #282 and #283`)
      await expect(asks).toContainText('CI is red on !306. The fix failed twice.')
      await expect(asks.locator('time')).toHaveText('Waiting for you for 2 h')
      await expect(tells.getByRole('link')).toHaveText('#285 CI is red on !306.')
      await expect(tells).not.toContainText('Blocks')
      expect(await innerScrollers(page), 'only the page body scrolls').toEqual([])
      const { violations } = await new AxeBuilder({ page }).include('main [data-inbox-kind="problem"]').withTags(a11yTags).analyze()
      expect(violations.map((v) => v.id)).toEqual([])
      expect(problems).toEqual(none)
    })

test('a held issue under retry shows with nothing open and counts nowhere', async ({ page, baseURL }) => {
  const problems = await open(page, baseURL, widths[2]!, { items: [], handling: [held] })
  const empty = page.getByText('Nothing waiting.')
  await expect(empty).toBeVisible()
  await expect(section(page).getByRole('heading', { level: 2 })).toHaveText('The operator is on it (1)')
  const [above, below] = [(await empty.boundingBox())!, (await section(page).boundingBox())!]
  expect(above.y + above.height, 'Nothing waiting. is above the section').toBeLessThanOrEqual(below.y)
  // Neither the sidebar's Inbox link nor the tab title has a number.
  await expect(page.locator('nav a[href="/inbox"]').first()).toHaveText('Inbox')
  await expect(page).toHaveTitle('Inbox · Desk')

  await rows(page).getByRole('link', { name: held.title }).click()
  await expect(page).toHaveURL(/\/projects\/team-a\/shop\/milestones\/14\/problems\/issue-282$/)
  expect(problems.pageErrors).toEqual([])
})

test('of 25 entries 20 show, and Show older brings the rest', async ({ page, baseURL }) => {
  const many = Array.from({ length: 25 }, (_, i): HandlingItem => ({ ...held, issueIID: 300 + i, title: `Held issue ${i + 1}`, since: ago(i + 1) }))
  const problems = await open(page, baseURL, widths[2]!, { items: [], handling: many })
  await expect(section(page).getByRole('heading', { level: 2 })).toHaveText('The operator is on it (25)')
  await expect(rows(page)).toHaveCount(20)
  await expect(rows(page).first()).toContainText('Held issue 1')
  await section(page).getByRole('button', { name: 'Show older' }).click()
  await expect(rows(page)).toHaveCount(25)
  await expect(rows(page).last()).toContainText('Held issue 25')
  await expect(section(page).getByRole('button', { name: 'Show older' })).toHaveCount(0)
  expect(problems).toEqual(none)
})

test('without entries there is no section', async ({ page, baseURL }) => {
  await page.setViewportSize(widths[2]!)
  await watch(page, new URL(baseURL ?? '').origin, structuredClone(none))
  await mockAPI(page, route, structuredClone(none))
  await page.goto(route.path)
  await expect(page.locator('main [data-inbox-kind]').first()).toBeVisible()
  await expect(section(page)).toHaveCount(0)
})
