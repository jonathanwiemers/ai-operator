// The milestone Cockpit (R10 of "Desk: the Cockpit", R7 of "Desk: one
// scroll, newest first"): the pinned cards above the stream, one feed of
// steps, newest first, each one line and closed, a step opened by keyboard,
// the issue chip filtering the feed (#issue-<iid>), 20 steps then Show
// older, a problem link opening at its card, search, Expand all, the Live
// transcript of a filtered running issue, no inner scroll, axe. The
// composer and a message with its answer are cockpit-composer.spec.ts's.
// The fixture milestone %14 has a stuck issue (#281) and two merged ones
// (#279, #280). The live lines (R11) put #282's running implementer into
// it. Run with npm run e2e (built UI, Chromium).
import AxeBuilder from '@axe-core/playwright'
import { expect, test, type Page } from '@playwright/test'
import { innerScrollers } from './desk'
import { journeyAt } from './journey'
import { answer, now } from './fixtures'
import { captures, capturesTranscript } from './fixtures/task'
import type { MilestoneView } from '../src/generated/views'
import { ago } from './fixtures/clock'
import type { StreamEvent, StreamKind } from '../src/types'

const milestonePath = '/projects/team-a/shop/milestones/14'
// The Cockpit is a milestone's second tab (D1 of "Desk: Milestones and
// Issues first").
const cockpitPath = `${milestonePath}?tab=cockpit`

let nextID = 4000
let events: StreamEvent[] = []
const ev = (kind: StreamKind, minutes: number, issueIID: number, summary: string, data: StreamEvent['data'] = {}): StreamEvent => ({
  id: ++nextID,
  at: ago(minutes),
  namespace: 'team-a',
  project: 'shop',
  milestoneIID: 14,
  issueIID,
  task: `shop-${issueIID}-implement`,
  kind,
  summary,
  data,
})

// The stream oldest first: runs, CI and reviews fold into one group per
// issue between the merges.
const oldestFirst: StreamEvent[] = [
  ev('run.started', 80, 279, 'Run 1 started on #279'),
  ev('ci', 70, 279, 'Pipeline passed on #279', { state: 'success' }),
  ev('merged', 60, 279, 'Merged !303 Refund API', {}),
  ev('run.started', 50, 280, 'Run 1 started on #280'),
  ev('ci', 40, 280, 'Pipeline passed on #280', { state: 'success' }),
  ev('review', 35, 280, 'Review round 1: clean', { round: 1, blocking: 0 }),
  ev('merged', 30, 280, 'Merged !304 Partial captures', {}),
  ev('run.started', 20, 281, 'Run 2 started on #281'),
  ev('ci', 14, 281, 'Pipeline failed on #281', { state: 'failed' }),
  ev('run.finished', 10, 281, 'Run 2 needs input', { result: 'needsInput' }),
]
// splitIssue: #281's events split by a pilot action into two group
// steps.
const splitIssue: StreamEvent[] = [
  ev('run.started', 20, 281, 'Run 2 started on #281'),
  ev('pilot.acted', 16, 281, 'Pilot asked #281 to retry'),
  ev('ci', 14, 281, 'Pipeline failed on #281', { state: 'failed' }),
]

// manySteps: 25 pilot actions on #281, each a step of its own, oldest
// first.
const manySteps: StreamEvent[] = Array.from({ length: 25 }, (_, i) => ev('pilot.acted', 60 - i, 281, `Pilot note ${i + 1} on #281`))
// milestoneEvent: an event of the milestone (no issue), or with project of
// the project alone (no milestone either).
const milestoneEvent = (kind: StreamKind, minutes: number, summary: string, data: StreamEvent['data'] = {}, project = false): StreamEvent => {
  const { issueIID: _i, task: _t, milestoneIID, ...e } = ev(kind, minutes, 0, summary, data)
  return project ? e : { ...e, milestoneIID }
}
// released: the notified release.ended event, the oldest step, closed.
const releaseData = { releaseID: 3, state: 'Released', version: '2026.11.4', releaseURL: 'https://gitlab.example.com/team-a/shop/-/releases/2026.11.4' }
const released = milestoneEvent('release.ended', 90, 'Released 2026.11.4', releaseData)
const withReleases: StreamEvent[] = [
  released,
  ...oldestFirst,
  milestoneEvent('release.decided', 8, 'Release 4 after #281', { releaseID: 4, afterIssue: 281 }),
  milestoneEvent('autopilot.paused', 6, 'Autopilot paused'),
  milestoneEvent('autopilot.resumed', 5, 'Autopilot resumed'),
]
// projectRelease: a release of the project without a milestone, served as
// the project page's stream (projectEvents).
const projectRelease = milestoneEvent('release.ended', 50, 'Released 2026.11.5', { ...releaseData, releaseID: 5, version: '2026.11.5' }, true)
let projectEvents: StreamEvent[] | null = null

// withRunning: the stream with an event of #282, whose implementer runs
// with Live.
const withRunning: StreamEvent[] = [...oldestFirst, ev('run.started', 4, 282, 'Run 3 started on #282')]

type Opened = { problems: string[]; searches: string[]; transcripts: string[] }
// Live: #282's implementer runs, and the viewer has the transcript grant
// (transcript) or not.
type Live = { transcript: boolean }

async function open(
  page: Page,
  baseURL: string | undefined,
  path: string,
  width: number,
  stream = oldestFirst,
  live?: Live,
  hold?: (path: string) => Promise<void> | undefined,
): Promise<Opened> {
  events = [...stream].reverse()
  const origin = new URL(baseURL ?? '').origin
  const opened: Opened = { problems: [], searches: [], transcripts: [] }
  await page.setViewportSize({ width, height: 800 })
  await page.clock.install({ time: now })
  page.on('pageerror', (err) => opened.problems.push(err.message))
  await page.route((url) => url.protocol !== 'data:' && url.protocol !== 'blob:' && url.origin !== origin, (r) => r.abort('blockedbyclient'))
  await page.route('**/api/v1/**', async (r) => {
    const req = r.request()
    const url = new URL(req.url())
    const p = url.pathname.slice('/api/v1'.length)
    if (p === '/events') return r.fulfill({ status: 200, contentType: 'text/event-stream', body: 'retry: 3600000\n\n' })
    if (req.method() !== 'GET') {
      if (p.endsWith('/warm')) return r.fulfill({ status: 204 })
      opened.problems.push(`${req.method()} ${url.pathname}`)
      return r.fulfill({ status: 404, json: { error: 'no fixture' } })
    }
    // The Cockpit's stream: every kind of %14 (the Activity tab asks with
    // runtime kinds only, without the chat ones), q narrows it.
    if (p === '/stream' && url.searchParams.get('milestone') === '14' && url.searchParams.get('kinds')?.includes('pilot.acted')) {
      if (url.searchParams.has('after')) return r.fulfill({ status: 200, json: { events: [], history: true } })
      const q = url.searchParams.get('q') ?? ''
      if (q) opened.searches.push(q)
      const found = events.filter((e) => !q || e.summary.toLowerCase().includes(q.toLowerCase()))
      return r.fulfill({ status: 200, json: { events: found, newest: `c-${events[0]!.id}`, history: true } })
    }
    if (projectEvents && p === '/stream' && url.searchParams.get('project') === 'team-a/shop' && !url.searchParams.has('milestone')) {
      if (url.searchParams.has('after')) return r.fulfill({ status: 200, json: { events: [], history: true } })
      return r.fulfill({ status: 200, json: { events: projectEvents, newest: `c-${projectEvents[0]!.id}`, history: true } })
    }
    if (live && p === `/projects/team-a/shop/tasks/${captures.name}/transcript`) {
      opened.transcripts.push(p)
      const body = capturesTranscript.map((e) => `event: entry\ndata: ${JSON.stringify(e)}\n\n`).join('')
      return r.fulfill({ status: 200, contentType: 'text/event-stream', body: `retry: 3600000\n\n${body}` })
    }
    await hold?.(p)
    let body = answer(p, url.searchParams)
    if (live && p === '/projects/team-a/shop/milestones/14') {
      const m = body as MilestoneView
      body = {
        ...m,
        tasks: [...m.tasks.filter((t) => t.issue?.iid !== 282), captures],
        permissions: { ...m.permissions, transcript: live.transcript },
      }
    }
    if (body === undefined) {
      opened.problems.push(`GET ${url.pathname}`)
      return r.fulfill({ status: 404, json: { error: 'no fixture' } })
    }
    if (typeof body === 'string') return r.fulfill({ status: 200, contentType: 'text/plain; charset=utf-8', body })
    return r.fulfill({ status: 200, json: body })
  })
  await page.goto(path)
  return opened
}

const view = (page: Page) => page.locator('main').getByRole('navigation', { name: 'View' })
const pinned = (page: Page) => page.locator('main [data-cockpit-pinned]')
const stream = (page: Page) => page.locator('main [data-cockpit-stream]')
const steps = (page: Page) => stream(page).locator('[data-cockpit-step]')
const groups = (page: Page) => stream(page).locator('[data-cockpit-step][data-step-type="group"]')
const trigger = (page: Page, n: number) => groups(page).nth(n).locator('[data-cockpit-step-toggle]')
// toggle opens or closes a group from its trigger by keyboard (Enter), the
// way the keyboard test does at every width.
const toggle = async (page: Page, n: number) => {
  await trigger(page, n).focus()
  await page.keyboard.press('Enter')
}
// need: the Where it stands card's need of an issue (the top one or a row).
const row = (page: Page, iid: number) => pinned(page).locator(`[data-where-it-stands] [data-need="issue-${iid}"]`)

for (const width of [375, 1280]) {
  test(`the milestone opens on the Cockpit: pinned cards, then one closed line per step, newest first@${width}`, journeyAt(width), async ({ page, baseURL }) => {
    const { problems } = await open(page, baseURL, cockpitPath, width)
    await expect(view(page).getByRole('link', { name: /^Cockpit/ })).toHaveAttribute('aria-current', 'page')
    await expect(row(page, 281)).toBeVisible()
    await expect(steps(page)).toHaveCount(5)
    const pinnedBox = (await pinned(page).boundingBox())!
    const streamBox = (await stream(page).boundingBox())!
    expect(pinnedBox.y).toBeLessThan(streamBox.y)

    // One step per line, the newest on top: #281's group, #280's merge and
    // group, #279's merge and group; the actor, the summary, the chip.
    await expect(steps(page).locator('[data-cockpit-step-toggle]')).toHaveText([
      /^CI\s*#281 · 1 run, 1 CI round$/,
      /^CI\s*Merged !304 Partial captures$/,
      /^CI\s*#280 · 1 run, 1 CI round, review clean$/,
      /^CI\s*Merged !303 Refund API$/,
      /^CI\s*#279 · 1 run, 1 CI round$/,
    ])
    await expect(steps(page).locator('[data-cockpit-chip]')).toHaveText(['#281', '#280', '#280', '#279', '#279'])
    // Every step has a state badge; a folded group one each for its run,
    // CI and review, in that order.
    await expect(groups(page).nth(1).locator('[data-cockpit-step-state]')).toHaveText(['running', 'success', 'review clean'])
    await expect(groups(page).nth(0).locator('[data-cockpit-step-state]')).toHaveText(['needsInput', 'failed'])
    await expect(steps(page).nth(1).locator('[data-cockpit-step-state]')).toHaveText('merged')
    for (const s of await steps(page).all()) {
      await expect(s.locator('[data-cockpit-step-state]').first()).toBeVisible()
      // One line: the summary is clipped, never wrapped (the toggle is a
      // 44 px tap target on phones).
      const box = (await s.locator('[data-cockpit-step-toggle] .summary').boundingBox())!
      expect(box.height).toBeLessThan(30)
    }
    for (let i = 0; i < 3; i++) await expect(trigger(page, i)).toHaveAttribute('aria-expanded', 'false')
    await expect(stream(page).getByText('Pipeline failed on #281')).toHaveCount(0)
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBe(0)
    expect(await innerScrollers(page)).toEqual([])
    expect(problems).toEqual([])
  })

  test(`a group opens with Enter and Space on its trigger@${width}`, async ({ page, baseURL }) => {
    const { problems } = await open(page, baseURL, cockpitPath, width)
    await trigger(page, 0).focus()
    await page.keyboard.press('Enter')
    await expect(trigger(page, 0)).toHaveAttribute('aria-expanded', 'true')
    await expect(groups(page).nth(0).getByText('Pipeline failed on #281')).toBeVisible()
    await expect(groups(page).nth(0).getByText('Run 2 needs input')).toBeVisible()
    await page.keyboard.press('Space')
    await expect(trigger(page, 0)).toHaveAttribute('aria-expanded', 'false')
    await trigger(page, 2).focus()
    await page.keyboard.press('Space')
    await expect(trigger(page, 2)).toHaveAttribute('aria-expanded', 'true')
    await expect(groups(page).nth(2).getByText('Pipeline passed on #279')).toBeVisible()
    expect(problems).toEqual([])
  })

  test(`two groups of one issue, split by a shown event, open on their own@${width}`, async ({ page, baseURL }) => {
    const { problems } = await open(page, baseURL, cockpitPath, width, splitIssue)
    await expect(groups(page)).toHaveCount(2)
    await toggle(page, 0)
    await expect(trigger(page, 0)).toHaveAttribute('aria-expanded', 'true')
    await expect(trigger(page, 1)).toHaveAttribute('aria-expanded', 'false')
    await stream(page).getByRole('switch', { name: 'Expand all' }).click()
    await toggle(page, 1)
    await expect(trigger(page, 1)).toHaveAttribute('aria-expanded', 'false')
    await expect(trigger(page, 0)).toHaveAttribute('aria-expanded', 'true')
    expect(problems).toEqual([])
  })

  // Decision 4: the newest 20 steps, Show older 20 more.
  test(`25 steps show 20, Show older the rest@${width}`, async ({ page, baseURL }) => {
    const { problems } = await open(page, baseURL, cockpitPath, width, manySteps)
    await expect(steps(page)).toHaveCount(20)
    await expect(steps(page).first()).toContainText('Pilot note 25 on #281')
    const older = stream(page).getByRole('button', { name: 'Show older' })
    await older.click()
    await expect(steps(page)).toHaveCount(25)
    await expect(steps(page).last()).toContainText('Pilot note 1 on #281')
    await expect(older).toHaveCount(0)
    expect(problems).toEqual([])
  })

  test(`the issue chip filters the feed to #issue-<iid>, a link applies it, its × clears it@${width}`, async ({ page, baseURL }) => {
    // Without ?tab= the issue link opens the Cockpit and says so (D6).
    const { problems } = await open(page, baseURL, `${milestonePath}#issue-279`, width)
    await expect(page).toHaveURL(/\/milestones\/14\?tab=cockpit#issue-279$/)
    const filter = stream(page).locator('[data-cockpit-filter]')
    await expect(filter).toHaveText('#279')
    await expect(steps(page).locator('[data-cockpit-chip]')).toHaveText(['#279', '#279'])
    await filter.click()
    await expect(page).toHaveURL(/\/milestones\/14\?tab=cockpit$/)
    await expect(steps(page)).toHaveCount(5)
    await expect(filter).toHaveCount(0)
    // A click on a step's chip sets the filter and the hash.
    await steps(page).first().locator('[data-cockpit-chip]').click()
    await expect(page).toHaveURL(/\/milestones\/14\?tab=cockpit#issue-281$/)
    await expect(steps(page)).toHaveCount(1)
    await expect(filter).toHaveText('#281')
    // A link on the page (a hash change) does the same.
    await page.evaluate(() => (location.hash = '#issue-280'))
    await expect(steps(page)).toHaveCount(2)
    await expect(filter).toHaveText('#280')
    expect(problems).toEqual([])
  })

  // R4 of "Desk: a notification click opens the event it is about": a
  // release notification's window (/?open=) lands on the event's card,
  // in its closed step, which opens: in view, focused and
  // highlighted for about 2 s. Its link to the GitLab release stays.
  test(`an event notification opens its step and card@${width}`, async ({ page, baseURL }) => {
    const { problems } = await open(page, baseURL, `/?open=${encodeURIComponent(JSON.stringify({ event: released }))}`, width, withReleases)
    await expect(page).toHaveURL(new RegExp(`/milestones/14\\?tab=cockpit#event-${released.id}$`))
    const card = page.locator(`main #event-${released.id}`)
    await expect(card).toBeInViewport()
    await expect(card).toBeFocused()
    await expect(card).toHaveClass(/event-highlight/)
    await expect(card.getByRole('link', { name: /release 2026\.11\.4/ })).toHaveAttribute('href', releaseData.releaseURL)
    await page.clock.runFor(2500)
    await expect(card).not.toHaveClass(/event-highlight/)

    // A new #event- hash on the page is followed again: a folded CI event
    // opens its group.
    const ci = oldestFirst.find((e) => e.summary === 'Pipeline passed on #280')!
    await page.evaluate((id) => (location.hash = `#event-${id}`), ci.id)
    const ciCard = page.locator(`main #event-${ci.id}`)
    await expect(ciCard).toBeInViewport()
    await expect(ciCard).toBeFocused()
    expect(problems).toEqual([])
  })

  test(`an #event- link to an event not on the page leaves the Cockpit at its top@${width}`, async ({ page, baseURL }) => {
    const { problems } = await open(page, baseURL, `${milestonePath}#event-999999`, width, withReleases)
    await expect(page).toHaveURL(/\/milestones\/14\?tab=cockpit#event-999999$/)
    await expect(steps(page).first()).toBeVisible()
    await expect(stream(page).locator('[data-cockpit-step-body]')).toHaveCount(0)
    expect(await page.evaluate(() => window.scrollY)).toBe(0)
    await expect(page.locator('.event-highlight')).toHaveCount(0)
    expect(problems).toEqual([])
  })

  // With reduced motion the highlight is a static ring (no animation).
  test(`a release without a milestone opens its card in the project Cockpit, a static ring with reduced motion@${width}`, async ({ page, baseURL }) => {
    projectEvents = [projectRelease]
    await page.emulateMedia({ reducedMotion: 'reduce' })
    try {
      // The pinned cards above the stream arrive after the card was shown
      // (the views of their milestones are held until then): the card
      // stays in view as they push it down.
      let release!: () => void
      const held = new Promise<void>((r) => (release = r))
      const hold = (p: string) => (/^\/projects\/team-a\/shop\/milestones\/\d+$/.test(p) ? held : undefined)
      const openURL = `/?open=${encodeURIComponent(JSON.stringify({ event: projectRelease }))}`
      const { problems } = await open(page, baseURL, openURL, width, oldestFirst, undefined, hold)
      await expect(page).toHaveURL(new RegExp(`/projects/team-a/shop\\?tab=cockpit#event-${projectRelease.id}$`))
      const card = page.locator(`main #event-${projectRelease.id}`)
      await expect(card).toBeFocused()
      release()
      await expect(page.locator('main [data-pinned-milestone="14"] [data-where-it-stands]').first()).toBeVisible()
      await expect(card).toBeInViewport()
      await expect(card).toBeFocused()
      await expect(card).toHaveClass(/event-highlight/)
      await expect(card).toHaveCSS('animation-name', 'none')
      await expect(card).toHaveCSS('outline-style', 'solid')
      expect(problems).toEqual([])
    } finally {
      projectEvents = null
    }
  })

  test(`?live=1 with #issue-<iid> opens a running issue's Live transcript under the filter@${width}`, async ({ page, baseURL }) => {
    const opened = await open(page, baseURL, `${milestonePath}?live=1#issue-282`, width, withRunning, { transcript: true })
    await expect(page).toHaveURL(/\/milestones\/14\?live=1&tab=cockpit#issue-282$/)
    await expect(stream(page).locator('[data-cockpit-filter]')).toHaveText('#282')
    await expect(steps(page)).toHaveCount(1)
    const live = stream(page).getByRole('button', { name: 'Live transcript' })
    await expect(live).toHaveAttribute('aria-expanded', 'true')
    await expect(stream(page).getByText('Switching to the retry helper.')).toBeVisible()
    const owner = stream(page).locator('[data-owner-message]')
    await expect(owner).toContainText('Message from @alice via the pilot')
    await expect(owner).toContainText('Use the existing retry helper.')
    await expect(owner).not.toContainText('Take this into account')
    await expect(live).toBeInViewport()
    expect(opened.transcripts.length).toBeGreaterThan(0)
    // It closes and opens by keyboard.
    await live.focus()
    await page.keyboard.press('Space')
    await expect(live).toHaveAttribute('aria-expanded', 'false')
    expect(opened.problems).toEqual([])
  })

  test(`without the transcript grant a filtered issue has no Live transcript@${width}`, async ({ page, baseURL }) => {
    const opened = await open(page, baseURL, `${milestonePath}?live=1#issue-282`, width, withRunning, { transcript: false })
    await expect(stream(page).locator('[data-cockpit-filter]')).toHaveText('#282')
    await expect(steps(page)).toHaveCount(1)
    await expect(stream(page).getByRole('button', { name: 'Live transcript' })).toHaveCount(0)
    expect(opened.transcripts).toEqual([])
    expect(opened.problems).toEqual([])
  })

  test(`Expand all opens every group, search narrows the stream@${width}`, async ({ page, baseURL }) => {
    const opened = await open(page, baseURL, cockpitPath, width)
    await expect(groups(page)).toHaveCount(3)
    await stream(page).getByRole('switch', { name: 'Expand all' }).click()
    for (let i = 0; i < 3; i++) await expect(trigger(page, i)).toHaveAttribute('aria-expanded', 'true')
    await expect(stream(page).getByText('Review round 1: clean')).toBeVisible()

    const search = stream(page).getByRole('searchbox', { name: 'Search the Cockpit' })
    await search.fill('merged')
    await search.press('Enter')
    await expect(steps(page)).toHaveCount(2)
    await expect(groups(page)).toHaveCount(0)
    expect(opened.searches).toEqual(['merged'])
    await search.fill('')
    await search.press('Enter')
    await expect(groups(page)).toHaveCount(3)
    expect(opened.problems).toEqual([])
  })

  for (const [name, path] of [
    ['the problem route', `${milestonePath}/problems/issue-281`],
    ['a #problem- link', `${milestonePath}#problem-281`],
  ] as const) {
    test(`${name} opens the Cockpit at its card@${width}`, journeyAt(width), async ({ page, baseURL }) => {
      const { problems } = await open(page, baseURL, path, width)
      await expect(page).toHaveURL(/\/milestones\/14\/problems\/issue-281$/)
      await expect(view(page).getByRole('link', { name: /^Cockpit/ })).toHaveAttribute('aria-current', 'page')
      await expect(row(page, 281)).toBeVisible()
      await expect(page.locator('main [data-problem-page] [data-problem-thread]').first()).toBeVisible()
      await expect(page.locator('main [data-problem-page]')).toBeInViewport()
      await expect(groups(page)).toHaveCount(3)
      expect(problems).toEqual([])
    })
  }

  // A running issue loads no transcript unasked (R7 of "Desk: the
  // Cockpit newest first by issue"): #282's running implementer is in the
  // Now & next sidebar (milestone-panel.spec.ts) and its steps.
  test(`a running issue loads no transcript in the Cockpit@${width}`, async ({ page, baseURL }) => {
    const opened = await open(page, baseURL, cockpitPath, width, oldestFirst, { transcript: true })
    await expect(groups(page)).toHaveCount(3)
    await expect(pinned(page)).toBeVisible()
    expect(opened.transcripts).toEqual([])
    expect(opened.problems).toEqual([])
  })

  // R14: a removed milestone tab's old link opens where its content moved,
  // and the address shows the new place (D789-P1).
  for (const [old, want, check] of [
    ['activity', '?tab=cockpit', '[data-cockpit-stream]'],
    ['stream', '?tab=cockpit', '[data-cockpit-stream]'],
    ['needs', '?tab=cockpit', '[data-cockpit-pinned]'],
    ['pilot', '?tab=cockpit', '[data-cockpit-composer]'],
    ['board', '?tab=issues&view=board', '[data-board]'],
  ] as const) {
    test(`?tab=${old} opens ${want}@${width}`, async ({ page, baseURL }) => {
      const { problems } = await open(page, baseURL, `${milestonePath}?tab=${old}`, width)
      await expect(page).toHaveURL(new URL(`${milestonePath}${want}`, baseURL).href)
      await expect(page.locator(check).first()).toBeVisible()
      const tab = want.startsWith('?tab=issues') ? 'Issues' : 'Cockpit'
      await expect(page.getByRole('navigation', { name: 'View' }).getByRole('link', { name: new RegExp(`^${tab}`) })).toHaveAttribute('aria-current', 'page')
      if (old === 'board') await expect(page.locator('[data-issues-view-switch]').getByRole('tab', { name: 'Board' })).toHaveAttribute('aria-selected', 'true')
      expect(problems).toEqual([])
    })
  }

  // axe (WCAG 2.2 AA) on the whole Cockpit with a group open, light and
  // dark. color-contrast is left out: it is the rule of R6 (#641) that no
  // requirement of this milestone covers, listed in known-a11y.ts for the
  // pinned cards and the event cards (stream-milestone-cockpit, once
  // stream-milestone-needs and -activity) the Cockpit reuses unchanged; every other
  // rule must pass, and no known-a11y entry is added.
  for (const colorScheme of ['light', 'dark'] as const) {
    test(`axe is green on the Cockpit in ${colorScheme}@${width}`, async ({ page, baseURL }) => {
      await page.emulateMedia({ colorScheme })
      const { problems } = await open(page, baseURL, cockpitPath, width, oldestFirst, { transcript: true })
      await expect(groups(page)).toHaveCount(3)
      await expect(row(page, 281)).toBeVisible()
      await toggle(page, 0)
      await expect(groups(page).nth(0).getByText('Pipeline failed on #281')).toBeVisible()
      // axe after the step's open animation: mid-way its targets overlap.
      await groups(page)
        .nth(0)
        .evaluate((e) => Promise.all(e.getAnimations({ subtree: true }).map((a) => a.finished)))
      const results = await new AxeBuilder({ page })
        .withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa'])
        .disableRules(['color-contrast'])
        .analyze()
      const violations = results.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`)
      expect(violations).toEqual([])
      expect(problems).toEqual([])
    })
  }
}

// A milestone with merged (#279, #280), held (#281) and running (#282)
// issues, releases and the autopilot: every step line has a state badge.
test('every step of the Cockpit has a state badge@1280', async ({ page, baseURL }) => {
  const held = ev('hold.set', 7, 281, '#281 held: CI is red')
  const { problems } = await open(page, baseURL, cockpitPath, 1280, [...withReleases, held, ev('run.started', 4, 282, 'Run 3 started on #282')])
  await expect(steps(page).first().locator('[data-cockpit-step-state]')).toHaveText('running')
  const n = await steps(page).count()
  expect(n).toBeGreaterThan(8)
  await expect(steps(page).filter({ has: page.locator('[data-cockpit-step-state]') })).toHaveCount(n)
  await expect(steps(page).filter({ hasText: '#281 held: CI is red' }).locator('[data-cockpit-step-state]')).toHaveText('held')
  await expect(steps(page).filter({ hasText: 'Autopilot paused' }).locator('[data-cockpit-step-state]')).toHaveText('paused')
  await expect(steps(page).filter({ hasText: 'Release 4 after #281' }).locator('[data-cockpit-step-state]')).toHaveText('decided')
  expect(problems).toEqual([])
})

// R3 and R4 of "Desk: every Cockpit step shows its state": a thread of the
// bot's comments says Pilot and its newest comment, yours says You, another
// user's their @name; a lone finished run counts as a run.
test('comment steps name Pilot, You or @name with the newest comment; a lone finished run is a run@1280', async ({ page, baseURL }) => {
  const note = (minutes: number, issueIID: number, actor: string, body: string, bot = false) => ({
    ...ev('note', minutes, issueIID, `${actor} commented on #${issueIID}`, { noteable: 'issue', body, ...(bot && { bot }) }),
    actor,
  })
  const { problems } = await open(page, baseURL, cockpitPath, 1280, [
    ev('run.finished', 12, 282, 'Run 1 succeeded on #282', { result: 'Succeeded' }),
    note(9, 281, 'kim', 'Can we split this?'),
    note(8, 282, 'operator-ai', '📦 Released 2026.12.12', true),
    note(7, 282, 'operator-ai', '✅ Autopilot is done: 10 of 10 issues merged', true),
    note(6, 282, 'operator-ai', '## 🧭 **Retrospective**\n\nWhat went well', true),
    note(5, 279, 'jo', 'Looks good, thanks'),
  ])
  const line = (text: string) => steps(page).filter({ hasText: text })
  const bots = line('🧭 Retrospective · 3 comments')
  await expect(bots.locator('.actor')).toHaveText('Pilot')
  await expect(bots.locator('[data-cockpit-step-state]')).toHaveText('comment')
  await expect(bots).not.toContainText('operator-ai commented')
  await expect(line('Looks good, thanks').locator('.actor')).toHaveText('You')
  await expect(line('Can we split this?').locator('.actor')).toHaveText('@kim')
  const run = line('#282 · 1 run')
  await expect(run.locator('[data-cockpit-step-state]')).toHaveText('Succeeded')
  expect(problems).toEqual([])
})
