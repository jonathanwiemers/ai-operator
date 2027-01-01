// What every card's face gets (MapCardView.vue), and what the faces share.
import type { InjectionKey } from 'vue'
import type { MapCard } from '../generated/views'
import type { Step } from './camera'
import type { CardText, Mark, Segment } from './describe'
import type { AnyCard } from './past'
import type { End } from './pages'
import type { Form } from './places'
import type { WorkSaid } from './workCard'

// Room is what a face was laid out for, in pixels; line is the height of a
// line of the map's text. It changes at a step and when the zoom rests.
export interface Room {
  w: number
  h: number
  line: number
  // phone: the map's sizes are one up there, see style.css.
  phone?: boolean
  // whole: it is the card one reads. Nothing it says is cut, however high it
  // gets: one drags to the rest.
  whole?: boolean
  // least is how high its place is then: the card is no lower.
  least?: number
}

export interface Face {
  card: MapCard
  text: CardText
  form: Form
  step: Step
  room: Room
  now: number
  // current: the card in the address.
  current: boolean
  // connected are the cards it has lines to, on the closest step.
  connected: { word: string; cards: MapCard[] }[]
  // of is the number of the issue of a merge request without a line to it.
  of?: string
  // agent works on this issue.
  agent?: MapCard
  // said is what the large card of an issue at work says.
  said?: WorkSaid
  // bar and head are a milestone's: its issues, and the height of its text.
  bar?: Segment[]
  head?: number
  // alone: a milestone too small to show the issues in it, so its text has all of
  // it.
  alone?: boolean
  // busy are the issues at work in a milestone: it names them while it is alone.
  busy?: MapCard[]
  // requirements are those of a draft.
  requirements?: MapCard[]
}

// ShelfFace is that of a line on the shelf of a project's map (past.ts).
export interface ShelfFace extends Omit<Face, 'card'> {
  card: AnyCard
}

// closeUp: the card has room for its facts and its links. A circle, a
// plan, a draft and a project show them a step before the others, and so does the card in
// view: a tile keeps its colour beside it. That one is known by its room before
// the address names it.
export const closeUp = (f: Pick<Face, 'step' | 'room' | 'form' | 'current'>) =>
  ((f.form !== 'mark' && f.form !== 'track') || f.current || f.room.whole) &&
  f.step > (f.current || f.room.whole || ['agent', 'plan', 'draft', 'project', 'lead'].includes(f.form) ? 2 : 3) && f.room.h >= f.room.line * 5.5

// lines is how many lines of text fit in a height that keeps some pixels for
// other things.
export const lines = (room: Room, taken = 0) => Math.max(0, Math.floor((room.h - taken) / room.line))

// footOf is what a card close up says below, a row each: its facts, then its
// links, as many as there is room for below the taken lines of text.
export function footOf(f: Pick<Face, 'text' | 'room' | 'connected'>, taken: number) {
  const rows = Math.max(0, Math.floor((lines(f.room, 24) - taken) / 2))
  const facts = f.text.facts.slice(0, rows)
  const linked = f.connected.slice(0, rows - facts.length)
  return { facts, linked, more: rows > facts.length + linked.length }
}

// unnamed: a project's tile is too small for its name. It is its seal then.
export const unnamed = (room: Room) => room.w < 40 || room.h < room.line * 0.88

// stateLook is the one table of the colours of a state
// (docs/contributing/live-map-design.md, "States"): the area of a tile or a seal
// (--fill), what stands on it (--ink), the edge of paper (--edge), its word and
// mark on paper (--word), and the light tint of that paper (--paper). An element
// with one of them, and what is in it, takes its colours from these.
const run = '[--fill:var(--map-run)] [--ink:var(--on-map-run)] [--edge:var(--map-run)] [--word:var(--tone-progress-fg)] [--paper:var(--map-run-paper)]'
const rest = '[--fill:var(--surface-3)] [--ink:var(--text-2)] [--edge:var(--border-strong)] [--word:var(--text-2)] [--paper:var(--map-rest-paper)]'
export const stateLook: Record<Mark, string> = {
  needs: '[--fill:var(--accent-2)] [--ink:var(--on-accent-2)] [--edge:var(--map-needs)] [--word:var(--map-needs-fg)] [--paper:var(--map-needs-paper)]',
  fail: '[--fill:var(--map-stuck)] [--ink:var(--on-map-stuck)] [--edge:var(--map-stuck)] [--word:var(--tone-danger-fg)] [--paper:var(--map-stuck-paper)]',
  run,
  slow: run,
  done: '[--fill:var(--tone-success-bg)] [--ink:var(--tone-success-fg)] [--edge:var(--border-strong)] [--word:var(--tone-success-fg)] [--paper:var(--map-done-paper)]',
  wait: rest,
  pause: rest,
  off: rest,
  idle: '[--fill:var(--map-ground)] [--ink:var(--text-2)] [--edge:var(--border-strong)] [--word:var(--text-2)] [--paper:var(--map-rest-paper)]',
}

// fitting is the first of some words, the longest first, that fits whole in px
// pixels, or none: a letter of the small type is less than 0.37 of a line wide.
export const fitting = (words: string[], px: number, line: number) => words.find((w) => w.length * line * 0.37 <= px) ?? ''

// A tile's name: its class, its size from the largest on a desktop and on a
// phone, and what a line of it takes of that.
const names = [
  ['text-map-sheet', 17, 16, 1.25],
  ['text-map-lead', 15, 16, 1.35],
  ['text-map-title', 14, 15, 1.3],
  ['text-meta leading-tight', 13, 13, 1.25],
] as const

// emsOf is how wide a text is in the page's font, at a size of 1.
const ems = new Map<string, number>()
let pen: CanvasRenderingContext2D | null
function emsOf(text: string): number {
  let w = ems.get(text)
  if (w === undefined) {
    if (!pen) {
      pen = document.createElement('canvas').getContext('2d')!
      pen.font = `500 15px ${getComputedStyle(document.body).fontFamily}`
    }
    // Notes with a time in them are new every minute.
    if (ems.size > 2000) ems.clear()
    ems.set(text, (w = pen.measureText(text).width / 15))
  }
  return w
}

// textWidth is how wide a text is in the size of the map's text, in pixels. A text in the
// small or the mono type is no wider.
export const textWidth = (text: string, { line }: Room) => (emsOf(text) * line) / 1.35

// tileText is how a tile sets its name and its note below the number: the
// largest name that fits whole on up to three lines and leaves the note one, or
// as many as it keeps, and then a note on all lines still free. Without such a
// name it is the smallest one, cut where the room ends. A note that changes all
// the time keeps one line, so the name does not change with it.
export function tileText(name: string, note: string, { w, h, line, phone }: Room, keeps = 1, wideOf = emsOf): { name: string; lines: number; note: number; large: boolean; air: number } {
  const wide = w - line * 1.3
  // The sizes in lines of the map's text, 12 px and on a phone 13.
  const unit = (phone ? 13 : 12) * 1.35
  const sizes = names.map(([look, desk, small, high]) => [look, (phone ? small : desk) / unit, ((phone ? small : desk) * high) / unit] as const)
  const rows = (text: string, size: number) => {
    const all = wideOf(text) * size * line * 1.02
    // Each line but the last ends before a word that does not fit.
    return all <= wide ? 1 : Math.ceil(all / Math.max(1, wide - size * line * 2))
  }
  // Without its padding, the gaps between its texts and its number. They grow
  // with it (air), so no name gets smaller in a larger tile. A low one has
  // padding only above.
  const air = Math.min(1, Math.max(0, (h / line - 4.27) / 2.5))
  const taken = 0.25 + air * 1.25
  const free = h / line - taken - (note ? 0.13 : 0) - 0.9
  const fits = (small: number, high: number) => {
    const wants = note ? Math.min(keeps, rows(note, small)) * high : 0
    return sizes.find(([, size, high]) => rows(name, size) <= 3 && rows(name, size) * high + wants <= free)
  }
  let at = fits(0.68, 0.89)
  // large: the note has the size of text, where that costs the name nothing,
  // else that of a detail.
  const large = h >= line * 5.5 && w >= 200 && !!at && at === fits(0.75, 1)
  const cut = !at
  at ??= sizes[3]!
  const [look, size, step] = at
  // A name that is cut leaves the note a line before it takes a third.
  const third = free - (note ? 0.89 : 0) >= step * 3
  const lines = cut ? Math.min(third ? 3 : 2, rows(name, size), Math.max(1, Math.floor(free / step))) : rows(name, size)
  return { name: look, lines, note: note ? Math.max(0, Math.floor((free - lines * step) / (large ? 1 : 0.89))) : 0, large, air }
}

// markSize is how large the diamond of a release without its text is, in lines
// of text: the arrows end at it.
export const markSize = 1.35

// rem is the reader's text size in pixels, 16 when it is not changed.
export const rem = () => parseFloat(getComputedStyle(document.documentElement).fontSize)

// bandHolds: the text a plan has on top of its drafts, w wide and head of that high, has
// room for a whole button in its first row: its edge, the space above it, the button
// (1.5 rem) and a little below. The drafts would cover the rest of a button that is cut.
export const bandHolds = (w: number, head: number, rem: number) => w * head >= 9 + 1.5 * rem

// needsIn is how many buttons of what needs an owner fit in a card close up,
// below its first row. One always does.
export const needsIn = (room: Room) => (room.whole ? 3 : Math.min(3, Math.max(1, Math.floor((room.h - room.line * 6.5) / (room.line * 2)))))

// hideCut takes what a paper cut off, which lies beside it where nobody sees
// it, out of the keyboard's way.
export function hideCut(paper: HTMLElement) {
  if (!paper.querySelector('a, button')) return
  for (const part of paper.children) (part as HTMLElement).inert = (part as HTMLElement).offsetLeft >= paper.clientWidth
}

// flyKey sends the camera to a card, also when the address names it already: a
// second press on a button while the camera is on its way.
export const flyKey = Symbol('fly') as InjectionKey<(id: string) => void>

// endKey is what a card opens at the end of the zoom (pages.ts), null for nothing.
export const endKey = Symbol('end') as InjectionKey<(card: AnyCard) => End | null>

// plainClick: with a key held a click opens a tab or a window, and this one
// stays.
export const plainClick = (e: MouseEvent) => !e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey

// Papers tells the canvas how high the papers are, see MapPaper.vue.
export interface Papers {
  add: (el: HTMLElement, id: string) => void
  drop: (el: HTMLElement, id: string) => void
}
export const papersKey = Symbol('papers') as InjectionKey<Papers>
