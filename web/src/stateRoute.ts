import type { ProjectState } from './generated/views.ts'

interface StateRoute {
  name: 'stream-project' | 'stream-milestone' | 'task'
  params: Record<string, string>
  query?: Record<string, string>
  hash?: string
}

// stateRoute is where the state's line leads: to what needs you in the
// project's Cockpit, to the task of a run you can restart, else to the issue
// or milestone it names; null without one.
export function stateRoute(namespace: string, name: string, s: ProjectState): StateRoute | null {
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
