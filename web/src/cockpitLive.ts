import { duration } from './format.ts'
import type { Task } from './generated/views.ts'
import { runInProgress } from './taskHealth.ts'
import { shownState, stepWords, workText, type StateKind } from './workState.ts'

export { stepWords } from './workState.ts'

// liveLines: one line per issue whose implementer runs now, "#712 Working for
// 4m · implementing · active 20s ago", for the Now & next sidebar and the thread headers.

export interface LiveLine {
  task: string
  iid: number
  // text has the words of workState.ts; without the task's work its step and
  // minutes, "#712 implementing · 4 min".
  text: string
  // state is the dot's, set with the task's work.
  state?: StateKind
  // pod and run open the task's transcript (LiveTranscript).
  pod?: string
  run: string
}

// liveLines: the milestone's implement tasks with a run in progress (phase
// Running, and a run request open or a step), by issue. A finished run (phase
// Idle, even with its last step left) has no line.
export function liveLines(tasks: readonly Task[] | undefined, now: number): LiveLine[] {
  const lines: LiveLine[] = []
  for (const t of tasks ?? []) {
    const run = t.status.run
    if (t.type !== 'Implement' || !t.issue || t.status.phase !== 'Running' || !runInProgress(run)) continue
    const work = t.work && shownState(t.work, now)
    const parts = [`#${t.issue.iid} ${stepWords(run?.currentStep)}`]
    const since = run?.currentStep ? Date.parse(run.currentStepSince ?? '') : NaN
    if (!Number.isNaN(since)) parts.push(duration(Math.max(0, now - since)))
    lines.push({
      task: t.name,
      iid: t.issue.iid,
      text: work ? `#${t.issue.iid} ${workText(work, now)}` : parts.join(' · '),
      ...(work && { state: work.state }),
      pod: t.status.podName,
      run: String(run?.activeRunRequest ?? ''),
    })
  }
  return lines.sort((a, b) => a.iid - b.iid)
}
