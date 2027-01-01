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

// mapBeside is map with an agent, a merge request and a pipeline that no issue at work
// takes in: the agent still works on #280, which is merged, and the other two belong to
// #283, which waits.
const beside = (id: string) => id.replace(agentCard.id, `${m14}/i280/agent`).replace(`${m14}/i281/mr91`, `${m14}/i283/mr91`)
export const besideCard: MapCard = { ...agentCard, id: beside(agentCard.id), iid: 280, title: 'Save the provider with the order' }
export const mapBeside: MapSnapshot = {
  ...map,
  cards: map.cards.map((c) => (c.id === agentCard.id ? besideCard : { ...c, id: beside(c.id) })),
  links: map.links.map((l) => ({ ...l, from: beside(l.from), to: l.from === agentCard.id ? `${m14}/i280` : l.kind === 'belongs' ? `${m14}/i283` : beside(l.to) })),
}

// busyMap is a milestone in the middle of its work: merged issues, one at work with an
// agent, its merge request and pipeline, one that waits for its owner, two that come
// after the first, and a release that is out, one that is next and one for later.
export function busyMap(merged: number): MapSnapshot {
  const titles = ['Keep the columns of a table', 'Load older rows while you scroll', 'Name every button for a screen reader', 'Say why a payment failed', 'Remember the last filter']
  const running = `${m14}/i1364`
  const mr = `${running}/mr1721`
  const card = (iid: number, title: string, rest: Partial<MapCard>) => issue(iid, title, rest)
  return {
    cards: [
      map.cards[0]!,
      { ...map.cards[1]!, title: 'Phones first: every page works with one thumb', milestoneInfo: { state: 'running', merged, total: merged + 4 } },
      ...Array.from({ length: merged }, (_, i) =>
        card(1300 + i, titles[i % titles.length]!, { state: 'done', issueInfo: { state: 'merged', mergeRequestIID: 1650 + i, mergedAt: ago(4000 - i * 60) } }),
      ),
      card(1364, 'Fly to the card a link names', { state: 'running', issueInfo: { state: 'active', stage: 'working', task: refunds.name, work: { state: 'working', run: { state: 'working', task: refunds.name, issueIID: 1364, since: ago(38), progressAt: ago(1), step: 'Runs the browser checks' } } } }),
      card(1365, 'Which currency do refunds use?', { state: 'failed', needs: [{ ...inbox.items[0]!, issueIID: 1365, title: 'Refund in the order currency or in euros?', key: 'q' }], issueInfo: { state: 'active', stage: 'needs-input', task: refunds.name } }),
      card(1366, 'Swipe between the tabs of a milestone', { issueInfo: { state: 'pending', waitsFor: [1364] } }),
      card(1367, 'Explain the new gestures in the guide', { issueInfo: { state: 'pending', waitsFor: [1366] } }),
      { ...shop, id: `${m14}/r1`, kind: 'release', parent: m14, milestoneIID: 14, iid: 1, title: '2026.12.96', state: 'done', releaseInfo: { state: 'Released', version: '2026.12.96', afterIssue: 1300 } },
      { ...shop, id: `${m14}/r2`, kind: 'release', parent: m14, milestoneIID: 14, iid: 2, title: 'Release 2', state: 'waiting', releaseInfo: { state: 'Planned', afterIssue: 1364, why: 'The first part is useful alone' } },
      { ...shop, id: `${m14}/r3`, kind: 'release', parent: m14, milestoneIID: 14, iid: 3, title: 'Release 3', state: 'waiting', releaseInfo: { state: 'Planned', afterIssue: 1367 } },
      { ...agentCard, id: `${running}/agent`, iid: 1364, title: 'Fly to the card a link names', agentInfo: { ...agentCard.agentInfo!, since: ago(38), step: 'Runs the browser checks', restarts: 1 } },
      { ...shop, id: mr, kind: 'mergeRequest', parent: m14, milestoneIID: 14, iid: 1721, title: 'Fly to the card a link names', state: 'running', url: `${gitlab}/-/merge_requests/1721`, mergeInfo: { ci: 'Running' } },
      { ...shop, id: `${mr}/p1`, kind: 'pipeline', parent: m14, milestoneIID: 14, iid: 1, title: 'Pipeline', state: 'running', url: `${gitlab}/-/pipelines/1` },
      ...map.cards.filter((c) => ['team-a/shop/m15', 'team-a/shop/plan-loyalty', 'team-a/docs'].includes(c.id)),
    ],
    links: [
      ...map.links.filter((l) => l.kind === 'owns' || l.kind === 'next'),
      { from: `${running}/agent`, to: running, kind: 'on' },
      { from: mr, to: running, kind: 'belongs' },
      { from: `${mr}/p1`, to: mr, kind: 'on' },
      { from: `${m14}/i1366`, to: running, kind: 'waitsFor' },
      { from: `${m14}/i1367`, to: `${m14}/i1366`, kind: 'waitsFor' },
      { from: `${m14}/r1`, to: `${m14}/i1300`, kind: 'waitsFor' },
      { from: `${m14}/r2`, to: running, kind: 'waitsFor' },
      { from: `${m14}/r3`, to: `${m14}/i1367`, kind: 'waitsFor' },
    ],
    problems: [],
  }
}

// besideMap is busyMap with what stands beside a milestone: an agent that works on the
// milestone itself, and a merge request with its pipeline of #1366, which is not at work.
export const besideAgent = 'team-a/shop/t/shop-m14-pilot'
export const besideMerge = `${m14}/i1366/mr1721`
export function besideMap(merged: number): MapSnapshot {
  const { cards, links } = busyMap(merged)
  const own = `${m14}/i1364`
  const id = (was: string) => (was === `${own}/agent` ? besideAgent : was.replace(`${own}/mr1721`, besideMerge))
  return {
    cards: cards.map((c): MapCard => (c.kind === 'agent' ? { ...c, id: id(c.id), iid: undefined, title: 'Look after the milestone', agentInfo: { role: 'pilot', task: 'shop-m14-pilot', since: ago(4), step: 'Reads the last run' } } : { ...c, id: id(c.id) })),
    links: links.map((l) => ({ ...l, from: id(l.from), to: l.from === `${own}/agent` ? m14 : l.kind === 'belongs' ? `${m14}/i1366` : id(l.to) })),
    problems: [],
  }
}

// quietMap is a common shape: a project whose milestone is not planned yet, one
// with a milestone of eight issues and six releases and two more to come, and
// twelve that rest, two of which need their owner.
export function quietMap(busy = busyMap(5)): MapSnapshot {
  const other = { namespace: 'team-a', project: 'warehouse' }
  const names = ['accounting', 'billing-worker', 'charts', 'customer-portal', 'design-system', 'identity', 'mail-templates', 'newsletter', 'platform-tooling', 'search-index', 'status-page', 'web']
  const drop = ['i1365', 'r1', 'r2', 'r3'].map((id) => `${m14}/${id}`)
  const release = (n: number, after: number, version = ''): MapCard => ({ ...shop, id: `${m14}/r${n}`, kind: 'release', parent: m14, milestoneIID: 14, iid: n, title: version || `Release ${n}`, state: version ? 'done' : 'waiting', releaseInfo: { state: version ? 'Released' : 'Planned', version: version || undefined, afterIssue: after } })
  const releases = [release(1, 1300, '2026.12.91'), release(2, 1302, '2026.12.93'), release(3, 1304, '2026.12.96'), release(4, 1364), release(5, 1366), release(6, 1367)]
  return {
    cards: [
      project('team-a', 'warehouse', { state: 'running', needs: [{ ...inbox.items[0]!, key: 'w' }] }),
      { ...other, id: 'team-a/warehouse/m9', kind: 'milestone', parent: 'team-a/warehouse', milestoneIID: 9, iid: 9, title: 'Labels: print them from any phone', state: 'running', milestoneInfo: { state: 'running', merged: 0, total: 0 } },
      { ...agentCard, ...other, id: 'team-a/warehouse/planner', parent: 'team-a/warehouse', milestoneIID: 9, iid: undefined, title: 'Plan the labels' },
      ...busy.cards.filter((c) => !drop.includes(c.id) && c.kind !== 'plan' && c.id !== 'team-a/docs').map((c): MapCard => (c.id === m14 ? { ...c, milestoneInfo: { state: 'running', merged: 5, total: 8 } } : c)),
      { ...busy.cards.find((c) => c.id === 'team-a/shop/m15')!, id: 'team-a/shop/m16', milestoneIID: 16, iid: 16, title: 'Simpler checkout' },
      ...releases,
      ...names.map((name, i) => project('team-b', name, i > 9 ? { needs: [{ ...inbox.items[0]!, key: name }] } : {})),
    ],
    links: [
      { from: 'team-a/warehouse', to: 'team-a/warehouse/m9', kind: 'owns' },
      { from: 'team-a/warehouse/planner', to: 'team-a/warehouse', kind: 'on' },
      { from: 'team-a/shop', to: 'team-a/shop/m16', kind: 'owns' },
      ...busy.links.filter((l) => !drop.includes(l.from) && !drop.includes(l.to) && l.to !== 'team-a/shop/plan-loyalty'),
      ...releases.map((r) => ({ from: r.id, to: `${m14}/i${r.releaseInfo!.afterIssue}`, kind: 'waitsFor' as const })),
    ],
    problems: [],
  }
}

// pausedMap is a milestone that waits for its owner at two issues at once, each
// with an open merge request and no agent. Six issues in plan order, the first
// and the third merged: two come after the first, one of them also after the
// third, and both before the fifth. A release after each but the last. What needs
// the owner has the title of its issue, as the server sends it. Twelve projects
// with long names rest, two of which need their owner. asked: without it the two do not
// need their owner and are not at work, so they are tiles with a merge request beside.
export function pausedMap(asked = true): MapSnapshot {
  const names = ['platform-common-helm-chart', 'nora-lakeside-landingpage', 'accounting', 'billing-worker', 'design-system-tokens', 'identity', 'infra-cluster-bootstrap', 'mail-templates', 'newsletter', 'search-index', 'status-page', 'warehouse-label-printer']
  const done = (iid: number, title: string, n: number) => issue(iid, title, { state: 'done', issueInfo: { state: 'merged', mergeRequestIID: n, mergedAt: ago(1800 - n / 2), position: iid - 1400 } })
  const asks = (iid: number, title: string, reason: string) => !asked ? issue(iid, title, { issueInfo: { state: 'planned', position: iid - 1400 } }) : issue(iid, title, { state: 'needsYou', needs: [{ ...inbox.items[0]!, kind: 'problem' as const, issueIID: iid, title, reason, key: `p-${iid}` }], issueInfo: { state: 'active', stage: 'needs-input', position: iid - 1400 } })
  const issues = [
    done(1401, 'Parcel store: one address per parcel, old ones moved over and checked', 1801),
    asks(1402, 'No label without a weight: the scale is read first, then the printer', 'The run pushed no commits to the merge request'),
    done(1403, 'One set of paper sizes for every printer, and the shared label template', 1803),
    asks(1404, 'All label printers print from one queue', 'Which printer takes the labels while the first one is out of paper?'),
    issue(1405, 'Tracking on one page for every carrier, and a message when it is late', { issueInfo: { state: 'pending', waitsFor: [1402, 1404], position: 5 } }),
    issue(1406, 'The guide explains labels, weights and carriers, with a picture for each', { issueInfo: { state: 'pending', waitsFor: [1405], position: 6 } }),
  ]
  const after = [[1402, 1401], [1404, 1401], [1404, 1403], [1405, 1402], [1405, 1404], [1406, 1405]] as const
  const releases = [1401, 1402, 1403, 1404, 1405].map((n, i): MapCard => {
    const version = n === 1401 ? '2026.12.91' : n === 1403 ? '2026.12.90' : undefined
    return { ...shop, id: `${m14}/r${i + 1}`, kind: 'release', parent: m14, milestoneIID: 14, iid: i + 1, title: version ?? `Release ${i + 1}`, state: version ? 'done' : 'waiting', releaseInfo: { state: version ? 'Released' : 'Planned', version, afterIssue: n } }
  })
  const merges = [1402, 1404].map((iid): MapCard => ({ ...shop, id: `${m14}/i${iid}/mr${iid + 400}`, kind: 'mergeRequest', parent: m14, milestoneIID: 14, iid: iid + 400, title: issues[iid - 1401]!.title, state: 'waiting', url: `${gitlab}/-/merge_requests/${iid + 400}`, mergeInfo: {} }))
  return {
    cards: [
      project('team-a', 'shop', { needs: issues.flatMap((c) => c.needs ?? []) }),
      { ...map.cards[1]!, title: 'Parcels: labels, weights and tracking', state: 'paused', milestoneInfo: { state: 'paused', merged: 2, total: 6, pausedSince: ago(95), pausedReason: 'nothing can move: every running issue is held (#1402, #1404)' } },
      ...issues,
      ...releases,
      ...merges,
      ...names.map((name, i) => project('team-b', name, i < 2 ? { needs: [{ ...inbox.items[0]!, key: name }] } : {})),
    ],
    links: [
      { from: 'team-a/shop', to: m14, kind: 'owns' },
      ...after.map(([a, b]) => ({ from: `${m14}/i${a}`, to: `${m14}/i${b}`, kind: 'waitsFor' as const })),
      ...releases.map((r) => ({ from: r.id, to: `${m14}/i${r.releaseInfo!.afterIssue}`, kind: 'waitsFor' as const })),
      ...merges.map((c) => ({ from: c.id, to: `${m14}/i${c.iid! - 400}`, kind: 'belongs' as const })),
    ],
    problems: [],
  }
}

// mapStream is the answer of /api/v1/map/events: the whole map, then the end.
export const mapStream = `retry: 3600000\n\nevent: map\ndata: ${JSON.stringify(map)}\n\n`

// crowd is n more projects that each have the running milestone of busy, with one
// issue left.
export function crowd(n: number, busy = busyMap(7)): MapSnapshot {
  const drop = ['i1365', 'i1366', 'i1367', 'r3'].map((id) => `${m14}/${id}`)
  const merged = busy.cards.find((c) => c.id === m14)!.milestoneInfo!.merged
  const cards = busy.cards.filter((c) => !drop.some((id) => `${c.id}/`.startsWith(`${id}/`))).map((c): MapCard => (c.id === m14 ? { ...c, milestoneInfo: { state: 'running', merged, total: merged + 1 } } : c))
  const has = new Set(cards.map((c) => c.id))
  const links = busy.links.filter((l) => has.has(l.from) && has.has(l.to))
  const running = cards.filter((c) => c.id === 'team-a/shop' || c.id === m14 || c.parent === m14)
  const own = new Set(running.map((c) => c.id))
  const copy = <T>(v: T, p: string): T => JSON.parse(JSON.stringify(v).replaceAll('team-a/shop', `team-a/${p}`)) as T
  for (let i = 0; i < n; i++) {
    const p = `shop-${i + 2}`
    cards.push(...running.map((c): MapCard => ({ ...copy(c, p), project: p, ...(c.kind === 'project' ? { title: p } : {}) })))
    links.push(...busy.links.filter((l) => own.has(l.from) && own.has(l.to)).map((l) => copy(l, p)))
  }
  return { cards, links, problems: [] }
}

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
