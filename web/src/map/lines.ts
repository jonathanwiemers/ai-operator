// The lines of the live map: which ones show, and how each one runs
// (docs/specs/desk-live-map.spec.md, "Decisions"). A line never runs behind a
// card it has nothing to do with: it takes the gaps between the cards. Boxes
// are on the screen, in pixels.
import type { MapLink } from '../generated/views'
import { openFrom, visible, type Box, type View } from './camera.ts'
import { issueGap, type Layout } from './places.ts'

export interface Line {
  key: string
  kind: MapLink['kind']
  // plan: the line leads to a plan, which is not there yet: it is dashed.
  plan: boolean
  // mine: an end of it is the card that is pointed at or has the focus.
  mine: boolean
  path: string
  // tip is the arrow head, for the lines with a direction.
  tip: string
}

// strong lines always show; the others would cover the map.
const strong = new Set<MapLink['kind']>(['owns', 'on', 'belongs'])

// linesOf are the lines to draw in the window v. boxOf gives a card's box on
// the screen, also outside the window. active is the card that is pointed at or has the focus;
// open is the milestone the window is on, whose thin lines show.
export function linesOf(links: MapLink[], layout: Layout, boxOf: (id: string) => Box | null, v: View, active: string | null, open: string | null): Line[] {
  const tops = [...layout.placed.values()].flatMap((p) => (p.inside ? [] : (boxOf(p.card.id) ?? [])))
  const holder = (id: string) => boxOf(layout.placed.get(id)?.inside ?? '')
  const out: Line[] = []
  const seen = new Set<string>()
  for (const l of links) {
    // A card too small to be seen is stood for by the one it lies in.
    const from = shownAs(l.from, layout, boxOf)
    const to = shownAs(l.to, layout, boxOf)
    if (!from || !to || from === to) continue
    if (inside(from, to, layout) || inside(to, from, layout)) continue
    const mine = !!active && (inside(l.from, active, layout) || inside(l.to, active, layout))
    if (!strong.has(l.kind) && !mine && !(open && inside(l.from, open, layout) && inside(l.to, open, layout))) continue
    const a = boxOf(from)
    const b = boxOf(to)
    if (!a || !b || (!visible(a, v) && !visible(b, v))) continue
    const key = `${l.kind} ${from} ${to}`
    if (seen.has(key)) continue
    seen.add(key)
    out.push({ key, kind: l.kind, plan: layout.placed.get(l.to)?.card.kind === 'plan', mine, ...route(l.kind, key, a, b, holder(from), holder(to), tops) })
  }
  return out
}

// inside: id is outer or lies in it.
export function inside(id: string, outer: string, layout: Layout): boolean {
  for (let at: string | null | undefined = id; at; at = layout.placed.get(at)?.inside) if (at === outer) return true
  return false
}

function shownAs(id: string, layout: Layout, boxOf: (id: string) => Box | null): string | null {
  const p = layout.placed.get(id)
  if (!p) return null
  if (!p.inside) return id
  const outer = boxOf(p.inside)
  return outer && outer.w >= openFrom ? id : p.inside
}

type Point = [x: number, y: number]
type Drawn = { path: string; tip: string }

const midX = (b: Box) => b.x + b.w / 2
const midY = (b: Box) => b.y + b.h / 2

// route is how the line from a to b runs. inA and inB are the milestones a and
// b lie in, tops the cards that lie in none.
function route(kind: MapLink['kind'], key: string, a: Box, b: Box, inA: Box | null, inB: Box | null, tops: Box[]): Drawn {
  const tipped = !strong.has(kind)
  if (inA && inB && inA.x === inB.x && inA.y === inB.y) return bent(between(a, b, inA.w * issueGap, lane(key)), tipped)
  const others = tops.filter((t) => t !== a && t !== b && !same(t, a) && !same(t, b))
  const m = inB ?? inA
  const outer = inB ? a : b
  if (m && !(inA && inB) && outer.x > m.x + m.w) {
    const way = beside(outer, inB ? b : a, m, others.filter((t) => !same(t, m)), kind === 'on' ? 0.7 : 0.3)
    return bent(inB ? way : way.reverse(), tipped)
  }
  const direct = curve(a, b, tipped)
  return m || !direct.points.some((p) => others.some((o) => within(p, o))) ? direct : bent(around(a, b, others), tipped)
}

const same = (a: Box, b: Box) => a.x === b.x && a.y === b.y && a.w === b.w
const within = ([x, y]: Point, b: Box) => x > b.x && x < b.x + b.w && y > b.y && y < b.y + b.h

// lane sets lines in the same gap a little apart: -1, 0 or 1.
function lane(key: string): number {
  let h = 0
  for (const c of key) h = (h * 31 + c.charCodeAt(0)) % 9973
  return (h % 3) - 1
}

// between runs from an issue to another of the same milestone: straight to the
// next one, else along the gaps, gap wide.
function between(a: Box, b: Box, gap: number, at: number): Point[] {
  const row = Math.abs(a.y - b.y) < 1
  const column = Math.abs(a.x - b.x) < 1
  const right = b.x > a.x
  const down = b.y > a.y
  const off = gap * (0.5 + 0.22 * at)
  if (row && Math.abs(a.x - b.x) < a.w + gap * 1.5) return [[right ? a.x + a.w : a.x, midY(a)], [right ? b.x : b.x + b.w, midY(b)]]
  const next = Math.abs(a.y - b.y) < a.h + gap * 1.5
  if (column && next) return [[midX(a), down ? a.y + a.h : a.y], [midX(b), down ? b.y : b.y + b.h]]
  // Out and in at different points, so that the lines of one card stay apart.
  const ax = a.x + a.w * 0.4
  const bx = b.x + b.w * 0.6
  if (row) return [[ax, a.y], [ax, a.y - off], [bx, a.y - off], [bx, b.y]]
  const edge = down ? a.y + a.h : a.y
  const first = down ? edge + off : edge - off
  const end = down ? b.y : b.y + b.h
  if (next) return [[ax, edge], [ax, first], [bx, first], [bx, end]]
  const x = right ? b.x - off : b.x + b.w + off
  const last = down ? end - off : end + off
  return [[ax, edge], [ax, first], [x, first], [x, last], [bx, last], [bx, end]]
}

// beside runs from a card right of the milestone m to an issue in it: past the
// other cards, down m's edge and along the gap above the issue. at sets an
// agent's line apart from a merge request's.
function beside(card: Box, issue: Box, m: Box, others: Box[], at: number): Point[] {
  const gap = m.w * issueGap
  const x = m.x + m.w + gap * (1 + 2 * at)
  const y = issue.y - gap * at
  const inX = issue.x + issue.w * at
  const inTheWay = others.filter((o) => o.x < card.x && o.x + o.w > x && o.y < midY(card) && o.y + o.h > midY(card))
  const start: Point[] = [[card.x, midY(card)]]
  if (inTheWay.length) {
    const below = Math.max(card.y + card.h, ...inTheWay.map((o) => o.y + o.h)) + gap / 2
    start.splice(0, 1, [midX(card), card.y + card.h], [midX(card), below])
  }
  const [, from] = start.at(-1)!
  return [...start, [x, from], [x, y], [inX, y], [inX, issue.y]]
}

// around runs over the cards between a and b: up, along, and down to b, at its
// side when another card is above it.
function around(a: Box, b: Box, others: Box[]): Point[] {
  const gap = a.w * 0.07
  const y = a.y - gap
  const covered = others.some((o) => o.x < midX(b) && o.x + o.w > midX(b) && o.y < Math.max(y, b.y) && o.y + o.h > Math.min(y, b.y))
  const start: Point[] = [[midX(a), a.y], [midX(a), y]]
  if (!covered) return [...start, [midX(b), y], [midX(b), b.y > y ? b.y : b.y + b.h]]
  return [...start, [b.x - gap, y], [b.x - gap, midY(b)], [b.x, midY(b)]]
}

const n = (v: number) => v.toFixed(1)

// bent is the line through these points with round corners.
function bent(points: Point[], tipped: boolean): Drawn {
  const first = points[0]!
  const last = points.at(-1)!
  let path = `M${n(first[0])},${n(first[1])}`
  for (let i = 1; i < points.length - 1; i++) {
    const [p, c, q] = [points[i - 1]!, points[i]!, points[i + 1]!]
    const [before, after] = [Math.hypot(c[0] - p[0], c[1] - p[1]), Math.hypot(q[0] - c[0], q[1] - c[1])]
    const r = Math.min(12, before / 2, after / 2)
    if (r < 0.5) continue
    path += `L${n(c[0] + ((p[0] - c[0]) * r) / before)},${n(c[1] + ((p[1] - c[1]) * r) / before)}Q${n(c[0])},${n(c[1])} ${n(c[0] + ((q[0] - c[0]) * r) / after)},${n(c[1] + ((q[1] - c[1]) * r) / after)}`
  }
  path += `L${n(last[0])},${n(last[1])}`
  const p = points.at(-2)!
  return { path, tip: tipped ? tipAt(last, Math.sign(Math.round(last[0] - p[0])), Math.sign(Math.round(last[1] - p[1]))) : '' }
}

// tipAt is an arrow head that points in the direction (ax, ay).
function tipAt([x, y]: Point, ax: number, ay: number): string {
  return `M${n(x)},${n(y)}l${-ax * 6 - ay * 3},${-ay * 6 - ax * 3}l${ay * 6},${ax * 6}z`
}

// curve runs from the side of a that faces b to the side of b that faces a.
// points are some it goes through.
function curve(a: Box, b: Box, tipped: boolean): Drawn & { points: Point[] } {
  const gapX = Math.max(b.x - a.x - a.w, a.x - b.x - b.w)
  const gapY = Math.max(b.y - a.y - a.h, a.y - b.y - b.h)
  const flat = gapX > gapY
  const dx = Math.sign(midX(b) - midX(a)) || 1
  const dy = Math.sign(midY(b) - midY(a)) || 1
  const from: Point = flat ? [dx > 0 ? a.x + a.w : a.x, midY(a)] : [midX(a), dy > 0 ? a.y + a.h : a.y]
  const to: Point = flat ? [dx > 0 ? b.x : b.x + b.w, midY(b)] : [midX(b), dy > 0 ? b.y : b.y + b.h]
  const bend = Math.max(6, (flat ? Math.abs(to[0] - from[0]) : Math.abs(to[1] - from[1])) / 2)
  const [sx, sy] = flat ? [dx * bend, 0] : [0, dy * bend]
  const c1: Point = [from[0] + sx, from[1] + sy]
  const c2: Point = [to[0] - sx, to[1] - sy]
  const points = Array.from({ length: 19 }, (_, i): Point => {
    const t = (i + 1) / 20
    const u = 1 - t
    const at = (k: 0 | 1) => u ** 3 * from[k] + 3 * u * u * t * c1[k] + 3 * u * t * t * c2[k] + t ** 3 * to[k]
    return [at(0), at(1)]
  })
  return { points, path: `M${from.map(n).join()}C${c1.map(n).join()} ${c2.map(n).join()} ${to.map(n).join()}`, tip: tipped ? tipAt(to, flat ? dx : 0, flat ? 0 : dy) : '' }
}
