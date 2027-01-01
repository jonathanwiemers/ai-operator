// Where the live map puts its cards (docs/specs/desk-live-map.spec.md,
// "Decisions", "The look" and "The combined look"). The map is a grid of cells. A cell has one big
// card, a running milestone, with what runs on it beside it, and above it its
// project with what comes next. What is quiet stands below them. A card keeps
// its place: each row of places remembers who has which one, a new card takes
// the first free place, and one that goes leaves a gap.
//
// In a milestone the merged issues are lines on top, folded into one when there
// are many. Below them stands a large card for each issue at work, then a low tile
// for each that waits, in the order they are built (order.ts); with many of those
// only the next ones are tiles, and the others lines below them. A release stands
// at the issue it comes after.
//
// A plan has its drafts in it, beside each other in the order they will be created.
// It takes no more room for them, so what stands beside it stays where it is. Their
// requirements are lines on the draft and have no place of their own.
import type { MapCard, MapLink } from '../generated/views'
import { leastOf, target, type Box } from './camera.ts'
import { isLarge } from './atWork.ts'
import type { AnyCard, Note } from './past.ts'
import { cells as cellsOf, orderOf, rowsOf, wide, type Cells, type Order } from './order.ts'

// Memory is who has which place, by row of places, the grid's columns, and how
// many of the quiet ones stand in a row. It is kept in this browser.
export interface Memory {
  v: 4
  columns: number
  row: number
  slots: Record<string, Record<string, number>>
}

export const emptyMemory = (): Memory => ({ v: 4, columns: 0, row: 0, slots: {} })

// memoryFrom reads a kept memory. One of another version, or none at all, is
// an empty one: the map is laid out anew.
export function memoryFrom(kept: string | null): Memory {
  try {
    const m = JSON.parse(kept ?? '') as Partial<Memory> | null
    const rows = m?.slots && typeof m.slots === 'object' ? Object.values(m.slots) : null
    if (m?.v === 4 && isPlace(m.columns) && isPlace(m.row) && rows?.every((r) => r && typeof r === 'object' && Object.values(r).every(isPlace))) return m as Memory
  } catch {
    // Not JSON.
  }
  return emptyMemory()
}
const isPlace = (v: unknown) => Number.isInteger(v) && (v as number) >= 0 && (v as number) < 5000

// Form is how a card is drawn. An issue's form is that of its place, so it
// stays while the place does (see Held). work is the large card of one at work.
// A project stands above its milestone,
// lead, or among the quiet ones. A release is a tag at its issue, drawn as a
// mark while that is too small to read, or a station of a track. month and past are lines
// of the shelf on the map of a project (past.ts).
export type Form = 'project' | 'lead' | 'sheet' | 'plan' | 'draft' | 'work' | 'tile' | 'line' | 'tag' | 'mark' | 'track' | 'merge' | 'agent' | 'pipeline' | 'month' | 'past'

// Placed is a card with its place; depth counts the cards it lies in.
export interface Placed {
  card: AnyCard
  box: Box
  form: Form
  depth: number
  // inside is the card this one lies in, null on the map itself.
  inside: string | null
  // reads is the place that has to be large enough to read for this card to
  // show: the lowest one of those that come and go together, or for a release
  // that of its issue.
  reads?: Box
}

export interface Layout {
  placed: Map<string, Placed>
  // issues are those of each milestone, also one without a place (see Held).
  issues: Map<string, MapCard[]>
  // all is what the whole map takes.
  all: Box
  // stands is how the issues of each milestone stand in it.
  stands: Map<string, Stand>
  // arrows lead from an issue to one that comes right after it.
  arrows: [from: string, to: string][]
  // requirements are those of each draft, in the order of its text.
  requirements: Map<string, MapCard[]>
  // head is the height a milestone's own text gets, as a part of its width.
  head: number
  // tall: laid out for a window that is higher than wide.
  tall: boolean
  // band is the width it is laid out for, see bandOf.
  band: Band
  // notes are the lines of the shelf that are no cards, on the map of a project alone. That
  // map then takes the width of the window and starts at its top (past.ts).
  notes?: Note[]
}

// Area is a part of a milestone: from its corner, as shares of its width and
// height.
export type Area = Box

interface Stand {
  // head is the height of a plan's own text, as a part of its width (see Layout.head).
  head?: number
  // merged are the issues that are done, row what they need to read them, see
  // Placed.reads, and area where they stand.
  merged: MapCard[]
  row?: Box
  area: Area
  // fold is the one line that stands for them when there are many; open: they
  // stand below it, each with its own.
  fold?: { box: Box; open: boolean }
  // large are the issues at work, and work the place of the smallest large card.
  large: MapCard[]
  work?: Box
  // tag is the lowest place of a release, and how many letters the longest
  // name of one has.
  tag?: Box & { letters: number }
}

export const emptyLayout = (): Layout => ({ placed: new Map(), issues: new Map(), stands: new Map(), arrows: [], requirements: new Map(), all: { x: 0, y: 0, w: shapes.wide.w, h: aboveOf(shapes.wide) + shapes.wide.sheet.h }, head: headOf(shapes.wide), tall: false, band: 0 })

// leastsOf has every milestone with issues or releases in it, also one whose merged
// issues are all folded, so that no card stands in it. Its value is the height of the
// lowest card in it, or of the line of the folded ones: it decides how close one has to
// be to hit them (fitSheet). The releases may be lower. line is a line of the map's text
// in pixels.
export function leastsOf({ placed, stands }: Layout, line: number): Map<string, number> {
  const out = new Map([...stands].map(([id, s]) => [id, s.fold?.box.h ?? Infinity]))
  for (const { inside, form, box } of placed.values()) if (inside && form !== 'tag' && form !== 'track') out.set(inside, Math.min(out.get(inside) ?? Infinity, leastOf(box, form === 'work', line)))
  return out
}

// Held is the milestone whose places stay as they were in a layout, since the
// card in view lies in it.
export interface Held {
  id: string
  was: Layout
}

// Shape is a cell and what is in it, in the map's units. A milestone that
// takes the width of a window has 1 or more pixels per unit (see lowest), on a
// phone 0.46 to 0.6: line, the height of an issue in a list, is 24 px in both.
// A milestone is only as high as what is in it needs. In a wide one the tiles
// are lower when it would get higher than sheet.h. bare is the height of one
// without issues.
type Size = { w: number; h: number }
interface Shape {
  // top is the height of a project and what stands beside it, above its
  // milestone, and cellGap what is between two cells.
  top: number
  cellGap: number
  // w is the width of a cell with something beside its milestone.
  w: number
  sheet: { w: number; h: number; bare: number }
  // beside is where runs and merge requests stand: from the sheet's upper left
  // corner, in a tall one from its lower left.
  beside: Box
  head: number
  track: number
  pad: number
  // side is what stays free on the right for the line of an agent below it.
  side: number
  // gap is between two tiles, across and down: wide enough for an arrow.
  gap: [x: number, y: number]
  // Heights: of a large card in each band, of a line, of a tile at its lowest and
  // its highest. In a tall one a tile alone in its row is low.
  work: [number, number, number]
  line: number
  tile: [least: number, most: number]
  low: number
  // tag is the height of a release, and tagGap what is between it and its issue.
  tag: number
  tagGap: number
  // tagNext is between two releases after the same issue.
  tagNext: number
  // project is one above its milestone, rest one of the quiet ones, which stand
  // close together: high enough for a name on two lines and its state with the
  // whole map in the window. In a tall one see quietIn.
  project: Size
  rest: Size & { gap: number }
  // run is a row of what runs beside a milestone, with the gap to the next one,
  // and at is where in it an agent, its merge request, of the size merge, and the
  // pipeline stand.
  run: Size & { gap: number; merge: [w: number, h: number]; at: Record<'agent' | 'merge' | 'pipeline', [x: number, y: number]> }
}

// sheetWidth is how wide a milestone of full size is.
export const sheetWidth = 620

// aboveOf is where a milestone starts in its cell.
const aboveOf = (s: Shape) => s.top + 32
const shapes: { wide: Shape; tall: Shape } = {
  wide: {
    top: 72, cellGap: 60,
    w: 900,
    sheet: { w: sheetWidth, h: 560, bare: 200 },
    beside: { x: 666, y: 0, w: 234, h: 465 },
    head: 76, track: 56, pad: 14, side: 14, gap: [28, 30], work: [210, 210, 190], line: 26, tile: [50, 74], low: 74, tag: 42, tagGap: 18, tagNext: 18,
    project: { w: 128, h: 64 },
    rest: { w: 112, h: 82, gap: 12 },
    // The merge request stands below its agent.
    run: { w: 234, h: 232, gap: 26, merge: [156, 62], at: { agent: [20, 0], merge: [0, 166], pipeline: [182, 171] } },
  },
  tall: {
    top: 84, cellGap: 44,
    w: sheetWidth,
    sheet: { w: sheetWidth, h: 880, bare: 250 },
    beside: { x: 0, y: 40, w: sheetWidth, h: 152 },
    // Room for two lines of the title.
    head: 160, track: 104, pad: 14, side: 48, gap: [26, 30], work: [360, 240, 190], line: 52.5, tile: [52.5, 104], low: 60, tag: 62, tagGap: 36, tagNext: 24,
    project: { w: 240, h: 84 },
    rest: { w: 200, h: 48, gap: 10 },
    run: { w: 376, h: 116, gap: 26, merge: [156, 80], at: { agent: [0, 0], merge: [142, 18], pipeline: [324, 32] } },
  },
}
const headOf = (s: Shape) => s.head / s.sheet.w
// sideWidth is how wide a card beside the project is.
const sideWidth = 224
const quietKey = 'quiet'

// clearance is the space between a line and the cards it passes, in a
// milestone of full size: half a gap between two tiles.
export const clearance = 14

// round: agents and pipelines are circles.
export const isRound = (c: Pick<AnyCard, 'kind'>) => c.kind === 'agent' || c.kind === 'pipeline'
export const holdsCards = (c: Pick<AnyCard, 'kind'>) => c.kind === 'milestone' || c.kind === 'queue'

// A plan: the height of its own text and the space around its drafts, as parts of
// its height. One that is much wider than high (planFlat) has no room for drafts. In a
// window that is higher than wide a plan is low, and its text needs more of it: else, on
// a phone, the drafts would cover the lower edge of its buttons.
const planHead = { wide: 0.22, tall: 0.3 }
const planPad = 0.05
const planFlat = 0.25
const placeOf = (c: MapCard) => (c.draftInfo ?? c.requirementInfo)?.position ?? 0
const byOrder = (a: MapCard, b: MapCard) => placeOf(a) - placeOf(b)

// draftBoxes are the places of n drafts in the plan at b: columns beside each other,
// two at least, so that a second draft does not move the first. head is the height of
// the plan's own text.
function draftBoxes(b: Box, n: number, head: number): Box[] {
  const pad = b.h * planPad
  const columns = Math.max(2, n)
  const w = (b.w - pad * (columns + 1)) / columns
  return Array.from({ length: n }, (_, i) => ({ x: b.x + pad + i * (w + pad), y: b.y + head, w, h: b.h - head - pad }))
}

const forms: Partial<Record<MapCard['kind'], Form>> = { project: 'project', milestone: 'sheet', queue: 'sheet', plan: 'plan', draft: 'draft', issue: 'tile', release: 'tag', mergeRequest: 'merge', agent: 'agent', pipeline: 'pipeline' }

// slotsIn gives every id of ids a place in the row named key. The gaps close
// once no more than this part of the row, close, is taken: else it would thin
// out.
function slotsIn(memory: Memory, key: string, ids: string[], close = 0): Map<string, number> {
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
  if (out.size <= extent(out) * close) [...out].sort((a, b) => a[1] - b[1]).forEach(([id], i) => out.set(id, i))
  memory.slots[key] = Object.fromEntries(out)
  return out
}

const extent = (m: Map<string, number>) => Math.max(0, ...[...m.values()].map((i) => i + 1))

const shapeFor = (aspect: number) => (aspect < 1 ? shapes.tall : shapes.wide)

// lowest is the height of the lowest line and tile in a milestone, in a window
// of this free width: a milestone gets no wider than that, so they are higher in
// a narrow one, such as on a phone held sideways, or beside the menu with large
// text. A phone held upright needs no more than the shape has.
export function lowest(width: number, tall: boolean): number {
  const { line: least } = tall ? shapes.tall : shapes.wide
  if (tall && least * width >= target * sheetWidth) return least
  return Math.max(least, Math.ceil(((target + 0.5) * sheetWidth) / Math.max(1, width)))
}

// spread sets cells in columns. A column is as wide as its widest cell, a row
// as high as its highest one.
function spread(cells: (Size | undefined)[], columns: number, cellGap: number): Size & { at: (i: number) => { x: number; y: number } } {
  const widths = Array.from({ length: Math.min(columns, cells.length) }, (_, c) => Math.max(...cells.filter((_, i) => i % columns === c).map((s) => s?.w ?? 0)))
  const heights = Array.from({ length: Math.ceil(cells.length / columns) }, (_, r) => Math.max(...cells.slice(r * columns, (r + 1) * columns).map((s) => s?.h ?? 0)))
  const before = (list: number[], n: number) => list.slice(0, n).reduce((sum, v) => sum + v + cellGap, 0)
  return {
    w: Math.max(0, before(widths, widths.length) - cellGap),
    h: Math.max(0, before(heights, heights.length) - cellGap),
    at: (i) => ({ x: before(widths, i % columns), y: before(heights, Math.floor(i / columns)) }),
  }
}

// In a tall window the quiet ones stand three in a row over its whole width, so
// that a name of 12 letters is whole with the whole map in the window. So they
// have their size in pixels of that: a row takes quietRow.
const quietColumns = 3
const quietRow = 31
const quietShare = (n: number, height: number) => Math.min(0.6, (Math.ceil(n / quietColumns) * quietRow) / height)

// quietIn is the size of the quiet ones below cells of this size, in a window
// of this width and height.
function quietIn(all: Size, n: number, width: number, height: number): Shape['rest'] {
  const s = Math.min(width / all.w, all.h ? (height * (1 - quietShare(n, height))) / (all.h + shapes.tall.cellGap) : 1)
  const gap = 5 / s
  return { w: (width / s - (quietColumns - 1) * gap) / quietColumns, h: quietRow / s - gap, gap }
}

// gridOf is how many columns of cells, and how many of the quiet ones in a row
// below them, show the map largest in a window of this aspect (width by
// height). In a wide window more columns win when it is close, since the map
// then fills it.
export function gridOf(cells: (Size | undefined)[], quiet: number, aspect: number, only = 0, height = 700): { columns: number; row: number } {
  const { rest, cellGap } = shapeFor(aspect)
  const all: { columns: number; row: number; size: number }[] = []
  const add = (columns: number, row: number, w: number, h: number) => {
    const rows = quiet ? Math.ceil(quiet / row) * (rest.h + rest.gap) - rest.gap + (h && cellGap) : 0
    return { columns, row, size: Math.min(aspect / w, 1 / (h + rows)) }
  }
  const across = rest.w + rest.gap
  for (let columns = only || 1; columns <= (only || Math.max(1, cells.length)); columns++) {
    const { w, h } = spread(cells, columns, cellGap)
    if (aspect < 1) {
      all.push({ columns, row: quietColumns, size: Math.min(aspect / w, (1 - quietShare(quiet, height)) / (h + (quiet && cellGap))) })
      continue
    }
    // A row of quiet ones is wider than the cells only where that shows more.
    let best = add(columns, Math.max(1, Math.floor((w + rest.gap) / across)), w, h)
    for (let row = best.row + 1; row <= quiet; row++) {
      const wider = add(columns, row, row * across - rest.gap, h)
      if (wider.size > best.size * 1.01) best = wider
    }
    all.push(best)
  }
  const most = Math.max(...all.map((a) => a.size))
  const good = all.filter((a) => a.size >= most * (aspect < 1 || !cells.length ? 0.999 : 0.92))
  return aspect < 1 || !cells.length ? good[0]! : good.at(-1)!
}

const byNumber = (a: MapCard, b: MapCard) => (a.iid ?? 0) - (b.iid ?? 0)

// nameOf is what a release is called: its version, once it has one.
export const nameOf = (c: MapCard) => c.releaseInfo?.version || c.title

// Band is how wide the page of the map is: 0 for a phone, whose large cards are high,
// 2 when two of them stand side by side.
export type Band = 0 | 1 | 2
export const bandOf = (width: number): Band => (width >= 1100 ? 2 : width >= 600 ? 1 : 0)

// More is what else decides where the cards of a milestone stand: page is the free
// width of the page in pixels, also below the panel's column, so that opening it
// lays nothing out anew, and open are the milestones whose merged issues are
// unfolded.
export interface More {
  page?: number
  open?: ReadonlySet<string>
}

// place lays the map out for a window of this aspect and notes the places in
// memory. opening: the page opens now, so the columns are chosen anew and the
// gaps between the cells close. held: a
// milestone that keeps its places. A card that is new in it has no place then,
// and gets one with the first layout that does not hold it. width is the free
// width of the window in pixels, see lowest.
export function place(cards: MapCard[], links: MapLink[], memory: Memory, aspect: number, opening = false, held: Held | null = null, width = Infinity, { page = 0, open }: More = {}): Layout {
  const tall = aspect < 1
  const low = lowest(width, tall)
  const band = bandOf(page)
  const own = shapeFor(aspect)
  const shape: Shape = { ...own, line: low, low: Math.max(low, own.low), tile: [Math.max(low, own.tile[0]), Math.max(low, own.tile[1])] }
  const { sheet } = shape
  const placed = new Map<string, Placed>()
  const issues = new Map<string, MapCard[]>()
  const stands: Layout['stands'] = new Map()
  const arrows: Layout['arrows'] = []
  const requirements: Layout['requirements'] = new Map()
  const waits = links.filter((l) => l.kind === 'waitsFor' && l.from !== l.to)
  const used = new Set<string>()
  const slots = (key: string, ids: string[], close = 0) => {
    used.add(key)
    return slotsIn(memory, key, ids, close)
  }
  const inside = new Map<string, MapCard[]>()
  for (const c of cards) if (c.parent) inside.set(c.parent, [...(inside.get(c.parent) ?? []), c])
  const children = (id: string) => inside.get(id) ?? []
  const put = (card: MapCard, box: Box, within: string | null = null, form = forms[card.kind] ?? 'tile') => {
    placed.set(card.id, { card, box, form, depth: within ? (placed.get(within)?.depth ?? 0) + 1 : 0, inside: within })
  }
  // beside: a card that stands beside a milestone, not in it.
  const beside = (c: MapCard) => isRound(c) || c.kind === 'mergeRequest'
  const works = (c: MapCard) => children(c.id).some((k) => beside(k) || isLarge(k))
  const byPlace = (a: MapCard, b: MapCard) => (a.milestoneInfo?.position || 1e6) - (b.milestoneInfo?.position || 1e6) || (a.milestoneIID ?? 0) - (b.milestoneIID ?? 0)

  // Which cards are big, which stand small beside their project.
  const quiet: MapCard[] = []
  const cells: { key: string; project?: MapCard; big: MapCard; side: MapCard[] }[] = []
  for (const p of cards.filter((c) => c.kind === 'project')) {
    const own = children(p.id)
    const holders = own.filter(holdsCards).sort(byPlace)
    let big = holders.filter((c) => works(c) || (c.kind === 'milestone' && c.state !== 'waiting' && c.state !== 'idle'))
    if (!big.length) big = holders.slice(0, 1)
    // Without a milestone a plan is what goes on in a project. The one that had the
    // place keeps it.
    const plans = own.filter((c) => c.kind === 'plan')
    if (!big.length && plans.length) big = [plans.find((c) => memory.slots.cells?.[c.id] !== undefined) ?? plans[0]!]
    const side = own.filter((c) => !big.includes(c)).flatMap((c) => [c, ...(c.kind === 'plan' ? children(c.id).filter(isRound) : [])])
    if (!big.length) quiet.push(p, ...side)
    else big.forEach((b, i) => cells.push({ key: b.id, big: b, project: i ? undefined : p, side: i ? [] : side }))
  }

  // runsOf are the rows beside a milestone, one per issue: its agent and its
  // first merge request. A further merge request, a companion, gets a row of
  // its own.
  function runsOf(m: MapCard) {
    const own = children(m.id)
    // to is what a card beside the milestone belongs to, works on or tests.
    const to = new Map<string, string>()
    for (const l of links) if (l.kind === 'belongs' || l.kind === 'on') to.set(l.from, l.to)
    const rows = new Map<string, MapCard[]>()
    for (const c of [...own.filter((c) => c.kind === 'agent'), ...own.filter((c) => c.kind === 'mergeRequest')]) {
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
    // Side by side below a tall one they stand as their issues do, from left to
    // right, but while one looks at a card in it.
    if (tall && ys.size > 1 && held?.id !== m.id) {
      const left = (id: string) => seatsIn(m)?.at.get(own.find((c) => c.id === id)!)?.box
      const places = [...ys.values()].sort((a, b) => a - b)
      const sorted = [...ys].sort(([a, i], [b, j]) => (left(a)?.x ?? 1e6) - (left(b)?.x ?? 1e6) || (left(a)?.y ?? 0) - (left(b)?.y ?? 0) || i - j)
      sorted.forEach(([id], i) => ys.set(id, places[i]!))
      memory.slots[`beside ${m.id}`] = Object.fromEntries(ys)
    }
    return { rows, pipelines, to, ys }
  }

  // seated are the places in a milestone, null for one without issues. A held
  // one has those it had.
  const seated = new Map<string, Seats | null>()
  const seatsIn = (m: MapCard): Seats | null => {
    const had = seated.get(m.id)
    if (had !== undefined) return had
    const inner = holdsCards(m) ? children(m.id).filter((c) => !beside(c)) : []
    const rows = ['tiles', 'order', 'after', 'track'].map((r) => `${r} ${m.id}`)
    // Each time the page opens the cells follow the order of the plan.
    if (opening) for (const r of rows) delete memory.slots[r]
    // Another width, or a click that folds or unfolds, moves them all the same.
    const stood = held?.id === m.id && held.was.tall === tall && held.was.band === band ? held.was.stands.get(m.id) : undefined
    const was = stood && (!stood.fold || stood.fold.open === !!open?.has(m.id)) ? held!.was.placed.get(m.id) : undefined
    let out: Seats | null = null
    if (!inner.length) return (seated.set(m.id, null), null)
    const mine = inner.filter((c) => c.kind === 'issue')
    issues.set(m.id, mine)
    const known = new Set(mine.map((c) => c.id))
    const releases = inner.filter((c) => c.kind === 'release').sort(byNumber)
    // after is the issue a release comes after, if there is that one.
    const after = new Map(waits.filter((l) => known.has(l.to)).map((l) => [l.from, l.to]))
    const tags = new Map<string, MapCard[]>()
    for (const c of releases) if (after.has(c.id)) tags.set(after.get(c.id)!, [...(tags.get(after.get(c.id)!) ?? []), c])
    const order = orderOf([...mine.sort((a, b) => (a.issueInfo?.position ?? 1e6) - (b.issueInfo?.position ?? 1e6) || byNumber(a, b)), ...releases.filter((c) => !after.has(c.id))], waits)
    if (was) {
      const k = was.box.w / sheet.w
      const now = new Map(inner.map((c) => [c.id, c]))
      const rel = (b: Box) => ({ x: (b.x - was.box.x) / k, y: (b.y - was.box.y) / k, w: b.w / k, h: b.h / k })
      const at = new Map<MapCard, Seat>()
      for (const [id, p] of held!.was.placed) {
        const c = p.inside === m.id ? now.get(id) : undefined
        if (c) at.set(c, { box: rel(p.box), form: p.form, reads: p.reads && rel(p.reads) })
      }
      for (const r of rows) if (memory.slots[r]) used.add(r)
      const { merged, row, fold, work } = stood!
      out = {
        h: was.box.h / k,
        at,
        stand: { ...stood!, merged: merged.flatMap((c) => now.get(c.id) ?? []), large: mine.filter(isLarge), row: row && rel(row), work: work && rel(work), fold: fold && { ...fold, box: rel(fold.box) } },
      }
    } else {
      const tiles = (ids: string[], branches: boolean) => {
        used.add(rows[0]!).add(rows[1]!)
        // The cells stay while those that have one keep their order, and what is
        // new comes after them. Else all are chosen anew.
        const [was, now] = [memory.slots[rows[1]!] ?? {}, ids.filter((id) => memory.slots[rows[0]!]?.[id] !== undefined)]
        const sorted = now.every((id, i) => !i || was[now[i - 1]!]! < was[id]!) && now.every((id, i) => id === ids[i])
        const had = (sorted && memory.slots[rows[0]!]) || {}
        memory.slots[rows[1]!] = Object.fromEntries(ids.map((id, i) => [id, i]))
        const across = (at: Iterable<number>) => Math.max(2, ...[...at].map((v) => (v % wide) + 1))
        const kept = ids.flatMap((id) => had[id] ?? [])
        const most = Math.min(wide, ids.length)
        // Those with a place keep the columns they fill, so none gets another
        // width; only few, or none, take as many as there is room for.
        const columns = tall ? 2 : Math.max(across(kept), kept.length > 3 ? 0 : most)
        const all = cellsOf(ids, order, columns, tall, had, branches)
        memory.slots[rows[0]!] = Object.fromEntries(all)
        // A column that nothing stands in gives its room to the others.
        return { cells: all, columns: tall ? 2 : across(all.values()) }
      }
      out = seats(releases, order, tags, tiles, (row, list) => slots(`${row} ${m.id}`, list.map((c) => c.id), row === 'track' ? 0 : 0.5), shape, { tall, band, open: !!open?.has(m.id) })
    }
    seated.set(m.id, out)
    const standing = (form: Form) => new Set([...out!.at].filter(([, s]) => s.form === form).map(([c]) => c.id))
    const [tiled, large] = [standing('tile'), standing('work')]
    const isOpen = new Set(mine.filter((c) => c.state !== 'done').map((c) => c.id))
    for (const id of tiled) {
      for (const b of order.before.get(id) ?? []) if (tiled.has(b)) arrows.push([b, id])
      // A large card leads to those that wait for it alone. The others say in words
      // what they wait for.
      const blockers = [...new Set(waits.filter((l) => l.from === id && isOpen.has(l.to)).map((l) => l.to))]
      if (blockers.length === 1 && large.has(blockers[0]!)) arrows.push([blockers[0]!, id])
    }
    // The next release after the same issue comes from the one before it. On the
    // track the two may touch, and the track itself leads from one to the next;
    // where others stand between them the arrow is one more of the issue's.
    const { at } = out
    for (const [id, list] of tags) {
      if (!tiled.has(id) && !large.has(id)) continue
      let last: MapCard | undefined
      for (const c of list.filter((r) => at.has(r))) {
        const [seat, was] = [at.get(c)!, last && at.get(last)!]
        const track = seat.form === 'track'
        if (!track || !was || Math.abs(seat.box.x - was.box.x) > seat.box.w * 1.5) arrows.push([(!track && last?.id) || id, c.id])
        last = c
      }
    }
    return out
  }

  // roomy are the cells with something beside the milestone. They stay so while
  // the page is open: runs come and go, and the others would move each time. What a large
  // card took in stands in it and needs no room.
  const had = opening ? {} : (memory.slots.roomy ?? {})
  const roomy = slots('roomy', cells.filter((c) => c.key in had || children(c.big.id).some(beside)).map((c) => c.key))
  const where = slots('cells', cells.map((c) => c.key), opening ? 1 : 0)
  const at = slots(quietKey, quiet.map((c) => c.id), opening ? 1 : 0.5)
  const runs = new Map(cells.map((c) => [c.big.id, runsOf(c.big)]))
  const sizes: (Size | undefined)[] = Array.from({ length: extent(where) })
  for (const c of cells) {
    const room = seatsIn(c.big)
    const aside = tall ? 0 : Math.min(shape.beside.h, extent(runs.get(c.big.id)!.ys) * (shape.run.h + shape.run.gap) - shape.run.gap)
    // In steps, so that not every new line moves what is below.
    const high = Math.max(aside, room ? Math.ceil(room.h / 60) * 60 : sheet.bare)
    sizes[where.get(c.key)!] = {
      w: roomy.has(c.key) || c.side.length > 1 ? shape.w : sheet.w,
      h: aboveOf(shape) + high + (tall && roomy.has(c.key) ? shape.beside.y + shape.beside.h : 0),
    }
  }
  if (!memory.columns || !memory.row || opening) {
    const grid = gridOf(sizes, extent(at), aspect, opening ? 0 : memory.columns, width / aspect)
    ;[memory.columns, memory.row] = [grid.columns, grid.row]
  }
  const all = spread(sizes, memory.columns, shape.cellGap)

  for (const c of cells) {
    const i = where.get(c.key)!
    const o = all.at(i)
    if (c.project) {
      // On a phone a name needs more room, if nothing stands beside it.
      const project = { ...shape.project, w: tall && c.side.every(isRound) ? 370 : shape.project.w }
      put(c.project, { x: o.x, y: o.y + shape.top - project.h, ...project }, null, 'lead')
      const at = slots(`side ${c.project.id}`, c.side.map((s) => s.id))
      const from = project.w + 44
      const grid = gridFor(extent(at), sizes[i]!.w - from, shape.top, shape.top / sideWidth, 20)
      for (const s of c.side) {
        const r = grid(at.get(s.id)!, o.x + from, o.y)
        const room = seatsIn(s)
        fill(s, room ? { ...r, w: Math.min(r.w, (r.h * sheet.w) / room.h) } : shaped(s, r))
      }
    }
    big(c.big, { x: o.x, y: o.y + aboveOf(shape), w: sheet.w, h: sheet.bare })
  }
  const y = cells.length ? all.h + shape.cellGap : 0
  const across = tall ? quietColumns : memory.row
  const { w, h, gap } = tall && width < Infinity ? quietIn(all, extent(at), width, width / aspect) : shape.rest
  for (const c of quiet) {
    const i = at.get(c.id)!
    fill(c, shaped(c, { x: (i % across) * (w + gap), y: y + Math.floor(i / across) * (h + gap), w, h }))
  }

  // fill puts a card and, in a milestone, its issues and releases. It gives the
  // milestone's height; one without issues has that of box.
  function fill(m: MapCard, box: Box): number {
    const room = seatsIn(m)
    if (!room) {
      put(m, box)
      drafts(m, box)
      return box.h
    }
    const k = box.w / sheet.w
    put(m, { ...box, h: room.h * k })
    const on = (b: Box) => ({ x: box.x + b.x * k, y: box.y + b.y * k, w: b.w * k, h: b.h * k })
    for (const [c, s] of room.at) {
      put(c, on(s.box), m.id, s.form)
      if (s.reads) placed.get(c.id)!.reads = on(s.reads)
    }
    const tag = lowestOf([...room.at.values()].filter((s) => s.form === 'tag').map((s) => on(s.box)))
    const letters = Math.max(0, ...[...room.at.keys()].filter((c) => c.kind === 'release').map((c) => nameOf(c).length))
    const { row, work, fold } = room.stand
    stands.set(m.id, { ...room.stand, row: row && on(row), work: work && on(work), fold: fold && { ...fold, box: on(fold.box) }, tag: tag && { ...tag, letters } })
    return room.h * k
  }

  // drafts puts those of a plan in it.
  function drafts(plan: MapCard, box: Box) {
    const own = children(plan.id).filter((c) => c.kind === 'draft').sort(byOrder)
    for (const d of own) requirements.set(d.id, children(d.id).filter((c) => c.kind === 'requirement').sort(byOrder))
    if (!own.length || box.h < box.w * planFlat) return
    const head = box.h * (tall ? planHead.tall : planHead.wide)
    draftBoxes(box, own.length, head).forEach((b, i) => put(own[i]!, b, plan.id))
    stands.set(plan.id, { merged: [], large: [], area: { x: 0, y: 0, w: 1, h: 1 }, head: head / box.w })
  }

  // big puts a milestone, and beside it what runs on it and its merge
  // requests.
  function big(m: MapCard, box: Box) {
    const high = fill(m, box)
    const { rows, ys, pipelines, to } = runs.get(m.id)!
    const area = shape.beside
    const { h, gap, merge, at } = shape.run
    // Without an agent a merge request below has its place, and is larger.
    const less = tall && ![...rows.values()].flat().some((c) => c.kind === 'agent') ? at.merge[0] : 0
    const w = shape.run.w - less
    const n = Math.max(1, extent(ys))
    let [columns, k] = [1, 0]
    for (let c = 1; c <= n; c++) {
      const s = Math.min(tall ? 1.3 : 1, (area.w + gap) / (c * (w + gap)), (area.h + gap) / (Math.ceil(n / c) * (h + gap)))
      if (s > k + 0.001) [columns, k] = [c, s]
    }
    for (const [key, row] of rows) {
      const i = ys.get(key)!
      const x = box.x + area.x + (i % columns) * (w + gap) * k + (tall ? area.w - (columns * (w + gap) - gap) * k : 0)
      // A tall milestone keeps its right side free for the line of an agent, so
      // that stands there, and the others left of it. The rows stay in order: the
      // lines of two merge requests side by side do not cross.
      const run = w
      const set = (c: MapCard, [ax, ay]: [number, number], w: number, h: number) => put(c, { x: x + (tall ? run + less - ax - w : ax) * k, y: y + ay * k, w: w * k, h: h * k })
      const y = box.y + (tall ? high : 0) + area.y + Math.floor(i / columns) * (h + gap) * k
      for (const c of row) {
        if (c.kind === 'agent') set(c, at.agent, 116, 116)
        else set(c, at.merge, ...merge)
      }
      for (const p of pipelines) {
        const target = to.get(p.id) ?? p.id
        if (target === key || row.some((c) => c.id === target)) set(p, at.pipeline, 52, 52)
      }
    }
  }

  // Rows of what is gone are forgotten, or the memory would only grow.
  for (const key of Object.keys(memory.slots)) if (!used.has(key)) delete memory.slots[key]
  return { placed, issues, stands, arrows, requirements, all: around([...placed.values()].map((p) => p.box)), head: headOf(shape), tall, band }
}

type Seat = { box: Box; form: Form; reads?: Box }
type Seats = { h: number; at: Map<MapCard, Seat>; stand: Stand }

// lowestOf is as low and as narrow as the lowest and the narrowest of all.
const lowestOf = (all: Box[]): Box | undefined => (all.length ? { ...all[0]!, w: Math.min(...all.map((b) => b.w)), h: Math.min(...all.map((b) => b.h)) } : undefined)

// many waiting issues are too many for a tile each. soon is how many of them are
// tiles then: the next ones. few merged ones have a line each, more are folded.
const many = 12
const soon = { wide: 12, tall: 4 }
const few = 6

// seats are the places in a milestone of full size, from its corner: the merged
// issues in lines, the large cards, the tiles of those that wait, those for later in
// lines. tags are the releases that come after an issue: they stand at the end of the
// line of a merged one, and below the others or, on a phone, beside a tile in a row
// of its own. With many waiting issues on a phone theirs are on a track at the
// bottom. tiles gives the cells of the tiles, slots the numbers in the other rows.
function seats(releases: MapCard[], order: Order, tags: Map<string, MapCard[]>, tiles: (ids: string[], branches: boolean) => { cells: Cells; columns: number }, slots: (row: string, list: MapCard[]) => Map<string, number>, s: Shape, { tall, band, open }: { tall: boolean; band: Band; open: boolean }): Seats {
  const at = new Map<MapCard, Seat>()
  const { issues, before } = order
  const merged = issues.filter((c) => c.kind === 'issue' && c.state === 'done')
  const large = issues.filter(isLarge)
  // rest are those that wait, and the releases that come after no issue.
  const rest = issues.filter((c) => !merged.includes(c) && !isLarge(c))
  const waiting = rest.filter((c) => c.kind === 'issue')
  const long = waiting.length > many
  const tracked = tall && long
  const all = (c: MapCard) => tags.get(c.id) ?? []
  const tagsOf = (c: MapCard) => (tracked ? [] : all(c))
  const formOf = (c: MapCard, form: Form): Form => (c.kind === 'release' ? 'tag' : form)
  const tiled = new Set(rest)
  if (long) {
    tiled.clear()
    const ready = new Set([...merged, ...large].map((c) => c.id))
    // Those that wait for no other one first.
    const next = [...waiting.filter((c) => before.get(c.id)!.every((b) => ready.has(b))), ...(tall ? [] : waiting)]
    for (const c of next.length ? next : waiting) if (tiled.size < (tall ? soon.tall : soon.wide)) tiled.add(c)
  }
  const cards = rest.filter((c) => tiled.has(c))
  const later = rest.filter((c) => !tiled.has(c) && (!tracked || c.kind === 'issue')).flatMap((c) => [c, ...tagsOf(c)])

  const w = s.sheet.w - s.pad - s.side
  const [gx, gy] = s.gap
  // list puts cards in lines, from left to right. ats are their numbers in it.
  const across = tall ? 2 : wide
  const apart = tall ? 5 : 4
  const list = (some: MapCard[], y: number, ats = new Map(some.map((c, i) => [c.id, i]))) => {
    const lw = (w - (across - 1) * 8) / across
    for (const c of some) {
      const i = ats.get(c.id)!
      at.set(c, { box: { x: s.pad + (i % across) * (lw + 8), y: y + Math.floor(i / across) * (s.line + apart), w: lw, h: s.line }, form: formOf(c, 'line') })
    }
    return Math.ceil(extent(ats) / across) * (s.line + apart) - apart
  }

  // Above the first row there is room for the line of an agent.
  const top = s.head + (tall ? 0 : gy / 2)
  let y = top
  // The merged ones. An open release after one of them always shows, also when that
  // is folded.
  const folded = merged.length > few
  const fold = folded ? { box: { x: s.pad, y, w, h: s.line }, open } : undefined
  // area is as wide as the lines alone, without the releases at their ends.
  let area = { x: s.pad, y: top, w, h: 0 }
  if (fold) {
    y += s.line
    const listed = open ? merged.flatMap((c) => [c, ...all(c)]) : merged.flatMap(all).filter((r) => r.state !== 'done')
    if (listed.length) y += apart + list(listed, y + apart)
    area.h = open ? y - top : s.line
  } else if (merged.length) {
    // A release has the end of the line, a further one the row below.
    const ends = tall ? 1 : 2
    const tw = tall ? 190 : 120
    const most = Math.min(ends, Math.max(0, ...merged.map((c) => all(c).length)))
    const lw = w - most * (tw + 8)
    for (const c of merged) {
      const own = all(c)
      at.set(c, { box: { x: s.pad, y, w: lw, h: s.line }, form: 'line' })
      own.forEach((r, i) => at.set(r, { box: { x: s.pad + lw + 8 + (i % ends) * (tw + 8), y: y + Math.floor(i / ends) * (s.line + apart), w: tw, h: s.line }, form: 'tag' }))
      y += Math.max(1, Math.ceil(own.length / ends)) * (s.line + apart)
    }
    y -= apart
    area = { ...area, w: lw, h: y - top }
  }

  // The large cards, each with its releases below it.
  const hang = (r: MapCard, i: number, x: number, y: number, w: number) => void at.set(r, { box: { x, y: y + s.tagNext + i * (s.tag + s.tagNext), w: w * 0.8, h: s.tag }, form: 'tag' })
  if (large.length) {
    if (y > top) y += gy * 0.8
    const columns = band > 1 && large.length > 1 ? 2 : 1
    const h = s.work[columns > 1 || band < 2 ? band : 1]
    // Below each other they leave room at their right for the arrows past them.
    const lane = columns < 2 && large.length > 2 ? Math.max(0, 48 - s.side) : 0
    const lw = (w - lane - (columns - 1) * gx) / columns
    for (let from = 0; from < large.length; from += columns) {
      const row = large.slice(from, from + columns)
      row.forEach((c, i) => {
        const x = s.pad + i * (lw + gx)
        at.set(c, { box: { x, y, w: lw, h }, form: 'work' })
        all(c).forEach((r, n) => hang(r, n, x, y + h, Math.min(lw, 300)))
      })
      y += h + Math.max(...row.map((c) => all(c).length)) * (s.tag + s.tagNext) + gy
    }
    y -= gy
  }

  // aside: on a phone the releases stand beside the issues, which then are all
  // equally wide, but for two branches side by side with theirs below them.
  const aside = tall && cards.some((c) => tagsOf(c).length)
  const single = aside ? (w - s.tagGap) * 0.62 : w
  const { cells, columns } = tiles(cards.map((c) => c.id), aside)
  const rows = rowsOf(cells)
  const track = tracked ? releases.filter((r) => !at.has(r) && ![...merged, ...large].some((c) => all(c).includes(r))) : []
  const foot = track.length ? s.track : tall ? s.gap[1] + 4 : s.pad
  if (rows && y > top) y += large.length ? gy : gy * 0.8
  const after = Math.ceil(later.length / across) * (s.line + apart)
  // The height of a tile, in a wide milestone the same for all.
  const most = (row: MapCard[]) => Math.max(0, ...row.map((c) => tagsOf(c).length))
  const by: MapCard[][] = Array.from({ length: rows }, () => [])
  for (const c of cards) by[Math.floor(cells.get(c.id)! / wide)]!.push(c)
  const beside = (row: MapCard[]) => tall && row.length === 1
  const hung = by.reduce((sum, row) => sum + (beside(row) ? 0 : most(row) * (s.tag + s.tagNext)), 0)
  const even = Math.max(s.tile[0], Math.min(s.tile[1], (s.sheet.h - y - foot - after - hung + gy) / Math.max(1, rows) - gy))
  const high = (row: MapCard[]) => (tall ? (row.length > 1 ? s.tile[1] : s.low) : even)
  const tw = (w - (columns - 1) * gx) / columns
  for (const row of by) {
    const n = most(row)
    const one = beside(row)
    const h = row.length ? high(row) : 0
    for (const c of row) {
      const box = { x: one ? s.pad : s.pad + (cells.get(c.id)! % wide) * (tw + gx), y, w: one ? single : tw, h }
      at.set(c, { box, form: formOf(c, 'tile') })
      // One below an issue leaves room at its right for an arrow down.
      tagsOf(c).forEach((r, i) => {
        if (one) at.set(r, { box: { x: box.x + box.w + s.tagGap, y: y + i * (s.tag + s.tagNext), w: w - box.w - s.tagGap, h: s.tag }, form: 'tag' })
        else hang(r, i, box.x, y + h, tw)
      })
    }
    y += (one ? Math.max(h, n * (s.tag + s.tagNext) - s.tagNext) : h + n * (s.tag + s.tagNext)) + (h && gy)
  }
  if (rows) y -= gy
  if (later.length) {
    if (y > top) y += gy * 0.8
    y += list(later, y, slots('after', later))
  }
  const h = y + foot

  if (track.length) {
    const att = slots('track', track)
    const n = Math.max(3, extent(att))
    for (const c of track) at.set(c, { box: { x: s.pad + (att.get(c.id)! * w) / n, y: h - foot + 24, w: w / n, h: foot - 28 }, form: 'track' })
  }

  // The merged ones come and go together, and so do the tiles and the later ones,
  // each release with its issue. One beside a tile or a line stands clear of them, so
  // its diamond always shows.
  const boxes = (some: MapCard[]) => some.flatMap((c) => at.get(c)?.box ?? [])
  const [line, tile, last] = [lowestOf(boxes(merged)), lowestOf(boxes(cards)), lowestOf(boxes(later))]
  const reads = (some: MapCard[], box?: Box) => some.forEach((c) => at.has(c) && (at.get(c)!.reads = box))
  reads(merged, line)
  if (fold?.open) reads(merged.flatMap(all), line)
  reads(cards, tile)
  for (const row of by) if (!beside(row)) reads(row.flatMap(tagsOf), tile)
  reads(later, last)

  return {
    h,
    at,
    stand: {
      merged,
      row: fold && !open ? fold.box : line,
      area: { x: area.x / s.sheet.w, y: area.y / h, w: area.w / s.sheet.w, h: area.h / h },
      fold,
      large,
      work: lowestOf(boxes(large)),
    },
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

function around(boxes: Box[]): Box {
  if (!boxes.length) return emptyLayout().all
  const x = Math.min(...boxes.map((b) => b.x))
  const y = Math.min(...boxes.map((b) => b.y))
  return { x, y, w: Math.max(...boxes.map((b) => b.x + b.w)) - x, h: Math.max(...boxes.map((b) => b.y + b.h)) - y }
}
