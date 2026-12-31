// The pages at the end of the live map's zoom (docs/specs/desk-live-map.spec.md,
// "L1. Pages at the end of the zoom"): how one gets into one and out again, and
// what each says.
import { expect, test, type Locator, type Page } from '@playwright/test'
import type { MapCard, MapSnapshot } from '../src/generated/views'
import { a11yViolations, innerScrollers, widths } from './desk'
import { pipelineJobs } from './fixtures/ciJobs'
import { ago } from './fixtures/clock'
import { agentCard, map } from './fixtures/map'
import { answers, milestone14, response282, task282 } from './fixtures/mapPages'
import { journeyAt } from './journey'
import { card, change, covers, open, still } from './live-map'

const m14 = 'team-a/shop/m14'
const i = (iid: number) => `${m14}/i${iid}`
const plan = 'team-a/shop/plan-loyalty'
const shop = '/projects/team-a/shop'
const desktop = { width: 1280, height: 800 }
type Size = { width: number; height: number }

// #282 is at work in a task of its own.
const agent: MapCard = { ...agentCard, agentInfo: { ...agentCard.agentInfo!, task: task282.name, step: 'reviewing' } }
const own = (c: MapCard): MapCard => (c.id === agent.id ? agent : c.iid === 282 && c.kind === 'issue' ? { ...c, issueInfo: { ...c.issueInfo!, task: task282.name, mergeRequestIID: 92, work: { state: 'working', run: { state: 'working', task: task282.name, issueIID: 282, since: ago(12), step: 'reviewing' } } } } : c)
const snapshot: MapSnapshot = { ...map, cards: map.cards.map(own) }

const start = (page: Page, baseURL: string | undefined, path: string, size: Size = desktop, more: Record<string, unknown> = {}, snap = snapshot) =>
  open(page, baseURL, path, size, snap, async (p) => {
    await p.route('**/api/v1/**', async (r) => {
      const path = new URL(r.request().url()).pathname.slice('/api/v1'.length)
      const all = { ...answers, ...more }
      return r.request().method() === 'GET' && path in all ? r.fulfill({ status: 200, json: all[path] }) : r.fallback()
    })
  })
const over = (page: Page) => page.locator('[data-map-page]')
const shows = async (page: Page, id: string) => {
  await expect(over(page)).toHaveAttribute('data-map-page', id)
  await expect.poll(() => new URL(page.url()).search).toBe(`?at=${id}&page=1`)
}
const closed = async (page: Page, id: string) => {
  await expect(over(page)).toHaveCount(0)
  await expect.poll(() => new URL(page.url()).search).toBe(`?at=${id}`)
}
const step = (page: Page, key: string) => page.locator(`[data-map-step="${key}"]`)
const link = (page: Page, id: string) => card(page, id).locator('[data-map-link]')
// #282 waits for its pipelines, with their jobs.
const issueInCI = (pipelines: MapCard['pipelines']): MapCard => ({ ...map.cards.find((c) => c.id === i(282))!, pipelines, issueInfo: { state: 'active', stage: 'ci', task: task282.name, mergeRequestIID: 92, work: { state: 'waiting', wait: { kind: 'ci', since: ago(4) } } } })
const inCI = (pipelines: MapCard['pipelines']): MapSnapshot => ({ ...map, cards: map.cards.filter((c) => c.id !== agentCard.id).map((c) => (c.id === i(282) ? issueInCI(pipelines) : c)), links: map.links.filter((l) => l.from !== agentCard.id) })
const ciRuns = { [`${shop}/tasks/${task282.name}`]: { ...response282, task: { ...task282, status: { ...task282.status, ci: { ...task282.status.ci!, state: 'Running' as const } } } } }
const jobs = (at: Locator) => at.locator('[data-map-job]')
const middle = async (page: Page, id: string) => {
  const b = (await card(page, id).boundingBox())!
  return { x: b.x + b.width / 2, y: b.y + Math.min(b.height / 2, 60) }
}

for (const size of widths) {
  test(`a click on the card in view opens its page, and Back leads to the same view@${size.width}`, journeyAt(size.width), async ({ page, baseURL }) => {
    const problems = await start(page, baseURL, `/map?at=${i(282)}`, size)
    const before = await still(page, i(282))
    await link(page, i(282)).click({ position: { x: 5, y: 40 } })
    await shows(page, i(282))
    await expect(over(page).getByRole('heading', { level: 1 })).toHaveText('Show every payment in one list')
    await expect(over(page)).toBeFocused()
    // The browser's Back, the button and Escape do the same.
    const ways = [() => page.goBack(), () => page.getByRole('button', { name: 'Back to the map' }).click(), () => page.keyboard.press('Escape')]
    for (const [n, back] of ways.entries()) {
      if (n) await page.keyboard.press('Enter')
      await shows(page, i(282))
      await back()
      await closed(page, i(282))
      await expect(link(page, i(282))).toBeFocused()
      expect(await still(page, i(282))).toEqual(before)
    }
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  test(`the button Open leads to the page, an agent to the one of its issue@${size.width}`, async ({ page, baseURL }) => {
    await start(page, baseURL, `/map?at=${m14}`, size)
    await covers(page, m14)
    await page.getByRole('link', { name: 'Open Payment providers' }).filter({ visible: true }).first().click()
    await shows(page, m14)
    // On to an issue and back by one page each time.
    await over(page).getByRole('link', { name: /^#282 / }).click()
    await shows(page, i(282))
    await page.getByRole('button', { name: 'Back', exact: true }).click()
    await shows(page, m14)
    await page.keyboard.press('Escape')
    await closed(page, m14)
    await page.goto(`/map?at=${agent.id}&page=1`)
    await shows(page, i(282))
  })

  test(`the page of an issue says its five steps@${size.width}`, async ({ page, baseURL }) => {
    await start(page, baseURL, `/map?at=${i(282)}&page=1`, size)
    await expect(step(page, 'review')).toHaveAttribute('aria-current', 'step')
    await expect(step(page, 'write')).toHaveAttribute('data-step-state', 'done')
    await expect(step(page, 'write')).toContainText('2 runs')
    await expect(step(page, 'ci')).toHaveAttribute('data-step-state', 'next')
    await expect(step(page, 'release')).toContainText('With the next release, after #283')
    // Every round, the last one first; what a later one does not have.
    const rounds = step(page, 'review').locator('[data-map-round]')
    await expect(rounds).toHaveCount(2)
    await expect(rounds.first()).toContainText('Round 1 of run 2 · 3 remarks')
    await expect(rounds.first()).toContainText('2 more, on the merge request')
    await expect(rounds.last()).toContainText('internal/payments/list.go:41')
    // The last round is not known in full, so nothing is said to be gone.
    await expect(rounds.last()).not.toContainText('not reported again')
    await step(page, 'write').getByRole('button', { name: 'More about Write' }).click()
    await expect(step(page, 'write')).toContainText('Written by the agent')
    await expect(step(page, 'review').locator('[data-map-page-command]')).toHaveText('go test ./internal/payments')
    await expect(page.locator('[data-map-page-goal]')).toContainText('The shop shows every payment')
    await expect(page.locator('[data-map-page-acceptance] li')).toHaveCount(3)
    await expect(over(page)).toContainText('and 2 more in the issue')
    await expect(page.locator('[data-map-page-cost]')).toContainText('$1.75')
  })

  test(`the page of an issue in CI lists its jobs and follows the stream@${size.width}`, async ({ page, baseURL }) => {
    await start(page, baseURL, `/map?at=${i(282)}&page=1`, size, ciRuns, inCI([pipelineJobs({ Running: 1, Waiting: 2, Passed: 9 })]))
    const ci = step(page, 'ci')
    await expect(ci.locator('[data-map-step-line]')).toHaveText('9 of 12 jobs passed · 4m')
    await expect(jobs(ci)).toHaveCount(12)
    await expect(jobs(ci).first()).toContainText('lint')
    await expect(jobs(ci).first()).toContainText('Running for 6m')
    await expect(jobs(ci).last()).toContainText('Passed 3m')
    // The first job passes: it goes down in the list, and keeps the focus.
    const lint = ci.getByRole('link', { name: 'lint' })
    await lint.focus()
    await change(page, { cards: [issueInCI([pipelineJobs({ Waiting: 2, Passed: 10 }, { ids: [2, 3, 1, 4, 5, 6, 7, 8, 9, 10, 11, 12] })])] })
    await expect(ci.locator('[data-map-step-line]')).toHaveText('10 of 12 jobs passed · 4m')
    await expect(jobs(ci).first()).toContainText('Waiting')
    await expect(lint).toBeFocused()
    expect(await innerScrollers(page)).toEqual([])
  })

  test(`a failed job stands first and leads to its log, one that may fail is grey@${size.width}`, async ({ page, baseURL }) => {
    await start(page, baseURL, `/map?at=${i(282)}&page=1`, size, {}, inCI([pipelineJobs({ Failed: 1, MayFail: 1, Passed: 10 })]))
    const ci = step(page, 'ci')
    await expect(ci.locator('[data-map-step-line]')).toContainText('1 job failed: lint')
    await expect(jobs(ci).first()).toHaveAttribute('data-job-state', 'fail')
    await expect(ci.getByRole('link', { name: 'lint' })).toHaveAttribute('href', 'https://gitlab.example.com/team-a/shop/-/jobs/1')
    await expect(jobs(ci).nth(1)).toHaveAttribute('data-job-state', 'off')
    await expect(jobs(ci).nth(1)).toContainText('May fail')
  })

  test(`companions, a release and a long pipeline list their jobs@${size.width}`, async ({ page, baseURL }) => {
    const release: MapCard = { ...map.cards.find((c) => c.id === `${m14}/r1`)!, id: `${m14}/r2`, state: 'running', releaseInfo: { state: 'Running', afterIssue: 282 }, pipelines: [pipelineJobs({ Running: 1, Passed: 3 }, { id: 7100 })] }
    const snap = inCI([pipelineJobs({ Running: 5, Passed: 40 }), pipelineJobs({ Passed: 2 }, { id: 7200, project: 'team-a/docs' })])
    const running = { ...milestone14, releases: milestone14.releases.map((r) => (r.id === 2 ? { ...r, state: 'Running', afterIssue: 282, issues: [282] } : r)) }
    await start(page, baseURL, `/map?at=${i(282)}&page=1`, size, { ...ciRuns, [`${shop}/milestones/14`]: running }, { ...snap, cards: [...snap.cards, release] })
    const ci = step(page, 'ci')
    // The line counts the jobs of both projects.
    await expect(ci.locator('[data-map-step-line]')).toContainText('42 of 47 jobs passed')
    await expect(jobs(ci.getByRole('list', { name: 'Jobs', exact: true }))).toHaveCount(30)
    await expect(ci.locator('[data-map-jobs-more]')).toHaveText('15 more on GitLab')
    await expect(jobs(ci.getByRole('list', { name: 'Jobs in team-a/docs' }))).toHaveCount(2)
    await step(page, 'release').getByRole('button', { name: 'More about Release' }).click()
    await expect(step(page, 'release').locator('[data-map-step-line]')).toHaveText('Is being released now · 3 of 4 jobs passed')
    await expect(jobs(step(page, 'release'))).toHaveCount(4)
    for (const colorScheme of ['light', 'dark'] as const) {
      await page.emulateMedia({ colorScheme })
      expect(await a11yViolations(page), colorScheme).toEqual([])
    }
    expect(await innerScrollers(page)).toEqual([])
  })

  test(`the page of a milestone says what is at work, what comes next and what is done@${size.width}`, async ({ page, baseURL }) => {
    await start(page, baseURL, `/map?at=${m14}&page=1`, size)
    const list = (name: string) => over(page).locator('section').filter({ has: page.getByRole('heading', { name }) }).locator('[data-map-page-row]')
    const ids = (name: string) => list(name).evaluateAll((all) => all.map((e) => (e as HTMLElement).dataset.mapPageRow))
    expect(await ids('At work now')).toEqual([i(281), i(282)])
    expect(await ids('Comes after that')).toEqual([i(283), i(284)])
    expect(await ids('Already done')).toEqual([i(280)])
    await expect(list('At work now').last()).toContainText('The shop shows every payment')
    await expect(list('Comes after that').first()).toContainText('One payment that fails is tried again.')
    await expect(list('Already done')).toContainText('Orders keep the name of their provider.')
    await expect(list('Already done')).toContainText('2026.11.3')
    await expect(over(page).locator('[data-map-page-side]')).toContainText('shop')
  })

  test(`a plan has its questions, answered in the panel, and its drafts@${size.width}`, async ({ page, baseURL }) => {
    await start(page, baseURL, `/map?at=${plan}&page=1`, size)
    await expect(page.locator('[data-map-page-question]')).toHaveCount(2)
    await expect(page.locator('[data-map-page-draft]')).toHaveCount(2)
    await page.getByRole('button', { name: 'Read Collect points' }).click()
    await expect(page.locator('[data-map-page-draft]').first()).toContainText('Every order gives points.')
    await page.locator('[data-map-page-answer]').click()
    await expect(page.locator('[data-map-panel]')).toHaveAttribute('data-map-panel-card', plan)
    await expect(page.locator('[data-map-panel]').getByRole('button', { name: 'Answer 2 questions' })).toBeVisible()
    await shows(page, plan)
  })

  for (const colorScheme of ['light', 'dark'] as const)
    test(`the pages are accessible and only the Desk's page scrolls, ${colorScheme}@${size.width}`, async ({ page, baseURL }) => {
      await page.emulateMedia({ colorScheme })
      await start(page, baseURL, `/map?at=${i(282)}&page=1`, size)
      for (const id of [i(282), i(280), i(281), i(283), m14, plan]) {
        await page.goto(`/map?at=${id}&page=1`)
        await expect(over(page)).toBeVisible()
        await expect(over(page)).not.toContainText('Loading…')
        const more = over(page).getByRole('button', { name: /^(More about|Read) / })
        for (let n = await more.count(); n; n--) await more.first().click()
        expect(await a11yViolations(page), id).toEqual([])
        expect(await innerScrollers(page), id).toEqual([])
        expect(await page.evaluate(() => document.scrollingElement!.scrollWidth - innerWidth), id).toBeLessThanOrEqual(0)
      }
    })
}

test('the wheel opens the page only with a new push at the end of the zoom, and a pinch closes it', async ({ page, baseURL }) => {
  await start(page, baseURL, `/map?at=${m14}`)
  await covers(page, m14)
  await still(page, m14)
  const turn = (by: number, n: number, ctrlKey = false) =>
    page.evaluate(async ({ by, n, ctrlKey, x, y }) => {
      for (let k = 0; k < n; k++) {
        document.elementFromPoint(x, y)!.dispatchEvent(new WheelEvent('wheel', { deltaY: by, ctrlKey, clientX: x, clientY: y, bubbles: true, cancelable: true }))
        await new Promise((r) => setTimeout(r, 16))
      }
    }, { by, n, ctrlKey, ...where })
  const where = await middle(page, i(282))
  // One long push ends at the card.
  await turn(-120, 60)
  await covers(page, i(282))
  await expect(over(page)).toHaveCount(0)
  await still(page, i(282))
  // Only after a pause a push is a new one.
  await page.waitForTimeout(250)
  await turn(-120, 1)
  await shows(page, i(282))
  // The rest of that push, and turning on, scroll or do nothing.
  await turn(-120, 5)
  await shows(page, i(282))
  await page.waitForTimeout(300)
  await turn(20, 30, true)
  await closed(page, i(282))
  await covers(page, i(282))
})

test('the keyboard: + and Enter open the page, a key held down does not', async ({ page, baseURL }) => {
  await start(page, baseURL, `/map?at=${i(282)}`)
  await still(page, i(282))
  await page.locator('body').press('+')
  await shows(page, i(282))
  await page.keyboard.press('Escape')
  await closed(page, i(282))
  await page.keyboard.press('Enter')
  await shows(page, i(282))
  await page.keyboard.press('Escape')
  await closed(page, i(282))
  await page.keyboard.press('0')
  await page.waitForTimeout(900)
  await link(page, i(282)).focus()
  await page.keyboard.press('Enter')
  await covers(page, i(282))
  await expect(over(page)).toHaveCount(0)
})

// pincher is two fingers at a point, from a distance to another.
async function pincher(page: Page) {
  const cdp = await page.context().newCDPSession(page)
  return async (from: number, to: number, y: number, x = 195) => {
    const points = (d: number) => [{ x: x - d, y, id: 0 }, { x: x + d, y, id: 1 }]
    await cdp.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: points(from) })
    for (let k = 1; k <= 8; k++) await cdp.send('Input.dispatchTouchEvent', { type: 'touchMove', touchPoints: points(from + ((to - from) * k) / 8) })
    await cdp.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] })
  }
}
test('two fingers over an issue go on from its milestone to the issue', async ({ page, baseURL }) => {
  await start(page, baseURL, `/map?at=${m14}`, { width: 390, height: 844 })
  await still(page, m14)
  const b = (await card(page, i(282)).boundingBox())!
  const pinch = await pincher(page)
  await pinch(30, 90, b.y + b.height / 2, b.x + b.width / 2)
  const after = (await still(page, i(282)))!
  expect(after.width).toBeGreaterThan(b.width * 1.5)
  await expect(over(page)).toHaveCount(0)
})
test('two fingers open the page of the card in view, and close it', async ({ page, baseURL }) => {
  await start(page, baseURL, `/map?at=${i(282)}`, { width: 390, height: 844 })
  const b = (await still(page, i(282)))!
  const pinch = await pincher(page)
  await pinch(50, 130, b.y + 60)
  await shows(page, i(282))
  await page.waitForTimeout(600)
  await pinch(130, 50, 400)
  await closed(page, i(282))
})

test('an address with a page opens it, also after a reload; its Back to the map stays on the card', async ({ page, baseURL }) => {
  await start(page, baseURL, `/map?at=${i(282)}&page=1`)
  await shows(page, i(282))
  await page.reload()
  await shows(page, i(282))
  await page.getByRole('button', { name: 'Back to the map' }).click()
  await closed(page, i(282))
  await covers(page, i(282))
  // A card that is gone, and one that has no page.
  await page.goto(`/map?at=${i(999)}&page=1`)
  await closed(page, m14)
  await page.goto('/map?at=team-a/shop&page=1')
  await closed(page, 'team-a/shop')
})

test('a page stays while its card goes, and then leads to the closest one', async ({ page, baseURL }) => {
  await start(page, baseURL, `/map?at=${i(284)}`)
  await still(page, i(284))
  await page.keyboard.press('+')
  await shows(page, i(284))
  await change(page, { gone: [i(284)] })
  await expect(over(page)).toContainText('This is no longer on the map')
  await expect(over(page).getByRole('heading', { level: 1 })).toHaveText('Explain the providers in the shop guide')
  await page.keyboard.press('Escape')
  await closed(page, m14)
})

test('the panel stands beside a page and keeps a draft', async ({ page, baseURL }) => {
  await start(page, baseURL, `/map?at=${i(282)}&page=1`)
  await page.keyboard.press('t')
  const box = page.locator('[data-map-box] textarea')
  await box.fill('Look at refunds, too')
  await shows(page, i(282))
  // Escape closes the panel first.
  await page.keyboard.press('Escape')
  await expect(box).toHaveCount(0)
  await shows(page, i(282))
  await page.keyboard.press('Escape')
  await closed(page, i(282))
  await page.keyboard.press('t')
  await expect(box).toHaveValue('Look at refunds, too')
})

test('N need you leads from a page to the card on the map', async ({ page, baseURL }) => {
  await start(page, baseURL, `/map?at=${i(282)}&page=1`)
  await over(page).getByRole('button', { name: '1 needs you' }).click()
  await closed(page, i(281))
  await covers(page, i(281))
})

test('from a page to what needs you by keyboard: the panel has the focus, also when it was used before', async ({ page, baseURL }) => {
  await start(page, baseURL, `/map?at=${i(282)}&page=1`)
  await shows(page, i(282))
  await page.keyboard.press('t')
  const panel = page.locator('[data-map-panel]')
  await expect(panel).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(panel).toHaveCount(0)
  await over(page).getByRole('button', { name: '1 needs you' }).focus()
  await page.keyboard.press('Enter')
  await expect(panel).toHaveAttribute('data-map-panel-card', i(281))
  await covers(page, i(281))
  await still(page, i(281))
  expect(await page.evaluate(() => !!document.activeElement?.closest('[data-map-panel]'))).toBe(true)
})

test('on a phone a page from a long list is as high as what it says, and leads on without losing the list', async ({ page, baseURL }) => {
  const more = Array.from({ length: 120 }, (_, n): MapCard => ({ ...snapshot.cards.find((c) => c.id === i(284))!, id: i(1000 + n), iid: 1000 + n, title: `More ${n}` }))
  await start(page, baseURL, '/map?view=list', { width: 390, height: 844 }, {}, { ...snapshot, cards: [...snapshot.cards, ...more] })
  await page.locator(`[data-map-row="${i(280)}"] [data-map-row-open]`).click()
  await expect(over(page)).toHaveAttribute('data-map-page', i(280))
  await expect(step(page, 'release')).toContainText('2026.11.3')
  expect(await page.evaluate(() => document.documentElement.scrollHeight)).toBeLessThan(2200)
  await over(page).locator('div').filter({ has: page.locator('dt', { hasText: 'Part of' }) }).last().getByRole('link').click()
  await expect(over(page)).toHaveAttribute('data-map-page', m14)
  await page.getByRole('button', { name: 'Back to the list' }).click()
  await expect(page.locator('[data-map-row]').first()).toBeVisible()
})

test('a page that does not load says so and leads back', async ({ page, baseURL }) => {
  await page.route('**/assets/MapPage-*.js', (r) => r.abort())
  await start(page, baseURL, `/map?at=${i(282)}&page=1`)
  await expect(page.getByRole('alert').filter({ hasText: 'The page did not load' })).toBeVisible()
  await page.getByRole('button', { name: 'Back to the map' }).click()
  await expect.poll(() => new URL(page.url()).search).toBe(`?at=${i(282)}`)
})

test('without motion a double click goes to a card and not on into its page', async ({ page, baseURL }) => {
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await start(page, baseURL, `/map?at=${m14}`)
  await still(page, m14)
  const at = await middle(page, i(282))
  await page.mouse.dblclick(at.x, at.y, { delay: 40 })
  await covers(page, i(282))
  await expect(over(page)).toHaveCount(0)
})

test('from the list and back to its row', async ({ page, baseURL }) => {
  await start(page, baseURL, '/map?view=list')
  await page.getByRole('link', { name: 'Open: #282 Show every payment in one list' }).click()
  await expect(over(page)).toHaveAttribute('data-map-page', i(282))
  await page.getByRole('button', { name: 'Back to the list' }).click()
  await expect(over(page)).toHaveCount(0)
  await expect(page.locator(`[data-map-row="${i(282)}"] [data-map-row-open]`)).toBeFocused()
})

test('an issue that ran before anything was stored says only what is known', async ({ page, baseURL }) => {
  const bare = { ...task282, status: { ...task282.status, ci: undefined, run: { runCount: 1 } } }
  const old = { ...milestone14, tasks: [], releases: [], issues: milestone14.issues.map((r) => (r.iid === 280 ? { ...r, version: undefined, figures: undefined } : r)) }
  await start(page, baseURL, `/map?at=${i(280)}&page=1`, desktop, { [`${shop}/milestones/14`]: old, [`${shop}/tasks/${task282.name}`]: { ...response282, task: bare } })
  await expect(step(page, 'review')).toHaveAttribute('data-step-state', 'unknown')
  await expect(step(page, 'review')).toContainText('Not known')
  await expect(step(page, 'ci')).toContainText('Not known')
  await expect(step(page, 'merge')).toHaveAttribute('data-step-state', 'done')
  await expect(over(page)).not.toContainText(/clean|undefined|Goal/)
})

test('without stored jobs the page says of CI what it said before', async ({ page, baseURL }) => {
  await start(page, baseURL, `/map?at=${i(282)}&page=1`, desktop)
  await step(page, 'ci').getByRole('button', { name: 'More about CI' }).click()
  await expect(step(page, 'ci')).toContainText('Failed jobs: test:payments')
  await expect(page.locator('[data-map-jobs]')).toHaveCount(0)
  await expect(over(page)).not.toContainText('0 of 0')
})

test('a command shows only when the map has it', async ({ page, baseURL }) => {
  const quiet = { ...snapshot, cards: snapshot.cards.map((c) => (c.id === agent.id ? { ...agent, agentInfo: { ...agent.agentInfo!, activity: undefined } } : c)) }
  await start(page, baseURL, `/map?at=${i(282)}&page=1`, desktop, {}, quiet)
  await step(page, 'write').getByRole('button', { name: 'More about Write' }).click()
  await expect(step(page, 'write')).toContainText('Written by the agent')
  await expect(page.locator('[data-map-page-command]')).toHaveCount(0)
})

test('the page grows out of its card, and with reduced motion it is there at once', async ({ page, baseURL }) => {
  await start(page, baseURL, `/map?at=${i(282)}`)
  await still(page, i(282))
  const moves = () =>
    page.evaluate(async () => {
      let seen = 0
      for (let k = 0; k < 20; k++) {
        await new Promise((r) => requestAnimationFrame(r))
        seen = Math.max(seen, document.getAnimations().filter((a) => (a.effect as KeyframeEffect).getKeyframes().some((f) => 'clipPath' in f)).length)
      }
      return seen
    })
  const looked = moves()
  await page.keyboard.press('+')
  expect(await looked).toBe(1)
  await shows(page, i(282))
  await page.keyboard.press('Escape')
  await closed(page, i(282))
  await page.emulateMedia({ reducedMotion: 'reduce' })
  const calm = moves()
  await page.keyboard.press('+')
  expect(await calm).toBe(0)
  await shows(page, i(282))
})
