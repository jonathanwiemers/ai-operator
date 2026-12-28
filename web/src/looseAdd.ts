import type { LooseIssue } from './generated/views'
import { filterIssues } from './looseIssues.ts'
import type { CommandAnswer } from './pauseCard'

// The Add issues view of the Loose issues tab (LooseOpenIssues.vue): its rows,
// the tick numbers, and whether a hand-over took an issue.

// addRows are the issues the view lists: those the search matches. An issue in
// the queue shows only for a search, so a reader who looks for it learns where
// it is.
export function addRows(issues: readonly LooseIssue[], search: string): LooseIssue[] {
  return filterIssues(issues, search).filter((is) => !is.inQueue || !!search.trim())
}

// tickNumber is an issue's place among the ticked ones (order, as they were
// ticked), from 1; 0 for one that is not ticked.
export function tickNumber(order: readonly number[], iid: number): number {
  return order.indexOf(iid) + 1
}

// tookAny: the answer to a take names at least one issue taken. The operator
// lists those first ("Taken into the loose issues queue: #350. Not taken: …").
export function tookAny(a: CommandAnswer): boolean {
  return a.state === 'answered' && a.text.startsWith('Taken into ')
}
