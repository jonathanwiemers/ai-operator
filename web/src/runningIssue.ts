import type { WorkingNow } from './generated/views.ts'
import { ciLabel, plural } from './format.ts'
import { shownState, workText } from './workState.ts'

// runningFacts are the parts of a running issue's line in a page header: what
// its run does, in the words of workState.ts, its restarts and its pipeline.
export function runningFacts(w: Pick<WorkingNow, 'work' | 'restarts' | 'ci'>, now: number): string[] {
  return [
    w.work ? workText(shownState(w.work, now), now) : '',
    w.restarts ? `${w.restarts} ${plural(w.restarts, 'restart')}` : '',
    w.ci ? `CI ${ciLabel[w.ci].toLowerCase()}` : '',
  ].filter(Boolean)
}
