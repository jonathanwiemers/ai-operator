// The CI jobs of a pipeline in words, in order and as the parts of a ring
// (docs/contributing/live-map-design.md), so that a card, a page and the list of
// the map say the same. The counts are those of all jobs, the items at most 30 of
// them. Without a stored job every function returns nothing, and its caller says
// what it says without jobs. No DOM here: node tests it.
import type { CIJob, CIJobs } from '../generated/api'
import type { MapCard, MapPipelineJobs, Task } from '../generated/views'
import { durationShort, plural, safeURL } from '../format.ts'
import type { Mark } from './describe'

export type JobPart = 'failed' | 'running' | 'waiting' | 'mayFail' | 'passed' | 'notRun'

// The states of a job in the order of the list, which the operator stores them in.
const states: Record<string, { count: JobPart; mark: Mark; word: string }> = {
  Failed: { count: 'failed', mark: 'fail', word: 'Failed' },
  Running: { count: 'running', mark: 'run', word: 'Running' },
  Waiting: { count: 'waiting', mark: 'wait', word: 'Waiting' },
  MayFail: { count: 'mayFail', mark: 'off', word: 'May fail' },
  Passed: { count: 'passed', mark: 'done', word: 'Passed' },
  NotRun: { count: 'notRun', mark: 'idle', word: 'Did not run' },
}
const listed = Object.values(states)

// partMark is the mark whose colours a part of a ring has.
export const partMark = Object.fromEntries(listed.map((s) => [s.count, s.mark])) as Record<JobPart, Mark>

const totalOf = (jobs?: CIJobs): number => (jobs ? listed.reduce((n, s) => n + (jobs[s.count] ?? 0), 0) : 0)

// jobsTogether is what several pipelines have in sum: those of an issue and its
// companions.
export function jobsTogether(pipelines: MapPipelineJobs[] = []): CIJobs | undefined {
  if (pipelines.length < 2) return pipelines[0]?.jobs
  const out: CIJobs = { pipelineID: 0, items: pipelines.flatMap((p) => p.jobs.items ?? []) }
  for (const { count } of listed) out[count] = pipelines.reduce((n, p) => n + (p.jobs[count] ?? 0), 0)
  return out
}

// jobsDone is how many jobs are over, however they ended, as the server counts them.
export const jobsDone = (jobs?: CIJobs): { done: number; total: number } => ({ done: totalOf(jobs) - (jobs?.running ?? 0) - (jobs?.waiting ?? 0), total: totalOf(jobs) })

// jobsCount is what stands in a ring.
export const jobsCount = (jobs?: CIJobs): string => (totalOf(jobs) ? `${jobs!.passed ?? 0} of ${totalOf(jobs)}` : '')

// jobsLine is how far a pipeline is, or what failed in it.
export function jobsLine(jobs?: CIJobs): string {
  const total = totalOf(jobs)
  if (!jobs || !total) return ''
  const failed = jobs.failed ?? 0
  if (!failed) return `${jobsCount(jobs)} ${plural(total, 'job')} passed`
  const names = (jobs.items ?? []).filter((j) => j.state === 'Failed').slice(0, 3).map((j) => j.name)
  const more = failed - names.length
  return `${failed} ${plural(failed, 'job')} failed${names.length ? `: ${names.join(', ')}${more ? ` and ${more} more` : ''}` : ''}`
}

// jobsWords says all of a ring: the line, then every other state that occurs.
export function jobsWords(jobs?: CIJobs): string {
  const line = jobsLine(jobs)
  if (!line) return ''
  const said: JobPart = jobs!.failed ? 'failed' : 'passed'
  return [line, ...listed.filter((s) => s.count !== said && jobs![s.count]).map((s) => `${jobs![s.count]} ${s.word.toLowerCase()}`)].join(', ')
}

const parts = 30
const around: JobPart[] = ['passed', 'mayFail', 'failed', 'running', 'waiting', 'notRun']

// ringOf are the parts of a ring, clockwise from the top: one per job, or 30 shared
// out by state, each state that occurs with at least one.
export function ringOf(jobs?: CIJobs): JobPart[] {
  const total = totalOf(jobs)
  if (!jobs || !total) return []
  const has = around.filter((c) => jobs[c]).map((count) => ({ count, n: jobs[count]!, exact: (jobs[count]! * parts) / total }))
  if (total > parts) {
    for (const s of has) s.n = Math.max(1, Math.floor(s.exact))
    // What rounding left over goes where it is missed, or comes from, the most.
    for (let left = parts - has.reduce((n, s) => n + s.n, 0); left; left -= Math.sign(left)) {
      const by = Math.sign(left)
      const s = has.filter((s) => by > 0 || s.n > 1).reduce((a, b) => ((b.exact - b.n) * by > (a.exact - a.n) * by ? b : a))
      s.n += by
    }
  }
  return has.flatMap((s) => Array.from({ length: s.n }, () => s.count))
}

// ringPaths are the outlines of those parts in a ring of size pixels, with the
// angles each one goes from and to on its outer and its inner edge.
export function ringPaths(of: JobPart[], size: number): { state: JobPart; d: string; outer: [number, number]; inner: [number, number] }[] {
  const at = (r: number, angle: number) => `${(size / 2 + r * Math.sin(angle)).toFixed(2)} ${(size / 2 - r * Math.cos(angle)).toFixed(2)}`
  const circle = (r: number) => `M${at(r, 0)}A${r} ${r} 0 1 1 ${at(r, Math.PI)}A${r} ${r} 0 1 1 ${at(r, 0)}Z`
  const edge = size / 2 - 0.5
  const wide = Math.min(8, Math.max(2.5, size * 0.09))
  const turn = (2 * Math.PI) / of.length
  const gap = Math.min(2.5, turn * edge * 0.3)
  return of.map((state, n) => {
    // An outline has half its strength outside its shape, on every side. What did
    // not run is only thinner, and as long as the others.
    const stroke = state === 'waiting' ? 0.5 : 0
    const thin = state === 'notRun' ? wide * 0.35 : stroke
    const [r1, r0] = [edge - thin, edge - wide + thin]
    // The gap is as wide inside as outside, but leaves every part some length.
    const span = (r: number): [number, number] => {
      const cut = Math.min((gap / 2 + stroke) / r, turn * 0.35)
      return [n * turn + cut, (n + 1) * turn - cut]
    }
    const [outer, inner] = [span(r1), span(r0)]
    if (of.length === 1) return { state, d: circle(r1) + circle(r0), outer, inner }
    const large = outer[1] - outer[0] > Math.PI ? 1 : 0
    return { state, d: `M${at(r1, outer[0])}A${r1} ${r1} 0 ${large} 1 ${at(r1, outer[1])}L${at(r0, inner[1])}A${r0} ${r0} 0 ${large} 0 ${at(r0, inner[0])}Z`, outer, inner }
  })
}

export interface JobRow {
  id: number
  name: string
  stage: string
  mark: Mark
  word: string
  time: string
  // url is its log on GitLab.
  url?: string
}

// jobURL is built from the pipeline's address, which comes from GitLab's API: a
// made-up job event cannot place a link in the Desk.
function jobURL(pipeline: string | undefined, id: number): string | undefined {
  const url = safeURL(pipeline)
  const at = url?.indexOf('/-/') ?? -1
  return at < 0 ? undefined : `${url!.slice(0, at)}/-/jobs/${id}`
}

function timeOf(j: CIJob, now: number): string {
  const end = j.state === 'Running' ? now : Date.parse(j.finishedAt ?? '')
  const sec = (end - Date.parse(j.startedAt ?? '')) / 1000
  if (Number.isNaN(sec)) return ''
  return `${j.state === 'Running' ? 'for ' : ''}${durationShort(Math.max(1, sec))}`
}

// jobRows are the rows of a pipeline's list, and how many more jobs it has.
export function jobRows({ url, jobs }: MapPipelineJobs, now: number): { rows: JobRow[]; more: number } {
  const rows = (jobs.items ?? []).map((j) => {
    const { mark, word } = states[j.state] ?? { mark: 'wait' as const, word: j.state }
    return { id: j.id, name: j.name, stage: j.stage ?? '', mark, word, time: timeOf(j, now), url: jobURL(url, j.id) }
  })
  return { rows, more: Math.max(0, totalOf(jobs) - rows.length) }
}

// pipelinesOf are the pipelines of an issue with their jobs: those of its card,
// which the stream keeps current, else those stored with its task. There they
// count only for what was pushed last and for the pipeline beside them.
export function pipelinesOf(card: Pick<MapCard, 'pipelines'>, task?: Pick<Task, 'status'>): MapPipelineJobs[] {
  if (card.pipelines?.length) return card.pipelines
  const { ci, run } = task?.status ?? {}
  if (!ci || (run?.pushedSHA && run.pushedSHA !== ci.sha)) return []
  return [{ ...ci, project: undefined }, ...(ci.companions ?? [])].flatMap(({ project, pipelineID, pipelineURL, jobs }) =>
    jobs && jobs.pipelineID === pipelineID && totalOf(jobs) ? [{ project, url: pipelineURL, jobs }] : [],
  )
}
