import { SlowAfter, type ProjectState, type StateRun, type StateWait } from './generated/views.ts'
import { clockTime, durationShort } from './format.ts'

// The one line that says what a project does (docs/contributing/web-ui.md,
// "Project state"): the UI server works the state out, this builds the words,
// for the sidebar, the Overview and the page headers alike. Times come from
// now, so they count up without a request. No line names a command.

type Kind = ProjectState['state']

// The dot's colour; the word stands next to it.
export const stateColor = { needsYou: 'warning', overdue: 'error', slow: 'warning', working: 'info', waiting: 'neutral', idle: 'success' } as const satisfies Record<Kind, string>

const since = (at: string | undefined, now: number) => (at ? ` for ${durationShort(Math.max(0, (now - Date.parse(at)) / 1000))}` : '')
const ref = (x: { issueIID?: number; milestoneIID?: number }) => (x.issueIID ? `#${x.issueIID}` : x.milestoneIID ? `%${x.milestoneIID}` : '')
const on = (x: { issueIID?: number; milestoneIID?: number }) => (ref(x) ? ` on ${ref(x)}` : '')

// isSlow: a command that started at since is slow at now, as the server says.
export const isSlow = (at: string | undefined, now: number) => !!at && now - Date.parse(at) > SlowAfter / 1e6

// shownState is s at now: a run whose command passed the 10 minutes since the
// last load takes the line over, without a request.
export function shownState(s: ProjectState, now: number): ProjectState {
  if (!s.nextSlow || !isSlow(s.nextSlow.since, now)) return s
  return { ...s, state: s.state === 'working' ? 'slow' : s.state, run: s.nextSlow, nextSlow: undefined }
}

function actionText(r: StateRun, now: number): string {
  switch (r.action) {
    case 'again':
      return `the pilot looks again at ${clockTime(r.looksAt, now)}`
    case 'restarts':
      return 'the pilot restarts it'
    case 'left':
      return 'the pilot leaves it running'
    case 'restart':
      return 'restart it on the task page'
  }
  return 'the pilot looks at it'
}

function runText(r: StateRun, now: number): string {
  const time = since(r.since, now)
  if (r.state === 'working') return `${r.issueIID ? 'Working on' : 'Planning'} ${ref(r)}${time}`
  const what = r.command ? `one command${time}${on(r)}` : `${ref(r)}${time}`
  return r.state === 'slow' ? `Slow: ${what}` : `Overdue: ${what} · ${actionText(r, now)}`
}

function waitText(w: StateWait, now: number): string {
  const time = since(w.since, now)
  const until = w.until && Date.parse(w.until) > now ? ` until ${clockTime(w.until, now)}` : ''
  const milestone = w.milestoneIID ? `%${w.milestoneIID}` : 'loose issues'
  switch (w.kind) {
    case 'usageLimit':
      return `: usage limit${until}`
    case 'gitlabLimit':
      return `: GitLab limit${until}`
    case 'budget':
      return `: budget used${on(w)}`
    case 'retry':
      return `: out of memory${on(w)}, starts again`
    case 'suspended':
      return ': project suspended'
    case 'pause':
      return `: ${milestone} paused${time}`
    case 'ci':
      return ` for CI${on(w)}${time}`
    case 'hold':
      return `: ${ref(w)} held${time}`
    case 'slot':
      return ` for a free slot${on(w)}${time}`
    case 'milestone':
      return `: ${milestone} comes after %${w.behindIID}`
  }
  return ` for the next check${on(w)}`
}

// stateLine is the line of s, which shownState gave.
export function stateLine(s: ProjectState, now: number): string {
  const run = s.run && runText(s.run, now) + ((s.runs ?? 0) > 1 ? ` · ${s.runs} runs` : '')
  if (s.state === 'needsYou') {
    const n = s.needs
    const what = run ? run[0]!.toLowerCase() + run.slice(1) : n && (ref(n) + since(n.since, now)).trim()
    return `Needs you: ${n?.count ?? 0}${what ? ` · ${what}` : ''}`
  }
  if (run) return run
  return s.wait ? `Waiting${waitText(s.wait, now)}` : 'Idle'
}

// milestoneLine is the running milestone's progress, "" without one.
export function milestoneLine({ milestone: m }: ProjectState): string {
  if (!m) return ''
  return `${m.merged} of ${m.total} merged${m.next ? ` · ${m.next} next` : ''}`
}
