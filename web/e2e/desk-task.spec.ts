// Browser checks of the Desk (docs/contributing/web-ui.md, "Checks"): task tabs, markdown, the
// composer, prompt cards and note threads.
// Shared routes and helpers are in e2e/desk.ts.
import { join } from 'node:path'
import AxeBuilder from '@axe-core/playwright'
import { expect, test, type Page } from '@playwright/test'
import { journeyAt } from './journey'
import { now } from './fixtures'
import { refundsPrompt, refundsResponse } from './fixtures/task'
import { taskTabs } from '../src/streamTabs'
import { widths, taskReady, routes, pilotRoute, type Problems, mockAPI, watch, a11yTags, fadedIn } from './desk'

// Task tabs (R10, decision 11): the task page and the issue page open on
// Overview with the last run's summary first and the open questions' count
// on the tab; every tab is one tap away and lives in ?tab=; an old
// #live-transcript link opens Live.
test.describe('task tabs', () => {
  const openQuestions = (refundsResponse.prompts ?? []).filter((p) => p.kind === 'needsInput' && (!p.state || p.state === 'open')).length

  for (const pageName of ['task', 'issue'] as const) {
    for (const { width, height } of [widths[0]!, widths[2]!]) {
      test(`${pageName} tabs, badge and summary first@${width}`, async ({ page, baseURL }, testInfo) => {
        const route = routes.find((r) => r.name === pageName)!
        const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
        await page.setViewportSize({ width, height })
        await page.clock.setFixedTime(now)
        await watch(page, new URL(baseURL ?? '').origin, problems)
        await mockAPI(page, route, problems)
        await page.goto(route.path)
        await route.ready(page)

        // The header (decision 4, D627-P1): the phase once, as eyebrow; the
        // meta line (D319-P1) has the current step · last result · last
        // activity, above the tabs. It wraps, never wider than the page; on
        // a phone the long step is clamped and opens on tap. No other line
        // repeats the status.
        await expect(page.locator('main [data-task-status]')).toHaveText('Idle')
        await expect(page.locator('main [data-health-line]')).toHaveCount(0)
        const status = page.locator('main [data-status-line]')
        await expect(status).toBeVisible()
        await expect(status).toContainText(/Waiting for an answer on refunds.*currency.*·\s*last run NeedsInput\s*·\s*active \S/)
        await expect(status).not.toContainText('Idle')
        await expect(status).not.toContainText(/\b0 restarts/)
        expect(await status.evaluate((e) => e.scrollWidth <= e.clientWidth), 'the status line wraps').toBe(true)
        const step = status.getByRole('button')
        if (width < 760) {
          await expect(step).toHaveAttribute('aria-expanded', 'false')
          await step.click()
          await expect(step).toHaveAttribute('aria-expanded', 'true')
          await step.click()
        }
        expect(
          await page.locator('main').evaluate((main) => {
            const s = main.querySelector('[data-status-line]')!
            const nav = main.querySelector('nav[aria-label="Task"]')!
            return !!(s.compareDocumentPosition(nav) & Node.DOCUMENT_POSITION_FOLLOWING)
          }),
          'the status line comes before the tabs',
        ).toBe(true)

        const strip = page.locator('main').getByRole('navigation', { name: 'Task' })
        await expect(strip.getByRole('link')).toHaveText(taskTabs.map((t) => new RegExp(`^${t.label}`)))
        const overview = strip.getByRole('link', { name: /^Overview/ })
        await expect(overview).toHaveAttribute('aria-current', 'page')
        expect(openQuestions, 'the fixture has an open question').toBeGreaterThan(0)
        // The count is the item's badge, a separate element after the label.
        await expect(overview).toHaveText(new RegExp(`^Overview\\s*${openQuestions}$`))
        await expect(overview.locator('[data-slot="linkTrailing"]')).toHaveText(String(openQuestions))
        // The stat tiles open Overview (R6), then the summary; the task's
        // banners sit below the tabs, never between header and tabs.
        const order = await page.locator('main').evaluate((main) => {
          const nav = main.querySelector('nav[aria-label="Task"]')!
          const after = (sel: string) => [...main.querySelectorAll(sel)].every((e) => !!(nav.compareDocumentPosition(e) & Node.DOCUMENT_POSITION_FOLLOWING))
          const figures = main.querySelector('[data-task-figures]')
          let next = nav.nextElementSibling
          while (next?.matches('[data-task-alert]')) next = next.nextElementSibling
          // The tab's content sits in its swipe surface and track.
          if (next?.matches('[data-swipe-tabs]')) next = next.firstElementChild?.firstElementChild ?? null
          return { first: next === figures, alerts: after('[data-task-alert]') }
        })
        expect(order, 'tiles first on Overview, alerts below the tabs').toEqual({ first: true, alerts: true })
        await expect(page.locator(`main [data-task-figures] ~ section > ${pageName === 'task' ? 'h2' : 'h3'}`).first()).toHaveText('Summary of the last run')

        for (const t of taskTabs.slice(1)) {
          await strip.getByRole('link', { name: t.label, exact: true }).click()
          await expect(page).toHaveURL(new RegExp(`[?&]tab=${t.id}$`))
          await expect(page.locator('main').getByText(taskReady[t.id]).first()).toBeVisible()
          await expect(strip.locator('[aria-current="page"]')).toHaveText(t.label)
          await expect(page.locator('main').getByText('Summary of the last run')).toHaveCount(0)
        }
        await overview.click()
        await expect(page).not.toHaveURL(/[?&]tab=/)
        await expect(page.locator('main').getByText('Summary of the last run')).toBeVisible()

        const shot = join(testInfo.project.outputDir, '..', 'screenshots', `task-tabs-${pageName}@${width}.png`)
        await page.screenshot({ path: shot })
        await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
        expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
      })
    }

    test(`${pageName} #live-transcript opens Live@375`, async ({ page, baseURL }) => {
      const route = routes.find((r) => r.name === pageName)!
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize({ width: 375, height: 812 })
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, route, problems)
      await page.goto(`${route.path}#live-transcript`)
      const strip = page.locator('main').getByRole('navigation', { name: 'Task' })
      await expect(strip.getByRole('link', { name: 'Live', exact: true })).toHaveAttribute('aria-current', 'page')
      await expect(page.locator('#live-transcript')).toContainText(taskReady.live)
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })

    // The Details tab went into Overview (R6): an old ?tab=details link
    // opens Overview, its stat tiles first, and no tab is named Details.
    test(`${pageName} ?tab=details opens Overview@375`, async ({ page, baseURL }) => {
      const route = routes.find((r) => r.name === pageName)!
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize({ width: 375, height: 812 })
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, route, problems)
      await page.goto(`${route.path}?tab=details`)
      const strip = page.locator('main').getByRole('navigation', { name: 'Task' })
      await expect(strip.getByRole('link', { name: /^Overview/ })).toHaveAttribute('aria-current', 'page')
      await expect(strip.getByRole('link', { name: /^Details/ })).toHaveCount(0)
      await expect(page.locator('main [data-task-figures]')).toBeVisible()
      await expect(page.locator('main').getByText(taskReady.overview).first()).toBeVisible()
      await expect(page.locator('main').getByText('shop-281-implement-ws')).toBeVisible()
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })

    // The Chat tab is gone (R18 of "Desk: the Cockpit"): the pilot is the
    // only chat. An old ?tab=chat link opens Overview, which keeps the
    // GitLab conversation; the restart button still posts its command.
    test(`${pageName} has no Chat tab, ?tab=chat opens Overview@1280`, journeyAt(1280), async ({ page, baseURL }) => {
      const route = routes.find((r) => r.name === pageName)!
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize({ width: 1280, height: 800 })
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, route, problems)
      const posts: unknown[] = []
      await page.route(/\/api\/v1\/projects\/team-a\/shop\/tasks\/[^/]+\/chat$/, async (r) => {
        if (r.request().method() !== 'POST') return r.fallback()
        posts.push(r.request().postDataJSON())
        return r.fulfill({ status: 201, json: { id: 77 } })
      })
      await page.goto(`${route.path}?tab=chat`)
      const strip = page.locator('main').getByRole('navigation', { name: 'Task' })
      await expect(strip.getByRole('link', { name: /^Overview/ })).toHaveAttribute('aria-current', 'page')
      await expect(strip.getByRole('link', { name: /^Chat/ })).toHaveCount(0)
      await expect(page.locator('main').getByText(taskReady.overview).first()).toBeVisible()
      await expect(page.locator('main').getByRole('heading', { name: 'Conversation', exact: true })).toBeVisible()
      await expect(page.getByPlaceholder('Message the agent…')).toHaveCount(0)

      await page.locator('main [data-restart-run]').click()
      const dialog = page.getByRole('dialog', { name: 'Restart the run?' })
      await dialog.getByRole('button', { name: /^Restart/ }).click()
      await expect.poll(() => posts.length).toBe(1)
      expect(posts[0]).toMatchObject({ body: JSON.stringify({ cmd: 'restart' }), kind: 'command' })
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }
})

// Block markdown (R8, decision 7): the run summary and a conversation note
// render as markdown, no literal asterisks.
test.describe('block markdown', () => {
  for (const { width, height } of [widths[0]!, widths[2]!]) {
    test(`task summary and note render markdown@${width}`, async ({ page, baseURL }, testInfo) => {
      const route = routes.find((r) => r.name === 'task')!
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize({ width, height })
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, route, problems)
      await page.goto(route.path)
      await route.ready(page)

      // The summary's box follows its heading (TaskBody.vue, Overview).
      const summary = page
        .locator('main section')
        .filter({ has: page.getByRole('heading', { name: 'Summary of the last run', exact: true }) })
        .locator('.card')
        .first()
      await expect(summary.locator('strong').first()).toHaveText('full refunds')
      expect(await summary.locator('li').count(), 'a list').toBeGreaterThan(1)
      await expect(summary).not.toContainText('**')

      const note = page.locator('main .md').filter({ hasText: 'partial refunds' }).filter({ has: page.locator('strong') }).first()
      await expect(note.locator('strong').first()).toBeVisible()
      await expect(note).not.toContainText('**')

      const shot = join(testInfo.project.outputDir, '..', 'screenshots', `markdown-task@${width}.png`)
      await page.screenshot({ path: shot, fullPage: true })
      await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }
})

// Inline markdown (R9, decision 7): one-line agent and human text keeps
// strong and code, shows no literal asterisks, and nests no link in a link.
test.describe('inline markdown', () => {
  for (const { width, height } of [widths[0]!, widths[2]!]) {
    for (const name of ['inbox', 'stream-project-dark']) {
      test(`${name} shows no literal ** and no nested links@${width}`, async ({ page, baseURL }, testInfo) => {
        const route = routes.find((r) => r.name === name)!
        const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
        await page.setViewportSize({ width, height })
        await page.clock.setFixedTime(now)
        await watch(page, new URL(baseURL ?? '').origin, problems)
        await mockAPI(page, route, problems)
        await page.goto(route.path)
        await route.ready(page)

        const scope = page.locator('main')
        await expect(scope.locator('.md-inline strong').first()).toBeVisible()
        await expect(scope).not.toContainText('**')
        expect(await page.evaluate(() => document.querySelectorAll('a a').length), 'nested links').toBe(0)

        const shot = join(testInfo.project.outputDir, '..', 'screenshots', `inline-markdown-${name}@${width}.png`)
        await page.screenshot({ path: shot, fullPage: true })
        await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
        expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
      })
    }
  }
})

// The composer (Composer.vue, R11): one component for the task's chat and
// the milestone Cockpit's notes (cockpit-composer.spec.ts). Typing and Ctrl+Enter or Send post the body
// the callers built; on a phone the text is 16 px, Send at least 44 px, and
// the chat composer stays at the bottom of the screen, above the bottom bar
// or the keyboard (--keyboard-inset).
test.describe('composer', () => {
  // captured answers POSTs to paths matching re and keeps their URLs and
  // bodies; registered after mockAPI, so it answers first.
  async function capture(page: Page, re: RegExp, json: unknown) {
    const seen: { path: string; body: unknown }[] = []
    await page.route(
      (url) => re.test(url.pathname),
      async (r) => {
        if (r.request().method() !== 'POST') return r.fallback()
        seen.push({ path: new URL(r.request().url()).pathname, body: r.request().postDataJSON() })
        return r.fulfill({ status: 200, json })
      },
    )
    return seen
  }

  async function open(page: Page, baseURL: string | undefined, name: string, size: { width: number; height: number }) {
    const route = [...routes, pilotRoute].find((r) => r.name === name)!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize(size)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    return { route, problems }
  }

  async function touchSizes(box: ReturnType<Page['locator']>, phone: boolean) {
    const text = box.locator('textarea')
    const send = box.getByRole('button', { name: 'Send' })
    const font = await text.evaluate((e) => parseFloat(getComputedStyle(e).fontSize))
    const h = (await send.boundingBox())!.height
    if (phone) {
      expect(font, 'textarea font size').toBe(16)
      expect(h, 'Send height').toBeGreaterThanOrEqual(44)
    } else {
      expect(font, 'textarea font size on a desktop').toBeLessThan(16)
    }
  }

  for (const size of [widths[0]!, widths[2]!]) {
    const phone = size.width < 760

    test(`pilot chat sends a message@${size.width}`, journeyAt(size.width), async ({ page, baseURL }, testInfo) => {
      const { route, problems } = await open(page, baseURL, 'stream-milestone-pilot', size)
      const posts = await capture(page, /\/api\/v1\/projects\/team-a\/shop\/tasks\/[^/]+\/chat$/, { id: 99 })
      await page.goto(route.path)
      await route.ready(page)

      const text = page.getByPlaceholder('Message the pilot…')
      const composer = page.locator('.composer.chat')
      await touchSizes(composer, phone)
      await expect(composer.getByRole('button', { name: 'Send' })).toBeDisabled()
      await text.fill('  Keep the refund reasons short.  ')
      const shot = join(testInfo.project.outputDir, '..', 'screenshots', `composer-chat@${size.width}.png`)
      await page.screenshot({ path: shot })
      await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
      await composer.getByRole('button', { name: 'Send' }).click()

      await expect(text).toHaveValue('')
      expect(posts).toHaveLength(1)
      expect(posts[0]!.path).toBe('/api/v1/projects/team-a/shop/tasks/shop-m14-pilot/chat')
      expect(posts[0]!.body).toEqual({ body: 'Keep the refund reasons short.', clientKey: expect.any(String), kind: 'message' })

      // Ctrl+Enter sends too, with a new key.
      await text.fill('And link the issue.')
      await text.press('Control+Enter')
      await expect(text).toHaveValue('')
      expect(posts).toHaveLength(2)
      expect(posts[1]!.body).toMatchObject({ body: 'And link the issue.', kind: 'message' })
      expect((posts[1]!.body as { clientKey: string }).clientKey).not.toBe((posts[0]!.body as { clientKey: string }).clientKey)
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })

    test(`pilot chat keeps the draft and shows the error of a failed send@${size.width}`, async ({ page, baseURL }) => {
      const { route, problems } = await open(page, baseURL, 'stream-milestone-pilot', size)
      const keys: string[] = []
      await page.route(/\/api\/v1\/projects\/team-a\/shop\/tasks\/[^/]+\/chat$/, async (r) => {
        if (r.request().method() !== 'POST') return r.fallback()
        keys.push((r.request().postDataJSON() as { clientKey: string }).clientKey)
        return r.fulfill({ status: 429, json: { error: 'slow down' } })
      })
      await page.goto(route.path)
      await route.ready(page)
      const text = page.getByPlaceholder('Message the pilot…')
      await text.fill('Retry me')
      await text.press('Control+Enter')
      await expect(page.locator('main').getByText('Too many messages; try again in a minute.')).toBeVisible()
      // The failed send is announced at once, as an error (src/ui/useAnnounce.ts).
      await expect(page.locator('[data-announce=assertive]')).toHaveText('Too many messages; try again in a minute.')
      await expect(text).toHaveValue('Retry me')
      // A reload restores the draft, and the retry sends the same key.
      await page.reload()
      await route.ready(page)
      await expect(text).toHaveValue('Retry me')
      await page.locator('.composer.chat').getByRole('button', { name: 'Send' }).click()
      await expect(page.locator('main').getByText('Too many messages; try again in a minute.')).toBeVisible()
      expect(keys).toHaveLength(2)
      expect(keys[1]).toBe(keys[0])
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }

  // The Cockpit's composer is its first part and scrolls with the page,
  // on phones too ("Desk: the Cockpit newest first by issue", R3).
  test('chat composer is the top of the Cockpit and scrolls with the page@375', async ({ page, baseURL }, testInfo) => {
    const { route, problems } = await open(page, baseURL, 'stream-milestone-pilot', widths[0]!)
    await page.goto(route.path)
    await route.ready(page)
    const composer = page.locator('main [data-cockpit-composer]')
    await page.evaluate(() => window.scrollTo(0, 0))
    const cockpitTop = await page.locator('main [data-cockpit]').evaluate((e) => e.getBoundingClientRect().top)
    expect((await composer.boundingBox())!.y, 'first in the Cockpit').toBeLessThanOrEqual(cockpitTop + 0.5)
    expect(await composer.evaluate((e) => getComputedStyle(e).position), 'not sticky').toBe('static')
    const shot = join(testInfo.project.outputDir, '..', 'screenshots', 'composer-top@375.png')
    await page.screenshot({ path: shot })
    await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })
})

// The prompt card (PromptCard.vue, R11): one component, full on the task
// page and the milestone's Needs you tab, one line in the stream. An option, the
// text box and the compact card's recommended option post an answer command
// to the prompt's target task's chat; the card then waits for the reply. On
// a phone the option buttons and Send are at least 44 px and the text 16 px.
test.describe('prompt card', () => {
  const chatPath = `/api/v1/projects/team-a/shop/tasks/${refundsPrompt.target.task}/chat`

  async function open(page: Page, baseURL: string | undefined, name: string, size: { width: number; height: number }) {
    const route = routes.find((r) => r.name === name)!
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize(size)
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    // Registered after mockAPI, so it answers the POSTs first.
    const posts: unknown[] = []
    await page.route(
      (url) => url.pathname === chatPath,
      async (r) => {
        if (r.request().method() !== 'POST') return r.fallback()
        posts.push(r.request().postDataJSON())
        return r.fulfill({ status: 200, json: { id: 991 } })
      },
    )
    await page.goto(route.path)
    await route.ready(page)
    return { problems, posts }
  }

  async function shoot(page: Page, testInfo: { project: { outputDir: string }; attach: (n: string, o: { path: string; contentType: string }) => Promise<void> }, name: string) {
    const shot = join(testInfo.project.outputDir, '..', 'screenshots', `${name}.png`)
    await page.screenshot({ path: shot, fullPage: true })
    await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
  }

  async function noSidewaysScroll(page: Page) {
    const overflow = await page.evaluate(() => {
      const doc = document.scrollingElement ?? document.documentElement
      const main = document.querySelector('main')!
      return { page: doc.scrollWidth - doc.clientWidth, pane: main.scrollWidth - main.clientWidth }
    })
    expect(overflow, 'sideways scroll in px').toEqual({ page: 0, pane: 0 })
  }

  const command = (cmd: Record<string, string>) => ({ body: JSON.stringify(cmd), clientKey: expect.any(String), kind: 'command' })

  for (const size of [widths[0]!, widths[2]!]) {
    const phone = size.width < 760

    test(`task page answers with an option@${size.width}`, async ({ page, baseURL }, testInfo) => {
      const { problems, posts } = await open(page, baseURL, 'task', size)
      const card = page.locator(`#prompt-${refundsPrompt.id}`)
      const option = card.getByRole('button', { name: 'Split across captures', exact: true })
      await expect(option).toBeVisible()
      if (phone) {
        expect((await option.boundingBox())!.height, 'option height').toBeGreaterThanOrEqual(44)
        expect(await card.locator('textarea').evaluate((e) => parseFloat(getComputedStyle(e).fontSize)), 'text size').toBe(16)
      }
      await expect(card.locator('.md strong').first()).toHaveText('partial refund')
      await noSidewaysScroll(page)
      await shoot(page, testInfo, `prompt-card-task@${size.width}`)

      await option.click()
      await expect(card.getByText('✓ Split across captures · sending…')).toBeVisible()
      await expect(card.getByRole('button', { name: 'Refuse above one capture', exact: true })).toHaveCount(0)
      expect(posts).toEqual([command({ cmd: 'answer', prompt: refundsPrompt.id, option: 'split' })])

      // The answered card of the same task shows who answered, read-only.
      const closed = page.locator('#prompt-p-281-0')
      await expect(closed.getByText('Answered by jo in the Desk: The order currency')).toBeVisible()
      await expect(closed.getByRole('button')).toHaveCount(0)
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })

    test(`the Cockpit answers in free text@${size.width}`, async ({ page, baseURL }, testInfo) => {
      const { problems, posts } = await open(page, baseURL, 'stream-milestone-cockpit', size)
      // The card of the top need in Where it stands (R8 of desk-chat-feed).
      const card = page.locator(`main [data-where-it-stands] [data-prompt="${refundsPrompt.id}"]`)
      const text = card.getByRole('textbox', { name: `Answer ${refundsPrompt.id} in your words` })
      const send = card.getByRole('button', { name: 'Send', exact: true })
      await expect(send).toBeDisabled()
      if (phone) expect((await send.boundingBox())!.height, 'Send height').toBeGreaterThanOrEqual(44)
      await text.fill('  Split, but never more than three captures.  ')
      await noSidewaysScroll(page)
      await shoot(page, testInfo, `prompt-card-pilot@${size.width}`)
      await send.click()

      await expect(card.getByText(/✓ .+ · (sending…|sent)/)).toBeVisible()
      await expect(text).toHaveCount(0)
      expect(posts).toEqual([command({ cmd: 'answer', prompt: refundsPrompt.id, text: 'Split, but never more than three captures.' })])
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })

    test(`stream shows a prompt as one line without buttons@${size.width}`, async ({ page, baseURL }, testInfo) => {
      const { problems, posts } = await open(page, baseURL, 'stream-milestone-cockpit', size)
      // The prompt.posted row of the Cockpit's stream (e2e/fixtures/overview.ts): the
      // question from status, its state and a link to the card (R9).
      const stream = page.locator('main [data-cockpit-stream]')
      // Steps are closed lines (R7); Expand all opens the prompt's round,
      // and its part opens to the card.
      await stream.getByRole('switch', { name: 'Expand all' }).click()
      await stream.locator('[data-cockpit-part][data-kind="prompt.posted"] [data-cockpit-part-toggle]').click()
      await expect(stream.locator(`[data-prompt="${refundsPrompt.id}"]`)).toHaveCount(0)
      const row = stream.locator('.ev [data-prompt-row]')
      await expect(row).toHaveCount(1)
      await expect(row.locator('.md-inline strong')).toHaveText('partial refund')
      await expect(row.getByText('open', { exact: true })).toBeVisible()
      const link = row.getByRole('link', { name: `${refundsPrompt.id} asked:` })
      await expect(link).toHaveAttribute('href', `/projects/team-a/shop/milestones/14?tab=cockpit#prompt-${refundsPrompt.id}`)
      if (phone) expect((await link.boundingBox())!.height, 'link height').toBeGreaterThanOrEqual(44)
      await expect(row.getByRole('button')).toHaveCount(0)
      await noSidewaysScroll(page)
      await shoot(page, testInfo, `prompt-row-stream@${size.width}`)

      // The link opens the tab that holds the card.
      await link.click()
      await expect(page.locator(`#prompt-${refundsPrompt.id}`)).toBeVisible()
      expect(posts).toEqual([])
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }
})

// The note thread (NoteThread.vue, R11): one renderer for the task page's
// conversation and the stream's threads. The conversation shows every note
// of the picked issue or MR and posts a comment; the stream's thread shows
// the last three notes and "N earlier" for the rest. On a phone the tabs,
// the commands, Post and "earlier" are at least 44 px.
test.describe('note thread', () => {
  async function minHeight(loc: ReturnType<Page['locator']>) {
    let min = Infinity
    for (const b of await loc.all()) min = Math.min(min, (await b.boundingBox())!.height)
    return min
  }

  for (const size of [widths[0]!, widths[2]!]) {
    const phone = size.width < 760

    test(`conversation shows the notes and posts a comment@${size.width}`, async ({ page, baseURL }, testInfo) => {
      const route = routes.find((r) => r.name === 'task')!
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize(size)
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, route, problems)
      const posts: unknown[] = []
      const refusal = 'Commands from the Desk comment box are posted as the bot and ignored. Use the buttons or comment in GitLab as yourself.'
      await page.route(
        (url) => url.pathname.endsWith('/tasks/shop-281-implement/notes'),
        async (r) => {
          const post = r.request().postDataJSON()
          posts.push(post)
          // With the bot's token: Desk commands are sent, others refused.
          if (post.body === '/agent pause') return r.fulfill({ status: 400, json: { error: refusal } })
          return r.fulfill({ status: 200, json: { routed: ['retry'] } })
        },
      )
      await page.goto(route.path)
      await route.ready(page)

      const main = page.locator('main')
      const mine = main.locator('[data-note="51001"]')
      await expect(mine.getByText('you', { exact: true })).toBeVisible()
      await expect(mine.locator('strong').first()).toHaveText('card and wallet')
      // GitLab's own note is quieter by its colour, not faded.
      const own = main.locator('[data-note="51002"]')
      await expect(own).toHaveCSS('opacity', '1')
      expect(await own.locator('p').last().evaluate((e) => getComputedStyle(e).color)).not.toBe(await mine.locator('p').last().evaluate((e) => getComputedStyle(e).color))

      const mr = main.getByRole('button', { name: 'MR !305' })
      await mr.click()
      await expect(mr).toHaveAttribute('aria-pressed', 'true')
      const review = main.locator('[data-note="51010"]')
      await expect(review.getByText('@reviewer', { exact: true })).toBeVisible()
      await expect(review).not.toContainText('**')

      const form = main.locator('form').filter({ has: page.getByRole('button', { name: 'Post comment' }) })
      if (phone) {
        expect(await minHeight(form.getByRole('button')), 'commands and Post').toBeGreaterThanOrEqual(44)
        expect(await minHeight(main.getByRole('button', { name: /^(Issue|MR) / })), 'thread tabs').toBeGreaterThanOrEqual(44)
      }
      await form.getByRole('button', { name: '/agent retry' }).click()
      await form.getByRole('button', { name: 'Post comment' }).click()
      await expect.poll(() => posts).toEqual([{ target: 'mr', body: '/agent retry' }])
      const box = form.locator('textarea')
      await expect(box).toHaveValue('')
      await expect(form.getByRole('status')).toHaveText(/^Sent retry as a Desk command/)
      // A refused command shows under the box and keeps the text.
      await box.fill('/agent pause')
      await form.getByRole('button', { name: 'Post comment' }).click()
      await expect(form.getByRole('alert')).toHaveText(refusal)
      await expect(box).toHaveValue('/agent pause')

      const shot = join(testInfo.project.outputDir, '..', 'screenshots', `note-thread-task@${size.width}.png`)
      await page.screenshot({ path: shot, fullPage: true })
      await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })

    test(`stream thread folds earlier notes@${size.width}`, async ({ page, baseURL }, testInfo) => {
      const route = routes.find((r) => r.name === 'stream-project-cockpit')!
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize(size)
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, route, problems)
      await page.goto(route.path)
      await route.ready(page)

      const main = page.locator('main')
      // Steps are closed lines (R7); Expand all opens the note thread's step.
      await main.locator('[data-cockpit-stream]').getByRole('switch', { name: 'Expand all' }).click()
      const thread = main.locator('div').filter({ has: page.locator('[data-note="2005"]') }).last()
      const earlier = thread.getByRole('button', { name: '1 earlier' })
      await expect(thread.locator('[data-note]')).toHaveCount(3)
      await expect(thread.locator('[data-note="2004"]').getByText('Pilot', { exact: true })).toBeVisible()
      await expect(thread.locator('[data-note="2005"]').getByText('you', { exact: true })).toBeVisible()
      if (phone) expect((await earlier.boundingBox())!.height, '"earlier" height').toBeGreaterThanOrEqual(44)
      await earlier.click()
      await expect(thread.locator('[data-note]')).toHaveCount(4)
      await expect(earlier).toHaveCount(0)
      await expect(thread).not.toContainText('**')

      const shot = join(testInfo.project.outputDir, '..', 'screenshots', `note-thread-stream@${size.width}.png`)
      await page.screenshot({ path: shot, fullPage: true })
      await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }
})

// R2 of "Desk: one scroll": the Logs tab has no scroll box of its own; a long
// log shows its last 200 lines and Show earlier lines adds 200 above.
test.describe('task logs window', () => {
  for (const { width, height } of [widths[0]!, widths[2]!]) {
    test(`a long log shows the last 200 lines, the page scrolls@${width}`, async ({ page, baseURL }) => {
      const route = routes.find((r) => r.name === 'task-logs')!
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize({ width, height })
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, route, problems)
      await page.goto(route.path)
      await route.ready(page)
      await page.getByRole('tab', { name: 'agent' }).click()

      const pre = page.locator('main [data-task-logs]')
      await expect(pre).toContainText('agent line 450')
      await expect(pre).not.toContainText('agent line 250\n')
      const more = page.getByRole('button', { name: /^Show earlier lines/ })
      await expect(more).toContainText('(250)')
      expect(await pre.evaluate((e) => e.scrollHeight === e.clientHeight), 'the log has no scroll box').toBe(true)

      // The lines in view stay where they were: a line's top is the same
      // before and after the click.
      const line = (): Promise<number> => pre.evaluate((e) => {
        const r = document.createRange()
        const t = e.firstChild as Text
        const at = t.data.indexOf('agent line 300\n')
        r.setStart(t, at)
        r.setEnd(t, at + 14)
        return r.getBoundingClientRect().top
      })
      // Scroll the button into view first: click would otherwise scroll the
      // page itself after the measurement.
      await more.scrollIntoViewIfNeeded()
      const top = await line()
      await more.click()
      await expect(more).toContainText('(50)')
      await expect(pre).toContainText('agent line 51\n')
      expect(await pre.evaluate((e) => e.scrollHeight === e.clientHeight)).toBe(true)
      await expect.poll(async () => Math.abs((await line()) - top)).toBeLessThan(2)

      // The wheel scrolls the page: the scroller around the log, never the log.
      await page.mouse.move(width / 2, height / 2)
      const at = () => pre.evaluate((e) => {
        let p = e.parentElement
        while (p && !(['auto', 'scroll'].includes(getComputedStyle(p).overflowY) && p.scrollHeight > p.clientHeight)) p = p.parentElement
        return (p ?? document.scrollingElement)!.scrollTop
      })
      const y = await at()
      await page.mouse.wheel(0, -300)
      await expect.poll(at).not.toBe(y)
      await more.click()
      await expect(more).toHaveCount(0)
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }
})

// What the running agent does (R5 of "Slow or hung commands"): under the step
// the command, its age and its limit, and in the Restart run dialog.
test.describe('running command', () => {
  const since = new Date(now.getTime() - 16 * 60_000).toISOString()
  const command = `make web-check ARGS="--grep=${'long-'.repeat(60)}" && echo '**not bold** <b>text</b>'`
  const call = { since, timeoutSeconds: 600 }
  const states = {
    running: { health: { activity: { ...call, tool: 'Bash', command } }, line: 'for 16m, limit 10m' },
    overdue: {
      health: { activity: { ...call, tool: 'Bash', command }, stalled: true, stalledReason: 'Overdue', stalledMessage: 'one command for 16m (limit 10m)' },
      line: 'for 16m, limit 10m',
    },
    'without the grant': { health: { activity: call }, line: 'one command for 16m, limit 10m' },
    thinking: { health: { activity: { thinking: true } }, line: 'Thinking' },
    'an older agent': { health: {}, line: '' },
  }
  const step = '3 run implementer'

  // axe checks one part: the rest of the page has checks of its own.
  async function axe(page: Page, part: string): Promise<string[]> {
    await fadedIn(page)
    const { violations } = await new AxeBuilder({ page }).include(part).withTags(a11yTags).analyze()
    return violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`)
  }

  // open shows the task page with this health of a run in progress.
  async function open(page: Page, baseURL: string | undefined, health: object, problems: Problems) {
    const route = routes.find((r) => r.name === 'task')!
    await page.clock.setFixedTime(now)
    await watch(page, new URL(baseURL ?? '').origin, problems)
    await mockAPI(page, route, problems)
    const task = structuredClone(refundsResponse)
    task.health = { step, stepSince: since, ...health }
    task.permissions = { ...task.permissions!, restart: true }
    task.task.status.run = { ...task.task.status.run, activeRunRequest: 9, observedRunRequest: 8, currentStep: step, activity: { cpuSeconds: 290 } }
    await page.route(`**${'/api/v1/projects/team-a/shop/tasks/'}${task.task.name}`, (r) => r.fulfill({ status: 200, json: task }))
    await page.goto(route.path)
    await route.ready(page)
  }

  for (const { width, height } of [widths[0]!, widths[2]!]) {
    for (const colorScheme of ['light', 'dark'] as const) {
      for (const [name, { health, line }] of Object.entries(states)) {
        test(`${name}, ${colorScheme}@${width}`, async ({ page, baseURL }, testInfo) => {
          const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
          await page.setViewportSize({ width, height })
          await page.emulateMedia({ colorScheme })
          await open(page, baseURL, health, problems)
          const activity = page.locator('main [data-activity]')
          const shown = name === 'running' || name === 'overdue'
          if (line) await expect(activity).toContainText(line)
          else await expect(activity).toHaveCount(0)
          await expect(page.locator('main [data-status-line]').getByText('Stalled · Overdue')).toHaveCount(name === 'overdue' ? 1 : 0)
          if (shown) {
            // Clamped, opens on tap, plain text, and never wider than the page.
            const text = activity.getByRole('button')
            await expect(text).toHaveText(`Bash ${command}`)
            await text.click()
            await expect(text).toHaveAttribute('aria-expanded', 'true')
          }
          expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), 'no sideways scroll').toBe(true)
          if (line) expect(await axe(page, 'main [data-activity]'), 'axe').toEqual([])
          await testInfo.attach('page', { body: await page.screenshot(), contentType: 'image/png' })

          await page.locator('main [data-restart-run]').click()
          const dialog = page.getByRole('dialog', { name: 'Restart the run?' })
          await expect(dialog).toBeVisible()
          const named = dialog.locator('[data-restart-command]')
          if (line && name !== 'thinking') {
            await expect(named).toContainText(`Runs ${line}.`)
            await expect(named.getByText('make web-check')).toHaveCount(shown ? 1 : 0)
            await expect(dialog).toContainText('It used 290s of CPU time in the last 5 minutes. A command that still uses CPU is probably only slow.')
            expect(await axe(page, '[data-restart-command]'), 'axe, dialog').toEqual([])
          } else {
            await expect(named).toHaveCount(0)
          }
          await expect(dialog.locator('[data-restart-confirm]')).toBeEnabled()
          expect(await dialog.evaluate((d) => d.scrollWidth <= d.clientWidth), 'the dialog wraps').toBe(true)
          await testInfo.attach('dialog', { body: await page.screenshot(), contentType: 'image/png' })
          expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
        })
      }
    }
  }

  // Such a change comes several times a minute: only the task loads again.
  test('an activity event reloads the task alone@1280', async ({ page, baseURL }) => {
    const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
    await page.setViewportSize({ width: 1280, height: 800 })
    await page.addInitScript(() => {
      const w = window as unknown as { __stream: EventTarget; EventSource: unknown }
      w.EventSource = class extends EventTarget {
        static CLOSED = 2
        readyState = 1
        constructor() {
          super()
          w.__stream = this
          setTimeout(() => this.dispatchEvent(new Event('open')), 50)
        }
        close() {}
      }
    })
    await open(page, baseURL, states.running.health, problems)
    let loads: string[] = []
    page.on('request', (r) => {
      const { pathname } = new URL(r.url())
      if (pathname.startsWith('/api/')) loads.push(pathname)
    })
    const send = async (kind: string) => {
      await page.waitForTimeout(800) // the burst before (live.ts)
      loads = []
      await page.evaluate((kind) => {
        const data = JSON.stringify({ kind, namespace: 'team-a', name: 'shop-281-implement', project: 'shop' })
        ;(window as unknown as { __stream: EventTarget }).__stream.dispatchEvent(new MessageEvent('change', { data }))
      }, kind)
      await page.waitForTimeout(800)
      return loads
    }
    const task = '/api/v1/projects/team-a/shop/tasks/shop-281-implement'
    expect(await send('activity')).toEqual([task])
    const all = await send('task')
    expect(all.filter((p) => p === task)).toEqual([task])
    expect(all.length, 'a task event loads the lists too').toBeGreaterThan(1)
  })
})
