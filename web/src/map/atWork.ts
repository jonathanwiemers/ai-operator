// An issue at work is one card on the live map: it takes in its agent, its merge
// requests and their pipelines (docs/specs/desk-live-map.spec.md, "L2. The large
// card"). The stream has all of them, since old links, Find, the panel and the
// pages need each one; here they are folded for what is drawn. No DOM here: node
// tests it.
import type { MapCard, MapLink, MapPipelineJobs, MapSnapshot } from '../generated/views'
import type { AnyCard } from './past'

const atWork = ['running', 'slow', 'overdue', 'failed', 'needsYou']

// isLarge: this issue is a large card. One the autopilot has begun stays one between
// two runs and until it is merged, else it would shrink and grow at every limit.
export function isLarge(c: Pick<AnyCard, 'kind' | 'state' | 'needs' | 'issueInfo'>): boolean {
  if (c.kind !== 'issue' || c.state === 'done') return false
  return atWork.includes(c.state) || !!c.needs?.length || (c.issueInfo?.state === 'active' && !!c.issueInfo.facts)
}

// namedOf are the issues at work that a milestone names while their cards are too
// small, up to three or as many as rows has room for, with a row for how many more
// there are. One that needs its owner, or is late, comes first.
export function namedOf(large: MapCard[], rows: number): { cards: MapCard[]; more: number } {
  const urgent = (c: MapCard) => (c.needs?.length || c.state === 'needsYou' ? 0 : c.state === 'failed' || c.state === 'overdue' ? 1 : 2)
  const most = Math.min(3, large.length, Math.max(0, rows))
  const n = most < large.length && most === rows ? Math.max(0, most - 1) : most
  return { cards: large.map((c, i) => ({ c, i })).sort((a, b) => urgent(a.c) - urgent(b.c) || a.i - b.i).slice(0, n).map(({ c }) => c), more: rows > 0 ? large.length - n : 0 }
}

// doneCounts are how many of these issues are merged, closed and skipped: each of them
// is done, but only the first is merged.
export const doneCounts = (cards: MapCard[]) =>
  (['merged', 'closed', 'skipped'] as const)
    .map((word) => ({ word, n: cards.filter((c) => (c.issueInfo?.state === 'closed' || c.issueInfo?.state === 'skipped' ? c.issueInfo.state : 'merged') === word).length }))
    .filter((c) => c.n)

// Parts are what works on an issue: its agent, its merge request with those of its
// companions, and the pipelines that run for them. release is the card of its release,
// which stays one of its own.
export interface Parts {
  agent?: MapCard
  merges: MapCard[]
  pipelines: MapCard[]
  release?: MapCard
}

// allOf are a card and what it took in: Find looks in all of them.
export const allOf = (c: MapCard, parts?: Map<string, Parts>): MapCard[] => {
  const { agent, merges = [], pipelines = [] } = parts?.get(c.id) ?? {}
  return [c, ...(agent ? [agent] : []), ...merges, ...pipelines]
}

export interface Folded {
  cards: MapCard[]
  links: MapLink[]
  // took is the issue of each card taken in, parts what each issue took in.
  took: Map<string, string>
  parts: Map<string, Parts>
  // leadsTo is the card an address leads to: the issue for one it took in, and for
  // an agent that has ended the issue it worked on.
  leadsTo: (id: string) => string
}

export function fold({ cards, links }: Pick<MapSnapshot, 'cards' | 'links'>): Folded {
  const byId = new Map(cards.map((c) => [c.id, c]))
  const took = new Map<string, string>()
  const parts = new Map<string, Parts>(cards.filter(isLarge).map((c) => {
    const release = c.issueInfo?.facts?.release && byId.get(`${c.parent}/r${c.issueInfo.facts.release.id}`)
    return [c.id, { merges: [], pipelines: [], ...(release && { release }) }]
  }))
  // A pipeline tests a merge request, which has to be taken in before it.
  for (const kind of ['agent', 'mergeRequest', 'pipeline'] as const)
    for (const l of links) {
      const c = byId.get(l.from)
      if (c?.kind !== kind || (l.kind !== 'on' && l.kind !== 'belongs')) continue
      const issue = took.get(l.to) ?? l.to
      const to = parts.get(issue)
      if (!to || took.has(c.id)) continue
      took.set(c.id, issue)
      if (kind === 'agent') to.agent ??= c
      else to[kind === 'pipeline' ? 'pipelines' : 'merges'].push(c)
    }
  const seen = new Set<string>()
  const drawn = links.flatMap((l) => {
    const [from, to] = [took.get(l.from) ?? l.from, took.get(l.to) ?? l.to]
    const key = `${l.kind} ${from} ${to}`
    if (from === to || seen.has(key)) return []
    seen.add(key)
    return from === l.from && to === l.to ? l : { ...l, from, to }
  })
  const leadsTo = (id: string) => {
    if (byId.has(id)) return took.get(id) ?? id
    const [, project, task] = /^([^/]+\/[^/]+)\/t\/([^/]+)$/.exec(id) ?? []
    return (task && cards.find((c) => c.issueInfo?.task === task && `${c.namespace}/${c.project}` === project)?.id) || id
  }
  return { cards: cards.filter((c) => !took.has(c.id)), links: drawn, took, parts, leadsTo }
}

// given are the pipelines with their jobs, so that one that did not change stays the
// same object and is not drawn again.
const given = new WeakMap<MapCard, { of: MapPipelineJobs; card: MapCard }>()

// withJobs gives each pipeline its jobs, which the stream sends on the card of its
// issue alone.
export function withJobs(m: MapSnapshot): MapSnapshot {
  const jobs = new Map<string, MapPipelineJobs>(m.cards.flatMap((c) => (c.kind === 'issue' ? (c.pipelines ?? []).map((p) => [`${c.id} ${p.jobs.pipelineID}`, p] as const) : [])))
  if (!jobs.size) return m
  const byId = new Map(m.cards.map((c) => [c.id, c]))
  const next = (id: string) => m.links.find((l) => l.from === id && (l.kind === 'on' || l.kind === 'belongs'))?.to
  return {
    ...m,
    cards: m.cards.map((c) => {
      if (c.kind !== 'pipeline' || c.pipelines) return c
      const tests = byId.get(next(c.id) ?? '')
      const issue = tests?.kind === 'issue' ? tests.id : next(tests?.id ?? '')
      const of = jobs.get(`${issue} ${c.iid}`)
      if (!of) return c
      const had = given.get(c)
      if (had?.of === of) return had.card
      const card = { ...c, pipelines: [of] }
      given.set(c, { of, card })
      return card
    }),
  }
}
