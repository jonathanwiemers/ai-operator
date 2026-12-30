import type { MapCard, MapSnapshot } from '../../src/generated/views'
import { ago } from './clock'
import { inbox } from './rail'
import { refunds } from './task'

// The live map: a project with a running milestone, its issues, agents, merge
// requests and a pipeline, a plan, and projects that wait or rest.
const shop = { namespace: 'team-a', project: 'shop' }
const m14 = 'team-a/shop/m14'
const gitlab = 'https://gitlab.example.com/team-a/shop'

const project = (namespace: string, name: string, rest: Partial<MapCard> = {}): MapCard => ({
  id: `${namespace}/${name}`,
  kind: 'project',
  namespace,
  project: name,
  title: name,
  state: 'idle',
  url: `https://gitlab.example.com/${namespace}/${name}`,
  projectInfo: { path: `${namespace}/${name}`, state: { state: 'idle' } },
  ...rest,
})

const issue = (iid: number, title: string, rest: Partial<MapCard> = {}): MapCard => ({
  ...shop,
  id: `${m14}/i${iid}`,
  kind: 'issue',
  parent: m14,
  milestoneIID: 14,
  iid,
  title,
  state: 'waiting',
  url: `${gitlab}/-/issues/${iid}`,
  issueInfo: { state: 'pending', waitsFor: [282] },
  ...rest,
})

export const agentCard: MapCard = {
  ...shop,
  id: `${m14}/i282/agent`,
  kind: 'agent',
  parent: m14,
  milestoneIID: 14,
  iid: 282,
  title: 'Show every payment in one list',
  state: 'running',
  agentInfo: { role: 'implement', task: refunds.name, since: ago(12), step: 'Writing the list', activity: { since: ago(1), tool: 'Bash', command: 'go test ./internal/payments' } },
}

export const map: MapSnapshot = {
  cards: [
    project('team-a', 'shop', { state: 'running', projectInfo: { path: 'team-a/shop', state: { state: 'working', runs: 1, run: { state: 'working', task: refunds.name, issueIID: 282, since: ago(12) } } } }),
    { ...shop, id: m14, kind: 'milestone', parent: 'team-a/shop', milestoneIID: 14, iid: 14, title: 'Payment providers', state: 'running', url: `${gitlab}/-/milestones/14`, milestoneInfo: { state: 'running', merged: 1, total: 5 } },
    issue(280, 'Save the provider with the order', { state: 'done', issueInfo: { state: 'merged', mergeRequestIID: 90, mergedAt: ago(200) } }),
    issue(281, 'Support refunds through the payment provider', { needs: [inbox.items[0]!], issueInfo: { state: 'active', stage: 'needs-input', task: refunds.name } }),
    issue(282, 'Show every payment in one list', { state: 'running', issueInfo: { state: 'active', stage: 'working', task: refunds.name } }),
    issue(283, 'Retry a failed payment once'),
    issue(284, 'Explain the providers in the shop guide'),
    { ...shop, id: `${m14}/r1`, kind: 'release', parent: m14, milestoneIID: 14, title: 'Release 1', state: 'waiting', releaseInfo: { state: 'Planned', afterIssue: 282 } },
    agentCard,
    { ...shop, id: `${m14}/i281/mr91`, kind: 'mergeRequest', parent: m14, milestoneIID: 14, iid: 91, title: 'Support refunds through the payment provider', state: 'running', url: `${gitlab}/-/merge_requests/91`, mergeInfo: { ci: 'Running' } },
    { ...shop, id: `${m14}/i281/mr91/p7001`, kind: 'pipeline', parent: m14, milestoneIID: 14, iid: 7001, title: 'Pipeline', state: 'running', url: `${gitlab}/-/pipelines/7001` },
    { ...shop, id: 'team-a/shop/m15', kind: 'milestone', parent: 'team-a/shop', milestoneIID: 15, iid: 15, title: 'Gift cards', state: 'waiting', url: `${gitlab}/-/milestones/15`, milestoneInfo: { state: 'waiting', merged: 0, total: 0, position: 2 } },
    { ...shop, id: 'team-a/shop/plan-loyalty', kind: 'plan', parent: 'team-a/shop', title: 'Loyalty points', state: 'waiting', planInfo: { name: 'loyalty', phase: 'Ready', drafts: ['Collect points', 'Pay with points'], openDecisions: 2 } },
    project('team-a', 'docs'),
    project('team-b', 'a-project-with-a-rather-long-name.example'),
  ],
  links: [
    { from: 'team-a/shop', to: m14, kind: 'owns' },
    { from: 'team-a/shop', to: 'team-a/shop/m15', kind: 'owns' },
    { from: 'team-a/shop', to: 'team-a/shop/plan-loyalty', kind: 'owns' },
    { from: 'team-a/shop/m15', to: m14, kind: 'next' },
    { from: `${m14}/i281/mr91`, to: `${m14}/i281`, kind: 'belongs' },
    { from: `${m14}/i281/mr91/p7001`, to: `${m14}/i281/mr91`, kind: 'on' },
    { from: agentCard.id, to: `${m14}/i282`, kind: 'on' },
    { from: `${m14}/i283`, to: `${m14}/i282`, kind: 'waitsFor' },
    { from: `${m14}/i284`, to: `${m14}/i282`, kind: 'waitsFor' },
    { from: `${m14}/r1`, to: `${m14}/i282`, kind: 'waitsFor' },
  ],
  problems: [],
}

// mapStream is the answer of /api/v1/map/events: the whole map, then the end.
export const mapStream = `retry: 3600000\n\nevent: map\ndata: ${JSON.stringify(map)}\n\n`

// bigMap is a map of n cards: milestones with 20 issues each.
export function bigMap(n: number): MapSnapshot {
  const cards: MapCard[] = []
  const links: MapSnapshot['links'] = []
  for (let p = 0; cards.length < n; p++) {
    const id = `team-a/shop-${p}`
    cards.push(project('team-a', `shop-${p}`, { state: 'running' }))
    const m = `${id}/m1`
    cards.push({ ...map.cards[1]!, id: m, parent: id, project: `shop-${p}`, title: `Milestone ${p}` })
    links.push({ from: id, to: m, kind: 'owns' })
    for (let i = 1; i <= 20 && cards.length < n; i++) {
      cards.push({ ...issue(i, `Issue ${i}`), id: `${m}/i${i}`, parent: m, project: `shop-${p}` })
      if (i > 1) links.push({ from: `${m}/i${i}`, to: `${m}/i${i - 1}`, kind: 'waitsFor' })
    }
  }
  return { cards, links, problems: [] }
}
