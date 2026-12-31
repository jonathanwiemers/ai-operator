import type { MilestoneState, ProjectState, QueueEntry, StateRun, StateWait, WorkState } from './generated/views.ts'
import { actionText, lower, since, until, type Shown } from './workState.ts'

export { shownState, stateColor } from './workState.ts'

// The one line that says what a project or a milestone does
// (docs/contributing/web-ui.md, "Project state"), for the sidebar, the Overview,
// the page headers and the In progress table alike. It names the issue it is
// about; the line of an issue is workLine in workState.ts, which also has the
// colours.

const ref = (x: { issueIID?: number; milestoneIID?: number }) => (x.issueIID ? `#${x.issueIID}` : x.milestoneIID ? `%${x.milestoneIID}` : '')
const on = (x: { issueIID?: number; milestoneIID?: number }) => (ref(x) ? ` on ${ref(x)}` : '')

function runText(r: StateRun, now: number): string {
  const time = since(r.since, now)
  if (r.state === 'working') return `${r.issueIID ? 'Working on' : 'Planning'} ${ref(r)}${time}`
  const what = r.command ? `one command${time}${on(r)}` : `${ref(r)}${time}`
  return r.state === 'slow' ? `Slow: ${what}` : `Overdue: ${what} · ${actionText(r, now)}`
}

function waitText(w: StateWait, now: number): string {
  const time = since(w.since, now)
  const end = until(w.until, now)
  const milestone = w.milestoneIID ? `%${w.milestoneIID}` : 'loose issues'
  switch (w.kind) {
    case 'usageLimit':
      return `: usage limit${end}`
    case 'gitlabLimit':
      return `: GitLab limit${end}`
    case 'budget':
      return `: budget used${on(w)}`
    case 'retry':
      return `: out of memory${on(w)}, starts again`
    case 'suspended':
      return ': project suspended'
    case 'pause':
      return `: ${milestone} paused${time}`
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
export function stateLine(s: Shown, now: number): string {
  const run = s.run && runText(s.run, now) + ((s.runs ?? 0) > 1 ? ` · ${s.runs} runs` : '')
  if (s.state === 'needsYou') {
    const n = s.needs
    const what = run ? lower(run) : n && (ref(n) + since(n.since, now)).trim()
    return `Needs you: ${n?.count ?? 0}${what ? ` · ${what}` : ''}`
  }
  if (run) return run
  if (s.wait?.kind === 'ci') return `In CI${ref(s.wait) ? `: ${ref(s.wait)}` : ''}${since(s.wait.since, now)}`
  return s.wait ? `Waiting${waitText(s.wait, now)}` : 'Idle'
}

// milestoneLine is the running milestone's progress, "" without one.
export function milestoneLine({ milestone: m }: Pick<ProjectState, 'milestone'>): string {
  if (!m) return ''
  return `${m.merged} of ${m.total} merged${m.next ? ` · ${m.next} next` : ''}`
}

// rowWork is what a milestone's row says under its title, and its card on the
// map. Nothing while it
// waits for its turn, and a paused one only what needs you or still runs: its
// badge says the rest.
export function rowWork(state: QueueEntry['state'] | MilestoneState, work: WorkState | undefined): WorkState | undefined {
  if (work?.wait?.kind === 'milestone') return undefined
  return state === 'paused' && work?.state !== 'needsYou' && !work?.run ? undefined : work
}
