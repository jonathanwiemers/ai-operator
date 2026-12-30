import { getMe, LoginRequiredError } from './client'
import { quietReconnectMs, reconnectAction } from './reconnect'

// eventStream keeps one server-sent event stream of the Desk open and returns
// the function that ends it. on has a handler per event name; opened runs at
// every opening, failed says whether an error came before it. down runs once
// the stream has been lost for quietReconnectMs.
export function eventStream(
  url: string,
  h: { on: Record<string, (e: MessageEvent) => void>; opened: (failed: boolean) => void; down: () => void },
): () => void {
  let source: EventSource | null = null
  let retryTimer: number | undefined
  let retryDelay = 2000
  let downTimer: number | undefined
  let openedSinceError = false
  let failed = false
  let ended = false
  let lastQuickAt = -Infinity

  function connect(): void {
    if (ended) return
    const es = new EventSource(url)
    source = es
    es.addEventListener('open', () => {
      h.opened(failed)
      window.clearTimeout(downTimer)
      downTimer = undefined
      openedSinceError = true
      retryDelay = 2000
    })
    for (const [name, run] of Object.entries(h.on)) es.addEventListener(name, run)
    es.addEventListener('error', () => {
      failed = true
      downTimer ??= window.setTimeout(h.down, quietReconnectMs)
      // The server ends the stream at the session's expiry; the first error
      // after an open reconnects at once, and the reconnect renews. Otherwise
      // EventSource retries network errors by itself, but gives up on any
      // non-200 answer (an expired login, a restarting pod behind the
      // Gateway). Only a 401 ends it for good; anything else is retried.
      const action = reconnectAction(openedSinceError, es.readyState === EventSource.CLOSED, lastQuickAt, Date.now())
      openedSinceError = false
      if (action === 'browser') return
      es.close()
      source = null
      if (action === 'now') {
        lastQuickAt = Date.now()
        return connect()
      }
      getMe().then(retry, (e) => {
        if (!(e instanceof LoginRequiredError)) retry()
      })
    })
  }

  function retry(): void {
    window.clearTimeout(retryTimer)
    if (ended) return
    retryTimer = window.setTimeout(connect, retryDelay)
    retryDelay = Math.min(retryDelay * 2, 60000)
  }

  connect()
  return () => {
    ended = true
    window.clearTimeout(retryTimer)
    window.clearTimeout(downTimer)
    source?.close()
    source = null
  }
}
