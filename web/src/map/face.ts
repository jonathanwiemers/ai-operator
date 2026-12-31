// What every card's face gets (MapCardView.vue), and what the faces share.
import type { InjectionKey } from 'vue'
import type { MapCard } from '../generated/views'
import type { Step } from './camera'
import type { CardText, Mark, Segment } from './describe'
import type { Form } from './places'

// Room is what a face was laid out for, in pixels; line is the height of a
// line of the map's text. It changes at a step and when the zoom rests.
export interface Room {
  w: number
  h: number
  line: number
  // whole: it is the card one reads. Nothing it says is cut, however high it
  // gets: one drags to the rest.
  whole?: boolean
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
  // bar and head are a milestone's: its issues, and the height of its text.
  bar?: Segment[]
  head?: number
  // alone: a milestone too small to show the issues in it, so its text has all of
  // it.
  alone?: boolean
}

// closeUp: the card has room for its facts and its links. A circle, a
// plan and a project show them a step before the others, and so does the card in
// view: a tile keeps its colour beside it. That one is known by its room before
// the address names it.
export const closeUp = (f: Pick<Face, 'step' | 'room' | 'form' | 'current'>) =>
  ((f.form !== 'mark' && f.form !== 'track') || f.current || f.room.whole) &&
  f.step > (f.current || f.room.whole || ['agent', 'plan', 'project', 'lead'].includes(f.form) ? 2 : 3) && f.room.h >= f.room.line * 5.5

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

// unnamed: a project's tile is too small for its name. It has no colour then.
export const unnamed = (room: Room) => room.w < 40 || room.h < room.line * 0.88

// markText is the colour of a state's sign and word on paper, in a card and in
// the panel.
export const markText: Record<Mark, string> = { needs: 'text-(--tone-warning-fg)', run: 'text-(--tone-progress-fg)', done: 'text-(--tone-success-fg)', fail: 'text-(--tone-danger-fg)', pause: 'text-(--text-2)', off: 'text-(--text-2)', wait: 'text-(--text-2)' }

// fitting is the first of some words, the longest first, that fits whole in px
// pixels, or none: a letter of the small type is less than 0.37 of a line wide.
export const fitting = (words: string[], px: number, line: number) => words.find((w) => w.length * line * 0.37 <= px) ?? ''

// A tile's text: the classes and the size of its name, from the largest, and
// what a line of it takes, both in lines of the map's text.
const names = [
  ['text-map-sheet', 1.05, 1.32],
  ['text-map-lead', 0.93, 1.25],
  ['text-map-title', 0.87, 1.13],
  ['text-meta leading-tight', 0.81, 1.02],
] as const

// emsOf is how wide a text is in the page's font, at a size of 1.
const ems = new Map<string, number>()
let pen: CanvasRenderingContext2D | null
function emsOf(text: string): number {
  let w = ems.get(text)
  if (w === undefined) {
    if (!pen) {
      pen = document.createElement('canvas').getContext('2d')!
      pen.font = `500 100px ${getComputedStyle(document.body).fontFamily}`
    }
    // Notes with a time in them are new every minute.
    if (ems.size > 2000) ems.clear()
    ems.set(text, (w = pen.measureText(text).width / 100))
  }
  return w
}

// tileText is how a tile sets its name and its note below the number: the
// largest name that fits whole on up to three lines and leaves the note the
// lines it needs, at most two of them, and then a note on all lines still free.
// Without such a name it is the smallest one, cut after two lines.
export function tileText(name: string, note: string, { w, h, line }: Room, wideOf = emsOf): { name: string; lines: number; note: number; large: boolean } {
  const wide = w - 22
  const rows = (text: string, size: number) => {
    const all = wideOf(text) * size * line * 1.02
    // Each line but the last ends before a word that does not fit.
    return all <= wide ? 1 : Math.ceil(all / Math.max(1, wide - size * line * 2))
  }
  // Without its padding, the gaps between its texts and its number. A low one
  // has padding only above.
  const taken = h - 6 < line * 3.9 ? 4 : h - 6 < line * 4.9 ? 12 : 24
  const free = (h - taken - (note ? 2 : 0)) / line - 0.9
  // large: the note has the size of text, else that of a detail.
  const large = h >= line * 5.5 && w >= 200
  const [small, high] = large ? [0.75, 1] : [0.68, 0.89]
  const wants = note ? Math.min(2, rows(note, small)) * high : 0
  const at = names.find(([, size, high]) => rows(name, size) <= 3 && rows(name, size) * high + wants <= free)
  const [look, em, step] = at ?? names[3]
  const lines = at ? rows(name, em) : Math.min(2, rows(name, em), Math.max(1, Math.floor((free + 0.12) / step)))
  return { name: look, lines, note: note ? Math.max(0, Math.floor((free - lines * step) / high)) : 0, large }
}

// rem is the reader's text size in pixels, 16 when it is not changed.
export const rem = () => parseFloat(getComputedStyle(document.documentElement).fontSize)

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

// plainClick: with a key held a click opens a tab or a window, and this one
// stays.
export const plainClick = (e: MouseEvent) => !e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey

// Papers tells the canvas how high the papers are, see MapPaper.vue.
export interface Papers {
  add: (el: HTMLElement, id: string) => void
  drop: (el: HTMLElement, id: string) => void
}
export const papersKey = Symbol('papers') as InjectionKey<Papers>
