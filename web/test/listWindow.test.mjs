import assert from 'node:assert/strict'
import { test } from 'node:test'
import { addedOnTop, PAGE_SIZE, windowed } from '../src/listWindow.ts'

const list = (n) => Array.from({ length: n }, (_, i) => `e${i}`)

test('windowed shows the first entries and counts the rest', () => {
  assert.equal(PAGE_SIZE, 20)
  const w = windowed(list(25), PAGE_SIZE)
  assert.equal(w.items.length, 20)
  assert.equal(w.items[0], 'e0')
  assert.equal(w.hidden, 5)
  assert.deepEqual(windowed(list(25), 40), { items: list(25), hidden: 0 })
  assert.deepEqual(windowed([], 20), { items: [], hidden: 0 })
  assert.deepEqual(windowed(list(3), -1), { items: [], hidden: 3 })
})

test('addedOnTop counts the new keys above the ones the reader had', () => {
  assert.equal(addedOnTop(['b', 'c'], ['a', 'b', 'c']), 1)
  assert.equal(addedOnTop(['b', 'c'], ['b', 'c', 'd']), 0, 'older ones at the bottom are not new')
  // A pair that got an answer has a new key and moved to the top.
  assert.equal(addedOnTop(['b', 'c+1'], ['c+2', 'b']), 1)
  assert.equal(addedOnTop([], ['a']), 0)
  // A local message the server recorded comes back under its id: not new.
  const local = (k) => k.startsWith('local:')
  assert.equal(addedOnTop(['local:x', 'b'], ['chat:9', 'b'], local), 0)
  assert.equal(addedOnTop(['local:x', 'b'], ['chat:10', 'chat:9', 'b'], local), 1)
  assert.equal(addedOnTop(['c+1', 'b'], ['c+2', 'b'], local), 1, 'a top pair with a new answer is new')
  assert.equal(addedOnTop(['b', 'c'], ['x', 'y']), 0, 'a list that changed completely')
})
