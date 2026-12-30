// Tests of src/queueTable.ts: npm test (node --test, no extra dependencies).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { rowCost, rowTokens } from '../src/milestoneRows.ts'
import { totalsLabel } from '../src/lines.ts'
import { rowWork } from '../src/projectState.ts'
import { placeholderRow, queueTable } from '../src/queueTable.ts'

const entry = (iid, state = 'waiting', more = {}) => ({
  iid,
  title: `Q${iid}`,
  task: `t${iid}`,
  state,
  done: 1,
  total: 3,
  costUSD: '',
  costKnown: false,
  tokens: 0,
  costFrom: 'tasks',
  ...more,
})
const row = (iid, state, needsYou = false) => ({ namespace: 'ns', project: 'p', iid, title: `M${iid}`, state, needsYou, progress: { merged: 0, total: 0, open: 0 } })

test('queueTable: joins the queue with the open rows by iid, in queue order', () => {
  const open = [row(3, 'waiting'), row(1, 'running')]
  const { queued, rest } = queueTable([entry(1, 'running'), entry(3)], open, 'ns', 'p')
  assert.deepEqual(
    queued.map((q) => [q.entry.iid, q.row]),
    [
      [1, open[1]],
      [3, open[0]],
    ],
  )
  assert.deepEqual(rest, [])
})

test('queueTable: an entry without an open row gets a placeholder row', () => {
  const e = entry(7, 'paused', { done: 2, total: 5, costUSD: '1.5', costKnown: true, tokens: 1200, costFrom: 'calls' })
  const { queued } = queueTable([e], [], 'ns', 'p')
  const r = queued[0].row
  assert.deepEqual(r, placeholderRow(e, 'ns', 'p'))
  assert.equal(r.namespace, 'ns')
  assert.equal(r.project, 'p')
  assert.equal(r.title, 'Q7')
  assert.equal(r.state, 'paused')
  assert.deepEqual(r.progress, { merged: 2, total: 5, open: 3 })
  assert.equal(rowCost(r), '$1.50')
  assert.equal(rowTokens(r), '1.2k')
  // No merged lines: a dash.
  assert.equal(totalsLabel(r.mergedLines), '—')
  // Holding, waiting and out of budget read as waiting; no cost or tokens are dashes.
  for (const s of ['holding', 'waiting', 'budget']) assert.equal(placeholderRow(entry(1, s), 'ns', 'p').state, 'waiting')
  assert.equal(placeholderRow(entry(1, 'running'), 'ns', 'p').state, 'running')
  assert.equal(rowCost(placeholderRow(entry(1), 'ns', 'p')), '—')
  assert.equal(rowTokens(placeholderRow(entry(1), 'ns', 'p')), '—')
})

test('queueTable: the rest is the open rows without a queue place, in sortInProgress order', () => {
  const open = [row(10, 'planned'), row(2, 'running'), row(11, 'waiting'), row(12, 'paused', true)]
  const { queued, rest } = queueTable([entry(2, 'running')], open, 'ns', 'p')
  assert.deepEqual(
    queued.map((q) => q.entry.iid),
    [2],
  )
  assert.deepEqual(
    rest.map((r) => r.iid),
    [12, 11, 10],
  )
})

test('queueTable: a pending order comes before the join', () => {
  const queue = [entry(1, 'running'), entry(2), entry(3)]
  const open = [row(1, 'running'), row(2, 'waiting'), row(3, 'waiting')]
  const { queued } = queueTable(queue, open, 'ns', 'p', [3, 1, 2])
  assert.deepEqual(
    queued.map((q) => [q.entry.iid, q.row.iid]),
    [
      [3, 3],
      [1, 1],
      [2, 2],
    ],
  )
  // Without an order the queue's order holds.
  assert.deepEqual(
    queueTable(queue, open, 'ns', 'p').queued.map((q) => q.entry.iid),
    [1, 2, 3],
  )
})

test('queueTable: an empty queue and no open rows', () => {
  assert.deepEqual(queueTable([], [], 'ns', 'p'), { queued: [], rest: [] })
})

test('rowWork: no line for a turn to wait for, and for a pause only what needs you or runs', () => {
  const turn = { state: 'waiting', wait: { kind: 'milestone', behindIID: 1 } }
  const pause = { state: 'waiting', wait: { kind: 'pause' } }
  const run = { state: 'slow', run: { state: 'slow', task: 't' } }
  const asks = { state: 'needsYou', needs: { count: 1 } }
  assert.equal(rowWork('waiting', turn), undefined)
  assert.equal(rowWork('paused', pause), undefined)
  assert.equal(rowWork('paused', run), run)
  assert.equal(rowWork('paused', asks), asks)
  assert.equal(rowWork('running', run), run)
  assert.equal(rowWork('running', undefined), undefined)
})
