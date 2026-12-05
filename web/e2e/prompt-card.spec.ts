// The prompt card in the problem thread bar after an answer, and the
// pilot drawer's one-line prompt rows. Run with npm run e2e (built UI, Chromium).
import { expect, test, type Page } from '@playwright/test'
import { journeyAt } from './journey'
import { answer, now } from './fixtures'
import { refundsPrompt } from './fixtures/task'

const widths = [
  { width: 375, height: 812 },
  { width: 1280, height: 800 },
]

const milestonePath = '/projects/team-a/shop/milestones/14'
// The Cockpit is a milestone's second tab (D1 of "Desk: Milestones and
// Issues first").
const cockpit = `${milestonePath}?tab=cockpit`
// problemPage: #281's problem page, whose thread holds the anchored card
// (D945-P1); the Cockpit's Where it stands card shows it unanchored.
const problemPage = `${milestonePath}/problems/issue-281`
const chatPath = `/api/v1/projects/team-a/shop/tasks/${refundsPrompt.target.task}/chat`

interface Problems {
  unknownAPI: string[]
  otherOrigin: string[]
  pageErrors: string[]
}

async function open(
  page: Page,
  baseURL: string | undefined,
  path: string,
  size: { width: number; height: number },
  chat: { status: number; json: unknown } = { status: 200, json: { id: 991 } },
  wait = true,
) {
  const origin = new URL(baseURL ?? '').origin
  const problems: Problems = { unknownAPI: [], otherOrigin: [], pageErrors: [] }
  await page.setViewportSize(size)
  await page.clock.setFixedTime(now)
  page.on('pageerror', (err) => problems.pageErrors.push(err.message))
  page.on('request', (req) => {
    const url = new URL(req.url())
    if (url.protocol !== 'data:' && url.protocol !== 'blob:' && url.origin !== origin) problems.otherOrigin.push(req.url())
  })
  await page.route(
    (url) => url.protocol !== 'data:' && url.protocol !== 'blob:' && url.origin !== origin,
    (r) => r.abort('blockedbyclient'),
  )
  await page.route('**/api/v1/**', async (r) => {
    const req = r.request()
    const url = new URL(req.url())
    const p = url.pathname.slice('/api/v1'.length)
    if (p === '/events' && req.method() === 'GET') {
      return r.fulfill({ status: 200, contentType: 'text/event-stream', body: 'retry: 3600000\n\n' })
    }
    if (req.method() === 'POST' && p.endsWith('/warm')) return r.fulfill({ status: 204 })
    const body = req.method() === 'GET' ? answer(p, url.searchParams) : undefined
    if (body === undefined) {
      problems.unknownAPI.push(`${req.method()} ${url.pathname}${url.search}`)
      return r.fulfill({ status: 404, json: { error: 'no fixture' } })
    }
    if (typeof body === 'string') return r.fulfill({ status: 200, contentType: 'text/plain; charset=utf-8', body })
    return r.fulfill({ status: 200, json: body })
  })
  const posts: unknown[] = []
  await page.route(
    (url) => url.pathname === chatPath,
    async (r) => {
      if (r.request().method() !== 'POST') return r.fallback()
      posts.push(r.request().postDataJSON())
      return r.fulfill(chat)
    },
  )
  await page.goto(path)
  if (wait) await expect(page.locator(`#prompt-${refundsPrompt.id}`)).toBeVisible()
  return { problems, posts }
}

const clean = { unknownAPI: [], otherOrigin: [], pageErrors: [] }
const command = (cmd: Record<string, string>) => ({ body: JSON.stringify(cmd), clientKey: expect.any(String), kind: 'command' })

for (const size of widths) {
  test(`a click hides the buttons and shows sending@${size.width}`, journeyAt(size.width), async ({ page, baseURL }) => {
    const { problems, posts } = await open(page, baseURL, problemPage, size)
    const card = page.locator(`#prompt-${refundsPrompt.id}`)
    await card.getByRole('button', { name: 'Refuse above one capture', exact: true }).click()

    await expect(card.getByText('✓ Refuse above one capture · sending…')).toBeVisible()
    await expect(card.getByRole('button')).toHaveCount(0)
    await expect(card.getByRole('textbox')).toHaveCount(0)
    expect(posts).toEqual([command({ cmd: 'answer', prompt: refundsPrompt.id, option: 'refuse' })])
    expect(problems).toEqual(clean)
  })

  // One vertical scroller, the page body (docs/contributing/web-ui.md,
  // "Scrolling and order"): a long body is clamped, it does not scroll.
  test(`a long prompt body is clamped and opens in place, it is not a scroll box@${size.width}`, async ({ page, baseURL }) => {
    const context = refundsPrompt.context
    refundsPrompt.context = Array.from({ length: 40 }, (_, i) => `Line ${i + 1} of the long context.`).join('\n\n')
    try {
      const { problems } = await open(page, baseURL, problemPage, size)
      const body = page.locator(`#prompt-${refundsPrompt.id} [data-prompt-context]`)
      const more = page.locator(`#prompt-${refundsPrompt.id}`).getByRole('button', { name: 'Show more' })
      await expect(more).toHaveAttribute('aria-expanded', 'false')
      const style = await body.evaluate((e) => getComputedStyle(e).overflowY)
      expect(['auto', 'scroll']).not.toContain(style)
      const clamped = await body.evaluate((e) => e.clientHeight)
      await more.click()
      await expect(page.locator(`#prompt-${refundsPrompt.id}`).getByRole('button', { name: 'Show less' })).toHaveAttribute('aria-expanded', 'true')
      expect(await body.evaluate((e) => e.clientHeight)).toBeGreaterThan(clamped)
      expect(problems).toEqual(clean)
    } finally {
      refundsPrompt.context = context
    }
  })

  test(`a refused answer brings the buttons back with the error@${size.width}`, async ({ page, baseURL }) => {
    const { problems, posts } = await open(page, baseURL, problemPage, size, { status: 403, json: { error: 'forbidden' } })
    const card = page.locator(`#prompt-${refundsPrompt.id}`)
    await card.getByRole('button', { name: 'Split across captures', exact: true }).click()

    await expect(card.getByText('You may not chat on this project.')).toBeVisible()
    await expect(card.getByRole('button', { name: 'Split across captures', exact: true })).toBeEnabled()
    await expect(card.getByRole('button', { name: 'Refuse above one capture', exact: true })).toBeEnabled()
    await expect(card.getByRole('textbox')).toBeVisible()
    await expect(card.getByText('sending…')).toHaveCount(0)
    expect(posts).toHaveLength(1)
    expect(problems).toEqual(clean)
  })

  test(`the answer shows as the owner's message in the thread@${size.width}`, journeyAt(size.width), async ({ page, baseURL }) => {
    const { problems, posts } = await open(page, baseURL, problemPage, size)
    const card = page.locator(`#prompt-${refundsPrompt.id}`)
    await card.getByRole('button', { name: 'Refuse above one capture', exact: true }).click()
    const thread = page.locator('[data-problem-thread]')
    await expect(thread.getByText('Refuse above one capture', { exact: true })).toBeVisible()
    const mine = thread.locator('[role=log] [data-entry-key]', { hasText: 'Refuse above one capture' }).first()
    await expect(mine.locator('[data-chat-state]')).toHaveText(/^Sent · \d+:\d\d$/)
    expect(posts).toHaveLength(1)
    expect(problems).toEqual(clean)
  })

  test(`the Cockpit's stream shows an open prompt as one row without buttons, the row leads to its thread@${size.width}`, async ({ page, baseURL }) => {
    const { problems } = await open(page, baseURL, cockpit, size, undefined, false)
    const events = page.locator('main [data-cockpit-stream]')
    // Steps are closed lines (R7); Expand all opens the prompt's round, and
    // its part opens to the card.
    await events.getByRole('switch', { name: 'Expand all' }).click()
    await events.locator('[data-cockpit-part][data-kind="prompt.posted"] [data-cockpit-part-toggle]').click()
    const row = events.locator('[data-prompt-row]')
    await expect(row).toHaveCount(1)
    await expect(row.getByRole('link', { name: `${refundsPrompt.id} asked:` })).toBeVisible()
    await expect(row.getByText('open', { exact: true })).toBeVisible()
    await expect(row.getByRole('button')).toHaveCount(0)
    await expect(events.locator(`[data-prompt="${refundsPrompt.id}"]`)).toHaveCount(0)
    await row.getByRole('link', { name: `${refundsPrompt.id} asked:` }).click()
    await expect(page).toHaveURL(/\/milestones\/14\/problems\/issue-281$/)
    await expect(page.locator(`#prompt-${refundsPrompt.id}`)).toBeVisible()
    expect(problems).toEqual(clean)
  })

  // A GitLab comment's Desk link (desklink) is the milestone with the
  // prompt's anchor and no ?tab= (D6 of "Desk: Milestones and Issues
  // first"): it opens the Cockpit, not Issues, with the card in view. A
  // listed prompt opens its problem thread there; another one stays on the
  // Cockpit, whose address then says ?tab=cockpit.
  test(`a GitLab comment's #prompt- link opens the Cockpit with the card in view@${size.width}`, journeyAt(size.width), async ({ page, baseURL }) => {
    const { problems } = await open(page, baseURL, `${milestonePath}#prompt-${refundsPrompt.id}`, size)
    await expect(page).toHaveURL(/\/milestones\/14\/problems\/issue-281$/)
    await expect(page.locator('main nav[aria-label="View"] a[aria-current="page"]')).toHaveText(/^Cockpit/)
    // The problem page scrolls its thread into view, under the Where it
    // stands card; the anchored card is in the thread.
    const card = page.locator(`#prompt-${refundsPrompt.id}`)
    await expect(page.locator('main [data-problem-page]')).toBeInViewport()
    await expect(card).toBeVisible()
    expect(problems).toEqual(clean)
  })

  test(`a #prompt- link of a prompt the milestone does not list says ?tab=cockpit@${size.width}`, async ({ page, baseURL }) => {
    const { problems } = await open(page, baseURL, `${milestonePath}#prompt-Q999`, size, undefined, false)
    await expect(page).toHaveURL(/\/milestones\/14\?tab=cockpit#prompt-Q999$/)
    await expect(page.locator('main nav[aria-label="View"] a[aria-current="page"]')).toHaveText(/^Cockpit/)
    await expect(page.locator('main [data-cockpit]')).toBeVisible()
    expect(problems).toEqual(clean)
  })
}
