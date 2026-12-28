<script setup lang="ts">
import UAlert from '@nuxt/ui/components/Alert.vue'
import UButton from '@nuxt/ui/components/Button.vue'
import UCollapsible from '@nuxt/ui/components/Collapsible.vue'
import { computed, ref, watch } from 'vue'
import { chatPostError } from '../api'
import { alertColor } from '../badgeTone'
import { problemChatRef } from '../chatState'
import { eventMessages, type DeskChatMessage } from '../chatView'
import { getLooseProblem, postTaskChat } from '../client'
import { errorMessage } from '../format'
import { live, useNow } from '../live'
import { localMessages, newestAt } from '../problemThread'
import { useProblemSend, useProblemThread } from '../useProblemThread'
import DeskChat from '../ui/DeskChat.vue'

// LooseProblemHistory is a queue problem's History and chat (R6, D4 of "see
// your conversation with the queue's pilot"): a button that opens the
// issue's thread in its row, closed by default. The thread is the
// issue's events since it got stuck, its tasks' chat and the queue pilot's
// "problem: #N" exchange, newest first with Show older; it loads when
// opened and follows live events only while open. Owners (permissions.chat)
// write to the pilot from it; the question stays beside it.
const props = defineProps<{ namespace: string; name: string; iid: number }>()

const open = ref(false)
const { thread, failed, olderCursor, loadingOlder, events, locals, reload, loadOlder, onAnswer } = useProblemThread(
  (before) => getLooseProblem(props.namespace, props.name, props.iid, before),
  { version: () => live.version, active: () => open.value, errorText: errorMessage },
)
watch(open, (o) => {
  if (o) void reload()
})

const prefix = computed(() => problemChatRef(props.iid))
const pilot = computed(() => thread.value?.pilot)
const canChat = computed(() => !!pilot.value && !!thread.value?.permissions.chat)
const { draft, busy, chatError, submit } = useProblemSend(
  () => ({ task: pilot.value, prefix: prefix.value }),
  (task, msg) => postTaskChat(props.namespace, props.name, task, msg),
  chatPostError,
  onAnswer,
)

const now = useNow()
const messages = computed((): DeskChatMessage[] => {
  if (!thread.value) return []
  const project = { namespace: props.namespace, name: props.name }
  return [...eventMessages(events.value, prefix.value), ...localMessages(locals.value, newestAt(events.value), now.value, project)]
})
const waiting = computed(() => locals.value.some((a) => a.send === 'sending'))
</script>

<template>
  <UCollapsible v-model:open="open" class="min-w-0" :data-loose-history="iid">
    <UButton
      color="neutral"
      variant="ghost"
      size="sm"
      label="History and chat"
      icon="i-lucide-history"
      :trailing-icon="open ? 'i-lucide-chevron-up' : 'i-lucide-chevron-down'"
      class="-ml-2 min-h-11 w-fit tablet:min-h-0"
      :aria-label="`History and chat of #${iid}`"
    />
    <template #content>
      <div class="grid min-w-0 gap-1.5 pt-1">
        <UAlert v-if="failed && !thread" :color="alertColor('danger')" variant="subtle" :description="`The history could not be loaded: ${failed}`" />
        <p v-else-if="!thread" class="m-0 text-meta text-(--text-3)">Loading…</p>
        <template v-else>
          <p v-if="!thread.history" class="m-0 text-meta text-(--text-3)" data-history-off>
            History is not available: the history database is not set up.
          </p>
          <DeskChat
            v-model="draft"
            :label="`History of #${iid}`"
            replier="Pilot"
            :messages="messages"
            :older="!!olderCursor"
            :loading-older="loadingOlder"
            :waiting="waiting"
            :no-prompt="!canChat"
            :busy="busy"
            :error="chatError"
            placeholder="Write to the pilot about this issue…"
            empty="Nothing recorded yet"
            @older="loadOlder"
            @submit="submit"
          />
          <UAlert v-if="failed" :color="alertColor('danger')" variant="subtle" :description="`The history could not be loaded: ${failed}`" data-loose-history-error />
        </template>
      </div>
    </template>
  </UCollapsible>
</template>
