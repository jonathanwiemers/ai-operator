import type { LessonProject } from './generated/views'
import { whoMayAct } from './lessons.ts'

// The weekly runs of the Lessons page: when a project's next one comes, and
// its Run now button. Pure, for node --test.

// nextRunText is when a project's next run comes, given its relative time.
export function nextRunText(p: Pick<LessonProject, 'enabled' | 'running' | 'nextRun'>, now: number, rel: (iso: string, now: number) => string): string {
  if (p.running) return 'A run is going'
  if (!p.enabled) return 'Lessons are off (spec.lessons.enabled)'
  if (!p.nextRun) return 'The first run is not planned yet'
  return Date.parse(p.nextRun) <= now ? 'Next run is due' : `Next run ${rel(p.nextRun, now)}`
}

// runNow is the Run now button for the picked project, with why it is
// disabled or what it does.
export function runNow(projects: readonly LessonProject[], picked: string | null, owners: readonly string[], me: string): { enabled: boolean; hint: string } {
  const p = projects.find((q) => `${q.namespace}/${q.name}` === picked)
  if (!p) return { enabled: false, hint: 'Pick one project to run its lessons now.' }
  if (!p.canAct) return { enabled: false, hint: whoMayAct('run lessons now', owners, me) }
  if (!p.enabled) return { enabled: false, hint: `Lessons are off for ${p.name} (spec.lessons.enabled).` }
  if (!p.canRun) return { enabled: false, hint: `Run now needs the Desk chat, which is off for ${p.name} or for you.` }
  if (p.running) return { enabled: false, hint: 'A run is already requested or going.' }
  return { enabled: true, hint: `Look back over ${p.name} now. The run still needs evidence from 3 milestones.` }
}
