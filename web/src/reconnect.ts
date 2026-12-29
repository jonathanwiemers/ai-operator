// Streams end at the session's short expiry and renew on reconnect, so a
// reconnect that comes back quickly is not shown as a lost connection.

// quietReconnectMs is how long a stream may be down before the Desk shows it.
export const quietReconnectMs = 5000

// quickReconnectEveryMs limits immediate reconnects, so a server that ends
// every stream at once falls back to the browser's retry and the backoff.
export const quickReconnectEveryMs = 60000

// reconnectAction says what follows an event stream error: 'now' reopens at
// once (the first error after an open), 'browser' leaves it to the
// EventSource's own retry, 'backoff' retries later (the source has given up).
export function reconnectAction(
  openedSinceError: boolean,
  closed: boolean,
  lastQuickAt: number,
  now: number,
): 'now' | 'browser' | 'backoff' {
  if (openedSinceError && now - lastQuickAt >= quickReconnectEveryMs) return 'now'
  return closed ? 'backoff' : 'browser'
}

// firstOpening stands for the first opening of a stream in a burst; a kind
// is a change event of it, null everything (changes may have been missed).
const firstOpening = 'open'
export type StreamEvent = string | null

// openingEvent is what an opening asks for. The first one, without an error
// before it, comes right after the app has loaded the rail. One after an
// error is a reconnect: changes may have been missed since that load.
export function openingEvent(failedBefore: boolean): StreamEvent {
  return failedBefore ? null : firstOpening
}

const railKinds: StreamEvent[] = [null, 'project', 'task', 'research', 'plan']

// joinBurst joins the events of one burst: the kinds the views reload for
// (null for all, also on the first opening), and whether the rail's lists
// reload, which the first opening alone does not ask for.
export function joinBurst(events: StreamEvent[]): { kinds: string[] | null; rail: boolean } {
  const all = events.some((e) => e === null || e === firstOpening)
  return {
    kinds: all ? null : [...new Set(events as string[])],
    rail: events.some((e) => railKinds.includes(e)),
  }
}

// changes are the events of a burst without those of kind activity: only what
// the agent of a running task does changed, several times a minute. The views
// that show it load for them, nothing else (live.activity).
export function changes(events: StreamEvent[]): StreamEvent[] {
  return events.filter((e) => e !== 'activity')
}

// activityReloadMs: the lists and the sidebar reload at most this often for
// events of kind activity.
export const activityReloadMs = 30_000

// throttled runs run on hit, at most once in ms: what comes earlier is joined
// into one trailing run, so the last change is not lost. ran says that
// everything has just been reloaded for another reason.
export function throttled(ms: number, run: () => void): { hit: () => void; ran: () => void } {
  let last = -Infinity
  let timer: ReturnType<typeof setTimeout> | undefined
  const ran = () => {
    clearTimeout(timer)
    timer = undefined
    last = Date.now()
  }
  const fire = () => {
    ran()
    run()
  }
  return {
    hit() {
      if (timer !== undefined) return
      const wait = last + ms - Date.now()
      if (wait <= 0) fire()
      else timer = setTimeout(fire, wait)
    },
    ran,
  }
}

// isRenewalEnd says whether a transcript stream's end reason only means the
// session needs renewing, which the reopened stream does.
export function isRenewalEnd(reason: string | undefined): boolean {
  return reason === 'session expired'
}
