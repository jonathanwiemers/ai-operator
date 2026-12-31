// Which card of the live map opens which page, and what is on a milestone's
// (src/map/pages.ts).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { groupsOf, pageFor, pushed, releaseOf, spend, versionOf } from '../src/map/pages.ts'

const cards = Object.fromEntries(
  [
    ['p', 'project'], ['m', 'milestone', 'p'], ['q', 'queue', 'p'], ['i', 'issue', 'm'], ['r', 'release', 'm'], ['plan', 'plan', 'p'],
    ['mr', 'mergeRequest', 'm'], ['ci', 'pipeline', 'm'], ['coder', 'agent', 'm'], ['pilot', 'agent', 'm'], ['lone', 'mergeRequest', 'm'],
  ].map(([id, kind, parent]) => [id, { id, kind, parent }]),
)
const links = [{ from: 'mr', to: 'i', kind: 'belongs' }, { from: 'ci', to: 'mr', kind: 'on' }, { from: 'coder', to: 'i', kind: 'on' }, { from: 'pilot', to: 'm', kind: 'on' }]

test('each card leads to its own page, or to that of its issue or milestone', () => {
  const page = (id) => pageFor(cards[id], (x) => cards[x], links)
  assert.deepEqual(Object.keys(cards).map((id) => [id, page(id)]), [
    ['p', null], ['m', 'm'], ['q', 'q'], ['i', 'i'], ['r', 'm'], ['plan', 'plan'], ['mr', 'i'], ['ci', 'i'], ['coder', 'i'], ['pilot', null], ['lone', null],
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
  assert.deepEqual(order.map((iid) => releaseOf(iid, all, order)?.id), [1, 2, 2, 3])
  assert.equal(releaseOf(1, [], order), undefined)
  // Another tag had it already: that one names no issue.
  const had = { id: 5, state: 'AlreadyReleased', issues: [], afterIssue: 2, version: '2026.12.573', endedAt: '2026-12-31T13:00:00Z' }
  const of = (at) => releaseOf(1, [had, late], order, at)
  assert.equal(versionOf(of('2026-12-31T12:00:00Z')), '2026.12.573')
  assert.equal(versionOf(of('2026-12-31T14:00:00Z')), undefined)
  assert.equal(of(undefined).id, 3)
})
