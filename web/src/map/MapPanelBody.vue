<script setup lang="ts">
// What the live map's panel shows of a card (docs/specs/desk-live-map.spec.md,
// decisions 11 to 15): its name and state, what needs an owner, and the text
// box with its conversation. The panel follows the card in view, but stays with
// its own while one of its boxes has the focus or a text, and then offers to
// switch. A card that is gone keeps its place here until then. While a question
// can be answered, the text box is behind a button, so no answer is written
// into it.
import UButton from '@nuxt/ui/components/Button.vue'
import { computed, nextTick, onBeforeUnmount, onMounted, provide, ref, shallowReactive, shallowRef, useTemplateRef, watch } from 'vue'
import { answerHost } from '../answerHost'
import { session } from '../api'
import { getLooseIssues, getMilestone, getPlan, getPlans, getProject, getTask } from '../client'
import type { MapCard, MapLink, PlanView, PromptView } from '../generated/views'
import { useResource } from '../live'
import { textEntry } from '../textEntry'
import { planNewTo, planStartProjects } from '../planStart'
import { useTranscript } from '../useTranscript'
import { useKeyboardInset } from '../ui/useKeyboardInset'
import { describe } from './describe'
import { draftsOf, hasDraft, moveDraft, openBox } from './drafts'
import { stateLook } from './face'
import MapLines from './MapLines.vue'
import MapSeal from './MapSeal.vue'
import MapNeeds from './MapNeeds.vue'
import MapPanelDrafts from './MapPanelDrafts.vue'
import MapTalk from './MapTalk.vue'
import { loads } from './needs'
import { focusBox, intoView, keptSend, showBox, type Opened, type PanelState, type Place } from './panelState'
import { chatOffText, follow, nextReader, readersOf, subjectOf } from './readers'
import { opensAfter, useIssueRun } from './useIssueRun'

const props = defineProps<{
  cards: MapCard[]
  links: MapLink[]
  now: number
  // view is the card in view; opened the card the panel was last opened on,
  // with where the focus goes; state what it is about since then.
  view: string | null
  opened: Opened
  state: PanelState
  // others is how many things need the owner on the other cards.
  others: (id: string | null) => number
  // back is the address the connection to GitLab returns to; connectFailure why the
  // last one did not work.
  back: (id: string | null) => string
  connectFailure: string
}>()
// held: the panel has the focus or a text, so the camera keeps still.
// coming: a plan was started here, whose card the camera goes to once it is there;
// null when one writes the next one by then.
const emit = defineEmits<{ close: []; next: [id: string | null]; go: [id: string]; held: [held: boolean]; coming: [id: string | null] }>()

const byID = computed(() => new Map(props.cards.map((c) => [c.id, c])))
const get = (id: string) => byID.value.get(id)
const { shown, subject, reader, picked, talk, answers } = props.state
draftsOf(session.me!.username)
// again: only the width changed, so everything stays.
const again = props.state.opened === props.opened
if (!again) begin(props.opened.id)
function begin(id: string | null) {
  subject.value = null
  shown.value = id
  picked.value = ''
  reader.value = null
  talk.value = false
  answers.clear()
}
watch(
  [shown, byID, () => props.links],
  ([id]) => {
    const c = id ? get(id) : undefined
    if (c) subject.value = subjectOf(c, get, props.links)
    else if (!id) subject.value = null
  },
  { immediate: true, flush: 'sync' },
)
const card = computed(() => subject.value?.card ?? null)
const gone = computed(() => !!shown.value && !!card.value && !get(shown.value))
const text = computed(() => card.value && describe(card.value, props.now))
const needs = computed(() => (gone.value ? [] : (card.value?.needs ?? [])))

// Who reads the box.
const running = (task: string) => props.cards.some((c) => c.agentInfo?.role === 'implement' && c.agentInfo.task === task)
// On a project and on the whole map a text starts a plan. One in a project that the
// operator has not created yet would have no card: that is for the New plan page.
const starts = computed(() => !card.value || card.value.kind === 'project')
const overview = useResource(() => (starts.value ? 'plans' : null), () => getPlans(), ['project'])
const startable = computed(() => planStartProjects(overview.data.value?.projects ?? []))
const readers = computed(() => readersOf(subject.value, running, hasDraft, startable.value.filter((p) => !p.dormant)))
// noPlan is why there is no box for one.
const noPlan = computed(() => {
  if (overview.notFound.value) return 'Desk chat is off, so no plan starts here.'
  if (overview.error.value) return `The projects could not be loaded: ${overview.error.value}`
  if (!overview.data.value) return 'Loading…'
  return card.value ? `Your roles may not start a plan in ${card.value.project}.` : 'You may not start a plan in any project on the map.'
})
const box = computed(() => (reader.value ? openBox(reader.value.id) : null))
const writing = computed(() => !!box.value && (!!box.value.text.trim() || box.value.sending))

// Where the focus is: a click elsewhere moves it for a moment, so it is looked
// at a little later. The menu of To: lies outside the panel.
const root = useTemplateRef<HTMLElement>('root')
const focus = ref<Place>(again ? props.state.focus : '')
if (focus.value === 'talk') talk.value = true
const menu = ref(false)
let soon: number | undefined
function look() {
  const on = document.activeElement
  focus.value = !on || !root.value?.contains(on) ? '' : on.closest('[data-map-box]') ? 'talk' : on.matches('[data-prompt] textarea') ? 'answer' : 'panel'
  props.state.prompt = (focus.value === 'answer' && on?.closest<HTMLElement>('[data-prompt]')?.dataset.prompt) || ''
}
function onFocus() {
  window.clearTimeout(soon)
  look()
}
// The blur of a box that goes with this panel says nothing: at another width
// the next one has the focus by then.
let leaves = false
function onBlur() {
  window.clearTimeout(soon)
  if (leaves) return
  soon = window.setTimeout(look, 200)
}

// The answers one writes to questions are kept like the text of the box.
const chatOff = ref(false)
provide(answerHost, {
  draft: (p: PromptView) => {
    const id = `answer:${p.target.namespace}/${p.target.task}/${p.id}@${p.postedAt}`
    answers.add(id)
    return openBox(id)
  },
  closed: () => (chatOff.value ? `${chatOffText} Answer in GitLab.` : ''),
  asks: (card, can) => void (can === false ? asking.delete(card) : asking.set(card, can)),
  kept: keptSend,
})
// The questions one can answer now, null for a page that may have one.
const asking = shallowReactive(new Map<symbol, boolean | null>())
const asked = computed(() => [...asking.values()].includes(true))
const talks = computed(() => !asking.size || talk.value || writing.value || focus.value === 'talk' || !!props.connectFailure)
const instead = computed(() => ({ agent: 'agent', planner: 'planner', new: 'planner', pilot: 'pilot', queue: 'pilot' })[reader.value?.kind ?? 'pilot'])

// The panel stays with its card while one writes; the camera also while the
// focus is on a button here.
const holds = computed(() => menu.value || writing.value || focus.value === 'talk' || focus.value === 'answer' || (!!needs.value.length && [...answers].some(hasDraft)))
watch(() => holds.value || !!focus.value, (v) => emit('held', v), { immediate: true })
watch(writing, (v) => v && emit('coming', null))
onBeforeUnmount(() => {
  leaves = true
  props.state.focus = focus.value
  window.clearTimeout(soon)
  emit('held', false)
})

const title = useTemplateRef<HTMLElement>('title')
// wants is the box that takes the focus once it is there: 'talk' the text box,
// 'box' the answer to a question if there is one, else the text box. need is
// the key of what one clicked in the card, which comes into view then.
const wants = ref<'' | 'box' | 'talk'>('')
const need = ref('')
const blocks = useTemplateRef<InstanceType<typeof MapNeeds>>('blocks')
let prompt = ''
function turnTo(id: string | null) {
  if (id === shown.value) return
  begin(id)
  wants.value = need.value = ''
  // The button one was on may be gone with its card.
  if (focus.value === 'panel') void nextTick(() => root.value?.contains(document.activeElement) || title.value?.focus({ preventScroll: true }))
}
// An answered button is gone without a word about the focus it had.
watch(() => props.view, look, { flush: 'sync' })
const place = computed(() => follow(shown.value, props.view, holds.value))
watch(place, (p) => turnTo(p.card), { immediate: true })
watch(
  [readers, () => writing.value || focus.value === 'talk', picked],
  ([list, holds]) => (reader.value = nextReader(list, reader.value, { held: holds, picked: picked.value, drafted: hasDraft })),
  { immediate: true, flush: 'sync' },
)
const choices = computed(() => (reader.value && !readers.value.some((r) => r.id === reader.value!.id) ? [...readers.value, reader.value] : readers.value))
function pick(id: string) {
  const to = choices.value.find((r) => r.id === id)
  if (!to || !reader.value) return
  moveDraft(reader.value.id, id)
  picked.value = id
  reader.value = to
}

// The last lines of the agent one writes to, above the box. They neither come nor go
// while the focus is in it, so it does not move while one types. When the run ends they
// stay with the issue, though its pilot reads the box then.
const issueOf = computed(() => {
  const s = subject.value
  return s?.task ? props.cards.find((c) => c.kind === 'issue' && c.namespace === s.card.namespace && c.project === s.card.project && (c.issueInfo?.transcript?.task ?? c.issueInfo?.task) === s.task) : undefined
})
// linesOf is the issue whose lines show, empty without one.
const linesOf = computed<string>((was) => {
  const c = issueOf.value
  if (!c || !talks.value) return ''
  const runs = !!c.issueInfo?.transcript
  const typing = focus.value === 'talk'
  const show = reader.value?.kind === 'agent' ? was === c.id || (runs && (was === undefined || !typing)) : was === c.id && (!runs || typing)
  return show ? c.id : ''
})
const { of: transcript, over } = useIssueRun(() => issueOf.value, () => !!linesOf.value)
const { stream } = useTranscript(() => transcript.value, opensAfter, () => !over.value)

// What the buttons and the box need to know loads when the panel shows it.
const from = computed(() => loads(needs.value))
const project = computed(() => card.value && ([card.value.namespace, card.value.project] as const))
const milestoneIID = computed(() => (reader.value?.kind === 'pilot' ? reader.value.milestoneIID : from.value.milestone) || 0)
const milestone = useResource(
  () => (project.value && milestoneIID.value ? ([...project.value, milestoneIID.value] as const) : null),
  ([namespace, name, iid]) => getMilestone(namespace, name, iid),
  ['project', 'task'],
)
const loose = useResource(
  () => (project.value && (reader.value?.kind === 'queue' || from.value.queue) ? project.value : null),
  ([namespace, name]) => getLooseIssues(namespace, name),
  ['task'],
)
const plan = useResource(
  () => (project.value && subject.value?.plan ? ([...project.value, subject.value.plan.name] as const) : null),
  ([namespace, name, id]) => getPlan(namespace, name, id),
  ['plan'],
)
const task = useResource(
  () => (project.value && reader.value?.kind === 'agent' ? ([...project.value, reader.value.task!] as const) : null),
  ([namespace, name, id]) => getTask(namespace, name, id),
  ['task'],
)
// The drafts stand above the text box: they stay as they are while there is a text in
// it, so it does not move under one's hands. What one does to them shows at once.
const drafted = shallowRef<PlanView | null>(null)
watch([plan.data, writing], ([v, writes]) => {
  if (!writes || drafted.value?.name !== v?.name) drafted.value = v
})
const onDrafts = (v: PlanView) => (plan.data.value = drafted.value = v)
// Only the project says whether the chat is off for everybody.
const detail = useResource(
  () => (project.value && ((milestone.data.value && !milestone.data.value.permissions?.chat) || (loose.data.value && !loose.data.value.take)) ? project.value : null),
  ([namespace, name]) => getProject(namespace, name),
  ['project'],
)
watch(detail.data, (d) => (chatOff.value = !!d?.chatOff))
const views = computed(() => ({ milestone: milestone.data.value, loose: loose.data.value, plan: plan.data.value, task: task.data.value, chatOff: chatOff.value }))
// lost: a page did not load at all; an older answer stays while a new one fails.
const lost = (r: { data: { value: unknown }; error: { value: string | null }; notFound: { value: boolean } }) => !r.data.value && (!!r.error.value || r.notFound.value)
const failure = computed(() => {
  const r = [milestone, loose, plan, task].find(lost)
  return r && (r.error.value ? `This could not be loaded: ${r.error.value}` : 'This is not there any more.')
})
const needsLost = computed(() => (!!from.value.milestone && lost(milestone)) || (from.value.queue && lost(loose)))

// The focus on opening: the title, and from there the answer to the question, or
// the text box. After a new width it is back in the box it was in.
async function arrive(to: string) {
  need.value = props.state.opened === props.opened ? '' : (props.opened.need ?? '')
  props.state.opened = props.opened
  if (!to) return
  prompt = to === 'answer' ? props.state.prompt : ''
  wants.value = to === 'panel' || !(reader.value || needs.value.length || (starts.value && !overview.data.value)) ? '' : to === 'talk' ? 'talk' : 'box'
  await nextTick()
  if (focus.value !== 'talk' && focus.value !== 'answer') title.value?.focus({ preventScroll: true })
}
watch(
  // Every question is here before the one that had the focus is looked for.
  () => wants.value === 'box' && asked.value && !(prompt && [...asking.values()].includes(null)),
  async (go) => {
    if (!go) return
    await nextTick()
    const cards = [...(root.value?.querySelectorAll<HTMLElement>('[data-prompt]') ?? [])].filter((c) => c.querySelector('textarea, [data-prompt-option]'))
    const card = cards.find((c) => c.dataset.prompt === prompt) ?? cards[0]
    const box = card?.querySelector<HTMLElement>('textarea') ?? card?.querySelector<HTMLElement>('[data-prompt-option]')
    if (box) focusBox(box)
    wants.value = ''
  },
  { flush: 'post' },
)
// What stands above the block of a need has loaded by then, so it stays there.
// With the keyboard the focus goes on from the title to it, but not to the
// first one, which comes right after the title.
watch(
  () => !!need.value && !!blocks.value && ![...asking.values()].includes(null),
  async (go) => {
    if (!go) return
    await nextTick()
    const el = blocks.value?.blockOf(need.value)
    need.value = ''
    if (!el) return
    intoView(el)
    if (document.activeElement !== title.value || !el.previousElementSibling?.matches('[data-map-need]')) return
    el.tabIndex = -1
    el.focus({ preventScroll: true })
  },
  { flush: 'post' },
)
function write() {
  talk.value = true
  wants.value = 'talk'
}
watch(
  () => props.opened,
  (o) => {
    turnTo(o.id)
    void arrive(o.focus)
  },
)
onMounted(() => arrive(again ? props.state.focus || 'panel' : props.opened.focus))

// A keyboard that comes up leaves the text one writes, and its button, in the
// window.
useKeyboardInset()
const keep = (e?: Event) => {
  const on = document.activeElement
  if (textEntry(on) && root.value?.contains(on)) showBox(on!, e?.type === 'input')
}
onMounted(() => window.visualViewport?.addEventListener('resize', keep))
onBeforeUnmount(() => window.visualViewport?.removeEventListener('resize', keep))
// The box grows with the text, after the next tick.
const grown = (e: Event) => requestAnimationFrame(() => keep(e))

const nameOf = (id: string) => {
  const c = get(id)
  const t = c && describe(c, props.now)
  return t ? (t.kind === 'Agent' || !t.ref ? t.title : t.ref) : 'the card in view'
}
</script>

<template>
  <div ref="root" class="map-panel flex min-h-0 min-w-0 flex-1 flex-col" data-map-panel data-scroll="panel" :data-map-panel-card="shown ?? ''" @focusin="onFocus" @focusout="onBlur" @input="grown">
    <header class="flex items-start gap-2 border-b border-(--border) py-3 ps-4 pe-2">
      <div class="grid min-w-0 flex-1 gap-1">
        <p v-if="text" class="m-0 flex min-w-0 flex-wrap items-center gap-x-1.5 text-map-note text-(--text-2)" data-map-panel-state>
          <span class="flex items-center gap-1.5 text-(--word)" :class="stateLook[text.mark]" data-map-panel-word><MapSeal v-if="card" :kind="card.kind" :mark="text.mark" class="-my-px h-4" />{{ text.word }}</span><span aria-hidden="true">·</span><span>{{ text.kind }}</span><span v-if="text.ref" class="font-mono">{{ text.ref }}</span>
        </p>
        <h2 ref="title" tabindex="-1" class="m-0 line-clamp-3 text-map-title font-medium wrap-anywhere focus:outline-none">{{ text?.title || 'The whole map' }}</h2>
      </div>
      <UButton color="neutral" variant="ghost" icon="i-lucide-x" aria-label="Close" class="max-tablet:min-w-11 max-tablet:justify-center" data-map-panel-close @click="emit('close')" />
    </header>

    <div class="grid min-h-0 flex-1 content-start gap-4 overflow-y-auto px-4 py-3 text-map" data-scroll="panel">
      <p v-if="gone" class="m-0 text-(--text-2)" role="status" data-map-gone>{{ card?.kind === 'agent' ? 'This run has ended.' : 'This card has left the map.' }}{{ writing ? ' Your text stays here.' : '' }}</p>
      <div v-if="place.offer" class="flex flex-wrap items-center gap-2" data-map-switch>
        <span class="min-w-0 flex-1 text-(--text-2)">The map has moved on.</span>
        <UButton color="neutral" variant="outline" size="sm" class="max-w-full" :ui="{ label: 'truncate' }" :label="`Switch to ${nameOf(place.offer)}`" @click="emit('go', place.offer)" />
      </div>
      <p v-if="failure" class="m-0 text-(--tone-danger-fg)" role="alert">{{ failure }}</p>

      <MapNeeds
        v-if="card && !gone"
        ref="blocks"
        :key="card.id"
        :card="card"
        :needs="needs"
        :milestone="milestone.data.value"
        :loose="loose.data.value"
        :plan="plan.data.value"
        :failed="needsLost"
        :chat-off="chatOff"
        :now="now"
        :others="others(shown)"
        @next="emit('next', shown)"
        @reload="loose.reload"
        @plan="plan.reload"
      />

      <MapPanelDrafts v-if="card && subject?.plan && drafted && !gone" :namespace="card.namespace" :project="card.project" :plan="drafted" :plan-i-d="subject.plan.id" :draft="subject.plan.draft" @view="onDrafts" />
      <MapLines v-if="transcript" :stream="stream" :over="over" :rows="3" row="1.35lh" />
      <MapTalk
        v-if="reader && box && talks"
        :key="reader.id"
        :reader="reader"
        :choices="choices"
        :box="box"
        :views="views"
        :back="back(shown)"
        :failure="connectFailure"
        :wants="wants === 'talk' || (wants === 'box' && !asking.size)"
        @pick="pick"
        @menu="(v) => (menu = v)"
        @focused="wants = ''"
        @started="(id) => emit('coming', id)"
        @view="onDrafts"
      />
      <div v-else-if="reader">
        <UButton v-if="asked" color="neutral" variant="ghost" size="sm" icon="i-lucide-message-square" class="max-w-full whitespace-normal text-start" :label="`Write to the ${instead} instead`" data-map-write @click="write" />
      </div>
      <div v-else-if="starts" class="grid gap-2 text-(--text-2)" data-map-nobody>
        <p class="m-0" role="status">{{ noPlan }}</p>
        <p v-if="startable.length && !card" class="m-0"><RouterLink :to="planNewTo()">The New plan page</RouterLink> has projects that are not on the map yet.</p>
        <p class="m-0">Go to a milestone, an issue, an agent or a plan to write to who works on it.</p>
      </div>
      <p v-else-if="!needs.length" class="m-0 text-(--text-2)" data-map-nobody>Nobody reads messages here. Go to a milestone, an issue or a plan.</p>
    </div>
  </div>
</template>

<!-- Scoped: they load with the panel, not with the initial stylesheet. -->
<style scoped>
/* The type of the map, also in the cards the other pages share. */
.map-panel {
  --text-xs: var(--text-map);
  --text-meta: var(--text-map);
  --text-sm: var(--text-map-title);
}
@media (max-width: 759.98px) {
  .map-panel :deep(button),
  .map-panel :deep(a[data-slot='base']) {
    min-height: 44px;
  }
}
/* With a keyboard on the screen, or a phone held sideways, the card's title
   scrolls away, so the text and its Send button have the whole height. */
@media (max-height: 22.5rem) {
  .map-panel[data-scroll] {
    display: block;
    overflow-y: auto;
  }
  .map-panel > [data-scroll] {
    overflow: visible;
  }
}
.map-panel > [data-scroll] {
  grid-template-columns: minmax(0, 1fr);
}
/* The box and the cards bring paddings for a page; the panel has its own. */
.map-panel :deep(.composer.chat) {
  margin: 0;
  padding: 0;
}
.map-panel :deep([data-pause-card]) {
  margin-top: 0;
}
</style>
