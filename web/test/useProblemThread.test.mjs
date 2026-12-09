// Tests of src/useProblemThread.ts: npm test (node --test, no extra dependencies).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { nextTick, ref } from 'vue'
import { useProblemSend, useProblemThread } from '../src/useProblemThread.ts'

const ev = (id, at = '2026-12-01T10:00:00Z') => ({ kind: 'history', id, at })
const page = (events, older) => ({ problem: { issueIID: 421 }, events, older, prompts: [], exits: [], history: true, permissions: {} })
const flush = () => new Promise((r) => setTimeout(r, 0))

test('useProblemThread loads the first page, then older pages, each event once', async () => {
  const calls = []
  const pages = { '': page([ev(3), ev(2)], 'c2'), c2: page([ev(2), ev(1)], undefined) }
  const t = useProblemThread(
    async (before) => {
      calls.push(before)
      return pages[before ?? '']
    },
    { version: () => 0, errorText: String },
  )
  await t.reload()
  assert.equal(t.olderCursor.value, 'c2')
  await t.loadOlder()
  assert.deepEqual(calls, [undefined, 'c2'])
  assert.deepEqual(t.events.value.map((e) => e.id), [3, 2, 1])
  assert.equal(t.olderCursor.value, undefined)
  // A reload keeps the older pages and their cursor.
  await t.reload()
  assert.deepEqual(t.events.value.map((e) => e.id), [3, 2, 1])
  assert.equal(t.olderCursor.value, undefined)
  await t.loadOlder()
  assert.equal(calls.length, 3)
})

test('useProblemThread keeps a failure as a line and drops a stale page after reset', async () => {
  let fail = true
  let resolveOld
  const t = useProblemThread(
    (before) => {
      if (before) return new Promise((r) => (resolveOld = r))
      if (fail) return Promise.reject(new Error('boom'))
      return Promise.resolve(page([ev(9)], 'c'))
    },
    { version: () => 0, errorText: (e) => `failed: ${e.message}` },
  )
  await t.reload()
  assert.equal(t.failed.value, 'failed: boom')
  assert.equal(t.thread.value, null)
  fail = false
  await t.reload()
  assert.equal(t.failed.value, '')
  const older = t.loadOlder()
  t.reset()
  resolveOld(page([ev(1)], undefined))
  await older
  assert.equal(t.thread.value, null)
  assert.deepEqual(t.events.value, [])
})

test('useProblemThread reloads on live events only while active', async () => {
  const version = ref(0)
  const open = ref(false)
  let loads = 0
  useProblemThread(
    async () => {
      loads++
      return page([], undefined)
    },
    { version: () => version.value, active: () => open.value, errorText: String },
  )
  version.value++
  await nextTick()
  await flush()
  assert.equal(loads, 0)
  open.value = true
  version.value++
  await nextTick()
  await flush()
  assert.equal(loads, 1)
})

test('useProblemSend posts the prefixed text and reports sending, then sent', async () => {
  const posts = []
  const answers = []
  const s = useProblemSend(
    () => ({ task: 'shop-loose-pilot', prefix: 'problem: #421' }),
    async (task, msg) => posts.push({ task, ...msg }),
    String,
    (e) => answers.push(e),
  )
  s.draft.value = 'Why held?'
  await s.submit('Why held?')
  assert.equal(posts.length, 1)
  assert.equal(posts[0].task, 'shop-loose-pilot')
  assert.equal(posts[0].body, 'problem: #421\n\nWhy held?')
  assert.equal(posts[0].kind, 'message')
  assert.equal(posts[0].clientKey, answers[0].id)
  assert.deepEqual(answers.map((a) => a.send), ['sending', 'sent'])
  assert.equal(s.draft.value, '')
  assert.equal(s.busy.value, false)
})

test('useProblemSend keeps the draft and the error when the post fails, and needs a task', async () => {
  const answers = []
  let posted = 0
  const task = ref(undefined)
  const s = useProblemSend(
    () => ({ task: task.value, prefix: 'problem: #421' }),
    async () => {
      posted++
      throw new Error('403')
    },
    () => 'You may not chat on this project.',
    (e) => answers.push(e),
  )
  await s.submit('hi')
  assert.equal(posted, 0)
  task.value = 'pilot'
  s.draft.value = 'hi'
  await s.submit('hi')
  assert.equal(s.chatError.value, 'You may not chat on this project.')
  assert.equal(s.draft.value, 'hi')
  assert.deepEqual(answers.map((a) => a.send), ['sending', 'failed'])
  assert.equal(answers[1].error, 'You may not chat on this project.')
})
