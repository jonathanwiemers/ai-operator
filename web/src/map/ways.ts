// How the lines of the live map run (docs/specs/desk-live-map.spec.md,
// "Decisions" and "The combined look"): through the gaps between the cards,
// never behind one they have nothing to do with. The lines of a milestone are
// found together: each keeps clear of the others and of their arrow heads, and
// what comes from the same issue, or leads to the same one, is one line that
// forks. All of it is in the map's units.
import type { MapLink } from '../generated/views'
import type { Box } from './camera.ts'
import { isRound, sheetWidth, type Layout, type Placed } from './places.ts'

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

// joint is what a part of a way costs where it is one line with another.
const joint = 0.3
// crossing is what a way costs more that crosses another one.
const crossing = 24
// corner is what a corner costs.
const corner = 40

const near = (v: number) => Math.round(v * 4) / 4

// keyOf names a line.
export const keyOf = (j: Job) => `${j.kind} ${j.from} ${j.to}`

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
  return JSON.stringify([layout.tall, layout.head, jobs, around.map(([id, p]) => [id, p.inside, middleOnly(p) && p.form, p.box, layout.stands.get(id)?.now && layout.stands.get(id)!.room])])
}

// How makes a search a smaller one. straight: only for a way without a corner.
// keep: only whether this way is clear still. effort: how many steps all the
// searches of a milestone may still take together.
interface How {
  straight?: boolean
  keep?: Point[]
  effort?: { left: number }
}

// wayOf is the way of a job with the fewest corners, then the shortest, past
// every other card and clear of the ways in taken; null if there is none.
export function wayOf(layout: Layout, job: Job, taken: Way[] = [], { straight, keep, effort }: How = {}): Point[] | null {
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
  // texts are the heads of milestones: they keep room below their words.
  const texts = new Set<Box>()
  for (const [id, p] of layout.placed) {
    if (id === job.from || id === job.to || holders.has(id) || (p.inside && !holders.has(p.inside))) continue
    if (p.box.x < x1 && p.box.x + p.box.w > x0 && p.box.y < y1 && p.box.y + p.box.h > y0) walls.push(p.box)
  }
  for (const id of holders) {
    const h = layout.placed.get(id)!.box
    walls.push({ ...h, h: h.w * layout.head - 4 * k })
    texts.add(walls.at(-1)!)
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
      if (!texts.has(w)) shut(w, 4.5 * k, lane.tight)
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
  const bend = corner * k
  const price = (dir: 0 | 1, v: number, p: number, q: number, own = true): number => {
    const { shut, tight, shared, crossed } = laneAt(dir, v, own)
    const low = p < q ? p : q
    const high = p < q ? q : p
    for (const s of shut) if (high > s[0] && low < s[1]) return Infinity
    let out = high - low
    for (const s of tight) if (high > s[0] && low < s[1]) out += Math.min(high, s[1]) - Math.max(low, s[0])
    if (shared.some((s) => low >= s[0] - hair && high <= s[1] + hair)) out *= joint
    for (const c of crossed) if (c > low && c < high) out += crossing * k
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

  if (keep) {
    const clear = keep.slice(1).every((q, i) => {
      const p = keep[i]!
      const dir = p[0] === q[0] ? 1 : 0
      return price(dir, p[dir ? 0 : 1], p[dir], q[dir], i > 0 && i < keep.length - 2) < Infinity
    })
    return clear && lands(keep) ? keep : null
  }

  // A straight one, in the middle of what faces or beside what stands there.
  let best: { v: number; points: Point[] } = { v: Infinity, points: [] }
  for (const { points, cost } of across(a, b, k)) {
    const dir = points[0][0] === points[1][0] ? 1 : 0
    const v = price(dir, points[0][dir ? 0 : 1], points[0][dir], points[1][dir], false) + cost
    if (v < best.v && lands(points)) best = { v, points }
  }
  if (best.points.length || straight) return best.points.length ? best.points : null

  // The lanes: beside each card, and beside the lines that are there. In a wide
  // window two rows of tiles are just far enough apart for a line that is clear
  // of the arrow heads in the lower one: 5 from the upper one. A line between two
  // cards of a milestone stays in it, and every line within reach: the cards
  // beyond are no walls here.
  const room = a.inside && a.inside === b.inside ? layout.placed.get(a.inside)!.box : null
  const lanesX = new Set<number>()
  const lanesY = new Set<number>()
  const within = (dir: 0 | 1, v: number) => (dir ? v > x0 && v < x1 : v > y0 && v < y1) && (!room || (dir ? v > room.x + 4 * k && v < room.x + room.w - 4 * k : v > room.y && v < room.y + room.h - 4 * k))
  const lane = (dir: 0 | 1, v: number) => {
    if (within(dir, v)) (dir ? lanesX : lanesY).add(near(v))
  }
  const beside = (by: number, put: typeof lane) => {
    for (const { x, y, w, h } of [...ends, ...walls]) {
      put(1, x - by)
      put(1, x + w + by)
      put(0, y - by)
      put(0, y + h + by)
    }
  }
  beside((layout.tall ? 7 : 5) * k, lane)
  // In a wider gap one farther off, too, unless there is one about there.
  const about = (v: number) => Math.round(v / (8 * k))
  const had = [lanesY, lanesX].map((all) => new Set([...all].map(about)))
  if (!layout.tall) beside(14 * k, (dir, v) => !had[dir]!.has(about(v)) && had[dir]!.add(about(v)) && lane(dir, v))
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
  const [out, into] = [doorsOf(a, 5 * k).map((d) => ({ ...d, cost: d.cost + (forks ? 400 : 0) })), doorsOf(b, head + 2 * k)]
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

  // piecesOf are the prices of all pieces between two crossings of a lane.
  const priced: Float64Array[][] = [[], []]
  const piecesOf = (dir: 0 | 1, i: number): Float64Array => {
    const known = priced[dir]![i]
    if (known) return known
    const [v, stops] = dir ? [xs[i]!, ys] : [ys[i]!, xs]
    const { shut, tight, shared, crossed } = laneAt(dir, v, true)
    const out = new Float64Array(stops.length - 1)
    for (let j = 0; j < out.length; j++) out[j] = stops[j + 1]! - stops[j]!
    // each goes over the pieces that a span has a part of.
    const each = ([from, to]: Span, set: (j: number) => void) => {
      let [j, high] = [0, stops.length]
      while (j < high) {
        const mid = (j + high) >> 1
        if (stops[mid]! > from) high = mid
        else j = mid + 1
      }
      for (j = Math.max(0, j - 1); j < out.length && stops[j]! < to; j++) set(j)
    }
    for (const s of tight) each(s, (j) => (out[j]! += Math.min(stops[j + 1]!, s[1]) - Math.max(stops[j]!, s[0])))
    const joined = new Set<number>()
    for (const s of shared) each(s, (j) => stops[j]! >= s[0] - hair && stops[j + 1]! <= s[1] + hair && joined.add(j))
    for (const j of joined) out[j]! *= joint
    for (const c of crossed) each([c, c + 1e-9], (j) => stops[j]! < c && stops[j + 1]! > c && (out[j]! += crossing * k))
    for (const s of shut) each(s, (j) => (out[j] = Infinity))
    return (priced[dir]![i] = out)
  }

  // A* over the crossings; a state is a crossing and how one came there, along
  // (0) or up and down (1). leftAt is the least that the way from there still
  // costs: its length to the doors, where it is one line with others, too, and a
  // corner unless they lie ahead. Of two as good the one closer to them is first.
  const cost = new Float64Array(xs.length * ys.length * 2).fill(Infinity)
  const before = new Int32Array(cost.length)
  const least = others.some((o) => o.joins) ? joint : 1.001
  const left = (all: number[], axis: 0 | 1) => {
    const [low, high] = [Math.min(...goals.map((d) => d.end[axis])), Math.max(...goals.map((d) => d.end[axis]))]
    return all.map((v) => Math.max(low - v, v - high, 0) * least)
  }
  const [leftX, leftY] = [left(xs, 0), left(ys, 1)]
  const leftAt = (s: number) => {
    const x = leftX[(s >> 1) % xs.length]!
    const y = leftY[Math.floor((s >> 1) / xs.length)]!
    return x + y + ((s % 2 ? x : y) > 0 ? bend : 0)
  }
  const heap = new Heap()
  const seen = new Float64Array(cost.length)
  const reached = (s: number, v: number, prev: number) => {
    if (v >= cost[s]!) return
    cost[s] = v
    before[s] = prev
    heap.push(v + leftAt(s), s)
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
  // arrive: the line is at the crossing after a step along dir, by up or down it,
  // from the state s. It goes on to the card there if that is not back the way it
  // came: the piece before the card would get too short for its head.
  const arrive = (cell: number, dir: number, by: number, v: number, s: number) => {
    for (const d of last.get(cell) ?? []) {
      if (d.dir === dir && Math.sign(d.edge[d.dir] - d.end[d.dir]) !== by) continue
      const all = v + d.cost + (d.dir === dir ? 0 : bend)
      if (all < end.v) end = { v: all, s, door: d }
    }
  }
  for (const [s, d] of first) arrive(s >> 1, d.dir, Math.sign(d.end[d.dir] - d.edge[d.dir]), d.cost, s)
  while (heap.pop() < end.v) {
    const s = heap.item
    const v = cost[s]!
    if (seen[s] === v) continue
    seen[s] = v
    if (effort && --effort.left < 0) return null
    const dir = (s % 2) as 0 | 1
    const cell = s >> 1
    const [x, y] = [cell % xs.length, Math.floor(cell / xs.length)]
    // came is where the last step led, along dir: -1, 1, or 0 for none.
    const from = before[s]! >> 1
    const start = first.get(s)
    const came = before[s] === -1 ? Math.sign(start!.end[dir] - start!.edge[dir]) : Math.sign(dir ? y - Math.floor(from / xs.length) : x - (from % xs.length))
    for (let i = 0; i < 4; i++) {
      const turn = i >> 1
      const by = i % 2 ? 1 : -1
      if (turn === dir && by === -came) continue
      const nx = turn ? x : x + by
      const ny = turn ? y + by : y
      if (nx < 0 || ny < 0 || nx >= xs.length || ny >= ys.length) continue
      const next = (ny * xs.length + nx) * 2 + turn
      const turned = turn === dir ? 0 : bend
      if (cost[next]! <= v + turned && !last.has(next >> 1)) continue
      const step = turn ? piecesOf(1, x)[Math.min(y, ny)]! : piecesOf(0, y)[Math.min(x, nx)]!
      if (step === Infinity) continue
      arrive(next >> 1, turn, by, v + step + turned, s)
      reached(next, v + step + turned, s)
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

// most is how many steps the searches for a milestone may take together. They are
// counted and not timed, so that the same map has the same lines everywhere.
export const most = 50_000

// waysOf are the ways of all jobs of a milestone, clear of each other. A job
// that finds none is the first in the next round, where the others keep the way
// they have if it is clear of that. The best round counts, until none is left
// over, an order comes again or the steps are used up. It names the jobs without
// a way. While steps are left the ways with the longest detours look for a better
// one among all the others.
export function waysOf(layout: Layout, jobs: Job[], effort = { left: most }): { ways: Way[]; without: Job[] } {
  let best: { ways: Way[]; without: Job[] } = { ways: [], without: jobs }
  let early: Job[] = []
  let before: Way[] = []
  for (const tried = new Set<string>(); best.without.length && effort.left > 0; ) {
    const ways: Way[] = []
    const add = (job: Job, straight = false) => {
      const points = wayOf(layout, job, ways, { straight, effort })
      if (points) ways.push({ ...job, points })
      return !!points
    }
    const without = early.filter((j) => !add(j))
    const moved = [...ways]
    // One that was a line with one of those looks for it anew.
    ways.push(...before.filter((w) => !early.some((j) => keyOf(j) === keyOf(w)) && !moved.some((m) => joins(m, w)) && wayOf(layout, w, moved, { keep: w.points })))
    // Neighbours first: theirs is the only short way.
    const have = new Set(ways.map(keyOf))
    const left = jobs.filter((j) => !early.includes(j) && !have.has(keyOf(j)) && !add(j, true))
    without.push(...left.filter((j) => !add(j)))
    if (without.length < best.without.length || !best.ways.length) best = { ways, without }
    early = [...without, ...early.filter((j) => !without.includes(j))]
    before = ways
    const order = early.map(keyOf).join()
    if (tried.has(order)) break
    tried.add(order)
  }
  const { ways } = best
  const all = ways.map((w) => ({ w, k: scaleOf(layout, w.from, w.to) })).map((x) => ({ ...x, by: detourOf(x.w, ways, x.k) }))
  for (const { w, k } of all.filter((x) => x.by > 200 * x.k).sort((p, q) => q.by - p.by)) {
    if (effort.left <= 0) break
    const points = wayOf(layout, w, ways.filter((o) => o !== w), { effort })
    if (points && detourOf({ ...w, points }, ways, k) < detourOf(w, ways, k) - k) w.points = points
  }
  return best
}

// detourOf is what a way costs more than a straight line would: how much longer
// it is, its corners, and the ways it crosses.
export function detourOf(way: Way, all: Way[], k: number): number {
  const [[ax, ay], [bx, by]] = [way.points[0]!, way.points.at(-1)!]
  const pieces = (w: Way): Box[] =>
    w.points.slice(1).map(([x, y], i) => {
      const [px, py] = w.points[i]!
      return { x: Math.min(x, px), y: Math.min(y, py), w: Math.abs(x - px), h: Math.abs(y - py) }
    })
  const own = pieces(way)
  const cross = (p: Box, q: Box) => !p.h && !q.w && q.x > p.x && q.x < p.x + p.w && p.y > q.y && p.y < q.y + q.h
  const others = all.filter((o) => keyOf(o) !== keyOf(way)).flatMap(pieces)
  const crossed = own.flatMap((p) => others.filter((q) => cross(p, q) || cross(q, p))).length
  return own.reduce((n, p) => n + p.w + p.h, 0) - Math.abs(ax - bx) - Math.abs(ay - by) + ((way.points.length - 2) * corner + crossed * crossing) * k
}

// across are the straight lines between two cards that face each other.
function across({ box: a, ...pa }: Placed, { box: b, ...pb }: Placed, k: number): { points: [Point, Point]; cost: number }[] {
  // span is the part of an edge where a line may end: not at a corner.
  const span = (from: number, size: number, middle: boolean): Span => (middle ? [from + size / 2, from + size / 2] : [from + Math.min(8, size * 0.3), from + size - Math.min(8, size * 0.3)])
  const meet = ([l1, h1]: Span, [l2, h2]: Span) => {
    const [l, h] = [Math.max(l1, l2), Math.min(h1, h2)]
    return l > h ? [] : (l === h ? [0.5] : [0.5, 0.95, 0.05, 0.75, 0.25]).map((part) => ({ at: l + (h - l) * part, cost: Math.abs(part - 0.5) * 20 * k }))
  }
  const line = (at: { at: number; cost: number }[], to: (v: number) => [Point, Point]) => at.map((m) => ({ points: to(m.at), cost: m.cost }))
  const [middleA, middleB] = [middleOnly(pa), middleOnly(pb)]
  const ys = meet(span(a.y, a.h, middleA), span(b.y, b.h, middleB))
  if (a.x + a.w <= b.x) return line(ys, (y) => [[a.x + a.w, y], [b.x, y]])
  if (b.x + b.w <= a.x) return line(ys, (y) => [[a.x, y], [b.x + b.w, y]])
  const xs = meet(span(a.x, a.w, middleA), span(b.x, b.w, middleB))
  if (a.y + a.h <= b.y) return line(xs, (x) => [[x, a.y + a.h], [x, b.y]])
  if (b.y + b.h <= a.y) return line(xs, (x) => [[x, a.y], [x, b.y + b.h]])
  return []
}

// middleOnly: a line ends at the middle of a side, since a circle has an edge
// only there, and on the track of the releases a diamond stands there.
const middleOnly = (p: Pick<Placed, 'card' | 'form'>) => isRound(p.card) || p.form === 'track'

// doorsOf are the places where a line may leave or reach a card, best in the
// middle of a side. At the sides of a diamond runs the track.
function doorsOf(p: Placed, long: number): Door[] {
  const b = p.box
  return (middleOnly(p) ? [0.5] : [0.5, 0.25, 0.75, 0.9, 0.1]).flatMap((part) => {
    const [x, y, cost] = [near(b.x + b.w * part), near(b.y + b.h * part), Math.abs(part - 0.5) * 30]
    const all: Door[] = [
      { edge: [b.x, y], end: [near(b.x - long), y], dir: 0, cost: cost + 6 },
      { edge: [b.x + b.w, y], end: [near(b.x + b.w + long), y], dir: 0, cost: cost + 6 },
      { edge: [x, b.y], end: [x, near(b.y - long)], dir: 1, cost },
      { edge: [x, b.y + b.h], end: [x, near(b.y + b.h + long)], dir: 1, cost },
    ]
    return p.form === 'track' ? all.filter((d) => d.dir) : all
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

// Heap gives the smallest first: pop answers how much it is, Infinity when none
// is left, and item says which.
class Heap {
  item = 0
  private keys: number[] = []
  private items: number[] = []
  push(v: number, s: number) {
    const { keys, items } = this
    let i = keys.length
    for (; i > 0; ) {
      const up = (i - 1) >> 1
      if (keys[up]! <= v) break
      keys[i] = keys[up]!
      items[i] = items[up]!
      i = up
    }
    keys[i] = v
    items[i] = s
  }
  pop(): number {
    const { keys, items } = this
    if (!keys.length) return Infinity
    const top = keys[0]!
    this.item = items[0]!
    const [v, s] = [keys.pop()!, items.pop()!]
    const n = keys.length
    if (!n) return top
    let i = 0
    for (let least = 1; least < n; least = 2 * i + 1) {
      if (least + 1 < n && keys[least + 1]! < keys[least]!) least++
      if (keys[least]! >= v) break
      keys[i] = keys[least]!
      items[i] = items[least]!
      i = least
    }
    keys[i] = v
    items[i] = s
    return top
  }
}
