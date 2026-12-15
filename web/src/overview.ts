import { costChip } from './format.ts'
import type { OverviewView, UsageCap, UsageLimit, WorkingNow } from './types'

// StripChip is one figure of the dashboard's summary strip (decision 4).
// inbox: the chip links to the Inbox.
export interface StripChip {
  id: 'running' | 'paused' | 'waiting' | 'needsYou' | 'spendToday' | 'spend7d'
  value: string
  label: string
  inbox?: boolean
  // costs: the chip links to the Costs page's last 7 days (decision D362-P1).
  costs?: boolean
  // warn: a count that asks for someone (paused, needs you) above zero.
  warn?: boolean
}

// overviewStrip formats the strip: the milestone counts, the needs-you
// count and the spend of today and the last 7 days. A spend the server did
// not send (no history database) is left out: unknown, not $0.
export function overviewStrip(o: OverviewView): StripChip[] {
  const chips: StripChip[] = [
    { id: 'running', value: String(o.running), label: 'running' },
    { id: 'paused', value: String(o.paused), label: 'paused', warn: o.paused > 0 },
    { id: 'waiting', value: String(o.waiting), label: 'waiting' },
    { id: 'needsYou', value: String(o.needsYou), label: 'need you', inbox: true, warn: o.needsYou > 0 },
  ]
  if (o.spendToday) chips.push({ id: 'spendToday', value: costChip(o.spendToday), label: 'today', costs: true })
  if (o.spend7d) chips.push({ id: 'spend7d', value: costChip(o.spend7d), label: 'last 7 days', costs: true })
  return chips
}

// finishingLabel is the Overview card's "N finishing" when done milestones
// are still held open (R7 Decision 6). Absent or 0 yields nothing.
export function finishingLabel(n: number | undefined): string | undefined {
  return n && n > 0 ? `${n} finishing` : undefined
}

// activeLimits are the usage limits still in force at now, soonest end
// first.
export function activeLimits(limits: UsageLimit[] | undefined, now: number): UsageLimit[] {
  return (limits ?? [])
    .filter((l) => Date.parse(l.until) > now)
    .sort((a, b) => Date.parse(a.until) - Date.parse(b.until))
}

// activeUsageCap is the project's usage cap while until is still ahead of
// now: the panel hides the line between polls without a reload.
export function activeUsageCap(cap: UsageCap | undefined, now: number): UsageCap | undefined {
  return cap && Date.parse(cap.until) > now ? cap : undefined
}

// usageCapLine is the Overview Engine usage warning: window, used percent,
// cap and the local clock time of until.
export function usageCapLine(cap: UsageCap, untilLabel: string): string {
  return `Usage cap reached (${cap.engine} ${cap.window} ${cap.percent} % of ${cap.capPercent} %) until ${untilLabel}`
}

// OverviewEngine is one project in the Overview's Engine usage section.
export interface OverviewEngine {
  key: string
  w: WorkingNow
  limits: UsageLimit[]
  usageCap?: UsageCap
}

// overviewEngines lists each project once that has engine usage, an active
// limit or an active usage cap (a cap alone is enough).
export function overviewEngines(working: readonly WorkingNow[] | undefined, now: number): OverviewEngine[] {
  const seen = new Map<string, WorkingNow>()
  for (const w of working ?? []) {
    const key = `${w.namespace}/${w.project}`
    const cap = activeUsageCap(w.usageCap, now)
    if (!seen.has(key) && (w.engineUsage?.length || activeLimits(w.usageLimits, now).length || cap)) {
      seen.set(key, w)
    }
  }
  return [...seen.entries()].map(([key, w]) => ({
    key,
    w,
    limits: activeLimits(w.usageLimits, now),
    usageCap: activeUsageCap(w.usageCap, now),
  }))
}
