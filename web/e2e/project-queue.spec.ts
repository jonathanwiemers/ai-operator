// The project queue's drag handle, row menu and confirmation (ProjectQueue.vue,
// #662): a move sends the `move` command to the milestone's spec task, the row
// stays pending until the queue reports the order, goes back on a refusal, and
// a move above the running milestone asks first. The queue is the top row group
// of the project's In progress table; the open milestones without a queue
// place follow it, with no number, handle or actions, and take no drop.
// Run with npm run e2e (built UI, Chromium).
import AxeBuilder from '@axe-core/playwright'
import { expect, test, type Page } from '@playwright/test'
import { journeyAt } from './journey'
import { answer, now } from './fixtures'
import { cost } from './fixtures/clock'
import { projects } from './fixtures/rail'
import { shopDetail } from './fixtures/stream'
import type { MilestoneRow, QueueEntry } from '../src/generated/views'

const projectPath = '/projects/team-a/shop'
// other: a second project, for a switch from shop's Milestones tab.
const other = projects[1]!
const otherPath = `/projects/${other.namespace}/${other.name}`
const chatRE = /^\/projects\/team-a\/shop\/tasks\/(shop-m\d+-spec)\/chat$/

const entry = (iid: number, state: QueueEntry['state']): QueueEntry => ({
  ...cost('0.00', 0),
  iid,
  title: `Milestone ${iid}`,
  task: `shop-m${iid}-spec`,
  state,
  done: 0,
  total: 3,
})

// openRow is entry iid's open milestone row: 1 of 3 merged, $4.20, lines.
const openRow = (iid: number, state: MilestoneRow['state'] = 'waiting'): MilestoneRow => ({
  ...cost('4.20', 12_000),
  namespace: 'team-a',
  project: 'shop',
  iid,
  title: `Milestone ${iid}`,
  webURL: '',
  state,
  progress: { merged: 1, total: 3, open: 2 },
  followUpsOpen: 0,
  mergedLines: {
    lines: { production: { added: 120, deleted: 30 }, tests: { added: 0, deleted: 0 }, docs: { added: 0, deleted: 0 }, generated: { added: 0, deleted: 0 } },
    merged: 1,
    measured: 1,
  },
  needsYou: false,
  stored: false,
})

// Server is what the fake API answers: the queue, the spec tasks' command
// posts and the operator's reply to them.
interface Server {
  queue: QueueEntry[]
  // open: the open milestones; without it the shared fixtures answer.
  open?: MilestoneRow[]
  // done: the done milestones, newest first; the fake API honours limit and
  // project. hold, when set, delays the done answer for a project.
  done?: MilestoneRow[]
  hold?: (project: string) => Promise<void> | undefined
  commands: boolean
  reply: string
  posts: { task: string; body: string }[]
  problems: string[]
}

async function open(page: Page, baseURL: string | undefined, server: Server, width = 1280) {
  const origin = new URL(baseURL ?? '').origin
  await page.setViewportSize({ width, height: 800 })
  // No row animation: the drag sees the rows where they end up.
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await page.clock.install({ time: now })
  page.on('pageerror', (err) => server.problems.push(err.message))
  // A scripted event stream; __change sends a change event (a sync) of a
  // kind, task by default.
  await page.addInitScript(() => {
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
  await page.route((url) => url.protocol !== 'data:' && url.protocol !== 'blob:' && url.origin !== origin, (r) => r.abort('blockedbyclient'))
  await page.route('**/api/v1/**', async (r) => {
    const req = r.request()
    const url = new URL(req.url())
    const p = url.pathname.slice('/api/v1'.length)
    if (req.method() === 'POST' && p.endsWith('/warm')) return r.fulfill({ status: 204 })
    const chat = chatRE.exec(p)
    if (chat && req.method() === 'POST') {
      server.posts.push({ task: chat[1]!, body: (req.postDataJSON() as { body: string }).body })
      return r.fulfill({ status: 200, json: { id: 700 + server.posts.length } })
    }
    if (chat) {
      const id = 700 + server.posts.length
      const messages = server.posts.length && server.reply ? [{ id: id + 1000, replyTo: id, body: server.reply, author: 'operator' }] : []
      return r.fulfill({ status: 200, json: { messages } })
    }
    if (req.method() !== 'GET') {
      server.problems.push(`${req.method()} ${url.pathname}`)
      return r.fulfill({ status: 404, json: { error: 'no fixture' } })
    }
    const project = url.searchParams.get('project')
    const ofProject = (rows: MilestoneRow[]) => rows.filter((m) => !project || `${m.namespace}/${m.project}` === project)
    if (p === '/milestones' && project && url.searchParams.get('state') === 'done') await server.hold?.(project)
    const body =
      p === projectPath
        ? { ...shopDetail, queue: server.queue, queueCommands: server.commands }
        : p === otherPath
          ? { ...shopDetail, ...other, milestones: [], finishing: [], queue: [], queueCommands: false }
          : p === '/milestones' && url.searchParams.get('state') === 'done' && server.done
            ? { milestones: ofProject(server.done).slice(0, Number(url.searchParams.get('limit') ?? 200)), history: true }
            : p === '/milestones' && url.searchParams.get('state') === 'open' && server.open
              ? { milestones: ofProject(server.open), history: true }
              : answer(p, url.searchParams)
    if (body === undefined) {
      server.problems.push(`GET ${url.pathname}`)
      return r.fulfill({ status: 404, json: { error: 'no fixture' } })
    }
    if (typeof body === 'string') return r.fulfill({ status: 200, contentType: 'text/plain; charset=utf-8', body })
    return r.fulfill({ status: 200, json: body })
  })
  // The queue is on the Milestones tab (the project's default tab).
  await page.goto(`${projectPath}?tab=milestones`)
  await expect(queue(page).locator('[data-queue-entry]')).toHaveCount(server.queue.length)
}

const queue = (page: Page) => page.locator('section[aria-labelledby="project-queue"]')
const notQueued = (page: Page) => queue(page).locator('ul[aria-label="Not queued"]')
const row = (page: Page, iid: number) => queue(page).locator(`[data-queue-entry="${iid}"]`)
const order = (page: Page) => queue(page).locator('[data-queue-entry]').evaluateAll((rows) => rows.map((r) => Number(r.getAttribute('data-queue-entry'))))
const sync = (page: Page, kind = 'task') => page.evaluate((k) => (window as unknown as { __change: (kind: string) => void }).__change(k), kind)

// drag takes iid's handle to the row onto and drops it once the rows show
// the order want. SortableJS's pointer fallback checks where the pointer is
// every 50 ms, so the pointer pauses on its way, as a hand does, and passes
// each row between.
async function drag(page: Page, iid: number, onto: number, want: number[]) {
  const from = (await row(page, iid).locator('[data-queue-handle]').boundingBox())!
  const to = (await row(page, onto).boundingBox())!
  const x = from.x + from.width / 2
  const y = from.y + from.height / 2
  await page.mouse.move(x, y)
  await page.mouse.down()
  for (let k = 1; k <= 16; k++) {
    await page.mouse.move(x, y + ((to.y + to.height / 2 - y) * k) / 16)
    await page.waitForTimeout(60)
  }
  await expect.poll(() => order(page)).toEqual(want)
  await page.mouse.up()
}

const three = (first: QueueEntry['state'] = 'waiting'): Server => ({
  queue: [entry(5, first), entry(6, 'waiting'), entry(7, 'waiting')],
  open: [openRow(5, first === 'running' ? 'running' : 'waiting'), openRow(6), openRow(7), openRow(8, 'planned')],
  commands: true,
  reply: '',
  posts: [],
  problems: [],
})

test('dragging %7 above %6 sends move before %6 and stays pending until the sync', async ({ page, baseURL }) => {
  const server = three()
  await open(page, baseURL, server)
  await drag(page, 7, 6, [5, 7, 6])
  await expect.poll(() => order(page)).toEqual([5, 7, 6])
  await expect(row(page, 7).locator('[data-queue-pending]')).toHaveText('Moving…')
  expect(server.posts).toEqual([{ task: 'shop-m7-spec', body: '{"cmd":"move","before":6}' }])

  // The operator applies it; the row stays pending until the queue says so.
  server.reply = 'Moved before %6.'
  await sync(page)
  await expect(queue(page).getByRole('status')).toHaveText('Moved before %6.')
  await expect(row(page, 7).locator('[data-queue-pending]')).toHaveCount(1)
  server.queue = [entry(5, 'waiting'), entry(7, 'waiting'), entry(6, 'waiting')]
  await sync(page)
  await expect(row(page, 7).locator('[data-queue-pending]')).toHaveCount(0)
  expect(await order(page)).toEqual([5, 7, 6])
  expect(server.problems).toEqual([])
})

for (const width of [390, 1280]) {
  test(`the row menu moves %7 up by keyboard and keeps the focus on it@${width}`, journeyAt(width), async ({ page, baseURL }) => {
    const server = three()
    await open(page, baseURL, server, width)
    const menu = queue(page).getByRole('button', { name: 'Move %7' })
    await menu.focus()
    await page.keyboard.press('Enter')
    const items = page.getByRole('menuitem')
    await expect(items).toHaveText(['Move to top', 'Move up'])
    await expect(items.first()).toBeFocused()
    await page.keyboard.press('ArrowDown')
    await expect(page.getByRole('menuitem', { name: 'Move up' })).toBeFocused()
    await page.keyboard.press('Enter')
    await expect.poll(() => order(page)).toEqual([5, 7, 6])
    expect(server.posts).toEqual([{ task: 'shop-m7-spec', body: '{"cmd":"move","before":6}' }])
    await expect(queue(page).getByRole('button', { name: 'Move %7' })).toBeFocused()
    // The first row offers no move up, the last no move down.
    await queue(page).getByRole('button', { name: 'Move %5' }).click()
    await expect(page.getByRole('menuitem')).toHaveText(['Move down'])
    await expect(page.getByRole('menuitem', { name: 'Move down' })).toBeDisabled()
    await page.keyboard.press('Escape')
    await expect(page.getByRole('menuitem')).toHaveCount(0)
    // color-contrast is the Desk-wide #641 (e2e/known-a11y.ts lists it on the
    // project pages); this check is about the menu's names, roles and states.
    const { violations } = await new AxeBuilder({ page })
      .include('section[aria-labelledby="project-queue"]')
      .withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa'])
      .disableRules(['color-contrast'])
      .analyze()
    expect(violations.map((v) => v.id)).toEqual([])
    expect(server.problems).toEqual([])
  })
}

test('a move above the running milestone asks first; Cancel sends nothing', async ({ page, baseURL }) => {
  const server = three('running')
  await open(page, baseURL, server)
  await drag(page, 7, 5, [7, 5, 6])
  const dialog = page.getByRole('dialog', { name: 'Move above the running milestone?' })
  await expect(dialog).toContainText("Move %7 above %5? %5's running issues finish, then %7 runs. %5 starts no new issues until %7 is done.")
  const { violations } = await new AxeBuilder({ page }).include('[role="dialog"]').withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze()
  expect(violations.map((v) => v.id)).toEqual([])
  await dialog.getByRole('button', { name: 'Cancel' }).click()
  await expect(dialog).toHaveCount(0)
  expect(await order(page)).toEqual([5, 6, 7])
  expect(server.posts).toEqual([])

  await drag(page, 7, 5, [7, 5, 6])
  await dialog.getByRole('button', { name: 'Move', exact: true }).click()
  await expect(dialog).toHaveCount(0)
  await expect.poll(() => order(page)).toEqual([7, 5, 6])
  expect(server.posts).toEqual([{ task: 'shop-m7-spec', body: '{"cmd":"move","to":"top"}' }])
  expect(server.problems).toEqual([])
})

test('a queue that changes while the confirmation is open sends nothing', async ({ page, baseURL }) => {
  const server = three('running')
  await open(page, baseURL, server)
  await queue(page).getByRole('button', { name: 'Move %7' }).click()
  await page.getByRole('menuitem', { name: 'Move to top' }).click()
  const dialog = page.getByRole('dialog', { name: 'Move above the running milestone?' })
  await expect(dialog).toContainText('Move %7 above %5?')
  // A sync: %6 moved to the top from GitLab meanwhile.
  server.queue = [entry(6, 'waiting'), entry(5, 'running'), entry(7, 'waiting')]
  await sync(page)
  await expect.poll(() => order(page)).toEqual([6, 5, 7])
  await dialog.getByRole('button', { name: 'Move', exact: true }).click()
  await expect(dialog).toHaveCount(0)
  await expect(queue(page).getByRole('alert')).toHaveText('The queue changed while you confirmed; nothing was moved. Try again.')
  expect(server.posts).toEqual([])
  expect(await order(page)).toEqual([6, 5, 7])
  expect(server.problems).toEqual([])
})

test('a refused move goes back with the operator answer', async ({ page, baseURL }) => {
  const server = three()
  await open(page, baseURL, server)
  server.reply = 'Only owners may move milestones.'
  await queue(page).getByRole('button', { name: 'Move %6' }).click()
  await page.getByRole('menuitem', { name: 'Move down' }).click()
  await expect(queue(page).getByRole('alert')).toHaveText('Only owners may move milestones.')
  expect(await order(page)).toEqual([5, 6, 7])
  await expect(queue(page).locator('[data-queue-pending]')).toHaveCount(0)
  expect(server.posts).toEqual([{ task: 'shop-m6-spec', body: '{"cmd":"move","to":"bottom"}' }])
  expect(server.problems).toEqual([])
})

test('without queue commands there is no handle and no menu', async ({ page, baseURL }) => {
  const server = { ...three(), commands: false }
  await open(page, baseURL, server)
  await expect(queue(page).locator('[data-queue-handle]')).toHaveCount(0)
  await expect(queue(page).getByRole('button')).toHaveCount(0)
  expect(server.problems).toEqual([])
})

for (const width of [390, 1280]) {
  test(`the table reads #1 running, #2 and #3 queued, then the planned one without a number@${width}`, async ({ page, baseURL }) => {
    // The shop fixture: %12 running, %14 paused, %15 waiting (no open row,
    // a placeholder), and %16 planned without a queue place.
    const server: Server = { queue: shopDetail.queue ?? [], commands: true, reply: '', posts: [], problems: [] }
    await open(page, baseURL, server, width)
    const rows = await queue(page)
      .locator('ul[aria-label] > li')
      .evaluateAll((lis) =>
        lis.map((li) => [li.querySelector('[data-queue-number]')?.textContent ?? '', li.querySelector('a.row-link')?.getAttribute('href')?.split('/').pop()]),
      )
    expect(rows).toEqual([
      ['1', '12'],
      ['2', '14'],
      ['3', '15'],
      ['', '16'],
    ])
    await expect(row(page, 12)).toContainText('Running')
    await expect(notQueued(page).locator('[data-queue-handle], [data-queue-number], button')).toHaveCount(0)
    // The placeholder of %15 shows 0 of 4 and dashes for its lines.
    await expect(row(page, 15).locator('[data-merged]')).toContainText('—')
    expect(server.problems).toEqual([])
  })

  test(`a queued row shows its figures, its controls are 44 px tap targets on a phone@${width}`, async ({ page, baseURL }) => {
    const server = three('running')
    await open(page, baseURL, server, width)
    const r = row(page, 6)
    await expect(r).toContainText('1/3')
    await expect(r).toContainText('$4.20')
    await expect(r.locator('[data-merged]')).toContainText('+120')
    await expect(r.locator('[title="2 open issues"]')).toContainText('2')
    const targets = [r.locator('[data-queue-handle]'), r.getByRole('button', { name: 'Move %6' }), r.getByRole('button', { name: 'Pause' })]
    for (const t of targets) {
      const box = (await t.boundingBox())!
      if (width < 760) expect(box.height).toBeGreaterThanOrEqual(44)
    }
    // The drag handle owns its touches: no panning, no double-tap zoom.
    await expect(r.locator('[data-queue-handle]')).toHaveCSS('touch-action', 'none')
    const { violations } = await new AxeBuilder({ page })
      .include('section[aria-labelledby="project-queue"]')
      .withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa'])
      .disableRules(['color-contrast'])
      .analyze()
    expect(violations.map((v) => v.id)).toEqual([])
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
    expect(overflow).toBeLessThanOrEqual(0)
    expect(server.problems).toEqual([])
  })
}

test('a row without a queue place has no handle and takes no drop', async ({ page, baseURL }) => {
  const server = three()
  await open(page, baseURL, server)
  await expect(notQueued(page).locator('li')).toHaveCount(1)
  await expect(notQueued(page).locator('[data-queue-handle]')).toHaveCount(0)
  // Drag %6 onto %8: the Not queued group keeps its one row, the queue its three.
  const from = (await row(page, 6).locator('[data-queue-handle]').boundingBox())!
  const to = (await notQueued(page).locator('li').boundingBox())!
  const x = from.x + from.width / 2
  const y = from.y + from.height / 2
  await page.mouse.move(x, y)
  await page.mouse.down()
  for (let k = 1; k <= 8; k++) await page.mouse.move(x, y + ((to.y + to.height / 2 - y) * k) / 8)
  await page.mouse.up()
  await expect(notQueued(page).locator('li')).toHaveCount(1)
  await expect(notQueued(page).locator('[data-queue-entry]')).toHaveCount(0)
  await expect(queue(page).locator('ul[aria-label="Queue"] > [data-queue-entry]')).toHaveCount(3)
  for (const post of server.posts) expect(post.body).not.toContain('8')
  expect(server.problems).toEqual([])
})

// The summary line and Recently done on the Queue view (R4 of "Desk: a
// project's Milestones tab").
const doneRows = (n: number) => Array.from({ length: n }, (_, i) => openRow(100 + i, 'done'))
const recent = (page: Page) => page.locator('main section').filter({ has: page.getByRole('heading', { name: 'Recently done' }) })

test('the summary line counts running, queued, finishing and planned; finishing opens History@1280', journeyAt(1280), async ({ page, baseURL }) => {
  const server = { ...three('running'), done: doneRows(2) }
  await open(page, baseURL, server)
  const line = page.locator('main [data-milestones-summary]')
  const finishing = shopDetail.finishing?.length ?? 0
  await expect(line).toHaveText(`1 running · 2 queued · ${finishing} finishing · 1 planned`)
  // Above the In progress table.
  const lineY = (await line.boundingBox())!.y
  expect(lineY).toBeLessThan((await queue(page).boundingBox())!.y)
  await line.getByRole('link', { name: `${finishing} finishing` }).click()
  await expect(page).toHaveURL(/\/projects\/team-a\/shop\?tab=history$/)
  expect(server.problems).toEqual([])
})

test('Recently done shows 5 rows and All in History with 6 or more done@1280', journeyAt(1280), async ({ page, baseURL }) => {
  const server = { ...three(), done: doneRows(7) }
  await open(page, baseURL, server)
  await expect(recent(page).locator('li')).toHaveCount(5)
  await expect(recent(page).getByRole('button', { name: 'Show all' })).toHaveCount(0)
  await recent(page).getByRole('link', { name: 'All in History' }).click()
  await expect(page).toHaveURL(/\/projects\/team-a\/shop\?tab=history$/)
  expect(server.problems).toEqual([])
})

test('Recently done has no All in History link with 5 or fewer done@1280', async ({ page, baseURL }) => {
  const server = { ...three(), done: doneRows(5) }
  await open(page, baseURL, server)
  await expect(recent(page).locator('li')).toHaveCount(5)
  await expect(recent(page).getByRole('link', { name: 'All in History' })).toHaveCount(0)
  expect(server.problems).toEqual([])
})

// Recently done stays still while the project updates live ("Desk: Recently
// done and the Cockpit stay still while the project updates live"). A blink
// lasts one request, so an observer in the page records any "Loading…" in
// the section, and a marker on the first row shows it was not rendered anew.
const watchLoading = (page: Page) =>
  page.evaluate(() => {
    const w = window as unknown as { __sawLoading: boolean }
    w.__sawLoading = false
    const check = () => {
      for (const s of document.querySelectorAll('main section'))
        if (s.querySelector('h2')?.textContent === 'Recently done' && s.textContent?.includes('Loading…')) w.__sawLoading = true
    }
    new MutationObserver(check).observe(document.body, { subtree: true, childList: true, characterData: true })
  })
const sawLoading = (page: Page) => page.evaluate(() => (window as unknown as { __sawLoading: boolean }).__sawLoading)

// liveEvent sends a change event of kind and waits for the reload of the
// project and of the done milestones it causes.
async function liveEvent(page: Page, kind: string) {
  const reloads = [
    page.waitForResponse((r) => new URL(r.url()).pathname === `/api/v1${projectPath}`),
    page.waitForResponse((r) => new URL(r.url()).pathname === '/api/v1/milestones' && new URL(r.url()).searchParams.get('state') === 'done'),
  ]
  await sync(page, kind)
  await Promise.all(reloads)
}

test('Recently done stays still on live task and project events', async ({ page, baseURL }) => {
  const server = { ...three('running'), done: doneRows(7) }
  await open(page, baseURL, server)
  await expect(recent(page).locator('li')).toHaveCount(5)
  await recent(page).locator('li').first().evaluate((e) => e.setAttribute('data-marker', 'kept'))
  await watchLoading(page)
  for (const kind of ['task', 'project', 'task', 'project', 'task']) await liveEvent(page, kind)
  expect(await sawLoading(page)).toBe(false)
  await expect(recent(page).locator('li').first()).toHaveAttribute('data-marker', 'kept')
  await expect(recent(page).locator('li')).toHaveCount(5)
  await expect(recent(page).getByRole('link', { name: 'All in History' })).toBeVisible()

  // A milestone becomes done: it replaces the rows in place, on top.
  server.done = [openRow(99, 'done'), ...server.done]
  await liveEvent(page, 'project')
  await expect(recent(page).locator('li').first()).toContainText('Milestone 99')
  await expect(recent(page).locator('li')).toHaveCount(5)
  expect(await sawLoading(page)).toBe(false)
  expect(server.problems).toEqual([])
})

test('switching projects shows Loading… and then only the new project’s done milestones', async ({ page, baseURL }) => {
  const otherRow = (iid: number): MilestoneRow => ({ ...openRow(iid, 'done'), namespace: other.namespace, project: other.name, title: `Other ${iid}` })
  let release = () => {}
  const held = new Promise<void>((r) => (release = r))
  const server: Server = {
    ...three(),
    done: [...doneRows(7), otherRow(300), otherRow(301)],
    hold: (project) => (project === `${other.namespace}/${other.name}` ? held : undefined),
  }
  await open(page, baseURL, server)
  await expect(recent(page).locator('li')).toHaveCount(5)
  await page.locator('.rail').getByRole('link', { name: new RegExp(`^${other.name.replace(/\./g, '\\.')}`) }).click()
  await expect(page).toHaveURL(new RegExp(`${otherPath.replace(/\./g, '\\.')}`))
  await expect(recent(page)).toContainText('Loading…')
  await expect(recent(page).locator('li')).toHaveCount(0)
  release()
  await expect(recent(page).locator('li')).toHaveText([/Other 300/, /Other 301/])
  // The second project's other tabs have no fixtures; they are not checked here.
  expect(server.problems.filter((p) => !p.includes(otherPath))).toEqual([])
})

// Selection during a drag (holdSelection): a drag by the handle selects no
// text, deselects what was selected, and gives the page its selection back
// once it ends.
const userSelect = (page: Page) => page.evaluate(() => getComputedStyle(document.documentElement).userSelect)
const selected = (page: Page) => page.evaluate(() => getSelection()?.toString() ?? '')

// press puts the mouse down on iid's handle and moves it half the way to the
// row onto, without letting go: the drag is still running.
async function press(page: Page, iid: number, onto: number) {
  const from = (await row(page, iid).locator('[data-queue-handle]').boundingBox())!
  const to = (await row(page, onto).boundingBox())!
  const x = from.x + from.width / 2
  const y = from.y + from.height / 2
  await page.mouse.move(x, y)
  await page.mouse.down()
  for (let k = 1; k <= 8; k++) {
    await page.mouse.move(x, y + ((to.y + to.height / 2 - y) * k) / 16)
    await page.waitForTimeout(60)
  }
}

// selectTitle selects iid's title with a Range.
const selectTitle = (page: Page, iid: number) =>
  row(page, iid)
    .locator('a.row-link')
    .evaluate((a) => {
      const r = document.createRange()
      r.selectNodeContents(a)
      getSelection()!.removeAllRanges()
      getSelection()!.addRange(r)
    })

test('a drag by the handle selects no text and clears an old selection@1280', async ({ page, baseURL }) => {
  const server = three()
  await open(page, baseURL, server)
  const before = await userSelect(page)
  expect(before).not.toBe('none')
  await selectTitle(page, 5)
  expect(await selected(page)).toContain('Milestone 5')

  await press(page, 7, 6)
  await expect.poll(() => userSelect(page)).toBe('none')
  expect(await selected(page)).toBe('')
  await expect.poll(() => order(page)).toEqual([5, 7, 6])
  await page.mouse.up()

  await expect.poll(() => server.posts).toEqual([{ task: 'shop-m7-spec', body: '{"cmd":"move","before":6}' }])
  await expect.poll(() => userSelect(page)).toBe(before)
  expect(await selected(page)).toBe('')
  expect(await page.evaluate(() => document.documentElement.getAttribute('style') ?? '')).not.toContain('user-select')

  // The row's text is selectable again: a triple-click selects its figures,
  // and the title takes a selection. (Chromium selects nothing on a
  // triple-click on a link, drag or not, so the title gets a Range.)
  await row(page, 6).getByText('$4.20').click({ clickCount: 3 })
  expect(await selected(page)).toContain('$4.20')
  await selectTitle(page, 6)
  expect(await selected(page)).toContain('Milestone 6')
  expect(page.url()).toContain('tab=milestones')
  expect(server.problems).toEqual([])
})

test('a drag that asks for the confirmation gives the selection back@1280', async ({ page, baseURL }) => {
  const server = three('running')
  await open(page, baseURL, server)
  const before = await userSelect(page)
  const dialog = page.getByRole('dialog', { name: 'Move above the running milestone?' })
  await drag(page, 7, 5, [7, 5, 6])
  await expect(dialog).toBeVisible()
  await expect.poll(() => userSelect(page)).toBe(before)
  await dialog.getByRole('button', { name: 'Cancel' }).click()
  await expect(dialog).toHaveCount(0)
  expect(await userSelect(page)).toBe(before)

  await drag(page, 7, 5, [7, 5, 6])
  await expect.poll(() => userSelect(page)).toBe(before)
  await dialog.getByRole('button', { name: 'Move', exact: true }).click()
  await expect(dialog).toHaveCount(0)
  expect(await userSelect(page)).toBe(before)
  expect(server.problems).toEqual([])
})

test.describe('on a phone', () => {
  test.use({ hasTouch: true })

  test('the handle selects no text and opens no callout; a touch drag selects nothing@390', async ({ page, baseURL }) => {
    const server = three()
    await open(page, baseURL, server, 390)
    const handle = row(page, 7).locator('[data-queue-handle]')
    const style = await handle.evaluate((h) => {
      const s = getComputedStyle(h)
      return { userSelect: s.userSelect, callout: s.getPropertyValue('-webkit-touch-callout') }
    })
    expect(style.userSelect).toBe('none')
    // Chromium reports -webkit-touch-callout only where it knows the property.
    if (style.callout) expect(style.callout).toBe('none')

    // A finger on the handle through CDP touches (as tab-swipe.spec.ts).
    // Chromium's touch emulation does not start SortableJS's fallback drag
    // (the order stays and no hold is taken), so only the handle's style and
    // an empty selection are asserted here; the mouse tests cover the hold.
    const box = (await handle.boundingBox())!
    const to = (await row(page, 6).boundingBox())!
    const x = box.x + box.width / 2
    const y = box.y + box.height / 2
    const cdp = await page.context().newCDPSession(page)
    await cdp.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [{ x, y }] })
    for (let k = 1; k <= 10; k++) {
      await page.waitForTimeout(60)
      await cdp.send('Input.dispatchTouchEvent', { type: 'touchMove', touchPoints: [{ x, y: y + ((to.y + to.height / 2 - y) * k) / 10 }] })
    }
    expect(await selected(page)).toBe('')
    await cdp.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] })
    await cdp.detach()
    expect(await selected(page)).toBe('')
    expect(await page.evaluate(() => document.documentElement.getAttribute('style') ?? '')).not.toContain('user-select')
    expect(server.problems).toEqual([])
  })
})
