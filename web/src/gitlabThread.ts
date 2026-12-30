import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { getGitLabStatus, LoginRequiredError } from './client'
import { errorMessage } from './format'
import type { ThreadResponse } from './generated/views'
import { fromGitLabNotes, noteMessages } from './noteThread'
import type { GitLabStatus, ThreadPart } from './types'

// useGitLabThread is a thread of GitLab comments, read with the user's own
// account: their connection, and the parts of the thread (an issue, its merge
// request, a tracking issue). GitLab sends the UI no events, so it looks again
// every 30 seconds, and when stamp changes (a string, or it would look at every
// live event). The task page's Conversation and the live map's panel use it.
// Nothing loads for a null thread. An error without a status is why the
// connection itself is not known.
export function useGitLabThread(thread: () => (() => Promise<ThreadResponse>) | null, stamp: () => string) {
  const status = ref<GitLabStatus | null>(null)
  const parts = ref<ThreadPart[]>([])
  const error = ref('')

  async function loadStatus() {
    try {
      status.value = await getGitLabStatus()
      error.value = ''
    } catch (e) {
      if (!(e instanceof LoginRequiredError)) error.value = errorMessage(e)
    }
  }

  let seq = 0
  async function load() {
    const read = thread()
    if (!read) return
    if (!status.value) await loadStatus()
    if (!status.value?.connected) return
    const mine = ++seq
    try {
      const r = await read()
      if (mine !== seq) return // a newer load is on its way
      parts.value = r.parts
      error.value = ''
    } catch (e) {
      if (e instanceof LoginRequiredError) return
      // A revoked connection: show the connect button again.
      await loadStatus()
      if (status.value?.connected) error.value = errorMessage(e)
    }
  }

  let gone = false
  let timer: number | undefined
  onMounted(async () => {
    await load()
    if (!gone) timer = window.setInterval(load, 30000)
  })
  onUnmounted(() => {
    gone = true
    window.clearInterval(timer)
  })
  watch(stamp, load)

  return { status, parts, error, loadStatus, load }
}

// useThreadPart is one part of the thread as DeskChat's messages; noteOf is the
// comment behind a message (NoteThread draws it).
export function useThreadPart(part: () => ThreadPart | undefined, status: () => GitLabStatus | null) {
  const notes = computed(() => fromGitLabNotes(part()?.notes ?? [], status()?.username))
  const messages = computed(() => noteMessages(notes.value))
  const byID = computed(() => new Map(notes.value.map((n) => [`note:${n.id}`, n])))
  return { messages, noteOf: (id: string) => byID.value.get(id) }
}
