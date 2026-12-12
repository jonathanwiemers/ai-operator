// Browser checks of the Desk's quiet look (docs/specs/desk-quiet-look.spec.md):
// the page body on the card surface, flat stat tiles with 6 px corners, the
// 20 px page title and dense table rows. The page milestones of the series
// add their pages' look here. Shared routes and helpers are in e2e/desk.ts.
import { expect, test, type Page } from '@playwright/test'
import { openRoute, routes } from './desk'
import { journeyAt } from './journey'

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
  // Dense rows. At 1280 px, with the rail and Now & next beside it, the
  // table's ten fixed columns leave the title column a few px wide, so the
  // fixtures' titles wrap (the column widths are the milestone pages' work,
  // steering log of docs/specs/desk-quiet-look.spec.md). So the check takes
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
