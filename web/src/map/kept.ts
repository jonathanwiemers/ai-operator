// What Keep remembers on the live map: one has seen the last change of a draft, and its
// marks (New, Changed, Removed) are gone, here and until the next change. Only this
// browser knows it, by the draft and its revision; the change can still be undone.
import { reactive } from 'vue'
import type { MapCard } from '../generated/views'

const storageKey = 'desk-map-kept'
// most is how many drafts are remembered, the newest ones.
const most = 200

function read(): string[] {
  try {
    const list: unknown = JSON.parse(localStorage.getItem(storageKey) ?? '[]')
    return Array.isArray(list) ? list.filter((k) => typeof k === 'string') : []
  } catch {
    return [] // no JSON, or storage is blocked
  }
}
const kept = reactive(new Set(read()))

// A draft is known by the id of its card: that of its plan, and its key.
export const draftID = (planID: string, key: number) => `${planID}/d${key}`
export const isKept = (id: string, revision: number) => kept.has(`${id}@${revision}`)

export function keepDraft(id: string, revision: number) {
  for (const k of [...kept]) if (k.startsWith(`${id}@`)) kept.delete(k)
  kept.add(`${id}@${revision}`)
  for (const k of [...kept].slice(0, -most)) kept.delete(k)
  try {
    localStorage.setItem(storageKey, JSON.stringify([...kept]))
  } catch {
    // It then lasts as long as the page.
  }
}

// withoutKept are the cards without the marks of the kept drafts and of their
// requirements.
export function withoutKept(cards: MapCard[]): MapCard[] {
  const seen = new Set(cards.flatMap((c) => (c.draftInfo && isKept(c.id, c.draftInfo.revision) ? c.id : [])))
  if (!seen.size) return cards
  return cards.map((c) => {
    if (c.draftInfo && seen.has(c.id)) return { ...c, draftInfo: { ...c.draftInfo, change: undefined, removed: undefined } }
    if (c.requirementInfo?.change && seen.has(c.parent ?? '')) return { ...c, requirementInfo: { ...c.requirementInfo, change: undefined } }
    return c
  })
}
