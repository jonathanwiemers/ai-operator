// Helpers of the live map's checks (map.spec.ts, map-look.spec.ts, map-page.spec.ts,
// map-panel.spec.ts, map-plan.spec.ts, map-work.spec.ts, map-transcript.spec.ts). The stream is a fake
// EventSource, so a check can send a change; so are the live transcripts.
import { expect, type Page } from '@playwright/test'
import type { Entry, MapChange, MapSnapshot } from '../src/generated/views'
import { mockAPI, watch, type Problems } from './desk'
import { now } from './fixtures/clock'
import { map } from './fixtures/map'

export const card = (page: Page, id: string) => page.locator(`[data-map-card="${id}"]`)
export const at = (page: Page) => new URL(page.url()).searchParams.get('at')

// live says that something of a kind (task, project) changed, as the Desk's own
// stream does; the views that show it load again a moment later.
export async function live(page: Page, kind: string) {
  await page.evaluate((k) => (window as unknown as { __live: (kind: string) => void }).__live(k), kind)
  await page.waitForTimeout(600)
}

// open opens the map with a fake stream; more answers requests before the
// fixtures do.
export async function open(page: Page, baseURL: string | undefined, path: string, size: { width: number; height: number }, snapshot: MapSnapshot = map, more?: (page: Page) => Promise<void>) {
  await page.addInitScript((first) => {
    const w = window as unknown as { __map: (name: string, data?: unknown) => void; __live: (kind: string) => void; __transcripts: { url: string; on: Fake }[] }
    w.__transcripts = []
    const Real = window.EventSource
    class Fake extends EventTarget {
      static CONNECTING = 0
      static OPEN = 1
      static CLOSED = 2
      readyState = 1
      constructor(url: string) {
        super()
        const send = (name: string, data?: unknown) => this.dispatchEvent(new MessageEvent(name, { data: JSON.stringify(data) }))
        if (url.endsWith('/api/v1/events')) {
          w.__live = (kind) => send('change', { kind })
          setTimeout(() => this.dispatchEvent(new Event('open')))
          return
        }
        // It stays open and says what say() and end() give it.
        if (url.endsWith('/transcript')) {
          w.__transcripts.push({ url, on: this })
          return
        }
        if (!url.endsWith('/map/events')) return new Real(url) as unknown as Fake
        w.__map = send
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
  const problems: Problems = { unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] }
  await page.setViewportSize(size)
  // The fixtures' time, but it runs: with a fixed one Vue leaves out a click
  // inside the canvas, whose own listener saw the event at that same time.
  await page.addInitScript((from) => {
    const Real = Date
    const by = from - Real.now()
    window.Date = class extends Real {
      constructor(...a: [] | [number]) {
        if (a.length) super(...a)
        else super(Real.now() + by)
      }
      static now = () => Real.now() + by
    } as DateConstructor
  }, now.getTime())
  await watch(page, new URL(baseURL ?? '').origin, problems)
  await mockAPI(page, { name: 'map', path, ready: async () => {} }, problems)
  await more?.(page)
  await page.goto(path)
  await expect(page.locator('[data-map-card]:visible, [data-map-row]:visible, [data-map-page]').first()).toBeVisible()
  return problems
}
// change sends a change of the map with the stream.
export const change = (page: Page, c: Partial<MapChange>) => page.evaluate((data) => (window as unknown as { __map: (n: string, d: unknown) => void }).__map('change', data), { problems: null, ...c })
// transcripts are the live transcripts that were opened since the page loaded.
export const transcripts = (page: Page) => page.evaluate(() => (window as unknown as { __transcripts: { url: string; on: EventSource }[] }).__transcripts.map(({ url, on }) => ({ url, open: on.readyState === 1 })))
const tell = (page: Page, name: 'entry' | 'end', all: unknown[]) =>
  page.evaluate(({ name, all }) => {
    for (const { on } of (window as unknown as { __transcripts: { on: EventSource }[] }).__transcripts)
      if (on.readyState === 1) for (const data of all) on.dispatchEvent(new MessageEvent(name, { data: JSON.stringify(data) }))
  }, { name, all })
// say sends lines with the transcripts that are open, end ends them.
export const say = (page: Page, ...entries: Partial<Entry>[]) => tell(page, 'entry', entries)
export const end = (page: Page, reason: string) => tell(page, 'end', [{ reason }])
// covers: the window is on the card. One that holds others takes most of the
// free width or height of the map, which the panel's column makes narrower. Any
// other one is at least as wide as one reads, or fills a phone; a circle is
// smaller.
export const covers = (page: Page, id: string) =>
  expect
    .poll(async () => {
      const [b, all] = [await card(page, id).boundingBox(), await page.locator('[data-map-canvas]').boundingBox()]
      const panel = await page.evaluate(() => document.querySelector('section > [data-map-panel]')?.getBoundingClientRect() ?? null)
      if (!b || !all) return false
      const free = panel ? panel.x - all.x : all.width
      const reads = b.width >= 620 || (Math.abs(b.width - b.height) < 1 && b.width >= 230)
      const middle = Math.abs(b.x + b.width / 2 - all.x - free / 2) < 40
      return b.width > free * 0.7 || b.height > all.height * 0.7 || (reads && middle)
    })
    .toBe(true)

// bring drags the map until a card stands above the bar at the bottom of a phone, as a
// thumb does: a milestone is higher there than the window. The drag starts beside the
// cards.
export async function bring(page: Page, id: string) {
  const all = (await page.locator('[data-map-canvas]').boundingBox())!
  for (let n = 0; n < 8; n++) {
    const b = (await still(page, id))!
    const by = Math.round(all.y + all.height * 0.4 - b.y - b.height / 2)
    if (Math.abs(by) < 9) return
    const [from, most] = [all.y + all.height * (by < 0 ? 0.7 : 0.2), all.height * 0.5]
    await page.mouse.move(all.x + 5, from)
    await page.mouse.down()
    await page.mouse.move(all.x + 5, from + Math.max(-most, Math.min(most, by)), { steps: 8 })
    await page.mouse.up()
  }
}

// zoomOut turns the wheel over a card until it is at most this wide, or as small
// as it gets.
export async function zoomOut(page: Page, id: string, width: number) {
  await page.locator('[data-map-canvas]').evaluate(async (canvas, { id, width }) => {
    for (let i = 0, last = 0; i < 400; i++) {
      const b = canvas.querySelector(`[data-map-card="${id}"]`)!.getBoundingClientRect()
      if (b.width <= width || b.width === last) return
      last = b.width
      canvas.dispatchEvent(new WheelEvent('wheel', { deltaY: 4, clientX: b.x + b.width / 2, clientY: b.y + b.height / 2, bubbles: true, cancelable: true }))
      await new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)))
    }
  }, { id, width })
  await still(page, id)
}

// turn turns the wheel so often at a point, as one push.
export const turn = (page: Page, where: { x: number; y: number }, by: number, n: number, ctrlKey = false) =>
  page.evaluate(async ({ by, n, ctrlKey, x, y }) => {
    for (let k = 0; k < n; k++) {
      document.elementFromPoint(x, y)!.dispatchEvent(new WheelEvent('wheel', { deltaY: by, ctrlKey, clientX: x, clientY: y, bubbles: true, cancelable: true }))
      await new Promise((r) => setTimeout(r, 16))
    }
  }, { by, n, ctrlKey, ...where })

// pincher is two fingers at a point, from a distance to another.
export async function pincher(page: Page) {
  const cdp = await page.context().newCDPSession(page)
  return async (from: number, to: number, y: number, x = 195) => {
    const points = (d: number) => [{ x: x - d, y, id: 0 }, { x: x + d, y, id: 1 }]
    await cdp.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: points(from) })
    for (let k = 1; k <= 8; k++) await cdp.send('Input.dispatchTouchEvent', { type: 'touchMove', touchPoints: points(from + ((to - from) * k) / 8) })
    await cdp.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] })
  }
}

// still is a card's place once the camera has stopped.
export async function still(page: Page, id: string) {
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
