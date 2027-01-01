<script setup lang="ts">
import { errorMessage } from '../format'
import UAlert from '@nuxt/ui/components/Alert.vue'
import UButton from '@nuxt/ui/components/Button.vue'
import { alertColor } from '../badgeTone'
import { computed, onMounted, onUnmounted, reactive, ref, toRefs, watch } from 'vue'
import { chatPostError } from '../api'
import { bodyTooLong, uploadAll, withAttachments, type PlanUploads } from '../attachments'
import { getGitLabStatus, getMilestones, getPlanChat, LoginRequiredError, postPlanChat } from '../client'
import { connectURL } from '../connectGitLab'
import { uploadPlanFile } from '../planUpload'
import type { MilestoneRow, PlanDraftView, PlanView } from '../generated/views'
import { failedTurn } from '../planFailed'
import type { Box } from '../map/drafts'
import type { RefItemSource } from '../stream'
import * as cs from '../chatState'
import { chatMessages } from '../chatView'
import { keepThroughSignIn } from '../signInDraft'
import type { AgentPlanPhase, PlanDecision } from '../generated/api'
import type { ChatMessage } from '../types'
import Badge from './Badge.vue'
import DeskChat from '../ui/DeskChat.vue'
import ChatTurn from './ChatTurn.vue'
import Composer, { type ComposerSend } from './Composer.vue'
import PlanFailedTurn from './PlanFailedTurn.vue'

// PlanChat is a plan's chat (TaskChat without commands): the newest 100
// messages, polled every 5 s, and a composer with Interrupt while a turn runs.
const props = defineProps<{
  namespace: string
  name: string
  plan: string
  canPost: boolean
  phase?: AgentPlanPhase
  // The budget cap (PlanView.budgetUSD) and spend, for the "budget used" stop.
  spendUSD?: string
  budgetUSD?: string
  // budgetLimitUSD is how far the budget can be raised (PlanView).
  budgetLimitUSD?: string
  decisions?: PlanDecision[]
  // The plan's drafts, offered by the composer's % menu with the milestones.
  drafts?: PlanDraftView[]
  // How messages show their attachments (Plan.vue), once loaded.
  uploads?: PlanUploads
  // box keeps the text and how its send went outside this component (the live
  // map's panel), and draftKey where a failed message is; line stands under it.
  // back is where the connection to GitLab returns to, else this address.
  box?: Pick<Box, 'text' | 'sending' | 'error'>
  draftKey?: string
  line?: string
  back?: string
}>()
// view: the plan after its budget was raised here; review: the answers of a
// failed message wait in the decision window.
const emit = defineEmits<{ view: [PlanView]; review: [] }>()

// The project's milestones for the % menu, loaded once when the composer
// first has the focus; a failed load leaves the drafts only.
const milestones = ref<MilestoneRow[]>([])
let milestonesFor = ''
async function loadMilestones() {
  const project = `${props.namespace}/${props.name}`
  if (milestonesFor === project) return
  milestonesFor = project
  try {
    const list = await getMilestones({ state: 'all', project, limit: 200 })
    if (milestonesFor === project) milestones.value = list.milestones
  } catch {
    if (milestonesFor === project) milestonesFor = ''
  }
}
const references = computed<RefItemSource>(() => ({ milestones: milestones.value, drafts: props.drafts ?? [] }))

const messages = ref<ChatMessage[]>([])
const error = ref('')
const grouped = computed(() => cs.chatTurns(messages.value))
const shown = computed(() => chatMessages(grouped.value.chronological))
const waiting = computed(() => {
  const u = grouped.value.newestUser
  const pending = !!u && cs.agentTurnPending(u.kind, u.state, grouped.value.repliesByParent.has(u.id))
  return cs.planChatWaiting(pending, u?.state === 'delivered', props.phase)
})
const failed = computed(() =>
  failedTurn(messages.value, { phase: props.phase, spendUSD: props.spendUSD, budgetUSD: props.budgetUSD, limitUSD: props.budgetLimitUSD }),
)
const blocked = computed(() => cs.planChatBlocked(props.phase, props.spendUSD, props.budgetUSD))

const key = () => `${props.namespace}/${props.name}/${props.plan}`
let seq = 0
async function load() {
  const mine = ++seq
  try {
    const page = await getPlanChat(props.namespace, props.name, props.plan, { limit: 100 })
    if (mine !== seq) return
    messages.value = page.messages
    error.value = ''
  } catch (e) {
    if (mine === seq && !(e instanceof LoginRequiredError)) error.value = errorMessage(e)
  }
}

// The draft and its clientKey stay in sessionStorage until a 2xx (TaskChat).
const at = props.box ?? reactive({ text: '', sending: false, error: '' })
const { text: body, sending, error: sendError } = toRefs(at)
// The message's files (chips) until a post succeeds, and the link to
// connect GitLab after an upload answered 409.
const files = ref<File[]>([])
const connectUrl = ref('')
if (!props.box) keepThroughSignIn(() => `plan-chat:${key()}`, body)
const draftKey = () => props.draftKey ?? cs.planChatDraftKey(props.namespace, props.name, props.plan)
watch(body, (text) => cs.forgetDeleted(draftKey(), text))
// Text kept through a sign-in (newer) wins over a failed send's draft; a box
// keeps its text itself.
function restore(switched: boolean) {
  if (switched) [messages.value, body.value, sendError.value, files.value, connectUrl.value] = [[], '', '', [], '']
  if (!props.box) body.value ||= cs.readChatDraft(draftKey())?.body ?? ''
  void load()
}

// showConnect offers the link to connect GitLab (as the stream's note
// composer builds it), when the user has none connected.
async function showConnect() {
  try {
    const st = await getGitLabStatus()
    if (!st.connected && st.login) connectUrl.value = connectURL(st.login, props.back ?? window.location.pathname + window.location.search)
  } catch {
    // The error line already says to connect GitLab.
  }
}

// postBody uploads the files one by one and answers the message with
// their lines, or sets the error and answers null: nothing is posted, and
// the text and the chips stay (Decision 2). A text over the limit uploads
// nothing.
async function postBody(text: string, attached: File[], dk: string, ns: string, name: string): Promise<string | null> {
  if (!attached.length) return text
  if (bodyTooLong(text)) {
    sendError.value = 'The message is larger than 16 KiB.'
    return null
  }
  const up = await uploadAll(attached, (f) => uploadPlanFile(ns, name, f))
  if ('error' in up) {
    if (dk === draftKey()) sendError.value = up.error
    if (up.status === 409 && dk === draftKey()) void showConnect()
    return null
  }
  const full = withAttachments(text, up.markdown)
  if (!bodyTooLong(full)) return full
  if (dk === draftKey()) sendError.value = 'The message with its attachment links is larger than 16 KiB.'
  return null
}

async function onSend(s: ComposerSend) {
  const attached = s.kind === 'message' ? (s.files ?? []) : []
  const text = cs.chatPostBody(s.kind, s.body)
  if (sending.value || (!text && !attached.length)) return
  const dk = draftKey()
  const old = cs.readChatDraft(dk)
  const sends = attached.map((f) => `${f.name}:${f.size}:${f.lastModified}`).join('\n')
  const clientKey = cs.repeatsDraft(old, s.kind, text, sends) ? old.clientKey : crypto.randomUUID()
  cs.writeChatDraft(dk, { body: s.body, clientKey, kind: s.kind, files: sends || undefined })
  sending.value = true
  sendError.value = ''
  connectUrl.value = ''
  // The plan the message was written on, should another open during the uploads.
  const { namespace, name, plan } = props
  try {
    const posted = await postBody(text, attached, dk, namespace, name)
    if (posted === null) return
    await postPlanChat(namespace, name, plan, { body: posted, clientKey, kind: s.kind })
    cs.writeChatDraft(dk, null)
    if (dk !== draftKey()) return
    body.value = ''
    // Files attached while the uploads ran stay for the next message.
    files.value = files.value.filter((f) => !attached.includes(f))
    void load()
  } catch (e) {
    if (dk === draftKey()) sendError.value = chatPostError(e)
  } finally {
    sending.value = false
  }
}

let timer: number | undefined
watch(key, () => restore(true))
onMounted(() => {
  restore(false)
  timer = window.setInterval(() => {
    if (document.visibilityState !== 'hidden') void load()
  }, 5000)
})
onUnmounted(() => window.clearInterval(timer))
</script>

<template>
  <div class="card flex min-w-0 flex-col gap-2 p-3" data-plan-chat>
    <UAlert v-if="error" :color="alertColor('danger')" variant="subtle" :description="error" />
    <DeskChat label="Plan chat" replier="Planner" :messages="shown" :waiting="!!waiting" empty="No messages yet.">
      <template #content="{ message }">
        <ChatTurn v-if="message.metadata.chat" :message="message.metadata.chat" :decisions="decisions" :attachments="uploads ?? { namespace, name }" />
      </template>
      <template #bar>
        <p v-if="line" class="m-0 text-meta text-(--text-2)">{{ line }}</p>
        <PlanFailedTurn v-if="failed && !waiting" :key="failed.message.id" :namespace="namespace" :name="name" :plan="plan" :failed="failed" :can-post="canPost"
          @sent="load" @view="(v) => emit('view', v)" @review="emit('review')" />
        <div v-if="waiting" class="flex items-center" data-chat-status>
          <Badge tone="progress" dot pulse>{{ waiting.label }}</Badge>
        </div>
      </template>
      <template #prompt>
        <Composer
          v-if="canPost"
          v-model="body"
          v-model:attachments="files"
          mode="chat"
          placeholder="Tell the agent what the milestone should do…"
          hint="Enter+Ctrl/Cmd to send"
          :blocked="blocked"
          :busy="sending"
          :disabled="sending"
          :error="sendError"
          :can-interrupt="!!waiting?.canInterrupt"
          :references="references"
          @focusin="loadMilestones"
          @send="onSend"
        >
          <template #controls>
            <div v-if="connectUrl" class="mb-2 flex justify-end">
              <UButton :href="connectUrl" color="primary" size="sm" label="Connect GitLab" />
            </div>
          </template>
        </Composer>
      </template>
    </DeskChat>
  </div>
</template>
