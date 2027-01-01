// The live map's panel (docs/specs/desk-live-map.spec.md, "A. Act on the
// map"): what needs you is answered there, and its text box reaches who works
// on the card. Nothing leaves the machine: every request is answered here or
// by the fixtures, and the posts are recorded.
import { expect, test, type Locator, type Page, type Route as Request } from '@playwright/test'
import type { GitLabStatusView, InboxItem, MapCard, MapSnapshot, MilestoneView, TaskResponse } from '../src/generated/views'
import { a11yViolations, fadedIn, innerScrollers, toneOf, widths } from './desk'
import { ago } from './fixtures/clock'
import { agentCard, besideCard, busyMap, map, mapBeside } from './fixtures/map'
import { loosePilot } from './fixtures/loose'
import { createdPlan } from './fixtures/plans'
import { inbox } from './fixtures/rail'
import { paymentsMilestone } from './fixtures/stream'
import { gitlabStatus, refundsResponse, refundsThread } from './fixtures/task'
import { journeyAt } from './journey'
import { at, bring, card, change, covers, live, open, still } from './live-map'

const m14 = 'team-a/shop/m14'
const id = (iid: number) => `${m14}/i${iid}`
const desktop = { width: 1280, height: 800 }
const panel = (page: Page) => page.locator('[data-map-panel]')
const box = (page: Page) => panel(page).locator('[data-map-box] textarea')
const send = (page: Page) => panel(page).locator('[data-map-box]').getByRole('button', { name: 'Send' })
const to = (page: Page) => panel(page).locator('[data-map-to]')
const answer = (page: Page) => panel(page).locator('[data-prompt] textarea')
const instead = (page: Page) => panel(page).locator('[data-map-write]')
const shows = (page: Page, cardID: string) => expect(panel(page)).toHaveAttribute('data-map-panel-card', cardID)
const press = (page: Page, key: string) => page.keyboard.press(key)

// The agent on #282 has a task of its own here. #281 asks a question.
const task282 = 'shop-282-implement'
const agent: MapCard = { ...agentCard, agentInfo: { ...agentCard.agentInfo!, task: task282 } }
const question: InboxItem = { ...inbox.items[0]!, reason: 'needsInput' }
const item = (over: Partial<InboxItem>): InboxItem => ({ key: `k-${over.kind}-${over.issueIID ?? over.proposalID ?? 0}`, namespace: 'team-a', project: 'shop', milestoneIID: 14, title: 'Payment providers', kind: 'prompt', ...over }) as InboxItem
const queue: MapCard = { ...map.cards[1]!, id: 'team-a/shop/queue', kind: 'queue', milestoneIID: 0, iid: 0, title: 'Loose issues', milestoneInfo: undefined, needs: [item({ kind: 'problem', queue: true, issueIID: 421, milestoneIID: 0 })] }

function snapshot(needs: Record<string, InboxItem[]> = { [id(281)]: [question] }, more: MapCard[] = [], base = map): MapSnapshot {
  const cards = base.cards.map((c) => {
    if (c.id === agent.id) return agent
    const own = { ...c, needs: needs[c.id] }
    return c.iid === 282 && own.issueInfo ? { ...own, issueInfo: { ...own.issueInfo, task: task282 } } : own
  })
  return { ...base, cards: [...cards, ...more] }
}

type Answers = Record<string, unknown>
interface Server {
  posts: { path: string; body: unknown }[]
  // on answers a post; without it each one goes through.
  on: ((path: string, r: Request) => Promise<void> | void) | null
  gets: Answers
}
const shop = '/projects/team-a/shop'
const milestoneAs = (permissions: MilestoneView['permissions'], over: Partial<MilestoneView> = {}): Answers => ({ [`${shop}/milestones/14`]: { ...paymentsMilestone, permissions, ...over } })
const taskOf282: TaskResponse = { ...refundsResponse, prompts: [] }

function server(gets: Answers = {}): Server {
  return {
    posts: [],
    on: null,
    gets: {
      [`${shop}/tasks/${task282}`]: taskOf282,
      [`${shop}/tasks/${task282}/thread`]: { parts: [{ target: 'issue', iid: 282, webURL: 'https://gitlab.example.com/team-a/shop/-/issues/282', notes: [] }] },
      [`${shop}/tasks/shop-loose-pilot/chat`]: { messages: [] },
      [`${shop}/tasks/shop-loose/chat`]: { messages: [] },
      ...gets,
    },
  }
}
const serve = (s: Server) => async (page: Page) => {
  await page.route('**/api/v1/**', async (r) => {
    const path = new URL(r.request().url()).pathname.slice('/api/v1'.length)
    if (r.request().method() === 'GET') return path in s.gets ? r.fulfill({ status: 200, json: s.gets[path] }) : r.fallback()
    if (path.endsWith('/warm')) return r.fallback()
    s.posts.push({ path, body: path.endsWith('/uploads') ? null : r.request().postDataJSON() })
    if (s.on) return s.on(path, r)
    return r.fulfill({ status: 201, json: { id: 9000 + s.posts.length, createdAt: ago(0) } })
  })
}
const start = (page: Page, baseURL: string | undefined, path: string, size: { width: number; height: number }, s: Server, snap = snapshot()) => open(page, baseURL, path, size, snap, serve(s))
const bodies = (s: Server) => s.posts.map((p) => (p.body as { body: string }).body)

for (const size of widths) {
  test(`a question is answered from "needs you", once@${size.width}`, journeyAt(size.width), async ({ page, baseURL }) => {
    const s = server()
    const problems = await start(page, baseURL, '/map', size, s)
    await page.getByRole('button', { name: '1 needs you' }).click()
    await shows(page, id(281))
    await expect.poll(() => at(page)).toBe(id(281))
    const answer = panel(page).getByRole('button', { name: 'Split across captures' })
    await answer.dblclick()
    await expect(panel(page)).toContainText(/✓ Split across captures\s*·\s*sending…/)
    expect(s.posts).toHaveLength(1)
    expect(s.posts[0]!.path).toBe(`${shop}/tasks/shop-281-implement/chat`)
    expect(JSON.parse(bodies(s)[0]!)).toMatchObject({ cmd: 'answer', prompt: 'p-281-1', option: 'split' })
    // The operator took it: the panel says so and stays where it is.
    await change(page, { cards: [{ ...map.cards.find((c) => c.id === id(281))!, needs: undefined }] })
    await expect(panel(page)).toContainText('Nothing needs you here any more')
    await shows(page, id(281))
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  test(`a proposal is accepted once@${size.width}`, async ({ page, baseURL }) => {
    const s = server()
    await start(page, baseURL, `/map?at=${m14}`, size, s, snapshot({ [m14]: [item({ kind: 'proposal', proposalID: 7 })] }))
    await page.getByRole('button', { name: '1 needs you' }).click()
    await panel(page).getByRole('button', { name: 'Accept' }).dblclick()
    await expect.poll(() => s.posts.length).toBe(1)
    await page.waitForTimeout(200)
    expect(s.posts).toHaveLength(1)
    expect(JSON.parse(bodies(s)[0]!)).toMatchObject({ proposal: 7 })
  })

  test(`a hold is lifted once, and a refusal brings the button back@${size.width}`, async ({ page, baseURL }) => {
    const s = server()
    s.on = (_path, r) => r.fulfill({ status: 403, json: { error: 'only owners may resume' } })
    await start(page, baseURL, `/map?at=${id(284)}`, size, s, snapshot({ [id(284)]: [item({ kind: 'problem', issueIID: 284, hold: true })] }))
    await page.getByRole('button', { name: '1 needs you' }).click()
    const resume = panel(page).getByRole('button', { name: /^Resume/ }).first()
    await resume.dblclick()
    await expect(panel(page).getByRole('alert')).toBeVisible()
    expect(s.posts).toHaveLength(1)
    s.on = null
    await resume.dblclick()
    await expect.poll(() => s.posts.length).toBe(2)
    await page.waitForTimeout(200)
    expect(s.posts).toHaveLength(2)
    expect(JSON.parse(bodies(s)[1]!)).toMatchObject({ cmd: 'resume' })
    await expect(resume).toBeDisabled()
  })

  test(`an issue without an agent writes to its pilot, about the issue@${size.width}`, async ({ page, baseURL }) => {
    const s = server()
    await start(page, baseURL, `/map?at=${id(283)}`, size, s)
    await page.getByRole('button', { name: 'Talk', exact: true }).click()
    await expect(to(page)).toContainText('Pilot of %14')
    await expect(to(page)).toContainText('About #283')
    await expect(box(page)).toBeFocused()
    await box(page).fill('Do it after #284')
    await send(page).dblclick()
    await expect(panel(page).getByText('#283: Do it after #284')).toBeVisible()
    expect(bodies(s)).toEqual(['#283: Do it after #284'])
    expect(s.posts[0]!.path).toBe(`${shop}/tasks/shop-m14-pilot/chat`)
    await expect(box(page)).toHaveValue('')
  })

  test(`a running agent gets a comment on its issue@${size.width}`, async ({ page, baseURL }) => {
    const s = server()
    await start(page, baseURL, `/map?at=${id(282)}`, size, s)
    await page.getByRole('button', { name: 'Talk', exact: true }).click()
    await expect(panel(page).locator('[data-map-line]')).toHaveText('Posts a comment on #282 in your name.')
    await box(page).fill('Use the retry helper')
    await send(page).click()
    await expect(box(page)).toHaveValue('')
    expect(s.posts).toEqual([{ path: `${shop}/tasks/${task282}/notes`, body: { target: 'issue', body: 'Use the retry helper' } }])
  })

  test(`a text outlives zooming, the map, its card and a reload@${size.width}`, async ({ page, baseURL }) => {
    await start(page, baseURL, `/map?at=${id(283)}`, size, server())
    await press(page, 't')
    await box(page).fill('Half a thought')
    await change(page, { cards: [{ ...map.cards.find((c) => c.id === id(284))!, title: 'Another title' }] })
    if (size.width >= 1180) {
      // Zooming out leaves the panel on its card and offers the new one.
      await page.locator('[data-map-canvas]').hover({ position: { x: 300, y: 400 } })
      for (let i = 0; i < 6; i++) await page.mouse.wheel(0, 400)
      await expect.poll(() => at(page)).not.toBe(id(283))
      await shows(page, id(283))
    }
    await expect(box(page)).toHaveValue('Half a thought')
    await change(page, { gone: [id(283)] })
    await expect(panel(page)).toContainText('This card has left the map. Your text stays here.')
    await expect(box(page)).toHaveValue('Half a thought')
    await press(page, 'Escape')
    await expect(panel(page)).toHaveCount(0)
    await page.goto(`/map?at=${id(283)}`)
    await expect(card(page, id(283))).toBeVisible()
    await press(page, 't')
    await expect(box(page)).toHaveValue('Half a thought')
  })

  test(`an agent that ends while one types: the text stays, Send waits for another reader@${size.width}`, async ({ page, baseURL }) => {
    const s = server()
    await start(page, baseURL, `/map?at=${id(282)}`, size, s)
    await press(page, 't')
    await box(page).fill('Use the retry helper')
    await change(page, { gone: [agent.id] })
    await expect(panel(page).locator('[data-map-ended]')).toContainText('The run on #282 has ended')
    await expect(box(page)).toHaveValue('Use the retry helper')
    await expect(send(page)).toBeDisabled()
    await box(page).press('Control+Enter')
    await to(page).getByRole('combobox').click()
    await page.getByRole('option', { name: 'Pilot of %14' }).click()
    await expect(box(page)).toHaveValue('Use the retry helper')
    await send(page).click()
    await expect(box(page)).toHaveValue('')
    expect(bodies(s)).toEqual(['#282: Use the retry helper'])
  })

  test(`a text stays when the issue it is about is merged@${size.width}`, async ({ page, baseURL }) => {
    await start(page, baseURL, `/map?at=${id(282)}`, size, server())
    await expect(card(page, id(282)).locator('[data-form="work"]')).toBeVisible()
    await press(page, 't')
    await box(page).fill('Use the retry helper')
    // The run ends and its large card becomes a line of the milestone.
    const merged: MapCard = { ...map.cards.find((c) => c.id === id(282))!, state: 'done', issueInfo: { state: 'merged', mergeRequestIID: 92, mergedAt: ago(0), task: task282 } }
    await change(page, { cards: [merged], gone: [agent.id], goneLinks: [{ from: agent.id, to: id(282), kind: 'on' }] })
    await expect(panel(page).locator('[data-map-ended]')).toContainText('The run on #282 has ended')
    await shows(page, id(282))
    await expect(box(page)).toHaveValue('Use the retry helper')
    await press(page, 'Escape')
    await expect(panel(page)).toHaveCount(0)
    await press(page, 't')
    await expect(box(page)).toHaveValue('Use the retry helper')
    await expect(send(page)).toBeDisabled()
  })

  test(`an address of an agent, a merge request or a pipeline has the readers of its issue and its agent@${size.width}`, async ({ page, baseURL }) => {
    const merge: MapCard = { ...map.cards.find((c) => c.kind === 'mergeRequest')!, id: `${id(282)}/mr92`, iid: 92, title: 'Show every payment in one list' }
    const pipeline: MapCard = { ...map.cards.find((c) => c.kind === 'pipeline')!, id: `${merge.id}/p7002`, iid: 7002 }
    const snap = snapshot({}, [merge, pipeline])
    const links: MapSnapshot['links'] = [...snap.links, { from: merge.id, to: id(282), kind: 'belongs' }, { from: pipeline.id, to: merge.id, kind: 'on' }]
    await start(page, baseURL, '/map', size, server(), { ...snap, links })
    for (const from of [agent.id, merge.id, pipeline.id]) {
      await page.goto(`/map?at=${from}`)
      await expect.poll(() => at(page), from).toBe(id(282))
      await still(page, id(282))
      await press(page, 't')
      await shows(page, id(282))
      await to(page).getByRole('combobox').click()
      await expect(page.getByRole('option'), from).toHaveText(['Agent of #282', 'Pilot of %14'])
    }
  })

  test(`GitLab not connected: Connect comes back to the card with the text@${size.width}`, async ({ page, baseURL }) => {
    const s = server({ '/gitlab': { enabled: true, connected: false, login: '/gitlab/login' } satisfies GitLabStatusView })
    await start(page, baseURL, `/map?at=${id(282)}`, size, s)
    await press(page, 't')
    await box(page).fill('Use the retry helper')
    await expect(send(page)).toHaveCount(0)
    const link = panel(page).getByRole('link', { name: 'Connect GitLab' })
    const back = new URL((await link.getAttribute('href'))!, 'http://x').searchParams.get('return')!
    expect(new URL(back, 'http://x').searchParams.get('at')).toBe(id(282))
    // GitLab refused, then it worked.
    await page.goto(`${back}&gitlab_error=refused`)
    await expect(panel(page)).toContainText('Connecting GitLab did not work: GitLab refused it. Try again.')
    await expect(box(page)).toHaveValue('Use the retry helper')
    await expect.poll(() => page.url()).not.toMatch(/gitlab_error|talk/)
    s.gets['/gitlab'] = gitlabStatus
    await page.goto(back)
    await shows(page, id(282))
    await expect(box(page)).toHaveValue('Use the retry helper')
    await expect(send(page)).toBeEnabled()
    expect(s.posts).toEqual([])
  })

  test(`by keyboard from the list: Talk, answer, Escape back to the row@${size.width}`, async ({ page, baseURL }) => {
    const s = server()
    await start(page, baseURL, '/map?view=list', size, s)
    const talk = page.locator(`[data-map-row="${id(281)}"] > div [data-map-row-talk]`)
    await talk.focus()
    await press(page, 'Enter')
    await shows(page, id(281))
    await expect(panel(page).locator('header h2')).toBeFocused()
    const answer = panel(page).getByRole('button', { name: 'Refuse above one capture' })
    for (let i = 0; i < 12 && !(await answer.evaluate((b) => b === document.activeElement)); i++) await press(page, 'Tab')
    await press(page, 'Enter')
    await expect(panel(page)).toContainText(/✓ Refuse above one capture\s*·\s*sending…/)
    expect(s.posts).toHaveLength(1)
    await press(page, 'Escape')
    await expect(panel(page)).toHaveCount(0)
    await expect(talk).toBeFocused()
    await expect(page).toHaveURL(/view=list/)
  })

  // Dark, the text of a primary button has too little contrast on every page
  // (color-contrast in known-a11y.ts).
  for (const scheme of ['light', 'dark'] as const) {
    test(`the panel is accessible, ${scheme}, and nothing scrolls sideways@${size.width}`, async ({ page, baseURL }) => {
      await page.emulateMedia({ colorScheme: scheme })
      // A context too long for its place, on any font: it gets Show more.
      const prompts = refundsResponse.prompts!.map((p) => ({ ...p, context: `${p.context}\n\n${'A capture is one part of a payment. '.repeat(20)}` }))
      await start(page, baseURL, `/map?at=${id(281)}`, size, server({ [`${shop}/tasks/shop-281-implement`]: { ...refundsResponse, prompts } }))
      const violations = async () => {
        // An open sheet hides what flows over a body without a height, and axe
        // then takes the sheet for hidden too and checks no contrast.
        await page.evaluate(() => document.body.style.setProperty('overflow', 'visible', 'important'))
        return a11yViolations(page, [], scheme === 'dark' ? { rule: 'color-contrast', on: 'button.bg-primary' } : undefined)
      }
      await press(page, 't')
      await expect(panel(page).getByRole('button', { name: 'Split across captures' })).toBeVisible()
      await expect(answer(page)).toBeFocused()
      await expect(panel(page).getByRole('button', { name: 'Show more' })).toBeVisible()
      expect(await violations()).toEqual([])
      await instead(page).click()
      await expect(box(page)).toBeFocused()
      expect(await violations()).toEqual([])
      expect(await innerScrollers(page)).toEqual([])
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)
      expect(await panel(page).evaluate((p) => [...p.querySelectorAll('*'), p].filter((e) => e.scrollWidth > e.clientWidth + 1 && getComputedStyle(e).overflowX !== 'visible' && getComputedStyle(e).overflowX !== 'hidden').length)).toBe(0)
      if (size.width < 760) {
        const low = await panel(page).getByRole('button').evaluateAll((bs) => bs.filter((b) => b.getBoundingClientRect().height < 44).map((b) => b.textContent || b.getAttribute('aria-label')))
        expect(low).toEqual([])
      }
    })
  }
}

// #282's thread has a note of GitLab's own, which is quieter than a comment.
for (const scheme of ['light', 'dark'] as const)
  test(`a GitLab thread is accessible, ${scheme}`, async ({ page, baseURL }) => {
    await page.emulateMedia({ colorScheme: scheme })
    await start(page, baseURL, `/map?at=${id(282)}`, desktop, server({ [`${shop}/tasks/${task282}/thread`]: refundsThread, '/gitlab': gitlabStatus }))
    await press(page, 't')
    await expect(panel(page).getByText('Started working on this in !305.')).toBeVisible()
    expect(await a11yViolations(page, ['[data-map-panel]'])).toEqual([])
  })

test('Enter on a card that needs you opens the panel, zooming to it does not', async ({ page, baseURL }) => {
  await start(page, baseURL, `/map?at=${m14}`, desktop, server())
  await covers(page, m14)
  await still(page, id(281))
  const link = card(page, id(281)).locator('[data-map-link]')
  const b = (await link.boundingBox())!
  await page.mouse.move(b.x + b.width / 2, b.y + b.height / 2)
  for (let i = 0; i < 12 && at(page) !== id(281); i++) {
    await page.mouse.wheel(0, -300)
    await page.waitForTimeout(80)
  }
  await expect.poll(() => at(page)).toBe(id(281))
  await still(page, id(281))
  await expect(panel(page)).toHaveCount(0)
  // Once it is as large as it gets, Enter goes on into its page. So this starts from its
  // milestone.
  await press(page, 'Escape')
  await expect.poll(() => at(page)).toBe(m14)
  await still(page, m14)
  await link.focus()
  await press(page, 'Enter')
  await shows(page, id(281))
  await expect(panel(page).locator('header h2')).toBeFocused()
  // Escape closes the panel and is back on the card, the next one goes out.
  await press(page, 'Escape')
  await expect(panel(page)).toHaveCount(0)
  await expect(link).toBeFocused()
  await expect.poll(() => at(page)).toBe(id(281))
  await press(page, 'Escape')
  await expect.poll(() => at(page)).toBe(m14)
})

test('a click on a card that needs you opens the panel beside it', async ({ page, baseURL }) => {
  await start(page, baseURL, `/map?at=${m14}`, desktop, server())
  await covers(page, m14)
  await still(page, id(281))
  await card(page, id(281)).locator('[data-map-link]').click()
  await shows(page, id(281))
  await covers(page, id(281))
  const [c, p] = [await still(page, id(281)), await panel(page).boundingBox()]
  expect(c!.x + c!.width).toBeLessThanOrEqual(p!.x)
  // A card that needs nobody does not open it, but the open panel follows.
  await press(page, '0')
  await shows(page, '')
})

// What is small opens the panel as a card in view does: an issue at work and a release
// in the milestone, a project among the small ones, and what the bar leads to.
const tiles = snapshot({ [id(281)]: [question], [`${m14}/r1`]: [item({ kind: 'problem', issueIID: 282, key: 'k-release' })], 'team-a/docs': [item({ kind: 'problem', project: 'docs', key: 'k-docs' })] })
for (const size of widths)
  test(`an issue at work, a release and a project opens the panel from afar, and the card stays in view beside it@${size.width}`, async ({ page, baseURL }) => {
    await start(page, baseURL, `/map?at=${m14}`, size, server(), tiles)
    for (const [cardID, from] of [[id(281), m14], [`${m14}/r1`, m14], ['team-a/docs', ''], ['next', '']] as const) {
      await page.goto(from ? `/map?at=${from}` : '/map')
      if (cardID === 'next') await page.getByRole('button', { name: '3 need you' }).click()
      else {
        await still(page, cardID)
        if (from && size.width < 760) await bring(page, cardID)
        const tile = card(page, cardID).locator('article')
        expect(['work', 'tag', 'mark', 'project']).toContain(await tile.getAttribute('data-form'))
        const b = (await card(page, cardID).locator('[data-map-link]').boundingBox())!
        expect(Math.min(b.width, b.height), cardID).toBeGreaterThanOrEqual(24)
        // In its header: a large card has a button of its own further down.
        await card(page, cardID).locator('[data-map-link]').click({ position: { x: 12, y: Math.min(b.height / 2, 14) } })
        await shows(page, cardID)
      }
      await expect(panel(page)).toBeVisible()
      const id = (await panel(page).getAttribute('data-map-panel-card'))!
      await expect.poll(() => at(page)).toBe(id)
      // The end of the camera's way: the card is whole in what the column leaves.
      const canvas = (await page.locator('[data-map-canvas]').boundingBox())!
      const beside = size.width >= 1180 ? size.width - 400 : size.width
      const inView = async (right: number) => {
        const c = await card(page, id).boundingBox()
        return !!c && c.x >= canvas.x - 1 && c.x + c.width <= right + 1 && c.y >= canvas.y && c.y < canvas.y + canvas.height / 2 && c.width > Math.min(right - canvas.x, 640) * 0.7
      }
      await expect.poll(() => inView(beside), id).toBe(true)
      await still(page, id)
      expect(await inView(beside), id).toBe(true)
      if (size.width >= 1180) expect((await panel(page).boundingBox())!.width).toBeGreaterThanOrEqual(399)
      await press(page, 'Escape')
      await expect(panel(page)).toHaveCount(0)
      await still(page, id)
      expect(await inView(size.width), `${id} without the panel`).toBe(true)
    }
  })

// Every kind of card that can need its owner or has Talk in it, and the widths
// at which there is room for the button. Without a button for what needs the
// owner, a click on the card itself opens the panel; Talk is always in the bar. The
// agent and the merge request are of issues that are not at work, else they have no card.
const everywhere = [375, 768, 1280]
const asking = snapshot({ [id(281)]: [question], [m14]: [item({ kind: 'proposal', proposalID: 7 })], [`${id(283)}/mr91`]: [item({ kind: 'problem', issueIID: 283 })], 'team-a/shop': [item({ kind: 'problem' })], 'team-a/shop/plan-loyalty': [item({ kind: 'plan', plan: 'loyalty' } as Partial<InboxItem>)] }, [queue], mapBeside)
const inCards = [
  { what: 'a milestone', cardID: m14, needs: [768, 1280], talk: [1280] },
  { what: 'the loose issues', cardID: queue.id, needs: everywhere, talk: [1280] },
  { what: 'an issue that needs its owner', cardID: id(281), needs: everywhere, talk: [768, 1280] },
  { what: 'a merge request', cardID: `${id(283)}/mr91`, needs: everywhere, talk: everywhere },
  { what: 'a plan', cardID: 'team-a/shop/plan-loyalty', needs: everywhere, talk: everywhere },
  { what: 'a project', cardID: 'team-a/shop', needs: everywhere, talk: [] },
  { what: 'an issue at work', cardID: id(282), needs: null, talk: [768, 1280] },
  { what: 'an issue that waits', cardID: id(283), needs: null, talk: everywhere },
  { what: 'a merged issue', cardID: id(280), needs: null, talk: everywhere },
  { what: 'a release', cardID: `${m14}/r1`, needs: null, talk: everywhere },
  { what: 'an agent', cardID: besideCard.id, needs: null, talk: everywhere },
]
// R10 of "Desk: 'Needs you' only when an owner is needed": the question first, then
// what waits for it and for how long. A card without room has it in its name.
for (const size of widths)
  test(`a need says the question, what it blocks and how long it waits@${size.width}`, async ({ page, baseURL }) => {
    const asks = 'Merge !306 with the red check web, or fix it first?'
    const held = item({ kind: 'problem', issueIID: 284, hold: true, title: 'Explain the providers in the shop guide', reason: 'CI is red.', question: asks, blocks: [285, 286], at: ago(150) })
    await start(page, baseURL, `/map?at=${id(284)}`, size, server(heldAt(ago(150))), snapshot({ [id(284)]: [held] }))
    await still(page, id(284))
    const all = `${asks} Blocks #285 and #286. Waiting for you for 2 h`
    await expect(card(page, id(284)).locator('[data-map-link]')).toHaveAccessibleName(new RegExp(`, Needs you, .*${all.replace('?', '\\?')}$`))
    await page.locator('[data-map-needs]').click()
    const need = panel(page).locator('[data-map-need]')
    await expect(need).toHaveAttribute('aria-label', all)
    await expect(need).toContainText('Blocks #285 and #286 · Waiting for you for 2 h')
    await page.goto('/map?view=list')
    await expect(page.locator(`[data-map-row="${id(284)}"]`).getByRole('link', { name: `Needs you: ${all}` })).toBeVisible()
    await page.goto(`/map?at=${encodeURIComponent(id(284))}&page=1`)
    const own = page.locator('[data-map-page-needs]')
    await expect(own.getByRole('button', { name: all })).toContainText(asks)
    await expect(own.locator('[data-map-need-rest]')).toHaveText('Blocks #285 and #286 · Waiting for you for 2 h')
  })

for (const touch of [false, true])
  test.describe(touch ? 'by touch' : 'by mouse', () => {
    test.use({ hasTouch: touch })
    for (const size of widths)
      test(`what needs you and Talk in a card open the panel on it@${size.width}`, async ({ page, baseURL }) => {
        test.setTimeout(90_000)
        const press = (b: Locator, position?: { x: number; y: number }) => (touch ? b.tap({ position }) : b.click({ position }))
        await start(page, baseURL, '/map', size, server(), asking)
        for (const { what, cardID, needs, talk } of inCards) {
          await test.step(what, async () => {
            await page.goto(`/map?at=${encodeURIComponent(cardID)}`)
            const before = (await still(page, cardID))!
            const need = card(page, cardID).locator('[data-map-need-button]')
            await expect(need).toHaveCount(needs?.includes(size.width) ? 1 : 0)
            if (needs) {
              const inCard = needs.includes(size.width)
              if (inCard) await press(need)
              else {
                // Its page has the button then.
                await press(card(page, cardID).locator('[data-map-link]'), { x: 12, y: 12 })
                await press(page.locator('[data-map-page] [data-map-need-button]'))
              }
              await shows(page, cardID)
              await press(panel(page).getByRole('button', { name: 'Close', exact: true }))
              await expect(panel(page)).toHaveCount(0)
              if (!inCard) await press(page.getByRole('button', { name: 'Back to the map' }))
              await expect(page.locator('[data-map-page]')).toHaveCount(0)
              const after = (await still(page, cardID))!
              for (const k of ['x', 'width'] as const) expect(Math.abs(after[k] - before[k]), k).toBeLessThan(2)
            }
            const button = card(page, cardID).getByRole('button', { name: /^Talk about/ })
            await expect(button).toHaveCount(talk.includes(size.width) ? 1 : 0)
            if (!talk.includes(size.width)) return
            await press(button)
            await shows(page, cardID)
            expect(at(page)).toBe(cardID)
          })
        }
      })
  })

test('a need and Talk in a card open the panel by keyboard', async ({ page, baseURL }) => {
  await start(page, baseURL, `/map?at=${id(281)}`, desktop, server())
  await still(page, id(281))
  await card(page, id(281)).locator('[data-map-need-button]').focus()
  await press(page, 'Enter')
  await shows(page, id(281))
  await expect(panel(page).getByRole('heading', { level: 2 })).toBeFocused()
  await press(page, 'Escape')
  await page.goto(`/map?at=${id(283)}`)
  await still(page, id(283))
  await card(page, id(283)).locator('[data-map-card-talk]').focus()
  await press(page, 'Space')
  await expect(box(page)).toBeFocused()
})

// free is what of an element lies in the window and under nothing else.
const free = (l: Locator) =>
  l.evaluate((e) => {
    const r = e.getBoundingClientRect()
    const at = (x: number, y: number) => e.contains(document.elementFromPoint(x, y))
    return r.x >= 0 && r.y >= 0 && r.right <= innerWidth && r.bottom <= innerHeight && at(r.x + 4, r.y + 6) && at(r.right - 4, r.bottom - 6)
  })
for (const { width, height, keyboard, text } of [
  { width: 390, height: 664, keyboard: 334, text: 100 },
  { width: 390, height: 664, keyboard: 334, text: 200 },
  { width: 844, height: 390, keyboard: 200, text: 100 },
  { width: 667, height: 375, keyboard: 215, text: 100 },
])
  test.describe('on a phone', () => {
    test.use({ hasTouch: true })
    test(`Talk opens and the text and Send stay above the keyboard@${width}x${height}, text ${text} %`, async ({ page, baseURL }) => {
      await page.addInitScript((p) => document.addEventListener('DOMContentLoaded', () => (document.documentElement.style.fontSize = `${p}%`)), text)
      await start(page, baseURL, '/map', { width, height }, server())
      for (const cardID of [m14, id(281), id(283)]) {
        await page.setViewportSize({ width, height })
        await page.goto(`/map?at=${cardID}`)
        await still(page, cardID)
        const talk = page.locator('[data-map-talk-button]')
        expect(await free(talk.locator('svg')), `Talk, ${cardID}`).toBe(true)
        await talk.tap()
        await shows(page, cardID)
        // A question has its own box, and that one is the answer.
        const field = cardID === id(281) ? answer(page) : box(page)
        const button = panel(page).getByRole('button', { name: 'Send', exact: true })
        await expect(field).toBeFocused()
        await page.setViewportSize({ width, height: height - keyboard })
        await expect.poll(() => free(field), `the text, ${cardID}`).toBe(true)
        await expect.poll(() => free(button), `Send, ${cardID}`).toBe(true)
        await field.pressSequentially('Both, please')
        expect(await free(field), `the text, ${cardID}`).toBe(true)
        expect(await free(button), `Send, ${cardID}`).toBe(true)
        expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0)
      }
    })
  })

for (const { width, height, text } of [
  { width: 390, height: 330, text: 200 },
  { width: 667, height: 200, text: 100 },
])
  test(`Connect GitLab stays above the keyboard as Send does@${width}x${height}`, async ({ page, baseURL }) => {
    await page.addInitScript((p) => document.addEventListener('DOMContentLoaded', () => (document.documentElement.style.fontSize = `${p}%`)), text)
    await start(page, baseURL, `/map?at=${id(282)}`, { width, height: 640 }, server({ '/gitlab': { enabled: true, connected: false, login: '/gitlab/login' } satisfies GitLabStatusView }))
    await still(page, id(282))
    await press(page, 't')
    await expect(box(page)).toBeFocused()
    await page.setViewportSize({ width, height })
    await expect.poll(() => free(box(page))).toBe(true)
    await expect.poll(() => free(panel(page).getByRole('link', { name: 'Connect GitLab' }))).toBe(true)
  })

for (const n of [281, 282])
  test(`Send stays in view while the box grows with the text, #${n}`, async ({ page, baseURL }) => {
    await start(page, baseURL, `/map?at=${id(n)}`, { width: 390, height: 664 }, server())
    await still(page, id(n))
    await press(page, 't')
    const field = n === 281 ? answer(page) : box(page)
    await expect(field).toBeFocused()
    await page.setViewportSize({ width: 390, height: 330 })
    const low = (await field.boundingBox())!.height
    for (let i = 0; i < 6; i++) await press(page, 'Shift+Enter')
    await expect.poll(async () => (await field.boundingBox())!.height).toBeGreaterThan(low + 40)
    await expect.poll(() => free(panel(page).getByRole('button', { name: 'Send', exact: true }).first())).toBe(true)
    await expect.poll(() => free(field)).toBe(true)
  })

// What stays where it is when the column comes and goes: the places of the
// cards to each other, and the card in view inside the free part.
for (const [width, height] of [[1280, 800], [1440, 900], [1200, 1300]] as const)
  test(`the column lays nothing out anew and keeps the card in view@${width}x${height}`, async ({ page, baseURL }) => {
    const m = busyMap(24)
    const main = `${m14}/i1364`
    await start(page, baseURL, `/map?at=${m14}`, { width, height }, server(), m)
    for (const cardID of [m14, main, `${m14}/i1366`]) {
      await page.goto(`/map?at=${cardID}`)
      await still(page, cardID)
      const places = async () => {
        await still(page, cardID)
        const seen = await page.locator('[data-map-card]').evaluateAll((all) => all.map((e) => ({ id: (e as HTMLElement).dataset.mapCard!, x: e.getBoundingClientRect().x, y: e.getBoundingClientRect().y, w: e.getBoundingClientRect().width })))
        const own = seen.find((c) => c.id === cardID)!
        return { own, rest: Object.fromEntries(seen.map((c) => [c.id, [(c.x - own.x) / own.w, (c.y - own.y) / own.w]])) }
      }
      const same = (a: Awaited<ReturnType<typeof places>>, b: typeof a) => {
        for (const k of Object.keys(a.rest).filter((k) => k in b.rest)) for (const i of [0, 1]) expect(Math.abs(a.rest[k]![i]! - b.rest[k]![i]!), k).toBeLessThan(0.02)
      }
      const before = await places()
      await press(page, 't')
      await expect(panel(page)).toBeVisible()
      // The camera sets off with the next frame, which a busy machine draws late.
      await expect.poll(async () => { const b = (await card(page, cardID).boundingBox())!; return b.x + b.width }, cardID).toBeLessThanOrEqual(width - 400)
      const beside = await places()
      same(before, beside)
      const canvas = (await page.locator('[data-map-canvas]').boundingBox())!
      expect(beside.own.x, cardID).toBeGreaterThanOrEqual(canvas.x)
      expect(beside.own.x + beside.own.w, cardID).toBeLessThanOrEqual(width - 400)
      await press(page, 'Escape')
      await expect(panel(page)).toHaveCount(0)
      const after = await places()
      same(before, after)
      for (const k of ['x', 'w'] as const) expect(Math.abs(after.own[k] - before.own[k]), `${cardID} ${k}`).toBeLessThan(2)
      // The costs of a card come after it, and it is centred with them now.
      expect(Math.abs(after.own.y - before.own.y), cardID).toBeLessThan(16)
    }
  })

test('the camera keeps still while one writes, also when the card goes away', async ({ page, baseURL }) => {
  await start(page, baseURL, `/map?at=${id(283)}`, desktop, server())
  await press(page, 't')
  await box(page).fill('Half a thought')
  await covers(page, id(283))
  const before = await still(page, id(282))
  await change(page, { gone: [id(283)] })
  await expect(panel(page).locator('[data-map-gone]')).toBeVisible()
  await page.waitForTimeout(300)
  expect(await card(page, id(282)).boundingBox()).toEqual(before)
  await shows(page, id(283))
})

test('while one writes about a milestone its issues keep their places, and stand anew after that', async ({ page, baseURL }) => {
  await start(page, baseURL, `/map?at=${m14}`, desktop, server())
  await press(page, 't')
  await box(page).fill('Do the last one first')
  await covers(page, m14)
  await still(page, m14)
  const before = await still(page, id(284))
  // The last issue comes first.
  const issues = map.cards.filter((c) => c.kind === 'issue' && c.parent === m14)
  const turned = [...issues].reverse().map((c, i): MapCard => ({ ...c, issueInfo: { ...c.issueInfo!, position: i + 1 } }))
  const links = map.links.filter((l) => !(l.kind === 'waitsFor' && l.from.startsWith(`${m14}/i`)))
  await change(page, { cards: turned, links })
  await page.waitForTimeout(600)
  expect(await still(page, id(284))).toEqual(before)
  await box(page).fill('')
  await box(page).blur()
  await expect.poll(async () => JSON.stringify(await card(page, id(284)).boundingBox())).not.toBe(JSON.stringify(before))
})

test('the reader changes only while nobody writes', async ({ page, baseURL }) => {
  await start(page, baseURL, `/map?at=${id(283)}`, desktop, server())
  await page.getByRole('button', { name: 'Talk', exact: true }).click()
  await box(page).fill('For #283')
  // The whole map is no other reader.
  await zoomOut(page, 3)
  await expect.poll(() => at(page)).toBe(m14)
  const other = panel(page).locator('[data-map-switch]').getByRole('button')
  await expect(other).toBeVisible()
  await expect(to(page)).toContainText('About #283')
  await other.click()
  await expect(box(page)).toHaveValue('')
  await expect(to(page)).not.toContainText('#283')
})

test('the same text sent with the number and then without it is two messages', async ({ page, baseURL }) => {
  const s = server()
  await start(page, baseURL, `/map?at=${id(283)}`, desktop, s)
  await press(page, 't')
  await box(page).fill('How is it going?')
  await box(page).press('Control+Enter')
  await expect(box(page)).toHaveValue('')
  await to(page).getByRole('button', { name: /leave the number out/ }).click()
  await expect(panel(page).locator('[data-map-line]')).toHaveText('Sends a message to the pilot.')
  await box(page).fill('How is it going?')
  await box(page).press('Control+Enter')
  await expect(box(page)).toHaveValue('')
  expect(bodies(s)).toEqual(['#283: How is it going?', 'How is it going?'])
  const keys = s.posts.map((p) => (p.body as { clientKey: string }).clientKey)
  expect(new Set(keys).size).toBe(2)
})

test('a number left out is still left out when the message goes again after a lost answer', async ({ page, baseURL }) => {
  const s = server()
  await start(page, baseURL, `/map?at=${id(283)}`, desktop, s)
  await press(page, 't')
  await box(page).fill('How is it going?')
  await to(page).getByRole('button', { name: /leave the number out/ }).click()
  s.on = (_p, r) => r.abort()
  await send(page).click()
  await expect(panel(page)).toContainText('it arrives only once')
  s.on = null
  await press(page, 'Escape')
  await expect(panel(page)).toHaveCount(0)
  await press(page, 't')
  await expect(to(page)).not.toContainText('About #283')
  await send(page).click()
  await expect(box(page)).toHaveValue('')
  expect(s.posts[1]).toEqual(s.posts[0])
})

test('a refused message stays with its reason, one without an answer is sent again safely', async ({ page, baseURL }) => {
  const s = server()
  await start(page, baseURL, `/map?at=${m14}`, desktop, s)
  await press(page, 't')
  await box(page).fill('How is it going?')
  s.on = (_p, r) => r.fulfill({ status: 403, json: { error: 'only owners may write' } })
  await send(page).click()
  await expect(panel(page)).toContainText('You may not chat on this project.')
  await expect(box(page)).toHaveValue('How is it going?')
  s.on = (_p, r) => r.abort()
  await send(page).click()
  await expect(panel(page)).toContainText('it arrives only once')
  s.on = null
  await send(page).click()
  await expect(box(page)).toHaveValue('')
  const keys = s.posts.map((p) => (p.body as { clientKey: string }).clientKey)
  expect(new Set(keys).size).toBe(1)
})

test('a comment without an answer: the thread loads again, and the panel asks to look first', async ({ page, baseURL }) => {
  const s = server()
  await start(page, baseURL, `/map?at=${id(282)}`, desktop, s)
  await press(page, 't')
  await box(page).fill('Use the retry helper')
  let reads = 0
  page.on('request', (r) => void (r.url().endsWith(`${task282}/thread`) && reads++))
  s.on = (_p, r) => r.fulfill({ status: 502, json: { error: 'bad gateway' } })
  await send(page).click()
  await expect(panel(page).locator('[data-map-unsure]')).toContainText('before you send it again')
  await expect(box(page)).toHaveValue('Use the retry helper')
  await expect.poll(() => reads).toBeGreaterThan(0)
  expect(s.posts).toHaveLength(1)
})

test('without the grants the panel shows and says why nothing can be sent', async ({ page, baseURL }) => {
  const none = { ...paymentsMilestone.permissions!, chat: false, steer: false }
  const s = server(milestoneAs(none))
  await start(page, baseURL, `/map?at=${m14}`, desktop, s, snapshot({ [m14]: [item({ kind: 'proposal', proposalID: 7 })] }))
  await page.getByRole('button', { name: '1 needs you' }).click()
  await expect(panel(page)).toContainText("Only the milestone's owners can accept or reject.")
  await expect(panel(page)).toContainText("only the milestone's owners can message the pilot")
  await expect(panel(page).getByRole('button', { name: 'Accept' })).toHaveCount(0)
  await expect(box(page)).toHaveCount(0)
})

test('Desk chat off is said as such, and a steerer writes a /pilot comment', async ({ page, baseURL }) => {
  const s = server(milestoneAs({ ...paymentsMilestone.permissions!, chat: false, steer: false }))
  s.gets[shop] = { ...(await import('./fixtures/stream')).shopDetail, chatOff: true }
  await start(page, baseURL, `/map?at=${m14}`, desktop, s, snapshot({}))
  await press(page, 't')
  await expect(panel(page).locator('[data-map-read-only]')).toHaveText('Desk chat is off for this project.')
  Object.assign(s.gets, milestoneAs({ ...paymentsMilestone.permissions!, chat: false, steer: true }), { [`${shop}/milestones/14/thread`]: { parts: [{ target: 'tracking', iid: 278, webURL: 'https://gitlab.example.com/x', notes: [] }] } })
  await page.reload()
  await expect(card(page, m14)).toBeVisible()
  await press(page, 't')
  await expect(panel(page).locator('[data-map-line]')).toHaveText('Posts a /pilot comment on #278 in your name.')
  await box(page).fill('How is it going?')
  await send(page).click()
  await expect(box(page)).toHaveValue('')
  expect(s.posts.map((p) => p.path)).toEqual([`${shop}/milestones/14/notes`])
})

test('a milestone without a pilot says so', async ({ page, baseURL }) => {
  await start(page, baseURL, `/map?at=${m14}`, desktop, server(milestoneAs(paymentsMilestone.permissions, { pilot: undefined })), snapshot({}))
  await press(page, 't')
  await expect(panel(page)).toContainText('No pilot for this milestone.')
  await expect(box(page)).toHaveCount(0)
})

test('nobody reads messages on a project', async ({ page, baseURL }) => {
  await start(page, baseURL, '/map?at=team-a/docs', desktop, server(), snapshot({}))
  await press(page, 't')
  await expect(panel(page).locator('[data-map-nobody]')).toBeVisible()
  await expect(box(page)).toHaveCount(0)
})

test('the loose issues queue: its problem and its pilot', async ({ page, baseURL }) => {
  const s = server({ [`${shop}/loose-issues`]: { ...loosePilot, queueTask: loosePilot.queueTask ?? 'shop-loose', take: true } })
  await start(page, baseURL, '/map?at=team-a/shop/queue', desktop, s, snapshot({}, [queue]))
  await page.getByRole('button', { name: '1 needs you' }).click()
  await panel(page).getByRole('button', { name: 'Retry the job' }).dblclick()
  await expect.poll(() => s.posts.length).toBe(1)
  await expect(to(page)).toContainText('Pilot of the loose issues')
  expect(s.posts[0]!.path).toBe(`${shop}/tasks/shop-loose-pilot/chat`)
  await box(page).fill('What now?')
  await send(page).click()
  await expect(box(page)).toHaveValue('')
  expect(bodies(s)[1]).toBe('What now?')
})

test('a plan: its open questions and its planner', async ({ page, baseURL }) => {
  const plan = {
    ...createdPlan('shop', 'loyalty', { message: 'x', title: 'Loyalty points' }),
    phase: 'Ready',
    decisions: [{ id: 'D1', title: 'Expiry', question: 'Do points expire?', options: ['Never', 'After a year'], recommended: 0, state: 'open', version: 1, decidedBy: 'agent', decidedAt: ago(5) }],
    decisionsPending: 1,
  }
  const s = server({ [`${shop}/plans/loyalty`]: plan, [`${shop}/plans/loyalty/chat`]: { messages: [] } })
  await start(page, baseURL, '/map?at=team-a/shop/plan-loyalty', desktop, s, snapshot({}))
  await press(page, 't')
  await expect(to(page)).toContainText('Planner of Loyalty points')
  await expect(box(page)).toBeFocused()
  await panel(page).getByRole('button', { name: 'Answer 1 question' }).click()
  await expect(page.getByRole('dialog', { name: 'Answer 1 question' })).toContainText('Do points expire?')
  // Escape closes the dialog only.
  await press(page, 'Escape')
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await box(page).fill('Points never expire')
  await panel(page).getByRole('button', { name: 'Send' }).click()
  await expect(box(page)).toHaveValue('')
  expect(s.posts.map((p) => p.path)).toEqual([`${shop}/plans/loyalty/chat`])
})

// The layout on every step is in e2e/plan-decision-wizard.spec.ts.
test('the decision window opened on the map has its buttons at the top', async ({ page, baseURL }) => {
  const plan = {
    ...createdPlan('shop', 'loyalty', { message: 'x', title: 'Loyalty points' }),
    phase: 'Ready',
    decisions: [{ id: 'D1', title: 'Expiry', question: 'Do points expire?', options: ['Never', 'After a year'], recommended: 0, state: 'open', version: 1, decidedBy: 'agent', decidedAt: ago(5) }],
    decisionsPending: 1,
  }
  const s = server({ [`${shop}/plans/loyalty`]: plan, [`${shop}/plans/loyalty/chat`]: { messages: [] } })
  await start(page, baseURL, '/map?at=team-a/shop/plan-loyalty', desktop, s, snapshot({}))
  await press(page, 't')
  await panel(page).getByRole('button', { name: 'Answer 1 question' }).click()
  const dialog = page.getByRole('dialog', { name: 'Answer 1 question' })
  await expect(dialog.getByRole('button', { name: 'Next' })).toBeVisible()
  await fadedIn(page)
  const box = async (l: Locator) => (await l.boundingBox())!
  const [win, title, row, steps] = [await box(dialog), await box(dialog.getByRole('heading', { name: 'Answer 1 question' })), await box(dialog.locator('[data-wizard-buttons]')), await box(dialog.getByRole('navigation', { name: 'Steps' }))]
  expect(Math.abs(win.y - 32)).toBeLessThanOrEqual(1)
  expect(row.y).toBeGreaterThanOrEqual(title.y + title.height)
  expect(steps.y).toBeGreaterThanOrEqual(row.y + row.height)
})

test('a dependency is dismissed, a lesson is a link', async ({ page, baseURL }) => {
  const s = server()
  const needs = [item({ kind: 'dependency', mr: 47, title: 'Update dependency react to v20', reason: 'React 20 drops the legacy context API.', milestoneIID: 0 }), item({ kind: 'lesson', title: 'A lesson to read', milestoneIID: 0 })]
  await start(page, baseURL, '/map?at=team-a/shop', desktop, s, snapshot({ 'team-a/shop': needs }))
  await page.getByRole('button', { name: '2 need you' }).click()
  await expect(panel(page).getByRole('link', { name: 'A lesson to read' })).toHaveAttribute('href', /lesson/)
  await panel(page).getByRole('button', { name: 'Dismiss Renovate !47' }).click()
  await expect.poll(() => s.posts.map((p) => p.path)).toEqual([`${shop}/dependencies/47/dismiss`])
})

test('on a phone "Next: N need you" stays in the sheet, and Back closes it', async ({ page, baseURL }) => {
  await start(page, baseURL, `/map?at=${m14}`, { width: 375, height: 812 }, server(), snapshot({ [id(281)]: [question], [id(284)]: [item({ kind: 'problem', issueIID: 284, hold: true })] }))
  await covers(page, m14)
  await press(page, 't')
  await press(page, 'Escape')
  await expect(panel(page)).toHaveCount(0)
  await page.getByRole('button', { name: '2 need you' }).click()
  await shows(page, id(281))
  await change(page, { cards: [{ ...map.cards.find((c) => c.id === id(281))!, needs: undefined }] })
  await panel(page).getByRole('button', { name: 'Next: 1 needs you' }).click()
  await shows(page, id(284))
  await expect.poll(() => at(page)).toBe(id(284))
  await page.goBack()
  await expect(panel(page)).toHaveCount(0)
  await expect.poll(() => at(page)).toBe(id(284))
  await page.goBack()
  await expect.poll(() => at(page)).toBe(m14)
})

const wide = { width: 1280, height: 800 }
const narrow = { width: 1000, height: 800 }
// Six turns of the wheel end at the whole map, three at an issue's milestone.
const zoomOut = async (page: Page, turns = 6) => {
  await page.locator('[data-map-canvas]').hover({ position: { x: 300, y: 400 } })
  for (let i = 0; i < turns; i++) await page.mouse.wheel(0, 400)
}

test('a new width keeps the card, its reader and the text, also when the card is gone', async ({ page, baseURL }) => {
  await start(page, baseURL, `/map?at=${id(282)}`, wide, server())
  await press(page, 't')
  await to(page).getByRole('combobox').click()
  await page.getByRole('option', { name: 'Pilot of %14' }).click()
  await box(page).fill('Half a thought')
  await zoomOut(page)
  await expect.poll(() => at(page)).not.toBe(id(282))
  const stays = async () => {
    await shows(page, id(282))
    await expect(to(page)).toContainText('Pilot of %14')
    await expect(box(page)).toHaveValue('Half a thought')
  }
  await page.setViewportSize(narrow)
  await expect(page.getByRole('dialog')).toBeVisible()
  await stays()
  await page.setViewportSize(wide)
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await stays()
  await expect(box(page)).toBeFocused()
  await change(page, { gone: [id(282), agent.id] })
  await expect(panel(page).locator('[data-map-gone]')).toBeVisible()
  await page.setViewportSize(narrow)
  await expect(page.getByRole('dialog')).toBeVisible()
  await expect(panel(page).locator('[data-map-gone]')).toBeVisible()
  await stays()
})

test('the panel follows while the focus is on a button in it, and stays with one in the box', async ({ page, baseURL }) => {
  await start(page, baseURL, `/map?at=${id(283)}`, wide, server())
  await press(page, 't')
  await expect(box(page)).toBeFocused()
  await zoomOut(page, 3)
  await expect.poll(() => at(page)).toBe(m14)
  await shows(page, id(283))
  await expect(panel(page).locator('[data-map-switch]')).toBeVisible()
  const close = panel(page).getByRole('button', { name: 'Close' })
  await close.focus()
  await expect(panel(page)).not.toHaveAttribute('data-map-panel-card', id(283))
  await expect(close).toBeFocused()
  // The camera still keeps still for it.
  const before = (await still(page, m14))!
  await change(page, { gone: [id(283)] })
  await page.waitForTimeout(300)
  // The milestone is lower with an issue less.
  const { x, y, width } = (await card(page, m14).boundingBox())!
  expect({ x, y, width }).toEqual({ x: before.x, y: before.y, width: before.width })
})

for (const size of [wide, { width: 375, height: 812 }]) {
  test(`Escape closes the % menu, then the panel; an input method keeps its own@${size.width}`, async ({ page, baseURL }) => {
    const plan = { ...createdPlan('shop', 'loyalty', { message: 'x', title: 'Loyalty points' }), phase: 'Ready' }
    const s = server({ [`${shop}/plans/loyalty`]: plan, [`${shop}/plans/loyalty/chat`]: { messages: [] } })
    await start(page, baseURL, '/map?at=team-a/shop/plan-loyalty', size, s, snapshot({}))
    await press(page, 't')
    await expect(box(page)).toBeFocused()
    await page.keyboard.type('Like %')
    await expect(box(page)).toHaveAttribute('aria-expanded', 'true')
    await press(page, 'Escape')
    await expect(box(page)).toHaveAttribute('aria-expanded', 'false')
    await box(page).evaluate((t) => t.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', isComposing: true, bubbles: true, cancelable: true })))
    await page.waitForTimeout(300)
    await expect(box(page)).toHaveValue('Like %')
    await press(page, 'Escape')
    await expect(panel(page)).toHaveCount(0)
  })

  test(`Talk and Next leave the list where it is@${size.width}`, async ({ page, baseURL }) => {
    const last = map.cards.find((c) => c.id === id(284))!
    const more = Array.from({ length: 30 }, (_, i): MapCard => ({ ...last, id: id(900 + i), iid: 900 + i, title: `Issue ${i}`, needs: undefined }))
    more[29]!.needs = [item({ kind: 'lesson', title: 'A lesson to read' })]
    await start(page, baseURL, '/map?view=list', size, server(), snapshot({ [id(281)]: [question] }, more))
    const talk = page.locator(`[data-map-row="${id(929)}"] > div [data-map-row-talk]`)
    await talk.scrollIntoViewIfNeeded()
    // The page scrolls in the window on a phone, else in its main part.
    const scrolled = () =>
      talk.evaluate((e) => {
        let s = e.parentElement!
        while (s.parentElement && s.scrollTop === 0) s = s.parentElement
        return Math.round(s.scrollTop)
      })
    const before = await scrolled()
    expect(before).toBeGreaterThan(300)
    await talk.click()
    await shows(page, id(929))
    await expect.poll(() => at(page)).toBe(id(929))
    await page.waitForTimeout(200)
    expect(await scrolled()).toBeGreaterThan(before - 150)
    await change(page, { cards: [{ ...more[29]!, needs: undefined }] })
    await panel(page).getByRole('button', { name: 'Next: 1 needs you' }).click()
    await shows(page, id(281))
    await expect.poll(() => at(page)).toBe(id(281))
    await page.waitForTimeout(200)
    expect(await scrolled()).toBeGreaterThan(before - 150)
  })

  test(`with a question the text box waits behind a button, and both texts stay@${size.width}`, async ({ page, baseURL }) => {
    const s = server()
    await start(page, baseURL, `/map?at=${id(281)}`, size, s)
    await press(page, 't')
    await expect(answer(page)).toBeFocused()
    await expect(panel(page).getByRole('textbox')).toHaveCount(1)
    await answer(page).fill('Split them')
    await instead(page).click()
    await expect(box(page)).toBeFocused()
    await box(page).fill('A word to the pilot')
    await expect(answer(page)).toHaveValue('Split them')
    await press(page, 'Escape')
    await expect(panel(page)).toHaveCount(0)
    // It stays open while it has text.
    await press(page, 't')
    await expect(box(page)).toHaveValue('A word to the pilot')
    await expect(answer(page)).toHaveValue('Split them')
    await box(page).fill('')
    await press(page, 'Escape')
    await expect(panel(page)).toHaveCount(0)
    await press(page, 't')
    await expect(answer(page)).toBeFocused()
    await expect(box(page)).toHaveCount(0)
    // Once it is answered, the text box is back.
    await panel(page).locator('[data-prompt]').getByRole('button', { name: 'Send' }).click()
    await expect(box(page)).toBeVisible()
    await expect(instead(page)).toHaveCount(0)
    expect(JSON.parse(bodies(s)[0]!)).toMatchObject({ cmd: 'answer', prompt: 'p-281-1', text: 'Split them' })
  })
}

test('the comments load again when the run changes, not at every live event', async ({ page, baseURL }) => {
  const s = server()
  await start(page, baseURL, `/map?at=${id(282)}`, wide, s)
  let reads = 0
  page.on('request', (r) => void (r.url().endsWith(`${task282}/thread`) && reads++))
  await press(page, 't')
  await expect.poll(() => reads).toBeGreaterThan(0)
  await live(page, 'task')
  const before = reads
  for (let i = 0; i < 4; i++) await live(page, i % 2 ? 'task' : 'project')
  expect(reads).toBe(before)
  const { status } = taskOf282.task
  s.gets[`${shop}/tasks/${task282}`] = { ...taskOf282, task: { ...taskOf282.task, status: { ...status, run: { ...status.run, observedRunRequest: 99 } } } }
  await live(page, 'task')
  await expect.poll(() => reads).toBe(before + 1)
})

test('a GitLab connection that could not be checked says so and is tried again', async ({ page, baseURL }) => {
  let fails = true
  await start(page, baseURL, `/map?at=${id(282)}`, wide, server())
  await page.route('**/api/v1/gitlab', (r) => (fails ? r.fulfill({ status: 500, json: { error: 'no database' } }) : r.fallback()))
  await press(page, 't')
  const line = panel(page).locator('[data-map-no-status]')
  await expect(line.getByRole('alert')).toContainText('Your GitLab connection could not be checked:')
  await expect(panel(page)).not.toContainText('Loading…')
  fails = false
  await line.getByRole('button', { name: 'Try again' }).click()
  await expect(box(page)).toBeFocused()
  await expect(line).toHaveCount(0)
})

// What was sent from the panel waits for the operator, also when the panel was
// closed meanwhile. button is what sends it.
const held284 = item({ kind: 'problem', issueIID: 284, hold: true })
const sends = [
  { what: 'an answer', cardID: id(281), needs: { [id(281)]: [question] }, button: 'Split across captures', waiting: /✓ .*sending…/ },
  { what: 'a Resume', cardID: id(284), needs: { [id(284)]: [held284] }, button: /^Resume/, waiting: /…/ },
  { what: 'an Accept', cardID: m14, needs: { [m14]: [item({ kind: 'proposal', proposalID: 7 })] }, button: 'Accept', waiting: 'Waiting for the operator…' },
]
for (const { what, cardID, needs, button, waiting } of sends) {
  test(`${what} is not sent twice when the panel opens again`, async ({ page, baseURL }) => {
    const s = server()
    let release = () => {}
    const slow = new Promise<void>((r) => (release = r))
    s.on = async (_p, r) => {
      await slow
      await r.fulfill({ status: 201, json: { id: 9001, createdAt: ago(0) } })
    }
    await start(page, baseURL, `/map?at=${cardID}`, wide, s, snapshot(needs))
    const sender = panel(page).getByRole('button', { name: button }).first()
    const reopen = async () => {
      await press(page, 'Escape')
      await expect(panel(page)).toHaveCount(0)
      await page.locator('[data-map-needs]').click()
      await shows(page, cardID)
    }
    const waits = async () => {
      await expect(panel(page).locator('[data-map-need]')).toContainText(waiting)
      await expect(sender.and(page.locator(':enabled'))).toHaveCount(0)
    }
    await page.locator('[data-map-needs]').click()
    await sender.click()
    await expect.poll(() => s.posts.length).toBe(1)
    // While the post is on its way, then while the operator has not taken it.
    await reopen()
    await waits()
    release()
    await reopen()
    await waits()
    await page.setViewportSize(narrow)
    await expect(page.getByRole('dialog')).toBeVisible()
    await waits()
    await page.setViewportSize(wide)
    await expect(page.getByRole('dialog')).toHaveCount(0)
    expect(s.posts).toHaveLength(1)
    // It failed: the reason shows and the button is back.
    const chat = s.posts[0]!.path
    s.gets[chat] = { messages: [{ id: 9001, at: ago(0), role: 'user', kind: 'command', body: '{}', state: 'failed', reason: 'The operator refused it.' }] }
    await reopen()
    await expect(panel(page)).toContainText('The operator refused it.')
    await expect(sender).toBeEnabled()
    s.on = (_p, r) => r.fulfill({ status: 201, json: { id: 9002, createdAt: ago(0) } })
    await sender.click()
    await expect.poll(() => s.posts.length).toBe(2)
    // The operator took it: the next opening starts anew.
    s.gets[chat] = { messages: [{ id: 9003, replyTo: 9002, at: ago(0), role: 'agent', kind: 'message', body: 'Done.' }] }
    await live(page, 'task')
    await reopen()
    await expect(sender).toBeEnabled()
  })
}

test('a command of the loose issues queue is not sent twice when the panel opens again', async ({ page, baseURL }) => {
  const s = server({ [`${shop}/loose-issues`]: { ...loosePilot, queueTask: loosePilot.queueTask ?? 'shop-loose', take: true } })
  await start(page, baseURL, '/map?at=team-a/shop/queue', wide, s, snapshot({}, [queue]))
  await page.locator('[data-map-needs]').click()
  await panel(page).getByRole('button', { name: 'Retry the job' }).click()
  await expect.poll(() => s.posts.length).toBe(1)
  await press(page, 'Escape')
  await expect(panel(page)).toHaveCount(0)
  await page.locator('[data-map-needs]').click()
  await expect(panel(page)).toContainText(/Waiting for the operator…|sending…/)
  const retry = panel(page).getByRole('button', { name: 'Retry the job' })
  if (await retry.count()) await expect(retry).toBeDisabled()
  expect(s.posts).toHaveLength(1)
})

test('connecting GitLab for a file of a plan message comes back to the panel', async ({ page, baseURL }) => {
  const plan = { ...createdPlan('shop', 'loyalty', { message: 'x', title: 'Loyalty points' }), phase: 'Ready' }
  const s = server({ [`${shop}/plans/loyalty`]: plan, [`${shop}/plans/loyalty/chat`]: { messages: [] }, '/gitlab': { enabled: true, connected: false, login: '/gitlab/login' } satisfies GitLabStatusView })
  s.on = (_p, r) => r.fulfill({ status: 409, json: { error: 'connect your GitLab account first' } })
  await start(page, baseURL, '/map?at=team-a/shop/plan-loyalty', wide, s, snapshot({}))
  await press(page, 't')
  await box(page).fill('See the screenshot')
  const chooser = page.waitForEvent('filechooser')
  await panel(page).getByRole('button', { name: 'Attach files' }).click()
  await (await chooser).setFiles([{ name: 'shot.png', mimeType: 'image/png', buffer: Buffer.from('x') }])
  await send(page).click()
  const link = panel(page).getByRole('link', { name: 'Connect GitLab' })
  const back = new URL((await link.getAttribute('href'))!, 'http://x').searchParams.get('return')!
  expect(new URL(back, 'http://x').searchParams.get('at')).toBe('team-a/shop/plan-loyalty')
  await page.goto(back)
  await shows(page, 'team-a/shop/plan-loyalty')
  await expect(box(page)).toHaveValue('See the screenshot')
})

test('answers to a plan edited after a lost reply are a new message, the same ones are not', async ({ page, baseURL }) => {
  const plan = {
    ...createdPlan('shop', 'loyalty', { message: 'x', title: 'Loyalty points' }),
    phase: 'Ready',
    decisions: [{ id: 'D1', title: 'Expiry', question: 'Do points expire?', options: ['Never', 'After a year'], recommended: 0, state: 'open', version: 1, decidedBy: 'agent', decidedAt: ago(5) }],
    decisionsPending: 1,
  }
  const s = server({ [`${shop}/plans/loyalty`]: plan, [`${shop}/plans/loyalty/chat`]: { messages: [] } })
  s.on = (_p, r) => r.abort()
  await start(page, baseURL, '/map?at=team-a/shop/plan-loyalty', wide, s, snapshot({}))
  await press(page, 't')
  const dialog = page.getByRole('dialog', { name: 'Answer 1 question' })
  const sends = async (n: number) => {
    await dialog.locator('[data-wizard-send]').click()
    await expect.poll(() => s.posts.length).toBe(n)
  }
  const opens = () => panel(page).getByRole('button', { name: 'Answer 1 question' }).click()
  await opens()
  await dialog.getByRole('button', { name: 'Next' }).click()
  await sends(1)
  await expect(dialog.locator('[data-wizard-send]')).toBeEnabled()
  await sends(2)
  await expect(dialog.locator('[data-wizard-send]')).toBeEnabled()
  // Also after the dialog was closed, and only the dialog.
  await press(page, 'Escape')
  await expect(dialog).toHaveCount(0)
  await shows(page, 'team-a/shop/plan-loyalty')
  await opens()
  await dialog.getByRole('radio', { name: 'After a year' }).click()
  await dialog.getByRole('button', { name: 'Next' }).click()
  s.on = null
  await sends(3)
  await expect(dialog).toHaveCount(0)
  const [a, b, c] = s.posts.map((p) => p.body as { clientKey: string; decisions: unknown[] })
  expect(b).toEqual(a)
  expect(c!.decisions).toEqual([{ id: 'D1', version: 1, option: 1 }])
  expect(c!.clientKey).not.toBe(a!.clientKey)
})

for (const size of widths) {
  test(`Dismiss is not sent twice when the panel opens again@${size.width}`, async ({ page, baseURL }) => {
    const chat = `${shop}/tasks/shop-dependencies/chat`
    const s = server({ [chat]: { messages: [] } })
    const needs = [item({ kind: 'dependency', mr: 47, task: 'shop-dependencies', title: 'Update dependency react to v20', milestoneIID: 0 })]
    await start(page, baseURL, '/map?at=team-a/shop', size, s, snapshot({ 'team-a/shop': needs }))
    const dismiss = panel(page).getByRole('button', { name: 'Dismiss Renovate !47' })
    const opens = async () => {
      await page.locator('[data-map-needs]').click()
      await expect(dismiss).toBeVisible()
    }
    const reopens = async () => {
      await press(page, 'Escape')
      await expect(panel(page)).toHaveCount(0)
      await opens()
    }
    await opens()
    await dismiss.click()
    await expect(panel(page)).toContainText('Waiting for the operator…')
    await expect(dismiss).toBeDisabled()
    await reopens()
    await expect(dismiss).toBeDisabled()
    expect(s.posts).toHaveLength(1)
    // It failed: the reason shows and the button is back.
    s.gets[chat] = { messages: [{ id: 9001, at: ago(0), role: 'user', kind: 'command', body: '{}', state: 'failed', reason: 'The operator refused it.' }] }
    await live(page, 'task')
    await expect(panel(page)).toContainText('The operator refused it.')
    await expect(dismiss).toBeEnabled()
    await dismiss.click()
    await expect.poll(() => s.posts.length).toBe(2)
    await expect(dismiss).toBeDisabled()
    // The operator took it.
    s.gets[chat] = { messages: [{ id: 9003, replyTo: 9002, at: ago(0), role: 'agent', kind: 'message', body: '!47 is dismissed from the Inbox.' }] }
    await live(page, 'task')
    await expect(panel(page)).toContainText('!47 is dismissed from the Inbox.')
    await expect(dismiss).toBeEnabled()
  })
}

// The same thing can need the owner again hours later. What was sent for the
// first one, and why it failed, is not of the second.
const problem421 = loosePilot.reports.find((r) => r.issueIID === 421)!
const problemOf = (iid: number, over = {}) => {
  const { summary } = problem421.report!
  const says = { ...summary!, what: `#${iid} runs into its limit.`, fixes: [{ text: `Resume #${iid}`, command: `/agent resume #${iid}` }] }
  return { ...problem421, issueIID: iid, section: 'needsYou' as const, prompts: [], report: { ...problem421.report!, summary: says }, ...over }
}
const queueWith = (...reports: ReturnType<typeof problemOf>[]): Answers => ({ [`${shop}/loose-issues`]: { ...loosePilot, queueTask: 'shop-loose', take: true, prompts: [], proposals: [], reports } })
const { autopilot } = paymentsMilestone
const hold284 = autopilot!.holds.find((h) => h.iid === 284)!
const chats: MilestoneView['permissions'] = { ...paymentsMilestone.permissions!, chat: true, merge: true }
const heldAt = (since: string) => milestoneAs(chats, { prompts: [], autopilot: { ...autopilot!, phase: 'Running', holds: [{ ...hold284, since }] } })
const pausedAll = milestoneAs(chats, { prompts: [], autopilot: { ...autopilot!, holds: [], pauseKind: undefined, pausedFor: undefined, pauseIssue: undefined, pausedReason: 'Nothing moves.', report: undefined, exits: undefined } })
const proposalAt = (postedAt: string) => milestoneAs(chats, { pilot: { ...paymentsMilestone.pilot!, proposals: [{ id: 7, summary: 'Split #283', postedAt }] } })
const askedAt = (postedAt: string): Answers => ({ [`${shop}/tasks/shop-281-implement`]: { ...refundsResponse, prompts: refundsResponse.prompts!.map((p) => ({ ...p, postedAt })) } })
const [first, later] = [ago(300), ago(2)]
const again = [
  { what: 'a hold', cardID: id(284), need: (since: string) => item({ kind: 'problem', issueIID: 284, hold: true, pausedSince: since }), gets: heldAt, button: /^Resume/ },
  { what: 'a pause', cardID: m14, need: (since: string) => item({ kind: 'pause', pausedSince: since }), gets: () => pausedAll, button: /^Resume/ },
  { what: 'a question', cardID: id(281), need: () => question, gets: askedAt, button: 'Split across captures' },
  { what: 'a proposal', cardID: m14, need: () => item({ kind: 'proposal', proposalID: 7 }), gets: proposalAt, button: 'Accept' },
  { what: 'a problem of the queue', cardID: 'team-a/shop/queue', need: () => item({ kind: 'problem', queue: true, issueIID: 421, milestoneIID: 0 }), gets: (openedAt: string) => queueWith(problemOf(421, { openedAt })), button: /Resume #421/ },
]
for (const { what, cardID, need, gets, button } of again) {
  for (const gone of [true, false]) {
    test(`${what} that comes again ${gone ? 'later' : 'at once'} is a new one after a lost reply`, async ({ page, baseURL }) => {
      const s = server(gets(first))
      s.on = (_p, r) => r.abort()
      const snap = snapshot({ [cardID]: [need(first)] }, [{ ...queue, needs: cardID === queue.id ? [need(first)] : undefined }])
      await start(page, baseURL, `/map?at=${cardID}`, wide, s, snap)
      const own = snap.cards.find((c) => c.id === cardID)!
      await page.locator('[data-map-needs]').click()
      const [block, sender] = [panel(page).locator('[data-map-need]'), panel(page).getByRole('button', { name: button }).first()]
      await sender.click()
      await expect(block.getByText('Failed to fetch')).toBeVisible()
      if (gone) {
        await change(page, { cards: [{ ...own, needs: undefined }] })
        await expect(panel(page).locator('[data-map-settled]')).toBeVisible()
      }
      Object.assign(s.gets, gets(later))
      await change(page, { cards: [{ ...own, needs: [need(later)] }] })
      await live(page, 'task')
      await live(page, 'project')
      await expect(sender).toBeEnabled()
      await expect(block.getByText('Failed to fetch')).toHaveCount(0)
      s.on = null
      await sender.click()
      await expect.poll(() => s.posts.length).toBe(2)
      const [a, b] = s.posts.map((p) => p.body as { clientKey: string; body: string })
      expect(b!.body).toBe(a!.body)
      expect(b!.clientKey).not.toBe(a!.clientKey)
    })
  }
}

test('a Resume whose reply was lost goes again as the same message', async ({ page, baseURL }) => {
  const s = server(heldAt(first))
  s.on = (_p, r) => r.abort()
  await start(page, baseURL, `/map?at=${id(284)}`, wide, s, snapshot({ [id(284)]: [again[0]!.need(first)] }))
  await page.locator('[data-map-needs]').click()
  const resume = panel(page).getByRole('button', { name: /^Resume/ }).first()
  await resume.click()
  await expect(panel(page).getByRole('alert')).toBeVisible()
  await press(page, 'Escape')
  await expect(panel(page)).toHaveCount(0)
  await page.locator('[data-map-needs]').click()
  await resume.click()
  await expect.poll(() => s.posts.length).toBe(2)
  expect(s.posts[1]!.body).toEqual(s.posts[0]!.body)
})

test('a merge request that waits again after a Dismiss can be dismissed again', async ({ page, baseURL }) => {
  const s = server({ [`${shop}/tasks/shop-dependencies/chat`]: { messages: [] } })
  const need = (since: string) => item({ kind: 'dependency', mr: 47, task: 'shop-dependencies', title: 'Update dependency react to v20', milestoneIID: 0, at: since })
  await start(page, baseURL, '/map?at=team-a/shop', wide, s, snapshot({ 'team-a/shop': [need(first)] }))
  const dismiss = panel(page).getByRole('button', { name: 'Dismiss Renovate !47' })
  await page.locator('[data-map-needs]').click()
  await dismiss.click()
  await expect(panel(page)).toContainText('Waiting for the operator…')
  await expect(dismiss).toBeDisabled()
  await change(page, { cards: [{ ...map.cards.find((c) => c.id === 'team-a/shop')!, needs: [need(later)] }] })
  await expect(dismiss).toBeEnabled()
  await expect(panel(page)).not.toContainText('Waiting for the operator…')
})

test('two issues of the queue: each waits for its own command', async ({ page, baseURL }) => {
  const s = server(queueWith(problemOf(421), problemOf(46)))
  const needs = [421, 46].map((iid) => item({ kind: 'problem', queue: true, issueIID: iid, milestoneIID: 0 }))
  await start(page, baseURL, '/map?at=team-a/shop/queue', wide, s, snapshot({}, [{ ...queue, needs }]))
  await page.locator('[data-map-needs]').click()
  const row = (iid: number) => panel(page).locator(`[data-map-need="queue-${iid}"]`)
  // It says … while its command is on its way.
  const resume = (iid: number) => row(iid).getByRole('button', { name: new RegExp(`Resume #${iid}|…`) })
  await resume(421).click()
  await expect(row(421)).toContainText('Waiting for the operator…')
  await expect(resume(421)).toBeDisabled()
  await expect(row(46)).not.toContainText('Waiting for the operator…')
  await resume(46).click()
  await expect(row(46)).toContainText('Waiting for the operator…')
  await expect(resume(46)).toBeDisabled()
  expect(bodies(s).map((b) => JSON.parse(b))).toEqual([421, 46].map((issue) => ({ cmd: 'resume', issue })))
  // The answers find their rows.
  s.gets[`${shop}/tasks/shop-loose/chat`] = { messages: [{ id: 9001, at: ago(0), role: 'user', kind: 'command', body: '{}', state: 'failed', reason: 'The operator refused it.' }] }
  await live(page, 'task')
  await expect(row(421)).toContainText('The operator refused it.')
  await expect(resume(421)).toBeEnabled()
  await expect(row(46)).toContainText('Waiting for the operator…')
})

for (const how of ['late', 'after a failure'] as const) {
  test(`the panel waits for who is signed in, known ${how}, and has the text`, async ({ page, baseURL }) => {
    const s = server()
    await start(page, baseURL, `/map?at=${id(283)}`, wide, s)
    await press(page, 't')
    await box(page).fill('Half a thought')
    let release = () => {}
    const slow = new Promise<void>((r) => (release = r))
    let asks = 0
    await page.route('**/api/v1/me', async (r) => {
      if (how === 'late') await slow
      else if (!asks++) return r.fulfill({ status: 500, json: { error: 'no database' } })
      return r.fallback()
    })
    await page.goto(`/map?at=${id(283)}&talk=1`)
    const loading = page.locator('[data-map-panel-loading]')
    await expect(loading).toBeVisible()
    await expect(panel(page)).toHaveCount(0)
    const [frame, header] = [page.getByRole('region', { name: 'Act on the card' }), await loading.boundingBox()]
    const before = await frame.boundingBox()
    // T asks for the text box of the same card.
    await press(page, 't')
    release()
    await shows(page, id(283))
    await expect(box(page)).toHaveValue('Half a thought')
    await expect(box(page)).toBeFocused()
    await expect(loading).toHaveCount(0)
    expect(await frame.boundingBox()).toEqual(before)
    expect((await panel(page).locator('header').boundingBox())!.height).toBe(header!.height)
    await box(page).fill('A whole thought')
    await page.reload()
    await still(page, id(283))
    await press(page, 't')
    await expect(box(page)).toHaveValue('A whole thought')
  })
}

test('the sheet can be closed before it is known who is signed in', async ({ page, baseURL }) => {
  await start(page, baseURL, `/map?at=${id(283)}`, narrow, server())
  await page.route('**/api/v1/me', () => {})
  await page.goto(`/map?at=${id(283)}&talk=1`)
  const sheet = page.getByRole('dialog')
  await expect(sheet.getByText('Loading…')).toBeFocused()
  await sheet.getByRole('button', { name: 'Close' }).click()
  await expect(sheet).toHaveCount(0)
})

test('with a text in both boxes the focus goes to the answer', async ({ page, baseURL }) => {
  const ask = refundsResponse.prompts![0]!
  const two = ['p-281-1', 'p-281-2'].map((p) => ({ ...ask, id: p }))
  const s = server({ [`${shop}/tasks/shop-281-implement`]: { ...refundsResponse, prompts: two } })
  await start(page, baseURL, `/map?at=${id(281)}`, wide, s, snapshot({ [id(281)]: two.map((p) => ({ ...question, key: p.id, promptID: p.id })) }))
  await press(page, 't')
  await expect(answer(page).first()).toBeFocused()
  await instead(page).click()
  await box(page).fill('A word to the pilot')
  await answer(page).nth(1).fill('Split them')
  for (const size of [narrow, wide]) {
    await page.setViewportSize(size)
    await expect(page.getByRole('dialog')).toHaveCount(size === narrow ? 1 : 0)
    await expect(answer(page).nth(1)).toBeFocused()
    // Longer than the panel waits to see where the focus went.
    await page.waitForTimeout(400)
    await expect(answer(page).nth(1)).toBeFocused()
    await expect(answer(page).nth(1)).toHaveValue('Split them')
    await expect(box(page)).toHaveValue('A word to the pilot')
  }
  await panel(page).getByRole('button', { name: 'Close' }).focus()
  await press(page, 't')
  await expect(answer(page).first()).toBeFocused()
  await press(page, 'Escape')
  await expect(panel(page)).toHaveCount(0)
  await press(page, 't')
  await expect(box(page)).toHaveValue('A word to the pilot')
  await expect(answer(page).first()).toBeFocused()
  // One who was in the text box stays there.
  await box(page).focus()
  await page.setViewportSize(narrow)
  await expect(page.getByRole('dialog')).toBeVisible()
  await expect(box(page)).toBeFocused()
})

for (const goes of ['the choice', 'the text box'] as const) {
  test(`${goes} goes while the menu of To: is open: the panel follows the map again`, async ({ page, baseURL }) => {
    const s = server(askedAt(first))
    await start(page, baseURL, `/map?at=${id(282)}`, wide, s, snapshot({}))
    await press(page, 't')
    await to(page).getByRole('combobox').click()
    await page.getByRole('option', { name: 'Pilot of %14' }).click()
    await expect(to(page)).toContainText('Pilot of %14')
    await to(page).getByRole('combobox').click()
    await expect(page.getByRole('option').first()).toBeVisible()
    if (goes === 'the choice') await change(page, { gone: [agent.id] })
    else await change(page, { cards: [{ ...map.cards.find((c) => c.id === id(282))!, needs: [question] }] })
    await expect(to(page).getByRole('combobox')).toHaveCount(0)
    await expect(page.getByRole('option')).toHaveCount(0)
    await zoomOut(page)
    await expect.poll(() => at(page)).not.toBe(id(282))
    await expect(panel(page)).not.toHaveAttribute('data-map-panel-card', id(282))
  })
}

// A low window has no room for the header above what one writes.
for (const size of [
  { width: 740, height: 340 },
  { width: 667, height: 320 },
  { width: 568, height: 300 },
  { width: 1280, height: 420 },
])
  test(`in a low window the box of the answer comes into view@${size.width}`, async ({ page, baseURL }) => {
    await start(page, baseURL, `/map?at=${id(281)}`, size, server())
    await still(page, id(281))
    await press(page, 't')
    await expect(answer(page)).toBeFocused()
    await expect.poll(() => free(answer(page))).toBe(true)
    // And again once one has read on in the pilot's chat below it.
    await instead(page).click()
    await expect(box(page)).toBeFocused()
    await expect(panel(page).locator('[data-map-talk]')).toContainText('two changes')
    await answer(page).evaluate((el) => {
      ;(document.activeElement as HTMLElement).blur()
      for (let e = el.parentElement; e; e = e.parentElement) e.scrollTop = e.scrollHeight
    })
    expect(await free(answer(page))).toBe(false)
    await press(page, 't')
    await expect(answer(page)).toBeFocused()
    await expect.poll(() => free(answer(page))).toBe(true)
  })

for (const width of [375, 390])
  test(`with large text the panel does not scroll sideways@${width}`, async ({ page, baseURL }) => {
    await page.addInitScript(() => document.addEventListener('DOMContentLoaded', () => (document.documentElement.style.fontSize = '200%')))
    await start(page, baseURL, `/map?at=${id(281)}`, { width, height: 812 }, server())
    await still(page, id(281))
    await press(page, 't')
    await expect(answer(page)).toBeFocused()
    await expect(panel(page).locator('[data-map-write]')).toBeVisible()
    expect(await panel(page).locator('[data-scroll="panel"]').evaluate((e) => e.scrollWidth - e.clientWidth)).toBe(0)
  })

// Three things on one card, the oldest first: a question, a proposal, a hold.
const three = [
  { ...question, key: 'k-q', at: ago(90) },
  item({ kind: 'proposal', proposalID: 7, key: 'k-p', title: 'Say what a refund does', at: ago(60) }),
  item({ kind: 'problem', issueIID: 284, hold: true, key: 'k-h', title: '#284 is held', at: ago(30) }),
]
const blocks = { 'k-h': 'issue-284', 'k-q': 'question-shop-281-implement-p-281-1' }
// A large card has fewer buttons, on a phone one, and says how many things wait.
for (const { on, what, opens, ...size } of [
  { ...desktop, on: m14, what: 'a milestone', opens: ['k-h', 'k-q'] },
  { ...desktop, on: id(281), what: 'an issue', opens: ['k-q'] },
  { width: 375, height: 812, on: 'team-a/shop/plan-loyalty', what: 'a plan', opens: ['k-h', 'k-q'] },
  { width: 375, height: 812, on: id(281), what: 'an issue', opens: ['k-q'] },
] as const)
  for (const keys of [false, true])
    test(`each button of ${what} opens the panel at its own need${keys ? ', with the keyboard' : ''}@${size.width}`, async ({ page, baseURL }) => {
      await start(page, baseURL, `/map?at=${on}`, size, server(), snapshot({ [on]: three }))
      await still(page, on)
      if (on === id(281)) {
        await expect(card(page, on).locator('[data-map-need-button]')).toHaveCount(size.width < 760 ? 1 : 2)
        await expect(card(page, on)).toContainText('3 things wait for you')
      }
      for (const key of opens) {
        const button = card(page, on).locator(`[data-map-need-button="${key}"]`)
        if (keys) {
          await button.focus()
          await press(page, 'Enter')
        } else await button.click()
        const block = panel(page).locator(`[data-map-need="${blocks[key]}"]`)
        await expect(block).toBeVisible()
        const inView = (e: Element) => {
          const b = e.getBoundingClientRect()
          return b.top >= 0 && (b.bottom <= innerHeight || b.top < innerHeight / 3)
        }
        await expect.poll(() => block.evaluate(inView)).toBe(true)
        // The first one comes right after the title.
        if (keys) await expect(key === 'k-h' ? block : panel(page).locator('header h2')).toBeFocused()
        await press(page, 'Escape')
        await expect(panel(page)).toHaveCount(0)
      }
    })

// What a card says, its panel and the list say too. The agent, the merge request and its
// pipeline are of a merged issue: one at work takes them in, and has no row for them.
const kinds = ['team-a/shop', m14, 'team-a/shop/m15', id(281), id(282), id(283), id(284), `${m14}/r1`, `${id(283)}/mr91`, `${id(283)}/mr91/p7001`, 'team-a/shop/plan-loyalty', besideCard.id, queue.id]
const ofMerged = { ...mapBeside, links: mapBeside.links.map((l) => (l.kind === 'belongs' ? { ...l, to: id(280) } : l)) }
for (const [what, needy] of [
  ['needs you', true],
  ['needs nobody', false],
] as const)
  test(`a card that ${what} has one word and one colour, in the panel and the list too`, async ({ page, baseURL }) => {
    const snap = snapshot({}, [queue], ofMerged)
    const cards = snap.cards.map((c) => ({ ...c, needs: needy ? [item({ kind: 'plan', key: `k-${c.id}` })] : undefined }))
    await start(page, baseURL, '/map?view=list', desktop, server(), { ...snap, cards })
    const tones = Object.fromEntries(await Promise.all(['warning', 'progress', 'success', 'danger'].map(async (t) => [await toneOf(page, t), t])))
    // The word on paper is a darker orange than the badge of the list.
    tones[await page.evaluate(() => {
      const el = document.body.appendChild(document.createElement('span'))
      el.style.color = 'var(--map-needs-fg)'
      const said = getComputedStyle(el).color
      el.remove()
      return said
    })] = 'warning'
    const said = (l: Locator) => l.evaluate((e) => [e.textContent!.trim(), getComputedStyle(e).color] as const).then(([word, colour]) => `${word}, ${tones[colour] ?? 'grey'}`)
    const list: Record<string, string> = {}
    for (const c of kinds) list[c] = await said(page.locator(`[data-map-row="${c}"] [data-slot="base"]`).first())
    if (needy) expect(new Set(Object.values(list))).toEqual(new Set(['Needs you, warning']))
    await page.getByRole('link', { name: 'Show the map' }).click()
    await press(page, 't')
    // On a project the box for a new plan takes the focus, and the panel stays with its
    // card until one leaves the box.
    await expect(box(page)).toBeFocused()
    await box(page).blur()
    for (const c of kinds) {
      await page.evaluate((to) => history.pushState({}, '', `/map?at=${encodeURIComponent(to)}`), c)
      await page.evaluate(() => window.dispatchEvent(new PopStateEvent('popstate', { state: {} })))
      await shows(page, c)
      await expect.poll(() => said(panel(page).locator('[data-map-panel-word]')), c).toBe(list[c])
      // A large card says after its word what happens now. The camera may still be on its
      // way there.
      const large = needy ? /\/i28[1-4]$/.test(c) : c === id(282)
      await expect(card(page, c).locator('[data-map-work-head]'), c).toHaveCount(large ? 1 : 0)
      expect(await card(page, c).locator('[data-map-link]').getAttribute('aria-label'), c).toMatch(new RegExp(`, ${list[c]!.split(', ')[0]}${large ? ', .+' : needy ? '(, .+)?' : '(, After #\\d+)?'}$`))
      // A small card has only the sign; on a tile its word has the colour one
      // reads there, and the state is the fill. So it is in the header of a large card.
      // A low milestone has the buttons in place of the word: their label is not it.
      const [says] = list[c]!.split(', ')
      const word = card(page, c).locator('article').getByText(says!, { exact: true }).and(page.locator(':not([data-slot="label"])')).first()
      const solid = await card(page, c).locator('article').evaluate((e) => (!e.classList.contains('bg-(--fill)') && !e.querySelector('[data-map-work-head]') ? '' : e.classList.contains('[--fill:var(--accent-2)]') ? 'warning' : e.classList.contains('[--fill:var(--map-run)]') ? 'progress' : ''))
      if (await word.count()) expect(solid ? `${says}, ${solid}` : await said(word), `the card ${c}`).toBe(list[c])
    }
  })
