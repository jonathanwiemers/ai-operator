// The key a useResource call (live.ts) loads by: strings, numbers, booleans,
// or a flat array of them. No objects and no functions: a rebuilt object
// with the same contents used to count as a new request and cleared the data
// on every live update.
type KeyPart = string | number | boolean | null | undefined
export type ResourceKey = string | number | boolean | readonly KeyPart[]

// sameKey compares two keys by value: primitives with ===, arrays entry by
// entry. null, for nothing to load, equals only null.
export function sameKey(a: ResourceKey | null, b: ResourceKey | null): boolean {
  if (a === b) return true
  if (!Array.isArray(a) || !Array.isArray(b)) return false
  return a.length === b.length && a.every((v, i) => v === b[i])
}
