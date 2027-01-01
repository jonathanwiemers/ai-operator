import type { MapCard, MapChange, MapSnapshot, PlanDraftView, PlanOverview, PlanView } from '../../src/generated/views'
import { map } from './map'
import { createdPlan } from './plans'

// A plan that takes shape on the live map: what the planner answers, and the cards the
// server makes of it.
export const planID = 'team-a/shop/plan/payments'
export const draftID = (key: number) => `${planID}/d${key}`

const blank = (key: number, title: string, requirements: string[], rest: Partial<PlanDraftView> = {}): PlanDraftView => ({
  key,
  title,
  revision: 1,
  companions: [],
  requirements: requirements.map((title, i) => ({ number: String(i + 1), title })),
  removed: [],
  draft: [`# ${title}`, ...requirements.map((r, i) => `- **R${i + 1}** ${r}`)].join('\n\n'),
  ...rest,
})
// first is the draft of the planner's first answer. In the second one its export became a
// draft of its own.
export const first = blank(1, 'Payments page', ['One list with every payment', 'Filter by provider', 'Export as CSV'])
const second = blank(1, 'Payments page', ['One list with every payment', 'Filter by provider and by day'], { revision: 2, change: 'changed', canUndo: true, removed: [{ number: '3', title: 'Export as CSV' }] })
export const changed: PlanDraftView = { ...second, requirements: second.requirements.map((r, i) => (i ? { ...r, change: 'changed' } : r)) }
export const added = blank(2, 'CSV export', ['Export the list as CSV'], { change: 'new' })

export const planOf = (drafts: PlanDraftView[], rest: Partial<PlanView> = {}): PlanView => ({
  ...createdPlan('shop', 'payments', { message: 'A page with all payments', title: 'Payments' }),
  phase: 'Ready',
  drafts,
  ...rest,
})

// cardsOf are the cards of a plan, as the server sends them.
export function cardsOf(p: PlanView): MapCard[] {
  const at = { namespace: p.namespace, project: p.project }
  const plan: MapCard = { ...at, id: planID, kind: 'plan', parent: 'team-a/shop', title: p.title, state: p.phase === 'Starting' ? 'running' : 'waiting', planInfo: { name: p.name, phase: p.phase, drafts: p.drafts.filter((d) => !d.createdMilestoneIID).map((d) => d.title) } }
  return [
    plan,
    ...p.drafts.flatMap((d, i): MapCard[] => {
      const state = d.createdMilestoneIID ? 'done' : 'waiting'
      return [
        { ...at, id: draftID(d.key), kind: 'draft', parent: planID, title: d.title, state, draftInfo: { plan: p.name, key: d.key, position: i + 1, revision: d.revision, requirements: d.requirements.length, change: d.change, canUndo: d.canUndo, undone: d.undone, removed: d.removed, createdMilestoneIID: d.createdMilestoneIID } },
        ...d.requirements.map((r, j): MapCard => ({ ...at, id: `${draftID(d.key)}/r${r.number}`, kind: 'requirement', parent: draftID(d.key), title: r.title, state, requirementInfo: { plan: p.name, draft: d.key, number: r.number, position: j + 1, change: r.change } })),
      ]
    }),
  ]
}
const owns = (to: string) => ({ from: 'team-a/shop', to, kind: 'owns' as const })
export const changeTo = (p: PlanView): Partial<MapChange> => ({ cards: cardsOf(p), links: [owns(planID)] })

// before is the map without a plan, withPlan the one with this plan.
const old = 'team-a/shop/plan-loyalty'
export const before: MapSnapshot = { ...map, cards: map.cards.filter((c) => c.id !== old).map((c) => ({ ...c, needs: undefined })), links: map.links.filter((l) => l.to !== old) }
export const withPlan = (p: PlanView): MapSnapshot => ({ ...before, cards: [...before.cards, ...cardsOf(p)], links: [...before.links, owns(planID)] })

// milestone118 is what the first draft became: it waits for its turn.
export const milestone118: MapCard = { namespace: 'team-a', project: 'shop', id: 'team-a/shop/m118', kind: 'milestone', parent: 'team-a/shop', milestoneIID: 118, iid: 118, title: first.title, state: 'waiting', milestoneInfo: { state: 'waiting', merged: 0, total: 0, position: 3 } }
export const created = (d: PlanDraftView): PlanDraftView => ({ ...d, change: undefined, canUndo: undefined, removed: [], createdMilestoneIID: 118, createdMilestoneURL: 'https://gitlab.example.com/team-a/shop/-/milestones/118', requirements: d.requirements.map(({ number, title }) => ({ number, title })) })
export const placeTaken: Partial<MapChange> = { cards: [milestone118], links: [owns(milestone118.id)], gone: cardsOf(planOf([first])).slice(1).map((c) => c.id) }

const project = (name: string, steer: boolean, dormant?: boolean) => ({ namespace: 'team-a', name, path: `team-a/${name}`, steer, dormant })
export const overviewOf = (...steer: string[]): PlanOverview => ({ plans: [], projects: [project('shop', steer.includes('shop')), project('docs', steer.includes('docs')), project('attic', true, true)] })
