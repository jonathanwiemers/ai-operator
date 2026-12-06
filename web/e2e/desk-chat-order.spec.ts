// DeskChat reads from the top (R3 of the milestone "Desk: one scroll,
// newest first, and a Cockpit that reads like a chat of steps"), on a plan
// chat: the text box first, then the newest message, Show older at the
// bottom after 20 entries, one per message (the milestone "Desk: the newest
// chat message sits right under the text box"). A sent message shows its
// state line under it and the typing indicator above it; the answer comes in
// as the first entry, above the message, without a reload. Scrolled down, an
// arriving answer keeps the page in place and shows "1 new". On a problem
// page a late answer to an older message quotes it. Run with npm run e2e
// (built UI, Chromium).
import AxeBuilder from '@axe-core/playwright'
import { expect, test, type Page } from '@playwright/test'
import { answer, now } from './fixtures'
import { ago } from './fixtures/clock'
import { features } from './fixtures/session'
import { mockAPI, watch, type Problems, type Route } from './desk'
import type { ChatMessage, ProblemThread, StreamEvent, StreamEventData } from '../src/types'

const planPath = '/projects/team-a/tools-foo/plans/plan-wait'

const owner = (id: number, minutesAgo: number, extra: Partial<ChatMessage> = {}): ChatMessage => ({
  id,
  at: ago(minutesAgo),
  role: 'user',
  kind: 'message',
  authorName: 'Ada',
  state: 'answered',
  body: `message ${id}`,
  ...extra,
})
const reply = (id: number, to: number, body: string): ChatMessage => ({ id, at: now.toISOString(), role: 'agent', kind: 'message', replyTo: to, body })

// open serves the plan page with chat as the plan chat (the test changes it
// between polls) and records the posts.
async function open(page: Page, baseURL: string | undefined, chat: { messages: ChatMessage[] }) {
  const problems: string[] = []
  const posts: { body: string }[] = []
  const origin = new URL(baseURL ?? '').origin
  await page.setViewportSize({ width: 1280, height: 800 })
  await page.clock.setFixedTime(now)
  page.on('pageerror', (err) => problems.push(err.message))
  await page.route((url) => url.protocol !== 'data:' && url.protocol !== 'blob:' && url.origin !== origin, (r) => r.abort('blockedbyclient'))
  await page.route('**/api/v1/**', async (r) => {
    const req = r.request()
    const url = new URL(req.url())
    const p = url.pathname.slice('/api/v1'.length)
    if (p === '/events') return r.fulfill({ status: 200, contentType: 'text/event-stream', body: 'retry: 3600000\n\n' })
    if (p === `${planPath}/chat`) {
      if (req.method() === 'POST') {
        const body = req.postDataJSON() as { body: string }
        posts.push(body)
        chat.messages = [...chat.messages, owner(100, 0, { body: body.body, state: 'queued' })]
        return r.fulfill({ status: 200, json: { id: 100 } })
      }
      return r.fulfill({ status: 200, json: { messages: chat.messages } })
    }
    if (p === '/features') return r.fulfill({ status: 200, json: { features: [...features.features, { name: 'plans' }] } })
    if (p === '/milestones') return r.fulfill({ status: 200, json: { milestones: [] } })
    if (p === '/gitlab') return r.fulfill({ status: 200, json: { connected: true } })
    const body = answer(p, url.searchParams)
    if (req.method() !== 'GET' || body === undefined) {
      problems.push(`${req.method()} ${url.pathname}`)
      return r.fulfill({ status: 404, json: { error: 'no fixture' } })
    }
    return r.fulfill({ status: 200, json: body })
  })
  await page.goto(planPath)
  await expect(text(page)).toBeVisible()
  return { problems, posts }
}

const chatBox = (page: Page) => page.locator('main [data-plan-chat]')
const text = (page: Page) => chatBox(page).getByRole('combobox', { name: 'Message' })
const entries = (page: Page) => chatBox(page).locator('[role=log] [data-entry-key]')
const top = async (l: ReturnType<Page['locator']>) => (await l.boundingBox())!.y

// 25 owner messages, the newest (25) a minute ago.
const many = () => Array.from({ length: 25 }, (_, i) => owner(i + 1, 25 - i))

test('the text box comes first, then the newest message; Show older shows the rest@1280', async ({ page, baseURL }) => {
  const { problems } = await open(page, baseURL, { messages: many() })
  await expect(entries(page)).toHaveCount(20)
  await expect(entries(page).first()).toContainText('message 25')
  await expect(entries(page).last()).toContainText('message 6')
  expect(await top(text(page)), 'the text box above the newest message').toBeLessThan(await top(entries(page).first()))
  const log = chatBox(page).getByRole('log')
  expect(await log.evaluate((e) => e.scrollHeight - e.clientHeight), 'no scroll of its own').toBeLessThanOrEqual(1)

  await chatBox(page).getByRole('button', { name: 'Show older' }).click()
  await expect(entries(page)).toHaveCount(25)
  await expect(entries(page).last()).toContainText('message 1')
  // The plan chat loads all it has: nothing older to ask for.
  await expect(chatBox(page).getByRole('button', { name: 'Show older' })).toHaveCount(0)

  const { violations } = await new AxeBuilder({ page }).include('main [data-plan-chat]').withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze()
  expect(violations.map((v) => v.id)).toEqual([])
  expect(problems).toEqual([])
})

test('a sent message shows under the text box with its state, then its answer above it@1280', async ({ page, baseURL }) => {
  const chat = { messages: [owner(1, 30), reply(2, 1, 'Earlier answer.')] }
  const { problems, posts } = await open(page, baseURL, chat)
  await text(page).fill('why is it slow?')
  await chatBox(page).getByRole('button', { name: 'Send' }).click()
  await expect.poll(() => posts.length).toBe(1)

  const mine = entries(page).filter({ hasText: 'why is it slow?' })
  await expect(entries(page).first()).toContainText('why is it slow?')
  await expect(mine.locator('[data-chat-state]')).toHaveText('Sent · 0:00')

  chat.messages = chat.messages.map((m) => (m.id === 100 ? { ...m, state: 'delivered' as const } : m))
  await expect(mine.locator('[data-chat-state]')).toHaveText('Planner picked it up · 0:00', { timeout: 10_000 })
  // While waiting, the typing indicator sits under the text box, above the message.
  const typing = chatBox(page).locator('[data-chat-typing]')
  await expect(typing).toHaveText('Planner is writing…')
  expect(await top(text(page)), 'the text box above the typing indicator').toBeLessThan(await top(typing))
  expect(await top(typing), 'the typing indicator above the message').toBeLessThan(await top(mine))

  chat.messages = [...chat.messages.map((m) => (m.id === 100 ? { ...m, state: 'answered' as const } : m)), reply(101, 100, 'The runner is busy.')]
  await expect(entries(page).first()).toContainText('The runner is busy.', { timeout: 10_000 })
  await expect(typing).toHaveCount(0)
  const second = entries(page).nth(1)
  await expect(second).toContainText('why is it slow?')
  await expect(second.locator('[data-chat-state]')).toHaveText('Answered')
  await expect(entries(page).first().locator('[data-chat-quote]')).toHaveCount(0)
  expect(await top(entries(page).first()), 'the answer above the message').toBeLessThan(await top(second))
  await expect(entries(page).nth(2)).toContainText('Earlier answer.')
  expect(problems).toEqual([])
})

test('scrolled down, an arriving answer keeps the page in place and shows 1 new@1280', async ({ page, baseURL }) => {
  const chat = { messages: many() }
  const { problems } = await open(page, baseURL, chat)
  await expect(entries(page)).toHaveCount(20)
  // By key: a new entry on top shifts the positions of the others.
  const readingKey = await entries(page).nth(10).getAttribute('data-entry-key')
  const reading = chatBox(page).locator(`[role=log] [data-entry-key="${readingKey}"]`)
  await reading.scrollIntoViewIfNeeded()
  await page.mouse.move(640, 400)
  // The wheel scrolls after mouse.wheel returns: wait until it has moved.
  const unscrolled = await top(reading)
  await page.mouse.wheel(0, 200)
  await expect.poll(() => top(reading)).toBeLessThan(unscrolled - 100)
  const before = await top(reading)
  expect(await top(entries(page).first()), 'scrolled below the first entry').toBeLessThan(0)

  chat.messages = [...chat.messages, reply(200, 25, 'A late answer.')]
  const newer = chatBox(page).getByRole('button', { name: '1 new' })
  await expect(newer).toBeVisible({ timeout: 10_000 })
  await expect(entries(page).first()).toContainText('A late answer.')
  expect(Math.abs((await top(reading)) - before), 'the page did not move').toBeLessThanOrEqual(2)

  await newer.click()
  await expect(newer).toHaveCount(0)
  await expect(text(page)).toBeInViewport()
  expect(problems).toEqual([])
})

// A problem page, two owner messages A then B, the pilot answers B, then A:
// the answer to A, on top, quotes A; the answer to B, directly above B, does
// not (Decision 5 of the milestone).
test('on a problem page a late answer to an older message quotes it@1280', async ({ page, baseURL }) => {
  const problemPath = '/projects/team-a/shop/milestones/14/problems/issue-0'
  const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
  await page.setViewportSize({ width: 1280, height: 800 })
  await page.clock.setFixedTime(now)
  await watch(page, new URL(baseURL ?? '').origin, problems)
  const route: Route = { name: 'problem', path: problemPath, ready: (p) => expect(p.locator('main [data-problem-thread]')).toBeVisible() }
  await mockAPI(page, route, problems)
  const ev = (id: number, minutesAgo: number, kind: 'chat.user' | 'chat.agent', data: StreamEventData): StreamEvent => ({
    id,
    at: ago(minutesAgo),
    namespace: 'team-a',
    project: 'shop',
    milestoneIID: 14,
    task: 'shop-m14-pilot',
    kind,
    actor: 'jo',
    summary: 'message',
    data,
  })
  const asked = (id: number, minutesAgo: number, body: string) => ev(id, minutesAgo, 'chat.user', { role: 'user', kind: 'message', authorName: 'Jo', state: 'answered', body })
  const answered = (id: number, minutesAgo: number, to: number, body: string) =>
    ev(id, minutesAgo, 'chat.agent', { role: 'agent', kind: 'message', authorName: 'pilot', body, replyTo: to })
  // Newest first, as the API returns them.
  const events = [
    answered(904, 1, 901, 'CI failed on a flaky test.'),
    answered(903, 2, 902, 'Yes, it is merged.'),
    asked(902, 3, 'Is the fix merged?'),
    asked(901, 4, 'Why did CI fail? It was green yesterday.'),
  ]
  await page.route(
    (url) => url.pathname === `/api/v1${problemPath}`,
    (r) => r.fulfill({ status: 200, json: { ...(answer(problemPath, new URL(r.request().url()).searchParams) as ProblemThread), events, history: true } }),
  )
  await page.goto(problemPath)
  await route.ready(page)
  const thread = page.locator('main [data-problem-thread]')
  const items = thread.locator('[role=log] [data-entry-key]')
  await expect(items.first()).toContainText('CI failed on a flaky test.')
  await expect(items.first().locator('[data-chat-quote]')).toHaveText('Answer to: Why did CI fail?')
  await expect(items.nth(1)).toContainText('Yes, it is merged.')
  await expect(items.nth(1).locator('[data-chat-quote]')).toHaveCount(0)
  await expect(items.nth(2)).toContainText('Is the fix merged?')
  await expect(items.nth(2).locator('[data-chat-state]')).toHaveText('Answered')
  await expect(items.nth(3)).toContainText('Why did CI fail?')

  const { violations } = await new AxeBuilder({ page }).include('main [data-problem-thread]').withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze()
  expect(violations.map((v) => v.id)).toEqual([])
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
})
