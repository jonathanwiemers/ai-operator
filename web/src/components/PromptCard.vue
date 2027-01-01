<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import UTextarea from '@nuxt/ui/components/Textarea.vue'
import { computed, inject, nextTick, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { useRoute, type RouteLocationRaw } from 'vue-router'
import { answerHost } from '../answerHost'
import { usePromptAnswer } from '../promptAnswer'
import { keepThroughSignIn } from '../signInDraft'
import {
  answerAtClock,
  answerAtText,
  canAnswerText,
  closedOptions,
  diffBlock,
  promptAnchor,
  promptOpen,
  promptOptions,
  promptStatus,
  promptWaits,
  readFirst,
  readOnlyText,
  recommendedOption,
  retryWarning,
  shortDiff,
  shortStatus,
  textBox,
  thenText,
} from '../promptCard'
import { absTime } from '../format'
import { useNow } from '../live'
import type { Facts } from '../generated/problem'
import type { AnswerEvent } from '../problemThread'
import type { PromptView } from '../types'
import Truncated from '../ui/Truncated.vue'
import { announce } from '../ui/useAnnounce'
import Badge from './Badge.vue'
import Markdown from './Markdown.vue'
import PromptToDo from './PromptToDo.vue'
import RelTime from './RelTime.vue'

// PromptCard is one question to the owners (docs/contributing/web-ui.md, "Prompt card").
//
// In full (the task page, the Cockpit, pause cards): the question, its
// context, the options (recommended first, a detail line each), a text box
// when it takes free text, and who answered it. One click on an option, or
// the text box, sends an answer command to the prompt's target task: the
// buttons and the text box give way to "✓ <label> · sending…" at once, come
// back with the error when the answer fails, and stay away ("· sent") once
// it went through. A closed card shows only the chosen option with its
// actions, the outcome and who closed it why; the other options fold.
//
// An option with steps is work for the owner, as its choice runs nothing: a
// label, the badge "By hand", the steps and a neutral button, never the primary
// one. Chosen, the card stays as their to-do with the steps (PromptToDo). An
// option that changes an issue's description shows the diff, open when short.
//
// compact (compact pause cards): the question on one line, the recommended
// option as a button (a link to the full card when its owner must read it first: readFirst), the take time when the operator will answer, and
// "more…" to the full card (`to`).
//
// The question, context, options and answers are untrusted: text, or
// markdown without HTML.
const props = defineProps<{
  namespace: string
  name: string
  prompt: PromptView
  compact?: boolean
  // to: where "more…" of the compact card leads.
  to?: RouteLocationRaw
  // unanchored: a copy of a card shown elsewhere with the anchor.
  unanchored?: boolean
  // facts: the problem's facts (the problem thread); a retry option warns when
  // they show uncommitted lines (retryWarning).
  facts?: Facts
  // inRow: the card shares a row with other actions (the Loose issues queue).
  // The text box is behind a button and Send is neutral; only with 'primary'
  // the recommended option is the primary button.
  inRow?: 'primary' | 'neutral'
}>()

const anchor = computed(() => promptAnchor(props.prompt.id))
const open = computed(() => promptOpen(props.prompt))
const options = computed(() => promptOptions(props.prompt))
const closed = computed(() => closedOptions(props.prompt))
const recommended = computed(() => recommendedOption(props.prompt))
const status = computed(() => promptStatus(props.prompt))
const badge = computed(() => shortStatus(props.prompt))
const host = inject(answerHost, null)
const readOnly = computed(() => readOnlyText(props.prompt) && (host?.closed() || readOnlyText(props.prompt)))
const withText = computed(() => canAnswerText(props.prompt))
const box = computed(() => textBox(props.prompt))
const then = computed(() => thenText(props.prompt))
const clickable = computed(() => open.value && props.prompt.canAnswer)
// waits: the question or the to-do is an owner's.
const waits = computed(() => promptWaits(props.prompt))

// answer: the answer on its way and how it went (the problem thread shows
// it as the owner's message, Decision 8).
const emit = defineEmits<{ answer: [e: AnswerEvent] }>()

// label names the answer on its way.
const { sending, error, sent, answer, label: picked, busy, send } = usePromptAnswer(
  () => ({ namespace: props.namespace, name: props.name }),
  () => props.prompt,
)

// settling: from the click until the answer failed (the buttons come back then).
const settling = computed(() => !!sending.value || (!!sent.value && answer.value.state !== 'failed'))
if (host) {
  const card = Symbol(props.prompt.id)
  watch(() => waits.value && props.prompt.canAnswer && !(open.value && settling.value), (can) => host.asks(card, can), { immediate: true })
  onUnmounted(() => host.asks(card, false))
}
const settled = computed(() => !sending.value && answer.value.state === 'answered')
const failure = computed(() =>
  error.value || (sent.value && answer.value.state === 'failed' ? `${sent.value.label}: ${answer.value.reason}` : ''),
)

// The answer takes away the option or text box that had focus: focus goes
// to the "✓ … sending…" line, so a keyboard or screen reader user stays in
// the card, and back to the first option when the answer fails. A failure
// is said at once (useAnnounce.ts); the error line shows it.
const statusLine = ref<HTMLElement | null>(null)
function refocus(to: () => HTMLElement | null | undefined) {
  void nextTick(() => to()?.focus({ preventScroll: true }))
}
watch(failure, (e) => {
  if (e) announce(e, { assertive: true })
})

async function answerWith(label: string, choice: { option: string } | { text: string }): Promise<boolean> {
  if (busy.value) return false
  const held = !!el.value?.contains(document.activeElement)
  picked.value = label
  const shown = { id: crypto.randomUUID(), label, task: props.prompt.target.task }
  emit('answer', { ...shown, send: 'sending' })
  const sending = send(choice)
  if (held) refocus(() => statusLine.value)
  const ok = await sending
  if (held && !ok) {
    // The first option, not a Show more of the context above it.
    const back = 'text' in choice ? 'textarea' : '[data-prompt-option]'
    refocus(() => (el.value?.contains(document.activeElement) ? null : el.value?.querySelector<HTMLElement>(back)))
  }
  emit('answer', ok ? { ...shown, send: 'sent' } : { ...shown, send: 'failed', error: error.value })
  return ok
}

function pick(o: { id: string; label: string }) {
  void answerWith(o.label, { option: o.id })
}

// The host keeps the text by its question, as the card may go away meanwhile.
const own = reactive({ text: '' })
const draft = computed(() => host?.draft(props.prompt) ?? own)
const text = computed({ get: () => draft.value.text, set: (v) => (draft.value.text = v) })
if (!host) keepThroughSignIn(() => `prompt:${props.namespace}/${props.name}/${props.prompt.id}`, text)

// In a row the text box opens on a click, and is open when it has text.
const writing = ref(!props.inRow || !!text.value)
function write() {
  writing.value = true
  refocus(() => el.value?.querySelector('textarea'))
}
async function sendText() {
  const from = draft.value
  if (await answerWith(text.value.trim() || 'your answer', { text: text.value })) from.text = ''
}

// A Desk link from GitLab ends in #prompt-<id>: scroll to the full card
// once it is there.
const route = useRoute()
const el = ref<HTMLElement | null>(null)
function scrollIfLinked() {
  if (!props.compact && !props.unanchored && route.hash === `#${anchor.value}`) {
    void nextTick(() => el.value?.scrollIntoView({ block: 'start' }))
  }
}
onMounted(scrollIfLinked)
watch(() => route.hash, scrollIfLinked)

// replacedTo: the card of the prompt that replaced this one. A hash link
// without ?tab=: milestoneTabFromRoute opens the tab that holds the card.
const replacedTo = computed(() =>
  status.value.replacedBy ? { hash: `#${promptAnchor(status.value.replacedBy)}` } : undefined,
)

const now = useNow()
const takeAt = computed(() => answerAtText(props.prompt, now.value))
const takeClock = computed(() => answerAtClock(props.prompt, now.value))
const takeTitle = computed(() => absTime(props.prompt.answerAt))

const small = 'text-meta'

// A long context is clamped to six lines; the button opens it in place.
const contextEl = ref<HTMLElement | null>(null)
const contextOpen = ref(false)
const contextClipped = ref(false)
function measureContext(): void {
  const e = contextEl.value
  if (e && !contextOpen.value) contextClipped.value = e.scrollHeight > e.clientHeight
}
onMounted(measureContext)
watch(() => [props.prompt.context, open.value], () => nextTick(measureContext), { flush: 'post' })
const err = 'm-0 text-meta text-(--tone-danger-fg)'
</script>

<template>
  <section
    :id="compact || unanchored ? undefined : anchor"
    ref="el"
    :data-prompt="prompt.id"
    class="card flex min-w-0 scroll-mt-3 flex-col border-l-3 [&>p]:m-0"
    :class="[
      waits ? 'border-l-(--tone-warning-fg)' : 'border-l-(--border-strong)',
      compact ? 'gap-1.5 px-3.5 py-2.5' : 'gap-2 px-3.5 py-3',
    ]"
  >
    <template v-if="compact">
      <div class="flex min-w-0 items-baseline gap-2">
        <code>{{ prompt.id }}</code>
        <Truncated class="min-w-0 flex-1 font-semibold">
          <Markdown mode="inline" :text="prompt.question" />
        </Truncated>
      </div>
      <div class="flex min-w-0 items-center gap-2">
        <span v-if="open && settling" ref="statusLine" role="status" tabindex="-1" class="min-w-0 flex-1 truncate text-(--text-2) focus:outline-none" :class="small">
          ✓ {{ picked }} · {{ settled ? 'sent' : 'sending…' }}
        </span>
        <RouterLink v-else-if="clickable && recommended && readFirst(recommended) && to" :to="to" class="min-w-0 flex-1 truncate" :class="small">{{ readFirst(recommended) }}</RouterLink>
        <UButton
          v-else-if="clickable && recommended && !readFirst(recommended)"
          color="primary"
          class="max-w-full min-w-0"
          :ui="{ label: 'truncate' }"
          :label="recommended.label"
          @click="pick(recommended)"
        />
        <span v-else-if="!open" class="min-w-0 flex-1 truncate text-(--text-2)" :class="small">{{ status.text }}</span>
        <span v-else-if="readOnly" class="min-w-0 flex-1 truncate text-(--text-3)" :class="small">{{ readOnly }}</span>
        <span
          v-if="takeClock && clickable && recommended && !settling"
          class="whitespace-nowrap text-(--text-3)"
          :class="small"
          :title="takeTitle"
        >{{ takeClock }}</span>
        <span class="flex-1" />
        <RouterLink v-if="to" :to="to" class="whitespace-nowrap" :class="small">more…</RouterLink>
      </div>
    </template>

    <template v-else>
      <div class="flex flex-wrap items-center gap-2 text-meta">
        <code>{{ prompt.id }}</code>
        <Badge :tone="status.tone">{{ badge }}</Badge>
        <span v-if="prompt.issueIID" class="text-(--text-3)">#{{ prompt.issueIID }}</span>
        <span v-if="prompt.mrIID" class="text-(--text-3)">!{{ prompt.mrIID }}</span>
        <span class="flex-1" />
        <span class="text-(--text-3)"><RelTime :time="prompt.postedAt" /></span>
      </div>
      <Markdown class="font-semibold wrap-anywhere" :text="prompt.question" />
      <div v-if="prompt.context && open" class="rounded-(--radius-sm) bg-(--surface-2) px-2 py-1.5">
        <div ref="contextEl" :class="{ 'line-clamp-6': !contextOpen }" data-prompt-context>
          <Markdown :class="small" :text="prompt.context" />
        </div>
        <UButton
          v-if="(contextClipped || contextOpen) && !settling"
          variant="link"
          size="xs"
          class="px-0"
          color="neutral"
          :aria-expanded="contextOpen"
          :label="contextOpen ? 'Show less' : 'Show more'"
          @click="contextOpen = !contextOpen"
        />
      </div>

      <template v-if="open && settling">
        <p ref="statusLine" role="status" tabindex="-1" class="font-[650] wrap-anywhere focus:outline-none">✓ {{ picked }} · {{ settled ? 'sent' : 'sending…' }}</p>
        <Markdown
          v-if="settled && answer.state === 'answered' && !answer.redacted"
          :class="small"
          :text="answer.text"
        />
      </template>

      <template v-else-if="open">
        <ul class="m-0 grid list-none gap-2 p-0">
          <li v-for="o in options" :key="o.id" class="flex min-w-0 flex-wrap items-center gap-x-1.5 gap-y-1">
            <template v-if="o.steps">
              <span class="min-w-0 max-w-full font-[650] wrap-anywhere">{{ o.label }}</span>
              <Badge tone="neutral">By hand</Badge>
            </template>
            <UButton
              v-else-if="clickable"
              :color="o.recommended && inRow !== 'neutral' ? 'primary' : 'neutral'"
              :variant="o.recommended && inRow !== 'neutral' ? 'solid' : 'outline'"
              class="max-w-full text-left font-[550] wrap-anywhere"
              data-prompt-option
              @click="pick(o)"
            >
              {{ o.label }}
            </UButton>
            <span v-else class="max-w-full rounded-(--radius-sm) border border-(--border-strong) px-2.5 py-1.5 font-medium wrap-anywhere">
              {{ o.label }}
            </span>
            <span v-for="(t, i) in o.tags" :key="t" class="text-xs text-(--text-3)">{{ i ? `· ${t}` : t }}</span>
            <p v-if="o.consequence" class="m-0 basis-full text-meta text-(--text-2) wrap-anywhere" data-consequence>{{ o.consequence }}</p>
            <p v-if="retryWarning(o, facts)" class="m-0 basis-full text-meta font-medium text-(--tone-warning-fg) wrap-anywhere" data-retry-warning>
              {{ retryWarning(o, facts) }}
            </p>
            <Markdown v-if="o.detail" class="basis-full text-meta text-(--text-2) wrap-anywhere" :text="o.detail" />
            <template v-if="o.steps">
              <div class="basis-full text-meta text-(--text-2) wrap-anywhere" data-steps>
                <Markdown :text="o.steps" />
              </div>
              <p class="m-0 basis-full text-meta text-(--text-2)">Choosing this runs nothing. The steps stay here as your to-do until you say that they are done.</p>
              <UButton
                v-if="clickable"
                color="neutral"
                variant="outline"
                class="min-h-11 tablet:min-h-0"
                data-prompt-option
                label="I'll do this myself"
                :aria-label="`I'll do this myself: ${o.label}`"
                @click="pick(o)"
              />
            </template>
            <p v-for="(a, i) in o.actions" :key="i" class="m-0 basis-full text-meta text-(--text-3) wrap-anywhere">
              → {{ a }}
            </p>
            <details v-if="o.changes" :open="shortDiff(o.changes)" class="min-w-0 basis-full text-meta" data-changes>
              <summary class="min-h-11 cursor-pointer py-3 text-(--text-2) tablet:min-h-0 tablet:py-0">What changes in the text</summary>
              <Markdown class="[&_pre]:whitespace-pre-wrap [&_pre]:wrap-anywhere" :text="diffBlock(o.changes)" />
            </details>
          </li>
        </ul>

        <p v-if="then" class="text-(--text-2)" :class="small" data-then>{{ then }}</p>
        <p v-if="takeAt && !settling" class="text-(--text-2)" :class="small" :title="takeTitle">{{ takeAt }}</p>

        <UButton v-if="withText && !writing" color="neutral" variant="outline" class="min-h-11 w-fit tablet:min-h-0" label="Answer in your own words" @click="write" />
        <form v-else-if="withText" class="grid gap-1.5" @submit.prevent="sendText">
          <UTextarea
            v-model="text"
            :rows="2"
            autoresize
            :maxrows="10"
            :placeholder="box.placeholder"
            :aria-label="`Answer ${prompt.id} in your words`"
            :ui="{ root: 'w-full', base: 'text-base/5 tablet:text-sm/5' }"
          />
          <div class="flex flex-wrap items-center gap-2">
            <span class="min-w-0 flex-[1_1_160px] text-xs text-(--text-3)">{{ box.hint }}</span>
            <UButton type="submit" :color="inRow ? 'neutral' : 'primary'" :variant="inRow ? 'outline' : 'solid'" class="justify-center" label="Send" :disabled="!text.trim()" />
          </div>
        </form>

        <p v-if="readOnly" class="text-(--text-3)">{{ readOnly }}</p>
      </template>

      <!-- closed: the choice with its actions, the outcome, the label; the rest folds -->
      <template v-else>
        <ul v-if="closed.shown.length" class="m-0 grid list-none gap-2 p-0">
          <li v-for="o in closed.shown" :key="o.id" class="flex min-w-0 flex-wrap items-center gap-x-1.5 gap-y-1">
            <span v-if="prompt.toDo" class="max-w-full font-[650] wrap-anywhere">{{ o.label }}</span>
            <span v-else class="max-w-full rounded-(--radius-sm) border border-(--tone-success-fg) px-2.5 py-1.5 font-[650] wrap-anywhere">
              <span aria-label="chosen">✓ </span>{{ o.label }}
            </span>
            <div v-if="o.steps" class="basis-full text-meta text-(--text-2) wrap-anywhere" data-steps>
              <p v-if="!prompt.toDo" class="m-0 font-medium">By hand:</p>
              <Markdown :text="o.steps" />
            </div>
            <p v-for="(a, i) in o.actions" :key="i" class="m-0 basis-full text-meta text-(--text-3) wrap-anywhere">
              → {{ a }}
            </p>
            <details v-if="o.changes" class="min-w-0 basis-full text-meta" data-changes>
              <summary class="min-h-11 cursor-pointer py-3 text-(--text-2) tablet:min-h-0 tablet:py-0">What changes in the text</summary>
              <Markdown class="[&_pre]:whitespace-pre-wrap [&_pre]:wrap-anywhere" :text="diffBlock(o.changes)" />
            </details>
          </li>
        </ul>
        <PromptToDo v-if="prompt.toDo && prompt.canAnswer" :namespace="namespace" :name="name" :prompt="prompt" :in-row="inRow" />
        <p v-else-if="readOnly" class="text-(--text-3)">{{ readOnly }}</p>
        <Markdown v-if="prompt.answer?.text && prompt.state === 'answered'" :class="small" :text="prompt.answer.text" />
        <Markdown v-if="prompt.answer?.outcome" :class="small" :text="prompt.answer.outcome" />
      </template>

      <p :class="[small, waits && 'text-(--text-2)']">
        <template v-if="replacedTo">
          Replaced by <RouterLink :to="replacedTo">{{ status.replacedBy }}</RouterLink>
        </template>
        <template v-else>{{ status.text }}</template>
        <template v-if="!open && status.at"> · <RelTime :time="status.at" /></template>
      </p>

      <details v-if="!open && closed.folded.length" :class="small">
        <summary class="min-h-11 cursor-pointer py-3 text-(--text-2) tablet:min-h-0 tablet:py-0">{{ closed.fold }} ({{ closed.folded.length }})</summary>
        <ul class="m-0 mt-2 grid list-none gap-2 p-0">
          <li v-for="o in closed.folded" :key="o.id" class="flex min-w-0 flex-wrap items-center gap-x-1.5 gap-y-1">
            <span class="max-w-full rounded-(--radius-sm) border border-(--border-strong) px-2.5 py-1.5 font-medium wrap-anywhere">
              {{ o.label }}
            </span>
            <span v-for="(t, i) in o.tags" :key="t" class="text-xs text-(--text-3)">{{ i ? `· ${t}` : t }}</span>
            <Markdown v-if="o.detail" class="basis-full text-meta text-(--text-2) wrap-anywhere" :text="o.detail" />
            <p v-for="(a, i) in o.actions" :key="i" class="m-0 basis-full text-meta text-(--text-3) wrap-anywhere">
              → {{ a }}
            </p>
          </li>
        </ul>
      </details>
    </template>
    <p v-if="failure" :class="err">{{ failure }}</p>
  </section>
</template>
