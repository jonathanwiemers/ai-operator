// The blocks the live map's panel answers a card's needs with
// (src/map/needs.ts).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { loads, needBlocks } from '../src/map/needs.ts'

const now = Date.parse('2026-12-03T12:00:00Z')
const prompt = (id, issueIID) => ({ id, kind: 'assessment', question: `${id}?`, options: [], state: 'open', ...(issueIID ? { issueIID } : {}) })
const hold = { iid: 284, title: 'Refunds', kind: 'ciFailed', reason: 'CI is red', since: '2026-12-03T10:00:00Z' }
const milestone = {
  iid: 14, title: 'Payments', state: 'running', issues: [], tasks: [],
  prompts: [prompt('Q7', 284), prompt('Q9')],
  pilot: { task: 'shop-m14-pilot', proposals: [{ id: 7, summary: 'Split it' }] },
  autopilot: { phase: 'Running', holds: [hold], items: [{ iid: 284, title: 'Refunds', state: 'Active', lane: 'held', task: 'shop-284-implement', hold }] },
}
const loose = { items: [], problems: [], reports: [], prompts: [prompt('Q3', 91)], proposals: [{ id: 2, summary: 'Close it' }], pilotTask: 'p' }
const item = (over) => ({ key: `${over.kind}-${over.promptID ?? over.issueIID ?? over.proposalID ?? 0}`, namespace: 'team-a', project: 'shop', milestoneIID: 14, title: 'x', ...over })
const blocks = (items, v = {}, seen = () => false) => needBlocks(items, { milestone, loose, now, ...v }, seen)
const short = (list) => list.map((b) => `${b.kind}:${b.key}`)

test('the oldest need comes first', () => {
  const a = item({ kind: 'prompt', promptID: 'Q9', at: '2026-12-03T11:00:00Z' })
  const b = item({ kind: 'proposal', proposalID: 7, at: '2026-12-03T09:00:00Z' })
  assert.deepEqual(short(blocks([a, b])), ['proposal:P7', 'prompt:Q9'])
})

test('a problem and its own question are one block', () => {
  const problem = item({ kind: 'problem', issueIID: 284, hold: true })
  const own = item({ kind: 'prompt', promptID: 'Q7', issueIID: 284 })
  const list = blocks([problem, own])
  assert.deepEqual(short(list), ['milestone:issue-284'])
  assert.deepEqual(list[0].items, [problem.key, own.key])
})

test("what an agent asks comes from its task", () => {
  const asks = item({ kind: 'prompt', reason: 'needsInput', task: 'shop-281-implement', promptID: 'Q1', issueIID: 281 })
  assert.deepEqual(loads([asks]), { milestone: 0, queue: false })
  const [b] = blocks([asks], { milestone: null })
  assert.deepEqual([b.kind, b.task, b.promptID], ['question', 'shop-281-implement', 'Q1'])
  const held = item({ kind: 'problem', pauseKind: 'needsInput', issueIID: 284, hold: true })
  const [, q] = blocks([held])
  assert.deepEqual([q.kind, q.task], ['question', 'shop-284-implement'])
})

test('the queue has its own problems and proposals', () => {
  const p = item({ kind: 'proposal', proposalID: 2, queue: true, milestoneIID: 0 })
  const q = item({ kind: 'prompt', promptID: 'Q3', issueIID: 91, queue: true, milestoneIID: 0 })
  assert.deepEqual(loads([p, q]), { milestone: 0, queue: true })
  const list = blocks([p, q])
  assert.deepEqual(list.map((b) => b.kind), ['proposal', 'queue'])
  assert.equal(list[0].queue, true)
})

test('nothing shows before its page has come, and what has no buttons is a link', () => {
  const p = item({ kind: 'prompt', promptID: 'Q9' })
  assert.deepEqual(loads([p]), { milestone: 14, queue: false })
  assert.deepEqual(blocks([p], { milestone: null }), [])
  assert.deepEqual(short(blocks([item({ kind: 'lesson' }), item({ kind: 'budget' })])), ['link:lesson-0', 'link:budget-0'])
  assert.deepEqual(blocks([item({ kind: 'dependency' })])[0].kind, 'dependency')
})

test('an item its page does not have any more is a link, but not after it was answered', () => {
  const p = item({ kind: 'prompt', promptID: 'Q99' })
  assert.deepEqual(blocks([p]).map((b) => b.kind), ['link'])
  assert.deepEqual(blocks([p], {}, (key) => key === p.key), [])
})

test("a milestone's pause says when it began", () => {
  const paused = { ...milestone, autopilot: { ...milestone.autopilot, phase: 'Paused', pausedReason: 'main is red', holds: [] } }
  const pausedSince = '2026-12-03T08:00:00Z'
  const [b] = blocks([item({ kind: 'pause', pausedSince })], { milestone: paused })
  assert.deepEqual([b.kind, b.key, b.since], ['milestone', 'issue-0', pausedSince])
})
