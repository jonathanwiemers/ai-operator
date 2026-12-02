import type { MilestoneState, QueueEntry } from './generated/views'
import { sortInProgress } from './milestoneRows.ts'
import { inOrder } from './projectQueue.ts'
import type { MilestoneRow } from './types'

// The project's In progress table (D12 of "Desk: a project's Milestones
// tab"): the queued rows first, in run order, then the open milestones
// without a queue place.

export type QueuedRow = { entry: QueueEntry; row: MilestoneRow }

// queueState is a queue entry's state as a milestone row's: running and
// paused as they are, the others (holding, waiting, out of budget) waiting.
function queueState(s: QueueEntry['state']): MilestoneState {
  return s === 'running' || s === 'paused' ? s : 'waiting'
}

// placeholderRow is the row of a queue entry the open milestones do not
// list (yet): its title, state, done of total and cost. The figures the
// entry does not have read as dashes (no merged lines).
export function placeholderRow(e: QueueEntry, namespace: string, project: string): MilestoneRow {
  const merged = Math.max(0, e.done)
  const total = Math.max(merged, e.total)
  return {
    namespace,
    project,
    iid: e.iid,
    title: e.title,
    webURL: '',
    followUpsOpen: 0,
    state: queueState(e.state),
    progress: { merged, total, open: total - merged },
    needsYou: false,
    stored: false,
    costUSD: e.costUSD,
    costKnown: e.costKnown,
    tokens: e.tokens,
    costFrom: e.costFrom,
    spend: e.spend,
  }
}

// queueTable joins the queue with the open rows by iid. queued follows the
// queue, or the pending order of a move when one is given; rest is the
// open rows without a queue place, in sortInProgress order.
export function queueTable(
  queue: readonly QueueEntry[],
  open: readonly MilestoneRow[],
  namespace: string,
  project: string,
  order?: readonly number[],
): { queued: QueuedRow[]; rest: MilestoneRow[] } {
  const entries = order ? inOrder(queue, order) : queue
  const byIid = new Map(open.map((r) => [r.iid, r]))
  const queued = entries.map((entry) => ({ entry, row: byIid.get(entry.iid) ?? placeholderRow(entry, namespace, project) }))
  const inQueue = new Set(queue.map((e) => e.iid))
  return { queued, rest: sortInProgress(open.filter((r) => !inQueue.has(r.iid))) }
}
