// Tests of src/needsOpen.ts: npm test (node --test, no extra dependencies).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { needsOpen } from '../src/needsOpen.ts'

const prompt = (id, kind, state, issueIID) => ({
  id,
  kind,
  question: `${id}?`,
  options: [],
  ...(state ? { state } : {}),
  ...(issueIID ? { issueIID } : {}),
})

// needs are Inbox items of problems of these issues; 0 is the milestone.
const needs = (...iids) => iids.map((iid) => ({ kind: 'problem', key: `p${iid}`, ...(iid && { issueIID: iid }) }))
const asks = (...ids) => ids.map((promptID) => ({ kind: 'prompt', key: promptID, promptID, reason: 'assessment' }))

test('needsOpen: one open assessment prompt counts 1, closed ones are not under Open', () => {
  const n = needsOpen({ iid: 3, inbox: asks('Q2'), prompts: [prompt('Q2', 'assessment'), prompt('Q1', 'mainHealth', 'answered')] })
  assert.deepEqual(n.problems.map((p) => [p.iid, p.prompts.map((q) => q.id)]), [[0, ['Q2']]])
  assert.equal(n.count, 1)
})

test('needsOpen: a pause, a hold and two prompts on one issue are one problem (R11)', () => {
  const n = needsOpen({
    iid: 29,
    inbox: needs(558),
    issues: [{ iid: 558, title: 'Desk facts' }],
    autopilot: { phase: 'Paused', pauseKind: 'cycle', pauseIssue: 558, holds: [{ iid: 558, kind: 'needsInput' }] },
    prompts: [prompt('Q1', 'assessment', 'open', 558), prompt('Q2', 'assessment', 'open', 558)],
  })
  assert.equal(n.problems.length, 1)
  const [p] = n.problems
  assert.equal(p.iid, 558)
  assert.equal(p.title, 'Desk facts')
  assert.equal(p.paused, true)
  assert.equal(p.hold?.iid, 558)
  assert.deepEqual(p.prompts.map((q) => q.id), ['Q1', 'Q2'])
  assert.equal(n.count, 1)
})

test('needsOpen: a milestone-wide pause and a held issue are two problems; the pause card keeps its prompt', () => {
  const n = needsOpen({
    iid: 3,
    inbox: needs(0, 7),
    autopilot: { phase: 'Paused', pauseKind: 'mainRed', holds: [{ iid: 7, kind: 'ciRed' }] },
    prompts: [prompt('Q5', 'mainHealth'), prompt('Q4', 'assessment', 'open', 7)],
  })
  assert.deepEqual(
    n.problems.map((p) => [p.iid, p.paused, p.hold?.iid, p.prompts.map((q) => q.id)]),
    [
      [0, true, undefined, []],
      [7, false, 7, ['Q4']],
    ],
  )
  assert.equal(n.count, 2)
})

test('needsOpen: an older view without pauseIssue puts the pause on pausedFor', () => {
  const n = needsOpen({ iid: 3, autopilot: { phase: 'Paused', pauseKind: 'needsInput', pausedFor: 9 } })
  assert.deepEqual(n.problems.map((p) => [p.iid, p.paused]), [[9, true]])
})

test('needsOpen: proposals are counted beside the problems', () => {
  const n = needsOpen({
    iid: 3,
    inbox: [...needs(7, 8), { kind: 'proposal', key: 'P2', proposalID: 2 }, { kind: 'budgetWarning', key: 'b', issueIID: 9 }],
    autopilot: { phase: 'Running', holds: [{ iid: 7, kind: 'ciRed' }, { iid: 8, kind: 'runFailed' }] },
    prompts: [prompt('Q4', 'assessment', 'open', 8)],
    pilot: { proposals: [{ id: 2, summary: 'retry #7' }], acted: [], interventions: [] },
  })
  assert.deepEqual(n.problems.map((p) => p.iid).sort(), [7, 8])
  assert.equal(n.proposals.length, 1)
  assert.equal(n.count, 3)
})

test('needsOpen: a problem with only handled entries is not under Open', () => {
  const n = needsOpen({ iid: 3, prompts: [prompt('Q1', 'assessment', 'answered', 7)] })
  assert.deepEqual(n.problems, [])
  assert.equal(n.count, 0)
})

test('needsOpen: a stored milestone has nothing open', () => {
  const n = needsOpen({ iid: 3, stored: true, autopilot: { phase: 'Paused' }, prompts: [prompt('Q2', 'assessment')] })
  assert.equal(n.count, 0)
  assert.deepEqual(n.problems, [])
})

test('needsOpen: a problem without an Inbox item is listed and does not count, whatever is asked about it', () => {
  const hold = (iid) => ({ iid, kind: 'ciRed', report: { tried: [] } })
  const n = needsOpen({ iid: 3, inbox: needs(8), autopilot: { phase: 'Running', holds: [hold(7), hold(8)] } })
  assert.deepEqual(n.problems.map((p) => [p.iid, p.working, p.item?.key]), [[7, true, undefined], [8, false, 'p8']])
  assert.equal(n.count, 1)
  // An announced answer, or a question that recommends doing nothing: the server has no item for either.
  const doNothing = { ...prompt('Q4', 'assessment', 'open', 7), options: [{ id: 'a', label: 'Do nothing', recommended: true }] }
  for (const q of [{ ...doNothing, answerAt: '2026-12-29T10:00:00Z' }, doNothing]) {
    const m = { iid: 3, inbox: [], autopilot: { phase: 'Running', holds: [hold(7)] }, prompts: [q] }
    assert.deepEqual([needsOpen(m).count, needsOpen(m).problems[0].prompts.length], [0, 1])
    assert.equal(needsOpen({ ...m, inbox: needs(7) }).count, 1, 'handed over after 2 h')
  }
})

test('needsOpen: #1383 before and after its fix', () => {
  const held = (work) => ({ iid: 1383, title: 'x', state: 'Active', lane: 'held', work })
  const m = (over, work) => ({ iid: 5, state: 'paused', prompts: [prompt('Q4', 'assessment', 'open', 1383)], ...over,
    autopilot: { phase: 'Paused', pauseKind: 'stuck', holds: [{ iid: 1383, kind: 'findings' }], items: [held(work)] } })
  const before = needsOpen(m({ inbox: needs(1383), work: { state: 'needsYou' } }))
  assert.deepEqual(before.problems.map((p) => [p.iid, p.paused, p.working, p.fixed]), [[0, true, true, false], [1383, false, false, false]])
  assert.equal(before.count, 1)
  // Its pipeline runs: nobody is needed, and the milestone is not stuck.
  const ci = { state: 'waiting', wait: { kind: 'ci', issueIID: 1383 } }
  const after = needsOpen(m({ inbox: [], work: ci }, { ...ci, held: { kind: 'findings', reason: 'x' } }))
  assert.deepEqual(after.problems.map((p) => [p.iid, p.working, p.fixed]), [[1383, true, true]])
  assert.equal(after.count, 0)
})

test('needsOpen: an Inbox item without a hold or a question is a problem too', () => {
  const agent = { kind: 'prompt', key: 'a', promptID: 'Q1', reason: 'needsInput', issueIID: 9 }
  // The agent's Q1 is not the pilot's.
  const n = needsOpen({ iid: 3, inbox: [...needs(7), agent], prompts: [prompt('Q1', 'assessment', 'answered', 4)] })
  assert.deepEqual(n.problems.map((p) => [p.iid, p.working]), [[7, false], [9, false]])
})
