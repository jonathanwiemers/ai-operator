import type { PlanArea } from '../../src/generated/api'
import type { ChatPage, InboxItem, PlanAreasView, PlanListItem, PlanOverview, PlanView } from '../../src/generated/views'
import { ago } from './clock'

// GET /api/v1/plans?project=team-a/shop: one plan per kind of row, with a
// long title to check that rows wrap on a phone.
function plan(p: Partial<PlanListItem> & Pick<PlanListItem, 'name' | 'title' | 'phase' | 'lastActivityAt'>): PlanListItem {
  return {
    namespace: 'team-a',
    project: 'shop',
    createdBy: 'jo',
    createdAt: ago(60 * 24 * 3),
    spendUSD: '1.2',
    tokens: 120_000,
    budgetUSD: '5',
    budgetLimitUSD: '20',
    draftsTotal: 1,
    draftsCreated: 0,
    createdMilestones: [],
    permissions: { steer: true },
    ...p,
  }
}

const shopPlans: PlanListItem[] = [
  plan({ name: 'plan-guest', title: 'Guest checkout: confirmation mail and a receipt for every split shipment', phase: 'Working', lastActivityAt: ago(5) }),
  plan({ name: 'plan-broken', title: '', phase: 'Failed', lastActivityAt: ago(90) }),
  plan({
    name: 'plan-refunds',
    title: 'Refunds through the payment provider',
    phase: 'Created',
    lastActivityAt: ago(60 * 24),
    createdMilestoneIID: 14,
    createdMilestoneURL: 'https://gitlab.example.com/team-a/shop/-/milestones/14',
    draftsCreated: 1,
    createdMilestones: [{ iid: 14, url: 'https://gitlab.example.com/team-a/shop/-/milestones/14' }],
    milestone: { state: 'running', progress: { merged: 2, total: 4, open: 2 }, stored: false },
  }),
  plan({
    name: 'plan-search',
    title: 'Search: typo tolerance',
    phase: 'Created',
    lastActivityAt: ago(60 * 24 * 2),
    createdMilestoneIID: 15,
    createdMilestoneURL: 'https://gitlab.example.com/team-a/shop/-/milestones/15',
    draftsCreated: 1,
    createdMilestones: [{ iid: 15, url: 'https://gitlab.example.com/team-a/shop/-/milestones/15' }],
  }),
]

const shopPlanOverview: PlanOverview = {
  plans: shopPlans,
  projects: [{ namespace: 'team-a', name: 'shop', path: 'team-a/shop', steer: true }],
}

// GET /api/v1/plans without ?project: shop, a set child, a dormant entry of
// the set, its dormant entry under the name of shop (shown once, as shop)
// and a project the caller may only view (not offered on New plan).
const allPlanOverview: PlanOverview = {
  plans: shopPlans,
  projects: [
    ...shopPlanOverview.projects,
    { namespace: 'team-a', name: 'tools-pnpm', path: 'team-a/tools/pnpm', set: 'team-a-group', steer: true },
    { namespace: 'team-a', name: 'tools-foo', path: 'team-a/tools/foo', set: 'team-a-group', dormant: true, steer: true },
    { namespace: 'team-a', name: 'shop', path: 'team-a/shop', set: 'team-a-group', dormant: true, steer: true },
    { namespace: 'team-b', name: 'web', path: 'team-b/web', steer: false },
  ],
}

export const answerPlans = (q: URLSearchParams): PlanOverview => (q.get('project') ? shopPlanOverview : allPlanOverview)

// GET …/tools-foo/plans/plan-wait: a plan in the dormant set entry, waiting
// for the set to create its project (phase Starting with the message).
const waitPath = '/projects/team-a/tools-foo/plans/plan-wait'
const waitingPlan: PlanView = {
  ...plan({
    name: 'plan-wait',
    project: 'tools-foo',
    title: 'CSV export on the Metrics page',
    phase: 'Starting',
    message: 'Waiting for the project set to create the project',
    createdAt: ago(1),
    lastActivityAt: ago(1),
    spendUSD: '0',
    tokens: 0,
  }),
  drafts: [],
  decisions: [],
  decisionsPending: 0,
  webSources: [],
  companionProjects: [],
}
const waitingChat: ChatPage = { messages: [] }

// GET …/tools-foo/plans/plan-web: a plan whose chat looked things up on the
// web. Two Planner answers carry web sources (the newer one sources only),
// one owner question does not; 23 ranked webSources (more than a page).
// Titles and notes are untrusted: the asterisks must stay text, and the
// javascript: URL must not become a link.
export const webPath = '/projects/team-a/tools-foo/plans/plan-web'
const webPlan: PlanView = {
  ...plan({ name: 'plan-web', project: 'tools-foo', title: 'Rate limits for the public API', phase: 'Ready', lastActivityAt: ago(3) }),
  drafts: [],
  decisions: [],
  decisionsPending: 0,
  webSources: Array.from({ length: 23 }, (_, i) => ({
    url: `https://site${i + 1}.example.org/docs`,
    title: `Source ${i + 1}`,
    host: `site${i + 1}.example.org`,
    score: 30 - i,
    turns: i === 0 ? 1 : 2,
    best: [3, 2, 1, 0][i % 4]!,
    lastAt: ago(10 + i),
    usedFor: `Note ${i + 1}`,
  })),
  companionProjects: [],
}
const webChat: ChatPage = {
  messages: [
    { id: 1, at: ago(30), role: 'user', kind: 'message', authorName: 'Ada', state: 'answered', body: 'Which limits do others use?' },
    {
      id: 2,
      at: ago(28),
      role: 'agent',
      kind: 'message',
      replyTo: 1,
      body: 'First answer: most APIs use a token bucket.',
      web: {
        searches: ['api rate limit token bucket', 'retry-after header'],
        sources: [
          { url: 'https://checked.example.org/a', title: 'Checked page', host: 'checked.example.org', helpful: 1, usedFor: 'Read, not used', opened: true, by: 'web' },
          { url: 'https://rfc.example.org/6585', title: 'RFC 6585 **429**', host: 'rfc.example.org', helpful: 3, usedFor: 'Settled the status code', opened: true, by: 'web' },
          { url: 'https://snippet.example.org/s', title: 'Search snippet', host: 'snippet.example.org', helpful: 2, usedFor: 'Shaped the draft', opened: false },
          { url: 'https://own.example.org/p', title: 'Own lookup', host: 'own.example.org', helpful: 2, usedFor: 'Checked the header', opened: true, by: 'planner' },
          { url: 'https://unused.example.org/u', title: 'unused.example.org', host: 'unused.example.org', helpful: 0, opened: true, by: 'web' },
          { url: 'javascript:alert(1)', title: 'Not a link', host: '', helpful: 1, opened: false },
        ],
      },
    },
    { id: 3, at: ago(10), role: 'user', kind: 'message', authorName: 'Ada', state: 'answered', body: 'And per user?' },
    {
      id: 4,
      at: ago(8),
      role: 'agent',
      kind: 'message',
      replyTo: 3,
      body: 'Second answer: per user and per token.',
      web: { sources: [{ url: 'https://quota.example.org/q', title: 'Quotas', host: 'quota.example.org', helpful: 2, usedFor: 'Per-user quotas', opened: true, by: 'web' }] },
    },
  ],
}
// GET …/plans/areas of the New plan projects: shop offers areas (one without
// a description, one whose text must stay text), tools-foo has no areas
// file, and nobody can read tools-pnpm's file.
const areasFile = '.ai-operator/areas.yaml'
export const shopAreas: PlanArea[] = [
  { name: 'Checkout', description: 'Cart, payment and the confirmation mail', paths: ['src/checkout', 'mail/confirm.tmpl'] },
  { name: 'Search', description: 'Search box, typo tolerance and the results page', paths: ['src/search'] },
  { name: 'Refunds', paths: ['src/refunds'] },
  { name: 'Admin **tools**', description: 'Back office <b>reports</b> and exports', paths: ['admin/*'] },
]
const areasAPI: Record<string, PlanAreasView> = {
  '/projects/team-a/shop/plans/areas': { areas: shopAreas, file: areasFile, found: true, problems: [] },
  '/projects/team-a/tools-foo/plans/areas': { areas: [], file: areasFile, found: false, problems: [] },
  '/projects/team-a/tools-pnpm/plans/areas': { areas: [], file: areasFile, found: true, problems: [], warning: "yaml: line 7: did not find expected ',' or ']'" },
}

// createdPlan is the plan the fixture create (POST …/plans) answers, with
// the area of its body echoed as the server stores it.
export function createdPlan(project: string, name: string, body: { message: string; title?: string; area?: PlanArea }): PlanView {
  return {
    ...plan({ name, project, title: body.title ?? '', phase: 'Starting', lastActivityAt: ago(0), createdAt: ago(0), spendUSD: '0', tokens: 0 }),
    ...(body.area ? { area: body.area } : {}),
    drafts: [],
    decisions: [],
    decisionsPending: 0,
    webSources: [],
    companionProjects: [],
  }
}

export const planAPI: Record<string, unknown> = {
  ...areasAPI,
  [waitPath]: waitingPlan,
  [`${waitPath}/chat`]: waitingChat,
  [webPath]: webPlan,
  [`${webPath}/chat`]: webChat,
}

// An Inbox item of a ready plan: plan-wait's agent answered jo's message.
// The reply's first line is untrusted and renders as text.
export const planReady: InboxItem = {
  namespace: 'team-a',
  project: 'tools-foo',
  kind: 'plan',
  plan: 'plan-wait',
  title: 'CSV export on the Metrics page',
  reason: 'Here is a first draft with **three** issues.',
  at: ago(2),
  key: 'team-a/tools-foo/plan/plan-wait/m-2',
  notify: 'plan',
}
