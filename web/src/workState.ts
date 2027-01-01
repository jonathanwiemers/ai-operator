import { SlowAfter, type ProjectState, type StateRun, type StateWait, type WorkHeld, type WorkState } from './generated/views.ts'
import { clockTime, durationShort, plural, type Tone } from './format.ts'

// The words and colours of what goes on in a project, a milestone, an issue or
// an agent, in every place of the Desk (docs/contributing/web-ui.md, "Project
// state"). The UI server works the state out; times come from now, so they
// count up without a request. No line names a command. A project's and a
// milestone's line is stateLine in projectState.ts, an issue's is here.

// inCI is the state of what waits for its pipeline: something works on it, only
// not an agent. The server says "waiting" with the wait "ci"; shownState names it.
export type StateKind = ProjectState['state'] | WorkState['state'] | 'inCI'

// Shown is a state as shownState gives it.
export type Shown<T extends ProjectState | WorkState = ProjectState | WorkState> = T extends unknown ? Omit<T, 'state'> & { state: T['state'] | 'inCI' } : never

export const stateWord: Record<StateKind, string> = {
  needsYou: 'Needs you',
  overdue: 'Overdue',
  slow: 'Slow',
  working: 'Working',
  inCI: 'In CI',
  waiting: 'Waiting',
  failed: 'Failed',
  idle: 'Idle',
}

// One meaning per colour: purple works, in an agent or in CI, green is
// done, red is overdue or failed, grey waits or does nothing, and orange needs you, nothing else.
export const stateColor = {
  needsYou: 'warning',
  overdue: 'danger',
  slow: 'progress',
  working: 'progress',
  inCI: 'progress',
  waiting: 'neutral',
  failed: 'danger',
  idle: 'neutral',
} as const satisfies Record<StateKind, Tone>

// stateDot is the class of a state's dot, next to its word. The kit's
// "warning" is the colour of text and its "secondary" that of the focus ring.
export const stateDot: Record<StateKind, string> = {
  needsYou: 'bg-(--accent-2)',
  overdue: 'bg-(--tone-danger-fg)',
  slow: 'bg-(--tone-progress-fg)',
  working: 'bg-(--tone-progress-fg)',
  inCI: 'bg-(--tone-progress-fg)',
  waiting: 'bg-(--tone-muted-fg)',
  failed: 'bg-(--tone-danger-fg)',
  idle: 'bg-(--tone-muted-fg)',
}

const age = (at: string, now: number) => Math.max(0, (now - Date.parse(at)) / 1000)
export const capital = (s: string) => s.charAt(0).toUpperCase() + s.slice(1)
export const lower = (s: string) => s.charAt(0).toLowerCase() + s.slice(1)

// since is " for 12m", "" without a time.
export const since = (at: string | undefined, now: number) => (at ? ` for ${durationShort(age(at, now))}` : '')
export const until = (at: string | undefined, now: number) => (at && Date.parse(at) > now ? ` until ${clockTime(at, now)}` : '')

// isSlow: a command that started at since is slow at now, as the server says.
export const isSlow = (at: string | undefined, now: number) => !!at && now - Date.parse(at) > SlowAfter / 1e6

// shownState is s at now: a run whose command passed the 10 minutes since the
// last load takes the line over, without a request. What only waits for its
// pipeline is in CI.
export function shownState(s: ProjectState | Shown<ProjectState>, now: number): Shown<ProjectState>
export function shownState(s: WorkState | Shown<WorkState>, now: number): Shown<WorkState>
export function shownState(s: ProjectState | WorkState | Shown, now: number): Shown {
  const slow = s.nextSlow && isSlow(s.nextSlow.since, now) ? { state: s.state === 'working' ? 'slow' : s.state, run: s.nextSlow, nextSlow: undefined } : {}
  const ci = s.state === 'waiting' && s.wait?.kind === 'ci' ? { state: 'inCI' } : {}
  return { ...s, ...ci, ...slow } as Shown
}

// stepWords: the runner's step label ("3 run implementer, step 2", "5 fix
// round 1") in words. A step without words of its own shows its name.
const stepWordList: [RegExp, string][] = [
  [/^run implementer/, 'implementing'],
  [/^fix round/, 'fixing review findings'],
  [/^(review round|request review)/, 'reviewing'],
  [/^read failed CI jobs/, 'fixing CI'],
  [/^start pipeline/, 'starting CI'],
  [/^(clone|fetch) repository|^prepare /, 'preparing'],
  [/^(commit|push)/, 'pushing'],
  [/^(open|find|mark|link) .*merge request|^mark (ready|draft)/, 'updating the merge request'],
  [/^(merge|conclude merge)/, 'merging'],
  [/^save checkpoint/, 'saving a checkpoint'],
  [/^read /, 'reading'],
]

export function stepWords(label: string | undefined): string {
  const name = (label ?? '').replace(/^\d+\s+/, '').trim()
  if (!name) return 'starting'
  for (const [re, words] of stepWordList) if (re.test(name)) return words
  return name
}

// activeText is the last sign of progress, "active 20s ago"; without one (an
// older agent image) how long the step takes, "" when that is not known.
export function activeText(r: Pick<StateRun, 'progressAt' | 'stepSince'>, now: number): string {
  if (!r.progressAt) return since(r.stepSince, now).trim()
  const s = age(r.progressAt, now)
  return `active ${s < 60 ? `${Math.floor(s)}s` : durationShort(s)} ago`
}

// actionText is what happens about an overdue run.
export function actionText(r: Pick<StateRun, 'action' | 'looksAt'>, now: number): string {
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

const join = (...parts: string[]) => parts.filter(Boolean).join(' · ')

// runLine is the line of a run next to its word.
function runLine(r: StateRun, now: number): string {
  const time = since(r.since, now)
  if (r.state === 'working') {
    const step = join(stepWords(r.step), activeText(r, now))
    // Without a sign of progress the time is the step's: no dot between them.
    return join(time.trim(), r.progressAt ? step : step.replace(' · ', ' '))
  }
  const what = r.command ? `one command${time}` : time.trim()
  return join(what, r.state === 'slow' ? activeText({ progressAt: r.progressAt }, now) : actionText(r, now))
}

// fixedLine is how far the pipeline of a held issue is whose cause is fixed.
// jobs are those the view knows itself, else the wait has them.
export function fixedLine(w: StateWait | undefined, jobs?: { done: number; total: number }): string {
  const { done = 0, total = 0 } = jobs?.total ? jobs : (w ?? {})
  if (total) return `Fixed, ${done} of ${total} ${plural(total, 'job')} done`
  return w?.started ? 'Fixed, the pipeline runs' : 'Fixed, waits for its pipeline'
}

// heldWords are the details next to fixedLine: what happens next, and for how
// long and why the issue was held. That time ended with the fix. The reason is
// untrusted.
export const mergesItself = 'Merges by itself when green'
export function wasHeld({ since: from, fixedAt, reason }: WorkHeld): string {
  const time = from && fixedAt ? ` for ${durationShort(Math.max(0, (Date.parse(fixedAt) - Date.parse(from)) / 1000))}` : ''
  return `Was held${time}${reason ? `: ${reason}` : ''}`
}

function waitLine(w: StateWait, now: number): string {
  const time = since(w.since, now)
  switch (w.kind) {
    case 'usageLimit':
      return `usage limit${until(w.until, now)}`
    case 'gitlabLimit':
      return `GitLab limit${until(w.until, now)}`
    case 'budget':
      return `budget used${time}`
    case 'retry':
      return 'out of memory, starts again'
    case 'suspended':
      return w.issueIID ? 'task suspended' : 'project suspended'
    case 'pause':
      return `${w.milestoneIID ? 'milestone' : 'queue'} paused${time}`
    case 'ci':
      return time.trim()
    case 'hold':
      return `held${time}`
    case 'slot':
      return `no free slot${time}`
    case 'merge':
      return `ready to merge${time}`
    case 'review':
      return 'review of the merge request'
    case 'dependency':
      return `after #${w.behindIID}`
    case 'milestone':
      return `after %${w.behindIID}`
  }
  return 'the next check'
}

const failures: Record<NonNullable<WorkState['failed']>['kind'], string> = {
  run: 'the last run failed',
  blocked: 'stopped at a safety limit',
  problem: 'the last run ended with an open problem',
}

function line(s: Shown<WorkState>, now: number): string {
  if (s.state === 'needsYou') {
    const n = s.needs?.count ?? 0
    const r = s.run
    const run = r && (r.state === 'working' ? `working${since(r.since, now)}` : `${r.state}: ${runLine(r, now)}`)
    return join(`${n} ${plural(n, 'item')} in the Inbox${since(s.needs?.since, now)}`, run ?? '')
  }
  if (s.failed) return `${failures[s.failed.kind]}${s.failed.since ? ` ${durationShort(age(s.failed.since, now))} ago` : ''}`
  if (s.run) return runLine(s.run, now)
  if (s.held) return lower(fixedLine(s.wait))
  return s.wait ? waitLine(s.wait, now) : ''
}

// workLine is the line next to the badge of an issue's state s, which
// shownState gave: it does not repeat the badge's word.
export const workLine = (s: Shown<WorkState>, now: number): string => capital(line(s, now))

// workText is the same line without a badge: the word comes first.
export function workText(s: Shown<WorkState>, now: number): string {
  const rest = line(s, now)
  const word = stateWord[s.state]
  if (!rest) return word
  return rest.startsWith('for ') ? `${word} ${rest}` : `${word}: ${rest}`
}
