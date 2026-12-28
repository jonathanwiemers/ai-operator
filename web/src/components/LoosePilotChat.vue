<script setup lang="ts">
import UAlert from '@nuxt/ui/components/Alert.vue'
import { computed, onUnmounted, ref, watch } from 'vue'
import { alertColor } from '../badgeTone'
import { chatReply, waitForAnswer } from '../answerWait'
import { useChatSend } from '../chatSend'
import { localMessage, type DeskChatMessage } from '../chatView'
import { getTaskChat } from '../client'
import { errorMessage } from '../format'
import type { PromptView } from '../generated/views'
import { live } from '../live'
import { PAGE_SIZE } from '../listWindow'
import { pilotChatMessages } from '../pilotCommandLine'
import type { ChatMessage } from '../types'
import DeskChat from '../ui/DeskChat.vue'
import Composer, { type ComposerSend } from './Composer.vue'

// LoosePilotChat is the conversation with the queue's pilot on the Loose
// issues tab (D1, D3, D7 of "see your conversation with the queue's
// pilot"): the pilot task's chat in DeskChat, newest first, 20 per page;
// the Composer in place of the text box for the queue's owners (take), the
// read-only line for others. A sent message shows at once; the typing
// indicator stays until the pilot's reply to it arrives, at most 5 minutes
// (waitForAnswer). Commands (Accept, Reject, answers) are one short line.
const props = defineProps<{ namespace: string; name: string; pilot: string; take: boolean; prompts?: PromptView[] }>()
const emit = defineEmits<{ sent: [] }>()

// rows: the loaded chat rows by id.
const rows = ref(new Map<number, ChatMessage>())
const older = ref(false)
const loadingOlder = ref(false)
const failed = ref('')
// settled: the first load ended, with messages or an error.
const settled = ref(false)
let seq = 0

function merge(page: ChatMessage[]) {
  const next = new Map(rows.value)
  for (const m of page) next.set(m.id, m)
  rows.value = next
}

// loadNewest loads the newest page again and merges it; the first one says
// whether there are older messages.
async function loadNewest() {
  const mine = seq
  try {
    const page = await getTaskChat(props.namespace, props.name, props.pilot, { limit: PAGE_SIZE })
    if (mine !== seq) return
    if (!rows.value.size) older.value = page.messages.length >= PAGE_SIZE
    merge(page.messages)
    failed.value = ''
  } catch (e) {
    if (mine === seq) failed.value = errorMessage(e)
  } finally {
    if (mine === seq) settled.value = true
  }
}

async function loadOlder() {
  const before = Math.min(...rows.value.keys())
  if (!older.value || loadingOlder.value || !Number.isFinite(before)) return
  const mine = seq
  loadingOlder.value = true
  try {
    const page = await getTaskChat(props.namespace, props.name, props.pilot, { before, limit: PAGE_SIZE })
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
  () => props.pilot,
  () => {
    seq++
    stopWait()
    rows.value = new Map()
    older.value = false
    local.value = null
    void loadNewest()
  },
  { immediate: true },
)
watch(
  () => live.version,
  () => {
    if (!live.kinds || live.kinds.includes('task')) void loadNewest()
  },
)
// A reply that a live reload brought ends the wait at once.
watch(rows, () => {
  if (waitingFor.value != null && chatReply([...rows.value.values()], waitingFor.value)) stopWait()
})
onUnmounted(() => stopWait())

let sentKind: ComposerSend['kind'] = 'message'
const { body, sending, sendError, post: sendChat } = useChatSend(
  () => ({ namespace: props.namespace, name: props.name, task: props.pilot }),
  (id) => {
    if (local.value) local.value = { ...local.value, id }
    emit('sent')
    void loadNewest()
    // An interrupt stops the pilot; only a message waits for an answer.
    if (sentKind !== 'message') return
    stopWait()
    waitingFor.value = id
    stopWait = waitForAnswer({
      refresh: loadNewest,
      find: () => chatReply([...rows.value.values()], id),
      onEnd: () => (waitingFor.value = null),
    })
  },
)
async function onSend(s: ComposerSend) {
  if (!props.take || sending.value) return
  sentKind = s.kind
  local.value = { key: crypto.randomUUID(), text: s.body.trim() || 'Stop.', at: new Date().toISOString() }
  await sendChat(s.kind, s.body)
  if (sendError.value) local.value = null
}

const label = (prompt: string, option: string) => props.prompts?.find((p) => p.id === prompt)?.options.find((o) => o.id === option)?.label
const messages = computed((): DeskChatMessage[] => {
  const list = [...rows.value.values()].sort((a, b) => a.id - b.id)
  const out = pilotChatMessages(list, label)
  const l = local.value
  if (l && !(l.id != null && rows.value.has(l.id))) out.push(localMessage(l.key, l.text, l.at, l.id != null ? 'sent' : 'sending'))
  return out
})
const waiting = computed(() => (sending.value && sentKind === 'message') || waitingFor.value != null)

// reload: LooseNeeds shows its Accept and Reject at once. settled: a link to a
// row below waits for it (useLooseLink).
defineExpose({ reload: loadNewest, settled })
</script>

<template>
  <section class="grid min-w-0 gap-1.5" aria-labelledby="loose-pilot-chat" data-loose-pilot-chat>
    <div class="flex flex-wrap items-center gap-x-2">
      <h2 id="loose-pilot-chat" class="m-0 text-sm font-semibold">Conversation with the queue's pilot</h2>
      <RouterLink class="ml-auto inline-flex min-h-11 items-center text-meta tablet:min-h-0" :to="{ name: 'task', params: { namespace, name, task: pilot } }">Pilot task</RouterLink>
    </div>
    <UAlert v-if="failed" :color="alertColor('danger')" variant="subtle" :description="`The conversation could not be loaded: ${failed}`" />
    <DeskChat
      label="Conversation with the queue's pilot"
      replier="Pilot"
      :messages="messages"
      :older="older"
      :loading-older="loadingOlder"
      :waiting="waiting"
      @older="loadOlder"
    >
      <template #prompt>
        <Composer
          v-if="take"
          v-model="body"
          mode="chat"
          placeholder="Message the queue's pilot…"
          hint="Enter+Ctrl/Cmd to send"
          can-interrupt
          :busy="sending"
          :disabled="sending"
          :error="sendError"
          @send="onSend"
        />
        <p v-else class="m-0 text-meta text-(--text-3)" data-loose-pilot-hint>Read-only: only the queue's owners can message the pilot.</p>
      </template>
    </DeskChat>
  </section>
</template>
