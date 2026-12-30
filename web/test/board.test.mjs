// Tests of src/board.ts: npm test (node --test, no extra dependencies).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { boardColumn } from '../src/board.ts'

test('boardColumn: only what waits for an owner in the Inbox needs you, whatever its stage', () => {
  for (const stage of ['failed', 'blocked', 'needs-input']) {
    assert.equal(boardColumn({ stage, work: { state: 'failed' } }), 'progress')
    assert.equal(boardColumn({ stage }), 'progress')
  }
  for (const stage of ['failed', 'ci', 'review', 'working']) assert.equal(boardColumn({ stage, work: { state: 'needsYou' } }), 'attention')
})

test('boardColumn: the other columns by stage, none for a finished task', () => {
  assert.deepEqual(
    ['working', 'waiting', 'pending', 'ci', 'review', 'planned', 'done'].map((stage) => boardColumn({ stage })),
    ['progress', 'progress', 'progress', 'ci', 'review', 'review', undefined],
  )
})
