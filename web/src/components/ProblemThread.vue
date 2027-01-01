<script setup lang="ts">
import { errorMessage } from '../format'
import UAlert from '@nuxt/ui/components/Alert.vue'
import UBadge from '@nuxt/ui/components/Badge.vue'
import { computed, onMounted, watch } from 'vue'
import { chatPostError } from '../api'
import { alertColor } from '../badgeTone'
import { problemChatRef } from '../chatState'
import { eventMessages, type DeskChatMessage } from '../chatView'
import { getProblem, postTaskChat, warmTask } from '../client'
import { live, useNow } from '../live'
import { needsOpen } from '../needsOpen'
import { hidesReason, problemCause } from '../problemFacts'
import { summaryFixes } from '../problemSummary'
import { promptKey, promptOfAnswer } from '../promptCard'
import { localMessages, newestAt, promptMessage, problemSubject, statusColors, statusLine, stuckText } from '../problemThread'
import type { MilestoneView } from '../types'
import { useProblemSend, useProblemThread } from '../useProblemThread'
import DeskChat from '../ui/DeskChat.vue'
import Markdown from './Markdown.vue'
import PauseCard from './PauseCard.vue'
import ProblemFacts from './ProblemFacts.vue'
import ProblemProgress from './ProblemProgress.vue'
import ProblemSummary from './ProblemSummary.vue'
import PromptCard from './PromptCard.vue'

// ProblemThread is one problem as a chat (spec desk-problem-thread,
// Decisions 7, 8, 13): its facts on top, its history oldest first, and one
// bar to act above the text box. The bar is the newest open question's
// card, else the pause's or hold's ways out; never both. An answer shows as
// the owner's message at once (sending, sent), until the operator's events
// arrive; 60 s without one adds a note with the task's logs. The text box
// writes to the pilot, prefixed "problem: #N". Without the history
// database the thread is the closed questions, and says so.
const props = defineProps<{ namespace: string; name: string; milestone: MilestoneView; problem: string }>()

const { thread, failed, olderCursor, loadingOlder, events, locals, reload, loadOlder, reset, onAnswer } = useProblemThread(
  (before) => getProblem(props.namespace, props.name, props.milestone.iid, props.problem, before),
  { version: () => live.version, errorText: errorMessage },
)
watch(
  () => props.problem,
  () => {
    reset()
    void reload()
  },
)
onMounted(reload)

const iid = computed(() => thread.value?.problem.issueIID ?? 0)
const prefix = computed(() => problemChatRef(iid.value))

const now = useNow()

const messages = computed((): DeskChatMessage[] => {
  const t = thread.value
  if (!t) return []
  const history = t.history
    ? eventMessages(
        events.value.map((ev) => {
          const p = promptOfAnswer(ev, props.milestone.prompts)
          return p?.answer?.after && ev.data?.via === 'timeout' && !ev.data.after
            ? { ...ev, data: { ...ev.data, after: p.answer.after } }
            : ev
        }),
        prefix.value,
      )
    : t.prompts
        .filter((p) => p.id !== t.prompt?.id)
        .map(promptMessage)
        .sort((a, b) => Date.parse(a.metadata.at ?? '') - Date.parse(b.metadata.at ?? ''))
  const project = { namespace: props.namespace, name: props.name }
  return [...history, ...localMessages(locals.value, newestAt(events.value), now.value, project)]
})

const report = computed(() => thread.value?.problem.report)
const status = computed(() => (thread.value ? statusLine(thread.value.problem.status, report.value?.leftByOwner) : undefined))
// stuckFor: how long the problem has waited for an owner.
const stuckFor = computed(() => {
  const p = thread.value?.problem
  return p?.state === 'open' && status.value?.tone === 'warning' ? stuckText(p, now.value) : ''
})
const facts = computed(() => thread.value?.facts ?? props.milestone.problems?.find((f) => f.iid === iid.value))
const cause = computed(() => thread.value?.problem.cause || problemCause(facts.value))
const heading = computed(() => {
  const p = thread.value?.problem
  return p ? [problemSubject(p), p.title].filter(Boolean).join(' ') : ''
})
const issueTo = computed(() => ({
  name: 'issue' as const,
  params: { namespace: props.namespace, name: props.name, iid: String(props.milestone.iid), issue: String(iid.value) },
}))

// The bar: the open question, else the ways out of the pause or hold that
// belong to this problem (needsOpen knows which).
const open = computed(() => needsOpen(props.milestone).problems.find((p) => p.iid === iid.value))
const resolved = computed(() => thread.value?.problem.state !== 'open')
const prompt = computed(() => (resolved.value ? undefined : thread.value?.prompt))
const pauseBar = computed(() => !resolved.value && !prompt.value && !!open.value?.paused)
const holdBar = computed(() => (!resolved.value && !prompt.value && !pauseBar.value ? open.value?.hold : undefined))

// The explanation shows once: in the bar's pause card, else in the head. The
// bar's question has the fixes; without a bar they show as text.
const headReport = computed(() => (pauseBar.value || holdBar.value ? undefined : report.value))
const headFixes = computed(() => (prompt.value ? [] : summaryFixes(undefined, report.value?.summary, undefined)))

// The text box: the pilot's chat about this problem.
const pilot = computed(() => thread.value?.pilot)
const canChat = computed(() => !!pilot.value && !!thread.value?.permissions.chat)
onMounted(() => {
  if (props.milestone.pilot && props.milestone.permissions?.chat) void warmTask(props.namespace, props.name, props.milestone.pilot.task)
})
const { draft, busy, chatError, submit } = useProblemSend(
  () => ({ task: pilot.value, prefix: prefix.value }),
  (task, msg) => postTaskChat(props.namespace, props.name, task, msg),
  chatPostError,
  onAnswer,
)

const waiting = computed(() => locals.value.some((a) => a.send === 'sending'))
</script>

<template>
  <section class="flex min-w-0 flex-col gap-2" :data-problem-thread="problem">
    <UAlert v-if="failed && !thread" :color="alertColor('danger')" variant="subtle" description="The problem could not be loaded." />
    <div v-else-if="!thread" class="empty">Loading…</div>
    <template v-else>
      <header class="grid min-w-0 gap-1.5" data-problem-head>
        <div class="flex flex-wrap items-baseline gap-x-2 gap-y-1">
          <RouterLink v-if="iid" :to="issueTo" class="min-w-0 font-semibold wrap-anywhere">{{ heading }}</RouterLink>
          <b v-else>{{ heading }}</b>
          <UBadge v-if="status" class="ms-auto" size="sm" variant="subtle" :color="statusColors[status.tone]" :label="status.text" data-problem-status />
        </div>
        <p v-if="cause" class="m-0 min-w-0 font-medium wrap-anywhere" data-problem-cause><Markdown v-if="report?.summary" mode="inline" :text="cause" /><template v-else>{{ cause }}</template></p>
        <p v-if="stuckFor" class="m-0 text-meta font-medium text-(--tone-warning-fg)" data-stuck-for>{{ stuckFor }}</p>
        <ProblemProgress v-if="report?.progress" :progress="report.progress" plain />
        <ProblemSummary v-if="headReport" :report="headReport" :fixes="headFixes" />
        <ProblemFacts v-if="facts" :namespace="namespace" :name="name" :facts="facts" />
        <p v-if="!thread.history" class="m-0 text-meta text-(--text-3)" data-history-off>
          History is off: the history database is not set up, so this shows the questions only.
        </p>
      </header>
      <DeskChat
        v-model="draft"
        label="Problem thread"
        replier="Pilot"
        :messages="messages"
        :older="!!olderCursor"
        :loading-older="loadingOlder"
        :waiting="waiting"
        :no-prompt="!canChat"
        :busy="busy"
        :error="chatError"
        placeholder="Write to the pilot about this problem…"
        empty="Nothing recorded yet"
        @older="loadOlder"
        @submit="submit"
      >
        <template #bar>
          <PromptCard v-if="prompt" :key="promptKey(prompt)" :namespace="namespace" :name="name" :prompt="prompt" :facts="facts" @answer="onAnswer" />
          <PauseCard
            v-else-if="pauseBar"
            :namespace="namespace"
            :name="name"
            :milestone="milestone"
            :facts="facts"
            :no-reason="hidesReason(cause, milestone.autopilot?.pauseKind)"
            no-status
            told
            @answer="onAnswer"
          />
          <PauseCard
            v-else-if="holdBar"
            :namespace="namespace"
            :name="name"
            :milestone="milestone"
            :hold="holdBar"
            :facts="facts"
            :no-reason="hidesReason(cause, holdBar.kind)"
            told
            @answer="onAnswer"
          />
        </template>
      </DeskChat>
    </template>
  </section>
</template>
