// The milestone Cockpit (R10 of "Desk: the Cockpit", R7 of "Desk: one
// scroll, newest first"): the pinned cards above the stream, one feed of
// steps, newest first, each one line and closed, a step opened by keyboard,
// the issue chip filtering the feed (#issue-<iid>), 20 steps then Show
// older, a problem link opening at its card, search, Expand all, the Live
// transcript of a filtered running issue, no inner scroll, axe. Since
// "Desk: Cockpit steps group what belongs together" an issue's run with its
// pushes, CI, holds and merge is one round step, a release and a pause one
// step each, and a done milestone's finish one step; an opened story shows
// its part lines, each opening its card. The composer and a message with its answer are cockpit-composer.spec.ts's.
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

// The stream oldest first: each issue's run, CI, review and merge make one
// round step.
const oldestFirst: StreamEvent[] = [
  ev('run.started', 80, 279, 'Run 1 started on #279'),
  ev('ci', 70, 279, 'Pipeline passed on #279', { state: 'success' }),
  ev('run.finished', 65, 279, 'Run 1 succeeded on #279', { result: 'Succeeded', runCount: 1 }),
  ev('merged', 60, 279, 'Merged !303 Refund API', {}),
  ev('run.started', 50, 280, 'Run 1 started on #280'),
  ev('ci', 40, 280, 'Pipeline passed on #280', { state: 'success' }),
  ev('review', 35, 280, 'Review round 1: clean', { round: 1, blocking: 0 }),
  ev('run.finished', 33, 280, 'Run 1 succeeded on #280', { result: 'Succeeded', runCount: 1 }),
  ev('merged', 30, 280, 'Merged !304 Partial captures', {}),
  ev('run.started', 20, 281, 'Run 2 started on #281'),
  ev('ci', 14, 281, 'Pipeline failed on #281', { state: 'failed' }),
  ev('run.finished', 10, 281, 'Run 2 needs input', { result: 'needsInput', runCount: 2 }),
]
// twoRounds: #281 ran twice, two round steps.
const twoRounds: StreamEvent[] = [
  ev('run.started', 20, 281, 'Run 1 started on #281'),
  ev('ci', 18, 281, 'Pipeline failed on #281', { state: 'failed' }),
  ev('run.started', 16, 281, 'Run 2 started on #281'),
  ev('ci', 14, 281, 'Pipeline failed on #281 again', { state: 'failed' }),
]
// milestoneEvent: an event of the milestone (no issue), or with project of
// the project alone (no milestone either).
const milestoneEvent = (kind: StreamKind, minutes: number, summary: string, data: StreamEvent['data'] = {}, project = false): StreamEvent => {
  const { issueIID: _i, task: _t, milestoneIID, ...e } = ev(kind, minutes, 0, summary, data)
  return project ? e : { ...e, milestoneIID }
}
// manySteps: 25 pilot actions of the milestone, each a step of its own,
// oldest first.
const manySteps: StreamEvent[] = Array.from({ length: 25 }, (_, i) => milestoneEvent('pilot.acted', 60 - i, `Pilot note ${i + 1} on %14`))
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

// storyEvents (R4 of "Desk: Cockpit steps group what belongs together"),
// oldest first: #919 ran twice (two rounds), release 6 shipped, and the
// milestone is done: Done on its tracking issue #900, the final release 7,
// the retrospective and the pilot's comment make the finish.
const tracking = 900
const storyEvents: StreamEvent[] = [
  ev('run.started', 100, 919, 'Run 1 started on #919'),
  ev('push', 98, 919, 'Pushed 1 commit to !919'),
  ev('ci', 95, 919, 'Pipeline failed on #919', { state: 'Failed', round: 1 }),
  ev('run.finished', 94, 919, 'Run 1 failed on #919', { result: 'Failed', runCount: 1 }),
  ev('hold.set', 92, 919, '#919 held: CI is red'),
  ev('run.started', 90, 919, 'Run 2 started on #919'),
  ev('run.finished', 88, 919, 'Run 2 succeeded on #919', { result: 'Succeeded', runCount: 2 }),
  ev('push', 87, 919, 'Pushed 2 commits to !919'),
  ev('ci', 85, 919, 'Pipeline failed on #919 again', { state: 'Failed', round: 1 }),
  ev('ci', 80, 919, 'Pipeline passed on #919', { state: 'Success', round: 2 }),
  ev('review', 78, 919, 'Review round 1: clean on #919', { round: 1, blocking: 0 }),
  ev('hold.set', 76, 919, '#919 held: waiting for release 6'),
  ev('hold.cleared', 74, 919, '#919 hold lifted'),
  ev('merged', 70, 919, 'Merged !919 Refund webhooks'),
  milestoneEvent('release.decided', 60, 'Release 6 after #919', { releaseID: 6, afterIssue: 919 }),
  milestoneEvent('release.started', 58, 'Release 6 started', { releaseID: 6 }),
  milestoneEvent('release.ended', 55, 'Released 2026.12.11', { ...releaseData, releaseID: 6, version: '2026.12.11' }),
  ev('autopilot', 30, tracking, 'Autopilot done', { phase: 'Done' }),
  milestoneEvent('release.decided', 28, 'Final release 7', { releaseID: 7, final: true }),
  milestoneEvent('release.ended', 25, 'Released 2026.12.12', { ...releaseData, releaseID: 7, version: '2026.12.12', final: true }),
  ev('retrospective', 20, tracking, 'Retrospective of %14'),
  { ...ev('note', 18, tracking, 'operator-ai commented on #900', { noteable: 'issue', body: '✅ Autopilot is done', bot: true }), actor: 'operator-ai' },
]
const ciPassed = storyEvents.find((e) => e.summary === 'Pipeline passed on #919')!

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
const rounds = (page: Page) => stream(page).locator('[data-cockpit-step][data-story="round"]')
const trigger = (page: Page, n: number) => rounds(page).nth(n).locator('[data-cockpit-step-toggle]')
const partBodies = (page: Page) => stream(page).locator('[data-cockpit-part-body]')
// toggle opens or closes a round from its trigger by keyboard (Enter), the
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
    await expect(steps(page)).toHaveCount(3)
    const pinnedBox = (await pinned(page).boundingBox())!
    const streamBox = (await stream(page).boundingBox())!
    expect(pinnedBox.y).toBeLessThan(streamBox.y)

    // One step per line, the newest on top: a round each of #281, #280
    // and #279, the merge inside its round; the actor (CI, as a round with
    // CI), the summary, the chip.
    await expect(steps(page).locator('[data-cockpit-step-toggle]')).toHaveText([
      /^CI\s*#281 · round 2: 1 CI round$/,
      /^CI\s*#280 · round 1: 1 CI round, review clean, merged$/,
      /^CI\s*#279 · round 1: 1 CI round, merged$/,
    ])
    await expect(steps(page).locator('[data-cockpit-chip]')).toHaveText(['#281', '#280', '#279'])
    // Every step has a state badge; a round one each for its run, CI and
    // review, in that order, then how it ended.
    await expect(rounds(page).nth(1).locator('[data-cockpit-step-state]')).toHaveText(['Succeeded', 'success', 'review clean', 'merged'])
    await expect(rounds(page).nth(0).locator('[data-cockpit-step-state]')).toHaveText(['needsInput', 'failed'])
    await expect(rounds(page).nth(2).locator('[data-cockpit-step-state]')).toHaveText(['Succeeded', 'success', 'merged'])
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

  test(`a round opens with Enter and Space on its trigger@${width}`, async ({ page, baseURL }) => {
    const { problems } = await open(page, baseURL, cockpitPath, width)
    await trigger(page, 0).focus()
    await page.keyboard.press('Enter')
    await expect(trigger(page, 0)).toHaveAttribute('aria-expanded', 'true')
    await expect(rounds(page).nth(0).getByText('Pipeline failed on #281')).toBeVisible()
    await expect(rounds(page).nth(0).getByText('Run 2 needs input')).toBeVisible()
    await page.keyboard.press('Space')
    await expect(trigger(page, 0)).toHaveAttribute('aria-expanded', 'false')
    await trigger(page, 2).focus()
    await page.keyboard.press('Space')
    await expect(trigger(page, 2)).toHaveAttribute('aria-expanded', 'true')
    await expect(rounds(page).nth(2).getByText('Pipeline passed on #279')).toBeVisible()
    expect(problems).toEqual([])
  })

  test(`two rounds of one issue open on their own@${width}`, async ({ page, baseURL }) => {
    const { problems } = await open(page, baseURL, cockpitPath, width, twoRounds)
    await expect(rounds(page)).toHaveCount(2)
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
    await expect(steps(page).first()).toContainText('Pilot note 25 on %14')
    const older = stream(page).getByRole('button', { name: 'Show older' })
    await older.click()
    await expect(steps(page)).toHaveCount(25)
    await expect(steps(page).last()).toContainText('Pilot note 1 on %14')
    await expect(older).toHaveCount(0)
    expect(problems).toEqual([])
  })

  test(`the issue chip filters the feed to #issue-<iid>, a link applies it, its × clears it@${width}`, async ({ page, baseURL }) => {
    // Without ?tab= the issue link opens the Cockpit and says so (D6).
    const { problems } = await open(page, baseURL, `${milestonePath}#issue-279`, width)
    await expect(page).toHaveURL(/\/milestones\/14\?tab=cockpit#issue-279$/)
    const filter = stream(page).locator('[data-cockpit-filter]')
    await expect(filter).toHaveText('#279')
    await expect(steps(page).locator('[data-cockpit-chip]')).toHaveText(['#279'])
    await filter.click()
    await expect(page).toHaveURL(/\/milestones\/14\?tab=cockpit$/)
    await expect(steps(page)).toHaveCount(3)
    await expect(filter).toHaveCount(0)
    // A click on a step's chip sets the filter and the hash.
    await steps(page).first().locator('[data-cockpit-chip]').click()
    await expect(page).toHaveURL(/\/milestones\/14\?tab=cockpit#issue-281$/)
    await expect(steps(page)).toHaveCount(1)
    await expect(filter).toHaveText('#281')
    // A link on the page (a hash change) does the same.
    await page.evaluate(() => (location.hash = '#issue-280'))
    await expect(steps(page)).toHaveCount(1)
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

    // A new #event- hash on the page is followed again: a CI event opens
    // its round and its part, and no other part.
    const ci = oldestFirst.find((e) => e.summary === 'Pipeline passed on #280')!
    await page.evaluate((id) => (location.hash = `#event-${id}`), ci.id)
    const ciCard = page.locator(`main #event-${ci.id}`)
    await expect(ciCard).toBeInViewport()
    await expect(ciCard).toBeFocused()
    const round = rounds(page).filter({ hasText: '#280 · round 1' })
    await expect(round.locator('[data-cockpit-step-toggle]')).toHaveAttribute('aria-expanded', 'true')
    await expect(round.locator('[data-cockpit-part]').filter({ has: page.locator(`#event-${ci.id}`) }).locator('[data-cockpit-part-toggle]')).toHaveAttribute('aria-expanded', 'true')
    await expect(round.locator('[data-cockpit-part-body]')).toHaveCount(1)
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

  test(`Expand all opens every round but no part, search narrows the stream@${width}`, async ({ page, baseURL }) => {
    const opened = await open(page, baseURL, cockpitPath, width)
    await expect(rounds(page)).toHaveCount(3)
    await stream(page).getByRole('switch', { name: 'Expand all' }).click()
    for (let i = 0; i < 3; i++) await expect(trigger(page, i)).toHaveAttribute('aria-expanded', 'true')
    await expect(stream(page).getByText('Review round 1: clean')).toBeVisible()
    await expect(stream(page).locator('[data-cockpit-part]')).toHaveCount(12)
    await expect(partBodies(page)).toHaveCount(0)

    const search = stream(page).getByRole('searchbox', { name: 'Search the Cockpit' })
    await search.fill('merged')
    await search.press('Enter')
    await expect(steps(page).locator('[data-cockpit-step-toggle]')).toHaveText([/^Agent\s*#280: merged$/, /^Agent\s*#279: merged$/])
    expect(opened.searches).toEqual(['merged'])
    await search.fill('')
    await search.press('Enter')
    await expect(rounds(page)).toHaveCount(3)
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
      await expect(rounds(page)).toHaveCount(3)
      expect(problems).toEqual([])
    })
  }

  // A running issue loads no transcript unasked (R7 of "Desk: the
  // Cockpit newest first by issue"): #282's running implementer is in the
  // Now & next sidebar (milestone-panel.spec.ts) and its steps.
  test(`a running issue loads no transcript in the Cockpit@${width}`, async ({ page, baseURL }) => {
    const opened = await open(page, baseURL, cockpitPath, width, oldestFirst, { transcript: true })
    await expect(rounds(page)).toHaveCount(3)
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

  // axe (WCAG 2.2 AA) on the whole Cockpit with a round and a part open, light and
  // dark. color-contrast is left out: it is the rule of R6 (#641) that no
  // requirement of this milestone covers, listed in known-a11y.ts for the
  // pinned cards and the event cards (stream-milestone-cockpit, once
  // stream-milestone-needs and -activity) the Cockpit reuses unchanged; every other
  // rule must pass, and no known-a11y entry is added.
  for (const colorScheme of ['light', 'dark'] as const) {
    test(`axe is green on the Cockpit in ${colorScheme}@${width}`, async ({ page, baseURL }) => {
      await page.emulateMedia({ colorScheme })
      const { problems } = await open(page, baseURL, cockpitPath, width, oldestFirst, { transcript: true })
      await expect(rounds(page)).toHaveCount(3)
      await expect(row(page, 281)).toBeVisible()
      await toggle(page, 0)
      await expect(rounds(page).nth(0).getByText('Pipeline failed on #281')).toBeVisible()
      const part = rounds(page).nth(0).locator('[data-cockpit-part-toggle]').first()
      await part.click()
      await expect(part).toHaveAttribute('aria-expanded', 'true')
      await expect(rounds(page).nth(0).locator('[data-cockpit-part-body]')).toBeVisible()
      // axe after the open animations: mid-way their targets overlap.
      await rounds(page)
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
  // #282's round, the pause, #281's round, release 4, #280's and #279's
  // rounds, release 3.
  await expect(steps(page)).toHaveCount(7)
  await expect(steps(page).filter({ has: page.locator('[data-cockpit-step-state]') })).toHaveCount(7)
  const r281 = rounds(page).filter({ hasText: '#281 · round 2' })
  await expect(r281.locator('[data-cockpit-step-toggle]')).toContainText('#281 · round 2: 1 CI round, held')
  await expect(r281.locator('[data-cockpit-step-state]')).toHaveText(['needsInput', 'failed', 'held'])
  const pause = stream(page).locator('[data-story="pause"]')
  await expect(pause.locator('[data-cockpit-step-toggle]')).toContainText('Paused: Autopilot paused · resumed')
  await expect(pause.locator('[data-cockpit-step-state]')).toHaveText('resumed')
  const release = stream(page).locator('[data-story="release"]').filter({ hasText: 'Release · decided' })
  await expect(release.locator('[data-cockpit-step-state]')).toHaveText('decided')
  expect(problems).toEqual([])
})

// R3 and R4 of "Desk: every Cockpit step shows its state": a thread of the
// bot's comments says Pilot and its newest comment, yours says You, another
// user's their @name; a lone finished run is a round of its own.
test('comment steps name Pilot, You or @name with the newest comment; a lone finished run is a round@1280', async ({ page, baseURL }) => {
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
  const run = rounds(page)
  await expect(run.locator('[data-cockpit-step-toggle]')).toHaveText(/^Agent\s*#282$/)
  await expect(run.locator('[data-cockpit-step-state]')).toHaveText('Succeeded')
  expect(problems).toEqual([])
})

// Story steps (R4 of "Desk: Cockpit steps group what belongs together") on
// storyEvents: the finish on top, release 6, then #919's rounds 2 and 1,
// with no hold, lift or merge step of their own.
const storyRound = (page: Page, n: number) => rounds(page).filter({ hasText: `#919 · round ${n}` })
for (const width of [375, 1280]) {
  test(`a round per run, a release and the finish are one step each@${width}`, async ({ page, baseURL }) => {
    const { problems } = await open(page, baseURL, cockpitPath, width, storyEvents)
    await expect(steps(page)).toHaveCount(4)
    expect(await steps(page).evaluateAll((els) => els.map((e) => e.getAttribute('data-story')))).toEqual(['finish', 'release', 'round', 'round'])
    await expect(steps(page).locator('[data-cockpit-step-toggle] .summary')).toHaveText([
      'Milestone done · released 2026.12.12 · retrospective · 1 comment',
      /^Release 2026\.12\.11 · /,
      '#919 · round 2: 1 push, 2 CI rounds, review clean, held, lifted, merged',
      '#919 · round 1: 1 push, 1 CI round, held',
    ])
    await expect(storyRound(page, 2).locator('[data-cockpit-step-state]')).toHaveText(['Succeeded', 'Passed', 'review clean', 'merged'])
    await expect(storyRound(page, 1).locator('[data-cockpit-step-state]')).toHaveText(['Failed', 'Failed', 'held'])
    // The finish keeps its tracking issue's chip.
    await expect(steps(page).locator('[data-cockpit-chip]')).toHaveText(['#900', '#919', '#919'])
    await expect(stream(page).locator('[data-step-type="event"]')).toHaveCount(0)

    // Opened, a round shows one line per part, oldest first: the actor,
    // the summary, the badge and the time; every part closed.
    await storyRound(page, 2).locator('[data-cockpit-step-toggle]').click()
    const parts = storyRound(page, 2).locator('[data-cockpit-part]')
    await expect(parts.locator('.summary')).toHaveText([
      'Run 2 started on #919',
      'Run 2 succeeded on #919',
      'Pushed 2 commits to !919',
      'Pipeline failed on #919 again',
      'Pipeline passed on #919',
      'Review round 1: clean on #919',
      '#919 held: waiting for release 6',
      '#919 hold lifted',
      'Merged !919 Refund webhooks',
    ])
    await expect(parts.locator('[data-cockpit-part-state]')).toHaveText(['running', 'Succeeded', 'pushed', 'Failed', 'Passed', 'review clean', 'held', 'lifted', 'merged'])
    await expect(parts.locator('[data-cockpit-part-toggle] time')).toHaveCount(9)
    for (const t of await parts.locator('[data-cockpit-part-toggle]').all()) await expect(t).toHaveAttribute('aria-expanded', 'false')
    await expect(partBodies(page)).toHaveCount(0)

    // A part opens to its card, and only that part.
    const ciPart = parts.filter({ hasText: 'Pipeline passed on #919' })
    await ciPart.locator('[data-cockpit-part-toggle]').click()
    await expect(ciPart.locator('[data-cockpit-part-toggle]')).toHaveAttribute('aria-expanded', 'true')
    await expect(ciPart.locator(`#event-${ciPassed.id}`)).toBeVisible()
    await expect(partBodies(page)).toHaveCount(1)
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBe(0)
    expect(await innerScrollers(page)).toEqual([])
    expect(problems).toEqual([])
  })
}

test('an #event- link to a CI event in a round opens that round and that part@1280', async ({ page, baseURL }) => {
  const { problems } = await open(page, baseURL, `${milestonePath}#event-${ciPassed.id}`, 1280, storyEvents)
  await expect(page).toHaveURL(new RegExp(`/milestones/14\\?tab=cockpit#event-${ciPassed.id}$`))
  const card = page.locator(`main #event-${ciPassed.id}`)
  await expect(card).toBeInViewport()
  await expect(card).toBeFocused()
  await expect(storyRound(page, 2).locator('[data-cockpit-step-toggle]')).toHaveAttribute('aria-expanded', 'true')
  await expect(storyRound(page, 2).locator('[data-cockpit-part]').filter({ has: page.locator(`#event-${ciPassed.id}`) }).locator('[data-cockpit-part-toggle]')).toHaveAttribute('aria-expanded', 'true')
  await expect(partBodies(page)).toHaveCount(1)
  await expect(storyRound(page, 1).locator('[data-cockpit-step-toggle]')).toHaveAttribute('aria-expanded', 'false')
  expect(problems).toEqual([])
})

test('Expand all opens the story steps, not their parts@1280', async ({ page, baseURL }) => {
  const { problems } = await open(page, baseURL, cockpitPath, 1280, storyEvents)
  await expect(steps(page)).toHaveCount(4)
  await stream(page).getByRole('switch', { name: 'Expand all' }).click()
  for (const t of await steps(page).locator('[data-cockpit-step-toggle]').all()) await expect(t).toHaveAttribute('aria-expanded', 'true')
  // The finish's 5 parts, release 6's 3, round 2's 9 and round 1's 5.
  await expect(stream(page).locator('[data-cockpit-part]')).toHaveCount(22)
  await expect(partBodies(page)).toHaveCount(0)
  expect(problems).toEqual([])
})
