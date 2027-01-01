import type { MapCard, MapIssueFacts, MapSnapshot, WorkState } from '../../src/generated/views'
import { pipelineJobs } from './ciJobs'
import { ago } from './clock'
import { map } from './map'
import { inbox } from './rail'

// Issues at work on the live map as the server sends them: with what goes on in each,
// how far it is, its agent, its merge request and its pipeline.
export const m14 = 'team-a/shop/m14'
const gitlab = 'https://gitlab.example.com/team-a/shop'
const at = { namespace: 'team-a', project: 'shop', parent: m14, milestoneIID: 14 }

export const issueID = (iid: number) => `${m14}/i${iid}`
export const agentID = (iid: number) => `team-a/shop/t/shop-${iid}-implement`
export const mergeID = (iid: number) => `${issueID(iid)}/mr${iid + 400}`
export const pipelineID = (iid: number) => `${mergeID(iid)}/p${iid + 5000}`

// Doing is what an issue at work does.
export type Doing = 'write' | 'review' | 'ci' | 'fixed' | 'merge' | 'slow' | 'overdue' | 'needs' | 'failed' | 'between'

const titles = ['Show every payment in one list, with its state', 'Refund a payment in two steps', 'Name the provider on every receipt', 'Retry a failed payment once', 'Explain the providers in the shop guide']

const running = (iid: number, step: string, rest: object = {}) => ({ state: 'working' as const, task: `shop-${iid}-implement`, issueIID: iid, since: ago(12), progressAt: ago(1), step, ...rest })
const work = (iid: number): Record<Doing, WorkState> => ({
  write: { state: 'working', run: running(iid, '3 run implementer') },
  review: { state: 'working', run: running(iid, '6 review round 2') },
  ci: { state: 'waiting', wait: { kind: 'ci', since: ago(4) } },
  fixed: { state: 'waiting', wait: { kind: 'ci', since: ago(4), started: true }, held: { kind: 'ciRed', reason: 'CI failed 3 times', since: ago(60), fixedAt: ago(4) } },
  merge: { state: 'waiting', wait: { kind: 'merge', since: ago(3) } },
  slow: { state: 'slow', run: running(iid, '3 run implementer', { state: 'slow', command: true, since: ago(14) }) },
  overdue: { state: 'overdue', run: running(iid, '3 run implementer', { state: 'overdue', since: ago(47) }) },
  needs: { state: 'needsYou', needs: { count: 1, issueIID: iid, since: ago(9) } },
  failed: { state: 'failed', failed: { kind: 'run', since: ago(6) } },
  between: { state: 'waiting', wait: { kind: 'usageLimit' } },
})
const states: Partial<Record<Doing, MapCard['state']>> = { slow: 'slow', overdue: 'overdue', needs: 'needsYou', failed: 'failed', between: 'waiting', merge: 'waiting' }
const reviewed = { runs: 2, rounds: 2, review: { run: 2, round: 2, at: ago(20), reviewers: 3 } }
const facts: Record<Doing, MapIssueFacts> = {
  write: { runs: 1 },
  review: { runs: 1, rounds: 1, review: { run: 1, round: 1, at: ago(20), blocking: 2, reviewers: 3 }, blocking: 2 },
  ci: { ...reviewed, ci: 'Running' },
  fixed: { ...reviewed, ci: 'Running' },
  merge: { ...reviewed, ci: 'Success' },
  slow: { runs: 1 },
  overdue: { runs: 1 },
  needs: { ...reviewed, review: { ...reviewed.review, blocking: 1 }, blocking: 1 },
  failed: { ...reviewed, ci: 'Failed' },
  between: { runs: 1 },
}
const jobs: Partial<Record<Doing, Parameters<typeof pipelineJobs>[0]>> = { ci: { Running: 1, Waiting: 2, Passed: 9 }, fixed: { Running: 1, Waiting: 2, Passed: 9 }, merge: { Passed: 12 }, failed: { Failed: 1, Passed: 11 } }

const card = (iid: number, title: string, rest: Partial<MapCard>): MapCard => ({ ...at, id: issueID(iid), kind: 'issue', iid, title, state: 'waiting', url: `${gitlab}/-/issues/${iid}`, ...rest })

// atWork is one issue that does this, with the cards of what works on it and the lines
// between them.
export function atWork(iid: number, doing: Doing, title = titles[iid % titles.length]!): Required<Pick<MapSnapshot, 'cards' | 'links'>> {
  const task = `shop-${iid}-implement`
  // inCI: also with a hold whose cause is fixed.
  const inCI = doing === 'ci' || doing === 'fixed'
  const pushed = doing !== 'write' && doing !== 'slow' && doing !== 'overdue'
  const pipelines = jobs[doing] && [pipelineJobs(jobs[doing], { id: iid + 5000 })]
  const issue = card(iid, title, {
    state: states[doing] ?? 'running',
    ...(doing === 'needs' && { needs: [{ ...inbox.items[0]!, issueIID: iid, title: 'Refund in the order currency or in euros?', key: `q-${iid}` }] }),
    ...(pipelines && { pipelines }),
    issueInfo: {
      state: 'active',
      stage: inCI ? 'ci' : 'working',
      task,
      work: work(iid)[doing],
      facts: {
        ...facts[doing],
        ...(pushed && { mergeRequest: { iid: iid + 400, url: `${gitlab}/-/merge_requests/${iid + 400}` }, change: '8 files, 240 lines added and 31 removed' }),
        release: { id: 1, state: 'Planned', afterIssue: 1506 },
        goal: 'An owner sees every payment of a day in one list, with the provider it went through and what became of it.',
        acceptance: ['The list shows the last 200 payments, newest first', 'A failed payment says why, in the words of its provider', 'A screen reader names each row'],
        acceptanceLeftOut: 2,
      },
    },
  })
  const agent: MapCard = {
    ...at,
    id: agentID(iid),
    kind: 'agent',
    iid,
    title,
    state: doing === 'slow' || doing === 'overdue' ? doing : 'running',
    agentInfo: { role: 'implement', task, since: ago(12), step: doing === 'review' ? '6 review round 2' : '3 run implementer', activity: { since: ago(1), tool: 'Bash', command: 'go test ./internal/payments' } },
  }
  const merge: MapCard = { ...at, id: mergeID(iid), kind: 'mergeRequest', iid: iid + 400, title, state: inCI ? 'running' : 'waiting', url: `${gitlab}/-/merge_requests/${iid + 400}`, mergeInfo: { ci: facts[doing].ci } }
  const pipeline: MapCard = { ...at, id: pipelineID(iid), kind: 'pipeline', iid: iid + 5000, title: 'Pipeline', state: 'running', url: `${gitlab}/-/pipelines/${iid + 5000}` }
  const runs = !!work(iid)[doing].run
  return {
    cards: [issue, ...(runs ? [agent] : []), ...(pushed ? [merge] : []), ...(inCI ? [pipeline] : [])],
    links: [
      ...(runs ? [{ from: agent.id, to: issue.id, kind: 'on' as const }] : []),
      ...(pushed ? [{ from: merge.id, to: issue.id, kind: 'belongs' as const }] : []),
      ...(inCI ? [{ from: pipeline.id, to: merge.id, kind: 'on' as const }] : []),
    ],
  }
}

export const merged = (iid: number): MapCard => card(iid, titles[iid % titles.length]!, { state: 'done', issueInfo: { state: 'merged', mergeRequestIID: iid + 400, mergedAt: ago(200) } })

// workMap is a milestone with an issue at work for each of doing (from #1510 on), two
// that are merged (#1501, #1502) and three that wait (#1505 for the first at work, each
// other one for the one before it), with a release after #1506.
export function workMap(...doing: Doing[]): MapSnapshot {
  const large = doing.map((d, n) => atWork(1510 + n, d))
  const waits = [1505, 1506, 1507].map((iid, n) => card(iid, titles[n + 2]!, { issueInfo: { state: 'pending', waitsFor: [n ? iid - 1 : 1510] } }))
  const release: MapCard = { ...at, id: `${m14}/r1`, kind: 'release', iid: 1, title: 'Release 1', state: 'waiting', releaseInfo: { state: 'Planned', afterIssue: 1506 } }
  return {
    cards: [
      map.cards[0]!,
      { ...map.cards[1]!, milestoneInfo: { state: 'running', merged: 2, total: 5 + doing.length } },
      merged(1501),
      merged(1502),
      ...large.flatMap((l) => l.cards),
      ...waits,
      release,
      ...map.cards.filter((c) => ['team-a/shop/m15', 'team-a/docs'].includes(c.id)),
    ],
    links: [
      { from: 'team-a/shop', to: m14, kind: 'owns' },
      { from: 'team-a/shop', to: 'team-a/shop/m15', kind: 'owns' },
      ...large.flatMap((l) => l.links),
      ...waits.map((c) => ({ from: c.id, to: issueID(c.issueInfo!.waitsFor![0]!), kind: 'waitsFor' as const })),
      { from: release.id, to: issueID(1506), kind: 'waitsFor' },
    ],
    problems: [],
  }
}
