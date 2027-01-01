// An issue at work on the live map as one large card (docs/specs/desk-live-map.spec.md,
// "L2. The large card"): what it takes in, what it says at each step and in each state,
// where it stands, and how one gets to it. Run with npm run e2e.
import { expect, test, type Page } from '@playwright/test'
import type { MapCard, MapSnapshot } from '../src/generated/views'
import { a11yViolations, widths } from './desk'
import { pipelineJobs } from './fixtures/ciJobs'
import { ago } from './fixtures/clock'
import { crowd } from './fixtures/map'
import { agentID, atWork, issueID, m14, merged, mergeID, pipelineID, workMap, type Doing } from './fixtures/mapWork'
import { journeyAt } from './journey'
import { at, card, change, covers, open, pincher, still, turn } from './live-map'

const wide = { width: 1440, height: 900 }
const phone = { width: 375, height: 812 }
const first = issueID(1510)
const second = issueID(1511)
const link = (page: Page, id: string) => card(page, id).locator('[data-map-link]')
const head = (page: Page, id: string) => card(page, id).locator('[data-map-work-head]')
const step = (page: Page, id: string, key: string) => card(page, id).locator(`[data-map-step="${key}"]`)
const box = async (page: Page, id: string) => (await card(page, id).boundingBox())!
const over = (page: Page) => page.locator('[data-map-page]')
const places = (page: Page) => page.locator('[data-map-card]').evaluateAll((all) => all.map((e) => { const b = e.getBoundingClientRect(); return [(e as HTMLElement).dataset.mapCard, b.x, b.y, b.width, b.height].join(' ') }))
const paused = (page: Page) => page.waitForTimeout(300)

for (const size of [...widths, wide])
  test(`an issue at work is one card over the whole width of its milestone, with its five steps@${size.width}`, journeyAt(size.width), async ({ page, baseURL }) => {
    const problems = await open(page, baseURL, `/map?at=${m14}`, size, workMap('review'))
    await still(page, m14)
    await expect(head(page, first)).toContainText('#1510')
    await expect(head(page, first)).toContainText('Working')
    await expect(card(page, first).getByRole('list', { name: 'Steps of #1510' }).getByRole('listitem')).toHaveText([/^Write, done$/, /^Review, now$/, /^CI, to come$/, /^Merge, to come$/, /^Release, to come$/])
    await expect(card(page, first).locator('[data-map-now]')).toHaveText('The agent is reviewing for 12m')
    // What works on it is no card of its own.
    for (const id of [agentID(1510), mergeID(1510)]) await expect(card(page, id)).toHaveCount(0)
    // As wide as the merged issues, which take the whole width as lines.
    const [line, large, sheet] = [await box(page, issueID(1501)), await box(page, first), await box(page, m14)]
    expect(Math.abs(line.x - large.x)).toBeLessThan(2)
    expect(Math.abs(line.width - large.width)).toBeLessThan(2)
    expect(large.width).toBeGreaterThan(sheet.width * 0.85)
    expect(large.y).toBeGreaterThan(line.y + line.height)
    for (const iid of [1505, 1506, 1507]) expect((await box(page, issueID(iid))).y).toBeGreaterThan(large.y + large.height)
    expect(await page.evaluate(() => document.scrollingElement!.scrollWidth - innerWidth)).toBeLessThanOrEqual(0)
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

test('when its pipeline starts the card goes on to CI and its ring fills, and the map stands still', async ({ page, baseURL }) => {
  await open(page, baseURL, `/map?at=${m14}`, wide, workMap('write'))
  await still(page, m14)
  await expect(step(page, first, 'write')).toHaveAttribute('data-step-state', 'now')
  const before = await places(page)
  const next = atWork(1510, 'ci')
  await change(page, { cards: next.cards, links: next.links, gone: [agentID(1510)], goneLinks: [{ from: agentID(1510), to: first, kind: 'on' }] })
  await expect(step(page, first, 'ci')).toHaveAttribute('data-step-state', 'now')
  await expect(step(page, first, 'write')).toHaveAttribute('data-step-state', 'done')
  const passed = card(page, first).locator('[data-map-sign] [data-ring-state=passed] [data-ring-part]')
  await expect(passed).toHaveCount(9)
  await change(page, { cards: [{ ...next.cards[0]!, pipelines: [pipelineJobs({ Running: 1, Passed: 11 }, { id: 6510 })] }] })
  await expect(passed).toHaveCount(11)
  await still(page, first)
  expect(await places(page)).toEqual(before)
})

for (const size of [wide, phone])
  test(`two at work stand ${size === wide ? 'side by side' : 'below each other'}@${size.width}`, async ({ page, baseURL }) => {
    await open(page, baseURL, `/map?at=${m14}`, size, workMap('write', 'ci'))
    await still(page, m14)
    const [a, b] = [await box(page, first), await box(page, second)]
    expect(Math.abs(a.width - b.width)).toBeLessThan(1)
    if (size === wide) {
      expect(Math.abs(a.y - b.y)).toBeLessThan(1)
      expect(b.x).toBeGreaterThan(a.x + a.width)
    } else {
      expect(Math.abs(a.x - b.x)).toBeLessThan(1)
      expect(b.y).toBeGreaterThan(a.y + a.height)
    }
  })

test('an address of an agent, a merge request or a pipeline leads to the issue, also once the run is over', async ({ page, baseURL }) => {
  const ways = [[agentID(1510), first], [mergeID(1510), first], [mergeID(1511), second], [pipelineID(1511), second], [agentID(1511), second]] as const
  await open(page, baseURL, `/map?at=${ways[0][0]}`, wide, workMap('review', 'ci'))
  for (const [id, issue] of ways) {
    await page.goto(`/map?at=${id}`)
    await expect.poll(() => at(page), id).toBe(issue)
    await covers(page, issue)
    await page.goto(`/map?at=${id}&page=1`)
    await expect(over(page), id).toHaveAttribute('data-map-page', issue)
  }
})

test('Find stays open while an issue takes in the merge request in view, the address follows after', async ({ page, baseURL }) => {
  const s = workMap('write', 'ci')
  const issue = s.cards.find((c) => c.id === second)!
  await open(page, baseURL, `/map?at=${mergeID(1511)}`, wide, { ...s, cards: s.cards.map((c) => (c === issue ? { ...c, state: 'waiting', issueInfo: { state: 'pending' } } : c)) })
  await covers(page, mergeID(1511))
  await page.getByRole('button', { name: 'Find on the map' }).click()
  const field = page.getByRole('textbox', { name: 'Find on the map' })
  await field.fill('15')
  await change(page, { cards: [issue] })
  await expect(card(page, mergeID(1511))).toHaveCount(0)
  await expect(field).toHaveValue('15')
  expect(at(page)).toBe(mergeID(1511))
  await page.keyboard.press('Escape')
  await expect(field).toHaveCount(0)
  await expect.poll(() => at(page)).toBe(second)
  await covers(page, second)
})

for (const size of [wide, phone])
  for (const doing of [['write'], ['write', 'ci'], ['write', 'ci', 'review'], ['write', 'ci', 'review', 'merge', 'needs']] as Doing[][])
    test(`from the whole map one can name the issues at work, ${doing.length} of them@${size.width}`, async ({ page, baseURL }) => {
      await open(page, baseURL, '/map', size, crowd(2, workMap(...doing)))
      await still(page, m14)
      // On their own cards where those are large enough, else on the milestone.
      const own = head(page, first)
      const rows = card(page, m14).locator('[data-map-named] > *')
      await expect(own.or(rows.first())).toBeVisible()
      if (doing.length === 5) await expect(rows).toHaveText([/^#1514/, /^#1510/, /^#1511/, '2 more'])
      else if (await own.count()) for (const [n] of doing.entries()) await expect(head(page, issueID(1510 + n))).toContainText(`#${1510 + n}`)
      else await expect(rows).toHaveText(doing.map((_, n) => new RegExp(`^#${1510 + n}\\S`)))
      const sheet = await box(page, m14)
      for (const r of await rows.all()) {
        const b = (await r.boundingBox())!
        expect(b.y + b.height).toBeLessThanOrEqual(sheet.y + sheet.height)
      }
      expect(await a11yViolations(page)).toEqual([])
    })

// says is what the card says in each state: its state, the step it is at with its name,
// and what happens now.
const says: Record<Doing, [string, string, string, string | RegExp]> = {
  write: ['Working', 'write', 'Write', 'The agent is implementing for 12m'],
  review: ['Working', 'review', 'Review', 'The agent is reviewing for 12m'],
  ci: ['In CI', 'ci', 'CI', 'The pipeline runs for 4m'],
  fixed: ['In CI', 'ci', 'CI', 'Fixed, 9 of 12 jobs done'],
  merge: ['Waiting', 'merge', 'Merge', 'Ready to merge for 3m'],
  slow: ['Slow', 'write', 'Write', /^One command for 14m · active 1m ago$/],
  overdue: ['Overdue', 'write', 'Write', /47m/],
  needs: ['Needs you', 'review', 'Review', 'It waits for you for 9m'],
  failed: ['Failed', 'ci', 'Failed at CI', 'The last run failed 6m ago'],
  between: ['Waiting', 'write', 'Write', 'Usage limit'],
}

for (const size of [wide, phone])
  for (const colorScheme of ['light', 'dark'] as const)
    test(`the card says its step and its state in each of them, ${colorScheme}@${size.width}`, async ({ page, baseURL }) => {
      test.setTimeout(60_000)
      await page.emulateMedia({ colorScheme })
      await open(page, baseURL, `/map?at=${first}`, size, workMap('write'))
      await covers(page, first)
      let was = atWork(1510, 'write')
      for (const [doing, [word, key, title, now]] of Object.entries(says) as [Doing, (typeof says)[Doing]][]) {
        const next = atWork(1510, doing)
        const has = new Set(next.cards.map((c) => c.id))
        await change(page, { cards: next.cards, links: next.links, gone: was.cards.map((c) => c.id).filter((id) => !has.has(id)), goneLinks: was.links.filter((l) => !has.has(l.from)) })
        was = next
        const c = card(page, first)
        await expect(c.locator('[data-map-state]'), doing).toHaveText(word)
        await expect(c.locator('[aria-current=step]'), doing).toHaveAttribute('data-map-step', key)
        await expect(c.locator('[data-map-now-step]'), doing).toHaveText(title)
        await expect(c.locator('[data-map-now]'), doing).toHaveText(now)
        await expect(link(page, first), doing).toHaveAccessibleName(new RegExp(`^Issue #1510 .*, ${word}, `))
        await expect(c.locator('[data-map-need-button]'), doing).toHaveCount(doing === 'needs' ? 1 : 0)
        // What it is for stands beside it where the card is wide.
        await expect(c.locator('[data-map-goal]'), doing).toHaveCount(size === wide ? 1 : 0)
        await still(page, first)
        // Nothing is cut at the lower edge of the card.
        const [paper, ...parts] = await c.locator('article, [data-map-details], [data-map-now], [data-map-need-button]').evaluateAll((all) => all.map((e) => e.getBoundingClientRect().bottom))
        for (const b of parts) expect(b, doing).toBeLessThanOrEqual(paper! + 0.5)
        expect(await a11yViolations(page, [`[data-map-card="${first}"]`]), doing).toEqual([])
      }
    })

test('the wheel leads from the milestone to the card and on to its page, a push for each, and out again', async ({ page, baseURL }) => {
  await open(page, baseURL, `/map?at=${m14}`, wide, workMap('write', 'ci'))
  await still(page, m14)
  const b = await box(page, second)
  const where = { x: b.x + b.width / 2, y: b.y + 100 }
  await turn(page, where, -120, 60)
  await covers(page, second)
  await expect.poll(() => at(page)).toBe(second)
  await still(page, second)
  await expect(over(page)).toHaveCount(0)
  await paused(page)
  await turn(page, where, -120, 1)
  await expect(over(page)).toHaveAttribute('data-map-page', second)
  await paused(page)
  await turn(page, where, 20, 30, true)
  await expect(over(page)).toHaveCount(0)
  // Zooming out leads to the milestone and to the whole map, never to a halt between.
  for (const to of [m14, null]) {
    for (let n = 0; n < 12 && at(page) !== to; n++) {
      await turn(page, where, 120, 3)
      await paused(page)
    }
    expect(at(page)).toBe(to)
  }
})

test('+ and Enter lead from the milestone to the card and on to its page, Escape leads out', async ({ page, baseURL }) => {
  await open(page, baseURL, `/map?at=${m14}`, wide, workMap('write'))
  for (const key of ['+', 'Enter']) {
    await still(page, m14)
    if (key === 'Enter') await link(page, first).focus()
    await page.keyboard.press(key)
    await expect.poll(() => at(page), key).toBe(first)
    await still(page, first)
    await paused(page)
    await expect(over(page)).toHaveCount(0)
    await page.keyboard.press(key)
    await expect(over(page), key).toHaveAttribute('data-map-page', first)
    await page.keyboard.press('Escape')
    await expect(over(page)).toHaveCount(0)
    await expect.poll(() => at(page), key).toBe(first)
    await page.keyboard.press('Escape')
    await expect.poll(() => at(page), key).toBe(m14)
  }
})

test('two fingers lead to the card and on to its page', async ({ page, baseURL }) => {
  await open(page, baseURL, `/map?at=${m14}`, phone, workMap('write'))
  await still(page, m14)
  const pinch = await pincher(page)
  let b = await box(page, first)
  await pinch(40, 150, b.y + b.height / 2, b.x + b.width / 2)
  await expect.poll(() => at(page)).toBe(first)
  await still(page, first)
  await paused(page)
  await expect(over(page)).toHaveCount(0)
  // It opens from the size one reads it at, which the pinch may not have reached.
  await page.goto(`/map?at=${first}`)
  await still(page, first)
  b = await box(page, first)
  await pinch(50, 130, b.y + 60, b.x + b.width / 2)
  await expect(over(page)).toHaveAttribute('data-map-page', first)
})

// many is a milestone with an issue at work and ten more that are merged.
const many = (): MapSnapshot => {
  const s = workMap('write')
  return { ...s, cards: [...s.cards, ...Array.from({ length: 10 }, (_, n) => merged(1520 + n))] }
}
for (const size of [wide, phone])
  test(`many merged issues are one line, which a click or a key unfolds@${size.width}`, async ({ page, baseURL }) => {
    await open(page, baseURL, `/map?at=${m14}`, size, many())
    await still(page, m14)
    const fold = page.locator('[data-map-fold]')
    await expect(fold).toHaveText('12 merged')
    await expect(fold).toHaveAttribute('aria-expanded', 'false')
    await expect(card(page, issueID(1501))).toHaveCount(0)
    await fold.click()
    await expect(fold).toHaveAttribute('aria-expanded', 'true')
    await still(page, issueID(1529))
    // Each of them is a card one can hit, above the one at work.
    for (const iid of [1501, 1502, ...Array.from({ length: 10 }, (_, n) => 1520 + n)]) {
      const b = await box(page, issueID(iid))
      expect(Math.min(b.width, b.height), `#${iid}`).toBeGreaterThanOrEqual(24)
      expect(b.y + b.height).toBeLessThan((await box(page, first)).y)
    }
    await fold.focus()
    await page.keyboard.press('Enter')
    await expect(fold).toHaveAttribute('aria-expanded', 'false')
    await expect(card(page, issueID(1501))).toHaveCount(0)
    // An address of a folded one unfolds them.
    await page.goto(`/map?at=${issueID(1525)}`)
    await covers(page, issueID(1525))
  })

for (const size of [wide, phone])
  test(`a milestone with nothing but folded merged issues has its text above their line@${size.width}`, async ({ page, baseURL }) => {
    const s = workMap('write')
    const cards = [...s.cards.filter((c) => c.milestoneIID !== 14 || c.kind === 'milestone'), ...Array.from({ length: 7 }, (_, n) => merged(1520 + n))]
    const has = new Set(cards.map((c) => c.id))
    await open(page, baseURL, `/map?at=${m14}`, size, { ...s, cards, links: s.links.filter((l) => has.has(l.from) && has.has(l.to)) })
    await still(page, m14)
    const fold = page.locator('[data-map-fold]')
    await expect(fold).toHaveText('7 merged')
    const line = (await fold.boundingBox())!
    expect(line.height).toBeGreaterThanOrEqual(24)
    const texts = card(page, m14).locator('[data-map-title], [data-map-count], [data-map-bar], a:not([data-map-link]), button')
    await expect(texts.first()).toBeVisible()
    for (const b of await texts.evaluateAll((all) => all.map((e) => e.getBoundingClientRect().bottom))) expect(b).toBeLessThanOrEqual(line.y + 1)
    // Unfolding them moves no camera, and leaves the line where it is.
    await fold.click()
    await still(page, issueID(1526))
    const now = (await fold.boundingBox())!
    expect(Math.abs(now.y - line.y)).toBeLessThan(2)
    expect(Math.abs(now.width - line.width)).toBeLessThan(2)
  })

test('one that is merged while it is in view stays a large card until one leaves it, and is a line then', async ({ page, baseURL }) => {
  const s = workMap('merge')
  await open(page, baseURL, `/map?at=${first}`, wide, s)
  await still(page, first)
  const before = await places(page)
  const had = s.cards.find((c) => c.id === first)!
  const done: MapCard = { ...had, state: 'done', pipelines: undefined, issueInfo: { state: 'merged', mergeRequestIID: 1910, mergedAt: ago(0), facts: { ...had.issueInfo!.facts, goal: undefined, acceptance: undefined } } }
  await change(page, { cards: [done], gone: [mergeID(1510)], goneLinks: [{ from: mergeID(1510), to: first, kind: 'belongs' }] })
  await expect(card(page, first).locator('[data-map-state]')).toHaveText('Merged')
  await still(page, first)
  const now = await places(page)
  // Its own paper may be lower: it says less.
  const others = (all: string[]) => all.filter((p) => !p.startsWith(`${first} `))
  expect(others(now)).toEqual(others(before))
  await page.keyboard.press('Escape')
  await expect.poll(() => at(page)).toBe(m14)
  await expect(card(page, first).locator('article')).toHaveAttribute('data-form', 'line')
  await still(page, m14)
  const [line, last] = [await box(page, first), await box(page, issueID(1505))]
  expect(line.height).toBeLessThan(last.height)
  expect(line.y).toBeLessThan(last.y)
})

test('the panel beside the map leaves both cards their places', async ({ page, baseURL }) => {
  await open(page, baseURL, `/map?at=${m14}`, wide, workMap('write', 'needs'))
  await still(page, m14)
  await page.keyboard.press('t')
  await expect(page.locator('[data-map-box] textarea')).toBeVisible()
  await still(page, m14)
  const [a, b, panel] = [await box(page, first), await box(page, second), (await page.locator('[data-map-panel]').first().boundingBox())!]
  expect(Math.abs(a.y - b.y)).toBeLessThan(1)
  expect(b.x + b.width).toBeLessThanOrEqual(panel.x)
  for (const id of [first, second]) await expect(card(page, id).locator('[data-map-now]')).toBeVisible()
})
