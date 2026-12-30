// The lines of the live map: which ones show, and how each one runs
// (docs/specs/desk-live-map.spec.md, "Decisions", "The look" and "The combined
// look"). A line never
// runs behind a card it has nothing to do with, nor behind a milestone's own
// text: it takes the gaps between the cards. A way is found once per layout,
// in the map's units; the camera then only moves it.
import type { MapCard, MapLink } from '../generated/views'
import { onScreen, openFrom, visible, type Box, type Cam, type View } from './camera.ts'
import { clearance, isRound, sheetWidth, type Layout, type Placed } from './places.ts'

export interface Line {
  key: string
  kind: MapLink['kind']
  // look is its colour: what it leads to is merged, at work, needs its owner, or
  // none of them. moves: something goes on at its end now.
  look: 'rest' | 'done' | 'run' | 'needs'
  moves: boolean
  // thick: from a project to its milestone at work.
  thick: boolean
  // plan: the line leads to a plan, which is not there yet: it is dashed.
  plan: boolean
  // mine: an end of it is the card that is pointed at or has the focus.
  mine: boolean
  // points are the corners of its way, in pixels of the window.
  points: Point[]
  path: string
  // tip is the arrow head. A thick line has none.
  tip: string
}

// linesOf are the lines to draw in the window v: from a project to what is its
// own, from an agent to its issue and its merge request, and the arrows between
// the issues of a milestone, from what comes first to what comes after. The
// others would cover the map: they show for active, the card that is pointed at
// or has the focus. paper is what is drawn of a card's box on the screen. away:
// a card in a milestone is not drawn, and the milestone stands for it.
export function linesOf(links: MapLink[], layout: Layout, cam: Cam, v: View, active: string | null, paper: (id: string, r: Box) => Box = (_, r) => r, away: (p: Placed) => boolean = (p) => layout.placed.get(p.inside!)!.box.w * cam.s < openFrom): Line[] {
  const out: Line[] = []
  const seen = new Set<string>()
  const card = (id: string) => layout.placed.get(id)?.card
  const add = (first: string, after: string, kind: MapLink['kind'], always: boolean) => {
    // A card too small to be seen is stood for by the one it lies in.
    const from = shownAs(first, layout, away)
    const to = shownAs(after, layout, away)
    if (!from || !to || from === to || inside(from, to, layout) || inside(to, from, layout)) return
    const mine = !!active && (inside(first, active, layout) || inside(after, active, layout))
    if (!always && !mine) return
    const [a, b] = [onScreen(layout.placed.get(from)!.box, cam, v), onScreen(layout.placed.get(to)!.box, cam, v)]
    if (!visible(a, v) && !visible(b, v)) return
    const key = `${kind} ${from} ${to}`
    if (seen.has(key)) return
    seen.add(key)
    const way = wayOf(layout, from, to, kind, kind === 'belongs' ? track(from, card(to)!) : 0)
    if (!way) return
    const points = way.map(([x, y]): Point => [(x - cam.x) * cam.s + v.w / 2, (y - cam.y) * cam.s + v.h / 2])
    const near = clearance * cam.s * scaleOf(layout, from, to)
    const [pa, pb] = [paper(from, a), paper(to, b)]
    // One to or from the mark of a release goes to its middle, and a straight
    // one of a project where both papers are.
    if (points.length === 2) for (const [r, m] of [[a, pa], [b, pb]] as const) {
      if (layout.placed.get(m === pa ? from : to)!.form !== 'tag' || m.w > r.w - 1) continue
      const i = points[0]![0] === points[1]![0] ? 0 : 1
      for (const p of points) p[i] = i ? m.y + m.h / 2 : m.x + m.w / 2
    }
    if (kind === 'owns' && points.length === 2 && points[0]![1] === points[1]![1]) {
      const [low, high] = [Math.max(pa.y, pb.y) + 9, Math.min(pa.y + pa.h, pb.y + pb.h) - 9]
      for (const p of points) if (low < high) p[1] = Math.min(high, Math.max(low, p[1]))
    }
    const drawn = toPaper(toPaper(points, a, pa, near).reverse(), b, pb, near).reverse()
    const [c, end] = [card(first)!, card(after)!]
    const plan = end.kind === 'plan'
    const thick = kind === 'owns' && layout.placed.get(to)!.box.w >= sheetWidth
    const runs = kind === 'on' ? c.kind === 'agent' : kind === 'waitsFor' && ['running', 'slow', 'overdue'].includes(end.state)
    const look = runs ? 'run' : plan && end.needs?.length ? 'needs' : kind === 'waitsFor' && end.state === 'done' ? 'done' : 'rest'
    out.push({ key, kind, look, moves: runs && end.kind !== 'release', thick, plan, mine, points: drawn, ...bent(drawn, !thick) })
  }
  // track counts the issues of a milestone with a merge request: the lines of two
  // of them run side by side in a gap, or one could not tell them apart.
  const tracks = new Map<string, string[]>()
  const track = (from: string, merge: MapCard) => {
    const all = tracks.get(merge.parent ?? '') ?? []
    tracks.set(merge.parent ?? '', all)
    if (!all.includes(from)) all.push(from)
    return all.indexOf(from)
  }
  // at is the agent on each issue.
  const at = new Map<string, string>()
  for (const l of links) if (l.kind === 'on' && card(l.from)?.kind === 'agent') at.set(l.to, l.from)
  for (const l of links) {
    if (l.kind === 'belongs') add(at.get(l.to) ?? l.to, l.from, l.kind, true)
    else if (l.kind === 'on' && card(l.from)?.kind !== 'agent') add(l.to, l.from, l.kind, true)
    else if (l.kind === 'waitsFor') {
      // Between issues the layout says which ones are worth an arrow.
      if (card(l.from)?.kind === 'release') add(l.to, l.from, l.kind, false)
    } else if (l.kind === 'next') add(l.to, l.from, l.kind, false)
    else add(l.from, l.to, l.kind, l.kind !== 'companion')
  }
  const drawn = (id: string) => !away(layout.placed.get(id)!)
  for (const [from, to] of layout.arrows) if (drawn(from) && drawn(to)) add(from, to, 'waitsFor', true)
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
function wayOf(layout: Layout, from: string, to: string, kind: MapLink['kind'], track: number): Point[] | null {
  let known = ways.get(layout)
  if (!known) ways.set(layout, (known = new Map()))
  const key = `${kind} ${from} ${to} ${track}`
  let way = known.get(key)
  if (way === undefined) known.set(key, (way = find(layout, from, to, kind, track)))
  return way
}

// holdersOf are the milestones the two cards lie in.
const holdersOf = (layout: Layout, from: string, to: string) => new Set([from, to].flatMap((id) => layout.placed.get(id)!.inside ?? []))

// scaleOf is how large the milestone of the line is, as a part of a full one.
function scaleOf(layout: Layout, from: string, to: string): number {
  for (const h of holdersOf(layout, from, to)) return layout.placed.get(h)!.box.w / sheetWidth
  return 1
}

// aside sets the lines of a run a little apart from the others in the same gap.
const aside: Partial<Record<MapLink['kind'], number>> = { on: -2 }

// find is the way from a card to another with the fewest corners, then the
// shortest, past every other card, null if there is none.
function find(layout: Layout, from: string, to: string, kind: MapLink['kind'], track: number): Point[] | null {
  const [a, b] = [layout.placed.get(from)!, layout.placed.get(to)!]
  const holders = holdersOf(layout, from, to)
  const k = scaleOf(layout, from, to)
  const c = clearance * k
  // In a tall milestone the line of an agent has the free right side.
  const by = (kind === 'on' && layout.tall ? 4 : kind === 'belongs' ? (layout.tall ? [5, -8, 10] : [2, -8, 9])[track % 3]! : aside[kind] ?? (b.card.kind === 'plan' ? 6 : 0)) * k

  // At the free right side of a tall milestone it keeps off the arrows there.
  const byX = kind === 'on' && layout.tall ? 12 * k : by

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
    walls.push({ ...h, h: h.w * layout.head - 4 * k })
    const { now, room } = layout.stands.get(id) ?? {}
    if (now && room) walls.push({ x: h.x + room.x * h.w, y: h.y + room.y * h.h, w: room.w * h.w, h: room.h * h.h })
  }
  // In a tall milestone the line of an agent goes round the arrows from an issue
  // to its release, by the free right side.
  if (kind === 'on' && layout.tall)
    for (const [f, t] of layout.arrows) {
      const [p, q] = [layout.placed.get(f)!, layout.placed.get(t)!]
      if (p.inside && holders.has(p.inside) && q.box.x > p.box.x + p.box.w && q.box.y < p.box.y + p.box.h) walls.push({ x: p.box.x + p.box.w, y: Math.max(p.box.y, q.box.y) + 20 * k, w: q.box.x - p.box.x - p.box.w, h: 20 * k })
    }
  // The two ends are in the way too, but for the line's own last piece.
  const solid = [...walls, ...ends]
  const free = (list: Box[], x: number, y: number, x2: number, y2: number) => {
    const [l, r, t, u] = [Math.min(x, x2), Math.max(x, x2), Math.min(y, y2), Math.max(y, y2)]
    return !list.some((w) => r > w.x - k && l < w.x + w.w + k && u > w.y - k && t < w.y + w.h + k)
  }

  const straight = across(a.box, b.box, isRound(a.card), isRound(b.card), by, c).find(([p, q]) => free(walls, ...p, ...q))
  if (straight) return straight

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
    lane(w.x - c + byX, w.y - c + by)
    lane(w.x + w.w + c + byX, w.y + w.h + c + by)
  }
  // An arrow that turns leaves and reaches a tile above or below, since the
  // straight ones of a row are at its sides.
  const sides: [Door[], Door[]] = [doors(a.card, a.box, c, by, near), doors(b.card, b.box, c, by, near)]
  // The line of an agent leaves where its merge request does not stand, and
  // arrives beside the middle of a side, not where an arrow of a row does.
  if (kind === 'on') {
    sides[0].splice(layout.tall ? 0 : 3, 1)
    const y = near(b.box.y + (b.box.h * (layout.tall ? 3 : 1)) / 4)
    if (!isRound(b.card)) for (const d of sides[1]) if (!d.dir) d.edge[1] = d.lane[1] = y
  }
  const [out, into] = kind === 'waitsFor' ? [sides[0].filter((d) => d.dir), sides[1].filter((d) => d.dir)] : sides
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
      // In a wide one it comes from above, where no arrow of a row is.
      const whole = v + c + (door.dir === dir ? 0 : corner) + (kind === 'on' && !layout.tall && !door.dir ? corner * 2 : 0)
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

// across are the straight lines between two cards that face each other: in the
// middle of what faces, or beside what stands there.
function across(a: Box, b: Box, roundA: boolean, roundB: boolean, by: number, c: number): [Point, Point][] {
  // span is the part of an edge where a line may end: not at a corner, and
  // only at the middle of a circle.
  const span = (from: number, size: number, round: boolean): [number, number] => (round ? [from + size / 2, from + size / 2] : [from + Math.min(8, size * 0.3), from + size - Math.min(8, size * 0.3)])
  const meet = ([l1, h1]: [number, number], [l2, h2]: [number, number]) => {
    const [l, h] = [Math.max(l1, l2), Math.min(h1, h2)]
    return l > h ? [] : [Math.min(h, Math.max(l, (l + h) / 2 + by)), Math.max(l, h - c / 2)]
  }
  const ys = meet(span(a.y, a.h, roundA), span(b.y, b.h, roundB))
  if (a.x + a.w <= b.x) return ys.map((y) => [[a.x + a.w, y], [b.x, y]])
  if (b.x + b.w <= a.x) return ys.map((y) => [[a.x, y], [b.x + b.w, y]])
  const xs = meet(span(a.x, a.w, roundA), span(b.x, b.w, roundB))
  if (a.y + a.h <= b.y) return xs.map((x) => [[x, a.y + a.h], [x, b.y]])
  if (b.y + b.h <= a.y) return xs.map((x) => [[x, a.y], [x, b.y + b.h]])
  return []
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
  return all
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

// bent is the line through these points with round corners. One with a tip ends
// where that begins.
function bent(points: Point[], tipped: boolean): { path: string; tip: string } {
  const first = points[0]!
  const end = points.at(-1)!
  const p = points.at(-2)!
  const [ax, ay] = [Math.sign(Math.round(end[0] - p[0])), Math.sign(Math.round(end[1] - p[1]))]
  const long = tipped ? Math.min(8, Math.hypot(end[0] - p[0], end[1] - p[1]) * 0.6) : 0
  const last: Point = [end[0] - ax * long, end[1] - ay * long]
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
  return { path, tip: tipped ? tipAt(end, ax, ay, long) : '' }
}

// tipAt is an arrow head that points in the direction (ax, ay).
function tipAt([x, y]: Point, ax: number, ay: number, long: number): string {
  const half = long * 0.6
  return `M${n(x)},${n(y)}l${n(-ax * long - ay * half)},${n(-ay * long - ax * half)}l${n(ay * half * 2)},${n(ax * half * 2)}z`
}
