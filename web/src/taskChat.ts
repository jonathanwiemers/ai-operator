import { computed, onUnmounted, ref, watch } from 'vue'
import { chatReply, waitForAnswer } from './answerWait'
import { localMessage, type DeskChatMessage } from './chatView'
import { getTaskChat } from './client'
import { errorMessage } from './format'
import { PAGE_SIZE } from './listWindow'
import { live } from './live'
import { pilotChatMessages, type OptionLabel } from './pilotCommandLine'
import type { ChatMessage } from './types'

// useTaskChat is the conversation with a pilot as DeskChat shows it: the task's
// chat, 20 messages per page, reloaded on live events. begin shows the owner's
// message at once, sent says it was recorded and waits for the answer to it, at
// most 5 minutes (waitForAnswer), and drop takes it away when the send failed.
// The Loose issues tab (LoosePilotChat) and the live map's panel use it.
export function useTaskChat(source: () => { namespace: string; name: string; task: string }, label?: OptionLabel) {
  // rows: the loaded chat rows by id.
  const rows = ref(new Map<number, ChatMessage>())
  const older = ref(false)
  const loadingOlder = ref(false)
  const failed = ref('')
  let seq = 0

  function merge(page: ChatMessage[]) {
    const next = new Map(rows.value)
    for (const m of page) next.set(m.id, m)
    rows.value = next
  }

  // load loads the newest page again and merges it; the first one says whether
  // there are older messages.
  async function load() {
    const mine = seq
    const { namespace, name, task } = source()
    try {
      const page = await getTaskChat(namespace, name, task, { limit: PAGE_SIZE })
      if (mine !== seq) return
      if (!rows.value.size) older.value = page.messages.length >= PAGE_SIZE
      merge(page.messages)
      failed.value = ''
    } catch (e) {
      if (mine === seq) failed.value = errorMessage(e)
    }
  }

  async function loadOlder() {
    const before = Math.min(...rows.value.keys())
    if (!older.value || loadingOlder.value || !Number.isFinite(before)) return
    const mine = seq
    const { namespace, name, task } = source()
    loadingOlder.value = true
    try {
      const page = await getTaskChat(namespace, name, task, { before, limit: PAGE_SIZE })
      if (mine !== seq) return
      merge(page.messages)
      older.value = page.messages.length >= PAGE_SIZE
    } catch (e) {
      if (mine === seq) failed.value = errorMessage(e)
    } finally {
      loadingOlder.value = false
    }
  }

  // local: the owner's message until the loaded chat has it (id).
  const local = ref<{ key: string; text: string; at: string; id?: number } | null>(null)
  const waitingFor = ref<number | null>(null)
  let stopWait = () => {}

  watch(
    () => Object.values(source()).join('/'),
    () => {
      seq++
      stopWait()
      rows.value = new Map()
      older.value = false
      local.value = null
      void load()
    },
    { immediate: true },
  )
  watch(
    () => live.version,
    () => {
      if (!live.kinds || live.kinds.includes('task')) void load()
    },
  )
  // A reply that a live reload brought ends the wait at once.
  watch(rows, () => {
    if (waitingFor.value != null && chatReply([...rows.value.values()], waitingFor.value)) stopWait()
  })
  let gone = false
  onUnmounted(() => {
    gone = true
    stopWait()
  })

  function begin(text: string) {
    local.value = { key: crypto.randomUUID(), text, at: new Date().toISOString() }
  }
  function drop() {
    local.value = null
  }
  function sent(id: number, waits = true) {
    if (local.value) local.value = { ...local.value, id }
    void load()
    if (!waits || gone) return
    stopWait()
    waitingFor.value = id
    stopWait = waitForAnswer({
      refresh: load,
      find: () => chatReply([...rows.value.values()], id),
      onEnd: () => (waitingFor.value = null),
    })
  }

  const messages = computed((): DeskChatMessage[] => {
    const list = [...rows.value.values()].sort((a, b) => a.id - b.id)
    const out = pilotChatMessages(list, label)
    const l = local.value
    if (l && !(l.id != null && rows.value.has(l.id))) out.push(localMessage(l.key, l.text, l.at, l.id != null ? 'sent' : 'sending'))
    return out
  })
  const waiting = computed(() => waitingFor.value != null)

  return { messages, older, loadingOlder, loadOlder, failed, waiting, begin, sent, drop }
}
