import assert from 'node:assert/strict'
import { test } from 'node:test'
import { actorLook, commentLine, holdsEvent, stepActorLabel, stepBadges, stepSummary, stepVersion } from '../src/cockpitStep.ts'
import { ciTone } from '../src/format.ts'
import { releaseEventBadge } from '../src/releaseEvents.ts'
import { cockpitFeed, streamActor } from '../src/stream.ts'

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
    ['You', 'Pilot', 'Operator', 'Agent', 'CI', 'Person'],
  )
  for (const a of Object.values(actorLook)) assert.match(a.icon, /^i-lucide-/)
})

test('stepSummary is one line: the message, the group, the event', () => {
  const msg = ev('chat.user', 1, { issueIID: undefined, data: { body: 'why is #919 held?\nand more' } })
  const answer = ev('chat.agent', 2, { issueIID: undefined, data: { body: 'CI is red.', replyTo: msg.id } })
  const steps = cockpitFeed(stream(msg, answer, ev('ci', 3), ev('push', 4), ev('pilot.acted', 5, { summary: 'fix round 4: pushed 02837098' })))
  assert.deepEqual(steps.map(stepSummary), ['fix round 4: pushed 02837098', '#919 · 1 push, 1 CI round', 'why is #919 held?'])
})

const step = (e) => ({ key: `e${e.id}`, at: e.at, actor: 'ci', namespace: 'ns', project: 'p', type: 'event', event: e })
const badgeOf = (kind, data = {}, ctx) => {
  const b = stepBadges(step(ev(kind, 1, { data })), ctx)
  assert.equal(b.length, 1)
  return b[0]
}
const b = (label, tone) => ({ label, tone })

test('stepBadges: every kind has its badge in the words and tone of its card', () => {
  const rows = [
    ['run.started', {}, b('running', 'progress')],
    ['run.finished', { result: 'Failed' }, b('Failed', 'danger')],
    ['run.finished', {}, b('done', 'neutral')],
    ['push', {}, b('pushed', 'info')],
    ['checkpoint', { reason: 'budget' }, b('budget', 'warning')],
    ['checkpoint', {}, b('checkpoint', 'warning')],
    ['ci', { state: 'Failed' }, b('Failed', 'danger')],
    ['ci', { state: 'weird' }, b('weird', ciTone('weird'))],
    ['ci', {}, b('CI', ciTone(undefined))],
    ['ci.started', {}, b('CI running', 'progress')],
    ['review', { blocking: 2, reviewErrors: 1 }, b('2 findings', 'danger')],
    ['review', { blocking: 1 }, b('1 finding', 'danger')],
    ['review', { reviewErrors: 1 }, b('review errors', 'warning')],
    ['review', {}, b('review clean', 'success')],
    ['merged', {}, b('merged', 'success')],
    ['closed', {}, b('closed', 'muted')],
    ['item.skipped', {}, b('skipped', 'muted')],
    ['autopilot', { phase: 'building' }, b('building', 'progress')],
    ['autopilot', {}, b('autopilot', 'progress')],
    ['autopilot.paused', {}, b('paused', 'warning')],
    ['autopilot.resumed', {}, b('resumed', 'success')],
    ['milestone.started', {}, b('started', 'progress')],
    ['hold.set', {}, b('held', 'warning')],
    ['hold.cleared', {}, b('lifted', 'success')],
    ['problem.opened', {}, b('problem', 'danger')],
    ['problem.resolved', {}, b('resolved', 'success')],
    ['needs', {}, b('needs you', 'warning')],
    ['prompt.posted', { promptID: 'q1' }, b('question', 'info')],
    ['prompt.answered', {}, b('answered', 'success')],
    ['prompt.closed', {}, b('closed', 'muted')],
    ['release.decided', {}, b('decided', 'neutral')],
    ['release.started', {}, b('started', 'progress')],
    ['release.started', { attempt: 1 }, b('started', 'progress')],
    ['release.started', { attempt: 2 }, b('started · attempt 2', 'progress')],
    ['release.ended', {}, b('ended', 'neutral')],
    ['pilot.acted', {}, b('acted', 'info')],
    ['pilot.writeFailed', {}, b('write failed', 'danger')],
    ['decision.recorded', {}, b('decision', 'neutral')],
    ['proposal', {}, b('proposal', 'neutral')],
    ['retrospective', {}, b('retrospective', 'neutral')],
    ['note', {}, b('comment', 'neutral')],
    ['chat.agent', {}, b('message', 'neutral')],
    ['chat.user', {}, b('message', 'neutral')],
  ]
  for (const [kind, data, want] of rows) assert.deepEqual(badgeOf(kind, data), want, `${kind} ${JSON.stringify(data)}`)
  const ended = badgeOf('release.ended', { state: 'Released' })
  assert.deepEqual(ended, releaseEventBadge(ev('release.ended', 1, { data: { state: 'Released' } })))
  assert.ok(ended.label && ended.label !== 'ended')
})

test('stepBadges: a loaded prompt shows its short status and tone', () => {
  const open = { id: 'q1', state: 'open' }
  assert.deepEqual(badgeOf('prompt.posted', { promptID: 'q1' }, { prompts: [open] }), b('open', 'warning'))
  const answered = { id: 'q1', state: 'answered', closedReason: 'answered' }
  assert.deepEqual(badgeOf('prompt.posted', { promptID: 'q1' }, { prompts: [answered] }), b('answered', 'success'))
  assert.deepEqual(badgeOf('prompt.posted', { promptID: 'q2' }, { prompts: [open] }), b('question', 'info'))
})

test('stepBadges: no kind goes without a badge', () => {
  for (const kind of Object.keys(streamActor)) {
    const got = stepBadges(step(ev(kind, 1)))
    assert.equal(got.length, 1, kind)
    assert.ok(got[0].label, kind)
  }
  assert.deepEqual(stepBadges(cockpitFeed([ev('note', 1, { data: { body: 'hi' } })])[0]), [b('comment', 'neutral')])
})

test('stepBadges: a group shows its run, CI and review, else its newest event', () => {
  const g = (...events) => {
    const steps = cockpitFeed(stream(...events))
    assert.equal(steps.length, 1)
    assert.equal(steps[0].type, 'group')
    return stepBadges(steps[0])
  }
  assert.deepEqual(
    g(
      ev('review', 1, { data: { blocking: 2 } }),
      ev('run.started', 2),
      ev('run.finished', 3, { data: { result: 'Failed' } }),
      ev('ci', 4, { data: { state: 'Failed' } }),
      ev('push', 5),
      ev('ci.started', 6),
    ),
    [b('Failed', 'danger'), b('CI running', 'progress'), b('2 findings', 'danger')],
  )
  assert.deepEqual(g(ev('ci', 1, { data: { state: 'Failed' } }), ev('review', 2, { data: {} })), [b('Failed', 'danger'), b('review clean', 'success')])
  assert.deepEqual(g(ev('push', 1), ev('push', 2)), [b('pushed', 'info')])
  assert.deepEqual(g(ev('checkpoint', 1, { data: { reason: 'budget' } })), [b('budget', 'warning')])
})

test('stepBadges: an owner message shows the state behind its state line', () => {
  const msg = (data, answers = []) =>
    stepBadges({ ...step(ev('chat.user', 1, { data: { body: 'hi', ...data } })), type: 'message', message: ev('chat.user', 1, { data: { body: 'hi', ...data } }), answers })
  assert.deepEqual(msg({}), [b('Sent', 'neutral')])
  assert.deepEqual(msg({ state: 'queued' }), [b('Sent', 'neutral')])
  assert.deepEqual(msg({ state: 'delivered' }), [b('Picked up', 'progress')])
  assert.deepEqual(msg({ state: 'delivered' }, [ev('chat.agent', 2)]), [b('Answered', 'success')])
  assert.deepEqual(msg({ state: 'answered' }), [b('Answered', 'success')])
  assert.deepEqual(msg({ state: 'deferred' }), [b('Deferred', 'muted')])
  assert.deepEqual(msg({ state: 'failed' }), [b('Failed', 'danger')])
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

const note = (m, data, extra = {}) => ev('note', m, { actor: 'operator-ai', ...extra, data: { noteable: 'issue', bot: true, ...data } })

test('stepSummary of a note thread is its newest comment as plain text, and how many', () => {
  const steps = cockpitFeed(
    stream(
      note(1, { body: '📦 Released 2026.12.12' }),
      note(2, { body: '✅ Autopilot is done: 10 of 10 issues merged' }),
      note(3, { body: '## 🧭 **Retrospective**\n\nWhat went well' }),
    ),
  )
  assert.equal(stepSummary(steps[0]), '🧭 Retrospective · 3 comments')
  assert.equal(stepSummary(cockpitFeed(stream(note(1, { body: '\n\n> fine' })))[0]), 'fine')
  // a note without a body falls back to its summary's first line
  const bare = cockpitFeed(stream(note(1, {}, { summary: 'kim commented on #920\nmore' })))[0]
  assert.equal(stepSummary(bare), 'kim commented on #920')
})

test('commentLine strips markdown to plain text and cuts at 120 characters', () => {
  assert.equal(commentLine('## 🧭 **Retrospective**\n…'), '🧭 Retrospective')
  assert.equal(commentLine('\n  \n- see [the MR](https://x/1) and `make ui`'), 'see the MR and make ui')
  assert.equal(commentLine('1. first __step__'), 'first step')
  assert.equal(commentLine('> * quoted item'), 'quoted item')
  assert.equal(commentLine('+ plus'), 'plus')
  assert.equal(commentLine('#919 is red'), '#919 is red')
  assert.equal(commentLine('<img src=x onerror=alert(1)>'), '<img src=x onerror=alert(1)>')
  assert.equal(commentLine(''), '')
  const cut = commentLine('a'.repeat(300))
  assert.equal(cut.length, 120)
  assert.ok(cut.endsWith('…'))
  assert.equal(commentLine('b'.repeat(120)), 'b'.repeat(120))
})

test('stepActorLabel gives a person their @name, else the actor label', () => {
  const [s] = cockpitFeed(stream(note(1, { bot: false }, { actor: 'kim' })), { me: 'jo' })
  assert.equal(stepActorLabel(s), '@kim')
  assert.equal(actorLook[s.actor].icon, 'i-lucide-user-round')
  assert.equal(stepActorLabel(cockpitFeed(stream(note(1, {})))[0]), 'Pilot')
  assert.equal(stepActorLabel(cockpitFeed(stream(note(1, { bot: false }, { actor: 'jo' })), { me: 'jo' })[0]), 'You')
})

test('a story step grows a new version with each part and holds its parts ids', () => {
  const run = ev('run.started', 1)
  const ci = ev('ci', 2, { data: { state: 'success' } })
  const s1 = cockpitFeed([run], { stories: true })[0]
  const s2 = cockpitFeed([ci, run], { stories: true })[0]
  assert.equal(s2.type, 'story')
  assert.equal(s1.key, s2.key)
  assert.notEqual(stepVersion(s1), stepVersion(s2))
  assert.ok(holdsEvent(s2, ci.id))
  assert.ok(holdsEvent(s2, run.id))
  assert.ok(!holdsEvent(s1, ci.id))
  // the placeholders read like a group's
  assert.equal(stepSummary(s2), '#919 · 1 run, 1 CI round')
  assert.deepEqual(
    stepBadges(s2).map((b) => b.label),
    ['running', 'success'],
  )
})
