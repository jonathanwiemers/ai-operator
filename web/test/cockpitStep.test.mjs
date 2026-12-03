import assert from 'node:assert/strict'
import { test } from 'node:test'
import { actorLook, holdsEvent, stepBadge, stepSummary, stepVersion } from '../src/cockpitStep.ts'
import { cockpitFeed } from '../src/stream.ts'

let id = 0
const ev = (kind, m, extra = {}) => ({
  id: ++id,
  at: `2026-11-24T10:${String(m).padStart(2, '0')}:00Z`,
  namespace: 'ns',
  project: 'p',
  milestoneIID: 5,
  issueIID: 919,
  kind,
  summary: kind,
  data: {},
  ...extra,
})
const stream = (...events) => [...events].sort((a, b) => Date.parse(b.at) - Date.parse(a.at) || b.id - a.id)

test('actorLook names and marks every actor', () => {
  assert.deepEqual(
    Object.values(actorLook).map((a) => a.label),
    ['You', 'Pilot', 'Operator', 'Agent', 'CI'],
  )
  for (const a of Object.values(actorLook)) assert.match(a.icon, /^i-lucide-/)
})

test('stepSummary is one line: the message, the group, the event', () => {
  const msg = ev('chat.user', 1, { issueIID: undefined, data: { body: 'why is #919 held?\nand more' } })
  const answer = ev('chat.agent', 2, { issueIID: undefined, data: { body: 'CI is red.', replyTo: msg.id } })
  const steps = cockpitFeed(stream(msg, answer, ev('ci', 3), ev('push', 4), ev('pilot.acted', 5, { summary: 'fix round 4: pushed 02837098' })))
  assert.deepEqual(steps.map(stepSummary), ['fix round 4: pushed 02837098', '#919 · 1 push, 1 CI round', 'why is #919 held?'])
})

test('stepBadge: CI result, review findings, run outcome; a group takes its newest', () => {
  const one = (e) => stepBadge(cockpitFeed([e])[0])
  assert.deepEqual(one(ev('ci', 1, { data: { state: 'Failed' } })), { label: 'Failed', tone: 'danger' })
  assert.deepEqual(one(ev('review', 1, { data: { blocking: 2 } })), { label: '2 findings', tone: 'danger' })
  assert.deepEqual(one(ev('review', 1, { data: {} })), { label: 'review clean', tone: 'success' })
  assert.deepEqual(one(ev('run.finished', 1, { data: { result: 'Succeeded' } })), { label: 'Succeeded', tone: 'success' })
  assert.equal(one(ev('push', 1)), undefined)
  assert.equal(stepBadge(cockpitFeed([ev('merged', 1)])[0]), undefined)
  const g = cockpitFeed(stream(ev('ci', 1, { data: { state: 'Failed' } }), ev('review', 2, { data: { blocking: 1 } }), ev('push', 3)))
  assert.equal(g.length, 1)
  assert.deepEqual(stepBadge(g[0]), { label: '1 finding', tone: 'danger' })
})

test('stepVersion changes when a step grows', () => {
  const msg = ev('chat.user', 1, { data: { body: 'hi' } })
  const [bare] = cockpitFeed([msg])
  const [answered] = cockpitFeed(stream(msg, ev('chat.agent', 2, { data: { replyTo: msg.id } })))
  assert.equal(stepVersion(bare), bare.key)
  assert.notEqual(stepVersion(answered), stepVersion(bare))
  const a = ev('ci', 3)
  const [g1] = cockpitFeed([a])
  const [g2] = cockpitFeed(stream(a, ev('push', 4)))
  assert.equal(g1.key, g2.key)
  assert.notEqual(stepVersion(g1), stepVersion(g2))
})

test('holdsEvent finds history events in events and groups, never in chat', () => {
  const ci = ev('ci', 1)
  const merged = ev('merged', 2)
  const msg = ev('chat.user', 3)
  const steps = cockpitFeed(stream(ci, merged, msg))
  const holder = (x) => steps.find((s) => holdsEvent(s, x))?.type
  assert.equal(holder(ci.id), 'group')
  assert.equal(holder(merged.id), 'event')
  assert.equal(holder(msg.id), undefined)
})

test('stepSummary of a reply still being written is its body', () => {
  const [s] = cockpitFeed([ev('chat.agent', 1, { summary: 'message', data: { body: 'Two issues' } })])
  assert.equal(s.type, 'event')
  assert.equal(stepSummary(s), 'Two issues')
})
