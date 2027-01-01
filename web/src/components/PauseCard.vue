<script setup lang="ts">
import UAlert from '@nuxt/ui/components/Alert.vue'
import UButton from '@nuxt/ui/components/Button.vue'
import USelect from '@nuxt/ui/components/Select.vue'
import { computed, inject, onMounted, ref, useId, watch } from 'vue'
import { answerHost, useSendState } from '../answerHost'
import { chatPostError } from '../api'
import { alertColor } from '../badgeTone'
import { getTaskChat, postTaskChat } from '../client'
import type { ChatCommand } from '../chatState'
import { companionOf } from '../companion'
import { milestoneIssueURL, safeURL } from '../format'
import { live } from '../live'
import {
  commandAnswer,
  deskCommand,
  pauseActions,
  pauseCommand,
  agentCommand,
  pauseEndsBy,
  pauseExplain,
  pausePrompt,
  pauseRelease,
  reviewLimitLines,
  wayOut,
  type PauseAction,
  type PauseActionID,
} from '../pauseCard'
import type { Facts } from '../generated/problem'
import { exitsBeside, problemTitle, summaryFixes, type Fix } from '../problemSummary'
import type { AnswerEvent } from '../problemThread'
import { promptKey, promptWaits } from '../promptCard'
import type { HoldView, MilestoneView } from '../types'
import Badge from './Badge.vue'
import CompanionChip from './CompanionChip.vue'
import ExtLink from './ExtLink.vue'
import LocalText from './LocalText.vue'
import Markdown from './Markdown.vue'
import ProblemFixes from './ProblemFixes.vue'
import ProblemProgress from './ProblemProgress.vue'
import ProblemSummary from './ProblemSummary.vue'
import PromptCard from './PromptCard.vue'
import RelTime from './RelTime.vue'
import { resumeLabel, resumeRefusal } from '../resumeLabel'

// PauseCard shows why a milestone's autopilot paused and the actions that
// fix it (spec desk-pause-card, section 3). Commands go through the Desk
// chat of the task that owns them; the operator's answer shows in the card.
// The pause reason is untrusted text: block markdown (markdown.ts, no HTML);
// issue titles are plain text.
//
// Utilities only (docs/contributing/web-ui.md, "Pause cards"): the actions are UButtons, at
// least 44 px high on phones, where the action row and the Way out's rows
// stack into columns and the skip select is 16 px.
//
// With hold, the card is that issue's hold (R9): the kind, issue, reason,
// head, review errors and exits come from it, and Resume lifts only it.
// noReason: a problem card's cause line replaces the (generic) reason.
// facts: the problem's facts, for the warnings of its prompt's options.
// noStatus: in a problem card, whose page states the status once (decision
// 4): no "Autopilot paused" heading, which only repeats it (D627-P2); a
// kind's heading ("CI is red") names the cause and stays, as does a hold's.
// told: the problem thread says above the card what is wrong; the title of a
// card with a summary is not repeated.
// A problem the operator works on (report.progress) shows what it does; the
// ways to act are folded under "Step in yourself", since nobody has to.
// unanchored: a copy shown beside the problem thread (Where it stands); its
// question card leaves the #prompt- anchor to the thread's.
// since: when the pause began, for an AnswerHost.
const props = defineProps<{ namespace: string; name: string; milestone: MilestoneView; hold?: HoldView; noReason?: boolean; facts?: Facts; noStatus?: boolean; told?: boolean; unanchored?: boolean; since?: string }>()
// answer: a way out or the pause prompt's answer on its way (the problem
// thread shows it as the owner's message, Decision 8).
const emit = defineEmits<{ answer: [e: AnswerEvent] }>()

const ap = computed(() => props.milestone.autopilot)
const kind = computed(() => (props.hold ? props.hold.kind : ap.value?.pauseKind))
// report: the operator's record of the problem; its summary's sentence is the
// card's title and the kind a small label.
const report = computed(() => (props.hold ? props.hold.report : ap.value?.report))
const summary = computed(() => report.value?.summary)
const progress = computed(() => report.value?.progress)
const titled = computed(() => problemTitle(kind.value, summary.value, props.hold?.iid))
// A pause of no known kind is titled "Autopilot paused", the status itself.
const heading = computed(() => {
  const t = titled.value.title
  return (props.told && summary.value) || (props.noStatus && t === problemTitle(undefined, undefined).title) ? '' : t
})
const issue = computed(() => (props.hold ? props.hold.iid : ap.value?.pausedFor) || 0)
const reason = computed(() => (props.hold ? props.hold.reason : ap.value?.pausedReason) || '')
const head = computed(() => ((props.hold ? props.hold.head : ap.value?.head) || '').trim())
const ctx = computed(() => ({ issue: issue.value, head: head.value, hold: !!props.hold }))
const item = computed(() => (issue.value ? ap.value?.items.find((i) => i.iid === issue.value) : undefined))
// implTask: the paused issue's implement task (the queue knows it; the
// milestone's tasks are the fallback).
const implTask = computed(() => {
  if (!issue.value) return undefined
  return props.milestone.tasks.find((t) =>
    item.value?.task ? t.name === item.value.task : t.type === 'Implement' && t.issue?.iid === issue.value,
  )
})
const implTaskName = computed(() => item.value?.task || implTask.value?.name)
const issueTitle = computed(() => item.value?.title || props.hold?.title || implTask.value?.issue?.title)
const issueURL = computed(() =>
  milestoneIssueURL(props.milestone.webURL, issue.value),
)
// release: the final release record of a release pause.
const release = computed(() => pauseRelease(kind.value, props.milestone.releases))
// releaseReason: the record's reason, unless the pause reason says it.
const releaseReason = computed(() => {
  const r = (release.value?.reason || '').trim()
  return r && !reason.value.includes(r) ? r : ''
})
const pipelineURL = computed(() =>
  kind.value === 'release' ? release.value?.pipelineURL : implTask.value?.status.ci?.pipelineURL,
)
// companion: the paused issue's companion merge request (kind companion).
const companion = computed(() => companionOf(props.milestone.companions, issue.value))

// prompt: the open question this pause asks (mainRed, budget); it replaces
// the bare actions.
const prompt = computed(() => pausePrompt(kind.value, props.milestone.prompts))

const canChat = computed(() => !!props.milestone.permissions?.chat)
const canMerge = computed(() => !!props.milestone.permissions?.merge)
const endsBy = computed(() => pauseEndsBy(kind.value, issue.value || undefined))
const reviewErrors = computed(() => (props.hold ? props.hold.reviewErrors : ap.value?.reviewErrors))
const limitLines = computed(() => (kind.value === 'reviewErrors' ? reviewLimitLines(reviewErrors.value) : []))
const override = computed(() => {
  const o = ap.value?.mergeOverride
  return o && o.issueIID === issue.value && head.value && o.sha === head.value ? o : undefined
})

// Skip without a paused issue (cycle, stuck) names one from the queue.
const skipIssue = ref<number | undefined>()
const skipOptions = computed(() =>
  (ap.value?.items ?? []).filter((i) => i.state === 'Pending' || i.state === 'Active'),
)
const skipItems = computed(() => skipOptions.value.map((it) => ({ label: `#${it.iid} ${it.title}`, value: it.iid })))

type Shown =
  | { action: PauseAction; type: 'task'; task: string }
  | { action: PauseAction; type: 'ext'; href: string }
  | { action: PauseAction; type: 'command' }
  | { action: PauseAction; type: 'skipSelect' }

// usable is an action as this user can use it now, undefined when not.
// Links need their target; commands the chat grant, and the implement task
// or the issue and head they name; Merge anyway the merge permission.
function usable(a: PauseAction): Shown | undefined {
  switch (a.id) {
    case 'openChat':
      return implTaskName.value ? { action: a, type: 'task', task: implTaskName.value } : undefined
    case 'openPlan':
      return { action: a, type: 'task', task: props.milestone.spec.name }
    case 'openPipeline':
      return pipelineURL.value ? { action: a, type: 'ext', href: pipelineURL.value } : undefined
    case 'openMR':
      return item.value?.mergeRequestURL ? { action: a, type: 'ext', href: item.value.mergeRequestURL } : undefined
    case 'openCompanion':
      return companion.value?.mrURL ? { action: a, type: 'ext', href: companion.value.mrURL } : undefined
  }
  if (!canChat.value) return undefined
  if (a.target === 'implement' && !implTaskName.value) return undefined
  if (a.ownerOnly && !canMerge.value) return undefined
  if (a.id === 'skip' && !issue.value) return skipOptions.value.length ? { action: a, type: 'skipSelect' } : undefined
  return pauseCommand(a, ctx.value) ? { action: a, type: 'command' } : undefined
}

// exits: the ways out (an operator without them gets the kind's buttons).
// The action row then keeps the links; the remedies bring the commands.
const exits = computed(() => (props.hold ? props.hold.exits : ap.value?.exits) || [])
// asked: the pilot's question about this problem shows beside the card.
const asked = computed(() =>
  (props.milestone.prompts ?? []).some(
    (p) => p.kind === 'assessment' && promptWaits(p) && (p.issueIID ?? 0) === (props.hold?.iid ?? ap.value?.pauseIssue ?? 0),
  ),
)
const fixes = computed(() => summaryFixes(kind.value, summary.value, exits.value, asked.value))
const way = computed(() => wayOut(exitsBeside(exits.value, fixes.value)))
const remedyLinks = computed(() => ({
  milestone: props.milestone.webURL,
  mergeRequest: item.value?.mergeRequestURL,
  issue: issue.value ? issueURL.value : undefined,
  companion: companion.value?.mrURL,
}))
const remedies = computed(() =>
  way.value.remedies.map((r) => ({
    ...r,
    shown: r.action ? usable(r.action) : undefined,
    href: r.link ? remedyLinks.value[r.link] : undefined,
  })),
)
// A hold's Resume says what the operator starts with it (resumeRemedy).
const all = computed(() =>
  pauseActions(kind.value, issue.value || undefined, exits.value, !!props.hold).map((a) =>
    a.id === 'resume' && props.hold ? { ...a, label: resumeLabel(props.hold.resumeRemedy) } : a,
  ),
)
const shown = computed(() => all.value.map(usable).filter((s): s is Shown => !!s))
// refused: why the operator refuses Resume here (a needsInput hold, or the
// milestone pause over one, without a new push or instruction); its button
// is disabled with the reason as visible text (D1022-P3).
const refused = computed(() => resumeRefusal(props.hold, ap.value))
const refusedId = useId()
const blocked = (a: PauseAction) => a.id === 'resume' && !!refused.value
const isResume = (s?: Shown) => s?.action.id === 'resume'
// resumeShown: a Resume button shows (the action row only without a prompt).
const resumeShown = computed(() => remedies.value.some((r) => isResume(r.shown)) || (!prompt.value && shown.value.some(isResume)))
const mergeAction = computed(
  () => [...shown.value, ...remedies.value.map((r) => r.shown)].find((s) => s?.action.confirm)?.action,
)
// The pause has commands this user cannot send without the chat grant.
const commandsHidden = computed(
  () =>
    !canChat.value &&
    (all.value.some((a) => a.target !== 'link') ||
      fixes.value.some((f) => f.cmd) ||
      way.value.remedies.some((r) => r.kind === 'command' && deskCommand(r.command))),
)

// Sending: one command at a time; the card follows the last one sent. A later
// pause of the same issue is another one, so when it began is in the key.
const state = useSendState<{ id: number; task: string; label: string }, PauseActionID | null>(
  `pause:${props.namespace}/${props.name}/${props.milestone.spec.name}/${props.hold ? 'hold' : 'pause'}-${issue.value}@${props.hold ? props.hold.since : props.since}`,
  null,
)
const { sending, error: postError, sent, answer } = state
// busy: a post in flight and, with a host, one the operator has not taken.
const host = inject(answerHost, null)
const busy = computed(() => sending.value ?? (host && sent.value && answer.value.state === 'pending' ? 'sent' : null))
let seq = 0

// Merge anyway confirms first, naming the head it will send.
const confirmHead = ref('')

function label(a: PauseAction, cmd: ChatCommand): string {
  return (cmd.cmd === 'skip' || cmd.cmd === 'resume' || cmd.cmd === 'retryjobs') && cmd.issue ? `${a.label} #${cmd.issue}` : a.label
}

async function send(a: PauseAction, cmd: ChatCommand) {
  if (busy.value) return
  const task = a.target === 'implement' ? implTaskName.value : props.milestone.spec.name
  if (!task) return
  const body = JSON.stringify(cmd)
  // A failed post keeps its key: retrying the same body reuses it.
  const { unsent } = state
  const clientKey =
    unsent && unsent.task === task && unsent.body === body ? unsent.clientKey : crypto.randomUUID()
  state.unsent = { task, body, clientKey }
  sending.value = a.id
  postError.value = ''
  const shown = { id: crypto.randomUUID(), label: label(a, cmd), task }
  emit('answer', { ...shown, send: 'sending' })
  try {
    const r = await postTaskChat(props.namespace, props.name, task, { body, clientKey, kind: 'command' })
    state.unsent = null
    confirmHead.value = ''
    sent.value = { id: r.id, task, label: label(a, cmd) }
    answer.value = { state: 'pending' }
    emit('answer', { ...shown, send: 'sent' })
    void loadAnswer()
  } catch (e) {
    postError.value = chatPostError(e)
    emit('answer', { ...shown, send: 'failed', error: postError.value })
  } finally {
    sending.value = null
  }
}

function run(a: PauseAction) {
  if (a.confirm) {
    confirmHead.value = head.value
    return
  }
  const cmd = pauseCommand(a, ctx.value)
  if (cmd) void send(a, cmd)
}

function sendFix(f: Fix) {
  if (f.cmd) void send({ id: f.key as PauseActionID, label: f.text, target: 'spec' }, f.cmd)
}

function confirmMerge(a: PauseAction) {
  const cmd = pauseCommand(a, { ...ctx.value, head: confirmHead.value })
  if (cmd) void send(a, cmd)
}

function skipPicked(a: PauseAction) {
  const n = Number(skipIssue.value)
  const cmd = pauseCommand(a, { issue: n })
  if (cmd) void send(a, cmd)
}

// loadAnswer looks for the operator's answer in the command's task chat;
// live updates bring it (the reply lands before the task changes).
async function loadAnswer() {
  const s = sent.value
  if (!s || answer.value.state !== 'pending') return
  const mine = ++seq
  try {
    const page = await getTaskChat(props.namespace, props.name, s.task, { limit: 50 })
    if (mine !== seq || sent.value !== s) return
    answer.value = commandAnswer(page.messages, s.id)
  } catch {
    /* best-effort; the next live update tries again */
  }
}

watch(
  () => live.version,
  () => void loadAnswer(),
)
onMounted(loadAnswer)

// act: an action button, 44 px high on phones.
const act = { color: 'neutral', variant: 'outline', size: 'sm', class: 'min-h-11 justify-center tablet:min-h-0' } as const
// skipSelect: the skip select, 16 px and 44 px high on phones.
const skipSelect = {
  placeholder: 'issue…',
  'aria-label': 'Issue to skip',
  trailingIcon: 'i-lucide-chevron-down',
  selectedIcon: 'i-lucide-check',
  class: 'min-h-11 max-w-full min-w-0 tablet:min-h-0 tablet:max-w-[28ch]',
  ui: { base: 'text-base tablet:text-meta', item: 'min-h-11 tablet:min-h-0' },
} as const
// stack: a row of controls, a column on phones.
const stack = 'flex min-w-0 flex-col items-stretch gap-1.5 tablet:flex-row tablet:flex-wrap tablet:items-center tablet:gap-2'
const wrap = '[overflow-wrap:anywhere]'
</script>

<template>
  <section
    v-if="ap"
    class="mt-3 flex min-w-0 flex-col gap-2 rounded-(--radius) border border-l-3 border-(--border) bg-(--surface) px-4 py-3.5 [&>p]:m-0"
    :class="progress ? 'border-l-(--tone-info-fg)' : 'border-l-(--tone-warning-fg)'"
    data-pause-card
    :data-hold="hold?.iid"
  >
    <p v-if="titled.label" class="text-meta text-(--text-2)" data-kind>{{ titled.label }}</p>
    <h2 v-if="heading && summary" class="m-0" :class="wrap"><Markdown mode="inline" :text="heading" /></h2>
    <h2 v-else-if="heading" class="m-0">{{ heading }}</h2>
    <!-- The summary's why says more than the operator's reason. -->
    <template v-if="noReason || summary?.why" />
    <Markdown v-else-if="reason" :class="wrap" :text="reason" />
    <p v-else-if="!kind" class="muted">Waiting for a human.</p>
    <p v-if="pauseExplain(kind)" class="muted">{{ pauseExplain(kind) }}</p>

    <div v-if="release" class="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
      <span>Final release</span>
      <code v-if="release.releasedSHA || release.sha" class="faint">
        {{ (release.releasedSHA || release.sha || '').slice(0, 7) }}
      </code>
      <span v-if="release.issues?.length" class="muted" :class="wrap">
        contains {{ release.issues.map((n) => `#${n}`).join(', ') }}
      </span>
    </div>
    <Markdown v-if="releaseReason" :class="wrap" :text="releaseReason" />

    <div v-if="issue" class="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
      <ExtLink :href="issueURL">#{{ issue }}</ExtLink>
      <span v-if="issueTitle" :class="wrap">{{ issueTitle }}</span>
      <ExtLink v-if="item?.mergeRequestURL" :href="item.mergeRequestURL">
        {{ item.mergeRequestIID ? `!${item.mergeRequestIID}` : 'MR' }}
      </ExtLink>
      <code v-if="head" class="faint">{{ head.slice(0, 7) }}</code>
      <CompanionChip v-if="companion" :companion="companion" />
    </div>

    <ul v-if="limitLines.length" class="m-0 pl-[18px]">
      <li v-for="l in limitLines" :key="l">{{ l }}</li>
    </ul>
    <p v-if="endsBy && !exits.length" class="faint">{{ endsBy }}</p>
    <UAlert
      v-if="ap.waitingFor && !hold"
      :color="alertColor('info')"
      variant="subtle"
      class="px-3 py-2"
      :description="`A run is working on #${ap.waitingFor} now.`"
    />
    <p v-if="override" class="muted">
      Merge anyway was given by {{ override.by }} <RelTime :time="override.at" />.
    </p>

    <ProblemProgress v-if="progress && !told" :progress="progress" />
    <ProblemSummary v-if="report" :report="report" />

    <PromptCard v-if="prompt" :key="promptKey(prompt)" :namespace="namespace" :name="name" :prompt="prompt" :facts="facts" :unanchored="unanchored" @answer="emit('answer', $event)" />

    <component :is="progress ? 'details' : 'div'" v-if="exits.length || fixes.length || (!prompt && shown.length)" class="flex min-w-0 flex-col gap-2" data-actions>
    <summary v-if="progress" class="min-h-11 cursor-pointer py-3 text-(--text-2) tablet:min-h-0 tablet:py-0">Step in yourself</summary>
    <div v-if="exits.length || fixes.length" data-way-out>
      <h3 v-if="fixes.length || way.remedies.length" class="my-1 text-sm">What you can do</h3>
      <ProblemFixes v-if="fixes.length" class="mb-2" :fixes="fixes" :can-send="canChat" :sending="busy" @fix="sendFix" />
      <ul v-if="way.remedies.length" class="m-0 mb-2 flex list-none flex-col gap-2.5 p-0 tablet:gap-1.5">
        <li v-for="r in remedies" :key="r.id" class="flex min-w-0 flex-col gap-0.5">
          <span :class="stack">
            <span v-if="r.shown?.type === 'skipSelect'" :class="stack">
              <USelect v-model="skipIssue" :items="skipItems" v-bind="skipSelect" :disabled="!!busy" />
              <UButton
                v-bind="act"
                :disabled="!!busy || !skipIssue"
                :label="sending === r.shown.action.id ? '…' : r.shown.action.label"
                @click="skipPicked(r.shown.action)"
              />
            </span>
            <UButton
              v-else-if="r.shown"
              v-bind="act"
              :disabled="!!busy || (r.shown.action.confirm && !!confirmHead) || blocked(r.shown.action)"
              :aria-describedby="blocked(r.shown.action) ? refusedId : undefined"
              :label="sending === r.shown.action.id ? '…' : r.shown.action.label"
              @click="run(r.shown.action)"
            />
            <code v-else-if="r.elsewhere" :class="wrap">{{ agentCommand(r.command, ctx) }}</code>
            <span v-if="r.shown || !r.elsewhere" :class="wrap">{{ r.text }}</span>
            <span v-else :class="wrap">{{ r.elsewhere }}</span>
            <ExtLink v-if="r.href" class="min-h-11 tablet:min-h-0" :href="r.href">open</ExtLink>
          </span>
          <span class="faint">→ {{ r.does }}</span>
        </li>
      </ul>
      <template v-if="way.auto.length">
        <h3 class="my-1 text-sm">What ends it by itself</h3>
        <ul v-if="way.auto.length" class="m-0 mb-2 flex list-none flex-col gap-1.5 p-0">
          <li v-for="e in way.auto" :key="e.id" class="flex min-w-0 flex-col gap-0.5">
            <span class="flex min-w-0 flex-wrap items-center gap-2">
              <span :class="wrap">{{ e.when }}</span>
              <Badge :tone="e.tone">{{ e.chip }}</Badge>
            </span>
            <span v-if="e.detail" class="muted" :class="wrap"><LocalText :text="e.detail" /></span>
            <span class="faint">→ {{ e.does }}</span>
          </li>
        </ul>
      </template>
    </div>

    <div v-if="!prompt && shown.length" class="mt-1" :class="stack" data-pause-actions>
      <template v-for="s in shown" :key="s.action.id">
        <UButton
          v-if="s.type === 'task'"
          v-bind="act"
          :to="{ name: 'task', params: { namespace, name, task: s.task } }"
          :label="s.action.label"
        />
        <UButton
          v-else-if="s.type === 'ext' && safeURL(s.href)"
          v-bind="act"
          :to="safeURL(s.href)"
          target="_blank"
          :label="s.action.label"
        />
        <span v-else-if="s.type === 'skipSelect'" :class="stack">
          <USelect v-model="skipIssue" :items="skipItems" v-bind="skipSelect" :disabled="!!busy" />
          <UButton
            v-bind="act"
            :disabled="!!busy || !skipIssue"
            :label="sending === s.action.id ? '…' : s.action.label"
            @click="skipPicked(s.action)"
          />
        </span>
        <UButton
          v-else-if="s.type === 'command'"
          v-bind="act"
          :disabled="!!busy || (s.action.confirm && !!confirmHead) || blocked(s.action)"
          :aria-describedby="blocked(s.action) ? refusedId : undefined"
          :label="sending === s.action.id ? '…' : s.action.label"
          @click="run(s.action)"
        />
      </template>
    </div>
    </component>

    <p v-if="refused && resumeShown" :id="refusedId" class="muted" :class="wrap" data-resume-refused>Resume is refused: <LocalText :text="refused" /></p>

    <UAlert v-if="mergeAction && confirmHead" :color="alertColor('warning')" variant="subtle" class="px-3 py-2" data-confirm>
      <template #description>
        <span :class="wrap">
          Merge <code>{{ confirmHead.slice(0, 7) }}</code> without a full review? CI, MR state and approvals still apply.
        </span>
      </template>
      <template #actions>
        <span :class="stack">
          <UButton
            v-bind="act"
            color="primary"
            variant="solid"
            :disabled="!!busy"
            :label="sending === mergeAction.id ? '…' : 'Confirm'"
            @click="confirmMerge(mergeAction)"
          />
          <UButton v-bind="act" :disabled="!!busy" label="Cancel" @click="confirmHead = ''" />
          </span>
      </template>
    </UAlert>

    <p v-if="sent" :class="wrap" role="status">
      <strong>{{ sent.label }}:</strong>
      <span v-if="answer.state === 'pending'" class="faint"> sent…</span>
      <span v-else-if="answer.state === 'failed'" class="text-(--tone-danger-fg)"> <LocalText :text="answer.reason" /></span>
      <span v-else-if="answer.redacted" class="muted"> answered</span>
      <span v-else class="whitespace-pre-wrap"> {{ answer.text }}</span>
    </p>
    <p v-if="postError" class="text-(--tone-danger-fg)" role="alert">{{ postError }}</p>
    <p v-if="commandsHidden && !prompt" class="faint">
      Commands need Desk chat, or <code>/agent …</code> on the
      <ExtLink v-if="milestone.tracking" :href="milestone.tracking.webURL">tracking issue</ExtLink>
      <template v-else>tracking issue</template>.
    </p>
  </section>
</template>
