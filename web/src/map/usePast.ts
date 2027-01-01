// What is on the map of one project beside its cards of the stream: its finished
// milestones on a shelf (past.ts). They are loaded when that map opens and when the number
// of them changes. Nothing moves while one looks: one that ends keeps its old place free
// and gets a line above the months, until one leaves.
import { computed, ref, shallowRef, watch } from 'vue'
import { getPastMilestones, LoginRequiredError } from '../client'
import type { MapCard, PastMilestones } from '../generated/views'
import type { Folded } from './atWork'
import { rem } from './face'
import { frameOf, freshIn, keptFrom, monthID, monthOf, notesOf, onShelf, pastCard, pastID, shelfCards, withShelf, without, type AnyCard } from './past'
import type { Layout } from './places'
import type { Space } from './usePlaces'

type Cards = Pick<Folded, 'cards' | 'links' | 'parts'>

export function usePast(project: () => MapCard | null, sent: () => Cards | null) {
  const past = shallowRef<PastMilestones | null>(null)
  const failed = ref(false)
  // open is the older month one opened, such as 2026-11.
  const open = ref<string | null>(null)
  // late are the milestones that ended while one looks.
  const late = shallowRef<ReadonlySet<number>>(new Set())
  // ended are the cards they had on this map, and the links of those.
  let ended: Pick<Cards, 'cards' | 'links'> = { cards: [], links: [] }
  let was: Cards | null = null
  let frame = 0
  let idle = false

  let seq = 0
  // again: one asked for it, so the whole shelf is laid out anew.
  async function load(again = false) {
    const mine = ++seq
    const p = project()
    if (!p) return
    failed.value = false
    try {
      const answer = await getPastMilestones(p.namespace, p.project)
      if (mine !== seq) return
      const had = past.value
      // A database that does not answer for a moment takes nothing off the shelf.
      const kept = keptFrom(had, answer)
      const next = kept ?? answer
      failed.value = !!kept
      const fresh = had && (!again || kept) && had.history === next.history && had.more === next.more ? freshIn(had.milestones, next.milestones) : null
      const all = new Set([...late.value, ...(fresh ?? []).map((m) => m.iid)])
      late.value = fresh && all.size <= 4 ? all : new Set()
      past.value = next
    } catch (e) {
      if (mine === seq && !(e instanceof LoginRequiredError)) failed.value = true
    }
  }
  const id = computed(() => project()?.id ?? null)
  watch(
    id,
    () => {
      past.value = was = null
      open.value = null
      late.value = new Set()
      ended = { cards: [], links: [] }
      frame = 0
    },
    { flush: 'sync' },
  )
  watch([id, () => project()?.projectInfo?.done ?? 0], () => void load(), { immediate: true })

  // The stream still has a milestone that is done until all its tasks are: it has its card.
  const cards = computed(() => {
    const p = project()
    const live = new Set(sent()?.cards.map((c) => c.id))
    return new Map(p && past.value ? past.value.milestones.filter((m) => !live.has(pastID(p.id, m.iid))).map((m) => [pastID(p.id, m.iid), pastCard(p, m, monthID(p.id, monthOf(m.doneAt)))]) : [])
  })
  const shelf = computed(() => {
    const p = project()
    const here = (past.value?.milestones ?? []).filter((m) => p && cards.value.has(pastID(p.id, m.iid)))
    return {
      cards: p ? shelfCards(p, here.filter((m) => !late.value.has(m.iid)), open.value) : [],
      ended: p ? here.filter((m) => late.value.has(m.iid)).map((m) => ({ ...cards.value.get(pastID(p.id, m.iid))!, parent: p.id })) : [],
      state: failed.value ? ('failed' as const) : past.value ? ('known' as const) : ('loading' as const),
      history: past.value?.history ?? true,
      more: past.value?.more ?? false,
    }
  })

  // notes are the lines around the shelf, for the list.
  const notes = computed(() => Object.values(notesOf({ ...shelf.value, idle: !sent()?.cards.some((c) => c.kind !== 'project') })).filter((n) => n !== undefined))

  // laid are the cards that take a place: those of the stream, and those of a milestone
  // that ended meanwhile, which are not drawn.
  function laid(): Cards | null {
    const now = sent()
    if (!now) return null
    const has = new Set(now.cards.map((c) => c.id))
    const gone = new Map((was?.cards ?? []).filter((c) => c.kind === 'milestone' && !has.has(c.id)).map((c) => [c.id, c]))
    // Of a milestone: the cards in it, and what hangs on those.
    for (const c of was?.cards ?? []) if (gone.has(c.parent ?? '') && !has.has(c.id)) gone.set(c.id, c)
    const all = [...ended.cards, ...gone.values()].filter((c) => !has.has(c.id))
    const of = new Set(all.map((c) => c.id))
    ended = { cards: all, links: [...ended.links, ...(was?.links ?? [])].filter((l, i, every) => (of.has(l.from) || of.has(l.to)) && every.findIndex((x) => x.from === l.from && x.to === l.to && x.kind === l.kind) === i) }
    was = now
    return all.length ? { ...now, cards: [...now.cards, ...all], links: [...now.links, ...ended.links] } : now
  }

  function finish(layout: Layout, { w, h, column }: Space, opening: boolean): Layout {
    const gone = new Set(ended.cards.map((c) => c.id))
    const none = !gone.size && ![...layout.placed.values()].some((p) => p.card.kind !== 'project')
    // The width stays while one looks, so that the shelf does.
    if (opening || !frame || none !== idle || layout.all.w > frame) frame = frameOf(layout.all, { w, h }, { idle: none, tall: layout.tall })
    idle = none
    return withShelf(without(layout, gone), { ...shelf.value, idle }, { frame, free: w - column, rem: rem() })
  }

  const monthIn = (x: string) => {
    const c = cards.value.get(x)
    return c ? c.pastInfo!.month : (/\/past\/([^/]+)$/.exec(x)?.[1] ?? null)
  }
  // show opens the month that a card of the shelf is in. toggle opens it or closes it.
  const show = (x: string | null) => {
    const month = x && monthIn(x)
    if (month && !shelf.value.cards.some((c) => c.id === x && (!c.monthInfo || c.monthInfo.open)) && !shelf.value.ended.some((c) => c.id === x)) open.value = month
  }
  const toggle = (x: string) => {
    const month = monthIn(x)
    open.value = open.value === month ? null : month
  }
  return { past, cards, shelf, notes, laid, finish, show, toggle, again: () => load(true), get: (x: string): AnyCard | undefined => cards.value.get(x) ?? shelf.value.cards.find((c) => c.id === x && onShelf(c)) }
}
