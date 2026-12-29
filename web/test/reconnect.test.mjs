// Tests of src/reconnect.ts: npm test (node --test, no extra dependencies).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { changes, isRenewalEnd, joinBurst, openingEvent, quickReconnectEveryMs, reconnectAction } from '../src/reconnect.ts'

const now = Date.parse('2026-11-12T10:00:00Z')

test('reconnectAction: the first error after an open reconnects at once', () => {
  assert.equal(reconnectAction(true, false, -Infinity, now), 'now')
  assert.equal(reconnectAction(true, false, now - quickReconnectEveryMs, now), 'now')
})

test('reconnectAction: repeated errors use the browser retry or the backoff', () => {
  assert.equal(reconnectAction(false, false, -Infinity, now), 'browser')
  assert.equal(reconnectAction(false, true, -Infinity, now), 'backoff')
})

test('reconnectAction: a stream that ends again soon after a quick reconnect waits', () => {
  assert.equal(reconnectAction(true, false, now - 1000, now), 'browser')
  assert.equal(reconnectAction(true, true, now - quickReconnectEveryMs + 1, now), 'backoff')
})

test('joinBurst: the first opening reloads the views, not the rail', () => {
  assert.deepEqual(joinBurst([openingEvent(false)]), { kinds: null, rail: false })
})

test('joinBurst: a reconnect reloads both, also when the first opening had an error before it', () => {
  assert.deepEqual(joinBurst([openingEvent(true)]), { kinds: null, rail: true })
  assert.deepEqual(joinBurst([openingEvent(false), openingEvent(true)]), { kinds: null, rail: true })
})

test('joinBurst: a change event joined with the first opening reloads the rail', () => {
  assert.deepEqual(joinBurst([openingEvent(false), 'project']), { kinds: null, rail: true })
  assert.deepEqual(joinBurst(['plan', openingEvent(false)]), { kinds: null, rail: true })
})

test('joinBurst: change events alone reload by kind', () => {
  assert.deepEqual(joinBurst(['task', 'task', 'project']), { kinds: ['task', 'project'], rail: true })
  assert.deepEqual(joinBurst(['lesson']), { kinds: ['lesson'], rail: false })
})

test('changes: what a running agent does is no change of the lists', () => {
  assert.deepEqual(changes(['activity', 'activity']), [])
  assert.deepEqual(changes(['activity', 'task', openingEvent(true)]), ['task', null])
  assert.deepEqual(changes([openingEvent(false)]), [openingEvent(false)])
})

test('isRenewalEnd: only a session expiry reopens', () => {
  assert.equal(isRenewalEnd('session expired'), true)
  for (const reason of ['pod stopped', 'no pod', '', undefined]) assert.equal(isRenewalEnd(reason), false)
})
