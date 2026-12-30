// The lines of the live map: which ones show, and how each one runs
// (docs/specs/desk-live-map.spec.md, "Decisions" and "The look"). A line never
// runs behind a card it has nothing to do with, nor behind a milestone's own
// text: it takes the gaps between the cards. A way is found once per layout,
// in the map's units; the camera then only moves it.
import type { MapCard, MapLink } from '../generated/views'
import { onScreen, openFrom, visible, type Box, type Cam, type View } from './camera.ts'
import { clearance, isRound, sheetWidth, type Layout, type Placed } from './places.ts'

export interface Line {
  key: string
  kind: MapLink['kind']
  // plan: the line leads to a plan, which is not there yet: it is dashed.
  plan: boolean
  // mine: an end of it is the card that is pointed at or has the focus.
  mine: boolean
  // points are the corners of its way, in pixels of the window; the first one
  // is where its dot is.
  points: Point[]
  path: string
  // tip is the arrow head, for the lines with a direction.
  tip: string
}

// strong lines always show; the others would cover the map.
const strong = new Set<MapLink['kind']>(['owns', 'on', 'belongs'])

// linesOf are the lines to draw in the window v. active is the card that is
// pointed at or has the focus; open is the milestone the window is on, whose
// thin lines show, but for those to an issue that is done: nothing waits for
// it any more. paper is what is drawn of a card's box on the screen. away:
// a card in a milestone is not drawn, and the milestone stands for it.
export function linesOf(links: MapLink[], layout: Layout, cam: Cam, v: View, active: string | null, open: string | null, paper: (id: string, r: Box) => Box = (_, r) => r, away: (p: Placed) => boolean = (p) => layout.placed.get(p.inside!)!.box.w * cam.s < openFrom): Line[] {
  const out: Line[] = []
  const seen = new Set<string>()
  const card = (id: string) => layout.placed.get(id)?.card
  for (const l of links) {
    // A card too small to be seen is stood for by the one it lies in.
    const from = shownAs(l.from, layout, away)
    const to = shownAs(l.to, layout, away)
    if (!from || !to || from === to) continue
    if (inside(from, to, layout) || inside(to, from, layout)) continue
    const mine = !!active && (inside(l.from, active, layout) || inside(l.to, active, layout))
    if (!strong.has(l.kind) && !mine && !(open && card(l.to)?.state !== 'done' && inside(l.from, open, layout) && inside(l.to, open, layout))) continue
    const [a, b] = [onScreen(layout.placed.get(from)!.box, cam, v), onScreen(layout.placed.get(to)!.box, cam, v)]
    if (!visible(a, v) && !visible(b, v)) continue
    const key = `${l.kind} ${from} ${to}`
    if (seen.has(key)) continue
    seen.add(key)
    const way = wayOf(layout, from, to, l.kind)
    if (!way) continue
    const points = way.map(([x, y]): Point => [(x - cam.x) * cam.s + v.w / 2, (y - cam.y) * cam.s + v.h / 2])
    const near = clearance * cam.s * scaleOf(layout, from, to)
    const drawn = toPaper(toPaper(points, a, paper(from, a), near).reverse(), b, paper(to, b), near).reverse()
    out.push({ key, kind: l.kind, plan: card(l.to)?.kind === 'plan', mine, points: drawn, ...bent(drawn, !strong.has(l.kind)) })
  }
  return out
}

// inside: id is outer or lies in it.
export function inside(id: string, outer: string, layout: Layout): boolean {
  for (let at: string | null | undefined = id; at; at = layout.placed.get(at)?.inside) if (at === outer) return true
  return false
}

// clearOf leaves out the lines behind box r, which is a card drawn over its
// neighbours, but for those of the card itself.
export function clearOf(lines: Line[], id: string, r: Box): Line[] {
  return lines.filter(
    (l) =>
      l.key.split(' ').includes(id) ||
      !l.points.slice(1).some(([x, y], i) => {
        const [x0, y0] = l.points[i]!
        return Math.max(x, x0) > r.x && Math.min(x, x0) < r.x + r.w && Math.max(y, y0) > r.y && Math.min(y, y0) < r.y + r.h
      }),
  )
}

function shownAs(id: string, layout: Layout, away: (p: Placed) => boolean): string | null {
  const p = layout.placed.get(id)
  if (!p) return null
  return p.inside && away(p) ? p.inside : id
}

type Point = [x: number, y: number]

const ways = new WeakMap<Layout, Map<string, Point[] | null>>()
function wayOf(layout: Layout, from: string, to: string, kind: MapLink['kind']): Point[] | null {
  let known = ways.get(layout)
  if (!known) ways.set(layout, (known = new Map()))
  const key = `${kind} ${from} ${to}`
  let way = known.get(key)
  if (way === undefined) known.set(key, (way = find(layout, from, to, kind)))
  return way
}

// holdersOf are the milestones the two cards lie in.
const holdersOf = (layout: Layout, from: string, to: string) => new Set([from, to].flatMap((id) => layout.placed.get(id)!.inside ?? []))

// scaleOf is how large the milestone of the line is, as a part of a full one.
function scaleOf(layout: Layout, from: string, to: string): number {
  for (const h of holdersOf(layout, from, to)) return layout.placed.get(h)!.box.w / sheetWidth
  return 1
}

// aside sets the lines of a run and of a merge request a little apart from the
// others in the same gap.
const aside: Partial<Record<MapLink['kind'], number>> = { on: -2, belongs: 2 }

// find is the way from a card to another with the fewest corners, then the
// shortest, past every other card, null if there is none.
function find(layout: Layout, from: string, to: string, kind: MapLink['kind']): Point[] | null {
  const [a, b] = [layout.placed.get(from)!, layout.placed.get(to)!]
  const holders = holdersOf(layout, from, to)
  const k = scaleOf(layout, from, to)
  const c = clearance * k
  const by = (aside[kind] ?? 0) * k

  // What is in the way: the other cards around, and the milestone's own text.
  const ends = [a.box, b.box]
  const reach = 400
  const [x0, y0] = [Math.min(a.box.x, b.box.x) - reach, Math.min(a.box.y, b.box.y) - reach]
  const [x1, y1] = [Math.max(...ends.map((e) => e.x + e.w)) + reach, Math.max(...ends.map((e) => e.y + e.h)) + reach]
  const walls: Box[] = []
  for (const [id, p] of layout.placed) {
    if (id === from || id === to || holders.has(id) || (p.inside && !holders.has(p.inside))) continue
    if (p.box.x < x1 && p.box.x + p.box.w > x0 && p.box.y < y1 && p.box.y + p.box.h > y0) walls.push(p.box)
  }
  for (const id of holders) {
    const h = layout.placed.get(id)!.box
    walls.push({ ...h, h: h.w * layout.head - 10 * k })
  }
  // The two ends are in the way too, but for the line's own last piece.
  const solid = [...walls, ...ends]
  const free = (list: Box[], x: number, y: number, x2: number, y2: number) => {
    const [l, r, t, u] = [Math.min(x, x2), Math.max(x, x2), Math.min(y, y2), Math.max(y, y2)]
    return !list.some((w) => r > w.x - k && l < w.x + w.w + k && u > w.y - k && t < w.y + w.h + k)
  }

  const straight = across(a.box, b.box, isRound(a.card), isRound(b.card), by)
  if (straight && free(walls, ...straight[0], ...straight[1])) return straight

  // The lanes: half a gap beside each card. Lines of the same kind share them.
  const lanesX = new Set<number>()
  const lanesY = new Set<number>()
  const near = (v: number) => Math.round(v * 4) / 4
  // A line between two cards of a milestone stays in it.
  const room = a.inside && a.inside === b.inside ? layout.placed.get(a.inside)!.box : null
  const lane = (x: number, y: number) => {
    if (!room || (x > room.x && x < room.x + room.w)) lanesX.add(near(x))
    if (!room || (y > room.y && y < room.y + room.h)) lanesY.add(near(y))
  }
  for (const w of solid) {
    lane(w.x - c + by, w.y - c + by)
    lane(w.x + w.w + c + by, w.y + w.h + c + by)
  }
  const [out, into] = [doors(a.card, a.box, c, by, near), doors(b.card, b.box, c, by, near)]
  for (const d of [...out, ...into]) {
    lanesX.add(d.lane[0])
    lanesY.add(d.lane[1])
  }
  const xs = [...lanesX].sort((p, q) => p - q)
  const ys = [...lanesY].sort((p, q) => p - q)
  const at = new Map<number, number>(xs.map((x, i) => [x, i]))
  const down = new Map<number, number>(ys.map((y, i) => [y, i]))
  // What a row or a column of lanes can meet at all, looked up once.
  const rows: Box[][] = []
  const columns: Box[][] = []
  const inRow = (i: number) => (rows[i] ??= solid.filter((w) => ys[i]! > w.y - k && ys[i]! < w.y + w.h + k))
  const inColumn = (i: number) => (columns[i] ??= solid.filter((w) => xs[i]! > w.x - k && xs[i]! < w.x + w.w + k))

  // Dijkstra over the crossings; a state is a crossing and how one came there,
  // along (0) or up and down (1).
  const state = (x: number, y: number, d: number) => (y * xs.length + x) * 2 + d
  const cost = new Map<number, number>()
  const before = new Map<number, number>()
  const heap = new Heap()
  const reached = (s: number, v: number, prev: number) => {
    if (v >= (cost.get(s) ?? Infinity)) return
    cost.set(s, v)
    before.set(s, prev)
    heap.push(v, s)
  }
  const corner = 40 * k
  const open = (d: Door) => free(walls, ...d.edge, ...d.lane)
  const first = new Map<number, Door>()
  for (const d of out) {
    if (!open(d)) continue
    const s = state(at.get(d.lane[0])!, down.get(d.lane[1])!, d.dir)
    first.set(s, d)
    reached(s, c, -1)
  }
  const last = new Map<number, Door>()
  for (const d of into) if (open(d)) last.set(at.get(d.lane[0])! + down.get(d.lane[1])! * xs.length, d)
  let best = { v: Infinity, s: -1, door: null as Door | null }
  for (let top = heap.pop(); top; top = heap.pop()) {
    const [v, s] = top
    if (v >= best.v) break
    if (v > cost.get(s)!) continue
    const [dir, cell] = [s % 2, s >> 1]
    const [x, y] = [cell % xs.length, Math.floor(cell / xs.length)]
    const door = last.get(cell)
    if (door) {
      const whole = v + c + (door.dir === dir ? 0 : corner)
      if (whole < best.v) best = { v: whole, s, door }
    }
    for (const [dx, dy] of [[1, 0], [-1, 0], [0, 1], [0, -1]] as const) {
      const [nx, ny] = [x + dx, y + dy]
      if (nx < 0 || ny < 0 || nx >= xs.length || ny >= ys.length) continue
      const turn = dx ? 0 : 1
      if (!free(dx ? inRow(y) : inColumn(x), xs[x]!, ys[y]!, xs[nx]!, ys[ny]!)) continue
      reached(state(nx, ny, turn), v + Math.abs(xs[nx]! - xs[x]!) + Math.abs(ys[ny]! - ys[y]!) + (turn === dir ? 0 : corner), s)
    }
  }
  if (!best.door) return null
  const points: Point[] = [best.door.edge]
  let s = best.s
  for (; s >= 0; s = before.get(s)!) {
    points.push([xs[(s >> 1) % xs.length]!, ys[Math.floor((s >> 1) / xs.length)]!])
    if (before.get(s) === -1) points.push(first.get(s)!.edge)
  }
  return plain(points.reverse())
}

// across is the straight line between two cards that face each other.
function across(a: Box, b: Box, roundA: boolean, roundB: boolean, by: number): [Point, Point] | null {
  // span is the part of an edge where a line may end: not at a corner, and
  // only at the middle of a circle.
  const span = (from: number, size: number, round: boolean): [number, number] => (round ? [from + size / 2, from + size / 2] : [from + Math.min(8, size * 0.3), from + size - Math.min(8, size * 0.3)])
  const meet = ([l1, h1]: [number, number], [l2, h2]: [number, number]) => {
    const [l, h] = [Math.max(l1, l2), Math.min(h1, h2)]
    return l > h ? null : Math.min(h, Math.max(l, (l + h) / 2 + by))
  }
  const y = meet(span(a.y, a.h, roundA), span(b.y, b.h, roundB))
  if (y !== null && a.x + a.w <= b.x) return [[a.x + a.w, y], [b.x, y]]
  if (y !== null && b.x + b.w <= a.x) return [[a.x, y], [b.x + b.w, y]]
  const x = meet(span(a.x, a.w, roundA), span(b.x, b.w, roundB))
  if (x !== null && a.y + a.h <= b.y) return [[x, a.y + a.h], [x, b.y]]
  if (x !== null && b.y + b.h <= a.y) return [[x, a.y], [x, b.y + b.h]]
  return null
}

// Door is where a line leaves or reaches a card: on its edge, and in the lane
// beside it. dir is 0 for one at a side, 1 for one at the top or the bottom.
interface Door {
  edge: Point
  lane: Point
  dir: 0 | 1
}

function doors(card: MapCard, b: Box, c: number, by: number, near: (v: number) => number): Door[] {
  // A circle has an edge only at the middle of its box's sides.
  const off = isRound(card) ? 0 : by * 1.5
  const [x, y] = [near(b.x + b.w / 2 + Math.max(-b.w / 4, Math.min(b.w / 4, off))), near(b.y + b.h / 2 + Math.max(-b.h / 4, Math.min(b.h / 4, off)))]
  const all: Door[] = [
    { edge: [b.x, y], lane: [near(b.x - c + by), y], dir: 0 },
    { edge: [b.x + b.w, y], lane: [near(b.x + b.w + c + by), y], dir: 0 },
    { edge: [x, b.y], lane: [x, near(b.y - c + by)], dir: 1 },
    { edge: [x, b.y + b.h], lane: [x, near(b.y + b.h + c + by)], dir: 1 },
  ]
  // Around a release is its track, and below it its words.
  return card.kind === 'release' ? all.slice(2, 3) : all
}

// plain leaves out the points that are no corners.
function plain(points: Point[]): Point[] {
  return points.filter((p, i) => {
    const [a, b] = [points[i - 1], points[i + 1]]
    return !a || !b || !((a[0] === p[0] && p[0] === b[0]) || (a[1] === p[1] && p[1] === b[1]))
  })
}

// toPaper lets a way that starts at the edge of the box r start at the edge of
// the paper drawn in it, which may be lower. near is how far from the card the
// way is free.
function toPaper(points: Point[], r: Box, paper: Box, near: number): Point[] {
  const [[x, y], next, ...rest] = points as [Point, Point, ...Point[]]
  const side = Math.abs(x - r.x) < 0.5 ? -1 : Math.abs(x - r.x - r.w) < 0.5 ? 1 : 0
  if (!side) return [[x, y < r.y + r.h / 2 ? paper.y : paper.y + paper.h], next, ...rest]
  const edge = side < 0 ? paper.x : paper.x + paper.w
  if (y <= paper.y + paper.h - Math.min(8, paper.h / 2)) return [[edge, y], next, ...rest]
  const low = paper.y + ((y - r.y) / r.h) * paper.h
  // Up beside the card, where its lane is.
  const turns = rest.length > 0 && next[0] !== x && Math.abs(next[0] - x) < near * 2
  const lane = turns ? next[0] : x + side * near
  return plain([[edge, low], [lane, low], ...(turns ? rest : [[lane, y] as Point, next, ...rest])])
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

const n = (v: number) => v.toFixed(1)

// bent is the line through these points with round corners.
function bent(points: Point[], tipped: boolean): { path: string; tip: string } {
  const first = points[0]!
  const last = points.at(-1)!
  let path = `M${n(first[0])},${n(first[1])}`
  for (let i = 1; i < points.length - 1; i++) {
    const [p, c, q] = [points[i - 1]!, points[i]!, points[i + 1]!]
    const [before, after] = [Math.hypot(c[0] - p[0], c[1] - p[1]), Math.hypot(q[0] - c[0], q[1] - c[1])]
    const r = Math.min(8, before / 2, after / 2)
    if (r < 0.5) {
      path += `L${n(c[0])},${n(c[1])}`
      continue
    }
    path += `L${n(c[0] + ((p[0] - c[0]) * r) / before)},${n(c[1] + ((p[1] - c[1]) * r) / before)}Q${n(c[0])},${n(c[1])} ${n(c[0] + ((q[0] - c[0]) * r) / after)},${n(c[1] + ((q[1] - c[1]) * r) / after)}`
  }
  path += `L${n(last[0])},${n(last[1])}`
  const p = points.at(-2)!
  return { path, tip: tipped ? tipAt(last, Math.sign(Math.round(last[0] - p[0])), Math.sign(Math.round(last[1] - p[1]))) : '' }
}

// tipAt is an arrow head that points in the direction (ax, ay).
function tipAt([x, y]: Point, ax: number, ay: number): string {
  return `M${n(x)},${n(y)}l${-ax * 5 - ay * 2.5},${-ay * 5 - ax * 2.5}l${ay * 5},${ax * 5}z`
}
