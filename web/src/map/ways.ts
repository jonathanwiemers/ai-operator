// How the lines of the live map run (docs/specs/desk-live-map.spec.md,
// "Decisions" and "The combined look"): through the gaps between the cards,
// never behind one they have nothing to do with. The lines of a milestone are
// found together: each keeps clear of the others and of their arrow heads, and
// what comes from the same issue, or leads to the same one, is one line that
// forks. All of it is in the map's units.
import type { MapCard, MapLink } from '../generated/views'
import type { Box } from './camera.ts'
import { isRound, sheetWidth, type Layout } from './places.ts'

export type Point = [x: number, y: number]

export interface Job {
  from: string
  to: string
  kind: MapLink['kind']
}

export interface Way extends Job {
  points: Point[]
}

// measures of a milestone of full size: how long an arrow head is, and how far
// a line stays from a head and from another line. Both are at least 8 pixels
// once the milestone is as wide as the window, and on a phone, where that is
// narrow, more units are as wide.
export const measures = (tall: boolean) => (tall ? { head: 19, apart: 19 } : { head: 14, apart: 11 })

// scaleOf is how large the milestone of a line is, as a part of a full one.
export function scaleOf(layout: Layout, from: string, to: string): number {
  for (const h of holdersOf(layout, from, to)) return layout.placed.get(h)!.box.w / sheetWidth
  return 1
}

// holdersOf are the milestones the two cards lie in.
const holdersOf = (layout: Layout, from: string, to: string) => new Set([from, to].flatMap((id) => layout.placed.get(id)!.inside ?? []))

type Span = [from: number, to: number]
// Lane is what a line along it meets: where it may not be, where it is close to
// a card, where a line it may join runs already, and what it crosses.
interface Lane {
  shut: Span[]
  tight: Span[]
  shared: Span[]
  crossed: number[]
}

// Door is where a line leaves or reaches a card: on its edge, and at the end of
// the piece that is straight there. dir is 0 at a side, 1 at the top or bottom.
interface Door {
  edge: Point
  end: Point
  dir: 0 | 1
  cost: number
}

const near = (v: number) => Math.round(v * 4) / 4

// joins: the two are the same line for a part of their way.
const joins = (a: Job, b: Job) => a.kind === 'waitsFor' && b.kind === 'waitsFor' && (a.from === b.from || a.to === b.to)

// headOf is the box of the arrow head of a way.
function headOf(points: Point[], long: number): Box {
  const [x, y] = points.at(-1)!
  const [px, py] = points.at(-2)!
  const half = long * 0.6
  if (x === px) return { x: x - half, y: y > py ? y - long : y, w: half * 2, h: long }
  return { x: x > px ? x - long : x, y: y - half, w: long, h: half * 2 }
}

// reach is how far around its two cards a line looks for its way.
const reach = 400

// groundOf says in one text all that the ways of these jobs depend on.
export function groundOf(layout: Layout, jobs: Job[]): string {
  const ends = jobs.flatMap((j) => [layout.placed.get(j.from)!.box, layout.placed.get(j.to)!.box])
  const [x0, y0] = [Math.min(...ends.map((e) => e.x)) - reach, Math.min(...ends.map((e) => e.y)) - reach]
  const [x1, y1] = [Math.max(...ends.map((e) => e.x + e.w)) + reach, Math.max(...ends.map((e) => e.y + e.h)) + reach]
  const around = [...layout.placed].filter(([, { box: b }]) => b.x < x1 && b.x + b.w > x0 && b.y < y1 && b.y + b.h > y0)
  return JSON.stringify([layout.tall, layout.head, jobs, around.map(([id, p]) => [id, p.inside, isRound(p.card), p.box, layout.stands.get(id)?.now && layout.stands.get(id)!.room])])
}

// wayOf is the way of a job with the fewest corners, then the shortest, past
// every other card and clear of the ways in taken; null if there is none.
// straight: only one without a corner.
export function wayOf(layout: Layout, job: Job, taken: Way[] = [], straight = false): Point[] | null {
  const [a, b] = [layout.placed.get(job.from)!, layout.placed.get(job.to)!]
  const holders = holdersOf(layout, job.from, job.to)
  const k = scaleOf(layout, job.from, job.to)
  const m = measures(layout.tall)
  const [head, apart] = [m.head * k, m.apart * k]
  const hair = 0.5 * k

  // What is in the way: the other cards around, and the milestone's own text.
  const ends = [a.box, b.box]
  const [x0, y0] = [Math.min(a.box.x, b.box.x) - reach, Math.min(a.box.y, b.box.y) - reach]
  const [x1, y1] = [Math.max(...ends.map((e) => e.x + e.w)) + reach, Math.max(...ends.map((e) => e.y + e.h)) + reach]
  const walls: Box[] = []
  for (const [id, p] of layout.placed) {
    if (id === job.from || id === job.to || holders.has(id) || (p.inside && !holders.has(p.inside))) continue
    if (p.box.x < x1 && p.box.x + p.box.w > x0 && p.box.y < y1 && p.box.y + p.box.h > y0) walls.push(p.box)
  }
  for (const id of holders) {
    const h = layout.placed.get(id)!.box
    walls.push({ ...h, h: h.w * layout.head - 4 * k })
    const { now, room } = layout.stands.get(id) ?? {}
    if (now && room) walls.push({ x: h.x + room.x * h.w, y: h.y + room.y * h.h, w: room.w * h.w, h: room.h * h.h })
  }
  const others = taken.map((w) => ({ ...w, joins: joins(job, w), head: headOf(w.points, head) }))

  // laneAt is all a line along the row (dir 0) or the column (dir 1) at v meets.
  // own: the two cards of the line are in its way, too.
  const lanes = [new Map<number, Lane>(), new Map<number, Lane>(), new Map<number, Lane>(), new Map<number, Lane>()] as const
  const laneAt = (dir: 0 | 1, v: number, own: boolean): Lane => {
    const known = lanes[own ? dir : dir ? 3 : 2]
    let lane = known.get(v)
    if (lane) return lane
    known.set(v, (lane = { shut: [], tight: [], shared: [], crossed: [] }))
    const shut = (r: Box, by: number, into = lane.shut) => {
      const [low, size, from, long] = dir ? [r.x, r.w, r.y, r.h] : [r.y, r.h, r.x, r.w]
      if (v > low - by && v < low + size + by) into.push([from - by, from + long + by])
    }
    for (const w of walls) {
      shut(w, k)
      shut(w, 4.5 * k, lane.tight)
    }
    if (own) for (const e of ends) shut(e, k)
    for (const o of others) {
      const last = o.points.at(-1)!
      // One that leads to the same place goes along its head.
      if (!(o.joins && o.to === job.to && Math.abs(last[dir ? 0 : 1] - v) < hair)) shut(o.head, o.joins ? 3 * k : apart)
      o.points.slice(1).forEach((q, i) => {
        const p = o.points[i]!
        const along = p[0] === q[0] ? 1 : 0
        const [at, from, to] = [p[along ? 0 : 1], Math.min(p[along], q[along]), Math.max(p[along], q[along])]
        if (along !== dir) {
          if (v > from && v < to) lane!.crossed.push(at)
        } else if (Math.abs(at - v) < hair && o.joins) lane!.shared.push([from, to])
        else if (Math.abs(at - v) < apart) lane!.shut.push([from - 3 * k, to + 3 * k])
      })
    }
    return lane
  }
  // price is what a piece of a line costs, Infinity where it may not be.
  const corner = 40 * k
  const price = (dir: 0 | 1, v: number, p: number, q: number, own = true): number => {
    const { shut, tight, shared, crossed } = laneAt(dir, v, own)
    const low = p < q ? p : q
    const high = p < q ? q : p
    for (const s of shut) if (high > s[0] && low < s[1]) return Infinity
    let out = high - low
    for (const s of tight) if (high > s[0] && low < s[1]) out += Math.min(high, s[1]) - Math.max(low, s[0])
    if (shared.some((s) => low >= s[0] - hair && high <= s[1] + hair)) out *= 0.3
    for (const c of crossed) if (c > low && c < high) out += 24 * k
    return out
  }
  // lands: an arrow head at the end p, coming along dir, is clear of the others.
  const lands = (points: Point[]) => {
    const own = headOf(points, head)
    const [dir, v] = points.at(-1)![0] === points.at(-2)![0] ? [1, points.at(-1)![0]] : [0, points.at(-1)![1]]
    return others.every((o) => {
      const last = o.points.at(-1)!
      const same = o.joins && o.to === job.to && Math.abs(last[dir ? 0 : 1]! - v) < hair && Math.abs(last[dir]! - points.at(-1)![dir]!) < hair
      if (same) return true
      const by = o.joins ? 3 * k : apart
      const hit = (r: Box) => r.x < own.x + own.w + by && r.x + r.w > own.x - by && r.y < own.y + own.h + by && r.y + r.h > own.y - by
      return !hit(o.head) && !o.points.slice(1).some(([x, y], i) => {
        const [px, py] = o.points[i]!
        return hit({ x: Math.min(x, px), y: Math.min(y, py), w: Math.abs(x - px), h: Math.abs(y - py) })
      })
    })
  }

  // A straight one, in the middle of what faces or beside what stands there.
  let best: { v: number; points: Point[] } = { v: Infinity, points: [] }
  for (const { points, cost } of across(a.box, b.box, isRound(a.card), isRound(b.card), k)) {
    const dir = points[0][0] === points[1][0] ? 1 : 0
    const v = price(dir, points[0][dir ? 0 : 1], points[0][dir], points[1][dir], false) + cost
    if (v < best.v && lands(points)) best = { v, points }
  }
  if (best.points.length || straight) return best.points.length ? best.points : null

  // The lanes: at both ends of a gap and in the middle, over an arrow head in
  // it, and beside the lines that are there. A line between two cards of a
  // milestone stays in it.
  const room = a.inside && a.inside === b.inside ? layout.placed.get(a.inside)!.box : null
  const lanesX = new Set<number>()
  const lanesY = new Set<number>()
  const within = (dir: 0 | 1, v: number) => !room || (dir ? v > room.x + 4 * k && v < room.x + room.w - 4 * k : v > room.y && v < room.y + room.h - 4 * k)
  const lane = (dir: 0 | 1, v: number) => {
    if (within(dir, v)) (dir ? lanesX : lanesY).add(near(v))
  }
  const steps = layout.tall ? [7, 14, head / k + 4, (head + apart) / k + 1] : [5, 14, (head + apart) / k + 1]
  for (const w of [...walls, ...ends])
    for (const s of steps) {
      lane(1, w.x - s * k)
      lane(1, w.x + w.w + s * k)
      lane(0, w.y - s * k)
      lane(0, w.y + w.h + s * k)
    }
  for (const o of others)
    o.points.slice(1).forEach((q, i) => {
      const dir = q[0] === o.points[i]![0] ? 1 : 0
      const v = q[dir ? 0 : 1]!
      if (o.joins) lane(dir, v)
      for (const by of [-1, 1]) lane(dir, v + by * (apart + k))
    })
  // forks: a line with a corner leaves the card already for the same kind of
  // card. This one is that line first, and only else one of its own.
  const forks = others.some((o) => o.joins && o.from === job.from && o.points.length > 2)
  const [out, into] = [doorsOf(a.card, a.box, 5 * k).map((d) => ({ ...d, cost: d.cost + (forks ? 400 : 0) })), doorsOf(b.card, b.box, head + 2 * k)]
  for (const o of others) {
    // Where the others leave and arrive that are the same line there.
    if (o.joins && o.from === job.from && o.points.length > 2) out.push(...doorsAt(o.points[0]!, a.box, 5 * k))
    if (o.joins && o.to === job.to) into.push(...doorsAt(o.points.at(-1)!, b.box, head + 2 * k))
  }
  const usable = (doors: Door[], last: boolean) =>
    doors.flatMap((d) => {
      const [v, p, q] = d.dir ? [d.edge[0], d.edge[1], d.end[1]] : [d.edge[1], d.edge[0], d.end[0]]
      const cost = price(d.dir, v, p, q, false) + d.cost * k
      if (cost === Infinity || !within(1, d.end[0]) || !within(0, d.end[1]) || (last && !lands([d.end, d.edge]))) return []
      lanesX.add(d.end[0])
      lanesY.add(d.end[1])
      return [{ ...d, cost }]
    })
  const [starts, goals] = [usable(out, false), usable(into, true)]
  const xs = [...lanesX].sort((p, q) => p - q)
  const ys = [...lanesY].sort((p, q) => p - q)
  const at = new Map<number, number>(xs.map((x, i) => [x, i]))
  const down = new Map<number, number>(ys.map((y, i) => [y, i]))

  // Dijkstra over the crossings; a state is a crossing and how one came there,
  // along (0) or up and down (1).
  const cost = new Float64Array(xs.length * ys.length * 2).fill(Infinity)
  const before = new Int32Array(cost.length)
  const heap = new Heap()
  const reached = (s: number, v: number, prev: number) => {
    if (v >= cost[s]!) return
    cost[s] = v
    before[s] = prev
    heap.push(v, s)
  }
  const cellOf = (d: Door) => down.get(d.end[1])! * xs.length + at.get(d.end[0])!
  const first = new Map<number, Door>()
  for (const d of starts) {
    const s = cellOf(d) * 2 + d.dir
    if (d.cost < cost[s]!) first.set(s, d)
    reached(s, d.cost, -1)
  }
  const last = new Map<number, Door[]>()
  for (const d of goals) last.set(cellOf(d), [...(last.get(cellOf(d)) ?? []), d])
  let end = { v: Infinity, s: -1, door: null as Door | null }
  for (let top = heap.pop(); top; top = heap.pop()) {
    const [v, s] = top
    if (v >= end.v) break
    if (v > cost[s]!) continue
    const [dir, cell] = [s % 2, s >> 1]
    const [x, y] = [cell % xs.length, Math.floor(cell / xs.length)]
    for (const d of last.get(cell) ?? []) {
      const whole = v + d.cost + (d.dir === dir ? 0 : corner)
      if (whole < end.v) end = { v: whole, s, door: d }
    }
    for (let i = 0; i < 4; i++) {
      const turn = i >> 1
      const by = i % 2 ? 1 : -1
      const nx = turn ? x : x + by
      const ny = turn ? y + by : y
      if (nx < 0 || ny < 0 || nx >= xs.length || ny >= ys.length) continue
      const next = (ny * xs.length + nx) * 2 + turn
      const bend = turn === dir ? 0 : corner
      if (cost[next]! <= v + bend) continue
      const step = turn ? price(1, xs[x]!, ys[y]!, ys[ny]!) : price(0, ys[y]!, xs[x]!, xs[nx]!)
      if (step < Infinity) reached(next, v + step + bend, s)
    }
  }
  if (!end.door) return null
  const points: Point[] = [end.door.edge]
  let s = end.s
  points.push(end.door.end)
  for (; s >= 0; s = before[s]!) {
    points.push([xs[(s >> 1) % xs.length]!, ys[Math.floor((s >> 1) / xs.length)]!])
    if (before[s] === -1) points.push(first.get(s)!.edge)
  }
  return plain(points.reverse())
}

// waysOf are the ways of all jobs of a milestone, clear of each other. A job
// that finds none tries again before the others; the best round counts. It
// names those without a way.
export function waysOf(layout: Layout, jobs: Job[]): { ways: Way[]; without: Job[] } {
  let best: { ways: Way[]; without: Job[] } = { ways: [], without: jobs }
  const early: Job[] = []
  for (let round = 0; round < 5 && best.without.length; round++) {
    const ways: Way[] = []
    const left: Job[] = []
    const add = (job: Job, straight = false) => {
      const points = wayOf(layout, job, ways, straight)
      if (points) ways.push({ ...job, points })
      return !!points
    }
    const without = early.filter((j) => !add(j))
    // Neighbours first: theirs is the only short way.
    for (const j of jobs) if (!early.includes(j) && (j.kind !== 'waitsFor' || !add(j, true))) left.push(j)
    without.push(...left.filter((j) => !add(j)))
    if (without.length < best.without.length || !round) best = { ways, without }
    const next = without.filter((j) => !early.includes(j))
    if (!next.length && round) break
    early.unshift(...next)
  }
  return best
}

// across are the straight lines between two cards that face each other.
function across(a: Box, b: Box, roundA: boolean, roundB: boolean, k: number): { points: [Point, Point]; cost: number }[] {
  // span is the part of an edge where a line may end: not at a corner, and
  // only at the middle of a circle.
  const span = (from: number, size: number, round: boolean): Span => (round ? [from + size / 2, from + size / 2] : [from + Math.min(8, size * 0.3), from + size - Math.min(8, size * 0.3)])
  const meet = ([l1, h1]: Span, [l2, h2]: Span) => {
    const [l, h] = [Math.max(l1, l2), Math.min(h1, h2)]
    return l > h ? [] : (l === h ? [0.5] : [0.5, 0.95, 0.05, 0.75, 0.25]).map((part) => ({ at: l + (h - l) * part, cost: Math.abs(part - 0.5) * 20 * k }))
  }
  const line = (at: { at: number; cost: number }[], to: (v: number) => [Point, Point]) => at.map((m) => ({ points: to(m.at), cost: m.cost }))
  const ys = meet(span(a.y, a.h, roundA), span(b.y, b.h, roundB))
  if (a.x + a.w <= b.x) return line(ys, (y) => [[a.x + a.w, y], [b.x, y]])
  if (b.x + b.w <= a.x) return line(ys, (y) => [[a.x, y], [b.x + b.w, y]])
  const xs = meet(span(a.x, a.w, roundA), span(b.x, b.w, roundB))
  if (a.y + a.h <= b.y) return line(xs, (x) => [[x, a.y + a.h], [x, b.y]])
  if (b.y + b.h <= a.y) return line(xs, (x) => [[x, a.y], [x, b.y + b.h]])
  return []
}

// doorsOf are the places where a line may leave or reach a card, best in the
// middle of a side; a circle has an edge only there.
function doorsOf(card: MapCard, b: Box, long: number): Door[] {
  return (isRound(card) ? [0.5] : [0.5, 0.25, 0.75, 0.9, 0.1]).flatMap((part) => {
    const [x, y, cost] = [near(b.x + b.w * part), near(b.y + b.h * part), Math.abs(part - 0.5) * 30]
    const all: Door[] = [
      { edge: [b.x, y], end: [near(b.x - long), y], dir: 0, cost: cost + 6 },
      { edge: [b.x + b.w, y], end: [near(b.x + b.w + long), y], dir: 0, cost: cost + 6 },
      { edge: [x, b.y], end: [x, near(b.y - long)], dir: 1, cost },
      { edge: [x, b.y + b.h], end: [x, near(b.y + b.h + long)], dir: 1, cost },
    ]
    return all
  })
}

// doorsAt is the door at the point p on the edge of b.
function doorsAt([x, y]: Point, b: Box, long: number): Door[] {
  const side = (v: number, low: number, size: number) => (Math.abs(v - low) < 0.3 ? -1 : Math.abs(v - low - size) < 0.3 ? 1 : 0)
  const [dx, dy] = [side(x, b.x, b.w), side(y, b.y, b.h)]
  if (dy) return [{ edge: [x, y], end: [x, near(y + dy * long)], dir: 1, cost: 0 }]
  return dx ? [{ edge: [x, y], end: [near(x + dx * long), y], dir: 0, cost: 0 }] : []
}

// plain leaves out the points that are no corners.
export function plain(points: Point[]): Point[] {
  const all = points.filter(([x, y], i) => !i || x !== points[i - 1]![0] || y !== points[i - 1]![1])
  return all.filter((p, i) => {
    const [a, b] = [all[i - 1], all[i + 1]]
    return !a || !b || !((a[0] === p[0] && p[0] === b[0]) || (a[1] === p[1] && p[1] === b[1]))
  })
}

// Heap gives the smallest first.
class Heap {
  private items: [number, number][] = []
  push(v: number, s: number) {
    const a = this.items
    let i = a.push([v, s]) - 1
    while (i > 0) {
      const up = (i - 1) >> 1
      if (a[up]![0] <= a[i]![0]) break
      ;[a[up], a[i]] = [a[i]!, a[up]!]
      i = up
    }
  }
  pop(): [number, number] | undefined {
    const a = this.items
    const top = a[0]
    const end = a.pop()
    if (!top || !end || !a.length) return top
    a[0] = end
    for (let i = 0; ; ) {
      let least = i
      for (const j of [2 * i + 1, 2 * i + 2]) if (j < a.length && a[j]![0] < a[least]![0]) least = j
      if (least === i) return top
      ;[a[least], a[i]] = [a[i]!, a[least]!]
      i = least
    }
  }
}
