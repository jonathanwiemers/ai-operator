import type { MilestoneList, MilestoneRow, OverviewView, ProjectSummary } from '../../src/types'
import { ago } from './clock'
import { openMilestones, overview } from './overview'
import { inbox, projects } from './rail'

// The Overview's Projects tab (overview-projects.spec.ts): team-a/shop needs
// you (the default Inbox is shop's), runs %12 with two issues running and
// has four milestones queued; team-b/api has one queued only; team-a/docs
// and team-c/blog are idle. stages and lastActivityAt are set per project
// so the card order follows compareProjects (running first, then activity)
// instead of inheriting shop's working stages from the rail fixture.

const base = projects[0]!
const project = (namespace: string, name: string, over: Partial<ProjectSummary> = {}): ProjectSummary => ({
  ...base,
  namespace,
  name,
  gitlab: { ...base.gitlab, project: `${namespace}/${name}`, webURL: `https://gitlab.example.com/${namespace}/${name}` },
  suspend: false,
  activeMilestones: 0,
  autopilots: [],
  stages: {},
  state: { state: 'idle' },
  ...over,
})

export const cardProjects: ProjectSummary[] = [
  // Idle: docs last ran an hour ago, blog yesterday — Idle: line is docs, blog.
  project('team-a', 'docs', { lastActivityAt: ago(60) }),
  project('team-c', 'blog', { activeMilestones: 1, lastActivityAt: ago(60 * 24) }),
  // Queued only; last activity five hours ago (after shop, before the idle ones).
  project('team-b', 'api', { suspend: true, lastActivityAt: ago(60 * 5), state: { state: 'waiting', wait: { kind: 'suspended' } } }),
  // Running now (blue dot); needs-you badge stays, but is no sort tier.
  project('team-a', 'shop', {
    activeMilestones: 2,
    lastActivityAt: ago(2),
    stages: { working: 1, review: 2, ci: 1, 'needs-input': 1, pending: 2 },
    autopilots: base.autopilots,
    state: base.state,
  }),
]

const row = openMilestones.milestones[0]!
const milestone = (namespace: string, name: string, iid: number, title: string, over: Partial<MilestoneRow>): MilestoneRow => ({
  ...row,
  namespace,
  project: name,
  iid,
  title,
  webURL: `https://gitlab.example.com/${namespace}/${name}/-/milestones/${iid}`,
  needsYou: false,
  ...over,
})

const queued = (iid: number, title: string, place: number) =>
  milestone('team-a', 'shop', iid, title, { state: 'waiting', phase: 'waiting', queuePosition: place, progress: { merged: 0, total: 4, open: 4 } })

export const cardMilestones: MilestoneList = {
  milestones: [
    milestone('team-a', 'shop', 12, 'Checkout without account', { state: 'running', phase: 'running', queuePosition: 1, progress: { merged: 3, total: 7, open: 4 }, needsYou: true }),
    queued(18, 'Gift cards', 5),
    queued(15, 'Wish lists', 2),
    queued(17, 'Order history export', 4),
    queued(16, 'Coupons', 3),
    milestone('team-a', 'shop', 19, 'Loyalty points', { state: 'planned', progress: { merged: 0, total: 2, open: 2 } }),
    milestone('team-b', 'api', 3, 'Rate limits', { state: 'waiting', phase: 'waiting', queuePosition: 1, progress: { merged: 0, total: 3, open: 3 } }),
    milestone('team-b', 'api', 4, 'Audit log', { state: 'planned', progress: { merged: 0, total: 2, open: 2 } }),
  ],
  history: true,
}

export const cardOverview: OverviewView = {
  ...overview,
  working: [
    {
      ...overview.working[0]!,
      issueIID: 277,
      progressAt: ago(1 / 3),
      title: 'Guest checkout: keep the cart after the address step',
      milestoneIID: 12,
      task: 'shop-277-implement',
      step: '3 run implementer',
      stepSince: ago(4),
      work: { state: 'working', runs: 1, run: { state: 'working', issueIID: 277, milestoneIID: 12, task: 'shop-277-implement', since: ago(20), step: '3 run implementer', stepSince: ago(4), progressAt: ago(1 / 3) } },
    },
    {
      namespace: 'team-a',
      project: 'shop',
      issueIID: 283,
      title: 'Guest checkout: confirmation mail',
      milestoneIID: 12,
      task: 'shop-283-implement',
      since: ago(20),
      work: { state: 'slow', runs: 1, run: { state: 'slow', issueIID: 283, milestoneIID: 12, task: 'shop-283-implement', since: ago(12), command: true } },
      step: '2 review',
      stepSince: ago(9),
    },
    // A running loose issue: the card's Loose issues group (R7).
    {
      namespace: 'team-a',
      project: 'shop',
      issueIID: 301,
      title: 'Keep the cart after sign-in',
      task: 'shop-301-implement',
      since: ago(8),
      step: '1 run implementer',
      stepSince: ago(3),
    },
  ],
}

// The Inbox: shop's items, so shop needs you.
export const cardInbox = inbox
export const shopNeeds = inbox.items.filter((i) => i.project === 'shop' && i.kind !== 'plan').length
