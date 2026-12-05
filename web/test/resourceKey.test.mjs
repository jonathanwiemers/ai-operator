// Tests of src/resourceKey.ts: npm test.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { sameKey } from '../src/resourceKey.ts'

test('sameKey: equal strings, numbers and booleans are the same key', () => {
  assert.equal(sameKey('inbox', 'inbox'), true)
  assert.equal(sameKey(5, 5), true)
  assert.equal(sameKey(true, true), true)
  assert.equal(sameKey('inbox', 'overview'), false)
  assert.equal(sameKey(5, 6), false)
  assert.equal(sameKey(true, false), false)
})

test('sameKey: arrays compare entry by entry', () => {
  assert.equal(sameKey(['done', 'g/p', 6], ['done', 'g/p', 6]), true)
  assert.equal(sameKey(['done', 'g/p', 6], ['done', 'g/q', 6]), false)
  assert.equal(sameKey(['done', 'g/p', 6], ['done', 'g/p']), false)
  assert.equal(sameKey([], []), true)
})

test('sameKey: null equals only null', () => {
  assert.equal(sameKey(null, null), true)
  for (const k of ['', 0, [], false]) {
    assert.equal(sameKey(null, k), false)
    assert.equal(sameKey(k, null), false)
  }
})

test('sameKey: undefined entries equal undefined entries', () => {
  assert.equal(sameKey(['a', undefined], ['a', undefined]), true)
  assert.equal(sameKey(['a', undefined], ['a', null]), false)
})

test('sameKey: no coercion between types', () => {
  assert.equal(sameKey('1', 1), false)
  assert.equal(sameKey(['a'], 'a'), false)
  assert.equal(sameKey('a', ['a']), false)
})
