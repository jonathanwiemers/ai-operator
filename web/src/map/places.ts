// Where the live map puts its cards (docs/specs/desk-live-map.spec.md,
// "Decisions"). The map is a grid of cells. A cell has one big card, a running
// milestone, with what runs on it beside it, and above it its project with
// what comes next. What is quiet shares one cell. A card keeps its place: each
// row of places remembers who has which one, a new card takes the first free
// place, and one that goes leaves a gap.
import type { MapCard, MapLink } from '../generated/views'
import type { Box } from './camera.ts'

// Memory is who has which place, by row of places, and the grid's columns.
// It is kept in this browser.
export interface Memory {
  columns: number
  slots: Record<string, Record<string, number>>
}

export const emptyMemory = (): Memory => ({ columns: 0, slots: {} })

// Placed is a card with its place; depth counts the cards it lies in.
export interface Placed {
  card: MapCard
  box: Box
  depth: number
  // inside is the card this one lies in, null on the map itself.
  inside: string | null
}

export interface Layout {
  placed: Map<string, Placed>
  // all is what the whole map takes.
  all: Box
}

const cell = { w: 1000, h: 720, gap: 70 }
const quietKey = 'quiet'

// round: agents and pipelines are circles.
export const isRound = (c: Pick<MapCard, 'kind'>) => c.kind === 'agent' || c.kind === 'pipeline'
const holdsCards = (c: MapCard) => c.kind === 'milestone' || c.kind === 'queue'

// slotsIn gives every id of ids a place in the row named key.
function slotsIn(memory: Memory, key: string, ids: string[]): Map<string, number> {
  const had = memory.slots[key] ?? {}
  const out = new Map<string, number>()
  const taken = new Set<number>()
  for (const id of ids) {
    const at = had[id]
    if (at === undefined || taken.has(at)) continue
    out.set(id, at)
    taken.add(at)
  }
  let next = 0
  for (const id of ids) {
    if (out.has(id)) continue
    while (taken.has(next)) next++
    out.set(id, next)
    taken.add(next)
  }
  memory.slots[key] = Object.fromEntries(out)
  return out
}

const extent = (m: Map<string, number>) => Math.max(0, ...[...m.values()].map((i) => i + 1))

// columnsFor is how many columns show n cells largest in a window of this
// aspect (width by height).
export function columnsFor(n: number, aspect: number): number {
  let best = 1
  let most = 0
  for (let c = 1; c <= n; c++) {
    const s = sizeAt(n, c, aspect)
    if (s > most * 1.001) [best, most] = [c, s]
  }
  return best
}

const across = (n: number, size: number) => n * size + (n - 1) * cell.gap
const sizeAt = (n: number, columns: number, aspect: number) => Math.min(aspect / across(Math.min(n, columns), cell.w), 1 / across(Math.ceil(n / columns), cell.h))

// place lays the map out and notes the places in memory. opening: the page
// opens now, so another number of columns may be chosen if the kept one shows
// the map much smaller than it could be.
export function place(cards: MapCard[], links: MapLink[], memory: Memory, aspect: number, opening = false): Layout {
  const placed = new Map<string, Placed>()
  const used = new Set<string>()
  const slots = (key: string, ids: string[]) => {
    used.add(key)
    return slotsIn(memory, key, ids)
  }
  const inside = new Map<string, MapCard[]>()
  for (const c of cards) if (c.parent) inside.set(c.parent, [...(inside.get(c.parent) ?? []), c])
  const children = (id: string) => inside.get(id) ?? []
  const put = (card: MapCard, box: Box, within: string | null = null) => {
    placed.set(card.id, { card, box, depth: within ? (placed.get(within)?.depth ?? 0) + 1 : 0, inside: within })
  }
  // beside: a card that stands beside a milestone, not in it.
  const beside = (c: MapCard) => isRound(c) || c.kind === 'mergeRequest'
  const works = (c: MapCard) => children(c.id).some(beside)
  const byPlace = (a: MapCard, b: MapCard) => (a.milestoneInfo?.position || 1e6) - (b.milestoneInfo?.position || 1e6) || (a.milestoneIID ?? 0) - (b.milestoneIID ?? 0)

  // Which cards are big, which stand small beside their project.
  const quiet: MapCard[] = []
  const cells: { key: string; project?: MapCard; big: MapCard; side: MapCard[] }[] = []
  for (const p of cards.filter((c) => c.kind === 'project')) {
    const own = children(p.id)
    const holders = own.filter(holdsCards).sort(byPlace)
    let big = holders.filter((c) => works(c) || (c.kind === 'milestone' && c.state !== 'waiting' && c.state !== 'idle'))
    if (!big.length) big = holders.slice(0, 1)
    const side = own.filter((c) => !big.includes(c)).flatMap((c) => [c, ...(c.kind === 'plan' ? children(c.id) : [])])
    if (!big.length) quiet.push(p, ...side)
    else big.forEach((b, i) => cells.push({ key: b.id, big: b, project: i ? undefined : p, side: i ? [] : side }))
  }

  const where = slots('cells', [...cells.map((c) => c.key), ...(quiet.length ? [quietKey] : [])])
  const n = Math.max(1, extent(where))
  const wanted = columnsFor(n, aspect)
  if (!memory.columns || (opening && sizeAt(n, memory.columns, aspect) < 0.75 * sizeAt(n, wanted, aspect))) memory.columns = wanted
  const origin = (key: string) => {
    const i = where.get(key) ?? 0
    return { x: (i % memory.columns) * (cell.w + cell.gap), y: Math.floor(i / memory.columns) * (cell.h + cell.gap) }
  }

  for (const c of cells) {
    const o = origin(c.key)
    if (c.project) {
      put(c.project, { x: o.x, y: o.y, w: 240, h: 180 })
      const at = slots(`side ${c.project.id}`, c.side.map((s) => s.id))
      const grid = gridFor(extent(at), 710, 180, 0.75, 30)
      for (const s of c.side) fill(s, shaped(s, grid(at.get(s.id)!, o.x + 290, o.y)))
    }
    big(c.big, { x: o.x, y: o.y + (c.project ? 255 : 130), w: 620, h: 465 })
  }
  if (quiet.length) {
    const o = origin(quietKey)
    const at = slots(quietKey, quiet.map((c) => c.id))
    const grid = gridFor(Math.max(extent(at), 12), cell.w, cell.h, 0.75, 34)
    for (const c of quiet) fill(c, shaped(c, grid(at.get(c.id)!, o.x, o.y)))
  }

  // fill puts a card and, in a milestone, its issues and releases.
  function fill(m: MapCard, box: Box) {
    put(m, box)
    if (!holdsCards(m)) return
    const inner = children(m.id).filter((c) => !beside(c))
    const at = slots(`in ${m.id}`, inner.map((c) => c.id))
    const pad = box.w * 0.025
    const top = box.h * headShare
    const grid = gridFor(Math.max(extent(at), 4), box.w - 2 * pad, box.h - top - pad, 0.75, box.w * issueGap)
    for (const c of inner) put(c, grid(at.get(c.id)!, box.x + pad, box.y + top), m.id)
  }

  // big puts a milestone, and beside it what runs on it and its merge
  // requests, a row per issue.
  function big(m: MapCard, box: Box) {
    fill(m, box)
    const own = children(m.id)
    // to is what a card beside the milestone belongs to, works on or tests.
    const to = new Map<string, string>()
    for (const l of links) if (l.kind === 'belongs' || l.kind === 'on') to.set(l.from, l.to)
    const mrs = own.filter((c) => c.kind === 'mergeRequest')
    const agents = own.filter((c) => c.kind === 'agent')
    // A row is an issue with its agent and its first merge request; a further
    // merge request, a companion, gets a row of its own.
    const rows = new Map<string, MapCard[]>()
    for (const c of [...agents, ...mrs]) {
      const key = to.get(c.id) ?? c.id
      const row = rows.get(key)
      if (row?.some((r) => r.kind === c.kind)) rows.set(c.id, [c])
      else rows.set(key, [...(row ?? []), c])
    }
    // A pipeline stands right of the merge request it tests; before there is
    // one, in the row of the issue.
    const pipelines = own.filter((c) => c.kind === 'pipeline')
    for (const p of pipelines) {
      const target = to.get(p.id) ?? p.id
      if (![...rows.values()].some((r) => r.some((c) => c.id === target)) && !rows.has(target)) rows.set(target, [])
    }
    const ys = slots(`beside ${m.id}`, [...rows.keys()])
    const k = Math.min(1, 3 / Math.max(1, extent(ys)))
    for (const [key, row] of rows) {
      const y = box.y + (ys.get(key)! + 0.5) * 155 * k
      const x = box.x + box.w + 45
      for (const c of row) {
        if (c.kind === 'agent') put(c, { x, y: y - 60 * k, w: 120 * k, h: 120 * k })
        else put(c, { x: x + 145 * k, y: y - 45 * k, w: 120 * k, h: 90 * k })
      }
      for (const p of pipelines) {
        const target = to.get(p.id) ?? p.id
        if (target === key || row.some((c) => c.id === target)) put(p, { x: x + 280 * k, y: y - 27 * k, w: 54 * k, h: 54 * k })
      }
    }
  }

  // Rows of what is gone are forgotten, or the memory would only grow.
  for (const key of Object.keys(memory.slots)) if (!used.has(key)) delete memory.slots[key]
  return { placed, all: around([...placed.values()].map((p) => p.box)) }
}

// issueGap is the space between two issues, as a part of their milestone's
// width. Lines run in it.
export const issueGap = 0.02

// headShare is the part of a milestone's height its own text gets; its issues
// lie below.
export const headShare = 0.335

// shaped is a circle's box in the place r of a rectangle.
function shaped(c: MapCard, r: Box): Box {
  if (!isRound(c)) return r
  const d = Math.min(r.w, r.h) * 0.8
  return { x: r.x + (r.w - d) / 2, y: r.y + (r.h - d) / 2, w: d, h: d }
}

// gridFor is the grid of at least n equal places, height being ratio of the
// width, that fills w by h with the largest places.
function gridFor(n: number, w: number, h: number, ratio: number, gap: number): (i: number, x: number, y: number) => Box {
  let size = 0
  let columns = 1
  for (let c = 1; c <= n; c++) {
    const rows = Math.ceil(n / c)
    const s = Math.min((w - (c - 1) * gap) / c, (h - (rows - 1) * gap) / rows / ratio)
    if (s > size + 0.01) [size, columns] = [s, c]
  }
  size = Math.max(size, 1)
  return (i, x, y) => ({ x: x + (i % columns) * (size + gap), y: y + Math.floor(i / columns) * (size * ratio + gap), w: size, h: size * ratio })
}

function around(boxes: Box[]): Box {
  if (!boxes.length) return { x: 0, y: 0, w: cell.w, h: cell.h }
  const x = Math.min(...boxes.map((b) => b.x))
  const y = Math.min(...boxes.map((b) => b.y))
  return { x, y, w: Math.max(...boxes.map((b) => b.x + b.w)) - x, h: Math.max(...boxes.map((b) => b.y + b.h)) - y }
}
