// What an item that waits for an owner says (src/needText.ts).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { asksLine, blocksLine, needName, restLine, waitsLine } from '../src/needText.ts'

const problem = (over) => ({ kind: 'problem', title: 'Support refunds', reason: 'CI is **red** on !306 (job `web`). The fix failed twice.', ...over })

test('the question comes first, else what is wrong in one sentence', () => {
  const long = `Merge it anyway${', although one more check is red'.repeat(20)}?`
  assert.equal(asksLine(problem({ question: long })), long, 'a long question is whole')
  assert.equal(asksLine(problem({ question: 'Revert `d4e5f6a`?' })), 'Revert d4e5f6a?')
  assert.equal(asksLine(problem()), 'CI is red on !306 (job web).')
  assert.equal(asksLine({ ...problem(), kind: 'pause' }), 'CI is red on !306 (job web).')
  assert.equal(asksLine(problem({ reason: '' })), 'Support refunds', 'without a reason its title')
  assert.equal(asksLine(problem({ question: 'Merge?', toDo: 'Edit #42' })), 'To do by hand: Edit #42')
  // A question's and a proposal's title is what to decide.
  const prompt = { kind: 'prompt', title: 'In euros?', reason: 'needsInput' }
  assert.equal(asksLine(prompt), 'In euros?')
  assert.equal(asksLine(prompt, 'In euros?'), 'The agent needs input')
})

test('what it blocks, all of it or the first and a number', () => {
  assert.equal(blocksLine({}), '')
  assert.equal(blocksLine({ blocks: [1384] }), 'Blocks #1384')
  assert.equal(blocksLine({ blocks: [1384, 1385] }), 'Blocks #1384 and #1385')
  const five = { blocks: [1, 2, 3, 4, 5] }
  assert.equal(blocksLine(five), 'Blocks #1, #2, #3, #4 and #5')
  assert.equal(blocksLine(five, 3), 'Blocks #1, #2, #3 and 2 more')
  assert.equal(blocksLine({ blocks: [1, 2, 3] }, 3), 'Blocks #1, #2 and #3')
})

test('how long it waits', () => {
  const now = Date.parse('2026-12-03T12:00:00Z')
  const waits = (at, kind = 'problem') => waitsLine({ kind, at }, now)
  assert.equal(waits('2026-12-03T11:59:30Z'), 'Waiting for you since just now')
  assert.equal(waits('2026-12-03T11:15:00Z'), 'Waiting for you for 45 min')
  assert.equal(waits('2026-12-03T09:30:00Z'), 'Waiting for you for 2 h')
  assert.equal(waits('2026-12-02T09:00:00Z'), 'Waiting for you for 27 h')
  assert.equal(waits('2026-11-30T12:00:00Z'), 'Waiting for you for 3 days')
  assert.equal(waits(undefined), '')
  assert.equal(waits('2026-12-03T09:30:00Z', 'budgetWarning'), '', 'a warning asks nothing')
})

test('below it what it blocks and how long, and all of it in the name', () => {
  const now = Date.parse('2026-12-03T12:00:00Z')
  const n = problem({ question: 'Merge it with the red check?', blocks: [1, 2, 3, 4, 5], at: '2026-12-03T09:30:00Z' })
  assert.equal(restLine(n, now, 3), 'Blocks #1, #2, #3 and 2 more · Waiting for you for 2 h')
  assert.equal(needName(n, now), 'Merge it with the red check? Blocks #1, #2, #3, #4 and #5. Waiting for you for 2 h')
  assert.equal(needName(problem({ reason: 'CI is red' }), now), 'CI is red.')
  assert.equal(restLine(problem(), now), '')
})
