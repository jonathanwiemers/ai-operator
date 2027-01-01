// The live map (docs/specs/desk-live-map.spec.md): one flies by click, wheel
// and keyboard, the address names the card in view, cards come and go with
// the stream, and the list shows the same cards. The stream is a fake
// EventSource, so a check can send a change. The panel beside it has its own
// checks (map-panel.spec.ts), and the route checks (overflow, axe,
// CSP) of /map are in e2e/desk-routes.spec.ts. Run with npm run e2e.
import { expect, test, type Locator, type Page } from '@playwright/test'
import type { MapCard, MapSnapshot, StateRun } from '../src/generated/views'
import { a11yViolations, toneOf, widths } from './desk'
import { pipelineJobs } from './fixtures/ciJobs'
import { ago } from './fixtures/clock'
import { besideAgent, besideCard, besideMap, besideMerge, bigMap, busyMap, crowd, map, mapBeside, quietMap } from './fixtures/map'
import { journeyAt } from './journey'
import { at, bring, card, change, covers, open, still, zoomOut } from './live-map'

const m14 = 'team-a/shop/m14'

// unfold shows the merged issues of the milestone in view, of which more than six are
// one line. It does so with the keyboard: what gets the focus from there comes into view.
async function unfold(page: Page) {
  const fold = page.locator('[data-map-fold]')
  await fold.press('Enter')
  await expect(fold).toHaveAttribute('aria-expanded', 'true')
  await still(page, m14)
}

for (const size of widths) {
  test(`a click flies to a card, Back and Escape lead out@${size.width}`, journeyAt(size.width), async ({ page, baseURL }) => {
    const problems = await open(page, baseURL, '/map', size)
    await card(page, m14).locator('[data-map-link]').click({ position: { x: 20, y: 12 } })
    await expect.poll(() => at(page)).toBe(m14)
    await covers(page, m14)
    if (size.width < 760) await bring(page, `${m14}/i283`)
    await card(page, `${m14}/i283`).locator('[data-map-link]').click()
    await expect.poll(() => at(page)).toBe(`${m14}/i283`)
    await covers(page, `${m14}/i283`)
    await expect(card(page, `${m14}/i283`).locator('[data-map-open]')).toHaveAttribute('href', `/map?at=${m14}/i283&page=1`)
    await page.goBack()
    await covers(page, m14)
    await page.keyboard.press('Escape')
    await expect.poll(() => at(page)).toBeNull()
    await expect(card(page, 'team-a/docs')).toBeVisible()
    expect({ ...problems, csp: await page.evaluate(() => (window as unknown as { __cspViolations: string[] }).__cspViolations) }).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  test(`every button in a card takes a click@${size.width}`, journeyAt(size.width), async ({ page, baseURL }) => {
    const mr = mapBeside.cards.find((c) => c.kind === 'mergeRequest')!.id
    for (const id of [mr, besideCard.id, `${m14}/i281`, `${m14}/i283`, m14]) {
      await open(page, baseURL, `/map?at=${id}`, size, mapBeside)
      await covers(page, id)
      await still(page, id)
      const buttons = card(page, id).locator('a:not([data-map-link]), button')
      expect(await buttons.count(), id).toBeGreaterThan(0)
      // trial: Playwright checks that the click would reach it, and does not click.
      for (const b of await buttons.all()) await b.click({ trial: true, timeout: 3000 })
    }
    // Beside a button the card itself takes it.
    const beside = await card(page, m14).locator('[data-map-open]').evaluate((b) => {
      const r = b.parentElement!.getBoundingClientRect()
      return document.elementFromPoint(r.left - 3, r.top + r.height / 2)?.hasAttribute('data-map-link')
    })
    expect(beside).toBe(true)
    await card(page, m14).locator('[data-map-open]').click()
    await expect(page.locator('[data-map-page]')).toHaveAttribute('data-map-page', m14)
  })

  test(`cards come and go with the stream, the camera stays@${size.width}`, async ({ page, baseURL }) => {
    await open(page, baseURL, `/map?at=${m14}`, size)
    await covers(page, m14)
    const before = await still(page, `${m14}/i282`)
    await change(page, { cards: [{ ...map.cards.find((c) => c.id === `${m14}/i283`)!, id: `${m14}/i285`, iid: 285, title: 'Added while one looks' }] })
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

  test(`Back from the list to a card that is gone corrects the address@${size.width}`, async ({ page, baseURL }) => {
    await open(page, baseURL, `/map?at=${m14}/i283`, size)
    await covers(page, `${m14}/i283`)
    await page.getByRole('link', { name: 'Show as a list' }).click()
    await expect(page.locator(`[data-map-row="${m14}/i283"]`)).toBeVisible()
    await change(page, { gone: [`${m14}/i283`] })
    await page.goBack()
    await covers(page, m14)
    await expect.poll(() => at(page)).toBe(m14)
  })

  test(`N need you goes to the card that waits@${size.width}`, async ({ page, baseURL }) => {
    await open(page, baseURL, '/map', size)
    await page.getByRole('button', { name: '1 needs you' }).click()
    await covers(page, `${m14}/i281`)
    // On a phone the button to its page is in the bar below. Below the column's width the
    // panel lies over the map, which is hidden for a screen reader until it closes.
    await expect(page.getByRole('link', { name: 'Open Support refunds through the payment provider', includeHidden: true }).first()).toBeVisible()
  })

  test(`Find leads to a card by its number@${size.width}`, async ({ page, baseURL }) => {
    await open(page, baseURL, '/map', size)
    await page.getByRole('button', { name: 'Find on the map' }).click()
    await page.getByRole('textbox', { name: 'Find on the map' }).fill('284')
    await page.getByRole('option', { name: /#284/ }).click()
    await expect.poll(() => at(page)).toBe(`${m14}/i284`)
    await covers(page, `${m14}/i284`)
  })

  test(`the list has every card, an issue at work with all that works on it in one row, with links to their pages@${size.width}`, async ({ page, baseURL }) => {
    await open(page, baseURL, '/map', size)
    await page.getByRole('link', { name: 'Show as a list' }).click()
    // The agent of #282, and the merge request and the pipeline of #281.
    await expect(page.locator('[data-map-row]')).toHaveCount(map.cards.length - 3)
    await expect(page.locator(`[data-map-row="${m14}/i282"]`)).toContainText('go test ./internal/payments')
    await expect(page.locator(`[data-map-row="${m14}/i283"]`).getByRole('link').first()).toHaveAttribute('href', /issues\/283/)
    await expect(page.locator(`[data-map-row="${m14}/i281"]`).getByRole('link', { name: /Needs you/ })).toBeVisible()
    // From the list the panel opens beside it.
    await page.getByRole('button', { name: '1 needs you' }).click()
    await expect(page.locator('[data-map-panel]')).toHaveAttribute('data-map-panel-card', `${m14}/i281`)
    await expect(page.locator('[data-map-row]').first()).toBeAttached()
  })
}

const desktop = widths[2]!

// colour is a colour of style.css as the browser says it.
const colour = (page: Page, name: string) =>
  page.evaluate((v) => {
    const el = document.body.appendChild(document.createElement('span'))
    el.style.color = `var(${v})`
    const said = getComputedStyle(el).color
    el.remove()
    return said
  }, name)

// withRun is the map with an agent beside the milestone and the issue at work in state r.
const withRun = (r: Partial<StateRun> & Pick<StateRun, 'state'>): MapSnapshot => {
  const run: StateRun = { issueIID: 282, milestoneIID: 14, task: besideCard.agentInfo!.task!, ...r }
  return {
    ...mapBeside,
    cards: mapBeside.cards.map((c) => {
      if (c.id === besideCard.id) return { ...c, state: r.state === 'working' ? 'running' : r.state, agentInfo: { ...c.agentInfo!, run, activity: undefined } }
      if (c.id === `${m14}/i282`) return { ...c, state: r.state === 'working' ? 'running' : r.state, issueInfo: { ...c.issueInfo!, work: { state: r.state, runs: 1, run } } }
      return c
    }),
  }
}
const runs = [
  { run: { state: 'working' as const, since: ago(12), step: '3 run implementer', progressAt: ago(1 / 3) }, word: 'Working', tone: 'progress', line: 'For 12m · implementing · active 20s ago', says: 'The agent is implementing for 12m' },
  { run: { state: 'slow' as const, since: ago(12), command: true, progressAt: ago(1 / 3) }, word: 'Slow', tone: 'progress', line: 'One command for 12m · active 20s ago', says: 'One command for 12m · active 20s ago' },
  { run: { state: 'overdue' as const, since: ago(16), command: true, action: 'looks' as const }, word: 'Overdue', tone: 'danger', line: 'One command for 16m · the pilot looks at it', says: 'One command for 16m · the pilot looks at it' },
]
for (const { run, word, tone, line, says } of runs) {
  test(`an agent and an issue at work are ${word}, on the map and in the list`, async ({ page, baseURL }) => {
    const snapshot = withRun(run)
    await open(page, baseURL, `/map?at=${besideCard.id}`, desktop, snapshot)
    await covers(page, besideCard.id)
    await expect(card(page, besideCard.id)).toContainText(line)
    // The edge says that it works; any other state is a word too.
    if (word !== 'Working') await expect(card(page, besideCard.id).getByText(word, { exact: true })).toHaveCSS('color', await toneOf(page, tone))
    if (tone === 'progress') await expect(card(page, besideCard.id).locator('article')).toHaveCSS('border-top-color', await colour(page, '--map-run'))
    await expect(card(page, besideCard.id).locator('[data-map-link]')).toHaveAttribute('aria-label', new RegExp(`, ${word}$`))
    // The issue says it in words of its own, and has the colour in its band.
    const issue = `${m14}/i282`
    await page.goto(`/map?at=${issue}`)
    await covers(page, issue)
    await expect(card(page, issue).locator('[data-map-now]')).toHaveText(says)
    await expect(card(page, issue).locator('[data-map-state]')).toHaveText(word)
    await expect(card(page, issue).locator('[data-map-work-head]')).toHaveCSS('background-color', await colour(page, tone === 'progress' ? '--map-run' : '--map-stuck'))
    await page.goto('/map?view=list')
    for (const [id, text] of [[besideCard.id, line], [issue, says]] as const) {
      const row = page.locator(`[data-map-row="${id}"]`)
      await expect(row).toContainText(text)
      await expect(row.getByText(word, { exact: true })).toHaveCSS('color', await toneOf(page, tone))
    }
  })
}

test('a project that needs you is orange with the word, on the map and in the list', async ({ page, baseURL }) => {
  const id = 'team-a/shop'
  const snapshot: MapSnapshot = {
    ...map,
    cards: map.cards.map((c) => (c.id === id ? { ...c, state: 'needsYou', projectInfo: { ...c.projectInfo!, state: { state: 'needsYou', needs: { count: 1, issueIID: 281, since: ago(45) } } } } : c)),
  }
  await open(page, baseURL, '/map', desktop, snapshot)
  await expect(card(page, id).locator('[data-map-link]')).toHaveAttribute('aria-label', /, Needs you$/)
  await expect(card(page, id).locator('article')).toHaveCSS('background-color', await colour(page, '--accent-2'))
  // The word replaces its dot; the milestone around the question keeps one.
  await expect(card(page, id).locator('[data-map-marked]')).toHaveCount(0)
  await expect(card(page, m14).locator('[data-map-marked]')).toHaveCount(1)
  // Still one thing to visit.
  await expect(page.getByRole('button', { name: '1 needs you' })).toBeVisible()
  await page.goto('/map?view=list')
  const row = page.locator(`[data-map-row="${id}"]`)
  await expect(row.getByText('Needs you', { exact: true }).first()).toHaveCSS('color', await toneOf(page, 'warning'))
  await expect(row).toContainText('Needs you: 1 · #281 for 45m')
})

test('the run in view ends: the map goes to its milestone when nothing else is left to see', async ({ page, baseURL }) => {
  await open(page, baseURL, `/map?at=${besideCard.id}`, desktop, mapBeside)
  await covers(page, besideCard.id)
  await still(page, besideCard.id)
  await change(page, { gone: [besideCard.id] })
  await expect.poll(() => at(page)).toBe(m14)
  await covers(page, m14)
})

test('the run in view ends: the camera stays while other cards are in the window', async ({ page, baseURL }) => {
  await open(page, baseURL, `/map?at=${besideCard.id}`, desktop, mapBeside)
  await covers(page, besideCard.id)
  const all = (await page.locator('[data-map-canvas]').boundingBox())!
  await page.mouse.move(all.x + all.width / 2, all.y + all.height / 2)
  for (let i = 0; i < 20 && !(await card(page, m14).count()); i++) await page.mouse.wheel(0, 30)
  const before = await still(page, m14)
  await change(page, { gone: [besideCard.id] })
  await expect(card(page, besideCard.id)).toHaveCount(0)
  await expect.poll(() => at(page)).not.toBe(besideCard.id)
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
  await open(page, baseURL, `/map?at=${besideCard.id}`, desktop, mapBeside)
  await covers(page, besideCard.id)
  await page.getByRole('button', { name: 'Find on the map' }).click()
  const field = page.getByRole('textbox', { name: 'Find on the map' })
  await field.fill('28')
  await change(page, { gone: [besideCard.id] })
  await expect(card(page, besideCard.id)).toHaveCount(0)
  await expect(field).toHaveValue('28')
  expect(at(page)).toBe(besideCard.id)
  await page.keyboard.press('Escape')
  await expect(field).toHaveCount(0)
  await expect.poll(() => at(page)).not.toBe(besideCard.id)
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
  // Its own buttons come once there is room for them.
  await covers(page, `${m14}/i283`)
  await still(page, `${m14}/i283`)
  await page.keyboard.press('Tab')
  expect(await card(page, `${m14}/i283`).evaluate((e) => e.contains(document.activeElement))).toBe(true)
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
  const button = (await card(page, m14).locator('[data-map-open]').boundingBox())!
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

test('while one zooms, bars and words keep to their card, and it to its place', async ({ page, baseURL }) => {
  const snapshot = besideMap(3)
  const agent = besideAgent
  await open(page, baseURL, '/map', desktop, snapshot)
  await still(page, agent)
  const circles = snapshot.cards.filter((c) => c.kind === 'agent' || c.kind === 'pipeline').map((c) => c.id)
  // The worst of every frame of a zoom: how far the words of a circle are from
  // its middle, and the bar from the milestone's edge,
  // which are 2.258 % of its width apart, in pixels. row is how far a single row
  // of words is from the middle of its card, and flat how much lower than its
  // width asks for the tile of the merge request is.
  const zoom = (by: number) =>
    page.locator('[data-map-canvas]').evaluate(async (canvas, { by, circles, agent, milestone, merge }) => {
      const cardOf = (id: string) => canvas.querySelector<HTMLElement>(`[data-map-card="${CSS.escape(id)}"]`)
      const b = cardOf(agent)!.getBoundingClientRect()
      const [x, y] = [b.x + b.width / 2, b.y + b.height / 2]
      const worst = { words: 0, bar: 0, row: 0, flat: 0, grew: 0, seen: 0, bars: 0, rows: 0, tiles: 0 }
      let shape = 0
      for (let i = 0; i < 40; i++) {
        canvas.dispatchEvent(new WheelEvent('wheel', { deltaY: by, clientX: x, clientY: y, bubbles: true, cancelable: true }))
        await new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)))
        const bar = cardOf(milestone)?.querySelector('[data-map-bar]')?.getBoundingClientRect()
        const sheet = cardOf(milestone)?.getBoundingClientRect()
        if (bar && sheet && sheet.width > 300) {
          worst.bars++
          worst.bar = Math.max(worst.bar, Math.abs(sheet.right - bar.right - sheet.width * 0.02258))
        }
        for (const p of canvas.querySelectorAll('[data-map-paper][data-middle]')) {
          const [a, b] = [p.getBoundingClientRect(), p.parentElement!.getBoundingClientRect()]
          worst.rows++
          worst.row = Math.max(worst.row, Math.abs(a.y + a.height / 2 - b.y - b.height / 2))
        }
        const now = cardOf(merge)?.getBoundingClientRect()
        if (now && cardOf(merge)!.querySelector('[data-map-paper][data-middle]')) {
          worst.tiles++
          shape ||= now.height / now.width
          worst.flat = Math.max(worst.flat, Math.abs(now.height - now.width * shape))
        }
        for (const id of circles) {
          const face = cardOf(id)?.querySelector('article')
          if (!face) continue
          const f = face.getBoundingClientRect()
          const words = face.querySelector('[data-map-words]')?.getBoundingClientRect()
          if (!words) continue
          worst.seen++
          worst.words = Math.max(worst.words, Math.hypot(words.x + words.width / 2 - f.x - f.width / 2, words.y + words.height / 2 - f.y - f.height / 2))
        }
      }
      worst.grew = cardOf(agent)!.getBoundingClientRect().width / b.width
      return worst
    }, { by, circles, agent, milestone: m14, merge: snapshot.cards.find((c) => c.kind === 'mergeRequest')!.id })
  const nearer = await zoom(-12)
  expect(nearer.grew).toBeGreaterThan(1.5)
  const farther = await zoom(12)
  expect(farther.grew).toBeLessThan(0.7)
  for (const worst of [nearer, farther]) {
    expect(worst.seen).toBeGreaterThan(20)
    expect(worst.words).toBeLessThan(1.5)
    expect(worst.bar).toBeLessThan(2)
    expect(worst.row).toBeLessThan(1.5)
    expect(worst.flat).toBeLessThan(2)
    for (const n of [worst.bars, worst.rows, worst.tiles]) expect(n).toBeGreaterThan(5)
  }
})

// A line of the merged issues grows with its milestone, a plan with itself: at some of
// these rests its room is higher and its paper is not.
for (const [id, on, percent] of [[`${m14}/i280`, m14, 125], ['team-a/shop/plan-loyalty', 'team-a/shop/plan-loyalty', 200]] as const)
  test(`large text: at rest ${id} is as high as its paper, also when only its room grew`, async ({ page, baseURL }) => {
    test.slow()
    await page.addInitScript((p) => document.addEventListener('DOMContentLoaded', () => (document.documentElement.style.fontSize = `${p}%`)), percent)
    await open(page, baseURL, '/map', { width: 1440, height: 900 })
    await still(page, m14)
    const seen: { card: number; paper: number; room: number }[] = []
    for (let n = 0; n < 18; n++) {
      await page.locator('[data-map-canvas]').evaluate(async (c, on) => {
        const r = c.querySelector(`[data-map-card="${on}"]`)!.getBoundingClientRect()
        c.dispatchEvent(new WheelEvent('wheel', { deltaY: -30, clientX: r.x + r.width / 2, clientY: r.y + 12, bubbles: true, cancelable: true }))
        // Until the zoom has come to its end, rested and been measured.
        await new Promise((f) => setTimeout(f, 700))
      }, on)
      // Too small to read, it is not there yet.
      if (!(await card(page, id).locator('[data-map-paper]').count())) continue
      seen.push(await card(page, id).evaluate((c) => {
        const p = c.querySelector<HTMLElement>('[data-map-paper]')!
        return { card: c.getBoundingClientRect().height, paper: p.getBoundingClientRect().height, room: parseFloat(p.style.maxHeight) }
      }))
    }
    // The edge of the card lies around its paper.
    for (const s of seen) expect(Math.abs(s.card - s.paper - 2), JSON.stringify(s)).toBeLessThan(1)
    // What the test is about: a new room and the same paper.
    expect(seen.filter((s, n) => n && s.room > seen[n - 1]!.room + 1 && Math.abs(s.paper - seen[n - 1]!.paper) < 0.5).length).toBeGreaterThan(0)
  })

const overviews = [{ width: 1440, height: 900 }, { width: 390, height: 664 }]

for (const size of overviews) {
  test(`a state or a kind that does not fit whole is left out@${size.width}`, async ({ page, baseURL }) => {
    await open(page, baseURL, '/map', size, besideMap(7))
    await still(page, m14)
    for (const width of [420, 370, 320, 290, 260, 230, 200, 170]) {
      await zoomOut(page, m14, width)
      const cut = await page.locator('[data-map-canvas]').evaluate((canvas) => {
        const words = ['Working', 'Waiting', 'Running', 'Needs you', 'Ready', 'Implementer', 'Agent', 'CI', 'Pipeline: running', 'CI: running']
        const all = document.createTreeWalker(canvas, NodeFilter.SHOW_TEXT)
        const out: string[] = []
        while (all.nextNode()) {
          const word = all.currentNode.textContent!.trim()
          if (!words.includes(word)) continue
          const range = document.createRange()
          range.selectNodeContents(all.currentNode)
          const r = range.getBoundingClientRect()
          for (let e = all.currentNode.parentElement!; e !== canvas; e = e.parentElement!) {
            const b = e.getBoundingClientRect()
            if (getComputedStyle(e).overflowX === 'visible') continue
            // One that is left out wrapped into a row nobody sees.
            if (r.top >= b.bottom - 1) break
            if (r.right > b.right + 1 || r.left < b.left - 1) {
              out.push(word)
              break
            }
          }
        }
        return out
      })
      expect(cut, `at ${width} px`).toEqual([])
    }
  })

  test(`a low card and a small circle have a sign, and no fill without one@${size.width}`, async ({ page, baseURL }) => {
    let low = 0
    for (const [id, snapshot] of [[m14, crowd(4, besideMap(7))], ['team-a/shop-0/m1', bigMap(1000)]] as const) {
      await open(page, baseURL, '/map', size, snapshot)
      await still(page, id)
      for (const width of [400, 260, 185, 120, 90, 60]) {
        await zoomOut(page, id, width)
        const seen = await page.locator('[data-map-canvas]').evaluate((canvas, idle) => {
          const probe = canvas.appendChild(document.createElement('i'))
          const papers = ['run', 'needs', 'stuck', 'done', 'rest'].map((s) => {
            probe.style.backgroundColor = `var(--map-${s}-paper)`
            return getComputedStyle(probe).backgroundColor
          })
          probe.remove()
          const all = [...canvas.querySelectorAll<HTMLElement>('article')].filter((c) => !['line', 'sheet'].includes(c.dataset.form!))
          const says = (c: Element) => !!c.textContent?.trim() || !!c.querySelector('[data-map-mark], [data-look], svg, .iconify, [class*="i-lucide"]')
          return {
            low: all.filter((c) => c.getBoundingClientRect().height < 15).length,
            blocks: all.filter((c) => !says(c) && !papers.includes(getComputedStyle(c).backgroundColor)).map((c) => c.dataset.form),
            // One at work without a sign, a circle above all.
            blank: all.filter((c) => !says(c) && c.dataset.state === 'running' && !(idle && ['project', 'lead'].includes(c.dataset.form!))).map((c) => c.dataset.form),
          }
          // The projects of the big map have no run.
        }, id !== m14)
        expect([seen.blocks, seen.blank], `at ${width} px`).toEqual([[], []])
        low += seen.low
      }
    }
    expect(low).toBeGreaterThan(0)
  })

  test(`a milestone says its name before it shows its bar@${size.width}`, async ({ page, baseURL }) => {
    await open(page, baseURL, '/map', size, crowd(4))
    await still(page, m14)
    let seen = 0
    for (const width of [320, 290, 260, 230, 215, 200, 185, 170, 155, 140, 120, 100, 80, 60]) {
      await zoomOut(page, m14, width)
      const m = await card(page, m14).evaluate((c) => {
        const [box, title, bar] = [c, c.querySelector('[data-map-title]'), c.querySelector('[data-map-bar]')].map((e) => e?.getBoundingClientRect())
        return {
          width: box!.width,
          title: !!title && title.width > 20 && title.y >= box!.y - 1 && title.bottom <= box!.bottom + 1,
          bar: !!bar,
          apart: !title || !bar || bar.y >= title.bottom - 3,
          mark: c.querySelector('[data-map-mark]')?.getAttribute('data-map-mark'),
        }
      })
      const what = `at ${Math.round(m.width)} px`
      expect(m.apart, `its bar runs through its name ${what}`).toBe(true)
      if (m.bar) expect(m.title, `a bar and no name ${what}`).toBe(true)
      if (m.width < 80) continue
      expect(m.title, `no name ${what}`).toBe(true)
      expect(m.mark, what).toBe('run')
      seen++
    }
    expect(seen).toBeGreaterThan(5)
  })
}

// summary is what stands for the merged issues, as one sees it: the words that
// did not wrap away.
const summary = (page: Page) =>
  card(page, m14).locator('[data-map-merged]').evaluate((box) => {
    const seen = (e: Element) => {
      const r = e.getBoundingClientRect()
      for (let clip: Element | null = e; clip && box.contains(clip); clip = clip.parentElement) {
        const b = clip.getBoundingClientRect()
        if (getComputedStyle(clip).overflowX === 'clip' && (r.right > b.right + 1 || r.bottom > b.bottom + 1)) return false
      }
      return true
    }
    const texts = (at: string) => [...box.querySelectorAll(at)].filter(seen).map((e) => e.textContent!.replace(/\s/g, ''))
    return { counts: texts('[data-map-merged-count]'), numbers: texts('[data-map-merged-numbers] span') }
  })

// small makes the overview so wide that a milestone in it gets small.
const small = (s: MapSnapshot, size: { width: number }) => (size.width < 760 ? s : crowd(4, s))

for (const size of overviews) {
  for (const theme of ['light', 'dark'] as const) {
    for (const merged of [1, 5, 40]) {
      test(`over a slow zoom ${merged} merged issues are ${merged > 6 ? 'one line' : 'lines with their number'} or one summary@${size.width} ${theme}`, async ({ page, baseURL }) => {
        test.slow()
        await page.addInitScript((t) => localStorage.setItem('theme', t), theme)
        await open(page, baseURL, '/map', size, small(busyMap(merged), size))
        await still(page, m14)
        // What each frame shows. off is how far the summary is, in pixels, from
        // where it stood in the milestone in the first frame it shows.
        // Closer than widest a merged issue may be a card of its own. A wide window shows
        // the summary at least, a phone never: there the milestone has no room for its
        // cards before a line gets too low.
        const widest = merged > 8 ? 600 : 560
        const least = size.width < 760 ? 170 : 250
        const zoom = async (by: number) => {
          const seen = await page.locator('[data-map-canvas]').evaluate(async (canvas, { by, widest, least, m14 }) => {
            const seen: { rows: number; folds: number; summaries: number; alone: boolean; blank: string[]; off: number }[] = []
            let first: number[] | null = null
            // It ends where the map gets no smaller.
            for (let i = 0, same = 0, last = 0; i < 300 && same < 5; i++) {
              const milestone = canvas.querySelector(`[data-map-card="${m14}"]`)!
              const sheet = milestone.getBoundingClientRect()
              if (by > 0 ? sheet.width < least : sheet.width > Math.min(widest, canvas.clientWidth * 0.95)) break
              same = sheet.width === last ? same + 1 : 0
              last = sheet.width
              const rows = [...canvas.querySelectorAll(`[data-map-card^="${m14}/i13"]`)].filter((c) => +c.getAttribute('data-map-card')!.slice(-4) < 1364)
              const boxes = [...milestone.querySelectorAll('[data-map-merged]')]
              // A tile with a colour says its number whole; the summary has none.
              const coloured = (e: Element) => !/^(transparent|rgba\(.*, 0\))$/.test(getComputedStyle(e).backgroundColor)
              const blank = rows.filter((c) => {
                const face = c.querySelector('article')!
                const number = [...face.querySelectorAll('span')].find((e) => !e.children.length && e.textContent!.trim() === `#${c.getAttribute('data-map-card')!.slice(-4)}`)
                if (!coloured(face) || !number) return true
                const [n, f] = [number.getBoundingClientRect(), face.getBoundingClientRect()]
                return number.scrollWidth > number.clientWidth + 1 || n.left < f.left - 0.5 || n.right > f.right + 0.5
              }).map((c) => `${c.getAttribute('data-map-card')} at ${Math.round(sheet.width)}`)
              // The icon of a sign is a mask over a colour.
              blank.push(...boxes.flatMap((c) => [c, ...c.querySelectorAll('*')]).filter((e) => !e.closest('[data-map-mark]') && coloured(e)).map((e) => e.outerHTML.slice(0, 120)))
              const b = boxes[0]?.getBoundingClientRect()
              // Within its border, which has the same width at every zoom.
              const [w, h] = [sheet.width - 2, sheet.height - 2]
              const part = b && [(b.x - sheet.x - 1) / w, (b.y - sheet.y - 1) / h, b.width / w, b.height / h]
              first ??= part ?? null
              // Too small to show its cards, it names what is at work itself.
              const alone = !canvas.querySelector(`[data-map-card^="${m14}/i"]`) && !!milestone.querySelector('[data-map-named]')
              seen.push({ alone, rows: rows.length, folds: canvas.querySelectorAll(`[data-map-fold="${m14}"]`).length, summaries: boxes.length, blank, off: part ? Math.max(...part.map((v, k) => Math.abs(v - first![k]!) * (k % 2 ? h : w))) : 0 })
              canvas.dispatchEvent(new WheelEvent('wheel', { deltaY: by, clientX: sheet.x + sheet.width / 2, clientY: sheet.y + sheet.height / 2, bubbles: true, cancelable: true }))
              await new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)))
            }
            return seen
          }, { by, widest, least, m14 })
          await still(page, m14)
          return seen
        }
        const runs = [await zoom(-6), await zoom(6), await zoom(-6), await zoom(6)]
        for (const seen of runs) {
          expect(seen.flatMap((f) => f.blank)).toEqual([])
          for (const f of seen) expect(f.alone ? [[0, 0, 0]] : [merged > 6 ? [0, 1, 0] : [merged, 0, 0], [0, 0, 1]]).toContainEqual([f.rows, f.folds, f.summaries])
          expect(Math.max(...seen.map((f) => f.off))).toBeLessThan(1.5)
          // They change over once at most.
          expect(seen.filter((f, i) => i && f.rows + f.folds !== seen[i - 1]!.rows + seen[i - 1]!.folds).length).toBeLessThan(2)
        }
        expect([runs[1]![0]!.rows, runs[1]![0]!.folds]).toEqual(merged > 6 ? [0, 1] : [merged, 0])
        if (size.width < 760) return expect(runs.flat().filter((f) => f.summaries)).toEqual([])
        expect(runs[3]!.at(-1)!.summaries).toBe(1)
        const says = await summary(page)
        // The place of a single line has no room for a summary once it is too low to read:
        // there the milestone says beside its name how many are merged.
        expect(says.counts).toEqual(merged === 5 ? ['5merged'] : [])
        await expect(card(page, m14).locator('[data-map-count]')).toHaveText(new RegExp(`^${merged}/`))
        // All of the numbers, or none.
        if (says.numbers.length) expect(says.numbers).toEqual(Array.from({ length: merged }, (_, i) => `#${1300 + i}`))
      })
    }
  }

  test(`the summary tells what was closed or skipped, and a click there goes to the milestone@${size.width}`, async ({ page, baseURL }) => {
    const full = busyMap(14)
    const cards = full.cards.map((c): MapCard => {
      const n = c.kind === 'issue' && c.iid! < 1364 ? c.iid! - 1300 : 0
      return n < 11 ? c : { ...c, issueInfo: { ...c.issueInfo!, state: n < 13 ? 'closed' : 'skipped' } }
    })
    await open(page, baseURL, '/map', size, small({ ...full, cards }, size))
    await still(page, m14)
    const box = card(page, m14).locator('[data-map-merged]')
    // On a phone the milestone names what is at work before its lines get too low.
    if (size.width < 760) await card(page, m14).locator('[data-map-link]').click({ position: { x: 20, y: 12 } })
    else {
      await zoomOut(page, m14, 300)
      await expect(box).toHaveAttribute('aria-hidden', 'true')
      await expect(box.locator('a, button, [tabindex]')).toHaveCount(0)
      await expect(box.locator('[data-map-merged-count]')).toHaveText([/^\s*11\s*merged$/, /^\s*2\s*closed$/, /^\s*1\s*skipped$/])
      // There is no room for its words in the place of the line: the milestone says how many
      // are merged.
      expect((await summary(page)).counts).toEqual([])
      await expect(card(page, m14).locator('[data-map-count]')).toHaveText(/^\d+\/\d+$/)
      const b = (await box.boundingBox())!
      await page.mouse.click(b.x + b.width / 2, b.y + b.height / 2)
    }
    await expect.poll(() => at(page)).toBe(m14)
    await covers(page, m14)
    await expect(box).toHaveCount(0)
    await expect(page.locator('[data-map-fold]')).toHaveText('11 merged, 2 closed, 1 skipped')
    await unfold(page)
    await expect(card(page, `${m14}/i1300`).locator('[data-map-link]')).toHaveCount(1)
  })
}

test('reduced motion: the map jumps', async ({ page, baseURL }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await open(page, baseURL, '/map', desktop)
  await card(page, m14).locator('[data-map-link]').click({ position: { x: 20, y: 12 } })
  await expect(page).toHaveURL(/at=/)
  await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))))
  // In a wide window it is as high as the map.
  const [all, b] = [(await page.locator('[data-map-canvas]').boundingBox())!, (await card(page, m14).boundingBox())!]
  expect(Math.max(b.width / all.width, b.height / all.height)).toBeGreaterThan(0.7)
})

test('what runs is a circle beside its milestone, tied to its issue', async ({ page, baseURL }) => {
  await open(page, baseURL, '/map', desktop, mapBeside)
  const [agent, milestone] = [(await card(page, besideCard.id).boundingBox())!, (await card(page, m14).boundingBox())!]
  expect(Math.round(agent.width)).toBe(Math.round(agent.height))
  expect(agent.x).toBeGreaterThan(milestone.x + milestone.width)
  await expect(page.locator('[data-map-line="on"]')).toHaveCount(2)
  await card(page, besideCard.id).locator('[data-map-link]').click()
  await covers(page, besideCard.id)
  await expect(card(page, besideCard.id)).toContainText('Implementer')
  // A card that goes while the camera is on its way stops it there.
  await still(page, besideCard.id)
  // The run ends while one looks at it: the address goes on to what is there.
  await change(page, { gone: [besideCard.id], goneLinks: mapBeside.links.filter((l) => l.from === besideCard.id) })
  await expect(card(page, besideCard.id)).toHaveCount(0)
  // The pipeline's line is left.
  await page.keyboard.press('0')
  await still(page, m14)
  await expect(page.locator('[data-map-line="on"]')).toHaveCount(1)
})

test('400 cards: the far ones are drawn small, not left out', async ({ page, baseURL }) => {
  await open(page, baseURL, '/map', desktop, bigMap(400))
  await expect(card(page, 'team-a/shop-18')).toBeVisible()
  await expect(card(page, 'team-a/shop-0/m1')).toBeVisible()
  expect(await page.locator('[data-map-card]').count()).toBeLessThanOrEqual(400)
  await card(page, 'team-a/shop-18').locator('[data-map-link]').click()
  await covers(page, 'team-a/shop-18')
})

test('the name of a pipeline and its row in the list say its jobs', async ({ page, baseURL }) => {
  const id = `${m14}/i283/mr91/p7001`
  const words = '9 of 12 jobs passed, 1 running, 2 waiting'
  const s: MapSnapshot = { ...mapBeside, cards: mapBeside.cards.map((c) => (c.id === id ? { ...c, pipelines: [pipelineJobs({ Running: 1, Waiting: 2, Passed: 9 })] } : c)) }
  await open(page, baseURL, `/map?at=${id}`, desktop, s)
  await covers(page, id)
  await expect(card(page, id).locator('[data-map-link]')).toHaveAccessibleName(new RegExp(words))
  await page.goto('/map?view=list')
  await expect(page.locator(`[data-map-row="${id}"]`)).toContainText(words)
})

// ringedMap is a map of up to n cards with a pipeline of 30 jobs, up to 19 of them, in
// each milestone.
function ringedMap(n: number): MapSnapshot {
  const { cards, links, problems } = bigMap(n - 19)
  const first = cards.filter((c) => c.id.endsWith('/m1/i1')).slice(0, 19)
  const rings = first.map((c): MapCard => ({ ...c, id: `${c.id}/p1`, kind: 'pipeline', iid: 1, title: 'Pipeline', state: 'running', issueInfo: undefined, pipelines: [pipelineJobs({ Running: 4, Waiting: 6, Passed: 20 })] }))
  return { cards: [...cards, ...rings], links: [...links, ...rings.map((r) => ({ from: r.id, to: r.id.slice(0, -3), kind: 'on' as const }))], problems }
}

for (const [what, snapshot] of [['', bigMap(400)], [', also with rings', ringedMap(400)]] as const) test(`400 cards: a zoom stays smooth${what}`, async ({ page, baseURL }) => {
  await open(page, baseURL, '/map', desktop, snapshot)
  await still(page, 'team-a/shop-0/m1')
  if (what) expect(await page.locator('[data-map-ring]').count()).toBeGreaterThan(5)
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
      if (merged > 6) await unfold(page)
      // Every card in it is a target of 24 by 24 px or none at all, and no two
      // of them overlap.
      const links = await page.locator(`[data-map-card^="${m14}/i13"] [data-map-link]`).evaluateAll((all) => all.map((e) => e.getBoundingClientRect().toJSON() as DOMRect))
      expect(links.length).toBeGreaterThanOrEqual(merged)
      for (const l of links) expect(Math.min(l.width, l.height)).toBeGreaterThanOrEqual(24)
      for (const [i, a] of links.entries()) for (const b of links.slice(i + 1)) expect(a.x < b.right - 0.1 && b.x < a.right - 0.1 && a.y < b.bottom - 0.1 && b.y < a.bottom - 0.1).toBe(false)
      const [last, first] = [`${m14}/i1300`, `${m14}/i${1300 + merged - 1}`]
      // The camera flies there: the page is not loaded again.
      await page.evaluate(() => void ((window as unknown as { __same: boolean }).__same = true))
      await card(page, last).locator('[data-map-link]').click()
      await expect.poll(() => at(page)).toBe(last)
      await covers(page, last)
      await expect(card(page, last).locator('[data-map-open]')).toBeVisible()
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
    await open(page, baseURL, '/map', size, small(busyMap(40), size))
    await still(page, m14)
    // In a wide window a summary stands for the merged ones. On a phone the milestone stands
    // for all of its issues, once it is a little smaller than in the whole map.
    if (size.width < 760) await zoomOut(page, m14, 215)
    const rows = size.width > 760 ? card(page, m14).locator('[data-map-merged]') : card(page, m14).locator('[data-map-named]')
    await expect(rows).toHaveCount(1)
    if (size.width > 760) await expect(rows).toHaveAttribute('aria-hidden', 'true')
    else await expect(page.locator(`[data-map-card^="${m14}/i"]`)).toHaveCount(0)
    await expect(page.locator('[data-map-fold]')).toHaveCount(0)
    await expect(rows.locator('a, button')).toHaveCount(0)
    const b = (await rows.boundingBox())!
    await page.mouse.click(b.x + b.width / 2, b.y + b.height / 2)
    await expect.poll(() => at(page)).toBe(m14)
    for (const l of await page.locator('[data-map-card]:not([aria-hidden]) [data-map-link]').evaluateAll((all) => all.map((e) => e.getBoundingClientRect().toJSON() as DOMRect))) expect(Math.min(l.width, l.height)).toBeGreaterThanOrEqual(23.9)
  })

  test(`a focused card that gets too small hands the focus to its milestone@${size.width}`, async ({ page, baseURL }) => {
    await open(page, baseURL, `/map?at=${m14}`, size, busyMap(5))
    await still(page, m14)
    await card(page, `${m14}/i1302`).locator('[data-map-link]').focus()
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
    // Details, text, names of tiles and titles, 15 px on the closest step; one up
    // on a phone. A milestone's own title has 17, on a phone 16.
    const up = size.width < 760 ? 1 : 0
    const known = [...[11, 12, 14, 15].map((v) => v + up), 13, up ? 16 : 17]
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
    const id = `${m14}/i1366`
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

  test(`an issue in view keeps its place, and so do the others when it is merged; a new one comes when you leave@${size.width}`, async ({ page, baseURL }) => {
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
    // It is a green line now, below the others that are merged.
    await expect(card(page, id).locator('article')).toHaveAttribute('data-form', 'line')
    await expect(card(page, id).locator('article')).toHaveCSS('color', await toneOf(page, 'success'))
    const spot = async (n: string) => (await still(page, `${m14}/${n}`))!
    const [me, first, last] = [await spot('i1364'), await spot('i1302'), await spot('i1366')]
    expect(me.y).toBeGreaterThan(first.y + first.height / 2)
    expect(me.y + me.height).toBeLessThan(last.y)
  })

  for (const colorScheme of ['light', 'dark'] as const) {
    for (const [what, id] of [['a milestone', m14], ['a running issue', `${m14}/i1364`], ['an issue that needs its owner', `${m14}/i1365`], ['a waiting issue', `${m14}/i1366`], ['an agent', besideAgent], ['a release', `${m14}/r2`]] as const)
      test(`axe on ${what}, ${colorScheme}@${size.width}`, async ({ page, baseURL }) => {
        await page.emulateMedia({ colorScheme })
        await open(page, baseURL, `/map?at=${id}`, size, besideMap(40))
        await covers(page, id)
        await still(page, id)
        expect(await a11yViolations(page), id).toEqual([])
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
    localStorage.setItem('desk-map-wide', JSON.stringify({ v: 3, columns: 3, slots: { cells: { 'team-a/shop/m14': 7 } } }))
    localStorage.setItem('desk-map-tall', '{')
  })
  const problems = await open(page, baseURL, '/map', desktop)
  await expect(card(page, m14)).toBeVisible()
  expect(problems.pageErrors).toEqual([])
  expect(JSON.parse((await page.evaluate(() => localStorage.getItem('desk-map-wide')))!)).toMatchObject({ v: 4 })
})

test('no card comes and goes once the camera is still', async ({ page, baseURL }) => {
  // #1300 is one of many, so its milestone unfolds them for it.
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

// Phones with their bars, which leave the map 250 to 400 px of height.
for (const size of [{ width: 375, height: 812 }, { width: 390, height: 664 }, { width: 360, height: 640 }]) {
  for (const merged of [1, 3, 9, 40]) {
    test(`every row of a milestone can be tapped on a phone, ${merged} merged@${size.width}x${size.height}`, async ({ page, baseURL }) => {
      await open(page, baseURL, '/map', size, busyMap(merged))
      await card(page, m14).locator('[data-map-link]').click({ position: { x: 20, y: 8 } })
      await expect.poll(() => at(page)).toBe(m14)
      const [sheet, all] = [(await still(page, m14))!, (await page.locator('[data-map-canvas]').boundingBox())!]
      expect(sheet.width).toBeCloseTo(size.width - 32, 0)
      expect(sheet.y).toBeCloseTo(all.y + 72, 0)
      if (merged > 6) await unfold(page)
      const rows = await page.locator(`[data-map-card^="${m14}/i"] [data-form]:is([data-form=line], [data-form=tile])`).evaluateAll((list) => list.map((e) => e.parentElement!.getBoundingClientRect()).map((r) => [r.width, r.height]))
      // The other two are at work, with a card over the whole width.
      expect(rows.length).toBe(merged + 2)
      await expect(page.locator(`[data-map-card^="${m14}/i"] [data-map-work-head]`)).toHaveCount(2)
      for (const r of rows) expect(Math.min(...r)).toBeGreaterThanOrEqual(24)
      // The last row may be below the window: one drags there, and the window
      // stays on the milestone.
      const last = `${m14}/i${1300 + merged - 1}`
      const row = card(page, last)
      const bottom = (await page.locator('[data-map-sheet]').boundingBox())!.y
      const below = (await row.boundingBox())!.y + 30 - bottom
      if (below > 0) {
        await page.mouse.move(size.width / 2, bottom - 20)
        await page.mouse.down()
        await page.mouse.move(size.width / 2, bottom - 20 - below - 40, { steps: 5 })
        await page.mouse.up()
        await still(page, last)
        expect(at(page)).toBe(m14)
      }
      await row.locator('[data-map-link]').click()
      await expect.poll(() => at(page)).toBe(last)
      await covers(page, last)
      // Back leads to the milestone, with the row in the window.
      await page.goBack()
      await expect.poll(() => at(page)).toBe(m14)
      const back = (await still(page, last))!
      expect(back.y).toBeGreaterThan(all.y + 60)
      expect(back.y + back.height).toBeLessThan((await page.locator('[data-map-sheet]').boundingBox())!.y)
      await page.keyboard.press('0')
      await expect.poll(() => at(page)).toBeNull()
    })
  }
}

test('the bars of a phone come and go: the milestone stays where one dragged it', async ({ page, baseURL }) => {
  await open(page, baseURL, `/map?at=${m14}`, { width: 390, height: 664 }, busyMap(40))
  const top = (await still(page, m14))!
  // Not touched, it starts at the top with the bars and without.
  await page.setViewportSize({ width: 390, height: 750 })
  expect((await still(page, m14))!).toEqual(top)
  await page.mouse.move(200, 400)
  await page.mouse.down()
  await page.mouse.move(200, 300, { steps: 5 })
  await page.mouse.up()
  const before = (await still(page, m14))!
  expect(Math.round(before.y - top.y)).toBe(-100)
  await page.setViewportSize({ width: 390, height: 664 })
  const after = (await still(page, m14))!
  expect(Math.abs(after.y - before.y)).toBeLessThan(1)
  expect(at(page)).toBe(m14)
})

for (const [width, height] of [[844, 390], [812, 375], [667, 375], [932, 430], [820, 700], [900, 700]] as const) {
  test(`merged issues can be clicked on a phone held sideways and in a small window@${width}x${height}`, async ({ page, baseURL }) => {
    await open(page, baseURL, `/map?at=${m14}`, { width, height }, busyMap(40))
    await still(page, m14)
    // The line they are folded into is a target itself.
    expect((await page.locator('[data-map-fold]').boundingBox())!.height).toBeGreaterThanOrEqual(24)
    await unfold(page)
    const rows = await page.locator(`[data-map-card^="${m14}/i13"]:not([inert])`).evaluateAll((list) => list.filter((e) => /\/i\d+$/.test((e as HTMLElement).dataset.mapCard!)).map((e) => e.getBoundingClientRect()).map((r) => Math.min(r.width, r.height)))
    expect(rows).toHaveLength(44)
    expect(Math.min(...rows)).toBeGreaterThanOrEqual(24)
    const first = card(page, `${m14}/i1300`).locator('[data-map-link]')
    await first.focus()
    await still(page, m14)
    await first.click()
    await expect.poll(() => at(page)).toBe(`${m14}/i1300`)
  })
}

test('with large text beside the menu merged issues can be clicked, also after the window got narrow', async ({ page, baseURL }) => {
  await page.addInitScript(() => document.addEventListener('DOMContentLoaded', () => (document.documentElement.style.fontSize = '200%')))
  const targets = () => page.locator(`[data-map-card^="${m14}/i13"]:not([inert]) [data-map-link]`)
  const least = async () => Math.min(...(await targets().evaluateAll((list) => list.map((e) => e.closest('[data-map-card]')!.getBoundingClientRect()).map((r) => Math.min(r.width, r.height)))))
  await open(page, baseURL, `/map?at=${m14}`, { width: 768, height: 1024 }, busyMap(40))
  await still(page, m14)
  await unfold(page)
  await expect(targets()).toHaveCount(44)
  expect(await least()).toBeGreaterThanOrEqual(24)
  await page.setViewportSize({ width: 1100, height: 1400 })
  await still(page, m14)
  await page.setViewportSize({ width: 768, height: 1024 })
  await still(page, m14)
  await expect(targets()).toHaveCount(44)
  expect(await least()).toBeGreaterThanOrEqual(24)
  // The places in a milestone stay while one looks at an issue in it.
  await page.setViewportSize({ width: 1100, height: 1400 })
  const id = `${m14}/i1366`
  // It may be below the window, and the focus brings it in.
  await still(page, m14)
  await card(page, id).locator('[data-map-link]').focus()
  await still(page, id)
  await card(page, id).locator('[data-map-link]').click()
  await still(page, id)
  await page.setViewportSize({ width: 768, height: 1024 })
  await still(page, id)
  expect(at(page)).toBe(id)
  await page.keyboard.press('Escape')
  await still(page, m14)
  await expect(targets()).toHaveCount(44)
  await targets().first().focus()
  await still(page, m14)
  await targets().first().click()
  await expect.poll(() => at(page)).toContain(`${m14}/i13`)
})

test('a phone with its bars gets the columns that show most, and keeps them as the bars come and go', async ({ page, baseURL }) => {
  await open(page, baseURL, '/map', { width: 390, height: 664 }, quietMap())
  const places = async () => {
    const [a, b] = [(await still(page, 'team-a/warehouse/m9'))!, (await still(page, m14))!]
    return { beside: a.x + a.width < b.x, below: a.y + a.height < b.y, width: b.width }
  }
  const first = await places()
  // Wide enough to name what is at work.
  expect(first.width).toBeGreaterThanOrEqual(130)
  await expect(card(page, m14).locator('[data-map-named]')).toContainText('#1364')
  for (const height of [844, 600, 664]) {
    await page.setViewportSize({ width: 390, height })
    const { beside, below } = await places()
    expect({ beside, below }).toEqual({ beside: first.beside, below: first.below })
  }
})

test('on a phone the arrow keys reach the merged issues of the milestone in view', async ({ page, baseURL }) => {
  await open(page, baseURL, `/map?at=${m14}`, { width: 390, height: 664 }, busyMap(40))
  await still(page, m14)
  await unfold(page)
  await card(page, `${m14}/i1300`).locator('[data-map-link]').focus()
  for (const [key, to] of [['ArrowDown', 1301], ['ArrowDown', 1303], ['ArrowRight', 1304], ['ArrowUp', 1302]] as const) {
    await page.keyboard.press(key)
    await expect(card(page, `${m14}/i${to}`).locator('[data-map-link]')).toBeFocused()
    await still(page, m14)
  }
})

test('with large text on a phone a long question ends in the card, and a screen reader hears all of it', async ({ page, baseURL }) => {
  await page.addInitScript(() => document.addEventListener('DOMContentLoaded', () => (document.documentElement.style.fontSize = '200%')))
  const id = `${m14}/i1365`
  const title = 'Refund in the order currency or in euros, and who pays for the difference when the rate has changed since?'
  const snapshot = busyMap(3)
  snapshot.cards = snapshot.cards.map((c) => (c.id === id ? { ...c, needs: [{ ...c.needs![0]!, title }] } : c))
  await open(page, baseURL, `/map?at=${id}`, { width: 375, height: 812 }, snapshot)
  await still(page, id)
  const button = card(page, id).getByRole('button', { name: `${title} Waiting for you for 25 min`, exact: true })
  const [b, c] = [(await button.boundingBox())!, (await card(page, id).boundingBox())!]
  expect(b.x + b.width).toBeLessThanOrEqual(c.x + c.width)
  // The text itself is cut, with an ellipsis, inside the button.
  const label = await button.locator('.truncate').evaluate((e) => ({ cut: e.scrollWidth > e.clientWidth, right: e.getBoundingClientRect().right }))
  expect(label.cut).toBe(true)
  expect(label.right).toBeLessThanOrEqual(b.x + b.width)
})

test('on a phone the milestone in view says its title on two lines', async ({ page, baseURL }) => {
  const title = 'Phones first: every page works with one thumb, also in the dark'
  const snapshot = busyMap(12)
  snapshot.cards = snapshot.cards.map((c) => (c.id === m14 ? { ...c, title } : c))
  for (const size of [{ width: 390, height: 664 }, { width: 375, height: 812 }, { width: 360, height: 640 }]) {
    await open(page, baseURL, `/map?at=${m14}`, size, snapshot)
    await still(page, m14)
    const text = card(page, m14).getByText(title, { exact: true })
    const { cut, lines, bottom } = await text.evaluate((e) => ({ cut: e.scrollWidth > e.clientWidth || e.scrollHeight > e.clientHeight + 1, lines: Math.round(e.clientHeight / parseFloat(getComputedStyle(e).lineHeight)), bottom: e.getBoundingClientRect().bottom }))
    expect({ cut, lines }).toEqual({ cut: false, lines: 2 })
    expect(bottom).toBeLessThan((await card(page, m14).locator('[data-map-bar]').first().boundingBox())!.y)
  }
})

test('with many merged issues on a low laptop every row can still be clicked', async ({ page, baseURL }) => {
  await open(page, baseURL, `/map?at=${m14}`, { width: 1366, height: 650 }, busyMap(60))
  await still(page, m14)
  await unfold(page)
  const rows = await page.locator(`[data-map-card^="${m14}/i"]:not([inert])`).evaluateAll((list) => list.map((e) => e.getBoundingClientRect()).map((r) => Math.min(r.width, r.height)))
  expect(rows.length).toBeGreaterThanOrEqual(64)
  expect(Math.min(...rows)).toBeGreaterThanOrEqual(24)
})

for (const size of looks) {
  test(`the focus stays on a merged issue after Enter and Escape@${size.width}`, async ({ page, baseURL }) => {
    const id = `${m14}/i1300`
    await open(page, baseURL, `/map?at=${m14}`, size, busyMap(3))
    await still(page, m14)
    const link = card(page, id).locator('[data-map-link]')
    const ids = () => page.locator('[data-map-card]').evaluateAll((all) => all.map((e) => (e as HTMLElement).dataset.mapCard).filter((x) => x?.includes('/i13')))
    const order = await ids()
    await link.focus()
    await page.keyboard.press('Enter')
    await covers(page, id)
    await still(page, id)
    await expect(link).toBeFocused()
    // Those out of the window are not in the page; the others keep their order.
    const now = await ids()
    expect(now.length).toBeGreaterThan(1)
    expect(now).toEqual(order.filter((x) => now.includes(x)))
    await page.keyboard.press('Escape')
    await expect.poll(() => at(page)).toBe(m14)
    await still(page, m14)
    await expect(link).toBeFocused()
  })

  test(`with text twice as large what needs you still shows, and nothing hidden takes the focus@${size.width}`, async ({ page, baseURL }) => {
    await page.addInitScript(() => document.addEventListener('DOMContentLoaded', () => (document.documentElement.style.fontSize = '200%')))
    const asks = (c: MapCard): MapCard => ({ ...c, needs: [1, 2, 3].map((n) => ({ ...map.cards.find((x) => x.needs)!.needs![0]!, key: `q${n}`, title: `Question ${n} about how this should go on` })) })
    const snapshot = besideMap(9)
    const kinds = [`${m14}/i1365`, `${m14}/i1364`, besideMerge, 'team-a/shop/plan-loyalty', 'team-a/shop']
    snapshot.cards = snapshot.cards.map((c) => (kinds.includes(c.id) ? asks(c) : c))
    for (const id of [...kinds, m14]) {
      await open(page, baseURL, `/map?at=${id}`, size, snapshot)
      await covers(page, id)
      await still(page, id)
      // A large card has the first and says how many there are, any other card has all.
      if (await card(page, id).locator('[data-map-work-head]').count()) {
        await expect(card(page, id).getByRole('button', { name: /Question/ })).toHaveCount(1)
        await expect(card(page, id).locator('[data-map-now]')).toHaveText('3 things wait for you')
      } else if (id !== m14) await expect(card(page, id).getByRole('button', { name: /Question/ })).toHaveCount(3)
      // What Tab reaches lies in its card, and what does not is out of reach.
      const lost = await page.locator('[data-map-card] a, [data-map-card] button').evaluateAll((all) =>
        all.filter((e) => {
          if (e.closest('[inert]') || !e.checkVisibility()) return false
          const [r, c] = [e.getBoundingClientRect(), e.closest('[data-map-card]')!.getBoundingClientRect()]
          return !e.hasAttribute('data-map-link') && (r.x > c.right - 4 || r.y > c.bottom - 4 || !r.width)
        }).map((e) => `${(e.closest('[data-map-card]') as HTMLElement).dataset.mapCard}: ${e.textContent}`),
      )
      expect(lost, id).toEqual([])
    }
  })

  test(`a waiting issue says its title wherever a line fits@${size.width}`, async ({ page, baseURL }) => {
    for (const snapshot of [quietMap(), busyMap(3), busyMap(40), map]) {
      await open(page, baseURL, `/map?at=${m14}`, size, snapshot)
      await still(page, m14)
      const bare = await page.locator('article:is([data-form=tile], [data-form=line])[data-state=waiting] [data-map-paper]').evaluateAll((all) =>
        all.filter((paper) => {
          const words = [...paper.querySelectorAll('span')].filter((s) => !s.children.length && /[a-z]{3}/.test(s.textContent ?? ''))
          const r = paper.getBoundingClientRect()
          return !words.some((w) => w.getBoundingClientRect().x < r.right && w.getBoundingClientRect().bottom <= r.bottom + 1)
        }).map((p) => p.textContent),
      )
      expect(bare).toEqual([])
    }
  })
}

test('a card that lies over its neighbours keeps the window while one reads it', async ({ page, baseURL }) => {
  const issues = Array.from({ length: 10 }, (_, i): MapCard => ({ ...map.cards.find((c) => c.id === `${m14}/i283`)!, id: `${m14}/i${95 + i}`, iid: 95 + i, title: `Waiting ${95 + i}` }))
  const id = `${m14}/i99`
  // The server sorts by id, so #100 comes before #99.
  const links = issues.slice(1).map((c, n) => ({ from: c.id, to: issues[n]!.id, kind: 'waitsFor' as const }))
  await open(page, baseURL, `/map?at=${id}`, desktop, { ...map, cards: [...map.cards.filter((c) => c.kind !== 'issue'), ...issues].sort((a, b) => a.id.localeCompare(b.id)), links })
  await covers(page, id)
  const box = (await still(page, id))!
  await page.mouse.move(box.x + box.width / 2, box.y + box.height - 12)
  await page.mouse.wheel(0, -20)
  await still(page, id)
  expect(at(page)).toBe(id)
  await page.mouse.down()
  // The middle of the window is now where the next one lies below it.
  await page.mouse.move(box.x + box.width / 2, box.y + box.height - 62, { steps: 4 })
  await page.mouse.up()
  await page.waitForTimeout(200)
  expect(at(page)).toBe(id)
})

for (const size of [{ width: 1440, height: 900 }, { width: 390, height: 664 }]) {
  test(`a milestone in view that grows gets longer, and the camera stays@${size.width}`, async ({ page, baseURL }) => {
    const more = Array.from({ length: size.width > 1000 ? 5 : 12 }, (_, i): MapCard => ({ ...map.cards.find((c) => c.id === `${m14}/i283`)!, id: `${m14}/i${400 + i}`, iid: 400 + i, title: `Added ${i}` }))
    await open(page, baseURL, '/map', size)
    await still(page, m14)
    await card(page, m14).locator('[data-map-link]').focus()
    await page.keyboard.press('Enter')
    await covers(page, m14)
    const was = (await still(page, m14))!
    await change(page, { cards: more })
    await expect(card(page, `${m14}/i400`)).toBeAttached()
    const now = (await still(page, m14))!
    for (const k of ['x', 'y', 'width'] as const) expect(Math.abs(now[k] - was[k]), k).toBeLessThan(1)
    expect(now.height).toBeGreaterThan(was.height + 20)
    const all = (await page.locator('[data-map-canvas]').boundingBox())!
    expect(now.y + now.height).toBeGreaterThan(all.y + all.height)
    // It is still the one in view: the arrows go to its issues, and choosing it
    // again fits it.
    expect(at(page)).toBe(m14)
    await page.keyboard.press('ArrowDown')
    await expect.poll(() => page.evaluate(() => document.activeElement?.closest<HTMLElement>('[data-map-card]')?.dataset.mapCard ?? '')).toContain(`${m14}/`)
    await card(page, m14).locator('[data-map-link]').focus()
    await page.keyboard.press('Enter')
    await expect.poll(async () => (await card(page, m14).boundingBox())!.width).toBeLessThanOrEqual(was.width + 1)
    const again = (await still(page, m14))!
    if (size.width > 1000) {
      expect(again.width).toBeLessThan(was.width - 20)
      expect(again.y + again.height).toBeLessThanOrEqual(all.y + all.height)
    } else for (const k of ['x', 'y', 'width'] as const) expect(Math.abs(again[k] - was[k]), k).toBeLessThan(1)
    await page.goBack()
    await expect.poll(() => at(page)).toBeNull()
  })
}

for (const [width, height] of [[390, 664], [430, 932], [768, 1024]] as const) {
  test(`in a high window a milestone's title and its bar show with text of any size@${width}`, async ({ page, baseURL }) => {
    const title = 'Phones first: every page works with one thumb, also in the dark'
    const snapshot = busyMap(12)
    snapshot.cards = snapshot.cards.map((c) => (c.id === m14 ? { ...c, title } : c))
    for (const percent of [100, 150, 175, 200]) {
      await page.addInitScript((p) => document.addEventListener('DOMContentLoaded', () => (document.documentElement.style.fontSize = `${p}%`)), percent)
      await open(page, baseURL, `/map?at=${m14}`, { width, height }, snapshot)
      await expect(card(page, m14).locator('[data-map-title]')).toBeVisible()
      await still(page, m14)
      const seen = await card(page, m14).evaluate((e) => {
        const [title, bar] = [e.querySelector<HTMLElement>('[data-map-title]')!, e.querySelector('[data-map-bar]')!]
        const header = title.parentElement!.parentElement!.getBoundingClientRect()
        const [t, b] = [title.getBoundingClientRect(), bar.getBoundingClientRect()]
        const lines = title.clientHeight / parseFloat(getComputedStyle(title).lineHeight)
        const lost = [...e.querySelectorAll('article a, article button')].filter((a) => {
          const r = a.getBoundingClientRect()
          return !a.closest('[inert]') && (r.bottom > header.bottom + 1 || r.right > header.right || !r.width)
        }).length
        const over = document.querySelector('[data-map] h1')!.getBoundingClientRect()
        return { clear: t.top >= over.bottom, title: t.bottom <= Math.min(header.bottom, b.top) + 0.5, whole: Math.abs(lines - Math.round(lines)) < 0.1, bar: b.height > 0 && b.bottom <= header.bottom + 0.5, lost }
      })
      expect(seen, `${percent} %`).toEqual({ clear: true, title: true, whole: true, bar: true, lost: 0 })
    }
  })
}

test('lines are thin, the dotted ones a little thicker, a project has a thick one, and the one in hand has another colour', async ({ page, baseURL }) => {
  await open(page, baseURL, `/map?at=${m14}`, desktop, besideMap(3))
  await still(page, m14)
  const look = () => page.locator('[data-map-line]').evaluateAll((all) => all.map((g) => ({ kind: (g as HTMLElement).dataset.mapLine!, moves: !!g.querySelector('[data-moves]'), mine: (g as HTMLElement).dataset.mine !== undefined, color: getComputedStyle(g).color, width: parseFloat(g.querySelector('path')!.getAttribute('stroke-width')!) })))
  await card(page, `${m14}/i1364`).locator('[data-map-link]').focus()
  await expect(page.locator('[data-map-line][data-mine]').first()).toBeAttached()
  const lines = await look()
  const widthsOf = (is: (l: (typeof lines)[number]) => boolean) => [...new Set(lines.filter(is).map((l) => l.width))]
  expect(widthsOf((l) => l.kind !== 'owns' && l.kind !== 'on')).toEqual([1.8])
  expect(widthsOf((l) => l.kind === 'on')).toEqual([2.6])
  expect(lines.filter((l) => l.moves)).toEqual([])
  expect(Math.max(...widthsOf((l) => l.kind === 'owns'))).toBeGreaterThan(3)
  expect(Math.max(...widthsOf((l) => l.kind === 'owns'))).toBeLessThanOrEqual(5)
  const colors = (mine: boolean) => new Set(lines.filter((l) => l.mine === mine).map((l) => l.color))
  expect(colors(true).size).toBe(1)
  expect(colors(false).has([...colors(true)][0]!)).toBe(false)
})

test('two running milestones and many idle projects fill the window, also when the browser kept one column', async ({ page, baseURL }) => {
  await page.addInitScript(() => {
    localStorage.setItem('desk-map-wide', JSON.stringify({ v: 4, columns: 1, row: 4, slots: { cells: { 'team-a/warehouse/m9': 0, 'team-a/shop/m14': 1 } } }))
    localStorage.setItem('desk-map-phone', '{}')
  })
  await open(page, baseURL, '/map', { width: 1440, height: 900 }, quietMap())
  const [a, b] = [(await still(page, 'team-a/warehouse/m9'))!, (await still(page, m14))!]
  expect(a.x + a.width).toBeLessThan(b.x)
  expect(Math.abs(a.y - b.y)).toBeLessThan(1)
  const all = (await page.locator('[data-map-canvas]').boundingBox())!
  const cards = await page.locator('[data-map-card]').evaluateAll((list) => list.map((e) => e.getBoundingClientRect().toJSON() as DOMRect))
  const [left, right] = [Math.min(...cards.map((r) => r.x)), Math.max(...cards.map((r) => r.right))]
  expect(right - left).toBeGreaterThan((all.width - 32) * 0.9)
  // No name of a project is cut, and the first map's memory is gone.
  const cut = await page.locator('article:is([data-form=project], [data-form=lead]) .truncate').evaluateAll((list) => list.filter((e) => e.scrollWidth > e.clientWidth).map((e) => e.textContent))
  expect(cut).toEqual([])
  expect(await page.evaluate(() => localStorage.getItem('desk-map-phone'))).toBeNull()
})

// On a phone the whole map has no room for them: the milestone names what is at work.
for (const [size, path] of [[{ width: 1440, height: 900 }, '/map'], [{ width: 768, height: 1024 }, '/map'], [{ width: 375, height: 812 }, `/map?at=${m14}`]] as const) {
  test(`releases are diamonds at every size@${size.width}${path === '/map' ? '' : ' in the milestone'}`, async ({ page, baseURL }) => {
    await open(page, baseURL, path, size, quietMap())
    await still(page, m14)
    const releases = page.locator('article:is([data-form=tag], [data-form=mark])')
    await expect(releases).toHaveCount(6)
    expect(await releases.locator('[data-look]').evaluateAll((all) => all.map((e) => (e as HTMLElement).dataset.look))).toEqual(['done', 'done', 'done', 'wait', 'wait', 'wait'])
    await expect(releases.locator('[data-map-seal=release]')).toHaveCount(6)
    // A label is whole or not there.
    expect(await releases.locator('.truncate').evaluateAll((all) => all.filter((e) => e.scrollWidth > e.clientWidth).map((e) => e.textContent))).toEqual([])
    if (path !== '/map') await expect(page.getByRole('link', { name: /Release 2026\.12\.96/ })).toBeAttached()
  })
}

test('a milestone alone on a phone is as wide as the whole map: a drag stays on it, zooming out leaves it', async ({ page, baseURL }) => {
  const few = busyMap(1)
  const cards = few.cards.filter((c) => ['team-a/shop', m14, `${m14}/i1300`, `${m14}/i1364`].includes(c.id))
  await open(page, baseURL, `/map?at=${m14}`, { width: 375, height: 812 }, { ...few, cards, links: [few.links[0]!] })
  const box = (await still(page, m14))!
  await page.mouse.move(box.x + 100, box.y + 100)
  await page.mouse.down()
  await page.mouse.move(box.x + 100, box.y + 60, { steps: 4 })
  await page.mouse.up()
  await page.waitForTimeout(200)
  expect(at(page)).toBe(m14)
  await page.keyboard.press('-')
  await expect.poll(() => at(page)).toBeNull()
})

test('on a phone a bar covers no part of a button: the milestone around an issue shows its own once it is in view', async ({ page, baseURL }) => {
  await open(page, baseURL, `/map?at=${m14}/i1366`, { width: 375, height: 812 }, busyMap(40))
  await covers(page, `${m14}/i1366`)
  await still(page, `${m14}/i1366`)
  await expect(card(page, `${m14}/i1366`).locator('[data-map-open]')).toBeVisible()
  await expect(card(page, m14).locator('[data-map-open]:visible')).toHaveCount(0)
  await page.keyboard.press('Escape')
  await expect(card(page, m14).locator('[data-map-open]')).toBeVisible()
})

// The bar scrolls where its buttons do not fit.
const controls = (page: Page) => page.getByRole('group', { name: 'Map controls' })
const inBar = (l: Locator) =>
  l.evaluate((e) => {
    const [b, bar] = [e.getBoundingClientRect(), e.closest('[role="group"]')!.getBoundingClientRect()]
    return b.left >= bar.left && b.right <= bar.right && bar.left >= 0 && bar.right <= innerWidth
  })
for (const [width, percent] of [
  [320, 100],
  [375, 200],
] as const)
  test(`Tab brings each button of the bar into view@${width}, ${percent} %`, async ({ page, baseURL }) => {
    await page.addInitScript((p) => document.addEventListener('DOMContentLoaded', () => (document.documentElement.style.fontSize = `${p}%`)), percent)
    await open(page, baseURL, `/map?at=${m14}`, { width, height: 700 })
    await controls(page).getByRole('button').first().focus()
    const on = controls(page).locator(':focus')
    for (let name: string | null = ''; name !== 'Whole map'; ) {
      await page.keyboard.press('Tab')
      name = await on.getAttribute('aria-label')
      await expect.poll(() => inBar(on), name!).toBe(true)
    }
  })

for (const [width, column] of [
  [375, false],
  [768, false],
  [1280, true],
] as const)
  test(`with text at 200 % the bar shows where more buttons are@${width}`, async ({ page, baseURL }) => {
    await page.addInitScript(() => document.addEventListener('DOMContentLoaded', () => (document.documentElement.style.fontSize = '200%')))
    await open(page, baseURL, `/map?at=${m14}`, { width, height: 800 })
    if (column) await page.keyboard.press('t')
    await still(page, m14)
    const bar = controls(page)
    expect(await bar.evaluate((e) => e.clientWidth)).toBeGreaterThan(200)
    const b = (await bar.boundingBox())!
    // A few pixels above the buttons' signs, at both ends.
    const ends = async (to: 'start' | 'end') => {
      await bar.evaluate((e, end) => (e.scrollLeft = end ? e.scrollWidth : 0), to === 'end')
      return Promise.all([b.x + 2, b.x + b.width - 6].map(async (x) => (await page.screenshot({ clip: { x, y: b.y + 24, width: 4, height: 2 } })).toString('base64')))
    }
    const [start, end] = [await ends('start'), await ends('end')]
    expect(start[1], 'more at the end').not.toBe(end[1])
    expect(end[0], 'more at the start').not.toBe(start[0])
  })
