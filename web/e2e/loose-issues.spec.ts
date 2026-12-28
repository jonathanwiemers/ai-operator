// The project's Loose issues tab (LooseIssues.vue, R8 of "Loose issues"):
// ticking issues without a milestone and handing them to autopilot posts
// one take command to the Queue task, its answer shows as a toast and the
// queue shows them after the reload; the ⋯ menu posts drop, resume and
// merge; without the take permission no action shows and a note names who
// may act. Run with npm run e2e (built UI, Chromium).
import AxeBuilder from '@axe-core/playwright'
import { expect, test, type Page } from '@playwright/test'
import { answer, now } from './fixtures'
import { ago } from './fixtures/clock'
import { looseBoth, looseFinished, looseIssues, looseItems, looseOpenIssues, loosePilot, looseThread421 } from './fixtures/loose'
import { journeyAt } from './journey'
import { shopDetail } from './fixtures/stream'
import type { LooseIssues } from '../src/generated/views'

const projectPath = '/projects/team-a/shop'
const chatPath = `${projectPath}/tasks/shop-loose-issues/chat`
const pilotChatPath = `${projectPath}/tasks/shop-loose-pilot/chat`

// Server is what the fake API answers: the view, the Queue task's command
// posts and the operator's reply to each (by post index).
interface Server {
  view: LooseIssues
  // needsYou: the project's looseNeedsYou, the tab's badge.
  needsYou: number
  // viewStatus, open: a failing queue, and the answer of .../loose-issues/open.
  viewStatus: number
  open: { status: number; json: object }
  // openReads counts the reads of the open issues.
  openReads: number
  replies: string[]
  posts: string[]
  problems: string[]
  // pilotPosts: the posts to the queue's pilot (its composer and cards).
  pilotPosts: { body: string; kind?: string }[]
  // pilotChat: the pilot task's chat rows, oldest first.
  pilotChat: PilotRow[]
  // pilotChatReady: the pilot's chat answers only then.
  pilotChatReady?: Promise<void>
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
}

const server = (view: LooseIssues = looseIssues): Server => ({ view, needsYou: 0, viewStatus: 200, open: { status: 200, json: { issues: looseOpenIssues } }, openReads: 0, replies: [], posts: [], problems: [], pilotPosts: [], pilotChat: [], thread421: looseThread421() })

async function open(page: Page, baseURL: string | undefined, s: Server, width = 1280, hash = '') {
  const origin = new URL(baseURL ?? '').origin
  await page.setViewportSize({ width, height: 900 })
  await page.clock.install({ time: now })
  page.on('pageerror', (err) => s.problems.push(err.message))
  // A scripted event stream; __change sends a change event (a sync).
  await page.addInitScript(() => {
    const w = window as unknown as { __change: () => void; EventSource: unknown }
    class FakeEventSource extends EventTarget {
      readyState = 0
      constructor() {
        super()
        w.__change = () => this.dispatchEvent(new MessageEvent('change', { data: '{"kind":"task"}' }))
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
  await page.route((url) => url.protocol !== 'data:' && url.protocol !== 'blob:' && url.origin !== origin, (r) => r.abort('blockedbyclient'))
  await page.route('**/api/v1/**', async (r) => {
    const req = r.request()
    const url = new URL(req.url())
    const p = url.pathname.slice('/api/v1'.length)
    if (req.method() === 'POST' && p.endsWith('/warm')) return r.fulfill({ status: 204 })
    if (p === pilotChatPath && req.method() === 'POST') {
      const post = req.postDataJSON() as { body: string; kind?: string }
      s.pilotPosts.push(post)
      const id = 800 + s.pilotPosts.length
      s.pilotChat.push({ id, role: 'user', kind: post.kind ?? 'message', body: post.body, at: new Date(now).toISOString() })
      return r.fulfill({ status: 200, json: { id } })
    }
    if (p === chatPath && req.method() === 'POST') {
      s.posts.push((req.postDataJSON() as { body: string }).body)
      return r.fulfill({ status: 200, json: { id: 700 + s.posts.length } })
    }
    if (p === pilotChatPath) {
      await s.pilotChatReady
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
    else body = answer(p, url.searchParams)
    if (body === undefined) {
      s.problems.push(`GET ${url.pathname}`)
      return r.fulfill({ status: 404, json: { error: 'no fixture' } })
    }
    return r.fulfill({ status: 200, json: body })
  })
  await page.goto(`${projectPath}?tab=loose${hash}`)
  await expect(section(page, 'working')).toBeVisible()
}

const section = (page: Page, name: 'working' | 'next' | 'finished') => page.locator(`[data-loose-section="${name}"]`)
const sectionRows = (page: Page, name: 'working' | 'next' | 'finished') => section(page, name).locator('tbody tr')
const finishedToggle = (page: Page) => section(page, 'finished').getByRole('button', { name: /^Finished/ })
// row is the one element of an issue on the tab, whichever section it is in.
// The queue's rows have the anchor in a cell, the problems' cards on themselves.
const row = (page: Page, iid: number) => page.locator(`tr:has(#loose-${iid}), #loose-${iid}:not(tr *)`)
const menuOf = (page: Page, iid: number) => row(page, iid).getByRole('button', { name: `Actions for #${iid}` })
const openSection = (page: Page) => page.locator('[data-loose-open]')
const issuesTable = (page: Page) => page.locator('[data-loose-issues]')
const issueRows = (page: Page) => issuesTable(page).locator('tbody tr')
const showQueued = (page: Page) => page.getByRole('switch', { name: 'Show issues in the queue' })
const sync = (page: Page) => page.evaluate(() => (window as unknown as { __change: () => void }).__change())
// settled: the server has seen every request the page sent before.
const settled = (page: Page) => page.evaluate(() => fetch('/api/v1/me').then((r) => r.text()))
const toast = (page: Page, text: string) => page.locator('[data-slot="description"]', { hasText: text })
const takeButton = (page: Page) => page.getByRole('button', { name: /^Hand to autopilot/ })

for (const width of [375, 1280]) {
  test(`an owner hands #350 and #421 to autopilot and drops one@${width}`, journeyAt(width), async ({ page, baseURL }) => {
    const s = server()
    await open(page, baseURL, s, width)
    // The tab sits right after the Cockpit.
    const tabs = page.locator('main').getByRole('navigation', { name: 'View' }).getByRole('link')
    await expect(tabs).toHaveText(['Milestones', 'History', 'Cockpit', 'Loose issues', 'Decisions', 'Metrics'])

    await expect(takeButton(page)).toHaveText('Hand to autopilot (0)')
    await expect(takeButton(page)).toBeDisabled()
    // Issues in the queue are hidden; the switch shows them, not to be ticked.
    await expect(issueRows(page)).toHaveCount(3)
    await expect(page.locator('[data-loose-in-queue]')).toHaveCount(0)
    await showQueued(page).click()
    await expect(issueRows(page)).toHaveCount(looseOpenIssues.length)
    await expect(issuesTable(page).getByRole('checkbox', { name: 'Select #190' })).toBeDisabled()
    await expect(issuesTable(page).locator('[data-loose-in-queue="190"]')).toHaveText('in queue')
    await showQueued(page).click()
    // Ticked in this order: #350 first.
    await issuesTable(page).getByRole('checkbox', { name: 'Select #350' }).click()
    await issuesTable(page).getByRole('checkbox', { name: 'Select #421' }).click()
    await expect(takeButton(page)).toHaveText('Hand to autopilot (2)')
    await takeButton(page).click()
    await expect.poll(() => s.posts).toEqual(['{"cmd":"take","issues":[350,421]}'])
    await expect(takeButton(page)).toHaveText('Hand to autopilot (0)')

    // The operator takes both; the view reloads with them pending.
    s.replies[0] = 'Taken into the loose issues queue: #350, #421.'
    s.view = {
      ...looseIssues,
      items: [...looseItems, { iid: 350, title: 'Flaky helm-lint', webURL: '', state: 'Pending', section: 'next' }, { iid: 421, title: 'Runner timeout in the e2e job', webURL: '', state: 'Pending', section: 'next' }],
    }
    const reads = s.openReads
    await sync(page)
    await expect(toast(page, 'Taken into the loose issues queue: #350, #421.')).toBeVisible()
    await expect(sectionRows(page, 'next')).toHaveCount(3)
    await expect(section(page, 'next').locator('[data-loose-place]')).toHaveText(['1', '2', '3'])
    await expect(sectionRows(page, 'next').nth(1).locator('#loose-350')).toBeVisible()
    await expect(sectionRows(page, 'next').nth(2).locator('#loose-421')).toBeVisible()
    // Both leave the list, although GitLab's answer still has them.
    await expect(issueRows(page)).toHaveCount(1)
    await expect(issueRows(page)).toContainText('Runner timeout in the lint job')
    await expect.poll(() => s.openReads).toBeGreaterThan(reads)
    // At 375 px nothing scrolls sideways.
    expect(await openSection(page).evaluate((e) => [e, ...e.querySelectorAll('*')].filter((x) => (x === e || /auto|scroll/.test(getComputedStyle(x).overflowX)) && x.scrollWidth > x.clientWidth).length)).toBe(0)

    // Drop #190 from its ⋯ menu.
    await menuOf(page, 190).click()
    await expect(page.getByRole('menuitem')).toHaveText(['Drop'])
    await page.getByRole('menuitem', { name: 'Drop' }).click()
    await expect.poll(() => s.posts[1]).toBe('{"cmd":"drop","issue":190}')
    s.replies[1] = '#190 left the queue: dropped by @ada.'
    await sync(page)
    await expect(toast(page, '#190 left the queue: dropped by @ada.')).toBeVisible()

    if (width < 760) await fitViewport(page, width)
    // color-contrast is the Desk-wide #641 (e2e/known-a11y.ts lists it on
    // the project pages); this check is about the tables' names and roles.
    const { violations } = await new AxeBuilder({ page })
      .include('main')
      .withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa'])
      .disableRules(['color-contrast'])
      .analyze()
    expect(violations.map((v) => v.id)).toEqual([])
    expect(s.problems).toEqual([])
  })
}

// Acceptance scenario 4 of "the Loose issues tab shows what is worked on".
test('the head line says that held issues use every slot', async ({ page, baseURL }) => {
  const s = server({ ...looseIssues, queue: { phase: 'Running', maxParallel: 2, slotsUsed: 2, slotsHeld: 2, blockedBy: 'slots', blocked: 'Nothing starts until one is solved or dropped.' } })
  await open(page, baseURL, s, 375)
  await expect(page.locator('[data-loose-head]')).toHaveText('Running. 2 of 2 slots used, both by held issues. Nothing starts until one is solved or dropped.')
  expect(s.problems).toEqual([])
})

test('the ⋯ menu resumes a held issue and merges its head', async ({ page, baseURL }) => {
  const s = server()
  await open(page, baseURL, s)
  // Finished rows have no menu.
  await finishedToggle(page).click()
  await expect(row(page, 58)).toBeVisible()
  await expect(section(page, 'finished').getByRole('button', { name: /^Actions for/ })).toHaveCount(0)
  await menuOf(page, 46).click()
  await expect(page.getByRole('menuitem')).toHaveText(['Resume', 'Drop', 'Merge head'])
  await page.getByRole('menuitem', { name: 'Resume' }).click()
  await expect.poll(() => s.posts[0]).toBe('{"cmd":"resume","issue":46}')
  s.replies[0] = 'The hold on #46 is lifted.'
  await sync(page)
  await expect(toast(page, 'The hold on #46 is lifted.')).toBeVisible()
  await menuOf(page, 128).click()
  await expect(page.getByRole('menuitem')).toHaveText(['Drop', 'Merge head'])
  await page.getByRole('menuitem', { name: 'Merge head' }).click()
  await expect.poll(() => s.posts[1]).toBe('{"cmd":"merge","issue":128,"sha":"4f2a9c1e8b7d"}')
  expect(s.problems).toEqual([])
})

test('the search filters by IID, title, label or author', async ({ page, baseURL }) => {
  const s = server()
  await open(page, baseURL, s)
  const rows = issueRows(page)
  await showQueued(page).click()
  await expect(rows).toHaveCount(looseOpenIssues.length)
  const search = page.getByRole('textbox', { name: 'Search issues' })
  await search.fill('flaky')
  await expect(rows).toHaveCount(3)
  await search.fill('#350')
  await expect(rows).toHaveCount(1)
  await search.fill('ada')
  await expect(rows).toHaveCount(2)
  await search.fill('nothing like it')
  await expect(rows).toHaveCount(0)
  await expect(openSection(page)).toContainText('No issue matches the search.')
  expect(s.problems).toEqual([])
})

// Acceptance scenario 6 of "the Loose issues tab shows what is worked on".
for (const width of [375, 1280]) {
  test(`without GitLab the queue shows, and only the open issues report it@${width}`, async ({ page, baseURL }) => {
    const s = server()
    s.open = { status: 502, json: { error: 'GitLab did not return the issues' } }
    await open(page, baseURL, s, width)
    await expect(section(page, 'working')).toContainText('Webhook retries log twice')
    await expect(section(page, 'next')).toContainText('Typo in the install guide')
    await expect(openSection(page).getByRole('alert')).toContainText('GitLab did not return the issues')
    await expect(page.locator('main').getByRole('alert')).toHaveCount(1)
    await expect(page.getByRole('link', { name: 'Connect GitLab' })).toHaveCount(0)
    await expect(takeButton(page)).toHaveCount(0)

    s.open = { status: 409, json: { error: 'connect your GitLab account first', login: '/gitlab/login' } }
    await page.reload()
    await expect(openSection(page).getByRole('alert')).toContainText('connect your GitLab account first')
    await expect(openSection(page).getByRole('link', { name: 'Connect GitLab' })).toHaveAttribute('href', `/gitlab/login?return=${encodeURIComponent(`${projectPath}?tab=loose`)}`)
    await expect(row(page, 128)).toBeVisible()
    if (width < 760) await fitViewport(page, width)
    expect(await axe(page)).toEqual([])
    expect(s.problems).toEqual([])
  })
}

test('a login path of another site gives no Connect GitLab', async ({ page, baseURL }) => {
  const s = server()
  s.open = { status: 409, json: { error: 'connect your GitLab account first', login: '//evil.example/login' } }
  await open(page, baseURL, s)
  await expect(openSection(page).getByRole('alert')).toBeVisible()
  await expect(page.getByRole('link', { name: 'Connect GitLab' })).toHaveCount(0)
})

test('the open issues show 20 at a time, Select all ticks those, and task events do not reload them', async ({ page, baseURL }) => {
  const s = server()
  const issues = Array.from({ length: 25 }, (_, i) => ({ ...looseOpenIssues[0]!, iid: 1025 - i, title: `Issue ${i + 1}` }))
  s.open.json = { issues }
  await open(page, baseURL, s)
  await expect(issueRows(page)).toHaveCount(20)
  const all = openSection(page).getByRole('checkbox', { name: 'Select all' })
  await all.click()
  await expect(takeButton(page)).toHaveText('Hand to autopilot (20)')
  await openSection(page).getByRole('button', { name: 'Show older' }).click()
  await expect(issueRows(page)).toHaveCount(25)
  await expect(all).toHaveAttribute('aria-checked', 'mixed')
  // The search covers every loaded issue and keeps the ticks.
  await page.getByRole('textbox', { name: 'Search issues' }).fill('#1001')
  await expect(issueRows(page)).toHaveCount(1)
  await expect(takeButton(page)).toHaveText('Hand to autopilot (20)')

  // A task event reloads the queue only; a failed reload keeps its rows.
  await page.clock.runFor(1000)
  await settled(page)
  const reads = s.openReads
  s.viewStatus = 500
  await sync(page)
  await expect(page.locator('main').getByRole('alert')).toHaveText('the cluster does not answer')
  await expect(row(page, 128)).toBeVisible()
  await settled(page)
  expect(s.openReads).toBe(reads)
  expect(s.problems).toEqual([])
})

test('without the take permission no action shows and a note names who may act', async ({ page, baseURL }) => {
  const s = server({ ...looseIssues, take: false, ownerSubjects: [] })
  await open(page, baseURL, s)
  await expect(page.locator('[data-loose-owners]')).toHaveText(
    "Only the queue's owners may take, drop, resume or merge issues here. Who may act: nobody: the queue has no ownerSubjects.",
  )
  await expect(takeButton(page)).toHaveCount(0)
  await expect(page.getByRole('checkbox')).toHaveCount(0)
  await expect(page.getByRole('button', { name: /^Actions for/ })).toHaveCount(0)
  expect(s.problems).toEqual([])
})

// R6 of "a pilot for the queue": #421's hold is a problem card on top,
// with its facts and question, the pilot's proposal, the head line and
// the composer to the queue's pilot.
const problemCard = (page: Page, iid: number) => page.locator(`[data-loose-problem="${iid}"]`)

// fitViewport makes the viewport tall enough that no scroll container
// (the document or the tab's panel) overflows, a few rounds at most.
async function fitViewport(page: Page, width: number) {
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

for (const width of [375, 1280]) {
  test(`the queue's pilot: #421's card, the round and a message to the pilot@${width}`, journeyAt(width), async ({ page, baseURL }) => {
    const s = server(loosePilot)
    await open(page, baseURL, s, width)
    await expect(page.locator('[data-loose-head]')).toHaveText(/^Running\. 4 of 4 slots used, 2 by held issues\. The next issue starts when .+ dropped\. Round 2 · started .+ · 1 of 5 issues · \$0\.85$/)
    const card = problemCard(page, 421)
    await expect(card).toHaveAttribute('id', 'loose-421')
    await expect(card).toContainText('Runner timeout in the e2e job')
    await expect(card.locator('[data-loose-cause]')).toHaveText('The job e2e of #421 runs into its 10 minute limit.')
    await expect(card.locator('[data-fact="pipeline"]')).toContainText('pipeline #7712 failed')
    // Without a card of the queue's own, the top of the tab is its anchor.
    await expect(page.locator('[data-loose-needs]')).toHaveAttribute('id', 'loose-0')
    // On a phone the card's links are at least 24 px high and wide (target-size).
    if (width < 760) {
      const links = await card.locator('[data-problem-facts] a, a[href$="/issues/421"]').all()
      expect(links.length).toBeGreaterThan(3)
      for (const link of links) {
        const box = await link.boundingBox()
        expect(Math.min(box?.width ?? 0, box?.height ?? 0)).toBeGreaterThanOrEqual(24)
      }
    }
    await expect(card.locator('#prompt-Q9')).toContainText('Retry the')
    await expect(page.locator('#loose-P3')).toContainText('Rebase !905 onto main')

    // A message goes to the queue pilot's chat and shows under the
    // composer, with the typing indicator until the pilot's reply.
    const chat = page.locator('[data-loose-pilot-chat]')
    const log = chat.getByRole('log', { name: "Conversation with the queue's pilot" })
    const text = page.getByPlaceholder("Message the queue's pilot…")
    await text.fill('Why is #421 held?')
    await chat.getByRole('button', { name: 'Send' }).click()
    await expect.poll(() => s.pilotPosts.map((p) => [p.kind, p.body])).toEqual([['message', 'Why is #421 held?']])
    await expect(text).toHaveValue('')
    await expect(log).toContainText('Why is #421 held?')
    await expect(chat.locator('[data-chat-typing]')).toBeVisible()
    s.pilotChat.push({ id: 900, role: 'agent', kind: 'message', body: '#421 is held: CI stays red after 3 fix rounds.', replyTo: 801, at: new Date(now).toISOString() })
    await page.clock.runFor(5000)
    await expect(chat.locator('[data-chat-typing]')).toHaveCount(0)
    await expect(log.locator('[data-entry-key]').first()).toContainText('#421 is held: CI stays red after 3 fix rounds.')
    await expect(chat).not.toContainText('task page')

    // Accept sends the proposal command to the pilot; it shows as one line.
    await page.locator('#loose-P3').getByRole('button', { name: 'Accept' }).click()
    await expect.poll(() => s.pilotPosts[1]).toMatchObject({ kind: 'command', body: '{"cmd":"accept","proposal":3}' })
    const accepted = log.locator('[data-entry-key="chat:802"]')
    await expect(accepted).toContainText('You accepted P3')
    await expect(accepted).not.toContainText('"cmd"')

    // On a phone the fixed bottom bar covers what scrolled under it, which
    // axe's target-size counts as obscured (as in project-cockpit.spec.ts).
    // The tab scrolls in its panel, not the document: the viewport grows
    // until no scroll container overflows, so nothing lies under the bar.
    if (width < 760) await fitViewport(page, width)
    const { violations } = await new AxeBuilder({ page })
      .include('main')
      .withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa'])
      .disableRules(['color-contrast'])
      .analyze()
    expect(violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`)).toEqual([])
    expect(s.problems).toEqual([])
  })
}

test("an Inbox entry of #421's hold opens the tab with its card in view", journeyAt(1280), async ({ page, baseURL }) => {
  const s = server(loosePilot)
  // The route inboxRoute gives a queue problem of #421 (inboxRoute.test.mjs).
  await open(page, baseURL, s, 1280, '#loose-421')
  await expect(problemCard(page, 421)).toBeInViewport()
  expect(s.problems).toEqual([])
})

const handling = (page: Page) => page.locator('[data-loose-handling]')
const axe = async (page: Page) => {
  const { violations } = await new AxeBuilder({ page })
    .include('main')
    .withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa'])
    .disableRules(['color-contrast'])
    .analyze()
  return violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`)
}

// Acceptance scenarios 1 and 5 of "the Loose issues tab shows what is worked on".
for (const width of [375, 1280]) {
  test(`each issue is in one section, a running one with its step, one that waits for CI with its pipeline@${width}`, journeyAt(width), async ({ page, baseURL }) => {
    const s = server(loosePilot)
    await open(page, baseURL, s, width)
    // Without the title of an empty conversation (UEmpty), an h2 as well.
    await expect(page.locator('[data-loose-work]').locator('..').locator('h2:not([data-slot])')).toHaveText([
      'Needs you (2)',
      'The operator is on it (1)',
      "Conversation with the queue's pilot",
      'Working now',
      'Up next',
      'Finished (2)',
      'Issues without a milestone',
    ])
    await finishedToggle(page).click()
    for (const it of s.view.items) await expect(row(page, it.iid)).toHaveCount(1)
    await expect(sectionRows(page, 'working')).toHaveCount(2)
    await expect(row(page, 128).locator('[data-loose-doing]')).toHaveText('Implementing')
    await expect(row(page, 128).locator('time')).toHaveText('4 minutes ago')
    await expect(row(page, 128).getByRole('link', { name: 'Live run of #128' })).toHaveAttribute('href', `${projectPath}/tasks/shop-128-implement?tab=live`)
    await expect(row(page, 131).locator('[data-loose-doing]')).toHaveText('Waits for CI')
    await expect(row(page, 131).getByRole('link', { name: 'Pipeline of #131: Running' })).toHaveAttribute('href', /pipelines\/7720$/)
    await expect(row(page, 131).getByRole('link', { name: /^Live run/ })).toHaveCount(0)
    await expect(sectionRows(page, 'next')).toHaveCount(1)
    await expect(row(page, 190)).toContainText('@ada')
    // Merged in the short done form: #58 merged 95 minutes ago.
    await expect(row(page, 58).locator('[data-loose-result]')).toHaveText('Merged 1h ago')
    await expect(row(page, 677).locator('[data-loose-result]')).toHaveText('Left 3h ago: dropped by @ada')

    if (width < 760) {
      const wide = await page.locator('[data-loose-work]').evaluate((e) =>
        [document.documentElement, e, ...e.querySelectorAll('*')].filter((x) => (x === e || x === document.documentElement || /auto|scroll/.test(getComputedStyle(x).overflowX)) && x.scrollWidth > x.clientWidth).length)
      expect(wide).toBe(0)
      await fitViewport(page, width)
    }
    expect(await axe(page)).toEqual([])
    expect(s.problems).toEqual([])
  })
}

test('Finished shows 20 at a time, and a live update keeps it open and the page in place', async ({ page, baseURL }) => {
  const s = server({ ...looseIssues, items: [...looseItems, ...looseFinished] })
  await open(page, baseURL, s)
  await expect(finishedToggle(page)).toHaveText('Finished (25)')
  await expect(finishedToggle(page)).toHaveAttribute('aria-expanded', 'false')
  await expect(sectionRows(page, 'finished')).toHaveCount(0)
  await finishedToggle(page).click()
  await expect(sectionRows(page, 'finished')).toHaveCount(20)
  await expect(sectionRows(page, 'finished').first().locator('#loose-58')).toBeVisible()
  await section(page, 'finished').getByRole('button', { name: 'Show older' }).click()
  await expect(sectionRows(page, 'finished')).toHaveCount(25)

  await row(page, 610).scrollIntoViewIfNeeded()
  await expect(row(page, 610)).toBeInViewport()
  const top = async () => Math.round((await row(page, 610).boundingBox())!.y)
  const before = await top()
  s.view = { ...s.view, items: s.view.items.map((it) => (it.iid === 128 ? { ...it, doing: { ...it.doing, step: '5 fix round 1' } } : it)) }
  await sync(page)
  await expect(row(page, 128).locator('[data-loose-doing]')).toHaveText('Fixing review findings')
  await expect(finishedToggle(page)).toHaveAttribute('aria-expanded', 'true')
  await expect(sectionRows(page, 'finished')).toHaveCount(25)
  expect(Math.abs((await top()) - before)).toBeLessThanOrEqual(1)
  expect(s.problems).toEqual([])
})

for (const width of [375, 1280]) {
  test(`a link leads to a pending issue, and to a finished one past the first 20@${width}`, async ({ page, baseURL }) => {
    const s = server({ ...looseIssues, items: [...looseItems, ...looseFinished] })
    await open(page, baseURL, s, width, '#loose-190')
    await expect(row(page, 190)).toBeInViewport()
    await expect(finishedToggle(page)).toHaveAttribute('aria-expanded', 'false')
    await page.goto(`${projectPath}?tab=loose#loose-622`)
    await page.reload()
    await expect(row(page, 622)).toBeInViewport()
    await expect(sectionRows(page, 'finished')).toHaveCount(25)
    expect(s.problems).toEqual([])
  })
}

// The rows are below the conversation, which loads by itself.
const slowChat = (s: Server) => {
  for (let i = 1; i <= 15; i++) s.pilotChat.push({ id: i, role: 'agent', kind: 'message', body: `Message ${i}`, at: new Date(now.getTime() - (16 - i) * 60_000).toISOString() })
  let answer = () => {}
  s.pilotChatReady = new Promise((r) => (answer = r))
  return () => answer()
}
const chatEntries = (page: Page) => page.locator('[data-loose-pilot-chat] [data-entry-key]')

for (const width of [375, 1280]) {
  for (const iid of [190, 622]) {
    test(`a link to #${iid} keeps its row in view when the conversation loads later@${width}`, async ({ page, baseURL }) => {
      const s = server({ ...loosePilot, items: [...loosePilot.items, ...looseFinished] })
      const answerChat = slowChat(s)
      await open(page, baseURL, s, width, `#loose-${iid}`)
      await expect(row(page, iid)).toBeInViewport()
      await expect(chatEntries(page)).toHaveCount(0)
      answerChat()
      await expect(chatEntries(page)).toHaveCount(15)
      await expect(row(page, iid)).toBeInViewport()
      expect(s.problems).toEqual([])
    })
  }
}

test('a conversation that loads later does not pull back a reader who scrolled away', async ({ page, baseURL }) => {
  const s = server(loosePilot)
  const answerChat = slowChat(s)
  await open(page, baseURL, s, 1280, '#loose-190')
  await expect(row(page, 190)).toBeInViewport()
  await page.mouse.move(640, 450)
  await page.mouse.wheel(0, -20000)
  await expect(problemCard(page, 421)).toBeInViewport()
  answerChat()
  await expect(chatEntries(page)).toHaveCount(15)
  await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))))
  await expect(row(page, 190)).not.toBeInViewport()
  await expect(problemCard(page, 421)).toBeInViewport()
  expect(s.problems).toEqual([])
})

for (const width of [375, 1280]) {
  test(`both groups: what is handed over needs you, the rest is a list with a timed question to answer@${width}`, journeyAt(width), async ({ page, baseURL }) => {
    const s = server(looseBoth)
    await open(page, baseURL, s, width)
    await expect(page.getByRole('heading', { name: 'Needs you (2)' })).toBeVisible()
    await expect(page.locator('[data-loose-problem]')).toHaveCount(1)
    const card = problemCard(page, 421)
    await expect(card).toContainText('The new image takes 6 minutes to pull on every run.')
    await expect(card.locator('[data-confidence]')).toHaveText('This is the likely cause. It is not certain.')
    await expect(card.locator('[data-tried]')).toContainText('Retried the job e2e of #421')
    await expect(card).toContainText('You are asked because the pilot has no tries left.')
    const option = card.getByRole('button', { name: 'Retry the job' })
    await expect(option).toBeVisible()
    if (width < 760) expect((await option.boundingBox())!.height).toBeGreaterThanOrEqual(44)

    await expect(handling(page).getByRole('heading')).toHaveText('The operator is on it (2)')
    const rows = handling(page).locator('[data-loose-row]')
    await expect(rows.nth(0)).toContainText('Is the install guide the right place for #190?')
    await expect(rows.nth(0).locator('[data-handling-countdown]')).toHaveText(/^The operator answers in 1\s?h/)
    await expect(rows.nth(1)).toContainText('The job unit of #46 fails.')
    await expect(rows.nth(1)).toContainText('The pilot looks into it')
    await expect(rows.nth(1).getByRole('button', { name: /^(Answer now|Show the question)/ })).toHaveCount(0)

    await rows.nth(0).getByRole('button', { name: /^Answer now/ }).click()
    if (width < 760) await fitViewport(page, width)
    expect(await axe(page)).toEqual([])
    await rows.nth(0).getByRole('button', { name: 'Yes, keep it there' }).click()
    await expect.poll(() => s.pilotPosts.map((p) => JSON.parse(p.body))).toEqual([{ cmd: 'answer', prompt: 'Q10', option: 'A' }])
    expect(s.problems).toEqual([])
  })
}

// Acceptance scenarios 2, 3 and 9 of "the Loose issues tab shows what is worked
// on": #46 is on its second try, then handed over while its row is open.
for (const width of [375, 1280]) {
  test(`a problem in work shows its try, then needs you once it is handed over@${width}`, journeyAt(width), async ({ page, baseURL }) => {
    const row46 = { ...looseIssues.reports[0]!, try: { used: 2, max: 3, action: 'rebase', at: ago(4), running: true }, next: 'The operator checks whether this try helped.', handOverAt: ago(-80) }
    const s = server({ ...looseIssues, reports: [row46] })
    await open(page, baseURL, s, width, '#loose-46')
    const badge = page.locator('main').getByRole('navigation', { name: 'View' }).getByRole('link', { name: /^Loose issues/ }).locator('[data-slot="linkTrailingBadge"]')
    const row = handling(page).locator('[data-loose-row="46"]')
    await expect(row).toBeInViewport()
    await expect(row.locator('[data-loose-try]')).toHaveText('try 2 of 3: rebase, running for 4 min')
    await expect(row).toContainText('The operator checks whether this try helped.')
    await expect(row.locator('[data-loose-hand-over]')).toHaveText('Handed over to you in 1 h 20 min if nothing moves')
    await expect(page.locator('[data-loose-nothing]')).toHaveText('Nothing needs you.')
    await expect(badge).toHaveCount(0)

    // An opened row stays open on a live update.
    await row.getByRole('button', { name: /^Details/ }).click()
    await expect(row.locator('[data-loose-details]')).toBeVisible()
    s.view = { ...s.view, reports: [{ ...row46, try: { ...row46.try, running: false } }] }
    await sync(page)
    await expect(row.locator('[data-loose-try]')).toHaveText('try 2 of 3: rebase, 4 min ago')
    await expect(row.locator('[data-loose-details]')).toBeVisible()
    await expect(row.getByRole('button', { name: 'History of #46' })).toBeVisible()

    const over = { ...loosePilot.reports[1]!.report!, summary: { ...loosePilot.reports[1]!.report!.summary!, fixes: [{ text: 'Resume #46', command: '/agent resume #46' }] } }
    s.needsYou = 1
    s.view = {
      ...s.view,
      items: s.view.items.map((it) => (it.iid === 46 ? { ...it, section: 'needsYou' as const } : it)),
      reports: [{ ...looseIssues.reports[0]!, section: 'needsYou', report: over }],
    }
    await sync(page)
    const card = problemCard(page, 46)
    await expect(card).toContainText('The new image takes 6 minutes to pull on every run.')
    await expect(page.getByRole('heading', { name: 'Needs you (1)' })).toBeVisible()
    await expect(handling(page)).toHaveCount(0)
    await expect(badge).toHaveText('1')
    // The link from before the hand-over leads to the card now.
    await page.reload()
    await expect(card).toBeInViewport()

    // One tap on a fix, and nothing is wider than the page.
    const fix = card.getByRole('button', { name: 'Resume #46' })
    if (width < 760) {
      expect((await fix.boundingBox())!.height).toBeGreaterThanOrEqual(44)
      const wide = await page.locator('main').evaluate((e) => [document.documentElement, e, ...e.querySelectorAll('[data-loose-needs], [data-loose-needs] *')]
        .filter((x) => x.getBoundingClientRect().right > document.documentElement.clientWidth + 1 || x === document.documentElement && x.scrollWidth > x.clientWidth).length)
      expect(wide).toBe(0)
    }
    await fix.click()
    await expect.poll(() => s.posts).toEqual(['{"cmd":"resume","issue":46}'])
    if (width < 760) await fitViewport(page, width)
    expect(await axe(page)).toEqual([])
    expect(s.problems).toEqual([])
  })
}

test('links lead to a row of the second group, past the first 20, and open a linked question', async ({ page, baseURL }) => {
  const more = Array.from({ length: 24 }, (_, i) => ({ ...looseBoth.reports[0]!, issueIID: 500 + i }))
  const s = server({ ...looseBoth, reports: [...more, ...looseBoth.reports].map((r) => (r.issueIID === 46 ? { ...r, openedAt: '2020-01-01T00:00:00Z' } : r)) })
  await open(page, baseURL, s, 1280)
  await expect(handling(page).locator('[data-loose-row]')).toHaveCount(20)
  await handling(page).getByRole('button', { name: 'Show older' }).click()
  await expect(handling(page).locator('[data-loose-row]')).toHaveCount(26)
  await page.goto(`${projectPath}?tab=loose#loose-46`)
  await page.reload()
  await expect(page.locator('#loose-46')).toBeInViewport()
  await page.goto(`${projectPath}?tab=loose#prompt-Q10`)
  await page.reload()
  await expect(page.locator('#prompt-Q10')).toBeInViewport()
  expect(s.problems).toEqual([])
})

test('a fix goes to the Queue task; only the second group leaves no Needs you', async ({ page, baseURL }) => {
  const s = server({ ...looseBoth, prompts: [], proposals: [] })
  await open(page, baseURL, s)
  const fixes = problemCard(page, 421).locator('[data-fixes]')
  await expect(fixes).toContainText('Raise the limit of the job in')
  await fixes.getByRole('button', { name: 'Resume #421' }).click()
  await expect.poll(() => s.posts.map((b) => JSON.parse(b))).toEqual([{ cmd: 'resume', issue: 421 }])
  s.view = { ...s.view, reports: [looseBoth.reports[0]!] }
  await sync(page)
  await expect(page.getByRole('heading', { name: /Needs you/ })).toHaveCount(0)
  await expect(page.locator('[data-loose-nothing]')).toHaveText('Nothing needs you.')
  await expect(handling(page).getByRole('heading')).toHaveText('The operator is on it (1)')
  expect(s.problems).toEqual([])
})

for (const take of [true, false]) {
  test(`a paused queue and a left problem show uncounted, ${take ? 'with Resume for an owner' : 'without a button for others'}`, async ({ page, baseURL }) => {
    const reports = loosePilot.reports.map((r) => (r.issueIID === 421 ? { ...r, prompts: [], report: { ...r.report!, leftByOwner: true } } : r))
    const queue = { ...loosePilot.queue!, phase: 'Paused' as const, pausedReason: 'Paused by @ada for the <b>release</b>.' }
    const s = server({ ...loosePilot, take, queue, reports, prompts: [], proposals: [] })
    await open(page, baseURL, s, 375)
    await expect(page.getByRole('heading', { name: /^Needs you/ })).toHaveText('Needs you')
    await expect(page.locator('[data-loose-problem]')).toHaveCount(2)
    const card = page.locator('[data-loose-problem]').first()
    await expect(card).toHaveAttribute('id', 'loose-0')
    await expect(card).toContainText('The queue is paused')
    // Untrusted: the reason has no element of its own.
    await expect(card.locator('[data-loose-cause] b')).toHaveCount(0)
    await expect(problemCard(page, 421)).toContainText('Left by an owner')
    const resume = card.getByRole('button', { name: 'Resume the queue' })
    if (take) {
      expect((await resume.boundingBox())!.height).toBeGreaterThanOrEqual(44)
      await resume.click()
      await expect.poll(() => s.posts).toEqual(['{"cmd":"resume"}'])
    } else {
      await expect(card.getByRole('button')).toHaveCount(0)
      await expect(page.locator('[data-loose-owners]')).toContainText('Who may act: ada@example.com.')
    }
    expect(s.problems).toEqual([])
  })
}

test('the card and the row of a held issue have its ⋯ menu', async ({ page, baseURL }) => {
  const s = server(looseBoth)
  await open(page, baseURL, s)
  await problemCard(page, 421).getByRole('button', { name: 'Actions for #421' }).click()
  await expect(page.getByRole('menuitem')).toHaveText(['Resume', 'Drop', 'Merge head'])
  await page.getByRole('menuitem', { name: 'Drop' }).click()
  await expect.poll(() => s.posts).toEqual(['{"cmd":"drop","issue":421}'])
  await expect(handling(page).getByRole('button', { name: 'Actions for #46' })).toBeVisible()
  expect(s.problems).toEqual([])
})

test('without the right to answer both groups keep their text and have no buttons to act', async ({ page, baseURL }) => {
  const prompts = looseBoth.prompts.map((p) => ({ ...p, canAnswer: false }))
  const s = server({ ...looseBoth, take: false, prompts: prompts.slice(1), proposals: [] })
  await open(page, baseURL, s)
  const card = problemCard(page, 421)
  await expect(card.locator('[data-fixes]')).toContainText('/agent resume #421')
  await expect(card.locator('[data-fixes]').getByRole('button')).toHaveCount(0)
  await expect(page.getByRole('button', { name: /^Actions for/ })).toHaveCount(0)
  const row = handling(page).locator('[data-loose-row="Q10"]')
  await row.getByRole('button', { name: /^Show the question/ }).click()
  await expect(row.locator('#prompt-Q10')).toContainText('Yes, keep it there')
  await expect(row.locator('[data-prompt-option]')).toHaveCount(0)
  expect(s.problems).toEqual([])
})

test('the conversation shows the newest 20 messages and Show older the rest', async ({ page, baseURL }) => {
  const s = server(loosePilot)
  for (let i = 1; i <= 25; i++) s.pilotChat.push({ id: i, role: 'user', kind: 'message', body: `Message ${i}`, at: new Date(now.getTime() - (26 - i) * 60_000).toISOString() })
  await open(page, baseURL, s)
  const entries = page.locator('[data-loose-pilot-chat] [data-entry-key]')
  await expect(entries).toHaveCount(20)
  await expect(entries.first()).toContainText('Message 25')
  await page.locator('[data-loose-pilot-chat]').getByRole('button', { name: 'Show older' }).click()
  await expect(entries).toHaveCount(25)
  await expect(entries.last()).toContainText('Message 1')
  expect(s.problems).toEqual([])
})

test('without the take permission the pilot has no composer and no Accept', async ({ page, baseURL }) => {
  const s = server({ ...loosePilot, take: false })
  s.pilotChat.push({ id: 1, role: 'user', kind: 'message', body: 'Why is #421 held?', at: new Date(now).toISOString() })
  await open(page, baseURL, s)
  await expect(problemCard(page, 421)).toBeVisible()
  await expect(page.locator('[data-loose-pilot-chat]').getByRole('log')).toContainText('Why is #421 held?')
  await expect(page.locator('[data-loose-pilot-chat]').getByRole('textbox')).toHaveCount(0)
  await expect(page.locator('[data-loose-pilot-hint]')).toHaveText("Read-only: only the queue's owners can message the pilot.")
  await expect(page.getByPlaceholder("Message the queue's pilot…")).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Accept' })).toHaveCount(0)
  expect(s.problems).toEqual([])
})

// R6 of "see your conversation with the queue's pilot": History on #421's
// card opens its thread in the card: the hold, the pilot's act and the
// "problem: #421" exchange, newest first, without the card's question. An
// owner's message goes to the queue's pilot prefixed; others read only.
test("History on #421's card shows its hold and the pilot's reply, and writes to the pilot", journeyAt(1280), async ({ page, baseURL }) => {
  const s = server(loosePilot)
  await open(page, baseURL, s)
  const card = problemCard(page, 421)
  const toggle = card.getByRole('button', { name: 'History of #421' })
  await expect(toggle).toHaveAttribute('aria-expanded', 'false')
  await expect(card.getByRole('log', { name: 'History of #421' })).toHaveCount(0)
  await toggle.click()
  await expect(toggle).toHaveAttribute('aria-expanded', 'true')
  const log = card.getByRole('log', { name: 'History of #421' })
  const entries = log.locator('[data-entry-key]')
  await expect(entries.first()).toContainText('The e2e job times out on the runner; a retry is worth it.')
  await expect(log.locator('[data-entry-key="hold.set:1"]')).toBeVisible()
  await expect(log).toContainText('why is it held?')
  await expect(log).not.toContainText('Retry the')
  await expect(card.locator('#prompt-Q9')).toHaveCount(1)

  const history = card.locator('[data-loose-history="421"]')
  const box = history.getByPlaceholder('Write to the pilot about this issue…')
  await box.fill('Retry it once more?')
  await box.press('Enter')
  await expect.poll(() => s.pilotPosts.map((p) => [p.kind, p.body])).toEqual([['message', 'problem: #421\n\nRetry it once more?']])
  await expect(log).toContainText('Retry it once more?')

  const { violations } = await new AxeBuilder({ page })
    .include('main')
    .withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa'])
    .disableRules(['color-contrast'])
    .analyze()
  expect(violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`)).toEqual([])
  await toggle.click()
  await expect(toggle).toHaveAttribute('aria-expanded', 'false')
  await expect(log).toHaveCount(0)
  expect(s.problems).toEqual([])
})

test("a non-owner reads #421's History without a text box; without history it says so", async ({ page, baseURL }) => {
  const s = server({ ...loosePilot, take: false })
  s.thread421 = looseThread421(false, false)
  await open(page, baseURL, s)
  const card = problemCard(page, 421)
  await card.getByRole('button', { name: 'History of #421' }).click()
  await expect(card.locator('[data-history-off]')).toHaveText('History is not available: the history database is not set up.')
  await expect(card.locator('[data-loose-history="421"]').getByRole('textbox')).toHaveCount(0)
  expect(s.problems).toEqual([])
})
