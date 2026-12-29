import type { ProjectState, ProjectSummary } from '../../src/generated/views'
import { ago } from './clock'
import { projects } from './rail'

// One project in each state, with the line it shows at the fixtures' time.
const milestone = { iid: 12, title: 'Checkout without account', merged: 4, total: 9, next: 3 }
const run = { milestoneIID: 12, task: 'shop-277-implement', progressAt: ago(1) }

export const projectStates: { name: string; state: ProjectState; line: string }[] = [
  { name: 'asks', state: { state: 'needsYou', needs: { count: 1, issueIID: 31, since: ago(150) } }, line: 'Needs you: 1 · #31 for 2h 30m' },
  {
    name: 'hangs',
    state: { state: 'overdue', runs: 1, run: { ...run, state: 'overdue', issueIID: 32, since: ago(16), command: true, action: 'looks' } },
    line: 'Overdue: one command for 16m on #32 · the pilot looks at it',
  },
  { name: 'crawls', state: { state: 'slow', runs: 1, run: { ...run, state: 'slow', issueIID: 33, since: ago(12), command: true } }, line: 'Slow: one command for 12m on #33' },
  { name: 'builds', state: { state: 'working', runs: 1, run: { ...run, state: 'working', issueIID: 34, since: ago(112) }, milestone }, line: 'Working on #34 for 1h 52m' },
  { name: 'pushed', state: { state: 'waiting', wait: { kind: 'ci', issueIID: 35, milestoneIID: 12, since: ago(8) } }, line: 'Waiting for CI on #35 for 8m' },
  { name: 'rests', state: { state: 'idle' }, line: 'Idle' },
]

export const stateProjects: ProjectSummary[] = projectStates.map(({ name, state }) => ({ ...projects[1]!, namespace: 'team-a', name, suspend: false, state }))
