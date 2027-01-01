// The browser's copy of the live map: the event "map" replaces it, "change"
// changes it (docs/specs/desk-live-map.spec.md, "Server").
import type { MapCard, MapChange, MapLink, MapSnapshot } from '../generated/views'

const linkKey = (l: MapLink) => `${l.kind} ${l.from} ${l.to}`

// applyChange is the map m with a change. A card that did not change stays the
// same object, so only what did is drawn again.
export function applyChange(m: MapSnapshot, c: MapChange): MapSnapshot {
  const cards = new Map(m.cards.map((x) => [x.id, x]))
  for (const id of c.gone ?? []) cards.delete(id)
  for (const x of c.cards ?? []) cards.set(x.id, x)
  const links = new Map(m.links.map((l) => [linkKey(l), l]))
  for (const l of c.goneLinks ?? []) links.delete(linkKey(l))
  for (const l of c.links ?? []) links.set(linkKey(l), l)
  return { cards: [...cards.values()].sort(byID), links: [...links.values()].sort(byEnds), problems: c.problems ?? m.problems }
}

// The server's orders, so a new card lies where a reload puts it, and the lines
// run as they do then.
const inOrder = (a: string, b: string) => (a < b ? -1 : a > b ? 1 : 0)
const byID = (a: MapCard, b: MapCard) => inOrder(a.id, b.id)
const byEnds = (a: MapLink, b: MapLink) => inOrder(a.from, b.from) || inOrder(a.to, b.to) || inOrder(a.kind, b.kind)

// renew is the whole map next after a lost connection, with the cards of m
// that are still the same.
export function renew(m: MapSnapshot | null, next: MapSnapshot): MapSnapshot {
  const had = new Map(m?.cards.map((c) => [c.id, c]))
  return {
    ...next,
    cards: next.cards.map((c) => {
      const old = had.get(c.id)
      return old && JSON.stringify(old) === JSON.stringify(c) ? old : c
    }),
  }
}

// nearest is the card with this id, else the closest one around it that is on
// the map: an old link still leads somewhere. Ids are paths.
export function nearest(id: string, has: (id: string) => boolean): string | null {
  for (let at = id; at; at = at.slice(0, Math.max(0, at.lastIndexOf('/')))) if (has(at)) return at
  return null
}

// needing are the cards that need an owner, in the order of their places.
export const needing = (cards: MapCard[]) => cards.filter((c) => c.needs?.length)

// found are the cards whose title or number has the words of q, the ones that
// start with it first.
export function found<C extends Pick<MapCard, 'id'>>(cards: C[], q: string, textOf: (c: C) => string): C[] {
  const words = q.toLowerCase().split(/\s+/).filter(Boolean)
  if (!words.length) return []
  const hits = cards.map((card) => ({ card, text: textOf(card).toLowerCase() })).filter((h) => words.every((w) => h.text.includes(w)))
  return hits.sort((a, b) => Number(b.text.startsWith(words[0]!)) - Number(a.text.startsWith(words[0]!))).map((h) => h.card)
}
