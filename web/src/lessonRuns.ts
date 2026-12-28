import type { LessonProject } from './generated/views'
import { visible } from './lessons.ts'

// The weekly runs of the Lessons page: when a project's next one comes, the
// outcome of its last run, the line above the list, its cost, and its Run now
// button. Pure, for node --test.

// nextRunText is when a project's next run comes, given its relative time.
export function nextRunText(p: Pick<LessonProject, 'enabled' | 'running' | 'nextRun'>, now: number, rel: (iso: string, now: number) => string): string {
  if (p.running) return 'A run is going'
  if (!p.enabled) return 'Lessons are off'
  if (!p.nextRun) return 'The first run is not planned yet'
  return Date.parse(p.nextRun) <= now ? 'Next run is due' : rel(p.nextRun, now)
}

// runNow is a row's Run now button: shown for those who may run, disabled
// with its reason while lessons are off or a run is going.
export function runNow(p: Pick<LessonProject, 'name' | 'enabled' | 'running' | 'canRun'>): { show: boolean; enabled: boolean; hint: string } {
  if (!p.canRun) return { show: false, enabled: false, hint: '' }
  if (!p.enabled) return { show: true, enabled: false, hint: `Lessons are off for ${p.name}.` }
  if (p.running) return { show: true, enabled: false, hint: 'A run is already requested or going.' }
  return { show: true, enabled: true, hint: `Look back over ${p.name} now. The run still needs evidence from 3 milestones.` }
}

// splitOutcome is a stored lastOutcome as the Runs list shows it: the part
// before the reasons, and each reason of a dropped proposal or mark. The
// outcome may quote an agent, so it is shown with visible.
export function splitOutcome(outcome: string | undefined): { short: string; reasons: string[] } {
  if (!outcome) return { short: '', reasons: [] }
  const shown = visible(outcome)
  if (shown === 'not enough evidence') return { short: 'Not enough evidence', reasons: [] }
  const at = shown.indexOf(' dropped: ')
  if (at < 0) return { short: shown, reasons: [] }
  const short = shown.slice(0, at + ' dropped'.length)
  const rest = shown.slice(at + ' dropped: '.length)
  return { short, reasons: rest ? rest.split('; ') : [] }
}

// runCost is a last run's cost with two decimals, or "No cost" when no agent
// ran or the cost is not known.
export function runCost(p: Pick<LessonProject, 'lastCostUSD'>): string {
  return p.lastCostUSD == null ? 'No cost' : `$${p.lastCostUSD.toFixed(2)}`
}

// runsLine is the line above the Runs list. It counts the projects that have
// run; one whose last run found too little evidence is not among those that
// had enough.
export function runsLine(projects: readonly Pick<LessonProject, 'lastRun' | 'lastOutcome'>[]): string {
  const ran = projects.filter((p) => p.lastRun)
  if (!ran.length) return 'Each project runs once a week.'
  const enough = ran.filter((p) => p.lastOutcome !== 'not enough evidence').length
  return `Each project runs once a week. ${enough} of ${ran.length} had enough evidence last time.`
}
