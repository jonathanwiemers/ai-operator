// The live map (docs/specs/desk-live-map.spec.md): one flies by click, wheel
// and keyboard, the address names the card in view, cards come and go with
// the stream, and the list shows the same cards. The stream is a fake
// EventSource, so a check can send a change. The route checks (overflow, axe,
// CSP) of /map are in e2e/desk-routes.spec.ts. Run with npm run e2e.
import { expect, test, type Page } from '@playwright/test'
import type { MapChange, MapSnapshot } from '../src/generated/views'
import { openRoute, widths } from './desk'
import { agentCard, bigMap, map } from './fixtures/map'
import { journeyAt } from './journey'

const m14 = 'team-a/shop/m14'
const card = (page: Page, id: string) => page.locator(`[data-map-card="${id}"]`)
const at = (page: Page) => new URL(page.url()).searchParams.get('at')

async function open(page: Page, baseURL: string | undefined, path: string, size: { width: number; height: number }, snapshot: MapSnapshot = map) {
  await page.addInitScript((first) => {
    const w = window as unknown as { __map: (name: string, data?: unknown) => void }
    const Real = window.EventSource
    class Fake extends EventTarget {
      static CONNECTING = 0
      static OPEN = 1
      static CLOSED = 2
      readyState = 1
      constructor(url: string) {
        super()
        if (!url.endsWith('/map/events')) return new Real(url) as unknown as Fake
        w.__map = (name, data) => this.dispatchEvent(new MessageEvent(name, { data: JSON.stringify(data) }))
        setTimeout(() => {
          this.dispatchEvent(new Event('open'))
          w.__map('map', first)
        })
      }
      close() {
        this.readyState = 2
      }
    }
    ;(window as unknown as { EventSource: unknown }).EventSource = Fake
  }, snapshot)
  const problems = await openRoute(page, baseURL, { name: 'map', path, ready: async () => {} }, size)
  await expect(page.locator('[data-map-card], [data-map-row]').first()).toBeVisible()
  return problems
}
const change = (page: Page, c: Partial<MapChange>) => page.evaluate((data) => (window as unknown as { __map: (n: string, d: unknown) => void }).__map('change', data), { problems: null, ...c })
// covers: the card takes most of the free width or height of the map.
const covers = (page: Page, id: string) =>
  expect
    .poll(async () => {
      const [b, all] = [await card(page, id).boundingBox(), await page.locator('[data-map-canvas]').boundingBox()]
      return !!b && !!all && (b.width > all.width * 0.7 || b.height > all.height * 0.7)
    })
    .toBe(true)

// still is a card's place once the camera has stopped.
async function still(page: Page, id: string) {
  let last = await card(page, id).boundingBox()
  // Two looks between two frames would be the same.
  await page.waitForTimeout(100)
  await expect
    .poll(async () => {
      const before = last
      last = await card(page, id).boundingBox()
      return JSON.stringify(before) === JSON.stringify(last)
    }, { intervals: [150] })
    .toBe(true)
  return last
}

for (const size of widths) {
  test(`a click flies to a card, Back and Escape lead out@${size.width}`, journeyAt(size.width), async ({ page, baseURL }) => {
    const problems = await open(page, baseURL, '/map', size)
    await card(page, m14).locator('[data-map-link]').click({ position: { x: 20, y: 12 } })
    await expect.poll(() => at(page)).toBe(m14)
    await covers(page, m14)
    await card(page, `${m14}/i283`).locator('[data-map-link]').click()
    await expect.poll(() => at(page)).toBe(`${m14}/i283`)
    await covers(page, `${m14}/i283`)
    await expect(card(page, `${m14}/i283`).getByRole('link', { name: 'Open page' })).toHaveAttribute('href', /\/projects\/team-a\/shop\/milestones\/14\/issues\/283/)
    await page.goBack()
    await covers(page, m14)
    await page.keyboard.press('Escape')
    await expect.poll(() => at(page)).toBeNull()
    await expect(card(page, 'team-a/docs')).toBeVisible()
    expect({ ...problems, csp: await page.evaluate(() => (window as unknown as { __cspViolations: string[] }).__cspViolations) }).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  test(`every button in a card takes a click@${size.width}`, journeyAt(size.width), async ({ page, baseURL }) => {
    const mr = map.cards.find((c) => c.kind === 'mergeRequest')!.id
    for (const id of [mr, agentCard.id, `${m14}/i281`, `${m14}/i283`, m14]) {
      await open(page, baseURL, `/map?at=${id}`, size)
      await covers(page, id)
      await still(page, id)
      const buttons = card(page, id).locator('a:not([data-map-link]), button')
      expect(await buttons.count(), id).toBeGreaterThan(0)
      // trial: Playwright checks that the click would reach it, and does not click.
      for (const b of await buttons.all()) await b.click({ trial: true, timeout: 3000 })
    }
    // Beside a button the card itself takes it.
    const beside = await card(page, m14).getByRole('link', { name: 'Open page' }).evaluate((b) => {
      const r = b.parentElement!.getBoundingClientRect()
      return document.elementFromPoint(r.left - 3, r.top + r.height / 2)?.hasAttribute('data-map-link')
    })
    expect(beside).toBe(true)
    await card(page, m14).getByRole('link', { name: 'Open page' }).click()
    await expect(page).toHaveURL(/\/projects\/team-a\/shop\/milestones\/14/)
  })

  test(`cards come and go with the stream, the camera stays@${size.width}`, async ({ page, baseURL }) => {
    await open(page, baseURL, `/map?at=${m14}`, size)
    await covers(page, m14)
    const before = await still(page, `${m14}/i282`)
    await change(page, { cards: [{ ...map.cards.find((c) => c.id === `${m14}/i282`)!, id: `${m14}/i285`, iid: 285, title: 'Added while one looks' }] })
    await expect(card(page, `${m14}/i285`)).toBeVisible()
    await change(page, { gone: [`${m14}/i285`] })
    await expect(card(page, `${m14}/i285`)).toHaveCount(0)
    expect(await card(page, `${m14}/i282`).boundingBox()).toEqual(before)
  })

  test(`an address of a card that is gone opens the one around it@${size.width}`, async ({ page, baseURL }) => {
    await open(page, baseURL, `/map?at=${m14}/i999`, size)
    await covers(page, m14)
    await expect.poll(() => at(page)).toBe(m14)
  })

  test(`N need you goes to the card that waits@${size.width}`, async ({ page, baseURL }) => {
    await open(page, baseURL, '/map', size)
    await page.getByRole('button', { name: '1 needs you' }).click()
    await covers(page, `${m14}/i281`)
    await expect(card(page, `${m14}/i281`)).toContainText('Open page')
  })

  test(`Find leads to a card by its number@${size.width}`, async ({ page, baseURL }) => {
    await open(page, baseURL, '/map', size)
    await page.getByRole('button', { name: 'Find on the map' }).click()
    await page.getByRole('textbox', { name: 'Find on the map' }).fill('284')
    await page.getByRole('option', { name: /#284/ }).click()
    await expect.poll(() => at(page)).toBe(`${m14}/i284`)
    await covers(page, `${m14}/i284`)
  })

  test(`the list has every card, with links to their pages@${size.width}`, async ({ page, baseURL }) => {
    await open(page, baseURL, '/map', size)
    await page.getByRole('link', { name: 'Show as a list' }).click()
    await expect(page.locator('[data-map-row]')).toHaveCount(map.cards.length)
    await expect(page.locator(`[data-map-row="${m14}/i283"]`).getByRole('link')).toHaveAttribute('href', /issues\/283/)
    await expect(page.locator(`[data-map-row="${m14}/i281"]`).getByRole('link', { name: /Needs you/ })).toBeVisible()
    await page.getByRole('button', { name: '1 needs you' }).click()
    await covers(page, `${m14}/i281`)
  })
}

const desktop = widths[2]!

test('the run in view ends: the map goes to its milestone when nothing else is left to see', async ({ page, baseURL }) => {
  await open(page, baseURL, `/map?at=${agentCard.id}`, desktop)
  await covers(page, agentCard.id)
  await still(page, agentCard.id)
  await change(page, { gone: [agentCard.id] })
  await expect.poll(() => at(page)).toBe(m14)
  await covers(page, m14)
})

test('the run in view ends: the camera stays while other cards are in the window', async ({ page, baseURL }) => {
  await open(page, baseURL, `/map?at=${agentCard.id}`, desktop)
  await covers(page, agentCard.id)
  const all = (await page.locator('[data-map-canvas]').boundingBox())!
  await page.mouse.move(all.x + all.width / 2, all.y + all.height / 2)
  for (let i = 0; i < 20 && !(await card(page, m14).count()); i++) await page.mouse.wheel(0, 30)
  const before = await still(page, m14)
  await change(page, { gone: [agentCard.id] })
  await expect(card(page, agentCard.id)).toHaveCount(0)
  await expect.poll(() => at(page)).not.toBe(agentCard.id)
  expect(await still(page, m14)).toEqual(before)
})

test('a card in view stays in view when its place changes', async ({ page, baseURL }) => {
  const id = `${m14}/i283`
  await open(page, baseURL, `/map?at=${id}`, desktop)
  await covers(page, id)
  const before = (await still(page, id))!
  const one = map.cards.find((c) => c.id === id)!
  await change(page, { cards: [1, 2, 3, 4, 5, 6].map((i) => ({ ...one, id: `${m14}/i${300 + i}`, iid: 300 + i })) })
  await expect.poll(async () => page.locator('[data-map-card]').count()).toBeGreaterThan(1)
  const after = (await still(page, id))!
  for (const k of ['x', 'y', 'width'] as const) expect(Math.abs(after[k] - before[k]), k).toBeLessThan(1)
  expect(at(page)).toBe(id)
})

test('Find stays open while the run in view ends, the address catches up after', async ({ page, baseURL }) => {
  await open(page, baseURL, `/map?at=${agentCard.id}`, desktop)
  await covers(page, agentCard.id)
  await page.getByRole('button', { name: 'Find on the map' }).click()
  const field = page.getByRole('textbox', { name: 'Find on the map' })
  await field.fill('28')
  await change(page, { gone: [agentCard.id] })
  await expect(card(page, agentCard.id)).toHaveCount(0)
  await expect(field).toHaveValue('28')
  expect(at(page)).toBe(agentCard.id)
  await page.keyboard.press('Escape')
  await expect(field).toHaveCount(0)
  await expect.poll(() => at(page)).not.toBe(agentCard.id)
})

test('Tab to a card at the edge moves the map, the canvas does not scroll', async ({ page, baseURL }) => {
  await open(page, baseURL, `/map?at=${m14}`, desktop)
  await covers(page, m14)
  const stage = page.locator('[data-map-canvas]')
  for (let i = 0; i < 25; i++) {
    await page.keyboard.press('Tab')
    expect(await stage.evaluate((e) => [e.scrollLeft, e.scrollTop])).toEqual([0, 0])
    const [link, all] = [await page.evaluate(() => (document.activeElement?.matches('[data-map-link]') ? document.activeElement.getBoundingClientRect().toJSON() as DOMRect : null)), (await stage.boundingBox())!]
    if (!link || link.width > all.width - 32 || link.height > all.height - 88) continue
    expect(link.x, 'left edge').toBeGreaterThanOrEqual(all.x)
    expect(link.x + link.width, 'right edge').toBeLessThanOrEqual(all.x + all.width)
  }
})

test('Tab within the card in view keeps it fitted to the window', async ({ page, baseURL }) => {
  await open(page, baseURL, '/map', desktop)
  await card(page, `${m14}/i283`).locator('[data-map-link]').focus()
  await page.keyboard.press('Enter')
  await page.keyboard.press('Tab')
  await covers(page, `${m14}/i283`)
  await still(page, `${m14}/i283`)
  await page.setViewportSize({ width: desktop.width - 200, height: desktop.height - 200 })
  await covers(page, `${m14}/i283`)
  expect(at(page)).toBe(`${m14}/i283`)
})

test('the space beside a button that needs you still opens the card', async ({ page, baseURL }) => {
  await open(page, baseURL, `/map?at=${m14}/i281`, desktop)
  await covers(page, `${m14}/i281`)
  await still(page, `${m14}/i281`)
  const hit = await card(page, `${m14}/i281`).locator('ul').first().evaluate((ul) => {
    const r = ul.getBoundingClientRect()
    return document.elementFromPoint(r.right - 5, r.top + r.height / 2)?.hasAttribute('data-map-link')
  })
  expect(hit).toBe(true)
})

test('a click with a key held opens a tab, this map stays', async ({ page, baseURL, context }) => {
  await open(page, baseURL, '/map', desktop)
  const before = await still(page, m14)
  const tab = context.waitForEvent('page')
  await card(page, `${m14}/i283`).locator('[data-map-link]').click({ modifiers: ['ControlOrMeta'] })
  await tab
  expect(await still(page, m14)).toEqual(before)
})

test('Enter opens a card after a drag, and a mouse without its button drags nothing', async ({ page, baseURL }) => {
  await open(page, baseURL, '/map', desktop)
  const box = (await card(page, m14).boundingBox())!
  await page.mouse.move(box.x + 100, box.y + 20)
  await page.mouse.down()
  await page.mouse.move(box.x + 160, box.y + 60, { steps: 4 })
  // The button goes up where the page does not see it.
  await page.evaluate(() => window.addEventListener('pointerup', (e) => e.stopImmediatePropagation(), { capture: true, once: true }))
  await page.mouse.up()
  const before = await still(page, m14)
  await page.mouse.move(box.x + 300, box.y + 200, { steps: 4 })
  expect(await still(page, m14)).toEqual(before)
  await card(page, m14).locator('[data-map-link]').focus()
  await page.keyboard.press('Enter')
  await expect.poll(() => at(page)).toBe(m14)
})

test('Escape is a step of its own for Back', async ({ page, baseURL }) => {
  await open(page, baseURL, `/map?at=${m14}/i283`, desktop)
  await covers(page, `${m14}/i283`)
  await page.keyboard.press('Escape')
  await expect.poll(() => at(page)).toBe(m14)
  await page.goBack()
  await expect.poll(() => at(page)).toBe(`${m14}/i283`)
})

test('the wheel zooms into the card under the pointer and out again', async ({ page, baseURL }) => {
  await open(page, baseURL, '/map', desktop)
  const box = (await card(page, m14).boundingBox())!
  await page.mouse.move(box.x + box.width / 2, box.y + 20)
  await expect
    .poll(async () => {
      await page.mouse.wheel(0, -120)
      return at(page)
    })
    .toBe(m14)
  await expect
    .poll(async () => {
      await page.mouse.wheel(0, 140)
      return at(page)
    })
    .toBeNull()
})

test('dragging moves the map and is no click', async ({ page, baseURL }) => {
  await open(page, baseURL, '/map', desktop)
  const box = (await card(page, m14).boundingBox())!
  await page.mouse.move(box.x + 30, box.y + 20)
  await page.mouse.down()
  await page.mouse.move(box.x + 90, box.y + 60, { steps: 6 })
  await page.mouse.up()
  const moved = (await card(page, m14).boundingBox())!
  expect(Math.round(moved.x - box.x)).toBe(60)
  expect(Math.round(moved.y - box.y)).toBe(40)
  expect(at(page)).toBeNull()
})

test('dragging from a button moves the map and does not follow it', async ({ page, baseURL }) => {
  await open(page, baseURL, `/map?at=${m14}`, desktop)
  await covers(page, m14)
  const before = await still(page, m14)
  const button = (await card(page, m14).getByRole('link', { name: 'Open page' }).boundingBox())!
  await page.mouse.move(button.x + 10, button.y + button.height / 2)
  await page.mouse.down()
  await page.mouse.move(button.x - 50, button.y + button.height / 2 + 40, { steps: 6 })
  await page.mouse.up()
  const after = (await card(page, m14).boundingBox())!
  expect(Math.round(after.x - before!.x)).toBe(-60)
  expect(Math.round(after.y - before!.y)).toBe(40)
  // The page of the milestone, had the button been followed, takes a moment.
  await page.waitForLoadState('networkidle')
  await still(page, m14)
  expect(new URL(page.url()).pathname).toBe('/map')
})

test('a hand that shakes a little still clicks', async ({ page, baseURL }) => {
  await open(page, baseURL, '/map', desktop)
  const box = (await card(page, m14).boundingBox())!
  await page.mouse.move(box.x + 30, box.y + 20)
  await page.mouse.down()
  for (const x of [31, 32, 33, 32, 31]) await page.mouse.move(box.x + x, box.y + 20)
  await page.mouse.up()
  await covers(page, m14)
})

test('a second press on a connected card still lands on it', async ({ page, baseURL }) => {
  const [from, to] = [`${m14}/i283`, `${m14}/i282`]
  await open(page, baseURL, `/map?at=${from}`, desktop)
  await covers(page, from)
  await still(page, from)
  const button = card(page, from).locator('[data-map-connected]').getByRole('link', { name: /#282/ }).first()
  const box = (await button.boundingBox())!
  const [x, y] = [box.x + box.width / 2, box.y + box.height / 2]
  // The clock stands, so the second press comes while the camera is on its way
  // and the button still under the pointer.
  await page.clock.install()
  await page.clock.pauseAt(Date.now() + 60_000)
  await page.mouse.click(x, y)
  await expect.poll(() => at(page)).toBe(to)
  await page.clock.runFor(60)
  expect((await button.boundingBox())!.x).not.toBe(box.x)
  await page.mouse.click(x, y)
  await page.clock.resume()
  await covers(page, to)
  expect(at(page)).toBe(to)
})

test('the keyboard: arrows go from card to card, Enter flies, 0 shows the whole map', async ({ page, baseURL }) => {
  await open(page, baseURL, '/map', desktop)
  await card(page, 'team-a/shop').locator('[data-map-link]').focus()
  await page.keyboard.press('ArrowDown')
  await expect(card(page, m14).locator('[data-map-link]')).toBeFocused()
  await page.keyboard.press('Enter')
  await covers(page, m14)
  await page.keyboard.press('0')
  await expect.poll(() => at(page)).toBeNull()
})

test('reduced motion: the map jumps', async ({ page, baseURL }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await open(page, baseURL, '/map', desktop)
  await card(page, m14).locator('[data-map-link]').click({ position: { x: 20, y: 12 } })
  await expect(page).toHaveURL(/at=/)
  await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))))
  const all = (await page.locator('[data-map-canvas]').boundingBox())!
  expect((await card(page, m14).boundingBox())!.height).toBeGreaterThan(all.height * 0.7)
})

test('what runs is a circle beside its milestone, tied to its issue', async ({ page, baseURL }) => {
  await open(page, baseURL, '/map', desktop)
  const [agent, milestone] = [(await card(page, agentCard.id).boundingBox())!, (await card(page, m14).boundingBox())!]
  expect(Math.round(agent.width)).toBe(Math.round(agent.height))
  expect(agent.x).toBeGreaterThan(milestone.x + milestone.width)
  await expect(page.locator('[data-map-line="on"]')).toHaveCount(2)
  await card(page, agentCard.id).locator('[data-map-link]').click()
  await covers(page, agentCard.id)
  await expect(card(page, agentCard.id)).toContainText('Implementer')
  // The run ends while one looks at it: the address goes on to what is there.
  await change(page, { gone: [agentCard.id], goneLinks: map.links.filter((l) => l.from === agentCard.id) })
  await expect(card(page, agentCard.id)).toHaveCount(0)
  await expect(page.locator('[data-map-line="on"]')).toHaveCount(0)
})

test('400 cards: the far ones are drawn small, not left out', async ({ page, baseURL }) => {
  await open(page, baseURL, '/map', desktop, bigMap(400))
  await expect(card(page, 'team-a/shop-18')).toBeVisible()
  await expect(card(page, 'team-a/shop-0/m1')).toBeVisible()
  expect(await page.locator('[data-map-card]').count()).toBeLessThanOrEqual(400)
  await card(page, 'team-a/shop-18').locator('[data-map-link]').click()
  await covers(page, 'team-a/shop-18')
})
