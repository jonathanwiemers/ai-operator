// DeskChat reads from the top (R3 of the milestone "Desk: one scroll,
// newest first, and a Cockpit that reads like a chat of steps"), on a plan
// chat: the text box first, then the newest message, Show older at the
// bottom after 20 entries. A sent message shows its state line under it, and
// the answer comes in under the message without a reload. Scrolled down, an
// arriving answer keeps the page in place and shows "1 new". Run with npm
// run e2e (built UI, Chromium).
import AxeBuilder from '@axe-core/playwright'
import { expect, test, type Page } from '@playwright/test'
import { answer, now } from './fixtures'
import { ago } from './fixtures/clock'
import { features } from './fixtures/session'
import type { ChatMessage } from '../src/types'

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

test('a sent message shows under the text box with its state, then its answer under it@1280', async ({ page, baseURL }) => {
  const chat = { messages: [owner(1, 30), reply(2, 1, 'Earlier answer.')] }
  const { problems, posts } = await open(page, baseURL, chat)
  await text(page).fill('why is it slow?')
  await chatBox(page).getByRole('button', { name: 'Send' }).click()
  await expect.poll(() => posts.length).toBe(1)

  const first = entries(page).first()
  await expect(first).toContainText('why is it slow?')
  await expect(first.locator('[data-chat-state]')).toHaveText('Sent · 0:00')

  chat.messages = chat.messages.map((m) => (m.id === 100 ? { ...m, state: 'delivered' as const } : m))
  await expect(first.locator('[data-chat-state]')).toHaveText('Planner picked it up · 0:00', { timeout: 10_000 })

  chat.messages = [...chat.messages.map((m) => (m.id === 100 ? { ...m, state: 'answered' as const } : m)), reply(101, 100, 'The runner is busy.')]
  await expect(first).toContainText('The runner is busy.', { timeout: 10_000 })
  await expect(first.locator('[data-chat-state]')).toHaveText('Answered')
  expect(await top(first.getByText('why is it slow?')), 'the answer under the message').toBeLessThan(await top(first.getByText('The runner is busy.')))
  expect(problems).toEqual([])
})

test('scrolled down, an arriving answer keeps the page in place and shows 1 new@1280', async ({ page, baseURL }) => {
  const chat = { messages: many() }
  const { problems } = await open(page, baseURL, chat)
  await expect(entries(page)).toHaveCount(20)
  const reading = entries(page).nth(10)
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
