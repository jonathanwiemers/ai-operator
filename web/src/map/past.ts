// The past of a project on its own map (docs/specs/desk-live-map.spec.md, "L5. A
// project's own map"): a shelf below what runs, with a line for each month and, in an
// open one, a line for each milestone that was done in it. The stream has none of them:
// they come from GET …/milestones/past. No DOM here: node tests it.
import { costChip, doneTime } from '../format.ts'
import type { Cost, MapCard, MilestoneIssueRow, PastMilestones } from '../generated/views'
import type { PastMilestone } from '../generated/store'
import { target, type Box } from './camera.ts'
import { clearance, type Layout, type Placed } from './places.ts'

// AnyCard is a card of the stream, or one of the two kinds that only the browser knows.
// month is the month a milestone was done in (monthOf).
export type AnyCard = Omit<MapCard, 'kind'> & {
  kind: MapCard['kind'] | 'month' | 'past'
  pastInfo?: Pick<PastMilestone, 'doneAt' | 'merged' | 'total' | 'version'> & { month: string }
  monthInfo?: { count: number; open: boolean; newest: boolean }
}
export const onShelf = (c: Pick<AnyCard, 'kind'>) => c.kind === 'month' || c.kind === 'past'

// A past milestone has the id it had while it ran, so an old address still names it.
export const pastID = (project: string, iid: number) => `${project}/m${iid}`
export const monthID = (project: string, month: string) => `${project}/past/${month}`

// monthOf is the month of a time in the browser's time zone, such as 2026-11, and none
// without a time.
export function monthOf(iso?: string): string {
  const t = new Date(iso ?? '')
  return Number.isNaN(t.getTime()) ? 'none' : `${t.getFullYear()}-${String(t.getMonth() + 1).padStart(2, '0')}`
}
function monthName(month: string): string {
  const [year, n] = month.split('-').map(Number)
  return n ? new Date(year!, n - 1, 1).toLocaleDateString(undefined, { month: 'long', year: 'numeric' }) : 'Without a date'
}

// monthsOf are the milestones by month, the newest month first and those without a date
// last. In a month they keep the order of the answer.
export function monthsOf(past: PastMilestone[]): [month: string, milestones: PastMilestone[]][] {
  const by = new Map<string, PastMilestone[]>()
  for (const m of past) {
    const month = monthOf(m.doneAt)
    if (!by.has(month)) by.set(month, [])
    by.get(month)!.push(m)
  }
  return [...by].sort(([a], [b]) => (a === 'none' ? 1 : b === 'none' ? -1 : b.localeCompare(a)))
}

export function pastCard(project: Pick<MapCard, 'id' | 'namespace' | 'project'>, m: PastMilestone, parent?: string): AnyCard {
  const { doneAt, merged, total, version } = m
  return {
    id: pastID(project.id, m.iid), kind: 'past', parent: parent ?? project.id, namespace: project.namespace, project: project.project,
    milestoneIID: m.iid, iid: m.iid, title: m.title, state: 'done', url: m.webURL, pastInfo: { doneAt, merged, total, version, month: monthOf(doneAt) },
  }
}

// shelfCards are the cards of the shelf as one reads them: each month, followed by its
// milestones when it is open. The newest month always is, and open is the older one that
// one opened.
export function shelfCards(project: Pick<MapCard, 'id' | 'namespace' | 'project'>, past: PastMilestone[], open: string | null): AnyCard[] {
  return monthsOf(past).flatMap(([month, all], i) => {
    const id = monthID(project.id, month)
    const info = { count: all.length, open: !i || month === open, newest: !i }
    const head: AnyCard = { id, kind: 'month', parent: project.id, namespace: project.namespace, project: project.project, title: monthName(month), state: 'done', monthInfo: info }
    return [head, ...(info.open ? all.map((m) => pastCard(project, m, id)) : [])]
  })
}

// leadsIn is where an address leads on the map of a project: to a card or a month, to
// the finished milestone it is in, or to what is left around it. null is the whole of
// that map. wait: nobody knows before the past has come (past is null).
export function leadsIn(project: string, id: string, has: (id: string) => boolean, past: PastMilestone[] | null): string | null | 'wait' {
  if (has(id)) return id
  if (!id.startsWith(`${project}/`)) return null
  const rest = id.slice(project.length + 1)
  const iid = Number(/^m(\d+)(\/|$)/.exec(rest)?.[1] ?? 0)
  const month = /^past\/(.+)$/.exec(rest)?.[1]
  if (month || (iid && !has(pastID(project, iid)))) {
    if (!past) return 'wait'
    if (month) return past.some((m) => monthOf(m.doneAt) === month) ? id : null
    return past.some((m) => m.iid === iid) ? pastID(project, iid) : null
  }
  for (let at = id.slice(0, id.lastIndexOf('/')); at.length > project.length; at = at.slice(0, at.lastIndexOf('/'))) if (has(at)) return at
  return null
}
// finished is the address of a milestone, or of something in it, that is not on the
// whole map: its project, whose map may know it.
export function finished(id: string, has: (id: string) => boolean): string | null {
  const [, project, milestone] = /^([^/]+\/[^/]+)\/(m\d+)(?:\/|$)/.exec(id) ?? []
  return project && has(project) && !has(`${project}/${milestone}`) ? project : null
}

// freshIn are the milestones of next that had does not know: they have ended meanwhile.
// More than a few, or an answer with another part of the past, is no such change, and the
// whole shelf is laid out anew (null).
const fewEnded = 4
export function freshIn(had: PastMilestone[], next: PastMilestone[]): PastMilestone[] | null {
  const known = new Set(had.map((m) => m.iid))
  const fresh = next.filter((m) => !known.has(m.iid))
  return fresh.length > fewEnded ? null : fresh
}

// keptFrom is what one knew already, with what next adds to it, when the history database
// has stopped answering meanwhile (next has only the milestones that still have their
// tasks). null: next is the whole answer.
export function keptFrom(had: PastMilestones | null, next: PastMilestones): PastMilestones | null {
  if (!had?.history || next.history) return null
  const known = new Set(had.milestones.map((m) => m.iid))
  const time = (m: PastMilestone) => Date.parse(m.doneAt ?? '') || 0
  return { ...had, milestones: [...next.milestones.filter((m) => !known.has(m.iid)), ...had.milestones].sort((a, b) => time(b) - time(a) || b.iid - a.iid) }
}

// Said is what the line of a past milestone says beside its number and its title.
export interface Said {
  issues: string
  version: string
  time: string
}
export const saidBy = ({ pastInfo: p }: Pick<AnyCard, 'pastInfo'>, now: number): Said => ({ issues: p?.total ? `${p.merged} merged` : '', version: p?.version ?? '', time: doneTime(p?.doneAt, now) })
export const pastLine = (c: Pick<AnyCard, 'pastInfo'>, now: number): string => {
  const { issues, version, time } = saidBy(c, now)
  return [issues, version, time].filter(Boolean).join(' · ')
}

// lineShows is what of it fits in a line of this width, in pixels, beside the whole
// title: the version goes first, then the issues, then the time. wide is the width of a
// text in the line's type, apart the space before each part.
export function lineShows(title: string, said: Said, width: number, wide: (text: string) => number, apart = 12): Said {
  const out = { ...said }
  const needs = () => wide(title) + Object.values(out).reduce((sum, s: string) => sum + (s ? wide(s) + apart : 0), 0)
  for (const part of ['version', 'issues', 'time'] as const) if (needs() > width) out[part] = ''
  return out
}

// knownCost is what something cost, and nothing where nobody knows.
export const knownCost = (c?: Pick<Cost, 'costUSD' | 'costKnown' | 'tokens'> | null): string => (c?.costKnown ? costChip(c) : '')

// issuesOf are the issues of a finished milestone as cards: the merged ones, the newest
// first, and the rest, in the order of the plan.
export function issuesOf(m: AnyCard, rows: MilestoneIssueRow[]) {
  const all = rows.map((r) => {
    const card: MapCard = {
      id: `${m.id}/i${r.iid}`, kind: 'issue', parent: m.id, namespace: m.namespace, project: m.project, milestoneIID: m.iid, iid: r.iid, title: r.title, state: 'done',
      issueInfo: { state: r.state, mergeRequestIID: r.mergeRequestIID, mergedAt: r.mergedAt },
    }
    return { card, version: r.version ?? '', cost: knownCost(r.figures) }
  })
  const time = (c: MapCard) => Date.parse(c.issueInfo?.mergedAt ?? '') || 0
  const merged = (x: (typeof all)[number]) => x.card.issueInfo!.state === 'merged'
  return { merged: all.filter(merged).reverse().sort((a, b) => time(b.card) - time(a.card)), rest: all.filter((x) => !merged(x)) }
}

// Note is a line of the shelf that is no card: what it waits for, or why something is
// not there.
export type NoteKind = 'idle' | 'empty' | 'loading' | 'failed' | 'noHistory' | 'more'
export interface Note {
  says: NoteKind
  box: Box
}

// Shelf is what stands below the live cards. ended are the milestones that ended while
// one looks: they stand in the free row between what runs and the newest month.
export interface Shelf {
  cards: AnyCard[]
  ended: AnyCard[]
  // idle: nothing runs, which a line says in front of the shelf.
  idle: boolean
  state: 'loading' | 'failed' | 'known'
  history: boolean
  more: boolean
}
// notesOf are the lines around the shelf: above the free row, in it, and at the end. Where
// milestones that ended stand in the free row, a failure is said at the end: nothing moves
// for it.
export function notesOf(s: Shelf): { above?: NoteKind; free?: NoteKind; below?: NoteKind } {
  const empty = s.state === 'known' && !s.cards.length && !s.ended.length
  return {
    above: !s.idle ? undefined : empty && s.history ? 'empty' : 'idle',
    free: s.state === 'known' || s.ended.length ? undefined : s.state,
    below: s.state !== 'known' ? (s.ended.length ? s.state : undefined) : !s.history ? 'noHistory' : s.more ? 'more' : undefined,
  }
}

// frameOf is how wide the map of a project is, in its units, for a window with this free
// room in pixels: what runs takes the width, but not more than most of the height, so that
// the shelf shows below it. Without anything that runs a unit is a pixel.
export function frameOf(live: Box, room: { w: number; h: number }, { idle, tall }: { idle: boolean; tall: boolean }): number {
  if (idle) return Math.max(live.w, room.w)
  if (tall) return live.w
  const s = Math.min(1.25, Math.max(0.5, Math.min(room.w / live.w, (room.h * 0.62) / live.h)))
  return Math.max(live.w, room.w / s)
}

// without takes cards out of a layout, and the arrows from and to them, while the others
// stay where they are.
export function without(layout: Layout, gone: ReadonlySet<string>): Layout {
  if (!gone.size) return layout
  const keep = <T>(all: Map<string, T>) => new Map([...all].filter(([x]) => !gone.has(x)))
  return { ...layout, placed: keep(layout.placed), stands: keep(layout.stands), issues: keep(layout.issues), arrows: layout.arrows.filter((ends) => !ends.some((x) => gone.has(x))) }
}

// withShelf puts the shelf below the cards of a project. The frame then takes the free
// width of the window, so a line is as high in pixels as its text needs: rem is the
// reader's text size. Two lines stand side by side from 1100 px of free width.
const sideBySide = 1100
export function withShelf(layout: Layout, s: Shelf, { frame, free, rem }: { frame: number; free: number; rem: number }): Layout {
  const k = frame / Math.max(1, free)
  const placed = new Map(layout.placed)
  const notes: Note[] = []
  const { x } = layout.all
  const [line, gap] = [Math.max(target + 6, rem * 1.875) * k, 4 * k]
  // A line may run around a card, just below it.
  let y = layout.all.y + layout.all.h + 16 * k + clearance
  const put = (card: AnyCard, box: Box) => void (placed.has(card.id) || placed.set(card.id, { card, box, form: card.kind === 'month' ? 'month' : 'past', depth: 0, inside: null } satisfies Placed))
  // In a narrow window a sentence takes two rows.
  const high = free < rem * 30 ? line * 1.6 : line
  const note = (says: NoteKind | undefined, h = high) => {
    if (says) notes.push({ says, box: { x, y, w: frame, h } })
    return says ? h + gap : 0
  }
  const row = (cards: AnyCard[], columns: number) => {
    const w = (frame - (columns - 1) * gap * 2) / columns
    cards.forEach((c, i) => put(c, { x: x + (i % columns) * (w + gap * 2), y: y + Math.floor(i / columns) * (line + gap), w, h: line }))
    y += Math.ceil(cards.length / columns) * (line + gap)
  }
  const columns = free >= sideBySide ? 2 : 1
  const { above, free: inRow, below } = notesOf(s)
  y += note(above)
  // The free row is there also while nothing stands in it, so that nothing moves.
  note(inRow, line)
  if (s.ended.length) row(s.ended, Math.max(columns, s.ended.length))
  else y += line + gap
  for (let i = 0; i < s.cards.length; ) {
    const head = s.cards[i++]!
    row([head], 1)
    const from = i
    while (i < s.cards.length && s.cards[i]!.kind === 'past') i++
    row(s.cards.slice(from, i), columns)
    y += gap
  }
  y += note(below)
  return { ...layout, placed, notes, all: { ...layout.all, w: frame, h: y - layout.all.y } }
}

