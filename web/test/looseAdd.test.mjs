// Tests of src/looseAdd.ts: npm test.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { addRows, tickNumber, tookAny } from '../src/looseAdd.ts'
import { selectionOrder } from '../src/looseIssues.ts'

const issue = (iid, title, inQueue = false) => ({ iid, title, labels: ['ai-generated'], author: 'operator-ai', updatedAt: '', webURL: '', inQueue })
const issues = [issue(1230, 'Let the pilot read the operator log'), issue(1147, 'Bump the Go toolchain'), issue(1115, 'Flaky toolchain image'), issue(190, 'Toolchain typo', true)]
const iids = (q) => addRows(issues, q).map((i) => i.iid)

test('addRows: an issue in the queue shows only for a search that matches it', () => {
  assert.deepEqual(iids(''), [1230, 1147, 1115])
  assert.deepEqual(iids('  '), [1230, 1147, 1115])
  assert.deepEqual(iids('toolchain'), [1147, 1115, 190])
  assert.deepEqual(iids('#190'), [190])
  assert.deepEqual(iids('pilot'), [1230])
  assert.deepEqual(iids('nothing like it'), [])
})

test('tickNumber: the order of the ticks, closed up after an untick', () => {
  const numbers = (order) => issues.map((i) => tickNumber(order, i.iid))
  let order = selectionOrder([], { 1147: true }, issues)
  order = selectionOrder(order, { 1147: true, 1230: true }, issues)
  assert.deepEqual(numbers(order), [2, 1, 0, 0])
  order = selectionOrder(order, { 1230: true }, issues)
  assert.deepEqual(numbers(order), [1, 0, 0, 0])
})

test('tickNumber: Select all numbers the rest from top to bottom, after the ticks before it', () => {
  const all = { 1230: true, 1147: true, 1115: true, 190: true }
  const numbers = (order) => issues.map((i) => tickNumber(order, i.iid))
  assert.deepEqual(numbers(selectionOrder([], all, issues)), [1, 2, 3, 0])
  assert.deepEqual(numbers(selectionOrder([1115], all, issues)), [2, 3, 1, 0])
})

test('tookAny: only an answer that names a taken issue', () => {
  const answered = (text, redacted) => ({ state: 'answered', text, redacted })
  assert.equal(tookAny(answered('Taken into the loose issues queue: #1147. Not taken: #1230 is closed.')), true)
  assert.equal(tookAny(answered('Not taken: #1147 is in milestone "Taken into account".')), false)
  assert.equal(tookAny(answered('', true)), false)
  assert.equal(tookAny({ state: 'pending' }), false)
  assert.equal(tookAny({ state: 'failed', reason: 'Taken into the queue' }), false)
})
