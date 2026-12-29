// The shared parts of the Loose issues tab's checks (loose-issues.spec.ts,
// loose-add.spec.ts, loose-views.spec.ts): the fake API, opening the tab, the
// live event and the axe check.
import AxeBuilder from '@axe-core/playwright'
import { expect, type Page } from '@playwright/test'
import { answer, now } from './fixtures'
import { looseIssues, looseOpenIssues, looseThread421 } from './fixtures/loose'
import { shopDetail } from './fixtures/stream'
import type { InboxResponse, LooseIssues } from '../src/generated/views'

export const projectPath = '/projects/team-a/shop'
const chatPath = `${projectPath}/tasks/shop-loose-issues/chat`
const pilotChatPath = `${projectPath}/tasks/shop-loose-pilot/chat`

// Server is what the fake API answers: the view, the Queue task's command
// posts and the operator's reply to each (by post index).
export interface Server {
  view: LooseIssues
  // needsYou: the project's looseNeedsYou, the tab's badge.
  needsYou: number
  // viewStatus, open: a failing queue, and the answer of .../loose-issues/open.
  viewStatus: number
  open: { status: number; json: object }
  // openReads counts the reads of the open issues.
  openReads: number
  // inbox: the Inbox, when it is not the fixture's.
  inbox?: InboxResponse
  replies: string[]
  posts: string[]
  problems: string[]
  // pilotPosts: the posts to the queue's pilot (its composer and cards).
  pilotPosts: { body: string; kind?: string }[]
  // pilotStatus: the answer to such a post, when not 200.
  pilotStatus: number
  // pilotChat: the pilot task's chat rows, oldest first.
  pilotChat: PilotRow[]
  // thread421: #421's History (GET .../loose-issues/problems/421).
  thread421: ReturnType<typeof looseThread421>
}

interface PilotRow {
  id: number
  role: string
  kind: string
  body: string
  at: string
  replyTo?: number
  // state failed, reason: a command the operator never got.
  state?: string
  reason?: string
}

export const server = (view: LooseIssues = looseIssues): Server => ({ view, needsYou: 0, viewStatus: 200, open: { status: 200, json: { issues: looseOpenIssues } }, openReads: 0, replies: [], posts: [], problems: [], pilotPosts: [], pilotStatus: 200, pilotChat: [], thread421: looseThread421() })

// fakeEvents scripts the event stream; __change sends a change event (sync).
export const fakeEvents = (page: Page) =>
  page.addInitScript(() => {
    const w = window as unknown as { __change: (kind?: string) => void; EventSource: unknown }
    class FakeEventSource extends EventTarget {
      readyState = 0
      constructor() {
        super()
        w.__change = (kind = 'task') => this.dispatchEvent(new MessageEvent('change', { data: JSON.stringify({ kind }) }))
        setTimeout(() => {
          this.readyState = 1
          this.dispatchEvent(new Event('open'))
        }, 50)
      }
      close() {
        this.readyState = 2
      }
    }
    w.EventSource = FakeEventSource
  })

// serve answers the page's requests from s, at width.
export async function serve(page: Page, baseURL: string | undefined, s: Server, width = 1280) {
  const origin = new URL(baseURL ?? '').origin
  await page.setViewportSize({ width, height: 900 })
  await page.clock.install({ time: now })
  page.on('pageerror', (err) => s.problems.push(err.message))
  await fakeEvents(page)
  await page.route((url) => url.protocol !== 'data:' && url.protocol !== 'blob:' && url.origin !== origin, (r) => r.abort('blockedbyclient'))
  await page.route('**/api/v1/**', async (r) => {
    const req = r.request()
    const url = new URL(req.url())
    const p = url.pathname.slice('/api/v1'.length)
    if (req.method() === 'POST' && p.endsWith('/warm')) return r.fulfill({ status: 204 })
    if (p === pilotChatPath && req.method() === 'POST') {
      const post = req.postDataJSON() as { body: string; kind?: string }
      s.pilotPosts.push(post)
      if (s.pilotStatus !== 200) return r.fulfill({ status: s.pilotStatus, json: { error: 'not posted' } })
      const id = 800 + s.pilotPosts.length
      s.pilotChat.push({ id, role: 'user', kind: post.kind ?? 'message', body: post.body, at: new Date(now).toISOString() })
      return r.fulfill({ status: 200, json: { id } })
    }
    if (p === chatPath && req.method() === 'POST') {
      s.posts.push((req.postDataJSON() as { body: string }).body)
      return r.fulfill({ status: 200, json: { id: 700 + s.posts.length } })
    }
    if (p === pilotChatPath) {
      const before = Number(url.searchParams.get('before') || Infinity)
      const limit = Number(url.searchParams.get('limit') || 50)
      const messages = s.pilotChat.filter((m) => m.id < before).reverse().slice(0, limit)
      return r.fulfill({ status: 200, json: { messages } })
    }
    if (p === chatPath) {
      const messages = s.replies.flatMap((body, i) => (body ? [{ id: 1701 + i, replyTo: 701 + i, body, author: 'operator' }] : []))
      return r.fulfill({ status: 200, json: { messages } })
    }
    if (req.method() !== 'GET') {
      s.problems.push(`${req.method()} ${url.pathname}`)
      return r.fulfill({ status: 404, json: { error: 'no fixture' } })
    }
    if (p === `${projectPath}/loose-issues/open`) {
      s.openReads++
      return r.fulfill(s.open)
    }
    if (p === `${projectPath}/loose-issues` && s.viewStatus !== 200) return r.fulfill({ status: s.viewStatus, json: { error: 'the cluster does not answer' } })
    let body: unknown
    if (p === projectPath) body = { ...shopDetail, looseIssues: true, looseNeedsYou: s.needsYou }
    else if (p === `${projectPath}/loose-issues`) body = s.view
    else if (p === `${projectPath}/loose-issues/problems/421`) body = s.thread421
    else if (p === '/inbox' && s.inbox) body = s.inbox
    else body = answer(p, url.searchParams)
    if (body === undefined) {
      s.problems.push(`GET ${url.pathname}`)
      return r.fulfill({ status: 404, json: { error: 'no fixture' } })
    }
    return r.fulfill({ status: 200, json: body })
  })
}

// open opens the tab in a view (Queue without one) at a hash, and waits for
// the status line, which every view has.
export async function open(page: Page, baseURL: string | undefined, s: Server, at: { width?: number; view?: 'add' | 'done' | 'pilot'; hash?: string } = {}) {
  await serve(page, baseURL, s, at.width)
  await page.goto(`${projectPath}?tab=loose${at.view ? `&view=${at.view}` : ''}${at.hash ?? ''}`)
  await expect(page.locator('[data-loose-head]')).toBeVisible()
}

// showView clicks a view in the tab's switch.
export const showView = (page: Page, name: 'Queue' | 'Add issues' | 'Done' | 'Pilot') =>
  page.locator('[data-loose-view-switch]').getByRole('tab', { name: new RegExp(`^${name}`) }).click()
// row is the one element of an issue on the tab, whichever view and section it is in.
// A row of Done has the anchor in a cell, one of the queue on itself.
export const row = (page: Page, iid: number) => page.locator(`tr:has(#loose-${iid}), #loose-${iid}:not(tr *)`)
export const sync = (page: Page, kind = 'task') => page.evaluate((k) => (window as unknown as { __change: (kind: string) => void }).__change(k), kind)
// settled: the server has seen every request the page sent before.
export const settled = (page: Page) => page.evaluate(() => fetch('/api/v1/me').then((r) => r.text()))
export const toast = (page: Page, text: string) => page.locator('[data-slot="description"]', { hasText: text })

// fitViewport makes the viewport tall enough that no scroll container
// (the document or the tab's panel) overflows, a few rounds at most.
export async function fitViewport(page: Page, width: number) {
  for (let i = 0; i < 4; i++) {
    const extra = await page.evaluate(() =>
      Math.max(
        0,
        ...[document.documentElement, ...document.querySelectorAll('*')]
          .filter((e) => e === document.documentElement || /auto|scroll/.test(getComputedStyle(e).overflowY))
          .map((e) => e.scrollHeight - e.clientHeight),
      ),
    )
    if (extra <= 0) return
    const height = page.viewportSize()?.height ?? 900
    await page.setViewportSize({ width, height: height + extra + 120 })
  }
}

export const axe = async (page: Page) => {
  const { violations } = await new AxeBuilder({ page })
    .include('main')
    .withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa'])
    .disableRules(['color-contrast'])
    .analyze()
  return violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`)
}
