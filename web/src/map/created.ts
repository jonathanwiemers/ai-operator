// A draft of a plan becomes a milestone, and its card goes when that one's comes. An
// address of the draft, or of a requirement in it, then leads to the milestone: at once
// for one who still looks at it, but not while one types, and later for an old address.
import { ref, shallowReactive, watch } from 'vue'
import type { MapCard, PlanView } from '../generated/views'

interface DraftAddress {
  id: string
  namespace: string
  project: string
  plan: string
  key: number
}

// draftOf reads the draft out of the address of its card or of a requirement in it.
export function draftOf(address: string | null): DraftAddress | null {
  const m = /^(([^/]+)\/([^/]+)\/plan\/([^/]+)\/d(\d+))(?:\/r\d+)?$/.exec(address ?? '')
  return m && { id: m[1]!, namespace: m[2]!, project: m[3]!, plan: m[4]!, key: Number(m[5]) }
}
export const milestoneID = (c: { namespace: string; project: string }, iid: number) => `${c.namespace}/${c.project}/m${iid}`

// useCreated gives lead, the card an address leads to, and asking, while it waits for the
// plan to say so: the address has to stay until then. at is the address, cards what is
// on the map, null before it has come, typing whether one writes in the panel, and
// getPlan the request (client.ts).
type GetPlan = (namespace: string, project: string, plan: string) => Promise<Pick<PlanView, 'drafts'>>
export function useCreated(at: () => string | null, cards: () => Map<string, MapCard> | null, typing: () => boolean, getPlan: GetPlan) {
  const became = shallowReactive(new Map<string, string>())
  const asking = ref('')
  const lead = (id: string) => became.get(draftOf(id)?.id ?? '') ?? id
  const here = (id: string) => draftOf(at())?.id === id
  function keep(d: Pick<DraftAddress, 'id' | 'namespace' | 'project'>, iid = 0) {
    const to = milestoneID(d, iid)
    if (iid > 0 && cards()?.has(to) && !(here(d.id) && typing())) became.set(d.id, to)
  }
  // ask: the map no longer knows the draft, the plan does.
  async function ask(d: DraftAddress) {
    asking.value = d.id
    const plan = await getPlan(d.namespace, d.project, d.plan).catch(() => null)
    if (here(d.id)) keep(d, plan?.drafts.find((x) => x.key === d.key)?.createdMilestoneIID)
    if (asking.value === d.id) asking.value = ''
  }
  // After the map has drawn itself without the draft: the camera then goes on.
  watch(
    cards,
    (now, was) => {
      for (const c of was?.values() ?? []) {
        if (c.kind !== 'draft' || now?.has(c.id)) continue
        if (c.draftInfo?.createdMilestoneIID) keep(c, c.draftInfo.createdMilestoneIID)
        else if (here(c.id)) void ask(draftOf(c.id)!)
      }
    },
    { flush: 'post' },
  )
  watch(
    [at, () => !!cards()],
    () => {
      const d = draftOf(at())
      if (d && cards() && !cards()!.has(d.id) && !became.has(d.id)) void ask(d)
    },
    { immediate: true },
  )
  return { lead, asking }
}
