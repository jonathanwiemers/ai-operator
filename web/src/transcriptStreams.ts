// The open streams of live transcripts. Whoever reads the same run shares one
// EventSource, since a user may have only 20 and each one replays the run from its
// start: the first reader opens it, the last one closes it. useTranscript.ts is how a
// component reads. No DOM here: node tests it.
import { shallowReactive } from 'vue'
import { isRenewalEnd } from './reconnect.ts'
import type { TranscriptEntry } from './types'

// TranscriptOf names a run. Pods are named like their task, so run marks a new run
// in the same-named pod. Without a pod there is nothing to open.
export interface TranscriptOf {
  namespace: string
  name: string
  task: string
  pod?: string
  run?: string
}
export const transcriptKey = (of: TranscriptOf) => `${of.namespace}/${of.name}/${of.task}#${of.pod ?? ''}#${of.run ?? ''}`

// TranscriptStream is what its readers show. entries is a new array for every change.
export interface TranscriptStream {
  entries: TranscriptEntry[]
  state: 'idle' | 'live' | 'ended' | 'error'
  endReason: string
}

// maxEntries keeps a long run from growing the page without bound.
export const maxEntries = 3000
// graceMs is how long a stream without readers stays open: from the card of an issue
// to its page one reader goes and the next one comes.
export const graceMs = 250
// retryMs is how long after 'pod not available' it is opened again for a reader that
// asks for it, twice as long each time up to retryMostMs: a pod has its name before
// its logs can be read.
export const retryMs = 2000
export const retryMostMs = 30_000
const unavailable = 'pod not available'

interface Source {
  addEventListener(type: string, listener: (ev: Event) => void): void
  close(): void
}

export interface TranscriptReader {
  stream: TranscriptStream
  // reconnect opens the stream anew, for all its readers.
  reconnect(): void
  leave(): void
}

interface Held {
  stream: TranscriptStream
  readers: number
  // opened: it was opened once, so a further reader waits for nothing.
  opened: boolean
  open(): void
  close(): void
  // retries say for each reader that asked whether it still wants another try.
  retries: Set<() => boolean>
  retrySoon(): void
  closing?: ReturnType<typeof setTimeout>
}

// transcriptStreams are the streams that connect opens.
export function transcriptStreams(connect: (of: TranscriptOf) => Source) {
  const all = new Map<string, Held>()

  function hold(of: TranscriptOf): Held {
    const stream = shallowReactive<TranscriptStream>({ entries: [], state: 'idle', endReason: '' })
    let source: Source | null = null
    let timer: ReturnType<typeof setTimeout> | undefined
    let wait = retryMs
    const close = () => {
      clearTimeout(timer)
      timer = undefined
      source?.close()
      source = null
    }
    const wanted = () => stream.state === 'ended' && stream.endReason === unavailable && [...retries].some((r) => r())
    function retrySoon() {
      if (timer !== undefined || source || !wanted()) return
      timer = setTimeout(() => {
        timer = undefined
        if (wanted()) connectNow()
      }, wait)
      wait = Math.min(wait * 2, retryMostMs)
    }
    function open() {
      close()
      held.opened = true
      wait = retryMs
      Object.assign(stream, { entries: [], endReason: '', state: of.pod ? 'live' : 'idle' })
      if (of.pod) connectNow()
    }
    // A further try says that the pod is not available until the first line comes, so
    // the words do not change with every try.
    function connectNow() {
      const es = connect(of)
      source = es
      es.addEventListener('entry', (ev) => {
        if (source !== es) return
        if (stream.state !== 'live') Object.assign(stream, { state: 'live', endReason: '' })
        stream.entries = [...stream.entries, JSON.parse((ev as MessageEvent).data) as TranscriptEntry]
        // A change of its own: a reader sees the new entry come before the oldest goes.
        if (stream.entries.length > maxEntries) stream.entries = stream.entries.slice(-maxEntries)
      })
      es.addEventListener('end', (ev) => {
        if (source !== es) return
        const { reason } = JSON.parse((ev as MessageEvent).data) as { reason?: string }
        // The stream ends at the session's expiry; the reopened one renews it
        // and replays the log from its start.
        if (isRenewalEnd(reason)) return open()
        stream.endReason = reason ?? ''
        stream.state = 'ended'
        close()
        retrySoon()
      })
      es.addEventListener('error', () => {
        // The server ends the stream with an end event; anything else is an
        // error (no access, the UI restarting). No automatic reconnect.
        if (source !== es) return
        stream.state = 'error'
        close()
      })
    }
    const retries = new Set<() => boolean>()
    const held: Held = { stream, readers: 0, opened: false, open, close, retries, retrySoon }
    return held
  }

  // read makes one a reader of a run. With a delay a stream that is not open yet opens
  // only after it, so leaving before that opens nothing. While retry says so, one that
  // ended since the pod is not available is opened again.
  return function read(of: TranscriptOf, delay = 0, retry?: () => boolean): TranscriptReader {
    const key = transcriptKey(of)
    const held = all.get(key) ?? hold(of)
    all.set(key, held)
    clearTimeout(held.closing)
    held.readers++
    // Of its own, since two readers may give the same function.
    const again = retry && (() => retry())
    if (again) held.retries.add(again)
    held.retrySoon()
    let waits: ReturnType<typeof setTimeout> | undefined
    const first = () => held.opened || held.open()
    if (delay) waits = setTimeout(first, delay)
    else first()
    let left = false
    return {
      stream: held.stream,
      reconnect: held.open,
      leave() {
        if (left) return
        left = true
        clearTimeout(waits)
        if (again) held.retries.delete(again)
        if (--held.readers) return
        const end = () => {
          held.close()
          all.delete(key)
        }
        if (held.opened) held.closing = setTimeout(end, graceMs)
        else end()
      },
    }
  }
}
