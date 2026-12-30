<script setup lang="ts">
import { errorMessage } from '../format'
import UAlert from '@nuxt/ui/components/Alert.vue'
import { alertColor } from '../badgeTone'
import UButton from '@nuxt/ui/components/Button.vue'
import UTextarea from '@nuxt/ui/components/Textarea.vue'
import { computed, ref, watch } from 'vue'
import { disconnectGitLab, getTaskThread, postTaskNote } from '../client'
import { connectError, connectURL } from '../connectGitLab'
import { useGitLabThread, useThreadPart } from '../gitlabThread'
import { keepThroughSignIn } from '../signInDraft'
import ExtLink from './ExtLink.vue'
import NoteThread from './NoteThread.vue'
import DeskChat from '../ui/DeskChat.vue'
import { noteNotice } from '../noteNotice'
import type { ThreadPart } from '../types'

// Conversation shows the task's issue, merge request and tracking issue
// comments, read with the user's own GitLab account, and posts comments in
// their name. The operator handles them like any comment written in GitLab.
// It reads like every Desk chat (DeskChat): the comment box first, the
// newest comment under it, Show older at the bottom.
// stamp changes when the task does (a run, CI): then comments are likely new.
const props = defineProps<{
  namespace: string
  name: string
  task: string
  steer: boolean
  stamp: string
}>()

const { status, parts, error, loadStatus, load: loadThread } = useGitLabThread(
  () => () => getTaskThread(props.namespace, props.name, props.task),
  () => props.stamp,
)
const active = ref<ThreadPart['target']>('issue')
watch(parts, (list) => {
  if (list[0] && !list.some((p) => p.target === active.value)) active.value = list[0].target
})
const body = ref('')
keepThroughSignIn(() => `comment:${props.namespace}/${props.name}/${props.task}`, body)
const sending = ref(false)
const sendError = ref('')
// sent: what became of Desk commands the server sent instead of posting.
const sent = ref('')

// The connection's outcome comes back as a code in the URL: shown as a fixed
// text, then removed from the URL.
const params = new URLSearchParams(window.location.search)
const code = params.get('gitlab_error')
const gitlabError = code === null ? '' : connectError(code)
if (code !== null) {
  params.delete('gitlab_error')
  const q = params.toString()
  window.history.replaceState(window.history.state, '', window.location.pathname + (q ? `?${q}` : ''))
}
const connectTo = computed(() => connectURL(status.value?.login ?? '', window.location.pathname + window.location.search))

const current = computed(() => parts.value.find((p) => p.target === active.value))
const { messages, noteOf } = useThreadPart(() => current.value, () => status.value)
const label = (p: ThreadPart) => (p.target === 'mr' ? `MR !${p.iid}` : p.target === 'tracking' ? `Tracking #${p.iid}` : `Issue #${p.iid}`)

// Commands to start a comment with; the operator reads them like in GitLab.
const commands = computed(() =>
  active.value === 'tracking'
    ? ['/agent pause', '/agent resume', '/agent skip #']
    : ['/agent ', '/agent use claude opus', '/agent use cursor auto', '/agent effort high', '/agent retry'],
)
function insert(c: string) {
  body.value = body.value ? `${c}\n${body.value}` : c
}

async function send() {
  if (!body.value.trim() || sending.value) return
  sending.value = true
  sendError.value = ''
  sent.value = ''
  try {
    // A refusal (400) keeps the text and shows under the box.
    sent.value = noteNotice(await postTaskNote(props.namespace, props.name, props.task, active.value, body.value))
    body.value = ''
    await loadThread()
  } catch (e) {
    sendError.value = errorMessage(e)
  } finally {
    sending.value = false
  }
}

async function disconnect() {
  await disconnectGitLab().catch(() => undefined)
  parts.value = []
  await loadStatus()
}
</script>

<template>
  <div class="card overflow-clip" data-conversation>
    <UAlert v-if="gitlabError" :color="alertColor('warning')" variant="subtle" class="mt-3" :description="gitlabError" />
    <UAlert v-if="error" :color="alertColor('danger')" variant="subtle" class="mt-3" :description="error" />
    <div v-if="status && !status.connected && status.login" class="px-4 py-3.5">
      <p class="mt-0 mb-2.5">Connect your GitLab account to see the comments here and write comments, in your own name.</p>
      <UButton :href="connectTo" color="primary" label="Connect GitLab" />
    </div>
    <div v-else-if="status && !status.connected" class="empty">GitLab is not set up for your user here.</div>
    <template v-else-if="status?.connected">
      <div class="flex flex-wrap items-center gap-2 border-b border-(--border) px-3 py-2 text-meta">
        <UButton
          v-for="p in parts"
          :key="p.target"
          color="neutral"
          :variant="p.target === active ? 'outline' : 'ghost'"
          size="sm"
          :class="p.target === active ? 'bg-(--surface-2) text-(--text)' : 'text-(--text-2)'"
          :label="label(p)"
          :aria-pressed="p.target === active"
          @click="active = p.target"
        />
        <span class="flex-1" />
        <ExtLink v-if="current" :href="current.webURL">Open in GitLab</ExtLink>
        <span class="faint">@{{ status.username }}</span>
        <UButton v-if="!status.fixed" color="neutral" variant="link" size="sm" label="Disconnect" @click="disconnect" />
      </div>
      <!-- Unreadable comments (notes null) keep the comment box: posting may still work. -->
      <DeskChat
        :key="active"
        class="p-3"
        :label="current ? `Comments on ${label(current)}` : 'Comments'"
        :messages="messages"
        :empty="current?.notes === null ? 'These comments could not be read with your account.' : 'No comments yet.'"
        :no-prompt="!(steer && current)"
      >
        <template #prompt>
          <form
            v-if="steer && current"
            class="grid gap-2 rounded-(--radius) bg-(--surface-2) px-3.5 py-3"
            @submit.prevent="send"
          >
            <div class="flex flex-wrap gap-1.5">
              <UButton
                v-for="c in commands"
                :key="c"
                color="neutral"
                variant="outline"
                size="xs"
                class="mono rounded-full text-(--text-2)"
                :label="c.trim()"
                @click="insert(c)"
              />
            </div>
            <UTextarea
              v-model="body"
              :rows="3"
              autoresize
              :maxrows="12"
              class="w-full"
              aria-label="Comment"
              :placeholder="`Comment on ${label(current)} as @${status.username}. Start with /agent to start a run.`"
              @keydown.meta.enter="send"
              @keydown.ctrl.enter="send"
            />
            <div class="flex items-center gap-2">
              <span v-if="sendError" role="alert" class="text-meta text-(--tone-danger-fg)">{{ sendError }}</span>
              <span v-else-if="sent" role="status" class="text-meta text-(--text-2)">{{ sent }}</span>
              <span class="flex-1" />
              <UButton
                type="submit"
                color="primary"
                :disabled="sending || !body.trim()"
                :label="sending ? 'Posting…' : 'Post comment'"
              />
            </div>
          </form>
        </template>
        <template #content="{ message }">
          <NoteThread v-if="noteOf(message.id)" :notes="[noteOf(message.id)!]" />
        </template>
      </DeskChat>
    </template>
    <div v-else class="empty">Loading…</div>
  </div>
</template>
