import type { MilestoneView, PlanView, TaskResponse } from '../../src/generated/views'
import { ago, cost } from './clock'
import { createdPlan } from './plans'
import { paymentsMilestone } from './stream'
import { implementTask, refundsResponse, shopURL } from './task'

// What the pages of the live map load for the cards of the fixture map: #280 is
// merged, #281 asks, #282 is at work after two review rounds, #283 and #284 wait.
const m14 = { iid: 14, title: 'Payment providers' }
const sha = '4f1c9e2a7b3d5f60812a4c6e8b0d2f4a6c8e0b1d'
const brief = {
  goal: 'The shop shows **every payment**, whichever provider took it.',
  acceptance: ['One list with the payments of all providers', 'Each row links to its order', 'A payment that failed says why'],
  acceptanceLeftOut: 2,
}
const saved = { goal: 'An order knows its provider.', acceptance: ['The provider is saved'] }

export const task282 = implementTask(282, 'Show every payment in one list', m14, 'working', {
  phase: 'Running',
  run: {
    runCount: 2,
    currentStep: 'reviewing',
    brief,
    change: { what: 'Adds `PaymentList` and its endpoint.', why: 'Support had to look in **three places**.' },
    mergeRequestIID: 92,
    mergeRequestURL: `${shopURL}/-/merge_requests/92`,
    pushedSHA: sha,
    reviewRounds: [
      { run: 1, round: 1, at: ago(60), blocking: 1, other: 1, reviewers: 3 },
      { run: 2, round: 1, at: ago(20), other: 3, reviewers: 3 },
    ],
    reviewFindings: [
      { run: 1, round: 1, at: ago(60), reviewer: 'bugbot', severity: 'major', blocking: true, title: 'The list leaves out refunds', file: 'internal/payments/list.go', line: 41 },
      { run: 1, round: 1, at: ago(60), reviewer: 'style', severity: 'nit', title: 'A name that says less', file: 'internal/payments/list.go', line: 12 },
      { run: 2, round: 1, at: ago(20), reviewer: 'style', severity: 'nit', title: 'A name that says less', file: 'internal/payments/list.go', line: 12 },
    ],
  },
  ci: { sha, state: 'Failed', pipelineURL: `${shopURL}/-/pipelines/7002`, failedJobs: ['test:payments'] },
})
export const response282: TaskResponse = { ...refundsResponse, task: task282, prompts: [], cost: cost('1.75', 310_000) }
const task280 = implementTask(280, 'Save the provider with the order', m14, 'review', { phase: 'Idle', run: { runCount: 1, change: { what: 'Orders keep the name of their provider.', why: 'The list needs it.' }, brief: saved } })

const base = paymentsMilestone.issues[0]!
export const milestone14: MilestoneView = {
  ...paymentsMilestone,
  title: m14.title,
  issues: [
    { ...base, iid: 280, title: 'Save the provider with the order', mergeRequestIID: 90, mergeRequestURL: `${shopURL}/-/merge_requests/90`, mergedAt: ago(200), version: '2026.11.3' },
    { iid: 281, title: 'Support refunds through the payment provider', state: 'active' },
    { iid: 282, title: 'Show every payment in one list', state: 'active', task: task282.name },
    { iid: 283, title: 'Retry a failed payment once', state: 'pending' },
    { iid: 284, title: 'Explain the providers in the shop guide', state: 'pending' },
  ],
  tasks: [task280, task282],
  releases: [
    { ...paymentsMilestone.releases[0]!, afterIssue: 280, issues: [280] },
    { id: 2, by: 'planner', why: 'Support can use the list.', afterIssue: 283, state: 'Planned', issues: [], mergeRequests: [], decidedAt: ago(500) },
  ],
  spec: { ...paymentsMilestone.spec, status: { ...paymentsMilestone.spec.status, plan: [{ key: 'retry', iid: 283, title: 'Retry a failed payment once', dependsOn: [282], brief: { goal: 'One payment that fails is tried again.' } }] } },
}

export const loyalty: PlanView = {
  ...createdPlan('shop', 'loyalty', { message: 'Points for every order', title: 'Loyalty points' }),
  phase: 'Ready',
  drafts: [
    { key: 1, title: 'Collect points', revision: 1, companions: [], requirements: [], removed: [], draft: '# Collect points\n\nEvery order gives **points**.' },
    { key: 2, title: 'Pay with points', revision: 1, companions: [], requirements: [], removed: [], draft: '# Pay with points\n\nPoints pay a part.' },
  ],
  decisions: [
    { id: 'd1', title: 'How long points last', question: 'Do points **expire**?', options: ['Never', 'After a year'], recommended: 0, state: 'open', version: 1, decidedBy: 'agent', decidedAt: ago(5) },
    { id: 'd2', title: 'Who gets them', question: 'Do guests collect points?', options: ['No', 'Yes'], recommended: 0, state: 'open', version: 1, decidedBy: 'agent', decidedAt: ago(5) },
  ],
}

const shop = '/projects/team-a/shop'
export const answers: Record<string, unknown> = {
  [`${shop}/milestones/14`]: milestone14,
  [`${shop}/tasks/${task282.name}`]: response282,
  [`${shop}/plans/loyalty`]: loyalty,
  [`${shop}/plans/loyalty/chat`]: { messages: [] },
}
