// Tests of the live map's parts without a DOM (src/map/): npm test.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { faceScale, fit, flight, onScreen, stepOf, zoomAt } from '../src/map/camera.ts'
import { connections, describe, pageOf, problemText } from '../src/map/describe.ts'
import { linesOf } from '../src/map/lines.ts'
import { applyChange, found, nearest, renew } from '../src/map/mapStore.ts'
import { columnsFor, emptyMemory, isRound, place } from '../src/map/places.ts'

const now = Date.parse('2026-12-30T12:00:00Z')
const view = { w: 1200, h: 800, left: 20, right: 20, top: 80, bottom: 20 }
const near = (a, b, by = 1e-6) => assert.ok(Math.abs(a - b) < by, `${a} is not ${b}`)

const project = (name, state = 'idle') => ({ id: `team-a/${name}`, kind: 'project', namespace: 'team-a', project: name, title: name, state, projectInfo: { path: `acme/${name}`, state: { state: state === 'running' ? 'working' : 'idle' } } })
const milestone = (p, iid, state = 'running', extra = {}) => ({
  id: `team-a/${p}/m${iid}`, kind: 'milestone', parent: `team-a/${p}`, namespace: 'team-a', project: p, milestoneIID: iid, iid, title: `M${iid}`, state,
  milestoneInfo: { state, merged: 1, total: 4, ...extra },
})
const issue = (p, m, iid, extra = {}) => ({
  id: `team-a/${p}/m${m}/i${iid}`, kind: 'issue', parent: `team-a/${p}/m${m}`, namespace: 'team-a', project: p, milestoneIID: m, iid, title: `Issue ${iid}`, state: 'waiting',
  issueInfo: { state: 'pending', ...extra },
})
const agent = (p, m, iid) => ({
  id: `team-a/${p}/t/${p}-${iid}`, kind: 'agent', parent: `team-a/${p}/m${m}`, namespace: 'team-a', project: p, milestoneIID: m, iid, title: `Issue ${iid}`, state: 'running',
  agentInfo: { role: 'implement', task: `${p}-${iid}`, since: '2026-12-30T11:40:00Z' },
})
const mr = (p, m, iid, n) => ({ id: `team-a/${p}/m${m}/i${iid}/mr${n}`, kind: 'mergeRequest', parent: `team-a/${p}/m${m}`, namespace: 'team-a', project: p, milestoneIID: m, iid: n, title: `Issue ${iid}`, state: 'running', mergeInfo: {} })
const pipeline = (p, m, iid, n) => ({ id: `team-a/${p}/m${m}/i${iid}/mr${n}/p9`, kind: 'pipeline', parent: `team-a/${p}/m${m}`, namespace: 'team-a', project: p, iid: 9, title: 'Pipeline', state: 'running' })
const link = (from, to, kind) => ({ from: from.id, to: to.id, kind })

// shop builds M12: #7 with an agent, a merge request and its pipeline, #8
// waits for #7; docs is idle.
const shop = project('shop', 'running')
const docs = project('docs')
const m12 = milestone('shop', 12)
const [i7, i8] = [issue('shop', 12, 7, { stage: 'working' }), issue('shop', 12, 8, { waitsFor: [7] })]
const [a7, mr70, p9] = [agent('shop', 12, 7), mr('shop', 12, 7, 70), pipeline('shop', 12, 7, 70)]
const cards = [docs, shop, m12, i7, mr70, p9, i8, a7]
const links = [link(shop, m12, 'owns'), link(a7, i7, 'on'), link(mr70, i7, 'belongs'), link(p9, mr70, 'on'), link(i8, i7, 'waitsFor')]

const overlap = (a, b) => a.x < b.x + b.w - 0.01 && b.x < a.x + a.w - 0.01 && a.y < b.y + b.h - 0.01 && b.y < a.y + a.h - 0.01
const within = (a, b) => a.x >= b.x && a.y >= b.y && a.x + a.w <= b.x + b.w + 0.01 && a.y + a.h <= b.y + b.h + 0.01
const box = (l, c) => l.placed.get(c.id).box

test('fit shows a box in the middle of the free part of the window', () => {
  const b = { x: 100, y: 200, w: 600, h: 300 }
  const r = onScreen(b, fit(b, view), view)
  near(r.x + r.w / 2, (20 + 1180) / 2)
  near(r.y + r.h / 2, (80 + 780) / 2)
  assert.ok(r.w <= 1160.001 && r.h <= 700.001 && (r.w > 1159 || r.h > 699))
})

test('zooming keeps the point under the pointer', () => {
  const cam = { x: 50, y: 60, s: 1 }
  const at = (c) => [(300 - view.w / 2) / c.s + c.x, (500 - view.h / 2) / c.s + c.y]
  const [x, y] = at(cam)
  const [x2, y2] = at(zoomAt(cam, view, 300, 500, 3.7))
  near(x, x2)
  near(y, y2)
})

test('a card shows more the wider it is, and its text never shrinks at a step', () => {
  assert.deepEqual([40, 100, 200, 400, 900].map(stepOf), [0, 1, 2, 3, 4])
  for (let w = 72; w < 2000; w++) assert.ok(faceScale(stepOf(w), w) >= 0.74, `at ${w}`)
})

test('a flight starts here, ends there, and pulls back on a long way', () => {
  const from = { x: 0, y: 0, s: 2 }
  const to = { x: 5000, y: 0, s: 2 }
  const f = flight(from, to, 1200)
  near(f.at(0).x, 0, 1e-3)
  near(f.at(0).s, 2, 1e-3)
  assert.deepEqual(f.at(1), to)
  assert.ok(f.at(0.5).s < 1)
  assert.ok(flight(from, { x: 0, y: 0, s: 4 }, 1200).at(0.5).s > 2, 'a pure zoom only goes in')
})

test('every card has a place, issues in their milestone and what runs beside it', () => {
  const l = place(cards, links, emptyMemory(), 1.5)
  assert.equal(l.placed.size, cards.length)
  const big = box(l, m12)
  for (const c of [i7, i8]) assert.ok(within(box(l, c), big), `${c.id} is not in its milestone`)
  for (const c of [a7, mr70, p9, shop, docs]) assert.ok(!overlap(box(l, c), big), `${c.id} covers the milestone`)
  assert.ok(big.w > box(l, shop).w && box(l, shop).w > box(l, docs).w, 'the milestone is largest, an idle project smallest')
  assert.ok(isRound(a7) && isRound(p9) && !isRound(mr70))
  near(box(l, a7).w, box(l, a7).h)
  for (const p of l.placed.values()) assert.ok(within(p.box, l.all))
})

test('no two cards on one level overlap, however many there are', () => {
  const many = [shop, m12]
  const ties = []
  for (let i = 1; i <= 14; i++) {
    const [c, a, r, q] = [issue('shop', 12, i), agent('shop', 12, i), mr('shop', 12, i, 100 + i), pipeline('shop', 12, i, 100 + i)]
    many.push(c, a, r, q)
    ties.push(link(a, c, 'on'), link(r, c, 'belongs'), link(q, r, 'on'))
  }
  for (let i = 0; i < 25; i++) many.push(project(`p${i}`), milestone('shop', 20 + i, 'waiting', { position: i + 2 }))
  const all = [...place(many, ties, emptyMemory(), 1.5).placed.values()]
  assert.equal(all.length, many.length)
  all.forEach((a, i) => {
    for (const b of all.slice(i + 1)) if (a.inside === b.inside) assert.ok(!overlap(a.box, b.box), `${a.card.id} covers ${b.card.id}`)
  })
})

test('a companion merge request and an early pipeline get their own room', () => {
  const second = { ...mr('shop', 12, 7, 5), id: `${i7.id}/c/acme/api!5` }
  const early = { ...p9, id: `${i8.id}/p3` }
  const l = place([...cards, second, early], [...links, link(second, i7, 'belongs'), link(early, i8, 'on')], emptyMemory(), 1.5)
  assert.ok(!overlap(box(l, second), box(l, mr70)))
  assert.ok(l.placed.has(early.id))
})

test('a card keeps its place when others come and go, and a new one fills the gap', () => {
  const memory = emptyMemory()
  const i9 = issue('shop', 12, 9)
  const before = place([...cards, i9], links, memory, 1.5)
  const gone = place(cards.filter((c) => c !== i7), links, memory, 1.5)
  for (const c of [i8, m12, shop, docs]) assert.deepEqual(box(gone, c), box(before, c))
  const i6 = issue('shop', 12, 6)
  const back = place([...cards.filter((c) => c !== i7), i6], links, memory, 1.5)
  assert.deepEqual(box(back, i6), box(before, i7))
  // The memory is what is kept in the browser: a reload changes nothing.
  assert.deepEqual(place([...cards, i9], links, JSON.parse(JSON.stringify(memory)), 1.5).placed.get(m12.id).box, box(before, m12))
})

test('waiting milestones and plans stand small beside the project', () => {
  const next = milestone('shop', 13, 'waiting', { position: 2 })
  const plan = { ...project('shop'), id: 'team-a/shop/plan/p1', kind: 'plan', parent: shop.id, projectInfo: undefined, planInfo: { name: 'p1', phase: 'Idle', drafts: [] } }
  const l = place([...cards, next, plan], links, emptyMemory(), 1.5)
  for (const c of [next, plan]) assert.ok(box(l, c).w < box(l, m12).w / 2 && box(l, c).y < box(l, m12).y)
  // Alone, the next milestone is the big one.
  assert.equal(box(place([shop, next], [], emptyMemory(), 1.5), next).w, box(l, m12).w)
})

test('the columns follow the window and stay while the page is open', () => {
  assert.equal(columnsFor(3, 0.6), 1)
  assert.equal(columnsFor(4, 1.5), 2)
  const memory = { ...emptyMemory(), columns: 1 }
  const six = Array.from({ length: 6 }, (_, i) => [project(`w${i}`, 'running'), milestone(`w${i}`, 1)]).flat()
  place(six, [], memory, 1.5)
  assert.equal(memory.columns, 1)
  place(six, [], memory, 1.5, true)
  assert.ok(memory.columns > 1)
})

const screen = (l, cam) => (id) => {
  const p = l.placed.get(id)
  return p ? onScreen(p.box, cam, view) : null
}

test('thin lines show only for the card in hand or in an open milestone', () => {
  const l = place(cards, links, emptyMemory(), 1.5)
  const at = screen(l, fit(l.all, view))
  const kinds = (active, open) => linesOf(links, l, at, view, active, open).map((x) => x.kind).sort()
  assert.deepEqual(kinds(null, null), ['belongs', 'on', 'on', 'owns'])
  assert.deepEqual(kinds(i8.id, null), ['belongs', 'on', 'on', 'owns', 'waitsFor'])
  assert.deepEqual(kinds(null, m12.id), ['belongs', 'on', 'on', 'owns', 'waitsFor'])
  assert.deepEqual(linesOf(links, l, at, view, i8.id, null).filter((x) => x.mine).map((x) => x.kind), ['waitsFor'])
})

// through are the points of a line's path, its corners cut short.
const through = (path) => {
  const nums = [...path.matchAll(/-?[\d.]+,-?[\d.]+/g)].map((m) => m[0].split(',').map(Number))
  return nums.slice(1).flatMap((q, i) => Array.from({ length: 20 }, (_, k) => [nums[i][0] + ((q[0] - nums[i][0]) * k) / 20, nums[i][1] + ((q[1] - nums[i][1]) * k) / 20]))
}

test('no line runs behind a card it has nothing to do with', () => {
  const m = milestone('shop', 12)
  const issues = Array.from({ length: 14 }, (_, i) => issue('shop', 12, i + 1))
  const runs = [agent('shop', 12, 3), agent('shop', 12, 9)]
  const merges = [mr('shop', 12, 3, 91), mr('shop', 12, 6, 92)]
  const queued = [13, 14, 15].map((iid) => milestone('shop', iid, 'waiting'))
  const all = [shop, m, ...issues, ...runs, ...merges, ...queued]
  const ls = [
    link(shop, m, 'owns'), ...queued.map((q) => link(shop, q, 'owns')),
    link(runs[0], issues[2], 'on'), link(runs[1], issues[8], 'on'), link(merges[0], issues[2], 'belongs'), link(merges[1], issues[5], 'belongs'),
    ...issues.flatMap((a) => issues.filter((b) => b !== a).map((b) => link(a, b, 'waitsFor'))),
  ]
  const l = place(all, ls, emptyMemory(), 1.5)
  const at = screen(l, fit(l.all, view))
  const drawn = linesOf(ls, l, at, view, null, m.id)
  assert.equal(drawn.length, ls.length)
  for (const line of drawn) {
    const [, from, to] = line.key.split(' ')
    for (const [id, p] of l.placed) {
      if (id === from || id === to || (id === m.id && line.kind !== 'owns')) continue
      const b = at(id)
      const hit = through(line.path).find(([x, y]) => x > b.x + 1 && x < b.x + b.w - 1 && y > b.y + 1 && y < b.y + b.h - 1)
      assert.equal(hit, undefined, `${line.key} runs behind ${id}, depth ${p.depth}`)
    }
  }
})

test('from far away a line ends at the milestone, not at an issue nobody sees', () => {
  const l = place(cards, links, emptyMemory(), 1.5)
  const far = { ...fit(l.all, view), s: 0.1 }
  const keys = linesOf(links, l, screen(l, far), view, null, null).map((x) => x.key)
  assert.ok(keys.includes(`on ${a7.id} ${m12.id}`))
  assert.ok(!keys.some((k) => k.includes(i7.id + ' ') || k.endsWith(i7.id)))
})

test('a change keeps what did not change, and a fresh map after a lost connection too', () => {
  const m = { cards, links, problems: [] }
  const i7b = { ...i7, state: 'done' }
  const next = applyChange(m, { cards: [i7b], gone: [a7.id], goneLinks: [links[1]], links: [], problems: null })
  assert.equal(next.cards.find((c) => c.id === i7.id), i7b)
  assert.equal(next.cards.find((c) => c.id === i8.id), i8)
  assert.ok(!next.cards.some((c) => c.id === a7.id))
  assert.equal(next.links.length, links.length - 1)
  assert.equal(next.problems, m.problems)
  const fresh = renew(next, JSON.parse(JSON.stringify(m)))
  assert.equal(fresh.cards.find((c) => c.id === i8.id), i8)
  assert.notEqual(fresh.cards.find((c) => c.id === i7.id), i7b)
})

test('a link to a card that is gone leads to the closest one around it', () => {
  const has = (id) => cards.some((c) => c.id === id)
  assert.equal(nearest(`${i8.id}/mr80`, has), i8.id)
  assert.equal(nearest(`${m12.id}/i99`, has), m12.id)
  assert.equal(nearest('team-a/gone/m1', has), null)
})

test('find matches titles and numbers, the best start first', () => {
  const text = (c) => `${describe(c, now).ref} ${c.title}`
  assert.deepEqual(found(cards, 'issue 8', text), [i8])
  assert.equal(found(cards, '#7', text)[0], i7)
  assert.deepEqual(found(cards, '  ', text), [])
})

test('the words of a card', () => {
  const line = (c) => { const d = describe(c, now); return [d.kind, d.ref, d.word, d.tone, d.line] }
  assert.deepEqual(line(m12), ['Milestone', '%12', 'Running', 'progress', '1 of 4 merged'])
  assert.deepEqual(line(i7).slice(0, 4), ['Issue', '#7', 'Working', 'neutral'])
  assert.deepEqual(line(i8), ['Issue', '#8', 'Waiting', 'neutral', 'After #7'])
  assert.deepEqual(line({ ...i7, state: 'done', issueInfo: { state: 'merged', mergeRequestIID: 70 } }), ['Issue', '#7', 'Merged', 'success', '!70'])
  assert.deepEqual(line(a7), ['Implementer', '#7', 'Running', 'progress', 'For 20m'])
  assert.equal(describe({ ...mr70, mergeInfo: { ci: 'Failed', failedJobs: ['test', 'lint'] } }, now).facts[0].text, 'test, lint')
})

test('a card that needs an owner is orange, whatever its state is', () => {
  const d = describe({ ...m12, needs: [{ kind: 'prompt', reason: 'needsInput', title: 'x' }] }, now)
  assert.deepEqual([d.word, d.tone, d.facts.at(-1).label], ['Running', 'warning', '1 thing needs you'])
})

test('a command turns slow by the time alone', () => {
  const run = (since) => describe({ ...a7, agentInfo: { ...a7.agentInfo, activity: { since } } }, now)
  assert.equal(run('2026-12-30T11:55:00Z').word, 'Running')
  assert.deepEqual([run('2026-12-30T11:45:00Z').word, run('2026-12-30T11:45:00Z').tone], ['Slow', 'danger'])
})

test('every card but a merge request and a pipeline has a page', () => {
  assert.deepEqual(pageOf(i7), { name: 'issue', params: { namespace: 'team-a', name: 'shop', iid: '12', issue: '7' } })
  assert.deepEqual(pageOf(a7).params.task, 'shop-7')
  assert.deepEqual(pageOf({ ...i7, milestoneIID: undefined }).query, { tab: 'loose' })
  assert.equal(pageOf(mr70), null)
  assert.equal(pageOf(p9), null)
})

test('the top bar names the reason and when it ends', () => {
  const p = problemText({ kind: 'usageLimit', engine: 'claude', until: '2026-12-30T14:00:00Z' }, now)
  assert.equal(p.word, 'Usage limit reached')
  assert.match(p.text, /^claude: Runs wait until /)
})

test('connections: the other end of every line, named from where one stands', () => {
  const cards = new Map(['a', 'b', 'c'].map((id) => [id, { id }]))
  const links = [
    { from: 'b', to: 'a', kind: 'waitsFor' },
    { from: 'c', to: 'b', kind: 'belongs' },
    { from: 'b', to: 'gone', kind: 'waitsFor' },
  ]
  const at = (id) => connections(id, links, (x) => cards.get(x)).map((c) => [c.word, c.cards.map((x) => x.id)])
  assert.deepEqual(at('b'), [['Waits for', ['a']], ['Attached', ['c']]])
  assert.deepEqual(at('a'), [['Next after this', ['b']]])
  assert.deepEqual(at('c'), [['Belongs to', ['b']]])
})

test('places of a milestone that is gone are forgotten', () => {
  const memory = emptyMemory()
  place(cards, [], memory, 1.6)
  assert.ok(memory.slots[`in ${m12.id}`])
  place([docs, shop], [], memory, 1.6)
  assert.deepEqual(Object.keys(memory.slots).filter((k) => k.includes(m12.id)), [])
})
