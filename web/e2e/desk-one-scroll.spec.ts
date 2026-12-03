// One scroll and one chat order on the chat pages (R4 of the milestone
// "Desk: one scroll, newest first, and a Cockpit that reads like a chat of
// steps"): on the plan page, the issue page, the problem page and a task's
// Conversation, at 1280 px and 390 px, nothing but the page body scrolls
// vertically, and the text box comes before the newest message, in the DOM
// and on screen. Run with npm run e2e (built UI, Chromium).
import { expect, test, type Page } from '@playwright/test'
import { now } from './fixtures'
import { ago } from './fixtures/clock'
import { features } from './fixtures/session'
import { innerScrollers, mockAPI, routes, watch, type Problems, type Route } from './desk'
import type { ChatMessage } from '../src/types'

const sizes = [
  { width: 1280, height: 800 },
  { width: 390, height: 844 },
]

// 25 owner messages with answers: more than a page, longer than the screen.
const planChat: ChatMessage[] = Array.from({ length: 25 }, (_, i): ChatMessage[] => [
  { id: 2 * i + 1, at: ago(60 - 2 * i), role: 'user', kind: 'message', authorName: 'Ada', state: 'answered', body: `message ${i + 1}` },
  { id: 2 * i + 2, at: ago(59 - 2 * i), role: 'agent', kind: 'message', replyTo: 2 * i + 1, body: `answer ${i + 1}` },
]).flat()

interface ChatPage {
  name: string
  route: Route
  // chat: the chat's container; box: its text box's role and name.
  chat: string
  box: { role: 'combobox' | 'textbox'; name: string }
  // mock: extra API answers, over the fixtures.
  mock?: (page: Page) => Promise<unknown>
}

const route = (name: string) => routes.find((r) => r.name === name)!
const pages: ChatPage[] = [
  {
    name: 'plan',
    route: route('plan-waiting'),
    chat: 'main [data-plan-chat]',
    box: { role: 'combobox', name: 'Message' },
    mock: (page) =>
      page.route((url) => url.pathname === '/api/v1/projects/team-a/tools-foo/plans/plan-wait/chat', (r) => r.fulfill({ status: 200, json: { messages: planChat } })),
  },
  { name: 'issue', route: route('issue'), chat: 'main [data-conversation]', box: { role: 'textbox', name: 'Comment' } },
  {
    name: 'problem',
    route: {
      name: 'problem',
      path: '/projects/team-a/shop/milestones/14/problems/issue-0',
      ready: (page) => expect(page.locator('main [data-problem-thread]')).toBeVisible(),
    },
    chat: 'main [data-problem-thread]',
    box: { role: 'textbox', name: 'Message' },
  },
  { name: 'task', route: route('task'), chat: 'main [data-conversation]', box: { role: 'textbox', name: 'Comment' } },
]

for (const p of pages) {
  for (const size of sizes) {
    test(`${p.name} page: one scroller, the text box above the newest message@${size.width}`, async ({ page, baseURL }) => {
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize(size)
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, p.route, problems)
      await page.route('**/api/v1/features', (r) => r.fulfill({ status: 200, json: { features: [...features.features, { name: 'plans' }] } }))
      await p.mock?.(page)
      await page.goto(p.route.path)
      await p.route.ready(page)

      const chat = page.locator(p.chat)
      const box = chat.getByRole(p.box.role, { name: p.box.name })
      const newest = chat.locator('[role=log] [data-entry-key]').first()
      await expect(box).toBeVisible()
      await expect(newest).toBeVisible()

      const before = await box.evaluate((b, n) => !!(b.compareDocumentPosition(n!) & Node.DOCUMENT_POSITION_FOLLOWING), await newest.elementHandle())
      expect(before, 'the text box precedes the newest message in the DOM').toBe(true)
      const [b, n] = [(await box.boundingBox())!, (await newest.boundingBox())!]
      expect(b.y + b.height, 'the text box is above the newest message on screen').toBeLessThanOrEqual(n.y + 1)

      expect(await innerScrollers(page), 'only the page body scrolls').toEqual([])
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }
}
