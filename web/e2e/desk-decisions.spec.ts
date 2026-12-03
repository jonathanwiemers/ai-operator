// Browser checks of the Desk (docs/contributing/web-ui.md, "Checks"): milestone decisions and the
// milestone pilot.
// Shared routes and helpers are in e2e/desk.ts.
import { join } from 'node:path'
import { expect, test, type Page } from '@playwright/test'
import { journeyAt } from './journey'
import { now } from './fixtures'
import { features } from './fixtures/session'
import { paymentsMilestone } from './fixtures/stream'
import { shopDecisions } from './fixtures/decisions'
import { widths, type Route, projectReady, routes, pilotRoute, type Problems, mockAPI, watch } from './desk'

// A milestone's decisions (MilestoneDecisions.vue, DecisionCard.vue, on the
// project's Decisions tab for ?milestone=14, R6 of "Desk: the Cockpit
// newest first by issue"; R11, R12; e2e/fixtures/decisions.ts): cards grouped by issue,
// Chosen first, agent text as markdown without HTML, a muted superseded card
// linking to its successor. The search and the state chips live in the URL
// and survive a reload; a #<id> link scrolls to its card and highlights it.
// On a phone the cards stack without sideways scroll and taps are 44 px
// high.
test.describe('milestone decisions', () => {
  const path = '/projects/team-a/shop?milestone=14&tab=decisions'
  const view = (page: Page) => page.locator('main [data-decisions]')
  // decisionsRoute: the project's Decisions tab, all milestones.
  const decisionsRoute: Route = {
    name: 'stream-project-decisions',
    path: '/projects/team-a/shop?tab=decisions',
    ready: (page) => expect(view(page).getByText(projectReady.decisions).first()).toBeVisible(),
  }

  async function open(page: Page, baseURL: string | undefined, size: { width: number; height: number }, at = path, ready?: Route['ready']) {
    const route = ready ? { ...decisionsRoute, ready } : decisionsRoute
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize(size)
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    await page.goto(at)
    await route.ready(page)
    return problems
  }

  async function sideways(page: Page) {
    return page.evaluate(() => {
      const doc = document.scrollingElement ?? document.documentElement
      const main = document.querySelector('main')!
      return { page: doc.scrollWidth - doc.clientWidth, pane: main.scrollWidth - main.clientWidth }
    })
  }

  for (const size of widths) {
    const phone = size.width < 760

    test(`cards, search and state chips@${size.width}`, journeyAt(size.width), async ({ page, baseURL }, testInfo) => {
      const problems = await open(page, baseURL, size)
      const main = page.locator('main')
      const cards = main.locator('[data-decisions] [data-decision]')
      const groups = main.locator('[data-decisions] [data-decision-group]')
      await expect(groups).toHaveCount(2)
      await expect(groups.nth(0).locator('h2')).toContainText('Provider SDK 4 with refund support')
      await expect(groups.nth(0).locator('h2')).toContainText('#280')
      await expect(groups.nth(0).locator('h2')).toContainText('closed')
      await expect(groups.nth(0).locator('h2 a')).toHaveAttribute('href', '/projects/team-a/shop/milestones/14/issues/280')
      await expect(groups.nth(1).locator('h2')).toContainText('open')
      expect(await cards.evaluateAll((els) => els.map((e) => e.id))).toEqual(['D280-1', 'D280-2', 'D281-P1', 'D281-2'])

      // Chosen first, then the alternatives; markdown without HTML.
      const old = main.locator('#D280-1')
      const options = old.locator('[data-options] li')
      await expect(options).toHaveCount(3)
      await expect(options.nth(0)).toHaveAttribute('data-chosen', 'true')
      await expect(options.nth(0)).toContainText('Chosen')
      await expect(options.nth(0).locator('strong')).toHaveText('settlement')
      await expect(options.nth(1)).toHaveText('The order currency')
      await expect(options.nth(2)).toHaveText('Ask the support agent per refund')
      await expect(old.locator('[data-decision-why] strong')).toHaveText('only')
      await expect(old.locator('[data-decision-why]')).toContainText('<span onclick="alert(1)">raw</span> stays text.')
      await expect(old.locator('[data-decision-why] [onclick]')).toHaveCount(0)
      await expect(old.getByRole('link', { name: 'on GitLab' })).toHaveAttribute('href', /\/issues\/280#note_9101$/)
      await expect(old).toContainText('run shop-280-implement#2')
      // Superseded: muted, linking to its successor.
      await expect(old).toHaveClass(/superseded/)
      await expect(old.locator('[data-superseded]')).toHaveText('Superseded by D281-2')
      await expect(main.locator('#D281-2')).not.toHaveClass(/superseded/)
      await expect(main.locator('#D281-P1')).toContainText('Plan')
      await expect(main.locator('#D281-2')).toContainText('Implementation')
      await expect(main.locator('#D281-P1 [data-options] li')).toHaveCount(1)

      expect(await sideways(page), 'sideways scroll in px').toEqual({ page: 0, pane: 0 })
      if (phone) {
        const taps = await main
          .locator('[data-decisions] button, [data-decision-group] h2 a, [data-decision] footer a, [data-chain] a, [data-revisit] a')
          .evaluateAll((els) => els.map((e) => e.getBoundingClientRect().height))
        for (const h of taps) expect(h, 'tap height on a phone').toBeGreaterThanOrEqual(44)
      }
      const shot = join(testInfo.project.outputDir, '..', 'screenshots', `milestone-decisions@${size.width}.png`)
      await page.screenshot({ path: shot, fullPage: true })
      await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })

      // The search, debounced into ?q=.
      const search = main.getByRole('searchbox', { name: 'Search decisions' })
      await search.fill('settlement')
      await expect(page).toHaveURL(/[?&]q=settlement(&|$)/)
      await expect(cards).toHaveCount(2)
      // A pill into ?state=.
      const superseded = main.locator('[data-decision-state]').getByRole('tab', { name: 'Superseded', exact: true })
      await superseded.click()
      await expect(page).toHaveURL(/[?&]state=superseded(&|$)/)
      await expect(superseded).toHaveAttribute('aria-selected', 'true')
      await expect(cards).toHaveCount(1)
      // Both survive a reload.
      await page.reload()
      await expect(search).toHaveValue('settlement')
      await expect(superseded).toHaveAttribute('aria-selected', 'true')
      await expect(cards).toHaveCount(1)
      await expect(cards.first()).toHaveAttribute('id', 'D280-1')
      // A filter that excludes everything does not say nothing is recorded.
      await search.fill('no such decision')
      await expect(main.getByText('No decisions match.')).toBeVisible()
      // All drops the parameter.
      await main.locator('[data-decision-state]').getByRole('tab', { name: 'All', exact: true }).click()
      await expect(page).not.toHaveURL(/state=/)
      await search.fill('')
      await expect(page).not.toHaveURL(/[?&]q=/)
      await expect(cards).toHaveCount(4)
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })

    if (size.width >= 1180) {
      test(`a #id link scrolls to and highlights its card@${size.width}`, async ({ page, baseURL }) => {
        const problems = await open(page, baseURL, size, `${path}#D280-1`)
        const old = page.locator('main #D280-1')
        await expect(old).toHaveClass(/linked/)
        await expect(old).toBeInViewport()
        // Briefly.
        await expect(old).not.toHaveClass(/linked/, { timeout: 5000 })

        // A hash change: the superseded card's link to its successor.
        const card = page.locator('main #D281-2')
        await expect(card).not.toHaveClass(/linked/)
        await old.locator('[data-superseded] a').click()
        await expect(page).toHaveURL(/tab=decisions#D281-2$/)
        await expect(card).toHaveClass(/linked/)
        await expect(card).toBeInViewport()
        expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
      })

      // R13: D280-1 was revisited twice, through its successor D281-2.
      test(`the chain of a revisited decision@${size.width}`, async ({ page, baseURL }) => {
        const problems = await open(page, baseURL, size)
        const old = page.locator('main #D280-1')
        const steps = old.locator('[data-chain-step]')
        await expect(steps).toHaveCount(2)
        // A follow-up from the Desk, applied by D281-2.
        const first = steps.nth(0)
        await expect(first.locator('[data-requested-by]')).toHaveText('Jo via the Desk')
        await expect(first).toContainText('asked to revisit D280-1')
        await expect(first.locator('[data-instruction] strong')).toHaveText('order')
        await expect(first.locator('[data-instruction]')).toContainText('<img src=x onerror="alert(1)">')
        await expect(first.locator('[data-instruction] img')).toHaveCount(0)
        await expect(first.locator('[data-follow-up]')).toHaveText('#281')
        await expect(first.locator('[data-follow-up]')).toHaveAttribute('href', '/projects/team-a/shop/milestones/14/issues/281')
        await expect(first.locator('[data-follow-up-state]')).toHaveText('open')
        await expect(first.locator('[data-replaced-by]')).toContainText('Replaced by D281-2 · Refund in the order currency')
        // A comment on D281-2, not applied yet.
        const second = steps.nth(1)
        await expect(second.locator('[data-requested-by]')).toHaveText('sam')
        await expect(second).toContainText('asked to revisit D281-2')
        await expect(second.locator('[data-comment]')).toHaveAttribute('href', /\/issues\/281#note_9200$/)
        await expect(second.locator('[data-follow-up]')).toHaveCount(0)
        await expect(second.locator('[data-replaced-by]')).toHaveCount(0)
        // The successor's card starts at its own request.
        await expect(page.locator('main #D281-2 [data-chain-step]')).toHaveCount(1)
        await expect(page.locator('main #D280-2 [data-chain]')).toHaveCount(0)

        // Superseded: the line and the successor, no action.
        const block = old.locator('[data-revisit]')
        await expect(block).toHaveAttribute('data-mode', 'none')
        await expect(block.locator('[data-revisit-text]')).toHaveText('Already replaced by D281-2.')
        await expect(block.locator('button, textarea')).toHaveCount(0)
        await block.locator('[data-revisit-link]').click()
        await expect(page).toHaveURL(/tab=decisions#D281-2$/)
        await expect(page.locator('main #D281-2')).toHaveClass(/linked/)
        expect(await sideways(page), 'sideways scroll in px').toEqual({ page: 0, pane: 0 })
        expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
      })
    }
  }

  // prompt: Revisit sends the revisit command to the pilot, as the queue
  // does, and shows the pending line, then the operator's reply with a
  // link to the prompt in Needs you.
  test('prompt: Revisit sends the command and shows the reply@1280', async ({ page, baseURL }) => {
    const problems = await open(page, baseURL, widths[2]!)
    const chatPath = '/api/v1/projects/team-a/shop/tasks/shop-m14-pilot/chat'
    const posts: unknown[] = []
    let release = () => {}
    const gate = new Promise<void>((resolve) => (release = resolve))
    await page.route(
      (url) => url.pathname === chatPath,
      async (r) => {
        if (r.request().method() === 'POST') {
          posts.push(r.request().postDataJSON())
          return r.fulfill({ status: 200, json: { id: 99 } })
        }
        await gate
        const reply = { id: 100, at: now.toISOString(), role: 'agent', kind: 'message', body: 'Q9 opened for D280-2.', replyTo: 99 }
        return r.fulfill({ status: 200, json: { messages: [reply] } })
      },
    )
    const card = page.locator('main #D280-2')
    const block = card.locator('[data-revisit]')
    await expect(block).toHaveAttribute('data-mode', 'prompt')
    await expect(block.locator('[data-revisit-text]')).toContainText('queued after the planned issues')
    await block.getByRole('button', { name: 'Revisit D280-2' }).click()
    await expect(block.getByRole('status')).toHaveText('Revisiting D280-2…')
    expect(posts).toEqual([{ body: JSON.stringify({ cmd: 'revisit', decision: 'D280-2' }), clientKey: expect.any(String), kind: 'command' }])
    release()
    await expect(block.getByRole('status')).toContainText('Q9 opened for D280-2.')
    const go = block.getByRole('link', { name: 'Go to Q9' })
    await expect(go).toHaveAttribute('href', '/projects/team-a/shop/milestones/14?tab=cockpit#prompt-Q9')
    // The other cards keep their own state.
    await expect(page.locator('main #D281-2 [role=status]')).toHaveCount(0)
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  // comment: the box comments `<prefix> revisit <id> <text>` on the open
  // issue through the task's notes, and shows the outcome.
  test('comment: Comment posts the revisit comment on the issue@375', async ({ page, baseURL }) => {
    const problems = await open(page, baseURL, widths[0]!)
    const notesPath = '/api/v1/projects/team-a/shop/tasks/shop-281-implement/notes'
    const posts: unknown[] = []
    let fail = false
    await page.route(
      (url) => url.pathname === notesPath,
      async (r) => {
        if (r.request().method() !== 'POST') return r.fallback()
        posts.push(r.request().postDataJSON())
        if (fail) return r.fulfill({ status: 502, json: { error: 'GitLab is not reachable.' } })
        return r.fulfill({ status: 200, json: { id: 1, author: 'jo', body: '', createdAt: now.toISOString() } })
      },
    )
    const block = page.locator('main #D281-2 [data-revisit]')
    await expect(block).toHaveAttribute('data-mode', 'comment')
    await expect(block.locator('[data-revisit-text]')).toHaveText(
      'Comments on #281. Its next run changes the code and posts a decision that supersedes D281-2.',
    )
    const text = block.getByRole('textbox', { name: 'What you want instead of D281-2' })
    const send = block.getByRole('button', { name: 'Comment' })
    await expect(send).toBeDisabled()
    await text.fill('   ')
    await expect(send).toBeDisabled()
    await text.fill(' Ask support per refund ')
    await send.click()
    await expect(block.getByRole('status')).toHaveText('Commented on #281.')
    await expect(text).toHaveValue('')
    expect(posts).toEqual([{ target: 'issue', body: '/agent revisit D281-2 Ask support per refund' }])

    fail = true
    await text.fill('Again')
    await send.click()
    await expect(block.getByRole('alert')).toHaveText('GitLab is not reachable.')
    await expect(text).toHaveValue('Again')
    expect(posts).toHaveLength(2)
    expect(await sideways(page), 'sideways scroll in px').toEqual({ page: 0, pane: 0 })
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  // command and a user who may not revisit: the command to copy with the
  // GitLab link; the text without an action.
  test('command: the command to copy; no action for a non-owner@375', async ({ page, baseURL, context }) => {
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    const route = decisionsRoute
    await page.setViewportSize(widths[0]!)
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    const command = { mode: 'command', text: 'Comment this command on #280 or the tracking issue.', command: '/agent revisit D280-2 ' }
    const decisions = shopDecisions.map((d) =>
      d.id === 'D280-2' ? { ...d, revisit: command } : d.id === 'D281-2' ? { ...d, revisit: { ...d.revisit, mode: '', task: undefined } } : d,
    )
    await page.route('**/api/v1/projects/team-a/shop/decisions*', (r) => r.fulfill({ status: 200, json: { available: true, decisions } }))
    await context.grantPermissions(['clipboard-read', 'clipboard-write'])
    await page.goto(path)
    await route.ready(page)

    const block = page.locator('main #D280-2 [data-revisit]')
    await expect(block.locator('[data-revisit-command]')).toHaveText('/agent revisit D280-2 <what you want instead>')
    await expect(block.getByRole('link', { name: 'Comment on GitLab' })).toHaveAttribute('href', /\/issues\/280#note_9102$/)
    await block.getByRole('button', { name: 'Copy' }).click()
    await expect(block.getByRole('button', { name: 'Copied' })).toBeVisible()
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe('/agent revisit D280-2 <what you want instead>')

    const viewer = page.locator('main #D281-2 [data-revisit]')
    await expect(viewer.locator('[data-revisit-text]')).toContainText('Comments on #281.')
    await expect(viewer.locator('button, textarea, a')).toHaveCount(0)
    expect(await sideways(page), 'sideways scroll in px').toEqual({ page: 0, pane: 0 })
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  test('empty and without the history database@1280', async ({ page, baseURL }) => {
    let body: unknown = { available: true, decisions: [] }
    const route = decisionsRoute
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize(widths[2]!)
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    // Registered after mockAPI, so it answers first.
    await page.route('**/api/v1/projects/team-a/shop/decisions*', (r) => r.fulfill({ status: 200, json: body }))
    await page.goto(path)
    await expect(page.locator('main').getByText('No decisions recorded yet.')).toBeVisible()

    body = { available: false, decisions: [] }
    await page.reload()
    await expect(page.locator('main').getByText('Decisions need the history database.')).toBeVisible()
    await expect(page.locator('main').getByRole('searchbox', { name: 'Search decisions' })).toHaveCount(0)
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  // R14: the queue's decision IDs open the Decisions tab at the card with
  // the history feature, the GitLab comment without it.
  async function openQueue(page: Page, baseURL: string | undefined, history: boolean) {
    const route = routes.find((r) => r.name === 'stream-milestone-issues')!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize(widths[2]!)
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    const status = paymentsMilestone.spec.status
    const milestone = {
      ...paymentsMilestone,
      spec: {
        ...paymentsMilestone.spec,
        status: {
          ...status,
          autopilot: {
            ...status.autopilot!,
            items: [{ iid: 280, state: 'Merged', decisions: [{ id: 'D280-2', title: 'Refund in the order currency', url: gitlabNote }] }],
          },
        },
      },
    }
    await page.route((u) => u.pathname === '/api/v1/projects/team-a/shop/milestones/14', (r) => r.fulfill({ status: 200, json: milestone }))
    if (!history) {
      const json = { features: features.features.filter((f) => f.name !== 'history') }
      await page.route('**/api/v1/features', (r) => r.fulfill({ status: 200, json }))
    }
    await page.goto('/projects/team-a/shop/milestones/14?tab=issues&view=lanes')
    await route.ready(page)
    return problems
  }
  const gitlabNote = shopDecisions.find((d) => d.id === 'D280-2')!.url ?? ''

  test('a queue decision ID opens the decision on the Decisions tab@1280', async ({ page, baseURL }) => {
    const problems = await openQueue(page, baseURL, true)
    const link = page.locator('main [data-queue-item]').getByRole('link', { name: 'D280-2' })
    await expect(link).toHaveAttribute('href', '/projects/team-a/shop/milestones/14?tab=decisions#D280-2')
    await link.click()
    await expect(page).toHaveURL(/\/milestones\/14\?tab=decisions#D280-2$/)
    const card = page.locator('main [data-decisions] #D280-2')
    await expect(card).toContainText('Refund retries')
    await expect(card).toBeInViewport()
    await expect(card).toBeFocused()
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  test('without the history feature a queue decision ID links to GitLab@1280', async ({ page, baseURL }) => {
    const problems = await openQueue(page, baseURL, false)
    const link = page.locator('main [data-queue-item]').getByRole('link', { name: 'D280-2' })
    await expect(link).toHaveAttribute('href', gitlabNote)
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  // The project's Decisions tab: all milestones, each group naming its
  // milestone; the select in the tab's toolbar narrows to one and keeps it
  // in ?milestone=.
  test('the project Decisions tab and its milestone select@1280', async ({ page, baseURL }) => {
    const route = decisionsRoute
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    const asked: string[] = []
    page.on('request', (r) => {
      const u = new URL(r.url())
      if (u.pathname === '/api/v1/projects/team-a/shop/decisions') asked.push(u.search)
    })
    await page.setViewportSize(widths[2]!)
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    await page.goto(route.path)
    await route.ready(page)

    const main = page.locator('main [data-decisions]')
    const tabs = page.getByRole('navigation', { name: 'View' }).getByRole('link')
    await expect(tabs.filter({ hasText: 'Decisions' })).toHaveAttribute('aria-current', 'page')
    await expect(main.locator('[data-tab-toolbar] [data-decisions-milestone]')).toBeVisible()
    await expect(page.locator('[data-project-panel] [data-panel-view="decisions"]')).toHaveCount(0)
    await expect(main.locator('[data-decision]')).toHaveCount(4)
    await expect(main.locator('[data-decision-milestone]').first()).toHaveText(paymentsMilestone.title)
    expect(asked.at(-1)).toBe('')

    await main.locator('[data-decisions-milestone]').click()
    await page.getByRole('option', { name: paymentsMilestone.title, exact: true }).click()
    await expect(page).toHaveURL(/[?&]milestone=14(&|$)/)
    await expect.poll(() => asked.at(-1)).toBe('?milestone=14')
    await expect(main.locator('[data-decision]')).toHaveCount(4)
    await expect(main.locator('[data-decision-milestone]')).toHaveCount(0)

    // Kept over a reload, and the search keeps the milestone.
    await page.reload()
    await expect(main.locator('[data-decisions-milestone]')).toContainText(paymentsMilestone.title)
    await main.getByRole('searchbox', { name: 'Search decisions' }).fill('currency')
    await expect(page).toHaveURL(/milestone=14.*q=currency|q=currency.*milestone=14/)

    await main.locator('[data-decisions-milestone]').click()
    await page.getByRole('option', { name: 'All milestones', exact: true }).click()
    await expect(page).not.toHaveURL(/milestone=/)
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  // R5 of "Desk: one scroll": the newest 20 cards, Show older for 20 more, an
  // old #<id> link pages until its card shows, and search covers all.
  test('the first 20 cards, Show older, a deep link and search', journeyAt(1280), async ({ page, baseURL }) => {
    const WIDE = { width: 1280, height: 900 }
    const many = '/projects/team-a/shop?tab=decisions&milestone=77'
    const main = page.locator('main')
    const first = (p: Page) => expect(p.locator('main [data-decisions] [data-decision]').first()).toBeVisible()
    const problems = await open(page, baseURL, WIDE, many, first)
    const cards = main.locator('[data-decisions] [data-decision]')
    const older = main.locator('[data-list-older]')
    await expect(cards).toHaveCount(20)
    await older.click()
    await expect(cards).toHaveCount(40)
    await older.click()
    await expect(cards).toHaveCount(45)
    await expect(older).toHaveCount(0)

    // Search finds the oldest card, and its results are windowed again.
    await main.getByRole('searchbox', { name: 'Search decisions' }).fill('Answer 1')
    await expect(page).toHaveURL(/q=Answer/)
    await expect(main.locator('#D712-1')).toBeVisible()

    // A deep link shows and focuses the card beyond the first 20.
    await open(page, baseURL, WIDE, many + '#D712-1', first)
    await expect(main.locator('#D712-1')).toBeFocused()
    await expect(cards).toHaveCount(45)
    // A missing id stops without an error.
    await page.goto('about:blank')
    await open(page, baseURL, WIDE, many + '#D999-9', first)
    await expect(cards).toHaveCount(20)
    expect(problems.pageErrors).toEqual([])
  })
})

// The milestone's pilot composer (CockpitComposer.vue) and the queue
// (QueueList.vue, R12), utilities only. A prompt link without ?tab= opens
// the Cockpit (?tab=cockpit, D6 of "Desk: Milestones and Issues first"),
// whose pinned cards open the prompt's problem, unfold Earlier questions
// for a closed prompt and scroll to its card. The queue keeps its order,
// numbers stay on one line, and on a phone the links and the fold are 44 px
// high.
test.describe('milestone pilot', () => {
  async function open(page: Page, baseURL: string | undefined, name: string, size: { width: number; height: number }, path?: string) {
    const route = [...routes, pilotRoute].find((r) => r.name === name)!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize(size)
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    await page.goto(path ?? route.path)
    await route.ready(page)
    return problems
  }

  async function shoot(page: Page, testInfo: { project: { outputDir: string }; attach: (n: string, o: { path: string; contentType: string }) => Promise<void> }, name: string) {
    const shot = join(testInfo.project.outputDir, '..', 'screenshots', `${name}.png`)
    await page.screenshot({ path: shot, fullPage: true })
    await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
  }

  async function sideways(page: Page) {
    return page.evaluate(() => {
      const doc = document.scrollingElement ?? document.documentElement
      const main = document.querySelector('main')!
      return { page: doc.scrollWidth - doc.clientWidth, pane: main.scrollWidth - main.clientWidth }
    })
  }

  for (const size of widths) {
    const phone = size.width < 760

    test(`pilot composer and prompt link@${size.width}`, async ({ page, baseURL }, testInfo) => {
      const problems = await open(page, baseURL, 'stream-milestone-pilot', size)
      expect(await sideways(page), 'sideways scroll in px').toEqual({ page: 0, pane: 0 })
      if (phone) {
        const links = await page.locator('main [data-cockpit-composer] [data-pilot] a').evaluateAll((as) => as.map((a) => a.getBoundingClientRect().height))
        expect(links.length, 'pilot links').toBeGreaterThan(0)
        for (const h of links) expect(h, 'pilot link height').toBeGreaterThanOrEqual(44)
      }
      await shoot(page, testInfo, `milestone-pilot@${size.width}`)

      // The answered Q3 is a row of the milestone's problem under Handled on
      // Needs you: its link opens that tab, unfolds the problem and the row,
      // and scrolls to the card.
      await page.goto('/projects/team-a/shop/milestones/14#prompt-Q3')
      await expect(page).toHaveURL(/\/milestones\/14\/problems\/issue-0$/)
      await expect(page.locator('main [data-problem-thread]')).toBeVisible()
      await expect(page.locator('main [data-needs-problems] [data-problem="issue-0"], main [data-needs-problems] [data-problem="2000"]')).toHaveAttribute('aria-current', 'page')
      expect(await sideways(page), 'sideways scroll in px').toEqual({ page: 0, pane: 0 })
      if (phone) {
        const rows = await page.locator('main [data-needs-problems] a[data-problem]').evaluateAll((as) =>
          as.filter((a) => a.getClientRects().length).map((a) => a.getBoundingClientRect().height),
        )
        expect(rows.length, 'problem rows').toBeGreaterThan(0)
        for (const h of rows) expect(h, 'problem row height').toBeGreaterThanOrEqual(44)
      }
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })

    test(`queue lanes, order and numbers@${size.width}`, async ({ page, baseURL }, testInfo) => {
      const problems = await open(page, baseURL, 'stream-milestone-lanes', size)
      const queue = page.locator('main [data-queue]')
      await expect(queue).toBeVisible()
      const layout = await queue.evaluate((q) => {
        const box = (e: Element) => e.getBoundingClientRect()
        const items = [...q.querySelectorAll('[data-queue-item]')]
        return {
          // A heading's text nodes joined by spaces: the stepper's limit is a
          // text node of its own between icon buttons.
          heads: [...q.querySelectorAll('[data-lane-head]')].map((h) => {
            const w = document.createTreeWalker(h, NodeFilter.SHOW_TEXT)
            const t: string[] = []
            while (w.nextNode()) t.push(w.currentNode.textContent!)
            return t.join(' ').replace(/\s+/g, ' ').trim()
          }),
          waves: q.querySelector('[data-waves]')?.textContent!.trim(),
          chips: items.map((i) => i.querySelector('[data-wave]')?.textContent!.trim() ?? ''),
          stepper: [...q.querySelectorAll('[data-stepper] button')].map((b) => box(b).height),
          order: items.map((i) => i.querySelector('[data-iid]')!.textContent!.trim()),
          positions: items.map((i) => i.querySelector('[data-position]')!.textContent!.trim()),
          waiting: [...q.querySelectorAll('[data-waiting]')].map((w) => w.textContent!.trim()),
          hold: q.querySelector('[data-hold] > span')!.textContent!.trim(),
          greenSinceHold: q.querySelector('[data-hold] [data-ci-green-since-hold]')?.textContent!.trim(),
          // One line box per number: a range over its text has one rect.
          iidsOneLine: items.every((i) => {
            const text = [...i.querySelector('[data-iid]')!.childNodes].find((c) => c.nodeType === 3 && c.textContent!.trim())!
            const range = document.createRange()
            range.selectNodeContents(text)
            return range.getClientRects().length === 1
          }),
          inside: q.scrollWidth <= q.clientWidth,
          links: [...q.querySelectorAll('a')].map((a) => box(a).height),
        }
      })
      // The fixture's viewer is an owner: Running has the limit stepper.
      expect(layout.heads).toEqual(['Running 1 of 3', 'Waiting', 'Held', 'Done'])
      expect(layout.waves).toBe('3 waves')
      expect(layout.chips).toEqual(['W2', 'W3', 'W2', 'W2', 'W1', 'W1'])
      if (phone) for (const h of layout.stepper) expect(h, 'stepper button height on a phone').toBeGreaterThanOrEqual(44)
      expect(layout.order).toEqual(['#281', '#282', '#283', '#284', '#279', '#280'])
      expect(layout.positions).toEqual(['3', '4', '5', '6', '1', '2'])
      expect(layout.waiting).toEqual(['after #281', 'for a free slot'])
      expect(layout.hold).toBe('CI failed on !306 (job docs-lint).')
      expect(layout.greenSinceHold).toBe('CI green since the hold')
      expect(layout.iidsOneLine, 'issue numbers on one line').toBe(true)
      expect(layout.inside, 'no sideways scroll in the queue').toBe(true)
      if (phone) for (const h of layout.links) expect(h, 'link height on a phone').toBeGreaterThanOrEqual(44)
      expect(await sideways(page), 'sideways scroll in px').toEqual({ page: 0, pane: 0 })
      await queue.screenshot({ path: join(testInfo.project.outputDir, '..', 'screenshots', `milestone-queue@${size.width}.png`) })

      // Resume on the held row sends resume for that issue to the spec chat.
      const posts: unknown[] = []
      await page.route(
        (url) => url.pathname === '/api/v1/projects/team-a/shop/tasks/shop-m14-spec/chat',
        async (r) => {
          if (r.request().method() === 'POST') {
            posts.push(r.request().postDataJSON())
            return r.fulfill({ status: 200, json: { id: 993 } })
          }
          return r.fulfill({ status: 200, json: { messages: [] } })
        },
      )
      const resume = queue.getByRole('button', { name: 'Resume #284' })
      if (phone) expect((await resume.boundingBox())!.height, 'Resume height').toBeGreaterThanOrEqual(44)
      await resume.click()
      await expect(queue.getByRole('status')).toHaveText('Resuming #284…')
      expect(posts).toEqual([{ body: '{"cmd":"resume","issue":284}', clientKey: expect.any(String), kind: 'command' }])

      // The stepper: + sends the limit one up, shown as pending until the
      // view reports it; − is disabled at 1, + at 10 (unit tests).
      await queue.getByRole('button', { name: 'More at a time' }).click()
      await expect(queue.getByRole('status')).toHaveText('Setting the limit to 4…')
      await expect(queue.locator('[data-limit]')).toHaveText('4')
      expect(posts.at(-1)).toEqual({ body: '{"cmd":"parallel","parallel":4}', clientKey: expect.any(String), kind: 'command' })
      await expect(queue.getByRole('button', { name: 'Fewer at a time' })).toBeEnabled()
      await page.emulateMedia({ colorScheme: 'dark' })
      await queue.screenshot({ path: join(testInfo.project.outputDir, '..', 'screenshots', `milestone-queue-dark@${size.width}.png`) })
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }

  // The pause cards (PauseCard.vue, PausesCard.vue, R12): on a phone a
  // pause history reason clipped to one line opens in full on a tap, no
  // title holds it, and the Way out's buttons and select are 44 px high.
  // Skip posts its command to the spec task's chat, as before. A held issue
  // has a card of its own, whose Resume sends resume for that issue only.
  for (const size of [widths[0]!, widths[2]!]) {
    const phone = size.width < 760

    test(`pause cards: reason opens on tap, Skip posts@${size.width}`, async ({ page, baseURL }, testInfo) => {
      const route = routes.find((r) => r.name === 'stream-milestone-cockpit')!
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize(size)
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, route, problems)
      const specChat = '/api/v1/projects/team-a/shop/tasks/shop-m14-spec/chat'
      const posts: unknown[] = []
      // Registered after mockAPI, so it answers the spec chat first: the
      // POST, then the card's look for the reply.
      await page.route(
        (url) => url.pathname === specChat,
        async (r) => {
          if (r.request().method() === 'POST') {
            posts.push(r.request().postDataJSON())
            return r.fulfill({ status: 200, json: { id: 992 } })
          }
          return r.fulfill({ status: 200, json: { messages: [] } })
        },
      )
      await page.goto(route.path)
      await route.ready(page)
      // Default open problem is #281 with its prompt in the bar; #284 is the hold.
      await expect(page.locator('main [data-prompt="p-281-1"]')).toBeVisible()
      const totals = page.locator('main [data-pauses]')
      await expect(totals).toBeVisible()
      await page.locator('main [data-needs-problems] [data-problem="1284"]').click()
      const held = page.locator('main [data-pause-card][data-hold="284"]')
      await expect(held).toBeVisible()
      expect(await sideways(page), 'sideways scroll in px').toEqual({ page: 0, pane: 0 })
      const titles = await page.locator('main').evaluate((main) =>
        [...main.querySelectorAll('[data-pause-card] [title]')]
          .filter((e) => e.tagName !== 'TIME' && !e.textContent!.includes('companion:'))
          .map((e) => e.outerHTML.slice(0, 80)),
      )
      expect(titles, 'title attributes').toEqual([])
      await shoot(page, testInfo, `pause-cards@${size.width}`)

      // #284's hold: its title, its reason, and a Resume that lifts only that hold.
      await expect(held.locator('h2')).toHaveText('#284 is held — CI is red')
      await expect(held).toContainText('CI failed on !306 (job docs-lint).')
      const resume = held.getByRole('button', { name: 'Resume', exact: true })
      if (phone) expect((await resume.boundingBox())!.height, 'Resume height').toBeGreaterThanOrEqual(44)
      await resume.click()
      await expect(held.getByRole('status')).toContainText('Resume #284: sent…')
      expect(posts[0]).toEqual({ body: JSON.stringify({ cmd: 'resume', issue: 284 }), clientKey: expect.any(String), kind: 'command' })
      expect(await sideways(page), 'sideways scroll in px').toEqual({ page: 0, pane: 0 })
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }
})
