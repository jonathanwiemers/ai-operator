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
import { comesAfter, describe, markOf, type Mark, type Segment } from './describe'
import { closeUp, plainClick, unnamed, type Room } from './face'
import MapAgent from './MapAgent.vue'
import MapIssue from './MapIssue.vue'
import MapMerge from './MapMerge.vue'
import MapMerged from './MapMerged.vue'
import MapMark from './MapMark.vue'
import MapMilestone from './MapMilestone.vue'
import MapNow from './MapNow.vue'
import MapPipeline from './MapPipeline.vue'
import MapPlan from './MapPlan.vue'
import MapProject from './MapProject.vue'
import MapRelease from './MapRelease.vue'
import type { Area, Form, Layout } from './places'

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
  of?: string
  // lost are the cards it comes after without an arrow that says so.
  lost: MapCard[]
  agent?: MapCard
  bar?: Segment[]
  head?: number
  alone: boolean
  // merged stands for the merged issues in this milestone while they are too
  // small to read, work for the one at work while its tile does not say enough.
  merged?: ReturnType<Layout['stands']['get']>
  work?: { card: MapCard; agent?: MapCard; area: Area }
}>()
const emit = defineEmits<{ open: [card: MapCard, e: MouseEvent] }>()

function onClick(e: MouseEvent) {
  if (plainClick(e)) emit('open', props.card, e)
}
const text = computed(() => describe(props.card, props.now))
// needs: it needs you, by an item on this card or, for a project, on any in it.
const needs = computed(() => text.value.tone === 'warning')
// after is what the card waits for or comes after, or why it is held: not every
// tile has room to say so, and an arrow without a way is not drawn.
const after = computed(() => comesAfter(props.card, text.value, props.lost))
const label = computed(() => `${[text.value.kind, text.value.ref, text.value.title].filter(Boolean).join(' ')}, ${[text.value.word !== 'Held' && text.value.word, after.value].filter(Boolean).join(', ')}`)
const to = computed(() => ({ name: 'map' as const, query: { at: props.card.id } }))

const faces: Record<Form, Component> = { project: MapProject, lead: MapProject, sheet: MapMilestone, plan: MapPlan, tile: MapIssue, line: MapIssue, tag: MapRelease, mark: MapRelease, track: MapRelease, merge: MapMerge, agent: MapAgent, pipeline: MapPipeline }
const close = computed(() => closeUp(props))
const mark = computed(() => markOf(props.card, text.value.tone))
// tile: it says its number, its name and a line, and its colour says the state.
// A card with more to read, and a milestone at every size, is paper with an edge.
const tile = computed(() => !close.value && (['tile', 'line', 'tag', 'project', 'lead'].includes(props.form) || (props.form === 'agent' && props.step < 3)))
// sign: a release without a paper.
const sign = computed(() => !close.value && (props.form === 'mark' || props.form === 'track'))
// far: only its icon; a tile has its number, and a release is a sign anyway.
const far = computed(() => !tile.value && !sign.value && (props.room.h < 15 || (props.step === 0 && !['agent', 'pipeline'].includes(props.form))))
const round = computed(() => props.form === 'agent' || props.form === 'pipeline')
// tiny: too low for its icon. It gets the sign of its state, unless it only
// waits.
const tiny = computed(() => far.value && props.room.h < 15)
const markColour = { needs: '', run: 'text-(--tone-progress-fg)', done: 'text-(--tone-success-fg)', fail: 'text-(--tone-danger-fg)', pause: 'text-(--text-2)', off: 'text-(--text-2)', wait: 'text-(--text-2)' }
// fills are the colours of a tile. On orange every text has its colour, also
// what is grey or orange on paper.
const fills: Record<Mark, string> = {
  needs: 'border-(--map-needs) bg-(--accent-2) text-(--on-accent-2) [--text-2:currentColor] [--tone-warning-fg:currentColor]',
  run: 'border-transparent bg-(--map-run) text-(--on-map-run)',
  done: 'border-transparent bg-(--tone-success-bg) text-(--tone-success-fg)',
  fail: 'border-transparent bg-(--tone-danger-bg) text-(--tone-danger-fg)',
  pause: 'border-transparent bg-(--surface-3) text-(--text-2)',
  off: 'border-transparent bg-(--surface-3) text-(--text-2)',
  wait: 'border-transparent bg-(--surface-3) text-(--text-2)',
}
const look = computed(() => {
  const { form } = props
  const dashed = form === 'plan' ? 'border-dashed' : ''
  if (sign.value) return ''
  // bare: a project without room for its name has no fill, but its sign.
  const bare = (form === 'project' || form === 'lead') && unnamed(props.room)
  if (needs.value) return [!close.value && !bare && form !== 'sheet' && (form !== 'agent' || tile.value) ? fills.needs : 'border-(--map-needs) bg-(--surface)']
  if (tile.value && !far.value && !bare) return fills[mark.value]
  // What runs has a purple edge.
  const running = mark.value === 'run' && !['merge', 'plan', 'pipeline'].includes(form)
  return [dashed, running ? 'border-(--map-run)' : form === 'plan' ? 'border-(--map-rest)' : 'border-(--border-strong)', form === 'sheet' && 'border-[1.5px]!', 'bg-(--surface)']
})
// The edge of every card close up, and of a small milestone.
const edge = computed(() => {
  if (far.value || (props.form === 'sheet' ? !props.alone : !close.value || round.value)) return ''
  return { needs: 'bg-(--map-needs)', run: 'bg-(--map-run)', done: 'bg-(--tone-success-fg)', fail: 'bg-(--tone-danger-fg)', pause: 'bg-(--border-strong)', off: 'bg-(--border-strong)', wait: 'bg-(--map-rest)' }[mark.value]
})
const corner = computed(() => (round.value ? 'rounded-full' : far.value || props.form === 'line' ? 'rounded-sm' : props.form === 'sheet' || close.value ? 'rounded-lg' : 'rounded-md'))
</script>

<template>
  <!-- A card on its own keeps 24 px for a click, however small it is drawn. -->
  <RouterLink v-if="!small" :to="to" class="absolute z-1 cursor-pointer outline-none!" :class="[corner, 'inset-x-[min(0px,(100%-24px)/2)] inset-y-[min(0px,(100%-24px)/2)] translate-x-(--off)']" :aria-label="label" :aria-current-value="current ? 'location' : 'false'" data-map-link draggable="false" @click="onClick" />
  <article class="pointer-events-none absolute inset-0 z-2 overflow-clip [contain:strict]" :class="[!sign && 'border', look, corner, hot && !small && 'border-(--focus)!']" :data-step="step" :data-state="card.state" :data-form="form">
    <span v-if="edge" class="absolute inset-y-0 left-0 w-[2.5px]" :class="edge" />
    <MapMark v-if="tiny && mark !== 'wait'" :mark="mark" class="absolute inset-0 m-auto aspect-square h-[80%]! w-auto!" :class="markColour[mark]" />
    <UIcon v-else-if="far && room.h >= 15" :name="needs ? 'i-lucide-hand' : text.icon" class="absolute inset-0 m-auto size-[min(1.25rem,60%)]" />
    <component :is="faces[form]" v-if="!far" :card="card" :text="text" :form="form" :step="step" :room="room" :now="now" :current="current" :connected="connected" :of="of" :agent="agent" :bar="bar" :head="head" :alone="alone" />
    <MapMerged v-if="merged" :cards="merged.merged" :area="merged.area" />
    <MapNow v-if="work" v-bind="work" :now="now" @open="(card, e) => emit('open', card, e)" />
  </article>
  <!-- A card that needs an owner lies in this one, which does not say so itself. -->
  <span v-if="marked && !needs" class="pointer-events-none absolute -top-1 -right-1 z-3 size-2.5 rounded-full border-2 border-(--map-ground) bg-(--map-needs)" data-map-marked aria-hidden="true" />
</template>
