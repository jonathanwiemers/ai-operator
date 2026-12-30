// The order in which the issues of a milestone are built, which of the known
// dependencies are worth an arrow, and the cells the issues stand in
// (docs/specs/desk-live-map.spec.md, "The combined look").
import type { MapCard, MapLink } from '../generated/views'

export interface Order {
  issues: MapCard[]
  // before are the issues each one comes right after: not those that another one
  // of them already comes after.
  before: Map<string, string[]>
  // apart: neither of the two has to wait for the other.
  apart: (a: string, b: string) => boolean
}

// orderOf puts what an issue waits for before it, and else keeps the order they
// come in. Issues that wait for each other keep that order too.
export function orderOf(all: MapCard[], waits: MapLink[]): Order {
  const needs = new Map<string, Set<string>>(all.map((c) => [c.id, new Set()]))
  for (const l of waits) if (needs.has(l.to)) needs.get(l.from)?.add(l.to)
  const issues: MapCard[] = []
  // far are all those before an issue. A link against the order closes a ring
  // and says nothing.
  const far = new Map<string, Set<string>>()
  const before = new Map<string, string[]>()
  const left = [...all]
  while (left.length) {
    const i = left.findIndex((c) => [...needs.get(c.id)!].every((id) => far.has(id)))
    const [c] = left.splice(Math.max(0, i), 1) as [MapCard]
    const near = [...needs.get(c.id)!].filter((n) => far.has(n))
    issues.push(c)
    far.set(c.id, new Set(near.flatMap((n) => [n, ...far.get(n)!])))
    before.set(c.id, near.filter((n) => !near.some((m) => far.get(m)!.has(n))))
  }
  return { issues, before, apart: (a, b) => !far.get(a)!.has(b) && !far.get(b)!.has(a) }
}

// Cells is the place of each issue in a grid that is wide columns across: its
// row times wide, and its column.
export type Cells = Map<string, number>
export const wide = 4

// cells puts the issues into columns in their order. One that comes after
// another stands beside it or below it, so a chain runs like a snake; one that
// comes after none takes the next free cell. In two columns, narrow, one stands
// in a row of its own unless the next one need not wait for it, and with
// branches only when both come after another one. had are the
// cells they had: they keep them, and what is new goes where it can, unless one
// would then stand above what it comes after, or most of them are gone.
export function cells(ids: string[], order: Order, columns: number, narrow: boolean, had: Record<string, number> = {}, branches = false): Cells {
  const side = (a: string, b: string) => order.apart(a, b) && (!branches || (order.before.get(a)!.length > 0 && order.before.get(b)!.length > 0))
  const lay = (at: Cells) => (narrow ? pairs(ids, order, at, side) : snake(ids, order, columns, at))
  const kept: Cells = new Map()
  for (const id of ids) if (id in had && had[id]! % wide < columns && ![...kept.values()].includes(had[id]!)) kept.set(id, had[id]!)
  const out = lay(kept)
  const row = (id: string) => Math.floor(out.get(id)! / wide)
  const crowded = narrow && ids.some((a) => ids.some((b) => a !== b && row(a) === row(b) && !side(a, b)))
  const sound = !crowded && ids.every((id) => order.before.get(id)!.every((b) => !out.has(b) || row(b) < row(id) + (narrow ? 0 : 1)))
  return sound && ids.length * 2 > rowsOf(out) * (narrow ? 1 : columns) ? out : lay(new Map())
}

export const rowsOf = (at: Cells) => Math.max(0, ...[...at.values()].map((v) => Math.floor(v / wide) + 1))

function snake(ids: string[], { before }: Order, columns: number, at: Cells): Cells {
  const taken = new Set(at.values())
  let rows = rowsOf(at)
  let last = 0
  for (const id of ids) {
    if (at.has(id)) {
      last = Math.floor(at.get(id)! / wide)
      continue
    }
    const from = before.get(id)!.flatMap((b) => at.get(b) ?? [])
    let best = rows * wide
    let least = Infinity
    for (let r = from.length ? 0 : last; r <= rows; r++) {
      for (let c = 0; c < columns; c++) {
        if (taken.has(r * wide + c)) continue
        // The next free cell, or the shortest arrows: to the right first, then
        // to the left, then down, and up only when all else is far away.
        let cost = r * 0.05 + (r === rows ? 0.4 : 0) + (from.length ? 0 : r * 10 + c)
        for (const f of from) {
          const [pc, pr] = [f % wide, Math.floor(f / wide)]
          const far = Math.abs(c - pc) + Math.abs(r - pr)
          cost += far * 2 - (r === pr ? (c > pc ? 0.3 : 0.1) : 0) + (r < pr ? 20 : 0)
          // Something stands between them.
          for (let k = 1; k < far; k++) if ((r === pr && taken.has(r * wide + pc + k * Math.sign(c - pc))) || (c === pc && taken.has((pr + k * Math.sign(r - pr)) * wide + c))) cost += 1
        }
        if (cost < least) [best, least] = [r * wide + c, cost]
      }
    }
    at.set(id, best)
    taken.add(best)
    last = Math.floor(best / wide)
    rows = Math.max(rows, last + 1)
  }
  return at
}

function pairs(ids: string[], { before }: Order, at: Cells, side: Order['apart']): Cells {
  let row = rowsOf(at)
  // alone is the last one put, while the place beside it is free.
  let alone = ''
  // under is the side of what an issue comes after.
  const under = (id: string) => before.get(id)!.reduce((sum, b) => sum + (at.has(b) ? (at.get(b)! % wide) - 0.4 : 0), 0)
  // Those that become ready together stand together.
  const step = new Map<string, number>()
  for (const id of ids) step.set(id, Math.max(0, ...before.get(id)!.map((b) => (step.get(b) ?? 0) + 1)))
  for (const id of [...ids].sort((a, b) => step.get(a)! - step.get(b)!)) {
    if (at.has(id)) continue
    if (alone && side(alone, id)) {
      const first = at.get(alone)!
      const swap = under(alone) > under(id)
      at.set(alone, first + (swap ? 1 : 0)).set(id, first + (swap ? 0 : 1))
      alone = ''
    } else at.set((alone = id), row++ * wide)
  }
  return at
}

// roomIn is the largest free part of the grid that is least columns across or
// more, at most three by two: a line of text gets no better by more.
export function roomIn(at: Cells, columns: number, least: number): { column: number; row: number; w: number; h: number } | null {
  const taken = new Set(at.values())
  const rows = rowsOf(at)
  let best: ReturnType<typeof roomIn> = null
  for (let row = 0; row < rows; row++) {
    for (let column = 0; column + least <= columns; column++) {
      let most = Math.min(3, columns - column)
      for (let h = 1; h < 3 && row + h <= rows; h++) {
        let w = 0
        while (w < most && !taken.has((row + h - 1) * wide + column + w)) w++
        most = w
        if (w >= least && w * h > (best ? best.w * best.h : 0)) best = { column, row, w, h }
      }
    }
  }
  return best
}
