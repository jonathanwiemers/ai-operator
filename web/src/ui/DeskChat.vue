<script setup lang="ts">
// The Desk's one chat layout (docs/contributing/web-ui.md, "DeskChat"),
// read from the top: the text box first and not pinned, the typing
// indicator while an answer is on its way, then the entries newest first,
// one per message, and *Show older* at the bottom. An owner message has its
// state line under it; an answer that does not sit directly above the
// message it answers has a quote line above it. No scroller of its own: the
// page scrolls. New entries while the reader is further down keep the page
// in place and show "N new" (useNewOnTop). Messages come oldest first from
// chatView.ts (eventMessages, chatMessages, localMessage); chatEntries sorts
// them and marks answered messages and quotes. The caller owns the draft,
// the API call and the paging. A complete reply and a send error go to the
// announcer (useAnnounce.ts); the log itself is not a live region, so
// streamed text is not read word by word.
import UButton from '@nuxt/ui/components/Button.vue'
import UChatMessage from '@nuxt/ui/components/ChatMessage.vue'
import UChatPrompt from '@nuxt/ui/components/ChatPrompt.vue'
import UChatPromptSubmit from '@nuxt/ui/components/ChatPromptSubmit.vue'
import UChatShimmer from '@nuxt/ui/components/ChatShimmer.vue'
import UEmpty from '@nuxt/ui/components/Empty.vue'
import { computed, onUnmounted, ref, useId, useTemplateRef, watch } from 'vue'
import Markdown from '../components/Markdown.vue'
import RelTime from '../components/RelTime.vue'
import { chatEntries, replyAnnouncement, stateLine, type ChatSnapshot, type DeskChatMessage } from '../chatView'
import { addedOnTop, PAGE_SIZE, windowed } from '../listWindow'
import { announce } from './useAnnounce'
import { useNewOnTop } from './useNewOnTop'

const props = withDefaults(
  defineProps<{
    // messages: oldest first.
    messages: DeskChatMessage[]
    // older: the server has older messages (Show older loads them).
    older?: boolean
    loadingOlder?: boolean
    // waiting: an answer is expected (the typing indicator).
    waiting?: boolean
    placeholder?: string
    // noPrompt: no text box (a read-only history); the prompt slot still
    // replaces it.
    noPrompt?: boolean
    disabled?: boolean
    busy?: boolean
    error?: string
    empty?: string
    label?: string
    // replier: who answers here ("Pilot", "Planner"), for the state line
    // and the reply's announcement when a message has no author.
    replier?: string
  }>(),
  { placeholder: 'Write a message…', empty: 'No messages yet', label: 'Conversation', replier: 'Pilot' },
)
const draft = defineModel<string>({ default: '' })
const emit = defineEmits<{ submit: [text: string]; older: [] }>()
// The send error stays in the prompt's footer, tied to the text by id: a
// UFormField would move it below the prompt.
const errorId = useId()
defineSlots<{
  // content: a message's body instead of its text (e.g. an event card).
  content?(props: { message: DeskChatMessage }): unknown
  // bar: controls under the text box (a prompt's options, ways out).
  bar?(): unknown
  // prompt: replaces the text box.
  prompt?(): unknown
}>()

const entries = computed(() => chatEntries(props.messages))
// An entry is one message and never grows, so its version is its key and a
// new answer counts as one new entry.
const versions = computed(() => entries.value.map((e) => e.key))
// A local message that the server recorded comes back under its id: not new.
const isLocal = (key: string) => key.startsWith('local:')

// The newest PAGE_SIZE entries; Show older shows more of what is loaded,
// then asks the caller for more. Entries that come in on top do not push
// the ones the reader has out of the window.
const shown = ref(PAGE_SIZE)
const view = computed(() => windowed(entries.value, shown.value))
watch(versions, (after, before) => (shown.value += addedOnTop(before ?? [], after, isLocal)), { flush: 'pre' })
function showOlder() {
  if (!view.value.hidden) emit('older')
  shown.value += PAGE_SIZE
}

const root = useTemplateRef<HTMLElement>('root')
const { newCount, toTop } = useNewOnTop(root, () => versions.value, isLocal)

// The state lines' time since sending ticks each second while a message
// waits for its answer.
const now = ref(Date.now())
const pending = computed(() => view.value.items.some((e) => e.message.role === 'user' && !e.answered && e.message.metadata.state !== 'answered'))
let timer: number | undefined
watch(
  pending,
  (p) => {
    window.clearInterval(timer)
    now.value = Date.now()
    if (p) timer = window.setInterval(() => (now.value = Date.now()), 1000)
  },
  { immediate: true },
)
onUnmounted(() => window.clearInterval(timer))

// A reply once it is complete, never per change while it is written.
let seen: ChatSnapshot = { messages: props.messages, waiting: props.waiting }
watch(
  () => ({ messages: props.messages, waiting: props.waiting }),
  (next) => {
    announce(replyAnnouncement(seen, next, props.replier))
    seen = next
  },
)
watch(
  () => props.error,
  (e) => {
    if (e) announce(e, { assertive: true })
  },
)

function submit() {
  const text = draft.value.trim()
  if (!text || props.busy || props.disabled) return
  emit('submit', text)
}

function text(m: DeskChatMessage): string {
  return m.parts.map((p) => p.text).join('\n\n')
}

// Operator events are compact lines, not bubbles; cards (stream events)
// take the full width; the owner on the right, answers on the left.
function look(m: DeskChatMessage) {
  if (m.metadata.card) return { variant: 'naked' as const, ui: { root: 'py-0', container: 'pb-0' } }
  if (m.role === 'system') return { variant: 'naked' as const, ui: { root: 'py-0', content: 'text-sm text-muted' } }
  return m.role === 'user' ? { side: 'right' as const, variant: 'soft' as const } : { side: 'left' as const, variant: 'outline' as const }
}
</script>

<template>
  <div ref="root" class="flex min-w-0 flex-col gap-2">
    <div class="prompt">
      <slot name="prompt">
        <UChatPrompt
          v-if="!noPrompt"
          v-model="draft"
          :placeholder="placeholder"
          aria-label="Message"
          :aria-invalid="error ? true : undefined"
          :aria-describedby="error ? errorId : undefined"
          :disabled="disabled"
          :autofocus="false"
          variant="subtle"
          @submit="submit"
        >
          <template #footer>
            <span v-if="error" :id="errorId" class="text-xs text-error">{{ error }}</span>
            <UChatPromptSubmit class="ms-auto" :status="busy ? 'submitted' : 'ready'" :disabled="disabled || !draft.trim()" />
          </template>
        </UChatPrompt>
      </slot>
    </div>
    <div class="flex flex-col gap-2 empty:hidden">
      <slot name="bar" />
    </div>
    <!-- Zero height: the button floats over the entries, so it moves nothing when it comes and goes. -->
    <div class="sticky top-2 z-10 flex h-0 justify-center overflow-visible">
      <UButton v-if="newCount" size="xs" color="primary" variant="solid" icon="i-lucide-arrow-up" data-chat-new @click="toTop">{{ newCount }} new</UButton>
    </div>
    <div class="flex flex-col gap-3 px-1" role="log" aria-live="off" :aria-label="label">
      <UEmpty v-if="!messages.length" variant="naked" size="sm" icon="i-lucide-message-square" :title="empty" />
      <UChatShimmer v-if="waiting" class="text-sm" :text="`${replier} is writing…`" data-chat-typing />
      <div v-for="e in view.items" :key="e.key" :data-entry-key="e.key" :data-entry-version="e.key" class="flex flex-col gap-1">
        <p v-if="e.quote" class="m-0 text-xs text-dimmed" data-chat-quote>Answer to: {{ e.quote }}</p>
        <UChatMessage v-bind="{ ...e.message, ...look(e.message) }">
          <template #content>
            <slot name="content" :message="e.message">
              <div class="flex flex-col gap-1">
                <div v-if="e.message.metadata.author || e.message.metadata.at" class="flex flex-wrap items-center gap-2 text-xs text-dimmed">
                  <span v-if="e.message.metadata.author">{{ e.message.metadata.author }}</span>
                  <RelTime v-if="e.message.metadata.at" :time="e.message.metadata.at" />
                </div>
                <span v-if="e.message.role === 'system'">
                  {{ text(e.message) }}
                  <RouterLink v-if="e.message.metadata.link" :to="e.message.metadata.link.to" class="ms-1 underline">{{ e.message.metadata.link.label }}</RouterLink>
                </span>
                <Markdown v-else :text="text(e.message)" />
              </div>
            </slot>
          </template>
        </UChatMessage>
        <p
          v-if="e.message.role === 'user'"
          class="m-0 text-end text-xs"
          :class="e.message.metadata.send === 'failed' ? 'text-error' : 'text-dimmed'"
          data-chat-state
        >
          {{ stateLine(e.message, e.answered, now, replier) }}
        </p>
      </div>
      <div v-if="view.hidden || older" class="flex justify-center py-2">
        <UButton size="xs" color="neutral" variant="ghost" icon="i-lucide-history" :loading="loadingOlder" @click="showOlder">Show older</UButton>
      </div>
    </div>
  </div>
</template>
