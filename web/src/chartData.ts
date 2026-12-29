import type { CostPointView, CostsMonthView, SpendBreakdownView } from './generated/views.ts'
import { breakdownLink, changeLabel, costKeyLabel, monthToDate, type CostFilters, type CostGroup, type MonthSum, type MonthToDate } from './costs.ts'
import { cost, plural, tokenCount } from './format.ts'

// The Costs page's chart data (docs/contributing/web-ui.md, "Metrics page"; decisions 7 and 8 of
// docs/specs/costs-page.spec.md): buckets and points of GET /api/v1/costs
// shaped into series, top N plus Other, bucket labels and colour slots.
// Pure: no Vue, no Chart.js; the chart wrappers only pass it on.

// OTHER is the series key of Other: the keys beyond the top N and the
// server's folded points (other: true, key ""). The server's key "" without
// other is the legacy runs ("before calls"), so Other needs its own key.
export const OTHER = '\u0000other'

// At most six series plus Other (decision 8).
export const maxSeries = 6

export type ChartMetric = 'cost' | 'tokens'

export type BucketKind = 'day' | 'week' | 'month'

// The colour tokens in style.css (docs/contributing/web-ui.md, "UI kit").
export type ChartToken = '--chart-1' | '--chart-2' | '--chart-3' | '--chart-4' | '--chart-5' | '--chart-6' | '--chart-other'

interface ChartSeries {
  key: string
  values: number[]
}

export interface ChartSeriesSet {
  series: ChartSeries[]
  // Per bucket, the calls without a known cost and those not metered at all
  // (a part of unknown), for marking: unknown is never $0 (decision 6).
  unknown: number[]
  unmetered: number[]
}

// knownCost is a point's known cost in USD, 0 when unknown (Money "").
function knownCost(p: CostPointView): number {
  const v = Number.parseFloat(p.totals.costUSD)
  return Number.isFinite(v) ? v : 0
}

function meteredTokens(p: CostPointView): number {
  const t = p.totals
  return t.inputTokens + t.outputTokens + t.cacheReadTokens + t.cacheWriteTokens
}

// topKeys returns the n keys with the highest known cost over the range,
// ties by key. The server's Other points are never a key of their own.
export function topKeys(points: CostPointView[], n = maxSeries): string[] {
  const sums = new Map<string, number>()
  for (const p of points) {
    if (p.other) continue
    sums.set(p.key, (sums.get(p.key) ?? 0) + knownCost(p))
  }
  return [...sums.entries()]
    .sort(([ka, a], [kb, b]) => b - a || (ka < kb ? -1 : ka > kb ? 1 : 0))
    .slice(0, Math.max(0, n))
    .map(([k]) => k)
}

// seriesFromPoints spreads the points over every bucket (a bucket without a
// point is 0): one series per top key, in topKeys' order, then Other when a
// point went there. Cost is the known cost, tokens the metered tokens.
// Points of a bucket not in buckets are left out.
export function seriesFromPoints(
  buckets: string[],
  points: CostPointView[],
  metric: ChartMetric,
  n = maxSeries,
): ChartSeriesSet {
  const index = new Map(buckets.map((b, i) => [b, i]))
  points = points.filter((p) => index.has(p.bucket))
  const keys = topKeys(points, n)
  const top = new Set(keys)
  const rows = new Map<string, number[]>(keys.map((k) => [k, buckets.map(() => 0)]))
  const unknown = buckets.map(() => 0)
  const unmetered = buckets.map(() => 0)
  const value = metric === 'cost' ? knownCost : meteredTokens
  for (const p of points) {
    const i = index.get(p.bucket)!
    const key = !p.other && top.has(p.key) ? p.key : OTHER
    let row = rows.get(key)
    if (!row) {
      row = buckets.map(() => 0)
      rows.set(key, row)
    }
    row[i] = (row[i] ?? 0) + value(p)
    unknown[i] = (unknown[i] ?? 0) + p.totals.unknownCalls
    unmetered[i] = (unmetered[i] ?? 0) + p.totals.unmeteredCalls
  }
  const order = rows.has(OTHER) ? [...keys, OTHER] : keys
  // Sums of floats: cost is rounded to 4 decimals, as the store sums it.
  const round = metric === 'cost' ? (v: number) => Math.round(v * 1e4) / 1e4 : (v: number) => v
  return { series: order.map((key) => ({ key, values: rows.get(key)!.map(round) })), unknown, unmetered }
}

// parseBucket reads a bucket start (YYYY-MM-DD) as midnight UTC, so adding
// days never meets a DST change.
function parseBucket(bucket: string): Date {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(bucket)
  if (!m) return new Date(Number.NaN)
  return new Date(Date.UTC(Number(m[1]), Number(m[2]) - 1, Number(m[3])))
}

// bucketLabel names a bucket: a day "3 Nov", a week "3–9 Nov", a month
// "Nov 2026" (in en-GB; the locale orders them, and its ICU data may put
// spaces around the dash). The date is a local date
// already; it is formatted in UTC so neither the browser's zone nor a DST
// change in the week shifts it.
export function bucketLabel(bucket: string, kind: BucketKind, locale?: string): string {
  const start = parseBucket(bucket)
  if (Number.isNaN(start.getTime())) return bucket
  if (kind === 'month') {
    return new Intl.DateTimeFormat(locale, { month: 'short', year: 'numeric', timeZone: 'UTC' }).format(start)
  }
  const fmt = new Intl.DateTimeFormat(locale, { day: 'numeric', month: 'short', timeZone: 'UTC' })
  if (kind === 'day') return fmt.format(start)
  const end = new Date(start.getTime() + 6 * 86400 * 1000)
  return fmt.formatRange(start, end)
}

// fnv1a is the 32-bit FNV-1a hash of the key's UTF-8 bytes.
function fnv1a(key: string): number {
  let h = 0x811c9dc5
  for (const b of new TextEncoder().encode(key)) {
    h ^= b
    h = Math.imul(h, 0x01000193) >>> 0
  }
  return h
}

// colorSlots gives each key a colour token that stays the same across
// reloads and key orders (D363-P2): its FNV-1a hash mod 6, probing to the
// next free slot in sorted key order. Other is always --chart-other. With
// more than six keys the rest share their hash slot.
export function colorSlots(keys: string[]): Map<string, ChartToken> {
  const out = new Map<string, ChartToken>()
  const taken = new Set<number>()
  const sorted = [...new Set(keys)].filter((k) => k !== OTHER).sort()
  for (const key of sorted) {
    let slot = fnv1a(key) % maxSeries
    if (taken.size < maxSeries) {
      while (taken.has(slot)) slot = (slot + 1) % maxSeries
      taken.add(slot)
    }
    out.set(key, `--chart-${slot + 1}` as ChartToken)
  }
  if (keys.includes(OTHER)) out.set(OTHER, '--chart-other')
  return out
}

// formatUSD is a chart's cost in the Desk's money format (format.ts's cost):
// "$2,614.69", "<$0.01", "$0".
export function formatUSD(usd: number): string {
  return cost(String(Number.isFinite(usd) ? usd : 0))
}

// formatTokens is a chart's token count in k/M (format.ts's tokenCount).
export const formatTokens = tokenCount

// ChartUnit is what a chart's values are: known cost in USD, tokens, a
// count (pauses), hours or minutes. Count and time charts have no unknown
// calls.
export type ChartUnit = 'usd' | 'tokens' | 'count' | 'hours' | 'minutes'

// formatCount is a chart's whole count, thousands grouped ("1,234").
export function formatCount(n: number): string {
  return (Number.isFinite(n) ? n : 0).toLocaleString('en-US', { maximumFractionDigits: 0 })
}

// formatHours is a chart's hours with at most one decimal ("2.5 h").
export function formatHours(h: number): string {
  return `${(Number.isFinite(h) ? h : 0).toLocaleString('en-US', { maximumFractionDigits: 1 })} h`
}

// formatMinutes is a chart's minutes, with one decimal below 10 ("6.9 min").
export function formatMinutes(m: number): string {
  const v = Number.isFinite(m) ? m : 0
  return `${v.toLocaleString('en-US', { maximumFractionDigits: v < 10 ? 1 : 0 })} min`
}

// sparkPoints are the points of a sparkline in a box 100 wide and 24 high,
// from 0 at the bottom to the largest value; "" with fewer than two values.
export function sparkPoints(values: (number | null)[]): string {
  const max = Math.max(0, ...values.map((v) => v ?? 0))
  const step = values.length > 1 ? 100 / (values.length - 1) : 0
  const round = (v: number) => Math.round(v * 10) / 10
  const points = values.flatMap((v, i) => (v === null ? [] : [`${round(i * step)},${round(max > 0 ? 23 - (v / max) * 22 : 23)}`]))
  return points.length > 1 ? points.join(' ') : ''
}

// unitFormat is the formatter of a chart unit.
export function unitFormat(unit: ChartUnit): (v: number) => string {
  switch (unit) {
    case 'usd':
      return formatUSD
    case 'tokens':
      return formatTokens
    case 'count':
      return formatCount
    case 'hours':
      return formatHours
    case 'minutes':
      return formatMinutes
  }
}

// metered says whether a unit's charts mark calls of unknown cost or not
// metered (cost and tokens); count and time charts have none.
export function metered(unit: ChartUnit): boolean {
  return unit === 'usd' || unit === 'tokens'
}

// seriesLabel names a series key: Other, the legacy runs ("before calls")
// or the key itself (a project, kind, model or engine).
export function seriesLabel(key: string): string {
  return key === OTHER ? 'Other' : costKeyLabel(key)
}

// unknownNote marks a bucket with calls of unknown cost, "" without.
export function unknownNote(calls: number): string {
  return calls > 0 ? `+ ${calls} unknown ${plural(calls, 'call')}` : ''
}

// ChartView is what a legend and a table view read (ChartLegend.vue,
// ChartTable.vue): a label per row, the series with their colour token and
// legend total (null: unknown, never $0), and per row the calls of unknown
// cost. A value null is no point (a line's day after today). dashed draws
// the series' legend swatch as a dashed line; note follows its legend total.
// notes, when set, replace the table's unknown-call notes per row.
export interface ChartView {
  labels: string[]
  series: {
    key: string
    label: string
    token: ChartToken
    total: number | null
    values: (number | null)[]
    dashed?: boolean
    // percent: values and total are 0 to 100 percentages (the cache-read
    // share), not the chart unit; the table total leaves them out.
    percent?: boolean
    note?: string
  }[]
  unknown: number[]
  notes?: string[]
}

// StackedChart is what the stacked bars wrapper, its legend and table view
// draw: a label per bucket, the series with their colour token and range
// total, and per bucket the calls of unknown cost.
export interface StackedChart {
  labels: string[]
  series: (ChartSeries & { label: string; token: ChartToken; total: number })[]
  unknown: number[]
  // notes, when set, replace the tooltip footer's unknown-call note per bucket.
  notes?: string[]
}

// stackedChart shapes the points into the stacked bars of a metric: top N
// plus Other, colours by colorSlots, bucket labels in the locale.
export function stackedChart(
  buckets: string[],
  kind: BucketKind,
  points: CostPointView[],
  metric: ChartMetric,
  locale?: string,
): StackedChart {
  const set = seriesFromPoints(buckets, points, metric)
  const slots = colorSlots(set.series.map((s) => s.key))
  const round = metric === 'cost' ? (v: number) => Math.round(v * 1e4) / 1e4 : (v: number) => v
  return {
    labels: buckets.map((b) => bucketLabel(b, kind, locale)),
    series: set.series.map((s) => ({
      ...s,
      label: seriesLabel(s.key),
      token: slots.get(s.key)!,
      total: round(s.values.reduce((a, v) => a + v, 0)),
    })),
    unknown: set.unknown,
  }
}

// summaryText is the one rule set of every chart's aria-label: a title, the
// range, the total, the largest series, the Other series when it exists, then
// the unknown or not-metered note. An empty chart starts with "No data".
function summaryText(o: {
  title: string
  range?: string
  total: string
  empty: boolean
  largest?: string
  other?: string
  unknown?: string
  tail: string
}): string {
  if (o.empty) return `No data for ${o.title}. ${o.tail}`
  let out = `${o.title}${o.range ? `, ${o.range}` : ''}: ${o.total}`
  if (o.largest) out += `. Largest: ${o.largest}`
  if (o.other) out += `. Other: ${o.other}`
  if (o.unknown) out += `. ${o.unknown}`
  return `${out}. ${o.tail}`
}

const callsNote = (n: number, what: string) => (n ? `${n} ${plural(n, 'call')} ${what}` : undefined)
const rangeOf = (labels: string[]) => (labels.length ? `${labels[0]} to ${labels[labels.length - 1]}` : undefined)

// chartSummary is a stacked cost chart's text for screen readers (the
// canvas's aria-label), by summaryText's rules.
export function chartSummary(title: string, chart: StackedChart): string {
  const total = chart.series.reduce((a, s) => a + s.total, 0)
  const unknown = chart.unknown.reduce((a, n) => a + n, 0)
  const top = [...chart.series].filter((s) => s.key !== OTHER).sort((a, b) => b.total - a.total)[0]
  const other = chart.series.find((s) => s.key === OTHER)
  return summaryText({
    title,
    range: rangeOf(chart.labels),
    total: `${formatUSD(total)} known in total`,
    empty: !chart.labels.length || (!chart.series.length && !unknown),
    largest: top && top.total > 0 ? `${top.label}, ${formatUSD(top.total)}` : undefined,
    other: other && other.total > 0 ? formatUSD(other.total) : undefined,
    unknown: callsNote(unknown, 'of unknown cost'),
    tail: 'The table view lists every value.',
  })
}

// ChartColors are the chart's colours, read from style.css's tokens at
// runtime (light or dark): the series tokens and those of text and grid.
export interface ChartColors {
  series: Record<ChartToken, string>
  text: string
  muted: string
  grid: string
  surface: string
  // What UTooltip uses (Nuxt UI: bg-default, ring-default, text-highlighted).
  tooltipBg: string
  tooltipBorder: string
  tooltipText: string
}

export const chartTokens: ChartToken[] = ['--chart-1', '--chart-2', '--chart-3', '--chart-4', '--chart-5', '--chart-6', '--chart-other']

// readChartColors reads the tokens through get (getComputedStyle's
// getPropertyValue on <html>), trimmed.
export function readChartColors(get: (name: string) => string): ChartColors {
  const v = (name: string) => get(name).trim()
  return {
    series: Object.fromEntries(chartTokens.map((t) => [t, v(t)])) as Record<ChartToken, string>,
    text: v('--text'),
    muted: v('--text-2'),
    grid: v('--border'),
    surface: v('--surface'),
    tooltipBg: v('--ui-bg'),
    tooltipBorder: v('--ui-border'),
    tooltipText: v('--ui-text-highlighted'),
  }
}

// daysIn is the number of days of month m (1 to 12) of year y.
function daysIn(y: number, m: number): number {
  return new Date(Date.UTC(y, m, 0)).getUTCDate()
}

// thisMonth is the month (YYYY-MM) of the This month chart: that of its
// points, else the month after last month's points, else now's in tz (the
// zone the page sends, in which the server counts today). The response does
// not name the month.
export function thisMonth(month: CostsMonthView, now: Date, tz: string): string {
  const cur = month.current[0]?.bucket
  if (cur) return cur.slice(0, 7)
  const prev = month.previous[0]?.bucket
  if (prev) return new Date(Date.UTC(Number(prev.slice(0, 4)), Number(prev.slice(5, 7)), 1)).toISOString().slice(0, 7)
  // en-CA formats a date as YYYY-MM-DD.
  const fmt = new Intl.DateTimeFormat('en-CA', { timeZone: tz, year: 'numeric', month: '2-digit', day: '2-digit' })
  return fmt.format(now).slice(0, 7)
}

// MonthChart is the This month chart (R10): labels 1 to the longer month's
// length; series 0 this month's cumulative known cost up to today (null
// after), series 1 last month's over its own days (dashed, null after its
// length), aligned by day of month (D365-P1). The legend totals are month
// to date and the same days of last month, days 1 to sameDays (today, capped
// at last month's length); compare holds both sums and the change.
export interface MonthChart extends ChartView {
  today: number
  sameDays: number
  compare: MonthToDate
}

// monthNote names a day's calls of unknown cost in either month, "" without.
function monthNote(current: number, previous: number): string {
  const first = current || previous
  if (!first) return ''
  const note = `${unknownNote(first)} ${current ? 'this' : 'last'} month`
  return current && previous ? `${note}, ${previous} last month` : note
}

// legendTotal is a sum's legend value: null with only calls of unknown cost.
function legendTotal(s: MonthSum): number | null {
  if (s.costKnown) return Number.parseFloat(s.costUSD)
  return s.calls ? null : 0
}

// cumulativeMonth shapes the response's month into the This month chart of
// the month ym (YYYY-MM, thisMonth's). Points outside ym and the month
// before it are left out.
export function cumulativeMonth(month: CostsMonthView, ym: string, locale?: string): MonthChart {
  const y = Number(ym.slice(0, 4))
  const m = Number(ym.slice(5, 7))
  const prevY = m === 1 ? y - 1 : y
  const prevM = m === 1 ? 12 : m - 1
  const prevYM = `${prevY}-${String(prevM).padStart(2, '0')}`
  const curLen = daysIn(y, m)
  const prevLen = daysIn(prevY, prevM)
  const today = Math.min(Math.max(month.today, 1), curLen)
  const sameDays = Math.min(today, prevLen)
  const len = Math.max(curLen, prevLen)
  const round = (v: number) => Math.round(v * 1e4) / 1e4

  const current = month.current.filter((p) => p.bucket.slice(0, 7) === ym)
  const previous = month.previous.filter((p) => p.bucket.slice(0, 7) === prevYM)
  // perDay sums the known cost and the calls of unknown cost per day.
  const perDay = (points: CostPointView[]) => {
    const cost = Array.from({ length: len }, () => 0)
    const unknown = Array.from({ length: len }, () => 0)
    for (const p of points) {
      const d = Number(p.bucket.slice(8, 10)) - 1
      if (!(d >= 0 && d < len)) continue
      cost[d] = (cost[d] ?? 0) + knownCost(p)
      unknown[d] = (unknown[d] ?? 0) + p.totals.unknownCalls
    }
    return { cost, unknown }
  }
  const cumulative = (cost: number[], last: number) => {
    let sum = 0
    return cost.map((v, i) => (i < last ? round((sum += v)) : null))
  }
  const cur = perDay(current)
  const prev = perDay(previous)
  // Calls after today are not drawn, so they are not counted either.
  cur.unknown = cur.unknown.map((n, i) => (i < today ? n : 0))

  const compare = monthToDate({ today: sameDays, current, previous })
  const change = changeLabel(compare.change)
  const unknownSuffix = (n: number) => (n ? `, ${unknownNote(n)}` : '')
  const name = (mm: string) => bucketLabel(`${mm}-01`, 'month', locale)
  return {
    labels: Array.from({ length: len }, (_, i) => String(i + 1)),
    series: [
      {
        key: 'current',
        label: `This month (${name(ym)})`,
        token: '--chart-1',
        total: legendTotal(compare.current),
        values: cumulative(cur.cost, today),
        note: `to date, day ${today}${change ? `, ${change}` : ''}${unknownSuffix(compare.current.unknownCalls)}`,
      },
      {
        key: 'previous',
        label: `Last month (${name(prevYM)}), dashed`,
        token: '--chart-other',
        total: legendTotal(compare.previous),
        values: cumulative(prev.cost, prevLen),
        dashed: true,
        note: `the same days, 1 to ${sameDays}${unknownSuffix(compare.previous.unknownCalls)}`,
      },
    ],
    unknown: cur.unknown.map((n, i) => n + (prev.unknown[i] ?? 0)),
    notes: cur.unknown.map((n, i) => monthNote(n, prev.unknown[i] ?? 0)),
    today,
    sameDays,
    compare,
  }
}

// monthSummary is the This month chart's text for screen readers (the
// canvas's aria-label).
export function monthSummary(chart: MonthChart): string {
  const [cur, prev] = chart.series
  if (!cur && !prev) return 'No data for This month. The table view lists every day.'
  const value = (t: number | null | undefined) => (t === null || t === undefined ? 'no known cost' : `${formatUSD(t)} known`)
  const change = changeLabel(chart.compare.change)
  return (
    `This month to day ${chart.today}: ${value(cur?.total)}; ` +
    `the same days of last month, 1 to ${chart.sameDays}: ${value(prev?.total)}` +
    `${change ? ` (${change})` : ''}. The dashed line is last month. The table view lists every day.`
  )
}

// BreakdownRow is a bar of Where it goes: a key's known cost, its calls of
// unknown cost (marked, never $0) and where a click goes (null: no link, as
// Other, the model rows and the legacy key).
export interface BreakdownRow {
  key: string
  label: string
  token: ChartToken
  value: number
  // total is the legend value: null when every call has an unknown cost.
  total: number | null
  unknown: number
  link: { path: string; query: Record<string, string> } | null
}

// breakdownRows takes the n rows with the highest known cost (ties by key)
// and folds the rest into Other, so the bars sum to the breakdown's totals.
export function breakdownRows(rows: SpendBreakdownView[], dimension: CostGroup, filters: CostFilters, n = maxSeries): BreakdownRow[] {
  const cost = (r: SpendBreakdownView) => (r.totals.costKnown ? Number.parseFloat(r.totals.costUSD) || 0 : 0)
  const sorted = [...rows].sort((a, b) => cost(b) - cost(a) || (a.key < b.key ? -1 : a.key > b.key ? 1 : 0))
  const top = sorted.slice(0, Math.max(0, n))
  const rest = sorted.slice(top.length)
  const slots = colorSlots(top.map((r) => r.key))
  const round = (v: number) => Math.round(v * 1e4) / 1e4
  const out: BreakdownRow[] = top.map((r) => ({
    key: r.key,
    label: seriesLabel(r.key),
    token: slots.get(r.key)!,
    value: round(cost(r)),
    total: r.totals.costKnown ? round(cost(r)) : null,
    unknown: r.totals.unknownCalls,
    link: breakdownLink(dimension, r.key, filters),
  }))
  if (rest.length) {
    const value = round(rest.reduce((a, r) => a + cost(r), 0))
    out.push({
      key: OTHER,
      label: 'Other',
      token: '--chart-other',
      value,
      total: rest.some((r) => r.totals.costKnown) ? value : null,
      unknown: rest.reduce((a, r) => a + r.totals.unknownCalls, 0),
      link: null,
    })
  }
  return out
}

// breakdownSummary is the bars' text for screen readers (the canvas's
// aria-label): the dimension, the known total and the largest row.
export function breakdownSummary(dimension: string, rows: BreakdownRow[]): string {
  const total = rows.reduce((a, r) => a + r.value, 0)
  const top = rows.find((r) => r.key !== OTHER)
  const other = rows.find((r) => r.key === OTHER)
  return summaryText({
    title: `Known cost by ${dimension}`,
    total: `${formatUSD(total)} in total`,
    empty: !rows.length,
    largest: top && top.value > 0 ? `${top.label}, ${formatUSD(top.value)}` : undefined,
    other: other && other.value > 0 ? formatUSD(other.value) : undefined,
    unknown: callsNote(
      rows.reduce((a, r) => a + r.unknown, 0),
      'of unknown cost',
    ),
    tail: 'The table below has every value.',
  })
}

// formatPercent is a share in percent: "42.5%".
export function formatPercent(v: number): string {
  return `${(Math.round(v * 10) / 10).toLocaleString('en-US', { maximumFractionDigits: 1 })}%`
}

// cacheShare is cache read of all input tokens (input, cache read and cache
// write), the Spend tab's formula; null without such tokens.
function cacheShare(input: number, cacheRead: number, cacheWrite: number): number | null {
  const all = input + cacheRead + cacheWrite
  return all > 0 ? cacheRead / all : null
}

export interface TokenSeries {
  input: number[]
  output: number[]
  cacheRead: number[]
  cacheWrite: number[]
  // share is the cache-read share per bucket (0 to 1), null without tokens.
  share: (number | null)[]
  unknown: number[]
  unmetered: number[]
}

// tokenSeries sums the groups of every bucket into the four token types and
// the cache-read share (R12). Points of a bucket not in buckets are left out.
export function tokenSeries(buckets: string[], points: CostPointView[]): TokenSeries {
  const index = new Map(buckets.map((b, i) => [b, i]))
  const zero = () => buckets.map(() => 0)
  const out = { input: zero(), output: zero(), cacheRead: zero(), cacheWrite: zero(), unknown: zero(), unmetered: zero() }
  for (const p of points) {
    const i = index.get(p.bucket)
    if (i === undefined) continue
    const t = p.totals
    out.input[i]! += t.inputTokens
    out.output[i]! += t.outputTokens
    out.cacheRead[i]! += t.cacheReadTokens
    out.cacheWrite[i]! += t.cacheWriteTokens
    out.unknown[i]! += t.unknownCalls
    out.unmetered[i]! += t.unmeteredCalls
  }
  return { ...out, share: buckets.map((_, i) => cacheShare(out.input[i]!, out.cacheRead[i]!, out.cacheWrite[i]!)) }
}

// unmeteredMark names a bucket's calls that report neither cost nor tokens.
function unmeteredMark(calls: number): string {
  return calls > 0 ? `+ ${calls} ${plural(calls, 'call')} not metered` : ''
}

// ShareLine is the cache-read share as a line over the bars (percent, 0 to
// 100; null is no point).
export interface ShareLine {
  label: string
  token: ChartToken
  values: (number | null)[]
}

// TokensChart is the Tokens chart (R12): bars is what the stacked bars draw,
// line the share on its own axis, view what the legend and table read (the
// four types, then the share). Unmetered calls are named per bucket, never a
// 0-token bar.
export interface TokensChart {
  bars: StackedChart
  line: ShareLine
  view: ChartView
  // share is the whole range's cache-read share (0 to 1), null without tokens.
  share: number | null
}

const tokenTypes = [
  { key: 'input', label: 'Input', token: '--chart-1' },
  { key: 'output', label: 'Output', token: '--chart-2' },
  { key: 'cacheRead', label: 'Cache read', token: '--chart-3' },
  { key: 'cacheWrite', label: 'Cache write', token: '--chart-4' },
] as const

export function tokensChart(buckets: string[], kind: BucketKind, points: CostPointView[], locale?: string): TokensChart {
  const t = tokenSeries(buckets, points)
  const sum = (v: number[]) => v.reduce((a, n) => a + n, 0)
  const series = tokenTypes.map((d) => ({ key: d.key, values: t[d.key], label: d.label, token: d.token as ChartToken, total: sum(t[d.key]) }))
  const labels = buckets.map((b) => bucketLabel(b, kind, locale))
  const notes = t.unmetered.map(unmeteredMark)
  const share = cacheShare(sum(t.input), sum(t.cacheRead), sum(t.cacheWrite))
  const values = t.share.map((v) => (v === null ? null : Math.round(v * 1e3) / 10))
  const line: ShareLine = { label: 'Cache-read share', token: '--chart-5', values }
  return {
    bars: { labels, series, unknown: t.unmetered, notes },
    line,
    view: {
      labels,
      series: [
        ...series,
        { key: 'share', label: line.label, token: line.token, total: share === null ? null : Math.round(share * 1e3) / 10, values, percent: true },
      ],
      unknown: t.unmetered,
      notes,
    },
    share,
  }
}

// tokensSummary is the Tokens chart's text for screen readers (the canvas's
// aria-label).
export function tokensSummary(chart: TokensChart): string {
  const total = chart.bars.series.reduce((a, s) => a + s.total, 0)
  const top = [...chart.bars.series].filter((s) => s.key !== OTHER).sort((a, b) => b.total - a.total)[0]
  const other = chart.bars.series.find((s) => s.key === OTHER)
  const share = chart.share === null ? 'no cache-read share' : `cache-read share ${formatPercent(chart.share * 100)}`
  return summaryText({
    title: 'Metered tokens per bucket',
    range: rangeOf(chart.bars.labels),
    total: `${formatTokens(total)} in total, ${share}`,
    empty: !chart.bars.labels.length,
    largest: top && top.total > 0 ? `${top.label}, ${formatTokens(top.total)}` : undefined,
    other: other && other.total > 0 ? formatTokens(other.total) : undefined,
    unknown: callsNote(
      chart.bars.unknown.reduce((a, n) => a + n, 0),
      'not metered',
    ),
    tail: 'The line is the cache-read share. The table view lists every value.',
  })
}
