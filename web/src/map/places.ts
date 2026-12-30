// Where the live map puts its cards (docs/specs/desk-live-map.spec.md,
// "Decisions" and "The look"). The map is a grid of cells. A cell has one big
// card, a running milestone, with what runs on it beside it, and above it its
// project with what comes next. What is quiet stands below them. A card keeps
// its place: each row of places remembers who has which one, a new card takes
// the first free place, and one that goes leaves a gap.
//
// In a milestone the left column has the issues in work and below them the
// merged ones, the right column those that wait, the bottom the releases.
import type { MapCard, MapLink } from '../generated/views'
import { target, type Box } from './camera.ts'

// Memory is who has which place, by row of places, the grid's columns, and how
// many of the quiet ones stand in a row. It is kept in this browser.
export interface Memory {
  v: 2
  columns: number
  row: number
  slots: Record<string, Record<string, number>>
}

export const emptyMemory = (): Memory => ({ v: 2, columns: 0, row: 0, slots: {} })

// memoryFrom reads a kept memory. One of another version, or none at all, is
// an empty one: the map is laid out anew.
export function memoryFrom(kept: string | null): Memory {
  try {
    const m = JSON.parse(kept ?? '') as Partial<Memory> | null
    const rows = m?.slots && typeof m.slots === 'object' ? Object.values(m.slots) : null
    if (m?.v === 2 && isPlace(m.columns) && isPlace(m.row) && rows?.every((r) => r && typeof r === 'object' && Object.values(r).every(isPlace))) return m as Memory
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
  // merged are the issues of each milestone that stand in rows, and the area they
  // have, down to the releases.
  merged: Map<string, { cards: MapCard[]; box: Box; area: Area }>
  // head is the height a milestone's own text gets, as a part of its width.
  head: number
  // tall: laid out for a window that is higher than wide.
  tall: boolean
}

// Area is a part of a milestone: from its corner, as shares of its width and
// height.
export type Area = Box

export const emptyLayout = (): Layout => ({ placed: new Map(), issues: new Map(), merged: new Map(), all: { x: 0, y: 0, w: shapes.wide.w, h: above + shapes.wide.sheet.h }, head: headOf(shapes.wide), tall: false })

// Held is the milestone whose places stay as they were in a layout, since the
// card in view lies in it.
export interface Held {
  id: string
  was: Layout
}

// Shape is a cell and what is in it, in the map's units. A milestone that
// takes the width of a window has 1 or more pixels per unit (see lowest), on a
// phone 0.46 to 0.6: row, the lowest line of a merged issue, is 24 px in both.
// A milestone is only as high as what is in it needs, at most sheet.h, and
// higher only when all of it is at its lowest. bare is the height of one without
// issues.
interface Shape {
  // w is the width of a cell with something beside its milestone.
  w: number
  sheet: { w: number; h: number; bare: number }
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
  // tight is an issue in work among many merged ones.
  tight: number
  // name is the height of a project, high enough for its name with the whole map
  // in the window.
  name: number
  // chip and stub are the narrowest line and ticket: a number still fits.
  chip: number
  stub: number
}

// sheetWidth is how wide a milestone of full size is.
export const sheetWidth = 620

const top = 112
const above = top + 32
const shapes: { wide: Shape; tall: Shape } = {
  wide: {
    w: 1000,
    sheet: { w: sheetWidth, h: 465, bare: 200 },
    beside: { x: 665, y: 0, w: 335, h: 465 },
    head: 76, track: 56, pad: 14, gap: 12, row: [23.5, 24], ticket: [23.5, 58], work: [84, 126], tight: 60, name: 46, chip: 56, stub: 50,
  },
  tall: {
    w: sheetWidth,
    sheet: { w: sheetWidth, h: 880, bare: 250 },
    beside: { x: 0, y: 40, w: sheetWidth, h: 200 },
    // Room for two lines of the title.
    head: 160, track: 88, pad: 16, gap: 14, row: [52.5, 54], ticket: [52.5, 122], work: [150, 220], tight: 110, name: 62, chip: 110, stub: 100,
  },
}
const headOf = (s: Shape) => s.head / s.sheet.w
const cellGap = 60
const chipGap = 8
const pillWidth = 280
// rest is a quiet project: w has room for a name of 20 letters.
const rest = { w: pillWidth, least: 190, gap: 20 }
// run is a row of what runs beside a milestone.
const run = { w: 334, h: 116, gap: 26 }
// side is a card beside the project.
const side = { w: 224, h: top }
const quietKey = 'quiet'

// clearance is the space between a line and the cards it passes, in a
// milestone of full size.
export const clearance = 6

// round: agents and pipelines are circles.
export const isRound = (c: Pick<MapCard, 'kind'>) => c.kind === 'agent' || c.kind === 'pipeline'
export const holdsCards = (c: Pick<MapCard, 'kind'>) => c.kind === 'milestone' || c.kind === 'queue'

const forms: Partial<Record<MapCard['kind'], Form>> = { project: 'pill', milestone: 'sheet', queue: 'sheet', plan: 'plan', issue: 'ticket', release: 'release', mergeRequest: 'merge', agent: 'agent', pipeline: 'pipeline' }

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

// lowest is the height of the lowest line and ticket in a milestone, in a window
// of this free width: a milestone gets no wider than that, so they are higher in
// a narrow one, such as on a phone held sideways, or beside the menu with large
// text. A phone held upright needs no more than the shape has.
export function lowest(width: number, tall: boolean): number {
  const [least] = (tall ? shapes.tall : shapes.wide).row
  if (tall && least * width >= target * sheetWidth) return least
  return Math.max(least, Math.ceil(((target + 0.5) * sheetWidth) / Math.max(1, width)))
}

type Size = { w: number; h: number }

// spread sets cells in columns. A column is as wide as its widest cell, a row
// as high as its highest one.
function spread(cells: (Size | undefined)[], columns: number): Size & { at: (i: number) => { x: number; y: number } } {
  const widths = Array.from({ length: Math.min(columns, cells.length) }, (_, c) => Math.max(...cells.filter((_, i) => i % columns === c).map((s) => s?.w ?? 0)))
  const heights = Array.from({ length: Math.ceil(cells.length / columns) }, (_, r) => Math.max(...cells.slice(r * columns, (r + 1) * columns).map((s) => s?.h ?? 0)))
  const before = (list: number[], n: number) => list.slice(0, n).reduce((sum, v) => sum + v + cellGap, 0)
  return {
    w: Math.max(0, before(widths, widths.length) - cellGap),
    h: Math.max(0, before(heights, heights.length) - cellGap),
    at: (i) => ({ x: before(widths, i % columns), y: before(heights, Math.floor(i / columns)) }),
  }
}

// gridOf is how many columns of cells, and how many of the quiet ones in a row
// below them, show the map largest in a window of this aspect (width by
// height). In a wide window more columns win when it is close, since the map
// then fills it.
export function gridOf(cells: (Size | undefined)[], quiet: number, aspect: number, only = 0): { columns: number; row: number } {
  const { name } = shapeFor(aspect)
  const all: { columns: number; row: number; size: number }[] = []
  const add = (columns: number, row: number, w: number, h: number) => {
    const rows = quiet ? Math.ceil(quiet / row) * (name + rest.gap) - rest.gap + (h && cellGap) : 0
    return { columns, row, size: Math.min(aspect / w, 1 / (h + rows)) }
  }
  if (!cells.length) for (let row = 1; row <= Math.max(1, quiet); row++) all.push(add(1, row, row * (rest.w + rest.gap), 0))
  for (let columns = only || 1; columns <= (only || cells.length); columns++) {
    const { w, h } = spread(cells, columns)
    // Room for whole names, unless the map gets much smaller for it.
    const [wide, narrow] = [rest.w, rest.least].map((r) => add(columns, Math.max(1, Math.floor((w + rest.gap) / (r + rest.gap))), w, h)) as [(typeof all)[0], (typeof all)[0]]
    all.push(wide.size > narrow.size * 0.92 ? wide : narrow)
  }
  const most = Math.max(...all.map((a) => a.size))
  const good = all.filter((a) => a.size >= most * (aspect < 1 || !cells.length ? 0.999 : 0.92))
  return aspect < 1 || !cells.length ? good[0]! : good.at(-1)!
}

// inWork: the issue has begun and is not merged. One that asks its owner waits
// like the others, unless its agent goes on.
function inWork(c: MapCard): boolean {
  if (c.state === 'done') return false
  if (c.state === 'running' || c.state === 'slow' || c.state === 'overdue' || c.issueInfo?.work?.run) return true
  const stage = c.issueInfo?.stage
  return !c.needs?.length && c.state !== 'needsYou' && (c.state === 'failed' || c.issueInfo?.state === 'active' || (!!stage && stage !== 'pending'))
}

// place lays the map out for a window of this aspect and notes the places in
// memory. opening: the page opens now, so the columns are chosen anew and the
// gaps between the cells close. held: a
// milestone that keeps its places. A card that is new in it has no place then,
// and gets one with the first layout that does not hold it. width is the free
// width of the window in pixels, see lowest.
export function place(cards: MapCard[], links: MapLink[], memory: Memory, aspect: number, opening = false, held: Held | null = null, width = Infinity): Layout {
  const tall = aspect < 1
  const low = lowest(width, tall)
  const own = shapeFor(aspect)
  const shape: Shape = { ...own, row: [low, Math.max(low, own.row[1])], ticket: [low, Math.max(low, own.ticket[1])] }
  const { sheet } = shape
  const placed = new Map<string, Placed>()
  const issues = new Map<string, MapCard[]>()
  const merged: Layout['merged'] = new Map()
  const used = new Set<string>()
  const slots = (key: string, ids: string[], close = 0) => {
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
    return { rows, pipelines, to, ys: slots(`beside ${m.id}`, [...rows.keys()]) }
  }

  // seated are the places in a milestone, null for one without issues. A held
  // one has those it had.
  const seated = new Map<string, Seats | null>()
  const seatsIn = (m: MapCard): Seats | null => {
    const known = seated.get(m.id)
    if (known !== undefined) return known
    const inner = holdsCards(m) ? children(m.id).filter((c) => !beside(c)) : []
    const rows = ['work', 'wait', 'done', 'track'].map((r) => `${r} ${m.id}`)
    const was = held?.id === m.id && held.was.tall === tall ? held.was.placed.get(m.id) : undefined
    let out: Seats | null = null
    if (inner.length) issues.set(m.id, inner.filter((c) => c.kind === 'issue'))
    if (inner.length && was) {
      const k = was.box.w / sheet.w
      const now = new Map(inner.map((c) => [c.id, c]))
      const at = new Map<MapCard, Seat>()
      for (const [id, p] of held!.was.placed) {
        const c = p.inside === m.id ? now.get(id) : undefined
        if (c) at.set(c, { box: { x: (p.box.x - was.box.x) / k, y: (p.box.y - was.box.y) / k, w: p.box.w / k, h: p.box.h / k }, form: p.form })
      }
      for (const r of rows) if (memory.slots[r]) used.add(r)
      out = { h: was.box.h / k, at, rows: held!.was.merged.get(m.id)?.area }
    } else if (inner.length) {
      out = seats(inner, (row, list) => slots(`${row} ${m.id}`, list.map((c) => c.id), row === 'track' ? 0 : 0.5), memory.slots[rows[0]!] ?? {}, shape, tall)
    }
    seated.set(m.id, out)
    return out
  }

  // roomy are the cells with something beside the milestone. They stay so while
  // the page is open: runs come and go, and the others would move each time.
  const had = opening ? {} : (memory.slots.roomy ?? {})
  const roomy = slots('roomy', cells.filter((c) => c.key in had || works(c.big)).map((c) => c.key))
  const where = slots('cells', cells.map((c) => c.key), opening ? 1 : 0)
  const at = slots(quietKey, quiet.map((c) => c.id), opening ? 1 : 0.5)
  const runs = new Map(cells.map((c) => [c.big.id, runsOf(c.big)]))
  const sizes: (Size | undefined)[] = Array.from({ length: extent(where) })
  for (const c of cells) {
    const room = seatsIn(c.big)
    const aside = tall ? 0 : Math.min(shape.beside.h, extent(runs.get(c.big.id)!.ys) * (run.h + run.gap) - run.gap)
    // In steps, so that not every new line moves what is below.
    const high = Math.max(aside, room ? Math.ceil(room.h / 60) * 60 : sheet.bare)
    sizes[where.get(c.key)!] = {
      w: roomy.has(c.key) || c.side.length > 1 ? shape.w : sheet.w,
      h: above + high + (tall && roomy.has(c.key) ? shape.beside.y + shape.beside.h : 0),
    }
  }
  if (!memory.columns || !memory.row || opening) {
    const grid = gridOf(sizes, extent(at), aspect, opening ? 0 : memory.columns)
    ;[memory.columns, memory.row] = [grid.columns, grid.row]
  }
  const all = spread(sizes, memory.columns)

  for (const c of cells) {
    const i = where.get(c.key)!
    const o = all.at(i)
    if (c.project) {
      put(c.project, { x: o.x, y: o.y + 41 - shape.name / 2, w: pillWidth, h: shape.name })
      const at = slots(`side ${c.project.id}`, c.side.map((s) => s.id))
      const from = pillWidth + 44
      const grid = gridFor(extent(at), sizes[i]!.w - from, side.h, side.h / side.w, 20)
      for (const s of c.side) {
        const r = grid(at.get(s.id)!, o.x + from, o.y)
        const room = seatsIn(s)
        fill(s, room ? { ...r, w: Math.min(r.w, (r.h * sheet.w) / room.h) } : shaped(s, r))
      }
    }
    big(c.big, { x: o.x, y: o.y + above, w: sheet.w, h: sheet.bare })
  }
  const y = cells.length ? all.h + cellGap : 0
  const w = cells.length ? Math.min(rest.w, Math.max(rest.least, (all.w + rest.gap) / memory.row - rest.gap)) : rest.w
  for (const c of quiet) {
    const i = at.get(c.id)!
    put(c, shaped(c, { x: (i % memory.row) * (w + rest.gap), y: y + Math.floor(i / memory.row) * (shape.name + rest.gap), w, h: shape.name }))
  }

  // fill puts a card and, in a milestone, its issues and releases. It gives the
  // milestone's height; one without issues has that of box.
  function fill(m: MapCard, box: Box): number {
    const room = seatsIn(m)
    if (!room) {
      put(m, box)
      return box.h
    }
    const k = box.w / sheet.w
    put(m, { ...box, h: room.h * k })
    for (const [c, s] of room.at) put(c, { x: box.x + s.box.x * k, y: box.y + s.box.y * k, w: s.box.w * k, h: s.box.h * k }, m.id, s.form)
    const rows = [...room.at].filter(([, s]) => s.form === 'line').map(([c]) => c)
    if (rows.length && room.rows) merged.set(m.id, { cards: rows, box: placed.get(rows[0]!.id)!.box, area: room.rows })
    return room.h * k
  }

  // big puts a milestone, and beside it what runs on it and its merge
  // requests.
  function big(m: MapCard, box: Box) {
    const high = fill(m, box)
    const { rows, ys, pipelines, to } = runs.get(m.id)!
    const area = shape.beside
    const { w, h, gap } = run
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
  return { placed, issues, merged, all: around([...placed.values()].map((p) => p.box)), head: headOf(shape), tall }
}

type Seat = { box: Box; form: Form }
// rows is the area of the merged ones.
type Seats = { h: number; at: Map<MapCard, Seat>; rows?: Area }

// seats are the places in a milestone of full size, from its corner. slots
// gives the cards of a row their numbers; large is who had the large places.
function seats(inner: MapCard[], slots: (row: string, list: MapCard[]) => Map<string, number>, large: Record<string, number>, s: Shape, tall: boolean): Seats {
  const out = new Map<MapCard, Seat>()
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
  // full is what everything takes at its largest, one below the other, low what
  // it takes at its lowest, in as many columns as there is room for.
  const full = (n: number, [, most]: [number, number], gap: number) => n * (most + gap)
  const low = (n: number, width: number, least: number, height: number, gap: number) => Math.ceil(n / Math.max(1, Math.floor((width + gap) / (least + gap)))) * height
  const [forDone, forWait] = [tall ? w : left, columns ? lane.w : w]
  // More merged ones than fit below each other with their titles are set in as
  // many columns as there is room for, with the number alone.
  const chips = lines > 8 ? Math.floor((forDone + chipGap) / (s.chip + chipGap)) : 1
  const [fullWork, fullWait, fullDone] = [full(works, s.work, s.gap), full(extent(ats), s.ticket, 10), full(Math.ceil(lines / chips), s.row, 0)]
  const [lowWork, lowWait, lowDone] = [works * (s.tight + s.gap), low(extent(ats), forWait, s.stub, s.ticket[0] + 10, 10), (chips > 1 ? low(lines, forDone, s.chip, s.row[0], chipGap) : lines * s.row[1]) + (lines && s.gap)]
  const foot = releases.length ? s.track : s.pad
  // stack is the height of the columns, which in a tall milestone stand above
  // the merged ones.
  const stack = (work: number, wait: number, done: number) => (tall ? Math.max(work, wait) + done : Math.max(work + done, wait))
  const sheet = Math.max(Math.min(s.sheet.h, y + foot + stack(fullWork, fullWait, fullDone)), y + foot + stack(lowWork, lowWait, lowDone))
  const h = sheet - y - foot
  // The merged ones keep a height one can hit; what is above them gives way.
  const upperLow = tall ? Math.max(lowWork, lowWait) : lowWork
  const forWork = Math.max(upperLow, Math.min(works * (s.work[0] + s.gap), h - lowDone))
  const done = grid(lines, forDone, h - forWork - s.gap, s.row, s.chip, 0, chipGap, chips)
  const upper = h - (lines ? done.h + s.gap : 0)
  const busy = grid(works, left, upper, s.work, left, s.gap, s.gap)
  const wait = grid(extent(ats), forWait, tall ? upper : h, s.ticket, s.stub, 10, 10)
  const track = Math.max(3, extent(att))
  // The tab order: what is in work, what waits, what is merged, the releases.
  for (const c of work) out.set(c, { box: busy.at(atw.get(c.id)!, x, y), form: 'work' })
  for (const c of waiting) out.set(c, { box: wait.at(ats.get(c.id)!, columns ? lane.x : x, y), form: 'ticket' })
  const below = works || (tall && waiting.length) ? y + (tall ? Math.max(busy.h, wait.h) : busy.h) + s.gap : y
  for (const c of merged) out.set(c, { box: done.at(atd.get(c.id)!, x, below), form: 'line' })
  for (const c of releases) {
    const i = att.get(c.id)!
    out.set(c, { box: { x: x + (i * w) / track, y: sheet - s.track + 10, w: w / track, h: s.track - 14 }, form: 'release' })
  }
  const share = (b: Box): Area => ({ x: b.x / s.sheet.w, y: b.y / sheet, w: b.w / s.sheet.w, h: b.h / sheet })
  // Half of the gap above them and what is free below them are theirs too: a
  // single row of numbers is lower than the line that stands for it.
  const top = below - (below > y ? s.gap / 2 : 0)
  return { h: sheet, at: out, rows: share({ x, y: top, w: forDone, h: sheet - (releases.length ? s.track - 10 : s.pad) - top }) }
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

function around(boxes: Box[]): Box {
  if (!boxes.length) return emptyLayout().all
  const x = Math.min(...boxes.map((b) => b.x))
  const y = Math.min(...boxes.map((b) => b.y))
  return { x, y, w: Math.max(...boxes.map((b) => b.x + b.w)) - x, h: Math.max(...boxes.map((b) => b.y + b.h)) - y }
}
