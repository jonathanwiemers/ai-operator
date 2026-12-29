import { onMounted, onUnmounted, reactive, ref, watch, type Ref } from 'vue'
import { session } from './api'
import { eventsURL, getMe, LoginRequiredError, NotFoundError } from './client'
import { activityReloadMs, changes, joinBurst, openingEvent, quietReconnectMs, reconnectAction, throttled, type StreamEvent } from './reconnect'
import { errorMessage } from './format'
import { sameKey, type ResourceKey } from './resourceKey'

// live tracks the server's event stream. Every burst of change events bumps
// version; views reload what they show when it changes. kinds are the kinds
// of the burst's events (project, task, research, plan, job), null when changes may
// have been missed. rail says whether the burst reloads the rail's lists: not
// on the stream's first opening (joinBurst in reconnect.ts). activity counts
// the bursts that say what a running agent does; they do not bump version.
// lists counts the reloads of the lists for them, at most one in 30 seconds:
// this is the one place that throttles them.
export const live = reactive({
  connected: false,
  version: 0,
  activity: 0,
  lists: 0,
  kinds: null as string[] | null,
  rail: false,
})

const lists = throttled(activityReloadMs, () => live.lists++)

let source: EventSource | null = null
let bumpTimer: number | undefined
let pending: StreamEvent[] = []
let retryTimer: number | undefined
let retryDelay = 2000
// downTimer shows the stream as disconnected once it has been down for
// quietReconnectMs; an open clears it.
let downTimer: number | undefined
let opened = false
// failed: the stream had an error since the app connected it.
let failed = false
let lastQuickAt = -Infinity

export function connectEvents(): void {
  if (source) return
  window.clearTimeout(retryTimer)
  const es = new EventSource(eventsURL())
  source = es
  es.addEventListener('open', () => {
    bump(openingEvent(failed))
    window.clearTimeout(downTimer)
    downTimer = undefined
    live.connected = true
    opened = true
    retryDelay = 2000
  })
  es.addEventListener('change', (e) => bump(eventKind(e)))
  es.addEventListener('error', () => {
    failed = true
    downTimer ??= window.setTimeout(() => (live.connected = false), quietReconnectMs)
    // The server ends the stream at the session's expiry; the first error
    // after an open reconnects at once, and the reconnect renews. Otherwise
    // EventSource retries network errors by itself, but gives up on any
    // non-200 answer (an expired login, a restarting pod behind the
    // Gateway). Only a 401 ends it for good; anything else is retried.
    const action = reconnectAction(opened, es.readyState === EventSource.CLOSED, lastQuickAt, Date.now())
    opened = false
    if (action === 'browser') return
    es.close()
    source = null
    if (action === 'now') {
      lastQuickAt = Date.now()
      return connectEvents()
    }
    getMe().then(scheduleRetry, (e) => {
      if (!(e instanceof LoginRequiredError)) scheduleRetry()
    })
  })
}

function scheduleRetry(): void {
  window.clearTimeout(retryTimer)
  retryTimer = window.setTimeout(connectEvents, retryDelay)
  retryDelay = Math.min(retryDelay * 2, 60000)
}

export function disconnectEvents(): void {
  window.clearTimeout(retryTimer)
  window.clearTimeout(downTimer)
  downTimer = undefined
  source?.close()
  source = null
  failed = false
  live.connected = false
}

function eventKind(e: MessageEvent): string | null {
  try {
    return (JSON.parse(e.data) as { kind?: string }).kind ?? null
  } catch {
    return null
  }
}

// bump coalesces bursts of events (a run writes its status step by step);
// null stands for every kind.
function bump(event: StreamEvent): void {
  pending.push(event)
  window.clearTimeout(bumpTimer)
  bumpTimer = window.setTimeout(() => {
    const events = changes(pending)
    const activity = events.length < pending.length
    if (activity) live.activity++
    pending = []
    if (events.length) {
      Object.assign(live, joinBurst(events))
      live.version++
    }
    // A change of a task or project reloads the lists anyway.
    if (events.length && (!live.kinds || live.kinds.some((k) => k === 'project' || k === 'task'))) lists.ran()
    else if (activity) lists.hit()
  }, 400)
}

// reloadViews reloads what shows kind, the rail's Inbox count too, after a
// change the event stream does not report: one that is only in the database.
export function reloadViews(kind: string): void {
  bump(kind)
}

// useResource loads now, when its key changes, and on every change event, or
// with kinds only on events of those kinds. The key holds what the load
// reads: a string, number or boolean, or a flat array of them (resourceKey.ts);
// null loads nothing and leaves data null. Keys are compared by value, so a
// getter that runs again with an equal key loads nothing again; a different
// key clears data and shows loading. A live event reloads with the current
// key and keeps data until the answer arrives. activity: it shows what the
// running agent does and loads for that too, a list ('lists') at most every
// 30 seconds.
export function useResource<T, const K extends ResourceKey = ResourceKey>(
  key: () => K | null,
  loader: (key: K) => Promise<T>,
  kinds?: string[],
  activity: boolean | 'lists' = false,
): Resource<T> {
  const data = ref<T | null>(null) as Ref<T | null>
  const error = ref<string | null>(null)
  const notFound = ref(false)
  const loading = ref(true)
  let seq = 0

  async function load() {
    const mine = ++seq
    const k = key()
    // A null key loads nothing (a resource that does not exist yet).
    if (k === null) {
      data.value = null
      error.value = null
      notFound.value = false
      loading.value = false
      return
    }
    try {
      const v = await loader(k)
      if (mine !== seq) return
      data.value = v
      error.value = null
      notFound.value = false
    } catch (e) {
      if (mine !== seq || e instanceof LoginRequiredError) return
      if (e instanceof NotFoundError) {
        notFound.value = true
        data.value = null
        error.value = null
      } else {
        error.value = errorMessage(e)
      }
    } finally {
      if (mine === seq) loading.value = false
    }
  }

  watch(key, (k, old) => {
    if (sameKey(k, old)) return
    loading.value = true
    data.value = null
    void load()
  })
  watch(
    () => [live.version, activity === 'lists' ? live.lists : activity ? live.activity : 0],
    ([version], [was]) => {
      if (session.loginRequired) return
      if (version === was || !kinds || !live.kinds || live.kinds.some((k) => kinds.includes(k))) void load()
    },
  )
  onMounted(load)
  return { data, error, notFound, loading, reload: load }
}

interface Resource<T> {
  data: Ref<T | null>
  error: Ref<string | null>
  notFound: Ref<boolean>
  loading: Ref<boolean>
  reload: () => Promise<void>
}

// now is the current time, updated every 15 seconds for relative times.
const now = ref(Date.now())
let nowUsers = 0
let nowTimer: number | undefined

export function useNow(): Ref<number> {
  onMounted(() => {
    if (nowUsers++ === 0) {
      now.value = Date.now()
      nowTimer = window.setInterval(() => (now.value = Date.now()), 15000)
    }
  })
  onUnmounted(() => {
    if (--nowUsers === 0) window.clearInterval(nowTimer)
  })
  return now
}
