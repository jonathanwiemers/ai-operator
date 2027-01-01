// The past of a project on its own map (src/map/past.ts) and the addresses of both maps
// (src/map/address.ts).
import assert from 'node:assert/strict'
import { afterEach, test } from 'node:test'
import { mapAt, pageAt, projectOf, queryOf } from '../src/map/address.ts'
import { onScreen } from '../src/map/camera.ts'
import { describe, pageOf } from '../src/map/describe.ts'
import { finished, frameOf, freshIn, issuesOf, keptFrom, knownCost, leadsIn, lineShows, monthOf, monthsOf, notesOf, saidBy, shelfCards, withShelf, without } from '../src/map/past.ts'
import { linesOf } from '../src/map/lines.ts'
import { emptyLayout, emptyMemory, place } from '../src/map/places.ts'

const now = Date.parse('2026-12-30T12:00:00Z')
const P = 'team-a/shop'
const shop = { id: P, kind: 'project', namespace: 'team-a', project: 'shop', title: 'Shop', state: 'idle' }
const m = (iid, doneAt, more = {}) => ({ iid, title: `M${iid}`, webURL: `https://gitlab.example/-/milestones/${iid}`, merged: 3, total: 4, doneAt, ...more })
const ids = (cards) => cards.map((c) => c.id.slice(P.length + 1))

const zone = process.env.TZ
afterEach(() => {
  if (zone === undefined) delete process.env.TZ
  else process.env.TZ = zone
})

test('a milestone is in the month of the browser, also at midnight and over a year', () => {
  const at = '2026-12-31T23:30:00Z'
  process.env.TZ = 'America/New_York'
  assert.equal(monthOf(at), '2026-12')
  process.env.TZ = 'Europe/Berlin'
  assert.equal(monthOf(at), '2027-01')
  assert.deepEqual([monthOf(undefined), monthOf('soon')], ['none', 'none'])
})

test('the newest month comes first, and those without a date last', () => {
  const past = [m(9), m(8, '2027-01-02T12:00:00Z'), m(7, '2026-12-20T12:00:00Z'), m(6, '2026-12-10T12:00:00Z'), m(5, '2025-12-10T12:00:00Z')]
  assert.deepEqual(monthsOf(past).map(([month, all]) => [month, all.map((x) => x.iid)]), [['2027-01', [8]], ['2026-12', [7, 6]], ['2025-12', [5]], ['none', [9]]])
  assert.deepEqual(monthsOf([]), [])
  const cards = shelfCards(shop, past, null)
  assert.deepEqual(ids(cards), ['past/2027-01', 'm8', 'past/2026-12', 'past/2025-12', 'past/none'])
  assert.equal(cards.at(-1).title, 'Without a date')
  assert.match(cards[2].title, /2026/)
  assert.equal(describe(cards[2], now).word, '2 done')
})

test('an older month opens beside the newest, which stays open', () => {
  const past = [m(8, '2026-12-20T12:00:00Z'), m(7, '2026-11-20T12:00:00Z'), m(6, '2026-10-20T12:00:00Z')]
  const open = (month) => ids(shelfCards(shop, past, month))
  assert.deepEqual(open('2026-11'), ['past/2026-12', 'm8', 'past/2026-11', 'm7', 'past/2026-10'])
  assert.deepEqual(open('2026-10'), ['past/2026-12', 'm8', 'past/2026-11', 'past/2026-10', 'm6'])
  assert.deepEqual(open('2026-12'), open(null))
  const [newest, , older, line] = shelfCards(shop, past, '2026-11')
  assert.deepEqual([newest.monthInfo, older.monthInfo], [{ count: 1, open: true, newest: true }, { count: 1, open: true, newest: false }])
  assert.equal(line.parent, older.id)
})

test('a line says what is known of a milestone, and drops the version, the issues and then the time', () => {
  const [, card] = shelfCards(shop, [m(8, '2026-12-20T12:00:00Z', { version: '2026.12.3' })], null)
  const said = saidBy(card, now)
  assert.deepEqual([said.issues, said.version], ['3 merged', '2026.12.3'])
  assert.ok(said.time)
  assert.deepEqual(saidBy(shelfCards(shop, [m(8, undefined, { merged: 0, total: 0 })], null)[1], now), { issues: '', version: '', time: '' })
  const text = describe(card, now)
  assert.deepEqual([text.kind, text.ref, text.mark, text.line], ['Milestone', '%8', 'done', `3 merged · 2026.12.3 · ${said.time}`])
  assert.deepEqual(pageOf(card), { name: 'stream-milestone', params: { namespace: 'team-a', name: 'shop', iid: '8' } })
  const shows = (width) => Object.entries(lineShows('1234567890', { issues: 'aaaa', version: 'bbbb', time: 'cccc' }, width, (t) => t.length * 10, 10)).filter(([, v]) => v).map(([k]) => k)
  assert.deepEqual([250, 249, 200, 199, 150, 149].map((w) => shows(w).join(' ')), ['issues version time', 'issues time', 'issues time', 'time', 'time', ''])
})

test('an address on the map of a project leads to a card, a month, a past milestone or the whole of it', () => {
  const live = new Set([P, `${P}/m20`, `${P}/m20/i5`])
  const has = (id) => live.has(id)
  const past = [m(12, '2026-11-05T12:00:00Z')]
  const to = (rest, p = past) => leadsIn(P, rest && `${P}/${rest}`, has, p)?.replace(`${P}/`, '')
  assert.equal(leadsIn(P, P, has, null), P)
  assert.equal(to('m20/i5', null), 'm20/i5')
  assert.equal(to('m20/i99', null), 'm20')
  assert.deepEqual([to('m12', null), to('m12/i77', null), to('past/2026-11', null)], ['wait', 'wait', 'wait'])
  assert.deepEqual([to('m12'), to('m12/i77'), to('past/2026-11')], ['m12', 'm12', 'past/2026-11'])
  assert.deepEqual([to('m404'), to('past/2020-01'), to('nothing')], [undefined, undefined, undefined])
  assert.equal(leadsIn(P, 'team-a/docs/m1', has, past), null)
})

test('on the whole map only an address of a milestone that is gone leads to the map of its project', () => {
  const live = new Set([P, `${P}/m20`])
  const to = (id) => finished(id, (x) => live.has(x))
  assert.deepEqual([`${P}/m12`, `${P}/m12/i77`].map(to), [P, P])
  assert.deepEqual([P, `${P}/m20`, `${P}/m20/i99`, `${P}/queue`, 'team-a/gone/m1'].map(to), [null, null, null, null, null])
})

test('the addresses keep the project one is in, and leave it for a card of another', () => {
  const q = (place) => JSON.parse(JSON.stringify(queryOf(place)))
  assert.deepEqual(q({}), {})
  assert.deepEqual(q({ inside: P, at: `${P}/m12`, page: true, list: true }), { in: P, view: 'list', at: `${P}/m12`, page: '1' })
  assert.deepEqual(q({ inside: P }), { in: P })
  assert.deepEqual(q({ inside: P, at: 'team-a/shop-two/m1' }), { at: 'team-a/shop-two/m1' })
  assert.deepEqual(q({ page: true }), {})
  assert.equal(projectOf(`${P}/m12/i77`), P)
  assert.equal(mapAt({}).name, 'map')
  assert.deepEqual([pageAt(P).state, pageAt(P, 'page', { inside: P }).query.in], [{ mapPage: 'map' }, P])
})

test('those that ended meanwhile are few; more are a new shelf', () => {
  const past = [m(2), m(1)]
  assert.deepEqual(freshIn(past, past), [])
  assert.deepEqual(freshIn(past, [m(3), ...past]).map((x) => x.iid), [3])
  assert.equal(freshIn([], [1, 2, 3, 4, 5].map((i) => m(i))), null)
})

test('a history database that stops answering takes nothing off the shelf', () => {
  const had = { milestones: [m(5, '2026-12-02T12:00:00Z'), m(4, '2026-11-02T12:00:00Z'), m(1)], history: true, more: true }
  const live = { milestones: [m(6, '2026-12-20T12:00:00Z'), m(5, '2026-12-01T00:00:00Z', { version: '' })], history: false, more: false }
  const kept = keptFrom(had, live)
  assert.deepEqual(kept.milestones.map((x) => x.iid), [6, 5, 4, 1])
  assert.equal(kept.milestones[1], had.milestones[0], 'one that is known stays as it was')
  assert.deepEqual([kept.history, kept.more], [true, true])
  assert.deepEqual(freshIn(had.milestones, kept.milestones).map((x) => x.iid), [6])
  assert.equal(keptFrom(had, had), null)
  assert.equal(keptFrom(null, live), null, 'nothing was known')
  assert.equal(keptFrom({ ...had, history: false }, live), null)
})

test('the issues of a finished milestone: the merged ones, the newest first, then the rest, each to its page on the Desk', () => {
  const [, card] = shelfCards(shop, [m(8, '2026-12-20T12:00:00Z')], null)
  const figures = { costUSD: '1.50', costKnown: true, tokens: 0 }
  const row = (iid, state, mergedAt, more = {}) => ({ iid, title: `I${iid}`, state, mergedAt, ...more })
  const { merged, rest } = issuesOf(card, [row(1, 'merged', '2026-12-01T00:00:00Z', { mergeRequestIID: 11, version: '2026.12.1', figures }), row(2, 'skipped'), row(3, 'merged', '2026-12-02T00:00:00Z'), row(4, 'closed'), row(5, 'pending')])
  assert.deepEqual([merged, rest].map((all) => all.map((x) => x.card.iid)), [[3, 1], [2, 4, 5]])
  assert.deepEqual(rest.map((x) => describe(x.card, now).word), ['Skipped', 'Closed', 'Done'])
  assert.equal(merged[1].version, '2026.12.1')
  assert.match(merged[1].cost, /1\.50/)
  assert.equal(merged[0].cost, '', 'nobody knows it')
  assert.match(describe(merged[1].card, now).line, /^!11 · /)
  assert.deepEqual(pageOf(merged[1].card), { name: 'issue', params: { namespace: 'team-a', name: 'shop', iid: '8', issue: '1' } })
  assert.deepEqual([knownCost(null), knownCost({ ...figures, costKnown: false, tokens: 9000 })], ['', ''])
})

// A project with one card above a shelf, in a window of this free width.
const live = { ...emptyLayout(), placed: new Map([[P, { card: shop, box: { x: 10, y: 20, w: 800, h: 300 }, form: 'project', depth: 0, inside: null }]]), all: { x: 10, y: 20, w: 800, h: 300 } }
const many = (n, month = '11') => Array.from({ length: n }, (_, i) => m(1000 - i, `2026-${month}-10T12:00:00Z`))
const shelf = (past, more = {}) => ({ cards: shelfCards(shop, past, null), ended: [], idle: false, state: 'known', history: true, more: false, ...more })
const laid = (s, free = 1200, frame = 1600, rem = 16) => withShelf(live, s, { frame, free, rem })
const apart = (a, b) => a.x + a.w <= b.x + 0.01 || b.x + b.w <= a.x + 0.01 || a.y + a.h <= b.y + 0.01 || b.y + b.h <= a.y + 0.01

test('the lines of the shelf lie apart below what runs, each a target, at 1, 14 and 60', () => {
  for (const n of [1, 14, 60])
    for (const [free, frame, rem] of [[343, 420, 16], [736, 900, 16], [1200, 1600, 16], [343, 420, 32]]) {
      const l = laid(shelf(many(n)), free, frame, rem)
      const lines = [...l.placed.values()].filter((p) => p.card.id !== P)
      assert.equal(lines.length, n + 1)
      const view = { w: free, h: 800, left: 0, right: 0, top: 0, bottom: 0 }
      lines.forEach((a, i) => {
        const r = onScreen(a.box, { x: 0, y: 0, s: free / l.all.w }, view)
        assert.ok(r.h >= 24 && r.h >= rem * 1.8 && a.box.y > 320 && a.box.y + a.box.h <= l.all.y + l.all.h, `${n} at ${free}`)
        for (const b of lines.slice(i + 1)) assert.ok(apart(a.box, b.box))
      })
      const columns = new Set(lines.filter((p) => p.form === 'past').map((p) => p.box.x)).size
      assert.equal(columns, free >= 1100 && n > 1 ? 2 : 1)
    }
})

test('nothing moves when the past comes or a milestone ends', () => {
  const before = laid(shelf([], { state: 'loading' }))
  const after = laid(shelf(many(14)))
  assert.deepEqual(after.placed.get(P).box, live.placed.get(P).box)
  assert.deepEqual(before.notes.map((n) => n.says), ['loading'])
  const ended = { ...shelfCards(shop, [m(2000, '2026-12-01T12:00:00Z')], null)[1] }
  const with1 = laid(shelf(many(14), { ended: [ended] }))
  for (const [id, p] of after.placed) assert.deepEqual(with1.placed.get(id).box, p.box, id)
  const at = with1.placed.get(ended.id).box
  for (const [id, p] of after.placed) assert.ok(apart(at, p.box), id)
  assert.ok(at.y < with1.placed.get(`${P}/past/2026-11`).box.y)
  // The next one ends and its load fails: that is said at the end, and not over the line.
  const failed = laid(shelf(many(14), { ended: [ended], state: 'failed' }))
  for (const [id, p] of with1.placed) assert.deepEqual(failed.placed.get(id).box, p.box, id)
  assert.deepEqual(failed.notes.map((n) => n.says), ['failed'])
  for (const [id, p] of failed.placed) assert.ok(apart(failed.notes[0].box, p.box), id)
})

test('the shelf says what it waits for and what is missing', () => {
  const says = (past, more) => laid(shelf(past, more)).notes.map((n) => n.says)
  assert.deepEqual(says(many(1)), [])
  assert.deepEqual(says(many(1), { idle: true }), ['idle'])
  assert.deepEqual(says([], { idle: true }), ['empty'])
  assert.deepEqual(says([], { idle: true, state: 'loading' }), ['idle', 'loading'])
  assert.deepEqual(says([], { state: 'failed' }), ['failed'])
  assert.deepEqual(says([], { idle: true, history: false }), ['idle', 'noHistory'])
  assert.deepEqual(says(many(1), { more: true }), ['more'])
  assert.deepEqual(notesOf(shelf([])), { above: undefined, free: undefined, below: undefined })
})

test('what runs leaves room for the shelf below it, and a project without it is as wide as the window', () => {
  const room = { w: 1200, h: 700 }
  const frame = (w, h) => frameOf({ x: 0, y: 0, w, h }, room, { idle: false, tall: false })
  assert.equal((600 * room.w) / frame(1000, 600), room.h * 0.62)
  assert.equal(frame(1600, 1000), 2400, 'no smaller than half its size')
  assert.equal(frame(2000, 300), 2000, 'a flat one takes the width')
  assert.equal(frameOf({ x: 0, y: 0, w: 300, h: 80 }, room, { idle: true, tall: false }), 1200)
  assert.equal(frameOf({ x: 0, y: 0, w: 500, h: 900 }, { w: 343, h: 600 }, { idle: false, tall: true }), 500)
})

test('a milestone that ended leaves the layout with the arrows between its issues', () => {
  const card = (id, kind, parent, more = {}) => ({ id: `${P}/${id}`, kind, parent, namespace: 'team-a', project: 'shop', title: id, state: 'waiting', ...more })
  const issue = (iid) => card(`m14/i${iid}`, 'issue', `${P}/m14`, { milestoneIID: 14, iid, issueInfo: { state: 'pending', position: iid } })
  const cards = [shop, card('m14', 'milestone', P, { iid: 14, milestoneIID: 14, milestoneInfo: { state: 'running', merged: 0, total: 2 } }), issue(1), issue(2), card('m15', 'milestone', P, { iid: 15, milestoneIID: 15, milestoneInfo: { state: 'waiting', merged: 0, total: 0 } })]
  const links = [{ from: `${P}/m14/i2`, to: `${P}/m14/i1`, kind: 'waitsFor' }]
  const all = place(cards, links, emptyMemory(), 1.6, true, null, 1280)
  assert.deepEqual(all.arrows, [[`${P}/m14/i1`, `${P}/m14/i2`]])
  const left = without(all, new Set([1, 2, 3].map((x) => cards[x].id)))
  assert.deepEqual([...left.placed.keys()], [P, `${P}/m15`])
  assert.deepEqual(left.placed.get(`${P}/m15`), all.placed.get(`${P}/m15`))
  assert.deepEqual(left.arrows, [])
  // The map draws it: a line to a card that has no place would end it.
  const view = { w: 1280, h: 800, left: 16, right: 16, top: 72, bottom: 16 }
  assert.deepEqual(linesOf(links, left, { x: 0, y: 0, s: 1 }, view, null), [])
  assert.equal(without(all, new Set()), all)
})
