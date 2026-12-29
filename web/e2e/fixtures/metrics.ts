import type { SpendTotals } from '../../src/generated/store'
import type { CaseBucketView, CodeBucketView, CodeTotalsView, MetricsCasesView, MetricsCodeView, MetricsFindingsView, MetricsFlowView, MetricsPaceView, MetricsPausesView, MetricsVersionsView, PaceFiguresView, PaceMilestoneView, PauseBucketView, VersionGroupView } from '../../src/generated/views'
import { now } from './clock'

// GET /api/v1/metrics/pauses?range=&from=&to=&project=&tz=: the milestone's
// scenario over the last 30 days up to the checks' now (2026-11-10 12:00
// UTC). Milestone 14 of team-a/shop paused twice for red CI (2 h and 30 min,
// both resumed by the owner) and is paused now for a budget stop, since
// 09:00; the long-named project paused once for review findings. With
// range=90d the answer says truncated, so the filtered route shows the note.

const shop = { namespace: 'team-a', project: 'shop' }
const long = { namespace: 'team-b', project: 'a-project-with-a-rather-long-name.example' }
// The server's deskURL of a long pause is still the old ?tab=pilot link (no Go
// change in R5 of "Desk: one header and one row of tabs"); the Desk opens
// it as Issues with the pilot drawer.
const pilot = (ns: string, p: string, iid: number) => `/projects/${ns}/${p}/milestones/${iid}?tab=pilot`

const days = Array.from({ length: 30 }, (_, i) => new Date(Date.UTC(2026, 9, 12 + i)).toISOString().slice(0, 10))

const budgetSec = (now.getTime() - Date.parse('2026-11-10T09:00:00Z')) / 1000

// The pauses that started on a day: [kind, seconds].
const started: Record<string, [string, number][]> = {
  '2026-10-20': [['ciRed', 7200]],
  '2026-10-28': [['findings', 2700]],
  '2026-11-03': [['ciRed', 1800]],
  '2026-11-10': [['budget', budgetSec]],
}

const buckets: PauseBucketView[] = days.map((bucket) => {
  const ps = started[bucket] ?? []
  const byKind: PauseBucketView['byKind'] = {}
  for (const [kind, sec] of ps) {
    const k = (byKind[kind] ??= { count: 0, sec: 0 })
    k.count++
    k.sec += sec
  }
  return { bucket, count: ps.length, pausedSec: ps.reduce((a, [, s]) => a + s, 0), byKind }
})

const pauses: MetricsPausesView = {
  range: '30d',
  from: days[0]!,
  to: days[days.length - 1]!,
  bucket: 'day',
  tz: 'UTC',
  buckets,
  totals: {
    count: 4,
    pausedSec: 7200 + 1800 + 2700 + budgetSec,
    byKind: {
      ciRed: { count: 2, sec: 9000 },
      budget: { count: 1, sec: budgetSec },
      findings: { count: 1, sec: 2700 },
    },
    meanResumeSec: (7200 + 1800 + 2700) / 3,
    byResolver: { owner: 2, selfHealed: 1 },
    byVia: { command: 2, push: 1 },
  },
  openNow: 1,
  byProject: [
    { ...shop, count: 3, pausedSec: 9000 + budgetSec },
    { ...long, count: 1, pausedSec: 2700 },
  ],
  longest: [
    { ...shop, milestoneIID: 14, kind: 'budget', reason: 'The milestone budget of $40 is used ($41.20 spent).', seconds: budgetSec, since: '2026-11-10T09:00:00Z', open: true, deskURL: pilot('team-a', 'shop', 14) },
    { ...shop, milestoneIID: 14, kind: 'ciRed', reason: 'CI of !735 is red: unit tests failed', seconds: 7200, since: '2026-10-20T08:00:00Z', open: false, deskURL: pilot('team-a', 'shop', 14) },
    { ...long, milestoneIID: 3, kind: 'findings', reason: 'Two review findings are open on !12', seconds: 2700, since: '2026-10-28T13:00:00Z', open: false, deskURL: pilot(long.namespace, long.project, 3) },
    { ...shop, milestoneIID: 14, kind: 'ciRed', seconds: 1800, since: '2026-11-03T10:00:00Z', open: false, deskURL: pilot('team-a', 'shop', 14) },
  ],
  truncated: false,
}

// metricsPauses answers the query: one project's pauses with ?project=
// (the long-named project's milestone left out), truncated with range=90d.
export function metricsPauses(q: URLSearchParams): MetricsPausesView {
  const truncated = q.get('range') === '90d'
  if (q.get('project') !== 'team-a/shop') return { ...pauses, truncated }
  const byKind = { ciRed: pauses.totals.byKind.ciRed!, budget: pauses.totals.byKind.budget! }
  return {
    ...pauses,
    truncated,
    buckets: buckets.map((b) => (b.byKind.findings ? { ...b, count: 0, pausedSec: 0, byKind: {} } : b)),
    totals: {
      count: 3,
      pausedSec: 9000 + budgetSec,
      byKind,
      meanResumeSec: 4500,
      byResolver: { owner: 2 },
      byVia: { command: 2 },
    },
    byProject: [pauses.byProject[0]!],
    longest: pauses.longest.filter((p) => p.project === 'shop'),
  }
}

// GET /api/v1/metrics/code and /api/v1/metrics/flow: the same 30 days. shop
// merged an issue every fifth day, +40/−5 production, +60 tests, +10 docs;
// the long-named project merged one issue whose diff was partly too large,
// so the general view's merged lines read "≥" and its cost per 100 "≤".
// With ?project=team-a/shop only shop, and no per-project table.

const lines = (added: number, deleted: number) => ({ added, deleted })
const noLines = () => ({ production: lines(0, 0), tests: lines(0, 0), docs: lines(0, 0), generated: lines(0, 0) })
const shopMerged = (n: number) => ({ production: lines(40 * n, 5 * n), tests: lines(60 * n, 0), docs: lines(10 * n, 0), generated: lines(0, 0) })
const longMerged = { production: lines(12, 3), tests: lines(0, 0), docs: lines(0, 0), generated: lines(0, 0), partial: true }
const cost = (usd: string, calls: number): SpendTotals => ({
  costUSD: usd,
  costKnown: true,
  unknownCalls: 0,
  unmeteredCalls: 0,
  oldBasisCalls: 0,
  inputTokens: 0,
  outputTokens: 0,
  cacheReadTokens: 0,
  cacheWriteTokens: 0,
  calls,
  subagentCalls: 0,
  durationMS: 0,
  checkpoints: 0,
})

const shopDays = new Set(days.filter((_, i) => i % 5 === 4))
const shopTotals: CodeTotalsView = {
  written: lines(1200, 300),
  merged: shopMerged(shopDays.size),
  issues: { lines: shopMerged(shopDays.size), merged: shopDays.size, measured: shopDays.size, costPer100USD: '4.32' },
  cost: cost('11.66', 40),
}
const longTotals: CodeTotalsView = {
  written: lines(90, 20),
  merged: longMerged,
  issues: { lines: longMerged, merged: 2, measured: 1, costPer100USD: '9.80' },
  cost: cost('1.47', 6),
}

const codeBuckets = (withLong: boolean): CodeBucketView[] =>
  days.map((bucket, i) => {
    const merged = shopDays.has(bucket) ? shopMerged(1) : withLong && i === 16 ? longMerged : noLines()
    return { bucket, written: lines(40, 10), merged }
  })

const codeView = (withLong: boolean): MetricsCodeView => ({
  range: '30d',
  from: days[0]!,
  to: days[days.length - 1]!,
  bucket: 'day',
  tz: 'UTC',
  buckets: codeBuckets(withLong),
  totals: withLong
    ? {
        written: lines(1290, 320),
        merged: { ...shopMerged(shopDays.size), production: lines(252, 33), partial: true },
        issues: { lines: { ...shopMerged(shopDays.size), production: lines(252, 33), partial: true }, merged: 8, measured: 7, costPer100USD: '4.61' },
        cost: { ...cost('13.13', 46), oldBasisCalls: 6 },
      }
    : shopTotals,
  byProject: withLong
    ? [
        { namespace: 'team-a', project: 'shop', totals: shopTotals },
        { namespace: long.namespace, project: long.project, totals: longTotals },
      ]
    : [],
})

export function metricsCode(q: URLSearchParams): MetricsCodeView {
  return codeView(q.get('project') !== 'team-a/shop')
}

export function metricsFlow(q: URLSearchParams): MetricsFlowView {
  const one = q.get('project') === 'team-a/shop'
  return {
    range: '30d',
    from: days[0]!,
    to: days[days.length - 1]!,
    bucket: 'day',
    tz: 'UTC',
    buckets: days.map((bucket, i) => ({ bucket, merged: (shopDays.has(bucket) ? 1 : 0) + (!one && i === 16 ? 1 : 0) })),
    totals: {
      mergedIssues: one ? 6 : 7,
      wallIssues: one ? 6 : 7,
      medianWallSec: 3 * 3600 + 20 * 60,
      agentIssues: one ? 6 : 7,
      medianAgentSec: 52 * 60,
      reviewCallsPerIssue: 1.5,
      fixCallsPerIssue: one ? 0.5 : 0.71,
    },
    previous: { mergedIssues: 4, wallIssues: 4, medianWallSec: 5 * 3600, agentIssues: 4, medianAgentSec: 3600, reviewCallsPerIssue: 1.8, fixCallsPerIssue: 0.75 },
  }
}

// GET /api/v1/metrics/pace: seven milestones of shop finished in the last 30
// days by week, none in the second week; the newest has no measured call.
// One more milestone without measured lines is in no figure.
const pace = (milestones: number, elapsedMinPer100: number, agentMinPer100: number, hours: number, agentMilestones = milestones): PaceFiguresView => ({
  milestones,
  lines: milestones * 1800,
  elapsedMinPer100,
  medianElapsedSec: hours * 3600,
  agentMilestones,
  agentMinPer100,
  medianAgentSec: agentMilestones ? hours * 1500 : 0,
})
const finished = (i: number, title: string, over: Partial<PaceMilestoneView> = {}): PaceMilestoneView => ({
  ...shop,
  iid: 13 - i,
  title,
  finishedAt: new Date(now.getTime() - (i * 4 + 1) * 86_400_000).toISOString(),
  issues: 3 + (i % 3),
  lines: 1200 + i * 310,
  elapsedSec: (3 + i) * 3600,
  elapsedMinPer100: ((3 + i) * 60) / (12 + i * 3.1),
  agentSec: (2 + i) * 1800,
  ...over,
})
const paceView: MetricsPaceView = {
  range: '30d',
  from: days[0]!,
  to: days[days.length - 1]!,
  bucket: 'week',
  tz: 'UTC',
  buckets: [
    { bucket: '2026-10-12', figures: pace(2, 31, 9.4, 6.5) },
    { bucket: '2026-10-19', figures: pace(0, 0, 0, 0) },
    { bucket: '2026-10-26', figures: pace(2, 16, 6.2, 4) },
    { bucket: '2026-11-02', figures: pace(2, 13.5, 5.1, 3.2) },
    { bucket: '2026-11-09', figures: pace(1, 15, 0, 3, 0) },
  ],
  totals: pace(7, 17, 6.9, 3.5, 6),
  previous: pace(4, 24.2, 7, 4.2),
  milestones: [
    finished(0, 'Refund receipts', { agentSec: undefined }),
    finished(1, 'Guest checkout'),
    finished(2, `Provider retries in ${'payments/providers/refunds/'.repeat(4)}retry`),
    finished(3, 'Order export'),
    finished(4, 'Search filters'),
    finished(5, 'Mail templates'),
    finished(6, 'Stock alerts'),
  ],
  unmeasured: 1,
  partial: 0,
}

export function metricsPace(): MetricsPaceView {
  return paceView
}

// GET /api/v1/metrics/versions: 23 prompt versions of shop, one a day back
// from today, the implementer and the reviewer in turns, and two guide
// versions. The newest prompt version has no issue yet, the second is low
// (fewer than 5 merged issues). Without the project filter the long-named
// project adds one of each, the oldest.
const version = (i: number, over: Partial<VersionGroupView> = {}): VersionGroupView => {
  const seen = (daysAgo: number) => new Date(now.getTime() - daysAgo * 86_400_000).toISOString()
  return {
    project: 'team-a/shop',
    version: (0xa81d5e90c6f3 - i * 0x1b3c5d7e9f).toString(16).padStart(12, '0'),
    firstSeen: seen(i),
    lastSeen: seen(Math.max(0, i - 2)),
    issues: 8,
    mergedIssues: 6,
    reviewCallsPerIssue: 1.5,
    blockingPerIssue: 0.75,
    fixCallsPerIssue: 0.5,
    mergedLines: 2400,
    costUSD: 101.04,
    costPer100Lines: 4.21,
    low: false,
    ...over,
  }
}
const unused = { issues: 0, mergedIssues: 0, reviewCallsPerIssue: 0, blockingPerIssue: 0, fixCallsPerIssue: 0, mergedLines: 0, costUSD: 0, costPer100Lines: 0, low: true }
const prompts = Array.from({ length: 23 }, (_, i) =>
  version(i, { role: i % 2 ? 'review' : 'implement', ...(i === 0 ? unused : i === 1 ? { issues: 3, mergedIssues: 2, low: true } : {}) }),
)
const guides = [version(4, { reviewCallsPerIssue: 1.1, blockingPerIssue: 0.4 }), version(25)]
const longRef = `${long.namespace}/${long.project}`

export function metricsVersions(q: URLSearchParams): MetricsVersionsView {
  if (q.get('project') === 'team-a/shop') return { prompts, guides }
  return {
    prompts: [...prompts, version(40, { project: longRef, role: 'implement' })],
    guides: [...guides, version(41, { project: longRef })],
  }
}

// GET /api/v1/metrics/findings: two reviewers of shop, and one finding of
// the long-named project without the project filter. The second title is as
// long as a title gets and has a path without a break; the third is markup,
// which must show as text.
const shopFindings: MetricsFindingsView = {
  total: 21,
  counts: [
    { project: 'team-a/shop', reviewer: 'bugbot', severity: 'blocker', count: 2 },
    { project: 'team-a/shop', reviewer: 'bugbot', severity: 'major', count: 9 },
    { project: 'team-a/shop', reviewer: 'security', severity: 'minor', count: 7 },
    { project: 'team-a/shop', reviewer: 'security', severity: 'nit', count: 3 },
  ],
  titles: [
    { title: 'Error is dropped without a log line', count: 6, milestones: 3 },
    { title: `Refund is booked twice when the provider retries ${'payments/providers/refunds/'.repeat(5)}retry`, count: 4, milestones: 2 },
    { title: '<b>Unescaped</b> title in the mail template', count: 1, milestones: 0 },
  ],
}

export function metricsFindings(q: URLSearchParams): MetricsFindingsView {
  if (q.get('project') === 'team-a/shop') return shopFindings
  return { ...shopFindings, total: 22, counts: [...shopFindings.counts, { project: longRef, reviewer: 'bugbot', severity: 'major', count: 1 }] }
}

// GET /api/v1/metrics/cases: ten cases of shop, five of them the owner's, of
// which four are in its two milestones with a merge; without the project
// filter one more of the long-named project. The second cause has a path
// without a break, the third is markup, which must show as text.
const handled: Record<string, Omit<CaseBucketView, 'bucket'>> = {
  '2026-10-20': { owner: 2, pilot: 1, operator: 0 },
  '2026-11-03': { owner: 2, pilot: 2, operator: 1 },
  '2026-11-10': { owner: 1, pilot: 1, operator: 0 },
}

const shopCases: MetricsCasesView = {
  range: '30d',
  from: days[0]!,
  to: days[days.length - 1]!,
  bucket: 'day',
  tz: 'UTC',
  owner: 5,
  ownerInMilestones: 4,
  mergedMilestones: 2,
  ownerPerMilestone: 2,
  previous: { owner: 7, ownerInMilestones: 6, mergedMilestones: 2 },
  buckets: days.map((bucket) => ({ bucket, ...(handled[bucket] ?? { owner: 0, pilot: 0, operator: 0 }) })),
  kinds: [
    { kind: 'ciRed', closed: 6, pilot: 4, pilotShare: 4 / 6 },
    { kind: 'needsInput', closed: 2, pilot: 0, pilotShare: 0 },
    { kind: 'stalled', closed: 1, pilot: 0, pilotShare: 0 },
  ],
  causes: [
    { kind: 'ciRed', cause: 'CI of !735 is red: lint', count: 3, milestones: 2 },
    { kind: 'needsInput', cause: `Which currency does ${'payments/providers/refunds/'.repeat(5)}retry show?`, count: 1, milestones: 1 },
    { kind: 'blocked', cause: '<b>Unescaped</b> cause of the loose issues queue', count: 1, milestones: 0 },
  ],
}

export function metricsCases(q: URLSearchParams): MetricsCasesView {
  if (q.get('project') === 'team-a/shop') return shopCases
  return {
    ...shopCases,
    owner: 6,
    ownerInMilestones: 5,
    mergedMilestones: 3,
    ownerPerMilestone: 5 / 3,
    buckets: shopCases.buckets.map((b) => (b.bucket === '2026-10-28' ? { ...b, owner: 1 } : b)),
  }
}
