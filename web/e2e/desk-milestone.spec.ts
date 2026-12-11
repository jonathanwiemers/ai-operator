// Browser checks of the Desk (docs/contributing/web-ui.md, "Checks"): milestone rows, overview
// cards, milestone issues and the retrospective.
// Shared routes and helpers are in e2e/desk.ts.
import { join } from 'node:path'
import { expect, test, type Page } from '@playwright/test'
import { now } from './fixtures'
import { ago } from './fixtures/clock'
import { overview } from './fixtures/overview'
import { paymentsMilestone } from './fixtures/stream'
import AxeBuilder from '@axe-core/playwright'
import { widths, edgeWidths, a11yTags, milestoneReady, openRoute, routes, type Problems, mockAPI, watch } from './desk'
import { journeyAt } from './journey'

// Milestone rows (MilestoneList.vue, R11): from desktop width each row is a
// subgrid of the list's one column grid, so its cells start where the
// column heads do, the heads do not overlap and the title's column keeps
// room beside the context panel (the long title of e2e/fixtures/long.ts).
// Below desktop width the heads are hidden and the row stacks: title and
// state on one line, the figures below.
test.describe('milestone rows', () => {
  const pages = [
    // Across projects: the Overview's Recently done, below its project
    // cards, with its Done column after State.
    { name: 'overview', list: 'Recently done', columns: 9 },
    // A project's In progress table: the queued rows add a lead (handle and
    // number) and a trail (actions) column, so it also stacks while its
    // section is narrower than QUEUE_TABLE_PX (beside the context panel).
    { name: 'stream-project-dark', list: 'Queue', columns: 9, section: 'section[aria-labelledby="project-queue"]' },
  ]
  for (const { name, list: label, columns, section } of pages) {
    for (const size of section ? [...edgeWidths, { width: 1600, height: 900 }] : edgeWidths) {
      test(`${name} rows stack or follow the heads@${size.width}`, async ({ page, baseURL }, testInfo) => {
        const route = routes.find((r) => r.name === name)!
        const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
        await page.setViewportSize(size)
        await page.clock.setFixedTime(now)
        await watch(page, new URL(baseURL ?? '').origin, problems)
        await mockAPI(page, route, problems)
        await page.goto(route.path)
        await route.ready(page)

        const list = page.locator(`main ul[aria-label="${label}"]`)
        await expect(list.locator('li').first()).toBeVisible()
        const narrow = section ? await page.locator(`main ${section}`).evaluate((e) => e.clientWidth < 800) : false
        const stacked = size.width < 1180 || narrow
        if (section && size.width >= 1600) expect(stacked, 'the queue table has its columns on a wide screen').toBe(false)
        const heads = list.locator('xpath=preceding-sibling::*[@data-heads]')
        const layout = await list.evaluate((ul, columns) => {
          const left = (e: Element) => Math.round(e.getBoundingClientRect().left)
          // A row's cells, the figures' wrapper (display: contents from
          // tablet width) unfolded.
          // A paused queue row's reason is a full-width line under it, not a cell.
          const cells = (li: Element) =>
            [...li.children]
              .filter((c) => !c.querySelector('[data-queue-reason]'))
              .flatMap((c) => (getComputedStyle(c).display === 'contents' ? [...c.children] : [c]))
          // A stacked list renders no heads.
          const head = ul.parentElement!.querySelector(':scope > [data-heads]')
          // A head whose text is wider than its column runs into the next.
          const heads = head ? [...head.children] : []
          return {
            headsApart: heads.every((h) => h.scrollWidth <= h.clientWidth),
            // The title's head follows the project's or the lead's (8 or more columns).
            titleWidth: Math.round(heads[columns > 7 ? 1 : 0]?.getBoundingClientRect().width ?? 0),
            heads: heads.map(left),
            rows: [...ul.children].map((li) => cells(li).map(left)),
            stacked: [...ul.children].map((li) => {
              const box = (e: Element) => e.getBoundingClientRect()
              // Title, state and figures, after a lead and before a trail.
              const kids = [...li.children]
              const t = kids.findIndex((c) => c.querySelector('a.row-link'))
              const [title, state, figures] = kids.slice(t, t + 3).map(box)
              return {
                titleStateOneLine: Math.abs(title!.top + title!.height / 2 - (state!.top + state!.height / 2)) < 12,
                figuresBelow: figures!.top >= title!.bottom - 1,
                inside: li.scrollWidth <= li.clientWidth,
              }
            }),
          }
        }, columns)

        if (stacked) {
          await expect(heads).toBeHidden()
          for (const s of layout.stacked) expect(s).toEqual({ titleStateOneLine: true, figuresBelow: true, inside: true })
        } else {
          await expect(heads).toBeVisible()
          expect(layout.heads).toHaveLength(columns)
          expect(layout.headsApart, 'the column heads do not overlap').toBe(true)
          expect(layout.titleWidth, 'the milestone column keeps room for its title').toBeGreaterThanOrEqual(110)
          for (const row of layout.rows) expect(row).toEqual(layout.heads)
        }

        const shot = join(testInfo.project.outputDir, '..', 'screenshots', `milestone-rows-${name}@${size.width}.png`)
        await page.screenshot({ path: shot, fullPage: true })
        await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
        expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
      })
    }
  }
})

// The Overview's Now & next per project (OverviewPanel.vue, R10 of "Desk:
// the Cockpit newest first by issue"): in the sidebar, a column from 1180 px
// and a slide-over that the Now strip opens below, one project card under
// the other. The Inbox tile of the summary is a link of at least 44 px at
// every width.
test.describe('overview cards', () => {
  for (const size of widths) {
    test(`now and next per project in the panel@${size.width}`, async ({ page, baseURL }, testInfo) => {
      const route = routes.find((r) => r.name === 'overview')!
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize(size)
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, route, problems)
      await page.goto(route.path)
      await route.ready(page)

      if (size.width < 1180) await page.locator('main [data-now-strip]').click()
      else await expect(page.locator('main [data-now-strip]')).toHaveCount(0)
      const cards = page.locator('[data-overview-panel] [data-overview-project]')
      await expect(cards).toHaveCount(new Set(overview.working.map((w) => w.project)).size)
      // R7 Decision 6: "N finishing" on a project with held-open done milestones,
      // into its History tab, where Finishing is (D7 of "Desk: a project's Milestones tab").
      const finishing = cards.first().locator('[data-overview-finishing]')
      await expect(finishing).toHaveText('2 finishing')
      await expect(finishing).toHaveAttribute('href', '/projects/team-a/shop?tab=history')
      await expect(cards.nth(1).locator('[data-overview-finishing]')).toHaveCount(0)
      const wrap = await finishing.evaluate((e) => {
        const s = getComputedStyle(e)
        return { whiteSpace: s.whiteSpace, overflow: e.scrollWidth > e.clientWidth + 1 }
      })
      expect(wrap.whiteSpace, 'no wrap').toBe('nowrap')
      expect(wrap.overflow, 'fits at this width').toBe(false)
      const [a, b] = await cards.evaluateAll((els) =>
        els.slice(0, 2).map((e) => {
          const r = e.getBoundingClientRect()
          return { left: Math.round(r.left), top: Math.round(r.top) }
        }),
      )
      expect(b!.left, 'one column').toBe(a!.left)
      expect(b!.top, 'stacked').toBeGreaterThan(a!.top)

      const chip = page.locator('[data-overview-panel] ul[aria-label="Summary"] a[href="/inbox"]')
      const height = (await chip.boundingBox())!.height
      expect(height, 'Inbox tile: a hit area of 44 px at every width').toBeGreaterThanOrEqual(44)

      const shot = join(testInfo.project.outputDir, '..', 'screenshots', `overview-cards@${size.width}.png`)
      await page.screenshot({ path: shot, fullPage: true })
      await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }
})

// The milestone's Issues tab (MilestoneIssues.vue, R12): issue numbers stay
// on one line, release rows sit between the issues in the same order at
// every width. Below desktop width an issue's number and title come first,
// its state and figures below: on a tablet the rail leaves too little room
// for ten columns. Links are at least 44 px high on a phone. From desktop
// width every issue row's cells line up with the column heads.
test.describe('milestone issues', () => {
  for (const size of widths) {
    const phone = size.width < 760
    const stacked = size.width < 1180
    test(`issues and releases@${size.width}`, async ({ page, baseURL }, testInfo) => {
      const route = routes.find((r) => r.name === 'stream-milestone-issues')!
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize(size)
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, route, problems)
      await page.goto(route.path)
      await route.ready(page)

      const table = page.locator('main [role="table"][aria-label="Issues"]')
      // Issues and releases in the order of the fixture: each release
      // follows the issue it was decided after.
      const order = await table
        .locator('[data-issue], [data-release]')
        .evaluateAll((els) =>
          els.map((e) => (e.hasAttribute('data-release') ? 'release' : e.querySelector('[data-iid]')!.textContent!.trim())),
        )
      expect(order).toEqual(['#279', 'release', '#280', 'release', '#281', '#282', 'release', '#283', '#284'])
      await expect(table.locator('[data-issue]').first()).toContainText('2026.11.3')
      // Written and merged lines (R16): a partial count, one with a
      // companion, one unmeasured; on a phone and tablet in the card.
      const issue = (iid: number) => table.locator('[data-issue]').filter({ hasText: `#${iid}` })
      await expect(issue(279).locator('[data-merged]')).toContainText('≥ +118/−20')
      await expect(issue(280).locator('[data-merged]')).toContainText('+52/−8')
      await expect(issue(280).locator('[data-merged]')).toHaveAttribute(
        'title',
        'production +52/−8, tests +60/−0, docs +10/−0, generated +0/−0, group/infra +12/−3',
      )
      await expect(issue(280).locator('[data-written]')).toContainText('+412/−96')
      await expect(issue(281).locator('[data-merged]')).toContainText('—')
      await expect(issue(280).locator('[data-merged]')).toBeVisible()
      // The planner's tier as a badge, its reason as text in the accessible
      // name (and the tooltip), never as HTML; no badge without a tier.
      const tier = issue(281).locator('[data-tier]')
      await expect(tier).toContainText('balanced · claude-sonnet-5-5 · high')
      await expect(tier).toContainText('New logic in one package with <b>some</b> edge cases.')
      await expect(issue(280).locator('[data-tier]')).toHaveCount(0)

      const layout = await table.evaluate((t) => {
        const box = (e: Element) => e.getBoundingClientRect()
        const lineHeight = (e: Element) => parseFloat(getComputedStyle(e).lineHeight) || 20
        const head = t.querySelector('[data-heads]')!
        return {
          iidsOneLine: [...t.querySelectorAll('[data-iid]')].every((e) => box(e).height < lineHeight(e) * 1.5),
          inside: t.scrollWidth <= t.clientWidth,
          heads: [...head.children].map((c) => Math.round(box(c).left)),
          headsShown: getComputedStyle(head).display !== 'none',
          rows: [...t.querySelectorAll('[data-issue]')].map((row) => {
            const cells = [...row.querySelectorAll('[role="cell"]')]
            const [title, state] = cells.map(box)
            return {
              lefts: cells.map((c) => Math.round(box(c).left)),
              stateBelowTitle: state!.top >= title!.bottom - 1,
            }
          }),
          links: [...t.querySelectorAll('a')].map((a) => box(a).height),
        }
      })
      expect(layout.iidsOneLine, 'issue numbers on one line').toBe(true)
      expect(layout.inside, 'no sideways scroll in the table').toBe(true)
      if (phone) for (const h of layout.links) expect(h, 'link height on a phone').toBeGreaterThanOrEqual(44)
      if (stacked) {
        expect(layout.headsShown).toBe(false)
        for (const r of layout.rows) expect(r.stateBelowTitle).toBe(true)
      } else {
        expect(layout.headsShown).toBe(true)
        expect(layout.heads).toHaveLength(11)
        await expect(table.locator('[data-heads]')).toContainText('Written')
        await expect(table.locator('[data-heads]')).toContainText('Merged')
        for (const r of layout.rows) expect(r.lefts).toEqual(layout.heads)
      }

      const shot = join(testInfo.project.outputDir, '..', 'screenshots', `milestone-issues@${size.width}.png`)
      await page.screenshot({ path: shot, fullPage: true })
      await testInfo.attach('screenshot', { path: shot, contentType: 'image/png' })
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }
})

// The milestone's Retrospective tab (MilestoneRetro.vue, R12), utilities
// only: no sideways scroll, cost drivers stacked on a phone, the leftovers'
// checkboxes, links and folds 44 px high there, the editor's inputs at
// 16 px. Creating a follow-up milestone and dismissing the leftovers post
// as before; the dismiss confirmation is a dialog that back closes.
test.describe('milestone retrospective', () => {
  const base = '/api/v1/projects/team-a/shop/milestones/14'

  async function sideways(page: Page) {
    return page.evaluate(() => {
      const doc = document.scrollingElement ?? document.documentElement
      const main = document.querySelector('main')!
      return { page: doc.scrollWidth - doc.clientWidth, pane: main.scrollWidth - main.clientWidth }
    })
  }

  for (const size of widths) {
    const phone = size.width < 760
    const shot = (outputDir: string, name: string) => join(outputDir, '..', 'screenshots', `${name}@${size.width}.png`)

    // Decision 12: a milestone without a retrospective has no Retrospective
    // tab, and a ?tab=retrospective link opens the default tab, Issues.
    test(`no retrospective: no tab, the link opens Issues@${size.width}`, async ({ page, baseURL }) => {
      const route = routes.find((r) => r.name === 'stream-milestone-retrospective')!
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize(size)
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, route, problems)
      const { retrospective: _, ...withoutRetro } = paymentsMilestone
      await page.route(
        (url) => url.pathname === base,
        (r) => r.fulfill({ status: 200, json: withoutRetro }),
      )
      await page.goto(route.path)
      const main = page.locator('main')
      await expect(main.getByText(milestoneReady.issues).first()).toBeVisible()
      const tabs = main.getByRole('navigation', { name: 'View' })
      await expect(tabs.getByRole('link', { name: 'Issues' })).toHaveAttribute('aria-current', 'page')
      await expect(tabs.getByRole('link', { name: 'Retrospective' })).toHaveCount(0)
      await expect(tabs.getByRole('link', { name: /^Needs you/ })).toHaveCount(0)
      await expect(tabs.getByRole('link', { name: 'Pilot' })).toHaveCount(0)
      expect(problems.pageErrors).toEqual([])
    })

    test(`follow-ups: create and dismiss@${size.width}`, async ({ page, baseURL }, testInfo) => {
      const route = routes.find((r) => r.name === 'stream-milestone-retrospective')!
      const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
      await page.setViewportSize(size)
      await page.clock.setFixedTime(now)
      await watch(page, new URL(baseURL ?? '').origin, problems)
      await mockAPI(page, route, problems)
      const posts: { path: string; body: unknown }[] = []
      // Registered after mockAPI, so they answer first. Without draft the
      // editor starts from the leftovers' titles and bodies, no pilot.
      await page.route(
        (url) => url.pathname === base,
        (r) =>
          r.fulfill({
            status: 200,
            json: { ...paymentsMilestone, permissions: { ...paymentsMilestone.permissions, draft: false } },
          }),
      )
      await page.route(
        (url) => url.pathname === `${base}/followup` || url.pathname === `${base}/followups/dismiss`,
        async (r) => {
          const path = new URL(r.request().url()).pathname.slice(base.length)
          posts.push({ path: `${r.request().method()} ${path}`, body: r.request().postDataJSON() })
          if (path === '/followup') {
            return r.fulfill({ status: 201, json: { iid: 15, webURL: 'https://gitlab.example.com/groups/team-a/-/milestones/15' } })
          }
          return r.fulfill({ status: 202, json: { id: 7, author: 'jo', body: 'create none', createdAt: new Date(now).toISOString() } })
        },
      )
      await page.goto(route.path)
      await route.ready(page)
      const main = page.locator('main')
      await expect(main.locator('[data-drivers] tbody tr')).toHaveCount(3)
      expect(await sideways(page), 'sideways scroll in px').toEqual({ page: 0, pane: 0 })

      const layout = await main.evaluate((m) => {
        const h = (e: Element | null) => e?.getBoundingClientRect().height ?? 0
        return {
          heads: getComputedStyle(m.querySelector('[data-drivers] thead')!).display !== 'none',
          tick: h(m.querySelector('[data-followup] label')),
          stateLink: h(m.querySelector('[data-followup] a')),
          fold: h(m.querySelector('[data-followup] summary')),
          facts: [...m.querySelectorAll('[data-retro-facts] a')].map(h),
          buttons: [...m.querySelectorAll('[data-dismiss] button, [data-draft] button')].map(h),
        }
      })
      expect(layout.heads, 'cost driver heads shown').toBe(!phone)
      expect(layout.buttons).toHaveLength(2)
      if (phone) {
        for (const v of [layout.tick, layout.stateLink, layout.fold, ...layout.facts, ...layout.buttons]) {
          expect(v, 'hit area on a phone').toBeGreaterThanOrEqual(44)
        }
      }
      const tab = shot(testInfo.project.outputDir, 'milestone-retro')
      await page.screenshot({ path: tab, fullPage: true })
      await testInfo.attach('screenshot', { path: tab, contentType: 'image/png' })

      // Tick leftover 1, draft from it, edit, create.
      await main.getByRole('checkbox', { name: 'Take leftover 1 into a follow-up milestone' }).check()
      await main.getByRole('button', { name: 'Draft follow-up milestone' }).click()
      const editor = main.locator('[data-editor]')
      const title = editor.getByLabel('Title')
      await expect(title).toHaveValue('Follow-ups of Payment providers: refunds, partial captures and the provider switch')
      const fontSize = (l: ReturnType<Page['locator']>) => l.evaluate((e) => getComputedStyle(e).fontSize)
      expect(await fontSize(title), 'title font size').toBe(phone ? '16px' : '14px')
      expect(await fontSize(editor.getByLabel('Description')), 'description font size').toBe(phone ? '16px' : '13px')
      await expect(editor.locator('.md strong')).toHaveText('publish:image')
      expect(await sideways(page), 'sideways scroll in px').toEqual({ page: 0, pane: 0 })
      await editor.screenshot({ path: shot(testInfo.project.outputDir, 'milestone-retro-editor') })
      await title.fill('Registry retries')
      await editor.getByRole('button', { name: 'Create milestone and start autopilot' }).click()
      await expect(main.getByRole('status').filter({ hasText: 'Created the milestone %15' })).toBeVisible()
      expect(posts).toEqual([
        {
          path: 'POST /followup',
          body: {
            followUps: [1],
            title: 'Registry retries',
            description: expect.stringContaining('## Retry the registry push in the release job'),
          },
        },
      ])

      // Dismiss: the dialog closes by back without posting, then confirms.
      const dialog = page.getByRole('dialog')
      await main.getByRole('button', { name: 'Dismiss remaining' }).click()
      await expect(dialog).toBeVisible()
      await page.goBack()
      await expect(dialog).toBeHidden()
      await expect(page).toHaveURL(/\/milestones\/14\?tab=retrospective$/)
      expect(posts).toHaveLength(1)
      await main.getByRole('button', { name: 'Dismiss remaining' }).click()
      await expect(dialog).toContainText('create none')
      const confirm = dialog.getByRole('button', { name: 'Dismiss them' })
      // Polled: the dialog scales in, a box measured during it is smaller.
      if (phone) await expect.poll(async () => (await confirm.boundingBox())!.height, { message: 'Dismiss them height' }).toBeGreaterThanOrEqual(44)
      expect(await sideways(page), 'sideways scroll in px').toEqual({ page: 0, pane: 0 })
      await page.screenshot({ path: shot(testInfo.project.outputDir, 'milestone-retro-dismiss') })
      await confirm.click()
      await expect(dialog).toBeHidden()
      await expect(main.getByRole('status').filter({ hasText: 'Dismissing…' })).toBeVisible()
      expect(posts[1]).toEqual({ path: 'POST /followups/dismiss', body: {} })
      await expect(page).toHaveURL(/\/milestones\/14\?tab=retrospective$/)
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
    })
  }
})

// Done times (docs/specs/desk-done-times.spec.md): the Issues tab's Done
// column after MR (merged issues, "—" for the others), and the done
// milestone lists' Done column after State; the queue has none. On a phone
// the issue's time wraps with the label "done ".
test.describe('done times', () => {
  for (const size of [widths[0]!, { width: 1280, height: 900 }]) {
    const phone = size.width < 760
    test(`issues and done milestones show when they were done@${size.width}`, journeyAt(size.width), async ({ page, baseURL }) => {
      const at = (name: string) => routes.find((r) => r.name === name)!
      let problems = await openRoute(page, baseURL, at('stream-milestone-issues'), size)
      await at('stream-milestone-issues').ready(page)
      const table = page.locator('main [role="table"][aria-label="Issues"]')
      const done = (iid: number) => table.locator('[data-issue]').filter({ hasText: `#${iid}` }).locator('[data-done]')
      // #280 merged ten minutes ago, #279 three days ago (the local date,
      // this year: no year), #281 is still active.
      const date = await page.evaluate((iso) => new Date(iso).toLocaleDateString(undefined, { day: 'numeric', month: 'short' }), ago(60 * 24 * 3))
      await expect(done(280)).toHaveText(phone ? 'done 10m ago' : '10m ago', { useInnerText: true })
      await expect(done(280).locator('time')).toHaveAttribute('title', /\d{2}:\d{2}:\d{2}/)
      await expect(done(279).locator('time')).toHaveText(date)
      await expect(done(281)).toContainText('—')
      if (!phone) await expect(table.locator('[data-heads]')).toContainText('Done')
      expect(await axeMain(page)).toEqual([])
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })

      // The project's History tab: the done milestone, done two hours ago.
      problems = await openRoute(page, baseURL, at('stream-project-history'), size, 'dark')
      await at('stream-project-history').ready(page)
      const list = page.locator('main ul[aria-label="Done"]')
      await expect(list.locator('[data-done]').first()).toHaveText(phone ? 'done 2h ago' : '2h ago', { useInnerText: true })
      if (!phone) await expect(list.locator('xpath=preceding-sibling::*[@data-heads]')).toContainText('Done')
      expect(await axeMain(page)).toEqual([])
      expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })

      // The run-order queue lists open milestones: no Done column.
      await openRoute(page, baseURL, at('stream-project-dark'), size)
      await at('stream-project-dark').ready(page)
      const queue = page.locator('main section[aria-labelledby="project-queue"]')
      await expect(queue.locator('[data-queue-entry]').first()).toBeVisible()
      await expect(queue.locator('[data-done]')).toHaveCount(0)
      await expect(queue.locator('[data-heads]', { hasText: 'Done' })).toHaveCount(0)
    })
  }
})

// axeMain runs axe on main without color-contrast and target-size: both
// pages fail them today, listed for the route checks in known-a11y.ts
// (R6, #641); this check guards the rest.
async function axeMain(page: Page): Promise<string[]> {
  const { violations } = await new AxeBuilder({ page }).include('main').withTags(a11yTags).disableRules(['color-contrast', 'target-size']).analyze()
  return violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`)
}
