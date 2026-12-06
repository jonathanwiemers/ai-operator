import type { Tone } from './format'
import type { TurnWeb, WebSource } from './generated/store'

// The web sources of a plan chat turn (TurnSources) and of the plan
// (PlanSources). Their text comes from web pages: it renders as plain text.

interface Rating {
  text: string
  tone: Tone
}
// Not used is neutral too: the muted badge tone reaches only 3.98:1 (axe).
const notUsed: Rating = { text: 'Not used', tone: 'neutral' }
const ratings: Partial<Record<number, Rating>> = {
  3: { text: 'Decisive', tone: 'success' },
  2: { text: 'Useful', tone: 'info' },
  1: { text: 'Checked', tone: 'neutral' },
}

// helpfulLabel is the word and badge tone of a rating, 3 Decisive to
// 0 Not used; a rating out of range counts as Not used.
export function helpfulLabel(n: number): Rating {
  return ratings[n] ?? notUsed
}

const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`

// turnSourcesLabel is the trigger of a turn's Sources list: "Sources (n) ·
// m searches", only the parts that are not zero; empty when both are.
export function turnSourcesLabel(web: TurnWeb | undefined): string {
  const n = web?.sources?.length ?? 0
  const m = web?.searches?.length ?? 0
  return [n ? `Sources (${n})` : '', m ? plural(m, 'search', 'searches') : ''].filter(Boolean).join(' · ')
}

// sortedSources are a turn's pages by rating, highest first; equal ratings
// keep their order.
export function sortedSources(sources: WebSource[] | undefined): WebSource[] {
  return [...(sources ?? [])].sort((a, b) => b.helpful - a.helpful)
}

// turnsLabel is how many turns used a source: "in 1 turn", "in 3 turns".
export function turnsLabel(n: number): string {
  return `in ${plural(n, 'turn', 'turns')}`
}
