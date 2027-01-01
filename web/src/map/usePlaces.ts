// The places of the cards on one map of the live map: the whole one, or that of a project
// (usePast.ts). They are kept in this browser, apart for a window that is higher than wide
// and one that is wider than high.
import { shallowRef } from 'vue'
import type { MapCard } from '../generated/views'
import type { Folded } from './atWork'
import { bandOf, emptyLayout, lowest, memoryFrom, place, type Held, type Layout, type Memory } from './places'

// Space is the free part of the map's window in pixels, without the edges, the bar on top
// and the panel's column: w is the width without that one.
export interface Space {
  w: number
  h: number
  column: number
}

export interface PlacesOf {
  // key is where they are kept, null while there is no such map.
  key: (form: 'wide' | 'tall') => string | null
  // cards are what is laid out, null before it has come.
  cards: () => Pick<Folded, 'cards' | 'links' | 'parts'> | null
  window: () => Space
  // guess: the list shows, so the window is a guess.
  guess: () => boolean
  asked: () => string | null
  find: (id: string) => Pick<MapCard, 'parent'> | undefined
  // finish adds what else is on the map. opening: in a new window.
  finish?: (layout: Layout, at: Space, opening: boolean) => Layout
}

export function usePlaces(of: PlacesOf) {
  const layout = shallowRef(emptyLayout())
  // drawn are the links and the parts that belong to the layout: a map that waits behind
  // another one keeps them as they were.
  const drawn = shallowRef<Pick<Folded, 'links' | 'parts'>>({ links: [], parts: new Map() })
  let tall = false
  let memory: Memory | null = null
  // guessed: the columns were chosen while the list showed. low is the height of
  // the lowest rows in the layout, wide the width it was made for.
  let guessed = false
  let low = 0
  let wide = 0
  // unfolded are the milestones whose merged issues are unfolded.
  const unfolded = new Set<string>()
  const key = () => of.key(tall ? 'tall' : 'wide')
  function kept(): Memory {
    try {
      return memoryFrom(localStorage.getItem(key() ?? ''))
    } catch {
      // Storage is blocked: a new layout.
      return memoryFrom(null)
    }
  }
  // lay gives every card its place. held is the milestone whose places stay (Map.vue).
  function lay(held: Held | null = null) {
    const all = of.cards()
    if (!all || !key()) return
    const now = of.window()
    const aspect = now.w / now.h
    const free = now.w - now.column
    const resized = now.w !== wide
    wide = now.w
    if (aspect < 1 !== tall) {
      tall = aspect < 1
      memory = null
    }
    // The columns are chosen for the window as it is now, and then stay: the bars
    // of a phone come and go.
    const opening = !memory
    if (opening) guessed = of.guess()
    memory ??= kept()
    low = lowest(free, tall)
    const next = place(all.cards, all.links, memory, aspect, opening, held, free, { page: now.w, open: unfolded })
    layout.value = of.finish?.(next, now, opening || resized) ?? next
    drawn.value = { links: all.links, parts: all.parts }
    try {
      localStorage.setItem(key()!, JSON.stringify(memory))
    } catch {
      // The places then last as long as the page.
    }
    if (opening) placeFor(of.asked())
  }
  function fold(id: string, held: Held | null) {
    if (!unfolded.delete(id)) unfolded.add(id)
    lay(held)
  }
  // placeFor gives a card one asks for its place: it may be new in the milestone in
  // view, or folded with the merged issues.
  function placeFor(id: string | null) {
    const { parent } = of.find(id ?? '') ?? {}
    if (!id || !parent || layout.value.placed.has(id)) return
    lay()
    if (layout.value.placed.has(id) || !layout.value.stands.get(parent)?.fold || unfolded.has(parent)) return
    unfolded.add(parent)
    lay()
  }
  // fitRows: the panel's column takes free width, so the rows of a milestone may have to
  // be higher, so that one can hit them. Nothing else is laid out for it: whether two
  // large cards stand side by side follows from the whole page.
  function fitRows(held: Held | null) {
    const { w, column } = of.window()
    if (of.cards() && !of.guess() && (of.finish || bandOf(w) !== layout.value.band || lowest(w - column, tall) !== low)) lay(held)
  }
  function onSize(held: Held | null) {
    const { w, h } = of.window()
    if (guessed) memory = null
    if (guessed || w / h < 1 !== tall) lay()
    else fitRows(held)
  }
  // reset: another project's map opens.
  function reset() {
    memory = null
    unfolded.clear()
    layout.value = emptyLayout()
  }
  return { layout, drawn, lay, fold, placeFor, fitRows, onSize, reset }
}
