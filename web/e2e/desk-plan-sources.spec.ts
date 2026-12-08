// The web sources of a plan (R4 and R5 of "Desk: the plan chat shows which
// websites its research used"): each Planner answer with web data has a
// collapsed Sources list right under its text, in the flat newest-first
// chat; expanded it shows the rated pages (nofollow links, plain-text
// titles) and the searches. The Sources tab ranks the plan's sources, 20 at
// a time with Show more, or says there are none. Nothing loads from the
// sites. Run with npm run e2e (built UI, Chromium).
import AxeBuilder from '@axe-core/playwright'
import { expect, test, type Page } from '@playwright/test'
import { answer, now } from './fixtures'
import { webPath } from './fixtures/plans'
import { features } from './fixtures/session'
import { journeyAt } from './journey'

const waitPath = '/projects/team-a/tools-foo/plans/plan-wait'
const withPlans = { features: [...features.features, { name: 'plans' }] }

// open shows path at a width with the API answered from the fixtures (GET
// only) and the plans feature on; requests to other origins are recorded
// and aborted.
async function open(page: Page, baseURL: string | undefined, path: string, width = 1280) {
  const origin = new URL(baseURL ?? '').origin
  const problems: string[] = []
  await page.setViewportSize({ width, height: 900 })
  await page.clock.setFixedTime(now)
  page.on('pageerror', (err) => problems.push(err.message))
  await page.route(
    (url) => url.protocol !== 'data:' && url.protocol !== 'blob:' && url.origin !== origin,
    (r) => {
      problems.push(`other origin ${r.request().url()}`)
      return r.abort('blockedbyclient')
    },
  )
  await page.route('**/api/v1/**', async (r) => {
    const req = r.request()
    const url = new URL(req.url())
    const p = url.pathname.slice('/api/v1'.length)
    if (p === '/events') return r.fulfill({ status: 200, contentType: 'text/event-stream', body: 'retry: 3600000\n\n' })
    const body = req.method() !== 'GET' ? undefined : p === '/features' ? withPlans : answer(p, url.searchParams)
    if (body === undefined) {
      problems.push(`${req.method()} ${url.pathname}${url.search}`)
      return r.fulfill({ status: 404, json: { error: 'no fixture' } })
    }
    if (typeof body === 'string') return r.fulfill({ status: 200, contentType: 'text/plain; charset=utf-8', body })
    return r.fulfill({ status: 200, json: body })
  })
  await page.goto(path)
  return problems
}

const chat = (page: Page) => page.locator('main [data-plan-chat]')
const turn = (page: Page, id: number) => chat(page).locator(`[data-chat-turn="${id}"]`)
const axe = (page: Page, include: string) =>
  new AxeBuilder({ page }).include(include).withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze()

test("a loaded plan's title is the last crumb@1280", journeyAt(1280), async ({ page, baseURL }) => {
  const problems = await open(page, baseURL, webPath)
  const crumb = page.getByRole('navigation', { name: 'breadcrumb' })
  await expect(crumb.locator('[aria-current=page]')).toHaveText('Rate limits for the public API')
  await expect(crumb.getByRole('link', { name: 'Plans' })).toHaveAttribute('href', '/plans')
  expect(problems).toEqual([])
})

test('each Planner answer shows its collapsed Sources right under its text@1280', journeyAt(1280), async ({ page, baseURL }) => {
  const problems = await open(page, baseURL, webPath)
  const entries = chat(page).locator('[role=log] [data-chat-turn]')
  // Flat and newest first: the second answer, its question, the first answer, its question.
  await expect(entries).toHaveCount(4)
  expect(await entries.evaluateAll((els) => els.map((e) => e.getAttribute('data-chat-turn')))).toEqual(['4', '3', '2', '1'])
  // Only the two answers have a trigger, each right after its own text.
  await expect(chat(page).locator('[data-turn-sources]')).toHaveCount(2)
  for (const [id, text, label] of [
    [4, 'Second answer', 'Sources (1)'],
    [2, 'First answer', 'Sources (6) · 2 searches'],
  ] as const) {
    const sources = turn(page, id).locator('[data-turn-sources]')
    await expect(sources.locator('xpath=preceding-sibling::*[1]')).toContainText(text)
    const toggle = sources.locator('[data-turn-sources-toggle]')
    await expect(toggle).toHaveText(label)
    await expect(toggle).toHaveAttribute('aria-expanded', 'false')
    await expect(sources.locator('[data-source-row]')).toHaveCount(0)
  }

  // Expanded: rated pages, highest first, with their marks, then the searches.
  const first = turn(page, 2).locator('[data-turn-sources]')
  await first.locator('[data-turn-sources-toggle]').click()
  const rows = first.locator('[data-source-row]')
  await expect(rows).toHaveCount(6)
  await expect(rows.first()).toContainText('Decisive')
  // The title's asterisks stay text: it is never markdown.
  await expect(rows.first()).toContainText('RFC 6585 **429**')
  await expect(rows.first().locator('[data-source-host]')).toHaveText('rfc.example.org')
  const link = rows.first().getByRole('link', { name: /RFC 6585/ })
  await expect(link).toHaveAttribute('href', 'https://rfc.example.org/6585')
  await expect(link).toHaveAttribute('target', '_blank')
  await expect(link).toHaveAttribute('rel', 'noopener noreferrer nofollow')
  for (const [i, word] of ['Decisive', 'Useful', 'Useful', 'Checked', 'Checked', 'Not used'].entries()) {
    await expect(rows.nth(i)).toContainText(word)
  }
  await expect(rows.filter({ hasText: 'Search snippet' }).locator('[data-source-not-opened]')).toHaveText('not opened')
  await expect(rows.filter({ hasText: 'Own lookup' }).locator('[data-source-by-planner]')).toHaveText('opened by the planner')
  // A javascript: URL is plain text, not a link.
  await expect(rows.filter({ hasText: 'Not a link' }).getByRole('link')).toHaveCount(0)
  await expect(first.locator('[data-turn-searches] li')).toHaveText(['api rate limit token bucket', 'retry-after header'])

  expect((await axe(page, 'main [data-plan-chat]')).violations.map((v) => v.id)).toEqual([])
  expect(problems).toEqual([])
})

for (const width of [1280, 390]) {
  test(`the Sources tab ranks the plan's sources, 20 then Show more@${width}`, journeyAt(width), async ({ page, baseURL }) => {
    const problems = await open(page, baseURL, `${webPath}?tab=sources`, width)
    const pane = page.locator('main [data-plan-sources]')
    await expect(pane).toBeVisible()
    // Wide: the third pane tab, beside the chat; phone: the fourth tab, alone.
    const tabs = page.locator('main [data-route-tabs]').filter({ visible: true })
    await expect(tabs.getByRole('link')).toHaveText(width === 1280 ? [/^Draft/, /^Decisions/, /^Sources/] : [/^Chat/, /^Decisions/, /^Draft/, /^Sources/])
    await expect(chat(page)).toBeVisible({ visible: width === 1280 })
    const rows = pane.locator('[data-plan-source]')
    await expect(rows).toHaveCount(20)
    await expect(rows.first()).toContainText('1.')
    await expect(rows.first()).toContainText('Source 1')
    await expect(rows.first()).toContainText('Decisive')
    await expect(rows.first()).toContainText('in 1 turn')
    await expect(rows.first()).toContainText('Note 1')
    await expect(rows.nth(1)).toContainText('in 2 turns')
    await expect(rows.first().locator('[data-source-host]')).toHaveText('site1.example.org')
    await expect(rows.first().getByRole('link')).toHaveAttribute('rel', 'noopener noreferrer nofollow')
    await expect(rows.nth(19)).toContainText('Source 20')
    await pane.locator('[data-sources-more]').click()
    await expect(rows).toHaveCount(23)
    await expect(rows.last()).toContainText('23.')
    await expect(pane.locator('[data-sources-more]')).toHaveCount(0)
    expect((await axe(page, 'main [data-plan-sources]')).violations.map((v) => v.id)).toEqual([])
    expect(problems).toEqual([])
  })
}

test('a plan without web research has no Sources trigger and an empty Sources tab@1280', async ({ page, baseURL }) => {
  const problems = await open(page, baseURL, `${waitPath}?tab=sources`)
  await expect(page.locator('main [data-sources-empty]')).toContainText(
    'No web sources yet. The planner looks things up on the web when the project turns on web research.',
  )
  await expect(page.locator('main [data-plan-source]')).toHaveCount(0)
  await expect(page.locator('main [data-turn-sources]')).toHaveCount(0)
  expect(problems).toEqual([])
})
