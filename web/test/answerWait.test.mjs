import assert from 'node:assert/strict'
import { test } from 'node:test'
import { answerMaxMs, answerPollMs, chatReply, waitForAnswer } from '../src/answerWait.ts'

// flush lets the interval's async refresh settle.
const flush = () => new Promise((r) => setImmediate(r))

function setup(t) {
  t.mock.timers.enable({ apis: ['setInterval', 'Date'], now: 0 })
  const s = { messages: [], refreshes: 0, answers: [], ends: 0 }
  s.stop = waitForAnswer({
    refresh: async () => void s.refreshes++,
    find: () => chatReply(s.messages, 7),
    onAnswer: (a) => s.answers.push(a.id),
    onEnd: () => s.ends++,
  })
  s.tick = async (ms = answerPollMs) => {
    t.mock.timers.tick(ms)
    await flush()
  }
  return s
}

test('waitForAnswer stops on the reply to the sent id and ignores other replies', async (t) => {
  const s = setup(t)
  s.messages.push({ id: 8, replyTo: 6 })
  await s.tick()
  assert.equal(s.refreshes, 1)
  assert.deepEqual(s.answers, [])
  s.messages.push({ id: 9, replyTo: 7 })
  await s.tick()
  assert.deepEqual(s.answers, [9])
  assert.equal(s.ends, 1)
  await s.tick()
  assert.equal(s.refreshes, 2)
})

test('waitForAnswer gives up after 5 minutes', async (t) => {
  const s = setup(t)
  for (let i = 0; i < answerMaxMs / answerPollMs; i++) await s.tick()
  assert.equal(s.ends, 0)
  await s.tick()
  assert.equal(s.ends, 1)
  const refreshes = s.refreshes
  await s.tick()
  assert.equal(s.refreshes, refreshes)
  assert.deepEqual(s.answers, [])
})

test('stop ends the wait once', async (t) => {
  const s = setup(t)
  s.stop()
  s.stop()
  await s.tick()
  assert.equal(s.ends, 1)
  assert.equal(s.refreshes, 0)
})
