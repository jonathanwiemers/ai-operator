// Tests of src/reconnect.ts: npm test (node --test, no extra dependencies).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { activityReloadMs, changes, isRenewalEnd, joinBurst, openingEvent, quickReconnectEveryMs, reconnectAction, throttled } from '../src/reconnect.ts'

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

test('throttled: at most one run in 30 seconds, and a trailing one', (t) => {
  t.mock.timers.enable({ apis: ['setTimeout', 'Date'], now: 1_000_000 })
  let runs = 0
  const lists = throttled(activityReloadMs, () => runs++)
  lists.hit()
  assert.equal(runs, 1, 'the first at once')
  for (let i = 0; i < 29; i++) {
    t.mock.timers.tick(1000)
    lists.hit()
  }
  assert.equal(runs, 1, 'a hit every second')
  t.mock.timers.tick(1000)
  assert.equal(runs, 2, 'the trailing run at 30 seconds')
  t.mock.timers.tick(120_000)
  assert.equal(runs, 2, 'nothing without a hit')
  lists.ran()
  lists.hit()
  assert.equal(runs, 2, 'just reloaded for another reason')
  t.mock.timers.tick(10_000)
  lists.ran()
  t.mock.timers.tick(60_000)
  assert.equal(runs, 2, 'that reload has the change of the pending one')
})

test('isRenewalEnd: only a session expiry reopens', () => {
  assert.equal(isRenewalEnd('session expired'), true)
  for (const reason of ['pod stopped', 'no pod', '', undefined]) assert.equal(isRenewalEnd(reason), false)
})
