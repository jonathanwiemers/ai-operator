// The lines of the live map: which ones show, and how each one is drawn
// (docs/specs/desk-live-map.spec.md, "Decisions", "The look" and "The combined
// look"). How they run is in ways.ts: a way is found once per layout, in the
// map's units; the camera then only moves it.
import type { MapLink } from '../generated/views'
import { onScreen, openFrom, visible, type Box, type Cam, type View } from './camera.ts'
import { clearance, sheetWidth, type Layout, type Placed } from './places.ts'
import { groundOf, keyOf, measures, plain, scaleOf, wayOf, waysOf, type Job, type Point, type Way } from './ways.ts'

export interface Line {
  key: string
  kind: MapLink['kind']
  // look is its colour: what it leads to is merged, at work, needs its owner, or
  // none of them. moves: it leads into an issue that runs now.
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
  // dotted: a run or a pipeline is at work at its end.
  dotted: boolean
  // tip is what its ends look like: the head of an arrow where one comes after
  // the other or works on it, a dot where one belongs to the other, else nothing.
  tip: string
}

// linesOf are the lines to draw in the window v: from a project to what is its
// own, from an agent to its issue and its merge request, and the arrows between
// the issues of a milestone, from what comes first to what comes after. The
// others would cover the map: they show for active, the card that is pointed at
// or has the focus. paper is what is drawn of a card's box on the screen. away:
// a card in a milestone is not drawn, and the milestone stands for it. current is
// the card in view: a line that would lead past too much shows from there.
export function linesOf(links: MapLink[], layout: Layout, cam: Cam, v: View, active: string | null, paper: (id: string, r: Box) => Box = (_, r) => r, away: (p: Placed) => boolean = (p) => layout.placed.get(p.inside!)!.box.w * cam.s < openFrom, current: string | null = null): Line[] {
  const out: Line[] = []
  const plan = planOf(links, layout)
  const seen = new Set<string>()
  // long is the length of an arrow head, the same for all.
  const long = Math.min(8, measures(layout.tall).head * cam.s)
  const card = (id: string) => layout.placed.get(id)?.card
  const add = (first: string, after: string, kind: MapLink['kind'], always: boolean) => {
    // A card too small to be seen is stood for by the one it lies in.
    const from = shownAs(first, layout, away)
    const to = shownAs(after, layout, away)
    if (!from || !to || from === to || inside(from, to, layout) || inside(to, from, layout)) return
    const mine = !!active && (inside(first, active, layout) || inside(after, active, layout))
    if (!always && !mine) return
    if (from === first && to === after && plan.quiet.has(`${kind} ${from} ${to}`) && ![active, current].some((id) => id === from || id === to)) return
    const [a, b] = [onScreen(layout.placed.get(from)!.box, cam, v), onScreen(layout.placed.get(to)!.box, cam, v)]
    if (!visible(a, v) && !visible(b, v)) return
    const key = `${kind} ${from} ${to}`
    if (seen.has(key)) return
    seen.add(key)
    const way = pointsOf(plan, layout, { from, to, kind })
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
    const planned = end.kind === 'plan'
    const thick = kind === 'owns' && !planned && layout.placed.get(to)!.box.w >= sheetWidth
    const runs = kind === 'on' ? c.kind === 'agent' : kind === 'waitsFor' && ['running', 'slow', 'overdue'].includes(end.state)
    const dotted = kind === 'on'
    // tips are at how many ends it has a head or a dot.
    const tips = kind === 'owns' || (dotted && !runs) ? 0 : kind === 'companion' ? 2 : 1
    const look = runs || dotted ? 'run' : planned && end.needs?.length ? 'needs' : kind === 'waitsFor' && end.state === 'done' ? 'done' : 'rest'
    out.push({ key, kind, look, moves: kind === 'waitsFor' && end.kind === 'issue' && (end.state === 'running' || end.state === 'slow'), thick, plan: planned, dotted, mine, points: drawn, ...bent(drawn, tips ? long : 0, kind === 'belongs' || kind === 'companion' ? tips : 0) })
  }
  const at = agentsOf(links, layout)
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

// Plan is how the lines of a layout run. The lines of a milestone and of what
// stands beside it are found together, the others one by one when they show.
interface Plan {
  links: MapLink[]
  ways: Map<string, Point[] | null>
  // quiet are the lines to a merge request that show only from one of their two
  // ends, with those that they keep clear of.
  quiet: Map<string, Way[]>
  // lost are the cards with an arrow that found no way, each with those it would
  // come from.
  lost: Map<string, string[]>
}
const plans = new WeakMap<Layout, Plan>()
// found are the last ways of each milestone, with all that they depend on: most
// updates move nothing.
const found = new Map<string, { of: string; are: ReturnType<typeof waysOf> }>()

function planOf(links: MapLink[], layout: Layout): Plan {
  const had = plans.get(layout)
  if (had?.links === links) return had
  const plan: Plan = { links, ways: new Map(), quiet: new Map(), lost: new Map() }
  plans.set(layout, plan)
  const get = (id: string) => layout.placed.get(id)
  const groups = new Map<string, { on: Job[]; waits: Job[]; merges: Job[] }>()
  const add = (from: string, to: string, kind: Job['kind']) => {
    const [a, b] = [get(from), get(to)]
    const own = a?.inside ?? b?.inside ?? a?.card.parent
    if (!a || !b || !own) return
    let group = groups.get(own)
    if (!group) groups.set(own, (group = { on: [], waits: [], merges: [] }))
    group[kind === 'on' ? 'on' : kind === 'waitsFor' ? 'waits' : 'merges'].push({ from, to, kind })
  }
  const at = agentsOf(links, layout)
  for (const [from, to] of layout.arrows) add(from, to, 'waitsFor')
  for (const l of links) {
    if (l.kind === 'belongs') add(at.get(l.to) ?? l.to, l.from, l.kind)
    else if (l.kind === 'on') get(l.from)?.card.kind === 'agent' ? add(l.from, l.to, l.kind) : add(l.to, l.from, l.kind)
  }
  for (const [own, { on, waits, merges }] of groups) {
    const ofIssue = (j: Job) => j.kind === 'belongs' && get(j.from)!.card.kind === 'issue'
    // On a phone the way to a merge request below the milestone is long, and
    // leads past all that comes after its issue.
    const quiet = merges.filter((j) => layout.tall && ofIssue(j))
    const jobs = [...on, ...waits, ...merges.filter((j) => !quiet.includes(j))]
    const of = groundOf(layout, jobs)
    const last = found.get(own)
    const are = last?.of === of ? last.are : waysOf(layout, jobs)
    found.set(own, { of, are })
    const { ways, without } = are
    for (const w of ways) plan.ways.set(keyOf(w), w.points)
    for (const j of [...quiet, ...without.filter(ofIssue)]) plan.quiet.set(keyOf(j), ways)
    // An arrow without a way is left out, and its card says in words what it
    // comes after. What an agent works on has its line in any case.
    for (const j of without) {
      if (j.kind !== 'waitsFor') continue
      plan.ways.set(keyOf(j), null)
      plan.lost.set(j.to, [...(plan.lost.get(j.to) ?? []), j.from])
    }
  }
  return plan
}

// ownersOf are the merge requests that have no line all the time, each with its
// issue: they say in words whose they are.
export function ownersOf(links: MapLink[], layout: Layout): Map<string, string> {
  const quiet = [...planOf(links, layout).quiet.keys()].map((key) => key.split(' ') as [string, string, string])
  return new Map(quiet.map(([, from, to]) => [to, from]))
}

// lostOf are the cards with an arrow that is left out, each with those it comes
// after.
export const lostOf = (links: MapLink[], layout: Layout): Map<string, string[]> => planOf(links, layout).lost

// agentsOf is the agent on each issue.
function agentsOf(links: MapLink[], layout: Layout): Map<string, string> {
  const at = new Map<string, string>()
  for (const l of links) if (l.kind === 'on' && layout.placed.get(l.from)?.card.kind === 'agent') at.set(l.to, l.from)
  return at
}

function pointsOf(plan: Plan, layout: Layout, job: Job): Point[] | null {
  const key = keyOf(job)
  let way = plan.ways.get(key)
  if (way === undefined) plan.ways.set(key, (way = wayOf(layout, job, plan.quiet.get(key)) ?? wayOf(layout, job)))
  return way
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

const n = (v: number) => v.toFixed(1)

// bent is the line through these points with round corners. One with an arrow
// head of this length ends where that begins. With dots it has none, but a dot
// of about half that size at its end, or at both, which touches the card.
function bent(points: Point[], head: number, dots: number): { path: string; tip: string } {
  const first = points[0]!
  const end = points.at(-1)!
  const p = points.at(-2)!
  const [ax, ay] = [Math.sign(Math.round(end[0] - p[0])), Math.sign(Math.round(end[1] - p[1]))]
  const long = Math.min(dots ? 0 : head, Math.hypot(end[0] - p[0], end[1] - p[1]))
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
  if (dots) return { path, tip: [[end, p], [first, points[1]!]].slice(0, dots).map(([at, from]) => dotAt(at!, from!, head * 0.45)).join('') }
  return { path, tip: head ? tipAt(end, ax, ay, long) : '' }
}

// dotAt is a dot with this radius at the end of a line that comes from there.
function dotAt([ex, ey]: Point, from: Point, r: number): string {
  const [x, y] = [ex + Math.sign(Math.round(from[0] - ex)) * r, ey + Math.sign(Math.round(from[1] - ey)) * r]
  return `M${n(x - r)},${n(y)}a${n(r)},${n(r)} 0 1 0 ${n(r * 2)},0a${n(r)},${n(r)} 0 1 0 ${n(-r * 2)},0z`
}

// tipAt is an arrow head that points in the direction (ax, ay).
function tipAt([x, y]: Point, ax: number, ay: number, long: number): string {
  const half = long * 0.6
  return `M${n(x)},${n(y)}l${n(-ax * long - ay * half)},${n(-ay * long - ax * half)}l${n(ay * half * 2)},${n(ax * half * 2)}z`
}
