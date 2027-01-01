// Tests of src/planFailed.ts: npm test (node --test, no extra dependencies).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { failedTurn, picksFrom } from '../src/planFailed.ts'

const answers = [{ id: 'D1', version: 1, keep: true }, { id: 'D2', version: 1, option: 2 }, { id: 'D3', version: 1, other: 'mine' }]
const asked = { id: 10, role: 'user', kind: 'message', body: '', state: 'answered', decisions: answers, at: '2027-01-01T01:48:00Z' }
const reply = (body, over = {}) => ({ id: 11, role: 'system', kind: 'message', body, replyTo: 10, at: '2027-01-01T01:49:00Z', ...over })
const plan = { phase: 'Ready', spendUSD: '1', budgetUSD: '5', limitUSD: '20' }

test('a failed turn says why, what was lost and sends again', () => {
  const f = failedTurn([reply('error: claude exited with status 1\npartial text'), asked], plan)
  assert.equal(f.reason, 'Claude exited with status 1.')
  assert.equal(f.lost, 'Your 3 answers were not applied.')
  assert.deepEqual([f.label, f.raiseTo], ['Send again', ''])
  assert.equal(failedTurn([{ ...asked, decisions: undefined }, reply('error: x')], plan).lost, 'Your message was not answered.')
})

test('the reply of 2027-01-01, without a reason and over the budget, can be sent again', () => {
  const f = failedTurn([asked, reply('error: claude reported an error: \nnull')], { ...plan, spendUSD: '5.1814' })
  assert.equal(f.reason, 'The agent stopped without a reason.')
  assert.deepEqual([f.label, f.raiseTo], ['Raise to $10 and send again', '10'])
})

test('the budget is raised above the spend and to the limit at most', () => {
  const at = (spendUSD, budgetUSD, limitUSD) => failedTurn([asked, reply('error: x')], { phase: 'Ready', spendUSD, budgetUSD, limitUSD })
  assert.equal(at('11', '5', '20').raiseTo, '15')
  assert.equal(at('5', '5', '7.50').label, 'Raise to $7.50 and send again')
  const full = at('20.1', '20', '20')
  assert.deepEqual([full.label, full.raiseTo], ['', ''])
  assert.match(full.reason, /used its highest budget \(\$20\.00\)/)
  assert.equal(at('9', '', '').label, 'Send again')
})

test('no notice without a failure of the newest message', () => {
  const agent = { id: 11, role: 'agent', kind: 'message', body: 'Done', replyTo: 10, at: '' }
  assert.equal(failedTurn([], plan), null)
  assert.equal(failedTurn([asked], plan), null)
  assert.equal(failedTurn([asked, agent], plan), null)
  assert.equal(failedTurn([asked, reply('error: x'), { ...asked, id: 12 }], plan), null)
  assert.equal(failedTurn([asked, reply('error: x'), { ...asked, id: 12, kind: 'interrupt' }], plan), null)
  assert.equal(failedTurn([asked, reply('error: x')], { ...plan, phase: 'Created' }), null)
})

test('a message the operator did not hand over is a failure too', () => {
  const f = failedTurn([{ ...asked, state: 'failed', reason: "the plan's budget is used; raise it on the Desk" }], { ...plan, spendUSD: '5' })
  assert.equal(f.reason, "The plan's budget is used; raise it on the Desk.")
  assert.equal(f.raiseTo, '10')
})

test('a redacted message cannot be sent again', () => {
  assert.equal(failedTurn([{ ...asked, redacted: true }, reply('error: x')], plan).label, '')
})

test('answers become picks again, for the versions the plan still has', () => {
  const d = (id, version) => ({ id, version, recommended: 1, options: ['a', 'b', 'c'] })
  assert.deepEqual(picksFrom(answers, [d('D1', 1), d('D2', 2), d('D3', 1)]), { D1: { version: 1, pick: 1 }, D3: { version: 1, pick: 'mine' } })
})
