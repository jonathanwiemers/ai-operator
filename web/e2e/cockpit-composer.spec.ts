// The composer to the pilot at the top of the milestone Cockpit (R12 of
// "Desk: the Cockpit", R3 of "Desk: the Cockpit newest first by issue"):
// the Desk chat with the chat grant, a /pilot note with steer only, else
// the read-only line; "No pilot for this milestone" without a pilot; none
// on a stored milestone. The Cockpit reads from the top: the composer, the
// pinned cards, the steps newest first (20), and Show older last. A sent
// message is the top step with its state line, and the answer comes
// under it without a reload (R7 of "Desk: one scroll, newest first"). The composer is not
// sticky. The old pilot drawer links (?pilot=1, ?tab=pilot) open the
// Cockpit and lose their parameters. Hearing the answer is desk-screen-reader.spec.ts's
// flow 3. Run with npm run e2e (built UI, Chromium).
import AxeBuilder from '@axe-core/playwright'
import { expect, test, type Page } from '@playwright/test'
import type { MilestoneView, StreamEvent } from '../src/types'
import { answer, now } from './fixtures'
import { ago } from './fixtures/clock'
import { served } from './fixtures/inbox'
import { paymentsMilestone } from './fixtures/stream'
import { innerScrollers } from './desk'
import { journeyAt } from './journey'

const milestonePath = '/projects/team-a/shop/milestones/14'
// The Cockpit is a milestone's second tab (D1 of "Desk: Milestones and
// Issues first").
const cockpitPath = `${milestonePath}?tab=cockpit`

// A stream long enough to scroll on a phone: one merge per issue.
const merges: StreamEvent[] = Array.from({ length: 24 }, (_, i) => ({
  id: 5000 + i,
  at: ago(5 + i * 3),
  namespace: 'team-a',
  project: 'shop',
  milestoneIID: 14,
  issueIID: 300 + i,
  kind: 'merged',
  summary: `Merged !${400 + i} Change ${i}`,
  data: {},
}))

// chat builds a chat event of %14's pilot m minutes ago: the owner's
// message (id) or the pilot's answer to it (replyTo).
const chat = (id: number, m: number, body: string, replyTo?: number): StreamEvent => ({
  id,
  at: ago(m),
  namespace: 'team-a',
  project: 'shop',
  milestoneIID: 14,
  task: paymentsMilestone.pilot!.task,
  kind: replyTo ? 'chat.agent' : 'chat.user',
  summary: 'message',
  data: replyTo ? { role: 'agent', kind: 'message', authorName: 'pilot', body, replyTo } : { role: 'user', kind: 'message', authorName: 'Jo', body },
})
// Seven exchanges, one every 10 minutes, the newest 1 minute ago.
const exchanges: StreamEvent[] = Array.from({ length: 7 }, (_, i) => [
  chat(6101 + 2 * i, 1 + 10 * i, `Answer ${i}`, 6100 + 2 * i),
  chat(6100 + 2 * i, 2 + 10 * i, `Question ${i}`),
]).flat()

type Open = {
  width?: number
  milestone?: MilestoneView
  // events: the newest page (default merges), with an older page behind it.
  events?: StreamEvent[]
  // sent: the events the stream adds once a message is posted to the pilot.
  sent?: StreamEvent[]
}

async function open(page: Page, baseURL: string | undefined, path: string, opts: Open = {}) {
  const problems: string[] = []
  const posts: unknown[] = []
  const origin = new URL(baseURL ?? '').origin
  await page.setViewportSize({ width: opts.width ?? 1280, height: 800 })
  await page.clock.setFixedTime(now)
  page.on('pageerror', (err) => problems.push(err.message))
  await page.route((url) => url.protocol !== 'data:' && url.protocol !== 'blob:' && url.origin !== origin, (r) => r.abort('blockedbyclient'))
  await page.route('**/api/v1/**', async (r) => {
    const req = r.request()
    const url = new URL(req.url())
    const p = url.pathname.slice('/api/v1'.length)
    if (p === '/events') return r.fulfill({ status: 200, contentType: 'text/event-stream', body: 'retry: 3600000\n\n' })
    if (req.method() !== 'GET') {
      if (p.endsWith('/warm')) return r.fulfill({ status: 204 })
      if (opts.sent && req.method() === 'POST' && p === `/projects/team-a/shop/tasks/${paymentsMilestone.pilot!.task}/chat`) {
        posts.push(req.postDataJSON())
        return r.fulfill({ status: 200, json: { id: opts.sent.at(-1)!.id } })
      }
      problems.push(`${req.method()} ${url.pathname}`)
      return r.fulfill({ status: 404, json: { error: 'no fixture' } })
    }
    if (p === '/stream' && url.searchParams.get('milestone') === '14' && url.searchParams.get('kinds')?.includes('pilot.acted')) {
      if (url.searchParams.has('after')) return r.fulfill({ status: 200, json: { events: [], history: true } })
      if (url.searchParams.has('before')) return r.fulfill({ status: 200, json: { events: [], history: true } })
      const events = [...(posts.length ? opts.sent! : []), ...(opts.events ?? merges)]
      return r.fulfill({ status: 200, json: { events, newest: `c-${events[0]!.id}`, older: 'c-older', history: true } })
    }
    const body = opts.milestone && p === milestonePath ? served(opts.milestone) : answer(p, url.searchParams)
    if (body === undefined) {
      problems.push(`GET ${url.pathname}`)
      return r.fulfill({ status: 404, json: { error: 'no fixture' } })
    }
    if (typeof body === 'string') return r.fulfill({ status: 200, contentType: 'text/plain; charset=utf-8', body })
    return r.fulfill({ status: 200, json: body })
  })
  await page.goto(path)
  await expect(page.locator('main h1')).toHaveText(paymentsMilestone.title)
  return { problems, posts }
}

const composer = (page: Page) => page.locator('main [data-cockpit-composer]')
const current = (page: Page) => page.locator('main nav[aria-label="View"] a[aria-current="page"]')
const withPerms = (perms: Partial<NonNullable<MilestoneView['permissions']>>): MilestoneView => ({
  ...paymentsMilestone,
  permissions: { ...paymentsMilestone.permissions!, ...perms },
})

test('with the chat grant: the pilot line and the chat to the pilot, no Ask pilot and no drawer@1280', journeyAt(1280), async ({ page, baseURL }) => {
  const { problems } = await open(page, baseURL, cockpitPath)
  await expect(current(page)).toHaveText(/^Cockpit/)
  await expect(composer(page)).toHaveAttribute('aria-label', 'Message the pilot')
  const line = composer(page).locator('[data-pilot]')
  await expect(line).toContainText(paymentsMilestone.pilot!.autonomy)
  await expect(line.getByRole('link', { name: 'Pilot task' })).toHaveAttribute('href', `/projects/team-a/shop/tasks/${paymentsMilestone.pilot!.task}`)
  await expect(composer(page).locator('.composer.chat').getByRole('textbox', { name: 'Message' })).toBeVisible()
  await expect(page.getByRole('button', { name: /Ask pilot/ })).toHaveCount(0)
  await expect(page.getByRole('dialog')).toHaveCount(0)
  // The composer is the top of the Cockpit, on screen, and not sticky.
  await expect(composer(page)).toBeInViewport({ ratio: 1 })
  expect(await composer(page).evaluate((e) => getComputedStyle(e).position)).toBe('static')
  expect(problems).toEqual([])
})

// inOrder: whether each selector's first element in main follows the one
// before it in the document.
const inOrder = (page: Page, selectors: string[]) =>
  page.evaluate((sel) => {
    const els = sel.map((s) => document.querySelector(`main ${s}`))
    if (els.some((e) => !e)) return `missing: ${sel.filter((_, i) => !els[i]).join(', ')}`
    return els.every((e, i) => i === 0 || !!(els[i - 1]!.compareDocumentPosition(e!) & Node.DOCUMENT_POSITION_FOLLOWING)) || 'out of order'
  }, selectors)

for (const width of [390, 1280]) {
  test(`the Cockpit reads from the top: composer, pinned cards, steps newest first, Show older@${width}`, journeyAt(width), async ({ page, baseURL }) => {
    const { problems } = await open(page, baseURL, cockpitPath, { width, events: [...exchanges, ...merges].sort((a, b) => Date.parse(b.at) - Date.parse(a.at)) })
    const steps = page.locator('main [data-cockpit-step]')
    // 7 message steps and 24 merges: the newest 20.
    await expect(steps).toHaveCount(20)
    expect(
      await inOrder(page, ['[data-cockpit-composer]', '[data-cockpit-pinned]', '[data-cockpit-stream] [data-tab-toolbar]', '[data-cockpit-step]', '[data-cockpit-older]']),
    ).toBe(true)
    // Show older is the last thing in the Cockpit.
    const olderLast = await page.locator('main [data-cockpit-older]').evaluate((b) => {
      const last = [...document.querySelectorAll('main [data-cockpit-step]')].at(-1)!
      const stream = b.closest('[data-cockpit-stream]')!
      return !!(last.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING) && stream.lastElementChild === b && stream.parentElement!.lastElementChild === stream
    })
    expect(olderLast, 'Show older is last').toBe(true)

    // The newest step: the newest question, its state line and its answer
    // under it; then #300's round with its merge.
    const latest = steps.first()
    await expect(latest).toHaveAttribute('data-actor', 'you')
    await expect(latest.locator('[data-cockpit-step-toggle]')).toHaveText(/^You\s*Question 0$/)
    await expect(latest.locator('[data-cockpit-message-state]')).toHaveText('Answered')
    await expect(latest.locator('[data-cockpit-answers]')).toContainText('Answer 0')
    await expect(steps.nth(1).locator('[data-cockpit-step-toggle]')).toHaveText(/^Agent\s*#300: merged$/)

    // Show older shows the rest and asks the server for its older page.
    await page.getByRole('button', { name: 'Show older' }).click()
    await expect(steps).toHaveCount(exchanges.length / 2 + merges.length)
    await expect(page.getByRole('button', { name: 'Show older' })).toHaveCount(0)
    expect(await innerScrollers(page)).toEqual([])
    expect(problems).toEqual([])
  })
}

// Decision 7: the sent message is the top step at once with "Sent", then
// "Pilot picked it up", then the answer under it, without a reload. sent is
// what the stream adds after the post; the test moves it on.
test('a sent message shows on top as Sent, picked up, then its answer under it@1280', journeyAt(1280), async ({ page, baseURL }) => {
  const question = chat(6200, 0, 'why is #919 held?')
  const sent = [question]
  const { problems, posts } = await open(page, baseURL, cockpitPath, { events: [...exchanges, ...merges].sort((a, b) => Date.parse(b.at) - Date.parse(a.at)), sent })
  const box = composer(page).getByRole('textbox', { name: 'Message' })
  await box.fill('why is #919 held?')
  await box.press('ControlOrMeta+Enter')
  await expect.poll(() => posts).toEqual([{ body: 'why is #919 held?', clientKey: expect.any(String), kind: 'message' }])
  const latest = page.locator('main [data-cockpit-step]').first()
  await expect(latest.locator('[data-cockpit-step-toggle]')).toHaveText(/^You\s*why is #919 held\?$/)
  await expect(latest.locator('[data-cockpit-message-state]')).toHaveText('Sent · 0:00')
  sent.splice(0, sent.length, { ...question, data: { ...question.data, state: 'delivered' } })
  await expect(latest.locator('[data-cockpit-message-state]')).toHaveText('Pilot picked it up · 0:00', { timeout: 10_000 })
  sent.splice(0, sent.length, chat(6201, 0, 'CI is red on web.', 6200), { ...question, data: { ...question.data, state: 'answered' } })
  await expect(latest.locator('[data-cockpit-answers]')).toContainText('CI is red on web.', { timeout: 10_000 })
  await expect(latest.locator('[data-cockpit-message-state]')).toHaveText('Answered')
  await expect(latest.locator('[data-cockpit-step-toggle]')).toHaveText(/^You\s*why is #919 held\?$/)
  expect(problems).toEqual([])
})

test('steer without the chat grant: a /pilot note; neither: the read-only line@1280', async ({ page, baseURL }) => {
  let { problems } = await open(page, baseURL, cockpitPath, { milestone: withPerms({ chat: false }) })
  await expect(composer(page).locator('.composer.note').getByRole('textbox')).toBeVisible()
  await expect(composer(page).locator('.composer.chat')).toHaveCount(0)
  // The note composer scrolls with the page too (R3), not sticky.
  expect(await composer(page).locator('.composer.note').evaluate((e) => getComputedStyle(e).position)).toBe('static')
  expect(problems).toEqual([])
  ;({ problems } = await open(page, baseURL, cockpitPath, { milestone: withPerms({ chat: false, steer: false }) }))
  await expect(composer(page)).toContainText("Read-only: only the milestone's owners can message the pilot.")
  await expect(composer(page).getByRole('textbox')).toHaveCount(0)
  expect(problems).toEqual([])
})

test('a milestone without a pilot says so; a stored milestone has no composer@1280', async ({ page, baseURL }) => {
  let { problems } = await open(page, baseURL, cockpitPath, { milestone: { ...paymentsMilestone, pilot: undefined } })
  await expect(composer(page)).toContainText('No pilot for this milestone.')
  await expect(composer(page).getByRole('textbox')).toHaveCount(0)
  expect(problems).toEqual([])
  const stored: MilestoneView = { ...paymentsMilestone, state: 'done', stored: true, autopilot: undefined, pilot: undefined, prompts: [] }
  ;({ problems } = await open(page, baseURL, cockpitPath, { milestone: stored }))
  await expect(current(page)).toHaveText(/^Cockpit/)
  await expect(page.locator('main [data-cockpit-stream]')).toBeVisible()
  await expect(composer(page)).toHaveCount(0)
  expect(problems).toEqual([])
})

for (const [label, query] of [
  ['?pilot=1', '?pilot=1'],
  ['?tab=pilot', '?tab=pilot'],
  ['?tab=pilot&pilot=1', '?tab=pilot&pilot=1'],
] as const) {
  test(`an old ${label} link opens the Cockpit without the pilot parameters@1280`, async ({ page, baseURL }) => {
    const { problems } = await open(page, baseURL, `${milestonePath}${query}`)
    await expect(page).toHaveURL(/\/milestones\/14\?tab=cockpit$/)
    await expect(current(page)).toHaveText(/^Cockpit/)
    await expect(composer(page).getByRole('textbox', { name: 'Message' })).toBeVisible()
    await expect(page.getByRole('dialog')).toHaveCount(0)
    expect(problems).toEqual([])
  })
}

test('?pilot=1 on another tab keeps the tab and drops the parameter@1280', async ({ page, baseURL }) => {
  const { problems } = await open(page, baseURL, `${milestonePath}?tab=metrics&pilot=1`)
  await expect(page).toHaveURL(/\/milestones\/14\?tab=metrics$/)
  await expect(current(page)).toHaveText('Metrics')
  expect(problems).toEqual([])
})

test('on a phone the composer is the top of the Cockpit and not sticky@390', async ({ page, baseURL }) => {
  const { problems } = await open(page, baseURL, cockpitPath, { width: 390 })
  await expect(composer(page).getByRole('textbox', { name: 'Message' })).toBeVisible()
  const top = await page.locator('main [data-cockpit]').evaluate((e) => e.getBoundingClientRect().top)
  expect((await composer(page).boundingBox())!.y).toBeLessThanOrEqual(top + 0.5)
  expect(await composer(page).evaluate((e) => getComputedStyle(e).position)).toBe('static')
  expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBe(0)
  expect(problems).toEqual([])
})

// axe (WCAG 2.2 AA) on the Cockpit with each composer, light and dark.
// color-contrast is left out as in cockpit.spec.ts: the pinned and event
// cards' known R6 failures; every other rule must pass.
for (const colorScheme of ['light', 'dark'] as const) {
  for (const width of [390, 1280]) {
    for (const [name, milestone] of [
      ['chat', paymentsMilestone],
      ['note', withPerms({ chat: false })],
      ['read-only', withPerms({ chat: false, steer: false })],
    ] as const) {
      test(`axe is green with the ${name} composer in ${colorScheme}@${width}`, async ({ page, baseURL }) => {
        await page.emulateMedia({ colorScheme })
        const { problems } = await open(page, baseURL, cockpitPath, { width, milestone })
        await expect(composer(page)).toBeVisible()
        const results = await new AxeBuilder({ page })
          .withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa'])
          .disableRules(['color-contrast'])
          .analyze()
        const violations = results.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`)
        expect(violations).toEqual([])
        expect(problems).toEqual([])
      })
    }
  }
}

// The server drops a second message with a key it knows: only the same text may
// take the key of one whose answer was lost.
test('after a lost answer the same text keeps its key, an edited one is new, a deleted one is gone@1280', async ({ page, baseURL }) => {
  const { problems } = await open(page, baseURL, cockpitPath)
  const sent: { body: string; clientKey: string }[] = []
  await page.route(`**/api/v1/projects/team-a/shop/tasks/${paymentsMilestone.pilot!.task}/chat`, (r) => {
    if (r.request().method() !== 'POST') return r.fallback()
    sent.push(r.request().postDataJSON())
    return r.abort()
  })
  const box = composer(page).getByRole('textbox', { name: 'Message' })
  const send = async () => {
    const before = sent.length
    await box.press('ControlOrMeta+Enter')
    await expect.poll(() => sent.length).toBe(before + 1)
    await expect(box).toBeEnabled()
  }
  await box.fill('why is #919 held?')
  await send()
  await page.reload()
  await expect(box).toHaveValue('why is #919 held?')
  await send()
  await box.fill('why is #920 held?')
  await send()
  expect(sent[1]!.clientKey).toBe(sent[0]!.clientKey)
  expect(sent[2]!.clientKey).not.toBe(sent[0]!.clientKey)
  await box.fill('')
  await page.reload()
  await expect(box).toBeVisible()
  await expect(box).toHaveValue('')
  expect(problems).toEqual([])
})
