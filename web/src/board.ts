import type { Stage, Task } from './generated/views.ts'

// The columns of the Board (Board.vue). Needs you holds what waits for an
// owner in the Inbox, whatever its stage, a pilot's question too; a task that failed without that is
// the operator's to go on with, so it is in progress.

export type BoardColumn = 'progress' | 'attention' | 'ci' | 'review'

const stageColumn: Partial<Record<Stage, BoardColumn>> = {
  working: 'progress',
  waiting: 'progress',
  pending: 'progress',
  'needs-input': 'progress',
  failed: 'progress',
  blocked: 'progress',
  ci: 'ci',
  review: 'review',
  planned: 'review',
}

// boardColumn is a task's column, undefined for one the Board leaves out.
export function boardColumn(t: Pick<Task, 'stage' | 'work'>): BoardColumn | undefined {
  return t.work?.state === 'needsYou' ? 'attention' : stageColumn[t.stage]
}
