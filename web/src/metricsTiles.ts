// The stat tiles on top of the Metrics page's Overview and Quality tabs,
// each from one request, with the period before. Pure: no Vue.
import { formatCount } from './chartData.ts'
import { costChange, reachesBefore } from './costs.ts'
import { durationShort, plural } from './format.ts'
import type { CostsView, MetricsCasesView, MetricsFindingsView, MetricsFlowView, MetricsPaceView } from './generated/views.ts'
import { perIssue } from './metricsFlow.ts'
import { noHistory, paceTiles, periodBefore, type Comparison } from './metricsPace.ts'
import { spendUSD } from './spend.ts'

export interface MetricsTileView {
  value: string
  // unknown: the value stands for a figure nobody reported.
  unknown?: boolean
  before?: Comparison
  sub?: string
  // spark is the figure per bucket; null has none.
  spark?: (number | null)[]
}

// costTile is the known cost. Less is marked as better, more is not marked
// as worse: it may be more work. The server's sums of the period before are
// too low where the history does not reach back to its start.
export function costTile(v: CostsView): MetricsTileView {
  const change = costChange(v.totals, v.previous)
  const period = periodBefore(v)
  const percent = Math.round(Math.abs(change ?? 0))
  const byBucket = new Map(v.buckets.map((b) => [b, 0]))
  for (const p of v.series) byBucket.set(p.bucket, (byBucket.get(p.bucket) ?? 0) + (Number.parseFloat(p.totals.costUSD) || 0))
  return {
    value: spendUSD(v.totals),
    unknown: !v.totals.costKnown,
    before: !reachesBefore(v)
      ? noHistory(period)
      : change === null
        ? { text: `no known cost in ${period}`, tone: 'neutral' }
        : percent === 0
          ? { text: `the same as ${period}`, tone: 'neutral' }
          : { text: `${percent}% ${change < 0 ? 'less' : 'more'} than ${period}`, tone: change < 0 ? 'up' : 'neutral' },
    spark: v.buckets.map((b) => byBucket.get(b)!),
  }
}

export function paceTile(v: MetricsPaceView): MetricsTileView {
  const { value, before } = paceTiles(v)[0]!
  return { value, before, spark: v.buckets.map((b) => (b.figures.milestones ? b.figures.elapsedMinPer100 : null)) }
}

export function issuesTile(v: MetricsFlowView): MetricsTileView {
  return {
    value: formatCount(v.totals.mergedIssues),
    before: v.previous ? { text: `${formatCount(v.previous.mergedIssues)} in ${periodBefore(v)}`, tone: 'neutral' } : noHistory(periodBefore(v)),
    sub: v.totals.wallIssues ? `Median ${durationShort(v.totals.medianWallSec)} from first run to merge` : undefined,
    spark: v.buckets.map((b) => b.merged),
  }
}

const cases = (n: number) => `${formatCount(n)} ${plural(n, 'case')}`
const handled = (v: MetricsCasesView, by: 'pilot' | 'operator') => v.buckets.reduce((a, b) => a + b[by], 0)

// neededTile is the cases an owner handled; fewer is better.
export function neededTile(v: MetricsCasesView): MetricsTileView {
  const [now, before, period] = [v.owner, v.previous?.owner, periodBefore(v)]
  return {
    value: cases(now),
    before:
      before === undefined
        ? noHistory(period)
        : { text: `${formatCount(before)} in ${period}`, tone: now < before ? 'up' : now > before ? 'down' : 'neutral' },
    spark: v.buckets.map((b) => b.owner),
  }
}

// perMilestoneTile divides the cases of milestones by the milestones with a
// merge; its sub line names both.
export function perMilestoneTile(v: MetricsCasesView): MetricsTileView {
  const per = v.ownerPerMilestone
  if (per === undefined) return { value: '—', sub: 'No milestone with a merge while cases were recorded' }
  return { value: per.toFixed(1), sub: `${cases(v.ownerInMilestones)} in ${formatCount(v.mergedMilestones)} ${plural(v.mergedMilestones, 'milestone')} with a merge` }
}

export function pilotTile(v: MetricsCasesView): MetricsTileView {
  return { value: cases(handled(v, 'pilot')), sub: `The operator handled ${formatCount(handled(v, 'operator'))}` }
}

// findingsTile is all findings with the counts of the three most severe
// severities, in the server's order (most severe first).
export function findingsTile(v: MetricsFindingsView): MetricsTileView {
  const by = new Map<string, number>()
  for (const c of v.counts) if (c.severity) by.set(c.severity, (by.get(c.severity) ?? 0) + c.count)
  const sub = [...by].slice(0, 3).map(([severity, n]) => `${formatCount(n)} ${severity}`)
  return { value: formatCount(v.total), sub: sub.join(', ') || undefined }
}

export function fixesTile(v: MetricsFlowView): MetricsTileView {
  const { totals: t, previous: p } = v
  return {
    value: perIssue(t.fixCallsPerIssue, t.mergedIssues),
    before: p ? { text: `${perIssue(p.fixCallsPerIssue, p.mergedIssues)} in ${periodBefore(v)}`, tone: 'neutral' } : noHistory(periodBefore(v)),
    sub: `${perIssue(t.reviewCallsPerIssue, t.mergedIssues)} review calls per issue`,
  }
}
