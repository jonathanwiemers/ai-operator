// The combined look of the live map (docs/specs/desk-live-map.spec.md, "The
// combined look"): what moves, which colour a card has and when, the arrows,
// the releases and the tiles of the projects. Where cards stand and how lines
// go around them is in test/map.test.mjs. Run with npm run e2e.
import { expect, test, type Page } from '@playwright/test'
import type { InboxItem, MapCard, MapLink, MapSnapshot } from '../src/generated/views'
import { a11yViolations } from './desk'
import { pipelineJobs } from './fixtures/ciJobs'
import { bigMap, busyMap, map, pausedMap, quietMap } from './fixtures/map'
import { inbox } from './fixtures/rail'
import { at, card, change, covers, open, still, zoomOut } from './live-map'

const m14 = 'team-a/shop/m14'
const wide = { width: 1440, height: 900 }
const phone = { width: 390, height: 664 }
const running = `${m14}/i1364`

// solid is a colour of style.css as the browser says it.
const solid = (page: Page, name: string) =>
  page.evaluate((v) => {
    const el = document.body.appendChild(document.createElement('span'))
    el.style.color = `var(${v})`
    const said = getComputedStyle(el).color
    el.remove()
    return said
  }, name)
const face = (page: Page, id: string) => card(page, id).locator('article')

// rested waits until no card moves any more, whichever ones there are.
async function rested(page: Page) {
  const places = () => page.locator('[data-map-card]').evaluateAll((all) => all.map((e) => (e as HTMLElement).style.transform).join())
  let last = ''
  await expect.poll(async () => { const before = last; last = await places(); return before === last }, { intervals: [150] }).toBe(true)
}

// moves is all that runs in the map, by the property it changes and the line it
// is on.
const moves = (page: Page) =>
  page.evaluate(() =>
    document.getAnimations().filter((a) => (a.effect as KeyframeEffect).target?.closest('[data-map-canvas]')).map((a) => {
      const effect = a.effect as KeyframeEffect
      const line = effect.target!.closest<SVGElement>('[data-map-line]')
      const changes = new Set(effect.getKeyframes().flatMap((k) => Object.keys(k)).filter((k) => !['offset', 'computedOffset', 'easing', 'composite'].includes(k)))
      return `${line?.dataset.mapLine} ${line?.dataset.look} ${a.playState} ${[...changes].join()}`
    }).sort(),
  )

test('only two lines move: from the agent to its issue and into the issue at work', async ({ page, baseURL }) => {
  // The issue at work waits for a merged one, so a line leads to it.
  const s = busyMap(3)
  s.links.push({ from: running, to: `${m14}/i1302`, kind: 'waitsFor' })
  await open(page, baseURL, `/map?at=${m14}`, wide, s)
  await still(page, m14)
  expect(await moves(page)).toEqual(['on run running strokeDashoffset', 'waitsFor run running strokeDashoffset'])
  await expect(page.locator('[data-map-line] [data-moves]')).toHaveCount(2)
  // What comes after the issue at work stands still.
  expect(await page.locator('[data-map-line=waitsFor][data-look=rest]').count()).toBeGreaterThan(0)
  await expect(page.locator('[data-map-line=waitsFor][data-look=rest] [data-moves]')).toHaveCount(0)
})

// ringed is a milestone at work whose pipeline has 12 jobs.
const circle = `${running}/mr1721/p1`
const twelve = pipelineJobs({ Running: 1, Waiting: 2, Passed: 9 })
const ringed = (pipelines: MapCard['pipelines'] = [twelve]): MapSnapshot => {
  const s = busyMap(3)
  return { ...s, cards: s.cards.map((c) => (c.id === circle ? { ...c, pipelines } : c)) }
}

for (const size of [wide, { width: 768, height: 1024 }, { width: 375, height: 812 }])
  for (const colorScheme of ['light', 'dark'] as const)
    test(`a pipeline is a ring with a part per job at every size, and says how many passed, ${colorScheme}@${size.width}`, async ({ page, baseURL }) => {
      await page.emulateMedia({ colorScheme })
      await open(page, baseURL, `/map?at=${circle}`, size, ringed())
      await covers(page, circle)
      await still(page, circle)
      const ring = face(page, circle).locator('[data-map-ring]')
      const count = face(page, circle).locator('[data-map-jobs-count]')
      await expect(count).toHaveText('9 of 12')
      expect(await a11yViolations(page)).toEqual([])
      for (const width of [120, 80, 60, 40, 20]) {
        await zoomOut(page, circle, width)
        await rested(page)
        await expect(ring.locator('[data-ring-part]'), `at ${width} px`).toHaveCount(12)
        // The count stands whole inside the ring, or not at all.
        if (await count.count()) {
          const [c, r] = [(await count.boundingBox())!, (await ring.boundingBox())!]
          expect(c.x - r.x, `at ${width} px`).toBeGreaterThan(r.width * 0.09)
          expect(r.x + r.width - c.x - c.width, `at ${width} px`).toBeGreaterThan(r.width * 0.09)
        }
      }
    })

test('a change of jobs changes the ring and moves no card', async ({ page, baseURL }) => {
  const s = ringed()
  // The whole map: with the milestone in view the circle is out of the window.
  await open(page, baseURL, '/map', wide, s)
  await rested(page)
  const places = () => page.locator('[data-map-card]').evaluateAll((all) => all.map((e) => { const b = e.getBoundingClientRect(); return [b.x, b.y, b.width, b.height] }))
  const before = await places()
  await expect(face(page, circle).locator('[data-ring-state=passed] [data-ring-part]')).toHaveCount(9)
  await change(page, { cards: [{ ...s.cards.find((c) => c.id === circle)!, pipelines: [pipelineJobs({ Failed: 1, Waiting: 1, Passed: 10 })] }] })
  await expect(face(page, circle).locator('[data-ring-state=passed] [data-ring-part]')).toHaveCount(10)
  await expect(face(page, circle).locator('[data-ring-state=failed] [data-ring-part]')).toHaveCount(1)
  expect(await places()).toEqual(before)
})

test('the jobs that run move, and with reduced motion the ring stands still and is complete', async ({ page, baseURL }) => {
  const runs = () => page.evaluate(() => document.getAnimations().filter((a) => a.playState === 'running' && (a.effect as KeyframeEffect).target?.closest('[data-map-ring]')).length)
  await open(page, baseURL, `/map?at=${circle}`, wide, ringed())
  await covers(page, circle)
  await still(page, circle)
  expect(await runs()).toBe(1)
  await page.emulateMedia({ reducedMotion: 'reduce' })
  expect(await runs()).toBe(0)
  await expect(face(page, circle).locator('[data-ring-part]')).toHaveCount(12)
  await expect(face(page, circle).locator('[data-ring-state=running]')).toHaveCSS('transform', 'none')
})

test('a release that is built says its jobs on its tile and has a ring close up', async ({ page, baseURL }) => {
  const s = busyMap(3)
  const id = `${m14}/r2`
  await open(page, baseURL, `/map?at=${id}`, wide, { ...s, cards: s.cards.map((c): MapCard => (c.id === id ? { ...c, state: 'running', releaseInfo: { state: 'Running', afterIssue: 1364 }, pipelines: [pipelineJobs({ Running: 1, Passed: 3 })] } : c)) })
  await covers(page, id)
  await still(page, id)
  await expect(face(page, id).locator('[data-ring-part]')).toHaveCount(4)
  await expect(face(page, id)).toContainText('3 of 4 jobs passed')
  await expect(card(page, id).locator('[data-map-link]')).toHaveAccessibleName(/3 of 4 jobs passed, 1 running/)
})

test('with reduced motion nothing moves, the dashes and the colour stay', async ({ page, baseURL }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' })
  const s = busyMap(3)
  s.links.push({ from: running, to: `${m14}/i1302`, kind: 'waitsFor' })
  await open(page, baseURL, `/map?at=${m14}`, wide, s)
  await still(page, m14)
  expect((await moves(page)).filter((m) => m.includes(' running '))).toEqual([])
  const lines = page.locator('[data-moves]')
  await expect(lines).toHaveCount(2)
  const purple = await solid(page, '--map-run')
  for (const l of await lines.all()) {
    expect(await l.evaluate((e) => getComputedStyle(e).strokeDasharray)).not.toBe('none')
    await expect(l).toHaveCSS('stroke', purple)
  }
})

for (const size of [wide, phone])
  test(`every arrow leads from one card to the next, and none runs behind another@${size.width}`, async ({ page, baseURL }) => {
    // Two that start, two that wait for one of them, and one that waits for both
    // of those.
    const s = busyMap(0)
    const link = (a: number, b: number): MapLink => ({ from: `${m14}/i${a}`, to: `${m14}/i${b}`, kind: 'waitsFor' })
    const more = [1370, 1371, 1372].map((iid): MapCard => ({ ...s.cards.find((c) => c.iid === 1366)!, id: `${m14}/i${iid}`, iid }))
    s.cards.push(...more)
    s.links = [...s.links.filter((l) => !(l.kind === 'waitsFor' && l.from.includes('/i'))), link(1366, 1364), link(1370, 1364), link(1371, 1365), link(1367, 1366), link(1367, 1370), link(1372, 1371)]
    await open(page, baseURL, `/map?at=${m14}`, size, s)
    await still(page, m14)
    const { arrows, behind } = await page.locator('[data-map-canvas]').evaluate((canvas) => {
      const cards = [...canvas.querySelectorAll<HTMLElement>('[data-map-card*="/i"], [data-map-card*="/r"]')].map((e) => ({ id: e.dataset.mapCard!, r: e.getBoundingClientRect() }))
      const lines = [...canvas.querySelectorAll<SVGPathElement>('[data-map-line=waitsFor] path:first-child')].map((p) => {
        const m = p.getScreenCTM()!
        const long = p.getTotalLength()
        return Array.from({ length: 200 }, (_, i) => p.getPointAtLength((long * i) / 199).matrixTransform(m))
      })
      const close = (p: DOMPoint, r: DOMRect, by: number) => p.x > r.left - by && p.x < r.right + by && p.y > r.top - by && p.y < r.bottom + by
      const behind: string[] = []
      for (const line of lines) {
        const ends = cards.filter((c) => close(line[0]!, c.r, 12) || close(line.at(-1)!, c.r, 12))
        for (const c of cards) if (!ends.includes(c) && line.some((p) => close(p, c.r, -1))) behind.push(c.id)
      }
      return { arrows: lines.length, behind }
    })
    expect(behind).toEqual([])
    // Six between issues, and one to each release that is planned.
    expect(arrows).toBeGreaterThanOrEqual(size === wide ? 8 : 6)
  })

// linesOf are the lines on the screen: the points along each one, its arrow
// head, and the cards at its ends.
const linesIn = (page: Page) =>
  page.locator('[data-map-canvas]').evaluate((canvas) => {
    const cards = [...canvas.querySelectorAll<HTMLElement>('[data-map-card*="/m14/"] article')].map((e) => ({ id: e.closest<HTMLElement>('[data-map-card]')!.dataset.mapCard!.split('/').at(-1)!, r: e.getBoundingClientRect() }))
    const off = canvas.getBoundingClientRect()
    return [...canvas.querySelectorAll<SVGGElement>('[data-map-line]')].filter((g) => g.dataset.mapLine !== 'owns').map((g) => {
      const [line, tip] = [...g.querySelectorAll('path')]
      const long = line!.getTotalLength()
      const points = Array.from({ length: Math.ceil(long) + 1 }, (_, i) => line!.getPointAtLength(Math.min(i, long))).map((p) => [p.x, p.y] as [number, number])
      const b = tip!.getBBox()
      const at = ([x, y]: [number, number], by: number, not?: string) => cards.find(({ id, r }) => id !== not && x + off.x > r.left - by && x + off.x < r.right + by && y + off.y > r.top - by && y + off.y < r.bottom + by)?.id
      return { kind: g.dataset.mapLine!, from: at(points[0]!, 4), to: at(points.at(-1)!, 10, at(points[0]!, 4)), points, head: { x: b.x, y: b.y, w: b.width, h: b.height } }
    })
  })

for (const [size, colorScheme] of [[wide, 'light'], [wide, 'dark'], [phone, 'light'], [phone, 'dark'], [{ width: 390, height: 844 }, 'light']] as const)
  test(`paused with two issues that need their owner: every line keeps 8 px from the others and from arrow heads, ${colorScheme}@${size.width}x${size.height}`, async ({ page, baseURL }) => {
    await page.emulateMedia({ colorScheme })
    await open(page, baseURL, '/map', size, pausedMap())
    await still(page, m14)
    const orange = await solid(page, '--accent-2')
    for (const id of [`${m14}/i1402`, `${m14}/i1404`, 'team-b/platform-common-helm-chart', 'team-b/nora-lakeside-landingpage']) await expect(face(page, id)).toHaveCSS('background-color', orange)
    await expect(face(page, 'team-b/accounting')).not.toHaveCSS('background-color', orange)
    await expect(page.locator('[data-map-card$="/agent"]')).toHaveCount(0)
    expect(await a11yViolations(page)).toEqual([])
    await card(page, m14).locator('[data-map-link]').first().click({ position: { x: 12, y: 12 } })
    await covers(page, m14)
    await still(page, m14)
    await page.mouse.move(1, 1)
    const lines = await linesIn(page)
    const arrows = lines.filter((l) => l.kind === 'waitsFor')
    expect(arrows.map((l) => `${l.from} ${l.to}`).sort()).toEqual(['i1401 i1402', 'i1401 i1404', 'i1401 r1', 'i1402 i1405', 'i1402 r2', 'i1403 i1404', 'i1403 r3', 'i1404 i1405', 'i1404 r4', 'i1405 i1406', 'i1405 r5'])
    // One size for all heads.
    expect([...new Set(arrows.map((l) => Math.round(Math.max(l.head.w, l.head.h))))]).toHaveLength(1)
    const near: string[] = []
    for (const a of lines) for (const b of lines) {
      if (a === b || (a.kind === b.kind && a.kind === 'waitsFor' && (a.from === b.from || a.to === b.to))) continue
      const h = b.head
      if (a.points.some(([x, y]) => x > h.x - 8 && x < h.x + h.w + 8 && y > h.y - 8 && y < h.y + h.h + 8)) near.push(`${a.from} ${a.to} at the head of ${b.from} ${b.to}`)
      // Beside: 12 px of both in the same direction. Two that cross do not.
      const run = (l: typeof a, i: number) => { const [p, q] = [l.points[i - 6], l.points[i + 6]]; return p && q ? (Math.abs(p[0] - q[0]) < 0.1 ? 1 : Math.abs(p[1] - q[1]) < 0.1 ? 0 : -1) : -1 }
      if (a.points.some((p, i) => run(a, i) >= 0 && b.points.some((q, k) => run(b, k) === run(a, i) && Math.hypot(p[0] - q[0], p[1] - q[1]) < 7.9))) near.push(`${a.from} ${a.to} beside ${b.from} ${b.to}`)
    }
    expect(near).toEqual([])
  })

test('paused with two issues that need their owner: the tiles fill the milestone, and each says its title once', async ({ page, baseURL }) => {
  await open(page, baseURL, `/map?at=${m14}`, wide, pausedMap())
  await covers(page, m14)
  await still(page, m14)
  const sheet = (await card(page, m14).boundingBox())!
  const right = await page.locator(`[data-map-card^="${m14}/i14"]:not([data-map-card*="/mr"])`).evaluateAll((all) => Math.max(...all.map((e) => e.getBoundingClientRect().right)))
  expect(sheet.x + sheet.width - right).toBeLessThan(40)
  const two = card(page, `${m14}/i1402`)
  // The need has the issue's own title, so the line says its reason.
  await expect(two.locator('article')).toContainText('The run pushed no commits to the merge request')
  await expect(two.getByText('No label without a weight')).toHaveCount(1)
  await two.locator('[data-map-link]').click()
  await covers(page, `${m14}/i1402`)
  await still(page, `${m14}/i1402`)
  await expect(two.locator('[data-map-need-button]')).toHaveText(/^\s*The run pushed no commits/)
})

test('on a phone a merge request without an agent says whose it is, and its line shows from its two ends', async ({ page, baseURL }) => {
  await open(page, baseURL, `/map?at=${m14}`, { width: 390, height: 844 }, pausedMap())
  await covers(page, m14)
  await still(page, m14)
  const [two, four] = [1402, 1404].map((n) => ({ issue: card(page, `${m14}/i${n}`), merge: card(page, `${m14}/i${n}/mr${n + 400}`), n }))
  const own = page.locator('[data-map-line=belongs]')
  await expect(own).toHaveCount(0)
  for (const { merge, n } of [two!, four!]) await expect(merge.locator('article')).toContainText(`of #${n}`)
  const x = async (c: ReturnType<typeof card>) => (await c.boundingBox())!.x
  expect(Math.sign((await x(two!.issue)) - (await x(four!.issue)))).toBe(Math.sign((await x(two!.merge)) - (await x(four!.merge))))
  // By the focus, on either end.
  for (const c of [two!.issue, two!.merge]) {
    await c.locator('[data-map-link]').focus()
    await expect(own).toHaveCount(1)
  }
  await card(page, m14).locator('[data-map-link]').first().focus()
  await expect(own).toHaveCount(0)
  // And from the card in view, which says it, too.
  await page.goto(`/map?at=${m14}/i1402/mr1802`)
  await covers(page, `${m14}/i1402/mr1802`)
  await still(page, `${m14}/i1402/mr1802`)
  await expect(own).toHaveCount(1)
  // Once: with room for its links the foot has the way to that issue.
  const said = two!.merge.locator('article')
  await expect(said).toContainText(/Belongs to\s*#1402/)
  expect((await said.innerText()).match(/#1402/g)).toHaveLength(1)
})

test('in a wide window the arrow from the end of the first row to the start of the second takes the row between them', async ({ page, baseURL }) => {
  await open(page, baseURL, `/map?at=${m14}`, wide, pausedMap())
  await covers(page, m14)
  await still(page, m14)
  const [from, to] = await Promise.all([1403, 1404].map(async (n) => (await card(page, `${m14}/i${n}`).boundingBox())!))
  const ways = await page.locator('[data-map-line=waitsFor] path:first-child').evaluateAll((all) =>
    all.map((p) => {
      const [path, m] = [p as SVGPathElement, (p as SVGPathElement).getScreenCTM()!]
      const long = path.getTotalLength()
      const points = Array.from({ length: 101 }, (_, i) => path.getPointAtLength((long * i) / 100).matrixTransform(m))
      return { long: long * m.a, points: points.map(({ x, y }) => ({ x, y })) }
    }),
  )
  const at = (p: { x: number; y: number }, b: { x: number; y: number; width: number; height: number }) => p.x > b.x - 14 && p.x < b.x + b.width + 14 && p.y > b.y - 14 && p.y < b.y + b.height + 14
  const own = ways.filter(({ points }) => at(points[0]!, from!) && at(points.at(-1)!, to!))
  expect(own).toHaveLength(1)
  const { long, points } = own[0]!
  // No longer than it must be, and never above the first row.
  expect(long).toBeLessThan(Math.abs(points[0]!.x - points.at(-1)!.x) + Math.abs(points[0]!.y - points.at(-1)!.y) + 2)
  expect(Math.min(...points.map((p) => p.y))).toBeGreaterThan(from!.y)
})

for (const size of [wide, { width: 390, height: 844 }])
  for (const [s, n] of [[busyMap(1), 1364], [busyMap(1), 1366], [pausedMap(), 1403], [pausedMap(), 1402]] as const)
    test(`while one zooms into #${n} no coloured tile is higher than its place@${size.width}`, async ({ page, baseURL }) => {
      await open(page, baseURL, `/map?at=${m14}`, size, s)
      await covers(page, m14)
      await still(page, m14)
      const seen = await page.locator('[data-map-canvas]').evaluate(async (canvas, id) => {
        const face = () => canvas.querySelector<HTMLElement>(`[data-map-card="${id}"] article`)!
        // What one reads is paper, with the light tint of its state.
        const probe = face().appendChild(document.createElement('i'))
        probe.style.backgroundColor = 'var(--paper)'
        const paper = getComputedStyle(probe).backgroundColor
        probe.remove()
        const r = face().getBoundingClientRect()
        const at = { clientX: r.x + r.width / 2, clientY: r.y + r.height / 2 }
        const tall: string[] = []
        let [papers, last, until] = [0, 0, 5000]
        for (const start = performance.now(); performance.now() - start < until; ) {
          const t = performance.now() - start
          if (t < 4000 && papers < 20 && t - last > 16) {
            last = t
            until = t + 800
            canvas.dispatchEvent(new WheelEvent('wheel', { deltaY: -4, ...at, bubbles: true, cancelable: true }))
          }
          await new Promise((next) => requestAnimationFrame(next))
          const now = face().getBoundingClientRect()
          if (getComputedStyle(face()).backgroundColor === paper) papers++
          else if (now.height > (now.width * r.height) / r.width + 3) tall.push(`${Math.round(t)} ms: ${Math.round(now.height)} px high`)
        }
        return { tall, papers }
      }, `${m14}/i${n}`)
      expect(seen.tall, `#${n}`).toEqual([])
      expect(seen.papers, `#${n} opens`).toBeGreaterThan(10)
    })

// On a phone the bar at the bottom gets higher with an issue in view, which must
// not move the map on to another card. jumps are changes of the card's height
// that no zoom explains.
for (const size of [wide, { width: 390, height: 844 }, { width: 390, height: 664 }])
  for (const [s, n] of [[pausedMap(), 1403], [pausedMap(), 1404], [pausedMap(), 1405], [busyMap(1), 1366]] as const)
    test(`a slow zoom into #${n} opens it once@${size.width}x${size.height}`, async ({ page, baseURL }) => {
      await open(page, baseURL, `/map?at=${m14}`, size, s)
      await covers(page, m14)
      await still(page, m14)
      const jumps = await page.locator('[data-map-canvas]').evaluate(async (canvas, id) => {
        const face = () => canvas.querySelector<HTMLElement>(`[data-map-card="${id}"] article`)!.getBoundingClientRect()
        const r = face()
        const at = { clientX: r.x + r.width / 2, clientY: r.y + r.height / 2 }
        const found: string[] = []
        let was = r.height
        for (let i = 0; i < 130; i++) {
          canvas.dispatchEvent(new WheelEvent('wheel', { deltaY: -4, ...at, bubbles: true, cancelable: true }))
          for (let frame = 0; frame < 3; frame++) {
            await new Promise((next) => requestAnimationFrame(next))
            const { width, height } = face()
            if (Math.abs(height - was) > 40) found.push(`${Math.round(was)} to ${Math.round(height)} px at a width of ${Math.round(width)}`)
            was = height
          }
        }
        return found
      }, `${m14}/i${n}`)
      expect(jumps.length, `#${n}: ${jumps.join(', ')}`).toBeLessThan(3)
      await expect.poll(() => at(page), `#${n}`).toBe(`${m14}/i${n}`)
    })

for (const [size, n] of [[wide, 1403], [{ width: 390, height: 844 }, 1405]] as const)
  test(`two fingers and the keys stay on the issue one zooms into@${size.width}`, async ({ page, baseURL }) => {
    await open(page, baseURL, `/map?at=${m14}`, size, pausedMap())
    await covers(page, m14)
    await still(page, m14)
    const issue = `${m14}/i${n}`
    await page.locator('[data-map-canvas]').evaluate(async (canvas, id) => {
      const r = canvas.querySelector(`[data-map-card="${id}"] article`)!.getBoundingClientRect()
      const finger = (type: string, pointerId: number, dx: number) =>
        canvas.dispatchEvent(new PointerEvent(type, { pointerId, isPrimary: pointerId === 1, pointerType: 'touch', button: type === 'pointermove' ? -1 : 0, buttons: 1, clientX: r.x + r.width / 2 + dx, clientY: r.y + r.height / 2, bubbles: true }))
      finger('pointerdown', 1, -40)
      finger('pointerdown', 2, 40)
      for (let by = 0; by < 100; by++) {
        finger('pointermove', 1, -40 - by)
        finger('pointermove', 2, 40 + by)
        await new Promise((next) => requestAnimationFrame(next))
      }
      finger('pointerup', 1, -140)
      finger('pointerup', 2, 140)
    }, issue)
    await expect.poll(() => at(page)).toBe(issue)
    for (const key of ['+', '-', '+', '-']) {
      await page.keyboard.press(key)
      await still(page, issue)
      // The address waits a moment for the zoom.
      await page.waitForTimeout(200)
      expect(at(page), key).toBe(issue)
    }
  })

for (const height of [844, 664])
  test(`two fingers that zoom out below an issue do not open its neighbour@390x${height}`, async ({ page, baseURL }) => {
    const issue = `${m14}/i1403`
    await open(page, baseURL, `/map?at=${m14}`, { width: 390, height }, pausedMap())
    await covers(page, m14)
    await still(page, m14)
    // Two fingers go from this far apart to that far, around a point.
    const pinch = (x: number, y: number, from: number, to: number) =>
      page.locator('[data-map-canvas]').evaluate(async (canvas, a) => {
        const finger = (type: string, pointerId: number, dx: number) =>
          canvas.dispatchEvent(new PointerEvent(type, { pointerId, isPrimary: pointerId === 1, pointerType: 'touch', button: type === 'pointermove' ? -1 : 0, buttons: 1, clientX: a.x + dx, clientY: a.y, bubbles: true }))
        finger('pointerdown', 1, -a.from)
        finger('pointerdown', 2, a.from)
        for (let i = 1; i <= 60; i++) {
          const by = a.from + ((a.to - a.from) * i) / 60
          finger('pointermove', 1, -by)
          finger('pointermove', 2, by)
          await new Promise((next) => requestAnimationFrame(next))
        }
        finger('pointerup', 1, -a.to)
        finger('pointerup', 2, a.to)
      }, { x, y, from, to })
    let r = (await card(page, issue).boundingBox())!
    await pinch(r.x + r.width / 2, r.y + r.height / 2, 30, 140)
    await expect.poll(() => at(page)).toBe(issue)
    await still(page, issue)
    r = (await card(page, issue).boundingBox())!
    await pinch(195, Math.min(r.y + r.height + 80, height - 120), 80, 70)
    // The address waits a moment for the zoom.
    await page.waitForTimeout(400)
    expect(at(page)).toBe(issue)
  })

// notches turns the wheel at a point of the window one by one and gives the cards
// that came into view, in order.
async function notches(page: Page, x: number, y: number, by: number, n: number): Promise<string[]> {
  const seen = [at(page) ?? '']
  for (let i = 0; i < n; i++) {
    await page.locator('[data-map-canvas]').evaluate((canvas, e) => canvas.dispatchEvent(new WheelEvent('wheel', { ...e, bubbles: true, cancelable: true })), { deltaY: by, clientX: x, clientY: y })
    await page.waitForTimeout(300)
    if ((at(page) ?? '') !== seen.at(-1)) seen.push(at(page) ?? '')
  }
  return seen
}

test('zooming out leads from a release to its milestone, not to an issue', async ({ page, baseURL }) => {
  const release = `${m14}/r2`
  await open(page, baseURL, `/map?at=${release}`, wide, pausedMap())
  await covers(page, release)
  await still(page, release)
  const r = (await card(page, release).boundingBox())!
  const seen = await notches(page, r.x + r.width / 2, Math.max(r.y - r.height * 0.6, 3), 12, 40)
  expect(seen.filter((id) => id !== release && /\/[ir]\d+$/.test(id)), seen.join(', ')).toEqual([])
  expect(seen).toContain(m14)
})

test('on the way to a merge request no issue comes into view', async ({ page, baseURL }) => {
  const s = busyMap(16)
  const merge = s.cards.find((c) => c.kind === 'mergeRequest' && c.parent === m14)!.id
  await open(page, baseURL, '/map', { width: 390, height: 844 }, s)
  await rested(page)
  const r = (await card(page, merge).boundingBox())!
  const seen = await notches(page, r.x + r.width / 2, r.y + r.height / 2, -25, 24)
  expect(seen.at(-1)).toBe(merge)
  expect(seen.filter((id) => /\/[ir]\d+$/.test(id))).toEqual([])
})

test('an issue at work says in the name of its link what it comes after when the arrow finds no way', async ({ page, baseURL }) => {
  // Twelve at once, and each comes after three before it: more arrows than fit.
  const { cards } = busyMap(1)
  const [work, run] = [cards.find((c) => c.kind === 'issue' && c.state === 'running')!, cards.find((c) => c.kind === 'agent')!]
  const id = (n: number) => `${m14}/i${n}`
  const all = Array.from({ length: 12 }, (_, i) => i + 1)
  const s: MapSnapshot = {
    problems: [],
    cards: [cards[0]!, { ...cards[1]!, milestoneInfo: { state: 'running', merged: 0, total: 12 } }, ...all.flatMap((n) => [{ ...work, id: id(n), iid: n, title: `Issue ${n}`, issueInfo: { ...work.issueInfo!, position: n } }, { ...run, id: `${id(n)}/agent`, iid: n }])],
    links: [{ from: 'team-a/shop', to: m14, kind: 'owns' }, ...all.map((n) => ({ from: `${id(n)}/agent`, to: id(n), kind: 'on' as const })), ...all.flatMap((n) => [3, 4, 5].filter((by) => n > by).map((by) => ({ from: id(n), to: id(n - by), kind: 'waitsFor' as const })))],
  }
  await open(page, baseURL, `/map?at=${m14}`, phone, s)
  await covers(page, m14)
  await still(page, m14)
  const drawn = await page.locator('[data-map-line=waitsFor]').count()
  const names = await page.locator(`[data-map-card^="${m14}/i"] [data-map-link]`).evaluateAll((links) => links.map((a) => a.getAttribute('aria-label')!))
  const told = names.flatMap((n) => n.match(/, After (#.*)$/)?.[1]!.split(', ') ?? [])
  expect(told.length).toBeGreaterThan(0)
  expect(drawn + told.length).toBe(24)
})

test('a tile says what its issue waits for, all of it, and why it is held', async ({ page, baseURL }) => {
  const s = pausedMap()
  const at = s.cards.findIndex((c) => c.iid === 1406)
  // Held, and it waits for one without an arrow.
  const held = { ...s.cards[at]!, issueInfo: { ...s.cards[at]!.issueInfo!, waitsFor: [], hold: 'CI failed 3 times', work: { state: 'waiting' as const, wait: { kind: 'hold' as const } } } }
  s.cards[at] = held
  const five = s.cards.find((c) => c.iid === 1405)!
  five.issueInfo = { ...five.issueInfo!, waitsFor: [1399, 1402, 1404] }
  await open(page, baseURL, `/map?at=${m14}`, wide, s)
  await covers(page, m14)
  await still(page, m14)
  const said = 'After #1399, #1402, #1404'
  await expect(face(page, five.id)).toContainText(said)
  await expect(face(page, held.id)).toContainText('Held: CI failed 3 times')
  await expect(face(page, held.id).locator('[data-map-mark=pause]')).toBeVisible()
  // On a phone there is no room for all of it: the name of the link has it, and
  // a held tile keeps its sign.
  await page.setViewportSize(phone)
  await page.reload()
  await covers(page, m14)
  await still(page, m14)
  await expect(card(page, five.id).locator('[data-map-link]')).toHaveAccessibleName(new RegExp(`${said}$`))
  await expect(card(page, held.id).locator('[data-map-link]')).toHaveAccessibleName(/, Held: CI failed 3 times$/)
  await expect(face(page, held.id).locator('[data-map-mark=pause]')).toBeVisible()
})

for (const size of [{ width: 1280, height: 800 }, wide])
  for (const percent of [175, 200])
    test(`with text at ${percent} % the buttons and the bar of a milestone stay in its band@${size.width}`, async ({ page, baseURL }) => {
      await page.addInitScript((p) => document.addEventListener('DOMContentLoaded', () => (document.documentElement.style.fontSize = `${p}%`)), percent)
      await open(page, baseURL, `/map?at=${m14}`, size)
      await covers(page, m14)
      await still(page, m14)
      const sheet = card(page, m14)
      // The band ends where the first tile begins.
      const tiles = await page.locator(`[data-map-card^="${m14}/i"]`).evaluateAll((all) => Math.min(...all.map((e) => e.getBoundingClientRect().top)))
      const band = [await sheet.locator('[data-map-bar]').boundingBox(), ...(await Promise.all((await sheet.locator('article a, article button').all()).map((b) => b.boundingBox())))]
      expect(band.length).toBeGreaterThan(1)
      for (const b of band) expect(b!.y + b!.height).toBeLessThanOrEqual(tiles)
    })

test('the issues stand anew when their order changes, but not while one of them is in view', async ({ page, baseURL }) => {
  const s = pausedMap()
  const plain = [1401, 1402, 1403, 1404, 1405, 1406].map((iid, i): MapCard => ({ ...s.cards.find((c) => c.iid === 1406)!, id: `${m14}/i${iid}`, iid, title: `Issue ${iid}`, issueInfo: { state: 'pending', position: i + 1 } }))
  const links = s.links.filter((l) => l.kind === 'owns')
  const turned = [1401, 1406, 1405, 1404, 1403, 1402].map((iid, i): MapCard => ({ ...plain[iid - 1401]!, issueInfo: { state: 'pending', position: i + 1 } }))
  const order = () => page.locator(`[data-map-card^="${m14}/i"]`).evaluateAll((all) => all.map((e) => ({ id: (e as HTMLElement).dataset.mapCard!.slice(-1), r: e.getBoundingClientRect() })).sort((a, b) => Math.round(a.r.y - b.r.y) || a.r.x - b.r.x).map((c) => c.id).join(''))
  await open(page, baseURL, `/map?at=${m14}/i1403`, wide, { ...s, links, cards: [...s.cards.slice(0, 2), ...plain] })
  await covers(page, `${m14}/i1403`)
  await still(page, `${m14}/i1403`)
  // The camera follows the card in view, so its neighbour tells.
  const both = async () => [await card(page, `${m14}/i1403`).boundingBox(), await card(page, `${m14}/i1404`).boundingBox()]
  const before = await both()
  await change(page, { cards: turned })
  await page.waitForTimeout(800)
  expect(await both()).toEqual(before)
  await page.keyboard.press('Escape')
  await covers(page, m14)
  await still(page, m14)
  await expect.poll(order).toBe('165432')
})

test('an issue without an arrow of its own still says in words what it waits for', async ({ page, baseURL }) => {
  // #1367 waits for #1364, too, which the way over #1366 says already; and among
  // many issues on a phone the later ones are lines, to which no arrow leads.
  const s = busyMap(12)
  const last = s.cards.find((c) => c.iid === 1367)!
  last.issueInfo = { ...last.issueInfo!, waitsFor: [1364, 1366] }
  s.links.push({ from: last.id, to: running, kind: 'waitsFor' })
  for (const size of [wide, phone]) {
    await (size === wide ? open(page, baseURL, `/map?at=${last.id}`, size, s) : page.setViewportSize(size))
    await covers(page, last.id)
    await still(page, last.id)
    await expect(card(page, last.id)).toContainText('After #1364, #1366')
    // With room for it, a link leads there.
    if (size === wide) await expect(card(page, last.id).locator('a:not([data-map-link])', { hasText: '#1364' })).toHaveCount(1)
  }
})

for (const theme of ['light', 'dark'] as const)
  test(`the running issue is purple as a tile and calm to read, with one change in a slow zoom, ${theme}`, async ({ page, baseURL }) => {
    test.slow()
    await page.emulateMedia({ colorScheme: theme })
    await open(page, baseURL, `/map?at=${m14}`, wide, busyMap(3))
    await still(page, m14)
    const [purple, paper] = [await solid(page, '--map-run'), await solid(page, '--map-run-paper')]
    // The milestone it lies in has a purple edge and only the tint.
    await expect(face(page, m14)).toHaveCSS('background-color', paper)
    await expect(face(page, m14)).toHaveCSS('border-top-color', purple)
    const zoom = (by: number) =>
      page.locator('[data-map-canvas]').evaluate(async (canvas, { by, id }) => {
        const seen: { width: number; colour: string; edge: string; number: boolean; current: boolean }[] = []
        for (let i = 0; i < 260; i++) {
          const el = canvas.querySelector(`[data-map-card="${id}"]`)!
          const [r, a] = [el.getBoundingClientRect(), el.querySelector('article')!]
          if (by > 0 ? r.width < 130 : r.width > 700) break
          const s = getComputedStyle(a)
          seen.push({ width: r.width, colour: s.backgroundColor, edge: s.borderTopColor, number: a.textContent!.includes('#1364'), current: !!el.querySelector('[data-map-link][aria-current]') })
          canvas.dispatchEvent(new WheelEvent('wheel', { deltaY: by, clientX: r.x + r.width / 2, clientY: r.y + r.height / 2, bubbles: true, cancelable: true }))
          await new Promise((f) => requestAnimationFrame(() => requestAnimationFrame(f)))
        }
        return seen
      }, { by, id: running })
    const widths: number[] = []
    for (const by of [-5, 5, -5]) {
      const seen = await zoom(by)
      expect(new Set(seen.map((f) => f.colour))).toEqual(new Set([purple, paper]))
      const turns = seen.filter((f, i) => i && f.colour !== seen[i - 1]!.colour)
      expect(turns.length).toBe(1)
      widths.push(turns[0]!.width)
      for (const f of seen) {
        expect(f.number, `at ${f.width}`).toBe(true)
        if (f.colour === paper) expect(f.edge, `at ${f.width}`).toBe(purple)
        // Calm only as the card in view, or as wide as one reads.
        if (f.colour === paper) expect(f.current || f.width >= 620, `at ${f.width}`).toBe(true)
        if (f.width >= 620) expect(f.colour, `at ${f.width}`).toBe(paper)
      }
    }
    // Both ways at about the same width: a face is laid out anew only when the
    // zoom rests.
    expect(Math.max(...widths) / Math.min(...widths)).toBeLessThan(1.1)
  })

for (const size of [wide, phone])
  test(`a tile with a colour says its number or its name whole at every zoom@${size.width}`, async ({ page, baseURL }) => {
    test.slow()
    await open(page, baseURL, `/map?at=${m14}`, size, quietMap())
    await still(page, m14)
    const papers = await Promise.all(['run', 'needs', 'stuck', 'done', 'rest'].map((s) => solid(page, `--map-${s}-paper`)))
    for (let step = 0; step < 24; step++) {
      const bad = await page.locator('[data-map-canvas]').evaluate((canvas, papers) => {
        const window = canvas.getBoundingClientRect()
        return [...canvas.querySelectorAll<HTMLElement>('article:is([data-form=tile], [data-form=line], [data-form=tag], [data-form=project], [data-form=lead])')].filter((a) => {
          const r = a.getBoundingClientRect()
          if (r.right < window.left || r.left > window.right || r.bottom < window.top || r.top > window.bottom) return false
          if (/^(transparent|rgba\(.*, 0\))$/.test(getComputedStyle(a).backgroundColor) || papers.includes(getComputedStyle(a).backgroundColor)) return false
          // A name may be cut with a sign that it goes on; a number may not.
          const id = a.closest<HTMLElement>('[data-map-card]')!.dataset.mapCard!
          const number = /\/i(\d+)$/.exec(id)?.[1]
          const text = [...a.querySelectorAll<HTMLElement>('span')].filter((e) => !e.children.length && e.textContent!.trim())
          if (!text.length) return true
          if (!number) return false
          const n = text.find((e) => e.textContent!.trim() === `#${number}`)
          if (!n) return true
          const b = n.getBoundingClientRect()
          return n.scrollWidth > n.clientWidth + 1 || b.right > r.right + 0.5 || b.left < r.left - 0.5 || b.bottom > r.bottom + 2 || b.top < r.top - 2
        }).map((a) => `${a.closest<HTMLElement>('[data-map-card]')!.dataset.mapCard} ${a.getBoundingClientRect().width.toFixed()}x${a.getBoundingClientRect().height.toFixed()}`)
      }, papers)
      expect(bad, `step ${step}`).toEqual([])
      await page.locator('[data-map-canvas]').hover({ position: { x: size.width / 3, y: size.height / 3 } })
      await page.mouse.wheel(0, 40)
      await page.waitForTimeout(60)
    }
  })

for (const size of [wide, { width: 390, height: 844 }])
  test(`close up the names in the tiles are larger and a note takes the free lines@${size.width}`, async ({ page, baseURL }) => {
    const long = 'It is held because `infra/cluster` still runs the client on port 80. Merge the change there first, then answer here with the port to use.'
    const s = pausedMap()
    const cards = s.cards.map((c): MapCard => (c.iid === 1404 && c.kind === 'issue' ? { ...c, needs: c.needs!.map((n) => ({ ...n, reason: long })) } : c))
    await open(page, baseURL, `/map?at=${m14}`, size, { ...s, cards })
    await covers(page, m14)
    await still(page, m14)
    const texts = () => page.locator(`[data-map-card^="${m14}/i14"] article[data-form=tile]`).evaluateAll((all) => all.map((a) => {
      const [r, name, note] = [a.getBoundingClientRect(), a.querySelector('[data-map-name]'), a.querySelector('[data-map-note]')]
      const low = (note ?? name)?.getBoundingClientRect().bottom ?? 0
      return { name: name && parseFloat(getComputedStyle(name).fontSize), cut: !!name && name.scrollHeight > name.clientHeight + 2, note: note?.textContent ?? '', rows: note ? Math.round(note.clientHeight / parseFloat(getComputedStyle(note).lineHeight)) : 0, cutNote: !!note && note.scrollHeight > note.clientHeight + 2, out: low > r.bottom + 1, left: r.bottom - low }
    }))
    const small = Math.max(0, ...(await texts()).map((t) => t.name ?? 0))
    // Zoom in on the milestone as far as its tiles stay tiles.
    const b = (await card(page, `${m14}/i1404`).boundingBox())!
    await page.mouse.move(b.x + b.width / 2, b.y + b.height / 2)
    for (let i = 0; i < 20 && (await card(page, `${m14}/i1404`).boundingBox())!.width < 285; i++) {
      await page.mouse.wheel(0, -25)
      await page.waitForTimeout(80)
    }
    await rested(page)
    const all = await texts()
    expect(all.length).toBeGreaterThan(1)
    for (const t of all) expect(t, JSON.stringify(t)).toMatchObject({ cut: false, out: false })
    expect(Math.max(...all.map((t) => t.name ?? 0))).toBeGreaterThanOrEqual(small)
    // Wide tiles have room for all of a long name at the largest size. On a phone
    // that depends on how wide the machine's font is.
    if (size === wide) expect(all.map((t) => t.name)).toEqual(all.map(() => 17))
    const note = all.find((t) => t.note.startsWith('It is held'))!
    expect(note.note).not.toContain('`')
    expect(note.rows).toBeGreaterThan(1)
    // Cut only where the tile ends, or a line before when the name took one less
    // than it might have.
    if (note.cutNote) expect(note.left).toBeLessThan(46)
  })

// MapPaper hides a text that does not fit whole, so a tile that counts on a line
// too many loses its name.
for (const [percent, width] of [[100, 1440], [150, 1440], [200, 1440], [100, 390]] as const)
  test(`no tile loses its name or its note while one zooms, text at ${percent} %@${width}`, async ({ page, baseURL }) => {
    test.slow()
    await page.addInitScript((p) => document.addEventListener('DOMContentLoaded', () => (document.documentElement.style.fontSize = `${p}%`)), percent)
    await open(page, baseURL, `/map?at=${m14}`, { width, height: width > 1000 ? 900 : 844 }, percent > 150 ? pausedMap() : busyMap(8))
    await covers(page, m14)
    await still(page, m14)
    const lost = () => page.locator(`[data-map-card^="${m14}/i"] article[data-form=tile] [data-map-paper]`).evaluateAll((all) => all.flatMap((p) => {
      const r = p.getBoundingClientRect()
      return [...p.querySelectorAll('[data-map-name], [data-map-note]')].flatMap((t) => {
        const b = t.getBoundingClientRect()
        return b.left >= r.right || b.bottom > r.bottom + 1 ? [`${r.width.toFixed()}x${r.height.toFixed()} ${t.textContent}`] : []
      })
    }))
    const seen = new Set<string>()
    let looks = 0
    await page.keyboard.press('-')
    await rested(page)
    for (let i = 0; i < 45; i++) {
      for (const l of await lost()) seen.add(l)
      looks += await page.locator('[data-map-name]').count()
      await page.locator('[data-map-canvas]').evaluate((canvas, by) => canvas.dispatchEvent(new WheelEvent('wheel', { deltaY: by, clientX: innerWidth / 2, clientY: innerHeight / 2, bubbles: true, cancelable: true })), -4)
      await page.waitForTimeout(220)
    }
    expect([...seen]).toEqual([])
    expect(looks).toBeGreaterThan(20)
  })

test('with text at 200 % the names in the tiles are twice as large, too', async ({ page, baseURL }) => {
  const sizes = () => page.locator(`[data-map-card^="${m14}/i13"] article:is([data-form=tile], [data-form=line]) span.font-medium`).evaluateAll((all) => [...new Set(all.map((e) => parseFloat(getComputedStyle(e).fontSize)))].sort((a, b) => a - b))
  await open(page, baseURL, `/map?at=${m14}`, { width: 1100, height: 1400 }, busyMap(40))
  await still(page, m14)
  expect((await sizes())[0]).toBeGreaterThanOrEqual(12)
  await page.evaluate(() => (document.documentElement.style.fontSize = '200%'))
  await expect.poll(async () => (await sizes())[0]).toBeGreaterThanOrEqual(24)
})

test('a project too small for its name is its seal alone', async ({ page, baseURL }) => {
  const s = bigMap(400)
  const cards = s.cards.map((c): MapCard => (c.kind === 'project' ? { ...c, needs: [inbox.items[0]!] } : c))
  await open(page, baseURL, '/map', wide, { ...s, cards })
  await still(page, 'team-a/shop-0')
  await zoomOut(page, 'team-a/shop-0', 0)
  const small = face(page, 'team-a/shop-0')
  expect((await small.boundingBox())!.width).toBeLessThan(40)
  await expect(small).toHaveText('')
  const seal = small.locator('[data-map-seal=project]')
  await expect(seal.locator('[data-map-mark=needs]')).toBeVisible()
  await expect(seal.locator('path').first()).toHaveCSS('fill', await solid(page, '--accent-2'))
  await expect(small).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)')
  await expect(card(page, 'team-a/shop-0').locator('[data-map-tab]')).toHaveCount(0)
})

// The design system (docs/contributing/live-map-design.md).
for (const colorScheme of ['light', 'dark'] as const)
  test(`the outline of a card says what it is and its colour how it stands, ${colorScheme}`, async ({ page, baseURL }) => {
    await page.emulateMedia({ colorScheme })
    const s = busyMap(5)
    // CI of the merge request failed, so its pipeline is gone.
    const mr = `${running}/mr1721`
    const gone = (id: string) => id.startsWith(`${mr}/`)
    const cards = s.cards.filter((c) => !gone(c.id)).map((c): MapCard => (c.id === mr ? { ...c, state: 'failed', mergeInfo: { ci: 'Failed', failedJobs: ['web:e2e'] } } : c))
    await open(page, baseURL, '/map', wide, { ...s, cards, links: s.links.filter((l) => !gone(l.from) && !gone(l.to)) })
    await rested(page)
    const [red, purple, paper] = [await solid(page, '--map-stuck'), await solid(page, '--map-run'), await solid(page, '--map-stuck-paper')]
    const plate = face(page, mr).locator('[data-map-seal=mergeRequest]')
    await expect(plate.locator('path').first()).toHaveCSS('fill', red)
    await expect(plate.locator('[data-map-mark=fail]')).toBeVisible()
    await expect(face(page, mr)).toHaveCSS('background-color', paper)
    await expect(face(page, mr)).toHaveCSS('border-top-color', red)
    await expect(face(page, mr)).toContainText('CI failed')
    await expect(face(page, m14).locator('[data-map-seal=milestone] path').first()).toHaveCSS('fill', purple)
    // A project is a folder in one colour, also when it has nothing to do.
    for (const [id, colour] of [['team-a/shop', purple], ['team-a/docs', await solid(page, '--map-ground')]] as const) {
      await expect(card(page, id).locator('[data-map-tab]')).toHaveCSS('background-color', colour)
      await expect(face(page, id)).toHaveCSS('background-color', colour)
    }
    // Close up the seal stands at the top left, and buttons to other cards have
    // theirs.
    await page.goto(`/map?at=${encodeURIComponent(running)}`)
    await covers(page, running)
    await still(page, running)
    await expect(face(page, running).locator('header [data-map-seal=issue] [data-map-mark=run]')).toBeVisible()
    await expect(face(page, running).locator('[data-map-connected] [data-map-seal=mergeRequest] [data-map-mark=fail]')).toBeVisible()
    await expect(face(page, running).locator('[data-map-connected] [data-map-seal=agent] [data-map-mark=run]')).toBeVisible()
    // Its state is in the name of the button, for those who do not see the seal.
    await expect(face(page, running).getByRole('link', { name: /^!1721 .*, CI failed$/ })).toBeVisible()
  })

for (const size of [wide, phone])
  test(`every card has a sign of its state at every size@${size.width}`, async ({ page, baseURL }) => {
    const s = busyMap(5)
    await open(page, baseURL, `/map?at=${m14}`, size, s)
    await still(page, m14)
    let seen = 0
    for (let i = 0; i < 9; i++) {
      // A purple disc is an agent at work, a ring CI that runs, and a project
      // with nothing to do an outline.
      const { all, without } = await page.locator('[data-map-card] article').evaluateAll((list) => {
        const flat = list.filter((e) => !['agent', 'pipeline'].includes((e as HTMLElement).dataset.form!) && (e as HTMLElement).dataset.state !== 'idle')
        return { all: flat.length, without: flat.filter((e) => !e.querySelector('[data-map-mark]')).map((e) => `${(e as HTMLElement).dataset.form} ${e.getBoundingClientRect().width}: ${e.textContent}`) }
      })
      expect(without, `${i} steps out`).toEqual([])
      seen += all
      await page.keyboard.press('-')
      await rested(page)
    }
    expect(seen).toBeGreaterThan(20)
  })

test('a held issue has the bars of what is stopped, in its tile and close up', async ({ page, baseURL }) => {
  const s = busyMap(5)
  const id = `${m14}/i1366`
  await open(page, baseURL, `/map?at=${m14}`, wide, { ...s, cards: s.cards.map((c): MapCard => (c.id === id ? { ...c, issueInfo: { ...c.issueInfo!, hold: 'CI failed 3 times' } } : c)) })
  await still(page, m14)
  await expect(face(page, id).locator('[data-map-mark=pause]')).toBeVisible()
  await page.goto(`/map?at=${encodeURIComponent(id)}`)
  await covers(page, id)
  await still(page, id)
  await expect(face(page, id).locator('header [data-map-seal=issue] [data-map-mark=pause]')).toBeVisible()
})

test('a slow run has an hourglass on its circle and its tile', async ({ page, baseURL }) => {
  const s = busyMap(5)
  const agent = s.links.find((l) => l.kind === 'on' && l.to === running)!.from
  await open(page, baseURL, '/map', wide, { ...s, cards: s.cards.map((c): MapCard => (c.id === running || c.id === agent ? { ...c, state: 'slow' } : c)) })
  await rested(page)
  for (const id of [running, agent]) await expect(face(page, id).locator('[data-map-mark=slow]')).toBeVisible()
})

test('Find, the list and the panel show the seal of a card', async ({ page, baseURL }) => {
  await open(page, baseURL, `/map?at=${running}`, wide, busyMap(5))
  await still(page, running)
  await page.keyboard.press('t')
  await expect(page.locator('[data-map-panel-word] [data-map-seal=issue] [data-map-mark=run]')).toBeVisible()
  await page.keyboard.press('Escape')
  await page.keyboard.press('/')
  await page.locator('[data-map-find] input').fill('1721')
  await expect(page.getByRole('option').first().locator('[data-map-seal=mergeRequest]')).toBeVisible()
  await page.keyboard.press('Escape')
  await page.goto('/map?view=list')
  await expect(page.locator('[data-map-row]').first().locator('[data-map-seal=project]').first()).toBeVisible()
})

test('the milestone says what happens now, and a click there goes to the issue at work', async ({ page, baseURL }) => {
  // Its last row has two free places.
  await open(page, baseURL, `/map?at=${m14}`, wide, busyMap(4))
  await still(page, m14)
  const note = card(page, m14).locator('[data-map-now]')
  await expect(note).toContainText('Now')
  await expect(note).toContainText('Fly to the card a link names')
  // It is no second target: neither the Tab key nor a screen reader meets it.
  await expect(note).toHaveAttribute('tabindex', '-1')
  await expect(note).toHaveAttribute('aria-hidden', 'true')
  await expect(note.locator('a, button, [tabindex]')).toHaveCount(0)
  await note.click()
  await expect.poll(() => at(page)).toBe(running)
  // The note goes, so the focus goes to the issue.
  await expect(card(page, running).locator('[data-map-link]')).toBeFocused()
  await covers(page, running)
  // The issue in view says it itself.
  await expect(page.locator('[data-map-now]')).toHaveCount(0)
})

test('a click on what happens now does the same as one on the tile, also when the issue needs its owner', async ({ page, baseURL }) => {
  const s = busyMap(4)
  const cards = s.cards.map((c): MapCard => (c.id === running ? { ...c, needs: [inbox.items[0]!] } : c))
  for (const where of ['now', 'tile']) {
    await (where === 'now' ? open(page, baseURL, `/map?at=${m14}`, wide, { ...s, cards }) : page.goto(`/map?at=${m14}`))
    await covers(page, m14)
    await still(page, m14)
    await (where === 'now' ? card(page, m14).locator('[data-map-now]') : card(page, running).locator('[data-map-link]')).click()
    await expect.poll(() => at(page), where).toBe(running)
    await expect(page.locator('[data-map-panel]'), where).toBeVisible()
  }
})

test('a plan has a dashed line, orange while it needs its owner', async ({ page, baseURL }) => {
  const plan = map.cards.find((c) => c.kind === 'plan')!
  await open(page, baseURL, '/map', wide)
  await still(page, m14)
  const dashed = () => page.locator('[data-map-line=owns]').evaluateAll((all) => all.map((g) => ({ look: (g as SVGElement).dataset.look, dash: getComputedStyle(g.querySelector('path')!).strokeDasharray, stroke: getComputedStyle(g.querySelector('path')!).stroke })).filter((l) => l.dash !== 'none'))
  expect(await dashed()).toEqual([{ look: 'rest', dash: '5px, 4px', stroke: await solid(page, '--map-rest') }])
  await change(page, { cards: [{ ...plan, needs: [{ ...inbox.items[0]!, kind: 'plan', plan: 'loyalty', key: 'p' } as InboxItem] }] })
  await expect.poll(dashed).toEqual([{ look: 'needs', dash: '5px, 4px', stroke: await solid(page, '--map-needs') }])
})

const names = quietMap().cards.filter((c) => c.kind === 'project' && c.namespace === 'team-b')
for (const size of [wide, phone, { width: 375, height: 812 }])
  test(`the projects are tiles with their names, each a target of 24 px, by click and key@${size.width}`, async ({ page, baseURL }) => {
    await open(page, baseURL, '/map', size, quietMap())
    await still(page, names[0]!.id)
    const boxes = []
    for (const c of names) {
      const b = (await card(page, c.id).locator('[data-map-link]').boundingBox())!
      boxes.push(b)
      expect(Math.min(b.width, b.height), c.title).toBeGreaterThanOrEqual(24)
      // A name of up to twelve letters shows whole.
      const cut = await face(page, c.id).locator('span.font-medium').evaluate((e) => e.scrollWidth > e.clientWidth || e.scrollHeight > e.clientHeight + 4)
      if (c.title.length <= 12) expect(cut, c.title).toBe(false)
      expect(await face(page, c.id).evaluate((e) => parseFloat(getComputedStyle(e).borderTopLeftRadius)), c.title).toBeLessThan(9)
    }
    for (const [i, a] of boxes.entries()) for (const b of boxes.slice(i + 1)) expect(a.x < b.x + b.width - 0.5 && b.x < a.x + a.width - 0.5 && a.y < b.y + b.height - 0.5 && b.y < a.y + a.height - 0.5).toBe(false)
    await card(page, names[4]!.id).locator('[data-map-link]').click()
    await expect.poll(() => at(page)).toBe(names[4]!.id)
    await covers(page, names[4]!.id)
    await page.keyboard.press('Escape')
    await expect.poll(() => at(page)).toBeNull()
    await still(page, names[5]!.id)
    await card(page, names[5]!.id).locator('[data-map-link]').focus()
    await page.keyboard.press('Enter')
    await expect.poll(() => at(page)).toBe(names[5]!.id)
  })

for (const size of [wide, phone])
  test(`a release is a tile, and a diamond on the same spot when it is small; a click and a key open it@${size.width}`, async ({ page, baseURL }) => {
    await open(page, baseURL, `/map?at=${m14}`, size, quietMap())
    await still(page, m14)
    const release = (n: number) => `${m14}/r${n}`
    await expect(face(page, release(4))).toHaveAttribute('data-form', 'tag')
    await expect(card(page, release(4))).toContainText('Release 4')
    await expect(card(page, release(1))).toContainText('2026.12.91')
    // Its place in the milestone.
    const spot = async () => {
      const [m, r] = [(await still(page, m14))!, (await still(page, release(4)))!]
      const part = (v: number, h: number) => ({ x: (r.x + r.width * v - m.x) / m.width, y: (r.y + r.height * h - m.y) / m.height })
      return { from: part(0, 0), middle: part(0.5, 0.5), to: part(1, 1) }
    }
    const before = await spot()
    // Its link is large enough while it is one, and it opens.
    for (const n of [1, 2, 3, 4, 5, 6]) {
      const l = card(page, release(n)).locator('[data-map-link]')
      if (!(await l.count())) continue
      const b = (await l.boundingBox())!
      expect(Math.min(b.width, b.height), `release ${n}`).toBeGreaterThanOrEqual(24)
    }
    await card(page, release(4)).locator('[data-map-link]').click()
    await expect.poll(() => at(page)).toBe(release(4))
    await covers(page, release(4))
    await expect(card(page, release(4))).toContainText('After #1364')
    await page.keyboard.press('Escape')
    await expect.poll(() => at(page)).toBe(m14)
    await still(page, m14)
    await card(page, release(5)).locator('[data-map-link]').focus()
    await page.keyboard.press('Enter')
    await expect.poll(() => at(page)).toBe(release(5))
    await page.keyboard.press('Escape')
    await expect.poll(() => at(page)).toBe(m14)
    await still(page, m14)
    await zoomOut(page, m14, size === wide ? 420 : 215)
    await expect(face(page, release(4))).toHaveAttribute('data-form', 'mark')
    const after = await spot()
    for (const k of ['x', 'y'] as const) {
      expect(after.middle[k]).toBeGreaterThan(before.from[k])
      expect(after.middle[k]).toBeLessThan(before.to[k] + 0.01)
      expect(Math.abs(after.from[k] - before.from[k])).toBeLessThan(0.01)
    }
    // It has an arrow at every size.
    expect(await page.locator('[data-map-line=waitsFor]').count()).toBeGreaterThanOrEqual(3)
  })

test('releases stand on a track only in a long milestone on a phone', async ({ page, baseURL }) => {
  const forms = () => page.locator(`[data-map-card^="${m14}/r"] article`).evaluateAll((all) => [...new Set(all.map((e) => (e as HTMLElement).dataset.form))])
  for (const [size, merged, form] of [[phone, 40, 'track'], [phone, 5, 'tag'], [wide, 40, 'tag']] as const) {
    await open(page, baseURL, `/map?at=${m14}`, size, busyMap(merged))
    await still(page, m14)
    // Three in one milestone are all in the window but on the phone, where the
    // lower ones may be below it.
    expect((await forms()).filter((f) => f !== 'mark'), `${merged} merged at ${size.width}`).toEqual([form])
    await page.context().clearCookies()
    await page.goto('about:blank')
  }
})

// Every kind of card once with what needs its owner, so that each is orange; the
// purple and the green ones are in the map of busyMap.
const need = (over: Partial<InboxItem>): InboxItem => ({ ...inbox.items[0]!, ...over, key: `k-${over.kind}-${over.issueIID ?? over.plan ?? ''}` }) as InboxItem
function orange(): MapSnapshot {
  const s = busyMap(3)
  const queue: MapCard = { ...map.cards[1]!, id: 'team-a/shop/queue', kind: 'queue', milestoneIID: 0, iid: 0, title: 'Loose issues', milestoneInfo: undefined, needs: [need({ kind: 'problem', queue: true, issueIID: 421 })] }
  const cards = s.cards.map((c): MapCard => (['project', 'plan', 'release', 'mergeRequest', 'agent', 'milestone'].includes(c.kind) || c.iid === 1366 ? { ...c, needs: [need({ kind: 'problem', issueIID: c.iid })] } : c))
  return { ...s, cards: [...cards, queue] }
}
// parts splits the look at every card, so that none is long on a slow machine:
// the way out of the milestone, and the cards it does not hold, by kind. Each
// has to show these forms at more than one step; together they are all forms.
const parts: { name: string; kinds: MapCard['kind'][]; forms: string[]; orange?: string[]; quiet?: string[] }[] = [
  { name: 'the milestone', kinds: [], forms: ['sheet', 'merge'] },
  { name: 'project and queue', kinds: ['project', 'queue'], forms: ['tile', 'lead'], orange: ['project'] },
  { name: 'plan and agent', kinds: ['plan', 'agent'], forms: ['agent'], orange: ['plan'] },
  { name: 'merge request and release', kinds: ['mergeRequest', 'release'], forms: ['merge', 'tile'], quiet: ['project'] },
]
for (const colorScheme of ['light', 'dark'] as const)
  for (const size of [{ width: 1280, height: 800 }, { width: 768, height: 1024 }, { width: 375, height: 812 }])
    for (const [what, snapshot] of [['orange', orange()], ['purple and green', quietMap()]] as const)
      for (const part of parts)
        test(`axe on every ${what} card at the small steps, ${part.name}, ${colorScheme}@${size.width}`, async ({ page, baseURL }) => {
          test.slow()
          await page.emulateMedia({ colorScheme })
          await open(page, baseURL, `/map?at=${m14}`, size, snapshot)
          await still(page, m14)
          const seen = new Set<string>()
          const look = async (where: string) => {
            expect(await a11yViolations(page), where).toEqual([])
            for (const s of await page.locator('[data-map-card] article').evaluateAll((all) => all.map((e) => `${(e as HTMLElement).dataset.form} ${(e as HTMLElement).dataset.step}`))) seen.add(s)
          }
          if (!part.kinds.length) {
            await look('the milestone')
            for (let i = 0; i < 7; i++) {
              await page.keyboard.press('-')
              await rested(page)
              await look(`${i + 1} steps out`)
            }
          }
          // The cards that a milestone does not hold, from as near as one reads
          // them to the small ones.
          for (const c of snapshot.cards.filter((c) => part.kinds.includes(c.kind) && (what === 'orange' || c.namespace === 'team-a') && !/r[2356]$/.test(c.id))) {
            await page.goto(`/map?at=${encodeURIComponent(c.id)}`)
            await covers(page, c.id)
            await still(page, c.id)
            for (let i = 0; i < 4; i++) {
              await look(`${c.id}, ${i} steps out`)
              await page.keyboard.press('-')
              await rested(page)
            }
          }
          for (const form of [...part.forms, ...((what === 'orange' ? part.orange : part.quiet) ?? [])]) expect([...seen].filter((s) => s.startsWith(`${form} `)).length, form).toBeGreaterThan(1)
        })

test('text on an orange tile has the colour one reads there, whatever it is', async ({ page, baseURL }) => {
  await page.emulateMedia({ colorScheme: 'dark' })
  await open(page, baseURL, '/map', { width: 1280, height: 800 }, orange())
  await rested(page)
  const [back, text] = [await solid(page, '--accent-2'), await solid(page, '--on-accent-2')]
  let tiles = 0
  for (let i = 0; i < 6; i++) {
    const seen = await page.locator('[data-map-card] article').evaluateAll((all, back) => all.filter((a) => getComputedStyle(a).backgroundColor === back).map((a) => [...a.querySelectorAll<HTMLElement>('span')].filter((e) => !e.children.length && e.textContent!.trim()).map((e) => getComputedStyle(e).color)), back)
    tiles += seen.length
    expect([...new Set(seen.flat())].filter((c) => c !== text)).toEqual([])
    await page.keyboard.press(i < 2 ? '+' : '-')
    await rested(page)
  }
  expect(tiles).toBeGreaterThan(5)
})
