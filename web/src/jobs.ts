import { cost, plural, type Tone } from './format.ts'
import type { JobApp, JobDetail, JobFigures, JobRow, JobsView } from './generated/views'

// The words and the paging of the Jobs page (views/Jobs.vue). Pure, for
// node --test. An unknown cost is never $0.

export const jobsGuide = 'https://github.com/jonathanwiemers/ai-operator/blob/main/docs/guides/run-jobs-from-your-app.md'

// usd is a known cost in the Desk's money format.
export const usd = (n: number): string => cost(String(n))

type JobState = JobRow['state']
const states: Record<JobState, { label: string; tone: Tone }> = {
  waiting: { label: 'Waiting', tone: 'info' },
  running: { label: 'Running', tone: 'progress' },
  succeeded: { label: 'Succeeded', tone: 'success' },
  failed: { label: 'Failed', tone: 'danger' },
  cancelled: { label: 'Cancelled', tone: 'neutral' },
}
export const jobBadge = (j: Pick<JobRow, 'state'>) => states[j.state]

export const stateItems = [{ label: 'All states', value: 'all' }, ...Object.entries(states).map(([value, s]) => ({ label: s.label, value }))]

// stateFromQuery is ?state=, '' for all and for an unknown one.
export const stateFromQuery = (q: unknown): JobState | '' => (typeof q === 'string' && Object.hasOwn(states, q) ? (q as JobState) : '')

// appName is a client's name as a word of a sentence: "Art".
export const appName = (client: string): string => client.charAt(0).toUpperCase() + client.slice(1)

// jobTitle is the app's title of a job, or else a name made of the app and the
// start of its UID: without a title, and for who is no owner.
export const jobTitle = (j: Pick<JobRow, 'title' | 'client' | 'uid'>): string => j.title || `${appName(j.client)} job ${j.uid.slice(0, 8)}`

// jobSpan is a span as "45 s", "1 min 20 s" or "1 h 5 min": jobs are short.
export function jobSpan(ms: number): string {
  const sec = Math.max(0, Math.round(ms / 1000))
  const [h, min, s] = [Math.floor(sec / 3600), Math.floor(sec / 60) % 60, sec % 60]
  const parts = h ? [`${h} h`, min && `${min} min`] : min ? [`${min} min`, s && `${s} s`] : [`${s} s`]
  return parts.filter(Boolean).join(' ')
}

// jobDuration is how long a job ran, or has been running at now; '' for one
// that never started.
export function jobDuration(j: Pick<JobRow, 'startedAt' | 'finishedAt'>, now: number): string {
  return j.startedAt ? jobSpan((j.finishedAt ? Date.parse(j.finishedAt) : now) - Date.parse(j.startedAt)) : ''
}

// jobCost is a job's cost in words, '' while nothing is to be said: it has not
// ended, or never started.
export function jobCost(j: Pick<JobRow, 'costUSD' | 'finishedAt' | 'startedAt'>): string {
  if (j.costUSD !== undefined) return usd(j.costUSD)
  return j.finishedAt && j.startedAt ? 'Cost unknown' : ''
}

// figuresText sums an app's jobs: "12 jobs · $1.84, 1 of unknown cost".
export function figuresText(f: JobFigures): string {
  if (!f.jobs) return 'No jobs'
  const unknown = f.costUnknown ? `, ${f.costUnknown} of unknown cost` : ''
  return `${f.jobs} ${plural(f.jobs, 'job')} · ${usd(f.costUSD)}${unknown}`
}

// slotsText is what an app's jobs do now: "1 of 3 running · 2 waiting".
export const slotsText = (a: Pick<JobApp, 'running' | 'slots' | 'waiting'>): string =>
  `${a.running} of ${a.slots} running${a.waiting ? ` · ${a.waiting} waiting` : ''}`

// toolName is a tool without the MCP server in front: the job has only one.
export const toolName = (name: string): string => name.replace(/^mcp__.+?__/, '')

export function callbackText(j: Pick<JobDetail, 'callback' | 'finishedAt'>): string {
  if (!j.callback) return j.finishedAt ? 'None' : 'After the end, if the app asked for one'
  return { pending: 'Not delivered yet', delivered: 'Delivered', failed: 'Failed' }[j.callback]
}

// promptNote says why there are no instructions to read.
export function promptNote(j: Pick<JobRow, 'owner'>): string {
  return j.owner
    ? 'The instructions are gone. They are never stored, and can be read until 24 hours after the end of a job.'
    : "The title, the instructions and the messages of a job are for the project's owners."
}

export const historyNotes: Record<Exclude<JobsView['history'], 'on'>, string> = {
  off: 'Without a database, jobs are not kept. This list has those of the last 24 hours.',
  down: 'The history cannot be read right now. This list has only jobs of the last 24 hours.',
}

// loadJobs reads pages as one view until it has at least that many jobs. A
// reload reads again all that are shown. A job that ends between two reads
// stays one job.
export async function loadJobs(read: (before?: string) => Promise<JobsView>, least: number): Promise<JobsView> {
  let page = await read()
  const out = { ...page }
  while (page.next && out.jobs.length < least) {
    page = await read(page.next)
    const seen = new Set(out.jobs.map((j) => j.uid))
    out.jobs = [...out.jobs, ...page.jobs.filter((j) => !seen.has(j.uid))]
    out.next = page.next
    // The history failed on a later page: the list is cut off here.
    if (page.history !== 'on') out.history = page.history
  }
  return out
}
