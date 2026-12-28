// Tests of src/inboxHandling.ts: npm test (node --test, no extra dependencies).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { answerCountdown } from '../src/answerWait.ts'
import { handlingKey, handlingRoute, handlingSubject } from '../src/inboxHandling.ts'

const row = (over = {}) => ({ namespace: 'team', project: 'my.shop', title: 'Refunds', what: 'CI is red', since: '2026-11-17T10:00:00Z', ...over })
const base = { namespace: 'team', name: 'my.shop' }

test('handlingSubject: the issue, the milestone, or nothing for the queue itself', () => {
  assert.equal(handlingSubject(row({ issueIID: 12, queue: true })), '#12')
  assert.equal(handlingSubject(row({ milestoneIID: 3 })), 'Milestone')
  assert.equal(handlingSubject(row({ queue: true })), '')
})

test('handlingKey: two questions about one issue are two rows', () => {
  assert.notEqual(handlingKey(row({ issueIID: 12, promptID: 'Q1' })), handlingKey(row({ issueIID: 12, promptID: 'Q2' })))
})

test('handlingRoute: a problem opens where its open Inbox item does', () => {
  assert.deepEqual(handlingRoute(row({ milestoneIID: 3, issueIID: 12 })), { name: 'problem', params: { ...base, iid: '3', problem: 'issue-12' } })
  assert.deepEqual(handlingRoute(row({ milestoneIID: 3 })), { name: 'problem', params: { ...base, iid: '3', problem: 'issue-0' } })
  assert.deepEqual(handlingRoute(row({ queue: true, issueIID: 12 })), { name: 'stream-project', params: base, query: { tab: 'loose' }, hash: '#loose-12' })
})

test('handlingRoute: a question of the milestone or the queue opens at its card', () => {
  const cockpit = { name: 'stream-milestone', params: { ...base, iid: '3' }, query: { tab: 'cockpit' }, hash: '#prompt-Q4' }
  assert.deepEqual(handlingRoute(row({ milestoneIID: 3, issueIID: 12, promptID: 'Q4', task: 'my-shop-spec-m3-12-refunds' })), cockpit)
  assert.deepEqual(handlingRoute(row({ milestoneIID: 3, promptID: 'Q4', task: 'my-shop-spec-m3' })), cockpit)
  assert.equal(handlingRoute(row({ queue: true, issueIID: 12, promptID: 'Q4', task: 'my-shop-loose-issues' })).hash, '#prompt-Q4')
})

test("handlingRoute: an agent's question opens its task page", () => {
  for (const task of ['my-shop-12', 'my-shop-12-loose-issues']) {
    for (const where of [{ milestoneIID: 3 }, { queue: true }]) {
      assert.deepEqual(handlingRoute(row({ ...where, issueIID: 12, promptID: 'Q4', task })), { name: 'task', params: { ...base, task }, hash: '#prompt-Q4' })
    }
  }
  assert.equal(handlingRoute(row({ milestoneIID: 3, issueIID: 1, promptID: 'Q4', task: 'my-shop-12' })).name, 'stream-milestone')
})

test('answerCountdown: how long until the operator answers', () => {
  const now = Date.parse('2026-11-17T10:00:00Z')
  assert.equal(answerCountdown('2026-11-17T11:59:00Z', now), 'The operator answers in 1 h 59 min')
  assert.equal(answerCountdown('2026-11-17T10:00:20Z', now), 'The operator answers in <1 min')
  assert.equal(answerCountdown('2026-11-17T10:00:00Z', now), 'The operator answers now')
  assert.equal(answerCountdown(undefined, now), '')
  assert.equal(answerCountdown('soon', now), '')
})
