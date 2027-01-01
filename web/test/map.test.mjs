// Tests of the live map's parts without a DOM (src/map/): npm test.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { counts, fit, fitSheet, flight, largeReads, leastOf, onScreen, onwardTo, openFrom, opens, readingWidth, rowReads, slid, stepOf, target, zoomAt } from '../src/map/camera.ts'
import { barOf, comesAfter, connections, describe, pageOf, problemText, workOf } from '../src/map/describe.ts'
import { bandHolds, tileText } from '../src/map/face.ts'
import { inside, linesOf, lostOf, ownersOf } from '../src/map/lines.ts'
import { applyChange, found, nearest, renew } from '../src/map/mapStore.ts'
import { detourOf, keyOf, measures, most, wayOf, waysOf } from '../src/map/ways.ts'
import { emptyMemory, gridOf, isRound, leastsOf, lowest, memoryFrom, place } from '../src/map/places.ts'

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

test('a card shows more the wider it is, and one to read is just wide enough for everything', () => {
  assert.deepEqual([40, 100, 200, 400, 900].map(stepOf), [0, 1, 2, 3, 4])
  const b = { x: 100, y: 200, w: 60, h: 30 }
  const r = onScreen(b, fit(b, view, readingWidth), view)
  near(r.w, readingWidth)
  near(r.x + r.w / 2, (20 + 1180) / 2)
  near(r.y + r.h / 2, (80 + 780) / 2)
  assert.equal(stepOf(readingWidth), 4)
  // A phone is narrower than that: the card takes its width.
  const phone = { ...view, w: 375 }
  near(onScreen(b, fit(b, phone, readingWidth), phone).w, 335)
})

test('from the whole map a push of the wheel leads to the milestone, the next to the card in it, and none in between is lost', () => {
  // One milestone fills the window: all three have about one scale.
  const at = (id) => ({ m: 1.2, card: 1.2 })[id]
  const card = { id: 'card', inside: 'm' }
  assert.deepEqual([null, 'm', 'card'].map((looking) => onwardTo(card, looking, 1.2, at)), ['m', 'card', null])
  assert.equal(onwardTo({ id: 'm', inside: null }, null, 1.2, at), 'm')
  // From another card in it, too.
  assert.equal(onwardTo(card, 'other', 1.2, at), 'm')
  // There is something left to zoom, or one is much closer already.
  assert.deepEqual([0.8, 1.5].map((s) => onwardTo(card, 'm', s, at)), [null, null])
})

test('a card in a milestone counts as in view once the zoom ends on it, not when one drags past it, and one gets out of it again', () => {
  // On a phone and with one large card alone the milestone is about as large.
  for (const [card, around] of [[0.61, 0.55], [1.8, 1.8]]) {
    assert.ok(!counts(around, card * 1.05, around, { zoomed: true, on: false }), 'on the way')
    assert.ok(counts(card, card, around, { zoomed: true, on: false }), 'the end of the zoom')
    assert.ok(!counts(around, card, around, { zoomed: false, on: false }), 'a drag')
    assert.ok(counts(card * 0.96, card, around, { zoomed: false, on: true }))
  }
  assert.ok(!counts(1.6, 1.8, 1.8, { zoomed: false, on: true }), 'a little out leads to the milestone')
  // Where the milestone is far smaller the card stays in view for longer.
  assert.ok(counts(1.6, 2, 0.8, { zoomed: false, on: true }) && counts(1.3, 2, 0.8, { zoomed: false, on: false }))
})

test('a merged row shows once one can read it, or hit it', () => {
  // At 16.2 px a line: high enough and wide enough for a sign and a number.
  const row = { w: 200, h: 24 }
  assert.deepEqual([0.5, 0.6, 0.62, 1].map((s) => rowReads(row, s, 16.2)), [false, false, true, true])
  assert.equal(rowReads({ w: 50, h: 20 }, 1, 16.2), false, 'its number would be cut')
  assert.equal(rowReads({ w: 50, h: 60 }, 1, 16.2), false, 'also in a high tile')
  assert.equal(rowReads({ w: 120, h: target }, 1, 32.4), true, 'a target shows, also with large text')
})

test('a milestone shows what is in it once the band above has room for its name', () => {
  assert.deepEqual([openFrom - 1, openFrom].map((w) => opens(w, 0.12, 16.2)), [false, true])
  assert.equal(opens(openFrom, 0.12, 24), false, 'with large text it needs more')
})

test('a card slides from its old place to its new one', () => {
  const [a, b] = [{ x: 0, y: 10, w: 100, h: 20 }, { x: 50, y: 0, w: 40, h: 60 }]
  assert.deepEqual([slid(a, b, 0), slid(a, b, 1)], [a, b])
  assert.ok(slid(a, b, 0.5).x > 25, 'fast at first')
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
  assert.ok(big.w > box(l, shop).w && box(l, shop).w >= box(l, docs).w, 'the milestone is largest')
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
  const [i9, i10] = [issue('shop', 12, 9), issue('shop', 12, 10)]
  const before = place([...cards, i9, i10], links, memory, 1.5)
  const gone = place([...cards.filter((c) => c !== i8), i9, i10], links, memory, 1.5)
  for (const c of [i7, i9, i10, m12, shop, docs]) assert.deepEqual(box(gone, c), box(before, c))
  const i11 = issue('shop', 12, 11)
  const back = place([...cards.filter((c) => c !== i8), i9, i10, i11], links, memory, 1.5)
  assert.ok(!before.placed.has(i11.id) && back.placed.has(i11.id))
  assert.deepEqual([box(back, i11).x, box(back, i11).y], [box(before, i8).x, box(before, i8).y])
  // The memory is what is kept in the browser: a reload changes nothing.
  const reload = place([...cards.filter((c) => c !== i8), i9, i10, i11], links, memoryFrom(JSON.stringify(memory)), 1.5)
  assert.deepEqual([...reload.placed], [...back.placed])
})

test('a memory of another version or a broken one is laid out anew', () => {
  const memory = emptyMemory()
  place(cards, links, memory, 1.5)
  assert.deepEqual(memoryFrom(JSON.stringify(memory)), memory)
  const bad = [null, '', '{', 'null', '7', '{"columns":2,"slots":{"cells":{"a":1}}}', '{"v":4,"columns":1,"row":1,"slots":null}', '{"v":4,"columns":1,"row":1,"slots":{"cells":{"a":-1}}}', '{"v":4,"columns":1,"row":1,"slots":{"cells":{"a":1e9}}}', '{"v":4,"columns":"2","row":1,"slots":{}}', '{"v":3,"columns":1,"row":1,"slots":{}}', '{"v":4,"columns":1,"slots":{}}']
  for (const kept of bad) assert.deepEqual(memoryFrom(kept), emptyMemory(), kept)
})

// mixed is a milestone with n issues: done of them merged, work of them with
// an agent and a merge request, the others wait for the one before.
function mixed(n, done, work, releases = 3) {
  const all = Array.from({ length: n }, (_, i) => {
    const c = issue('shop', 12, i + 1, i < done ? { state: 'merged', mergeRequestIID: 100 + i, mergedAt: new Date(Date.parse('2026-12-01T00:00:00Z') + i * 6e5).toISOString() } : i < done + work ? { state: 'active', stage: 'working' } : {})
    return { ...c, state: i < done ? 'done' : i < done + work ? 'running' : 'waiting' }
  })
  const track = Array.from({ length: releases }, (_, i) => ({ id: `${m12.id}/r${i + 1}`, kind: 'release', parent: m12.id, namespace: 'team-a', project: 'shop', milestoneIID: 12, iid: i + 1, title: `Release ${i + 1}`, state: i ? 'waiting' : 'done', releaseInfo: { state: i ? 'Planned' : 'Released', afterIssue: Math.max(1, Math.ceil((n * (i + 1)) / releases)) } }))
  const busy = all.slice(done, done + work)
  const [runs, merges] = [busy.map((c) => agent('shop', 12, c.iid)), busy.map((c) => mr('shop', 12, c.iid, 200 + c.iid))]
  const waiting = all.slice(done + work)
  return {
    issues: all,
    releases: track,
    cards: [shop, m12, ...all, ...track, ...runs, ...merges],
    links: [
      link(shop, m12, 'owns'),
      ...busy.flatMap((c, i) => [link(runs[i], c, 'on'), link(merges[i], c, 'belongs')]),
      ...waiting.map((c) => link(c, all[Math.max(0, c.iid - 2)], 'waitsFor')).filter((l) => l.from !== l.to),
      ...track.map((r) => link(r, all[r.releaseInfo.afterIssue - 1], 'waitsFor')),
    ],
  }
}
const desktop = { w: 1192, h: 900, left: 16, right: 16, top: 72, bottom: 16 }
// The map's part of a window: of a low laptop, and of phones with their bars.
const laptop = { ...desktop, w: 1118, h: 650 }
const phones = [[375, 812], [390, 664], [360, 640], [320, 568]].map(([w, h]) => ({ w, h: h - 57 - 57, left: 16, right: 16, top: 72, bottom: 76 }))
// Phones held sideways and small windows. From 760 px the rail takes 248 px.
const low = [[844, 390], [812, 375], [932, 430], [820, 700], [900, 700]].map(([w, h]) => ({ w: w - 248, h, left: 16, right: 16, top: 72, bottom: 16 }))
const sideways = [{ w: 667, h: 375 - 57 - 57, left: 16, right: 16, top: 72, bottom: 76 }, ...low]
// placeIn lays the map out for a window as the page does.
const placeIn = (v, cards, links) => place(cards, links, emptyMemory(), (v.w - 32) / (v.h - 88), true, null, v.w - 32, { page: v.w - 32 })

// before says whether a stands before b: in a row above, or in the same row.
const above = (a, b) => a.y + a.h <= b.y + 0.01

test('merged issues are lines, those at work large cards below them, those that wait tiles below these, each with its release, in both shapes', () => {
  for (const aspect of [1.5, 0.6]) {
    const { cards, links, issues, releases } = mixed(9, 3, 2)
    const l = place(cards, links, emptyMemory(), aspect)
    assert.deepEqual(issues.map((c) => l.placed.get(c.id).form), [...Array(3).fill('line'), 'work', 'work', ...Array(4).fill('tile')])
    for (const [i, c] of issues.slice(0, 5).entries()) assert.ok(above(box(l, c), box(l, issues[i + 1])), `${c.id} is not above the next one`)
    // A large card takes the whole width, a merged issue its line but for the release.
    const [m, big] = [box(l, m12), box(l, issues[3])]
    assert.ok(big.w > m.w * 0.88 && big.h > box(l, issues[5]).h * 2)
    for (const k of links.filter((x) => x.kind === 'waitsFor' && x.from.includes('/i'))) {
      const [first, after] = [l.placed.get(k.to).box, l.placed.get(k.from).box]
      const beside = first.y === after.y && Math.abs(first.x - after.x) < first.w * 1.5
      assert.ok(above(first, after) || (!l.tall && beside), `${k.to} is not before ${k.from}`)
    }
    const [atLine, atTiles] = [releases[0], releases.slice(1)]
    const [r, i] = [box(l, atLine), box(l, issues[2])]
    assert.ok(r.y === i.y && r.x > i.x + i.w, 'at the end of the line')
    for (const c of atTiles) {
      const [r, i] = [l.placed.get(c.id), box(l, issues[c.releaseInfo.afterIssue - 1])]
      assert.equal(r.form, 'tag')
      assert.ok(l.tall ? r.box.y === i.y && r.box.x > i.x + i.w : r.box.x === i.x && above(i, r.box), `${c.id} is not at its issue`)
    }
    assert.equal(l.tall, aspect < 1)
  }
})

test('two large cards stand side by side from 1100 px on, whether the panel is open or not, and below each other else', () => {
  const { cards, links, issues } = mixed(6, 1, 3)
  const at = (width, page) => {
    const l = place(cards, links, emptyMemory(), 1.5, true, null, width, { page })
    return issues.slice(1, 4).map((c) => box(l, c))
  }
  const [a, b, c] = at(1160, 1160)
  assert.ok(a.y === b.y && a.x + a.w < b.x && above(a, c) && c.x === a.x, 'at most two in a row')
  assert.deepEqual(at(1160 - 400, 1160), [a, b, c], 'the panel lays nothing out anew')
  const low = at(1099, 1099)
  assert.ok(above(low[0], low[1]) && above(low[1], low[2]) && low[0].w > a.w * 1.8)
  // One alone has the whole width.
  const one = mixed(6, 1, 1)
  const l = place(one.cards, one.links, emptyMemory(), 1.5, true, null, 1160, { page: 1160 })
  assert.ok(box(l, one.issues[1]).w > box(l, m12).w * 0.94)
})

test('a large card leads to each issue that waits for it alone, and no arrow to or from a merged line, with 0 to 6 at work', () => {
  let [arrows, without] = [0, 0]
  for (const aspect of [1.5, 0.6])
    for (const page of [600, 1200])
      for (let n = 2; n <= 40; n += 3)
        for (const work of [0, 1, 2, 4, 6]) {
          const { cards, links, issues } = crowded(n, work, n * 7 + work)
          const l = place(cards, links, emptyMemory(), aspect, true, null, Infinity, { page })
          const what = `${n} issues, ${work} at work, aspect ${aspect}, ${page} px`
          const form = (id) => l.placed.get(id)?.form
          const [open, drawn] = [new Set(issues.filter((c) => c.state !== 'done').map((c) => c.id)), new Set(linesIn(l, links).map((x) => x.key))]
          for (const [a, b] of l.arrows) assert.ok(form(a) !== 'line' && form(b) !== 'line', `${what}: ${a} to ${b}`)
          for (const c of issues) {
            if (form(c.id) !== 'tile') continue
            const before = [...new Set(links.filter((k) => k.kind === 'waitsFor' && k.from === c.id && open.has(k.to)).map((k) => k.to))]
            const from = l.arrows.filter(([a, b]) => b === c.id && form(a) === 'work').map(([a]) => a)
            assert.deepEqual(from, before.length === 1 && form(before[0]) === 'work' ? before : [], what)
            for (const a of from) {
              arrows++
              if (!drawn.has(`waitsFor ${a} ${c.id}`)) without++
            }
          }
          const inner = [...l.placed.values()].filter((p) => p.inside)
          inner.forEach((p, i) => {
            assert.ok(within(p.box, box(l, m12)), `${what}: ${p.card.id} sticks out`)
            for (const q of inner.slice(i + 1)) assert.ok(!overlap(p.box, q.box), `${what}: ${p.card.id} covers ${q.card.id}`)
          })
        }
  assert.ok(arrows > 150, `${arrows} arrows`)
  assert.equal(without, 0, `${without} of ${arrows} have no way`)
})

test('a milestone is only as high as what is in it, and more than six merged issues are one line', () => {
  for (const [aspect, most] of [[1.5, 200], [0.6, 420]]) {
    const high = (n) => {
      const { cards, links } = mixed(n, n, 0, 0)
      return box(place(cards, links, emptyMemory(), aspect), m12).h
    }
    assert.ok(high(1) < high(3) && high(3) < high(6), [1, 3, 6].map(high).join())
    assert.ok(high(1) < most, `one merged issue takes ${high(1)}`)
    assert.deepEqual([high(7), high(60)], [high(1), high(1)])
  }
})

test('many merged issues are one line that unfolds in place, also while an issue in the milestone is in view', () => {
  for (const aspect of [1.5, 0.6]) {
    const { cards, links, issues } = mixed(20, 12, 2)
    const memory = emptyMemory()
    const lay = (some, open, held = null) => place(some, links, memory, aspect, false, held, Infinity, { open: new Set(open ? [m12.id] : []) })
    const shut = lay(cards, false)
    assert.ok(issues.slice(0, 12).every((c) => !shut.placed.has(c.id)), 'none has a place')
    assert.equal(shut.stands.get(m12.id).merged.length, 12)
    const was = lay(cards, true, { id: m12.id, was: shut })
    const now = cards.map((c) => (c === issues[13] ? { ...c, state: 'done', issueInfo: { state: 'merged' } } : c))
    const held = lay(now, true, { id: m12.id, was })
    assert.deepEqual(held.stands.get(m12.id), { ...was.stands.get(m12.id), large: [issues[12]] })
    const after = lay(now, true)
    for (const l of [was, held, after]) {
      const [m, stand] = [box(l, m12), l.stands.get(m12.id)]
      const area = { x: m.x + stand.area.x * m.w, y: m.y + stand.area.y * m.h, w: stand.area.w * m.w, h: stand.area.h * m.h }
      assert.ok(within(area, m) && within(stand.fold.box, area) && stand.fold.open)
      const lines = stand.merged.map((c) => l.placed.get(c.id))
      assert.ok(lines.length >= 12)
      for (const p of lines) assert.ok(p.form === 'line' && within(p.box, area) && above(stand.fold.box, p.box), `${p.card.id} is outside`)
      for (const p of l.placed.values()) if (p.inside === m12.id && ['tile', 'work'].includes(p.form)) assert.ok(!overlap(p.box, area), p.card.id)
    }
  }
})

test('a milestone with nothing but folded merged issues still holds them, and one gets close enough to hit their line', () => {
  for (const [aspect, v] of [[1.5, view], [0.6, { w: 375, h: 660, left: 16, right: 16, top: 72, bottom: 76 }], [3, { w: 812, h: 300, left: 16, right: 16, top: 72, bottom: 76 }]]) {
    const { cards, links, issues } = mixed(7, 7, 0, 0)
    const l = place(cards, links, emptyMemory(), aspect)
    assert.ok(![...l.placed.values()].some((p) => p.inside === m12.id), 'nothing stands in it')
    const { fold } = l.stands.get(m12.id)
    const least = leastsOf(l, 16.2).get(m12.id)
    assert.equal(least, fold.box.h)
    assert.ok(within(fold.box, box(l, m12)))
    assert.ok(fold.box.h * fitSheet(box(l, m12), v, least, l.tall).s >= target, `${v.w}`)
    // One without any issue holds nothing: it is a card like the others.
    const bare = cards.filter((c) => !issues.includes(c))
    assert.equal(leastsOf(place(bare, [], emptyMemory(), aspect), 16.2).has(m12.id), false)
  }
})

test('a release after a folded issue goes with it, but one that runs, failed or is still to come has a place below the line', () => {
  for (const aspect of [1.5, 0.6]) {
    const { cards, links, releases } = mixed(12, 12, 0, 5)
    const states = ['done', 'running', 'failed', 'waiting', 'done']
    const all = cards.map((c) => (c.kind === 'release' ? { ...c, state: states[releases.indexOf(c)] } : c))
    const l = place(all, links, emptyMemory(), aspect)
    assert.deepEqual(releases.map((r) => l.placed.has(r.id)), [false, true, true, true, false])
    for (const r of releases.slice(1, 4)) assert.ok(above(l.stands.get(m12.id).fold.box, box(l, r)) && !l.placed.get(r.id).reads, 'it always shows')
    assert.deepEqual(l.arrows, [])
    const open = place(all, links, emptyMemory(), aspect, true, null, Infinity, { open: new Set([m12.id]) })
    assert.ok(releases.every((r) => open.placed.has(r.id)))
  }
})

test('in a long milestone what is at work or asks is a large card, the next ones that wait are tiles, the others lines', () => {
  for (const [aspect, most] of [[1.5, 12], [0.6, 4]]) {
    const { cards, links, issues } = mixed(40, 20, 2)
    const asks = cards.map((c) => (c.id === issues[35].id ? { ...c, needs: [{ kind: 'prompt', title: 'x' }] } : c))
    const l = place(asks, links, emptyMemory(), aspect)
    const forms = issues.map((c) => l.placed.get(c.id)?.form)
    assert.ok(forms.slice(0, 20).every((f) => !f), 'merged ones are folded')
    assert.deepEqual([20, 21, 22, 35].map((i) => forms[i]), ['work', 'work', 'tile', 'work'])
    const n = forms.filter((f) => f === 'tile').length
    assert.ok(n >= 1 && n <= most, `${n} tiles`)
    assert.equal(forms.filter((f) => f === 'line').length, 17 - n)
  }
  // Up to twelve that wait are tiles, however many are merged or at work.
  const { cards, links, issues } = mixed(20, 5, 3)
  const l = place(cards, links, emptyMemory(), 0.6)
  assert.ok(issues.slice(8).every((c) => l.placed.get(c.id).form === 'tile'))
})

test('an issue that is merged becomes a line at its place in the order, and the others keep theirs', () => {
  for (const aspect of [1.5, 0.6]) {
    const memory = emptyMemory()
    const { cards, links, issues, releases } = mixed(9, 3, 2)
    const before = place(cards, links, memory, aspect)
    const id = issues[3].id
    const after = place(cards.map((c) => (c.id === id ? { ...c, state: 'done', issueInfo: { state: 'merged', mergedAt: '2026-12-30T00:00:00Z' } } : c)), links, memory, aspect)
    assert.deepEqual([before, after].map((l) => l.placed.get(id).form), ['work', 'line'])
    assert.ok(box(after, m12).h < box(before, m12).h - 100, 'the milestone gets lower')
    const spot = (l, c) => [Math.round(box(l, c).x), l.placed.get(c.id).form]
    for (const c of [m12, ...issues, ...releases]) if (c.id !== id) assert.deepEqual(spot(after, c), spot(before, c), `${c.id} moved aside`)
    const order = (l) => [...issues].sort((a, b) => box(l, a).y - box(l, b).y || box(l, a).x - box(l, b).x).map((c) => c.iid)
    assert.deepEqual(order(after), order(before))
  }
})

test('an issue at work makes the loose issues the big card of their project, also without an agent beside it', () => {
  const queue = { id: 'team-a/shop/queue', kind: 'queue', parent: shop.id, namespace: 'team-a', project: 'shop', title: 'Loose issues', state: 'running' }
  const loose = (state) => ({ ...i7, id: 'team-a/shop/i70', parent: queue.id, iid: 70, state })
  const wide = (state) => box(place([shop, m12, queue, loose(state)], [], emptyMemory(), 1.5), queue).w
  assert.equal(wide('running'), 620)
  assert.ok(wide('waiting') < 300)
})

test('a milestone has room beside it for what stands there, not for an issue at work in it', () => {
  const large = { ...i7, state: 'running' }
  const pilot = { id: 'team-a/shop/t/shop-pilot', kind: 'agent', parent: m12.id, namespace: 'team-a', project: 'shop', title: 'Pilot', state: 'running' }
  const m13 = { ...m12, id: 'team-a/shop/m13', milestoneIID: 13, iid: 13 }
  // How far the next milestone stands from the first one.
  const apart = (aspect, ...more) => {
    const l = place([shop, m12, large, m13, ...more], [], emptyMemory(), aspect)
    const [a, b] = [box(l, m12), box(l, m13)]
    return aspect > 1 ? b.x - a.x - a.w : b.y - a.y - a.h
  }
  assert.ok(apart(3) < 100, 'no empty column in a wide window')
  assert.ok(apart(3, pilot) > 300)
  assert.ok(apart(0.5, pilot) - apart(0.5) > 150, 'no empty row in a high one')
})

test('while an issue is in view its milestone keeps every place, and after that the new ones come', () => {
  const memory = emptyMemory()
  const { cards, links, issues } = mixed(9, 3, 2)
  const before = place(cards, links, memory, 1.5)
  const [merged, gone] = [issues[3], issues[8]]
  const fresh = issue('shop', 12, 40)
  const now = [...cards.filter((c) => c !== gone).map((c) => (c === merged ? { ...c, state: 'done', issueInfo: { state: 'merged' } } : c)), fresh]
  const held = place(now, links, memory, 1.5, false, { id: m12.id, was: before })
  assert.deepEqual(box(held, m12), box(before, m12))
  for (const c of issues) {
    if (c === gone) continue
    const [a, b] = [before.placed.get(c.id), held.placed.get(c.id)]
    assert.deepEqual([b.box, b.form], [a.box, a.form], c.id)
  }
  assert.equal(held.placed.get(merged.id).card.state, 'done', 'its words are new')
  assert.ok(!held.placed.has(gone.id), 'one that is gone is not kept')
  assert.ok(!held.placed.has(fresh.id), 'a new one waits')
  assert.ok(held.issues.get(m12.id).some((c) => c.id === fresh.id), 'and counts in the bar')
  // The cards keep their order, or the focus and the Tab order would be lost.
  assert.deepEqual([...held.placed.keys()], [...before.placed.keys()].filter((id) => id !== gone.id))
  // The same once more, from the held layout.
  const again = place(now, links, memory, 1.5, false, { id: m12.id, was: held })
  assert.deepEqual([...again.placed].map(([id, p]) => [id, p.box]), [...held.placed].map(([id, p]) => [id, p.box]))
  const left = place(now, links, memory, 1.5)
  assert.ok(left.placed.has(fresh.id))
})

// shownIn is every card in the milestone in pixels, with the milestone in view.
function shownIn(l, v) {
  const inner = [...l.placed.values()].filter((p) => p.inside === m12.id)
  const cam = fitSheet(box(l, m12), v, Math.min(...inner.filter((p) => p.form !== 'track').map((p) => leastOf(p.box, p.form === 'work', 17.55))), l.tall)
  return { cam, inner: inner.map((p) => ({ id: p.card.id, form: p.form, r: onScreen(p.box, cam, v), reads: (line) => (p.form === 'work' ? largeReads(p.box, cam.s, line) : !p.reads || rowReads(p.reads, cam.s, line)) })) }
}

test('every issue can be hit once its milestone is in view, on laptops and on phones with their bars, upright and sideways', () => {
  for (const v of [desktop, laptop, ...phones, ...sideways]) {
    for (let done = 1; done <= 60; done++) {
      for (const [work, waiting] of [[0, 0], [1, 0], [1, 3], [2, 5], [0, 4], [4, 8]]) {
        const { cards, links } = mixed(done + work + waiting, done, work)
        const l = placeIn(v, cards, links)
        const rows = shownIn(l, v).inner.filter((c) => c.form !== 'track')
        for (const { r, form } of rows) assert.ok(r.w >= target && r.h >= target, `${v.w} by ${v.h}, ${done} merged, ${work} in work, ${waiting} waiting: a ${form} of ${r.w.toFixed(1)} by ${r.h.toFixed(1)}`)
        for (const { id, reads } of rows) assert.ok(reads(17.55), `${v.w} by ${v.h}, ${done} merged, ${work} in work, ${waiting} waiting: ${id} does not show`)
        rows.forEach((a, i) => rows.slice(i + 1).forEach((b) => assert.ok(!overlap(a.r, b.r))))
      }
    }
  }
})

test('beside a menu with large text the rows get higher, and on a phone they stay as they are', () => {
  // From 320 px on the free width is 288 px or more.
  for (const free of [288, 343, 358, 700]) assert.equal(lowest(free, true), 52.5)
  for (const free of [240, 250, 260, 270, 280, 283, 284, 287, 288]) {
    const v = { w: free + 32, h: 1024, left: 16, right: 16, top: 144, bottom: 16 }
    for (let done = 1; done <= 60; done++) {
      for (const [work, waiting] of [[0, 0], [1, 3], [2, 5], [0, 4], [4, 8]]) {
        const { cards, links } = mixed(done + work + waiting, done, work)
        const l = placeIn(v, cards, links)
        const all = shownIn(l, v).inner
        for (const { id, reads } of all) assert.ok(reads(32.4), `${free} px free, ${done} merged, ${work} in work, ${waiting} waiting: ${id} does not show`)
        for (const { r, form } of all) if (form !== 'track') assert.ok(r.w >= target && r.h >= target, `${free} px free, ${done} merged, ${work} in work, ${waiting} waiting: a ${form} of ${r.w.toFixed(1)} by ${r.h.toFixed(1)}`)
        all.forEach((a, i) => all.slice(i + 1).forEach((b) => assert.ok(!overlap(a.r, b.r), `${a.id} covers ${b.id}, ${free} px free, ${done} merged`)))
        const sheet = onScreen(box(l, m12), shownIn(l, v).cam, v)
        for (const { id, r } of all) assert.ok(within(r, sheet), `${id} sticks out, ${free} px free, ${done} merged`)
      }
    }
  }
})

test('in a window higher than wide a milestone takes the width, from the top; in others it fits whole', () => {
  for (const v of phones) {
    for (const done of [1, 3, 9, 40]) {
      const { cards, links } = mixed(done + 4, done, 1)
      const l = place(cards, links, emptyMemory(), 0.6)
      const r = onScreen(box(l, m12), shownIn(l, v).cam, v)
      near(r.x, v.left, 1e-3)
      near(r.w, v.w - v.left - v.right, 1e-3)
      near(r.y, v.top, 1e-3)
    }
  }
  const { cards, links } = mixed(7, 0, 2)
  const l = place(cards, links, emptyMemory(), desktop.w / desktop.h)
  assert.deepEqual(shownIn(l, desktop).cam, fit(box(l, m12), desktop))
})

test('nothing in a milestone overlaps or sticks out, from 1 to 60 issues in every mix', () => {
  for (const aspect of [1.5, 0.6]) {
    for (let n = 1; n <= 60; n++) {
      for (const done of new Set([0, n >> 1, n])) {
        const work = Math.min(n - done, n % 4)
        const { cards, links } = mixed(n, done, work, n % 5)
        const l = place(cards, links, emptyMemory(), aspect)
        const inner = [...l.placed.values()].filter((p) => p.inside)
        inner.forEach((a, i) => {
          assert.ok(within(a.box, box(l, m12)), `${a.card.id} of ${n} sticks out`)
          for (const b of inner.slice(i + 1)) assert.ok(!overlap(a.box, b.box), `${a.card.id} covers ${b.card.id} of ${n}, ${done} merged`)
        })
      }
    }
  }
})

test('waiting milestones and plans stand small beside the project', () => {
  const next = milestone('shop', 13, 'waiting', { position: 2 })
  const plan = { ...project('shop'), id: 'team-a/shop/plan/p1', kind: 'plan', parent: shop.id, projectInfo: undefined, planInfo: { name: 'p1', phase: 'Idle', drafts: [] } }
  const l = place([...cards, next, plan], links, emptyMemory(), 1.5)
  for (const c of [next, plan]) assert.ok(box(l, c).w < box(l, m12).w / 2 && box(l, c).y < box(l, m12).y)
  // Alone, the next milestone is the big one.
  assert.equal(box(place([shop, next], [], emptyMemory(), 1.5), next).w, box(l, m12).w)
})

// planned is a plan with drafts, each with its requirements. They come in no order.
const planned = (drafts) => {
  const plan = { ...project('shop'), id: 'team-a/shop/plan/p1', kind: 'plan', parent: shop.id, projectInfo: undefined, planInfo: { name: 'p1', phase: 'Ready', drafts: [] } }
  const own = drafts.flatMap(([key, requirements], i) => [
    ...requirements.map((title, j) => ({ ...plan, planInfo: undefined, id: `${plan.id}/d${key}/r${j + 1}`, kind: 'requirement', parent: `${plan.id}/d${key}`, title, state: 'waiting', requirementInfo: { plan: 'p1', draft: key, number: `${j + 1}`, position: j + 1 } })).reverse(),
    { ...plan, planInfo: undefined, id: `${plan.id}/d${key}`, kind: 'draft', parent: plan.id, title: `Draft ${key}`, state: 'waiting', draftInfo: { plan: 'p1', key, position: i + 1, revision: 1, requirements: requirements.length } },
  ]).reverse()
  return [plan, ...own]
}

test('the drafts of a plan stand in it, in their order, and move nothing beside it', () => {
  const memory = emptyMemory()
  const before = place([...cards, ...planned([])], links, memory, 1.5)
  for (const drafts of [[[4, ['Export', 'Search']]], [[4, ['Export', 'Search']], [2, []]], [[4, ['Export']], [2, []], [5, ['Pay']]]]) {
    const all = planned(drafts)
    const l = place([...cards, ...all], links, memory, 1.5)
    for (const [id, p] of before.placed) assert.deepEqual(l.placed.get(id).box, p.box)
    const plan = box(l, all[0])
    const at = drafts.map(([key]) => l.placed.get(`${all[0].id}/d${key}`))
    for (const d of at) assert.ok(d.form === 'draft' && d.inside === all[0].id && d.box.x > plan.x && d.box.x + d.box.w < plan.x + plan.w && d.box.y > plan.y + plan.w * l.stands.get(all[0].id).head - 1e-6 && d.box.y + d.box.h < plan.y + plan.h)
    assert.deepEqual(at.map((d) => d.box.x), at.map((d) => d.box.x).sort((a, b) => a - b))
    // A requirement is a line on its draft, in the order of the text.
    assert.ok(![...l.placed.values()].some((p) => p.card.kind === 'requirement'))
    assert.deepEqual(l.requirements.get(`${all[0].id}/d4`).map((c) => c.title), drafts[0][1])
    // Its address, as Find has it, leads to the draft.
    assert.equal(nearest(`${all[0].id}/d4/r1`, (id) => l.placed.has(id)), `${all[0].id}/d4`)
  }
})

test('in view on a phone a plan has room for its buttons above its drafts', () => {
  // The free part of the window, from the smallest phone whose plan has buttons to a tablet.
  for (const [w, h] of [[320, 455], [343, 543], [398, 590], [704, 920]])
    for (const drafts of [[[1, ['Export']]], [[1, ['Export']], [2, []], [3, ['Pay']]]])
      for (const rest of [cards, [docs, shop]]) {
        const all = planned(drafts)
        const l = place([...rest, ...all], links, emptyMemory(), w / h, true, null, w)
        const plan = box(l, all[0])
        const { head } = l.stands.get(all[0].id)
        assert.ok(bandHolds(w, head, 16), `${w} px, ${drafts.length} drafts: ${(w * head).toFixed(1)} px`)
        for (const [key] of drafts) near(box(l, { id: `${all[0].id}/d${key}` }).y - plan.y, plan.w * head)
      }
  assert.ok(!bandHolds(343, 0.0825, 16), 'the drafts would cover the last pixels of a button')
})

test('without a milestone a plan is the big card of its project, with its planner beside it', () => {
  const memory = emptyMemory()
  const [plan, ...own] = planned([[1, ['Export']]])
  const planner = { ...agent('shop', 12, 7), id: 'team-a/shop/planner', parent: plan.id, agentInfo: { role: 'planner' } }
  const on = [{ from: planner.id, to: plan.id, kind: 'on' }]
  const empty = place([shop, plan, planner], on, memory, 1.5)
  assert.ok(box(empty, plan).w > box(place([...cards, plan], links, emptyMemory(), 1.5), plan).w * 2)
  assert.ok(box(empty, planner).x >= box(empty, plan).x + box(empty, plan).w)
  // Its drafts, and a second plan, change nothing about that.
  const other = { ...plan, id: 'team-a/shop/plan/a0' }
  const l = place([shop, other, plan, planner, ...own], on, memory, 1.5)
  assert.deepEqual(box(l, plan), box(empty, plan))
})

test('a draft says what the last change did and what it became, a requirement its number', () => {
  const [plan, draft, requirement] = planned([[1, ['Export']]])
  assert.equal(describe(requirement, 0).ref, 'R1')
  const said = (info, state = 'waiting') => describe({ ...draft, state, draftInfo: { ...draft.draftInfo, ...info } }, 0)
  assert.deepEqual([said({}).word, said({}).line, said({}).change], ['Planned', '1 requirement', undefined])
  assert.equal(said({ requirements: 0 }).line, 'No numbered requirements')
  assert.equal(said({ change: 'new' }).change, 'New')
  const changed = said({ change: 'changed', removed: [{ number: '3', title: 'Refunds' }, { number: '4', title: '' }] })
  assert.equal(changed.change, 'Changed')
  assert.equal(changed.facts.find((f) => f.label === 'Removed').text, 'R3 Refunds · R4')
  assert.equal(said({ creating: true }).word, 'Being created')
  const done = said({ createdMilestoneIID: 118 }, 'done')
  assert.deepEqual([done.word, done.line], ['Created', 'Created as %118 · 1 requirement'])
  for (const c of [plan, draft, requirement]) assert.deepEqual(pageOf(c), { name: 'plans', params: { ...pageOf(plan).params, plan: 'p1' } })
})

test('the columns follow the window, stay while the page is open and are chosen anew when it opens', () => {
  const cell = { w: 1000, h: 600 }
  assert.equal(gridOf([cell, cell, cell], 0, 0.3).columns, 1)
  assert.equal(gridOf([cell, cell, cell, cell], 0, 1.5).columns, 2)
  const six = Array.from({ length: 6 }, (_, i) => [project(`w${i}`, 'running'), milestone(`w${i}`, 1), issue(`w${i}`, 1, 1)]).flat()
  for (const [had, best] of [[1, 2], [5, 2]]) {
    const memory = { ...emptyMemory(), columns: had }
    place(six, [], memory, 1.5)
    assert.equal(memory.columns, had)
    place(six, [], memory, 1.5, true)
    assert.equal(memory.columns, best)
  }
})

// live is what the owner's map looked like: two projects with a running
// milestone, one of them not planned yet, and twelve idle ones.
function live() {
  const { cards, links } = mixed(8, 5, 1, 6)
  const other = [project('ops', 'running'), milestone('ops', 3)]
  return { cards: [...other, ...cards, ...Array.from({ length: 12 }, (_, i) => project(`idle-${i}`))], links: [...links, link(...other, 'owns')], other: other[1] }
}

test('two milestones and many idle projects fill a wide window: side by side, the idle ones below', () => {
  const { cards, links, other } = live()
  const v = { w: 1192, h: 900, left: 16, right: 16, top: 72, bottom: 16 }
  for (const memory of [emptyMemory(), { ...emptyMemory(), columns: 1, row: 4, slots: { cells: { [other.id]: 0, [m12.id]: 1 } } }]) {
    const l = place(cards, links, memory, 1160 / 812, true)
    const cam = fit(l.all, v)
    const [a, b] = [other, m12].map((c) => onScreen(box(l, c), cam, v))
    assert.ok(a.x + a.w <= b.x, 'side by side')
    near(a.y, b.y)
    const idle = [...l.placed.values()].filter((p) => p.card.title.startsWith('idle')).map((p) => onScreen(p.box, cam, v))
    for (const r of idle) {
      assert.ok(r.y > b.y + b.h && r.w >= 72 && r.h >= target && r.h < r.w * 1.1, `an idle project of ${r.w.toFixed(0)} px`)
    }
    const all = onScreen(l.all, cam, v)
    assert.ok(all.w > 0.95 * 1160 && all.h > 0.5 * 812, `${all.w.toFixed(0)} by ${all.h.toFixed(0)}`)
    // The idle ones reach across the map, too.
    assert.ok(Math.max(...idle.map((r) => r.x + r.w)) - all.x > 0.7 * all.w)
  }
})

test('the gaps between the cells close when the page opens', () => {
  const memory = emptyMemory()
  const six = Array.from({ length: 6 }, (_, i) => [project(`w${i}`, 'running'), milestone(`w${i}`, 1)]).flat()
  place(six, [], memory, 1.5, true)
  const left = six.filter((c) => c.project !== 'w0' && c.project !== 'w3')
  const before = place(left, [], memory, 1.5)
  assert.ok(Math.min(...left.map((c) => box(before, c).x)) >= 0)
  assert.deepEqual(Object.values(memory.slots.cells).sort(), [1, 2, 4, 5])
  place(left, [], memory, 1.5, true)
  assert.deepEqual(Object.values(memory.slots.cells).sort(), [0, 1, 2, 3])
})

test('the arrows of a milestone always show, one for each step of the order, and a line that says it again never', () => {
  const l = place(cards, links, emptyMemory(), 1.5)
  const cam = fit(l.all, view)
  const kinds = (active) => linesOf(links, l, cam, view, active).map((x) => x.kind).sort()
  assert.deepEqual(kinds(null), ['belongs', 'on', 'on', 'owns', 'waitsFor'])
  assert.deepEqual(linesOf(links, l, cam, view, i8.id).filter((x) => x.mine).map((x) => x.kind), ['waitsFor'])
  // From what comes first to what comes after; 7 to 9 follows from 7, 8, 9.
  const i9 = issue('shop', 12, 9)
  const all = [...links, link(i9, i8, 'waitsFor'), link(i9, i7, 'waitsFor')]
  assert.deepEqual(place([...cards, i9], all, emptyMemory(), 1.5).arrows, [[i7.id, i8.id], [i8.id, i9.id]])
})

// clear fails on a line that is not there, or that runs behind a card it has
// nothing to do with, or behind the text of its milestone. An arrow that has no
// free way is left out; missing is how many.
function clear(l, links, v, cam, what, paper = (_, r) => r) {
  // Every card in hand once, so that every line shows.
  const drawn = new Map()
  for (const x of linesOf(links, l, cam, v, m12.id, paper)) drawn.set(x.key, x)
  const keys = new Set([...drawn.values()].map((x) => x.key.split(' ')).flatMap(([kind, a, b]) => [`${kind} ${a} ${b}`, `${kind} ${b} ${a}`]))
  // The line of a merge request comes from the agent on its issue.
  const on = new Map(links.filter((k) => k.kind === 'on' && l.placed.get(k.from).card.kind === 'agent').map((k) => [k.to, k.from]))
  for (const k of links) {
    if (k.kind === 'waitsFor' || inside(k.from, k.to, l) || inside(k.to, k.from, l)) continue
    const to = k.kind === 'belongs' ? (on.get(k.to) ?? k.to) : k.to
    assert.ok(keys.has(`${k.kind} ${k.from} ${to}`), `${what}: no line ${k.kind} ${k.from} ${to}`)
  }
  const missing = l.arrows.filter(([a, b]) => !keys.has(`waitsFor ${a} ${b}`)).length
  const boxes = [...l.placed].map(([id, p]) => ({ id, p, b: paper(id, onScreen(p.box, cam, v)) }))
  for (const line of drawn.values()) {
    const [, from, to] = line.key.split(' ')
    for (const { id, p, b } of boxes) {
      if (id === from || id === to) continue
      const own = l.placed.get(from).inside === id || l.placed.get(to).inside === id
      const wall = own ? { ...b, h: b.w * l.head - 12 * cam.s } : b
      line.points.slice(1).forEach(([x, y], i) => {
        const [x0, y0] = line.points[i]
        const hit = Math.max(x, x0) > wall.x + 0.6 && Math.min(x, x0) < wall.x + wall.w - 0.6 && Math.max(y, y0) > wall.y + 0.6 && Math.min(y, y0) < wall.y + wall.h - 0.6
        assert.ok(!hit, `${what}: ${line.key} runs behind ${id}, depth ${p.depth}`)
      })
    }
  }
  return missing
}

test('no line runs behind a card it has nothing to do with, from 1 to 40 issues in every mix', () => {
  const v = { w: 4000, h: 4000, left: 0, right: 0, top: 0, bottom: 0 }
  for (const aspect of [1.5, 0.6]) {
    for (let n = 1; n <= 40; n++) {
      for (const done of new Set([0, n >> 1, n - 1])) {
        const { cards, links } = mixed(n, done, Math.min(n - done, 1 + (n % 3)))
        const l = place(cards, links, emptyMemory(), aspect)
        assert.equal(clear(l, links, v, fit(l.all, v), `${n} issues, ${done} merged, aspect ${aspect}`), 0, `${n} issues, ${done} merged, aspect ${aspect}: an arrow is missing`)
      }
    }
  }
})

test('chains, branches and issues that wait for nothing: in order, nothing overlaps, no line behind a card, from 1 to 40 issues', () => {
  const v = { w: 4000, h: 4000, left: 0, right: 0, top: 0, bottom: 0 }
  let seed = 11
  const random = () => (seed = (seed * 16807) % 2147483647) / 2147483647
  let [arrows, missing] = [0, 0]
  for (const aspect of [1.5, 0.6]) {
    for (let n = 1; n <= 40; n++) {
      for (const dense of [0, 0.4, 0.8, 1.5]) {
        const { cards, links, issues } = mixed(n, Math.floor(random() * n * 0.6), 1, n % 6)
        const waits = issues.flatMap((c, i) => issues.slice(0, i).filter(() => random() < dense / Math.max(1, i)).map((b) => link(c, b, 'waitsFor')))
        const all = [...links.filter((k) => k.kind !== 'waitsFor' || k.from.includes('/r')), ...waits]
        const l = place(cards, all, emptyMemory(), aspect)
        const what = `${n} issues, ${waits.length} links, aspect ${aspect}`
        missing += clear(l, all, v, fit(l.all, v), what)
        arrows += l.arrows.length
        const inner = [...l.placed.values()].filter((p) => p.inside)
        inner.forEach((p, i) => inner.slice(i + 1).forEach((q) => assert.ok(!overlap(p.box, q.box), `${what}: ${p.card.id} covers ${q.card.id}`)))
        for (const [from, to] of l.arrows) {
          const [f, g] = [from, to].map((id) => l.placed.get(id).box)
          assert.ok(above(f, g) || Math.abs(f.y - g.y) < 0.01, `${what}: ${to} stands above ${from}`)
        }
      }
    }
  }
  assert.ok(arrows > 800, `${arrows} arrows`)
  assert.equal(missing, 0, `${missing} of ${arrows} arrows have no way`)
})

// crowded is a random milestone with work issues at work, each with its agent and
// its merge request, and releases after some of the issues, often the same one.
function crowded(n, work, seed) {
  const random = () => (seed = (seed * 16807) % 2147483647) / 2147483647
  const { cards, links, issues, releases } = mixed(n, Math.floor(random() * n * 0.7), work, Math.floor(random() * 8))
  const after = releases.map((r) => {
    const i = Math.floor(random() * n)
    r.releaseInfo.afterIssue = i + 1
    return link(r, issues[i], 'waitsFor')
  })
  const waits = issues.flatMap((c, i) => issues.slice(0, i).filter(() => random() < 1 / i).map((b) => link(c, b, 'waitsFor')))
  return { cards, issues, releases, links: [...links.filter((k) => k.kind !== 'waitsFor'), ...after, ...waits] }
}

test('every arrow head has a straight piece as long as it is, and at a release on the track it stands at the diamond', () => {
  let [heads, diamonds] = [0, 0]
  for (const aspect of [1.5, 0.6])
    for (let n = 2; n <= 40; n += 2)
      for (const work of [1, 3, 6]) {
        const { cards, links } = crowded(n, work, n * 10 + work)
        const l = place(cards, links, emptyMemory(), aspect, true)
        const what = `${n} issues, ${work} at work, aspect ${aspect}`
        const head = measures(l.tall).head * (box(l, m12).w / 620)
        for (const x of linesIn(l, links, m12.id)) {
          const [[ax, ay], [bx, by]] = x.points.slice(-2)
          if (x.kind !== 'owns') {
            heads++
            const long = Math.abs(ax - bx) + Math.abs(ay - by)
            assert.ok(long >= (x.points.length > 2 ? head : head / 2), `${what}: the last piece of ${x.key} is ${long} long, a head ${head}`)
          }
          const to = l.placed.get(x.key.split(' ')[2])
          if (to.form !== 'track') continue
          diamonds++
          near(bx - large.w / 2, to.box.x + to.box.w / 2, 0.3)
          assert.equal(ax, bx, `${what}: ${x.key} comes along the track`)
        }
      }
  assert.ok(heads > 1500 && diamonds > 100, `${heads} heads, ${diamonds} diamonds`)
})

test('on the track two releases after the same issue have an arrow each only where another stands between them', () => {
  const { cards, links, issues, releases } = mixed(20, 2, 0, 4)
  const after = [3, 3, 4, 3]
  releases.forEach((r, i) => (r.releaseInfo.afterIssue = after[i]))
  // #4 waits for none, so on a phone it is a tile beside #3.
  const all = [...links.filter((k) => k.kind !== 'waitsFor' || (!k.from.includes('/r') && k.from !== issues[3].id)), ...releases.map((r, i) => link(r, issues[after[i] - 1], 'waitsFor'))]
  const arrows = (aspect) => {
    const l = place(cards, all, emptyMemory(), aspect, true)
    return [new Set(releases.map((r) => l.placed.get(r.id).form)), l.arrows.filter(([, b]) => b.includes('/r')).map((a) => a.map((id) => id.split('/').at(-1)).join(' '))]
  }
  assert.deepEqual(arrows(0.6), [new Set(['track']), ['i3 r1', 'i3 r4', 'i4 r3']])
  // Beside a tile they stand apart, and one follows the other.
  assert.deepEqual(arrows(1.5)[1], ['i3 r1', 'r1 r2', 'r2 r4', 'i4 r3'])
})

test('the search for the lines of a milestone has a limit of steps: what it found so far counts, and it is the same each time', () => {
  const { cards, links } = crowded(40, 12, 5)
  const l = place(cards, links, emptyMemory(), 0.6, true)
  const jobs = [...links.filter((k) => k.kind === 'on'), ...l.arrows.map(([from, to]) => ({ from, to, kind: 'waitsFor' }))]
  const search = (left) => {
    const effort = { left }
    const { ways, without } = waysOf(l, jobs, effort)
    assert.deepEqual([...ways, ...without].map(keyOf).sort(), jobs.map(keyOf).sort(), 'every one is found or named')
    // Each search that begins without a step left ends with its first one.
    assert.ok(effort.left > -10 * jobs.length, `${-effort.left} steps too many of ${left}`)
    const k = box(l, m12).w / 620
    assert.deepEqual(close(ways.map((w) => ({ ...w, key: keyOf(w) })), measures(true).apart * k - 1, measures(true).head * k), [], `${left} steps`)
    return { ways, without: without.length }
  }
  // More steps never find less: a round that ends early does not count.
  const steps = [1, 1000, 4000, 8000, 16_000, 24_000, 32_000, 40_000, most]
  const all = steps.map(search)
  all.forEach((x, i) => assert.ok(!i || x.without <= all[i - 1].without, all.map((y) => y.without).join()))
  assert.ok(all[0].without > all[2].without && all[2].without > all.at(-1).without, all.map((x) => x.without).join())
  assert.ok(all[0].ways.length > 0, 'the straight ones take no step')
  assert.deepEqual(search(4000), all[2])
})

test('a card says in its name what it comes after when the arrow finds no way, and else what it says anyway, at work, asking or merged', () => {
  let lost = 0
  const states = new Set()
  for (let seed = 1; seed <= 24; seed++) {
    const { cards, links } = crowded(40, 12, seed)
    const l = place(cards, links, emptyMemory(), 1.5, true)
    const drawn = new Set(linesIn(l, links).map((x) => x.key))
    const card = (id) => l.placed.get(id).card
    const known = lostOf(links, l)
    for (const [from, to] of l.arrows) {
      if (drawn.has(`waitsFor ${from} ${to}`)) continue
      lost++
      states.add(card(to).state)
      assert.match(comesAfter(card(to), describe(card(to), now), (known.get(to) ?? []).map(card)), new RegExp(`After .*#${card(from).iid}(,|$)`), `${from} ${to}`)
    }
  }
  assert.ok(lost > 5 && states.has('waiting'), `${lost} arrows, ${[...states]}`)
  // With what it says anyway, each once.
  const says = (extra, state, ...before) => {
    const c = { ...issue('shop', 12, 9, extra), state }
    return comesAfter(c, describe(c, now), before)
  }
  const [one, two] = [issue('shop', 12, 1), issue('shop', 12, 2)]
  assert.equal(says({ waitsFor: [2] }, 'waiting', one, two), 'After #2, #1')
  assert.equal(says({ waitsFor: [2], hold: 'CI failed' }, 'waiting', two), 'Held: CI failed, After #2')
  assert.equal(says({ state: 'merged' }, 'done', one, two), 'After #1, #2')
  assert.equal(says({ state: 'merged' }, 'done'), '')
  // The line of one that waits for a limit does not name the others.
  assert.equal(says({ waitsFor: [2], work: { state: 'waiting', wait: { kind: 'usageLimit' } } }, 'waiting', two), 'Usage limit, After #2')
})

test('no line runs behind a card in a crowded milestone, however far around it goes', () => {
  const v = { w: 4000, h: 4000, left: 0, right: 0, top: 0, bottom: 0 }
  // From 54 on, whose #7 waits for #5 and has no short way to it.
  for (let seed = 54; seed < 64; seed++) {
    const { cards, links } = crowded(30, 12, seed)
    const l = place(cards, links, emptyMemory(), 0.6, true)
    clear(l, links, v, fit(l.all, v), `seed ${seed}`)
  }
})

test('an issue whose arrow is left out says in words what it waits for', () => {
  // Every issue waits for up to three before it. Arrows are left out where a way
  // over others says it already, and to the lines of a long milestone.
  let left = 0
  for (const [n, aspect] of [[8, 1.5], [20, 0.6]]) {
    const { cards, links, issues } = mixed(n, 2, 1, 0)
    const before = (i) => issues.slice(Math.max(0, i - 3), i)
    const all = [...links.filter((k) => k.kind !== 'waitsFor'), ...issues.flatMap((c, i) => before(i).map((b) => link(c, b, 'waitsFor')))]
    const said = new Map(cards.map((c) => [c.id, c.state === 'waiting' ? { ...c, issueInfo: { ...c.issueInfo, waitsFor: before(c.iid - 1).map((b) => b.iid) } } : c]))
    const l = place([...said.values()], all, emptyMemory(), aspect)
    const v = { w: 4000, h: 4000, left: 0, right: 0, top: 0, bottom: 0 }
    const drawn = new Set(linesOf(all, l, fit(l.all, v), v, null).map((x) => x.key))
    for (const k of all.filter((k) => k.kind === 'waitsFor' && !drawn.has(`waitsFor ${k.to} ${k.from}`) && said.get(k.from).state === 'waiting')) {
      left++
      const number = `#${said.get(k.to).iid}`
      assert.match(describe(said.get(k.from), now).line, new RegExp(`^After .*${number}(,|$)`), `${k.from} waits for ${number}`)
      assert.ok(connections(k.from, all, (id) => said.get(id)).find((c) => c.word === 'Waits for').cards.some((c) => c.id === k.to), `${k.from} leads to ${number}`)
    }
  }
  assert.ok(left > 20, `${left} arrows are left out`)
})

test('no line runs behind a card either when the papers are lower than their places', () => {
  const v = { w: 4000, h: 4000, left: 0, right: 0, top: 0, bottom: 0 }
  let seed = 7
  const random = () => (seed = (seed * 16807) % 2147483647) / 2147483647
  for (const aspect of [1.5, 0.6]) {
    for (let n = 1; n <= 40; n++) {
      for (const done of new Set([0, n >> 1, n - 1])) {
        const { cards, links } = mixed(n, done, Math.min(n - done, 1 + (n % 3)))
        const l = place(cards, links, emptyMemory(), aspect)
        const part = new Map([...l.placed].map(([id, p]) => [id, isRound(p.card) || p.form === 'sheet' ? 1 : 0.3 + 0.7 * random()]))
        clear(l, links, v, fit(l.all, v), `${n} issues, ${done} merged, aspect ${aspect}`, (id, r) => ({ ...r, h: r.h * part.get(id) }))
      }
    }
  }
})

test('every issue waits for every other one: no line runs behind a card', () => {
  const { cards, links, issues } = mixed(14, 0, 2)
  const queued = [13, 14, 15].map((iid) => milestone('shop', iid, 'waiting'))
  const all = [...links.filter((l) => l.kind !== 'waitsFor'), ...queued.map((q) => link(shop, q, 'owns')), ...issues.flatMap((a) => issues.filter((b) => b !== a).map((b) => link(a, b, 'waitsFor')))]
  const l = place([...cards, ...queued], all, emptyMemory(), 1.5)
  clear(l, all, view, fit(l.all, view), 'all')
})

test('a line starts and ends on the edge of the paper, also where that is lower than its place', () => {
  const l = place(cards, links, emptyMemory(), 1.5)
  const cam = fit(l.all, view)
  const low = (id, r) => (id === i7.id ? { ...r, h: 30 } : r)
  const edge = ([x, y], r) => Math.min(Math.abs(x - r.x), Math.abs(x - r.x - r.w), Math.abs(y - r.y), Math.abs(y - r.y - r.h)) < 0.6 && x > r.x - 0.6 && x < r.x + r.w + 0.6 && y > r.y - 0.6 && y < r.y + r.h + 0.6
  const drawn = linesOf(links, l, cam, view, null, low)
  assert.ok(drawn.length >= 4)
  for (const x of drawn) {
    const [, from, to] = x.key.split(' ')
    assert.ok(edge(x.points[0], low(from, onScreen(l.placed.get(from).box, cam, view))), `${x.key} starts off its card`)
    assert.ok(edge(x.points.at(-1), low(to, onScreen(l.placed.get(to).box, cam, view))), `${x.key} ends off its card`)
  }
})

test('a line to a card that is not drawn ends at its milestone', () => {
  const l = place(cards, links, emptyMemory(), 1.5)
  const cam = fit(l.all, view)
  const ends = (away) => linesOf(links, l, cam, view, null, (_, r) => r, away).filter((x) => x.kind === 'on').map((x) => x.key)
  assert.notDeepEqual(ends((p) => p.card.id === i7.id), ends(() => false))
  assert.ok(ends((p) => p.card.id === i7.id).some((k) => k.includes(m12.id) && !k.includes(i7.id)))
})

test('from far away a line ends at the milestone, not at an issue nobody sees', () => {
  const l = place(cards, links, emptyMemory(), 1.5)
  const far = { ...fit(l.all, view), s: 0.1 }
  assert.ok(box(l, m12).w * 0.1 < openFrom)
  const keys = linesOf(links, l, far, view, null).map((x) => x.key)
  assert.ok(keys.includes(`on ${a7.id} ${m12.id}`))
  assert.ok(!keys.some((k) => k.includes(i7.id + ' ') || k.endsWith(i7.id)))
})

test('the end of a line says how two cards belong together', () => {
  const second = { ...mr('shop', 13, 9, 71), id: 'team-a/shop/m13/i9/mr71' }
  const m13 = milestone('shop', 13, 'waiting', { position: 1 })
  const r1 = { ...i7, id: `${m12.id}/r1`, kind: 'release', iid: undefined, title: 'Release 1', state: 'waiting', issueInfo: undefined, releaseInfo: { state: 'Planned', afterIssue: 7 } }
  const all = [...links, link(shop, m13, 'owns'), link(r1, i7, 'waitsFor'), link(second, mr70, 'companion')]
  const l = place([...cards, m13, r1, second], all, emptyMemory(), 1.5)
  const ends = Object.fromEntries(linesOf(all, l, fit(l.all, view), view, mr70.id).map((x) => {
    const [kind, ...at] = x.key.split(' ')
    const dots = x.tip.match(/a/g)?.length ?? 0
    return [`${kind} ${at.map((id) => id.split('/').at(-1)).join(' ')}`, [dots ? `${dots / 2} dot` : x.tip ? 'head' : 'none', x.look, x.dotted, x.moves].join()]
  }))
  assert.deepEqual(ends, {
    'owns shop m12': 'none,rest,false,false',
    'owns shop m13': 'none,rest,false,false',
    // The agent points at what it works on; a pipeline only checks.
    'on shop-7 i7': 'head,run,true,false',
    'on mr70 p9': 'none,run,true,false',
    'belongs shop-7 mr70': '1 dot,rest,false,false',
    'companion mr71 mr70': '2 dot,rest,false,false',
    'waitsFor i7 i8': 'head,rest,false,false',
    'waitsFor i7 r1': 'head,rest,false,false',
  })
})

test('a line moves only where it leads into an issue that runs, not one that is late, failed or waits', () => {
  const moves = (state) => {
    const all = [shop, m12, i7, { ...i8, state }]
    const l = place(all, links.filter((k) => all.some((c) => c.id === k.from)), emptyMemory(), 1.5)
    // It began while its milestone was in view, so it is still a tile with an arrow.
    const line = linesIn({ ...l, arrows: [[i7.id, i8.id]] }, links).find((x) => x.key === `waitsFor ${i7.id} ${i8.id}`)
    return line.moves
  }
  assert.deepEqual(['running', 'slow', 'overdue', 'failed', 'needsYou', 'waiting'].map(moves), [true, true, false, false, false, false])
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

test('after a link went and came back the map has the lines a reload gives it', () => {
  const { cards: some, links: all, issues } = six()
  // The server's order (snapshot in internal/ui/map.go).
  const text = (l) => [l.from, l.to, l.kind]
  const sorted = [...all].sort((a, b) => (JSON.stringify(text(a)) < JSON.stringify(text(b)) ? -1 : 1))
  const m = { cards: [...some].sort((a, b) => (a.id < b.id ? -1 : 1)), links: sorted, problems: [] }
  for (const gone of sorted) {
    const back = applyChange(applyChange(m, { goneLinks: [gone] }), { links: [gone] })
    assert.deepEqual(back.links, m.links)
  }
  // An arrow has its place in the search by it.
  const [first] = sorted.filter((l) => l.to === issues[0].id && l.kind === 'waitsFor')
  const back = applyChange(applyChange(m, { goneLinks: [first] }), { links: [first] })
  const lines = (x) => linesIn(placeIn(phones[0], x.cards, x.links), x.links).map((l) => [l.key, l.points])
  assert.deepEqual(lines(back), lines(m))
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
  assert.deepEqual(line(a7), ['Implementer', '#7', 'Working', 'progress', 'For 20m'])
  assert.equal(describe({ ...mr70, mergeInfo: { ci: 'Failed', failedJobs: ['test', 'lint'] } }, now).facts[0].text, 'test, lint')
  // What CI says of a merge request is a sentence, and without a pipeline it is open.
  assert.deepEqual(['Pending', 'Running', 'Success', 'Failed', undefined].map((ci) => describe({ ...mr70, mergeInfo: { ci } }, now).word), ['CI runs', 'CI runs', 'CI passed', 'CI failed', 'Open'])
})

test('a card that needs an owner is orange, whatever its state is', () => {
  const d = describe({ ...m12, needs: [{ kind: 'prompt', reason: 'needsInput', title: 'x' }] }, now)
  assert.deepEqual([d.word, d.tone, d.facts.at(-2).text, d.facts.at(-1).label], ['Needs you', 'warning', 'Running', '1 thing needs you'])
})

test('the sign of a state is another one for each', () => {
  const mark = (c) => describe(c, now).mark
  const done = { ...i7, state: 'done', issueInfo: { state: 'merged' } }
  assert.deepEqual([i8, { ...i7, state: 'running' }, done, { ...i7, state: 'failed' }, { ...i7, state: 'paused' }, { ...done, issueInfo: { state: 'skipped' } }, { ...i7, needs: [{ title: 'x' }] }, { ...i7, state: 'slow' }, docs].map(mark), ['wait', 'run', 'done', 'fail', 'pause', 'off', 'needs', 'slow', 'idle'])
  // One that somebody holds is stopped, though it is sent as waiting, but not once it is merged.
  const hold = (c) => ({ ...c, issueInfo: { ...c.issueInfo, hold: 'CI failed 3 times' } })
  assert.deepEqual([hold(i8), hold(done), hold({ ...i7, needs: [{ title: 'x' }] })].map(mark), ['pause', 'done', 'needs'])
})

test('a slow run is at work in the bar of its milestone, and what needs an owner has its sign without an item on the card', () => {
  const mark = (c) => describe(c, now).mark
  const run = { state: 'slow', issueIID: 7, task: 'shop-7', since: '2026-12-30T11:45:00Z', command: true }
  const slow = { ...i7, state: 'slow', issueInfo: { ...i7.issueInfo, work: { state: 'slow', runs: 1, run } } }
  const asks = { ...i7, state: 'needsYou', issueInfo: { ...i7.issueInfo, work: { state: 'needsYou', needs: { count: 1 } } } }
  const project = { ...shop, state: 'needsYou', projectInfo: { ...shop.projectInfo, state: { state: 'needsYou', needs: { count: 1, issueIID: 7 } } } }
  assert.deepEqual([slow, { ...a7, state: 'slow' }, asks, project].map(mark), ['slow', 'slow', 'needs', 'needs'])
  assert.deepEqual(barOf([slow, asks], now).map((s) => s.mark), ['run', 'needs'])
  // In a long milestone both are large cards, however late they come.
  const { cards: all, links: waits, issues } = mixed(40, 20, 1)
  for (const late of [asks, slow]) {
    const c = { ...late, id: issues[38].id, iid: 39 }
    assert.equal(place(all.map((x) => (x.id === c.id ? c : x)), waits, emptyMemory(), 0.6).placed.get(c.id).form, 'work')
  }
})

test('the bar has a segment per issue, the merged ones first, above 40 one per state', () => {
  assert.deepEqual(barOf(mixed(6, 3, 1).issues, now).map((s) => [s.mark, s.n]), [['done', 1], ['done', 1], ['done', 1], ['run', 1], ['wait', 1], ['wait', 1]])
  assert.equal(barOf(mixed(40, 20, 1).issues, now).length, 40)
  assert.deepEqual(barOf(mixed(41, 20, 1).issues, now), [{ mark: 'done', n: 20 }, { mark: 'run', n: 1 }, { mark: 'wait', n: 20 }])
})

test('what an issue does now comes from the agent at work on it', () => {
  const at = (extra) => workOf({ ...a7, agentInfo: { ...a7.agentInfo, ...extra } }, now)
  assert.deepEqual(at({ step: 'Runs the browser checks', restarts: 1 }), { doing: 'Runs the browser checks', time: '20m, restarted once' })
  assert.equal(at({ activity: { tool: 'Bash', since: '2026-12-30T11:58:00Z' } }).doing, 'Bash, for 2m')
  assert.equal(at({ activity: { thinking: true } }).doing, 'Thinking')
  // The line of its run says it in the words of the other pages.
  assert.deepEqual(at({ run: { state: 'working', task: 'shop-7' }, restarts: 2 }), { doing: '', time: 'restarted 2 times' })
  assert.deepEqual(workOf(undefined, now), { doing: '', time: '' })
})

test('a command turns slow by the time alone', () => {
  const run = (since) => describe({ ...a7, agentInfo: { ...a7.agentInfo, run: { state: 'working', task: 'shop-7', since: a7.agentInfo.since }, activity: { since } } }, now)
  assert.equal(run('2026-12-30T11:55:00Z').word, 'Working')
  const slow = run('2026-12-30T11:45:00Z')
  assert.deepEqual([slow.word, slow.tone, slow.line], ['Slow', 'progress', 'One command for 15m'])
})

test('what goes on has the words and colours of the other pages', () => {
  const ago = (min) => new Date(now - min * 60_000).toISOString()
  const says = (c) => { const d = describe(c, now); return [d.word, d.tone, d.line] }
  const run = { state: 'working', issueIID: 7, task: 'shop-7', since: ago(20), step: '3 run implementer', progressAt: ago(1 / 3) }
  const slow = { ...run, state: 'slow', since: ago(12), command: true }
  const overdue = { ...run, state: 'overdue', since: ago(16), command: true, action: 'looks' }

  const withRun = (r) => says({ ...a7, agentInfo: { ...a7.agentInfo, run: r } })
  assert.deepEqual(withRun(run), ['Working', 'progress', 'For 20m · implementing · active 20s ago'])
  assert.deepEqual(withRun(slow), ['Slow', 'progress', 'One command for 12m · active 20s ago'])
  assert.deepEqual(withRun(overdue), ['Overdue', 'danger', 'One command for 16m · the pilot looks at it'])

  const withWork = (work, extra = {}) => says({ ...i7, issueInfo: { ...i7.issueInfo, ...extra, work } })
  assert.deepEqual(withWork({ state: 'slow', run: slow }), ['Slow', 'progress', 'One command for 12m · active 20s ago'])
  assert.deepEqual(withWork({ state: 'waiting', wait: { kind: 'ci', since: ago(8) } }), ['In CI', 'progress', 'The pipeline runs for 8m'])
  const pipelines = [{ jobs: { pipelineID: 9, passed: 9, running: 1, waiting: 2 } }]
  const inCI = { ...i7, pipelines, issueInfo: { ...i7.issueInfo, work: { state: 'waiting', wait: { kind: 'ci', since: ago(8) } } } }
  assert.equal(describe(inCI, now).line, '9 of 12 jobs passed · 8m')
  const wasHeld = { since: ago(14 * 60 + 8), fixedAt: ago(8), kind: 'findings', reason: '1 blocking `finding`' }
  const fixed = describe({ ...inCI, issueInfo: { ...inCI.issueInfo, hold: undefined, work: { ...inCI.issueInfo.work, held: wasHeld } } }, now)
  assert.deepEqual([fixed.word, fixed.tone, fixed.mark, fixed.line], ['In CI', 'progress', 'run', 'Fixed, 9 of 12 jobs done'])
  assert.deepEqual(fixed.facts.map((f) => f.text), ['Merges by itself when green', 'Was held for 14h: 1 blocking finding'])
  const paused = { ...m12, state: 'running', milestoneInfo: { ...m12.milestoneInfo, state: 'paused', pausedReason: 'nothing can move', work: { state: 'waiting', wait: { kind: 'ci', issueIID: 3, nextIID: 4 } } } }
  const moves = describe(paused, now)
  assert.deepEqual([moves.word, moves.tone, moves.mark], ['In CI', 'progress', 'run'])
  assert.ok(moves.facts.some((f) => f.text === '#3 is in CI, then #4') && !moves.facts.some((f) => f.text === 'nothing can move'))
  assert.equal(describe({ ...p9, pipelines }, now).line, '9 of 12 jobs passed, 1 running, 2 waiting')
  assert.equal(describe(p9, now).line, 'The merge request turns green or red when it ends')
  assert.deepEqual(withWork({ state: 'failed', failed: { kind: 'run', since: ago(8) } }), ['Failed', 'danger', 'The last run failed 8m ago'])
  assert.deepEqual(withWork({ state: 'needsYou', needs: { count: 1, since: ago(8) } }), ['Needs you', 'warning', '1 item in the Inbox for 8m'])
  // Every issue it waits for, not only the first.
  assert.deepEqual(withWork({ state: 'waiting', wait: { kind: 'dependency', behindIID: 5 } }, { waitsFor: [5, 6] }), ['Waiting', 'neutral', 'After #5, #6'])
  const held = describe({ ...i7, issueInfo: { ...i7.issueInfo, hold: 'CI failed 3 times', work: { state: 'waiting', wait: { kind: 'hold', since: ago(5) } } } }, now)
  assert.deepEqual([held.line, held.facts], ['Held for 5m', [{ label: 'Reason', text: 'CI failed 3 times' }]])

  for (const [state, word] of [['skipped', 'Skipped'], ['closed', 'Closed']]) assert.deepEqual(says({ ...i7, state: 'done', issueInfo: { state } }).slice(0, 2), [word, 'muted'])
  // A skipped issue that is still in the Inbox needs you, as on the Board.
  assert.deepEqual(says({ ...i7, state: 'needsYou', issueInfo: { state: 'skipped', work: { state: 'needsYou', needs: { count: 1 } } } }).slice(0, 2), ['Needs you', 'warning'])

  // A milestone keeps its own word; what goes on in it is a fact.
  const m = describe({ ...m12, milestoneInfo: { ...m12.milestoneInfo, work: { state: 'overdue', runs: 2, run: overdue } } }, now)
  assert.deepEqual([m.word, m.tone, m.facts[0]], ['Running', 'progress', { label: 'Now', text: 'Overdue: one command for 16m on #7 · the pilot looks at it · 2 runs' }])
  assert.deepEqual(describe({ ...m12, state: 'waiting', milestoneInfo: { state: 'waiting', merged: 0, total: 4, work: { state: 'waiting', wait: { kind: 'milestone', behindIID: 1 } } } }, now).facts, [])

  const withState = (state) => says({ ...shop, projectInfo: { ...shop.projectInfo, state } })
  assert.deepEqual(withState({ state: 'working', runs: 1, run }).slice(0, 2), ['Working', 'progress'])
  assert.deepEqual(withState({ state: 'slow', runs: 1, run: slow }).slice(0, 2), ['Slow', 'progress'])
  assert.deepEqual(withState({ state: 'needsYou', needs: { count: 1, issueIID: 7 } }), ['Needs you', 'warning', 'Needs you: 1 · #7'])
  assert.deepEqual(withState({ state: 'idle' }).slice(0, 2), ['Idle', 'muted'])
  for (const c of [m12, { ...m12, kind: 'release', milestoneInfo: undefined, state: 'running' }, p9]) assert.equal(describe(c, now).word, 'Running')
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
  assert.ok(memory.slots[`tiles ${m12.id}`])
  place([docs, shop], [], memory, 1.6)
  assert.deepEqual(Object.keys(memory.slots).filter((k) => k.includes(m12.id)), [])
})

// six is a paused milestone: all its issues wait, two have a merge request each
// without an agent, five have a release.
function six() {
  const m = milestone('shop', 12, 'paused')
  const all = Array.from({ length: 6 }, (_, i) => {
    return issue('shop', 12, i + 1, { position: i + 1 })
  })
  const releases = all.slice(0, 5).map((c, i) => ({ id: `${m.id}/r${i + 1}`, kind: 'release', parent: m.id, namespace: 'team-a', project: 'shop', milestoneIID: 12, iid: i + 1, title: `Release ${i + 1}`, state: 'waiting', releaseInfo: { state: 'Planned', afterIssue: i + 1 } }))
  const merges = [1, 3].map((i) => ({ ...mr('shop', 12, i + 1, 90 + i), state: 'waiting' }))
  const waits = [[2, 1], [4, 1], [4, 3], [5, 2], [5, 4], [6, 5]].map(([a, b]) => link(all[a - 1], all[b - 1], 'waitsFor'))
  return { m, issues: all, merges, cards: [shop, m, ...all, ...releases, ...merges], links: [link(shop, m, 'owns'), ...waits, ...releases.map((r, i) => link(r, all[i], 'waitsFor')), link(merges[0], all[1], 'belongs'), link(merges[1], all[3], 'belongs')] }
}
const large = { w: 4000, h: 20000, left: 0, right: 0, top: 0, bottom: 0 }
const linesIn = (l, links, active = null, current = null) => linesOf(links, l, { x: 0, y: 0, s: 1 }, large, active, undefined, () => false, current)
const pieces = (x) => x.points.slice(1).map((q, i) => [x.points[i], q])
// close names the lines that run beside another one nearer than by, or past its
// arrow head. Two arrows that come from the same card or lead to the same one
// are one line, and all may cross.
function close(lines, by, head) {
  const out = []
  for (const a of lines) for (const b of lines) {
    const [[ka, fa, ta], [kb, fb, tb]] = [a.key.split(' '), b.key.split(' ')]
    if (a === b || (ka === 'waitsFor' && kb === 'waitsFor' && (fa === fb || ta === tb))) continue
    const [x, y] = b.points.at(-1)
    const [px, py] = b.points.at(-2)
    const [bx, by_] = [x - Math.sign(Math.round(x - px)) * head, y - Math.sign(Math.round(y - py)) * head]
    for (const [p, q] of pieces(a)) {
      const [lx, hx, ly, hy] = [Math.min(p[0], q[0]), Math.max(p[0], q[0]), Math.min(p[1], q[1]), Math.max(p[1], q[1])]
      if (lx < Math.max(x, bx) + by && hx > Math.min(x, bx) - by && ly < Math.max(y, by_) + by && hy > Math.min(y, by_) - by) out.push(`${a.key} at the head of ${b.key}`)
      for (const [r, s] of pieces(b)) for (const d of [0, 1]) {
        if (Math.abs(p[d] - q[d]) > 0.1 || Math.abs(r[d] - s[d]) > 0.1 || Math.abs(p[d] - r[d]) >= by) continue
        const o = 1 - d
        if (Math.min(Math.max(p[o], q[o]), Math.max(r[o], s[o])) - Math.max(Math.min(p[o], q[o]), Math.min(r[o], s[o])) > 1) out.push(`${a.key} beside ${b.key}`)
      }
    }
  }
  return [...new Set(out)]
}

test('a line keeps 8 px from the arrow heads and from the lines beside it, in a milestone in view', () => {
  let lines = 0
  const { cards, links, merges, m } = six()
  for (const v of [desktop, laptop, ...phones]) {
    const l = placeIn(v, cards, links)
    const pixel = 620 / (v.w - 32)
    const unit = box(l, m).w / 620
    const by = l.tall ? 8 * pixel * unit : 8 * unit
    const all = linesIn(l, links).filter((x) => x.kind !== 'owns')
    lines += all.length
    assert.deepEqual(close(all, by, 8 * unit * (l.tall ? pixel : 0.6)), [], `${v.w}x${v.h}`)
    // Every arrow is there, and in a wide window both merge requests have theirs.
    assert.equal(all.filter((x) => x.kind === 'waitsFor').length, 11, `${v.w}x${v.h}`)
    assert.equal(all.filter((x) => x.kind === 'belongs').length, l.tall ? 0 : merges.length)
  }
  // Others, with a merge request here and there.
  const own = Array.from({ length: 9 }, (_, i) => issue('shop', 12, 1500 + i, { position: i + 1 }))
  for (const v of [desktop, laptop])
    for (let size = 2; size <= own.length; size++)
      for (const with_ of [[0, 1], [1, 2], [size - 2, size - 1], [0, size - 1], [0, 1, 2], [size - 3, size - 2, size - 1]]) {
        if (with_.some((i) => i < 0 || i >= size)) continue
        const some = with_.map((i) => mr('shop', 12, own[i].iid, 90 + i))
        const chain = own.slice(1, size).map((c, i) => link(c, own[i], 'waitsFor'))
        const known = [link(shop, m, 'owns'), ...chain, ...some.map((x, i) => link(x, own[with_[i]], 'belongs'))]
        const l = placeIn(v, [shop, m, ...own.slice(0, size), ...some], known)
        const all = linesIn(l, known).filter((x) => x.kind !== 'owns')
        lines += all.length
        assert.deepEqual(close(all, 8 * box(l, m).w / 620, 8 * box(l, m).w / 620), [], `${v.w}x${v.h}, ${size} issues, ${with_}`)
      }
  assert.ok(lines > 200, `${lines} lines`)
})

test('an issue that others wait for has one line that forks, and all arrow heads are as large', () => {
  const { cards, links, issues } = six()
  for (const v of phones) {
    const l = placeIn(v, cards, links)
    const all = linesIn(l, links).filter((x) => x.kind === 'waitsFor')
    const from = all.filter((x) => x.key.startsWith(`waitsFor ${issues[0].id} `) && x.points.length > 2)
    assert.equal(from.length, 2)
    assert.deepEqual(from[0].points[0], from[1].points[0], 'both leave at one place')
    // The first piece is the same one, as far as the shorter goes.
    assert.equal(from[0].points[1][0], from[0].points[0][0])
    assert.equal(from[1].points[1][0], from[0].points[0][0])
    const size = (tip) => { const n = tip.match(/-?[\d.]+/g).map(Number); return [Math.max(Math.abs(n[2]), Math.abs(n[3])), Math.max(Math.abs(n[4]), Math.abs(n[5]))].map((x) => x.toFixed(1)).join() }
    assert.deepEqual([...new Set(all.map((x) => size(x.tip)))].length, 1, all.map((x) => size(x.tip)).join(' '))
  }
})

test('an arrow takes the free row between two rows of tiles, not the way around the first one', () => {
  const { cards, links, issues } = six()
  for (const v of [desktop, laptop]) {
    const l = placeIn(v, cards, links)
    const { points } = linesIn(l, links).find((x) => x.key === `waitsFor ${issues[2].id} ${issues[3].id}`)
    const long = points.slice(1).reduce((n, [x, y], i) => n + Math.abs(x - points[i][0]) + Math.abs(y - points[i][1]), 0)
    const [[ax, ay], [bx, by]] = [points[0], points.at(-1)]
    near(long, Math.abs(ax - bx) + Math.abs(ay - by), 1)
  }
})

test('no line of a milestone has a much better way past the others than its own', () => {
  let bent = 0
  for (const aspect of [1.5, 0.6])
    for (let n = 6; n <= 30; n += 2) {
      const { cards, links } = crowded(n, 3, n)
      const l = place(cards, links, emptyMemory(), aspect, true)
      const effort = { left: most }
      const { ways } = waysOf(l, [...links.filter((k) => k.kind === 'on'), ...l.arrows.map(([from, to]) => ({ from, to, kind: 'waitsFor' }))], effort)
      if (effort.left <= 0) continue
      const k = box(l, m12).w / 620
      for (const w of ways) {
        if (w.points.length < 3) continue
        bent++
        const other = { ...w, points: wayOf(l, w, ways.filter((o) => o !== w)) }
        const [own, better] = [w, other].map((x) => detourOf(x, ways, k))
        assert.ok(better > own - 100 * k, `${n} issues, aspect ${aspect}: ${keyOf(w)} costs ${own}, and ${better} another way`)
      }
    }
  assert.ok(bent > 100, `${bent} lines with a corner`)
})

test('on a phone the line to a merge request shows from its two ends alone, and it stands below in the order of the tiles', () => {
  const { cards, links, issues, merges } = six()
  for (const v of phones) {
    const l = placeIn(v, cards, links)
    const [two, four] = [issues[1], issues[3]]
    const lines = (active, current) => linesIn(l, links, active, current).filter((x) => x.kind === 'belongs').map((x) => x.key)
    assert.deepEqual(lines(null, null), [])
    assert.deepEqual(lines(m12.id, m12.id), [], 'not from their milestone')
    for (const id of [two.id, merges[0].id]) for (const [active, current] of [[id, null], [null, id]]) assert.deepEqual(lines(active, current), [`belongs ${two.id} ${merges[0].id}`])
    assert.deepEqual([...ownersOf(links, l)].sort(), [[merges[0].id, two.id], [merges[1].id, four.id]])
    assert.equal(Math.sign(box(l, two).x - box(l, four).x), Math.sign(box(l, merges[0]).x - box(l, merges[1]).x))
  }
  assert.equal(ownersOf(links, placeIn(desktop, cards, links)).size, 0)
})

test('the tiles of a milestone fill its width, however many columns they have', () => {
  const { cards, links, m, issues } = six()
  for (const v of [desktop, laptop, ...phones]) {
    const l = placeIn(v, cards, links)
    const [b, right] = [box(l, m), Math.max(...[...l.placed.values()].filter((p) => p.inside === m.id).map((p) => p.box.x + p.box.w))]
    assert.ok(b.x + b.w - right < b.w * 0.06 + 14, `${v.w}x${v.h}: ${b.x + b.w - right} of ${b.w} are empty`)
    if (!l.tall) assert.equal(new Set(issues.map((c) => box(l, c).x)).size, 3)
  }
})

// inOrder are the issues as they stand, row by row.
const inOrder = (l, issues) => issues.filter((c) => l.placed.has(c.id)).sort((a, b) => box(l, a).y - box(l, b).y || box(l, a).x - box(l, b).x).map((c) => c.iid).join(' ')
const ordered = (order) => order.map((iid, i) => issue('shop', 12, iid, { position: i + 1 }))

test('issues stand anew when the plan puts them in another order, but not while one of them is in view', () => {
  for (const aspect of [1.5, 0.6]) {
    const old = ordered([1, 2, 3, 4, 5, 6])
    const memory = emptyMemory()
    const first = place([shop, m12, ...old], [], memory, aspect, true)
    assert.equal(inOrder(first, old), '1 2 3 4 5 6')
    // The page opens again: by the order of the plan alone.
    const turned = ordered([1, 9, 6, 5, 4, 3, 2])
    const kept = memoryFrom(JSON.stringify(memory))
    const again = place([shop, m12, ...turned], [], kept, aspect, true)
    assert.equal(inOrder(again, turned), '1 9 6 5 4 3 2')
    // While it is open: another order, then one put between two.
    const held = place([shop, m12, ...turned], [], memory, aspect, false, { id: m12.id, was: first })
    assert.equal(inOrder(held, old), '1 2 3 4 5 6')
    const open = place([shop, m12, ...turned], [], memory, aspect)
    assert.equal(inOrder(open, turned), '1 9 6 5 4 3 2')
    const between = ordered([1, 9, 6, 8, 5, 4, 3, 2])
    assert.equal(inOrder(place([shop, m12, ...between], [], memory, aspect), between), '1 9 6 8 5 4 3 2')
  }
  // One at the end moves none, and neither does one that goes.
  const memory = emptyMemory()
  const some = ordered([1, 2, 3, 4, 5, 6])
  const l = place([shop, m12, ...some], [], memory, 1.5, true)
  const more = place([shop, m12, ...ordered([1, 2, 4, 5, 6, 7])], [], memory, 1.5)
  for (const c of some) if (c.iid !== 3) assert.deepEqual(box(more, c), box(l, c))
  // Its place stays free until the page opens again.
  const fewer = ordered([1, 2, 4, 5, 6])
  const free = place([shop, m12, ...fewer], [], memory, 1.5)
  const anew = place([shop, m12, ...fewer], [], memory, 1.5, true)
  assert.deepEqual(box(free, some[3]), box(l, some[3]))
  assert.deepEqual(new Set(fewer.slice(0, 4).map((c) => box(anew, c).y)).size, 1, 'four in the first row')
})

test('a release that comes after no issue does not count as one', () => {
  const loose = { id: `${m12.id}/r1`, kind: 'release', parent: m12.id, namespace: 'team-a', project: 'shop', milestoneIID: 12, iid: 1, title: 'Release 1', state: 'waiting', releaseInfo: { state: 'Planned' } }
  for (const aspect of [1.5, 0.6]) {
    const forms = (n, extra) => {
      const all = ordered(Array.from({ length: n }, (_, i) => i + 1))
      const l = place([shop, m12, ...all, ...extra], [], emptyMemory(), aspect)
      return [l, all.map((c) => l.placed.get(c.id).form), all.map((c) => box(l, c))]
    }
    // 12 issues are all tiles, and so they stay.
    assert.deepEqual([...new Set(forms(12, [loose])[1])], ['tile'])
    // In a long one the same issues are tiles, on the same places.
    const [[, without, at], [, with_, now]] = [forms(16, []), forms(16, [loose])]
    assert.deepEqual(with_, without)
    assert.deepEqual(now.map((b) => [b.x, b.w]), at.map((b) => [b.x, b.w]))
    // There is no place kept free for it: the milestone is as high as with a
    // release that comes after an issue.
    const all = ordered(Array.from({ length: 16 }, (_, i) => i + 1))
    const high = (release) => box(place([shop, m12, ...all, release], release.releaseInfo.afterIssue ? [link(release, all[0], 'waitsFor')] : [], emptyMemory(), aspect), m12).h
    if (aspect < 1) assert.equal(high(loose), high({ ...loose, releaseInfo: { state: 'Planned', afterIssue: 1 } }))
  }
})

test('the name in a tile grows with it, and its note takes the lines still free', () => {
  const long = 'No container runs as root: client on 8080 only, hardened pods for all servers'
  const note = 'It is held because infra/cluster still runs the client on port 80. Merge the change there first, then answer here.'
  const at = (w, h, name = long, says = note, keeps = 2, phone = false) => tileText(name, says, { w, h, line: phone ? 17.55 : 16.2, phone }, keeps, (text) => text.length * 0.5)
  const sizes = ['text-meta leading-tight', 'text-map-title', 'text-map-lead', 'text-map-sheet']
  const lineOf = { false: [16.25, 18.2, 20.25, 21.25], true: [16.25, 19.5, 21.6, 20] }
  for (const name of ['One queue', 'All label printers print from one queue', long, `${long}, also on the staging servers and in the preview`])
    for (const says of ['', 'After #1371', 'The run pushed no commits', note])
      for (const [keeps, phone] of [[1, false], [2, false], [1, true], [2, true]])
        for (const shape of [0.25, 0.32, 0.42]) {
          let last = 0
          for (let w = 100; w <= 620; w++) {
            const h = Math.min(130, w * shape)
            const t = at(w, h, name, says, keeps, phone)
            const size = sizes.indexOf(t.name)
            assert.ok(size >= last, `${name}, ${says}, ${w}x${h}: smaller than before`)
            last = size
            // What does not fit whole is hidden, so nothing may be too high.
            const line = phone ? 17.55 : 16.2
            const high = (0.25 + t.air * 1.25 + 0.89) * line + t.lines * lineOf[phone][size] + (t.note ? 2 + t.note * (t.large ? line : phone ? 15.6 : 14.3) : 0)
            if (h >= line * 2.3) assert.ok(high <= h + 0.6, `${name}, ${says}, ${w}x${h}: ${high} high`)
          }
        }
  assert.equal(at(330, 55, long, '', 1, true).lines, 2)
  // A name that is cut takes no third line from what the owner has to do.
  for (const phone of [false, true]) {
    let said = false
    for (let w = 140; w <= 420; w++) {
      const t = at(w, Math.min(130, w * 0.4), long, note, 2, phone)
      if (t.lines > 1) said ||= t.note > 0
      if (said) assert.ok(t.note > 0, `${w}: the note is gone again`)
    }
    assert.ok(said)
  }
  assert.equal(at(420, 130).name, 'text-map-sheet')
  assert.ok(at(330, 130).note >= 2, 'a long note has more than a line')
  // A short name leaves the note more lines.
  assert.ok(at(330, 130, 'One queue').note > at(330, 130).note)
  // A note that keeps one line does not change the name when it gets longer.
  assert.equal(at(200, 100, long, 'Runs the tests', 1).name, at(200, 100, long, note, 1).name)
  assert.equal(at(150, 45).lines, 1)
  assert.equal(at(330, 130, long, '').note, 0)
})

test('the planner says that it has no transcript only when the server says so', () => {
  const planner = (more) => describe({ id: 'p/agent', kind: 'agent', namespace: 'team-a', project: 'shop', title: 'Plan', state: 'running', agentInfo: { role: 'planner', ...more } }, Date.now()).line
  assert.equal(planner({ noTranscript: true }), 'Its work has no transcript here')
  assert.equal(planner({}), '')
})
