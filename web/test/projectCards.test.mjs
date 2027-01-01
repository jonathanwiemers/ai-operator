// Tests of src/projectCards.ts: npm test (node --test, no extra dependencies).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { projectCards, stateCounts, stateFilter } from '../src/projectCards.ts'

const proj = (name, extra = {}) => ({ namespace: 'acme', name, suspend: false, state: { state: 'idle' }, ...extra })
const ms = (project, iid, state, extra = {}) => ({
  namespace: 'acme',
  project,
  iid,
  title: `M${iid}`,
  state,
  progress: { merged: 1, total: 4, open: 3 },
  needsYou: 0,
  ...extra,
})
const work = (project, issueIID, extra = {}) => ({ namespace: 'acme', project, issueIID, title: `I${issueIID}`, ...extra })
const names = (list) => list.map((c) => c.name)

test('needsYou is the count of the project\'s state', () => {
  const { cards } = projectCards([proj('shop', { state: { state: 'needsYou', needs: { count: 2 } } })], [], [])
  assert.equal(cards[0].needsYou, 2)
})

test('a paused queue head is under building, in iid order', () => {
  const { cards } = projectCards([proj('shop')], [ms('shop', 9, 'running'), ms('shop', 5, 'paused')], [])
  assert.deepEqual(cards[0].building.map((m) => [m.iid, m.state]), [[5, 'paused'], [9, 'running']])
  assert.deepEqual(cards[0].building[0].progress, { merged: 1, total: 4, open: 3 })
  assert.equal(projectCards([proj('shop')], [ms('shop', 5, 'paused', { inCI: true })], []).cards[0].building[0].inCI, true)
})

test('upNext is sorted by queue position: three and the rest', () => {
  const rows = [4, 2, 1, 3].map((p) => ms('shop', 10 + p, 'waiting', { queuePosition: p }))
  rows.push(ms('shop', 99, 'waiting', { queuePosition: 0 }), ms('shop', 98, 'waiting'))
  const { cards } = projectCards([proj('shop')], rows, [])
  assert.deepEqual(cards[0].upNext.map((m) => m.iid), [11, 12, 13])
  assert.deepEqual(cards[0].upNext.map((m) => m.queuePosition), [1, 2, 3])
  assert.equal(cards[0].moreQueued, 1)
})

test('running issues group under their milestone, loose last; unknown milestone is #iid', () => {
  const rows = [ms('shop', 3, 'running'), ms('shop', 2, 'paused')]
  const w = [
    work('shop', 1, { work: { state: 'working' } }),
    work('shop', 2, { milestoneIID: 3 }),
    work('shop', 4, { milestoneIID: 2 }),
    work('shop', 5, { milestoneIID: 7 }),
    { namespace: 'acme', project: 'shop', title: 'project entry' },
  ]
  const { cards } = projectCards([proj('shop')], rows, w)
  assert.deepEqual(
    cards[0].runningIssues.map((g) => [g.title, g.issues.map((i) => i.iid)]),
    [['M2', [4]], ['M3', [2]], ['#7', [5]], ['Loose issues', [1]]],
  )
  assert.deepEqual(cards[0].runningIssues[3].issues[0], { iid: 1, title: 'I1', work: { state: 'working' } })
})

test('cards: running first, then by lastActivityAt; needs-you is no tier', () => {
  // gamma working now; delta needs you but ran two days ago; beta an hour
  // ago; alpha yesterday — same cases as the milestone acceptance.
  const projects = [
    proj('alpha', { lastActivityAt: '2026-12-17T12:00:00Z' }),
    proj('beta', { lastActivityAt: '2026-12-18T11:00:00Z' }),
    proj('gamma', { state: { state: 'working', runs: 1, run: { state: 'working', issueIID: 5, task: 't' } }, lastActivityAt: '2026-12-18T10:00:00Z' }),
    proj('delta', { state: { state: 'needsYou', needs: { count: 1 } }, lastActivityAt: '2026-12-16T12:00:00Z' }),
  ]
  const rows = [
    ms('gamma', 1, 'running'),
    ms('alpha', 1, 'waiting', { queuePosition: 1 }),
    ms('beta', 1, 'waiting', { queuePosition: 1 }),
  ]
  const { cards, idle } = projectCards(projects, rows, [])
  assert.deepEqual(names(cards), ['gamma', 'beta', 'alpha', 'delta'])
  assert.equal(cards[3].needsYou, 1)
  assert.deepEqual(names(idle), [])
})

test('idle: by lastActivityAt, then name when none', () => {
  const projects = [
    proj('c', { activeMilestones: 2, lastActivityAt: '2026-12-17T12:00:00Z' }),
    proj('b'),
    proj('a', { lastActivityAt: '2026-12-18T08:00:00Z' }),
    proj('aardvark'),
  ]
  const { cards, idle } = projectCards(projects, [ms('a', 1, 'planned')], [])
  assert.deepEqual(cards, [])
  assert.deepEqual(names(idle), ['a', 'c', 'aardvark', 'b'])
  assert.equal(idle[0].planned, 1)
  assert.equal('finishing' in idle[2], false)
  assert.equal(idle[3].needsYou, 0)
})

test('suspended is kept', () => {
  const { idle } = projectCards([proj('a', { suspend: true })], [], [])
  assert.equal(idle[0].suspended, true)
})

test('data of an unknown project is left out; namespaces are told apart', () => {
  const other = { namespace: 'other', project: 'shop', iid: 1, title: 'x', state: 'running', progress: { merged: 0, total: 0, open: 0 } }
  const { cards, idle } = projectCards(
    [proj('shop')],
    [ms('ghost', 1, 'running'), other],
    [work('ghost', 1), { ...work('shop', 2), namespace: 'other' }],
  )
  assert.deepEqual(cards, [])
  assert.deepEqual(names(idle), ['shop'])
  assert.equal(idle[0].needsYou, 0)
})

test('a project that is not idle has a card, whatever it builds', () => {
  const { cards, idle } = projectCards([proj('shop', { state: { state: 'waiting', wait: { kind: 'suspended' } } }), proj('docs')], [], [])
  assert.deepEqual([names(cards), names(idle)], [['shop'], ['docs']])
})

test('stateCounts: in the order of the states, without empty ones but the filtered', () => {
  const of = (...states) => states.map((state) => ({ state: { state } }))
  const text = (cs) => cs.map((c) => `${c.label} ${c.count}`)
  assert.deepEqual(text(stateCounts(of('idle', 'slow', 'needsYou', 'idle'), null)), ['Needs you 1', 'Slow 1', 'Idle 2'])
  assert.deepEqual(text(stateCounts(of('idle'), 'overdue')), ['Overdue 0', 'Idle 1'])
  assert.equal(stateFilter('slow'), 'slow')
  assert.equal(stateFilter('nope'), null)
  assert.equal(stateFilter(undefined), null)
})
