// Browser checks of the Desk's quiet look (docs/specs/desk-quiet-look.spec.md):
// the page body on the card surface, flat stat tiles with 6 px corners, the
// 20 px page title and dense table rows. The page milestones of the series
// add their pages' look here. Shared routes and helpers are in e2e/desk.ts.
import { expect, test, type Locator, type Page } from '@playwright/test'
import { openRoute, routes } from './desk'
import { journeyAt } from './journey'
import { planAPI } from './fixtures/plans'
import { dependencies } from './fixtures/dependencies'
import { features } from './fixtures/session'
import { paymentsMilestone } from './fixtures/stream'
import type { PlanDecision } from '../src/generated/api'
import type { PlanView } from '../src/generated/views'

const size = { width: 1280, height: 900 }
const at = (name: string) => routes.find((r) => r.name === name)!

// token resolves a colour token to its computed rgb(), through a probe
// element, so it compares with getComputedStyle values.
const token = (page: Page, name: string) =>
  page.evaluate((n) => {
    const probe = document.createElement('div')
    probe.style.background = `var(${n})`
    document.body.append(probe)
    const rgb = getComputedStyle(probe).backgroundColor
    probe.remove()
    return rgb
  }, name)

test('look: flat cards, dense rows and the type scale@1280', journeyAt(1280), async ({ page, baseURL }) => {
  // The Overview, light: the body is the card surface, the rail its own grey.
  let problems = await openRoute(page, baseURL, at('overview'), size, 'light')
  await at('overview').ready(page)
  const surface = await token(page, '--surface')
  expect(await page.evaluate(() => getComputedStyle(document.body).backgroundColor), 'body on --surface').toBe(surface)
  await expect(page.locator('.rail').first()).toHaveCSS('background-color', await token(page, '--surface-2'))
  await expect(page.locator('main h1').first()).toHaveCSS('font-size', '20px')

  // A stat tile: surface, a thin border, 6 px corners, no shadow; a linked
  // tile turns --surface-2 on hover, without a lift.
  const tile = page.locator('a[data-stat-tile]').first()
  await expect(tile).toBeVisible()
  await expect(tile).toHaveCSS('box-shadow', 'none')
  await expect(tile).toHaveCSS('border-radius', '6px')
  await expect(tile).toHaveCSS('background-color', surface)
  // In view first: hover() would scroll and move the viewport y.
  await tile.scrollIntoViewIfNeeded()
  const top = (await tile.boundingBox())!.y
  await tile.hover()
  await expect(tile).toHaveCSS('background-color', await token(page, '--surface-2'))
  expect((await tile.boundingBox())!.y, 'no lift on hover').toBe(top)
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })

  // A milestone's Issues tab: the h1 on the scale, a quiet head (12 px grey
  // text, no band) and one-line rows of at most 34 px.
  problems = await openRoute(page, baseURL, at('stream-milestone-issues'), size, 'light')
  await at('stream-milestone-issues').ready(page)
  await expect(page.locator('main h1').first()).toHaveCSS('font-size', '20px')
  const table = page.locator('main [role="table"][aria-label="Issues"]')
  const heads = table.locator('[data-heads]')
  await expect(heads).toHaveCSS('font-size', '12px')
  await expect(heads).toHaveCSS('text-transform', 'none')
  await expect(heads).toHaveCSS('color', await token(page, '--text-3'))
  await expect(heads).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)')
  await expect(heads).toHaveCSS('border-bottom-width', '1px')
  // A flat list (D11, D1097-P1): no outer card around the table.
  await expect(table).toHaveCSS('border-top-width', '0px')
  await expect(table).toHaveCSS('border-radius', '0px')
  await expect(table).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)')
  // Dense rows. At 1280 px, with the rail and Now & next beside it, the
  // table's ten fixed columns (D16 keeps them) leave the title column a few
  // px wide even with the narrower gap, so the fixtures' titles wrap
  // (steering log of docs/specs/desk-quiet-look.spec.md). So the check takes
  // each row apart: its chrome (padding and divider) is the row's height
  // less its tallest cell, and a one-line row is that chrome plus a one-line
  // cell (the State badge, the MR link). A row whose cells are all one line
  // is also measured whole. The cells' heights go into the messages.
  const rows = await table.locator('[data-issue]').evaluateAll((rs) =>
    rs.map((r) => {
      const cells = [...r.querySelectorAll('[role=cell]')].map((c) => c.getBoundingClientRect().height)
      const height = r.getBoundingClientRect().height
      const line = Math.max(cells[1] ?? 0, cells[2] ?? 0)
      return { height, chrome: height - Math.max(...cells), line, oneLine: cells.every((c) => c <= line + 1), cells: cells.map(Math.round).join(' ') }
    }),
  )
  expect(rows.length, 'issue rows').toBeGreaterThan(0)
  for (const r of rows) {
    expect(r.chrome, `row padding and divider (cells ${r.cells})`).toBeLessThanOrEqual(13.5)
    expect(r.chrome + r.line, `a one-line row (cells ${r.cells})`).toBeLessThanOrEqual(34)
    if (r.oneLine) expect(r.height, `one-line row height (cells ${r.cells})`).toBeLessThanOrEqual(34)
  }
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
})

// The Overview's Projects tab (R1 of "Desk: the quiet look on the Overview,
// Inbox and project pages"): a project card keeps its card (a thin border,
// 6 px corners, no shadow); Now & next beside it is flat, each project's
// block and each part a plain list whose rows a 1 px divider splits; no
// uppercase in the cards or the panel.
test('look: the Overview\'s project cards and Now & next@1280', async ({ page, baseURL }) => {
  const problems = await openRoute(page, baseURL, at('overview'), size, 'light')
  await at('overview').ready(page)
  const border = await token(page, '--border')

  const card = page.locator('main [data-project-card]').first()
  await expect(card).toHaveCSS('border-top-width', '1px')
  await expect(card).toHaveCSS('border-top-color', border)
  await expect(card).toHaveCSS('border-radius', '6px')
  await expect(card).toHaveCSS('box-shadow', 'none')

  const panel = page.locator('main [data-overview-panel]')
  const flat = panel.locator('[data-overview-project], [data-now-section]')
  expect(await flat.count(), 'project blocks and parts').toBeGreaterThan(2)
  for (const box of await flat.evaluateAll((els) =>
    els.map((e) => {
      const s = getComputedStyle(e)
      return { name: e.getAttribute('data-overview-project') ?? e.getAttribute('data-now-section'), shadow: s.boxShadow, radius: s.borderTopLeftRadius, bg: s.backgroundColor }
    }),
  )) {
    expect(box.shadow, `${box.name}: no shadow`).toBe('none')
    expect(box.radius, `${box.name}: no rounded border`).toBe('0px')
    expect(box.bg, `${box.name}: no background`).toBe('rgba(0, 0, 0, 0)')
  }

  // Rows that follow another row in the same list sit under a 1 px divider.
  const dividers = await panel.locator('[data-now-row]').evaluateAll((rows) =>
    rows
      .map((r) => r.closest('li')!)
      .filter((li) => li.previousElementSibling)
      .map((li) => {
        const s = getComputedStyle(li)
        return `${s.borderTopWidth} ${s.borderTopStyle} ${s.borderTopColor}`
      }),
  )
  expect(dividers.length, 'adjacent rows').toBeGreaterThan(0)
  for (const d of dividers) expect(d).toBe(`1px solid ${border}`)

  // R1's parts only: the milestone table under the cards (MilestoneList) is
  // R3's, still on the uppercase skip list.
  const upper = await page.locator('main [data-project-cards], main [data-projects-idle], main [data-overview-panel]').evaluateAll((roots) =>
    roots.flatMap((r) => [r, ...r.querySelectorAll('*')]).filter((e) => getComputedStyle(e).textTransform === 'uppercase').map((e) => e.outerHTML.slice(0, 80)),
  )
  expect(upper, 'no uppercase').toEqual([])
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
})

// A project's Cockpit (R2 of "Desk: the quiet look on the Overview, Inbox and
// project pages"): the pinned milestone's card and an event keep a card (a
// thin border, 6 px corners, no shadow); the steps and their folded parts
// are flat rows; no uppercase anywhere on the page.
test('look: Cockpit pinned cards and events@1280', async ({ page, baseURL }) => {
  const problems = await openRoute(page, baseURL, at('stream-project-cockpit'), size, 'light')
  await at('stream-project-cockpit').ready(page)
  const border = await token(page, '--border')
  // card: a thin border, 6 px corners, no shadow. An event's border keeps
  // its pilot or warn tint, so its colour is checked on the pinned card only.
  const card = async (el: ReturnType<Page['locator']>) => {
    await expect(el).toBeVisible()
    await expect(el).toHaveCSS('border-top-width', '1px')
    await expect(el).toHaveCSS('border-top-style', 'solid')
    await expect(el).toHaveCSS('border-radius', '6px')
    await expect(el).toHaveCSS('box-shadow', 'none')
  }
  const pinned = page.locator('main [data-project-pinned] [data-pinned-milestone] [data-where-it-stands]').first()
  await card(pinned)
  await expect(pinned).toHaveCSS('border-top-color', border)

  // A step row is flat: no corners, no shadow, a divider under it.
  const step = page.locator('main [data-cockpit-stream] [data-cockpit-step]').first()
  await expect(step).toHaveCSS('border-radius', '0px')
  await expect(step).toHaveCSS('box-shadow', 'none')
  await expect(step).toHaveCSS('border-bottom-width', '1px')
  await expect(step).toHaveCSS('border-bottom-color', border)

  // Expand all opens the steps, and a round's first part opens too; an
  // event's body is a card, a part's frame around it is not.
  const stream = page.locator('main [data-cockpit-stream]')
  await stream.getByRole('switch', { name: 'Expand all' }).click()
  const parts = stream.locator('[data-cockpit-part-toggle]')
  if (await parts.count()) {
    await parts.first().click()
    const body = stream.locator('[data-cockpit-part-body]').first()
    await expect(body).toHaveCSS('border-top-width', '0px')
    await expect(body).toHaveCSS('border-radius', '0px')
  }
  await card(page.locator('main [data-cockpit-stream] [id^="event-"] :is(.compact, .card)').first())

  const upper = await page.locator('main').evaluateAll((roots) =>
    roots.flatMap((r) => [r, ...r.querySelectorAll('*')]).filter((e) => getComputedStyle(e).textTransform === 'uppercase').map((e) => e.outerHTML.slice(0, 80)),
  )
  expect(upper, 'no uppercase').toEqual([])
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
})


// flatRows measures the rows a selector finds (R3 of "Desk: the quiet look
// on the Overview, Inbox and project pages"): the box of each row's list and
// of the list's parent (border, background, corners, shadow); the divider
// above a row that follows another (its top border or the previous row's
// bottom one); and the row's chrome, its height less its content (the span
// of its cells, a row's grid items through display: contents), so padding
// and divider. A row whose content is one line (at most 22 px: a line of
// text or a badge) is also measured whole. An Inbox item's li holds one grid,
// its row.
async function flatRows(page: Page, selector: string) {
  return page.locator(selector).evaluateAll((rows) => {
    const box = (e: Element) => {
      const s = getComputedStyle(e)
      return `${s.borderLeftWidth} ${s.borderRightWidth} ${s.borderBottomWidth} ${s.backgroundColor} ${s.borderTopLeftRadius} ${s.boxShadow}`
    }
    const line = (e: Element, side: 'Top' | 'Bottom') => {
      const s = getComputedStyle(e)
      return `${s[`border${side}Width`]} ${s[`border${side}Style`]} ${s[`border${side}Color`]}`
    }
    const cellsOf = (e: Element): Element[] =>
      [...e.children].flatMap((c) => (getComputedStyle(c).display === 'contents' ? cellsOf(c) : [c]))
    return rows.map((r) => {
      const prev = r.previousElementSibling
      const divider = !prev ? null : getComputedStyle(r).borderTopWidth !== '0px' ? line(r, 'Top') : line(prev, 'Bottom')
      const grid = r.children.length === 1 ? r.children[0]! : r
      const cells = cellsOf(grid).map((c) => c.getBoundingClientRect()).filter((b) => b.height > 0)
      const content = Math.max(...cells.map((b) => b.bottom)) - Math.min(...cells.map((b) => b.top))
      const height = r.getBoundingClientRect().height
      return {
        list: box(r.parentElement!),
        wrapper: box(r.parentElement!.parentElement!),
        divider,
        height,
        chrome: height - content,
        oneLine: content <= 22,
        cells: cells.map((b) => Math.round(b.height)).join(' '),
      }
    })
  })
}

// A project's Milestones tab and the Inbox (R3 of "Desk: the quiet look on the
// Overview, Inbox and project pages"): the queue, the done milestones and the
// Inbox's items are flat lists of dense rows with dividers, without
// uppercase. The History tab's done rows keep their Done column.
test('look: project Milestones, Queue and Inbox as flat lists@1280', async ({ page, baseURL }) => {
  const check = async (route: string, selector: string, scope: string) => {
    const problems = await openRoute(page, baseURL, at(route), size, at(route).colorScheme ?? 'light')
    await at(route).ready(page)
    const border = await token(page, '--border')
    const none = '0px 0px 0px rgba(0, 0, 0, 0) 0px none'
    const rows = await flatRows(page, selector)
    expect(rows.length, `${route}: rows`).toBeGreaterThan(1)
    expect(rows.filter((r) => r.divider).length, `${route}: adjacent rows`).toBeGreaterThan(0)
    for (const r of rows) {
      expect(r.list, `${route}: a list without a box`).toBe(none)
      expect(r.wrapper, `${route}: a list's parent without a box`).toBe(none)
      if (r.divider) expect(r.divider, `${route}: a divider`).toBe(`1px solid ${border}`)
      expect(r.chrome, `${route}: row padding and divider (cells ${r.cells})`).toBeLessThanOrEqual(13.5)
      if (r.oneLine) expect(r.height, `${route}: one-line row height (cells ${r.cells})`).toBeLessThanOrEqual(34)
    }
    const upper = await page.locator(scope).evaluateAll((roots) =>
      roots.flatMap((r) => [r, ...r.querySelectorAll('*')]).filter((e) => getComputedStyle(e).textTransform === 'uppercase').map((e) => e.outerHTML.slice(0, 80)),
    )
    expect(upper, `${route}: no uppercase`).toEqual([])
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  }
  // The tab's sections only: the page frame (Stream.vue) is R4's.
  await check('stream-project-dark', 'main li:has([data-done]), main [data-queue-entry]', 'main section:has([data-done], [data-queue-entry])')
  await check('inbox', 'main li[data-inbox-kind]:not([data-inbox-kind="pause"])', 'main')

  await openRoute(page, baseURL, at('stream-project-history'), size, 'light')
  await at('stream-project-history').ready(page)
  const done = page.locator('main [data-done]')
  expect(await done.count(), 'done rows').toBeGreaterThan(0)
  await expect(done.first()).toBeVisible()
  await expect(page.locator('main [data-heads]').filter({ hasText: 'Done' }).first()).toBeVisible()
})

// quiet: nothing in root (main by default) is uppercase or casts a shadow,
// except inside `skip`. A Nuxt UI ring (an inset or transparent box-shadow)
// draws a border, not a lift.
async function quiet(page: Page, route: string, root = 'main', skip = '') {
  await page.evaluate(() => (document.activeElement as HTMLElement | null)?.blur())
  const found = await page.locator(root).evaluateAll((roots, skip) => {
    const all = roots.flatMap((r) => [r, ...r.querySelectorAll('*')]).filter((e) => !skip || !e.closest(skip))
    const html = (e: Element) => e.outerHTML.slice(0, 80)
    const lift = (e: Element) =>
      getComputedStyle(e)
        .boxShadow.split(/,(?![^(]*\))/)
        .some((p) => p.trim() !== 'none' && !/inset/.test(p) && !/rgba\([^)]*,\s*0\)/.test(p))
    return {
      upper: all.filter((e) => getComputedStyle(e).textTransform === 'uppercase').map(html),
      shadow: all.filter(lift).map(html),
    }
  }, skip)
  expect(found.upper, `${route}: no uppercase`).toEqual([])
  expect(found.shadow, `${route}: no shadow`).toEqual([])
}

// A project's History, Boards and the page frame (R4 of "Desk: the quiet look
// on the Overview, Inbox and project pages"): History's parts and totals are a
// flat list split by 1 px dividers, the board's lane heads are in sentence
// case, and main is quiet.
test('look: project History flat, Boards and frame quiet@1280', async ({ page, baseURL }) => {
  let problems = await openRoute(page, baseURL, at('stream-project-history'), size, 'light')
  await at('stream-project-history').ready(page)
  const border = await token(page, '--border')
  const history = page.locator('[data-project-panel] [data-project-history]')
  await history.locator('[data-project-history-toggle]').click()
  const stats = history.locator('[data-history-stat]')
  await expect(stats).toHaveCount(4)
  await expect(history).toHaveCSS('box-shadow', 'none')
  await expect(history).toHaveCSS('border-left-width', '0px')
  await expect(history).toHaveCSS('border-top', `1px solid ${border}`)
  for (const s of await stats.all()) {
    await expect(s).toHaveCSS('box-shadow', 'none')
    await expect(s).toHaveCSS('border-radius', '0px')
    await expect(s).toHaveCSS('border-left-width', '0px')
    await expect(s).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)')
    await expect(s).toHaveCSS('border-top', `1px solid ${border}`)
  }
  // The headings take the h3 look: 13 px, 600, sentence case.
  const head = history.locator('h3').filter({ hasText: 'Last 30 days' })
  await expect(head).toHaveCSS('font-size', '13px')
  await expect(head).toHaveCSS('text-transform', 'none')
  await quiet(page, 'stream-project-history')
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })

  problems = await openRoute(page, baseURL, at('stream-project-board'), size, 'light')
  await at('stream-project-board').ready(page)
  const heads = page.locator('main [data-column] > header')
  expect(await heads.count(), 'lane heads').toBeGreaterThan(0)
  for (const h of await heads.all()) await expect(h).toHaveCSS('text-transform', 'none')
  const plan = page.locator('main [data-plan]')
  if (await plan.count()) {
    await expect(plan.first()).toHaveCSS('border-radius', '6px')
    await expect(plan.first()).toHaveCSS('border-top-width', '1px')
  }
  await quiet(page, 'stream-project-board')
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
})

// The Timeline (R2 and D15 of "Desk: the quiet look on milestone, issue and
// task pages"), a milestone's and the Overview's: the key, the row labels,
// the wave heads and the axis are 12 px in sentence case; the stripes keep
// their segment tokens and the waiting segment its hatching.
test('look: the Timeline\'s key and labels at 12 px, bars in their colours@1280', async ({ page, baseURL }) => {
  const milestoneTimeline = {
    name: 'stream-milestone-timeline',
    path: '/projects/team-a/shop/milestones/14?tab=timeline',
    ready: (p: Page) => expect(p.locator('main [data-timeline]')).toBeVisible(),
  }
  for (const route of [milestoneTimeline, at('overview-timeline')]) {
    const problems = await openRoute(page, baseURL, route, size, 'light')
    await route.ready(page)
    const timeline = page.locator('main [data-timeline]')
    await expect(timeline.locator('[data-timeline-row]').first()).toBeVisible()
    const key = page.locator('main [data-timeline-key]')
    await expect(key, `${route.name} key`).toHaveCSS('font-size', '12px')
    await expect(key, `${route.name} key`).toHaveCSS('text-transform', 'none')
    const text = await timeline.evaluate((t) => {
      const sizes = (sel: string) => [...t.querySelectorAll(sel)].map((e) => getComputedStyle(e).fontSize)
      return {
        labels: sizes('[data-timeline-row] > :first-child'),
        heads: sizes('[data-wave]'),
        ticks: sizes('[data-axis] span'),
        upper: [...t.querySelectorAll('*')].filter((e) => getComputedStyle(e).textTransform === 'uppercase').length,
      }
    })
    expect(text.labels.length, `${route.name} row labels`).toBeGreaterThan(0)
    for (const s of [...text.labels, ...text.heads, ...text.ticks]) expect(s, `${route.name} label size`).toBe('12px')
    expect(text.upper, `${route.name} uppercase elements`).toBe(0)
    if (route === milestoneTimeline) {
      await expect(timeline.locator('[data-wave]').first()).toHaveCSS('text-transform', 'none')
      await expect(timeline.locator('[data-wave]').first()).toHaveCSS('color', await token(page, '--text-3'))
    }
    for (const kind of ['running', 'waiting']) {
      const seg = timeline.locator(`[data-segment="${kind}"]`).first()
      expect(await seg.evaluate((el) => getComputedStyle(el).borderBottomColor), `${route.name} ${kind} stripe`).toBe(
        await token(page, `--segment-${kind}`),
      )
    }
    const hatch = await timeline.locator('[data-segment="waiting"]').first().evaluate((el) => getComputedStyle(el).backgroundImage)
    expect(hatch, `${route.name} waiting hatched`).toContain('repeating-linear-gradient')
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  }
})

// Decisions, Retrospective and the problem page (R3 and R4 of "Desk: the quiet
// look on milestone, issue and task pages"): main is quiet, and the pause card
// on #284's problem page is a bordered card with 6 px corners and no shadow.
// On the problem page only its thread is checked, without the chat's text box:
// the Cockpit frame around it (%98's, its Expand all switch) and the
// composer (the plans and research milestone) are not this slice's files.
test('look: Decisions, Retrospective and the problem page quiet, the pause card a card@1280', async ({ page, baseURL }) => {
  const decisions = {
    name: 'stream-milestone-decisions',
    path: '/projects/team-a/shop?milestone=14&tab=decisions',
    ready: (p: Page) => expect(p.locator('main [data-decisions] [data-decision]').first()).toBeVisible(),
  }
  const problem = {
    name: 'stream-milestone-problem',
    path: '/projects/team-a/shop/milestones/14/problems/issue-284',
    ready: (p: Page) => expect(p.locator('main [data-pause-card][data-hold="284"]')).toBeVisible(),
  }
  for (const route of [decisions, at('stream-milestone-retrospective'), problem]) {
    const problems = await openRoute(page, baseURL, route, size, 'light')
    await route.ready(page)
    if (route === problem) {
      const pause = page.locator('main [data-pause-card][data-hold="284"]')
      await expect(pause).toHaveCSS('border-top-width', '1px')
      await expect(pause).toHaveCSS('border-top-left-radius', '6px')
      await expect(pause).toHaveCSS('box-shadow', 'none')
    }
    if (route === problem) await quiet(page, route.name, 'main [data-problem-thread]', '.prompt')
    else await quiet(page, route.name)
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  }
})

// The task and issue pages (R5 of "Desk: the quiet look on milestone, issue
// and task pages"): the Agent calls and the log sit flat on the page, without
// a card's corners, shadow or surface; a one-line call row is at most 34 px
// high, and main is quiet on the task and the issue page.
test('look: task calls and logs flat, task and issue pages quiet@1280', async ({ page, baseURL }) => {
  const flat = (sel: string) =>
    page.locator(sel).first().evaluate((el) => {
      const s = getComputedStyle(el)
      return { radius: s.borderTopLeftRadius, shadow: s.boxShadow, background: s.backgroundColor }
    })
  const none = { radius: '0px', shadow: 'none', background: 'rgba(0, 0, 0, 0)' }

  let problems = await openRoute(page, baseURL, at('task-calls'), size, 'light')
  await at('task-calls').ready(page)
  const calls = page.locator('main').getByRole('heading', { name: 'Agent calls', exact: true }).locator('xpath=..')
  const rows = calls.locator('table').first().locator('tbody > tr')
  await expect(rows.first()).toBeVisible()
  // The section, its strips and every box between it and the table.
  const boxes = await calls.evaluate((sec) => {
    const out = [sec, ...sec.children]
    for (let e = sec.querySelector('table')?.parentElement; e && e !== sec; e = e.parentElement) out.push(e)
    return out.map((e) => {
      const s = getComputedStyle(e)
      return { radius: s.borderTopLeftRadius, shadow: s.boxShadow, background: s.backgroundColor }
    })
  })
  for (const b of boxes) expect(b, 'calls without a card').toEqual(none)
  for (const h of await rows.evaluateAll((rs) => rs.map((r) => r.getBoundingClientRect().height))) {
    expect(h, 'one-line call row').toBeLessThanOrEqual(34)
  }
  await quiet(page, 'task-calls')
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })

  problems = await openRoute(page, baseURL, at('task-logs'), size, 'light')
  await at('task-logs').ready(page)
  expect(await flat('main [data-task-logs]'), 'log without a card').toEqual(none)
  await expect(page.locator('main [data-task-logs]')).toHaveCSS('font-size', '12px')
  await quiet(page, 'task-logs')
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })

  for (const name of ['task', 'task-live', 'issue']) {
    problems = await openRoute(page, baseURL, at(name), size, 'light')
    await at(name).ready(page)
    await quiet(page, name)
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  }
})

// The plan pages (R1 of "Desk: the quiet look on plans, Metrics, research and
// dependencies"): the plan list is flat with dense rows and dividers; a plan
// and New plan are quiet, and a plan decision card stays a bordered card with
// 6 px corners and no shadow. plan-wait has no decisions, so the check adds
// one to its view.
test('look: plans flat and quiet, the decision card a card@1280', async ({ page, baseURL }) => {
  let problems = await openRoute(page, baseURL, at('all-plans'), size, 'light')
  await at('all-plans').ready(page)
  const border = await token(page, '--border')
  const none = '0px 0px 0px rgba(0, 0, 0, 0) 0px none'
  const rows = await flatRows(page, 'main [data-plan-row]')
  expect(rows.length, 'plan rows').toBeGreaterThan(1)
  expect(rows.filter((r) => r.divider).length, 'adjacent plan rows').toBeGreaterThan(0)
  for (const r of rows) {
    expect(r.list, 'a plan list without a card').toBe(none)
    expect(r.wrapper, 'a plan section without a box').toBe(none)
    if (r.divider) expect(r.divider, 'a divider').toBe(`1px solid ${border}`)
    expect(r.chrome, `row padding and divider (cells ${r.cells})`).toBeLessThanOrEqual(13.5)
    if (r.oneLine) expect(r.height, `one-line row height (cells ${r.cells})`).toBeLessThanOrEqual(34)
  }
  await quiet(page, 'all-plans')
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })

  const wait = at('plan-waiting')
  const viewPath = '/api/v1/projects/team-a/tools-foo/plans/plan-wait'
  const decision: PlanDecision = {
    id: 'D1',
    title: 'Export format',
    question: 'Which format does the export write?',
    options: ['CSV', 'JSON'],
    recommended: 0,
    why: 'Spreadsheets open CSV.',
    state: 'open',
    version: 1,
    decidedBy: 'planner',
    decidedAt: '2026-12-12T09:00:00Z',
  }
  problems = await openRoute(page, baseURL, { ...wait, path: `${wait.path}?tab=decisions` }, size, 'light')
  await wait.ready(page)
  await page.route((url) => url.pathname === viewPath, (r) =>
    r.fulfill({ status: 200, json: { ...(planAPI['/projects/team-a/tools-foo/plans/plan-wait'] as PlanView), decisions: [decision], decisionsPending: 1 } }),
  )
  await page.reload()
  const card = page.locator('main [data-plan-decision]')
  await expect(card).toBeVisible()
  await expect(card).toHaveCSS('border-top-width', '1px')
  await expect(card).toHaveCSS('border-top-left-radius', '6px')
  await expect(card).toHaveCSS('box-shadow', 'none')
  await quiet(page, 'plan-waiting')
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })

  problems = await openRoute(page, baseURL, at('plan-new'), size, 'light')
  await at('plan-new').ready(page)
  await quiet(page, 'plan-new')
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
})

// Metrics (R2 of "Desk: the quiet look on plans, Metrics, research and
// dependencies"): stat tiles and charts keep their card (D11), 1 px border,
// 6 px corners and no shadow; legends and chart tables are 12 px; main is
// quiet. The project's Metrics tab is the Spend panel: its tiles keep their
// card, its model legend is 12 px, and it has no chart.
test('look: Metrics tiles and charts in flat cards, legends at 12 px@1280', async ({ page, baseURL }) => {
  const cardLook = async (name: string, what: string, card: Locator) => {
    await expect(card, `${name}: a ${what}`).toBeVisible()
    await expect(card, `${name}: the ${what}'s border`).toHaveCSS('border-top-width', '1px')
    await expect(card, `${name}: the ${what}'s corners`).toHaveCSS('border-top-left-radius', '6px')
    await expect(card, `${name}: the ${what} without shadow`).toHaveCSS('box-shadow', 'none')
  }

  let problems = await openRoute(page, baseURL, at('metrics-filtered'), size, 'light')
  await at('metrics-filtered').ready(page)
  await cardLook('metrics-filtered', 'tile', page.locator('main [data-stat-tile]').first())
  await cardLook('metrics-filtered', 'chart', page.locator('main :is(.card[data-chart], [data-chart] .card)').first())
  await expect(page.locator('main [data-chart-legend]').first()).toHaveCSS('font-size', '12px')
  await expect(page.locator('main [data-chart] [role="group"] td').first()).toHaveCSS('font-size', '12px')
  await quiet(page, 'metrics-filtered')
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })

  problems = await openRoute(page, baseURL, at('stream-project-metrics'), size, 'light')
  await at('stream-project-metrics').ready(page)
  await cardLook('stream-project-metrics', 'tile', page.locator('main [data-stat-tile]').first())
  const legend = page.locator('main').getByText('main model', { exact: true }).locator('..')
  if (await legend.count()) await expect(legend.first()).toHaveCSS('font-size', '12px')
  await quiet(page, 'stream-project-metrics')
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
})

// Research, dependencies, sign-in and Not found (R3 of "Desk: the quiet look
// on plans, Metrics, research and dependencies"): the research list is flat,
// its rows split by 1 px dividers; the other pages are quiet. The sign-in has
// no main, so its check scans the body.
test('look: research, dependencies, sign-in and Not found quiet@1280', async ({ page, baseURL }) => {
  let problems = await openRoute(page, baseURL, at('researches'), size, 'light')
  await at('researches').ready(page)
  const border = await token(page, '--border')
  const first = page.locator('main [data-research]').first()
  await expect(first).toHaveCSS('box-shadow', 'none')
  await expect(first).toHaveCSS('border-top-left-radius', '0px')
  const rows = await flatRows(page, 'main [data-research]')
  expect(rows.length, 'research rows').toBeGreaterThan(1)
  for (const r of rows.filter((r) => r.divider)) expect(r.divider, 'a divider').toBe(`1px solid ${border}`)
  expect(rows.filter((r) => r.divider).length, 'adjacent research rows').toBe(rows.length - 1)
  await quiet(page, 'researches')
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })

  for (const name of ['research-new', 'research', 'research-report', 'research-runs', 'research-run', 'sign-in']) {
    problems = await openRoute(page, baseURL, at(name), size, 'light')
    await at(name).ready(page)
    await quiet(page, name, name === 'sign-in' ? 'body' : 'main')
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  }

  // Not found first, then the Dependencies pages with their own answers:
  // the fixtures have no dependencies view.
  const notFound = { ...at('not-found'), features: [...features.features, { name: 'dependencies' as const }] }
  problems = await openRoute(page, baseURL, notFound, size, 'light')
  await notFound.ready(page)
  await quiet(page, 'not-found')
  await page.route('**/api/v1/dependencies*', (r) => r.fulfill({ status: 200, json: dependencies }))
  await page.route('**/api/v1/projects/team-a/shop/dependencies/45', (r) =>
    r.fulfill({ status: 200, json: { row: dependencies.rows.find((x) => x.project === 'shop' && x.mr === 45), project: dependencies.projects[1] } }),
  )
  await page.goto('/dependencies')
  await expect(page.locator('main [data-dependency-open="45"]')).toBeVisible()
  await quiet(page, 'dependencies')
  await page.goto('/projects/team-a/shop/dependencies/45')
  await expect(page.locator('main [data-dependency-eyebrow]')).toBeVisible()
  await quiet(page, 'dependency')
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
})

// The shared widgets (R4 of "Desk: the quiet look on plans, Metrics, research
// and dependencies"): the composer's text box has 6 px corners and no shadow,
// its commands menu is flat with sentence-case heads, and Markdown is quiet
// with code on the 13 px meta size.
test('look: the composer and Markdown quiet@1280', async ({ page, baseURL }) => {
  // A milestone's Cockpit: the chat composer, then (steer without the chat
  // grant) the note composer, which offers the commands on "/".
  const cockpit = at('stream-milestone-cockpit')
  let problems = await openRoute(page, baseURL, cockpit, size, 'light')
  await cockpit.ready(page)
  const frameOf = (composer: Locator) => composer.locator('div[class*="focus-within:ring"]').filter({ has: page.locator('textarea') })
  const chat = page.locator('main .composer.chat')
  await expect(chat.locator('textarea')).toBeVisible()
  await expect(frameOf(chat)).toHaveCSS('border-top-left-radius', '6px')
  await expect(frameOf(chat)).toHaveCSS('box-shadow', 'none')
  await quiet(page, 'stream-milestone-cockpit', 'main .composer')

  await page.route((url) => url.pathname === '/api/v1/projects/team-a/shop/milestones/14', (r) =>
    r.fulfill({ status: 200, json: { ...paymentsMilestone, permissions: { ...paymentsMilestone.permissions!, chat: false } } }),
  )
  await page.reload()
  const note = page.locator('main .composer.note')
  const text = note.locator('textarea')
  await expect(text).toBeVisible()
  await expect(frameOf(note)).toHaveCSS('border-top-left-radius', '6px')
  await expect(frameOf(note)).toHaveCSS('box-shadow', 'none')
  // Typed key by key: the menu opens as a /word is typed.
  await text.pressSequentially('/pi')
  const menu = note.locator('div.absolute').filter({ hasText: 'Commands' })
  await expect(menu).toBeVisible()
  await expect(menu).toHaveCSS('border-top-left-radius', '6px')
  await expect(menu).toHaveCSS('box-shadow', 'none')
  await expect(menu.getByText('Commands', { exact: true })).toHaveCSS('font-size', '12px')
  await quiet(page, 'stream-milestone-cockpit (note)', 'main .composer')
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })

  problems = await openRoute(page, baseURL, at('research-report'), size, 'light')
  await at('research-report').ready(page)
  const md = page.locator('main .md').first()
  await expect(md).toBeVisible()
  const code = md.locator('code').first()
  if (await code.count()) await expect(code).toHaveCSS('font-size', '13px')
  await quiet(page, 'research-report', 'main .md')
  expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
})
