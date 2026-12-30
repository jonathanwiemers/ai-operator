// What the live map's panel is about. It is kept above MapPanelBody, which goes
// away when the panel closes and when the window crosses 1180 px
// (docs/specs/desk-live-map.spec.md, decision 13).
import { ref, shallowReactive, shallowRef, type Ref, type ShallowRef } from 'vue'
import type { Reader, Subject } from './readers'

// Opened is the card the panel was last opened on, and where the focus goes;
// need is the key of the Inbox item one clicked in the card.
export type Focus = '' | 'panel' | 'box'
export interface Opened {
  id: string | null
  focus: Focus
  need?: string
}

// Place is where the focus is: in the text box, in the box of a question, or
// elsewhere in the panel.
export type Place = '' | 'panel' | 'talk' | 'answer'

export interface PanelState {
  // opened is the opening the rest belongs to.
  opened: Opened | null
  shown: Ref<string | null>
  subject: ShallowRef<Subject | null>
  reader: ShallowRef<Reader | null>
  // picked is the reader chosen in To:, talk whether the text box was opened
  // beside a question.
  picked: Ref<string>
  talk: Ref<boolean>
  // answers are the boxes of the questions shown.
  answers: Set<string>
  // focus is where the focus was, prompt the question it was in.
  focus: Place
  prompt: string
}
export const newPanelState = (): PanelState => ({
  opened: null,
  shown: ref(null),
  subject: shallowRef(null),
  reader: shallowRef(null),
  picked: ref(''),
  talk: ref(false),
  answers: shallowReactive(new Set<string>()),
  focus: '',
  prompt: '',
})

// What the cards sent from the panel (AnswerHost), as long as the page.
const sent = new Map<string, unknown>()
export function keptSend<T>(key: string, make: () => T): T {
  if (!sent.has(key)) sent.set(key, make())
  return sent.get(key) as T
}

// scrollerOf is what el scrolls in: the panel's body, or in a low window the
// whole panel.
function scrollerOf(el: Element) {
  let e = el.parentElement
  while (e && !/auto|scroll/.test(getComputedStyle(e).overflowY)) e = e.parentElement
  return e
}

// focusBox gives el the focus. Only the panel scrolls to it, not the page while
// the sheet slides in.
export function focusBox(el: HTMLElement) {
  el.focus({ preventScroll: true })
  showBox(el)
}

// showBox scrolls the panel to the box el: down to have its Send in view too,
// which stands lower with large text, but never so far that the box itself
// goes; up when one had read on below it. typing: only when both fit, since the
// browser keeps the line one writes in view.
export function showBox(el: Element, typing = false) {
  const scroller = scrollerOf(el)
  if (!scroller) return
  const [box, all] = [el.getBoundingClientRect(), scroller.getBoundingClientRect()]
  // Connect GitLab may stand in its place, a link.
  const buttons = el.closest('form,.composer')?.querySelectorAll('button,a') ?? []
  const end = Math.max(box.bottom, ...[...buttons].map((b) => b.getBoundingClientRect().bottom))
  if (typing && end + 16 - box.top > all.height) return
  scroller.scrollTop += Math.min(Math.max(0, end + 8 - all.bottom), box.top - 8 - all.top)
}

// intoView brings el to the top of the panel, unless all of it is in view.
export function intoView(el: HTMLElement) {
  const scroller = scrollerOf(el)
  if (!scroller) return
  const [box, all] = [el.getBoundingClientRect(), scroller.getBoundingClientRect()]
  if (box.top < all.top || box.bottom > all.bottom) scroller.scrollTop += box.top - 12 - all.top
}
