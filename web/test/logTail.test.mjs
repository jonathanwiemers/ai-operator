// Tests of src/logTail.ts: npm test (node --test, no extra dependencies).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { appendLog, lineWindow, maxFollowLines } from '../src/logTail.ts'

test('appendLog appends while under the cap', () => {
  assert.equal(appendLog('a\n', 'b\nc'), 'a\nb\nc')
  assert.equal(appendLog('a\nb', 'c\n'), 'a\nbc\n')
})

test('appendLog keeps the last max lines', () => {
  assert.equal(appendLog('a\nb\n', 'c\nd\n', 3), 'b\nc\nd\n')
  assert.equal(appendLog('a\nb\n', 'c\nd', 3), 'b\nc\nd')
  assert.equal(appendLog('a\nb\nc\n', '', 3), 'a\nb\nc\n')
})

test('appendLog caps at 2000 lines by default', () => {
  const text = 'x\n'.repeat(maxFollowLines)
  assert.equal(appendLog(text, 'y\n'), 'x\n'.repeat(maxFollowLines - 1) + 'y\n')
})

test('lineWindow shows everything of a short log', () => {
  assert.deepEqual(lineWindow(0, 200), { from: 0, earlier: 0 })
  assert.deepEqual(lineWindow(50, 200), { from: 0, earlier: 0 })
  assert.deepEqual(lineWindow(200, 200), { from: 0, earlier: 0 })
})

test('lineWindow hides the lines above the last 200', () => {
  assert.deepEqual(lineWindow(201, 200), { from: 1, earlier: 1 })
  assert.deepEqual(lineWindow(1000, 200), { from: 800, earlier: 800 })
})

test('lineWindow steps and caps the shown count at the total', () => {
  assert.deepEqual(lineWindow(1000, 400), { from: 600, earlier: 600 })
  assert.deepEqual(lineWindow(450, 600), { from: 0, earlier: 0 })
  assert.deepEqual(lineWindow(1000, 50), { from: 800, earlier: 800 })
  assert.deepEqual(lineWindow(30, 5, 10), { from: 20, earlier: 20 })
})
