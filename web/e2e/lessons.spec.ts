// The Lessons page (R5 and R7 of the milestone "Lessons"): Accept and Dismiss
// with their dialogs, the non-owner's view, the filter, Show older, the
// #lesson-<id> links, Run now, the figures, the phone width and axe in both
// colour schemes. Run with npm run e2e.
import AxeBuilder from '@axe-core/playwright'
import { expect, test, type Page } from '@playwright/test'
import { answer, now } from './fixtures'
import { answerLessons, change, hidden, lessons, long } from './fixtures/lessons'
import { looseIssues } from './fixtures/loose'
import { inbox } from './fixtures/rail'
import { features } from './fixtures/session'
import { journeyAt } from './journey'

interface Opts {
  width?: number
  view?: typeof lessons
  // The feature is off.
  off?: boolean
  // The queue takes issues from the caller; default on.
  take?: boolean
  // The status and body a POST is refused with.
  refuse?: { status: number; error: string; login?: string }
  // An accept answers only once this resolves; its claim shows before.
  hold?: Promise<void>
}

// open shows path with the API from the fixtures. A decision changes the
// rows, and the Inbox lists the open ones like the server.
async function open(page: Page, baseURL: string | undefined, path: string, opts: Opts = {}) {
  const origin = new URL(baseURL ?? '').origin
  const s = { problems: [] as string[], posts: [] as string[], bodies: [] as unknown[], reads: [] as string[] }
  const all = structuredClone(opts.view ?? lessons)
  const take = opts.take ?? true
  await page.setViewportSize({ width: opts.width ?? 1280, height: 900 })
  await page.clock.install({ time: now })
  page.on('pageerror', (err) => s.problems.push(err.message))
  await page.route((url) => url.protocol !== 'data:' && url.protocol !== 'blob:' && url.origin !== origin, (r) => r.abort('blockedbyclient'))
  await page.route('**/api/v1/**', async (r) => {
    const req = r.request()
    const url = new URL(req.url())
    const p = url.pathname.slice('/api/v1'.length)
    if (p === '/events') return r.fulfill({ status: 200, contentType: 'text/event-stream', body: 'retry: 3600000\n\n' })
    if (req.method() === 'POST') {
      s.posts.push(p)
      s.bodies.push(req.postDataJSON())
      if (opts.refuse) return r.fulfill({ status: opts.refuse.status, json: { error: opts.refuse.error, login: opts.refuse.login } })
      const m = /\/lessons\/(\d+)\/(accept|dismiss)$/.exec(p)
      const row = all.rows.find((x) => x.id === Number(m?.[1]))
      if (!m || !row) return r.fulfill({ status: 201, json: { id: 1 } })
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
      Object.assign(row, { state: 'accepted', issue, baseline: { value: 2, issues: 10, milestones: 3 }, after: { state: 'waiting', issues: 0, milestones: 0 } })
      return r.fulfill({ status: 201, json: { issue, taken: take, notTaken: take ? undefined : "The project's loose issues queue is off." } })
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

const card = (page: Page, id: number) => page.locator(`main [data-lesson="${id}"]`)
const ids = (page: Page) => page.locator('main [data-lesson]').evaluateAll((els) => els.map((e) => Number(e.getAttribute('data-lesson'))))

test('an owner accepts one proposal and dismisses another; both leave the Inbox@1280', journeyAt(1280), async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/lessons')
  await expect(page.getByRole('heading', { name: 'Lessons', level: 1 })).toBeVisible()
  await expect(page.locator('main')).toContainText('3 open')
  const inboxLink = page.getByRole('link', { name: /^Inbox/ }).first()
  await expect(inboxLink).toContainText('3')

  await card(page, 103).locator('[data-lesson-accept]').click()
  const dialog = page.getByRole('dialog')
  await expect(dialog).toContainText('This opens an issue in shop,')
  await expect(dialog).toContainText('there is no second approval')
  expect(s.posts, 'nothing is sent before the confirmation').toEqual([])
  await dialog.locator('[data-lesson-accept-confirm]').click()
  await expect(page.getByText('Accepted: issue #512 is open', { exact: true })).toBeVisible()
  await expect(page.getByRole('link', { name: 'Open #512' })).toHaveAttribute('href', 'https://gitlab.example.com/team-a/shop/-/issues/512')
  await expect(card(page, 103)).toHaveAttribute('data-lesson-state', 'accepted')
  await expect(card(page, 103).getByRole('link', { name: '#512' })).toBeVisible()
  await expect(card(page, 103).locator('[data-lesson-accept]')).toHaveCount(0)

  await card(page, 102).locator('[data-lesson-dismiss]').click()
  await dialog.getByLabel('Reason (optional)').fill('We do this already.')
  await dialog.locator('[data-lesson-dismiss-confirm]').click()
  await expect(card(page, 102)).toHaveAttribute('data-lesson-state', 'dismissed')
  await expect(card(page, 102).locator('[data-lesson-reason]')).toHaveText('Reason: We do this already.')
  expect(s.posts).toEqual(['/projects/team-a/shop/lessons/103/accept', '/projects/team-a/shop/lessons/102/dismiss'])
  expect(s.bodies).toEqual([{}, { reason: 'We do this already.' }])

  // The rail's count follows without a live event; the Inbox has the last one.
  await expect(inboxLink).toContainText('1')
  await inboxLink.click()
  await expect(page.locator('main [data-inbox-kind="lesson"]')).toHaveCount(1)
  expect(s.problems).toEqual([])
})

test('an Inbox entry opens the page at its proposal@1280', async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/inbox')
  await page.getByRole('link', { name: /Pin the lint version/ }).click()
  await expect(page).toHaveURL(/\/lessons#lesson-101$/)
  await expect(card(page, 101)).toBeInViewport()
  await expect(card(page, 101)).toBeFocused()
  expect(s.problems).toEqual([])
})

test('the rail item, the order, the plain text and the evidence links@1280', async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/lessons')
  await expect(card(page, 103)).toBeVisible()
  const rail = await page.locator('[data-rail-dependencies], [data-rail-lessons]').evaluateAll((els) => els.map((e) => e.hasAttribute('data-rail-lessons')))
  expect(rail.slice(0, 2)).toEqual([false, true])
  await expect(page.locator('[data-rail-lessons]').first()).toHaveAttribute('aria-current', 'page')
  expect((await ids(page)).slice(0, 7)).toEqual([103, 102, 101, 63, 62, 61, 60])

  const pre = card(page, 103).locator('[data-lesson-change]')
  expect(await pre.textContent()).toBe(change)
  await expect(pre.locator('img, strong, h2')).toHaveCount(0)
  expect(await pre.evaluate((e) => e.scrollWidth - e.clientWidth), 'the long line wraps').toBe(0)
  await expect(card(page, 103).locator('[data-lesson-metric]')).toHaveText('Should improve Blocking review findings per issue')
  await expect(card(page, 101).locator('[data-lesson-metric]')).toHaveCount(0)
  await expect(card(page, 103).getByRole('link', { name: '%13' })).toHaveAttribute('href', 'https://gitlab.example.com/team-a/shop/-/milestones/13')
  await expect(card(page, 103).getByRole('link', { name: '#281' })).toHaveAttribute('href', 'https://gitlab.example.com/team-a/shop/-/issues/281')
  expect(s.problems).toEqual([])
})

test("another project's proposals have no buttons but name who may act@1280", async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/lessons')
  await expect(card(page, 101).locator('[data-lesson-who]')).toHaveText("Only the project's owners may accept or dismiss: ada, bob.")
  await expect(card(page, 101).getByRole('button')).toHaveCount(0)
  await expect(card(page, 103).getByRole('button')).toHaveCount(2)
  expect(s.problems).toEqual([])
})

test('the filter survives a reload, and Show older pages within it@1280', async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/lessons')
  await page.locator('[data-lessons-project]').click()
  await page.getByRole('option', { name: 'shop', exact: true }).click()
  await expect(page).toHaveURL(/\?project=team-a(%2F|\/)shop$/)
  await expect(card(page, 101)).toHaveCount(0)
  await page.reload()
  // The reads before may still be of all projects.
  const before = s.reads.length
  await expect(page.locator('[data-lessons-project]')).toContainText('shop')
  await expect(page.locator('main [data-lesson]')).toHaveCount(22)
  await expect(card(page, 101)).toHaveCount(0)

  const older = page.locator('main [data-list-older]')
  await older.click()
  await expect(page.locator('main [data-lesson]')).toHaveCount(42)
  await older.click()
  await expect(page.locator('main [data-lesson]')).toHaveCount(47)
  await expect(older).toHaveCount(0)
  const shown = await ids(page)
  expect(shown).toEqual([...new Set(shown)].sort((a, b) => b - a))
  expect(s.reads.slice(before).every((q) => q.includes('project=team-a%2Fshop'))).toBe(true)
  expect(s.problems).toEqual([])
})

test('a link finds a proposal on a later page, or says it is not there@1280', async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/lessons?project=team-a%2Fshop#lesson-15')
  await expect(card(page, 15)).toBeInViewport()
  await expect(page.locator('[data-lesson-missing]')).toHaveCount(0)
  await page.goto('/lessons#lesson-9999')
  await expect(page.locator('[data-lesson-missing]')).toHaveText('The linked proposal is not in this list.')
  expect(s.problems).toEqual([])
})

test('the figures: waiting, too early and measured@1280', async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/lessons')
  await expect(card(page, 63).locator('[data-lesson-before]')).toHaveText('Before: 1.83 over 12 issues, in the 30 days before')
  await expect(card(page, 63).locator('[data-lesson-after]')).toHaveText('After: waiting for the merge')
  await expect(card(page, 62).locator('[data-lesson-after]')).toHaveText('After: too early, 3 issues merged since')
  await expect(card(page, 61).locator('[data-lesson-after]')).toHaveText('After: 0.5 over 8 issues, since the merge')
  await expect(card(page, 60).locator('[data-lesson-after]')).toHaveCount(0)
  expect(s.problems).toEqual([])
})

test('Run now: disabled with its reason, else sent for the picked project@1280', async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/lessons')
  const button = page.locator('[data-lessons-run]')
  await expect(button).toBeDisabled()
  await expect(page.locator(`main [data-lesson-run="${long}"]`)).toContainText('not enough evidence')
  await expect(page.locator('main [data-lesson-run="shop"]')).toContainText('Next run in 4 days')

  await page.goto(`/lessons?project=team-a%2F${long}`)
  await expect(card(page, 101)).toBeVisible()
  await expect(button).toBeDisabled()
  await page.locator('[data-lessons-run-wrap]').hover()
  await expect(page.getByRole('tooltip')).toContainText("Only the project's owners may run lessons now: ada, bob.")

  await page.goto('/lessons?project=team-a%2Fshop')
  await button.click()
  await expect(page.getByText('Run requested', { exact: true })).toBeVisible()
  expect(s.posts).toEqual(['/projects/team-a/shop/lessons/run'])
  expect(s.problems).toEqual([])
})

test('Accept with the queue off, and for the operator@1280', async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/lessons', { take: false })
  const dialog = page.getByRole('dialog')
  await card(page, 102).locator('[data-lesson-accept]').click()
  await expect(dialog).toContainText("the operator's own project, not in shop")
  await dialog.getByRole('button', { name: 'Cancel' }).click()
  await expect(dialog).toHaveCount(0)
  await card(page, 103).locator('[data-lesson-accept]').click()
  await expect(dialog).toContainText('The merge then waits for a person.')
  await dialog.locator('[data-lesson-accept-confirm]').click()
  await expect(page.getByText("The project's loose issues queue is off.", { exact: true })).toBeVisible()
  expect(s.posts).toEqual(['/projects/team-a/shop/lessons/103/accept'])
  expect(s.problems).toEqual([])
})

test('a refused Accept shows the reason of the server@1280', async ({ page, baseURL }) => {
  await open(page, baseURL, '/lessons', { refuse: { status: 409, error: 'the proposal is already decided' } })
  await card(page, 103).locator('[data-lesson-accept]').click()
  await page.locator('[data-lesson-accept-confirm]').click()
  await expect(page.getByText('the proposal is already decided', { exact: true })).toBeVisible()
  await expect(page.getByRole('dialog')).toHaveCount(0)
})

test('Accept without a GitLab connection offers to connect@1280', async ({ page, baseURL }) => {
  await open(page, baseURL, '/lessons', { refuse: { status: 409, error: 'connect your GitLab account first', login: '/oauth2/gitlab/login' } })
  await card(page, 103).locator('[data-lesson-accept]').click()
  await page.locator('[data-lesson-accept-confirm]').click()
  await expect(page.getByRole('link', { name: 'Connect GitLab' })).toHaveAttribute('href', '/oauth2/gitlab/login?return=%2Flessons%23lesson-103')
})

test('a reload during Accept keeps the dialog until the answer@1280', async ({ page, baseURL }) => {
  let answered = () => {}
  const hold = new Promise<void>((resolve) => (answered = resolve))
  const s = await open(page, baseURL, '/lessons', { hold })
  await card(page, 103).locator('[data-lesson-accept]').click()
  await page.locator('[data-lesson-accept-confirm]').click()
  await expect.poll(() => s.posts.length).toBe(1)
  // Show older reads the list again, as a live event does: it has the claim,
  // accepted without its issue. The page behind the dialog takes no click.
  await page.locator('main [data-list-older]').dispatchEvent('click')
  await expect(card(page, 103)).toHaveAttribute('data-lesson-state', 'accepted')
  await expect(page.getByRole('dialog')).toBeVisible()
  answered()
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await expect(card(page, 103)).toContainText('#512')
  expect(s.problems).toEqual([])
})

test('hidden characters of a proposal are written out with a warning@1280', async ({ page, baseURL }) => {
  const rows = lessons.rows.map((r) => (r.id === 103 ? { ...r, change: hidden } : r))
  const s = await open(page, baseURL, '/lessons', { view: { ...lessons, rows } })
  await expect(card(page, 103).locator('[data-lesson-change]')).toHaveText('Add a test.\\u{202E}\\u{E0041}')
  await expect(card(page, 103).locator('[data-lesson-hidden]')).toContainText('normally invisible')
  await expect(card(page, 102).locator('[data-lesson-hidden]')).toHaveCount(0)
  expect(s.problems).toEqual([])
})

test('without proposals the page says when the first ones come@1280', async ({ page, baseURL }) => {
  const s = await open(page, baseURL, '/lessons', { view: { ...lessons, rows: [] } })
  await expect(page.locator('main [data-lessons-empty]')).toContainText('The first run comes within a day')
  expect(s.problems).toEqual([])
})

test('without the feature the page is not found@1280', async ({ page, baseURL }) => {
  await open(page, baseURL, '/lessons', { off: true })
  await expect(page.getByRole('heading', { name: 'Not found' })).toBeVisible()
})

for (const width of [375, 1280]) {
  for (const colorScheme of ['light', 'dark'] as const) {
    test(`the page and its dialogs fit and axe is green in ${colorScheme}@${width}`, async ({ page, baseURL }) => {
      // Before the page loads: a colour on its way to the other scheme is no finding.
      await page.emulateMedia({ colorScheme })
      const s = await open(page, baseURL, '/lessons', { width })
      await expect(card(page, 101).locator('[data-lesson-who]')).toContainText('ada')
      const axe = async (scope: string) => {
        const { violations } = await new AxeBuilder({ page }).include(scope).withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze()
        expect(violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`)).toEqual([])
      }
      const overflow = await page.evaluate(() => {
        const doc = document.scrollingElement ?? document.documentElement
        return doc.scrollWidth - doc.clientWidth
      })
      expect(overflow).toBe(0)
      await axe('main')
      await page.screenshot({ path: `e2e-results/lessons-${colorScheme}-${width}.png` })
      for (const action of ['accept', 'dismiss']) {
        await card(page, 103).locator(`[data-lesson-${action}]`).click()
        await expect(page.locator(`[data-lesson-${action}-confirm]`)).toBeEnabled()
        // The dialog fades in; a colour half way is no finding.
        await page.getByRole('dialog').evaluate((e) => Promise.allSettled(e.getAnimations({ subtree: true }).map((a) => a.finished)).then(() => undefined))
        await axe('[role="dialog"]')
        if (action === 'accept') await page.screenshot({ path: `e2e-results/lessons-accept-${colorScheme}-${width}.png` })
        await page.getByRole('button', { name: 'Cancel' }).click()
        await expect(page.getByRole('dialog')).toHaveCount(0)
      }
      expect(s.problems).toEqual([])
    })
  }
}
