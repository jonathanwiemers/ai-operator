import type { InjectionKey } from 'vue'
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
}
export const answerHost: InjectionKey<AnswerHost> = Symbol('answerHost')
