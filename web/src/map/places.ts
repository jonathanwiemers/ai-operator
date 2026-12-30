// Where the live map puts its cards (docs/specs/desk-live-map.spec.md,
// "Decisions" and "The look"). The map is a grid of cells. A cell has one big
// card, a running milestone, with what runs on it beside it, and above it its
// project with what comes next. What is quiet shares one cell. A card keeps
// its place: each row of places remembers who has which one, a new card takes
// the first free place, and one that goes leaves a gap.
//
// In a milestone the left column has the issues in work and below them the
// merged ones, the right column those that wait, the bottom the releases.
import type { MapCard, MapLink } from '../generated/views'
import type { Box } from './camera.ts'

// Memory is who has which place, by row of places, and the grid's columns.
// It is kept in this browser.
export interface Memory {
  v: 2
  columns: number
  slots: Record<string, Record<string, number>>
}

export const emptyMemory = (): Memory => ({ v: 2, columns: 0, slots: {} })

// memoryFrom reads a kept memory. One of another version, or none at all, is
// an empty one: the map is laid out anew.
export function memoryFrom(kept: string | null): Memory {
  try {
    const m = JSON.parse(kept ?? '') as Partial<Memory> | null
    const rows = m?.slots && typeof m.slots === 'object' ? Object.values(m.slots) : null
    if (m?.v === 2 && isPlace(m.columns) && rows?.every((r) => r && typeof r === 'object' && Object.values(r).every(isPlace))) return m as Memory
  } catch {
    // Not JSON.
  }
  return emptyMemory()
}
const isPlace = (v: unknown) => Number.isInteger(v) && (v as number) >= 0 && (v as number) < 5000

// Form is how a card is drawn. An issue's form is that of its place, so it
// stays while the place does (see Held).
export type Form = 'pill' | 'sheet' | 'plan' | 'work' | 'ticket' | 'line' | 'release' | 'merge' | 'agent' | 'pipeline'

// Placed is a card with its place; depth counts the cards it lies in.
export interface Placed {
  card: MapCard
  box: Box
  form: Form
  depth: number
  // inside is the card this one lies in, null on the map itself.
  inside: string | null
}

export interface Layout {
  placed: Map<string, Placed>
  // issues are those of each milestone, also one without a place (see Held).
  issues: Map<string, MapCard[]>
  // all is what the whole map takes.
  all: Box
  // head is the height a milestone's own text gets, as a part of its width.
  head: number
  // tall: laid out for a window that is higher than wide.
  tall: boolean
}

export const emptyLayout = (): Layout => ({ placed: new Map(), issues: new Map(), all: { x: 0, y: 0, w: shapes.wide.cell.w, h: shapes.wide.cell.h }, head: headOf(shapes.wide), tall: false })

// Held is the milestone whose places stay as they were in a layout, since the
// card in view lies in it.
export interface Held {
  id: string
  was: Layout
}

// Shape is a cell and what is in it, in the map's units. A milestone that
// fills a desktop window has 1.5 or more pixels per unit, on a phone 0.55:
// row, the lowest line of a merged issue, is 24 px in both. A milestone is only
// as high as what is in it needs, from sheet.least to sheet.h.
interface Shape {
  cell: { w: number; h: number }
  sheet: { w: number; h: number; least: number }
  // beside is where runs and merge requests stand: from the sheet's upper left
  // corner, in a tall one from its lower left.
  beside: Box
  head: number
  track: number
  pad: number
  gap: number
  // Heights: of a merged issue's line, of a ticket, of an issue in work.
  row: [least: number, most: number]
  ticket: [least: number, most: number]
  work: [least: number, most: number]
  // chip and stub are the narrowest line and ticket: a number still fits.
  chip: number
  stub: number
  quiet: number
}

// sheetWidth is how wide a milestone of full size is.
export const sheetWidth = 620

const top = 112
const above = top + 32
const shapes: { wide: Shape; tall: Shape } = {
  wide: {
    cell: { w: 1000, h: above + 465 },
    sheet: { w: sheetWidth, h: 465, least: 260 },
    beside: { x: 665, y: 0, w: 335, h: 465 },
    head: 76, track: 56, pad: 14, gap: 12, row: [16.5, 20], ticket: [18, 58], work: [84, 126], chip: 56, stub: 50, quiet: 4,
  },
  tall: {
    cell: { w: sheetWidth, h: above + 780 + 240 },
    sheet: { w: sheetWidth, h: 780, least: 480 },
    beside: { x: 0, y: 40, w: sheetWidth, h: 200 },
    head: 118, track: 88, pad: 16, gap: 14, row: [45, 50], ticket: [46, 122], work: [150, 220], chip: 110, stub: 100, quiet: 3,
  },
}
const headOf = (s: Shape) => s.head / s.sheet.w
const cellGap = 60
const chipGap = 8
const pill = { y: 18, w: 214, h: 46 }
const quietKey = 'quiet'

// clearance is the space between a line and the cards it passes, in a
// milestone of full size.
export const clearance = 6

// round: agents and pipelines are circles.
export const isRound = (c: Pick<MapCard, 'kind'>) => c.kind === 'agent' || c.kind === 'pipeline'
export const holdsCards = (c: Pick<MapCard, 'kind'>) => c.kind === 'milestone' || c.kind === 'queue'

const forms: Partial<Record<MapCard['kind'], Form>> = { project: 'pill', milestone: 'sheet', queue: 'sheet', plan: 'plan', issue: 'ticket', release: 'release', mergeRequest: 'merge', agent: 'agent', pipeline: 'pipeline' }

// slotsIn gives every id of ids a place in the row named key. close: the gaps
// close once they take half of the row, or it would thin out.
function slotsIn(memory: Memory, key: string, ids: string[], close = false): Map<string, number> {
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
  if (close && out.size * 2 <= extent(out)) [...out].sort((a, b) => a[1] - b[1]).forEach(([id], i) => out.set(id, i))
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

const shapeFor = (aspect: number) => (aspect < 1 ? shapes.tall : shapes.wide)
const across = (n: number, size: number) => n * size + (n - 1) * cellGap
function sizeAt(n: number, columns: number, aspect: number): number {
  const { cell } = shapeFor(aspect)
  return Math.min(aspect / across(Math.min(n, columns), cell.w), 1 / across(Math.ceil(n / columns), cell.h))
}

// inWork: the issue has begun and is not merged. One that asks its owner waits
// like the others, unless its agent goes on.
function inWork(c: MapCard): boolean {
  if (c.state === 'done') return false
  if (c.state === 'running' || c.state === 'slow' || c.state === 'overdue') return true
  const stage = c.issueInfo?.stage
  return !c.needs?.length && (c.state === 'failed' || c.issueInfo?.state === 'active' || (!!stage && stage !== 'pending'))
}

// place lays the map out for a window of this aspect and notes the places in
// memory. opening: the page opens now, so another number of columns may be
// chosen if the kept one shows the map much smaller than it could be. held: a
// milestone that keeps its places. A card that is new in it has no place then,
// and gets one with the first layout that does not hold it.
export function place(cards: MapCard[], links: MapLink[], memory: Memory, aspect: number, opening = false, held: Held | null = null): Layout {
  const tall = aspect < 1
  const shape = shapeFor(aspect)
  const { cell, sheet } = shape
  const placed = new Map<string, Placed>()
  const issues = new Map<string, MapCard[]>()
  const used = new Set<string>()
  const slots = (key: string, ids: string[], close = false) => {
    used.add(key)
    return slotsIn(memory, key, ids, close)
  }
  const inside = new Map<string, MapCard[]>()
  for (const c of cards) if (c.parent) inside.set(c.parent, [...(inside.get(c.parent) ?? []), c])
  const children = (id: string) => inside.get(id) ?? []
  const put = (card: MapCard, box: Box, within: string | null = null, form = forms[card.kind] ?? 'ticket') => {
    placed.set(card.id, { card, box, form, depth: within ? (placed.get(within)?.depth ?? 0) + 1 : 0, inside: within })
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
  // The quiet ones take little, so they do not count.
  const n = Math.max(1, cells.length ? extent(new Map([...where].filter(([key]) => key !== quietKey))) : 0)
  const wanted = columnsFor(n, aspect)
  if (!memory.columns || (opening && sizeAt(n, memory.columns, aspect) < 0.75 * sizeAt(n, wanted, aspect))) memory.columns = wanted
  const origin = (key: string) => {
    const i = where.get(key) ?? 0
    return { x: (i % memory.columns) * (cell.w + cellGap), y: Math.floor(i / memory.columns) * (cell.h + cellGap) }
  }

  for (const c of cells) {
    const o = origin(c.key)
    if (c.project) {
      put(c.project, { ...pill, x: o.x, y: o.y + pill.y })
      const at = slots(`side ${c.project.id}`, c.side.map((s) => s.id))
      const from = pill.w + 44
      const grid = gridFor(extent(at), cell.w - from, top, sheet.h / sheet.w, 20)
      for (const s of c.side) fill(s, shaped(s, grid(at.get(s.id)!, o.x + from, o.y)))
    }
    big(c.big, { x: o.x, y: o.y + above, ...sheet })
  }
  if (quiet.length) {
    const o = origin(quietKey)
    const at = slots(quietKey, quiet.map((c) => c.id))
    const [gap, rows] = [20, Math.ceil(extent(at) / shape.quiet)]
    const k = Math.min(1, (cell.h + gap) / (rows * (46 + gap)))
    const w = Math.min(196, (cell.w - (shape.quiet - 1) * gap) / shape.quiet) * k
    for (const c of quiet) {
      const i = at.get(c.id)!
      put(c, shaped(c, { x: o.x + (i % shape.quiet) * (w + gap), y: o.y + Math.floor(i / shape.quiet) * (46 + gap) * k, w, h: 46 * k }))
    }
  }

  // fill puts a card and, in a milestone, its issues and releases.
  // It gives the milestone's height, up to that of box.
  function fill(m: MapCard, box: Box): number {
    const inner = holdsCards(m) ? children(m.id).filter((c) => !beside(c)) : []
    if (!inner.length) {
      put(m, box)
      return box.h
    }
    issues.set(m.id, inner.filter((c) => c.kind === 'issue'))
    const rows = ['work', 'wait', 'done', 'track'].map((r) => `${r} ${m.id}`)
    const was = held?.id === m.id && held.was.tall === tall ? held.was.placed.get(m.id) : undefined
    if (was) {
      const k = box.w / was.box.w
      put(m, { ...box, h: was.box.h * k })
      for (const c of inner) {
        const p = held!.was.placed.get(c.id)
        if (p?.inside === m.id) put(c, { x: box.x + (p.box.x - was.box.x) * k, y: box.y + (p.box.y - was.box.y) * k, w: p.box.w * k, h: p.box.h * k }, m.id, p.form)
      }
      for (const r of rows) if (memory.slots[r]) used.add(r)
      return was.box.h * k
    }
    const k = box.w / sheet.w
    const room = seats(inner, (row, list) => slots(`${row} ${m.id}`, list.map((c) => c.id), row !== 'track'), memory.slots[rows[0]!] ?? {}, shape, tall)
    put(m, { ...box, h: room.h * k })
    for (const [c, s] of room.at) put(c, { x: box.x + s.box.x * k, y: box.y + s.box.y * k, w: s.box.w * k, h: s.box.h * k }, m.id, s.form)
    return room.h * k
  }

  // big puts a milestone, and beside it what runs on it and its merge
  // requests, a row per issue.
  function big(m: MapCard, box: Box) {
    const high = fill(m, box)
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
    const area = shape.beside
    const [w, h, gap] = [334, 116, 26]
    const n = Math.max(1, extent(ys))
    let [columns, k] = [1, 0]
    for (let c = 1; c <= n; c++) {
      const s = Math.min(1, (area.w + gap) / (c * (w + gap)), (area.h + gap) / (Math.ceil(n / c) * (h + gap)))
      if (s > k + 0.001) [columns, k] = [c, s]
    }
    for (const [key, row] of rows) {
      const i = ys.get(key)!
      const x = box.x + area.x + (i % columns) * (w + gap) * k
      const y = box.y + (tall ? high : 0) + area.y + (Math.floor(i / columns) * (h + gap) + h / 2) * k
      for (const c of row) {
        if (c.kind === 'agent') put(c, { x, y: y - 58 * k, w: 116 * k, h: 116 * k })
        else put(c, { x: x + 142 * k, y: y - 31 * k, w: 116 * k, h: 62 * k })
      }
      for (const p of pipelines) {
        const target = to.get(p.id) ?? p.id
        if (target === key || row.some((c) => c.id === target)) put(p, { x: x + 282 * k, y: y - 26 * k, w: 52 * k, h: 52 * k })
      }
    }
  }

  // Rows of what is gone are forgotten, or the memory would only grow.
  for (const key of Object.keys(memory.slots)) if (!used.has(key)) delete memory.slots[key]
  return { placed, issues, all: around([...placed.values()].map((p) => p.box), cell), head: headOf(shape), tall }
}

// seats are the places in a milestone of full size, from its corner. slots
// gives the cards of a row their numbers; large is who had the large places.
function seats(inner: MapCard[], slots: (row: string, list: MapCard[]) => Map<string, number>, large: Record<string, number>, s: Shape, tall: boolean): { h: number; at: Map<MapCard, { box: Box; form: Form }> } {
  const out = new Map<MapCard, { box: Box; form: Form }>()
  const number = (a: MapCard, b: MapCard) => (a.iid ?? 0) - (b.iid ?? 0)
  const issues = inner.filter((c) => c.kind !== 'release').sort(number)
  const releases = inner.filter((c) => c.kind === 'release').sort(number)
  const merged = issues.filter((c) => c.state === 'done').sort((a, b) => (a.issueInfo?.mergedAt ?? '').localeCompare(b.issueInfo?.mergedAt ?? ''))
  let work = issues.filter(inWork)
  let waiting = issues.filter((c) => c.state !== 'done' && !work.includes(c))
  if (!work.length && waiting.length) {
    // Nothing is in work: the next one takes the large place.
    const next = waiting.find((c) => c.id in large) ?? waiting.find((c) => c.needs?.length) ?? waiting.find((c) => !c.issueInfo?.waitsFor?.length) ?? waiting[0]!
    work = [next]
    waiting = waiting.filter((c) => c !== next)
  }

  const [x, y, w] = [s.pad, s.head, s.sheet.w - 2 * s.pad]
  const columns = work.length + merged.length > 0 && waiting.length > 0
  const left = columns ? (w - s.gap) * 0.6 : w
  const lane = { x: x + left + s.gap, w: w - left - s.gap }

  const [ats, atw, atd, att] = [slots('wait', waiting), slots('work', work), slots('done', merged), slots('track', releases)]
  const [works, lines] = [extent(atw), extent(atd)]
  // full is what everything takes at its largest, one below the other.
  const full = (n: number, [, most]: [number, number], gap: number) => n * (most + gap)
  // More merged ones than fit below each other with their titles are set in as
  // many columns as there is room for, with the number alone.
  const chips = lines > 8 ? Math.floor(((tall ? w : left) + chipGap) / (s.chip + chipGap)) : 1
  const [fullWork, fullWait, fullDone] = [full(works, s.work, s.gap), full(extent(ats), s.ticket, 10), full(Math.ceil(lines / chips), s.row, 0)]
  const foot = releases.length ? s.track : s.pad
  const sheet = Math.min(s.sheet.h, Math.max(s.sheet.least, y + foot + (tall ? Math.max(fullWork, fullWait) + fullDone : Math.max(fullWork + fullDone, fullWait))))
  const h = sheet - y - foot
  // In a tall milestone the merged ones take the whole width, below both. The
  // issues in work give way to them, so that each can still be hit.
  const packed = Math.ceil(lines / Math.floor(((tall ? w : left) + chipGap) / (s.chip + chipGap))) * s.row[0]
  const forWork = works ? Math.min(works * (s.work[0] + s.gap), h * 0.6, Math.max(h * 0.25, h - packed)) : tall && waiting.length ? s.work[0] : 0
  const done = grid(lines, tall ? w : left, h - forWork, s.row, s.chip, 0, chipGap, chips)
  const upper = h - (lines ? done.h + s.gap : 0)
  const run = grid(works, left, upper, s.work, left, s.gap, s.gap)
  const wait = grid(extent(ats), columns ? lane.w : w, tall ? upper : h, s.ticket, s.stub, 10, 10)
  const track = Math.max(3, extent(att))
  // The tab order: what is in work, what waits, what is merged, the releases.
  for (const c of work) out.set(c, { box: run.at(atw.get(c.id)!, x, y), form: 'work' })
  for (const c of waiting) out.set(c, { box: wait.at(ats.get(c.id)!, columns ? lane.x : x, y), form: 'ticket' })
  const below = works || (tall && waiting.length) ? y + (tall ? Math.max(run.h, wait.h) : run.h) + s.gap : y
  for (const c of merged) out.set(c, { box: done.at(atd.get(c.id)!, x, below), form: 'line' })
  for (const c of releases) {
    const i = att.get(c.id)!
    out.set(c, { box: { x: x + (i * w) / track, y: sheet - s.track + 10, w: w / track, h: s.track - 14 }, form: 'release' })
  }
  return { h: sheet, at: out }
}

// grid is n equal places in columns, filled from top to bottom, in as few
// columns as let each be as high as the least height; none is higher than the
// most. least is the narrowest column, first how many there are at least.
function grid(n: number, w: number, h: number, [low, high]: [number, number], least: number, gapY: number, gapX: number, first = 1): { h: number; at: (i: number, x: number, y: number) => Box } {
  const most = Math.max(1, Math.floor((w + gapX) / (least + gapX)))
  let columns = Math.min(most, first)
  const height = (c: number) => (h + gapY) / Math.ceil(n / c) - gapY
  while (columns < most && height(columns) < low) columns++
  const rows = Math.ceil(n / columns)
  const [cw, ch] = [(w - (columns - 1) * gapX) / columns, Math.max(1, Math.min(high, height(columns)))]
  return {
    h: rows ? rows * (ch + gapY) - gapY : 0,
    at: (i, x, y) => ({ x: x + Math.floor(i / rows) * (cw + gapX), y: y + (i % rows) * (ch + gapY), w: cw, h: ch }),
  }
}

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

function around(boxes: Box[], cell: { w: number; h: number }): Box {
  if (!boxes.length) return { x: 0, y: 0, w: cell.w, h: cell.h }
  const x = Math.min(...boxes.map((b) => b.x))
  const y = Math.min(...boxes.map((b) => b.y))
  return { x, y, w: Math.max(...boxes.map((b) => b.x + b.w)) - x, h: Math.max(...boxes.map((b) => b.y + b.h)) - y }
}
