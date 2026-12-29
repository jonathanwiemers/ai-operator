import { plural } from './format.ts'
import type { LessonProject, LessonRow } from './generated/views'
import { day, share } from './lessonResults.ts'
import { visible } from './lessons.ts'

// The rows of To decide on the Lessons page: what a proposal changes, how long
// it waits, how its effect will be measured and whether it merges by itself,
// and what the page says without proposals. Pure, for node --test.

export const targetBadge = (r: Pick<LessonRow, 'target'>): string => (r.target === 'operator' ? 'Operator prompt' : 'Project guide')

// decideLine is the project and the problem, which is untrusted. An older
// proposal names none.
export const decideLine = (r: Pick<LessonRow, 'project' | 'problem'>): string => (r.problem ? `${r.project} · ${visible(r.problem)}` : r.project)

const dayMs = 24 * 60 * 60 * 1000

// daysLeft is how long a proposal waits for a decision: 30 days, then the
// operator lets it expire.
export function daysLeft(createdAt: string, now: number): string {
  const left = Math.ceil((Date.parse(createdAt) - now) / dayMs + 30)
  return left > 0 ? `${left} ${plural(left, 'day')} left` : 'expires today'
}

// howYouKnow says how an owner will see whether the change helped.
export function howYouKnow(r: Pick<LessonRow, 'jobs' | 'counts'>): string {
  const jobs = r.jobs?.length ?? 0
  if (!jobs) return 'The weekly runs judge it: they look for the same problem in each finished milestone. Results then shows in how many milestones it came back.'
  const by = `It is counted by its CI ${plural(jobs, 'job')}.`
  const c = r.counts
  if (!c) return `${by} The first count comes with the next hourly check.`
  const { cases, total, days } = c.before
  const last = `in the last ${days} days`
  if (!total) return `No issue was counted ${last}. ${by}`
  const issues = `${total} ${plural(total, 'issue')}`
  if (!cases) return `None of ${issues} had the problem ${last}. ${by} Without a case before, only a clear rise can show.`
  const verdict = c.needed ? ` A verdict takes about ${c.needed} ${plural(c.needed, 'issue')}.` : ''
  return `${cases} of ${issues} had the problem ${last} (${share(c.before)}). ${by}${verdict}`
}

// mergeLine says next to Accept whether the change merges by itself. takes is
// the queue's answer for the caller, null when it is not known, as for the
// operator's own project.
export function mergeLine(r: Pick<LessonRow, 'target'>, takes: boolean | null | undefined): string {
  if (r.target === 'operator' || takes == null) return ''
  return takes ? 'It merges by itself: the queue takes the issue.' : 'The merge waits for a person.'
}

// noProposals says why there are none so far in the projects, or null when a
// run has looked for them.
export function noProposals(projects: readonly Pick<LessonProject, 'enabled' | 'lastRun'>[]): string | null {
  if (projects.length && projects.every((p) => !p.enabled)) return 'Lessons are off here. Set spec.lessons.enabled to true on the AgentProject to get weekly proposals.'
  if (projects.some((p) => p.enabled && p.lastRun)) return null
  return 'The first run comes within a day, then one every week. It proposes a change once at least 3 milestones of the last 90 days show the same problem.'
}

// nothingToDecide names the earliest next run of the projects.
export function nothingToDecide(projects: readonly Pick<LessonProject, 'name' | 'enabled' | 'running' | 'lastRun' | 'nextRun'>[], now: number): string {
  const none = noProposals(projects)
  if (none) return none
  const on = projects.filter((p) => p.enabled)
  const running = on.find((p) => p.running)
  if (running) return `A run of ${running.name} is going.`
  const next = on.filter((p) => p.nextRun).sort((a, b) => Date.parse(a.nextRun!) - Date.parse(b.nextRun!))[0]
  if (!next) return 'The next weekly run may propose a change.'
  return Date.parse(next.nextRun!) > now ? `The next run is on ${day(next.nextRun!, now)}, for ${next.name}.` : `The next run is due, for ${next.name}.`
}
