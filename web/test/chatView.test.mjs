import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  chatEntries,
  chatMessages,
  eventMessage,
  eventMessages,
  eventRole,
  firstSentence,
  keepOffset,
  localMessage,
  replyAnnouncement,
  messagePhase,
  stateLine,
  stripPrefix,
  streamMessages,
} from '../src/chatView.ts'

const ev = (id, kind, extra = {}) => ({
  id,
  at: `2026-11-20T10:0${id}:00Z`,
  namespace: 'team-a',
  project: 'shop',
  kind,
  summary: `${kind} ${id}`,
  data: {},
  ...extra,
})

test('stripPrefix hides the problem prefix and the blank line after it', () => {
  assert.equal(stripPrefix('problem: #42\n\nretry it', 'problem: #42'), 'retry it')
  assert.equal(stripPrefix('problem: #42', 'problem: #42'), '')
  assert.equal(stripPrefix('problem: milestone\n\nresume', 'problem: milestone'), 'resume')
})

test('stripPrefix keeps a longer issue number and other bodies', () => {
  assert.equal(stripPrefix('problem: #421\n\nx', 'problem: #42'), 'problem: #421\n\nx')
  assert.equal(stripPrefix('hello', 'problem: #42'), 'hello')
  assert.equal(stripPrefix('problem: #42\n\nx', undefined), 'problem: #42\n\nx')
})

test('eventRole: owner chat is user, pilot and agent are assistant, the rest system', () => {
  assert.equal(eventRole({ kind: 'chat.user' }), 'user')
  assert.equal(eventRole({ kind: 'chat.agent' }), 'assistant')
  assert.equal(eventRole({ kind: 'pilot.acted' }), 'assistant')
  assert.equal(eventRole({ kind: 'hold.set' }), 'system')
  assert.equal(eventRole({ kind: 'prompt.answered' }), 'system')
})

test('eventMessage shows a chat body without prefix, an event its summary', () => {
  const chat = eventMessage(ev(1, 'chat.user', { actor: 'jo', data: { body: 'problem: #42\n\nretry' } }), 'problem: #42')
  assert.deepEqual(chat.parts, [{ type: 'text', text: 'retry' }])
  assert.equal(chat.role, 'user')
  assert.equal(chat.metadata.author, 'jo')
  assert.equal(chat.id, 'chat.user:1')

  const hold = eventMessage(ev(2, 'hold.set', { data: { body: 'ignored' } }))
  assert.deepEqual(hold.parts, [{ type: 'text', text: 'hold.set 2' }])
  assert.equal(hold.role, 'system')

  const redacted = eventMessage(ev(3, 'chat.agent', { summary: 'message' }))
  assert.deepEqual(redacted.parts, [{ type: 'text', text: 'message' }])
})

test('eventMessages puts the oldest first', () => {
  const out = eventMessages([ev(3, 'merged'), ev(2, 'hold.set'), ev(1, 'problem.opened')])
  assert.deepEqual(out.map((m) => m.id), ['problem.opened:1', 'hold.set:2', 'merged:3'])
})

test('localMessage is a user message on its way', () => {
  const m = localMessage('a', 'retry', '2026-11-20T10:00:00Z')
  assert.equal(m.role, 'user')
  assert.equal(m.metadata.send, 'sending')
  assert.equal(m.id, 'local:a')
})




test('chatMessages keeps the order and maps roles: owner right, agent left, rest system', () => {
  const m = chatMessages([
    { id: 1, role: 'user', body: 'go', at: '2026-11-20T10:00:00Z', kind: 'message' },
    { id: 2, role: 'agent', body: 'ok', at: '2026-11-20T10:01:00Z', kind: 'message' },
    { id: 3, role: 'system', at: '2026-11-20T10:02:00Z', kind: 'message' },
  ])
  assert.deepEqual(
    m.map((x) => [x.id, x.role, x.parts[0].text]),
    [
      ['chat:1', 'user', 'go'],
      ['chat:2', 'assistant', 'ok'],
      ['chat:3', 'system', ''],
    ],
  )
  assert.equal(m[0].metadata.chat.id, 1)
})

test('streamMessages turns newest-first items into oldest-first cards with a day label per day', () => {
  const now = Date.parse('2026-11-20T12:00:00Z')
  const a = { ...ev(1, 'merged'), at: '2026-11-19T10:00:00Z' }
  const b = { ...ev(2, 'opened'), at: '2026-11-20T09:00:00Z' }
  const c = { ...ev(3, 'note'), at: '2026-11-20T10:00:00Z' }
  const m = streamMessages(
    [
      { kind: 'thread', key: 't1', at: c.at, notes: [c] },
      { kind: 'event', event: b },
      { kind: 'event', event: a },
    ],
    now,
  )
  assert.deepEqual(
    m.map((x) => x.id),
    ['merged:1', 'opened:2', 'thread:t1'],
  )
  assert.ok(m.every((x) => x.metadata.card))
  assert.ok(m[0].metadata.day)
  assert.ok(m[1].metadata.day, 'a new day gets its label')
  assert.equal(m[2].metadata.day, undefined, 'the same day does not repeat it')
  assert.deepEqual(m[2].metadata.notes, [c])
})

const msg = (id, role, text, metadata = {}) => ({ id, role, parts: [{ type: 'text', text }], metadata })
const asked = msg('chat:1', 'user', 'How is it going?')

test('replyAnnouncement says nothing while the reply is written, once when it is complete', () => {
  const partial = msg('chat:2', 'assistant', 'All good so')
  const done = msg('chat:2', 'assistant', 'All good so far. Two issues merged.')
  const waiting = { messages: [asked], waiting: true }
  const streaming = { messages: [asked, partial], waiting: true }
  const complete = { messages: [asked, done], waiting: false }
  assert.equal(replyAnnouncement(waiting, streaming, 'Pilot'), '')
  assert.equal(replyAnnouncement(streaming, complete, 'Pilot'), 'Pilot replied: All good so far.')
  assert.equal(replyAnnouncement(complete, complete, 'Pilot'), '', 'the same reply again says nothing')
})

test('replyAnnouncement announces a reply that comes in complete', () => {
  const r = msg('chat:2', 'assistant', 'Done!', { author: 'pilot-bot' })
  assert.equal(replyAnnouncement({ messages: [asked], waiting: false }, { messages: [asked, r], waiting: false }), 'pilot-bot replied: Done!')
  const anon = msg('chat:3', 'assistant', 'Yes')
  assert.equal(replyAnnouncement({ messages: [asked], waiting: false }, { messages: [asked, anon], waiting: false }), 'Reply: Yes')
})

test('replyAnnouncement ignores the owner, operator events, the first load and older replies', () => {
  const reply = msg('chat:2', 'assistant', 'Sure.')
  const mine = msg('local:x', 'user', 'Thanks')
  const event = msg('note:5', 'system', 'Run restarted')
  const idle = { messages: [asked, reply], waiting: false }
  assert.equal(replyAnnouncement(idle, { messages: [asked, reply, mine], waiting: false }, 'Pilot'), '', 'a user message')
  assert.equal(replyAnnouncement(idle, { messages: [asked, reply, event], waiting: false }, 'Pilot'), '', 'an event after the reply')
  assert.equal(replyAnnouncement({ messages: [], waiting: false }, idle, 'Pilot'), '', 'the first load')
  // A send that failed ends the wait, with the old reply before the owner's message.
  assert.equal(replyAnnouncement({ messages: [asked, reply, mine], waiting: true }, { messages: [asked, reply, mine], waiting: false }, 'Pilot'), '')
})

test('firstSentence cuts at the first sentence, and a long one at about 140 characters', () => {
  assert.equal(firstSentence('One. Two.'), 'One.')
  assert.equal(firstSentence('Version 1.2 is out! More later'), 'Version 1.2 is out!')
  assert.equal(firstSentence('  no   end  '), 'no end')
  const long = firstSentence(`${'word '.repeat(60)}end.`)
  assert.ok(long.length <= 141, long)
  assert.ok(long.endsWith('word…'), long)
})

test('keepOffset scrolls by as much as the entry moved', () => {
  // The entry the reader is on was 120 px below the view's top, now 520.
  assert.equal(keepOffset(120, 520), 400)
  assert.equal(keepOffset(-30, -30), 0)
})

const at = (min) => `2026-11-20T10:${String(min).padStart(2, '0')}:00Z`
const chat = (id, role, min, extra = {}) => ({ id, role: role === 'assistant' ? 'agent' : role, kind: 'message', body: `m${id}`, at: at(min), ...extra })

test('chatEntries pairs an answer with the message its replyTo names, newest pair first', () => {
  const m = chatMessages([chat(1, 'user', 0), chat(2, 'user', 1), chat(3, 'assistant', 2, { replyTo: 1 }), chat(4, 'assistant', 3, { replyTo: 2 })])
  const e = chatEntries(m)
  assert.deepEqual(
    e.map((x) => [x.key, x.answers.map((a) => a.id)]),
    [
      ['chat:2', ['chat:4']],
      ['chat:1', ['chat:3']],
    ],
  )
})

test('chatEntries: a fresh answer lifts its pair to the top', () => {
  const m = chatMessages([chat(1, 'user', 0), chat(2, 'user', 1), chat(3, 'assistant', 5, { replyTo: 1 })])
  assert.deepEqual(
    chatEntries(m).map((x) => x.key),
    ['chat:1', 'chat:2'],
  )
})

test('chatEntries pairs by adjacency without replyTo; system lines and cards stand alone', () => {
  const m = chatMessages([chat(1, 'assistant', 0), chat(2, 'user', 1), chat(3, 'system', 2), chat(4, 'assistant', 3), chat(5, 'assistant', 4, { replyTo: 99 })])
  assert.deepEqual(
    chatEntries(m).map((x) => [x.key, x.answers.map((a) => a.id)]),
    [
      ['chat:5', []],
      ['chat:2', ['chat:4']],
      ['chat:3', []],
      ['chat:1', []],
    ],
  )
  const cards = streamMessages([{ kind: 'event', event: ev(2, 'chat.agent') }, { kind: 'event', event: ev(1, 'chat.user') }])
  assert.equal(chatEntries(cards).length, 2)
})

test('chatEntries pairs stream events by data.replyTo, and eventMessage carries the state', () => {
  const asked = ev(1, 'chat.user', { data: { body: 'why?', state: 'delivered' } })
  const other = ev(2, 'chat.user', { data: { body: 'and?' } })
  const reply = ev(3, 'chat.agent', { data: { body: 'because', replyTo: 1 } })
  const e = chatEntries(eventMessages([reply, other, asked]))
  assert.deepEqual(
    e.map((x) => [x.key, x.answers.map((a) => a.id)]),
    [
      ['chat.user:1', ['chat.agent:3']],
      ['chat.user:2', []],
    ],
  )
  assert.equal(e[0].message.metadata.state, 'delivered')
  assert.equal(eventMessage(ev(4, 'ci', { data: { state: 'failed' } })).metadata.state, undefined)
})

test('stateLine names each state, with the time since sending until answered', () => {
  const now = Date.parse('2026-11-20T10:01:05Z')
  const m = (metadata) => msg('chat:1', 'user', 'go', { at: '2026-11-20T10:00:00Z', ...metadata })
  assert.equal(stateLine(m({ send: 'sending' }), false, now), 'Sending…')
  assert.equal(stateLine(m({ send: 'failed', error: 'offline' }), false, now), 'Not sent: offline')
  assert.equal(stateLine(m({ send: 'failed' }), false, now), 'Not sent')
  assert.equal(stateLine(m({ send: 'sent' }), false, now), 'Sent · 1:05')
  assert.equal(stateLine(m({ state: 'queued' }), false, now), 'Sent · 1:05')
  assert.equal(stateLine(m({ state: 'delivered' }), false, now, 'Planner'), 'Planner picked it up · 1:05')
  assert.equal(stateLine(m({ state: 'delivered' }), false, now), 'Pilot picked it up · 1:05')
  assert.equal(stateLine(m({ state: 'answered' }), false, now), 'Answered')
  assert.equal(stateLine(m({ state: 'delivered' }), true, now), 'Answered')
  assert.equal(stateLine(m({ state: 'queued' }), false, Date.parse('2026-11-20T09:59:00Z')), 'Sent · 0:00', 'a clock behind does not go negative')
  assert.equal(stateLine(m({ state: 'failed' }), false, now), 'Failed')
  assert.equal(stateLine(m({ state: 'deferred' }), false, now), 'Deferred · 1:05')
})

test('messagePhase is the state behind the state line', () => {
  const m = (metadata) => msg('chat:1', 'user', 'go', { at: '2026-11-20T10:00:00Z', ...metadata })
  assert.equal(messagePhase(m({ send: 'sending' }), false), 'sending')
  assert.equal(messagePhase(m({ send: 'failed', state: 'answered' }), true), 'notSent')
  assert.equal(messagePhase(m({ state: 'answered' }), false), 'answered')
  assert.equal(messagePhase(m({ state: 'delivered' }), true), 'answered')
  assert.equal(messagePhase(m({ state: 'failed' }), false), 'failed')
  assert.equal(messagePhase(m({ state: 'deferred' }), false), 'deferred')
  assert.equal(messagePhase(m({ state: 'delivered' }), false), 'pickedUp')
  assert.equal(messagePhase(m({ send: 'sent', state: 'queued' }), false), 'sent')
  assert.equal(messagePhase(m({}), false), 'sent')
})
