// Which card of the live map opens which page, and what is on a milestone's
// (src/map/pages.ts).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { endOf, groupsOf, pageFor, pushed, releaseOf, spend, versionOf } from '../src/map/pages.ts'

const cards = Object.fromEntries(
  [
    ['p', 'project'], ['m', 'milestone', 'p'], ['q', 'queue', 'p'], ['i', 'issue', 'm'], ['r', 'release', 'm'], ['plan', 'plan', 'p'], ['plan/d1', 'draft', 'plan'], ['plan/d1/r2', 'requirement', 'plan/d1'],
    ['mr', 'mergeRequest', 'm'], ['ci', 'pipeline', 'm'], ['coder', 'agent', 'm'], ['pilot', 'agent', 'm'], ['lone', 'mergeRequest', 'm'],
  ].map(([id, kind, parent]) => [id, { id, kind, parent }]),
)
const links = [{ from: 'mr', to: 'i', kind: 'belongs' }, { from: 'ci', to: 'mr', kind: 'on' }, { from: 'coder', to: 'i', kind: 'on' }, { from: 'pilot', to: 'm', kind: 'on' }]

test('each card leads to its own page, or to that of its issue, its milestone or its plan', () => {
  const page = (id) => pageFor(cards[id], (x) => cards[x], links)
  assert.deepEqual(Object.keys(cards).map((id) => [id, page(id)]), [
    ['p', null], ['m', 'm'], ['q', 'q'], ['i', 'i'], ['r', 'm'], ['plan', 'plan'], ['plan/d1', 'plan'], ['plan/d1/r2', 'plan'], ['mr', 'i'], ['ci', 'i'], ['coder', 'i'], ['pilot', null], ['lone', null],
  ])
})

test('a push is new after a pause, and spent once it opened a page', () => {
  assert.equal(pushed(1000), 'new')
  assert.equal(pushed(1100), 'same')
  spend()
  assert.equal(pushed(1200), 'spent')
  assert.equal(pushed(1350), 'spent')
  assert.equal(pushed(1600), 'new')
  assert.equal(pushed(1700), 'same')
})

const issue = (id, state, position, info = {}, more = {}) => ({ id, state, issueInfo: { state: 'pending', position, ...info }, ...more })
test('at work now, what needs its owner first; then the order of the build; then the newest', () => {
  const g = groupsOf([
    issue('wait2', 'waiting', 6), issue('wait1', 'waiting', 5),
    issue('run', 'running', 3, { state: 'active' }), issue('asks', 'waiting', 4, { state: 'active' }, { needs: [{}] }), issue('fail', 'failed', 7), issue('held', 'paused', 8),
    issue('old', 'done', 1, { state: 'merged', mergedAt: '2026-12-01T00:00:00Z' }), issue('new', 'done', 2, { state: 'merged', mergedAt: '2026-12-02T00:00:00Z' }),
  ])
  assert.deepEqual(Object.values(g).map((all) => all.map((c) => c.id)), [['asks', 'fail', 'run'], ['wait1', 'wait2', 'held'], ['new', 'old']])
})

test('the release of an issue: the one that has it, else the next one behind it', () => {
  const order = [1, 2, 3, 4]
  const out = { id: 1, state: 'Released', issues: [1], afterIssue: 1 }
  const soon = { id: 2, state: 'Planned', issues: [], afterIssue: 3 }
  const late = { id: 3, state: 'Planned', issues: [], afterIssue: 4 }
  const all = [late, { id: 4, state: 'Dropped', afterIssue: 2 }, soon, out]
  assert.deepEqual(order.map((iid) => releaseOf(iid, all, order, () => undefined)?.id), [1, 2, 2, 3])
  assert.equal(releaseOf(1, [], order, () => undefined), undefined)
  // One failed, and a later one has the issue: that is where its version is.
  assert.equal(releaseOf(1, [{ id: 8, state: 'Failed', issues: [1], afterIssue: 1 }, out], order, () => undefined)?.id, 1)
})

test('a release that was out before its turn has only what was merged before it', () => {
  const order = [1, 2, 3, 4]
  const had = { id: 5, state: 'AlreadyReleased', issues: [], afterIssue: 3, version: 'V', endedAt: '2026-12-31T20:00:00Z' }
  const next = { id: 6, state: 'Planned', issues: [], afterIssue: 4 }
  const failed = { id: 7, state: 'Failed', issues: [], afterIssue: 1 }
  const at = (times) => (iid) => times[iid] && `2026-12-31T${times[iid]}:00Z`
  const id = (iid, times, all = [had, next]) => releaseOf(iid, all, order, at(times))?.id
  assert.equal(id(3, { 3: '12:00' }), 5)
  assert.equal(id(1, { 1: '11:00', 3: '12:00' }), 5)
  // Merged after it, though before anybody saw the tag.
  assert.equal(id(2, { 2: '13:00', 3: '12:00' }), 6)
  // Behind it in the order, and merged before it.
  assert.equal(id(4, { 4: '11:00', 3: '12:00' }), 5)
  assert.equal(id(1, { 1: '11:00', 3: '12:00' }, [failed, had, next]), 5)
  // Without the times nobody knows.
  assert.equal(id(1, { 1: '11:00' }), 6)
  assert.equal(versionOf(had), 'V')
  assert.equal(versionOf(next), undefined)
})

test('at the end of the zoom a card opens its page, a project its map and an older month itself', () => {
  const end = (card, inside = null) => endOf(card, (x) => cards[x], links, inside)
  assert.deepEqual(end(cards.p), { map: 'p' })
  assert.equal(end(cards.p, 'p'), null, 'one is on it already')
  assert.deepEqual([end(cards.i), end(cards.mr), end(cards.pilot)], [{ page: 'i' }, { page: 'i' }, null])
  assert.deepEqual(end({ id: 'p/m3', kind: 'past', parent: 'p/past/2026-11' }, 'p'), { page: 'p/m3' })
  const month = (newest) => ({ id: 'p/past/2026-11', kind: 'month', monthInfo: { count: 2, open: newest, newest } })
  assert.deepEqual([end(month(false), 'p'), end(month(true), 'p')], [{ month: 'p/past/2026-11' }, null])
})
