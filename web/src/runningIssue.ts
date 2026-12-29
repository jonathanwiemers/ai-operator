import type { WorkingNow } from './generated/views.ts'
import { ciLabel, durationShort, plural } from './format.ts'
import { isSlow } from './projectState.ts'

// The words of a running issue, on the Overview and in the page headers. Not
// in the initial bundle: the sidebar shows none.

type Running = Pick<WorkingNow, 'step' | 'stepSince' | 'progressAt' | 'runState' | 'commandSince' | 'since' | 'restarts' | 'ci'>

const age = (at: string, now: number) => Math.max(0, (now - Date.parse(at)) / 1000)

// activeText is the last sign of progress, "active 20s ago"; without one (an
// older agent image) how long the step takes, "" when that is not known.
export function activeText(w: Pick<Running, 'progressAt' | 'stepSince'>, now: number): string {
  if (w.progressAt) {
    const s = age(w.progressAt, now)
    return `active ${s < 60 ? `${Math.floor(s)}s` : durationShort(s)} ago`
  }
  return w.stepSince ? `for ${durationShort(age(w.stepSince, now))}` : ''
}

// runningFacts are the parts of a running issue's line in a page header.
export function runningFacts(w: Running, now: number): string[] {
  const slow = w.runState === 'working' && isSlow(w.commandSince, now) ? 'slow' : w.runState
  const command = w.commandSince ? `: one command for ${durationShort(age(w.commandSince, now))}` : ''
  return [
    slow === 'overdue' ? `Overdue${command}` : slow === 'slow' ? `Slow${command}` : '',
    w.step ?? '',
    activeText(w, now),
    w.since ? `run started ${durationShort(age(w.since, now))} ago` : 'run starts',
    w.restarts ? `${w.restarts} ${plural(w.restarts, 'restart')}` : '',
    w.ci ? `CI ${ciLabel[w.ci].toLowerCase()}` : '',
  ].filter(Boolean)
}
