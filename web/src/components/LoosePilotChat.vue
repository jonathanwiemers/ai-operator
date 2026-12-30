<script setup lang="ts">
import UAlert from '@nuxt/ui/components/Alert.vue'
import { ref } from 'vue'
import { alertColor } from '../badgeTone'
import { useChatSend } from '../chatSend'
import type { LooseRoundView, PromptView } from '../generated/views'
import { useNow } from '../live'
import { roundLine } from '../looseIssues'
import { useTaskChat } from '../taskChat'
import DeskChat from '../ui/DeskChat.vue'
import Composer, { type ComposerSend } from './Composer.vue'

// LoosePilotChat is the Pilot view of the Loose issues tab: the pilot's round
// and the conversation with it (D1, D3, D7 of "see your conversation with the queue's
// pilot"): the pilot task's chat in DeskChat, newest first, 20 per page;
// the Composer in place of the text box for the queue's owners (take), the
// read-only line for others. A sent message shows at once; the typing
// indicator stays until the pilot's reply to it arrives, at most 5 minutes
// (useTaskChat). Commands (Accept, Reject, answers) are one short line.
const props = defineProps<{ namespace: string; name: string; pilot: string; round?: LooseRoundView; take: boolean; prompts?: PromptView[] }>()
const emit = defineEmits<{ sent: [] }>()
const now = useNow()

const label = (prompt: string, option: string) => props.prompts?.find((p) => p.id === prompt)?.options.find((o) => o.id === option)?.label
const { messages, older, loadingOlder, loadOlder, failed, waiting, begin, sent, drop } = useTaskChat(() => ({ namespace: props.namespace, name: props.name, task: props.pilot }), label)

const sentKind = ref<ComposerSend['kind']>('message')
const { body, sending, sendError, post: sendChat } = useChatSend(
  () => ({ namespace: props.namespace, name: props.name, task: props.pilot }),
  (id) => {
    emit('sent')
    // An interrupt stops the pilot; only a message waits for an answer.
    sent(id, sentKind.value === 'message')
  },
)
async function onSend(s: ComposerSend) {
  if (!props.take || sending.value) return
  sentKind.value = s.kind
  begin(s.body.trim() || 'Stop.')
  await sendChat(s.kind, s.body)
  if (sendError.value) drop()
}
</script>

<template>
  <section class="grid min-w-0 gap-1.5" aria-labelledby="loose-pilot-chat" data-loose-view="pilot" data-loose-pilot-chat>
    <div class="flex flex-wrap items-center gap-x-2">
      <h2 id="loose-pilot-chat" class="sr-only">Conversation with the queue's pilot</h2>
      <p v-if="round" class="m-0 min-w-0 text-(--text-2) tabular-nums wrap-anywhere" data-loose-round>{{ roundLine(round, now) }}</p>
      <RouterLink class="ml-auto inline-flex min-h-11 items-center text-meta tablet:min-h-0" :to="{ name: 'task', params: { namespace, name, task: pilot } }">Pilot task</RouterLink>
    </div>
    <UAlert v-if="failed" :color="alertColor('danger')" variant="subtle" :description="`The conversation could not be loaded: ${failed}`" />
    <DeskChat
      label="Conversation with the queue's pilot"
      replier="Pilot"
      :messages="messages"
      :older="older"
      :loading-older="loadingOlder"
      :waiting="waiting || (sending && sentKind === 'message')"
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
