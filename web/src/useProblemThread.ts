import { computed, ref, watch } from 'vue'
import { chatWithPrefix } from './chatState.ts'
import { withAnswer, type AnswerEvent, type LocalAnswer } from './problemThread.ts'
import type { ProblemThread, StreamEvent } from './types'

// The Vue part shared by a problem's threads (a milestone's problem page,
// a queue problem card's History): loading the thread, the Show older
// pages, live reloads, the owner's local answers, and the text box that
// writes to the pilot prefixed "problem: #N". Rendering stays in each
// component. The API calls come in as functions, so tests run without a
// server.

// ProblemThreadOptions: version changes on the Desk's live events (a
// reload follows while active() holds); errorText turns a failure into a
// line.
export interface ProblemThreadOptions {
  version: () => unknown
  active?: () => boolean
  errorText: (e: unknown) => string
}

export function useProblemThread(load: (before?: string) => Promise<ProblemThread>, opts: ProblemThreadOptions) {
  const thread = ref<ProblemThread | null>(null)
  const failed = ref('')
  // older: the pages loaded with Show older (newest first, like the API).
  const older = ref<StreamEvent[]>([])
  const olderCursor = ref<string | undefined>()
  const loadingOlder = ref(false)
  const locals = ref<LocalAnswer[]>([])
  // seq orders the first-page loads; gen changes with reset, so a page of
  // the problem before is dropped.
  let seq = 0
  let gen = 0

  // reload loads the first page again; the cursor stays on the older pages
  // once one is loaded.
  async function reload() {
    const mine = ++seq
    try {
      const t = await load()
      if (mine !== seq) return
      thread.value = t
      failed.value = ''
      if (!older.value.length) olderCursor.value = t.older
    } catch (e) {
      if (mine === seq) failed.value = opts.errorText(e)
    }
  }

  async function loadOlder() {
    const before = olderCursor.value
    if (!before || loadingOlder.value) return
    loadingOlder.value = true
    const mine = gen
    try {
      const t = await load(before)
      if (mine !== gen) return
      older.value = [...older.value, ...t.events]
      olderCursor.value = t.older
    } catch (e) {
      if (mine === gen) failed.value = opts.errorText(e)
    } finally {
      loadingOlder.value = false
    }
  }

  // reset forgets the thread (another problem); the caller loads again.
  function reset() {
    seq++
    gen++
    thread.value = null
    older.value = []
    olderCursor.value = undefined
    locals.value = []
    failed.value = ''
  }

  watch(opts.version, () => {
    if (!opts.active || opts.active()) void reload()
  })

  // events: the first page and the older ones, newest first, each once.
  const events = computed(() => {
    const seen = new Set<string>()
    const out: StreamEvent[] = []
    for (const e of [...(thread.value?.events ?? []), ...older.value]) {
      const k = `${e.kind}:${e.id}`
      if (seen.has(k)) continue
      seen.add(k)
      out.push(e)
    }
    return out
  })

  function onAnswer(e: AnswerEvent) {
    locals.value = withAnswer(locals.value, e, Date.now())
  }

  return { thread, failed, olderCursor, loadingOlder, events, locals, reload, loadOlder, reset, onAnswer }
}

// ProblemPost sends one chat message to a task (postTaskChat).
export type ProblemPost = (task: string, msg: { body: string; clientKey: string; kind: 'message' }) => Promise<unknown>

// useProblemSend is a thread's text box: text goes to the pilot task as
// "<prefix>\n\n<text>", shown at once as a local answer (onAnswer) that is
// sending, then sent or failed.
export function useProblemSend(
  target: () => { task?: string; prefix: string },
  send: ProblemPost,
  errorText: (e: unknown) => string,
  onAnswer: (e: AnswerEvent) => void,
) {
  const draft = ref('')
  const busy = ref(false)
  const chatError = ref('')
  async function submit(text: string) {
    const { task, prefix } = target()
    if (!task || busy.value) return
    busy.value = true
    chatError.value = ''
    const shown = { id: crypto.randomUUID(), label: text, task }
    onAnswer({ ...shown, send: 'sending' })
    try {
      await send(task, { body: chatWithPrefix(text, prefix), clientKey: shown.id, kind: 'message' })
      draft.value = ''
      onAnswer({ ...shown, send: 'sent' })
    } catch (e) {
      chatError.value = errorText(e)
      onAnswer({ ...shown, send: 'failed', error: chatError.value })
    } finally {
      busy.value = false
    }
  }
  return { draft, busy, chatError, submit }
}
