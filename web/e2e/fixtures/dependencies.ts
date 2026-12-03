import type { DependenciesView } from '../../src/generated/views'
import { ago } from './clock'

const mrURL = (project: string, mr: number) => `https://gitlab.example.com/team-a/${project}/-/merge_requests/${mr}`

// GET /api/v1/dependencies: two enabled projects, shop (the caller owns it)
// and bloop (owned by ada and bob), with a verdict of each kind.
export const dependencies: DependenciesView = {
  projects: [
    { namespace: 'team-a', name: 'bloop', lastCheck: ago(20), ownerSubjects: ['ada', 'bob'], checkNow: false, canAct: false, needsQueue: false },
    { namespace: 'team-a', name: 'shop', lastCheck: ago(5), ownerSubjects: ['jo'], checkNow: true, canAct: true, needsQueue: false },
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
