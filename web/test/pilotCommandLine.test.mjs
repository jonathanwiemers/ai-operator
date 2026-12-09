import assert from 'node:assert/strict'
import { test } from 'node:test'
import { commandLine, pilotChatMessages } from '../src/pilotCommandLine.ts'

const cmd = (body, extra = {}) => ({ id: 5, role: 'user', kind: 'command', body, at: '2026-12-08T10:00:00Z', ...extra })
const labels = (q, o) => (q === 'Q4' && o === 'B' ? 'Retry the e2e job' : undefined)

test('commandLine names accept, reject, answers and other commands', () => {
  assert.equal(commandLine(cmd('{"cmd":"accept","proposal":3}')), 'You accepted P3')
  assert.equal(commandLine(cmd('{"cmd":"reject","proposal":3}')), 'You rejected P3')
  assert.equal(commandLine(cmd('{"cmd":"answer","prompt":"Q4","option":"B"}'), undefined, labels), 'You answered Q4: Retry the e2e job')
  assert.equal(commandLine(cmd('{"cmd":"answer","prompt":"Q4","option":"C"}'), undefined, labels), 'You answered Q4: C')
  assert.equal(commandLine(cmd('{"cmd":"answer","prompt":"Q4","text":"Wait for main"}')), 'You answered Q4')
  assert.equal(commandLine(cmd('{"cmd":"pause"}')), 'You sent `pause`')
})

test('commandLine shows an unparsable body as a command', () => {
  assert.equal(commandLine(cmd('{not json')), 'You sent a command')
  assert.equal(commandLine(cmd('"accept"')), 'You sent a command')
  assert.equal(commandLine(cmd(undefined, { redacted: true })), 'You sent a command')
})

test('commandLine ends with the failure: an error reply or a failed row', () => {
  assert.equal(
    commandLine(cmd('{"cmd":"accept","proposal":3}'), { body: 'error: Proposal P3 is gone. It expired.' }),
    'You accepted P3 · failed: Proposal P3 is gone.',
  )
  assert.equal(commandLine(cmd('{"cmd":"reject","proposal":3}', { state: 'failed', reason: 'Not an owner. Ask one.' })), 'You rejected P3 · failed: Not an owner.')
  // A plain reply is folded in silently.
  assert.equal(commandLine(cmd('{"cmd":"accept","proposal":3}'), { body: 'Accepted P3: rebasing !905.' }), 'You accepted P3')
})

test('pilotChatMessages folds command replies, hides redacted bodies, keeps the rest', () => {
  const at = '2026-12-08T10:00:00Z'
  const out = pilotChatMessages([
    { id: 1, role: 'user', kind: 'message', body: 'Why is #421 held?', at },
    { id: 2, role: 'agent', kind: 'message', body: 'CI is red.', replyTo: 1, at },
    { id: 3, role: 'user', kind: 'command', body: '{"cmd":"accept","proposal":3}', at },
    { id: 4, role: 'system', kind: 'message', body: 'error: gone', replyTo: 3, at },
    { id: 6, role: 'user', kind: 'message', redacted: true, at },
  ])
  assert.deepEqual(
    out.map((m) => [m.id, m.role, m.parts[0].text]),
    [
      ['chat:1', 'user', 'Why is #421 held?'],
      ['chat:2', 'assistant', 'CI is red.'],
      ['chat:3', 'system', 'You accepted P3 · failed: gone'],
      ['chat:6', 'user', 'message hidden'],
    ],
  )
})
