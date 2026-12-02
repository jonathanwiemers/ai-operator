// The nav's credit meters (RailNav.vue): one row per engine credit, from the
// projects' status.engineCredits, newest observedAt per engine.
import { absTime, resetLabel } from './format.ts'
import type { EngineCredit } from './generated/api'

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
