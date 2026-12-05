import assert from 'node:assert/strict'
import { test } from 'node:test'
import { cockpitFeed, roundKind, streamActor } from '../src/stream.ts'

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

// fx builds an event with a fixed id, so the snapshots below stay stable.
const fx = (fid, kind, m, extra = {}) => ({ ...ev(kind, m, extra), id: fid })
// A milestone's stream: tracking issue #900 (autopilot), #918 and #919 with
// runs, holds and a merge, runtime events without an issue, a message with
// its answer, a comment thread, a question and a problem; and project q.
const fixture = stream(
  fx(1, 'autopilot', 1, { issueIID: 900, data: { phase: 'Running' } }),
  fx(2, 'hold.set', 2),
  fx(3, 'run.started', 3),
  fx(4, 'push', 4),
  fx(5, 'run.started', 5, { issueIID: 918 }),
  fx(6, 'ci.started', 6),
  fx(7, 'ci', 7, { data: { state: 'failed', round: 1 } }),
  fx(8, 'run.finished', 8, { data: { result: 'Succeeded', runCount: 1 } }),
  fx(9, 'hold.set', 9),
  fx(10, 'pilot.acted', 10),
  fx(11, 'chat.user', 11, { ...noIssue, data: { body: 'why?' } }),
  fx(12, 'push', 12, { issueIID: 918 }),
  fx(13, 'chat.agent', 13, { ...noIssue, data: { replyTo: 11 } }),
  fx(14, 'hold.cleared', 14),
  fx(15, 'run.started', 15),
  fx(16, 'note', 16, { actor: 'kim', data: { noteable: 'issue' } }),
  fx(17, 'push', 17),
  fx(18, 'ci', 18, { data: { state: 'success', round: 2 } }),
  fx(19, 'review', 19, { data: { blocking: 0 } }),
  fx(20, 'run.finished', 20, { data: { result: 'Succeeded', runCount: 2 } }),
  fx(21, 'checkpoint', 21, noIssue),
  fx(22, 'ci', 22, noIssue),
  fx(23, 'prompt.posted', 23, { issueIID: 918, data: { promptID: 'Q1' } }),
  fx(24, 'merged', 24),
  fx(25, 'problem.opened', 25, { issueIID: 918 }),
  fx(26, 'note', 26, { issueIID: 900, actor: 'operator-ai', data: { noteable: 'issue', bot: true } }),
  fx(27, 'push', 27, { project: 'q', milestoneIID: 1, issueIID: 3 }),
  fx(28, 'autopilot', 28, { issueIID: 900, data: { phase: 'Done' } }),
  fx(29, 'run.finished', 29, { issueIID: 900, data: { runCount: 1 } }),
)
// snap is the part of a step a snapshot compares: no event objects.
const snap = (steps) =>
  steps.map(({ events, notes, message, answers, event, parts, ...s }) => ({
    ...s,
    ids: (events ?? notes ?? parts ?? (message ? [message, ...answers] : [event])).map((e) => e.id),
  }))

// Today's steps of the fixture, before rounds (stories off).
const todayAll = [
  { type: 'group', key: 'group:ns/p/event:29', at: '2026-11-24T10:29:00Z', actor: 'agent', namespace: 'ns', project: 'p', summary: 'p · 1 run', ids: [29] },
  { type: 'event', key: 'event:28', at: '2026-11-24T10:28:00Z', actor: 'operator', namespace: 'ns', project: 'p', milestoneIID: 5, issueIID: 900, ids: [28] },
  { type: 'group', key: 'group:ns/q/event:27', at: '2026-11-24T10:27:00Z', actor: 'agent', namespace: 'ns', project: 'q', summary: 'q · 1 push', ids: [27] },
  { type: 'group', key: 'group:ns/p/event:25', at: '2026-11-24T10:26:00Z', actor: 'agent', namespace: 'ns', project: 'p', summary: 'p · 2 events', ids: [25, 26] },
  { type: 'event', key: 'event:24', at: '2026-11-24T10:24:00Z', actor: 'ci', namespace: 'ns', project: 'p', milestoneIID: 5, issueIID: 919, ids: [24] },
  { type: 'group', key: 'group:ns/p/event:14', at: '2026-11-24T10:23:00Z', actor: 'ci', namespace: 'ns', project: 'p', summary: 'p · 1 run, 1 push, 2 CI rounds, review clean, 1 checkpoint', ids: [14, 15,16,17,18,19,20,21,22,23] },
  { type: 'message', key: 'chat:11', at: '2026-11-24T10:13:00Z', actor: 'you', namespace: 'ns', project: 'p', milestoneIID: 5, ids: [11, 13] },
  { type: 'group', key: 'group:ns/p/event:12', at: '2026-11-24T10:12:00Z', actor: 'agent', namespace: 'ns', project: 'p', summary: 'p · 1 push', ids: [12] },
  { type: 'group', key: 'group:ns/p/event:2', at: '2026-11-24T10:10:00Z', actor: 'ci', namespace: 'ns', project: 'p', summary: 'p · 2 runs, 1 push, 1 CI round', ids: [2, 3,4,5,6,7,8,9,10] },
  { type: 'event', key: 'event:1', at: '2026-11-24T10:01:00Z', actor: 'operator', namespace: 'ns', project: 'p', milestoneIID: 5, issueIID: 900, ids: [1] },
]
const todayMilestone = [
  { type: 'group', key: 'group:ns/p/5/900/event:29', at: '2026-11-24T10:29:00Z', actor: 'agent', namespace: 'ns', project: 'p', milestoneIID: 5, issueIID: 900, summary: '#900 · 1 run', ids: [29] },
  { type: 'event', key: 'event:28', at: '2026-11-24T10:28:00Z', actor: 'operator', namespace: 'ns', project: 'p', milestoneIID: 5, issueIID: 900, ids: [28] },
  { type: 'group', key: 'group:ns/q/1/3/event:27', at: '2026-11-24T10:27:00Z', actor: 'agent', namespace: 'ns', project: 'q', milestoneIID: 1, issueIID: 3, summary: '#3 · 1 push', ids: [27] },
  { type: 'notes', key: 'ns/p/issue/900', at: '2026-11-24T10:26:00Z', actor: 'pilot', namespace: 'ns', project: 'p', milestoneIID: 5, issueIID: 900, ids: [26] },
  { type: 'event', key: 'event:25', at: '2026-11-24T10:25:00Z', actor: 'operator', namespace: 'ns', project: 'p', milestoneIID: 5, issueIID: 918, ids: [25] },
  { type: 'event', key: 'event:24', at: '2026-11-24T10:24:00Z', actor: 'ci', namespace: 'ns', project: 'p', milestoneIID: 5, issueIID: 919, ids: [24] },
  { type: 'event', key: 'event:23', at: '2026-11-24T10:23:00Z', actor: 'operator', namespace: 'ns', project: 'p', milestoneIID: 5, issueIID: 918, ids: [23] },
  { type: 'group', key: 'group:ns/p/5//event:21', at: '2026-11-24T10:22:00Z', actor: 'ci', namespace: 'ns', project: 'p', milestoneIID: 5, summary: '%5 · 1 CI round, 1 checkpoint', ids: [21, 22] },
  { type: 'group', key: 'group:ns/p/5/919/event:17', at: '2026-11-24T10:20:00Z', actor: 'ci', namespace: 'ns', project: 'p', milestoneIID: 5, issueIID: 919, summary: '#919 · 1 run, 1 push, 1 CI round, review clean', ids: [17, 18,19,20] },
  { type: 'notes', key: 'ns/p/issue/919', at: '2026-11-24T10:16:00Z', actor: 'person', namespace: 'ns', project: 'p', milestoneIID: 5, issueIID: 919, author: 'kim', ids: [16] },
  { type: 'group', key: 'group:ns/p/5/919/event:15', at: '2026-11-24T10:15:00Z', actor: 'agent', namespace: 'ns', project: 'p', milestoneIID: 5, issueIID: 919, summary: '#919 · 1 run', ids: [15] },
  { type: 'event', key: 'event:14', at: '2026-11-24T10:14:00Z', actor: 'operator', namespace: 'ns', project: 'p', milestoneIID: 5, issueIID: 919, ids: [14] },
  { type: 'message', key: 'chat:11', at: '2026-11-24T10:13:00Z', actor: 'you', namespace: 'ns', project: 'p', milestoneIID: 5, ids: [11, 13] },
  { type: 'group', key: 'group:ns/p/5/918/event:5', at: '2026-11-24T10:12:00Z', actor: 'agent', namespace: 'ns', project: 'p', milestoneIID: 5, issueIID: 918, summary: '#918 · 1 run, 1 push', ids: [5, 12] },
  { type: 'event', key: 'event:10', at: '2026-11-24T10:10:00Z', actor: 'pilot', namespace: 'ns', project: 'p', milestoneIID: 5, issueIID: 919, ids: [10] },
  { type: 'event', key: 'event:9', at: '2026-11-24T10:09:00Z', actor: 'operator', namespace: 'ns', project: 'p', milestoneIID: 5, issueIID: 919, ids: [9] },
  { type: 'group', key: 'group:ns/p/5/919/event:3', at: '2026-11-24T10:08:00Z', actor: 'ci', namespace: 'ns', project: 'p', milestoneIID: 5, issueIID: 919, summary: '#919 · 1 run, 1 push, 1 CI round', ids: [3, 4,6,7,8] },
  { type: 'event', key: 'event:2', at: '2026-11-24T10:02:00Z', actor: 'operator', namespace: 'ns', project: 'p', milestoneIID: 5, issueIID: 919, ids: [2] },
  { type: 'event', key: 'event:1', at: '2026-11-24T10:01:00Z', actor: 'operator', namespace: 'ns', project: 'p', milestoneIID: 5, issueIID: 900, ids: [1] },
]

test("cockpitFeed with scope all keeps today's steps, with stories too", () => {
  assert.deepEqual(snap(cockpitFeed(fixture, { scope: 'all' })), todayAll)
  assert.deepEqual(snap(cockpitFeed(fixture, { scope: 'all', stories: true })), todayAll)
})

test("cockpitFeed without stories keeps today's steps on a milestone and a project", () => {
  assert.deepEqual(snap(cockpitFeed(fixture)), todayMilestone)
  assert.deepEqual(snap(cockpitFeed(fixture, { stories: false })), todayMilestone)
  assert.deepEqual(snap(cockpitFeed(fixture, { scope: 'project' })), todayMilestone)
})

test('roundKind lists the kinds a round holds', () => {
  const kinds = Object.keys(roundKind).filter((k) => roundKind[k])
  assert.deepEqual(kinds.sort(), [
    'checkpoint', 'ci', 'ci.started', 'closed', 'decision.recorded', 'hold.cleared', 'hold.set', 'item.skipped', 'merged', 'needs',
    'pilot.acted', 'pilot.writeFailed', 'problem.opened', 'problem.resolved', 'prompt.answered', 'prompt.closed', 'prompt.posted',
    'proposal', 'push', 'review', 'run.finished', 'run.started',
  ])
})

const stories = (events, opts = {}) => cockpitFeed(events, { stories: true, ...opts })
const round = (s) =>
  s.type !== 'story'
    ? shape([s])[0]
    : s.story === 'round'
      ? `round${s.round != null ? s.round : ''}#${s.issueIID}:${s.parts.length}`
      : `${s.story}:${s.parts.length}`
const finished = (m, runCount, extra = {}) => ev('run.finished', m, { data: { result: 'Succeeded', runCount }, ...extra })

test('cockpitFeed with stories makes one round of an issue from its run to its merge', () => {
  const list = [
    ev('run.started', 1),
    ev('push', 2),
    ev('ci', 3, { data: { state: 'failed' } }),
    finished(4, 1),
    ev('hold.set', 5),
    ev('hold.cleared', 6),
    ev('pilot.acted', 7),
    ev('merged', 8),
  ]
  for (const scope of ['milestone', 'project']) {
    const steps = stories(stream(...list), { scope })
    assert.deepEqual(steps.map(round), ['round1#919:8'])
    const s = steps[0]
    assert.equal(s.story, 'round')
    assert.deepEqual(s.parts, list)
    assert.equal(s.key, `story:round:event:${list[0].id}`)
    assert.equal(s.at, list[7].at)
    assert.equal(s.actor, 'ci')
    assert.equal(s.milestoneIID, 5)
  }
  // without CI, review or ci.started a round's actor is the agent
  assert.equal(stories(stream(ev('run.started', 1), ev('push', 2)))[0].actor, 'agent')
})

test('cockpitFeed with stories starts a new round at the next run; other issues form their own', () => {
  const a = [ev('run.started', 1), finished(3, 1), ev('hold.set', 4)]
  const other = [ev('run.started', 2, { issueIID: 918 }), ev('push', 5, { issueIID: 918 }), finished(7, 4, { issueIID: 918 })]
  const b = [ev('run.started', 6), ev('push', 8), finished(9, 2)]
  const steps = stories(stream(...a, ...other, ...b))
  assert.deepEqual(steps.map(round), ['round2#919:3', 'round4#918:3', 'round1#919:3'])
  assert.deepEqual(steps[0].parts, b)
  assert.deepEqual(steps[1].parts, other)
  assert.deepEqual(steps[2].parts, a)
})

test('cockpitFeed with stories makes a round without a number of the events before the first run', () => {
  const steps = stories(stream(ev('hold.set', 1), ev('hold.cleared', 2), ev('run.started', 3)))
  assert.deepEqual(steps.map(round), ['round#919:1', 'round#919:2'])
  assert.equal(steps[1].round, undefined)
  assert.ok(!('round' in steps[1]))
})

test('cockpitFeed with stories numbers by runCount; a running round takes the previous number + 1', () => {
  const steps = stories(stream(ev('run.started', 1), finished(2, 3), ev('run.started', 3), ev('push', 4)))
  assert.deepEqual(steps.map(round), ['round4#919:2', 'round3#919:2'])
  // a running round after an unnumbered one has no number
  assert.deepEqual(stories(stream(ev('hold.set', 1), ev('run.started', 2))).map(round), ['round#919:1', 'round#919:1'])
  // nor does a lone running round
  assert.deepEqual(stories(stream(ev('run.started', 1))).map(round), ['round#919:1'])
})

test('cockpitFeed with stories keeps a newer round when an older page loads', () => {
  const newer = stream(finished(3, 7), ev('hold.set', 4), ev('run.started', 5), ev('ci', 6))
  const older = stream(ev('run.started', 1), ev('push', 2))
  const before = stories(newer)
  const after = stories([...newer, ...older])
  assert.deepEqual(before.map(round), ['round8#919:2', 'round7#919:2'])
  assert.deepEqual(after.map(round), ['round8#919:2', 'round7#919:4'])
  assert.equal(after[0].key, before[0].key)
})

test('cockpitFeed with stories keeps messages with their answers and comment threads alone', () => {
  const msg = ev('chat.user', 2, { data: { body: 'why?' } })
  const answer = ev('chat.agent', 4, { data: { replyTo: msg.id } })
  const n = ev('note', 3, { data: { noteable: 'issue' } })
  const steps = stories(stream(ev('run.started', 1), msg, n, answer, ev('push', 5)))
  assert.deepEqual(steps.map(round), ['round#919:2', 'message:1', 'notes:1'])
})

test('cockpitFeed with stories forms no round of the tracking issue', () => {
  const tracking = { issueIID: 900 }
  const steps = stories(
    stream(ev('autopilot', 1, { ...tracking, data: { phase: 'Running' } }), ev('hold.set', 2, tracking), ev('run.started', 3, tracking), ev('push', 4, tracking), ev('push', 5)),
  )
  assert.deepEqual(steps.map(round), ['round#919:1', 'group:2', 'hold.set', 'autopilot'])
  // another milestone's autopilot does not make #900 a tracking issue here
  const elsewhere = stories(stream(ev('autopilot', 1, { ...tracking, milestoneIID: 6 }), ev('push', 2, tracking)))
  assert.deepEqual(elsewhere.map(round), ['round#900:1', 'autopilot'])
})

test('cockpitFeed with stories still folds runtime events without an issue into a group', () => {
  const steps = stories(stream(ev('ci', 1, noIssue), ev('run.started', 2), ev('checkpoint', 3, noIssue), ev('merged', 4, noIssue)))
  assert.deepEqual(steps.map(round), ['merged', 'group:2', 'round#919:1'])
  assert.equal(steps[1].issueIID, undefined)
})

test('cockpitFeed with stories and an issue filter keeps that issue rounds', () => {
  const steps = stories(stream(ev('run.started', 1), ev('run.started', 2, { issueIID: 918 }), ev('push', 3), ev('chat.user', 4, noIssue)), { issue: 919 })
  assert.deepEqual(steps.map(round), ['round#919:2'])
})

test('cockpitFeed with stories puts every event of the fixture in exactly one step', () => {
  const ids = snap(cockpitFeed(fixture, { stories: true })).flatMap((s) => s.ids)
  assert.deepEqual(
    ids.sort((a, b) => a - b),
    fixture.map((e) => e.id).sort((a, b) => a - b),
  )
  const steps = cockpitFeed(fixture, { stories: true })
  assert.deepEqual(steps.map(round), [
    'group:1', 'finish:1', 'round#3:1', 'notes:1', 'round#918:4', 'round2#919:6', 'group:2', 'notes:1', 'round1#919:8', 'message:1', 'round#919:1', 'autopilot',
  ])
})

// Pairs and the finish (stories). Release and prompt events here carry no
// issue; notes carry no milestone, as the history writes them.
const rel = (kind, m, releaseID, extra = {}) => ev(kind, m, { ...noIssue, data: { releaseID, version: '2026.12.12', ...extra } })
const ap = (kind, m, phase) => ev(kind, m, { issueIID: 900, data: phase ? { phase } : {} })
const trackNote = (m, actor, bot) => ev('note', m, { issueIID: 900, milestoneIID: undefined, actor, data: { noteable: 'issue', ...(bot && { bot: true }) } })
const ids = (s) => s.parts.map((e) => e.id)

test('cockpitFeed with stories makes one release step per releaseID', () => {
  const one = [rel('release.decided', 1, 'r1'), rel('release.started', 2, 'r1'), rel('release.ended', 3, 'r1')]
  const steps = stories(stream(...one))
  assert.deepEqual(steps.map(round), ['release:3'])
  assert.deepEqual(steps[0].parts, one)
  assert.equal(steps[0].key, `story:release:event:${one[0].id}`)
  assert.equal(steps[0].at, one[2].at)
  assert.equal(steps[0].actor, 'operator')
  const two = stories(stream(rel('release.decided', 1, 'r1'), rel('release.decided', 2, 'r2'), rel('release.ended', 3, 'r1'), rel('release.ended', 4, 'r2')))
  assert.deepEqual(two.map(round), ['release:2', 'release:2'])
  // the same releaseID in another project is another release
  assert.deepEqual(stories(stream(rel('release.decided', 1, 'r1'), rel('release.ended', 2, 'r1', {}), { ...rel('release.ended', 3, 'r1'), project: 'q' })).map(round), ['release:1', 'release:2'])
  // without a releaseID a release event stays alone
  assert.deepEqual(stories(stream(rel('release.decided', 1, undefined), rel('release.ended', 2, undefined))).map(round), ['release.ended', 'release.decided'])
})

test('cockpitFeed with stories makes a pause one step that grows with the same key', () => {
  const paused = [ap('autopilot', 1, 'Running'), ap('autopilot.paused', 2), ap('autopilot', 3, 'Paused')]
  const before = stories(stream(...paused))
  assert.deepEqual(before.map(round), ['pause:2', 'autopilot'])
  const resumed = ap('autopilot.resumed', 4)
  const after = stories(stream(...paused, resumed, ap('autopilot', 5, 'Running')))
  assert.deepEqual(after.map(round), ['autopilot', 'pause:3', 'autopilot'])
  assert.equal(after[1].key, before[0].key)
  assert.deepEqual(after[1].parts, [...paused.slice(1), resumed])
  assert.equal(after[1].at, resumed.at)
  // another milestone's autopilot events stay out of the pause
  const other = { ...ap('autopilot', 3, 'Running'), milestoneIID: 6 }
  assert.deepEqual(stories(stream(ap('autopilot.paused', 1), other, ap('autopilot.resumed', 4))).map(round), ['pause:2', 'autopilot'])
})

test('cockpitFeed with stories pairs prompts without an issue by promptID', () => {
  const q = (kind, m, promptID, extra = {}) => ev(kind, m, { ...noIssue, data: { promptID }, ...extra })
  const steps = stories(stream(q('prompt.posted', 1, 'Q1'), q('prompt.posted', 2, 'Q2'), q('prompt.answered', 3, 'Q1'), q('prompt.closed', 4, 'Q2')))
  assert.deepEqual(steps.map(round), ['prompt:2', 'prompt:2'])
  assert.deepEqual(steps[0].parts.map((e) => e.data.promptID), ['Q2', 'Q2'])
  assert.equal(steps[0].actor, 'operator')
  // a prompt of an issue stays in its round
  assert.deepEqual(stories(stream(ev('run.started', 1), q('prompt.posted', 2, 'Q3', { issueIID: 919 }), q('prompt.answered', 3, 'Q3', { issueIID: 919 }))).map(round), ['round#919:3'])
})

test('cockpitFeed with stories builds no finish without a loaded Done', () => {
  const steps = stories(stream(ap('autopilot', 1, 'Running'), rel('release.decided', 2, 'r9', { final: true }), rel('release.ended', 3, 'r9', { final: true }), ap('retrospective', 4), trackNote(5, 'operator-ai', true)))
  assert.deepEqual(steps.map(round), ['notes:1', 'retrospective', 'release:2', 'autopilot'])
})

test('cockpitFeed with stories puts a Done during a pause in the finish', () => {
  const steps = stories(stream(ap('autopilot.paused', 1), ap('autopilot', 2, 'Paused'), ap('autopilot', 3, 'Done'), ap('autopilot.resumed', 4)))
  assert.deepEqual(steps.map(round), ['pause:3', 'finish:1'])
})

// A done milestone: rounds of #919, release r1 and the final release r2, a
// pause with its resume, a prompt without an issue, Done, the retrospective,
// and on tracking issue #900 bot notes before and after Done and a human note.
const done = stream(
  fx(101, 'autopilot', 1, { issueIID: 900, data: { phase: 'Running' } }),
  fx(102, 'run.started', 2),
  fx(103, 'release.decided', 3, { ...noIssue, data: { releaseID: 'r1' } }),
  fx(104, 'autopilot.paused', 4, { issueIID: 900, data: { reason: 'CI is red' } }),
  fx(105, 'push', 5),
  fx(106, 'release.started', 6, { ...noIssue, data: { releaseID: 'r1' } }),
  fx(107, 'autopilot', 7, { issueIID: 900, data: { phase: 'Paused' } }),
  fx(108, 'prompt.posted', 8, { ...noIssue, data: { promptID: 'Q7' } }),
  fx(109, 'autopilot.resumed', 9, { issueIID: 900 }),
  fx(110, 'autopilot', 10, { issueIID: 900, data: { phase: 'Running' } }),
  fx(111, 'release.ended', 11, { ...noIssue, data: { releaseID: 'r1' } }),
  fx(112, 'prompt.answered', 12, { ...noIssue, data: { promptID: 'Q7' } }),
  fx(113, 'merged', 13),
  fx(114, 'release.decided', 14, { ...noIssue, data: { releaseID: 'r2', final: true } }),
  fx(115, 'note', 15, { issueIID: 900, milestoneIID: undefined, actor: 'operator-ai', data: { noteable: 'issue', bot: true } }),
  fx(116, 'autopilot', 16, { issueIID: 900, data: { phase: 'Done' } }),
  fx(117, 'note', 17, { issueIID: 900, milestoneIID: undefined, actor: 'kim', data: { noteable: 'issue' } }),
  fx(118, 'release.started', 18, { ...noIssue, data: { releaseID: 'r2', final: true } }),
  fx(119, 'retrospective', 19, { issueIID: 900 }),
  fx(120, 'note', 20, { issueIID: 900, milestoneIID: undefined, actor: 'operator-ai', data: { noteable: 'issue', bot: true } }),
  fx(121, 'release.ended', 21, { ...noIssue, data: { releaseID: 'r2', final: true } }),
)

test('cockpitFeed with stories makes a done milestone one finish; pairs, rounds and the human note stay apart', () => {
  for (const scope of ['milestone', 'project']) {
    const steps = cockpitFeed(done, { stories: true, scope })
    assert.deepEqual(snap(steps).map((s) => [s.type === 'story' ? s.story : s.type, s.key, s.at.slice(14, 16), s.ids]), [
      ['finish', 'story:finish:event:114', '21', [114, 116, 118, 119, 120, 121]],
      ['notes', 'ns/p/issue/900', '17', [115, 117]],
      ['round', 'story:round:event:102', '13', [102, 105, 113]],
      ['prompt', 'story:prompt:event:108', '12', [108, 112]],
      ['release', 'story:release:event:103', '11', [103, 106, 111]],
      ['event', 'event:110', '10', [110]],
      ['pause', 'story:pause:event:104', '09', [104, 107, 109]],
      ['event', 'event:101', '01', [101]],
    ])
    assert.equal(steps[1].actor, 'person')
    assert.equal(steps[1].author, 'kim')
  }
})

test('cockpitFeed with stories puts every event of the done milestone in exactly one step', () => {
  const all = snap(cockpitFeed(done, { stories: true })).flatMap((s) => s.ids)
  assert.equal(new Set(all).size, all.length)
  assert.deepEqual(all.sort((a, b) => a - b), done.map((e) => e.id).sort((a, b) => a - b))
  // scope all and stories off keep today's steps: no story at all
  for (const opts of [{ scope: 'all', stories: true }, {}]) assert.ok(cockpitFeed(done, opts).every((s) => s.type !== 'story'))
})
