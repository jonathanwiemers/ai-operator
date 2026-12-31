// Where the live map puts its cards (docs/specs/desk-live-map.spec.md,
// "Decisions", "The look" and "The combined look"). The map is a grid of cells. A cell has one big
// card, a running milestone, with what runs on it beside it, and above it its
// project with what comes next. What is quiet stands below them. A card keeps
// its place: each row of places remembers who has which one, a new card takes
// the first free place, and one that goes leaves a gap.
//
// In a milestone the issues stand in the order they are built (order.ts), a tile
// each, and a release at the issue it comes after. With many of them only those
// at work and those that come soon are tiles, and the others lines above and
// below them.
import type { MapCard, MapLink } from '../generated/views'
import { target, type Box } from './camera.ts'
import { cells as cellsOf, orderOf, roomIn, rowsOf, wide, type Cells, type Order } from './order.ts'

// Memory is who has which place, by row of places, the grid's columns, and how
// many of the quiet ones stand in a row. It is kept in this browser.
export interface Memory {
  v: 3
  columns: number
  row: number
  slots: Record<string, Record<string, number>>
}

export const emptyMemory = (): Memory => ({ v: 3, columns: 0, row: 0, slots: {} })

// memoryFrom reads a kept memory. One of another version, or none at all, is
// an empty one: the map is laid out anew.
export function memoryFrom(kept: string | null): Memory {
  try {
    const m = JSON.parse(kept ?? '') as Partial<Memory> | null
    const rows = m?.slots && typeof m.slots === 'object' ? Object.values(m.slots) : null
    if (m?.v === 3 && isPlace(m.columns) && isPlace(m.row) && rows?.every((r) => r && typeof r === 'object' && Object.values(r).every(isPlace))) return m as Memory
  } catch {
    // Not JSON.
  }
  return emptyMemory()
}
const isPlace = (v: unknown) => Number.isInteger(v) && (v as number) >= 0 && (v as number) < 5000

// Form is how a card is drawn. An issue's form is that of its place, so it
// stays while the place does (see Held). A project stands above its milestone,
// lead, or among the quiet ones. A release is a tag at its issue, drawn as a
// mark while that is too small to read, or a station of a track.
export type Form = 'project' | 'lead' | 'sheet' | 'plan' | 'tile' | 'line' | 'tag' | 'mark' | 'track' | 'merge' | 'agent' | 'pipeline'

// Placed is a card with its place; depth counts the cards it lies in.
export interface Placed {
  card: MapCard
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
  // head is the height a milestone's own text gets, as a part of its width.
  head: number
  // tall: laid out for a window that is higher than wide.
  tall: boolean
}

// Area is a part of a milestone: from its corner, as shares of its width and
// height.
export type Area = Box

interface Stand {
  merged: MapCard[]
  // row is what the merged ones need to read them, see Placed.reads.
  row?: Box
  // tag is the lowest place of a release, and how many letters the longest
  // name of one has.
  tag?: Box & { letters: number }
  // area is where the merged ones stand, or all issues, when they are among
  // them.
  area: Area
  // now is the issue at work, and room a free part of the milestone for what
  // happens on it.
  now?: MapCard
  room?: Area
}

export const emptyLayout = (): Layout => ({ placed: new Map(), issues: new Map(), stands: new Map(), arrows: [], all: { x: 0, y: 0, w: shapes.wide.w, h: aboveOf(shapes.wide) + shapes.wide.sheet.h }, head: headOf(shapes.wide), tall: false })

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
  // Heights: of a line, of a tile at its lowest and its highest. In a tall one
  // a merged issue has the lowest, one that waits alone in its row low.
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
    head: 76, track: 56, pad: 14, side: 14, gap: [28, 30], line: 26, tile: [50, 74], low: 74, tag: 42, tagGap: 18, tagNext: 18,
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
    head: 160, track: 104, pad: 14, side: 48, gap: [26, 30], line: 52.5, tile: [52.5, 104], low: 60, tag: 62, tagGap: 36, tagNext: 24,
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
export const isRound = (c: Pick<MapCard, 'kind'>) => c.kind === 'agent' || c.kind === 'pipeline'
export const holdsCards = (c: Pick<MapCard, 'kind'>) => c.kind === 'milestone' || c.kind === 'queue'

const forms: Partial<Record<MapCard['kind'], Form>> = { project: 'project', milestone: 'sheet', queue: 'sheet', plan: 'plan', issue: 'tile', release: 'tag', mergeRequest: 'merge', agent: 'agent', pipeline: 'pipeline' }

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

// inWork: the issue has begun and is not merged, or asks its owner.
function inWork(c: MapCard): boolean {
  if (c.state === 'done') return false
  if (atWork(c) || c.issueInfo?.work?.run) return true
  const stage = c.issueInfo?.stage
  return !!c.needs?.length || c.state === 'needsYou' || c.state === 'failed' || c.issueInfo?.state === 'active' || (!!stage && stage !== 'pending')
}
// atWork: something runs on it now.
const atWork = (c: MapCard) => c.state === 'running' || c.state === 'slow' || c.state === 'overdue'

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
  const shape: Shape = { ...own, line: low, low: Math.max(low, own.low), tile: [Math.max(low, own.tile[0]), Math.max(low, own.tile[1])] }
  const { sheet } = shape
  const placed = new Map<string, Placed>()
  const issues = new Map<string, MapCard[]>()
  const stands: Layout['stands'] = new Map()
  const arrows: Layout['arrows'] = []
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
    const rows = ['tiles', 'order', 'before', 'after', 'track'].map((r) => `${r} ${m.id}`)
    // Each time the page opens the cells follow the order of the plan.
    if (opening) for (const r of rows) delete memory.slots[r]
    const was = held?.id === m.id && held.was.tall === tall ? held.was.placed.get(m.id) : undefined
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
      const scaled = (b?: Box) => b && { ...b, w: b.w / k, h: b.h / k }
      const at = new Map<MapCard, Seat>()
      for (const [id, p] of held!.was.placed) {
        const c = p.inside === m.id ? now.get(id) : undefined
        if (c) at.set(c, { box: { x: (p.box.x - was.box.x) / k, y: (p.box.y - was.box.y) / k, w: p.box.w / k, h: p.box.h / k }, form: p.form, reads: scaled(p.reads) })
      }
      for (const r of rows) if (memory.slots[r]) used.add(r)
      const stand = held!.was.stands.get(m.id)!
      const running = mine.find((c) => c.id === stand.now?.id && atWork(c)) ?? order.issues.find(atWork)
      out = { h: was.box.h / k, at, stand: { ...stand, row: scaled(stand.row), merged: mine.filter((c) => c.state === 'done' && at.has(c)), now: running && at.has(running) ? running : undefined } }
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
      out = seats(releases, order, tags, tiles, (row, list) => slots(`${row} ${m.id}`, list.map((c) => c.id), row === 'track' ? 0 : 0.5), shape, tall)
    }
    seated.set(m.id, out)
    const tiled = new Set([...out.at].filter(([, s]) => s.form === 'tile').map(([c]) => c.id))
    for (const id of tiled) for (const b of order.before.get(id) ?? []) if (tiled.has(b)) arrows.push([b, id])
    // The next release after the same issue comes from the one before it. On the
    // track the two may touch, and the track itself leads from one to the next;
    // where others stand between them the arrow is one more of the issue's.
    const { at } = out
    for (const [id, list] of tags) {
      if (!tiled.has(id)) continue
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
  // the page is open: runs come and go, and the others would move each time.
  const had = opening ? {} : (memory.slots.roomy ?? {})
  const roomy = slots('roomy', cells.filter((c) => c.key in had || works(c.big)).map((c) => c.key))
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
    put(c, shaped(c, { x: (i % across) * (w + gap), y: y + Math.floor(i / across) * (h + gap), w, h }))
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
    const on = (b: Box) => ({ x: box.x + b.x * k, y: box.y + b.y * k, w: b.w * k, h: b.h * k })
    for (const [c, s] of room.at) {
      put(c, on(s.box), m.id, s.form)
      if (s.reads) placed.get(c.id)!.reads = on(s.reads)
    }
    const tag = lowestOf([...room.at.values()].filter((s) => s.form === 'tag').map((s) => on(s.box)))
    const letters = Math.max(0, ...[...room.at.keys()].filter((c) => c.kind === 'release').map((c) => nameOf(c).length))
    stands.set(m.id, { ...room.stand, row: room.stand.row && on(room.stand.row), tag: tag && { ...tag, letters } })
    return room.h * k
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
  return { placed, issues, stands, arrows, all: around([...placed.values()].map((p) => p.box)), head: headOf(shape), tall }
}

type Seat = { box: Box; form: Form; reads?: Box }
type Seats = { h: number; at: Map<MapCard, Seat>; stand: Stand }

// lowestOf is as low and as narrow as the lowest and the narrowest of all.
const lowestOf = (all: Box[]): Box | undefined => (all.length ? { ...all[0]!, w: Math.min(...all.map((b) => b.w)), h: Math.min(...all.map((b) => b.h)) } : undefined)

// many issues are too many for a tile each. soon is how many of them are tiles
// then: those at work, those that need their owner, and the next ones.
const many = 12
const soon = { wide: 12, tall: 4 }

// seats are the places in a milestone of full size, from its corner: the merged
// issues in lines, the tiles, those for later in lines. With few issues all are
// tiles. tags are the releases that come after an issue: they stand at it, below
// it or, on a phone in a row of its own, beside it. Only a long milestone on a phone has them all on
// a track at the bottom. tiles gives the cells of the tiles, slots the numbers in
// the other rows.
function seats(releases: MapCard[], order: Order, tags: Map<string, MapCard[]>, tiles: (ids: string[], branches: boolean) => { cells: Cells; columns: number }, slots: (row: string, list: MapCard[]) => Map<string, number>, s: Shape, tall: boolean): Seats {
  const at = new Map<MapCard, Seat>()
  const { issues, before } = order
  const done = (c: MapCard) => c.state === 'done'
  // own are the issues alone, without the releases that come after none.
  const own = issues.filter((c) => c.kind === 'issue')
  const merged = own.filter(done)
  // long: too many for a tile each.
  const long = own.length > many
  const tracked = tall && long
  const tagsOf = (c: MapCard) => (tracked ? [] : (tags.get(c.id) ?? []))
  const formOf = (c: MapCard, form: Form): Form => (c.kind === 'release' ? 'tag' : form)
  const tiled = new Set(issues)
  if (long) {
    tiled.clear()
    for (const c of own) if (inWork(c)) tiled.add(c)
    const ready = new Set([...merged, ...tiled].map((c) => c.id))
    const open = own.filter((c) => !done(c) && !tiled.has(c))
    // Those that wait for no other one first, and one of them at least.
    const next = [...open.filter((c) => before.get(c.id)!.every((b) => ready.has(b))), ...(tall ? [] : open)]
    const most = Math.max(tiled.size + 1, tall ? soon.tall : soon.wide)
    for (const c of next) if (tiled.size < most) tiled.add(c)
  }
  const cards = issues.filter((c) => tiled.has(c))
  const lists = [issues.filter(done), issues.filter((c) => !done(c))].map((all) => all.filter((c) => !tiled.has(c) && (!tracked || c.kind === 'issue')).flatMap((c) => [c, ...tagsOf(c)]))

  const w = s.sheet.w - s.pad - s.side
  const [gx, gy] = s.gap
  // list puts issues in lines, from left to right.
  const across = tall ? 2 : wide
  const apart = tall ? 5 : 4
  const list = (row: string, all: MapCard[], y: number) => {
    const ats = slots(row, all)
    const lw = (w - (across - 1) * 8) / across
    for (const c of all) {
      const i = ats.get(c.id)!
      at.set(c, { box: { x: s.pad + (i % across) * (lw + 8), y: y + Math.floor(i / across) * (s.line + apart), w: lw, h: s.line }, form: formOf(c, 'line') })
    }
    return Math.ceil(extent(ats) / across) * (s.line + apart) - apart
  }
  // aside: on a phone the releases stand beside the issues, which then are all
  // equally wide, but for two branches side by side with theirs below them.
  const aside = tall && cards.some((c) => tagsOf(c).length)
  const single = aside ? (w - s.tagGap) * 0.62 : w
  const { cells, columns } = tiles(cards.map((c) => c.id), aside)
  const rows = rowsOf(cells)
  const foot = tracked && releases.length ? s.track : tall ? s.gap[1] + 4 : s.pad

  // Above the first row there is room for the line of an agent.
  let y = s.head + (tall ? 0 : gy / 2)
  const top = y
  const listed = lists[0]!.length ? list('before', lists[0]!, y) : 0
  if (listed) y += listed + (rows ? gy * 0.8 : 0)
  const after = Math.ceil(lists[1]!.length / across) * (s.line + apart)
  // The height of a tile, in a wide milestone the same for all.
  const most = (row: MapCard[]) => Math.max(0, ...row.map((c) => tagsOf(c).length))
  const by: MapCard[][] = Array.from({ length: rows }, () => [])
  for (const c of cards) by[Math.floor(cells.get(c.id)! / wide)]!.push(c)
  const beside = (row: MapCard[]) => tall && row.length === 1
  const hung = by.reduce((sum, row) => sum + (beside(row) ? 0 : most(row) * (s.tag + s.tagNext)), 0)
  const even = Math.max(s.tile[0], Math.min(s.tile[1], (s.sheet.h - y - foot - after - hung + gy) / Math.max(1, rows) - gy))
  const high = (row: MapCard[]) => (tall ? Math.max(...row.map((c) => (done(c) ? s.tile[0] : inWork(c) ? s.tile[1] : row.length > 1 ? s.tile[1] : s.low))) : even)
  const tw = (w - (columns - 1) * gx) / columns
  const tops: number[] = []
  for (const row of by) {
    tops.push(y)
    const n = most(row)
    const one = beside(row)
    const h = row.length ? high(row) : 0
    for (const c of row) {
      const box = { x: one ? s.pad : s.pad + (cells.get(c.id)! % wide) * (tw + gx), y, w: one ? single : tw, h }
      at.set(c, { box, form: formOf(c, 'tile') })
      // One below an issue leaves room at its right for an arrow down.
      tagsOf(c).forEach((r, i) => {
        const down = i * (s.tag + s.tagNext)
        const right = { x: box.x + box.w + s.tagGap, y: y + down, w: w - box.w - s.tagGap, h: s.tag }
        const below = { x: box.x, y: y + h + s.tagNext + down, w: tw * 0.8, h: s.tag }
        at.set(r, { box: one ? right : below, form: 'tag' })
      })
    }
    y += (one ? Math.max(h, n * (s.tag + s.tagNext) - s.tagNext) : h + n * (s.tag + s.tagNext)) + (h && gy)
  }
  if (rows) y -= gy
  if (lists[1]!.length) y += (y > top ? gy * 0.8 : 0) + list('after', lists[1]!, y + (y > top ? gy * 0.8 : 0))
  const h = y + foot

  if (tracked) {
    const att = slots('track', releases)
    const n = Math.max(3, extent(att))
    for (const c of releases) at.set(c, { box: { x: s.pad + (att.get(c.id)! * w) / n, y: h - foot + 24, w: w / n, h: foot - 28 }, form: 'track' })
  }

  // The merged ones come and go together. So does all the rest, but on a phone,
  // where what is open is higher: it shows as soon as one can read it, if a
  // summary has room in rows of merged ones alone. strip is most of those.
  let strip = { y: top, h: listed || y - top }
  let alone = listed > 0
  if (tall && !listed) {
    let best = 0
    for (let i = 0, from = 0; i < rows; i++) {
      if (!by[i]!.every(done)) from = i + 1
      else if (tops[i]! + s.tile[0] - tops[from]! > best) {
        best = tops[i]! + s.tile[0] - tops[from]!
        strip = { y: tops[from]!, h: best }
        alone = true
      }
    }
  }
  const boxes = (form: Form, only = (_: MapCard) => true) => [...at].filter(([c, seat]) => seat.form === form && only(c)).map(([, seat]) => seat.box)
  const [line, tile] = [lowestOf(boxes('line')), lowestOf(boxes('tile', (c) => !alone || done(c)))]
  for (const [c, seat] of at) seat.reads = seat.form === 'track' ? undefined : cells.has(c.id) ? (alone && !done(c) ? seat.box : tile) : line
  // A release goes with its issue. One beside it stands clear of the summary, so
  // its diamond always shows.
  for (const row of by) for (const c of row) for (const r of tagsOf(c)) at.get(r)!.reads = beside(row) ? undefined : at.get(c)!.reads

  const share = (b: Box): Area => ({ x: b.x / s.sheet.w, y: b.y / h, w: b.w / s.sheet.w, h: b.h / h })
  // A tall one has the agent close below, and no room to give.
  const free = tall ? null : roomIn(cells, columns, Math.ceil(240 / (tw + gx)))
  return {
    h,
    at,
    stand: {
      merged,
      row: listed ? line : tile,
      area: share({ x: s.pad, w: single, ...strip }),
      now: issues.find((c) => atWork(c) && c.kind === 'issue'),
      room: free ? share({ x: s.pad + free.column * (tw + gx), y: tops[free.row]!, w: free.w * (tw + gx) - gx, h: tops[free.row + free.h - 1]! - tops[free.row]! + even }) : undefined,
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
