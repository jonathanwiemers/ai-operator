<script setup lang="ts">
import { errorMessage } from '../format'
import UAlert from '@nuxt/ui/components/Alert.vue'
import { alertColor } from '../badgeTone'
// The decision review wizard (R7): one step per decision with the
// preselected option, Other, a step list, and a last step with the summary,
// more text and Send. It works on the decisions it opened on, so a poll does
// not change a step under the owner; the picks stay in sessionStorage.
// Back and Next (Send on the summary) are in the header, which does not
// scroll, and the window's top edge is fixed: the buttons stay under the
// pointer however long a step is (docs/specs/plan-decision-buttons.spec.md).
import { computed, defineAsyncComponent, nextTick, onUnmounted, ref, watch } from 'vue'
import { chatPostError } from '../api'
import { DecisionsChanged, getPlan, postPlanChat } from '../client'
import * as w from '../planWizard'
import { maxOther } from '../planWizard'
import UButton from '@nuxt/ui/components/Button.vue'
import UTextarea from '@nuxt/ui/components/Textarea.vue'
import URadioGroup from '@nuxt/ui/components/RadioGroup.vue'
import Badge from './Badge.vue'
import Markdown from './Markdown.vue'
import type { PlanDecision } from '../generated/api'
import type { PlanView } from '../generated/views'
import { useBackClose } from '../ui/useBackClose'

const UModal = defineAsyncComponent(() => import('@nuxt/ui/components/Modal.vue'))
const props = defineProps<{ namespace: string; name: string; plan: string; view: PlanView }>()
const emit = defineEmits<{ sent: []; view: [PlanView] }>()
const open = defineModel<boolean>('open', { required: true })
const [decisions, picks, clientKey, text, tried] = [ref<PlanDecision[]>([]), ref<w.Picks>({}), ref(''), ref(''), ref<string>()]
const [step, marked, error, busy] = [ref(0), ref<string[]>([]), ref(''), ref(false)]
const key = () => w.wizardKey(props.namespace, props.name, props.plan)
const d = computed(() => decisions.value[step.value])
const pick = computed(() => (d.value ? w.pickOf(d.value, picks.value) : 0))
const pre = computed(() => (d.value ? w.preselect(d.value) : null))
const sum = computed(() => w.summary(decisions.value, picks.value))
const blocked = computed(() => w.wizardBlocked(props.view.phase))
const setPick = (p: w.WizardPick) => d.value && (picks.value = { ...picks.value, [d.value.id]: { version: d.value.version, pick: p } })
// The radio group's values: an option's index, or "other" for a written answer.
const pickItems = computed(() => [
  ...(d.value?.options ?? []).map((o, i) => ({ value: String(i), label: o })),
  { value: 'other', label: 'Other' },
])
const pickValue = computed(() => (typeof pick.value === 'string' ? 'other' : String(pick.value)))
const pickUi = {
  legend: 'sr-only',
  fieldset: 'flex min-w-0 flex-col gap-1',
  item: 'flex min-h-11 min-w-0 items-center gap-2 rounded-(--radius-sm) bg-(--surface-2) px-2.5',
  wrapper: 'flex min-w-0 flex-1 self-stretch',
  label: 'flex min-w-0 flex-1 cursor-pointer items-center gap-2 font-normal text-(--text)',
}

// Full screen on phones (the search palette's rule).
const phone = window.matchMedia('(max-width: 759.98px)')
const fullscreen = ref(phone.matches)
const onPhone = () => (fullscreen.value = phone.matches)
phone.addEventListener('change', onPhone)
onUnmounted(() => phone.removeEventListener('change', onPhone))

// Send appears where Next was, so it is off for half a second after Next
// opened the summary: a double click must not send. The sync watcher clears
// the hold before next() sets it, so Send is already off when it first shows.
const held = ref(false)
let holdTimer: ReturnType<typeof setTimeout> | undefined
function release() {
  clearTimeout(holdTimer)
  held.value = false
}
function next() {
  step.value++
  if (step.value !== decisions.value.length) return
  held.value = true
  holdTimer = setTimeout(release, 500)
}
watch([step, open], release, { flush: 'sync' })
onUnmounted(release)

// A new step starts at its top; an error on the same step comes into view.
// After a reload the summary's index can be a new decision's: the ID tells.
const root = ref<HTMLElement>()
const scroller = () => root.value?.parentElement // the modal's body
watch([step, () => d.value?.id, error], ([s, id], [oldStep, oldID]) => {
  if (s !== oldStep || id !== oldID) scroller()?.scrollTo({ top: 0, behavior: 'instant' })
  else if (error.value) root.value?.querySelector('[data-wizard-error]')?.scrollIntoView({ block: 'nearest' })
}, { flush: 'post' })
// A text box that grows with its text shrinks while it measures itself, also
// after the next tick, which would move a body scrolled to its end: the content
// keeps its height until the next frame. The browser still scrolls to the caret.
// No @input.capture: Vue's listeners skip an event another one saw in the same
// millisecond, so the text box would miss it.
function holdHeight() {
  const el = root.value
  if (!el) return
  el.style.minHeight = `${el.offsetHeight}px`
  requestAnimationFrame(() => (el.style.minHeight = ''))
}
watch(root, (el) => el?.addEventListener('input', holdHeight, true))

// The top edge is fixed and the window grows downwards. The theme's own
// maximum height is behind `sm:`, a breakpoint style.css removes.
const modalUi = {
  overlay: 'z-40',
  content: 'z-40 tablet:top-8 tablet:max-h-[calc(100dvh-4rem)] tablet:max-w-2xl tablet:translate-y-0',
  // The theme's min-height lets a long question squeeze the header to one line.
  header: 'flex-wrap shrink-0',
  // The title's line, as high as the X (44 px on phones, where style.css also
  // keeps the title clear of it).
  wrapper: 'flex min-h-11 basis-full items-center tablet:min-h-8 tablet:pe-10',
  body: 'min-w-0',
}

useBackClose(open)
function take(list: PlanDecision[], old: w.Picks) {
  [decisions.value, picks.value] = [list, w.mergePicks(old, list)]
}
watch(open, (o) => {
  if (!o) return
  const s = w.readPicks(key())
  take(props.view.decisions ?? [], s?.picks ?? {})
  ;[clientKey.value, text.value, tried.value, marked.value, error.value] = [s?.clientKey || crypto.randomUUID(), s?.text ?? '', s?.tried, [], '']
  step.value = w.firstStep(decisions.value)
}, { immediate: true })
const keep = () => w.writePicks(key(), { clientKey: clientKey.value, picks: picks.value, text: text.value, tried: tried.value })
watch([picks, text], () => open.value && keep())

async function send() {
  const empty = w.emptyOther(decisions.value, picks.value)
  if (empty >= 0) {
    [step.value, error.value] = [empty, 'Write your answer under Other, or pick an option.']
    return
  }
  [busy.value, error.value] = [true, '']
  const [body, answers] = [text.value.trim(), w.answersFrom(decisions.value, picks.value)]
  const says = w.triedOf(body, answers)
  if (tried.value && tried.value !== says) clientKey.value = crypto.randomUUID()
  tried.value = says
  keep()
  try {
    await postPlanChat(props.namespace, props.name, props.plan,
      { body, clientKey: clientKey.value, kind: 'message', decisions: answers })
    w.writePicks(key(), null)
    open.value = false
    emit('sent')
  } catch (e) {
    if (e instanceof DecisionsChanged) await reload()
    else error.value = chatPostError(e)
  } finally {
    busy.value = false
    // Send was off meanwhile and lost the focus, and Escape is for the dialog.
    await nextTick()
    if (open.value && document.activeElement === document.body) document.querySelector<HTMLElement>('[data-wizard-send]')?.focus()
  }
}
// reload after a 409: keep the picks of unchanged versions, mark the rest.
async function reload() {
  try {
    const v = await getPlan(props.namespace, props.name, props.plan)
    emit('view', v)
    marked.value = w.changedIds(decisions.value, v.decisions ?? [])
    take(v.decisions ?? [], picks.value)
    step.value = Math.max(0, decisions.value.findIndex((x) => marked.value.includes(x.id)))
    error.value = 'The decisions changed; check the marked steps'
  } catch (e) {
    error.value = errorMessage(e)
  }
}
</script>

<template>
  <UModal v-model:open="open" :title="w.wizardButton(decisions).label" :fullscreen="fullscreen"
    :dismissible="!busy" :ui="modalUi">
    <template #actions>
      <div class="flex basis-full items-center gap-1.5" data-wizard-buttons>
        <UButton class="min-h-11" color="neutral" variant="outline" label="Back" :disabled="step === 0" @click="step--" />
        <UButton v-if="d" class="ml-auto min-h-11" label="Next" @click="next" />
        <UButton v-else class="ml-auto min-h-11" :label="busy ? '…' : 'Send'" :disabled="busy || !!blocked || held" data-wizard-send @click="send" />
      </div>
    </template>
    <template #body>
      <div ref="root" class="flex min-w-0 flex-col gap-3 text-sm" data-plan-wizard>
        <nav class="flex flex-wrap gap-1" aria-label="Steps">
          <UButton v-for="(x, i) in decisions" :key="x.id" class="min-h-11 min-w-11 justify-center" size="sm" :label="x.id"
            :color="marked.includes(x.id) ? 'warning' : 'neutral'" :variant="step === i ? 'solid' : 'outline'"
            :aria-current="step === i ? 'step' : undefined" data-wizard-step @click="step = i" />
          <UButton class="min-h-11" size="sm" color="neutral" :variant="d ? 'outline' : 'solid'" label="Summary"
            :aria-current="d ? undefined : 'step'" @click="step = decisions.length" />
        </nav>
        <UAlert v-if="error" role="alert" data-wizard-error :color="alertColor('warning')" variant="subtle" class="mt-3 [overflow-wrap:anywhere]" :description="error" />
        <section v-if="d" :key="d.id" class="flex min-w-0 flex-col gap-2" data-wizard-decision>
          <span class="text-(--text-3)" data-wizard-position>{{ step + 1 }} of {{ decisions.length }}</span>
          <h3 class="m-0 text-base [overflow-wrap:anywhere]"><Markdown :text="d.title" mode="inline" /> <span class="text-(--text-3)">{{ d.id }}</span></h3>
          <Markdown :text="d.question" />
          <div v-if="d.why" class="text-(--text-2)"><strong>Why</strong> <Markdown :text="d.why" /></div>
          <div class="flex min-w-0 flex-col gap-1">
            <URadioGroup
              :key="d.id"
              legend="Your answer"
              :name="`pick-${d.id}`"
              :items="pickItems"
              :model-value="pickValue"
              :ui="pickUi"
              @update:model-value="(v: string) => setPick(v === 'other' ? '' : Number(v))"
            >
              <template #label="{ item }">
                <template v-if="item.value === 'other'">Other</template>
                <template v-else>
                  <Markdown class="min-w-0 flex-1 [overflow-wrap:anywhere]" :text="item.label" mode="inline" data-wizard-option />
                  <Badge v-if="pre?.index === Number(item.value)" class="flex-none" :tone="pre.mark === 'Signed off' ? 'success' : 'info'" data-wizard-mark>{{ pre.mark }}</Badge>
                </template>
              </template>
            </URadioGroup>
            <UTextarea v-if="typeof pick === 'string'" :model-value="pick" :maxlength="maxOther" :rows="3" autoresize
              aria-label="Your answer" :ui="{ root: 'w-full', base: 'text-base tablet:text-sm' }" @update:model-value="(t: string) => setPick(t)" />
          </div>
        </section>
        <section v-else class="flex min-w-0 flex-col gap-2" data-wizard-summary>
          <strong>{{ sum.kept.length }} kept, {{ sum.changed.length }} changed</strong>
          <ul class="m-0 flex list-none flex-col gap-1 p-0">
            <li v-for="r in sum.changed" :key="r.id" class="[overflow-wrap:anywhere]" data-wizard-changed>
              {{ r.id }} {{ r.title }}: changed to <Markdown :text="r.pick" mode="inline" />
            </li>
            <li v-for="r in sum.kept" :key="r.id" class="text-(--text-2) [overflow-wrap:anywhere]" data-wizard-kept>{{ r.id }} {{ r.title }}: kept</li>
          </ul>
          <UAlert v-if="view.drafts.some((d) => d.by === 'owner' && !d.createdMilestoneIID)" data-wizard-owner-edit :color="alertColor('warning')" variant="subtle" class="mt-3" description="You edited a draft since the agent's last turn; the agent gets your edit." />
          <UTextarea v-model="text" :rows="3" autoresize placeholder="More for the agent (optional)" aria-label="More for the agent"
            :ui="{ root: 'w-full', base: 'text-base tablet:text-sm' }" />
          <span v-if="blocked" class="text-(--text-2)">{{ blocked }}</span>
        </section>
      </div>
    </template>
  </UModal>
</template>
