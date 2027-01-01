import type { CIState, Cost, Me, RunStatus, Stage, TaskPhase } from './types'

// errorMessage is the text of a caught error, for an alert or an inline note.
// Not imported by api.ts, announce.ts or pauseCard.ts: from their chunk it
// would split format.ts off, over the initial budget (npm run budget).
export function errorMessage(e: unknown): string {
  return e instanceof Error ? e.message : String(e)
}

// plural is the word for n things: one when n is 1, many otherwise.
export function plural(n: number, one: string, many = one + 's'): string {
  return n === 1 ? one : many
}

// researchRoute is the Desk page of a research.
export function researchRoute(namespace: string, name: string): string {
  return `/research/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}`
}

// milestoneIssueURL is issue iid on GitLab, from the milestone's web URL.
export function milestoneIssueURL(milestoneURL: string, iid: number): string {
  return milestoneURL.replace(/\/-\/milestones\/\d+$/, `/-/issues/${iid}`)
}

// dateLabel is the local date of an ISO time, '' for a missing or invalid one.
export function dateLabel(iso: string | undefined): string {
  const t = new Date(iso ?? '')
  return Number.isNaN(t.getTime()) ? '' : t.toLocaleDateString()
}

// safeURL only lets http(s) links through: URLs come from GitLab via the
// cluster, and a javascript: URL must never become a link.
export function safeURL(u: string | undefined | null): string | undefined {
  if (!u) return undefined
  try {
    const parsed = new URL(u)
    return parsed.protocol === 'https:' || parsed.protocol === 'http:' ? parsed.href : undefined
  } catch {
    return undefined
  }
}

export function relTime(iso: string | undefined | null, now: number): string {
  if (!iso) return '—'
  const t = Date.parse(iso)
  if (Number.isNaN(t)) return '—'
  const diff = Math.round((t - now) / 1000)
  const abs = Math.abs(diff)
  const units: [number, Intl.RelativeTimeFormatUnit][] = [
    [60, 'second'],
    [3600, 'minute'],
    [86400, 'hour'],
    [86400 * 30, 'day'],
    [86400 * 365, 'month'],
  ]
  const rtf = new Intl.RelativeTimeFormat(undefined, { numeric: 'auto' })
  if (abs < 45) return diff < 0 ? 'just now' : 'in a moment'
  let div = 1
  for (const [limit, unit] of units) {
    if (abs < limit) return rtf.format(Math.round(diff / div), unit)
    div = limit
  }
  return rtf.format(Math.round(diff / (86400 * 365)), 'year')
}

// doneTime is the short form of a done time (issue merged, milestone done)
// from elapsed = now − time: "just now" under 60 s or in the future, "<m>m
// ago" under an hour and "<h>h ago" under a day (rounded down), then the
// local date ("8 Dec"), with the year when it is not now's local year ("8
// Dec 2025"). '' for a missing or invalid time.
export function doneTime(iso: string | undefined | null, now: number): string {
  if (!iso) return ''
  const t = new Date(iso)
  if (Number.isNaN(t.getTime())) return ''
  const secs = Math.floor((now - t.getTime()) / 1000)
  if (secs < 60) return 'just now'
  if (secs < 3600) return `${Math.floor(secs / 60)}m ago`
  if (secs < 86400) return `${Math.floor(secs / 3600)}h ago`
  const opts: Intl.DateTimeFormatOptions = { day: 'numeric', month: 'short' }
  if (t.getFullYear() !== new Date(now).getFullYear()) opts.year = 'numeric'
  return t.toLocaleDateString(undefined, opts)
}

// absTime is the local date and time to the second with the time zone ("21
// Nov 2026, 15:05:12 CET"), for the tooltip of a relative time. Not
// dateStyle and timeStyle: together with timeZoneName they throw.
export function absTime(iso: string | undefined | null): string {
  return zoned(iso, { second: '2-digit' })
}

const windowLabels: Record<string, string> = {
  five_hour: '5 h',
  seven_day: '7 days',
  seven_day_opus: '7 days opus',
  seven_day_sonnet: '7 days sonnet',
  month: 'month',
  week: 'week',
}

// windowLabel names a usage window, e.g. five_hour → "5 h".
export function windowLabel(name: string): string {
  return windowLabels[name] ?? name.replaceAll('_', ' ')
}

// fullTime is the local date and time with the time zone ("2 Nov 2026,
// 14:59 CET"), for the tooltip of a clockTime. dateStyle and timeStyle
// cannot be combined with timeZoneName: toLocaleString throws.
export function fullTime(iso: string | undefined | null): string {
  return zoned(iso)
}

// zoned is the local date and time to the minute with the time zone, and
// more of the time in extra; '' for a missing or invalid time.
function zoned(iso: string | undefined | null, extra?: Intl.DateTimeFormatOptions): string {
  const t = new Date(iso as string)
  if (!iso || Number.isNaN(t.getTime())) return ''
  return t.toLocaleString(undefined, { day: 'numeric', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit', ...extra, timeZoneName: 'short' })
}

// clockTime is a local time of day ("14:00"), with the weekday when it is
// not today ("Mon 09:00") and the date when it is not within a week
// ("13 Nov").
export function clockTime(iso: string | undefined | null, now: number): string {
  if (!iso) return ''
  const t = new Date(iso)
  if (Number.isNaN(t.getTime())) return ''
  const hm = t.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })
  if (t.toDateString() === new Date(now).toDateString()) return hm
  if (Math.abs(t.getTime() - now) < 6 * 86400 * 1000) return `${t.toLocaleDateString(undefined, { weekday: 'short' })} ${hm}`
  return t.toLocaleDateString(undefined, { day: 'numeric', month: 'short' })
}

// resetLabel is the line under a usage meter (RailNav.vue): "resets 14:05"
// while the window's reset is ahead, "reset 14:05" (past, shown muted: the
// reading is from before the reset) once it has passed, and null without a
// time.
export function resetLabel(resetsAt: string | undefined | null, now: number): { text: string; past: boolean } | null {
  const at = clockTime(resetsAt, now)
  if (!at) return null
  if (Date.parse(resetsAt!) <= now) return { text: `reset ${at}`, past: true }
  return { text: `resets ${at}`, past: false }
}

// loginLasts says how long the Desk login lasts (the account menu): a renewing
// login slides with use and ends after the idle time, a fixed one at its expiry.
export function loginLasts(me: Pick<Me, 'renewing' | 'idleUntil'>, now: number): string | null {
  const t = me.idleUntil ? new Date(me.idleUntil) : null
  if (!t || Number.isNaN(t.getTime())) return null
  const day = t.toLocaleDateString(undefined, { day: 'numeric', month: 'short' })
  if (me.renewing) return `Signed in until ${day} unless you are away longer`
  const hm = t.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })
  return `Signed in until ${t.toDateString() === new Date(now).toDateString() ? hm : `${day}, ${hm}`}`
}

// usdFormat formats dollars in the browser's locale with two decimals
// ("$2,614.69" in en-US). Made on first use and kept: building a
// NumberFormat is slow. The Metrics CSV keeps its own machine format.
let usdFormat: Intl.NumberFormat | undefined
export function cost(usd: string | undefined | null): string {
  const v = Number.parseFloat(usd ?? '')
  if (!Number.isFinite(v) || v === 0) return '$0'
  if (v < 0.01) return '<$0.01'
  usdFormat ??= new Intl.NumberFormat(undefined, { style: 'currency', currency: 'USD', minimumFractionDigits: 2, maximumFractionDigits: 2 })
  return usdFormat.format(v)
}

// tokenCount abbreviates a token count: 950, 1.2k, 12k, 1.2M.
export function tokenCount(n: number): string {
  if (!Number.isFinite(n) || n < 1000) return String(Math.max(0, Math.round(Number.isFinite(n) ? n : 0)))
  const units: [number, string][] = [
    [1e3, 'k'],
    [1e6, 'M'],
    [1e9, 'B'],
  ]
  let s = ''
  for (const [div, unit] of units) {
    const v = n / div
    s = (v < 10 ? v.toFixed(1).replace(/\.0$/, '') : String(Math.round(v))) + unit
    // 999,950 rounds to 1000k: the next unit says 1M.
    if (Number.parseFloat(s) < 1000) break
  }
  return s
}

// costChip is a cost chip's text: "$12.34 · 1.2M tok". An unknown cost is
// "n/a", never $0. Tokens are left out when there are none (costs summed
// over tasks, runs from before calls were recorded).
export function costChip(c: Pick<Cost, 'costUSD' | 'costKnown' | 'tokens'> | undefined | null): string {
  if (!c) return ''
  const usd = c.costKnown ? cost(c.costUSD) : 'n/a'
  return c.tokens > 0 ? `${usd} · ${tokenCount(c.tokens)} tok` : usd
}

// costTooltip breaks a cost chip down into what is known: tokens by type,
// calls without a cost, the legacy runs' share, or that the cost is summed
// over the current tasks.
export function costTooltip(c: Cost | undefined | null): string {
  if (!c) return ''
  const s = c.spend
  if (c.costFrom !== 'calls') return 'Summed over the current tasks, without tokens: the history database is off or could not be read.'
  if (!s) return 'Summed from the agent calls.'
  const n = (v: number) => v.toLocaleString('en-US')
  const lines = [
    `Input ${n(s.inputTokens)} · output ${n(s.outputTokens)} tokens`,
    `Cache read ${n(s.cacheReadTokens)} · cache write ${n(s.cacheWriteTokens)} tokens`,
    `${n(s.calls)} ${plural(s.calls, 'call')}`,
  ]
  if (s.unknownCalls > 0) {
    lines.push(`${n(s.unknownCalls)} ${plural(s.unknownCalls, 'call')} without a known cost, not in the sum`)
  }
  if (s.legacyCostUSD) lines.push(`${cost(s.legacyCostUSD)} from runs before calls were recorded, without tokens`)
  return lines.join('\n')
}

// deferringEngine is the engine whose usage limit deferred the run: the
// usageLimits entry marked deferred.
export function deferringEngine(run: Pick<RunStatus, 'usageLimits'>): string | undefined {
  return run.usageLimits?.find((l) => l.deferred)?.engine || undefined
}

export function shortSHA(sha: string | undefined | null): string {
  return sha ? sha.slice(0, 8) : '—'
}

export type Tone = 'neutral' | 'info' | 'progress' | 'success' | 'warning' | 'danger' | 'muted'

export const stageInfo: Record<Stage, { label: string; tone: Tone; hint: string }> = {
  pending: { label: 'Pending', tone: 'muted', hint: 'Nothing ran yet.' },
  working: { label: 'Working', tone: 'progress', hint: 'A run is requested or in progress.' },
  waiting: { label: 'Waiting', tone: 'neutral', hint: 'Waits for a free slot or for a usage limit to reset.' },
  'needs-input': { label: 'Needs input', tone: 'warning', hint: 'The agent has questions, or CI is still red after the fix rounds.' },
  ci: { label: 'In CI', tone: 'progress', hint: 'The pipeline of the last push runs or is being fixed.' },
  review: { label: 'Review', tone: 'neutral', hint: 'The merge request waits for a human.' },
  planned: { label: 'Planned', tone: 'success', hint: 'The spec agent planned the milestone.' },
  failed: { label: 'Failed', tone: 'danger', hint: 'The last run failed.' },
  blocked: { label: 'Blocked', tone: 'danger', hint: 'The task hit a safety limit and needs a human.' },
}

export function phaseTone(p: TaskPhase | undefined): Tone {
  switch (p) {
    case 'Running':
      return 'progress'
    case 'Queued':
    case 'Waiting':
    case 'Idle':
      return 'neutral'
    case 'Blocked':
      return 'danger'
    default:
      return 'muted'
  }
}

export function ciTone(s: CIState | undefined): Tone {
  switch (s) {
    case 'Success':
      return 'success'
    case 'Running':
    case 'Pending':
    case 'Fixing':
      return 'progress'
    case 'Failed':
    case 'BaseFailing':
      return 'danger'
    case 'Canceled':
      return 'neutral'
    default:
      return 'muted'
  }
}

export const ciLabel: Record<CIState, string> = {
  Pending: 'Pending',
  Running: 'Running',
  Fixing: 'Fixing',
  Success: 'Passed',
  Failed: 'Failed',
  BaseFailing: 'Failing on default branch',
  Canceled: 'Canceled',
  None: 'No pipeline',
}

// autopilotWaitingFor returns the issue a paused autopilot waits for: its
// pause ends by itself, and a run is working on that issue now.
export function autopilotWaitingFor(
  ap: { phase?: string; resumeWhenReady?: boolean; pausedFor?: number } | undefined,
  tasks: { issue?: { iid: number }; runPending: boolean }[],
): number {
  if (!ap || ap.phase !== 'Paused' || !ap.resumeWhenReady || !ap.pausedFor) return 0
  return tasks.some((t) => t.issue?.iid === ap.pausedFor && t.runPending) ? ap.pausedFor : 0
}

// duration is a run's length in minutes: "<1 min", "3 min", "1 h 5 min".
export function duration(ms: number): string {
  const min = Math.round(ms / 60000)
  return min < 1 ? '<1 min' : min < 60 ? `${min} min` : `${Math.floor(min / 60)} h ${min % 60} min`
}

// runLine describes a run: "claude/claude-sonnet-5-5 · 3 min · 07:00".
// Parts that are not known (yet) are left out.
export function runLine(
  engine: string | undefined,
  model: string | undefined,
  durationMs: number | undefined,
  start: string | undefined,
): string {
  const parts: string[] = []
  if (engine) parts.push(model ? `${engine}/${model}` : engine)
  if (durationMs !== undefined && durationMs >= 0) parts.push(duration(durationMs))
  const at = clockTime(start, Date.now())
  if (at) parts.push(at)
  return parts.join(' · ')
}

// deskTitle is the tab title: the page's h1 text before "Desk", "Milestone
// 14 · Desk", or "Desk" on a page without one, with "(3) " in front while
// the Inbox has items.
export function deskTitle(n: number, page: string | null | undefined): string {
  const name = page?.replace(/\s+/g, ' ').trim()
  const title = name ? `${name} · Desk` : 'Desk'
  return n > 0 ? `(${n}) ${title}` : title
}

// durationShort is a span of seconds in at most two units: "<1m", "45m",
// "3h 5m", "2d 4h". Zero is "0m"; a negative or invalid span is a dash.
export function durationShort(sec: number): string {
  if (!Number.isFinite(sec) || sec < 0) return '—'
  if (sec === 0) return '0m'
  if (sec < 60) return '<1m'
  const min = Math.floor(sec / 60)
  if (min < 60) return `${min}m`
  const h = Math.floor(min / 60)
  if (h < 24) return min % 60 ? `${h}h ${min % 60}m` : `${h}h`
  const d = Math.floor(h / 24)
  return h % 24 ? `${d}d ${h % 24}h` : `${d}d`
}
