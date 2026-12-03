import assert from 'node:assert/strict'
import { test } from 'node:test'
import { cockpitFeed, streamActor } from '../src/stream.ts'

let id = 0
// ev builds an event at minute m of a day; the defaults are #919 in %5 of ns/p.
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
// newest first, as GET /stream returns it
const stream = (...events) => [...events].sort((a, b) => Date.parse(b.at) - Date.parse(a.at) || b.id - a.id)
const shape = (steps) =>
  steps.map((s) =>
    s.type === 'group'
      ? `group:${s.events.length}`
      : s.type === 'notes'
        ? `notes:${s.notes.length}`
        : s.type === 'message'
          ? `message:${s.answers.length}`
          : s.event.kind,
  )
const noIssue = { issueIID: undefined }

test('cockpitFeed lists steps newest first; ties keep the stream order', () => {
  const a = ev('merged', 3, { issueIID: 920 })
  const b = ev('pilot.acted', 3)
  const c = ev('hold.set', 1)
  const d = ev('closed', 5, { issueIID: 921 })
  const events = [d, b, a, c] // b before a at the same minute
  const steps = cockpitFeed(events)
  assert.deepEqual(
    steps.map((s) => s.event),
    [d, b, a, c],
  )
  assert.equal(steps[0].at, d.at)
  assert.equal(steps[0].actor, 'ci')
  assert.equal(steps[1].actor, 'pilot')
  assert.equal(steps[3].actor, 'operator')
  assert.equal(steps[0].issueIID, 921)
  assert.equal(steps[0].milestoneIID, 5)
  assert.equal(steps[0].key, `event:${d.id}`)
})

test('cockpitFeed pairs a message with its answers; a late answer lifts it to the top', () => {
  const msg = ev('chat.user', 1, { ...noIssue, data: { body: 'why?' } })
  const a1 = ev('chat.agent', 2, { ...noIssue, data: { replyTo: msg.id } })
  const other = ev('merged', 4)
  const a2 = ev('chat.agent', 6, { ...noIssue, data: { replyTo: msg.id } })
  const steps = cockpitFeed(stream(msg, a1, other, a2))
  assert.deepEqual(shape(steps), ['message:2', 'merged'])
  const m = steps[0]
  assert.equal(m.message, msg)
  assert.deepEqual(m.answers, [a1, a2])
  assert.equal(m.at, a2.at)
  assert.equal(m.actor, 'you')
  assert.equal(m.issueIID, undefined)

  // Without the late answer the message sits below the merge.
  assert.deepEqual(shape(cockpitFeed(stream(msg, a1, other))), ['merged', 'message:1'])
})

test('cockpitFeed makes an answer without its loaded message a pilot event step', () => {
  const orphan = ev('chat.agent', 3, { ...noIssue, data: { replyTo: 99999 } })
  const plain = ev('chat.agent', 2, noIssue)
  const steps = cockpitFeed(stream(orphan, plain))
  assert.deepEqual(shape(steps), ['chat.agent', 'chat.agent'])
  assert.equal(steps[0].event, orphan)
  assert.equal(steps[0].actor, 'pilot')
})

test('cockpitFeed folds runtime events of one issue across other issues', () => {
  const list = [
    ev('ci', 1),
    ev('push', 2),
    ev('merged', 3, { issueIID: 920 }),
    ev('ci', 4),
    ev('run.started', 5, { issueIID: 920 }),
    ev('ci', 6),
    ev('push', 7),
    ev('pilot.acted', 8, { issueIID: 920 }),
    ev('ci', 9),
  ]
  const steps = cockpitFeed(stream(...list))
  assert.deepEqual(shape(steps), ['group:6', 'pilot.acted', 'group:1', 'merged'])
  const g = steps[0]
  assert.equal(g.summary, '#919 · 2 pushes, 4 CI rounds')
  assert.equal(g.actor, 'ci')
  assert.equal(g.at, list[8].at)
  assert.equal(g.issueIID, 919)
  assert.deepEqual(
    g.events,
    [0, 1, 3, 5, 6, 8].map((i) => list[i]),
  )
  assert.equal(steps[2].actor, 'agent')
  assert.equal(steps[2].summary, '#920 · 1 run')
})

test('cockpitFeed breaks a group on a shown event of the same issue', () => {
  const steps = cockpitFeed(stream(ev('ci', 1), ev('push', 2), ev('hold.set', 3), ev('push', 4), ev('checkpoint', 5)))
  assert.deepEqual(shape(steps), ['group:2', 'hold.set', 'group:2'])
  assert.equal(steps[0].actor, 'agent')
  assert.equal(steps[0].summary, '#919 · 1 push, 1 checkpoint')
  assert.equal(steps[2].actor, 'ci')
  assert.notEqual(steps[0].key, steps[2].key)
})

test('cockpitFeed shows note threads as notes steps that break a group', () => {
  const n1 = ev('note', 2, { data: { noteable: 'issue' } })
  const n2 = ev('note', 4, { data: { noteable: 'issue' } })
  const steps = cockpitFeed(stream(ev('push', 1), n1, ev('push', 3), n2, ev('ci', 5)))
  assert.deepEqual(shape(steps), ['group:1', 'notes:2', 'group:2'])
  assert.equal(steps[1].actor, 'person')
  assert.equal(steps[1].at, n2.at)
  assert.deepEqual(steps[1].notes, [n1, n2])
})

test('cockpitFeed with scope all folds all but allScopeShown kinds per project', () => {
  const q = { project: 'q' }
  const msg = ev('chat.user', 7, noIssue)
  const steps = cockpitFeed(
    stream(
      ev('ci', 1),
      ev('pilot.acted', 2, { issueIID: 920 }),
      ev('push', 3, q),
      ev('note', 4, { data: { noteable: 'issue' } }),
      ev('merged', 5),
      ev('ci', 6),
      msg,
    ),
    { scope: 'all' },
  )
  assert.deepEqual(shape(steps), ['message:0', 'group:1', 'merged', 'group:3', 'group:1'])
  assert.equal(steps[1].summary, 'p · 1 CI round')
  assert.equal(steps[1].issueIID, undefined)
  assert.equal(steps[1].milestoneIID, undefined)
  assert.equal(steps[3].project, 'p')
  assert.deepEqual(
    steps[3].events.map((e) => e.kind),
    ['ci', 'pilot.acted', 'note'],
  )
  assert.equal(steps[4].summary, 'q · 1 push')
})

test('cockpitFeed keeps only the steps of the filtered issue', () => {
  const msg = ev('chat.user', 1, noIssue)
  const steps = cockpitFeed(stream(msg, ev('ci', 2), ev('merged', 3, { issueIID: 920 }), ev('hold.set', 4), ev('push', 5, { issueIID: 920 })), {
    issue: 919,
  })
  assert.deepEqual(shape(steps), ['hold.set', 'group:1'])
  assert.ok(steps.every((s) => s.issueIID === 919))
})

test('cockpitFeed drops mirrored prompts', () => {
  const mirror = ev('note', 2, { data: { body: '<!-- ai-operator:prompt=Q1 -->\nQuestion' } })
  const steps = cockpitFeed(stream(ev('merged', 1), mirror))
  assert.deepEqual(shape(steps), ['merged'])
})

test('streamActor names an actor for every kind', () => {
  const actors = new Set(['you', 'pilot', 'operator', 'agent', 'ci'])
  for (const [kind, actor] of Object.entries(streamActor)) assert.ok(actors.has(actor), kind)
  assert.equal(streamActor['item.skipped'], 'operator')
  assert.equal(streamActor.review, 'ci')
})

test('cockpitFeed names a thread by its newest note: pilot for the bot, you for me, else the person', () => {
  const note = (m, actor, data = {}) => ev('note', m, { actor, data: { noteable: 'issue', ...data } })
  const one = (n, opts = { me: 'jo' }) => cockpitFeed(stream(n), opts)[0]
  assert.equal(one(note(1, 'operator-ai', { bot: true })).actor, 'pilot')
  assert.equal(one(note(1, 'operator-ai', { bot: true })).author, undefined)
  assert.equal(one(note(1, 'jo')).actor, 'you')
  const other = one(note(1, 'kim'))
  assert.equal(other.actor, 'person')
  assert.equal(other.author, 'kim')
  // without me, a human note is a person's
  assert.deepEqual([one(note(1, 'jo'), {}).actor, one(note(1, 'jo'), {}).author], ['person', 'jo'])
  // a mixed thread takes its newest note's author
  const mixed = cockpitFeed(stream(note(2, 'operator-ai', { bot: true }), note(3, 'jo'), note(1, 'kim')), { me: 'jo' })
  assert.deepEqual(shape(mixed), ['notes:3'])
  assert.equal(mixed[0].actor, 'you')
  const botLast = cockpitFeed(stream(note(1, 'jo'), note(2, 'operator-ai', { bot: true })), { me: 'jo' })
  assert.equal(botLast[0].actor, 'pilot')
})

test('cockpitFeed with scope all still folds notes, whoever wrote them', () => {
  const steps = cockpitFeed(stream(ev('note', 1, { actor: 'operator-ai', data: { noteable: 'issue', bot: true } })), { scope: 'all', me: 'jo' })
  assert.deepEqual(shape(steps), ['group:1'])
})
