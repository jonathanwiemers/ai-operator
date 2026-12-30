// What the live map's panel is about. It is kept above MapPanelBody, which goes
// away when the panel closes and when the window crosses 1180 px
// (docs/specs/desk-live-map.spec.md, decision 13).
import { ref, shallowReactive, shallowRef, type Ref, type ShallowRef } from 'vue'
import type { Reader, Subject } from './readers'

// Opened is the card the panel was last opened on, and where the focus goes.
export type Focus = '' | 'panel' | 'box'
export interface Opened {
  id: string | null
  focus: Focus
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

// focusBox gives el the focus. Only the panel scrolls to it, not the page while
// the sheet slides in.
export function focusBox(el: HTMLElement) {
  el.focus({ preventScroll: true })
  const scroller = el.closest('[data-scroll]')
  const below = scroller ? el.getBoundingClientRect().bottom + 96 - scroller.getBoundingClientRect().bottom : 0
  if (scroller && below > 0) scroller.scrollTop += below
}
