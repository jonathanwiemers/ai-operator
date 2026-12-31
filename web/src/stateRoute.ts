import type { ProjectState, WorkState } from './generated/views.ts'
import type { Shown } from './workState.ts'

interface StateRoute {
  name: 'stream-project' | 'stream-milestone' | 'task'
  params: Record<string, string>
  query?: Record<string, string>
  hash?: string
}

// IssueRef is an issue in a list: milestone is the IID of its milestone, unset
// for a loose issue, and task the name of its task.
export interface IssueRef {
  namespace: string
  name: string
  issue: number
  milestone?: number
  task?: string
}

// workRoute is where an issue's line leads: to where you answer what needs
// you, else to its task page; null without a task.
export function workRoute(at: IssueRef, s: Pick<Shown<WorkState>, 'state'>): StateRoute | null {
  const params = { namespace: at.namespace, name: at.name }
  if (s.state === 'needsYou') {
    return at.milestone
      ? { name: 'stream-milestone', params: { ...params, iid: String(at.milestone) }, query: { tab: 'cockpit' }, hash: `#issue-${at.issue}` }
      : { name: 'stream-project', params, query: { tab: 'loose' }, hash: `#loose-${at.issue}` }
  }
  return at.task ? { name: 'task', params: { ...params, task: at.task } } : null
}

// stateRoute is where the state's line leads: to what needs you in the
// project's Cockpit, to the task of a run you can restart, else to the issue
// or milestone it names; null without one.
export function stateRoute(namespace: string, name: string, s: Shown<ProjectState>): StateRoute | null {
  const params = { namespace, name }
  if (s.state === 'needsYou') return { name: 'stream-project', params, query: { tab: 'cockpit' } }
  if (s.run?.action === 'restart') return { name: 'task', params: { ...params, task: s.run.task } }
  const at = s.run ?? s.wait
  if (!at) return null
  if (at.milestoneIID) {
    const to: StateRoute = { name: 'stream-milestone', params: { ...params, iid: String(at.milestoneIID) } }
    return at.issueIID ? { ...to, query: { tab: 'cockpit' }, hash: `#issue-${at.issueIID}` } : to
  }
  return at.issueIID ? { name: 'stream-project', params, query: { tab: 'loose' } } : null
}
