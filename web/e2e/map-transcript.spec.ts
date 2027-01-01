// The live transcript on the live map (docs/specs/desk-live-map.spec.md, "B. Plan on the
// map"): on the page of an issue at work, in its large card and in the panel, which share
// one stream, and only for who may read it. The stream is the fake one of live-map.ts.
import { expect, test, type Page } from '@playwright/test'
import type { Entry, MapCard, MapSnapshot } from '../src/generated/views'
import { a11yViolations, innerScrollers, widths } from './desk'
import { pipelineJobs } from './fixtures/ciJobs'
import { ago } from './fixtures/clock'
import { agentCard, map } from './fixtures/map'
import { answers, task282 } from './fixtures/mapPages'
import { issueID, m14, workMap } from './fixtures/mapWork'
import { journeyAt } from './journey'
import { card, change, covers, end, open, say, still, transcripts } from './live-map'

const i282 = `${m14}/i282`
const desktop = { width: 1280, height: 800 }
type Size = { width: number; height: number }
const shop = '/projects/team-a/shop'
const url = `/api/v1${shop}/tasks/${task282.name}/transcript`
const thread = { [`${shop}/tasks/${task282.name}/thread`]: { parts: [{ target: 'issue', iid: 282, webURL: 'https://gitlab.example.com/team-a/shop/-/issues/282', notes: [] }] } }
const run = (task: string) => ({ task, pod: task, run: `${task}#2` })

// #282 is at work in a task of its own, at this step.
const working = (step: string, granted = true): MapCard[] => {
  const issue = map.cards.find((c) => c.id === i282)!
  return [
    { ...agentCard, agentInfo: { ...agentCard.agentInfo!, task: task282.name, step } },
    { ...issue, issueInfo: { state: 'active', stage: 'working', task: task282.name, mergeRequestIID: 92, work: { state: 'working', run: { state: 'working', task: task282.name, issueIID: 282, since: ago(12), step } }, ...(granted && { transcript: run(task282.name) }) } },
  ]
}
const snapshot = (granted = true): MapSnapshot => ({ ...map, cards: map.cards.map((c) => working('reviewing', granted).find((w) => w.id === c.id) ?? c) })
const inCI: MapCard = { ...working('')[1]!, pipelines: [pipelineJobs({ Running: 1, Passed: 3 }, { id: 7001 })], issueInfo: { state: 'active', stage: 'ci', task: task282.name, mergeRequestIID: 92, work: { state: 'waiting', wait: { kind: 'ci', since: ago(1) } } } }

const start = (page: Page, baseURL: string | undefined, path: string, size: Size = desktop, snap = snapshot()) =>
  open(page, baseURL, path, size, snap, async (p) => {
    await p.route('**/api/v1/**', async (r) => {
      const path = new URL(r.request().url()).pathname.slice('/api/v1'.length)
      const all: Record<string, unknown> = { ...answers, ...thread }
      return r.request().method() === 'GET' && path in all ? r.fulfill({ status: 200, json: all[path] }) : r.fallback()
    })
  })

const over = (page: Page) => page.locator('[data-map-page]')
const inStep = (page: Page, key: string) => over(page).locator(`[data-map-step="${key}"] [data-map-transcript]`)
const panel = (page: Page) => page.locator('[data-map-panel]')
const lines = (page: Page, id: string) => card(page, id).locator('[data-map-said]')
const panelLines = (page: Page) => panel(page).locator('[data-map-said]')
const says = (text: string): Partial<Entry> => ({ time: ago(0), kind: 'says', text })
const opened = (page: Page) => expect.poll(() => transcripts(page)).toEqual([{ url, open: true }])
const closed = (page: Page) => expect.poll(async () => (await transcripts(page)).map((t) => t.open)).toEqual([false])
// longer than the half second after which a stream opens.
const waited = (page: Page) => page.waitForTimeout(900)

for (const size of widths) {
  test(`on the page of an issue one reads the lines as they come@${size.width}`, journeyAt(size.width), async ({ page, baseURL }) => {
    const problems = await start(page, baseURL, `/map?at=${i282}&page=1`, size)
    const live = inStep(page, 'review')
    await expect(live).toContainText('Waiting for the run…')
    await opened(page)
    await say(page, says('I read the list first.'))
    await expect(live).toContainText('I read the list first.')
    await say(page, { time: ago(0), kind: 'tool', tool: 'Bash', input: 'go test ./internal/payments' }, says('The newest <b>line</b>.'))
    await expect(live).toContainText('go test ./internal/payments')
    // The newest is the last one, and nothing in it is markup.
    await expect(live.locator('.entry').last()).toContainText('The newest')
    await expect(live.locator('.entry b')).toHaveCount(0)
    expect(await innerScrollers(page)).toEqual([])
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)
    // At its next step the lines go along, in the same stream.
    await change(page, { cards: working('run implementer') })
    await expect(inStep(page, 'write')).toContainText('I read the list first.')
    await expect(live).toHaveCount(0)
    await waited(page)
    await opened(page)
    expect(problems).toEqual({ unknownAPI: [], otherOrigin: [], csp: [], pageErrors: [] })
  })

  test(`without the grant nothing says that there is a transcript@${size.width}`, async ({ page, baseURL }) => {
    await start(page, baseURL, `/map?at=${i282}`, size, snapshot(false))
    await still(page, i282)
    await waited(page)
    await expect(card(page, i282).locator('[data-map-lines]')).toHaveCount(0)
    await page.keyboard.press('t')
    await expect(panel(page).locator('[data-map-to]')).toContainText('Agent of #282')
    await expect(panel(page).locator('[data-map-lines]')).toHaveCount(0)
    await waited(page)
    expect(await transcripts(page)).toEqual([])
    await page.goto(`/map?at=${i282}&page=1`)
    await expect(over(page).locator('[data-map-step="review"]')).toBeVisible()
    await waited(page)
    await expect(over(page).getByText(/transcript/i)).toHaveCount(0)
    await expect(over(page).getByRole('region', { name: /transcript/i })).toHaveCount(0)
    expect(await transcripts(page)).toEqual([])
  })

  test(`by keyboard: card, panel and page share one stream, which closes after one leaves@${size.width}`, async ({ page, baseURL }) => {
    await start(page, baseURL, `/map?at=${i282}`, size)
    await still(page, i282)
    await opened(page)
    await say(page, says('One'), says('Two'), says('Three'), says('Four'), says('Five'))
    await expect(lines(page, i282)).toHaveText(['Two', 'Three', 'Four', 'Five'])
    await page.keyboard.press('t')
    await expect(panelLines(page)).toHaveText(['Three', 'Four', 'Five'])
    // The text box stands still while one types and lines come.
    const box = panel(page).locator('[data-map-box] textarea')
    await expect(box).toBeFocused()
    await page.keyboard.type('Use the helper')
    const before = (await box.boundingBox())!.y
    await say(page, says('A line that is far too long for a row. '.repeat(20)))
    await expect(panelLines(page).last()).toContainText('far too long')
    expect((await box.boundingBox())!.y).toBe(before)
    await page.keyboard.press('Escape')
    await expect(panel(page)).toHaveCount(0)
    await still(page, i282)
    await card(page, i282).locator('[data-map-link]').focus()
    await page.keyboard.press('Enter')
    await expect(inStep(page, 'review')).toContainText('One')
    await waited(page)
    await opened(page)
    await page.keyboard.press('Escape')
    await expect(over(page)).toHaveCount(0)
    await page.keyboard.press('0')
    await closed(page)
  })

  test(`from the list one reads it on the page, and it closes on the way back@${size.width}`, async ({ page, baseURL }) => {
    await start(page, baseURL, '/map?view=list', size)
    await waited(page)
    expect(await transcripts(page)).toEqual([])
    await page.getByRole('link', { name: /^Open: #282/ }).focus()
    await page.keyboard.press('Enter')
    await opened(page)
    await say(page, says('From the list'))
    await expect(inStep(page, 'review')).toContainText('From the list')
    await page.keyboard.press('Escape')
    await expect(over(page)).toHaveCount(0)
    await closed(page)
  })

  for (const colorScheme of ['light', 'dark'] as const)
    test(`the lines on the card and on the page are accessible, ${colorScheme}@${size.width}`, async ({ page, baseURL }) => {
      await page.emulateMedia({ colorScheme })
      await start(page, baseURL, `/map?at=${i282}`, size)
      await still(page, i282)
      await opened(page)
      await say(page, { kind: 'step', stepNo: 3, step: 'run implementer', status: 'started' }, { kind: 'thinks', text: 'Where is the list?' }, { kind: 'tool', tool: 'Bash', input: 'ls' }, says('Here it is.'))
      await expect(lines(page, i282)).toHaveCount(4)
      expect(await a11yViolations(page, [`[data-map-card="${i282}"]`])).toEqual([])
      await card(page, i282).locator('[data-map-link]').focus()
      await page.keyboard.press('Enter')
      await expect(inStep(page, 'review')).toContainText('Here it is.')
      expect(await a11yViolations(page, ['[data-map-page]'])).toEqual([])
    })
}

test('a run that ends while one reads leaves its lines in their step and says so', async ({ page, baseURL }) => {
  await start(page, baseURL, `/map?at=${i282}&page=1`)
  await opened(page)
  await say(page, says('The last thing I did.'))
  await change(page, { cards: [inCI], gone: [agentCard.id], goneLinks: [{ from: agentCard.id, to: i282, kind: 'on' }] })
  await expect(over(page).locator('[data-map-step="ci"]')).toHaveAttribute('data-step-state', 'now')
  await expect(inStep(page, 'review')).toContainText('The last thing I did.')
  await expect(inStep(page, 'review')).toContainText('The run has ended.')
  await end(page, 'pod stopped')
  await expect(inStep(page, 'review')).toContainText('The last thing I did.')
  await expect(over(page).getByRole('button', { name: 'Reconnect' })).toHaveCount(0)
  // Less and More open it again as it was.
  await over(page).getByRole('button', { name: 'Less about Review' }).click()
  await over(page).getByRole('button', { name: 'More about Review' }).click()
  await expect(inStep(page, 'review')).toContainText('The last thing I did.')
  await waited(page)
  expect(await transcripts(page)).toEqual([{ url, open: false }])
})

test('the panel keeps the lines of a run that ends while one reads, though the pilot reads the box then', async ({ page, baseURL }) => {
  await start(page, baseURL, `/map?at=${i282}`)
  await still(page, i282)
  await page.keyboard.press('t')
  await opened(page)
  await say(page, says('The last thing I did.'))
  await expect(panelLines(page)).toHaveText(['The last thing I did.'])
  // With the focus in the box the reader would stay.
  await panel(page).locator('header h2').focus()
  await change(page, { cards: [inCI], gone: [agentCard.id], goneLinks: [{ from: agentCard.id, to: i282, kind: 'on' }] })
  await expect(panel(page).locator('[data-map-to]')).toContainText('Pilot of %14')
  await expect(panelLines(page)).toHaveText(['The last thing I did.'])
  await expect(panel(page).locator('[data-map-lines-head]')).toHaveText('The run has ended')
})

test('a card one reads while the pod is starting gets its lines once they can be read', async ({ page, baseURL }) => {
  await start(page, baseURL, `/map?at=${i282}`)
  await still(page, i282)
  await opened(page)
  await end(page, 'pod not available')
  await expect(card(page, i282).locator('[data-map-lines-head]')).toHaveText('The transcript is not available')
  await expect.poll(async () => (await transcripts(page)).map((t) => t.open)).toEqual([false, true])
  await say(page, says('Now I run.'))
  await expect(lines(page, i282)).toHaveText(['Now I run.'])
  await expect(card(page, i282).locator('[data-map-lines-head]')).toHaveText('Live transcript')
})

// Of a milestone with ten issues at work, each in its card.
const ten = workMap(...Array<'write'>(10).fill('write'))
const busy: MapSnapshot = { ...ten, cards: ten.cards.map((c) => (c.kind === 'issue' && c.issueInfo?.facts ? { ...c, issueInfo: { ...c.issueInfo, transcript: run(c.issueInfo.task!) } } : c)) }

test('the card has the same place and height with every line', async ({ page, baseURL }) => {
  await open(page, baseURL, `/map?at=${issueID(1510)}`, { width: 1440, height: 900 }, busy)
  await covers(page, issueID(1510))
  await still(page, issueID(1510))
  const places = () => page.locator('[data-map-card]').evaluateAll((all) => all.map((e) => { const b = e.getBoundingClientRect(); return [(e as HTMLElement).dataset.mapCard, b.x, b.y, b.width, b.height].join(' ') }))
  await expect.poll(async () => (await transcripts(page)).length).toBe(1)
  const before = await places()
  for (const n of [1, 2, 3, 4, 5, 6]) {
    await say(page, says(`Line ${n}. ${'It goes on and on. '.repeat(n * 10)}`))
    await expect(lines(page, issueID(1510)).last()).toContainText(`Line ${n}.`)
    expect(await places()).toEqual(before)
  }
  await expect(lines(page, issueID(1510))).toHaveCount(4)
})

test('zooming quickly over ten agents opens no stream', async ({ page, baseURL }) => {
  // Without a flight each card is there at once. What one does runs in the page: a slow
  // machine must not turn a look into half a second.
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await open(page, baseURL, `/map?at=${m14}`, { width: 1440, height: 900 }, busy)
  await still(page, m14)
  const ids = Array.from({ length: 10 }, (_, n) => issueID(1510 + n))
  const seen = await page.evaluate(async (ids) => {
    const until = async (is: () => boolean) => {
      for (let n = 0; n < 200 && !is(); n++) await new Promise((r) => setTimeout(r, 10))
      return is()
    }
    const seen: string[] = []
    for (const id of ids) {
      const link = () => document.querySelector<HTMLElement>(`[data-map-card="${id}"] [data-map-link]`)
      if (!(await until(() => !!link()))) continue
      link()!.click()
      if (await until(() => !!document.querySelector(`[data-map-card="${id}"] [data-map-lines]`))) seen.push(id)
      document.body.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }))
      await until(() => !document.querySelector('[data-map-lines]'))
    }
    return seen
  }, ids)
  expect(seen).toEqual(ids)
  await waited(page)
  expect(await transcripts(page)).toEqual([])
})

test("the planner's card says that it has no transcript, only when the server does", async ({ page, baseURL }) => {
  const plan = map.cards.find((c) => c.kind === 'plan')!
  const planner = (noTranscript?: boolean): MapCard => ({ id: `${plan.id}/agent`, kind: 'agent', namespace: plan.namespace, project: plan.project, parent: plan.id, title: plan.title, state: 'running', agentInfo: { role: 'planner', noTranscript } })
  const planning = (noTranscript?: boolean): MapSnapshot => ({ ...map, cards: [...map.cards, planner(noTranscript)], links: [...map.links, { from: `${plan.id}/agent`, to: plan.id, kind: 'on' }] })
  await start(page, baseURL, `/map?at=${plan.id}/agent`, desktop, planning(true))
  await covers(page, `${plan.id}/agent`)
  await expect(card(page, `${plan.id}/agent`)).toContainText('Its work has no transcript here')
  await change(page, { cards: [planner()] })
  await expect(card(page, `${plan.id}/agent`)).not.toContainText('transcript')
  // A new page has the first map again.
  await page.goto('/map?view=list')
  await expect(page.locator(`[data-map-row="${plan.id}/agent"]`)).toContainText('Its work has no transcript here')
})
