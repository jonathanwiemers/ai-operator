// The nav's meters (RailNav.vue): the usage windows, the usage cap line and
// one row per engine credit, from the projects' status, newest observedAt per
// engine.
import { absTime, resetLabel, windowLabel } from './format.ts'
import type { EngineCredit, EngineUsage, UsageCap } from './generated/api'

export interface CreditMeter {
  key: string
  label: string
  percent: number
  left: string
  reset: { text: string; past: boolean } | null
  resetTitle: string
}

export function creditMeters(projects: { engineCredits?: EngineCredit[] }[] | null, now: number): CreditMeter[] {
  const byEngine = new Map<string, EngineCredit>()
  for (const p of projects ?? []) {
    for (const c of p.engineCredits ?? []) {
      const prev = byEngine.get(c.engine)
      if (!prev || Date.parse(c.observedAt) > Date.parse(prev.observedAt)) byEngine.set(c.engine, c)
    }
  }
  return [...byEngine.values()].map((c) => {
    const usd = Number(c.usd)
    const spent = Number(c.spentUSD)
    const share = usd > 0 ? (spent / usd) * 100 : 100
    return {
      key: `${c.engine} credit`,
      label: `${c.engine} credit`,
      percent: Math.min(100, Math.max(0, Math.round(share))),
      left: `$${Math.max(0, Math.floor(usd - spent))} left`,
      reset: resetLabel(c.resetsAt, now),
      resetTitle: absTime(c.resetsAt),
    }
  })
}

export interface UsageMeter {
  key: string
  engine: string
  label: string
  percent: number
  reset: { text: string; past: boolean } | null
  resetTitle: string
  // past: the window's reset has passed, so percent is the last reading from
  // before it; title says so (the row's tooltip), '' while current.
  past: boolean
  // stale: the account reading could not be refreshed; the last good value is
  // retained but marked rather than presented as a fresh observation.
  stale: boolean
  title: string
}

// usageMeters are the nav's usage rows: one per window of each engine, from
// the projects' status.engineUsage, newest observedAt per engine. Readings
// come only with the engine's own calls (nothing polls), so a window whose
// reset passed keeps its last percent and is marked past.
export function usageMeters(projects: { engineUsage?: EngineUsage[] }[] | null, now: number): UsageMeter[] {
  const byEngine = new Map<string, EngineUsage>()
  for (const p of projects ?? []) {
    for (const u of p.engineUsage ?? []) {
      const prev = byEngine.get(u.engine)
      if (!prev || Date.parse(u.observedAt) > Date.parse(prev.observedAt)) byEngine.set(u.engine, u)
    }
  }
  return [...byEngine.values()].flatMap((u) =>
    (u.windows ?? []).map((w) => {
      const reset = resetLabel(w.resetsAt, now)
      const past = !!reset?.past
      const stale = u.status === 'stale'
      return {
        key: `${u.engine} ${w.name}`,
        engine: u.engine,
        label: `${u.engine} ${windowLabel(w.name)}`,
        percent: w.percent,
        reset,
        resetTitle: absTime(w.resetsAt),
        past,
        stale,
        title: stale
          ? `stale reading from ${absTime(u.observedAt)}; the next refresh could not be completed`
          : past
            ? `${w.percent} % before the reset at ${absTime(w.resetsAt)}; the next ${u.engine} call brings a new reading`
            : '',
      }
    }),
  )
}

export interface UsageCapInfo {
  // cap is the lowest effective cap below 100 (100 when off).
  cap: number
  off: boolean
  // until is the latest hold that is still ahead, null without one.
  until: string | null
  // title names each cap with its projects when the caps differ, else ''.
  title: string
}

const capNames = 5

// usageCapInfo is the nav's usage cap line and the tick on the claude bars:
// the lowest status.usageCapPercent of the listed projects, and the latest
// hold ahead. null when no project carries the field.
export function usageCapInfo(
  projects: { name?: string; usageCapPercent?: number; usageCap?: UsageCap }[] | null,
  now: number,
): UsageCapInfo | null {
  const byCap = new Map<number, string[]>()
  let until: string | null = null
  for (const p of projects ?? []) {
    if (p.usageCapPercent) byCap.set(p.usageCapPercent, [...(byCap.get(p.usageCapPercent) ?? []), p.name ?? ''])
    const u = p.usageCap?.until
    if (u && Date.parse(u) > now && (!until || Date.parse(u) > Date.parse(until))) until = u
  }
  if (!byCap.size) return null
  const caps = [...byCap.keys()].sort((a, b) => a - b)
  const below = caps.filter((c) => c < 100)
  const title =
    caps.length > 1
      ? caps
          .map((c) => {
            const names = byCap.get(c)!
            const more = names.length > capNames ? `, … and ${names.length - capNames} more` : ''
            return `${c >= 100 ? 'off' : `${c} %`}: ${names.slice(0, capNames).join(', ')}${more}`
          })
          .join(' · ')
      : ''
  const cap = below[0] ?? 100
  return { cap, off: cap >= 100, until, title }
}
