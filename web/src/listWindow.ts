// The page size of the Desk's chats, feeds and growing lists (Decision 4 of
// the "Desk: one scroll" milestone): the newest 20 entries first, *Show
// older* shows 20 more. Pure, for DeskChat and the lists.

export const PAGE_SIZE = 20

// windowed is the first shown items of a list sorted newest first, and how
// many are left below them.
export function windowed<T>(items: readonly T[], shown: number): { items: T[]; hidden: number } {
  const n = Math.max(0, shown)
  return { items: items.slice(0, n), hidden: Math.max(0, items.length - n) }
}

// addedOnTop is how many keys came in above the entries the reader had:
// the new keys before the first key of before that is still there. A list
// that changed completely (no key left) adds nothing on top. replaced names
// keys whose entry comes back under a new key (a local message that the
// server recorded): each one of them gone from above that key offsets a
// new one.
export function addedOnTop(before: readonly string[], after: readonly string[], replaced?: (key: string) => boolean): number {
  const had = new Set(before)
  const kept = new Set(after)
  const anchor = before.find((k) => kept.has(k))
  if (anchor === undefined) return 0
  const added = after.slice(0, after.indexOf(anchor)).filter((k) => !had.has(k)).length
  const swapped = replaced ? before.slice(0, before.indexOf(anchor)).filter((k) => !kept.has(k) && replaced(k)).length : 0
  return Math.max(0, added - swapped)
}
