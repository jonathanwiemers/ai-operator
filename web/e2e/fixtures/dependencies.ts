import type { DependenciesView } from '../../src/generated/views'
import { ago } from './clock'

const mrURL = (project: string, mr: number) => `https://gitlab.example.com/team-a/${project}/-/merge_requests/${mr}`

// GET /api/v1/dependencies: two enabled projects, shop (the caller owns it)
// and bloop (owned by ada and bob), with a verdict of each kind.
export const dependencies: DependenciesView = {
  projects: [
    { namespace: 'team-a', name: 'bloop', lastCheck: ago(20), ownerSubjects: ['ada', 'bob'], checkNow: false, canAct: false, canPlan: false, needsQueue: false, chatOff: false },
    { namespace: 'team-a', name: 'shop', lastCheck: ago(5), ownerSubjects: ['jo'], checkNow: true, canAct: true, canPlan: true, needsQueue: false, chatOff: false },
  ],
  rows: [
    {
      namespace: 'team-a',
      project: 'shop',
      projectPath: 'team-a/shop',
      mr: 45,
      title: 'Update dependency vite to v8',
      author: 'renovate-bot',
      webURL: mrURL('shop', 45),
      state: 'assessed',
      verdict: 'harmless',
      pipelineStatus: 'success',
      assessedAt: ago(30),
      costUSD: '0.42',
      answers: { sense: 'Yes, a minor release.', behaviour: 'Harmless.', feasibility: 'No other bumps.' },
      estimatedLines: 0,
    },
    {
      namespace: 'team-a',
      project: 'bloop',
      projectPath: 'team-a/bloop',
      mr: 12,
      title: 'Update dependency zod to v4',
      author: 'renovate-bot',
      webURL: mrURL('bloop', 12),
      state: 'assessed',
      verdict: 'risky',
      reason: 'zod 4 changes the error API that 14 call sites use.',
      pipelineStatus: 'failed',
      assessedAt: ago(60),
      costUSD: '0.87',
      answers: { sense: 'Yes.', behaviour: 'Error messages change.', feasibility: 'Needs @hookform/resolvers too.' },
      extraBumps: [{ name: '@hookform/resolvers', from: '3.9.0', to: '5.0.1', mr: 13 }],
      noteID: 9001,
      headSHA: 'b2c3d4e5f6a7b8c9',
      assessedSHA: 'a1b2c3d4e5f6a7b8',
      estimatedLines: 180,
    },
    {
      namespace: 'team-a',
      project: 'shop',
      projectPath: 'team-a/shop',
      mr: 46,
      title: 'Update dependency typescript to v6',
      author: 'renovate-bot',
      webURL: mrURL('shop', 46),
      state: 'pending',
      pipelineStatus: 'running',
      headSeenAt: ago(3),
    },
    {
      namespace: 'team-a',
      project: 'bloop',
      projectPath: 'team-a/bloop',
      mr: 13,
      title: 'Update dependency @hookform/resolvers to v5',
      author: 'renovate-bot',
      webURL: mrURL('bloop', 13),
      state: 'assessed',
      verdict: 'sameBehaviour',
      pipelineStatus: 'success',
      assessedAt: ago(90),
      costUSD: '0.31',
      estimatedLines: 12,
    },
  ],
}

// handedOver: shop's merge requests in each handover state (planned with
// and without its milestone, merged through one, merged by itself, closed on
// GitLab without a name), and a Risky one of bloop the caller may not act on.
const shopRow = (mr: number, over: Partial<DependenciesView['rows'][number]>): DependenciesView['rows'][number] => ({
  namespace: 'team-a',
  project: 'shop',
  projectPath: 'team-a/shop',
  mr,
  title: `Update dependency ${mr}`,
  author: 'renovate-bot',
  webURL: mrURL('shop', mr),
  state: 'assessed',
  verdict: 'harmless',
  assessedAt: ago(30),
  ...over,
})
export const handedOver: DependenciesView = {
  projects: dependencies.projects,
  rows: [
    shopRow(47, { title: 'Update dependency react to v20', verdict: 'risky', handover: 'waiting', waitingReason: 'React 20 drops the legacy context API.' }),
    shopRow(45, { handover: 'queued', issue: 81, acceptedBy: 'jo' }),
    shopRow(44, { state: 'left', handover: 'merged', landedMR: 90 }),
    shopRow(43, { state: 'left', handover: 'closed', closedBy: 'jo' }),
    shopRow(42, { state: 'left', handover: 'superseded', landedMR: 90 }),
    shopRow(41, { verdict: 'risky', handover: 'planned', plan: 'plan-ts' }),
    shopRow(40, { verdict: 'risky', handover: 'planned', plan: 'plan-node', milestone: 7 }),
    shopRow(39, { state: 'left', handover: 'merged', milestone: 6 }),
    shopRow(38, { state: 'left', leftAt: ago(60), handover: 'merged', landedMR: 38 }),
    shopRow(37, { state: 'left', leftAt: ago(60), handover: 'closed' }),
    { ...dependencies.rows[1]!, handover: 'waiting', waitingReason: 'zod 4 changes the error API.' },
  ],
}

// queueOff: shop with the loose issues queue off, so nothing is handed over.
export const queueOff: DependenciesView = {
  projects: dependencies.projects.map((p) => (p.name === 'shop' ? { ...p, needsQueue: true } : p)),
  rows: [shopRow(47, { verdict: 'risky', waitingReason: 'Fixing and merging needs the loose issues queue' })],
}

// chatOff: shop with agents.chat: false, so Check now and the row actions
// are off and the tab says why.
export const chatOff: DependenciesView = {
  ...dependencies,
  projects: dependencies.projects.map((p) => (p.name === 'shop' ? { ...p, checkNow: false, canAct: false, chatOff: true } : p)),
}
