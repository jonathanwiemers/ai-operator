// The live map (docs/specs/desk-live-map.spec.md): one flies by click, wheel
// and keyboard, the address names the card in view, cards come and go with
// the stream, and the list shows the same cards. The stream is a fake
// EventSource, so a check can send a change. The route checks (overflow, axe,
// CSP) of /map are in e2e/desk-routes.spec.ts. Run with npm run e2e.
import { expect, test, type Page } from '@playwright/test'
import { a11yViolations, widths } from './desk'
import { agentCard, bigMap, busyMap, map } from './fixtures/map'
import { journeyAt } from './journey'
import { at, card, change, covers, open, still } from './live-map'

const m14 = 'team-a/shop/m14'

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

// turns: the ring of an agent moves.
const turns = (page: Page) => page.locator('[data-map-ring]').first().evaluate((e) => e.getAnimations({ subtree: true }).some((a) => a.playState === 'running'))

test('the ring of an agent turns, by its transform alone', async ({ page, baseURL }) => {
  await open(page, baseURL, '/map', desktop)
  await expect(page.locator('[data-map-ring]')).toHaveCount(1)
  expect(await turns(page)).toBe(true)
  const moved = await page.locator('[data-map-ring]').evaluate((e) => e.getAnimations({ subtree: true }).flatMap((a) => (a.effect as KeyframeEffect).getKeyframes().flatMap((k) => Object.keys(k).filter((x) => !['offset', 'computedOffset', 'easing', 'composite'].includes(x)))))
  expect([...new Set(moved)]).toEqual(['transform'])
})

test('reduced motion: the map jumps', async ({ page, baseURL }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await open(page, baseURL, '/map', desktop)
  // The ring of an agent stands still.
  await expect(page.locator('[data-map-ring]')).toHaveCount(1)
  expect(await turns(page)).toBe(false)
  await card(page, m14).locator('[data-map-link]').click({ position: { x: 20, y: 12 } })
  await expect(page).toHaveURL(/at=/)
  await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))))
  const all = (await page.locator('[data-map-canvas]').boundingBox())!
  expect((await card(page, m14).boundingBox())!.width).toBeGreaterThan(all.width * 0.7)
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

test('400 cards: a zoom stays smooth', async ({ page, baseURL }) => {
  await open(page, baseURL, '/map', desktop, bigMap(400))
  await still(page, 'team-a/shop-0/m1')
  // Twice the time of a frame at 60 Hz, since a busy runner drops some.
  const median = await page.locator('[data-map-canvas]').evaluate(async (c) => {
    const b = c.getBoundingClientRect()
    const took: number[] = []
    let last = 0
    for (let i = 0; i < 80; i++) {
      const at = await new Promise<number>((r) => requestAnimationFrame(r))
      if (last) took.push(at - last)
      last = at
      c.dispatchEvent(new WheelEvent('wheel', { bubbles: true, cancelable: true, deltaY: i < 40 ? -60 : 60, clientX: b.x + b.width / 3, clientY: b.y + b.height / 3 }))
    }
    return took.sort((x, y) => x - y)[took.length >> 1]!
  })
  expect(median).toBeLessThan(34)
})

// The look (docs/specs/desk-live-map.spec.md, "The look").
const looks = [{ width: 375, height: 812 }, { width: 1440, height: 900 }]
for (const size of looks) {
  for (const merged of [3, 40]) {
    test(`a merged issue opens by a click and a key with its milestone in the window, ${merged} merged@${size.width}`, async ({ page, baseURL }) => {
      await open(page, baseURL, '/map', size, busyMap(merged))
      await card(page, m14).locator('[data-map-link]').click({ position: { x: 20, y: 8 } })
      await expect.poll(() => at(page)).toBe(m14)
      await covers(page, m14)
      await still(page, m14)
      // Every card in it is a target of 24 by 24 px or none at all, and no two
      // of them overlap.
      const links = await page.locator(`[data-map-card^="${m14}/i13"] [data-map-link]`).evaluateAll((all) => all.map((e) => e.getBoundingClientRect().toJSON() as DOMRect))
      expect(links.length).toBeGreaterThanOrEqual(merged)
      for (const l of links) expect(Math.min(l.width, l.height)).toBeGreaterThanOrEqual(24)
      for (const [i, a] of links.entries()) for (const b of links.slice(i + 1)) expect(a.x < b.right - 0.1 && b.x < a.right - 0.1 && a.y < b.bottom - 0.1 && b.y < a.bottom - 0.1).toBe(false)
      const [first, last] = [`${m14}/i1300`, `${m14}/i${1300 + merged - 1}`]
      // The camera flies there: the page is not loaded again.
      await page.evaluate(() => void ((window as unknown as { __same: boolean }).__same = true))
      await card(page, last).locator('[data-map-link]').click()
      await expect.poll(() => at(page)).toBe(last)
      await covers(page, last)
      await expect(card(page, last)).toContainText('Open page')
      expect(await page.evaluate(() => (window as unknown as { __same?: boolean }).__same)).toBe(true)
      await page.keyboard.press('Escape')
      await expect.poll(() => at(page)).toBe(m14)
      await still(page, m14)
      await card(page, first).locator('[data-map-link]').focus()
      await page.keyboard.press('Enter')
      await expect.poll(() => at(page)).toBe(first)
      await covers(page, first)
    })
  }

  test(`what is too small to hit is no target, and its milestone stands for it@${size.width}`, async ({ page, baseURL }) => {
    await open(page, baseURL, '/map', size, busyMap(40))
    await still(page, m14)
    // On a phone the milestone nearly fills the window with the whole map.
    if (size.width < 760) for (let i = 0; i < 3; i++) await page.keyboard.press('-')
    await still(page, m14)
    const line = card(page, `${m14}/i1300`)
    await expect(line).toHaveAttribute('aria-hidden', 'true')
    await expect(line.locator('a, button')).toHaveCount(0)
    const b = (await line.boundingBox())!
    expect(b.height).toBeLessThan(24)
    await page.mouse.click(b.x + b.width / 2, b.y + b.height / 2)
    await expect.poll(() => at(page)).toBe(m14)
    for (const l of await page.locator('[data-map-card]:not([aria-hidden]) [data-map-link]').evaluateAll((all) => all.map((e) => e.getBoundingClientRect().toJSON() as DOMRect))) expect(Math.min(l.width, l.height)).toBeGreaterThanOrEqual(23.9)
  })

  test(`a focused card that gets too small hands the focus to its milestone@${size.width}`, async ({ page, baseURL }) => {
    await open(page, baseURL, `/map?at=${m14}`, size, busyMap(40))
    await still(page, m14)
    await card(page, `${m14}/i1310`).locator('[data-map-link]').focus()
    await page.keyboard.press('-')
    await page.keyboard.press('-')
    await page.keyboard.press('-')
    await expect(card(page, m14).locator('[data-map-link]')).toBeFocused()
    await page.keyboard.press('Enter')
    await expect.poll(() => at(page)).toBe(m14)
  })

  test(`the type has the same size at every zoom@${size.width}`, async ({ page, baseURL }) => {
    await open(page, baseURL, `/map?at=${m14}`, size, busyMap(3))
    const sizes = () => page.locator(`[data-map-card="${m14}"], [data-map-card^="${m14}/i13"]`).evaluateAll((cards) => {
      const px = new Set<string>()
      for (const c of cards) {
        const text = document.createTreeWalker(c, NodeFilter.SHOW_TEXT)
        while (text.nextNode()) if (text.currentNode.textContent?.trim()) px.add(getComputedStyle(text.currentNode.parentElement!).fontSize)
      }
      return [...px].map(parseFloat).sort((a, b) => a - b)
    })
    // Details, text and titles, 15 px on the closest step; one up on a phone.
    const up = size.width < 760 ? 1 : 0
    const known = [11, 12, 14, 15].map((v) => v + up)
    await still(page, m14)
    const far = await sizes()
    await page.goto(`/map?at=${m14}/i1364`)
    await covers(page, `${m14}/i1364`)
    await still(page, `${m14}/i1364`)
    const close = await sizes()
    for (const px of [...far, ...close]) expect(known).toContain(px)
    expect(far).toContain(11 + up)
    expect(close).toContain(11 + up)
  })

  test(`a card is as high as what it says, in the middle of the window@${size.width}`, async ({ page, baseURL }) => {
    const id = `${m14}/i1365`
    await open(page, baseURL, `/map?at=${id}`, size, busyMap(3))
    await covers(page, id)
    await still(page, id)
    const { below, top, bottom, free } = await card(page, id).evaluate((c) => {
      const r = c.getBoundingClientRect()
      const texts = [...c.querySelectorAll('[data-map-paper] *')].map((e) => e.getBoundingClientRect()).filter((x) => x.height && x.x < r.right)
      const canvas = c.closest('[data-map-canvas]')!.getBoundingClientRect()
      return { below: r.bottom - Math.max(...texts.map((x) => x.bottom)), top: r.y, bottom: r.bottom, free: canvas }
    })
    expect(below).toBeGreaterThan(4)
    expect(below).toBeLessThan(20)
    expect(top).toBeGreaterThan(free.y + 60)
    expect(bottom).toBeLessThan(free.y + free.height)
    // The lines end at the paper too, and a click below it is not on the card.
    await page.mouse.click((await card(page, id).boundingBox())!.x + 30, bottom + 4)
    await expect.poll(() => at(page)).not.toBe(id)
  })

  test(`an issue in view keeps its place, and gets the new one when you leave@${size.width}`, async ({ page, baseURL }) => {
    const id = `${m14}/i1364`
    const snapshot = busyMap(3)
    await open(page, baseURL, `/map?at=${id}`, size, snapshot)
    await covers(page, id)
    const before = (await still(page, id))!
    const one = snapshot.cards.find((c) => c.id === id)!
    await change(page, {
      cards: [
        { ...one, state: 'done', issueInfo: { state: 'merged', mergeRequestIID: 1721 } },
        { ...snapshot.cards.find((c) => c.id === `${m14}/i1366`)!, id: `${m14}/i1399`, iid: 1399, title: 'Added meanwhile' },
      ],
    })
    await expect(card(page, id)).toContainText('Merged')
    const after = (await still(page, id))!
    for (const k of ['x', 'y', 'width'] as const) expect(Math.abs(after[k] - before[k]), k).toBeLessThan(1)
    await expect(card(page, `${m14}/i1399`)).toHaveCount(0)
    await page.keyboard.press('Escape')
    await covers(page, m14)
    await expect(card(page, `${m14}/i1399`)).toBeVisible()
    await expect(card(page, id).locator('[data-form]')).toHaveAttribute('data-form', 'line')
  })

  for (const colorScheme of ['light', 'dark'] as const) {
    test(`axe on a milestone, an issue and an agent, ${colorScheme}@${size.width}`, async ({ page, baseURL }) => {
      await page.emulateMedia({ colorScheme })
      await open(page, baseURL, `/map?at=${m14}`, size, busyMap(40))
      for (const id of [m14, `${m14}/i1364`, `${m14}/i1365`, `${m14}/i1364/agent`, `${m14}/r2`]) {
        await page.goto(`/map?at=${id}`)
        await covers(page, id)
        await still(page, id)
        expect(await a11yViolations(page), id).toEqual([])
      }
    })
  }
}

test('turning a phone keeps the card in view', async ({ page, baseURL }) => {
  const id = `${m14}/i1366`
  await open(page, baseURL, `/map?at=${id}`, { width: 390, height: 844 }, busyMap(12))
  await covers(page, id)
  await still(page, id)
  await page.setViewportSize({ width: 844, height: 390 })
  await covers(page, id)
  expect(at(page)).toBe(id)
  await page.setViewportSize({ width: 390, height: 844 })
  await covers(page, id)
  expect(at(page)).toBe(id)
})

test('places kept by another version are laid out anew', async ({ page, baseURL }) => {
  await page.addInitScript(() => {
    localStorage.setItem('desk-map-wide', JSON.stringify({ columns: 3, slots: { cells: { 'team-a/shop/m14': 7 } } }))
    localStorage.setItem('desk-map-tall', '{')
  })
  const problems = await open(page, baseURL, '/map', desktop)
  await expect(card(page, m14)).toBeVisible()
  expect(problems.pageErrors).toEqual([])
  expect(JSON.parse((await page.evaluate(() => localStorage.getItem('desk-map-wide')))!)).toMatchObject({ v: 2 })
})

test('no card comes and goes once the camera is still', async ({ page, baseURL }) => {
  // Here the place of #1364 reaches into the window and its paper does not.
  const id = `${m14}/i1300`
  await open(page, baseURL, `/map?at=${id}`, { width: 768, height: 1024 }, busyMap(40))
  await covers(page, id)
  await still(page, id)
  const changes = await page.locator('[data-map-canvas]').evaluate(async (c) => {
    let n = 0
    const seen = new MutationObserver((all) => (n += all.filter((m) => m.type === 'childList' && m.target === c).length))
    seen.observe(c, { childList: true })
    await new Promise((r) => setTimeout(r, 500))
    seen.disconnect()
    return n
  })
  expect(changes).toBe(0)
})
