// The map of one project on the live map (docs/specs/desk-live-map.spec.md, "L5. A
// project's own map"): how one gets in and out again, and its finished milestones.
import { expect, test, type Locator, type Page } from '@playwright/test'
import type { MapSnapshot, PastMilestones } from '../src/generated/views'
import { a11yViolations, innerScrollers, widths } from './desk'
import { agentCard, map } from './fixtures/map'
import { loyalty, milestone14 } from './fixtures/mapPages'
import { bare, finished, idle, month, past, pastOf, shop, withDone } from './fixtures/mapPast'
import { journeyAt } from './journey'
import { change, open, pincher, turn } from './live-map'

const desktop = { width: 1280, height: 800 }
type Size = { width: number; height: number }
const sizes: Size[] = [...widths, { width: 1440, height: 900 }]
const api = '/projects/team-a/shop'
const none = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }

// A server whose past a check can change. fails: so many answers fail first.
interface Server {
  past: PastMilestones
  fails?: number
  waits?: Promise<unknown>
  milestone?: (iid: number) => unknown
  plan?: () => Promise<unknown>
  asked: number
}
// answerOf: %14 still runs, the others are done.
const answerOf = (iid: number): unknown => (iid === 14 ? milestone14 : finished(iid))
const serve = (past: PastMilestones, more: Partial<Server> = {}): Server => ({ past, asked: 0, ...more })
const start = (page: Page, baseURL: string | undefined, path: string, size: Size, snapshot: MapSnapshot, server: Server) =>
  open(page, baseURL, path, size, snapshot, async (p) => {
    await p.addInitScript(() => {
      const w = window as unknown as { __streams: number }
      w.__streams = 0
      const Fake = window.EventSource
      window.EventSource = class extends Fake {
        constructor(url: string | URL) {
          super(url)
          if (String(url).endsWith('/map/events')) w.__streams++
        }
      }
    })
    await p.route(`**/api/v1${api}/milestones/*`, async (r) => {
      const what = new URL(r.request().url()).pathname.split('/').at(-1)!
      if (what !== 'past') return r.fulfill({ status: 200, json: (server.milestone ?? answerOf)(Number(what)) })
      server.asked++
      await server.waits
      if (server.fails) {
        server.fails--
        return r.fulfill({ status: 500, json: { error: 'no answer' } })
      }
      return r.fulfill({ status: 200, json: server.past })
    })
    await p.route(`**/api/v1${api}/plans/loyalty`, async (r) => (server.plan ? r.fulfill({ status: 200, json: await server.plan() }) : r.fallback()))
  })

// The whole map waits behind that of a project, inert.
const canvas = (page: Page) => page.locator('[data-map-canvas]:not([inert])')
const on = (page: Page, id: string) => canvas(page).locator(`[data-map-card="${id}"]`)
const link = (page: Page, id: string) => on(page, id).locator('[data-map-link]')
const search = (page: Page) => new URL(page.url()).search
const goes = (page: Page, to: string) => expect.poll(() => search(page)).toBe(to)
const inside = (page: Page, at?: string) => goes(page, `?in=${shop}${at ? `&at=${at}` : ''}`)
const over = (page: Page) => page.locator('[data-map-page]')
// still waits until a card has not moved for a while: two reads in a row may be equal
// before a flight has begun.
async function still(what: Locator) {
  let last = await what.boundingBox()
  await expect
    .poll(async () => {
      const before = last
      await what.page().waitForTimeout(200)
      last = await what.boundingBox()
      return !!last && JSON.stringify(before) === JSON.stringify(last)
    })
    .toBe(true)
  return last!
}
const middle = async (what: Locator) => {
  const b = await still(what)
  return { x: b.x + b.width / 2, y: b.y + b.height / 2 }
}
const places = (page: Page) => page.evaluate(() => ['desk-map-wide', 'desk-map-tall'].map((k) => localStorage.getItem(k)))
const lines = (page: Page) => canvas(page).locator('[data-map-card]:has(> article:is([data-form=past], [data-form=month])) > [data-map-link]')
// reach presses Tab until a card has the focus: the map moves along.
async function reach(page: Page, id: string, key = 'Tab') {
  for (let n = 0; n < 120; n++) {
    if (await page.evaluate((x) => document.activeElement?.matches('[data-map-link]') && document.activeElement.closest<HTMLElement>('[data-map-card]')?.dataset.mapCard === x, id)) return
    await page.keyboard.press(key)
    await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))))
  }
  throw new Error(`no way to ${id} with ${key}`)
}
// pause ends a push of the wheel.
const pause = (page: Page) => page.waitForTimeout(400)

for (const size of sizes)
  test(`the keys lead from the whole map to a finished milestone's page and back@${size.width}`, journeyAt(size.width), async ({ page, baseURL }) => {
    const problems = await start(page, baseURL, '/map', size, withDone(118), serve(pastOf(118)))
    await expect(link(page, shop)).toHaveAttribute('aria-label', /118 done/)
    await expect(page.locator('[data-map-card*="/past/"]')).toHaveCount(0)
    await still(on(page, shop))
    await link(page, shop).focus()
    await page.keyboard.press('Enter')
    await goes(page, `?at=${shop}`)
    const [before, kept] = [await still(on(page, shop)), await places(page)]
    await page.keyboard.press('Enter')
    await inside(page)
    await expect(link(page, shop)).toBeFocused()
    await reach(page, past(1000))
    await page.keyboard.press('Enter')
    await goes(page, `?in=${shop}&at=${past(1000)}&page=1`)
    await expect(over(page).getByRole('heading', { level: 1 })).toHaveText('Gift cards')
    await expect(over(page)).toBeFocused()
    await page.keyboard.press('Escape')
    await inside(page, past(1000))
    await expect(link(page, past(1000))).toBeFocused()
    await page.keyboard.press('Escape')
    await inside(page)
    await still(on(page, shop))
    await page.keyboard.press('Escape')
    await goes(page, `?at=${shop}`)
    await expect(link(page, shop)).toBeFocused()
    expect(await still(on(page, shop))).toEqual(before)
    expect(await places(page)).toEqual(kept)
    expect(await page.evaluate(() => (window as unknown as { __streams: number }).__streams)).toBe(1)
    expect(problems).toEqual(none)
  })

for (const size of sizes)
  test(`every way in and every way out@${size.width}`, async ({ page, baseURL }) => {
    await start(page, baseURL, `/map?at=${shop}`, size, withDone(30), serve(pastOf(30)))
    const before = await still(on(page, shop))
    const at = { x: before.x + before.width / 2, y: before.y + 20 }
    // Beside the cards: the Desk's rail stands at the left of the map.
    const ground = (await canvas(page).boundingBox())!
    const free = { x: ground.x + 8, y: ground.y + ground.height / 2 }
    const ways: [string, () => Promise<unknown>, string, () => Promise<unknown>][] = [
      ['a push', () => turn(page, at, -120, 2), 'a push', () => turn(page, free, 120, 2)],
      ['+', () => page.keyboard.press('+'), '-', () => page.keyboard.press('-')],
      ['a click', () => page.mouse.click(at.x, at.y), 'Back to the map', () => page.getByRole('button', { name: 'Back to the map' }).click()],
      ['Open', () => page.getByRole('link', { name: 'Open shop' }).filter({ visible: true }).first().click(), 'the Back of the browser', () => page.goBack()],
      ['a pinch on a trackpad', () => turn(page, at, -40, 2, true), 'one outwards', () => turn(page, free, 40, 2, true)],
    ]
    for (const [name, enter, back, leave] of ways) {
      await pause(page)
      await enter()
      await expect.poll(() => search(page), name).toBe(`?in=${shop}`)
      await expect(on(page, month('2026-11')), name).toBeVisible()
      await still(on(page, shop))
      await pause(page)
      await leave()
      await expect.poll(() => search(page), back).toBe(`?at=${shop}`)
      await expect(page.locator('[data-map-canvas]'), back).toHaveCount(1)
      expect(await still(on(page, shop)), back).toEqual(before)
    }
  })

test('two fingers lead in and out', async ({ page, baseURL }) => {
  await start(page, baseURL, `/map?at=${shop}`, { width: 390, height: 844 }, withDone(30), serve(pastOf(30)))
  const b = await still(on(page, shop))
  const pinch = await pincher(page)
  await pinch(50, 130, b.y + b.height / 2)
  await inside(page)
  await page.waitForTimeout(600)
  await pinch(130, 50, 400)
  await goes(page, `?at=${shop}`)
})

test('one fast push stops at the card of the project, and the next one opens its map', async ({ page, baseURL }) => {
  await start(page, baseURL, '/map', desktop, withDone(30), serve(pastOf(30)))
  await turn(page, await middle(on(page, shop)), -120, 70)
  await goes(page, `?at=${shop}`)
  await expect(page.locator('[data-map-canvas]')).toHaveCount(1)
  await pause(page)
  await turn(page, await middle(on(page, shop)), -120, 40)
  await inside(page)
  // What is left of the push zooms nothing there.
  const b = await still(on(page, shop))
  expect(b.width).toBeLessThan(620)
})

test('without motion a map opens at once', async ({ page, baseURL }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await start(page, baseURL, `/map?at=${shop}`, desktop, withDone(30), serve(pastOf(30)))
  await still(on(page, shop))
  await link(page, shop).focus()
  await page.keyboard.press('Enter')
  await inside(page)
  expect(await page.evaluate(() => document.getAnimations().filter((a) => a.effect?.getComputedTiming().duration === 420).length)).toBe(0)
  await page.keyboard.press('Escape')
  await goes(page, `?at=${shop}`)
  await expect(page.locator('[data-map-canvas]')).toHaveCount(1)
})

test('a map opened by a link says where one is, lasts over a reload and leads to the whole one', async ({ page, baseURL }) => {
  await start(page, baseURL, `/map?in=${shop}`, desktop, withDone(30), serve(pastOf(30)))
  const trail = page.locator('[data-map-trail]')
  await expect(trail).toHaveText(/Map\s*shop/)
  await page.reload()
  await inside(page)
  await expect(on(page, month('2026-11'))).toBeVisible()
  await page.keyboard.press('Escape')
  await goes(page, `?at=${shop}`)
})

// Links: what is done is on the map of its project, and what nobody knows leads around it.
const links: [from: string, to: string][] = [
  [`?at=${past(990)}`, `?in=${shop}&at=${past(990)}`],
  [`?at=${past(990)}&page=1`, `?in=${shop}&at=${past(990)}&page=1`],
  [`?at=${past(990)}/i77`, `?in=${shop}&at=${past(990)}`],
  [`?at=${past(970)}`, `?in=${shop}&at=${past(970)}`],
  [`?at=${past(4)}`, `?in=${shop}`],
  [`?in=${shop}&at=${month('2026-10')}`, `?in=${shop}&at=${month('2026-10')}`],
  [`?in=${shop}&at=${shop}/m14/i282`, `?in=${shop}&at=${shop}/m14/i282`],
  [`?at=${shop}/m14`, `?at=${shop}/m14`],
  ['?in=team-a/nothing', ''],
]
for (const [from, to] of links)
  test(`the address ${from} leads to ${to || 'the whole map'}`, async ({ page, baseURL }) => {
    await start(page, baseURL, `/map${from}`, desktop, withDone(40), serve(pastOf(40)))
    await goes(page, to)
    await page.waitForTimeout(500)
    expect(search(page)).toBe(to)
    const id = new URLSearchParams(to).get('at')
    if (to.includes('page=1')) await expect(over(page)).toHaveAttribute('data-map-page', id!)
    else if (id) await expect(on(page, id)).toBeVisible()
  })

// The map has no draft any more once its plan is done, so the plan says what it became. The
// address stays until it has, and then leads to the milestone, or to what is left.
for (const [page1, became, to] of [
  ['', 14, `?in=${shop}&at=${shop}/m14`],
  ['&page=1', 14, `?in=${shop}&at=${shop}/m14&page=1`],
  ['', undefined, `?in=${shop}`],
] as const)
  test(`an old address of a draft${page1} on the map of its project leads to ${became ? 'its milestone' : 'the project'}`, async ({ page, baseURL }) => {
    let says = () => {}
    const asked = new Promise<void>((r) => (says = r))
    const drafts = loyalty.drafts.map((d) => ({ ...d, createdMilestoneIID: became }))
    const from = `?in=${shop}&at=${shop}/plan/loyalty/d2${page1}`
    const server = serve(pastOf(14), { plan: () => asked.then(() => ({ ...loyalty, drafts })) })
    await start(page, baseURL, `/map${from}`, desktop, withDone(14), server)
    await expect.poll(() => server.asked).toBe(1)
    await page.waitForTimeout(500)
    expect(search(page)).toBe(from)
    says()
    await goes(page, to)
    if (page1) await expect(over(page)).toHaveAttribute('data-map-page', `${shop}/m14`)
    else await expect(on(page, became ? `${shop}/m14` : shop)).toBeInViewport()
  })

for (const size of sizes)
  for (const colorScheme of ['light', 'dark'] as const)
    test(`each line of 1, 14 and 60 milestones in a month is a target of its own@${size.width} ${colorScheme}`, async ({ page, baseURL }) => {
      await page.emulateMedia({ colorScheme })
      for (const n of [1, 14, 60]) {
        await start(page, baseURL, `/map?in=${shop}`, size, withDone(n), serve(pastOf(n, 60)))
        await reach(page, month('2026-11'))
        await expect(on(page, month('2026-11'))).toContainText(`${n} done`)
        // Down to where the lines fill the window.
        await reach(page, past(1000 - Math.min(n - 1, 8)))
        await still(on(page, past(1000 - Math.min(n - 1, 8))))
        const all = await lines(page).evaluateAll((e) => e.map((x) => x.getBoundingClientRect().toJSON() as DOMRect).filter((r) => r.x > -100))
        expect(all.length).toBeGreaterThan(Math.min(n, 5))
        for (const [i, a] of all.entries()) {
          expect(Math.min(a.width, a.height)).toBeGreaterThanOrEqual(24)
          for (const b of all.slice(i + 1)) expect(a.x < b.right - 0.1 && b.x < a.right - 0.1 && a.y < b.bottom - 0.1 && b.y < a.bottom - 0.1).toBe(false)
        }
        // The number is whole, and a title that is cut says so.
        const line = on(page, past(1000 - Math.min(n - 1, 8)))
        await expect(line).toContainText(`%${1000 - Math.min(n - 1, 8)}`)
        expect(await line.locator('[data-map-name]').evaluate((e) => getComputedStyle(e).textOverflow)).toBe('ellipsis')
      }
      expect(await a11yViolations(page)).toEqual([])
      expect(await innerScrollers(page)).toEqual([])
    })

for (const size of sizes)
  test(`with text twice as large the lines keep their number and their title@${size.width}`, async ({ page, baseURL }) => {
    await page.addInitScript(() => document.addEventListener('DOMContentLoaded', () => (document.documentElement.style.fontSize = '200%')))
    await start(page, baseURL, `/map?in=${shop}`, size, withDone(14), serve(pastOf(14)))
    await reach(page, past(999))
    await still(on(page, past(999)))
    for (const iid of [1000, 999]) {
      const [box, ref, name] = await on(page, past(iid)).evaluate((c) => [c, c.querySelector('.font-mono')!, c.querySelector('[data-map-name]')!].map((e) => e.getBoundingClientRect().toJSON() as DOMRect))
      expect(ref!.right).toBeLessThan(box!.right)
      expect(name!.width).toBeGreaterThan(40)
      expect(name!.bottom).toBeLessThanOrEqual(box!.bottom + 1)
    }
  })

for (const size of sizes)
  test(`a month opens where it stands, closes the other one and closes again@${size.width}`, async ({ page, baseURL }) => {
    await start(page, baseURL, `/map?in=${shop}`, size, withDone(56), serve(pastOf(56)))
    const head = (m: string) => link(page, month(m))
    await reach(page, month('2026-11'))
    await expect(head('2026-11')).not.toHaveAttribute('aria-expanded')
    await reach(page, month('2026-09'))
    await reach(page, month('2026-10'), 'Shift+Tab')
    const opens = async (m: string) => {
      const before = await still(on(page, month(m)))
      await head(m).click()
      await expect(head(m)).toHaveAttribute('aria-expanded', 'true')
      const after = await still(on(page, month(m)))
      expect(Math.abs(after.y - before.y)).toBeLessThan(1.5)
      await inside(page, month(m))
    }
    await opens('2026-10')
    await expect(on(page, past(986))).toBeVisible()
    await reach(page, month('2026-09'))
    await opens('2026-09')
    await reach(page, month('2026-10'), 'Shift+Tab')
    await expect(head('2026-10')).toHaveAttribute('aria-expanded', 'false')
    await expect(on(page, past(986))).toHaveCount(0)
    // A push on its line, and the same again.
    await pause(page)
    await turn(page, await middle(on(page, month('2026-10'))), -120, 2)
    await expect(head('2026-10')).toHaveAttribute('aria-expanded', 'true')
    await pause(page)
    await turn(page, await middle(on(page, month('2026-10'))), -120, 2)
    await expect(head('2026-10')).toHaveAttribute('aria-expanded', 'false')
    // Escape closes the one that is open.
    await opens('2026-10')
    await page.keyboard.press('Escape')
    await expect(head('2026-10')).toHaveAttribute('aria-expanded', 'false')
  })

test('the keys reach all of 450 finished milestones', async ({ page, baseURL }) => {
  test.slow()
  await start(page, baseURL, `/map?in=${shop}`, desktop, withDone(450), serve(pastOf(450, 150)))
  await reach(page, month('2026-11'))
  const seen = new Set<string>()
  for (let i = 0; i < 460; i++) {
    await page.keyboard.press('Tab')
    await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))))
    const id = await page.evaluate(() => document.activeElement?.closest<HTMLElement>('[data-map-card]')?.dataset.mapCard ?? '')
    if (id.includes('/past/')) await page.keyboard.press('Enter')
    else if (id) seen.add(id)
    else break
  }
  expect([...seen].filter((id) => /\/m\d{3,4}$/.test(id))).toHaveLength(450)
})

test('what runs shows at once, and nothing moves when the past comes; what fails can be tried again', async ({ page, baseURL }) => {
  let comes = () => {}
  const server = serve(pastOf(30), { waits: new Promise<void>((r) => (comes = r)), fails: 1 })
  await start(page, baseURL, `/map?in=${shop}`, desktop, withDone(30), server)
  const note = (says: string) => canvas(page).locator(`[data-map-note-line=${says}]`)
  await expect(note('loading')).toBeVisible()
  const cards = [shop, `${shop}/m14`, `${shop}/m15`]
  const boxes = () => Promise.all(cards.map((id) => on(page, id).boundingBox()))
  await still(on(page, shop))
  const before = await boxes()
  comes()
  await expect(note('failed')).toBeVisible()
  await note('failed').getByRole('button', { name: 'Try again' }).click()
  await expect(on(page, month('2026-11'))).toBeVisible()
  await expect(canvas(page).locator('[data-map-note-line]')).toHaveCount(0)
  expect(await boxes()).toEqual(before)
  expect(server.asked).toBe(2)
})

test('a link into the past that does not load leaves the map usable, and can be tried again', async ({ page, baseURL }) => {
  const link = `/map?in=${shop}&at=${past(1000 - 20)}`
  const note = canvas(page).locator('[data-map-note-line=failed]')
  await start(page, baseURL, link, desktop, withDone(30), serve(pastOf(30), { fails: 1 }))
  await expect(note).toBeVisible()
  await inside(page, past(1000 - 20))
  await note.getByRole('button', { name: 'Try again' }).click()
  await expect(on(page, past(1000 - 20))).toBeVisible()
  // One who goes on meanwhile gets the address of what is in view.
  await start(page, baseURL, link, desktop, withDone(30), serve(pastOf(30), { fails: 1 }))
  await expect(note).toBeVisible()
  await pause(page)
  await turn(page, await middle(on(page, shop)), -120, 40)
  await inside(page, shop)
})

test('a failed load is not said over the line of one that has just ended', async ({ page, baseURL }) => {
  const server = serve(pastOf(3))
  await start(page, baseURL, `/map?in=${shop}`, desktop, withDone(3), server)
  await expect(on(page, past(1000))).toBeVisible()
  await ends(page, server, 4)
  const line = on(page, `${shop}/m14`)
  await expect(line.locator('article')).toHaveAttribute('data-form', 'past')
  const before = await still(line)
  server.fails = 1
  await change(page, { cards: [withDone(5).cards.find((c) => c.id === shop)!] })
  const note = canvas(page).locator('[data-map-note-line=failed]')
  await expect(note).toBeAttached()
  expect(await still(line)).toEqual(before)
  expect((await note.boundingBox())!.y).toBeGreaterThan(before.y + before.height)
})

test('when the history database stops answering, what one sees of the past stays', async ({ page, baseURL }) => {
  const server = serve(pastOf(3))
  await start(page, baseURL, `/map?in=${shop}`, desktop, withDone(3), server)
  await expect(on(page, past(1000))).toBeVisible()
  const before = await still(on(page, past(1000)))
  const all = server.past
  server.past = { milestones: [], history: false, more: false }
  await ends(page, server, 4)
  await expect(on(page, `${shop}/m14`).locator('article')).toHaveAttribute('data-form', 'past')
  expect(await still(on(page, past(1000)))).toEqual(before)
  const note = canvas(page).locator('[data-map-note-line]')
  await expect(note).toHaveAttribute('data-map-note-line', 'failed')
  server.past = { ...all, milestones: [...server.past.milestones, ...all.milestones] }
  await note.getByRole('button', { name: 'Try again' }).click()
  await expect(note).toHaveCount(0)
  await expect(on(page, month('2026-11'))).toContainText('4 done')
})

test('a map that closes takes no focus any more', async ({ page, baseURL }) => {
  await start(page, baseURL, `/map?in=${shop}`, desktop, withDone(14), serve(pastOf(14)))
  await still(on(page, shop))
  // How many maps one can get to, in each frame until the project's has gone.
  const most = page.evaluate(
    () =>
      new Promise<number>((done) => {
        let most = 0
        const look = () => {
          most = Math.max(most, document.querySelectorAll('[data-map-canvas]:not([inert])').length)
          if (new URLSearchParams(location.search).has('in') || document.querySelectorAll('[data-map-canvas]').length > 1) requestAnimationFrame(look)
          else done(most)
        }
        look()
      }),
  )
  await page.keyboard.press('Escape')
  expect(await most).toBe(1)
  await expect(link(page, shop)).toBeFocused()
})

test('pressed twice in a row, Escape leaves from further down', async ({ page, baseURL }) => {
  await start(page, baseURL, `/map?in=${shop}&at=${past(1000)}`, desktop, withDone(30), serve(pastOf(30)))
  await still(on(page, past(1000)))
  await page.keyboard.press('Escape')
  await page.keyboard.press('Escape')
  await goes(page, `?at=${shop}`)
})

test('the shelf says what is not there', async ({ page, baseURL }) => {
  const note = (says: string) => canvas(page).locator(`[data-map-note-line=${says}]`)
  await start(page, baseURL, `/map?in=${shop}`, desktop, withDone(1), serve({ ...pastOf(1), history: false }))
  await expect(note('noHistory')).toContainText('history database')
  await expect(on(page, past(1000))).toBeVisible()
  await start(page, baseURL, `/map?in=${shop}`, desktop, withDone(14), serve({ ...pastOf(14), more: true }))
  await expect(note('more').getByRole('link')).toHaveAttribute('href', `${api}?tab=history`)
  // Nothing runs: one line says so, and the past comes first. With neither there is nothing.
  await start(page, baseURL, `/map?in=${shop}`, desktop, idle(14), serve(pastOf(14)))
  await expect(note('idle')).toBeVisible()
  await expect(on(page, past(1000))).toBeVisible()
  await start(page, baseURL, `/map?in=${shop}`, desktop, idle(0), serve(pastOf(0)))
  await expect(note('empty')).toBeVisible()
  await expect(canvas(page).locator('[data-map-card]')).toHaveCount(1)
})

test('only what is in the project is there, and an agent that starts appears', async ({ page, baseURL }) => {
  const started = { ...agentCard, id: `${shop}/t/shop-m14-pilot`, iid: undefined, title: 'Payment providers', agentInfo: { role: 'pilot' as const, task: 'shop-m14-pilot', since: agentCard.agentInfo!.since } }
  await start(page, baseURL, `/map?in=${shop}`, desktop, withDone(14), serve(pastOf(14)))
  await expect(on(page, `${shop}/m14`)).toBeVisible()
  await expect(canvas(page).locator('[data-map-card]:not([data-map-card^="team-a/shop"])')).toHaveCount(0)
  await change(page, { cards: [started], links: [{ from: started.id, to: `${shop}/m14`, kind: 'on' }] })
  await expect(on(page, started.id)).toHaveCount(1)
})

// One that ends while one looks: m14 is done, and the next answer has it.
const ends = (page: Page, server: Server, done: number, from = map) => {
  const before = server.past.milestones
  server.past = { ...server.past, milestones: [{ iid: 14, title: 'Payment providers', webURL: '', doneAt: new Date(Date.UTC(2026, 10, 10, 11)).toISOString(), merged: 5, total: 5 }, ...before] }
  const card = withDone(done).cards.find((c) => c.id === shop)!
  const gone = from.cards.filter((c) => c.id.startsWith(`${shop}/m14`)).map((c) => c.id)
  return change(page, { cards: [card], gone, goneLinks: from.links.filter((l) => gone.includes(l.from) || gone.includes(l.to)) })
}
test('one that ends gets a line, and nothing in view moves until one leaves', async ({ page, baseURL }) => {
  const server = serve(pastOf(14))
  await start(page, baseURL, `/map?in=${shop}`, desktop, withDone(14), server)
  const stay = [shop, `${shop}/m15`, month('2026-11'), past(1000), past(999)]
  await expect(on(page, past(1000))).toBeVisible()
  await still(on(page, shop))
  const boxes = () => Promise.all(stay.map((id) => on(page, id).boundingBox()))
  const before = await boxes()
  await ends(page, server, 15)
  await expect(on(page, `${shop}/m14`)).toContainText('Payment providers')
  await expect(on(page, `${shop}/m14`).locator('article')).toHaveAttribute('data-form', 'past')
  expect(await boxes()).toEqual(before)
  await page.keyboard.press('Escape')
  await goes(page, `?at=${shop}`)
  await expect(link(page, shop)).toHaveAttribute('aria-label', /15 done/)
  // It has its place in its month the next time.
  await still(on(page, shop))
  await page.keyboard.press('Enter')
  await expect(on(page, month('2026-11'))).toContainText('15 done')
})
for (const writes of [false, true])
  test(`one that ends while it is in view on the map of its project moves no camera${writes ? ', nor beside the panel' : ''}`, async ({ page, baseURL }) => {
    const server = serve(pastOf(14))
    await start(page, baseURL, `/map?in=${shop}&at=${shop}/m14`, desktop, withDone(14), server)
    await still(on(page, `${shop}/m14`))
    if (writes) {
      await page.keyboard.press('t')
      await expect(page.locator('[data-map-panel] [data-map-box] textarea')).toBeFocused()
      await still(on(page, `${shop}/m14`))
    }
    const stay = [shop, `${shop}/m15`, month('2026-11')]
    const boxes = () => Promise.all(stay.map(async (id) => ((await on(page, id).count()) ? on(page, id).boundingBox() : null)))
    const before = await boxes()
    expect(before.some(Boolean)).toBe(true)
    await ends(page, server, 15)
    await expect(on(page, `${shop}/m14/i282`)).toHaveCount(0)
    await expect.poll(() => server.asked).toBe(2)
    await page.waitForTimeout(600)
    expect(await boxes()).toEqual(before)
  })
// With so many issues at work the milestone is much higher than the window, so nothing is
// left in it when that one ends.
const high = (): MapSnapshot => {
  const one = map.cards.find((c) => c.id === `${shop}/m14/i282`)!
  return { ...withDone(14), cards: [...withDone(14).cards, ...Array.from({ length: 20 }, (_, i) => ({ ...one, id: `${shop}/m14/i${700 + i}`, iid: 700 + i, needs: undefined }))] }
}
for (const writes of [false, true])
  test(`when nothing is left in the window the map ${writes ? 'stays as long as one writes' : 'goes to the project'}`, async ({ page, baseURL }) => {
    const server = serve(pastOf(14))
    const from = high()
    const issue = `${shop}/m14/i710`
    await start(page, baseURL, `/map?in=${shop}&at=${issue}`, desktop, from, server)
    await still(on(page, issue))
    await expect(link(page, shop)).not.toBeInViewport()
    if (writes) {
      await page.keyboard.press('t')
      await expect(page.locator('[data-map-panel] [data-map-box] textarea')).toBeFocused()
    }
    await ends(page, server, 15, from)
    await expect(on(page, issue)).toHaveCount(0)
    await expect.poll(() => server.asked).toBe(2)
    await inside(page, shop)
    if (!writes) return expect(on(page, shop)).toBeInViewport()
    await page.waitForTimeout(600)
    await expect(on(page, shop)).not.toBeInViewport()
  })
test('one that ends while one looks at it on the whole map leaves one there, and its page stays', async ({ page, baseURL }) => {
  const server = serve(pastOf(14))
  await start(page, baseURL, `/map?at=${shop}/m14`, desktop, withDone(14), server)
  await still(on(page, `${shop}/m14`))
  await ends(page, server, 15)
  await expect(on(page, `${shop}/m14`)).toHaveCount(0)
  await page.waitForTimeout(500)
  expect(search(page)).not.toContain('in=')
  await start(page, baseURL, `/map?in=${shop}&at=${shop}/m14&page=1`, desktop, withDone(14), (server.past = pastOf(14), server))
  await expect(over(page)).toHaveAttribute('data-map-page', `${shop}/m14`)
  await ends(page, server, 15)
  await expect(over(page).getByText('This is no longer on the map')).toBeVisible()
  await expect(over(page)).toHaveAttribute('data-map-page', `${shop}/m14`)
})

for (const size of sizes)
  test(`the page of a finished milestone says what came out of it@${size.width}`, async ({ page, baseURL }) => {
    const problems = await start(page, baseURL, `/map?in=${shop}&at=${past(1000)}&page=1`, size, withDone(14), serve(pastOf(14)))
    const side = over(page).locator('[data-map-page-side]')
    await expect(over(page).locator('[data-map-page-row]')).toHaveCount(11)
    const first = over(page).locator('[data-map-page-row]').first()
    await expect(first).toContainText('Gift card, part 12')
    await expect(first).toContainText('!711')
    await expect(first).toContainText('2026.10.4')
    await expect(first).toContainText('$2.10')
    await expect(first.getByRole('link')).toHaveAttribute('href', `${api}/milestones/1000/issues/511`)
    await over(page).getByRole('button', { name: 'Show older (2)' }).click()
    await expect(over(page).locator('[data-map-page-row]')).toHaveCount(13)
    await expect(over(page).locator('[data-map-page-row]').last()).toContainText('Skipped')
    await expect(over(page).locator('[data-map-page-retro]').getByRole('heading', { level: 3 })).toHaveText('What went well')
    await expect(over(page).locator('[data-map-page-retro] img')).toHaveCount(0)
    await expect(over(page).getByRole('link', { name: 'opened as #531' })).toHaveAttribute('href', /issues\/531$/)
    await expect(over(page).locator('[data-map-page-leftovers]')).toContainText('dismissed')
    await expect(side).toContainText('3d')
    await expect(side.locator('[data-map-page-cost]')).toContainText('$41.20')
    await expect(side.getByRole('link', { name: 'The page of the milestone' })).toHaveAttribute('href', `${api}/milestones/1000`)
    expect(await a11yViolations(page)).toEqual([])
    expect(problems).toEqual(none)
  })
test('the page leaves out what nobody stored, and says it of one that still has its tasks too', async ({ page, baseURL }) => {
  const server = serve(pastOf(14), { milestone: bare })
  await start(page, baseURL, `/map?in=${shop}&at=${past(1000)}&page=1`, desktop, withDone(14), server)
  await expect(over(page).locator('[data-map-page-row]')).toHaveCount(1)
  const side = over(page).locator('[data-map-page-side]')
  for (const word of ['Took', 'Cost', 'Releases']) await expect(side.locator('dt', { hasText: word })).toHaveCount(0)
  await expect(over(page).getByText('Retrospective')).toHaveCount(0)
  server.milestone = (iid) => ({ ...finished(iid), stored: undefined })
  await page.reload()
  await expect(over(page).locator('[data-map-page-row]')).toHaveCount(11)
})

test('Find has the finished milestones of the project, also in a month that is closed', async ({ page, baseURL }) => {
  await start(page, baseURL, `/map?in=${shop}`, desktop, withDone(56), serve(pastOf(56)))
  await expect(on(page, past(1000))).toBeVisible()
  await page.keyboard.press('/')
  await page.locator('[data-map-find] input').fill('960')
  await page.getByRole('option', { name: /%960/ }).click()
  await inside(page, past(960))
  await expect(on(page, past(960))).toBeInViewport()
  await expect(link(page, month('2026-09'))).toHaveAttribute('aria-expanded', 'true')
})

for (const size of sizes)
  test(`the list says the same, and the keys open a month and a page@${size.width}`, async ({ page, baseURL }) => {
    await start(page, baseURL, '/map?view=list', size, withDone(30), serve(pastOf(30)))
    const row = (id: string) => page.locator(`[data-map-row="${id}"]`)
    const number = row(shop).locator('[data-map-row-done]')
    await expect(number).toHaveText('30 done')
    await expect(page.getByText('No projects')).toHaveCount(0)
    await number.focus()
    await page.keyboard.press('Enter')
    await goes(page, `?in=${shop}&view=list`)
    await expect(row(past(1000))).toContainText('8 merged')
    await expect(row(past(986))).toHaveCount(0)
    const older = row(month('2026-10')).locator('[data-map-row-month]')
    await older.focus()
    await page.keyboard.press('Enter')
    await expect(older).toHaveAttribute('aria-expanded', 'true')
    await row(past(986)).locator('[data-map-row-open]').focus()
    await page.keyboard.press('Enter')
    await expect(over(page)).toHaveAttribute('data-map-page', past(986))
    await page.keyboard.press('Escape')
    await expect(row(past(986)).locator('[data-map-row-open]')).toBeFocused()
    expect(await a11yViolations(page)).toEqual([])
    await page.getByRole('button', { name: 'Back to the list' }).click()
    await expect(row('team-a/docs')).toBeVisible()
  })

test('the list says that there are no projects only when there are none', async ({ page, baseURL }) => {
  const { cards, links } = withDone(0)
  await start(page, baseURL, '/map?view=list', desktop, { cards, links, problems: [] }, serve(pastOf(0)))
  const row = page.locator(`[data-map-row="${shop}"]`)
  await expect(row).toBeVisible()
  await expect(page.getByText('No projects')).toHaveCount(0)
  await change(page, { gone: cards.map((c) => c.id), goneLinks: links })
  await expect(page.getByText('No projects')).toBeVisible()
  await expect(row).toHaveCount(0)
  await change(page, { cards: cards.filter((c) => c.kind === 'project') })
  await expect(row).toBeVisible()
  await expect(page.getByText('No projects')).toHaveCount(0)
})

test('a text for a new plan stays while one goes on to a finished milestone', async ({ page, baseURL }) => {
  await start(page, baseURL, `/map?in=${shop}`, desktop, withDone(14), serve(pastOf(14)))
  await expect(on(page, past(1000))).toBeVisible()
  await page.keyboard.press('t')
  const box = page.locator('[data-map-panel] [data-map-box] textarea')
  await box.fill('Gift cards by post')
  await link(page, past(999)).click()
  await expect(over(page)).toHaveAttribute('data-map-page', past(999))
  await expect(box).toHaveValue('Gift cards by post')
  await expect(page.locator('[data-map-panel]')).toHaveAttribute('data-map-panel-card', shop)
})

for (const size of sizes)
  test(`the number of finished milestones goes before the state of a project does@${size.width}`, async ({ page, baseURL }) => {
    for (const done of [0, 118]) {
      await start(page, baseURL, '/map', size, withDone(done), serve(pastOf(done)))
      await still(on(page, shop))
      for (let n = 0; n < 12; n++) {
        const face = on(page, shop)
        const says = face.locator('[data-map-done]')
        if (!done) await expect(says).toHaveCount(0)
        else if (await says.count()) {
          await expect(says).toContainText('118 done')
          const [c, s] = [(await face.boundingBox())!, (await says.boundingBox())!]
          expect(s.x + s.width).toBeLessThanOrEqual(c.x + c.width)
          expect(s.y + s.height).toBeLessThanOrEqual(c.y + c.height)
          await expect(face.locator('article')).toContainText('Working')
        }
        await turn(page, await middle(face), -60, 4)
        await pause(page)
        if (search(page).includes('in=')) break
      }
    }
  })

test('2000 finished milestones: a zoom stays smooth', async ({ page, baseURL }) => {
  await start(page, baseURL, `/map?in=${shop}&at=${month('2026-10')}`, desktop, withDone(2000), serve(pastOf(2000, 50)))
  await expect(link(page, month('2026-10'))).toHaveAttribute('aria-expanded', 'true')
  await page.keyboard.press('0')
  await still(on(page, shop))
  // As in map.spec.ts, "400 cards": twice the time of a frame at 60 Hz. The push begins
  // over a live card, since a line of the past would open.
  const at = await middle(on(page, `${shop}/m14`))
  const median = await canvas(page).evaluate(async (c, { x, y }) => {
    const took: number[] = []
    let last = 0
    for (let i = 0; i < 80; i++) {
      const now = await new Promise<number>((r) => requestAnimationFrame(r))
      if (last) took.push(now - last)
      last = now
      c.dispatchEvent(new WheelEvent('wheel', { bubbles: true, cancelable: true, deltaY: i < 40 ? -60 : 60, clientX: x, clientY: y }))
    }
    return took.sort((a, b) => a - b)[took.length >> 1]!
  }, at)
  expect(median).toBeLessThan(34)
})
