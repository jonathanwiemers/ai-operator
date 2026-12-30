// Tests of src/stateRoute.ts: npm test (node --test, no extra dependencies).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { workRoute } from '../src/stateRoute.ts'

const at = { namespace: 'ns', name: 'shop', issue: 5, task: 'shop-5' }

test('workRoute: an issue that needs you leads to where you answer', () => {
  const s = { state: 'needsYou' }
  assert.deepEqual(workRoute({ ...at, milestone: 7 }, s), {
    name: 'stream-milestone',
    params: { namespace: 'ns', name: 'shop', iid: '7' },
    query: { tab: 'cockpit' },
    hash: '#issue-5',
  })
  assert.deepEqual(workRoute(at, s), { name: 'stream-project', params: { namespace: 'ns', name: 'shop' }, query: { tab: 'loose' }, hash: '#loose-5' })
})

test('workRoute: every other line leads to the task page, or nowhere without a task', () => {
  assert.deepEqual(workRoute({ ...at, milestone: 7 }, { state: 'slow' }), { name: 'task', params: { namespace: 'ns', name: 'shop', task: 'shop-5' } })
  assert.equal(workRoute({ ...at, task: undefined }, { state: 'waiting' }), null)
})
