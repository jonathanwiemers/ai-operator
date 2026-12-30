// The combined look of the live map (docs/specs/desk-live-map.spec.md, "The
// combined look"): what moves, which colour a card has and when, the arrows,
// the releases and the tiles of the projects. Where cards stand and how lines
// go around them is in test/map.test.mjs. Run with npm run e2e.
import { expect, test, type Page } from '@playwright/test'
import type { InboxItem, MapCard, MapLink, MapSnapshot } from '../src/generated/views'
import { a11yViolations } from './desk'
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

for (const [size, colorScheme] of [[wide, 'light'], [wide, 'dark'], [{ width: 390, height: 844 }, 'light'], [{ width: 390, height: 844 }, 'dark']] as const)
  test(`paused with two issues that need their owner: each has its own line to its merge request, ${colorScheme}@${size.width}`, async ({ page, baseURL }) => {
    await page.emulateMedia({ colorScheme })
    await open(page, baseURL, '/map', size, pausedMap())
    await still(page, m14)
    const orange = await solid(page, '--accent-2')
    for (const id of [`${m14}/i1403`, `${m14}/i1404`, 'team-b/platform-common-helm-chart', 'team-b/nora-lakeside-landingpage']) await expect(face(page, id)).toHaveCSS('background-color', orange)
    await expect(face(page, 'team-b/accounting')).not.toHaveCSS('background-color', orange)
    const { ends, apart } = await page.locator('[data-map-canvas]').evaluate((canvas) => {
      const cards = [...canvas.querySelectorAll<HTMLElement>('[data-map-card*="/m14/i"] article')].map((e) => ({ id: e.closest<HTMLElement>('[data-map-card]')!.dataset.mapCard!.split('/').at(-1), r: e.getBoundingClientRect() }))
      const lines = [...canvas.querySelectorAll<SVGPathElement>('[data-map-line=belongs] path:first-child')].map((p) => {
        const [m, long] = [p.getScreenCTM()!, p.getTotalLength()]
        return Array.from({ length: 300 }, (_, i) => p.getPointAtLength((long * i) / 299).matrixTransform(m))
      })
      const at = (p: DOMPoint) => cards.find(({ r }) => p.x > r.left - 10 && p.x < r.right + 10 && p.y > r.top - 10 && p.y < r.bottom + 10)?.id
      return { ends: lines.map((l) => `${at(l[0]!)} ${at(l.at(-1)!)}`).sort(), apart: Math.min(...lines[0]!.flatMap((p) => lines[1]!.map((q) => Math.hypot(p.x - q.x, p.y - q.y)))) }
    })
    expect(ends).toEqual(['i1403 mr1803', 'i1404 mr1804'])
    expect(apart).toBeGreaterThan(4)
    // Both say that their pipeline failed, and there is no agent.
    for (const n of [1803, 1804]) await expect(card(page, `${m14}/i${n - 400}/mr${n}`).locator('[data-map-link]')).toHaveAccessibleName(new RegExp(`!${n}.*failed`, 'i'))
    await expect(page.locator('[data-map-card$="/agent"]')).toHaveCount(0)
    expect(await a11yViolations(page)).toEqual([])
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
    if (size === wide) await expect(card(page, last.id).getByRole('link', { name: /#1364/ })).toHaveCount(1)
  }
})

for (const theme of ['light', 'dark'] as const)
  test(`the running issue is purple as a tile and calm to read, with one change in a slow zoom, ${theme}`, async ({ page, baseURL }) => {
    test.slow()
    await page.emulateMedia({ colorScheme: theme })
    await open(page, baseURL, `/map?at=${m14}`, wide, busyMap(3))
    await still(page, m14)
    const [purple, paper] = [await solid(page, '--map-run'), await solid(page, '--surface')]
    // The milestone it lies in has a purple edge and no colour of its own.
    await expect(face(page, m14)).toHaveCSS('background-color', paper)
    await expect(face(page, m14)).toHaveCSS('border-top-color', purple)
    const zoom = (by: number) =>
      page.locator('[data-map-canvas]').evaluate(async (canvas, { by, id }) => {
        const seen: { width: number; colour: string; edge: string; number: boolean }[] = []
        for (let i = 0; i < 260; i++) {
          const el = canvas.querySelector(`[data-map-card="${id}"]`)!
          const [r, a] = [el.getBoundingClientRect(), el.querySelector('article')!]
          if (by > 0 ? r.width < 130 : r.width > 700) break
          const s = getComputedStyle(a)
          seen.push({ width: r.width, colour: s.backgroundColor, edge: s.borderTopColor, number: a.textContent!.includes('#1364') })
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
      }
    }
    // It turns at the same width both ways.
    expect(Math.max(...widths) - Math.min(...widths)).toBeLessThan(12)
  })

for (const size of [wide, phone])
  test(`a tile with a colour says its number or its name whole at every zoom@${size.width}`, async ({ page, baseURL }) => {
    test.slow()
    await open(page, baseURL, `/map?at=${m14}`, size, quietMap())
    await still(page, m14)
    const paper = await solid(page, '--surface')
    for (let step = 0; step < 24; step++) {
      const bad = await page.locator('[data-map-canvas]').evaluate((canvas, paper) => {
        const window = canvas.getBoundingClientRect()
        return [...canvas.querySelectorAll<HTMLElement>('article:is([data-form=tile], [data-form=line], [data-form=tag], [data-form=project], [data-form=lead])')].filter((a) => {
          const r = a.getBoundingClientRect()
          if (r.right < window.left || r.left > window.right || r.bottom < window.top || r.top > window.bottom) return false
          if (/^(transparent|rgba\(.*, 0\))$/.test(getComputedStyle(a).backgroundColor) || getComputedStyle(a).backgroundColor === paper) return false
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
      }, paper)
      expect(bad, `step ${step}`).toEqual([])
      await page.locator('[data-map-canvas]').hover({ position: { x: size.width / 3, y: size.height / 3 } })
      await page.mouse.wheel(0, 40)
      await page.waitForTimeout(60)
    }
  })

test('with text at 200 % the names in the tiles are twice as large, too', async ({ page, baseURL }) => {
  const sizes = () => page.locator(`[data-map-card^="${m14}/i13"] article:is([data-form=tile], [data-form=line]) span.font-medium`).evaluateAll((all) => [...new Set(all.map((e) => parseFloat(getComputedStyle(e).fontSize)))].sort((a, b) => a - b))
  await open(page, baseURL, `/map?at=${m14}`, { width: 1100, height: 1400 }, busyMap(40))
  await still(page, m14)
  expect((await sizes())[0]).toBeGreaterThanOrEqual(12)
  await page.evaluate(() => (document.documentElement.style.fontSize = '200%'))
  await expect.poll(async () => (await sizes())[0]).toBeGreaterThanOrEqual(24)
})

test('a project too small for its name has the sign of its state and no colour to fill it', async ({ page, baseURL }) => {
  const s = bigMap(400)
  const cards = s.cards.map((c): MapCard => (c.kind === 'project' ? { ...c, needs: [inbox.items[0]!] } : c))
  await open(page, baseURL, '/map', wide, { ...s, cards })
  await still(page, 'team-a/shop-0')
  await zoomOut(page, 'team-a/shop-0', 0)
  const small = face(page, 'team-a/shop-0')
  expect((await small.boundingBox())!.width).toBeLessThan(40)
  await expect(small).toHaveText('')
  await expect(small.locator('[data-map-mark=needs]')).toBeVisible()
  await expect(small).toHaveCSS('background-color', await solid(page, '--surface'))
  await expect(small).toHaveCSS('border-top-color', await solid(page, '--map-needs'))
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
  await covers(page, running)
  // The issue in view says it itself.
  await expect(page.locator('[data-map-now]')).toHaveCount(0)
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
for (const colorScheme of ['light', 'dark'] as const)
  for (const size of [{ width: 1280, height: 800 }, { width: 768, height: 1024 }, { width: 375, height: 812 }])
    for (const [what, snapshot] of [['orange', orange()], ['purple and green', quietMap()]] as const)
      test(`axe on every ${what} card at the small steps, ${colorScheme}@${size.width}`, async ({ page, baseURL }) => {
        test.slow()
        await page.emulateMedia({ colorScheme })
        await open(page, baseURL, `/map?at=${m14}`, size, snapshot)
        await still(page, m14)
        const seen = new Set<string>()
        const look = async (where: string) => {
          expect(await a11yViolations(page), where).toEqual([])
          for (const s of await page.locator('[data-map-card] article').evaluateAll((all) => all.map((e) => `${(e as HTMLElement).dataset.form} ${(e as HTMLElement).dataset.step}`))) seen.add(s)
        }
        await look('the milestone')
        for (let i = 0; i < 7; i++) {
          await page.keyboard.press('-')
          await rested(page)
          await look(`${i + 1} steps out`)
        }
        // The cards that a milestone does not hold, from as near as one reads them
        // to the small ones.
        for (const c of snapshot.cards.filter((c) => ['queue', 'mergeRequest', 'plan', 'agent', 'release', 'project'].includes(c.kind) && (what === 'orange' || c.namespace === 'team-a') && !/r[2356]$/.test(c.id))) {
          await page.goto(`/map?at=${encodeURIComponent(c.id)}`)
          await covers(page, c.id)
          await still(page, c.id)
          for (let i = 0; i < 4; i++) {
            await look(`${c.id}, ${i} steps out`)
            await page.keyboard.press('-')
            await rested(page)
          }
        }
        for (const form of what === 'orange' ? ['sheet', 'merge', 'plan', 'agent', 'tile', 'project', 'lead'] : ['sheet', 'merge', 'agent', 'tile', 'project', 'lead']) expect([...seen].filter((s) => s.startsWith(`${form} `)).length, form).toBeGreaterThan(1)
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
