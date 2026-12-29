// The shared parts of the Lessons page's checks (lessons.spec.ts,
// lessons-decide.spec.ts, lessons-results.spec.ts, lessons-runs.spec.ts): the
// fake API, opening the page, its views and the axe check.
import AxeBuilder from '@axe-core/playwright'
import { expect, type Page } from '@playwright/test'
import { fadedIn } from './desk'
import { answer, now } from './fixtures'
import { answerLessons, lessons } from './fixtures/lessons'
import { looseIssues } from './fixtures/loose'
import { inbox } from './fixtures/rail'
import { features } from './fixtures/session'
import { fakeEvents } from './loose'

interface Opts {
  width?: number
  view?: typeof lessons
  // The feature is off.
  off?: boolean
  // The queue takes issues from the caller; default on.
  take?: boolean
  // The status and body a POST is refused with.
  refuse?: { status: number; error: string; login?: string }
  // An accept or undo answers only once this resolves; an accept's claim shows
  // before.
  hold?: Promise<void>
}

// open shows path with the API from the fixtures. A decision changes the
// rows, and the Inbox lists the open ones like the server. all is what the
// server holds, for a change by someone else (then sync of loose.ts).
export async function open(page: Page, baseURL: string | undefined, path: string, opts: Opts = {}) {
  const origin = new URL(baseURL ?? '').origin
  const all = structuredClone(opts.view ?? lessons)
  const s = { all, problems: [] as string[], posts: [] as string[], bodies: [] as unknown[], reads: [] as string[] }
  const take = opts.take ?? true
  await page.setViewportSize({ width: opts.width ?? 1280, height: 900 })
  await page.clock.install({ time: now })
  await fakeEvents(page)
  page.on('pageerror', (err) => s.problems.push(err.message))
  await page.route((url) => url.protocol !== 'data:' && url.protocol !== 'blob:' && url.origin !== origin, (r) => r.abort('blockedbyclient'))
  await page.route('**/api/v1/**', async (r) => {
    const req = r.request()
    const url = new URL(req.url())
    const p = url.pathname.slice('/api/v1'.length)
    if (req.method() === 'POST') {
      s.posts.push(p)
      s.bodies.push(req.postDataJSON())
      if (opts.refuse) return r.fulfill({ status: opts.refuse.status, json: { error: opts.refuse.error, login: opts.refuse.login } })
      const m = /\/lessons\/(\d+)\/(accept|dismiss|undo)$/.exec(p)
      const row = all.rows.find((x) => x.id === Number(m?.[1]))
      if (!m || !row) return r.fulfill({ status: 201, json: { id: 1 } })
      const answered = { taken: take, notTaken: take ? undefined : "The project's loose issues queue is off." }
      if (m[2] === 'undo') {
        await opts.hold
        row.undo = { iid: 513, webURL: 'https://gitlab.example.com/team-a/shop/-/issues/513' }
        return r.fulfill({ status: 201, json: { issue: row.undo, ...answered } })
      }
      Object.assign(row, { decidedBy: 'jo', decidedAt: now.toISOString() })
      if (m[2] === 'dismiss') {
        Object.assign(row, { state: 'dismissed', reason: (req.postDataJSON() as { reason?: string }).reason })
        return r.fulfill({ status: 204 })
      }
      if (opts.hold) {
        row.state = 'accepted'
        await opts.hold
      }
      const issue = { iid: 512, webURL: 'https://gitlab.example.com/team-a/shop/-/issues/512' }
      Object.assign(row, { state: 'accepted', verdict: 'notLive', issue })
      return r.fulfill({ status: 201, json: { issue, ...answered } })
    }
    if (p === '/lessons') s.reads.push(url.search)
    const items = all.rows
      .filter((x) => x.state === 'open')
      .map((x) => ({ namespace: x.namespace, project: x.project, kind: 'lesson', lessonID: x.id, title: x.title, reason: '', at: x.createdAt, key: `lesson/${x.id}`, notify: '' }))
    const body =
      p === '/features'
        ? opts.off
          ? features
          : { features: [...features.features, { name: 'plans' }, { name: 'dependencies' }, { name: 'lessons' }] }
        : p === '/lessons'
          ? answerLessons(all, url.searchParams)
          : p === '/inbox'
            ? { ...inbox, items }
            : p.endsWith('/loose-issues')
              ? { ...looseIssues, take, ownerSubjects: p.includes('/shop/') ? ['jo'] : ['ada', 'bob'] }
              : answer(p, url.searchParams)
    if (body === undefined) {
      s.problems.push(`${req.method()} ${url.pathname}${url.search}`)
      return r.fulfill({ status: 404, json: { error: 'no fixture' } })
    }
    return r.fulfill({ status: 200, json: body })
  })
  await page.goto(path)
  return s
}

type View = 'To decide' | 'Results' | 'Runs'
// By attribute: getByRole finds nothing behind an open dialog.
const tabs = (page: Page) => page.locator('[data-lesson-view-switch] [role=tab]')
export const tab = (page: Page, name: View) => tabs(page).filter({ hasText: name })
// expectView: the switch and the page show this view, and only this one.
export async function expectView(page: Page, name: View) {
  await expect(tab(page, name)).toHaveAttribute('aria-selected', 'true')
  const views = { 'To decide': '[data-lesson-view="decide"]', Results: '[data-lesson-view="results"]', Runs: '[data-lesson-runs]' }
  for (const [view, at] of Object.entries(views)) await expect(page.locator(`main ${at}`)).toBeVisible({ visible: view === name })
}
// expectNumbers: the switch's labels.
export const expectNumbers = (page: Page, decide: string, results: string) => expect(tabs(page)).toHaveText([decide, results, 'Runs'])

// card is a lesson of the open view: a hidden view may still hold it.
export const card = (page: Page, id: number) => page.locator(`main [data-lesson="${id}"]:visible`)
export const toggle = (page: Page, id: number) => card(page, id).locator('[data-lesson-toggle]')
export const cards = (page: Page) => page.locator('main [data-lesson]:visible')
export const ids = (page: Page) => cards(page).evaluateAll((els) => els.map((e) => Number(e.getAttribute('data-lesson'))))

export async function pickProject(page: Page, name: string) {
  await page.locator('[data-lessons-project]').click()
  await page.getByRole('option', { name, exact: true }).click()
}

export async function axe(page: Page, scope = 'main') {
  await fadedIn(page)
  const { violations } = await new AxeBuilder({ page }).include(scope).withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze()
  expect(violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`)).toEqual([])
}

// expectFits: nothing scrolls sideways, and on a phone every control is a
// 44 px target.
export async function expectFits(page: Page, width: number) {
  const wide = await page.evaluate(() =>
    [document.documentElement, ...document.querySelectorAll('main, main *')]
      .filter((e) => (e === document.documentElement || /auto|scroll/.test(getComputedStyle(e).overflowX)) && e.scrollWidth > e.clientWidth)
      .map((e) => e.outerHTML.slice(0, 80)),
  )
  expect(wide).toEqual([])
  if (width >= 760) return
  const small = await page.locator('main button:visible').evaluateAll((els) => els.filter((e) => e.getBoundingClientRect().height < 44).map((e) => e.textContent))
  expect(small).toEqual([])
}
