import { inject, ref, type InjectionKey, type Ref } from 'vue'
import type { CommandAnswer } from './pauseCard'
import type { PromptView } from './types'

// AnswerHost is a place that shows question and pause cards while they come and
// go under the owner's hands, the live map's panel. A page has none, and its
// cards are as they were. With one, a card sends nothing more until the
// operator has taken what was sent.
export interface AnswerHost {
  // draft keeps the answer one writes to a question.
  draft: (prompt: PromptView) => { text: string }
  // closed is why nobody can answer here, '' without a reason of its own.
  closed: () => string
  // asks: a card has a question one can answer now; null while it loads, false
  // when it has none any more or goes away.
  asks: (card: symbol, can: boolean | null) => void
  // kept is what make made for key the first time: it outlives the card, for as
  // long as the page. So key names what is answered, not only where: a later
  // pause of the same issue has its own.
  kept: <T>(key: string, make: () => T) => T
}
export const answerHost: InjectionKey<AnswerHost> = Symbol('answerHost')

// SendState is what a card sent (sending names it while the post is in flight),
// what the operator made of it, and the message no answer came for (unsent).
export interface SendState<S, K> {
  sending: Ref<K>
  error: Ref<string>
  sent: Ref<S | null>
  answer: Ref<CommandAnswer>
  label: Ref<string>
  unsent: { task: string; body: string; clientKey: string } | null
}

// useSendState is a card's own, or with a host the one of its key, so a card
// that comes back is still waiting for what it sent. Once the operator took
// that, the card starts anew.
export function useSendState<S, K>(key: string, idle: K): SendState<S, K> {
  const make = () => ({ sending: ref(idle), error: ref(''), sent: ref(null), answer: ref({ state: 'pending' }), label: ref(''), unsent: null }) as SendState<S, K>
  const state = (key && inject(answerHost, null)?.kept(key, make)) || make()
  if (state.answer.value.state === 'answered') {
    state.sent.value = null
    state.answer.value = { state: 'pending' }
  }
  return state
}
