// Browser checks of the Desk (docs/contributing/web-ui.md, "Checks"): labelled charts and the
// screen reader flows (keyboard and accessibility tree only).
// Shared routes and helpers are in e2e/desk.ts.
import { expect, test, type Page } from '@playwright/test'
import { answer, now } from './fixtures'
import { inbox } from './fixtures/rail'
import { paymentsMilestone } from './fixtures/stream'
import { refundsPrompt } from './fixtures/task'
import { milestoneReady, routes, pilotRoute, type Problems, mockAPI, watch, recordAnnouncements, said } from './desk'

// Charts as one sentence each (R7): every canvas on Metrics is an image with a
// label, and "Show as table" is the next Tab stop after the chart's section
// control.
test('metrics: canvases are labelled images and Show as table is one Tab away', async ({ page, baseURL }) => {
  const route = routes.find((r) => r.name === 'metrics')!
  const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
  await page.setViewportSize({ width: 1280, height: 900 })
  await page.clock.setFixedTime(now)
  await watch(page, new URL(baseURL ?? '').origin, problems)
  await mockAPI(page, route, problems)
  await page.goto(route.path)
  await route.ready(page)

  const canvases = page.locator('main canvas')
  expect(await canvases.count()).toBeGreaterThan(0)
  for (const c of await canvases.all()) {
    await expect(c).toHaveAttribute('role', 'img')
    await expect(c).toHaveAttribute('aria-label', /\S/)
  }
  // Tab from the control before the Spend chart reaches its toggle.
  const spend = page.locator('[data-chart=spend]')
  const toggle = spend.getByRole('button', { name: 'Show as table' })
  await spend.locator('[data-chart-legend]').scrollIntoViewIfNeeded()
  await toggle.focus()
  await page.keyboard.press('Shift+Tab')
  await page.keyboard.press('Tab')
  await expect(toggle).toBeFocused()
  await page.keyboard.press('Enter')
  await expect(spend.getByRole('table')).toBeVisible()
  await expect(spend.getByRole('button', { name: 'Hide table' })).toBeVisible()
})

// Heatmap cells (the History section of the project's sidebar,
// ProjectHistory.vue; R7): a label with the date and the count, and a text
// summary.
test('heatmap cells carry a date and count label@1280', async ({ page, baseURL }) => {
  const route = routes.find((r) => r.name === 'stream-project-cockpit')!
  const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
  await page.setViewportSize({ width: 1280, height: 900 })
  await page.clock.setFixedTime(now)
  await watch(page, new URL(baseURL ?? '').origin, problems)
  await mockAPI(page, route, problems)
  await page.goto(route.path)
  await route.ready(page)
  await page.locator('[data-project-panel] [data-project-history-toggle]').click()
  const cells = page.locator('[data-project-panel] [data-heat-day]')
  await expect(cells).toHaveCount(30)
  for (const c of await cells.all()) await expect(c).toHaveAttribute('aria-label', /^(\d{1,2} \p{L}+\.?|\p{L}+\.? \d{1,2}): \d+ events?$/u)
  await expect(page.locator('[data-project-panel] [data-heat-summary]')).toHaveText(/^\d+ events in 30 days; busiest day /)
})

// Screen reader flows (R9 of docs/specs/desk-accessible.spec.md, the
// checklist in docs/contributing/accessibility.md): the four VoiceOver flows,
// driven by keyboard only. Each step checks what a screen reader gets: the
// focused element's role and name, the accessibility tree of the region it
// reads, and what the announcer (src/ui/useAnnounce.ts) says.
test.describe('screen reader flows', () => {
  const sizes = [
    { width: 1280, height: 800 },
    { width: 375, height: 812 },
  ]
  const clean = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
  const chatPath = (task: string) => `/api/v1/projects/team-a/shop/tasks/${task}/chat`
  const focused = (page: Page) => page.locator(':focus')

  // load opens a route with the fixtures, the announcer recorded and an event
  // stream that stays open (so Offline is not said); __change sends a change
  // event. before registers routes that answer before the fixtures.
  async function load(
    page: Page,
    baseURL: string | undefined,
    name: string,
    size: { width: number; height: number },
    before?: () => Promise<unknown>,
  ): Promise<Problems> {
    const route = [...routes, pilotRoute, problemRoute].find((r) => r.name === name)!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize(size)
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    await recordAnnouncements(page)
    await page.addInitScript(() => {
      const w = window as unknown as { __change: () => void; EventSource: unknown }
      class SteadyEventSource extends EventTarget {
        static CONNECTING = 0
        static OPEN = 1
        static CLOSED = 2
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
      w.EventSource = SteadyEventSource
    })
    await before?.()
    await page.goto(route.path)
    await route.ready(page)
    return problems
  }

  // skipToMain: the first Tab is the skip link, Enter puts the reader in main.
  async function skipToMain(page: Page) {
    await page.keyboard.press('Tab')
    await expect(focused(page)).toMatchAriaSnapshot('- link "Skip to content"')
    await page.keyboard.press('Enter')
    await expect(page.locator('main')).toBeFocused()
  }

  // tabTo presses Tab until target has focus, at most max times.
  async function tabTo(page: Page, target: ReturnType<Page['locator']>, max = 40) {
    for (let i = 0; i < max; i++) {
      await page.keyboard.press('Tab')
      if (await target.evaluate((e) => e === document.activeElement).catch(() => false)) return
    }
    throw new Error(`${max} Tabs did not reach ${target}`)
  }

  // problemRoute: #281's problem page, the Where it stands card and then the
  // problem's thread (D945-P1).
  const problemRoute = {
    name: 'problem-281',
    path: '/projects/team-a/shop/milestones/14/problems/issue-281',
    ready: (page: Page) => expect(page.locator('main [data-problem-thread]')).toBeVisible(),
  }
  const milestoneH1 = `'heading "${paymentsMilestone.title}" [level=1]'`

  for (const size of sizes) {
    // Flow 1: answer a problem card on its problem page in the Cockpit.
    test(`flow 1: answer a problem card in the Cockpit@${size.width}`, async ({ page, baseURL }) => {
      const posts: unknown[] = []
      const problems = await load(page, baseURL, 'problem-281', size, () =>
        page.route(
          (url) => url.pathname === chatPath(refundsPrompt.target.task),
          async (r) => {
            if (r.request().method() !== 'POST') return r.fallback()
            posts.push(r.request().postDataJSON())
            return r.fulfill({ status: 200, json: { id: 991 } })
          },
        ),
      )
      await skipToMain(page)
      await expect(page.locator('main')).toMatchAriaSnapshot(`
        - ${milestoneH1}
        - navigation "View":
          - list:
            - listitem:
              - link "Issues"
            - listitem:
              - link /^Cockpit\\s*3$/
        - region "Pinned":
          - region "Where it stands"
          - region "Problem"
      `)
      await expect(page.locator('main').getByRole('link', { name: /^Cockpit/ })).toHaveAttribute('aria-current', 'page')

      const card = page.locator(`#prompt-${refundsPrompt.id}`)
      const option = card.getByRole('button', { name: 'Split across captures', exact: true })
      // The composer and the Where it stands card come before the thread.
      await tabTo(page, option, 100)
      await expect(focused(page)).toMatchAriaSnapshot('- button "Split across captures"')
      await expect(card).toMatchAriaSnapshot(`
        - code: ${refundsPrompt.id}
        - paragraph:
          - text: Should a
          - strong: partial refund
          - text: be split across captures when it exceeds the amount of a single capture?
        - list:
          - listitem:
            - button "Split across captures"
            - text: recommended
          - listitem:
            - button "Refuse above one capture"
        - textbox "Answer ${refundsPrompt.id} in your words"
      `)

      await page.keyboard.press('Enter')
      // The buttons give way to the answer line, which takes the focus.
      await expect(focused(page)).toMatchAriaSnapshot('- status: /✓ Split across captures · (sending…|sent)/')
      await expect(card.getByRole('button')).toHaveCount(0)
      expect(posts).toEqual([{ body: JSON.stringify({ cmd: 'answer', prompt: refundsPrompt.id, option: 'split' }), clientKey: expect.any(String), kind: 'command' }])
      await expect(page.locator('[data-problem-thread] [role=log]')).toMatchAriaSnapshot(`
        - article:
          - paragraph: Split across captures
        - paragraph: /Sent · \\d+:\\d\\d/
      `)
      // The status line is its own live region: the announcer stays quiet.
      expect(await said(page), 'announcements').toEqual([])
      expect(problems).toEqual(clean)
    })

    test(`flow 1: a refused answer is said and focus goes back to the options@${size.width}`, async ({ page, baseURL }) => {
      // The anchored card is in the problem's thread (D945-P1).
      const problems = await load(page, baseURL, 'problem-281', size, () =>
        page.route(
          (url) => url.pathname === chatPath(refundsPrompt.target.task),
          (r) => (r.request().method() === 'POST' ? r.fulfill({ status: 403, json: { error: 'forbidden' } }) : r.fallback()),
        ),
      )
      await skipToMain(page)
      const card = page.locator(`#prompt-${refundsPrompt.id}`)
      await tabTo(page, card.getByRole('button', { name: 'Refuse above one capture', exact: true }), 100)
      await page.keyboard.press('Enter')
      await expect(card.getByText('You may not chat on this project.')).toBeVisible()
      await expect(focused(page)).toMatchAriaSnapshot('- button "Split across captures"')
      await expect.poll(() => said(page)).toContainEqual('assertive: You may not chat on this project.')
      expect((await said(page)).filter((s) => s.startsWith('polite: ')), 'polite announcements').toEqual([])
      expect(problems).toEqual(clean)
    })

    // Flow 2: read a milestone page and switch tabs. The tabs are links in a
    // "View" navigation (RouteTabs): Tab moves between them, Enter opens one.
    test(`flow 2: read a milestone page and switch tabs@${size.width}`, async ({ page, baseURL }) => {
      const problems = await load(page, baseURL, 'stream-milestone-issues', size)
      await expect(page).toHaveTitle(`(${inbox.items.length}) ${paymentsMilestone.title} · Desk`)
      await skipToMain(page)
      await expect(page.locator('main')).toMatchAriaSnapshot(`
        - ${milestoneH1}
        - navigation "View":
          - list:
            - listitem:
              - link "Issues"
            - listitem:
              - link /^Cockpit\\s*3$/
            - listitem:
              - link "Metrics"
            - listitem:
              - link "Retrospective"
      `)
      const view = page.locator('main').getByRole('navigation', { name: 'View' })
      await expect(view.getByRole('link', { name: 'Issues' })).toHaveAttribute('aria-current', 'page')

      const metrics = view.getByRole('link', { name: 'Metrics' })
      await tabTo(page, metrics)
      await expect(focused(page)).toMatchAriaSnapshot('- link "Metrics"')
      await page.keyboard.press('Enter')
      await expect(page).toHaveURL(/\?tab=metrics$/)
      await expect(page.locator('main').getByText(milestoneReady.metrics).first()).toBeVisible()
      // Focus stays on the tab, which is now the current one.
      await expect(metrics).toBeFocused()
      await expect(metrics).toHaveAttribute('aria-current', 'page')
      await expect(view.getByRole('link', { name: 'Issues' })).not.toHaveAttribute('aria-current', 'page')
      await expect(page).toHaveTitle(`(${inbox.items.length}) ${paymentsMilestone.title} · Desk`)
      // The next Tab is the next tab, in visual order.
      await page.keyboard.press('Tab')
      await expect(focused(page)).toMatchAriaSnapshot('- link "Retrospective"')
      // Same page, same title: nothing is said (focus is on the tab).
      await page.waitForTimeout(500)
      expect(await said(page), 'announcements').toEqual([])
      expect(problems).toEqual(clean)
    })

    // Flow 3: write to the pilot in the Cockpit's composer and hear the
    // reply, once, when it is complete. The message and the reply are the
    // top step under the composer (R7 of "Desk: one scroll, newest first").
    test(`flow 3: send a message to the pilot and hear the reply@${size.width}`, async ({ page, baseURL }) => {
      const at = now.toISOString()
      const body = 'Where is the queue?'
      const ev = (id: number, kind: 'chat.user' | 'chat.agent', data: Record<string, unknown>) => ({
        id, at, namespace: 'team-a', project: 'shop', milestoneIID: 14, task: 'shop-m14-pilot', kind, actor: 'jo', summary: 'message', data,
      })
      const question = ev(521, 'chat.user', { role: 'user', kind: 'message', state: 'delivered', authorName: 'Jo', body })
      const reply = (text: string, done: boolean) => ev(522, 'chat.agent', { role: 'agent', kind: 'message', authorName: 'pilot', body: text, ...(done ? { replyTo: 521 } : {}) })
      const final = 'Two issues are in review. The third waits for CI.'
      const parts = [[], [question], [reply('Two issues', false), question], [reply(final, true), question]]
      let part = 0
      const posts: unknown[] = []
      const problems = await load(page, baseURL, 'stream-milestone-pilot', size, () =>
        Promise.all([
          page.route(
            (url) => url.pathname === chatPath('shop-m14-pilot'),
            (r) => {
              if (r.request().method() !== 'POST') return r.fallback()
              posts.push(r.request().postDataJSON())
              part = 1
              return r.fulfill({ status: 200, json: { id: 521 } })
            },
          ),
          page.route(
            (url) => url.pathname === '/api/v1/stream' && url.searchParams.get('milestone') === '14' && !url.searchParams.has('after'),
            (r) => {
              const fixture = answer('/stream', new URL(r.request().url()).searchParams) as { events: unknown[] }
              return r.fulfill({ status: 200, json: { ...fixture, events: [...parts[part]!, ...fixture.events] } })
            },
          ),
        ]),
      )
      await skipToMain(page)
      const composer = page.locator('main [data-cockpit-composer]')
      await expect(composer).toHaveAttribute('aria-label', 'Message the pilot')
      await expect(composer.getByRole('link', { name: 'Pilot task' })).toBeVisible()
      const box = composer.getByRole('textbox', { name: 'Message' })
      await tabTo(page, box)
      await expect(focused(page)).toMatchAriaSnapshot('- textbox "Message"')
      // An empty box is not an error.
      await expect(box).not.toHaveAttribute('aria-invalid', 'true')
      await page.keyboard.type(body)
      await page.keyboard.press('ControlOrMeta+Enter')
      await expect.poll(() => posts).toEqual([{ body, clientKey: expect.any(String), kind: 'message' }])
      const stream = page.locator('main [data-cockpit-stream]')
      const latest = stream.locator('[data-cockpit-step]').first()
      await expect(latest.getByText(body, { exact: true })).toBeVisible()
      await expect(focused(page), 'focus stays in the box').toMatchAriaSnapshot('- textbox "Message"')

      // The Cockpit refreshes its newest events every 5 s until the reply
      // is complete; nothing is said while it is written.
      part = 2
      await expect(stream.getByText('Two issues', { exact: true })).toBeVisible({ timeout: 15_000 })
      expect(await said(page), 'nothing while the reply is written').toEqual([])
      part = 3
      await expect(latest.getByText(final, { exact: true })).toBeVisible({ timeout: 15_000 })
      // The answer joins its message: one step, the answer under it.
      await expect(latest.locator('[data-cockpit-step-toggle]')).toContainText(body)
      await expect(latest.locator('[data-cockpit-answers] > li')).toHaveCount(1)
      await expect(latest.locator('[data-cockpit-answers]')).toContainText(final)
      await expect.poll(() => said(page)).toEqual(['polite: Pilot replied: Two issues are in review.'])
      await expect(stream.getByText('Two issues', { exact: true })).toHaveCount(0)
      await expect(focused(page)).toMatchAriaSnapshot('- textbox "Message"')
      expect(problems).toEqual(clean)
    })

    // Flow 4: read Metrics, including a chart as a table.
    test(`flow 4: read Metrics, including a chart as a table@${size.width}`, async ({ page, baseURL }) => {
      const problems = await load(page, baseURL, 'metrics-cost', size)
      await expect(page).toHaveTitle(`(${inbox.items.length}) Metrics · Desk`)
      await skipToMain(page)
      const spend = page.locator('[data-chart=spend]')
      await expect(page.locator('main')).toMatchAriaSnapshot(`
        - heading "Metrics" [level=1]
        - combobox "Range"
        - form "Filters"
        - term: Known cost
        - region "Spend over time":
          - heading "Spend over time" [level=2]
          - 'img /^Known cost per day by project, Oct 12 to Nov 10: \\$114\\.68 known in total\\. Largest: team-a\\/shop, \\$105\\.00\\./'
          - list "Legend"
          - button "Show as table"
      `)
      const toggle = spend.getByRole('button', { name: 'Show as table' })
      await tabTo(page, toggle, 60)
      await expect(focused(page)).toMatchAriaSnapshot('- button "Show as table"')
      await expect(toggle).toHaveAttribute('aria-pressed', 'false')
      await page.keyboard.press('Enter')
      await expect(focused(page)).toMatchAriaSnapshot('- button "Hide table" [pressed]')
      await expect(spend).toMatchAriaSnapshot(`
        - button "Hide table" [pressed]
        - group "Known cost per day by project, as a table":
          - table:
            - rowgroup:
              - row:
                - columnheader "Period"
                - columnheader "team-a/shop"
                - columnheader "Total"
                - columnheader "Unknown cost"
            - rowgroup:
              - row "Oct 12 $1.50 $0.80 $0 $2.30 + 1 unknown call"
      `)
      // The next Tab is the table's scroll box (DataList), so the arrow keys
      // scroll it.
      await page.keyboard.press('Tab')
      await expect(focused(page)).toMatchAriaSnapshot('- table')
      expect(await spend.evaluate((e) => e.contains(document.activeElement)), 'focus in the chart').toBe(true)
      // Back to the toggle, Enter hides the table again.
      await page.keyboard.press('Shift+Tab')
      await page.keyboard.press('Enter')
      await expect(focused(page)).toMatchAriaSnapshot('- button "Show as table"')
      expect(await said(page), 'announcements').toEqual([])
      expect(problems).toEqual(clean)
    })
  }
})
