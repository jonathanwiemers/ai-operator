<script setup lang="ts">
// One card of the live map (docs/specs/desk-live-map.spec.md, "The look"): its
// link, its edge and its colour. What it says is in a component per kind.
// MapCanvas gives its place and the room its face was laid out for. Texts are
// untrusted and cut: nothing scrolls in a card.
//
// The card's link lies below the face, which lets every click through but on
// its own buttons (pointer-events-auto). So no face may sit under the link,
// whatever stacks as one.
import UIcon from '@nuxt/ui/components/Icon.vue'
import { computed, type Component } from 'vue'
import type { MapCard } from '../generated/views'
import type { Step } from './camera'
import { describe, markOf, type Segment } from './describe'
import { closeUp, plainClick, type Room } from './face'
import MapAgent from './MapAgent.vue'
import MapIssue from './MapIssue.vue'
import MapMerge from './MapMerge.vue'
import MapMerged from './MapMerged.vue'
import MapMark from './MapMark.vue'
import MapMilestone from './MapMilestone.vue'
import MapPipeline from './MapPipeline.vue'
import MapPlan from './MapPlan.vue'
import MapProject from './MapProject.vue'
import MapRelease from './MapRelease.vue'
import type { Form, Layout } from './places'

const props = defineProps<{
  card: MapCard
  form: Form
  step: Step
  room: Room
  now: number
  current: boolean
  // small: too small for a click or the focus, or covered; its milestone stands
  // for it.
  small: boolean
  marked: boolean
  hot: boolean
  connected: { word: string; cards: MapCard[] }[]
  agent?: MapCard
  bar?: Segment[]
  head?: number
  next: boolean
  alone: boolean
  // merged stands for the merged issues in this milestone while their rows are
  // too low to read.
  merged?: ReturnType<Layout['merged']['get']>
}>()
const emit = defineEmits<{ open: [card: MapCard, e: MouseEvent] }>()

function onClick(e: MouseEvent) {
  if (plainClick(e)) emit('open', props.card, e)
}
const text = computed(() => describe(props.card, props.now))
// needs: it needs you, by an item on this card or, for a project, on any in it.
const needs = computed(() => text.value.tone === 'warning')
const label = computed(() => `${[text.value.kind, text.value.ref, text.value.title].filter(Boolean).join(' ')}, ${text.value.word}`)
const to = computed(() => ({ name: 'map' as const, query: { at: props.card.id } }))

const faces: Record<Form, Component> = { pill: MapProject, sheet: MapMilestone, plan: MapPlan, work: MapIssue, ticket: MapIssue, line: MapIssue, release: MapRelease, merge: MapMerge, agent: MapAgent, pipeline: MapPipeline }
const close = computed(() => closeUp(props))
// far: only its colour and a sign; a release is one at every size. Close by a card is paper, and its state an
// edge, a sign and a word.
const far = computed(() => props.form !== 'release' && props.form !== 'line' && (props.room.h < 15 || (props.step === 0 && props.form !== 'agent' && props.form !== 'pipeline')))
// A sheet, and an issue in work, keep their soft fill until there is more to
// read than a title.
const soft = computed(() => far.value || (props.step < 2 && (props.form === 'sheet' || props.form === 'work')))
const round = computed(() => props.form === 'agent' || props.form === 'pipeline' || (props.form === 'pill' && !close.value))
// tiny: too low for its icon. It gets the sign of its state, unless it only
// waits, and but for a milestone a fill only when it needs you: a filled block
// without a word or a sign says nothing.
const tiny = computed(() => far.value && props.room.h < 15)
const mark = computed(() => markOf(props.card, text.value.tone))
const markColour = { needs: '', run: 'text-(--tone-progress-fg)', done: 'text-(--tone-success-fg)', fail: 'text-(--tone-danger-fg)', pause: 'text-(--text-2)', off: 'text-(--text-2)', wait: 'text-(--text-2)' }
const softLook = {
  neutral: 'border-(--border-strong) bg-(--surface)',
  muted: 'border-(--border) bg-(--surface) text-(--text-2)',
  info: 'border-transparent bg-(--tone-info-bg) text-(--tone-info-fg)',
  progress: 'border-transparent bg-(--tone-progress-bg) text-(--tone-progress-fg)',
  success: 'border-transparent bg-(--tone-success-bg) text-(--tone-success-fg)',
  warning: '',
  danger: 'border-transparent bg-(--tone-danger-bg) text-(--tone-danger-fg)',
}
const look = computed(() => {
  const { form } = props
  const dashed = form === 'plan' ? 'border-dashed' : ''
  if (form === 'release' && !close.value) return ''
  if (form === 'line' && !close.value) return needs.value ? 'border-(--map-needs) bg-(--surface)' : 'border-transparent'
  if (needs.value) {
    const solid = soft.value || (!close.value && form !== 'work' && form !== 'sheet' && form !== 'agent')
    return [dashed, 'border-(--map-needs)', solid ? 'bg-(--accent-2) text-(--on-accent-2)' : 'bg-(--surface)']
  }
  if (form === 'agent' || form === 'pipeline') return 'border-(--border-strong) bg-(--surface)'
  if (tiny.value && form !== 'sheet') return [dashed, softLook.neutral]
  if (soft.value) return [dashed, softLook[text.value.tone]]
  return [dashed, form === 'plan' ? 'border-(--map-rest)' : 'border-(--border-strong)', 'bg-(--surface)']
})
// The edge of an issue in work, and of every card close up.
const edge = computed(() => {
  if (far.value || !(props.form === 'work' || (close.value && !round.value && props.form !== 'sheet'))) return ''
  if (needs.value) return 'bg-(--map-needs)'
  return { neutral: 'bg-(--map-rest)', muted: 'bg-(--border-strong)', info: 'bg-(--tone-info-fg)', progress: 'bg-(--tone-progress-fg)', success: 'bg-(--tone-success-fg)', warning: '', danger: 'bg-(--tone-danger-fg)' }[text.value.tone]
})
const corner = computed(() => (round.value ? 'rounded-full' : far.value || props.form === 'line' ? 'rounded-sm' : props.form === 'sheet' || close.value ? 'rounded-lg' : 'rounded-md'))
</script>

<template>
  <!-- A card on its own keeps 24 px for a click, however small it is drawn. -->
  <RouterLink v-if="!small" :to="to" class="absolute z-1 cursor-pointer outline-none!" :class="[corner, 'inset-x-[min(0px,(100%-24px)/2)] inset-y-[min(0px,(100%-24px)/2)]']" :aria-label="label" :aria-current-value="current ? 'location' : 'false'" data-map-link draggable="false" @click="onClick" />
  <article class="pointer-events-none absolute inset-0 z-2 overflow-clip [contain:strict]" :class="[form !== 'release' || close ? 'border' : '', look, corner, hot && !small && 'border-(--focus)!']" :data-step="step" :data-state="card.state" :data-form="form">
    <span v-if="edge" class="absolute inset-y-0 left-0 w-[2.5px]" :class="edge" />
    <MapMark v-if="tiny && mark !== 'wait'" :mark="mark" class="absolute inset-0 m-auto aspect-square h-[80%]! w-auto!" :class="markColour[mark]" />
    <UIcon v-else-if="far && room.h >= 15" :name="needs ? 'i-lucide-hand' : text.icon" class="absolute inset-0 m-auto size-[min(1.25rem,60%)]" />
    <component :is="faces[form]" v-if="!far" :card="card" :text="text" :form="form" :step="step" :room="room" :now="now" :current="current" :connected="connected" :agent="agent" :bar="bar" :head="head" :alone="alone" :next="next" />
    <MapMerged v-if="merged" :cards="merged.cards" :area="merged.area" />
  </article>
  <!-- A card that needs an owner lies in this one, which does not say so itself. -->
  <span v-if="marked && !needs" class="pointer-events-none absolute z-3 size-2.5 rounded-full border-2 border-(--surface-2) bg-(--map-needs)" :class="form === 'sheet' ? '-top-1 -right-1' : '-top-0.5 right-1.5'" data-map-marked aria-hidden="true" />
</template>
