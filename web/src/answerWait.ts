import { duration } from './format.ts'

// waitForAnswer follows a chat message sent to a pilot until its answer is
// there: it refreshes every 5 s (not while the page is hidden) and calls
// onAnswer with what find returns, for at most 5 minutes. onEnd runs once
// when the wait ends, by the answer, the time limit or the returned stop.
// The Loose issues tab's conversation with the queue's pilot uses it; the
// milestone Cockpit has its own (useCockpitStream's expectAnswer).
export const answerPollMs = 5000
export const answerMaxMs = 5 * 60_000

export function waitForAnswer<T>(opts: {
  refresh: () => Promise<unknown>
  find: () => T | undefined
  onAnswer?: (answer: T) => void
  onEnd?: () => void
}): () => void {
  const until = Date.now() + answerMaxMs
  let done = false
  const stop = () => {
    if (done) return
    done = true
    clearInterval(timer)
    opts.onEnd?.()
  }
  const timer = setInterval(async () => {
    if (Date.now() > until) return stop()
    if (typeof document === 'undefined' || document.visibilityState !== 'hidden') {
      try {
        await opts.refresh()
      } catch {
        /* the next tick tries again */
      }
    }
    if (done) return
    const answer = opts.find()
    if (answer === undefined) return
    stop()
    opts.onAnswer?.(answer)
  }, answerPollMs)
  return stop
}

// chatReply is the reply to the chat message id among messages: the one
// whose replyTo is id.
export function chatReply<M extends { replyTo?: number }>(messages: readonly M[], id: number): M | undefined {
  return messages.find((m) => m.replyTo === id)
}

// answerCountdown says when the operator takes the recommended answer of a
// question nobody answered: "The operator answers in 1 h 59 min", and once
// the time has come that it does so now. Empty without a time.
export function answerCountdown(answerAt: string | undefined, now: number): string {
  const at = Date.parse(answerAt ?? '')
  if (Number.isNaN(at)) return ''
  return at <= now ? 'The operator answers now' : `The operator answers in ${duration(at - now)}`
}
