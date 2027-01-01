// The addresses of the live map: /map?in=<project>&at=<card>&page=1&view=list. Every
// link and navigation on the map is built here, so that one stays on the map one is on:
// the whole one, or that of a project (in). No DOM here: node tests it.
import type { InjectionKey, Ref } from 'vue'

export interface Place {
  // inside is the project whose map one is on, null on the whole map.
  inside?: string | null
  at?: string | null
  page?: boolean
  list?: boolean
}

// projectOf is the project a card is in: ids are paths.
export const projectOf = (id: string) => id.split('/').slice(0, 2).join('/')

// queryOf is the query of a place. A card of another project is not on the map of this
// one, so its address leads to the whole map.
export const queryOf = ({ inside, at, page, list }: Place) => ({
  in: inside && (!at || projectOf(at) === inside) ? inside : undefined,
  view: list ? 'list' : undefined,
  at: at ?? undefined,
  page: at && page ? '1' : undefined,
})
export const mapAt = (place: Place) => ({ name: 'map' as const, query: queryOf(place) })

// pageAt is the address of a card's page, over the map or its list. state says where it
// was opened from, so that Back to the map is a step back when it was the map.
export const pageAt = (at: string, from: 'map' | 'page' = 'map', place: Omit<Place, 'at' | 'page'> = {}) => ({ ...mapAt({ ...place, at, page: true }), state: { mapPage: from } })

// insideKey is the project whose map a card, a page or the list is on.
export const insideKey = Symbol('inside') as InjectionKey<Readonly<Ref<string | null>>>
