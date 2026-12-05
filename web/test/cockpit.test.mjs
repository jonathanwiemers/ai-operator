import assert from 'node:assert/strict'
import { test } from 'node:test'
import { chatAnswer, cockpitClass, cockpitFeed, cockpitStreamQuery, groupSummary, pilotStreamKinds, runtimeStreamKinds } from '../src/stream.ts'
import { localMinute, localTimes, localTimesText } from '../src/localTime.ts'

let id = 0
// ev builds an event at minute m of a day; the defaults are #712 in %5 of g/p.
const ev = (kind, m, extra = {}) => ({
  id: ++id,
  at: `2026-11-24T10:${String(m).padStart(2, '0')}:00Z`,
  namespace: 'ns',
  project: 'p',
  milestoneIID: 5,
  issueIID: 712,
  kind,
  summary: kind,
  data: {},
  ...extra,
})
// newest first, as GET /stream returns it
const stream = (...events) => [...events].reverse()
test('cockpitClass gives every kind exactly one class', () => {
  const kinds = [...pilotStreamKinds, ...runtimeStreamKinds]
  assert.deepEqual(Object.keys(cockpitClass).sort(), [...kinds].sort())
  const want = {
    pinned: ['prompt.posted', 'proposal', 'problem.opened', 'needs'],
    folded: ['run.started', 'run.finished', 'push', 'ci', 'ci.started', 'review', 'checkpoint'],
  }
  for (const k of kinds) {
    const cls = want.pinned.includes(k) ? 'pinned' : want.folded.includes(k) ? 'folded' : 'shown'
    assert.equal(cockpitClass[k], cls, k)
  }
  assert.equal(cockpitClass['decision.recorded'], 'shown')
  assert.ok(pilotStreamKinds.includes('decision.recorded'))
})

test('in project scope groups are keyed by milestone and issue', () => {
  // Without an issue: an issue's events form rounds.
  const none = { issueIID: undefined }
  const steps = cockpitFeed(stream(ev('ci', 1, none), ev('ci', 2, { ...none, milestoneIID: 6 })), { scope: 'project' })
  assert.deepEqual(
    steps.map((s) => `${s.type}:${s.milestoneIID}:${s.events.length}`),
    ['group:6:1', 'group:5:1'],
  )
})

test('groupSummary counts runs, pushes, CI rounds and checkpoints and reads the last review', () => {
  assert.equal(
    groupSummary([
      ev('run.started', 1),
      ev('push', 2),
      ev('ci', 3),
      ev('review', 4, { data: { blocking: 0 } }),
      ev('run.started', 5),
      ev('ci', 6),
      ev('review', 7, { data: { blocking: 2 } }),
      ev('run.started', 8),
      ev('checkpoint', 9),
    ]),
    '#712 · 3 runs, 1 push, 2 CI rounds, review: 2 findings, 1 checkpoint',
  )
  assert.equal(groupSummary([ev('review', 1, { data: { blocking: 1 } }), ev('review', 2, { data: { blocking: 0 } })]), '#712 · review clean')
  assert.equal(groupSummary([ev('review', 1, { data: { blocking: 0, reviewErrors: 1 } })]), '#712 · review with errors')
  // a lone finished run counts as a run; with its start only the start counts
  assert.equal(groupSummary([ev('run.finished', 1)]), '#712 · 1 run')
  assert.equal(groupSummary([ev('run.started', 1), ev('run.finished', 2)]), '#712 · 1 run')
  assert.equal(groupSummary([ev('run.finished', 1), ev('run.finished', 2)]), '#712 · 2 runs')
  assert.equal(groupSummary([ev('ci', 1, { issueIID: undefined })]), '%5 · 1 CI round')
  assert.equal(groupSummary([ev('ci', 1)], 'p'), 'p · 1 CI round')
  // ci.started is the start of a pipeline, not a round of its own
  assert.equal(groupSummary([ev('ci.started', 1), ev('ci', 2)]), '#712 · 1 CI round')
  assert.equal(groupSummary([ev('ci.started', 1)]), '#712 · 1 event')
})

test('cockpitStreamQuery asks for all kinds of a scope, chat kinds only with the chat feature', () => {
  const kinds = (p) => p.get('kinds').split(',')
  const all = [...pilotStreamKinds, ...runtimeStreamKinds]
  const m = cockpitStreamQuery({ namespace: 'ns', name: 'p', milestoneIID: 5 })
  assert.equal(m.get('project'), 'ns/p')
  assert.equal(m.get('milestone'), '5')
  assert.equal(m.get('limit'), '50')
  assert.deepEqual(kinds(m).sort(), all.filter((k) => !k.startsWith('chat.')).sort())
  const chat = cockpitStreamQuery({ namespace: 'ns', name: 'p', milestoneIID: 5 }, { chat: true })
  assert.deepEqual(kinds(chat).sort(), [...all].sort())
  const p = cockpitStreamQuery({ namespace: 'ns', name: 'p' }, { q: '  refund ', before: 'c1' })
  assert.equal(p.get('milestone'), null)
  assert.equal(p.get('q'), 'refund')
  assert.equal(p.get('before'), 'c1')
  const everything = cockpitStreamQuery({}, { q: ' ', after: 'c2' })
  assert.equal(everything.get('project'), null)
  assert.equal(everything.get('q'), null)
  assert.equal(everything.get('after'), 'c2')
})

test('chatAnswer: only the complete pilot answer to the sent message', () => {
  const events = [
    { id: 12, kind: 'chat.agent', data: { replyTo: 11 } },
    { id: 10, kind: 'chat.agent', data: {} },
    { id: 9, kind: 'pilot.acted', data: { replyTo: 8 } },
    { id: 8, kind: 'chat.user', data: {} },
  ]
  // Another message's answer (12 answers 11) does not count, a reply still
  // being written (10) has no replyTo, and a history event is no answer.
  assert.equal(chatAnswer(events, 8), undefined)
  assert.equal(chatAnswer(events, 11), events[0])
  assert.equal(chatAnswer([{ id: 10, kind: 'chat.agent', data: { replyTo: 8 } }, ...events], 8)?.id, 10)
  assert.equal(chatAnswer([], 8), undefined)
})

test('the feed keeps the three delivery texts of pilot.acted as parts of the round, as EventCard renders them', () => {
  // The summaries reportDeliveries writes (describeDelivery in Go).
  const where = [
    "delivered to #712's running implementer at",
    "delivered to #712's implementer, the step restarted with it, at",
    "delivered with #712's next run at",
  ]
  const acted = where.map((w, i) => ev('pilot.acted', 2 + 2 * i, { summary: `Message from @alice ${w} 2026-11-24 14:05 UTC` }))
  const got = cockpitFeed(stream(ev('run.started', 1), acted[0], ev('ci', 3), acted[1], ev('push', 5), acted[2], ev('run.finished', 7)))
  assert.deepEqual(
    got.map((s) => s.type),
    ['story'],
  )
  const shown = got[0].parts.filter((e) => e.kind === 'pilot.acted').map((event) => ({ event }))
  const now = Date.parse('2026-11-24T15:00:00Z')
  const at = '2026-11-24T14:05:00.000Z'
  shown.forEach((item, i) => {
    assert.equal(item.event, acted[i])
    // EventCard prints the summary through LocalText: the text, then the UTC time as a local <time>.
    const parts = localTimes(item.event.summary, now)
    assert.deepEqual(parts, [
      { text: `Message from @alice ${where[i]} ` },
      { iso: at, label: localMinute(at, now), title: parts[1].title, written: '2026-11-24 14:05 UTC' },
    ])
    assert.equal(localTimesText(item.event.summary, now), `Message from @alice ${where[i]} ${localMinute(at, now)}`)
  })
})
