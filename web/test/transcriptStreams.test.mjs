// The shared streams of live transcripts (src/transcriptStreams.ts).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { graceMs, maxEntries, retryMostMs, retryMs, transcriptStreams } from '../src/transcriptStreams.ts'

const run1 = { namespace: 'team-a', name: 'shop', task: 'shop-7', pod: 'shop-7', run: 'shop-7#1' }
const run2 = { ...run1, run: 'shop-7#2' }

function setup(t) {
  t.mock.timers.enable({ apis: ['setTimeout'] })
  const opened = []
  const read = transcriptStreams((of) => {
    const on = {}
    const source = { of, closed: false, addEventListener: (type, f) => (on[type] = f), close: () => (source.closed = true), send: (type, data) => on[type]({ data: JSON.stringify(data) }) }
    opened.push(source)
    return source
  })
  return { read, opened, tick: (ms) => t.mock.timers.tick(ms) }
}
const says = (text) => ({ kind: 'says', text })

test('two readers share one stream, and the last one to leave closes it', (t) => {
  const { read, opened, tick } = setup(t)
  const [a, b] = [read(run1), read(run1, 500)]
  opened[0].send('entry', says('one'))
  assert.equal(a.stream, b.stream)
  assert.deepEqual(b.stream.entries, [says('one')])
  a.leave()
  a.leave() // leaving twice counts once
  tick(1000)
  assert.equal(opened.length, 1)
  assert.equal(opened[0].closed, false)
  b.leave()
  tick(graceMs)
  assert.equal(opened[0].closed, true)
  // The next reader starts anew.
  assert.deepEqual(read(run1).stream.entries, [])
  assert.equal(opened.length, 2)
})

test('within the grace time the next reader takes the stream over with its lines', (t) => {
  const { read, opened, tick } = setup(t)
  const card = read(run1)
  opened[0].send('entry', says('one'))
  card.leave()
  tick(graceMs - 1)
  const page = read(run1, 500)
  tick(1000)
  assert.equal(opened.length, 1)
  assert.equal(opened[0].closed, false)
  assert.deepEqual(page.stream.entries, [says('one')])
})

test('with a delay it opens once, and not at all for one who leaves before', (t) => {
  const { read, opened, tick } = setup(t)
  const passing = read(run1, 500)
  tick(499)
  passing.leave()
  tick(1000)
  assert.equal(opened.length, 0)
  const [a, b] = [read(run1, 500), read(run1, 500)]
  a.leave()
  tick(500)
  assert.equal(opened.length, 1)
  assert.equal(b.stream.state, 'live')
})

test('a new run, and a run of another task, is another stream; without a pod none opens', (t) => {
  const { read, opened } = setup(t)
  read(run1)
  read(run2)
  read({ ...run1, task: 'shop-8' })
  assert.deepEqual(opened.map((s) => `${s.of.task} ${s.of.run}`), ['shop-7 shop-7#1', 'shop-7 shop-7#2', 'shop-8 shop-7#1'])
  assert.equal(read({ ...run1, pod: undefined }).stream.state, 'idle')
  assert.equal(opened.length, 3)
})

test("the session's expiry reopens it, another end keeps its lines, and Reconnect opens it again", (t) => {
  const { read, opened } = setup(t)
  const { stream, reconnect } = read(run1)
  opened[0].send('entry', says('one'))
  opened[0].send('end', { reason: 'session expired' })
  assert.equal(opened[0].closed, true)
  assert.equal(opened.length, 2)
  assert.deepEqual([stream.state, stream.entries], ['live', []])
  // What the old one still sends counts for nothing.
  opened[0].send('entry', says('late'))
  opened[1].send('entry', says('one'))
  opened[1].send('end', { reason: 'pod stopped' })
  assert.deepEqual([stream.state, stream.endReason, stream.entries], ['ended', 'pod stopped', [says('one')]])
  reconnect()
  assert.deepEqual([stream.state, stream.endReason, opened.length], ['live', '', 3])
  opened[2].send('error')
  assert.deepEqual([stream.state, opened[2].closed, opened.length], ['error', true, 3])
})

const gone = { reason: 'pod not available' }

test('while the pod is starting it tries again, less and less often, until the lines come', (t) => {
  const { read, opened, tick } = setup(t)
  const { stream } = read(run1, 0, () => true)
  let wait = retryMs
  for (let n = 1; n < 8; n++) {
    opened.at(-1).send('end', gone)
    assert.deepEqual([stream.state, stream.endReason], ['ended', gone.reason])
    tick(wait - 1)
    assert.equal(opened.length, n)
    tick(1)
    assert.equal(opened.length, n + 1)
    // It says so until a line comes.
    assert.equal(stream.state, 'ended')
    wait = Math.min(wait * 2, retryMostMs)
  }
  opened.at(-1).send('entry', says('one'))
  assert.deepEqual([stream.state, stream.endReason, stream.entries], ['live', '', [says('one')]])
  opened.at(-1).send('end', { reason: 'pod stopped' })
  tick(retryMostMs * 2)
  assert.equal(opened.length, 8)
})

test('it does not try again for who did not ask, once the run is over, or after leaving', (t) => {
  const { read, opened, tick } = setup(t)
  const page = read(run1)
  opened[0].send('end', gone)
  tick(retryMostMs)
  assert.equal(opened.length, 1)
  // One who asks joins the stream that has ended.
  let named = true
  const card = read(run1, 500, () => named)
  tick(retryMs)
  assert.equal(opened.length, 2)
  opened[1].send('end', gone)
  named = false
  tick(retryMostMs)
  assert.equal(opened.length, 2)
  page.leave()
  card.leave()
  tick(graceMs)
  const other = read(run2, 0, () => true)
  opened[2].send('end', gone)
  other.leave()
  tick(retryMostMs)
  assert.equal(opened.length, 3)
})

test('only the last entries are kept', (t) => {
  const { read, opened } = setup(t)
  const { stream } = read(run1)
  for (let i = 0; i <= maxEntries; i++) opened[0].send('entry', says(String(i)))
  assert.equal(stream.entries.length, maxEntries)
  assert.equal(stream.entries[0].text, '1')
})
